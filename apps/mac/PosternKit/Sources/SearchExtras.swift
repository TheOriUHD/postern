import Foundation
import Observation

/// What a search shows besides the newest-first list: "Top results" (GET /search/top) above it
/// and, on request, "Search on server" (POST /search/server) below it. One per search; each
/// part only when the Hub has its capability.
@MainActor
@Observable
public final class SearchExtras {
    public enum ServerState: Equatable {
        case idle, searching
        case done(threads: [ThreadSummary], problems: [ServerSearchResult.MailboxStatus])
        case failed(String)

        public static func == (a: ServerState, b: ServerState) -> Bool {
            switch (a, b) {
            case (.idle, .idle), (.searching, .searching): true
            case let (.done(t1, p1), .done(t2, p2)): t1.map(\.id) == t2.map(\.id) && p1 == p2
            case let (.failed(x), .failed(y)): x == y
            default: false
            }
        }
    }

    public let query: ThreadQuery
    public private(set) var top: [ThreadSummary] = []
    public private(set) var server: ServerState = .idle

    @ObservationIgnored private let store: MailStore
    @ObservationIgnored private var observer: UUID?

    /// `query`: the search list's query (view "search").
    public init(store: MailStore, query: ThreadQuery) {
        self.store = store
        self.query = query
        observer = store.observeThreads { [weak self] e in self?.handle(e) }
    }

    public func close() {
        if let observer { store.unobserve(observer) }
        observer = nil
    }

    private var q: String { query.search ?? "" }

    public var offersTopResults: Bool { store.hub?.has("searchTop") == true && SearchQuery.hasFreeText(q) }
    public var offersServerSearch: Bool { store.hub?.has("searchServer") == true && !q.isEmpty }

    public func loadTop() async {
        guard offersTopResults else { top = []; return }
        let found = (try? await store.api.searchTop(q, space: query.space, mailbox: query.mailbox)) ?? []
        store.remember(found)
        top = found
    }

    public func searchServer() async {
        guard offersServerSearch, server != .searching else { return }
        server = .searching
        do {
            let r = try await store.api.searchServer(ServerSearchRequest(q: q, space: query.space, mailbox: query.mailbox))
            store.remember(r.threads)
            server = .done(threads: r.threads, problems: r.problems)
        } catch {
            server = .failed(error.localizedDescription)
        }
    }

    /// The server's threads that the list (and the top results) don't show already.
    public func serverOnly(excluding shown: [ThreadSummary]) -> [ThreadSummary] {
        guard case .done(let threads, _) = server else { return [] }
        let seen = Set(shown.map(\.id)).union(top.map(\.id))
        var out: [ThreadSummary] = []
        for t in threads where !seen.contains(t.id) && !out.contains(where: { $0.id == t.id }) { out.append(t) }
        return out
    }

    /// Keeps the extra rows current when a conversation changes or goes.
    private func handle(_ e: MailStore.ThreadEvent) {
        switch e {
        case .upsert(let t):
            if let i = top.firstIndex(where: { $0.id == t.id }) { top[i] = t }
            if case .done(var threads, let p) = server, let i = threads.firstIndex(where: { $0.id == t.id }) {
                threads[i] = t
                server = .done(threads: threads, problems: p)
            }
        case .delete(let id):
            top.removeAll { $0.id == id }
            if case .done(var threads, let p) = server {
                threads.removeAll { $0.id == id }
                server = .done(threads: threads, problems: p)
            }
        case .invalidate:
            break
        }
    }
}

/// The attachment list (GET /attachments), paged by cursor.
@MainActor
@Observable
public final class AttachmentListStore {
    public private(set) var items: [AttachmentListItem] = []
    public private(set) var hasMore = false
    public private(set) var loaded = false
    public private(set) var isLoadingMore = false
    public private(set) var error: String?
    public var filter: AttachmentFilter

    @ObservationIgnored private let api: APIClient
    @ObservationIgnored private var cursor: String?
    @ObservationIgnored private var generation = 0

    public init(api: APIClient, filter: AttachmentFilter = AttachmentFilter()) {
        self.api = api
        self.filter = filter
    }

    /// The first page for the current filter.
    public func load() async {
        generation += 1
        let gen = generation
        let f = filter
        do {
            let page = try await api.attachmentList(f)
            guard gen == generation else { return }
            items = page.attachments
            cursor = page.nextCursor
            hasMore = page.nextCursor != nil
            error = nil
        } catch is CancellationError {
            return
        } catch {
            guard gen == generation else { return }
            self.error = error.localizedDescription
        }
        loaded = true
    }

    public func loadMore() async {
        guard hasMore, !isLoadingMore, let cursor else { return }
        let gen = generation
        isLoadingMore = true
        defer { isLoadingMore = false }
        guard let page = try? await api.attachmentList(filter, cursor: cursor), gen == generation else { return }
        let have = Set(items.map(\.id))
        items += page.attachments.filter { !have.contains($0.id) }
        self.cursor = page.nextCursor
        hasMore = page.nextCursor != nil
    }
}
