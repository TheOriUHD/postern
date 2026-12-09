import Foundation
import SQLite3
import Testing
@testable import PosternKit

@Suite struct DraftSafeTests {
    @Test func returnContinuesAndEndsABulletList() {
        let one = PlainBullets.afterReturn(previous: "• milk", next: "• milk\n")
        #expect(one?.text == "• milk\n• ")
        #expect(one?.caret == 9)
        let end = PlainBullets.afterReturn(previous: "• milk\n• ", next: "• milk\n• \n")
        #expect(end?.text == "• milk\n")
        #expect(PlainBullets.afterReturn(previous: "milk", next: "milk\n") == nil)
        #expect(PlainBullets.afterReturn(previous: "• milk", next: "• milk and honey") == nil)
    }

    @Test func toggleBulletsTheLineTheCursorIsIn() {
        #expect(PlainBullets.toggle("a\nbc", at: 3).text == "a\n• bc")
        #expect(PlainBullets.toggle("a\n• bc", at: 5).text == "a\nbc")
        #expect(PlainBullets.toggle("", at: 0).text == "• ")
    }

    @Test func copiesAreKeptPerOwner() {
        let safe = DraftSafe(folder: URL.temporaryDirectory.appending(path: UUID().uuidString))
        defer { safe.removeAll() }
        let draft = DraftInput(id: "drf_a", identityId: nil, to: [], cc: [], bcc: [], subject: "Hi", html: "<p>x</p>", attachmentIds: [])
        safe.write(UnsentDraft(owner: "hub|u1", draft: draft, exists: false), key: "drf_a")
        #expect(safe.all(owner: "hub|u1").map(\.key) == ["drf_a"])
        #expect(safe.all(owner: "hub|u2").isEmpty)
        safe.remove(key: "drf_a")
        #expect(safe.all(owner: "hub|u1").isEmpty)
    }

    @Test func unsentTextOfTheOldAppIsRead() throws {
        let file = URL.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: file) }
        var db: OpaquePointer?
        #expect(sqlite3_open(file.path, &db) == SQLITE_OK)
        let row = #"{"v":1,"key":"k1","owner":"u1:hub","draftId":null,"createId":"drf_new","fields":{"identityId":"idn_1","to":[{"name":"A","email":"a@b.test"}],"subject":"Lunch","text":"Noon?","signatureOff":false,"attachments":[{"id":"upl_1"}],"meta":{}}}"#
        let sent = row.replacingOccurrences(of: #""key":"k1""#, with: #""key":"k2","synced":true"#)
        let sql = """
        CREATE TABLE storage (key TEXT PRIMARY KEY, value TEXT);
        INSERT INTO storage VALUES ('mailclient.compose.v1/u1:hub/k1', '\(row)');
        INSERT INTO storage VALUES ('mailclient.compose.v1/u1:hub/k1#quote', '<div class="mc-quote">old</div>');
        INSERT INTO storage VALUES ('mailclient.compose.v1/u1:hub/k2', '\(sent)');
        """
        #expect(sqlite3_exec(db, sql, nil, nil, nil) == SQLITE_OK)
        sqlite3_close(db)

        let found = LegacyDrafts.read(file, userId: "u1", owner: "o", signature: { _ in "<p>Alex</p>" })
        #expect(found.count == 1)
        let d = try #require(found.first?.copy.draft)
        #expect(d.id == "drf_new")
        #expect(d.subject == "Lunch")
        #expect(d.html.contains("Noon?") && d.html.contains("Alex") && d.html.contains("mc-quote"))
        #expect(d.attachmentIds == ["upl_1"])
        #expect(LegacyDrafts.read(file, userId: "someone-else", owner: "o", signature: { _ in nil }).isEmpty)
    }
}
