import Foundation
import Testing
@testable import PosternKit

@Suite("Search query chips")
struct SearchQueryChipTests {
    @Test("Words and quoted values stay together")
    func tokens() {
        let t = SearchQuery.tokens(#"from:"Anna Berg" -subject:x "big news" OR word"#)
        #expect(t.map(\.raw) == [#"from:"Anna Berg""#, "-subject:x", #""big news""#, "OR", "word"])
        #expect(t[0].op == "from" && t[0].value == "Anna Berg")
        #expect(t[1].negated && t[1].op == "subject")
        #expect(t[2].op == nil && t[2].value == "big news")
    }

    @Test("A chip replaces its operator and keeps the rest")
    func replace() {
        #expect(SearchQuery.setting("from", to: "anna@example.com", in: "invoice") == "invoice from:anna@example.com")
        #expect(SearchQuery.setting("from", to: "bob", in: "from:anna invoice") == "from:bob invoice")
        #expect(SearchQuery.setting("from", to: "Anna Berg", in: "x") == #"x from:"Anna Berg""#)
        #expect(SearchQuery.setting("from", to: nil, in: "from:anna invoice from:carl") == "invoice")
        // A negated token is the user's own and stays.
        #expect(SearchQuery.setting("from", to: "bob", in: "-from:anna x") == "-from:anna x from:bob")
        #expect(SearchQuery.value(of: "from", in: #"x from:"Anna Berg""#) == "Anna Berg")
        #expect(SearchQuery.setting("in", to: "Projects 2026", in: "") == #"in:"Projects 2026""#)
    }

    @Test("Attachment kinds share one chip; has:invite is left alone")
    func attachment() {
        let q = SearchQuery.settingAttachment("pdf", in: "has:invite has:attachment report")
        #expect(q == "has:invite has:pdf report")
        #expect(SearchQuery.attachment(in: q) == "pdf")
        #expect(SearchQuery.settingAttachment(nil, in: q) == "has:invite report")
        #expect(SearchQuery.attachment(in: "has:invite") == nil)
    }

    @Test("Unread toggles is:unread")
    func unread() {
        #expect(SearchQuery.isUnread("x is:unread"))
        #expect(SearchQuery.settingUnread(true, in: "is:read x") == "is:unread x")
        #expect(SearchQuery.settingUnread(false, in: "x is:unread") == "x")
        #expect(!SearchQuery.isUnread("-is:unread"))
    }

    @Test("Dates: relative choices stay relative, ranges use after:/before:")
    func dates() {
        #expect(SearchQuery.settingDate(.pastWeek, in: "x") == "x newer_than:7d")
        #expect(SearchQuery.dateFilter(in: "x newer_than:7d") == .pastWeek)
        #expect(SearchQuery.settingDate(.pastYear, in: "after:2026-01-01 x before:2026-02-01") == "newer_than:1y x")
        #expect(SearchQuery.dateFilter(in: "after:2026-01-01 before:2026-02-01") == .range(after: "2026-01-01", before: "2026-02-01"))
        #expect(SearchQuery.dateFilter(in: "newer_than:3d") == .other("newer_than:3d"))
        #expect(SearchQuery.settingDate(.any, in: "newer_than:1m x") == "x")
        var cal = Calendar(identifier: .gregorian)
        cal.timeZone = TimeZone(identifier: "Europe/Berlin")!
        let from = cal.date(from: DateComponents(year: 2026, month: 3, day: 1))!
        let to = cal.date(from: DateComponents(year: 2026, month: 3, day: 31, hour: 15))!
        #expect(SearchQuery.range(from: from, to: to, calendar: cal) == .range(after: "2026-03-01", before: "2026-04-01"))
    }

    @Test("Searching a list puts its scope in front")
    func scope() {
        #expect(SearchQuery.scoped("x", view: "sent") == "in:sent x")
        #expect(SearchQuery.scoped("x", view: "inbox") == "x")
        #expect(SearchQuery.scoped("x", view: "folder:f1", folderPath: "Work/Clients") == "in:Work/Clients x")
        #expect(SearchQuery.scoped("x", view: "tag:t1", tagName: "Big Clients") == #"tag:"Big Clients" x"#)
        #expect(SearchQuery.scoped("x", view: "saved:s1", savedQuery: "from:a OR from:b") == "(from:a OR from:b) x")
    }
}

@Suite("Search highlighting")
struct SearchHighlightTests {
    @Test("Only positive free text and body:/subject: values (bug O7)")
    func terms() {
        #expect(SearchQuery.highlightTerms("invoice OR receipt -draft from:anna has:pdf") == ["invoice", "receipt"])
        #expect(SearchQuery.highlightTerms(#"subject:"quarterly plan" body:budget AND x"#) == ["quarterly plan", "budget"])
        #expect(SearchQuery.highlightTerms("(acme OR globex)") == ["globex", "acme"])
        #expect(SearchQuery.highlightTerms("is:unread in:sent") == [])
    }

    @Test("Free text decides whether top results make sense")
    func freeText() {
        #expect(SearchQuery.hasFreeText("invoice has:pdf"))
        #expect(!SearchQuery.hasFreeText("from:anna has:pdf -word OR"))
    }

    @Test("Matches are found case-insensitively, longest first at the same place")
    func ranges() {
        let text = "Invoice for the invoices"
        let r = SearchHighlight.ranges(in: text, terms: ["invoices", "invoice"])
        #expect(r.map { String(text[$0]) } == ["Invoice", "invoices"])
        let a = SearchHighlight.attributed("Plan the plan", terms: ["plan"]) { a, r in a[r].inlinePresentationIntent = .stronglyEmphasized }
        #expect(a.runs.filter { $0.inlinePresentationIntent == .stronglyEmphasized }.count == 2)
    }
}

@Suite("Recent searches")
struct RecentSearchesTests {
    @Test("Newest first, once, at most eight")
    func list() throws {
        let d = try #require(UserDefaults(suiteName: "postern.tests.recent.\(UUID().uuidString)"))
        for i in 1...10 { RecentSearches.remember("q\(i)", in: d) }
        RecentSearches.remember("q5", in: d)
        let l = RecentSearches.list(d)
        #expect(l.count == 8)
        #expect(l.first == "q5")
        #expect(l.filter { $0 == "q5" }.count == 1)
        RecentSearches.clear(d)
        #expect(RecentSearches.list(d).isEmpty)
    }
}

@Suite("Search depth models")
struct SearchDepthModelTests {
    @Test("Splits know whether they are saved searches")
    func split() throws {
        let s = try APIJSON.decoder().decode(Split.self, from: Data(#"{"id":"s1","name":"Receipts","builtin":false,"enabled":true,"sortOrder":4,"query":"receipt","placement":"sidebar"}"#.utf8))
        #expect(s.isSavedSearch && s.query == "receipt")
        let old = try APIJSON.decoder().decode(Split.self, from: Data(#"{"id":"people","name":"People","builtin":true,"enabled":true,"sortOrder":0}"#.utf8))
        #expect(!old.isSavedSearch)
    }

    @Test("Server search answers name each mailbox's outcome")
    func server() throws {
        let r = try APIJSON.decoder().decode(ServerSearchResult.self, from: Data(#"{"threads":[],"mailboxes":[{"mailboxId":"a","status":"searched","matches":3},{"mailboxId":"b","status":"unsupported"},{"mailboxId":"c","status":"failed","error":"timeout"}]}"#.utf8))
        #expect(r.problems.map(\.mailboxId) == ["b", "c"])
        #expect(r.problems.last?.error == "timeout")
    }

    @Test("Attachment list items carry their message")
    func attachmentPage() throws {
        let json = #"{"attachments":[{"id":"att1","filename":"a.pdf","contentType":"application/pdf","size":10,"inline":false,"kind":"pdf","messageId":"m1","threadId":"t1","mailboxId":"mb","from":{"name":"Anna","email":"anna@x.test"},"subject":"Hi","date":"2026-12-01T10:00:00Z"}],"nextCursor":""}"#
        let p = try APIJSON.decoder().decode(AttachmentPage.self, from: Data(json.utf8))
        #expect(p.nextCursor == nil)
        #expect(p.attachments.first?.kind == .pdf && p.attachments.first?.threadId == "t1" && p.attachments.first?.from.email == "anna@x.test")
    }
}

@Suite("Search depth in the demo")
@MainActor
struct SearchDepthDemoTests {
    private func store() async throws -> MailStore {
        let url = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("../../../ios/Resources/demo.json").standardized
        let hub = try #require(DemoHub(snapshot: Data(contentsOf: url)))
        let s = MailStore(api: hub.client(), listens: false)
        try await s.load()
        return s
    }

    @Test("Top results, server search and the attachment list answer")
    func search() async throws {
        let s = try await store()
        #expect(s.hub?.has("searchTop") == true && s.hub?.has("attachmentList") == true)
        let extras = SearchExtras(store: s, query: ThreadQuery(view: "search", search: "invoice"))
        await extras.loadTop()
        #expect(!extras.top.isEmpty && extras.top.count <= 3)
        await extras.searchServer()
        guard case .done(let threads, let problems) = extras.server else { Issue.record("no server answer"); return }
        #expect(!threads.isEmpty && problems.isEmpty)
        let pdfs = try await s.api.attachmentList(AttachmentFilter(kind: .pdf))
        #expect(!pdfs.attachments.isEmpty && pdfs.attachments.allSatisfy { $0.kind == .pdf })
        let images = try await s.api.attachmentList(AttachmentFilter(kind: .image), limit: 2)
        #expect(images.attachments.count == 2 && images.nextCursor != nil)
        let thumb = try await s.api.attachmentData(images.attachments[0].id, thumbnail: 256)
        #expect(thumb.starts(with: [0x89, 0x50, 0x4E, 0x47]))
        let draft = try await s.api.draftForwarding(pdfs.attachments[0].attachment)
        #expect(draft.subject == "Fwd: \(pdfs.attachments[0].filename)" && draft.attachments.count == 1)
        extras.close()
        s.stop()
    }

    @Test("Saved searches: create, list, count, move to the inbox")
    func saved() async throws {
        let s = try await store()
        #expect(s.savedSearches.count == 1)
        #expect(s.inboxSplits.allSatisfy { !$0.isSavedSearch })
        let made = try await s.api.createSavedSearch(name: "Unread PDFs", query: "has:pdf is:unread")
        #expect(made.isSavedSearch && made.query == "has:pdf is:unread")
        s.noteSplit(made)
        #expect(s.savedSearches.contains { $0.id == made.id })
        let list = try await s.api.threads(ThreadQuery(view: "saved:\(made.id)")).threads
        #expect(!list.isEmpty && list.allSatisfy { $0.hasAttachments && $0.isUnread })
        let counts = try await s.api.counts()
        #expect(counts.splits[made.id]?.total == list.count)
        let moved = try await s.api.updateSavedSearch(made.id, placement: "inbox")
        #expect(!moved.isSavedSearch)
        s.stop()
    }
}
