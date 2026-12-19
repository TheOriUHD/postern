import Foundation
import Testing
@testable import PosternKit

// JSON shaped as the Go handlers write it (hub/internal/mail/types.go,
// hub/internal/mail/mailapi/types.go): omitempty fields left out, nil slices as null.

private func decode<T: Decodable>(_ type: T.Type, _ json: String) throws -> T {
    try APIJSON.decoder().decode(T.self, from: Data(json.utf8))
}

@Suite("Model decoding")
struct ModelDecodingTests {
    @Test func dates() {
        #expect(APIJSON.parseDate("2026-11-08T10:00:00.000Z") == Date(timeIntervalSince1970: 1_794_132_000))
        #expect(APIJSON.parseDate("2026-11-08T10:00:00Z") == Date(timeIntervalSince1970: 1_794_132_000))
        #expect(APIJSON.parseDate("2026-11-08T12:00:00.000+02:00") == Date(timeIntervalSince1970: 1_794_132_000))
        #expect(APIJSON.parseDate("yesterday") == nil)
    }

    @Test func threadSummary() throws {
        let t = try decode(ThreadSummary.self, """
        {"id":"thr_01","subject":"Quarterly numbers","snippet":"Here are the…","participants":[{"name":"Alex Rivera","email":"alex@client.test"},{"email":"you@work.test"}],
         "lastFrom":{"name":"Alex Rivera","email":"alex@client.test"},"messageCount":3,"unreadCount":1,"lastMessageAt":"2026-12-04T09:30:00.000Z",
         "mailboxIds":["mbx_1"],"folderIds":["fld_a"],"tagIds":null,"flagged":true,"hasAttachments":true,"draftCount":0,"inInbox":true,
         "pinned":false,"muted":false,"category":"people","isVip":false,"screened":false,"sortKey":"2026-12-04T09:30:00.000Z"}
        """)
        #expect(t.id == "thr_01")
        #expect(t.participants.count == 2)
        #expect(t.participants[1].name == nil)
        #expect(t.lastFrom.displayName == "Alex Rivera")
        #expect(t.isUnread)
        #expect(t.tagIds.isEmpty)
        #expect(t.snoozedUntil == nil)
        #expect(t.category == .people)
        #expect(t.sortKey == t.lastMessageAt)
    }

    @Test func threadSummaryFromOlderEngine() throws {
        // No sortKey, an unknown category, a snooze.
        let t = try decode(ThreadSummary.self, """
        {"id":"thr_02","subject":"","snippet":"","participants":null,"lastFrom":{"email":"news@shop.test"},"messageCount":1,"unreadCount":0,
         "lastMessageAt":"2026-12-01T08:00:00Z","mailboxIds":["mbx_1","mbx_2"],"folderIds":[],"tagIds":[],"flagged":false,"hasAttachments":false,
         "draftCount":0,"inInbox":false,"pinned":false,"muted":false,"snoozedUntil":"2026-12-10T08:00:00.000Z","category":"receipts","isVip":false,"screened":false}
        """)
        #expect(t.sortKey == t.lastMessageAt)
        #expect(t.category == .people)
        #expect(t.snoozedUntil != nil)
        #expect(t.participants.isEmpty)
        #expect(t.lastFrom.displayName == "news@shop.test")
    }

    @Test func threadPage() throws {
        let p = try decode(ThreadPage.self, #"{"threads":[],"nextCursor":null}"#)
        #expect(p.threads.isEmpty)
        #expect(p.nextCursor == nil)
        let q = try decode(ThreadPage.self, #"{"threads":null,"nextCursor":"c2"}"#)
        #expect(q.nextCursor == "c2")
    }

    @Test func threadDetailAndMessage() throws {
        let d = try decode(ThreadDetail.self, """
        {"thread":{"id":"thr_01","subject":"Hi","snippet":"","participants":[],"lastFrom":{"email":"a@b.test"},"messageCount":1,"unreadCount":0,
          "lastMessageAt":"2026-12-04T09:30:00.000Z","mailboxIds":[],"folderIds":[],"tagIds":[],"flagged":false,"hasAttachments":false,
          "draftCount":0,"inInbox":true,"pinned":false,"muted":false,"category":"notifications","isVip":false,"screened":false},
         "messages":[{"id":"msg_1","threadId":"thr_01","mailboxId":"mbx_1","folderIds":["fld_a"],"from":{"name":"A","email":"a@b.test"},
          "to":[{"email":"you@work.test"}],"cc":null,"bcc":null,"replyTo":null,"subject":"Hi","date":"2026-12-04T09:30:00.000Z","snippet":"Hello",
          "seen":true,"flagged":false,"answered":false,"isDraft":false,"tagIds":[],"attachments":[{"id":"att_1","filename":"report.pdf",
          "contentType":"application/pdf","size":48213,"inline":false},{"id":"att_2","filename":"logo.png","contentType":"image/png","size":900,
          "inline":true,"contentId":"logo@x"}],"size":51000,"messageIdHeader":"abc@b.test","references":null,
          "listUnsubscribe":{"oneClick":true,"url":"https://b.test/u"},"warnings":[{"kind":"first_time_sender","message":"First message from this sender."}],
          "bodyState":"available"}],
         "newestBody":{"messageId":"msg_1","html":"<p>Hello</p>","remoteContent":"blocked","trackersBlocked":2}}
        """)
        #expect(d.thread.category == .notifications)
        #expect(d.messages.count == 1)
        let m = d.messages[0]
        #expect(m.cc.isEmpty)
        #expect(m.to.first?.email == "you@work.test")
        #expect(m.attachments.count == 2)
        #expect(m.fileAttachments.map(\.id) == ["att_1"])
        #expect(m.warnings.first?.kind == "first_time_sender")
        // Only a hint: never shown as a danger banner.
        #expect(m.dangerWarnings.isEmpty)
        #expect(m.bodyState == .available)
        #expect(d.newestBody?.remoteContent == .blocked)
        #expect(d.newestBody?.text == nil)
    }

    @Test func messageBodyTextOnly() throws {
        let b = try decode(MessageBody.self, #"{"messageId":"msg_2","text":"Plain words","remoteContent":"none","trackersBlocked":0}"#)
        #expect(b.html == nil)
        #expect(b.text == "Plain words")
    }

    @Test func mailboxFolderSpaceTag() throws {
        let m = try decode(Mailbox.self, """
        {"id":"mbx_1","email":"you@work.test","displayName":"You","provider":"imap","providerLabel":"IMAP","color":"#2f5fe8","status":"auth_error",
         "statusMessage":"Sign in again","backfill":{"done":false,"progress":0.42},"notify":"default","sortOrder":1,"createdAt":"2026-11-01T00:00:00.000Z",
         "imap":{"host":"127.0.0.1","port":1143,"security":"none"},"username":"you@work.test"}
        """)
        #expect(m.status == .authError)
        #expect(m.backfillProgress == 0.42)
        #expect(m.lastSyncAt == nil)
        #expect(m.title == "you@work.test")

        let unknown = try decode(Mailbox.self, ##"{"id":"mbx_2","email":"x@y.test","displayName":"","provider":"jmap","providerLabel":"Fastmail","color":"#169873","status":"hibernating","backfill":{"done":true,"progress":1},"notify":"all","sortOrder":0,"createdAt":"2026-11-01T00:00:00Z"}"##)
        #expect(unknown.status == .unknown)

        let f = try decode(Folder.self, #"{"id":"fld_a","mailboxId":"mbx_1","name":"Acme","path":"Clients/Acme","parentId":"fld_c","role":"custom","selectable":true,"unreadCount":3,"totalCount":40,"favorite":false,"hidden":false,"sortOrder":0}"#)
        #expect(f.parentId == "fld_c")
        #expect(f.role == .custom)
        let inbox = try decode(Folder.self, #"{"id":"fld_i","mailboxId":"mbx_1","name":"INBOX","path":"INBOX","role":"inbox","selectable":true,"unreadCount":0,"totalCount":0,"favorite":false,"hidden":false,"sortOrder":0}"#)
        #expect(inbox.parentId == nil)

        let s = try decode(Space.self, ##"{"id":"spc_1","name":"Work","color":"#e0623f","mailboxIds":null,"sortOrder":0}"##)
        #expect(s.mailboxIds.isEmpty)
        #expect(s.icon == nil)

        let t = try decode(PosternKit.Tag.self, ##"{"id":"tag_1","name":"Clients","color":"#4b63e6","sortOrder":2}"##)
        #expect(t.name == "Clients")
    }

    @Test func counts() throws {
        let c = try decode(Counts.self, """
        {"views":{"inbox":{"total":120,"unread":7},"screener":{"total":2,"unread":2}},"splits":{"people":{"total":40,"unread":3}},
         "mailboxes":{"mbx_1":{"inboxUnread":5}},"tags":{}}
        """)
        #expect(c.unread(view: "inbox") == 7)
        #expect(c.unread(view: "starred") == 0)
        #expect(c.mailboxes["mbx_1"] == 5)
    }

    @Test func hubInfoFromEngine() throws {
        let i = try decode(HubInfo.self, """
        {"name":"Smith Family Mail","version":"0.4.0","apiVersion":1,"capabilities":["search","snooze","followUp"],"setupRequired":false,
         "publicUrl":null,"auth":{"password":true,"passkeys":false,"oidc":null,"registration":"invite"},"webPushPublicKey":null,
         "mode":"engine","hubUrl":"https://mail.example.test","engineVersion":"0.4.0","hubOnline":true,"pendingChanges":0}
        """)
        #expect(i.mode == "engine")
        #expect(i.has("snooze"))
        #expect(!i.has("screener"))
    }

    @Test func settingsDefaults() throws {
        let s = try decode(Settings.self, #"{"account":{"theme":"system","markReadOnOpen":"delay","splitInbox":true},"device":{"notifications":true}}"#)
        #expect(s.account.markReadOnOpen == .delay)
        #expect(s.account.splitInbox)
        #expect(s.account.screener == false)
        #expect(s.account.remoteImages == "known")
    }

    @Test func changesFeed() throws {
        let p = try decode(ChangesPage.self, """
        {"cursor":42,"hasMore":false,"changes":[
         {"seq":38,"entity":"thread","op":"upsert","id":"thr_01","data":{"id":"thr_01","subject":"Hi","snippet":"","participants":[],"lastFrom":{"email":"a@b.test"},
           "messageCount":2,"unreadCount":1,"lastMessageAt":"2026-12-04T09:30:00.000Z","mailboxIds":["mbx_1"],"folderIds":[],"tagIds":[],"flagged":false,
           "hasAttachments":false,"draftCount":0,"inInbox":true,"pinned":false,"muted":false,"category":"people","isVip":false,"screened":false}},
         {"seq":39,"entity":"thread","op":"delete","id":"thr_09"},
         {"seq":40,"entity":"invalidate","op":"upsert","id":"counts","data":{"mailboxId":"mbx_1"}},
         {"seq":41,"entity":"rule","op":"upsert","id":"rul_1","data":{"id":"rul_1","name":"x"}},
         {"seq":42,"entity":"folder","op":"upsert","id":"fld_x","data":{"broken":true}}]}
        """)
        #expect(p.cursor == 42)
        #expect(p.changes.count == 5)
        guard case .thread(let t) = p.changes[0].payload else { Issue.record("thread payload"); return }
        #expect(t.messageCount == 2)
        #expect(p.changes[1].isDelete)
        guard case .invalidate(let what, let mb) = p.changes[2].payload else { Issue.record("invalidate payload"); return }
        #expect(what == "counts")
        #expect(mb == "mbx_1")
        if case .none = p.changes[3].payload {} else { Issue.record("rules are not applied by this app") }
        if case .none = p.changes[4].payload {} else { Issue.record("an unreadable payload must not stop the feed") }
    }

    @Test func serverMessages() {
        #expect(ServerMessage.parse(Data(#"{"type":"hello","cursor":12,"serverTime":"2026-12-04T09:30:00.000Z","deviceId":"dev_1"}"#.utf8)) == .hello(cursor: 12, deviceId: "dev_1"))
        #expect(ServerMessage.parse(Data(#"{"type":"changes","cursor":13}"#.utf8)) == .changes(cursor: 13))
        #expect(ServerMessage.parse(Data(#"{"type":"engine.status","hubOnline":false,"pendingChanges":3}"#.utf8)) == .engineStatus(hubOnline: false, pendingChanges: 3))
        #expect(ServerMessage.parse(Data(#"{"type":"session.revoked"}"#.utf8)) == .sessionRevoked)
        #expect(ServerMessage.parse(Data(#"{"type":"notification","notification":{}}"#.utf8)) == .other(type: "notification"))
        #expect(ServerMessage.parse(Data("not json".utf8)) == nil)
    }

    @Test func authResult() throws {
        let a = try decode(AuthResult.self, """
        {"user":{"id":"usr_1","email":"pat@example.test","name":"Pat","role":"admin","totpEnabled":false,"passkeyCount":0,"createdAt":"2026-11-01T00:00:00.000Z"},
         "device":{"id":"dev_9","name":"Postern on Mac","client":"desktop","platform":"macOS","createdAt":"2026-12-05T00:00:00.000Z","lastSeenAt":"2026-12-05T00:00:00.000Z","current":true,"pushEnabled":false},
         "token":"tok_secret","edgeHeaders":{"CF-Access-Client-Id":"id","CF-Access-Client-Secret":"s"}}
        """)
        #expect(a.token == "tok_secret")
        #expect(a.edgeHeaders?["CF-Access-Client-Id"] == "id")
    }

    @Test func errorBody() throws {
        let e = try JSONDecoder().decode(APIErrorBody.self, from: Data(#"{"error":{"code":"gone","message":"cursor expired"}}"#.utf8))
        #expect(e.error.code == "gone")
    }

    @Test func commandJSON() throws {
        let o = MailCommand.markRead(threadIds: ["thr_1"], read: true).json(id: "c1")
        #expect(o["type"] == .string("thread.markRead"))
        #expect(o["read"] == .bool(true))
        #expect(o["threadIds"] == .array([.string("thr_1")]))
        #expect(MailCommand.archive(threadIds: ["t"]).json(id: "x")["type"] == .string("thread.archive"))
    }
}
