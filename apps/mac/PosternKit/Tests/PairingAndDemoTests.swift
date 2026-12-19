import Foundation
import Testing
@testable import PosternKit

@Suite("Pairing links")
struct PairingLinkTests {
    @Test("A QR code's link is read")
    func link() throws {
        let link = try #require(PairingLink(URL(string: "postern://pair?hub=https%3A%2F%2FMail.Example.test%2F&code=K7QF-2M9X")!))
        #expect(link.hub.absoluteString == "https://mail.example.test")
        #expect(link.code == "K7QF-2M9X")
    }

    @Test("Plain HTTP only on the user's own network")
    func http() {
        #expect(PairingLink.hub("http://192.168.1.20:8080")?.absoluteString == "http://192.168.1.20:8080")
        #expect(PairingLink.hub("http://nas.lan") != nil)
        #expect(PairingLink.hub("http://mail.example.com") == nil)
        #expect(PairingLink.hub("mail.example.com")?.absoluteString == "https://mail.example.com")
    }

    @Test("Other links are not pairing links")
    func other() {
        #expect(PairingLink(URL(string: "postern://auth?code=x&hub=https://a.test")!) == nil)
        #expect(PairingLink(URL(string: "postern://pair?hub=https://a.test")!) == nil)
    }
}

@Suite("Demo", .serialized)
@MainActor
struct DemoHubTests {
    /// The snapshot the iPhone app ships.
    func demo() throws -> DemoHub {
        let url = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("../../../ios/Resources/demo.json").standardized
        return try #require(DemoHub(snapshot: Data(contentsOf: url)))
    }

    @Test("It loads like a Hub, and actions stick")
    func loadsAndActs() async throws {
        let store = MailStore(api: try demo().client(), listens: false)
        try await store.load()
        #expect(!store.mailboxes.isEmpty)
        #expect(try await store.api.counts().unread(view: "inbox") > 0)
        let before = try await store.api.threads(ThreadQuery(view: "inbox")).threads
        let first = try #require(before.first)
        let detail = try await store.api.thread(first.id)
        let body = try await store.api.body(messageId: try #require(detail.messages.first).id)
        #expect(body.messageId == detail.messages.first?.id)
        try await store.run([.archive(threadIds: [first.id])])
        let after = try await store.api.threads(ThreadQuery(view: "inbox")).threads
        #expect(after.count == before.count - 1)
        #expect(try await store.api.threads(ThreadQuery(view: "archive")).threads.contains { $0.id == first.id })
        let prefill = try await store.api.prefill(mode: .reply, messageId: detail.messages[0].id)
        #expect(!prefill.to.isEmpty)
        let found = try await store.api.threads(ThreadQuery(view: "search", search: "Sunday lunch")).threads
        #expect(!found.isEmpty)
        store.stop()
    }
}
