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
    public private(set) var hub: HubInfo?
    public private(set) var user: User?
    public private(set) var device: Device?
    public private(set) var settings: AccountSettings = .defaults
    public private(set) var mailboxes: [Mailbox] = []
    public private(set) var folders: [Folder] = []
    public private(set) var spaces: [Space] = []
    public private(set) var tags: [Tag] = []
    public private(set) var counts: Counts = .empty
    public private(set) var connection: Connection = .connecting
    /// Engine mode: whether the engine reaches its Hub right now.
    public private(set) var hubOnline = true
    public private(set) var pendingChanges = 0
    public private(set) var loaded = false

    /// Called when the engine reports that this device's session was revoked.
    public var onSessionRevoked: (@MainActor () -> Void)?

    @ObservationIgnored private var cursor: Int64 = 0
    @ObservationIgnored private var live: LiveUpdates?
    @ObservationIgnored private var pulling = false
    @ObservationIgnored private var pullAgain = false
    @ObservationIgnored private var countsTask: Task<Void, Never>?
    @ObservationIgnored private var observers: [UUID: @MainActor (ThreadEvent) -> Void] = [:]
    @ObservationIgnored private var wasOnline = false
    private static let log = Logger(subsystem: "app.postern", category: "store")

    public init(api: APIClient) {
        self.api = api
    }

    // MARK: Lifecycle

    /// Reads the bootstrap and starts live updates.
    public func load() async throws {
        try await bootstrap()
        loaded = true
        await refreshCounts()
        startLive()
    }

    public func stop() {
        live?.stop()
        live = nil
        countsTask?.cancel()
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
        spaces = b.spaces.sorted { $0.sortOrder < $1.sortOrder }
        tags = b.tags.sorted { $0.sortOrder < $1.sortOrder }
        if let online = b.hub.hubOnline { hubOnline = online }
    }

    private func startLive() {
        guard let token = api.token else { return }
        let live = LiveUpdates(baseURL: api.baseURL, token: token) { [weak self] event in
            await self?.handle(event)
        }
        self.live = live
        live.start()
    }

    private func handle(_ event: LiveUpdates.Event) async {
        switch event {
        case .connected:
            connection = .online
            if wasOnline { emit(.invalidate) } // missed hints while away
            wasOnline = true
        case .disconnected:
            connection = .offline
        case .message(let m):
            switch m {
            case .hello(let c, _), .changes(let c):
                if c != cursor { await pull() }
            case .engineStatus(let online, let pending):
                hubOnline = online
                pendingChanges = pending
            case .sessionRevoked:
                onSessionRevoked?()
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
                touchedMail = true
            case ("folder", _) where ch.isDelete:
                folders.removeAll { $0.id == ch.id }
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

    static func mailboxOrder(_ a: Mailbox, _ b: Mailbox) -> Bool {
        a.sortOrder != b.sortOrder ? a.sortOrder < b.sortOrder : a.email < b.email
    }

    // MARK: Counts

    public func refreshCounts() async {
        if let c = try? await api.counts() { counts = c }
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
    public func run(_ commands: [MailCommand]) async throws {
        let result = try await api.run(commands)
        if let c = result.cursor, c > cursor { await pull() }
        scheduleCounts()
    }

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
