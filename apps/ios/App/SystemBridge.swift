import ActivityKit
import CoreSpotlight
import Observation
import PosternKit
import PosternShared
import SwiftUI

/// Postern in the rest of iOS: widgets and controls (the App Group snapshot), Spotlight, Siri and
/// Shortcuts (IntentHost), Handoff, the share extension and the send countdown on the Lock
/// Screen. Started for each session by RootView.
@MainActor
enum SystemBridge {
    static func attach(_ store: MailStore, session: AppSession) {
        let writer = SharedSnapshotWriter.shared
        writer.contentHidden = { AppLock.shared.enabled }
        writer.attach(store, demo: session.isDemo)
        // Made-up demo mail stays out of Spotlight.
        if session.isDemo {
            SpotlightIndex.shared.detach()
        } else {
            SpotlightIndex.shared.attach(store)
            Task {
                try? await Task.sleep(for: .seconds(4))
                SpotlightIndex.shared.add(writer.inboxThreads)
            }
        }
        // Shared from another app while Postern was closed.
        if let share = PendingShares.all().last { LinkRouter.shared.link = .share(id: share.id) }
    }

    /// After a push: the window that normally calls `attach` may not exist.
    static func refreshWidgets(_ store: MailStore) async {
        let writer = SharedSnapshotWriter.shared
        writer.contentHidden = { AppLock.shared.enabled }
        await store.refreshCounts()
        await writer.refresh(store)
    }

    static func detach(signedOut: Bool) {
        SharedSnapshotWriter.shared.detach(signedOut: signedOut)
        SpotlightIndex.shared.detach()
        if signedOut { SpotlightIndex.shared.removeAll() }
        SendActivities.endAll()
    }

    /// Back in front: what widgets queued, and the widgets' picture again.
    static func becameActive() {
        Task { await SharedSnapshotWriter.shared.drainActions() }
    }

    static func wentToBackground() {
        SharedSnapshotWriter.shared.writeNow()
    }
}

/// postern:// links and Handoff, waiting for the mail window to take them.
@MainActor
@Observable
final class LinkRouter {
    static let shared = LinkRouter()
    var link: PosternLink?
    /// A draft continued from another device.
    var draft: ID?

    /// Takes a postern:// link (widgets, controls, Spotlight, the share extension).
    func open(_ url: URL) -> Bool {
        guard let l = PosternLink(url: url) else { return false }
        link = l
        return true
    }

    /// Handoff from another device (a conversation or a draft) and Spotlight results.
    func `continue`(_ activity: NSUserActivity, hubURL: String?, toasts: Toasts) {
        let info = activity.userInfo ?? [:]
        if activity.activityType == CSSearchableItemActionType {
            if let id = SpotlightIndex.threadId(from: activity) { link = .thread(id: id) }
            return
        }
        guard PosternActivity.sameHub(info["hubUrl"] as? String, hubURL) else {
            toasts.show(String(localized: "That device is signed in to another Hub."))
            return
        }
        switch activity.activityType {
        case PosternActivity.conversation:
            if let target = MailTarget(userInfo: info) { PushCenter.shared.target = target }
        case PosternActivity.draft:
            if let id = info["draftId"] as? String, !id.isEmpty { draft = id }
        default:
            break
        }
    }
}

/// The mail window acting on links: a widget's conversation, the control's New Message, a
/// shared file, a search from Shortcuts, a draft from another device.
struct LinkHandling: ViewModifier {
    let model: MailModel
    let showConversation: () -> Void
    @State private var router = LinkRouter.shared

    func body(content: Content) -> some View {
        content
            .onChange(of: router.link, initial: true) { take() }
            .onChange(of: router.draft, initial: true) {
                guard let id = router.draft else { return }
                router.draft = nil
                Task {
                    await model.store.refreshDrafts()
                    model.open(draft: id)
                }
            }
    }

    private func take() {
        guard let link = router.link else { return }
        router.link = nil
        switch link {
        case .compose:
            model.compose()
        case .share(let id):
            model.composing = ComposeRequest.shared(id)
        case .thread(let id):
            model.composing = nil
            model.openThread = id
            showConversation()
        case .search(let q):
            model.openThread = nil
            model.searchText = q
            model.submitSearch()
        case .place(let p):
            model.openThread = nil
            if p.hasPrefix("mailbox:") {
                model.place = .mailbox(String(p.dropFirst("mailbox:".count)))
            } else if p == "drafts" {
                model.place = .drafts
            } else if SmartView.named(p) != nil {
                model.place = .view(p)
            }
        }
    }
}

/// What the app's intents (Siri, Shortcuts, widget buttons, the Live Activity) do inside the app.
/// Runs in the app's process, also when the system starts it in the background for an intent.
@MainActor
enum IntentHost {
    /// The running store, starting the saved sign-in (or the demo) when needed.
    static func store() async -> MailStore? {
        let session = Shared.session
        await SessionStarter.start(session)
        return session.store
    }

    /// Sends widget actions now; false leaves them to the queue.
    static func run(_ actions: [SharedAction]) async -> Bool {
        guard let store = await store() else { return false }
        let commands = SharedSnapshotWriter.commands(for: actions)
        store.applyOptimistic(commands)
        do {
            try await store.run(commands)
            return true
        } catch {
            return false
        }
    }

    /// The Live Activity's Undo: the message goes back to Drafts.
    static func cancelSend(outboxId: String) async -> Bool {
        guard let store = await store() else { return false }
        do {
            let draft = try await store.api.cancelOutbox(outboxId)
            store.noteDraft(draft)
            await SendActivities.end(outboxId, phase: .canceled)
            return true
        } catch {
            await SendActivities.end(outboxId, phase: .sent)
            return false
        }
    }

    enum SendFailure: LocalizedError {
        case notSignedIn, noRecipient, noIdentity, badAddress(String)
        var errorDescription: String? {
            switch self {
            case .notSignedIn: String(localized: "Open Postern and sign in first.")
            case .noRecipient: String(localized: "Add at least one recipient.")
            case .noIdentity: String(localized: "There is no address to send from. Add a mailbox in Postern first.")
            case .badAddress(let a): String(localized: "\(a) doesn’t look like an email address.")
            }
        }
    }

    /// "Send Email" from Siri or Shortcuts: a draft, then sent with the account's undo time.
    static func send(to: [String], cc: [String], subject: String, body: String, from mailbox: String?) async throws -> String {
        guard let store = await store() else { throw SendFailure.notSignedIn }
        let toList = to.flatMap(Recipients.parse)
        let ccList = cc.flatMap(Recipients.parse)
        guard !toList.isEmpty || !ccList.isEmpty else { throw SendFailure.noRecipient }
        if let bad = (toList + ccList).first(where: { !Recipients.isAddress($0.email) }) { throw SendFailure.badAddress(bad.email) }
        let identity = mailbox.flatMap { m in store.identities.first { $0.mailboxId == m } } ?? store.defaultIdentity
        guard let identity else { throw SendFailure.noIdentity }
        let sig = identity.signatureHtml.trimmingCharacters(in: .whitespacesAndNewlines)
        let html = DraftHTML.join(.init(body: MailtoLink.textToHTML(body), signature: sig.isEmpty ? nil : sig, signatureRemoved: false, quote: ""))
        let draft = try await store.api.createDraft(DraftInput(identityId: identity.id, to: toList, cc: ccList, subject: subject, html: html))
        let item = try await store.api.sendDraft(draft.id, SendRequest(sendAt: nil, undoSeconds: store.settings.undoSendSeconds, followUpAt: nil))
        store.noteOutbox(item)
        if item.isUndoWindow { SendActivities.start(item) }
        return item.isUndoWindow
            ? String(localized: "Sending in \(store.settings.undoSendSeconds) seconds. You can undo it on the Lock Screen.")
            : String(localized: "Sent.")
    }

    static func open(_ link: PosternLink) {
        LinkRouter.shared.link = link
    }

    /// Unread conversations, from the store when it runs, else from the widgets' snapshot.
    static func unread(mailbox: String?) -> Int {
        if let store = Shared.session.store {
            return mailbox.map { store.counts.mailboxes[$0] ?? 0 } ?? store.counts.unread(view: "inbox")
        }
        return SharedSnapshotStore.read().unread(mailbox: mailbox)
    }
}

/// The undo-send countdown and the send-later time on the Lock Screen and in the Dynamic Island.
@MainActor
enum SendActivities {
    /// Live Activities last at most eight hours: later sends don't get one.
    static let longest: TimeInterval = 8 * 3600

    static func start(_ item: OutboxItem) {
        guard ActivityAuthorizationInfo().areActivitiesEnabled, item.status == .scheduled || item.status == .sending,
              item.sendAt.timeIntervalSinceNow > 2, item.sendAt.timeIntervalSinceNow < longest else { return }
        let names = item.to.map(\.displayName)
        let attributes = SendActivityAttributes(outboxId: item.id, subject: item.subject,
                                                recipients: names.prefix(3).joined(separator: ", ") + (names.count > 3 ? " +\(names.count - 3)" : ""),
                                                undoWindow: item.isUndoWindow)
        let state = SendActivityAttributes.ContentState(sendAt: item.sendAt, phase: .waiting)
        do {
            _ = try Activity.request(attributes: attributes, content: ActivityContent(state: state, staleDate: item.sendAt), pushType: nil)
        } catch {
            return
        }
        // Done once the time has come (while the app runs; otherwise the stale date shows it).
        let id = item.id
        let wait = item.sendAt.timeIntervalSinceNow + 1
        Task {
            try? await Task.sleep(for: .seconds(wait))
            await end(id, phase: .sent)
        }
    }

    static func end(_ outboxId: String, phase: SendActivityAttributes.ContentState.Phase) async {
        for a in Activity<SendActivityAttributes>.activities where a.attributes.outboxId == outboxId {
            let state = SendActivityAttributes.ContentState(sendAt: a.content.state.sendAt, phase: phase)
            await a.end(ActivityContent(state: state, staleDate: nil), dismissalPolicy: .after(Date().addingTimeInterval(phase == .canceled ? 4 : 8)))
        }
    }

    /// Matches the countdowns to the Hub's outbox: a message cancelled or failed (here or on
    /// another device) takes its countdown away, a new time moves it.
    static func reconcile(_ outbox: [OutboxItem]) async {
        for a in Activity<SendActivityAttributes>.activities where a.content.state.phase == .waiting {
            let item = outbox.first { $0.id == a.attributes.outboxId }
            guard a.content.state.sendAt.timeIntervalSinceNow > 1 else { continue }
            switch item?.status {
            case .scheduled, .sending:
                guard let item, abs(item.sendAt.timeIntervalSince(a.content.state.sendAt)) > 1 else { continue }
                let state = SendActivityAttributes.ContentState(sendAt: item.sendAt, phase: .waiting)
                await a.update(ActivityContent(state: state, staleDate: item.sendAt))
            default:
                await a.end(nil, dismissalPolicy: .immediate)
            }
        }
    }

    /// Takes away what is over. The timer in `start` only runs while the app does, so this also
    /// runs whenever the app comes to the front or a push wakes it.
    static func sweep() async {
        for a in Activity<SendActivityAttributes>.activities where a.content.state.sendAt.timeIntervalSinceNow < -1 {
            await a.end(nil, dismissalPolicy: .immediate)
        }
    }

    static func endAll() {
        Task {
            for a in Activity<SendActivityAttributes>.activities { await a.end(nil, dismissalPolicy: .immediate) }
        }
    }
}

/// Settings ▸ Spotlight.
struct SpotlightSettingsSection: View {
    @State private var on = SpotlightIndex.enabled

    var body: some View {
        Section {
            Toggle(isOn: $on) { Label("Show Mail in Spotlight", systemImage: "magnifyingglass") }
                .onChange(of: on) { SpotlightIndex.enabled = on }
        } footer: {
            Text("Subjects, senders and previews of your mail are searchable on this iPhone or iPad. The index stays on this device.")
        }
    }
}
