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

    private final class Engine: URLProtocol, @unchecked Sendable {
        static let replies = OSAllocatedUnfairLock(initialState: [(Int, String)]())

        override class func canInit(with request: URLRequest) -> Bool { true }
        override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }
        override func stopLoading() {}

        override func startLoading() {
            let (status, body) = Self.replies.withLock { $0.isEmpty ? (400, "{}") : $0.removeFirst() }
            let response = HTTPURLResponse(url: request.url!, statusCode: status, httpVersion: nil, headerFields: nil)!
            client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
            client?.urlProtocol(self, didLoad: Data(body.utf8))
            client?.urlProtocolDidFinishLoading(self)
        }
    }
}
