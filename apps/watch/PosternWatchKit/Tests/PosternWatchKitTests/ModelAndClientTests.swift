import Foundation
import Testing
@testable import PosternWatchKit

/// A transport that answers from a table and records what it was sent.
final class FakeTransport: HubTransport, @unchecked Sendable {
    var answers: [String: (Int, String)] = [:]
    var sent: [URLRequest] = []
    var route: Route = .direct
    var fail: APIError?

    func send(_ request: URLRequest) async throws -> HubResponse {
        sent.append(request)
        if let fail { throw fail }
        let key = "\(request.httpMethod ?? "GET") \(request.url!.path)"
        guard let (status, body) = answers[key] else { return HubResponse(status: 404, body: Data(#"{"error":{"code":"not_found","message":"Not found"}}"#.utf8), route: route) }
        return HubResponse(status: status, body: Data(body.utf8), route: route)
    }
}

func client(_ t: FakeTransport, edge: [String: String] = [:]) -> APIClient {
    APIClient(baseURL: URL(string: "https://mail.example.test")!, token: String(repeating: "t", count: 43), edgeHeaders: edge, transport: t)
}

let threadJSON = #"""
{"threads":[{"id":"thr_1","subject":"Lunch?","snippet":"Shall we","participants":[{"name":"Ada Lovelace","email":"ada@x.test"},{"email":"me@x.test"}],
"lastFrom":{"name":"Ada Lovelace","email":"ada@x.test"},"messageCount":2,"unreadCount":1,"lastMessageAt":"2026-12-05T10:00:00.000Z",
"mailboxIds":["mbx_1"],"folderIds":null,"tagIds":null,"flagged":false,"hasAttachments":false,"inInbox":true,"category":"brandNew","sortKey":"2026-12-05T10:00:00Z"},
{"id":"thr_2","subject":"","snippet":"","participants":null,"lastFrom":{"name":"","email":"news@daily.test"},"messageCount":1,"unreadCount":0,
"lastMessageAt":"2026-12-04T09:00:00Z","mailboxIds":["mbx_2"],"flagged":true,"inInbox":true,"snoozedUntil":""}],"nextCursor":"c2"}
"""#

@Suite struct ModelTests {
    @Test func decodesThreadPageLeniently() throws {
        let page = try APIJSON.decoder().decode(ThreadPage.self, from: Data(threadJSON.utf8))
        #expect(page.threads.count == 2)
        #expect(page.nextCursor == "c2")
        let a = page.threads[0]
        #expect(a.isUnread && a.messageCount == 2 && a.mailboxIds == ["mbx_1"])
        let b = page.threads[1]
        #expect(b.participants.isEmpty && b.flagged && b.snoozedUntil == nil)
        #expect(b.lastFrom.name == nil)
        #expect(MailFormat.subject(b.subject) == "(No Subject)")
    }

    @Test func decodesThreadDetailWithNewestBody() throws {
        let json = #"""
        {"thread":{"id":"thr_1","subject":"Hi","lastFrom":{"email":"a@x.test"},"lastMessageAt":"2026-12-05T10:00:00Z","inInbox":true},
         "messages":[{"id":"msg_1","threadId":"thr_1","mailboxId":"mbx_1","from":{"email":"a@x.test"},"to":[{"email":"me@x.test"}],
           "date":"2026-12-05T10:00:00Z","seen":false,"attachments":[{"id":"att_1","filename":"a.png","contentType":"image/png","inline":true},
           {"id":"att_2","filename":"b.pdf","contentType":"application/pdf","size":10}],"messageIdHeader":"<m1@x.test>"}],
         "newestBody":{"messageId":"msg_1","html":"<p>Hello</p>","text":""}}
        """#
        let d = try APIJSON.decoder().decode(ThreadDetail.self, from: Data(json.utf8))
        #expect(d.messages.count == 1)
        #expect(d.messages[0].fileAttachments.map(\.id) == ["att_2"])
        #expect(d.newestBody?.html == "<p>Hello</p>")
        #expect(d.newestBody?.text == nil)
    }

    @Test func settingsFallBackToDefaults() throws {
        let s = try APIJSON.decoder().decode(Settings.self, from: Data(#"{"account":{"markReadOnOpen":"sometimes"}}"#.utf8))
        #expect(s.account.markReadOnOpen == .immediately)
        #expect(s.account.undoSendSeconds == 10)
        let t = try APIJSON.decoder().decode(Settings.self, from: Data(#"{"account":{"markReadOnOpen":"never","undoSendSeconds":0},"device":{}}"#.utf8))
        #expect(t.account.markReadOnOpen == .never)
        #expect(ReadOnOpen.delay(t.account.markReadOnOpen) == nil)
        #expect(ReadOnOpen.delay(.delay) == 2)
        #expect(t.account.undoSendSeconds == 0)
        #expect(t.account.swipeLeft == .archive && t.account.swipeRight == .read)
        let u = try APIJSON.decoder().decode(Settings.self, from: Data(#"{"account":{"swipeLeft":"trash","swipeRight":"none"}}"#.utf8))
        #expect(u.account.swipeLeft.threadAction == .trash && u.account.swipeRight.threadAction == nil)
    }

    @Test func draftInputEncodesNullIdentity() throws {
        let data = try APIJSON.encoder().encode(DraftInput(subject: "Re: x", html: "<p>Hi</p>"))
        let o = try JSONSerialization.jsonObject(with: data) as! [String: Any]
        #expect(o["identityId"] is NSNull)
        #expect((o["attachmentIds"] as? [Any])?.isEmpty == true)
        #expect(o["id"] == nil)
    }

    @Test func cacheRoundTrip() throws {
        let page = try APIJSON.decoder().decode(ThreadPage.self, from: Data(threadJSON.utf8))
        let cache = InboxCache(hubURL: "https://h.test", threads: page.threads, nextCursor: "c2",
                               mailboxes: [Mailbox(id: "mbx_1", email: "me@x.test", color: "#2f5fe8")], userEmail: "me@x.test",
                               savedAt: Date(timeIntervalSince1970: 1_800_000_000))
        let back = try #require(InboxCache.decode(try cache.encoded()))
        #expect(back == cache)
    }

    @Test func hexColours() {
        #expect(HexColor.rgb("#ff0000")! == (1, 0, 0))
        #expect(HexColor.rgb("0f0")! == (0, 1, 0))
        #expect(HexColor.rgb("nope") == nil)
    }
}

@Suite struct ClientTests {
    @Test func sendsAuthCsrfAndGatewayHeaders() async throws {
        let t = FakeTransport()
        t.answers["GET /api/v1/threads"] = (200, threadJSON)
        let (page, route) = try await client(t, edge: ["CF-Access-Client-Id": "id"]).threads(view: "inbox", cursor: "c1", limit: 20)
        #expect(page.threads.count == 2 && route == .direct)
        let r = try #require(t.sent.first)
        #expect(r.value(forHTTPHeaderField: "Authorization") == "Bearer " + String(repeating: "t", count: 43))
        #expect(r.value(forHTTPHeaderField: "X-MC-Client") == "watchos")
        #expect(r.value(forHTTPHeaderField: "CF-Access-Client-Id") == "id")
        let q = URLComponents(url: r.url!, resolvingAgainstBaseURL: false)!.queryItems!
        #expect(q.contains(.init(name: "view", value: "inbox")) && q.contains(.init(name: "cursor", value: "c1")) && q.contains(.init(name: "limit", value: "20")))
    }

    @Test func mapsErrors() async {
        let t = FakeTransport()
        t.answers["GET /api/v1/auth/session"] = (401, #"{"error":{"code":"unauthorized","message":"Signed out"}}"#)
        do {
            _ = try await client(t).session()
            Issue.record("expected an error")
        } catch let e as APIError {
            #expect(e.isUnauthorized)
        } catch { Issue.record("\(error)") }

        t.answers["GET /api/v1/counts"] = (302, "")
        await #expect(throws: APIError.gateway) { _ = try await client(t).counts() }

        t.fail = .transport("offline")
        do {
            _ = try await client(t).counts()
        } catch let e as APIError {
            #expect(e.isUnreachable)
        } catch { Issue.record("\(error)") }
    }

    /// Zero-access: a locked Hub sends the user to the iPhone, which can unlock it.
    @Test func lockedHub() async {
        let t = FakeTransport()
        t.answers["GET /api/v1/counts"] = (423, #"{"error":{"code":"locked","message":"Your data is locked."}}"#)
        do {
            _ = try await client(t).counts()
            Issue.record("expected an error")
        } catch let e as APIError {
            #expect(e.isLocked)
            #expect(!e.isUnauthorized)
            #expect(e.errorDescription == "Open Postern on your iPhone to unlock your mail.")
        } catch { Issue.record("\(error)") }
    }

    @Test func commandBatchFailsOnFirstRefusal() async throws {
        let t = FakeTransport()
        t.answers["POST /api/v1/commands"] = (200, #"{"results":[{"id":"a","ok":true},{"id":"b","ok":false,"error":{"code":"not_found","message":"Gone"}}]}"#)
        await #expect(throws: APIError.server(status: 200, code: "not_found", message: "Gone")) {
            try await client(t).run([.archive(threadIds: ["thr_1"]), .flag(threadIds: ["thr_2"], flagged: true)], ids: ["a", "b"])
        }
        let body = try JSONSerialization.jsonObject(with: t.sent[0].httpBody!) as! [String: Any]
        let cmds = body["commands"] as! [[String: Any]]
        #expect(cmds[0]["type"] as? String == "thread.archive" && cmds[0]["id"] as? String == "a")
        #expect(cmds[1]["flagged"] as? Bool == true)
    }

    @Test func pathsAreEscaped() {
        let c = client(FakeTransport())
        let r = c.request("GET", "/api/v1/threads/\(APIClient.escape("thr/../x"))")
        #expect(r.url!.absoluteString == "https://mail.example.test/api/v1/threads/thr%2F..%2Fx")
    }
}

@Suite struct CommandTests {
    let t = ThreadSummary(id: "thr_1", subject: "Hi", lastFrom: Address(email: "a@x.test"), unreadCount: 2)

    @Test func json() {
        let until = Date(timeIntervalSince1970: 1_800_000_000)
        let o = MailCommand.snooze(threadIds: ["thr_1"], until: until).json(id: "x")
        #expect(o["type"] == .string("thread.snooze"))
        #expect(o["until"] == .string(APIJSON.formatDate(until)))
        #expect(MailCommand.snooze(threadIds: ["thr_1"], until: nil).json(id: "x")["until"] == .null)
        #expect(MailCommand.markRead(threadIds: ["a", "b"], read: false).json(id: "x")["threadIds"] == .array([.string("a"), .string("b")]))
    }

    @Test func actionsFollowState() {
        #expect(ThreadAction.toggleRead.command(for: t) == .markRead(threadIds: ["thr_1"], read: true))
        #expect(ThreadAction.toggleRead.title(for: t) == "Mark as Read")
        var read = t
        read.unreadCount = 0
        #expect(ThreadAction.toggleRead.command(for: read) == .markRead(threadIds: ["thr_1"], read: false))
        #expect(ThreadAction.toggleStar.command(for: t) == .flag(threadIds: ["thr_1"], flagged: true))
        #expect(ThreadAction.snooze.command(for: t) == nil)
    }

    @Test func inboxListAppliesAndRestores() throws {
        var list = InboxList()
        let page = try APIJSON.decoder().decode(ThreadPage.self, from: Data(threadJSON.utf8))
        list.replaceFirstPage(page)
        #expect(list.threads.map(\.id) == ["thr_1", "thr_2"] && list.hasMore)
        let before = list.apply(.archive(threadIds: ["thr_1"]))
        #expect(list.threads.map(\.id) == ["thr_2"])
        // A refresh that still lists the archived thread (the Hub hasn't caught up) keeps it hidden.
        list.replaceFirstPage(page)
        #expect(list.threads.map(\.id) == ["thr_2"])
        list.restore(before, ids: ["thr_1"])
        #expect(list.threads.map(\.id) == ["thr_1", "thr_2"])
        list.apply(.markRead(threadIds: ["thr_1"], read: true))
        #expect(list.thread("thr_1")?.isUnread == false)
        #expect(list.unreadCount == 0)
        list.appendPage(ThreadPage(threads: [ThreadSummary(id: "thr_2", subject: "dup", lastFrom: Address(email: "x@x.test")), ThreadSummary(id: "thr_3", subject: "c", lastFrom: Address(email: "x@x.test"))], nextCursor: nil))
        #expect(list.threads.map(\.id) == ["thr_1", "thr_2", "thr_3"] && !list.hasMore)
    }
}
