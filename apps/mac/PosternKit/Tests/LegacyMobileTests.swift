import Foundation
import Testing
@testable import PosternKit

@Suite("Taking over from the React Native app")
struct LegacyMobileTests {
    @Test("Its saved sign-in is read")
    func session() {
        let raw = #"{"mode":"hub","hubUrl":"https://mail.example.test","token":"t","userId":"u","deviceId":"d","hubName":"Home","edgeHeaders":{"CF-Access-Client-Id":"x"}}"#
        #expect(LegacyMobile.session(from: Data(raw.utf8)) == StoredSession(hubURL: "https://mail.example.test", token: "t", edgeHeaders: ["CF-Access-Client-Id": "x"], hubName: "Home"))
    }

    @Test("A demo or a broken item is nothing to keep")
    func nothing() {
        for raw in [#"{"mode":"demo"}"#, #"{"mode":"hub","hubUrl":"https://x.test"}"#, "not json"] {
            #expect(LegacyMobile.session(from: Data(raw.utf8)) == nil)
        }
    }
}
