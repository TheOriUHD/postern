import Foundation
import Testing
@testable import PosternWatchKit

@Suite struct PlainTextTests {
    @Test func paragraphsListsAndEntities() {
        let html = """
        <html><head><style>p{color:red}</style><title>x</title></head><body>
        <p>Hello&nbsp;Ada,</p><p>Here&#39;s the list &amp; more:</p>
        <ul><li>One</li><li>Two &#x1F600;</li></ul>
        <div>Thanks<br>Grace</div>
        </body></html>
        """
        let b = PlainText.body(html: html, text: nil)
        #expect(b.text == "Hello Ada,\n\nHere's the list & more:\n\n• One\n• Two 😀\n\nThanks\nGrace")
        #expect(b.imageCount == 0 && !b.truncated)
    }

    @Test func dropsQuotedHistoryInHTML() {
        let html = """
        <p>Sure, see you then.</p>
        <div class="gmail_quote"><div>On Tue, Ada wrote:</div><blockquote><p>Lunch at noon?</p><div><div>nested</div></div></blockquote></div>
        <p>after</p>
        """
        let b = PlainText.body(html: html, text: nil)
        #expect(b.text == "Sure, see you then.\n\nafter")
    }

    @Test func dropsPosternQuoteAndBlockquote() {
        let html = #"<p>Yes!</p><div class="mc-quote"><div class="mc-attribution">On x wrote:</div><blockquote type="cite"><p>q</p></blockquote></div>"#
        #expect(PlainText.body(html: html, text: nil).text == "Yes!")
    }

    @Test func countsPicturesButNotPixels() {
        let html = #"<p>Look</p><img src="cid:a"><img src="https://t.test/p.gif" width="1" height="1"><img src="https://x.test/b.png">"#
        let b = PlainText.body(html: html, text: nil)
        #expect(b.imageCount == 2)
        #expect(b.text == "Look")
    }

    @Test func plainTextQuotesAndInvisiblePadding() {
        let text = "Great, thanks!\u{200C}\u{034F}\n\nOn Mon, 1 Dec 2026, Ada <ada@x.test> wrote:\n> Did it work?\n>\n> A."
        #expect(PlainText.body(html: nil, text: text).text == "Great, thanks!")
        let outlook = "Ok\n\n-----Original Message-----\nFrom: Ada\nSent: Monday"
        #expect(PlainText.body(html: nil, text: outlook).text == "Ok")
        // Only quotes: keep them rather than show nothing.
        #expect(PlainText.body(html: nil, text: "> just a quote").text == "> just a quote")
    }

    @Test func shortensLongLinks() {
        let s = PlainText.shortenLinks("Read https://www.example.com/a/very/long/path?utm_source=x now or https://x.test")
        #expect(s == "Read example.com/… now or https://x.test")
    }

    @Test func truncatesLongBodies() {
        let long = String(repeating: "word ", count: 2000)
        let b = PlainText.body(html: nil, text: long, limit: 100)
        #expect(b.truncated && b.text.hasSuffix("…") && b.text.count <= 101)
    }

    @Test func subjectNotRepeated() {
        #expect(MailFormat.preview(snippet: "Aggregation theory, revisited Lorem ipsum", subject: "Aggregation theory, revisited") == "Lorem ipsum")
        #expect(MailFormat.preview(snippet: "Hi there", subject: "Hi") == "Hi there")
        let b = PlainText.droppingLeadingSubject(PlainBody(text: "Aggregation theory, revisited\n\nLorem ipsum"), subject: "Aggregation  theory, revisited")
        #expect(b.text == "Lorem ipsum")
        #expect(PlainText.droppingLeadingSubject(PlainBody(text: "Only line"), subject: "Only line").text == "Only line")
    }

    @Test func fallsBackToTextWhenHTMLIsOnlyPictures() {
        let b = PlainText.body(html: #"<img src="cid:x">"#, text: "The offer is inside.")
        #expect(b.text == "The offer is inside." && b.imageCount == 1)
    }
}

@Suite struct ReplyTests {
    let prefill = DraftInput(identityId: "idt_1", to: [Address(name: "Ada Lovelace", email: "ada@x.test")], subject: "Re: Lunch",
                             html: "<p><br></p>\n<div class=\"mc-quote\">quoted</div>", replyMode: .reply, inReplyToMessageId: "msg_1",
                             inReplyToHeader: "m1@x.test", referencesHeader: ["m1@x.test"])

    @Test func putsTextFirstAndKeepsTheRest() {
        let d = QuickReply.draft(text: "Yes <b>please</b>\n\nSee you & bye", prefill: prefill, id: "drf_1")
        #expect(d.html == "<p>Yes &lt;b&gt;please&lt;/b&gt;</p>\n<p>See you &amp; bye</p>\n<div class=\"mc-quote\">quoted</div>")
        #expect(d.id == "drf_1" && d.identityId == "idt_1" && d.inReplyToMessageId == "msg_1" && d.referencesHeader == ["m1@x.test"])
        #expect(QuickReply.recipientsLine(d) == "Ada")
    }

    @Test func prependsWhenThereIsNoEmptyParagraph() {
        #expect(QuickReply.html(text: "Hi\nthere", prefillHTML: "<div>sig</div>") == "<p>Hi<br>there</p>\n<div>sig</div>")
        #expect(QuickReply.html(text: "Hi", prefillHTML: "") == "<p>Hi</p>")
    }

    @Test func cannedRepliesUseShortTemplatesFirst() {
        let templates = [
            MailTemplate(id: "t1", name: "Thanks", html: "<p>Thanks, got it.</p>"),
            MailTemplate(id: "t2", name: "Long", html: "<p>" + String(repeating: "x", count: 400) + "</p>"),
        ]
        let canned = QuickReply.cannedReplies(templates: templates)
        #expect(canned.first == CannedReply(id: "tpl:t1", label: "Thanks", text: "Thanks, got it."))
        #expect(!canned.contains { $0.id == "tpl:t2" })
        #expect(canned.count == 1 + QuickReply.defaultTexts.count)
    }
}

@Suite struct WatchLinkTests {
    @Test func credentialsRoundTrip() throws {
        let c = WatchCredentials(hubURL: "https://mail.example.test", token: String(repeating: "a", count: 43), edgeHeaders: ["CF-Access-Client-Id": "x"],
                                 deviceId: "dev_1", userName: "Pat", hubName: "Home", setupId: "s1")
        let back = try #require(WatchCredentials(message: c.message))
        #expect(back == c)
    }

    @Test func rejectsBadCredentials() {
        var m = WatchCredentials(hubURL: "https://h.test/", token: String(repeating: "a", count: 43), deviceId: "dev_1").message
        #expect(WatchCredentials(message: m)?.hubURL == "https://h.test")
        m["hubUrl"] = "javascript:alert(1)"
        #expect(WatchCredentials(message: m) == nil)
        m["hubUrl"] = "https://h.test"
        m["token"] = "short"
        #expect(WatchCredentials(message: m) == nil)
        m["token"] = String(repeating: "a", count: 43)
        m["v"] = 99
        #expect(WatchCredentials(message: m) == nil)
        m["v"] = 1
        m["kind"] = "relay"
        #expect(WatchCredentials(message: m) == nil)
    }

    @Test func phoneState() {
        let s = PhoneState(context: ["kind": "phone.state", "v": 1, "signedIn": true, "hubName": "Home", "watchDeviceId": ""])
        #expect(s == PhoneState(signedIn: true, hubName: "Home", watchDeviceId: nil))
        #expect(PhoneState(context: ["signedIn": true]) == nil)
    }

    @Test func relayEnvelope() throws {
        var r = URLRequest(url: URL(string: "https://h.test/api/v1/commands")!)
        r.httpMethod = "POST"
        r.setValue("Bearer x", forHTTPHeaderField: "Authorization")
        r.httpBody = Data("{}".utf8)
        let m = try #require(RelayEnvelope.request(r))
        #expect(m["kind"] as? String == "relay" && m["method"] as? String == "POST" && (m["headers"] as? [String: String])?["Authorization"] == "Bearer x")
        #expect(m["body"] as? Data == Data("{}".utf8))
        let res = try RelayEnvelope.response(["status": 204, "body": Data()])
        #expect(res.status == 204 && res.route == .phone)
        #expect(throws: APIError.transport("Hub not reachable")) { try RelayEnvelope.response(["error": "Hub not reachable"]) }
    }
}

@Suite struct TimeTests {
    var cal: Calendar {
        var c = Calendar(identifier: .gregorian)
        c.timeZone = TimeZone(identifier: "Europe/Berlin")!
        return c
    }

    func date(_ s: String) -> Date {
        var f = Date.ISO8601FormatStyle()
        f.timeZone = TimeZone(identifier: "Europe/Berlin")!
        return try! Date("\(s)+01:00", strategy: .iso8601)
    }

    @Test func snoozeMorning() {
        // Saturday 5 Dec 2026, 10:20.
        let now = date("2026-12-05T10:20:00")
        let o = SnoozeOptions.options(now: now, calendar: cal)
        #expect(o.map(\.id) == ["laterToday", "tomorrow", "nextWeek"])
        #expect(o[0].date == date("2026-12-05T13:00:00"))
        #expect(o[1].date == date("2026-12-06T08:00:00"))
        #expect(o[2].date == date("2026-12-07T08:00:00"))
    }

    @Test func snoozeEveningAndSunday() {
        let evening = SnoozeOptions.options(now: date("2026-12-05T19:30:00"), calendar: cal)
        #expect(evening.map(\.id) == ["tomorrow", "nextWeek"])
        // Sunday: next week is the Monday after tomorrow's.
        let sunday = SnoozeOptions.options(now: date("2026-12-06T09:00:00"), calendar: cal)
        #expect(sunday.last?.date == date("2026-12-14T08:00:00"))
    }

    @Test func rowDates() {
        let now = date("2026-12-05T10:20:00")
        let loc = Locale(identifier: "en_GB")
        #expect(MailFormat.rowDate(date("2026-12-05T08:05:00"), now: now, calendar: cal, locale: loc).hasSuffix("8:05"))
        #expect(MailFormat.rowDate(date("2026-12-04T23:00:00"), now: now, calendar: cal, locale: loc) == "Yesterday")
        #expect(MailFormat.rowDate(date("2026-12-01T10:00:00"), now: now, calendar: cal, locale: loc) == "Tue")
        #expect(MailFormat.rowDate(date("2026-03-01T10:00:00"), now: now, calendar: cal, locale: loc) == "1 Mar")
        #expect(MailFormat.rowDate(date("2025-03-01T10:00:00"), now: now, calendar: cal, locale: loc) == "1 Mar 2025")
    }

    @Test func senderLine() {
        let me: Set<String> = ["me@x.test"]
        let t = ThreadSummary(id: "a", subject: "", participants: [Address(name: "Ada Lovelace", email: "ada@x.test"), Address(email: "me@x.test")],
                              lastFrom: Address(email: "me@x.test"))
        #expect(MailFormat.senders(t, me: me) == "Ada Lovelace")
        let solo = ThreadSummary(id: "b", subject: "", participants: [Address(email: "me@x.test")], lastFrom: Address(email: "me@x.test"))
        #expect(MailFormat.senders(solo, me: me) == "me")
        let news = ThreadSummary(id: "c", subject: "", lastFrom: Address(email: "news@daily.test"))
        #expect(MailFormat.senders(news, me: me) == "news")
    }

    @Test func snapshot() {
        let threads = [
            ThreadSummary(id: "a", subject: "Read", lastFrom: Address(name: "Old", email: "o@x.test")),
            ThreadSummary(id: "b", subject: "New", lastFrom: Address(name: "Grace Hopper", email: "g@x.test"), unreadCount: 1),
        ]
        let s = InboxSnapshot.from(threads: threads, unread: 4, now: date("2026-12-05T10:00:00"))
        #expect(s.unread == 4 && s.newestSender == "Grace Hopper" && s.newestThreadId == "b")
        let d = UserDefaults(suiteName: "posternwatch.tests")!
        s.save(to: d)
        #expect(InboxSnapshot.load(from: d) == s)
        d.removePersistentDomain(forName: "posternwatch.tests")
    }
}
