import Foundation
import Testing
@testable import PosternKit

/// The sign-in moves from the item older builds used into the current one, once, and sign-out removes both.
@Suite(.serialized)
struct KeychainTests {
    @Test func movesTheOldItemAndSignsOutOfBoth() throws {
        let base = "app.postern.test.\(UUID().uuidString)"
        let old = SessionKeychain(service: base, account: "default")
        let new = SessionKeychain(service: "\(base).2", account: "default", legacyService: base)
        defer { old.delete(); new.delete() }
        let s = StoredSession(hubURL: "https://hub.example.test", token: "t", hubName: "Test")
        try old.save(s)

        #expect(new.load() == s)
        #expect(SessionKeychain(service: "\(base).2", account: "default").load() == s, "copied into the new item")
        #expect(old.load() == nil, "the old item is gone")
        #expect(new.load() == s, "read from the new item from now on")

        try old.save(s)
        new.delete()
        #expect(new.load() == nil, "sign-out removes the old item too")
    }

    @Test func nothingStoredIsNil() {
        let base = "app.postern.test.\(UUID().uuidString)"
        #expect(SessionKeychain(service: "\(base).2", account: "default", legacyService: base).load() == nil)
    }
}
