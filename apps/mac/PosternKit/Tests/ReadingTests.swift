import Foundation
import Testing
@testable import PosternKit

@Suite("Reading models")
struct ReadingModelTests {
    @Test("Bodies carry quoteLine and the signature; older Hubs leave them out")
    func body() throws {
        let json = #"{"messageId":"m1","text":"Hi\n\nOn Mon, Ada wrote:\n> x","remoteContent":"none","trackersBlocked":0,"quoteLine":2,"signature":{"kind":"smime","status":"untrusted","signer":"Ada <ada@x.test>","keyId":"AB12","detail":"certificate expired 2025-03-01"}}"#
        let b = try APIJSON.decoder().decode(MessageBody.self, from: Data(json.utf8))
        #expect(b.quoteLine == 2)
        #expect(b.signature?.kind == .smime)
        #expect(b.signature?.status == .untrusted)
        #expect(b.signature?.signer == "Ada <ada@x.test>")
        let old = try APIJSON.decoder().decode(MessageBody.self, from: Data(#"{"messageId":"m1","html":"<p>x</p>","remoteContent":"none","trackersBlocked":0}"#.utf8))
        #expect(old.quoteLine == nil && old.signature == nil)
    }

    @Test("A status this build doesn't know reads as the cautious one")
    func unknownStatus() throws {
        let s = try APIJSON.decoder().decode(MessageSignature.self, from: Data(#"{"kind":"pgp","status":"revoked"}"#.utf8))
        #expect(s.status == .invalid)
    }

    @Test("Attached messages, embedded messages and import jobs decode")
    func embedded() throws {
        let a = try APIJSON.decoder().decode(Attachment.self, from: Data(#"{"id":"a1","filename":"x.eml","contentType":"message/rfc822","size":10,"inline":false,"message":true}"#.utf8))
        #expect(a.message)
        let e = try APIJSON.decoder().decode(EmbeddedMessage.self, from: Data(#"""
        {"subject":"Hi","from":{"name":"Ada","email":"ada@x.test"},"to":[],"cc":null,"date":"","text":"x","remoteContent":"none","trackersBlocked":0,
         "attachments":[{"id":"b","filename":"f.pdf","contentType":"application/pdf","size":3,"inline":false,"url":"/api/v1/attachments/b?sig=1"}]}
        """#.utf8))
        #expect(e.date == nil)
        #expect(e.fileAttachments.first?.url == "/api/v1/attachments/b?sig=1")
        #expect(e.body(id: "x").text == "x")
        let j = try APIJSON.decoder().decode(ImportJob.self, from: Data(#"{"id":"j","folderId":"f","format":"mbox","state":"running","received":12,"imported":3,"failed":1,"total":9}"#.utf8))
        #expect(j.state == .running && j.total == 9 && !j.isFinished)
        #expect(ImportFormat(fileExtension: "MBOX") == .mbox)
        #expect(ImportFormat(fileExtension: "txt") == nil)
    }

    @Test("A 409 tells where the upload is")
    func receivedOffset() {
        #expect(APIClient.receivedOffset(in: Data(#"{"error":{"code":"conflict","message":"x","details":{"received":42}}}"#.utf8)) == 42)
        #expect(APIClient.receivedOffset(in: Data(#"{"error":{"code":"conflict","message":"x","received":7}}"#.utf8)) == 7)
        #expect(APIClient.receivedOffset(in: Data(#"{"received":9}"#.utf8)) == 9)
        #expect(APIClient.receivedOffset(in: Data("nope".utf8)) == nil)
    }
}

@Suite("Quoted history")
struct QuoteFoldingTests {
    @Test("The Hub's marker gets the toggle in front of it")
    func hubMarker() {
        let html = #"<p>Sounds good.</p><div data-quote=""><div>On Mon, Ada wrote:</div><blockquote>old</blockquote></div>"#
        let out = EmailDocument.foldQuotes(html)
        #expect(out.hasPrefix(#"<input type="checkbox" id="mc-qc""#))
        #expect(out.contains(#"<p>Sounds good.</p><label for="mc-qc""#))
        #expect(EmailDocument.hasFoldableQuote(html))
        let doc = EmailDocument.build(.init(html: html, appearance: .themed, dark: false, textColor: "#000", backgroundColor: "#fff", linkColor: "#00f", imageOrigin: nil))
        #expect(doc.contains("#mc-qc:not(:checked)~#mc-body [data-quote]"))
        #expect(doc.contains("mc-quote-toggle"))
    }

    @Test("Without a marker: Gmail, Apple Mail, Outlook and German attribution lines")
    func fallback() {
        let gmail = #"<div dir="ltr">Yes!</div><div class="gmail_quote"><div class="gmail_attr">On Mon, Ada wrote:</div><blockquote>x</blockquote></div>"#
        #expect(EmailDocument.foldQuotes(gmail).contains(#"<div data-quote="" class="gmail_quote">"#))
        let apple = #"<div>Fine.</div><div><br><blockquote type="cite"><div>On 3 Dec, Ada wrote:</div>x</blockquote></div>"#
        #expect(EmailDocument.foldQuotes(apple).contains(#"<blockquote data-quote="" type="cite">"#))
        let outlook = #"<div>Thanks</div><div id="appendonsend"></div><hr><div id="divRplyFwdMsg">From: Ada</div><div>old</div>"#
        #expect(EmailDocument.foldQuotes(outlook).contains(#"<div data-quote="" data-mc-rest="" id="appendonsend">"#))
        let german = #"<p>Passt.</p><div>Am 12.12.2026 um 09:14 schrieb Jordan Ellis &lt;j@x.test&gt;:</div><blockquote><p>Hallo</p></blockquote>"#
        let folded = EmailDocument.foldQuotes(german)
        #expect(folded.contains(#"<label for="mc-qc""#))
        #expect(folded.contains(#"<div data-quote="" data-mc-rest="">Am 12.12.2026"#))
        let english = #"<p>Ok.</p><p>On Tue, 3 Dec 2026 at 10:00, Ada &lt;ada@x.test&gt; wrote:<br></p><blockquote>x</blockquote>"#
        #expect(EmailDocument.foldQuotes(english).contains(#"<p data-quote="" data-mc-rest="">On Tue"#))
    }

    @Test("A forward without a note and mail without a quote stay as they are")
    func untouched() {
        let forward = #"<div class="gmail_quote">---------- Forwarded message ---------<br>x</div>"#
        #expect(EmailDocument.foldQuotes(forward) == forward)
        let plain = "<p>Just text, <b>no</b> quote.</p>"
        #expect(EmailDocument.foldQuotes(plain) == plain)
        let doc = EmailDocument.build(.init(html: plain, appearance: .themed, dark: false, textColor: "#000", backgroundColor: "#fff", linkColor: "#00f", imageOrigin: nil, foldQuotes: true))
        #expect(!doc.contains("mc-qc\" class"))
    }

    @Test("Text bodies fold from quoteLine, or from what the client finds")
    func text() {
        let text = "Ok.\n\nOn Mon, Ada wrote:\n> hi"
        let html = EmailDocument.textAsHTML(text, quoteLine: 2)
        #expect(html.contains(#"<pre data-quote="" class="mc-text""#))
        #expect(html.hasPrefix(#"<pre class="mc-text" dir="auto">Ok.</pre>"#))
        #expect(EmailDocument.quoteStart(inText: text) == 2)
        #expect(EmailDocument.quoteStart(inText: "Passt.\n\nAm 12.12.2026 um 09:14 schrieb Jordan\nEllis <j@x.test>:\n> Hallo") == 2)
        #expect(EmailDocument.quoteStart(inText: "Hi\n> quoted\nreply") == 1)
        #expect(EmailDocument.quoteStart(inText: "> all quoted\n> here") == nil)
        #expect(EmailDocument.quoteStart(inText: "Hi\n-----Original Message-----\nFrom: x") == 1)
        #expect(EmailDocument.textAsHTML("> only", quoteLine: 0) == EmailDocument.textAsHTML("> only"))
        let b = MessageBody(messageId: "m", html: nil, text: text, quoteLine: 2)
        #expect(EmailDocument.content(for: b).appearance == .themed)
        #expect(EmailDocument.readableText(of: b) == "Ok.\n")
    }

    @Test("Text size follows the font size and zoom")
    func zoom() {
        let doc = EmailDocument.build(.init(html: "<p>x</p>", appearance: .themed, dark: false, textColor: "#000", backgroundColor: "#fff", linkColor: "#00f", imageOrigin: nil, fontSize: 17, textScale: 1.5))
        #expect(doc.contains("font-size:25.50px"))
        let plain = EmailDocument.build(.init(html: "<p>x</p>", appearance: .themed, dark: false, textColor: "#000", backgroundColor: "#fff", linkColor: "#00f", imageOrigin: nil))
        #expect(plain.contains("font-size:14px"))
        #expect(TextZoom.larger(than: 1) == 1.15)
        #expect(TextZoom.smaller(than: 1) == 0.85)
        #expect(TextZoom.larger(than: 2.5) == 2.5)
        #expect(TextZoom.clamp(.nan) == 1)
    }
}

@Suite("Links")
struct LinkSafetyTests {
    @Test("Registrable domains")
    func domains() {
        #expect(RegistrableDomain.of(host: "mail.google.com") == "google.com")
        #expect(RegistrableDomain.of(host: "news.email.amazon.co.uk") == "amazon.co.uk")
        #expect(RegistrableDomain.of(host: "ada.github.io") == "ada.github.io")
        #expect(RegistrableDomain.of(host: "paypal.com.evil.example") == "evil.example")
        #expect(RegistrableDomain.of(host: "192.168.0.1") == "192.168.0.1")
        #expect(RegistrableDomain.of(host: "Shop.Example.DE:8443") == "example.de")
        #expect(RegistrableDomain.of(host: "") == nil)
    }

    @Test("A link's host and the part to show bold")
    func info() throws {
        let i = LinkInfo(url: URL(string: "https://secure.paypal.com:8443/x")!)
        #expect(i.host == "secure.paypal.com:8443")
        #expect(i.domain == "paypal.com")
        #expect(i.hostParts == ("secure.", "paypal.com", ":8443"))
        #expect(LinkInfo(url: URL(string: "https://bank.de:443/")!).host == "bank.de")
        #expect(LinkInfo(url: URL(string: "https://xn--pypal-4ve.com/")!).host == "xn--pypal-4ve.com")
        let hub = LinkInfo(url: URL(string: "https://x.test")!, host: "login.evil.example", shown: "paypal.com")
        #expect(hub.isMismatch && hub.host == "login.evil.example" && hub.domain == "evil.example")
        #expect(hub.mismatchMessage.body.contains("paypal.com"))
        #expect(RegistrableDomain.shownDomain(inLinkText: "https://bank.de/login") == "bank.de")
        #expect(RegistrableDomain.shownDomain(inLinkText: "www.x.de") == "www.x.de")
        #expect(RegistrableDomain.shownDomain(inLinkText: "Click here") == nil)
        #expect(RegistrableDomain.shownDomain(inLinkText: "v1.2") == nil)
    }

    @Test("Script messages from the mail view")
    func scriptMessages() {
        #expect(EmailDocument.ScriptMessage(NSNumber(value: 120)) == .height(120))
        if case .hover(let link, let rect) = EmailDocument.ScriptMessage(["link": ["href": "https://a.example/x", "host": "a.example", "shown": "", "x": 3, "y": 4, "width": 10, "height": 12]]) {
            #expect(link?.host == "a.example" && link?.shown == nil)
            #expect(rect?.width == 10)
        } else {
            Issue.record("not a hover")
        }
        #expect(EmailDocument.ScriptMessage(["link": NSNull()]) == .hover(nil, rect: nil))
        if case .openChecked(let link) = EmailDocument.ScriptMessage(["open": ["href": "https://evil.example/", "host": "evil.example", "shown": "paypal.com"]]) {
            #expect(link.shown == "paypal.com")
        } else {
            Issue.record("not an open")
        }
        #expect(EmailDocument.ScriptMessage(["open": ["href": "javascript:alert(1)"]]) == .unknown)
    }

    @Test("Mismatched links are known to the app")
    func mismatched() {
        let html = #"<a href="https://evil.example/login?a=1&amp;b=2" data-host="evil.example" data-mismatch="paypal.com">paypal.com</a> <a href="https://ok.example">ok</a>"#
        #expect(EmailDocument.mismatchedLinks(in: html) == ["https://evil.example/login?a=1&b=2": "paypal.com"])
        #expect(EmailDocument.measureScript(relight: false).contains("data-mismatch"))
    }
}

@Suite("Signatures and export")
struct SignatureAndExportTests {
    @Test("Badges by status")
    func badges() {
        let valid = SignatureBadge(MessageSignature(kind: .pgp, status: .valid, signer: "Ada <ada@x.test>", keyId: "8d3a71f02bc94e6d5a1f0e3c7b29d84a16e5c0f7"))
        #expect(valid.tone == .good && valid.title == "Signed")
        #expect(valid.rows.map(\.label) == ["Type", "Signed by", "Fingerprint"])
        #expect(valid.rows.last?.value == "8D3A 71F0 2BC9 4E6D 5A1F 0E3C 7B29 D84A 16E5 C0F7")
        #expect(SignatureBadge(MessageSignature(kind: .smime, status: .invalid)).tone == .bad)
        #expect(SignatureBadge(MessageSignature(kind: .smime, status: .untrusted, detail: "expired")).rows.last?.value == "expired")
        #expect(SignatureBadge(MessageSignature(kind: .pgp, status: .unknownKey)).tone == .neutral)
    }

    @Test("File names and the printed page")
    func export() {
        #expect(MessageExport.fileName(subject: "Re: Q4/Q1: plan?", ext: "eml") == "Re- Q4-Q1- plan-.eml")
        #expect(MessageExport.fileName(subject: "  ", ext: "pdf") == "Message.pdf")
        let doc = MessageExport.printDocument([
            .init(subject: "Hi <there>", from: Address(name: "Ada", email: "ada@x.test"), to: [Address(email: "b@x.test")], cc: [], date: Date(timeIntervalSince1970: 0), html: "<p>Body</p>"),
            .init(subject: "Two", from: Address(email: "c@x.test"), to: [], cc: [], date: nil, html: "<p>Second</p>"),
        ], imageOrigin: nil, locale: Locale(identifier: "en_US"))
        #expect(doc.contains("Ada &lt;ada@x.test&gt;"))
        #expect(doc.contains("Hi &lt;there&gt;"))
        #expect(doc.contains("mc-print-next"))
        #expect(!doc.contains("mc-quote-toggle\""))
    }

    @Test("Language detection for the translation banner")
    func language() {
        let german = "Hallo Jordan, Samstag um 10 Uhr passt mir gut. Ich bringe das Übergabeprotokoll und die zweite Schlüsselkarte mit."
        #expect(MessageExport.detectLanguage(of: german)?.languageCode == "de")
        #expect(MessageExport.shouldOfferTranslation(german, into: Locale.Language(identifier: "en"))?.languageCode == "de")
        #expect(MessageExport.shouldOfferTranslation(german, into: Locale.Language(identifier: "de")) == nil)
        #expect(MessageExport.detectLanguage(of: "ok") == nil)
    }
}

extension DemoHubTests {
    @Test("Reading depth in the demo: plain text, signatures, attached message, zip, raw")
    func reading() async throws {
        let api = try demo().client()
        let thread = try await api.thread("thr_demo_rd01")
        let id = try #require(thread.messages.first?.id)
        let body = try await api.body(messageId: id)
        #expect(body.signature?.status == .valid)
        #expect(EmailDocument.hasFoldableQuote(body.html ?? ""))
        let text = try await api.plainTextBody(messageId: id)
        #expect(text.html == nil && text.quoteLine == 7)
        let signed = try await api.thread("thr_demo_rd03")
        var statuses: [MessageSignature.Status] = []
        for m in signed.messages { statuses.append(try #require(try await api.body(messageId: m.id).signature).status) }
        #expect(Set(statuses) == [.valid, .invalid, .untrusted, .unknownKey])
        let phish = try await api.body(messageId: "msg_demo_rd02")
        #expect(EmailDocument.mismatchedLinks(in: phish.html ?? "").values.contains("paypal.com"))

        let fwd = try await api.thread("thr_demo_rd04")
        let eml = try #require(fwd.messages.first?.attachments.first { $0.message })
        let inner = try await api.embeddedMessage(attachmentId: eml.id)
        #expect(inner.subject == "Your train booking" && inner.attachments.count == 1)
        let zip = try await api.attachmentsZip(messageId: try #require(fwd.messages.first?.id))
        #expect(zip.prefix(4) == Data([0x50, 0x4B, 0x03, 0x04]))
        let raw = String(decoding: try await api.rawMessage(id), as: UTF8.self)
        #expect(raw.contains("Subject: Re: Wohnungsübergabe am Samstag"))
        #expect(DemoZip.crc32(Data("123456789".utf8)) == 0xCBF4_3926)
    }

    @Test("Import and export in the demo")
    func importExport() async throws {
        let api = try demo().client()
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("postern-import-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: dir) }
        let mbox = dir.appendingPathComponent("old.mbox")
        try Data("From a@x Mon\nSubject: 1\n\nx\n\nFrom b@x Mon\nSubject: 2\n\ny\n\nFrom c@x Mon\nSubject: 3\n\nz\n".utf8).write(to: mbox)
        let eml1 = dir.appendingPathComponent("a.eml"), eml2 = dir.appendingPathComponent("b.eml")
        try Data("Subject: a\r\n\r\nx".utf8).write(to: eml1)
        try Data("Subject: b\r\n\r\ny".utf8).write(to: eml2)
        let seen = Seen()
        let result = try await ImportUploader(api: api, pollInterval: .milliseconds(5)).run(files: [mbox, eml1, eml2], folderId: "fld_demo000c") { p in seen.add(p) }
        #expect(result == .init(imported: 5, failed: 0, error: nil))
        #expect(seen.phases.contains(.uploading) && seen.phases.last == .done)
        await #expect(throws: ImportUploader.ImportError.self) {
            _ = try await ImportUploader(api: api).run(files: [dir.appendingPathComponent("x.txt")], folderId: "f") { _ in }
        }

        let url = try await api.folderExportURL(folderId: "fld_demo000c")
        #expect(url.absoluteString.hasPrefix("https://demo.postern.invalid/api/v1/"))
        let out = dir.appendingPathComponent("Inbox.mbox")
        try await api.download(url, to: out)
        let text = try String(contentsOf: out, encoding: .utf8)
        #expect(text.hasPrefix("From "))
        #expect(text.contains("Subject: Fwd: Your train booking"))
    }

    final class Seen: @unchecked Sendable {
        private let lock = NSLock()
        private var all: [ImportUploader.Progress.Phase] = []
        func add(_ p: ImportUploader.Progress) { lock.withLock { all.append(p.phase) } }
        var phases: [ImportUploader.Progress.Phase] { lock.withLock { all } }
    }
}
