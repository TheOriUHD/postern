import Foundation
import Testing
@testable import PosternKit

@Suite struct SendRecoveryTests {
    private func item(_ draft: String, _ status: String, undo: Bool = true) throws -> OutboxItem {
        let json = #"{"id":"out_\#(draft)","draftId":"\#(draft)","status":"\#(status)","sendAt":"2026-12-27T10:00:00.000Z","isUndoWindow":\#(undo)}"#
        return try APIJSON.decoder().decode(OutboxItem.self, from: Data(json.utf8))
    }

    @Test func findsTheDraftInTheOutbox() throws {
        let items = [try item("drf_a", "canceled"), try item("drf_b", "sent")]
        #expect(SendRecovery.item(in: items, draftId: "drf_a") == nil)
        #expect(SendRecovery.item(in: items, draftId: "drf_b")?.status == .sent)
        #expect(SendRecovery.item(in: items, draftId: "drf_c") == nil)
    }

    @Test func versionStampsDoNotMakeAnotherMessage() {
        let sent = DraftInput(id: "drf_a", subject: "Hi", html: "<p>x</p>", baseUpdatedAt: "1")
        var now = sent
        now.baseUpdatedAt = "2"
        #expect(SendRecovery.sameMessage(sent, now))
        now.html = "<p>x and a P.S.</p>"
        #expect(!SendRecovery.sameMessage(sent, now))
    }

    @Test func alreadySendingIsItsOwnAnswer() {
        #expect(APIError.server(status: 409, code: "already_sending", message: "").isAlreadySending)
        #expect(!APIError.server(status: 409, code: "conflict", message: "").isAlreadySending)
    }

    @Test func aRetriedSendSaysWhy() throws {
        let json = #"{"id":"o","draftId":"d","status":"scheduled","sendAt":"2026-12-27T10:00:00.000Z","error":"The server is busy."}"#
        let item = try APIJSON.decoder().decode(OutboxItem.self, from: Data(json.utf8))
        #expect(SendRecovery.notSentYet(item)?.contains("The server is busy.") == true)
        #expect(!item.maybeSent)
        #expect(SendRecovery.notSentYet(try self.item("d", "scheduled")) == nil)
    }

    @Test func saysWhereTheEarlierMessageIs() throws {
        #expect(SendRecovery.earlierVersion(try item("d", "sent")).contains("sent"))
        #expect(SendRecovery.notice(try item("d", "scheduled", undo: false)) != SendRecovery.notice(try item("d", "scheduled")))
    }
}
