import Foundation
@testable import PosternKit
import Testing

/// docs/dev/COMPOSE-HTML.md §8: every fixture pair in tests/compose-html, read with
/// `RichTextHTML.editorText` and written with `RichTextHTML.html`.
@Suite("Compose HTML round trip")
struct ComposeHTMLRoundTripTests {
    static let fixtures: URL = URL(fileURLWithPath: #filePath)
        .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        .appendingPathComponent("tests/compose-html")

    /// Fixtures this editor can't hold, with the reason. None.
    static let skipped: [String: String] = [:]

    static var names: [String] {
        let files = (try? FileManager.default.contentsOfDirectory(atPath: fixtures.path)) ?? []
        return files.filter { $0.hasSuffix(".in.html") }.map { String($0.dropLast(".in.html".count)) }.sorted()
    }

    static func read(_ name: String) throws -> String {
        try String(contentsOf: fixtures.appendingPathComponent(name), encoding: .utf8)
    }

    static func roundTrip(_ html: String) -> String {
        RichTextHTML.html(from: RichTextHTML.editorText(from: html))
    }

    @Test func fixturesArePresent() {
        #expect(Self.names.count >= 11, "tests/compose-html not found at \(Self.fixtures.path)")
    }

    @Test(arguments: names)
    func readsAndWritesTheSubset(_ name: String) throws {
        guard Self.skipped[name] == nil else { return }
        let input = try Self.read("\(name).in.html")
        let expected = try Self.read("\(name).out.html")
        let written = Self.roundTrip(input)
        #expect(Self.canonical(written) == Self.canonical(expected), "\(name).in.html")
        // Idempotent: the canonical form comes back unchanged.
        let again = Self.roundTrip(expected)
        #expect(Self.canonical(again) == Self.canonical(expected), "\(name).out.html")
    }

    @Test func canonicalizerFollowsTheSpec() {
        #expect(Self.canonical(" <p style=\"Color : #fff ; \" class=\"a\">x</p>\n  <p></p> ") == #"<p class="a" style="color:#fff">x</p><p><br></p>"#)
        #expect(Self.canonical("<strong>a</strong><em>b</em> &quot;\u{00A0}") == #"<b>a</b><i>b</i> "&nbsp;"#)
        #expect(Self.canonical("<pre>a\n  <b>\n</pre>") == "<pre>a\n  <b>\n</pre>")
    }

    // MARK: Canonicalizing (§8)

    static func canonical(_ html: String) -> String {
        // Split out <pre> blocks: whitespace inside them stays.
        var parts: [(String, Bool)] = []
        var rest = Substring(html)
        while let open = rest.range(of: "<pre", options: .caseInsensitive) {
            parts.append((String(rest[..<open.lowerBound]), false))
            if let close = rest.range(of: "</pre>", options: .caseInsensitive, range: open.upperBound..<rest.endIndex) {
                parts.append((String(rest[open.lowerBound..<close.upperBound]), true))
                rest = rest[close.upperBound...]
            } else {
                parts.append((String(rest[open.lowerBound...]), true))
                rest = ""
            }
        }
        parts.append((String(rest), false))
        var out = ""
        for (part, isPre) in parts {
            var p = part
            if !isPre { p = p.replacing(/>[ \t\r\n]*\n[ \t\r\n]*</, with: "><") }
            out += tokens(p)
        }
        out = out.replacingOccurrences(of: "<p></p>", with: "<p><br></p>")
        return out.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    /// Tags rewritten (names lowercased, strong/em, sorted attributes, normalized style); text
    /// with U+00A0 as &nbsp; and &quot; as ".
    static func tokens(_ s: String) -> String {
        var out = ""
        var i = s.startIndex
        while i < s.endIndex {
            if s[i] == "<", let end = s[i...].firstIndex(of: ">") {
                out += tag(String(s[s.index(after: i)..<end]))
                i = s.index(after: end)
            } else {
                let next = s[i...].firstIndex(of: "<") ?? s.endIndex
                out += String(s[i..<next]).replacingOccurrences(of: "\u{00A0}", with: "&nbsp;").replacingOccurrences(of: "&quot;", with: "\"")
                i = next
            }
        }
        return out
    }

    static func tag(_ inner: String) -> String {
        guard let m = inner.firstMatch(of: /^(\/?)([A-Za-z][A-Za-z0-9]*)(.*)$/.dotMatchesNewlines()) else { return "<\(inner)>" }
        var name = m.output.2.lowercased()
        if name == "strong" { name = "b" }
        if name == "em" { name = "i" }
        if !m.output.1.isEmpty { return "</\(name)>" }
        var attrs: [(String, String?)] = []
        for a in String(m.output.3).matches(of: /([A-Za-z_:][-A-Za-z0-9_:.]*)(?:\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+)))?/) {
            let key = a.output.1.lowercased()
            var value = (a.output.2 ?? a.output.3 ?? a.output.4).map(String.init)
            if key == "style", let v = value { value = style(v) }
            attrs.append((key, value))
        }
        attrs.sort { $0.0 < $1.0 }
        return "<" + name + attrs.map { k, v in v.map { #" \#(k)="\#($0)""# } ?? " \(k)" }.joined() + ">"
    }

    static func style(_ v: String) -> String {
        var decls: [String] = []
        for d in v.split(separator: ";") {
            guard let colon = d.firstIndex(of: ":") else { continue }
            let k = d[..<colon].trimmingCharacters(in: .whitespaces).lowercased()
            var val = d[d.index(after: colon)...].trimmingCharacters(in: .whitespaces)
            val = val.replacing(/,\s+/, with: ",")
            if !k.isEmpty { decls.append("\(k):\(val)") }
        }
        return decls.joined(separator: ";")
    }
}

@Suite("Compose HTML model")
struct ComposeHTMLModelTests {
    func roundTrip(_ html: String) -> String { RichTextHTML.html(from: RichTextHTML.editorText(from: html)) }

    @Test func emojiAndAccentsSurvive() {
        #expect(roundTrip("<p>Grüße 👋🏽 <b>ok</b></p>") == "<p>Grüße 👋🏽 <b>ok</b></p>")
    }

    @Test func blocksBecomeAttachmentsAndAttributes() {
        let text = RichTextHTML.editorText(from: "<h1>T</h1><hr><table><tr><td>a</td></tr></table><pre>x\ny</pre>")
        var kinds: [String] = []
        text.enumerateAttribute(.attachment, in: NSRange(location: 0, length: text.length)) { v, _, _ in
            if v is HorizontalRuleAttachment { kinds.append("hr") }
            if let t = v as? TableAttachment { kinds.append("table:\(t.rows.count)x\(t.rows.first?.count ?? 0)") }
        }
        #expect(kinds == ["hr", "table:1x1"])
        #expect(text.attribute(.posternHeading, at: 0, effectiveRange: nil) as? Int == 1)
        #expect(RichTextHTML.html(from: text) == "<h1>T</h1><hr><table><tbody><tr><td>a</td></tr></tbody></table><pre>x\ny</pre>")
    }

    @Test func tablesAreEditableAsAWhole() {
        let t = TableAttachment.empty(rows: 2, columns: 2)
        t.rows[1][0] = TableAttachment.Cell(text: "a & b\nc")
        #expect(t.html == "<table><tbody><tr><th></th><th></th></tr><tr><td>a &amp; b<br>c</td><td></td></tr></tbody></table>")
        #expect(t.rows[1][0].text == "a & b\nc")
        #expect(t.bounds.width > 20)
    }

    @Test func spacesAtLineEdgesStay() {
        #expect(roundTrip("<p>&nbsp;a&nbsp;</p>") == "<p>&nbsp;a&nbsp;</p>")
        let s = NSAttributedString(string: " lead and trail ")
        #expect(RichTextHTML.html(from: s) == "<p>&nbsp;lead and trail&nbsp;</p>")
    }

    @Test func fontsMapToTheirStacks() {
        #expect(ComposeFonts.canonicalStack("Georgia") == "Georgia, serif")
        #expect(ComposeFonts.canonicalStack("Georgia, 'Times New Roman', serif") == "Georgia, 'Times New Roman', serif")
        #expect(ComposeFonts.canonicalStack("\"Courier New\"") == "'Courier New', Courier, monospace")
        #expect(ComposeFonts.canonicalStack("Comic Sans MS") == "Comic Sans MS")
        #expect(ComposeFonts.canonicalStack("x;background:url(y)") == nil)
        #expect(ComposeFonts.stack(forFamilyName: "Verdana") == "Verdana, Geneva, sans-serif")
        #expect(ComposeFonts.families.map(\.key) == ["sans", "serif", "mono", "arial", "calibri", "georgia", "helvetica", "times", "trebuchet", "verdana"])
    }

    @Test func coloursBecomeHex() {
        #expect(ComposeColor.hex(css: "rgb(192, 0, 0)") == "#c00000")
        #expect(ComposeColor.hex(css: "#F0a") == "#ff00aa")
        #expect(ComposeColor.hex(css: "Red") == "#ff0000")
        #expect(ComposeColor.hex(css: "rgba(0,0,0,0)") == nil)
        #expect(roundTrip(#"<p><span style="color:#000000">black is default</span></p>"#) == "<p>black is default</p>")
    }

    @Test func unsafeThingsAreDropped() {
        #expect(roundTrip(#"<p><a href="javascript:x()">t</a><script>alert(1)</script><span style="font-family:url(x)">s</span></p>"#) == "<p>ts</p>")
    }

    @Test func listsKeepTheirStartAndNesting() {
        let html = #"<ol start="5"><li>five<ul><li>dot</li></ul></li><li>six</li></ol>"#
        #expect(roundTrip(html) == html)
    }

    @Test func plainTextDraftsDecode() throws {
        let json = #"{"id":"d1","to":[],"cc":[],"bcc":[],"subject":"","html":"","text":"hi\n-- \nPat","plainText":true,"attachments":[],"updatedAt":"2026-12-19T10:00:00Z","createdAt":"2026-12-19T10:00:00Z"}"#
        let d = try JSONDecoder().decode(Draft.self, from: Data(json.utf8))
        #expect(d.plainText)
        #expect(d.input.plainText == true)
        #expect(d.input.text == "hi\n-- \nPat")
        let enc = String(decoding: try JSONEncoder().encode(DraftInput(html: "<p>x</p>")), as: UTF8.self)
        #expect(!enc.contains("plainText"))
    }

    @Test func identitiesCarryTheirComposeFont() throws {
        let json = #"{"id":"i1","mailboxId":"m","email":"a@b.c","name":"A","signatureHtml":"","isDefault":true,"sortOrder":0,"composeFont":"georgia","composeFontSize":18}"#
        let i = try JSONDecoder().decode(Identity.self, from: Data(json.utf8))
        #expect(i.composeFont == "georgia")
        #expect(i.composeFontSize == 18)
    }

    @Test func richTextBecomesPlainText() {
        let text = RichTextHTML.editorText(from: "<p><b>Hi</b> there</p><ul><li>one<ul><li>deep</li></ul></li><li>two</li></ul><ol start=\"3\"><li>three</li></ol><blockquote type=\"cite\"><p>quoted<br>line</p></blockquote><hr><table><tr><th>a</th><th>b</th></tr></table>")
        #expect(RichTextHTML.plainText(from: text) == "Hi there\n- one\n  - deep\n- two\n3. three\n> quoted\n> line\n--------------------\na\tb")
    }

    @Test func plainTextBecomesParagraphs() {
        #expect(RichTextHTML.html(fromPlainText: "a <b>\n\nc") == "<p>a &lt;b&gt;</p><p><br></p><p>c</p>")
    }
}
