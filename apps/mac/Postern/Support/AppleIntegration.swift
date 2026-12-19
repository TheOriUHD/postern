import AppKit
import CoreSpotlight
import PosternKit
import PosternShared
import SwiftUI

/// Postern in the rest of macOS beyond notifications: widgets (the App Group snapshot), Spotlight,
/// Siri and Shortcuts (IntentHost), postern:// links, Handoff of drafts, the Share menu and
/// Services ▸ New Postern Message. Started for each store by SystemIntegration.
@MainActor
enum AppleIntegration {
    private static var attached: ObjectIdentifier?

    static func attach(_ store: MailStore, session: AppSession) {
        guard attached != ObjectIdentifier(store) else { return }
        attached = ObjectIdentifier(store)
        let writer = SharedSnapshotWriter.shared
        writer.contentHidden = { false }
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
        Task { await writer.drainActions() }
    }

    static func detach(signedOut: Bool) {
        guard attached != nil else { return }
        attached = nil
        SharedSnapshotWriter.shared.detach(signedOut: signedOut)
        SpotlightIndex.shared.detach()
        if signedOut { SpotlightIndex.shared.removeAll() }
    }

    /// Back in front: what widgets queued meanwhile.
    static func becameActive() {
        Task { await SharedSnapshotWriter.shared.drainActions() }
    }

    // MARK: Links

    /// postern:// from a widget, Spotlight, the share extension or a Shortcut.
    static func open(_ link: PosternLink) {
        NSApp.activate()
        switch link {
        case .compose:
            ComposeRouter.shared.open(.new())
        case .share(let id):
            ComposeRouter.shared.open(.init(kind: .share(id: id)))
        case .thread(let id):
            SystemIntegration.shared.open(threadId: id, messageIdHeader: nil)
        case .search(let q):
            withMailWindow { model in
                model.searchText = q
                model.submitSearch()
            }
        case .place(let p):
            let item: SidebarItem? = if p.hasPrefix("mailbox:") {
                .mailbox(String(p.dropFirst("mailbox:".count)))
            } else if p == "drafts" {
                .drafts
            } else if SmartView.all.contains(where: { $0.id == p }) {
                .view(p)
            } else {
                nil
            }
            if let item { withMailWindow { $0.go(to: item) } }
        }
    }

    /// Runs `body` on the front mail window, opening one first when none is there.
    private static func withMailWindow(_ body: @escaping @MainActor (WindowModel) -> Void) {
        SystemIntegration.shared.showMailWindow()
        Task {
            for _ in 0..<40 {
                if let model = WindowModel.active {
                    body(model)
                    return
                }
                try? await Task.sleep(for: .milliseconds(100))
            }
        }
    }

    // MARK: Handoff and Spotlight

    /// A draft or conversation from another device, or a Spotlight result. False: not Postern's.
    static func `continue`(_ activity: NSUserActivity, session: AppSession?) -> Bool {
        let info = activity.userInfo ?? [:]
        switch activity.activityType {
        case CSSearchableItemActionType:
            if let id = SpotlightIndex.threadId(from: activity) { SystemIntegration.shared.open(threadId: id, messageIdHeader: nil) }
            return true
        case PosternActivity.conversation, PosternActivity.draft:
            guard PosternActivity.sameHub(info["hubUrl"] as? String, session?.saved?.hubURL) else {
                NSApp.activate()
                ToastCenter.shared.show(String(localized: "That device is signed in to another Hub."))
                return true
            }
            if activity.activityType == PosternActivity.conversation {
                // Thread ids belong to each device's engine: the Message-ID finds this Mac's own thread.
                SystemIntegration.shared.open(threadId: nil, messageIdHeader: info["messageIdHeader"] as? String)
            } else if let id = info["draftId"] as? String, !id.isEmpty {
                NSApp.activate()
                Task {
                    await session?.store?.refreshDrafts()
                    ComposeRouter.shared.open(.init(kind: .draft(id: id)))
                }
            }
            return true
        default:
            return false
        }
    }
}

// MARK: - Siri, Shortcuts and widget buttons

/// What the app's intents (Siri, Shortcuts, Spotlight, widget buttons) do inside the app.
@MainActor
enum IntentHost {
    /// The running store, waiting a little for a saved sign-in to come up.
    static func store() async -> MailStore? {
        guard let session = AppDelegate.session else { return nil }
        if session.store == nil, session.hasSavedSession {
            for _ in 0..<60 where session.store == nil {
                try? await Task.sleep(for: .milliseconds(250))
            }
        }
        return session.phase == .ready ? session.store : nil
    }

    /// Sends widget actions now; false leaves them to the queue.
    static func run(_ actions: [SharedAction]) async -> Bool {
        guard let store = await store() else { return false }
        let commands = SharedSnapshotWriter.commands(for: actions)
        do {
            _ = try await store.perform(commands)
            return true
        } catch {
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
        return item.isUndoWindow
            ? String(localized: "Sending in \(store.settings.undoSendSeconds) seconds. You can undo it in Postern.")
            : String(localized: "Sent.")
    }

    static func open(_ link: PosternLink) {
        AppleIntegration.open(link)
    }

    /// Unread conversations, from the store when it runs, else from the widgets' snapshot.
    static func unread(mailbox: String?) -> Int {
        if let store = AppDelegate.session?.store {
            return mailbox.map { store.counts.mailboxes[$0] ?? 0 } ?? store.counts.unread(view: "inbox")
        }
        return SharedSnapshotStore.read().unread(mailbox: mailbox)
    }
}

// MARK: - Services ▸ New Postern Message With Selection

/// The Services menu entry: selected text, or files from the Finder, in a new message.
final class ServicesProvider: NSObject {
    @objc func newMessageWithSelection(_ pboard: NSPasteboard, userData: String?, error: AutoreleasingUnsafeMutablePointer<NSString?>) {
        let files = (pboard.readObjects(forClasses: [NSURL.self], options: [.urlReadingFileURLsOnly: true]) as? [URL]) ?? []
        let text = files.isEmpty ? (pboard.string(forType: .string) ?? "") : ""
        var data: [(name: String, data: Data)] = []
        for url in files {
            let access = url.startAccessingSecurityScopedResource()
            defer { if access { url.stopAccessingSecurityScopedResource() } }
            if let d = try? Data(contentsOf: url), d.count <= 50 * 1024 * 1024 { data.append((url.lastPathComponent, d)) }
        }
        guard !text.isEmpty || !data.isEmpty else { return }
        let share = PendingShares.save(subject: "", text: text, files: data)
        MainActor.assumeIsolated {
            if let share {
                AppleIntegration.open(.share(id: share.id))
            } else {
                // No App Group (an unsigned build): text still works as a mailto: link.
                ComposeRouter.shared.open(.init(kind: .mailto(MailtoLink(body: text))))
            }
        }
    }
}

// MARK: - Settings

/// Settings ▸ This Mac ▸ Spotlight.
struct SpotlightSettingsRow: View {
    @State private var on = SpotlightIndex.enabled

    var body: some View {
        Toggle(isOn: $on) {
            Text("Show mail in Spotlight")
            Text("Subjects, senders and previews of your mail are searchable on this Mac. The index stays on this Mac.")
        }
        .onChange(of: on) { _, value in SpotlightIndex.enabled = value }
    }
}
