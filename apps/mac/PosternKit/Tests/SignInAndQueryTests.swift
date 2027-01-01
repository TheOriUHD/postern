import Foundation
import Testing
import WebKit
@testable import PosternKit

@Suite("Hub sign-in")
struct HubSignInTests {
    @Test func normalizesAddresses() {
        #expect(HubSignIn.normalizeHubAddress("mail.example.com")?.absoluteString == "https://mail.example.com")
        #expect(HubSignIn.normalizeHubAddress("  https://Mail.Example.com/ ")?.absoluteString == "https://mail.example.com")
        #expect(HubSignIn.normalizeHubAddress("https://example.com/postern/")?.absoluteString == "https://example.com/postern")
        #expect(HubSignIn.normalizeHubAddress("localhost:8080")?.absoluteString == "http://localhost:8080")
        #expect(HubSignIn.normalizeHubAddress("http://127.0.0.1:18080")?.absoluteString == "http://127.0.0.1:18080")
        // Plain http only for this computer and development names.
        #expect(HubSignIn.normalizeHubAddress("http://mail.example.com") == nil)
        #expect(HubSignIn.normalizeHubAddress("ftp://mail.example.com") == nil)
        #expect(HubSignIn.normalizeHubAddress("") == nil)
    }

    @Test func pkceMatchesRFC7636() {
        // RFC 7636 appendix B.
        #expect(HubSignIn.PKCE.challenge(for: "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk") == "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM")
        let p = HubSignIn.PKCE.make()
        #expect(p.verifier.count == 43)
        #expect(p.verifier.allSatisfy { $0.isLetter || $0.isNumber || $0 == "-" || $0 == "_" })
        #expect(p.challenge == HubSignIn.PKCE.challenge(for: p.verifier))
    }

    @Test func loginURL() throws {
        let pkce = HubSignIn.PKCE(verifier: "v", challenge: "c", state: "s")
        let url = HubSignIn.loginURL(hub: URL(string: "https://mail.example.com")!, pkce: pkce, deviceName: "Postern on Pat’s Mac")
        let c = try #require(URLComponents(url: url, resolvingAgainstBaseURL: false))
        #expect(c.path == "/app-login")
        let q = Dictionary(uniqueKeysWithValues: (c.queryItems ?? []).map { ($0.name, $0.value ?? "") })
        #expect(q["redirect_uri"] == "postern://auth")
        #expect(q["client"] == "desktop")
        #expect(q["code_challenge_method"] == "S256")
        #expect(q["device_name"] == "Postern on Pat’s Mac")
    }

    @Test func parsesRedirects() {
        let edge = HubSignIn.base64url(Data(#"{"CF-Access-Client-Id":"abc.access","CF-Access-Client-Secret":"xyz"}"#.utf8))
        #expect(HubSignIn.parseRedirect(URL(string: "postern://auth?code=C1&state=S")!, expectedState: "S") == .code("C1", edgeHeaders: nil))
        #expect(HubSignIn.parseRedirect(URL(string: "postern://auth?code=C1&state=S&edge=\(edge)")!, expectedState: "S")
            == .code("C1", edgeHeaders: ["CF-Access-Client-Id": "abc.access", "CF-Access-Client-Secret": "xyz"]))
        #expect(HubSignIn.parseRedirect(URL(string: "postern://auth?code=C1&state=X")!, expectedState: "S") == .stateMismatch)
        #expect(HubSignIn.parseRedirect(URL(string: "postern://auth?error=access_denied&state=S")!, expectedState: "S") == .denied)
        #expect(HubSignIn.parseRedirect(URL(string: "postern://pair?code=C1&state=S")!, expectedState: "S") == .invalid(nil))
        #expect(HubSignIn.parseRedirect(URL(string: "mailclient://auth?code=C2&state=S")!, expectedState: "S") == .code("C2", edgeHeaders: nil))
    }

    @Test func rejectsBadEdgeHeaders() {
        #expect(HubSignIn.decodeEdgeHeaders(HubSignIn.base64url(Data(#"{"Bad Header":"x"}"#.utf8))) == nil)
        #expect(HubSignIn.decodeEdgeHeaders(HubSignIn.base64url(Data(#"{"X-A":"line\nbreak"}"#.utf8))) == nil)
        #expect(HubSignIn.decodeEdgeHeaders("%%%") == nil)
    }

    @Test func engineEndpointMustBeLoopback() throws {
        let e = try EngineHost.parseEndpoint(#"{"url":"http://127.0.0.1:53411","token":"t"}"#)
        #expect(e.url.absoluteString == "http://127.0.0.1:53411")
        #expect(throws: EngineError.self) { try EngineHost.parseEndpoint(#"{"url":"http://example.com:1","token":"t"}"#) }
        #expect(throws: EngineError.self) { try EngineHost.parseEndpoint(#"{"url":"http://127.0.0.1:1","token":""}"#) }
        #expect(throws: EngineError.self) { try EngineHost.parseEndpoint("garbage") }
    }

    @Test func hubKeyIsStable() {
        #expect(EngineHost.hubKey("https://Mail.Example.com") == EngineHost.hubKey("https://mail.example.com"))
        #expect(EngineHost.hubKey("https://a.test").count == 20)
    }
}

@Suite("Lists and documents")
struct ListAndDocumentTests {
    private func thread(_ json: String) throws -> ThreadSummary {
        let base = #"{"id":"t","subject":"","snippet":"","participants":[],"lastFrom":{"email":"a@b.test"},"messageCount":1,"unreadCount":0,"lastMessageAt":"2026-12-04T09:30:00.000Z","mailboxIds":["mbx_1"],"folderIds":["fld_a"],"tagIds":[],"flagged":false,"hasAttachments":false,"draftCount":0,"pinned":false,"muted":false,"category":"people","isVip":false,"screened":false,"#
        return try APIJSON.decoder().decode(ThreadSummary.self, from: Data((base + json + "}").utf8))
    }

    @Test func queryParameters() {
        let q = ThreadQuery(view: "inbox", mailbox: "mbx_1", split: "people")
        #expect(q.queryItems.map { "\($0.name)=\($0.value ?? "")" } == ["view=inbox", "mailbox=mbx_1", "split=people"])
        let s = ThreadQuery(view: "search", space: "spc_1", split: "people", search: "from:alex")
        #expect(s.queryItems.map { "\($0.name)=\($0.value ?? "")" } == ["view=search", "space=spc_1", "q=from:alex"])
    }

    @Test func listMembership() throws {
        let archived = try thread(#""inInbox":false"#)
        let inbox = try thread(#""inInbox":true"#)
        #expect(!ThreadQuery(view: "inbox").mayContain(archived))
        #expect(ThreadQuery(view: "inbox").mayContain(inbox))
        #expect(!ThreadQuery(view: "inbox", mailbox: "mbx_2").mayContain(inbox))
        #expect(ThreadQuery(view: "folder:fld_a").mayContain(archived))
        #expect(!ThreadQuery(view: "starred").mayContain(inbox))
    }

    @Test func documentHasStrictPolicy() {
        let doc = EmailDocument.build(.init(html: "<p>Hi</p>", appearance: .themed, dark: false, textColor: "#000000",
                                            backgroundColor: "#ffffff", linkColor: "#2f5fe8", imageOrigin: "http://127.0.0.1:5000"))
        #expect(doc.contains("script-src 'none'"))
        #expect(doc.contains("default-src 'none'"))
        #expect(doc.contains("img-src data: http://127.0.0.1:5000"))
        #expect(doc.contains("<div id=\"mc-root\"><p>Hi</p></div>"))
    }

    @MainActor @Test(arguments: [false, true], [false, true])
    func narrowTableHeadersKeepWholeWords(fixedLayout: Bool, failedImage: Bool) async throws {
        let url = "https://example.org/" + String(repeating: "a", count: 160)
        // In a fixed layout a heading can overlap its neighbor without widening the document.
        let layout = fixedLayout ? """
        <table width="100%" style="table-layout:fixed"><tr>
        <th><a style="display:inline-block" href="#">https://example.org/actions/runs/123456789</a></th>
        <th>Next column</th></tr><tr>
        <td><table><tr><th>https://example.org/actions/runs/123456789</th></tr></table></td>
        <td>Next column</td></tr></table>
        """ : """
        <table><tr><th><table><tr><th><p><a href="#">\(url)</a></p></th></tr></table></th></tr></table>
        <table><tr><th><table><tr><th><span>\(url)</span></th></tr></table></th></tr></table>
        <table><thead><tr><td>\(url)</td></tr></thead></table>
        <table><tr>
        <td><table><tr><th>https://example.org/org/repo/actions/runs/123456789</th></tr></table></td>
        <td><table><tr><th>https://example.org/org/repo/actions/runs/987654321</th></tr></table></td>
        </tr></table>
        """
        // A missing source produces a placeholder before layout. An invalid PNG does so at runtime.
        let source = failedImage ? #"src="data:image/png;base64,AAAA""# : ""
        let html = """
        <table width="100%"><tr><th width="1%">Status</th><th>Job</th></tr>
        <tr><td>×</td><td>\(url)</td></tr></table>
        <table width="100%"><tr>
        <th width="1%"><a href="#"><img \(source) alt="Status"></a></th>
        <th><img \(source) width="100" alt="ContinuousIntegrationWorkflowFailure"></th>
        </tr></table>
        \(layout)
        """
        let result = try await measure(html, script: """
        const range = document.createRange(), root = document.getElementById('mc-root');
        const overflow = Array.from(document.querySelectorAll('th,td'), c => c.scrollWidth - c.clientWidth);
        const [label, description] = document.querySelectorAll('th .mc-img-off');
        range.selectNodeContents(document.querySelector('th'));
        const lines = range.getClientRects().length;
        range.selectNodeContents(label);
        [lines, range.getClientRects().length, root.scrollWidth - root.clientWidth,
         Math.max(...overflow), description.scrollWidth - description.clientWidth, Number(getComputedStyle(root).zoom)]
        """)
        // Both Status labels stay on one line, with no overlap, clipping or scaling.
        #expect(result == [1, 1, 0, 0, 0, 1])
    }

    @MainActor @Test(arguments: [false, true])
    func floatedTableHeadingsStayInsideTheirContainer(rtl: Bool) async throws {
        let word = String(repeating: "a", count: 160)
        let table = #"<table align="\#(rtl ? "left" : "right")"><tr><th>\#(word)</th></tr></table>"#
        let html = rtl ? #"<div dir="rtl" style="width:240px;overflow:hidden">\#(table)</div>"# : table
        let result = try await measure(html, script: """
        const table = document.querySelector('table'), box = table.getBoundingClientRect();
        const parent = table.parentElement.getBoundingClientRect();
        [Math.max(0, parent.left - box.left), Math.max(0, box.right - parent.right),
         Number(getComputedStyle(document.getElementById('mc-root')).zoom)]
        """)
        #expect(result == [0, 0, 1])
    }

    @MainActor @Test(arguments: ["hidden", "clip"], ["ltr", "rtl"])
    func endAlignedTextFitsInsideHeading(overflow: String, direction: String) async throws {
        let style = "justify-content:flex-end;width:100px;overflow:\(overflow)"
        let html = """
        <table dir="\(direction)"><tr>
        <th><div style="display:flex;\(style)">ContinuousIntegrationWorkflowFailure</div></th>
        <th><div style="display:grid;\(style)">ContinuousIntegrationWorkflowFailure</div></th>
        </tr></table>
        """
        // A box can report no overflow while clipping the start of its text.
        let result = try await measure(html, script: """
        const range = document.createRange();
        Array.from(document.querySelectorAll('th div'), box => {
            range.selectNodeContents(box);
            const text = range.getBoundingClientRect(), bounds = box.getBoundingClientRect();
            return Math.max(0, bounds.left - text.left, text.right - bounds.right);
        })
        """)
        #expect(result == [0, 0])
    }

    @MainActor private func measure(_ html: String, script: String) async throws -> [Double] {
        let doc = EmailDocument.build(.init(html: html, appearance: .sheet, dark: false, textColor: "#000",
                                            backgroundColor: "#fff", linkColor: "#00f", imageOrigin: nil))
        let config = WKWebViewConfiguration()
        config.websiteDataStore = .nonPersistent()
        config.defaultWebpagePreferences.allowsContentJavaScript = false
        config.userContentController.addUserScript(WKUserScript(source: EmailDocument.measureScript(relight: false),
            injectionTime: .atDocumentEnd, forMainFrameOnly: true, in: .defaultClient))
        let view = WKWebView(frame: CGRect(x: 0, y: 0, width: 480, height: 400), configuration: config)
        view.loadHTMLString(doc, baseURL: nil)
        let deadline = ContinuousClock.now + .seconds(5)
        while view.isLoading && ContinuousClock.now < deadline { try await Task.sleep(for: .milliseconds(10)) }
        try #require(!view.isLoading)
        let result = try await view.evaluateJavaScript(script, in: nil, contentWorld: .defaultClient)
        return try #require(result as? [Double])
    }

    @Test func absolutizesEngineLinks() {
        let html = #"<img src="/api/v1/proxy/image?url=x&sig=y"><div style="background:url('/api/v1/attachments/att_1?sig=z')"></div><img src="http://127.0.0.1:4000/api/v1/attachments/a">"#
        let out = EmailDocument.absolutizeAPIURLs(html, origin: "http://127.0.0.1:5000")
        #expect(out.contains(#"src="http://127.0.0.1:5000/api/v1/proxy/image"#))
        #expect(out.contains(#"url('http://127.0.0.1:5000/api/v1/attachments/att_1"#))
        #expect(out.contains(#"src="http://127.0.0.1:5000/api/v1/attachments/a""#))
        #expect(!out.contains("4000"))
    }

    @Test func plainTextIsEscaped() {
        let html = EmailDocument.textAsHTML("<b>hi</b> see https://example.com/a.")
        #expect(html.contains("&lt;b&gt;hi&lt;/b&gt;"))
        #expect(html.contains(#"<a href="https://example.com/a">https://example.com/a</a>."#))
    }

    @Test func designedMailIsASheet() {
        #expect(EmailDocument.appearance(of: "<p>Hello</p>") == .themed)
        #expect(EmailDocument.appearance(of: #"<p style="background-color:#ffffff">x</p>"#) == .themed)
        #expect(EmailDocument.appearance(of: #"<table width="600"><tr><td>x</td></tr></table>"#) == .sheet)
        #expect(EmailDocument.appearance(of: ##"<td bgcolor="#123456">x</td>"##) == .sheet)
    }

    @Test func folderTreeNestsAndOrders() throws {
        func folder(_ id: String, _ name: String, role: String = "custom", parent: String? = nil) throws -> Folder {
            let p = parent.map { #","parentId":"\#($0)""# } ?? ""
            return try JSONDecoder().decode(Folder.self, from: Data(#"{"id":"\#(id)","mailboxId":"m","name":"\#(name)","path":"\#(name)","role":"\#(role)","selectable":true,"unreadCount":0,"totalCount":0,"favorite":false,"hidden":false,"sortOrder":0\#(p)}"#.utf8))
        }
        let tree = FolderTree.build([
            try folder("c", "Clients"), try folder("t", "Trash", role: "trash"), try folder("i", "Inbox", role: "inbox"),
            try folder("a", "Acme", parent: "c"), try folder("o", "Orphan", parent: "missing"),
        ])
        #expect(tree.map(\.folder.id) == ["i", "t", "c", "a", "o"])
        #expect(tree.first { $0.folder.id == "a" }?.depth == 1)
    }
}
