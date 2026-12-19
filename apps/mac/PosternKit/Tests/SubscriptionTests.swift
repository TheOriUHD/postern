import Foundation
import Testing
@testable import PosternKit

@Suite("Subscriptions")
struct SubscriptionTests {
    @Test("Decodes the Hub's list")
    func decodes() throws {
        let json = """
        {"subscriptions":[{"id":"list:weekly.shop.test","name":"Shop News","email":"news@shop.test","listId":"weekly.shop.test",
          "mailboxIds":["mbx_1","mbx_2"],"recentCount":3,"lastDate":"2026-12-18T07:00:00.000Z","threadId":"thr_1","unsubscribe":"oneclick",
          "inboxThreadIds":["thr_1","thr_2"],"blocked":false,"unsubscribedAt":"2026-12-19T07:00:00.000Z"},
          {"id":"from:hello@blog.test","name":"","email":"hello@blog.test","mailboxIds":["mbx_1"],"recentCount":0,
           "lastDate":"2026-11-01T07:00:00Z","inboxThreadIds":[],"blocked":true}],"days":30}
        """
        struct R: Decodable { var subscriptions: [Subscription] }
        let r = try APIJSON.decoder().decode(R.self, from: Data(json.utf8))
        #expect(r.subscriptions.count == 2)
        let news = r.subscriptions[0], blog = r.subscriptions[1]
        #expect(news.displayName == "Shop News" && news.canUnsubscribe && news.unsubscribedAt != nil && news.mailboxIds.count == 2)
        #expect(blog.displayName == "hello@blog.test" && !blog.canUnsubscribe && blog.blocked && blog.unsubscribedAt == nil)
        #expect(news.matches("WEEKLY.shop") && blog.matches("blog") && !blog.matches("shop"))
    }

    @Test("Says what an unsubscribe did")
    func outcome() {
        #expect(UnsubscribeOutcome(data: .object(["method": .string("oneclick")])) == .done)
        #expect(UnsubscribeOutcome(data: .object(["method": .string("mailto_sent"), "to": .string("leave@x.test")])) == .emailed(to: "leave@x.test"))
        #expect(UnsubscribeOutcome(data: .object(["method": .string("mailto_sent")])) == .emailed(to: nil))
        #expect(UnsubscribeOutcome(data: .object(["method": .string("url"), "url": .string("https://x.test/u")])) == .openPage(URL(string: "https://x.test/u")!))
        // Never opens anything but a web page.
        #expect(UnsubscribeOutcome(data: .object(["method": .string("url"), "url": .string("javascript:alert(1)")])) == .done)
        #expect(UnsubscribeOutcome(data: .object(["method": .string("url"), "url": .string("http://x.test/u")])) == .done)
        #expect(UnsubscribeOutcome(data: nil) == .done)
    }

    @Test("Plans bulk actions")
    func plan() {
        let d = Date()
        let a = Subscription(id: "a", name: "A", email: "a@x.test", lastDate: d, threadId: "t1", inboxThreadIds: ["t1", "t2"])
        let b = Subscription(id: "b", name: "B", email: "b@x.test", lastDate: d, threadId: "t3", inboxThreadIds: ["t3"], blocked: true)
        let c = Subscription(id: "c", name: "C", email: "A@x.test", lastDate: d, inboxThreadIds: ["t1"])
        #expect(SubscriptionPlan([a, b, c], .unsubscribe).unsubscribe.map(\.id) == ["a", "b"])
        #expect(SubscriptionPlan([a, b, c], .unsubscribe).archive.isEmpty)
        #expect(SubscriptionPlan([a, b, c], .unsubscribeAndArchive).archive == ["t1", "t2", "t3"])
        #expect(SubscriptionPlan([a, b, c], .block).block == ["a@x.test"])
    }

    @Test("The demo lists its newsletters and unsubscribes")
    @MainActor
    func demo() async throws {
        let url = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("../../../ios/Resources/demo.json").standardized
        let hub = try #require(DemoHub(snapshot: Data(contentsOf: url)))
        let api = hub.client()
        let subs = try await api.subscriptions()
        #expect(!subs.isEmpty)
        #expect(subs.allSatisfy { $0.canUnsubscribe && !$0.mailboxIds.isEmpty })
        let first = try #require(subs.first)
        let r = try await api.run([.unsubscribe(threadId: try #require(first.threadId))])
        #expect(UnsubscribeOutcome(data: r.results.first?.data) == .done)
    }
}
