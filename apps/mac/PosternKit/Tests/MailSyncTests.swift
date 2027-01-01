import Foundation
import Testing
import os
@testable import PosternKit

@Suite(.serialized)
@MainActor
struct MailSyncTests {
    private func store(_ replies: [(Int, String)]) -> MailStore {
        Engine.replies.withLock { $0 = replies }
        let config = URLSessionConfiguration.ephemeral
        config.protocolClasses = [Engine.self]
        let api = APIClient(baseURL: URL(string: "https://sync.invalid")!, token: nil,
                            session: URLSession(configuration: config))
        return MailStore(api: api, listens: false)
    }

    @Test func notificationWaitsForLocalThread() async {
        let store = store([(404, "{}"), (200, #"{"threadId":"local"}"#)])
        var waits = 0
        let id = await store.resolveThread(threadId: nil, messageIdHeader: "new@example.test") { waits += 1 }
        #expect(waits == 1)
        #expect(id == "local")
    }

    @Test func notificationStopsOnCancellation() async {
        let store = store([(404, "{}"), (200, #"{"threadId":"too-late"}"#)])
        let lookup = Task {
            await store.resolveThread(threadId: nil, messageIdHeader: "new@example.test") {
                withUnsafeCurrentTask { $0?.cancel() }
            }
        }
        let id = await lookup.value
        #expect(id == nil)
        #expect(Engine.replies.withLock { $0.count } == 1)
    }

    @Test func notificationDoesNotRetryRejectedRequests() async {
        let store = store([(401, "{}")])
        let id = await store.resolveThread(threadId: nil, messageIdHeader: "new@example.test") {
            Issue.record("Should not wait for credentials")
        }
        #expect(id == nil)
    }

    @Test func refreshWaitsForTheLastPageOfCheckedMailboxesOnly() async throws {
        let first = #"{"mailboxes":[{"id":"a","lastSyncAt":"2026-01-01T00:00:00Z","checkPending":true},{"id":"b","checkPending":true}]}"#
        let last = #"{"mailboxes":[{"id":"a","lastSyncAt":"2026-01-01T00:00:01Z"},{"id":"b","checkPending":true}]}"#
        let store = store([
            (200, #"{"mailboxIds":["a"]}"#), (200, first), (200, last),
            (200, #"{"cursor":1}"#), (200, #"{"threads":[{"id":"new"}]}"#),
        ])
        let list = ThreadListStore(store: store, query: ThreadQuery(view: "inbox"))
        defer { list.close() }
        let finished = try await list.checkForNewMail(wait: .seconds(3))
        #expect(finished)
        #expect(list.threads.map(\.id) == ["new"])
    }

    @Test func refreshCanFinishWhileSyncContinues() async throws {
        let store = store([
            (200, #"{"mailboxIds":["a"]}"#),
            (200, #"{"cursor":1}"#), (200, #"{"threads":[]}"#),
        ])
        let list = ThreadListStore(store: store, query: ThreadQuery(view: "inbox"))
        defer { list.close() }
        let finished = try await list.checkForNewMail(wait: .zero)
        #expect(!finished)
        #expect(list.loaded)
    }

    @Test func advancingBeforeTheDetailLoadStartsSkipsTheRequest() async {
        let store = store([(200, #"{"thread":{"id":"skipped"},"messages":[]}"#)])
        let detail = ThreadDetailStore(store: store, threadId: "skipped", summary: nil)
        let load = Task { await detail.load() }
        load.cancel()
        detail.close()
        await load.value
        #expect(Engine.replies.withLock { $0.count } == 1)
        #expect(!detail.isLoading && detail.error == nil)
    }

    @Test func inboxRefreshKeepsOptimisticArchivesAndAcceptsNewMail() async throws {
        let ids = (1...44).map { "thread-\($0)" }
        let rows = ids.map { #"{"id":"\#($0)","inInbox":true}"# }
        let arrival = #"{"id":"new","inInbox":true}"#
        let store = store([(200, page(rows)), (200, page([arrival] + rows)), (200, page([arrival, rows[0]]))])
        let list = ThreadListStore(store: store, query: ThreadQuery(view: "inbox"))
        defer {
            list.close()
            store.stop()
        }
        await list.load()
        #expect(list.threads.count == 44)

        let (refresh, release) = try await holdThreadReply { await list.refresh() }
        let archived = ids.prefix(3)
        for id in archived { store.applyOptimistic([.archive(threadIds: [id])]) }
        #expect(list.threads.count == 41)
        release()
        await refresh.value

        #expect(list.threads.map(\.id) == ["new"] + Array(ids.dropFirst(3)))
        for id in archived { #expect(store.cachedThread(id)?.inInbox == false) }

        // A fresh response can restore a row after Undo or a failed command.
        await list.refresh()
        #expect(list.threads.map(\.id) == ["new", ids[0]])
    }

    @Test func inboxMessagePagingKeepsOnlyTheRemovedMessageOut() async throws {
        let first = #"{"threads":[{"id":"thread","messageId":"a"},{"id":"thread","messageId":"b"}],"nextCursor":"next"}"#
        let stale = #"{"threads":[{"id":"thread","messageId":"a"}],"nextCursor":"last"}"#
        let last = #"{"threads":[{"id":"thread","messageId":"c"}]}"#
        let store = store([(200, first), (200, stale), (200, last)])
        var query = ThreadQuery(view: "inbox")
        query.messageRows = true
        let list = ThreadListStore(store: store, query: query)
        defer { list.close() }
        await list.load()

        let (paging, release) = try await holdThreadReply { await list.loadPages(maxPages: 2) }
        list.remove(["a"])
        release()
        await paging.value

        #expect(list.threads.map(\.rowKey) == ["b", "c"])
        #expect(!list.hasMore)
    }

    @Test func bulkPagingRetriesAfterRefreshKeepsTheSameCursor() async throws {
        let first = #"{"threads":[{"id":"first"}],"nextCursor":"next"}"#
        let refreshed = #"{"threads":[{"id":"new"}],"nextCursor":"next"}"#
        let store = store([(200, first), (200, page([#"{"id":"obsolete"}"#])),
                           (200, refreshed), (200, page([#"{"id":"last"}"#]))])
        let list = ThreadListStore(store: store, query: ThreadQuery(view: "inbox"))
        defer { list.close() }
        await list.load()

        let (paging, release) = try await holdThreadReply { await list.loadPages(maxPages: 1) }
        await list.refresh()
        release()
        await paging.value

        #expect(list.threads.map(\.id) == ["new", "last"])
        #expect(!list.hasMore)
    }

    @Test func scrollingRetriesAfterRefreshKeepsTheSameRowsAndCursor() async throws {
        let ids = (1...100).map { "thread-\($0)" }
        let rows = ids.map { #"{"id":"\#($0)"}"# }
        let first = #"{"threads":[\#(rows.prefix(50).joined(separator: ","))],"nextCursor":"next"}"#
        let last = page(Array(rows.suffix(50)))
        let store = store([(200, first), (200, last), (200, first), (200, last)])
        let list = ThreadListStore(store: store, query: ThreadQuery(view: "inbox"))
        defer { list.close() }
        await list.load()

        // The last visible row stays on screen, so there is no second onAppear.
        let (paging, release) = try await holdThreadReply { await list.loadMore() }
        await list.refresh()
        release()
        await paging.value

        #expect(list.threads.map(\.id) == ids)
        #expect(!list.hasMore)
        #expect(Engine.replies.withLock { $0.isEmpty })
    }

    @Test func bulkPagingStopsOnFailureOrRepeatedCursor() async {
        let first = #"{"threads":[{"id":"first"}],"nextCursor":"next"}"#
        let store = store([(200, first), (500, "{}"), (200, first), (200, page([]))])
        let list = ThreadListStore(store: store, query: ThreadQuery(view: "inbox"))
        defer { list.close() }
        await list.load()

        await list.loadPages(maxPages: 3)
        #expect(Engine.replies.withLock { $0.count } == 2)
        await list.loadPages(maxPages: 3)
        #expect(Engine.replies.withLock { $0.count } == 1)
    }

    @Test func olderInboxRefreshCannotOverwriteAnAppliedRefresh() async throws {
        let store = store([(200, #"{"threads":[{"id":"old"}]}"#), (200, #"{"threads":[{"id":"new"}]}"#)])
        let list = ThreadListStore(store: store, query: ThreadQuery(view: "inbox"))
        defer { list.close() }

        let (older, release) = try await holdThreadReply { await list.refresh() }
        await list.refresh()
        release()
        await older.value

        #expect(list.threads.map(\.id) == ["new"])
    }

    /// Switching a quick filter narrows the rows on screen; the list never goes through empty.
    @Test func changingTheFilterKeepsMatchingRowsUntilTheNewListArrives() async {
        let two = #"{"threads":[{"id":"read","unreadCount":0},{"id":"new","unreadCount":1}]}"#
        let store = store([(200, two), (200, #"{"threads":[{"id":"new","unreadCount":1},{"id":"older","unreadCount":2}]}"#), (500, "{}")])
        let all = ThreadListStore(store: store, query: ThreadQuery(view: "inbox"))
        await all.load()
        #expect(all.threads.map(\.id) == ["read", "new"])

        var query = ThreadQuery(view: "inbox")
        query.filters = [.unread]
        let unread = ThreadListStore(store: store, query: query, replacing: all)
        #expect(unread.threads.map(\.id) == ["new"])
        #expect(!unread.loaded)
        await unread.load()
        #expect(unread.threads.map(\.id) == ["new", "older"])

        // Another place starts empty, and rows that were only kept go when the list can't be read.
        #expect(ThreadListStore(store: store, query: ThreadQuery(view: "archive"), replacing: all).threads.isEmpty)
        let failed = ThreadListStore(store: store, query: ThreadQuery(view: "inbox"), replacing: unread)
        #expect(failed.threads.count == 2)
        await failed.load()
        #expect(failed.threads.isEmpty)
        #expect(failed.error != nil)
    }

    private func page(_ rows: [String]) -> String {
        #"{"threads":[\#(rows.joined(separator: ","))]}"#
    }

    private typealias ReleaseReply = @Sendable () -> Void

    private func holdThreadReply(_ read: @escaping @MainActor () async -> Void) async throws -> (Task<Void, Never>, ReleaseReply) {
        let (started, held) = AsyncStream<ReleaseReply>.makeStream()
        Engine.holdNextThreadReply.withLock { $0 = held }
        defer { Engine.holdNextThreadReply.withLock { $0 = nil } }
        let task = Task {
            await read()
            held.finish()
        }
        var replies = started.makeAsyncIterator()
        let release = try #require(await replies.next())
        return (task, release)
    }

    private final class Engine: URLProtocol, @unchecked Sendable {
        static let replies = OSAllocatedUnfairLock(initialState: [(Int, String)]())
        static let holdNextThreadReply = OSAllocatedUnfairLock<AsyncStream<ReleaseReply>.Continuation?>(initialState: nil)

        override class func canInit(with request: URLRequest) -> Bool { true }
        override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }
        override func stopLoading() {}

        override func startLoading() {
            let path = request.url?.path
            let (status, body) = path == "/api/v1/counts" ? (200, "{}") : Self.replies.withLock {
                $0.isEmpty ? (400, "{}") : $0.removeFirst()
            }
            if path == "/api/v1/threads", let held = Self.holdNextThreadReply.withLock({ $0 }) {
                held.yield { self.reply(status: status, body: body) }
            } else {
                reply(status: status, body: body)
            }
        }

        private func reply(status: Int, body: String) {
            let response = HTTPURLResponse(url: request.url!, statusCode: status, httpVersion: nil, headerFields: nil)!
            client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
            client?.urlProtocol(self, didLoad: Data(body.utf8))
            client?.urlProtocolDidFinishLoading(self)
        }
    }
}
