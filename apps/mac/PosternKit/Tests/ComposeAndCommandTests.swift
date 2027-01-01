import AppKit
import Foundation
import Testing
@testable import PosternKit

private func folder(_ id: String, _ mailbox: String, _ role: String) throws -> Folder {
    try JSONDecoder().decode(Folder.self, from: Data(#"{"id":"\#(id)","mailboxId":"\#(mailbox)","name":"\#(id)","path":"\#(id)","role":"\#(role)","selectable":true,"unreadCount":0,"totalCount":0,"favorite":false,"hidden":false,"sortOrder":0}"#.utf8))
}

private func summary(_ id: String, inbox: Bool, folders: [String], flagged: Bool = false, unread: Int = 0, snoozed: String? = nil, tags: [String] = []) throws -> ThreadSummary {
    let snooze = snoozed.map { #","snoozedUntil":"\#($0)""# } ?? ""
    let f = folders.map { "\"\($0)\"" }.joined(separator: ",")
    let t = tags.map { "\"\($0)\"" }.joined(separator: ",")
    let json = #"{"id":"\#(id)","subject":"s","snippet":"","participants":[],"lastFrom":{"email":"a@b.test"},"messageCount":1,"unreadCount":\#(unread),"lastMessageAt":"2026-12-04T09:30:00.000Z","mailboxIds":["mbx_1"],"folderIds":[\#(f)],"tagIds":[\#(t)],"flagged":\#(flagged),"hasAttachments":false,"draftCount":0,"inInbox":\#(inbox),"pinned":false,"muted":false,"category":"people","isVip":false,"screened":false\#(snooze)}"#
    return try APIJSON.decoder().decode(ThreadSummary.self, from: Data(json.utf8))
}

private func index() throws -> FolderIndex {
    FolderIndex([
        try folder("inb", "mbx_1", "inbox"), try folder("arc", "mbx_1", "archive"), try folder("trs", "mbx_1", "trash"),
        try folder("spm", "mbx_1", "spam"), try folder("prj", "mbx_1", "custom"), try folder("all", "mbx_1", "all"),
    ])
}

@Suite("Command batches")
struct CommandBatchTests {
    @Test func jsonMatchesTheHubsCommandStruct() throws {
        let until = try #require(APIJSON.parseDate("2026-12-06T08:00:00.000Z"))
        #expect(MailCommand.snooze(threadIds: ["t1"], until: until).json(id: "c1") == [
            "id": .string("c1"), "type": .string("thread.snooze"), "threadIds": .array([.string("t1")]), "until": .string("2026-12-06T08:00:00.000Z"),
        ])
        // Clearing sends an explicit null.
        #expect(MailCommand.snooze(threadIds: ["t1"], until: nil).json(id: "c1")["until"] == .null)
        #expect(MailCommand.followUp(threadIds: ["t1"], at: nil).json(id: "c").count == 4)
        #expect(MailCommand.tag(threadIds: ["t1"], tagId: "tag_1", add: false).json(id: "c")["tagId"] == .string("tag_1"))
        #expect(MailCommand.tag(threadIds: ["t1"], tagId: "tag_1", add: false).json(id: "c")["add"] == .bool(false))
        #expect(MailCommand.move(threadIds: ["t1"], folderId: "f").json(id: "c")["folderId"] == .string("f"))
        #expect(MailCommand.senderScreen(email: "x@y.test", decision: "block").json(id: "c") == [
            "id": .string("c"), "type": .string("sender.screen"), "email": .string("x@y.test"), "decision": .string("block"),
        ])
        // Singular threadId for unsubscribe, messageId for invites.
        #expect(MailCommand.unsubscribe(threadId: "t9").json(id: "c")["threadId"] == .string("t9"))
        #expect(MailCommand.unsubscribe(threadId: "t9").json(id: "c")["threadIds"] == nil)
        #expect(MailCommand.inviteRespond(messageId: "m1", response: "accepted").json(id: "c")["response"] == .string("accepted"))
        #expect(MailCommand.messageTrash(messageIds: ["m1"]).json(id: "c")["messageIds"] == .array([.string("m1")]))
        #expect(MailCommand.senderAllowImages(email: "@shop.test", allow: true).json(id: "c")["allow"] == .bool(true))
    }

    @Test func batchEncodesAsCommandsArray() throws {
        struct Batch: Encodable { var commands: [[String: JSONValue]] }
        let data = try APIJSON.encoder().encode(Batch(commands: [MailCommand.archive(threadIds: ["a", "b"]).json(id: "x")]))
        let back = try JSONDecoder().decode([String: [[String: JSONValue]]].self, from: data)
        #expect(back["commands"]?.first?["type"] == .string("thread.archive"))
        #expect(back["commands"]?.first?["threadIds"] == .array([.string("a"), .string("b")]))
    }
}

@Suite("Undo")
struct UndoTests {
    @Test func archiveIsUndoneByMovingBackToTheInbox() throws {
        let f = try index()
        let a = try summary("a", inbox: true, folders: ["inb"])
        let b = try summary("b", inbox: false, folders: ["arc"])
        let inv = Inverse.of(.archive(threadIds: ["a", "b"]), before: [a, b], folders: f)
        #expect(inv == [.moveToInbox(threadIds: ["a"])])
    }

    @Test func trashReturnsEachThreadWhereItWas() throws {
        let f = try index()
        let inbox = try summary("i", inbox: true, folders: ["inb"])
        let project = try summary("p", inbox: false, folders: ["prj", "all"])
        let archived = try summary("r", inbox: false, folders: ["arc", "all"])
        let inv = try #require(Inverse.of(.trash(threadIds: ["i", "p", "r"]), before: [inbox, project, archived], folders: f))
        #expect(inv.contains(.moveToInbox(threadIds: ["i"])))
        #expect(inv.contains(.move(threadIds: ["p"], folderId: "prj")))
        #expect(inv.contains(.archive(threadIds: ["r"])))
    }

    @Test func flagReadTagSnoozeAndMute() throws {
        let f = try index()
        let a = try summary("a", inbox: true, folders: ["inb"], flagged: true, unread: 2, snoozed: "2026-12-10T08:00:00.000Z", tags: ["t1"])
        let b = try summary("b", inbox: true, folders: ["inb"])
        #expect(Inverse.of(.flag(threadIds: ["a", "b"], flagged: true), before: [a, b], folders: f) == [.flag(threadIds: ["b"], flagged: false)])
        #expect(Inverse.of(.markRead(threadIds: ["a", "b"], read: true), before: [a, b], folders: f) == [.markRead(threadIds: ["a"], read: false)])
        #expect(Inverse.of(.tag(threadIds: ["a", "b"], tagId: "t1", add: true), before: [a, b], folders: f) == [.tag(threadIds: ["b"], tagId: "t1", add: false)])
        let until = Date(timeIntervalSince1970: 2_000_000_000)
        let snoozeUndo = try #require(Inverse.of(.snooze(threadIds: ["a", "b"], until: until), before: [a, b], folders: f))
        #expect(snoozeUndo.contains(.snooze(threadIds: ["a"], until: a.snoozedUntil)))
        #expect(snoozeUndo.contains(.snooze(threadIds: ["b"], until: nil)))
        // Mute archives as well: undo unmutes and brings it back.
        #expect(Inverse.of(.mute(threadIds: ["b"], muted: true), before: [b], folders: f) == [.mute(threadIds: ["b"], muted: false), .moveToInbox(threadIds: ["b"])])
    }

    @Test func spamAndPermanentDelete() throws {
        let f = try index()
        let a = try summary("a", inbox: true, folders: ["inb"])
        #expect(Inverse.of(.spam(threadIds: ["a"], spam: true), before: [a], folders: f) == [.moveToInbox(threadIds: ["a"])])
        #expect(Inverse.of(.spam(threadIds: ["a"], spam: false), before: [a], folders: f) == [.spam(threadIds: ["a"], spam: true)])
        #expect(Inverse.of(.delete(threadIds: ["a"]), before: [a], folders: f) == nil)
        #expect(Inverse.of(.senderScreen(email: "x@y", decision: "block"), before: [], folders: f) == [
            .senderScreen(email: "x@y", decision: "allow"), .senderBlock(email: "x@y", blocked: false),
        ])
        // Screening out moved the sender's held and Inbox mail to Spam: undo brings it back.
        var held = try summary("h", inbox: false, folders: ["inb"])
        held.screened = true
        held.participants = [Address(email: "X@y")]
        var other = try summary("o", inbox: true, folders: ["inb"])
        other.participants = [Address(email: "someone@else")]
        #expect(Inverse.of(.senderScreen(email: "x@y", decision: "block"), before: [held, other], folders: f) == [
            .senderScreen(email: "x@y", decision: "allow"), .senderBlock(email: "x@y", blocked: false), .spam(threadIds: ["h"], spam: false),
        ])
        #expect(Inverse.of(.senderScreen(email: "x@y", decision: "allow"), before: [], folders: f) == nil)
    }

    @Test func optimisticChangesDecideListMembership() throws {
        let f = try index()
        let a = try summary("a", inbox: true, folders: ["inb"])
        let archived = try #require(Optimistic.apply(.archive(threadIds: ["a"]), to: a, folders: f))
        #expect(!ThreadQuery(view: "inbox").mayContain(archived, folders: f))
        #expect(ThreadQuery(view: "archive").mayContain(archived, folders: f))
        let trashed = try #require(Optimistic.apply(.trash(threadIds: ["a"]), to: a, folders: f))
        #expect(ThreadQuery(view: "trash").mayContain(trashed, folders: f))
        #expect(!ThreadQuery(view: "archive").mayContain(trashed, folders: f))
        #expect(!ThreadQuery(view: "all").mayContain(trashed, folders: f))
        let snoozed = try #require(Optimistic.apply(.snooze(threadIds: ["a"], until: Date().addingTimeInterval(3600)), to: a, folders: f))
        #expect(!ThreadQuery(view: "inbox").mayContain(snoozed, folders: f))
        #expect(ThreadQuery(view: "snoozed").mayContain(snoozed, folders: f))
        let moved = try #require(Optimistic.apply(.move(threadIds: ["a"], folderId: "prj"), to: a, folders: f))
        #expect(ThreadQuery(view: "folder:prj").mayContain(moved, folders: f))
        #expect(!moved.inInbox)
        #expect(Optimistic.apply(.delete(threadIds: ["a"]), to: a, folders: f) == nil)
        // Commands for other threads leave it alone.
        #expect(Optimistic.apply(.archive(threadIds: ["zzz"]), to: a, folders: f) == a)
    }
}

@Suite("Draft HTML")
struct DraftHTMLTests {
    /// The layout the Hub's prefill writes (hub/internal/mail/compose/prefill.go).
    static let hubReply = """
    <p><br></p>
    <div class="mc-signature" data-mc-signature="idn_1"><p>Pat</p></div><div class="mc-quote">
    <div class="mc-attribution">On Mon, 2 Jan 2006 at 15:04, Alex <alex@a.test> wrote:</div>
    <blockquote type="cite" style="margin:0 0 0 .8ex;border-left:1px solid #ccc;padding-left:1ex">
    <p>Original</p>
    </blockquote>
    </div>
    """

    @Test func splitsTheHubsReply() {
        let p = DraftHTML.split(Self.hubReply, reply: true)
        #expect(p.body == DraftHTML.emptyBody)
        #expect(p.signature == "<p>Pat</p>")
        #expect(p.quote.hasPrefix(#"<div class="mc-quote">"#))
        #expect(p.quote.contains("<p>Original</p>"))
        #expect(DraftHTML.quoteInner(p.quote).hasPrefix(#"<div class="mc-attribution">"#))
    }

    /// The German attribution line the Hub writes for German users (FEATURE-DEPTH bug 41).
    @Test func findsTheGermanAttributionLine() {
        let bare = "<p>Gerne.</p><p>Am Mo., 2. Nov. 2026 um 11:04 schrieb Bob &lt;bob@b.test&gt;:</p><blockquote><p>Hallo</p></blockquote>"
        let p = DraftHTML.split(bare, reply: true)
        #expect(p.body == "<p>Gerne.</p>")
        #expect(p.quote.contains("schrieb Bob"))
        // "schrieb" in a sentence is the user's own text.
        #expect(DraftHTML.split("<p>Er schrieb mir gestern das hier</p><blockquote><p>Zitat</p></blockquote>", reply: true).quote.isEmpty)
    }

    @Test func joinRoundTrips() {
        let parts = DraftHTML.Parts(body: "<p>Hello <b>there</b></p>", signature: "<p>Pat</p>", quote: #"<div class="mc-quote"><blockquote>x</blockquote></div>"#)
        let html = DraftHTML.join(parts)
        #expect(html == #"<p>Hello <b>there</b></p><div class="mc-signature" data-mc-signature="1" data-signature="1"><p>Pat</p></div><div class="mc-quote"><blockquote>x</blockquote></div>"#)
        #expect(DraftHTML.split(html, reply: true) == parts)
    }

    @Test func removedSignatureLeavesAMarker() {
        let html = DraftHTML.join(.init(body: "<p>Hi</p>", signatureRemoved: true))
        #expect(html == #"<p>Hi</p><span data-mc-signature="none"></span>"#)
        let back = DraftHTML.split(html)
        #expect(back.signatureRemoved)
        #expect(back.body == "<p>Hi</p>")
    }

    @Test func typedBlockquoteStaysInANewMessage() {
        let html = "<p>As they say:</p><blockquote>wisdom</blockquote>"
        #expect(DraftHTML.split(html).body == html)
        #expect(DraftHTML.split(html).quote == "")
    }

    @Test func forwardAndEditingTheQuote() {
        let fwd = #"<p><br></p><div class="mc-forward">---------- Forwarded message ---------<br>From: A<br><img src="https://track.test/p.gif" alt="Logo"><script>x()</script></div>"#
        let p = DraftHTML.split(fwd, reply: true)
        #expect(p.quote.hasPrefix(#"<div class="mc-forward">"#))
        let editable = DraftHTML.quoteForEditing(p.quote)
        #expect(editable.contains("[Logo]"))
        #expect(!editable.contains("<img"))
        #expect(!editable.contains("script"))
    }

    @Test func emptyBodies() {
        #expect(DraftHTML.split("").bodyIsEmpty)
        #expect(DraftHTML.split("<p><br></p>").bodyIsEmpty)
        #expect(!DraftHTML.split("<p>x</p>").bodyIsEmpty)
        #expect(DraftHTML.mapImageSources(#"<img src="blob:1">"#, ["blob:1": "cid:u1@postern"]) == #"<img src="cid:u1@postern">"#)
    }
}

@Suite("Compose HTML")
@MainActor
struct ComposeHTMLTests {
    let font = NSFont.systemFont(ofSize: 13)

    @Test func paragraphsAndInlineStyles() {
        let s = NSMutableAttributedString(string: "Hello bold and italic\n\nSecond <line> & more", attributes: [.font: font])
        s.addAttribute(.font, value: NSFontManager.shared.convert(font, toHaveTrait: .boldFontMask), range: NSRange(location: 6, length: 4))
        s.addAttribute(.font, value: NSFontManager.shared.convert(font, toHaveTrait: .italicFontMask), range: NSRange(location: 15, length: 6))
        let html = RichTextHTML.html(from: s)
        #expect(html == "<p>Hello <b>bold</b> and <i>italic</i></p><p><br></p><p>Second &lt;line&gt; &amp; more</p>")
    }

    @Test func linksUnderlineStrike() {
        let s = NSMutableAttributedString(string: "see site, under, gone", attributes: [.font: font])
        s.addAttribute(.link, value: URL(string: "https://example.com/a?b=1&c=2")!, range: NSRange(location: 4, length: 4))
        s.addAttribute(.underlineStyle, value: NSUnderlineStyle.single.rawValue, range: NSRange(location: 10, length: 5))
        s.addAttribute(.strikethroughStyle, value: NSUnderlineStyle.single.rawValue, range: NSRange(location: 17, length: 4))
        let html = RichTextHTML.html(from: s)
        #expect(html == #"<p>see <a href="https://example.com/a?b=1&amp;c=2">site</a>, <u>under</u>, <s>gone</s></p>"#)
        // Unsafe schemes are dropped, the text stays.
        let bad = NSMutableAttributedString(string: "x", attributes: [.link: URL(string: "javascript:alert(1)")!])
        #expect(RichTextHTML.html(from: bad) == "<p>x</p>")
    }

    @Test func listsAndQuotes() {
        let bullets = NSTextList(markerFormat: .disc, options: 0)
        let numbers = NSTextList(markerFormat: .decimal, options: 0)
        let s = NSMutableAttributedString()
        func para(_ text: String, _ lists: [NSTextList] = [], quote: Int = 0) {
            let p = NSMutableParagraphStyle()
            p.textLists = lists
            var a: [NSAttributedString.Key: Any] = [.font: font, .paragraphStyle: p]
            if quote > 0 { a[.posternQuote] = quote }
            s.append(NSAttributedString(string: text + "\n", attributes: a))
        }
        para("Intro")
        para("\t•\tone", [bullets])
        para("\t•\ttwo", [bullets])
        para("\t1.\tnested", [bullets, numbers])
        para("\t•\tthree", [bullets])
        para("quoted", quote: 1)
        para("after")
        let html = RichTextHTML.html(from: s)
        #expect(html == #"<p>Intro</p><ul><li>one</li><li>two<ol><li>nested</li></ol></li><li>three</li></ul><blockquote type="cite"><p>quoted</p></blockquote><p>after</p>"#)
    }

    @Test func inlineImagesBecomeCidReferences() {
        let att = InlineImageAttachment()
        att.contentId = "upl_1@postern"
        att.filename = "chart.png"
        let s = NSMutableAttributedString(string: "Look: ", attributes: [.font: font])
        s.append(NSAttributedString(attachment: att))
        #expect(RichTextHTML.html(from: s) == #"<p>Look: <img src="cid:upl_1@postern" alt="chart"></p>"#)
    }

    @Test func spacesAndEmptyText() {
        #expect(RichTextHTML.html(from: NSAttributedString(string: "")) == DraftHTML.emptyBody)
        #expect(RichTextHTML.escapeText("a  b   c") == "a &nbsp;b &nbsp; c")
    }

    @Test func readsHTMLBackIntoText() {
        let (text, images) = RichTextHTML.attributedString(from: #"<p>Hi <b>you</b></p><blockquote type="cite"><p>old</p></blockquote><p><img src="cid:x@postern"></p>"#)
        #expect(images == ["cid:x@postern"])
        #expect(text.string.contains("Hi you"))
        let html = RichTextHTML.html(from: text)
        #expect(html.contains("<b>you</b>"))
        #expect(html.contains(#"<blockquote type="cite"><p>old</p></blockquote>"#))
    }
}

@Suite("Time presets")
struct TimePresetTests {
    var cal: Calendar {
        var c = Calendar(identifier: .gregorian)
        c.timeZone = TimeZone(identifier: "Europe/Berlin")!
        return c
    }

    func date(_ s: String) -> Date {
        var c = DateComponents()
        let p = s.split(whereSeparator: { "- :".contains($0) }).map { Int($0)! }
        c.year = p[0]; c.month = p[1]; c.day = p[2]; c.hour = p[3]; c.minute = p[4]; c.second = 0
        return cal.date(from: c)!
    }

    @Test func snoozeOnAWednesdayMorning() {
        // Wednesday 2 December 2026, 10:15.
        let now = date("2026-12-02 10:15")
        let p = TimePresets.snooze(now: now, calendar: cal)
        #expect(p.map(\.id) == ["laterToday", "thisEvening", "tomorrow", "thisWeekend", "nextWeek", "nextMonth"])
        #expect(p[0].date == date("2026-12-02 13:00"))
        #expect(p[1].date == date("2026-12-02 18:00"))
        #expect(p[2].date == date("2026-12-03 08:00"))
        #expect(p[3].date == date("2026-12-05 09:00"))
        #expect(p[4].date == date("2026-12-07 08:00"))
        #expect(p[5].date == date("2027-01-02 08:00"))
    }

    @Test func snoozeLateOnSunday() {
        let now = date("2026-12-06 21:00")
        let p = TimePresets.snooze(now: now, calendar: cal)
        #expect(p.map(\.id) == ["tomorrow", "nextWeek", "nextMonth"])
        #expect(p[1].date == date("2026-12-14 08:00")) // not tomorrow's Monday
    }

    @Test func parsesCommonPhrases() {
        let now = date("2026-12-02 10:15")
        #expect(TimePresets.parse("tomorrow 9am", now: now, calendar: cal) == date("2026-12-03 09:00"))
        #expect(TimePresets.parse("friday", now: now, calendar: cal) == date("2026-12-04 08:00"))
        #expect(TimePresets.parse("next monday at 14:30", now: now, calendar: cal) == date("2026-12-07 14:30"))
        #expect(TimePresets.parse("in 3 days", now: now, calendar: cal) == date("2026-12-05 08:00"))
        #expect(TimePresets.parse("in 2 hours", now: now, calendar: cal) == now.addingTimeInterval(7200))
        #expect(TimePresets.parse("dec 24", now: now, calendar: cal) == date("2026-12-24 08:00"))
        #expect(TimePresets.parse("2027-01-15", now: now, calendar: cal) == date("2027-01-15 08:00"))
        #expect(TimePresets.parse("5pm", now: now, calendar: cal) == date("2026-12-02 17:00"))
        #expect(TimePresets.parse("", now: now, calendar: cal) == nil)
        #expect(TimePresets.parse("2020-01-01", now: now, calendar: cal) == nil)
    }
}

@Suite("Compose models")
struct ComposeModelTests {
    @Test func decodesDraftOutboxIdentityContact() throws {
        let draft = try APIJSON.decoder().decode(Draft.self, from: Data(#"{"id":"drf_01","identityId":"idn_1","to":[{"name":"Alex","email":"alex@a.test"}],"cc":null,"bcc":[],"subject":"Re: Hi","html":"<p>x</p>","text":"x","attachments":[{"id":"upl_1","filename":"a.pdf","contentType":"application/pdf","size":120}],"replyMode":"reply","inReplyToMessageId":"msg_1","threadId":"thr_1","createdAt":"2026-12-04T09:30:00.000Z","updatedAt":"2026-12-04T09:31:00.123Z","lastDeviceId":"dev_1"}"#.utf8))
        #expect(draft.cc.isEmpty)
        #expect(draft.replyMode == .reply)
        #expect(draft.updatedAtRaw == "2026-12-04T09:31:00.123Z")
        #expect(draft.input.attachmentIds == ["upl_1"])
        #expect(draft.input.baseUpdatedAt == "2026-12-04T09:31:00.123Z")

        let item = try APIJSON.decoder().decode(OutboxItem.self, from: Data(#"{"owner":"device","id":"obx_1","draftId":"drf_01","identityId":"idn_1","subject":"Hi","to":[{"email":"a@b.test"}],"status":"scheduled","sendAt":"2026-12-04T09:31:10.000Z","isUndoWindow":true,"createdAt":"2026-12-04T09:31:00.000Z"}"#.utf8))
        #expect(item.isUndoWindow)
        #expect(item.status == .scheduled)

        let identity = try JSONDecoder().decode(Identity.self, from: Data(#"{"id":"idn_1","mailboxId":"mbx_1","email":"you@work.test","name":"You","signatureHtml":"<p>— You</p>","isDefault":true,"sortOrder":0}"#.utf8))
        #expect(identity.label == "You <you@work.test>")

        let contact = try JSONDecoder().decode(Contact.self, from: Data(#"{"id":"ctc_1","emails":["a@b.test"],"vip":false,"blocked":false,"allowImages":true,"screening":"allowed","messageCount":3,"sentCount":1}"#.utf8))
        #expect(contact.name == nil)
    }

    @Test func draftInputEncodesNullIdentityAndSkipsEmptyOptionals() throws {
        let data = try APIJSON.encoder().encode(DraftInput(id: "drf_x", to: [Address(email: "a@b.test")], subject: "Hi", html: "<p>x</p>"))
        let o = try JSONDecoder().decode([String: JSONValue].self, from: data)
        #expect(o["identityId"] == .null)
        #expect(o["replyMode"] == nil)
        #expect(o["attachmentIds"] == .array([]))
        let send = try JSONDecoder().decode([String: JSONValue].self, from: APIJSON.encoder().encode(SendRequest(undoSeconds: 10)))
        #expect(send == ["undoSeconds": .number(10)])
    }

    @Test func messageCarriesInviteAndUnsubscribe() throws {
        let m = try APIJSON.decoder().decode(Message.self, from: Data(#"{"id":"m","threadId":"t","mailboxId":"mb","folderIds":[],"from":{"email":"news@x.test"},"to":[],"cc":[],"bcc":[],"replyTo":[],"subject":"s","date":"2026-12-04T09:30:00Z","snippet":"","seen":true,"flagged":false,"answered":false,"isDraft":false,"tagIds":[],"attachments":[],"size":10,"messageIdHeader":"<a@b>","references":["<z@b>"],"listUnsubscribe":{"url":"https://x.test/u","oneClick":true},"warnings":[],"invite":{"method":"REQUEST","uid":"u1","summary":"Sync","start":"2026-12-08T15:00:00Z","end":"2026-12-08T15:30:00Z","allDay":false,"attendees":[{"email":"you@work.test","status":"needs-action"}],"myStatus":"needs-action"},"bodyState":"available"}"#.utf8))
        #expect(m.listUnsubscribe?.oneClick == true)
        #expect(m.invite?.canRespond == true)
        #expect(m.invite?.attendees.count == 1)
        #expect(m.references == ["<z@b>"])
    }
}

@Suite("Undo with the Hub's restore")
@MainActor
struct RestoreTests {
    private func store(restore: Bool) throws -> MailStore {
        let store = MailStore(api: APIClient(baseURL: URL(string: "https://undo.invalid")!, token: nil), listens: false)
        let capabilities = restore ? #""commandRestore""# : ""
        store.hub = try APIJSON.decoder().decode(HubInfo.self, from: Data(#"{"name":"H","version":"1","apiVersion":1,"setupRequired":false,"capabilities":[\#(capabilities)],"auth":{"password":true,"passkeys":false,"registration":"invite"}}"#.utf8))
        return store
    }

    @Test func aHubWithRestoreTakesTheCommandBack() throws {
        let store = try store(restore: true)
        let archived = try summary("r", inbox: false, folders: ["arc"])
        store.remember([archived])
        let inverse = try #require(store.inverse(for: [.trash(threadIds: ["r"])], ids: ["c1"]))
        #expect(inverse == [.restore(commandId: "c1", before: [archived], read: false)])
        #expect(inverse[0].json(id: "u")["commandId"] == .string("c1"))
        // Undone: shown where it was, at once.
        var moved = archived
        moved.folderIds = ["trs"]
        let back = try #require(Optimistic.apply(inverse[0], to: moved, folders: try index()))
        #expect(back.folderIds == ["arc"])
        // Redo is the original command.
        #expect(store.inverse(for: inverse, ids: ["c2"]) == [.trash(threadIds: ["r"])])
        // Single messages can be taken back too.
        #expect(store.inverse(for: [.messageTrash(messageIds: ["m"])], ids: ["c3"]) != nil)
        #expect(store.inverse(for: [.mute(threadIds: ["r"], muted: true)], ids: ["c4"])?.first == .mute(threadIds: ["r"], muted: false))
    }

    @Test func anOlderHubGetsTheInverseCommands() throws {
        let store = try store(restore: false)
        store.remember([try summary("i", inbox: true, folders: ["inb"])])
        #expect(store.inverse(for: [.archive(threadIds: ["i"])], ids: ["c1"]) == [.moveToInbox(threadIds: ["i"])])
        #expect(store.inverse(for: [.messageTrash(messageIds: ["m"])], ids: ["c2"]) == nil)
    }
}
