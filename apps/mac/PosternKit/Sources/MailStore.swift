import Foundation
import Observation
import os

/// Everything one signed-in Mac knows about the account: mailboxes, folders, Spaces, tags,
/// settings and counts, kept current from the engine's change feed (GET /sync/bootstrap,
/// then /sync/changes whenever the WebSocket says the log advanced).
@MainActor
@Observable
public final class MailStore {
    public enum Connection: Sendable, Equatable { case connecting, online, offline }

    public enum ThreadEvent: Sendable {
        case upsert(ThreadSummary)
        case delete(ID)
        /// Thread lists may be stale (invalidate change, reconnect, re-bootstrap): reload them.
        case invalidate
    }

    public let api: APIClient
    public internal(set) var hub: HubInfo?
    public private(set) var user: User?
    public private(set) var device: Device?
    public private(set) var settings: AccountSettings = .defaults {
        didSet { onAccountSettings?(settings) }
    }
    public private(set) var mailboxes: [Mailbox] = []
    public private(set) var folders: [Folder] = []
    public private(set) var spaces: [Space] = []
    public private(set) var tags: [Tag] = []
    public private(set) var counts: Counts = .empty
    /// Inbox unread per Space (GET /counts?space=).
    public private(set) var spaceUnread: [ID: Int] = [:]
    public private(set) var identities: [Identity] = []
    /// The signature library, in its order (capability "signatureLibrary").
    public private(set) var signatureLibrary: [LibrarySignature] = []
    /// The drafts to show: not the ones just deleted, whose Undo is still offered.
    public var drafts: [Draft] { deletingDrafts.isEmpty ? allDrafts : allDrafts.filter { !deletingDrafts.contains($0.id) } }
    private var allDrafts: [Draft] = []
    private var deletingDrafts: Set<ID> = []
    @ObservationIgnored private var draftDeletions: [ID: DraftDeletion] = [:]
    public private(set) var outbox: [OutboxItem] = []
    public private(set) var splits: [Split] = []
    public private(set) var templates: [MailTemplate] = []
    public private(set) var folderIndex = FolderIndex([])
    public private(set) var connection: Connection = .connecting
    /// Engine mode: whether the engine reaches its Hub right now.
    public private(set) var hubOnline = true
    /// The Hub said it is restarting: a short loss of it is that, not an outage. Cleared once
    /// it is back, or after half a minute.
    public private(set) var hubRestarting = false
    @ObservationIgnored private var restartTimeout: Task<Void, Never>?

    /// The restart is on screen: announced, and the Hub is away right now.
    public var isUpdatingHub: Bool { hubRestarting && (connection != .online || !hubOnline) }

    private func setHubRestarting(_ on: Bool) {
        restartTimeout?.cancel()
        hubRestarting = on
        guard on else { return }
        restartTimeout = Task { [weak self] in
            try? await Task.sleep(for: .seconds(30))
            if !Task.isCancelled { self?.hubRestarting = false }
        }
    }
    public private(set) var pendingChanges = 0
    public private(set) var loaded = false
    /// Zero-access: the Hub keeps this account's data locked and this device can't open it by
    /// itself. The app asks for the encryption password (AppSession.unlock).
    public private(set) var locked = false
    /// The user put the unlock prompt off ("Not Now"); the sidebar still says the mail is locked.
    public var unlockPromptHidden = false
    /// Whether this device holds the account key: then the engine unlocks a locked Hub by itself
    /// and a 423 is no reason to ask.
    @ObservationIgnored public var holdsAccountKey = false

    /// Called when the engine reports that this device's session was revoked.
    public var onSessionRevoked: (@MainActor () -> Void)?
    /// The account settings arrived or changed (bootstrap, sync from any device).
    @ObservationIgnored public var onAccountSettings: (@MainActor (AccountSettings) -> Void)?
    /// Called for notifications the engine relays (new mail, follow-ups, failed sends).
    public var onNotification: (@MainActor (MailNotification) -> Void)?
    /// Called when another device asks to sign in with a "Connect a device" code.
    /// The sign-in requests nobody has answered yet: a question for any other one closes.
    public var onPairingOpen: (@MainActor ([ID]) -> Void)?
    public var onPairingRequest: (@MainActor (DevicesPairingRequest) -> Void)?
    /// This Mac's own settings (notifications, sound): GET /settings `device`.
    public private(set) var deviceSettings: SettingsDevice = .defaults
    /// False while `deviceSettings` is still the built-in default rather than the Hub's answer.
    public private(set) var deviceSettingsLoaded = false

    @ObservationIgnored private var cursor: Int64 = 0
    @ObservationIgnored private var live: LiveUpdates?
    @ObservationIgnored private var pulling = false
    @ObservationIgnored private var pullAgain = false
    @ObservationIgnored private var countsTask: Task<Void, Never>?
    @ObservationIgnored private var observers: [UUID: @MainActor (ThreadEvent) -> Void] = [:]
    @ObservationIgnored private var wasOnline = false
    /// The last known summary of every thread a list or conversation has shown: the "before"
    /// state for optimistic updates and undo.
    @ObservationIgnored private var threadCache: [ID: ThreadSummary] = [:]
    private static let log = Logger(subsystem: "app.postern", category: "store")

    /// False for the demo, which has no server to listen to.
    @ObservationIgnored private let listens: Bool

    @ObservationIgnored private var lockObserver: (any NSObjectProtocol)?

    public init(api: APIClient, listens: Bool = true) {
        self.api = api
        self.listens = listens
        lockObserver = NotificationCenter.default.addObserver(forName: .posternAccountLocked, object: api, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated { self?.noteLocked(fromHub: true) }
        }
    }

    // MARK: Zero-access

    /// The Hub (a 423) or the engine says the account is locked.
    public func noteLocked(fromHub: Bool = false) {
        // With the key the engine is unlocking already; it says so if it can't.
        if fromHub, holdsAccountKey { return }
        if !locked {
            locked = true
            unlockPromptHidden = false
        }
    }

    /// Unlocked (by this device or another): everything that failed meanwhile loads again.
    public func noteUnlocked() {
        guard locked else { return }
        locked = false
        unlockPromptHidden = false
        emit(.invalidate)
        scheduleCounts()
        Task { await pull() }
    }

    // MARK: Lifecycle

    /// Reads the bootstrap and starts live updates.
    public func load() async throws {
        try await bootstrap()
        loaded = true
        if let doc = try? await api.settingsDocument() {
            noteDeviceSettings(doc.device)
            await reportTimeZone(doc.account)
        }
        await refreshCounts()
        if listens { startLive() } else { connection = .online }
    }

    /// Quiet hours and rule times are in the user's time zone: tells the Hub where this device
    /// is when the account says otherwise. A failure is retried at the next start.
    func reportTimeZone(_ account: SettingsAccount, zone: String = TimeZone.current.identifier) async {
        guard !zone.isEmpty, account.timeZone != zone else { return }
        _ = try? await api.updateSettings(.account(.timeZone, .of(zone)))
    }

    /// Back in front: a live connection that dropped meanwhile tries again now, not after its backoff
    /// (up to 30 s, grown while the engine was away).
    public func reconnectIfNeeded() {
        if connection != .online { live?.reconnectNow() }
    }

    public func stop() {
        live?.stop()
        live = nil
        countsTask?.cancel()
        if let lockObserver { NotificationCenter.default.removeObserver(lockObserver) }
        lockObserver = nil
    }

    private func bootstrap() async throws {
        let b = try await api.bootstrap()
        cursor = b.cursor
        hub = b.hub
        user = b.user
        device = b.device
        settings = b.settings.account
        mailboxes = b.mailboxes.sorted(by: Self.mailboxOrder)
        folders = b.folders
        folderIndex = FolderIndex(b.folders)
        identities = b.identities.sorted { $0.sortOrder < $1.sortOrder }
        allDrafts = b.drafts
        outbox = b.outbox
        splits = b.splits.sorted { $0.sortOrder < $1.sortOrder }
        templates = b.templates.sorted { $0.sortOrder < $1.sortOrder }
        signatureLibrary = b.signatures.sorted { $0.sortOrder < $1.sortOrder }
        spaces = b.spaces.sorted { $0.sortOrder < $1.sortOrder }
        tags = b.tags.sorted { $0.sortOrder < $1.sortOrder }
        if let online = b.hub.hubOnline { hubOnline = online }
    }

    private func startLive() {
        guard let token = api.token else { return }
        let live = LiveUpdates(baseURL: api.baseURL, token: token, edgeHeaders: api.edgeHeaders) { [weak self] event in
            await self?.handle(event)
        }
        self.live = live
        live.start()
    }

    private func handle(_ event: LiveUpdates.Event) async {
        switch event {
        case .connected:
            if connection != .online { setHubRestarting(false) }
            connection = .online
            if wasOnline { emit(.invalidate) } // missed hints while away
            wasOnline = true
        case .disconnected:
            connection = .offline
        case .message(let m):
            switch m {
            case .hello(let c, _, let isLocked):
                if isLocked { noteLocked() }
                if c != cursor { await pull() }
            case .changes(let c):
                if c != cursor { await pull() }
            case .accountLocked:
                noteLocked()
            case .accountUnlocked:
                noteUnlocked()
            case .hubUpdating(let on):
                setHubRestarting(on)
            case .engineStatus(let online, let pending):
                if online, !hubOnline { setHubRestarting(false) }
                hubOnline = online
                pendingChanges = pending
            case .sessionRevoked:
                onSessionRevoked?()
            case .notification(let n):
                onNotification?(n)
            case .pairingRequest(let r):
                onPairingRequest?(r)
            case .pairingOpen(let ids):
                onPairingOpen?(ids)
            case .error(let code, _) where code == "unauthorized":
                onSessionRevoked?()
            default:
                break
            }
        }
    }

    // MARK: Change feed

    /// Reads /sync/changes from the cursor until caught up. Concurrent calls coalesce.
    public func pull() async {
        if pulling {
            pullAgain = true
            return
        }
        pulling = true
        defer { pulling = false }
        repeat {
            pullAgain = false
            do {
                var more = true
                while more {
                    let page = try await api.changes(after: cursor)
                    apply(page.changes)
                    cursor = page.cursor
                    more = page.hasMore
                }
            } catch let e as APIError where e.status == 410 {
                // Cursor too old: start over from a fresh bootstrap.
                Self.log.info("change cursor expired; re-bootstrapping")
                try? await bootstrap()
                emit(.invalidate)
                scheduleCounts()
            } catch {
                Self.log.error("pull failed: \(error.localizedDescription, privacy: .public)")
            }
        } while pullAgain
    }

    func apply(_ changes: [Change]) {
        var touchedMail = false
        for ch in changes {
            switch (ch.entity, ch.payload) {
            case ("mailbox", .mailbox(let m)):
                upsert(&mailboxes, m)
                mailboxes.sort(by: Self.mailboxOrder)
            case ("mailbox", _) where ch.isDelete:
                mailboxes.removeAll { $0.id == ch.id }
                touchedMail = true
            case ("folder", .folder(let f)):
                upsert(&folders, f)
                folderIndex = FolderIndex(folders)
                touchedMail = true
            case ("folder", _) where ch.isDelete:
                forgetFolders([ch.id])
            case ("identity", .identity(let i)):
                upsert(&identities, i)
                identities.sort { $0.sortOrder < $1.sortOrder }
            case ("identity", _) where ch.isDelete:
                identities.removeAll { $0.id == ch.id }
            case ("draft", .draft(let d)):
                upsert(&allDrafts, d)
            case ("draft", _) where ch.isDelete:
                allDrafts.removeAll { $0.id == ch.id }
            case ("outbox", .outbox(let o)):
                upsert(&outbox, o)
            case ("outbox", _) where ch.isDelete:
                outbox.removeAll { $0.id == ch.id }
            case ("split", .split(let sp)):
                upsert(&splits, sp)
                splits.sort { $0.sortOrder < $1.sortOrder }
            case ("split", _) where ch.isDelete:
                splits.removeAll { $0.id == ch.id }
            case ("signature", .signature(let sg)):
                upsert(&signatureLibrary, sg)
                signatureLibrary.sort { $0.sortOrder < $1.sortOrder }
            case ("signature", _) where ch.isDelete:
                signatureLibrary.removeAll { $0.id == ch.id }
            case ("template", .template(let t)):
                upsert(&templates, t)
                templates.sort { $0.sortOrder < $1.sortOrder }
            case ("template", _) where ch.isDelete:
                templates.removeAll { $0.id == ch.id }
            case ("space", .space(let s)):
                upsert(&spaces, s)
                spaces.sort { $0.sortOrder < $1.sortOrder }
            case ("space", _) where ch.isDelete:
                spaces.removeAll { $0.id == ch.id }
            case ("tag", .tag(let t)):
                upsert(&tags, t)
                tags.sort { $0.sortOrder < $1.sortOrder }
            case ("tag", _) where ch.isDelete:
                tags.removeAll { $0.id == ch.id }
            case ("thread", .thread(let t)):
                threadCache[t.id] = t
                emit(.upsert(t))
                touchedMail = true
            case ("thread", _) where ch.isDelete:
                emit(.delete(ch.id))
                touchedMail = true
            case ("settings", .settings(let s)):
                settings = s
            case (_, .invalidate(let what, _)):
                if what == "threads" { emit(.invalidate) }
                touchedMail = true
            default:
                break
            }
        }
        if touchedMail { scheduleCounts() }
    }

    private func upsert<T: Identifiable>(_ list: inout [T], _ item: T) where T.ID == ID {
        if let i = list.firstIndex(where: { $0.id == item.id }) { list[i] = item } else { list.append(item) }
    }

    // MARK: Saved searches

    /// Inbox sections (splits not placed in the sidebar), in order.
    public var inboxSplits: [Split] { splits.filter { !$0.isSavedSearch } }

    /// Saved searches (splits placed in the sidebar), in order.
    public var savedSearches: [Split] { splits.filter(\.isSavedSearch) }

    /// A split the Hub just answered with (created, renamed, moved): shown before the feed brings it.
    public func noteSplit(_ split: Split) {
        upsert(&splits, split)
        splits.sort { $0.sortOrder < $1.sortOrder }
        scheduleCounts()
    }

    public func forgetSplit(_ id: ID) {
        splits.removeAll { $0.id == id }
    }

    static func mailboxOrder(_ a: Mailbox, _ b: Mailbox) -> Bool {
        a.sortOrder != b.sortOrder ? a.sortOrder < b.sortOrder : a.email < b.email
    }

    // MARK: Counts

    public func refreshCounts() async {
        if let c = try? await api.counts() { counts = c }
        var per: [ID: Int] = [:]
        for sp in spaces {
            if let c = try? await api.counts(space: sp.id) { per[sp.id] = c.unread(view: "inbox") }
        }
        spaceUnread = per
    }

    private func scheduleCounts() {
        countsTask?.cancel()
        countsTask = Task { [weak self] in
            try? await Task.sleep(for: .milliseconds(300))
            guard !Task.isCancelled else { return }
            await self?.refreshCounts()
        }
    }

    // MARK: Thread observers

    /// Thread lists and the open conversation subscribe to thread changes. Returns a token for `unobserve`.
    public func observeThreads(_ fn: @escaping @MainActor (ThreadEvent) -> Void) -> UUID {
        let id = UUID()
        observers[id] = fn
        return id
    }

    public func unobserve(_ id: UUID) {
        observers[id] = nil
    }

    private func emit(_ e: ThreadEvent) {
        for fn in observers.values { fn(e) }
    }

    // MARK: Commands

    /// Sends commands; the engine applies them at once and the feed brings the new state.
    @discardableResult
    public func run(_ commands: [MailCommand], ids: [String]? = nil, view: String? = nil) async throws -> CommandBatchResult {
        let result = try await api.run(commands, ids: ids, view: view)
        if let c = result.cursor, c > cursor { await pull() }
        scheduleCounts()
        return result
    }

    /// "trash" or "spam" when a list is one of them: commands from it move what is there.
    public func discardedRole(ofView view: String) -> String? {
        if view == "trash" || view == "spam" { return view }
        guard view.hasPrefix("folder:") else { return nil }
        switch folderIndex.role(String(view.dropFirst(7))) {
        case .trash: return "trash"
        case .spam: return "spam"
        default: return nil
        }
    }

    /// Keeps the latest summaries a list or conversation has seen (the "before" for undo).
    public func remember(_ threads: [ThreadSummary]) {
        for t in threads { threadCache[t.id] = t }
    }

    public func cachedThread(_ id: ID) -> ThreadSummary? { threadCache[id] }

    /// Shows the commands' effect in every list and conversation at once, sends them, and
    /// returns the commands that undo them (nil when they cannot be undone). On failure the
    /// lists reload and the error is thrown.
    @discardableResult
    public func perform(_ commands: [MailCommand]) async throws -> [MailCommand]? {
        let ids = APIClient.commandIds(commands.count)
        let inverse = inverse(for: commands, ids: ids)
        applyOptimistic(commands)
        do {
            try await run(commands, ids: ids)
        } catch {
            emit(.invalidate)
            throw error
        }
        return inverse
    }

    /// The commands that undo `commands`, from the current known state (nil: not undoable).
    /// Later commands are undone first.
    /// `ids`: the ids the commands will be sent with. A Hub with "commandRestore" takes them
    /// back exactly; an older one (or no ids) gets the inverse commands.
    public func inverse(for commands: [MailCommand], ids: [String] = []) -> [MailCommand]? {
        let before = Array(threadCache.values)
        var out: [[MailCommand]] = []
        for (i, c) in commands.enumerated() {
            // Redo of a restore: the command it took back.
            if case .restore(let id, _, _) = c {
                guard let original = restored[id] else { return nil }
                out.append([original])
                continue
            }
            if has("commandRestore"), i < ids.count, let inv = restoring(c, id: ids[i]) {
                out.append(inv)
                continue
            }
            guard let inv = Inverse.of(c, before: before, folders: folderIndex) else { return nil }
            out.append(inv)
        }
        return out.reversed().flatMap { $0 }
    }

    /// The commands each restore on an undo stack takes back.
    @ObservationIgnored private var restored: [String: MailCommand] = [:]

    private func restoring(_ c: MailCommand, id: String) -> [MailCommand]? {
        var screenedOut = false
        if case .senderScreen(_, "block") = c { screenedOut = true }
        guard c.isRestorable || screenedOut else { return nil }
        var read = false
        if case .markRead = c { read = true }
        if case .messageMarkRead = c { read = true }
        restored[id] = c
        let restore = MailCommand.restore(commandId: id, before: c.threadIds.compactMap { threadCache[$0] }, read: read)
        switch c {
        case .mute(let t, true): return [.mute(threadIds: t, muted: false), restore]
        case .senderScreen(let e, _): return [.senderScreen(email: e, decision: "allow"), .senderBlock(email: e, blocked: false), restore]
        default: return [restore]
        }
    }

    // MARK: VIP senders

    /// Whether an address is a VIP, as far as this device has asked (lowercased address). A
    /// conversation's isVip says only that one of its people is a VIP; the per-message menus
    /// need the sender's own flag.
    public private(set) var senderVIP: [String: Bool] = [:]

    /// The sender's own VIP flag; nil until it was looked up.
    public func isVIP(_ email: String) -> Bool? { senderVIP[email.lowercased()] }

    /// Looks the sender up once (GET /contacts). No contact: not a VIP. Offline: asked again
    /// next time.
    public func loadVIP(_ email: String) async {
        let key = email.lowercased()
        guard !key.isEmpty, senderVIP[key] == nil else { return }
        guard let found = try? await api.contacts(matching: email, limit: 5) else { return }
        senderVIP[key] = found.first { $0.emails.contains { $0.caseInsensitiveCompare(email) == .orderedSame } }?.vip ?? false
    }

    /// Risk levels taken off by "This is safe", for its Undo.
    @ObservationIgnored private var clearedRisk: [ID: RiskLevel] = [:]

    /// The AI service of the account is set up (a key or a local address).
    public private(set) var aiProviderReady = false

    /// "Check with AI" is offered: the Hub has it, AI is on and a provider is set up.
    public var canCheckWithAI: Bool { has("aiScreening") && settings.aiEnabled && aiProviderReady }

    public func refreshAIProvider() async {
        guard has("aiScreening"), settings.aiEnabled else { return }
        if let c = try? await api.aiConfig() { noteAIConfig(c) }
    }

    /// The AI settings were loaded or saved.
    public func noteAIConfig(_ c: SettingsAIConfig) { aiProviderReady = c.ready }

    /// Shows what the commands will do in every list and conversation, before sending them.
    public func applyOptimistic(_ commands: [MailCommand]) {
        for c in commands {
            if case .senderVIP(let email, let vip) = c { senderVIP[email.lowercased()] = vip }
            for id in c.threadIds {
                guard var t = threadCache[id] else { continue }
                if case .markSafe(_, let safe) = c {
                    if safe { if let r = t.risk { clearedRisk[id] = r } } else { t.risk = clearedRisk[id] ?? t.risk }
                }
                if let next = Optimistic.apply(c, to: t, folders: folderIndex) {
                    threadCache[id] = next
                    emit(.upsert(next))
                } else {
                    threadCache[id] = nil
                    emit(.delete(id))
                }
            }
        }
        scheduleCounts()
    }

    /// Changes account settings from a mail window (list order, quick list options): shown at
    /// once (`apply`), then sent to the Hub; put back and thrown when the Hub refuses.
    public func updateAccount(_ patch: SettingsPatch, apply: (inout AccountSettings) -> Void) async throws {
        let before = settings
        var next = settings
        apply(&next)
        settings = next
        do {
            _ = try await api.updateSettings(patch)
        } catch {
            settings = before
            throw error
        }
    }

    /// Whether the Hub has a capability ("listPower", …).
    public func has(_ capability: String) -> Bool { hub?.has(capability) ?? false }

    /// The Settings window changed this Mac's settings.
    public func noteDeviceSettings(_ d: SettingsDevice) {
        deviceSettings = d
        deviceSettingsLoaded = true
    }

    /// The thread a notification should open on this device: the Message-ID lookup finds this
    /// engine's own thread, waiting up to `wait` for it to sync; the notification's threadId is
    /// the fallback (packages/core resolveNotificationThread).
    public func resolveThread(threadId: ID?, messageIdHeader: String?, wait: Duration = .seconds(4),
                              onWait: (() -> Void)? = nil) async -> ID? {
        guard let header = messageIdHeader, !header.isEmpty else { return threadId }
        let deadline = ContinuousClock.now + wait
        let tick = Duration.milliseconds(500)
        var delay = tick
        var changed = false
        var waiting = false
        let observer = observeThreads { _ in changed = true }
        defer { unobserve(observer) }
        while !Task.isCancelled {
            changed = false
            do {
                return try await api.lookupThread(messageIdHeader: header) ?? threadId
            } catch is CancellationError {
                return nil
            } catch let error as APIError {
                switch error {
                case .transport, .server(404, _, _): break
                case .server(let status, _, _) where (500...599).contains(status) && status != 501: break
                default: return threadId
                }
            } catch {
                return threadId
            }
            guard !Task.isCancelled else { return nil }
            guard ContinuousClock.now < deadline else { return threadId }
            if !waiting {
                waiting = true
                onWait?()
            }
            // A lookup miss wakes every mailbox. Back off during long waits, but check
            // promptly when the feed reports a change. The feed may be offline on resume.
            let next = min(ContinuousClock.now + delay, deadline)
            repeat {
                do { try await Task.sleep(until: min(next, .now + tick), clock: .continuous) }
                catch { return nil }
            } while !changed && ContinuousClock.now < next
            if wait > .seconds(4) { delay = min(delay + tick, .seconds(4)) }
        }
        return nil
    }

    // MARK: Drafts and outbox

    public func noteDraft(_ d: Draft) { upsert(&allDrafts, d) }
    public func forgetDraft(_ id: ID) { allDrafts.removeAll { $0.id == id } }
    // MARK: Deleting a draft, with an Undo

    private struct DraftDeletion {
        var timer: Task<Void, Never>
        let failed: @MainActor (Error) -> Void
    }

    /// Takes the draft off the list at once and deletes it when the Undo is over, or when
    /// `flushDraftDeletions` runs (the app leaves). A delete that fails brings it back and says so.
    public func deleteDraft(_ id: ID, after delay: Duration = .seconds(6), failed: @escaping @MainActor (Error) -> Void) {
        draftDeletions[id]?.timer.cancel()
        deletingDrafts.insert(id)
        let timer = Task { [weak self] in
            try? await Task.sleep(for: delay)
            guard !Task.isCancelled else { return }
            await self?.finishDraftDeletion(id)
        }
        draftDeletions[id] = DraftDeletion(timer: timer, failed: failed)
    }

    /// Undo: the draft is back.
    public func keepDraft(_ id: ID) {
        guard let pending = draftDeletions.removeValue(forKey: id) else { return }
        pending.timer.cancel()
        deletingDrafts.remove(id)
    }

    public var hasDraftDeletions: Bool { !draftDeletions.isEmpty }

    public func flushDraftDeletions() async {
        for id in Array(draftDeletions.keys) {
            draftDeletions[id]?.timer.cancel()
            await finishDraftDeletion(id)
        }
    }

    private func finishDraftDeletion(_ id: ID) async {
        // Taken out first: an Undo from now on comes too late and changes nothing.
        // Its timer is not cancelled here: this may be running in it, and the request would go with it.
        guard let pending = draftDeletions.removeValue(forKey: id) else { return }
        do {
            try await api.deleteDraft(id)
            forgetDraft(id)
        } catch let e as APIError where e.isNotFound {
            forgetDraft(id)
        } catch {
            pending.failed(error)
        }
        deletingDrafts.remove(id)
    }

    public func noteOutbox(_ o: OutboxItem) { upsert(&outbox, o) }

    public func refreshDrafts() async {
        if let d = try? await api.drafts() { allDrafts = d }
    }

    public func refreshOutbox() async {
        if let o = try? await api.outbox() { outbox = o }
    }

    /// Scheduled and failed sends the user should see (not the ones inside the undo window).
    public var pendingOutbox: [OutboxItem] {
        outbox.filter { ($0.status == .scheduled && !$0.isUndoWindow) || $0.status == .failed }
            .sorted { ($0.status == .failed ? 0 : 1, $0.sendAt) < ($1.status == .failed ? 0 : 1, $1.sendAt) }
    }

    public func identity(_ id: ID?) -> Identity? { id.flatMap { i in identities.first { $0.id == i } } }

    /// The identity new mail starts from: the default of the first mailbox, else the first one.
    public var defaultIdentity: Identity? {
        for mb in mailboxes {
            if let i = identities.first(where: { $0.mailboxId == mb.id && $0.isDefault }) { return i }
        }
        return identities.first
    }

    public func addTag(_ tag: Tag) {
        upsert(&tags, tag)
        tags.sort { $0.sortOrder < $1.sortOrder }
    }

    // MARK: Folders

    /// Folders that went away (deleted, or renamed on IMAP where the id follows the name), so a
    /// window showing one can find where it went (FolderModel.follow).
    public private(set) var goneFolders: [ID: Folder] = [:]
    /// The last rename or move made from this device: the folder on screen follows it.
    public private(set) var lastFolderRename: FolderRename?

    /// A folder the Hub just returned (created, renamed, moved, prefs).
    public func noteFolder(_ f: Folder) {
        goneFolders[f.id] = nil
        upsert(&folders, f)
        folderIndex = FolderIndex(folders)
    }

    /// Folders that no longer exist.
    public func forgetFolders(_ ids: some Sequence<ID>) {
        let gone = Set(ids)
        guard !gone.isEmpty else { return }
        for f in folders where gone.contains(f.id) { goneFolders[f.id] = f }
        folders.removeAll { gone.contains($0.id) }
        folderIndex = FolderIndex(folders)
    }

    public func noteFolderRename(_ r: FolderRename) { lastFolderRename = r }

    // MARK: Lookups

    public func mailbox(_ id: ID) -> Mailbox? { mailboxes.first { $0.id == id } }
    public func folder(_ id: ID) -> Folder? { folders.first { $0.id == id } }
    public func space(_ id: ID) -> Space? { spaces.first { $0.id == id } }
    public func tag(_ id: ID) -> Tag? { tags.first { $0.id == id } }

    /// Visible folders of one mailbox as an indented tree (role folders first, then by name).
    public func folderTree(mailbox: ID) -> [(folder: Folder, depth: Int)] {
        let own = folders.filter { $0.mailboxId == mailbox && !$0.hidden }
        return FolderTree.build(own)
    }
}

public enum FolderTree {
    static let roleOrder: [FolderRole] = [.inbox, .starred, .important, .drafts, .sent, .archive, .all, .spam, .trash, .custom]

    /// Children under their parent; a folder whose parent is missing goes to the top level.
    public static func build(_ folders: [Folder]) -> [(folder: Folder, depth: Int)] {
        let ids = Set(folders.map(\.id))
        var byParent: [String: [Folder]] = [:]
        for f in folders {
            let key = f.parentId.flatMap { ids.contains($0) ? $0 : nil } ?? ""
            byParent[key, default: []].append(f)
        }
        func rank(_ f: Folder) -> Int { roleOrder.firstIndex(of: f.role) ?? roleOrder.count }
        var out: [(Folder, Int)] = []
        var seen = Set<ID>()
        func walk(_ parent: String, _ depth: Int) {
            guard let kids = byParent[parent] else { return }
            let sorted = kids.sorted {
                if rank($0) != rank($1) { return rank($0) < rank($1) }
                if $0.sortOrder != $1.sortOrder { return $0.sortOrder < $1.sortOrder }
                return $0.name.localizedStandardCompare($1.name) == .orderedAscending
            }
            for k in sorted where !seen.contains(k.id) {
                seen.insert(k.id)
                out.append((k, depth))
                walk(k.id, depth + 1)
            }
        }
        walk("", 0)
        for f in folders where !seen.contains(f.id) { out.append((f, 0)) }
        return out.map { (folder: $0.0, depth: $0.1) }
    }
}
