import Foundation
import Observation
import WatchKit
import WidgetKit

/// A short message at the bottom of the screen after an action ("Archived"), with Undo where
/// the action can be called back.
struct Toast: Identifiable, Equatable {
    let id = UUID()
    var text: String
    var symbol: String?
    var isError = false
    var undo: (@MainActor () -> Void)?
    var duration: Double = 2.5

    static func == (a: Toast, b: Toast) -> Bool { a.id == b.id }
}

/// How the watch last reached the Hub.
enum Connection: Equatable {
    case unknown
    case online(Route)
    case offline
}

/// The watch app's state: sign-in, the Inbox, the connection. One instance, on the main actor.
@MainActor @Observable
final class AppModel {
    static let shared = AppModel()

    enum Phase: Equatable {
        case starting
        /// No sign-in: the phone has to hand one over.
        case setup
        case ready
    }

    private(set) var phase: Phase = .starting
    private(set) var credentials: WatchCredentials?
    private(set) var api: APIClient?

    private(set) var inbox = InboxList()
    private(set) var mailboxes: [Mailbox] = []
    private(set) var settings = AccountSettings.defaults
    private(set) var userEmail: String?
    private(set) var inboxUnread: Int?
    /// The user's own addresses (account and mailboxes): "me" in sender lines.
    var me: Set<String> { Set(([userEmail] + mailboxes.map(\.email)).compactMap { $0?.lowercased() }) }

    private(set) var isRefreshing = false
    private(set) var isLoadingMore = false
    private(set) var hasLoaded = false
    /// Zero-access: the Hub keeps the mail locked until the iPhone (or another device) unlocks it.
    private(set) var locked = false
    private(set) var connection: Connection = .unknown
    private(set) var lastUpdated: Date?

    private(set) var phoneState: PhoneState?
    private(set) var phoneReachable = false
    /// The watch asked the phone for a sign-in and waits for it.
    private(set) var setupRequested = false
    /// Why the watch is in setup again ("signed out from your iPhone").
    private(set) var setupNotice: String?

    var toast: Toast?
    /// Saved replies, loaded the first time a reply screen opens.
    private(set) var templates: [MailTemplate]?

    private init() {}

    // MARK: Start, sign-in, sign-out

    func start() {
        guard phase == .starting else { return }
        PhoneLink.shared.activate()
        guard DevScreen.current != .setup, let c = CredentialStore.load() else {
            phase = .setup
            InboxSnapshot.signedOut.save()
            return
        }
        configure(c)
        restoreCache()
        phase = .ready
        Task { await refresh() }
    }

    private func configure(_ c: WatchCredentials) {
        credentials = c
        api = c.baseURL.map { APIClient(baseURL: $0, token: c.token, edgeHeaders: c.edgeHeaders, transport: WatchTransport()) }
        userEmail = c.userEmail
    }

    /// A sign-in handed over by the phone.
    func install(_ c: WatchCredentials) {
        if c.setupId == credentials?.setupId, phase == .ready { return }
        CredentialStore.save(c)
        wipeLocalData()
        configure(c)
        setupRequested = false
        setupNotice = nil
        phase = .ready
        WKInterfaceDevice.current().play(.success)
        Task { await refresh() }
    }

    func requestSetup() async {
        setupRequested = true
        await PhoneLink.shared.requestSetup()
    }

    /// The phone signed this watch out (it revoked the device first).
    func signedOutByPhone(deviceId: String?) {
        guard phase == .ready else { return }
        if let deviceId, let mine = credentials?.deviceId, deviceId != mine { return }
        signOutLocally(notice: String(localized: "This watch was disconnected on your iPhone."))
    }

    private func signOutLocally(notice: String?) {
        CredentialStore.clear()
        wipeLocalData()
        credentials = nil
        api = nil
        setupNotice = notice
        setupRequested = false
        phase = .setup
        InboxSnapshot.signedOut.save()
        WidgetCenter.shared.reloadAllTimelines()
    }

    private func wipeLocalData() {
        inbox.clear()
        mailboxes = []
        inboxUnread = nil
        templates = nil
        hasLoaded = false
        lastUpdated = nil
        connection = .unknown
        try? FileManager.default.removeItem(at: Self.cacheURL)
    }

    func phoneStateChanged(_ s: PhoneState) {
        phoneState = s
        // The phone no longer counts this watch as connected (it signed it out while the
        // message could not be delivered): follow it.
        if phase == .ready, let mine = credentials?.deviceId, mine != "dev", s.signedIn == false || (s.watchDeviceId != nil && s.watchDeviceId != mine) {
            signOutLocally(notice: s.signedIn ? String(localized: "This watch was disconnected on your iPhone.") : String(localized: "Postern on your iPhone is signed out."))
        }
    }

    func phoneReachabilityChanged(_ reachable: Bool) {
        phoneReachable = reachable
    }

    /// Any answer that says the session is gone ends the sign-in on the watch.
    private func handle(_ error: Error) -> Bool {
        guard let e = error as? APIError else { return false }
        locked = e.isLocked
        if e.isUnauthorized {
            signOutLocally(notice: String(localized: "This watch was signed out. Connect it again from your iPhone."))
            return true
        }
        if e.isUnreachable || e == .gateway { connection = .offline }
        return false
    }

    private func noteRoute(_ r: Route) {
        connection = .online(r)
    }

    // MARK: Inbox

    func refresh() async {
        guard let api, !isRefreshing else { return }
        isRefreshing = true
        defer { isRefreshing = false }
        async let pageResult = api.threads(view: "inbox", limit: 25)
        async let countsResult = try? api.counts()
        async let mailboxesResult = try? api.mailboxes()
        async let settingsResult = try? api.settings()
        do {
            let (page, route) = try await pageResult
            noteRoute(route)
            locked = false
            inbox.replaceFirstPage(page)
            if let (counts, _) = await countsResult { inboxUnread = counts.unread(view: "inbox") }
            if let (list, _) = await mailboxesResult { mailboxes = list.sorted { $0.sortOrder < $1.sortOrder } }
            if let (s, _) = await settingsResult { settings = s.account }
            hasLoaded = true
            lastUpdated = Date()
            saveCache()
            publishSnapshot()
        } catch {
            _ = await countsResult
            _ = await mailboxesResult
            _ = await settingsResult
            if !handle(error), !(error is CancellationError) {
                hasLoaded = true
                if case .online = connection {} else { connection = .offline }
                if (error as? APIError)?.isUnreachable != true { show(error) }
            }
        }
    }

    func loadMore() async {
        guard let api, let cursor = inbox.nextCursor, !isLoadingMore else { return }
        isLoadingMore = true
        defer { isLoadingMore = false }
        do {
            let (page, route) = try await api.threads(view: "inbox", cursor: cursor, limit: 25)
            noteRoute(route)
            inbox.appendPage(page)
        } catch {
            if !handle(error) { show(error) }
        }
    }

    func mailbox(_ id: ID?) -> Mailbox? {
        guard let id else { return nil }
        return mailboxes.first { $0.id == id }
    }

    /// Mailbox colours only mean something with more than one mailbox.
    var showsMailboxColors: Bool { mailboxes.count > 1 }

    // MARK: Actions

    /// Runs a command with its effect shown at once; puts things back if the Hub refuses.
    func perform(_ cmd: MailCommand, toast text: String?, symbol: String? = nil) {
        guard let api else { return }
        let before = inbox.apply(cmd)
        adjustUnread(before: before, cmd: cmd)
        WKInterfaceDevice.current().play(.click)
        if let text { toast = Toast(text: text, symbol: symbol) }
        publishSnapshot()
        Task {
            do {
                let route = try await api.run([cmd])
                noteRoute(route)
            } catch {
                if handle(error) { return }
                inbox.restore(before, ids: cmd.threadIds)
                WKInterfaceDevice.current().play(.failure)
                toast = Toast(text: (error as? APIError)?.isUnreachable == true ? String(localized: "Can't reach your Hub. Nothing was changed.") : String(localized: "That didn't work. Nothing was changed."), symbol: "exclamationmark.triangle.fill", isError: true, duration: 3.5)
                await refresh()
            }
        }
    }

    func perform(_ action: ThreadAction, on t: ThreadSummary) {
        guard let cmd = action.command(for: t) else { return }
        perform(cmd, toast: action.done(for: t), symbol: action.symbol(for: t))
    }

    func snooze(_ t: ThreadSummary, until: Date) {
        perform(.snooze(threadIds: [t.id], until: until), toast: String(localized: "Snoozed until \(SnoozeOptions.subtitle(for: until))"), symbol: "clock.fill")
    }

    private func adjustUnread(before: [ThreadSummary], cmd: MailCommand) {
        guard var n = inboxUnread else { return }
        for id in cmd.threadIds {
            guard let was = before.first(where: { $0.id == id }) else { continue }
            let now = inbox.thread(id)
            if was.isUnread, now == nil || now?.isUnread == false { n -= 1 }
            if !was.isUnread, now?.isUnread == true { n += 1 }
        }
        inboxUnread = max(0, n)
    }

    /// Opening a conversation marks it read as the account's setting says.
    func opened(_ t: ThreadSummary) {
        guard t.isUnread, let delay = ReadOnOpen.delay(settings.markReadOnOpen) else { return }
        let id = t.id
        Task {
            if delay > 0 { try? await Task.sleep(for: .seconds(delay)) }
            // Still unread and still open? (A conversation left within the delay stays unread.)
            guard ConversationModel.openThreadId == id, inbox.thread(id)?.isUnread ?? true else { return }
            perform(.markRead(threadIds: [id], read: true), toast: nil)
        }
    }

    // MARK: Reply

    func loadTemplates() async {
        guard templates == nil, let api else { return }
        do {
            templates = try await api.templates().0
        } catch {
            if !handle(error) { templates = [] }
        }
    }

    /// Sends a reply to `message` and offers Undo for the account's undo window.
    /// Returns false when nothing was sent.
    func sendReply(_ text: String, to message: Message) async -> Bool {
        guard let api else { return false }
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return false }
        do {
            let (prefill, _) = try await api.prefill(mode: .reply, messageId: message.id)
            let draftId = "drf_" + UUID().uuidString.lowercased().replacingOccurrences(of: "-", with: "")
            let (draft, _) = try await api.createDraft(QuickReply.draft(text: trimmed, prefill: prefill, id: draftId))
            let (outbox, route) = try await api.sendDraft(draft.id)
            noteRoute(route)
            WKInterfaceDevice.current().play(.success)
            let window = settings.undoSendSeconds
            if window > 0 {
                toast = Toast(text: String(localized: "Sending…"), symbol: "paperplane.fill", undo: { [weak self] in
                    Task { await self?.undoSend(outboxId: outbox.id, draftId: draft.id) }
                }, duration: Double(window))
            } else {
                toast = Toast(text: String(localized: "Sent"), symbol: "paperplane.fill")
            }
            return true
        } catch {
            if !handle(error) {
                WKInterfaceDevice.current().play(.failure)
                toast = Toast(text: (error as? APIError)?.isUnreachable == true ? String(localized: "Can't reach your Hub. Not sent.") : String(localized: "Your reply couldn't be sent."), symbol: "exclamationmark.triangle.fill", isError: true, duration: 3.5)
            }
            return false
        }
    }

    private func undoSend(outboxId: ID, draftId: ID) async {
        guard let api else { return }
        do {
            try await api.cancelOutbox(outboxId)
            try? await api.deleteDraft(draftId)
            WKInterfaceDevice.current().play(.retry)
            toast = Toast(text: String(localized: "Not sent"), symbol: "arrow.uturn.backward")
        } catch {
            if !handle(error) {
                toast = Toast(text: String(localized: "Too late: it was sent."), symbol: "paperplane.fill", isError: true)
            }
        }
    }

    // MARK: Notifications on the watch

    /// Archive / Mark as Read on a notification, when the system hands the action to the watch.
    func notificationAction(_ action: String, threadId: String?) async {
        guard phase == .ready, let api, let threadId, !threadId.isEmpty else { return }
        let cmd: MailCommand = action == "archive" ? .archive(threadIds: [threadId]) : .markRead(threadIds: [threadId], read: true)
        _ = inbox.apply(cmd)
        do { try await api.run([cmd]) } catch { _ = handle(error) }
        publishSnapshot()
    }

    /// A tapped notification asks for its conversation (RootView shows it once the app is ready).
    struct OpenRequest: Equatable {
        let id = UUID()
        /// nil: the notification named no conversation, so the Inbox is shown.
        let threadId: ID?
    }

    var openRequest: OpenRequest?

    func openFromNotification(threadId: ID?) {
        openRequest = OpenRequest(threadId: threadId.flatMap { $0.isEmpty ? nil : $0 })
        if phase == .ready { Task { await refresh() } }
    }

    // MARK: Errors

    private func show(_ error: Error) {
        let text = (error as? APIError)?.errorDescription ?? String(localized: "Something went wrong.")
        toast = Toast(text: text, symbol: "exclamationmark.triangle.fill", isError: true, duration: 3.5)
    }

    // MARK: Cache and complication

    static var cacheURL: URL {
        let dir = FileManager.default.urls(for: .cachesDirectory, in: .userDomainMask)[0]
        return dir.appendingPathComponent("inbox-cache.json")
    }

    private func restoreCache() {
        guard let c = credentials, let data = try? Data(contentsOf: Self.cacheURL), let cache = InboxCache.decode(data), cache.hubURL == c.hubURL else { return }
        inbox = InboxList(threads: cache.threads, nextCursor: cache.nextCursor)
        mailboxes = cache.mailboxes
        if userEmail == nil { userEmail = cache.userEmail }
        lastUpdated = cache.savedAt
        hasLoaded = true
    }

    private func saveCache() {
        guard let c = credentials else { return }
        let cache = InboxCache(hubURL: c.hubURL, threads: Array(inbox.threads.prefix(50)), nextCursor: inbox.threads.count > 50 ? nil : inbox.nextCursor,
                               mailboxes: mailboxes, userEmail: userEmail)
        if let data = try? cache.encoded() { try? data.write(to: Self.cacheURL, options: .atomic) }
    }

    private var lastSnapshot: InboxSnapshot?

    private func publishSnapshot() {
        let snap = InboxSnapshot.from(threads: inbox.threads, unread: inboxUnread ?? inbox.unreadCount, me: me)
        var compare = snap
        compare.updatedAt = lastSnapshot?.updatedAt ?? snap.updatedAt
        guard compare != lastSnapshot else { return }
        lastSnapshot = snap
        snap.save()
        WidgetCenter.shared.reloadAllTimelines()
    }

    // MARK: Background

    /// A background refresh (WKApplicationRefreshBackgroundTask): bring the complication up to date.
    func backgroundRefresh() async {
        if phase == .starting { start() }
        guard phase == .ready else { return }
        await refresh()
    }

    static func scheduleBackgroundRefresh() {
        WKApplication.shared().scheduleBackgroundRefresh(withPreferredDate: Date().addingTimeInterval(30 * 60), userInfo: nil) { _ in }
    }
}
