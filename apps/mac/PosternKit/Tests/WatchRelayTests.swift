import Foundation
import Testing
@testable import PosternKit

struct WatchRelayTests {
    private func allows(_ url: String, hub: String = "https://hub.example.com") -> Bool {
        WatchRelay.allows(URL(string: url)!, hub: URL(string: hub)!)
    }

    @Test func onlyTheHubsOwnAPI() {
        #expect(allows("https://hub.example.com/api/v1/threads?view=inbox"))
        #expect(allows("https://HUB.example.com:443/api/v1/actions"))
        #expect(allows("https://example.com/mail/api/v1/threads", hub: "https://example.com/mail/"))
    }

    @Test func nothingElse() {
        #expect(!allows("https://evil.example.com/api/v1/threads"))
        #expect(!allows("http://hub.example.com/api/v1/threads"))
        #expect(!allows("https://hub.example.com:8443/api/v1/threads"))
        #expect(!allows("https://someone@hub.example.com/api/v1/threads"))
        #expect(!allows("https://hub.example.com/admin"))
        #expect(!allows("https://hub.example.com/api/v1/../../admin"))
        #expect(!allows("https://hub.example.com/api/v1/%2e%2e/admin"))
        #expect(!allows("https://example.com/api/v1/threads", hub: "https://example.com/mail"))
    }
}
