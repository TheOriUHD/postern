import Foundation
import Observation

/// One conversation list, paged from GET /api/v1/threads and kept current from the change feed.
/// Each (view, sort, order, filters, unit) is its own list: `query` says which. In message lists
/// (conversations off) rows are keyed by `rowKey` (the message) and the list is read again after
/// changes instead of being patched.
@MainActor
@Observable
public final class ThreadListStore {
    public let query: ThreadQuery
    public private(set) var threads: [ThreadSummary] = []
    public private(set) var hasMore = false
    public private(set) var isLoading = false
    public private(set) var isLoadingMore = false
    public private(set) var error: String?
    /// True once the first page has arrived (distinguishes "empty" from "not loaded yet").
    public private(set) var loaded = false

    @ObservationIgnored private let store: MailStore
    @ObservationIgnored private var nextCursor: String?
    @ObservationIgnored private var observer: UUID?
    @ObservationIgnored private var refreshTask: Task<Void, Never>?
    @ObservationIgnored private var requestID = 0
    @ObservationIgnored private var latestLoad = 0
    @ObservationIgnored private var lastReplacement = 0
    /// Inbox removals belong to the reads they interrupted. Later reads can restore rows.
    @ObservationIgnored private var removalsByRequest: [Int: Set<ID>] = [:]

    public static let pageSize = 50

    /// `previous` is the list this one takes the place of. When only the quick filters differ, its
    /// rows that pass the new filters stay on screen until the first page arrives, so switching a
    /// filter narrows the list instead of blinking through an empty one.
    public init(store: MailStore, query: ThreadQuery, replacing previous: ThreadListStore? = nil) {
        self.store = store
        self.query = query
        if let previous {
            var same = previous.query
            same.filters = query.filters
            if same == query {
                threads = previous.threads.filter { t in query.filters.allSatisfy { $0.matches(t) ?? true } }
            }
        }
        observer = store.observeThreads { [weak self] e in self?.handle(e) }
    }

    /// Stops following the change feed (call when the list goes away).
    public func close() {
        if let observer { store.unobserve(observer) }
        observer = nil
        refreshTask?.cancel()
    }

    public func load() async {
        guard observer != nil, !Task.isCancelled else { return }
        let request = beginRead()
        latestLoad = request
        isLoading = true
        defer {
            removalsByRequest[request] = nil
            if request == latestLoad { isLoading = false }
        }
        do {
            let page = try await store.api.threads(query, limit: Self.pageSize)
            guard canReplace(with: request) else { return }
            replace(with: page, request: request)
        } catch is CancellationError {
        } catch {
            guard canReplace(with: request) else { return }
            // Rows kept from the previous filter aren't this list.
            if !loaded { threads = [] }
            self.error = error.localizedDescription
            loaded = true
        }
    }

    public func loadMore() async {
        // Coalesce repeated scroll events, but retry if a refresh displaces this page.
        // The same rows can stay visible without another onAppear.
        guard !isLoading, !isLoadingMore else { return }
        await loadPages(maxPages: 1)
    }

    private enum PageResult { case advanced, superseded, stopped }

    private func loadNextPage() async -> PageResult {
        guard let cursor = nextCursor, !isLoadingMore, !isLoading,
              observer != nil, !Task.isCancelled else { return .stopped }
        let request = beginRead()
        let replacement = lastReplacement
        isLoadingMore = true
        defer {
            removalsByRequest[request] = nil
            isLoadingMore = false
        }
        do {
            let page = try await store.api.threads(query, cursor: cursor, limit: Self.pageSize)
            guard observer != nil, !Task.isCancelled else { return .stopped }
            guard request >= latestLoad, replacement == lastReplacement else { return .superseded }
            let rows = rowsAfterRemovals(page.threads, request: request)
            let known = Set(threads.map(\.rowKey))
            threads.append(contentsOf: listed(rows).filter { !known.contains($0.rowKey) })
            remember(rows)
            nextCursor = page.nextCursor
            hasMore = page.nextCursor != nil
            return nextCursor == cursor ? .stopped : .advanced
        } catch {
            // The next scroll to the end tries again.
            return .stopped
        }
    }

    /// Loads pages until `done` says so, the list ends or `maxPages` are in; stops when a page
    /// fails (Select the First n, Select All).
    public func loadPages(until done: () -> Bool = { false }, maxPages: Int) async {
        var pages = 0, retries = 0
        while observer != nil, !Task.isCancelled, !done(), hasMore, pages < maxPages {
            if isLoading || isLoadingMore {
                try? await Task.sleep(for: .milliseconds(100))
                continue
            }
            switch await loadNextPage() {
            case .advanced:
                pages += 1
                retries = 0
            case .superseded:
                // A refresh can replace the list but keep the same cursor. Retry that page
                // without counting it, and bound retries if the mailbox keeps changing.
                guard retries < 3 else { return }
                retries += 1
            case .stopped:
                return
            }
        }
    }

    /// A device check queues work. Read the list again as each mailbox finishes, even
    /// when the live connection hasn't resumed. A check can span several sync pages.
    /// Returns false if a mailbox is still working when the wait ends.
    public func checkForNewMail(wait: Duration = .seconds(12)) async throws -> Bool {
        let api = store.api
        try Task.checkCancellation()
        var pending = Set(try await api.startMailCheck(mailbox: query.mailbox))
        let deadline = ContinuousClock.now + wait
        var delay = Duration.milliseconds(250)
        while !pending.isEmpty && ContinuousClock.now < deadline {
            try await Task.sleep(until: min(deadline, .now + delay), clock: .continuous)
            guard observer != nil else { throw CancellationError() }
            delay = min(delay * 2, .seconds(1))
            let now = try await api.mailboxesFull()
            let count = pending.count
            pending.formIntersection(now.filter(\.checkPending).map(\.id))
            if pending.count < count && !pending.isEmpty {
                await store.pull()
                await refresh()
            }
        }
        try Task.checkCancellation()
        await store.pull()
        await refresh()
        return pending.isEmpty
    }

    /// Re-reads as many threads as are loaded (up to 200), keeping the place in the list.
    public func refresh() async {
        guard observer != nil, !Task.isCancelled else { return }
        let limit = min(200, max(Self.pageSize, threads.count))
        let request = beginRead()
        defer { removalsByRequest[request] = nil }
        guard let page = try? await store.api.threads(query, limit: limit), canReplace(with: request) else { return }
        replace(with: page, request: request)
    }

    private func beginRead() -> Int {
        requestID += 1
        if query.view == "inbox" { removalsByRequest[requestID] = [] }
        return requestID
    }

    private func canReplace(with request: Int) -> Bool {
        observer != nil && !Task.isCancelled && request >= latestLoad && request > lastReplacement
    }

    private func replace(with page: ThreadPage, request: Int) {
        lastReplacement = request
        let rows = rowsAfterRemovals(page.threads, request: request)
        threads = listed(rows)
        remember(rows)
        nextCursor = page.nextCursor
        hasMore = page.nextCursor != nil
        error = nil
        loaded = true
    }

    private func rowsAfterRemovals(_ rows: [ThreadSummary], request: Int) -> [ThreadSummary] {
        guard let removed = removalsByRequest[request], !removed.isEmpty else { return rows }
        return rows.filter { !removed.contains($0.rowKey) && !removed.contains($0.id) }
    }

    private func recordRemoval(_ ids: Set<ID>) {
        for request in removalsByRequest.keys {
            removalsByRequest[request]?.formUnion(ids)
        }
    }

    private func listed(_ rows: [ThreadSummary]) -> [ThreadSummary] {
        rows.map { $0.listed(in: query.view) }
    }

    /// True for a message list (conversations off).
    public var isMessageList: Bool { query.messageRows }

    /// Message rows carry their own counts and folders: they only tell the store about
    /// conversations it hasn't seen (the "before" for undo of conversation-wide actions).
    private func remember(_ rows: [ThreadSummary]) {
        if isMessageList {
            store.remember(rows.filter { store.cachedThread($0.id) == nil })
        } else {
            store.remember(rows)
        }
    }

    /// Drops rows from the list at once (Archive, Trash); the feed confirms. `ids` are row keys
    /// or conversation ids (a conversation id takes all of its message rows).
    public func remove(_ ids: Set<ID>) {
        recordRemoval(ids)
        threads.removeAll { ids.contains($0.rowKey) || ids.contains($0.id) }
    }

    /// Applies a local change before the feed confirms it (row keys or conversation ids).
    public func update(_ ids: Set<ID>, _ change: (inout ThreadSummary) -> Void) {
        for i in threads.indices where ids.contains(threads[i].rowKey) || ids.contains(threads[i].id) { change(&threads[i]) }
    }

    /// The row with this key.
    public func row(_ key: ID) -> ThreadSummary? { threads.first { $0.rowKey == key } }

    /// Reads the list again shortly (after changes a message list can't patch itself).
    public func refreshSoon() { scheduleRefresh() }

    private func handle(_ e: MailStore.ThreadEvent) {
        if isMessageList {
            // Conversation-wide state shows on every message row at once; the rest comes with
            // reading the list again.
            switch e {
            case .upsert(let t):
                guard threads.contains(where: { $0.id == t.id }) || query.view != "search" else { return }
                for i in threads.indices where threads[i].id == t.id {
                    threads[i].pinned = t.pinned
                    threads[i].muted = t.muted
                    threads[i].tagIds = t.tagIds
                    threads[i].snoozedUntil = t.snoozedUntil
                    threads[i].followUpAt = t.followUpAt
                }
                scheduleRefresh()
            case .delete(let id):
                recordRemoval([id])
                threads.removeAll { $0.id == id }
            case .invalidate:
                scheduleRefresh()
            }
            return
        }
        switch e {
        case .upsert(let update):
            let t = update.listed(in: query.view)
            let mayContain = query.mayContain(t, folders: store.folderIndex)
            if !mayContain { recordRemoval([t.id]) }
            if let i = threads.firstIndex(where: { $0.id == t.id }) {
                if mayContain {
                    let old = threads[i]
                    var moved = old.sortKey != t.sortKey || old.pinned != t.pinned
                    switch query.effectiveSort {
                    case .date: break
                    case .from: moved = moved || ListOrdering.senderKey(old) != ListOrdering.senderKey(t)
                    case .subject: moved = moved || ListOrdering.subjectKey(old) != ListOrdering.subjectKey(t)
                    case .size: moved = moved || old.size != t.size
                    }
                    threads[i] = t
                    if moved { scheduleRefresh() }
                } else {
                    threads.remove(at: i)
                }
            } else if query.view != "search", mayContain {
                scheduleRefresh()
            }
        case .delete(let id):
            recordRemoval([id])
            threads.removeAll { $0.id == id }
        case .invalidate:
            scheduleRefresh()
        }
    }

    private func scheduleRefresh() {
        refreshTask?.cancel()
        refreshTask = Task { [weak self] in
            try? await Task.sleep(for: .milliseconds(250))
            guard !Task.isCancelled else { return }
            await self?.refresh()
        }
    }
}
