import Foundation
import Observation

/// One conversation list, paged from GET /api/v1/threads and kept current from the change feed.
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
    @ObservationIgnored private var generation = 0

    public static let pageSize = 50

    public init(store: MailStore, query: ThreadQuery) {
        self.store = store
        self.query = query
        observer = store.observeThreads { [weak self] e in self?.handle(e) }
    }

    /// Stops following the change feed (call when the list goes away).
    public func close() {
        if let observer { store.unobserve(observer) }
        observer = nil
        refreshTask?.cancel()
    }

    public func load() async {
        generation += 1
        let gen = generation
        isLoading = true
        defer { if gen == generation { isLoading = false } }
        do {
            let page = try await store.api.threads(query, limit: Self.pageSize)
            guard gen == generation else { return }
            threads = page.threads
            store.remember(page.threads)
            nextCursor = page.nextCursor
            hasMore = page.nextCursor != nil
            error = nil
            loaded = true
        } catch is CancellationError {
        } catch {
            guard gen == generation else { return }
            self.error = error.localizedDescription
            loaded = true
        }
    }

    public func loadMore() async {
        guard let cursor = nextCursor, !isLoadingMore, !isLoading else { return }
        let gen = generation
        isLoadingMore = true
        defer { isLoadingMore = false }
        do {
            let page = try await store.api.threads(query, cursor: cursor, limit: Self.pageSize)
            guard gen == generation else { return }
            let known = Set(threads.map(\.id))
            threads.append(contentsOf: page.threads.filter { !known.contains($0.id) })
            store.remember(page.threads)
            nextCursor = page.nextCursor
            hasMore = page.nextCursor != nil
        } catch {
            // The next scroll to the end tries again.
        }
    }

    /// Loads pages until `done` says so, the list ends or `maxPages` are in; stops when a page
    /// fails (Select the First n, Select All).
    public func loadPages(until done: () -> Bool = { false }, maxPages: Int) async {
        var pages = 0
        while !done(), hasMore, pages < maxPages {
            if isLoading || isLoadingMore {
                try? await Task.sleep(for: .milliseconds(100))
                continue
            }
            let before = threads.count
            await loadMore()
            pages += 1
            if threads.count == before { break }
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
        let limit = min(200, max(Self.pageSize, threads.count))
        let gen = generation
        guard let page = try? await store.api.threads(query, limit: limit), gen == generation else { return }
        threads = page.threads
        store.remember(page.threads)
        nextCursor = page.nextCursor
        hasMore = page.nextCursor != nil
        error = nil
        loaded = true
    }

    /// Drops threads from the list at once (Archive, Trash); the feed confirms.
    public func remove(_ ids: Set<ID>) {
        threads.removeAll { ids.contains($0.id) }
    }

    /// Applies a local change before the feed confirms it.
    public func update(_ ids: Set<ID>, _ change: (inout ThreadSummary) -> Void) {
        for i in threads.indices where ids.contains(threads[i].id) { change(&threads[i]) }
    }

    private func handle(_ e: MailStore.ThreadEvent) {
        switch e {
        case .upsert(let t):
            if let i = threads.firstIndex(where: { $0.id == t.id }) {
                if query.mayContain(t, folders: store.folderIndex) {
                    let moved = threads[i].sortKey != t.sortKey || threads[i].pinned != t.pinned
                    threads[i] = t
                    if moved { scheduleRefresh() }
                } else {
                    threads.remove(at: i)
                }
            } else if query.view != "search", query.mayContain(t, folders: store.folderIndex) {
                scheduleRefresh()
            }
        case .delete(let id):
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
