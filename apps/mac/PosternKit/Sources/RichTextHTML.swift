import Foundation
import ImageIO
import UniformTypeIdentifiers
#if os(macOS)
import AppKit
#else
import UIKit
#endif

// The composer's text model, shared by the Mac (NSTextView, TextKit 1) and iOS (UITextView,
// TextKit 2) editors. docs/dev/COMPOSE-HTML.md is the contract: `RichTextHTML.html(from:)` writes
// exactly that subset, `RichTextHTML.editorText(from:)` reads it (and everything other editors and
// mail clients write) into these attributes.
//
// Text attributes (per run):
//   .font                 shows bold/italic (read back for <b>/<i>), family and size
//   .underlineStyle       <u> (not written inside links)
//   .strikethroughStyle   <s>
//   .link                 <a href> (http, https, mailto, tel)
//   .posternColor         "#rrggbb" text colour (.foregroundColor shows it)
//   .posternBackground    "#rrggbb" highlight (.backgroundColor shows it)
//   .posternFontFamily    CSS font-family stack (§4 stack, or an unknown value kept verbatim)
//   .posternFontSize      Int px (12, 18, 24 or any other kept size)
//   .posternCode          true for inline <code> (shown monospaced)
//   .posternScript        1 = <sup>, -1 = <sub>
// Paragraph attributes (over the whole paragraph, newline included):
//   .paragraphStyle       textLists (ul/ol nesting, startingItemNumber = <ol start>), alignment
//   .posternHeading       1, 2, 3 = h1–h3
//   .posternQuote         blockquote nesting level
//   .posternQuotePlain    bit mask of levels written without type="cite" (bit 0 = level 1)
//   .posternIndent        indent level 1…8 (margin-left 40px each)
//   .posternCodeBlock     true: a line of a <pre> (consecutive lines form one <pre>)
// Attachments: InlineImageAttachment (<img>), HorizontalRuleAttachment (<hr>), TableAttachment
// (<table>), each alone in its paragraph for hr and table.

extension NSAttributedString.Key {
    /// Paragraphs inside a quote block (Format ▸ Quote Level). Value: nesting level (Int ≥ 1).
    public static let posternQuote = NSAttributedString.Key("app.postern.quote")
    /// Quote levels written as plain `<blockquote>` (no `type="cite"`): bit n-1 for level n.
    public static let posternQuotePlain = NSAttributedString.Key("app.postern.quotePlain")
    /// Heading paragraphs: 1 = Title (<h1>), 2 = Heading (<h2>), 3 = Subheading (<h3>).
    public static let posternHeading = NSAttributedString.Key("app.postern.heading")
    /// A colour chosen for the text, as "#rrggbb" (the run's foregroundColor shows it).
    public static let posternColor = NSAttributedString.Key("app.postern.color")
    /// A highlight colour, as "#rrggbb" (the run's backgroundColor shows it).
    public static let posternBackground = NSAttributedString.Key("app.postern.background")
    /// The CSS font-family stack of the run (ComposeFonts), nil = the editor's default.
    public static let posternFontFamily = NSAttributedString.Key("app.postern.fontFamily")
    /// The run's font size in CSS px (Int), nil = normal.
    public static let posternFontSize = NSAttributedString.Key("app.postern.fontSize")
    /// Inline code (Bool).
    public static let posternCode = NSAttributedString.Key("app.postern.code")
    /// 1 = superscript, -1 = subscript.
    public static let posternScript = NSAttributedString.Key("app.postern.script")
    /// Paragraph indent level (Int 1…8), written as margin-left in 40px steps.
    public static let posternIndent = NSAttributedString.Key("app.postern.indent")
    /// A line of a code block (Bool).
    public static let posternCodeBlock = NSAttributedString.Key("app.postern.codeBlock")
}

/// Text styles of the compose format bar.
public enum RichTextStyle: Int, CaseIterable, Sendable {
    case body = 0, title = 1, heading = 2, subheading = 3

    public var title: String {
        switch self {
        case .body: String(localized: "Body")
        case .title: String(localized: "Title")
        case .heading: String(localized: "Heading")
        case .subheading: String(localized: "Subheading")
        }
    }

    var scale: CGFloat {
        switch self {
        case .body: 1
        case .title: 1.75
        case .heading: 1.45
        case .subheading: 1.18
        }
    }

    var weight: PlatformFont.Weight { self == .subheading ? .semibold : .bold }

    /// The editor font for this style, from the body font.
    public func font(base: PlatformFont) -> PlatformFont {
        switch self {
        case .body: base
        default: PlatformFont.systemFont(ofSize: (base.pointSize * scale).rounded(), weight: weight)
        }
    }
}

/// The HTML a message is sent with, from the editor's attributed text, and back.
public enum RichTextHTML {
    /// Whether list paragraphs carry their marker ("\t•\t") in the text: TextKit 1 (Mac) does,
    /// TextKit 2 (iOS) draws markers itself.
    #if os(macOS)
    public static let defaultListMarkers = true
    #else
    public static let defaultListMarkers = false
    #endif

    /// Widest a picture is shown in the editor, in points.
    public static let maxImageWidth: CGFloat = 480
    /// Indent of one level (quote, indent, list) on screen, in points.
    public static let indentStep: CGFloat = 28
    public static let maxIndent = 8

    // MARK: Attributed string → HTML

    struct Para {
        var content: NSRange
        var attrs: [NSAttributedString.Key: Any]
        var lists: [NSTextList]
        var quotes: [Bool] // per level: written with type="cite"
        var heading: Int
        var align: String?
        var indent: Int
        var codeBlock: Bool
        var block: NSTextAttachment?
    }

    public static func html(from text: NSAttributedString, listMarkers: Bool = defaultListMarkers) -> String {
        let ns = text.string as NSString
        guard ns.length > 0 else { return DraftHTML.emptyBody }
        var paras: [Para] = []
        var location = 0
        while location < ns.length {
            let para = ns.paragraphRange(for: NSRange(location: location, length: 0))
            location = NSMaxRange(para)
            var content = para
            while content.length > 0 {
                let last = ns.character(at: NSMaxRange(content) - 1)
                if last == 0x0A || last == 0x0D || last == 0x2029 { content.length -= 1 } else { break }
            }
            let attrs = para.length > 0 ? text.attributes(at: para.location, effectiveRange: nil) : [:]
            let style = attrs[.paragraphStyle] as? NSParagraphStyle
            let lists = style?.textLists ?? []
            if !lists.isEmpty, listMarkers {
                let head = ns.substring(with: NSRange(location: content.location, length: min(16, content.length)))
                if let m = head.firstMatch(of: /^\t?[^\t\n]{0,10}\t/) {
                    let cut = (String(m.output) as NSString).length
                    content = NSRange(location: content.location + cut, length: content.length - cut)
                }
            }
            let level = max(0, attrs[.posternQuote] as? Int ?? 0)
            let plain = attrs[.posternQuotePlain] as? Int ?? 0
            var align: String?
            switch style?.alignment {
            case .center?: align = "center"
            case .right?: align = "right"
            case .justified?: align = "justify"
            default: break
            }
            // A paragraph holding just a rule or a table is that block.
            var block: NSTextAttachment?
            if content.length >= 1 {
                let trimmed = ns.substring(with: content).trimmingCharacters(in: .whitespaces)
                if trimmed == "\u{FFFC}" {
                    let at = content.location + (ns.substring(with: content) as NSString).range(of: "\u{FFFC}").location
                    if let a = text.attribute(.attachment, at: at, effectiveRange: nil) as? NSTextAttachment, a is HorizontalRuleAttachment || a is TableAttachment { block = a }
                }
            }
            paras.append(Para(content: content, attrs: attrs, lists: lists, quotes: (0..<level).map { plain & (1 << $0) == 0 },
                              heading: max(0, min(3, attrs[.posternHeading] as? Int ?? 0)), align: align,
                              indent: max(0, min(maxIndent, attrs[.posternIndent] as? Int ?? 0)),
                              codeBlock: attrs[.posternCodeBlock] as? Bool ?? false, block: block))
        }

        var out = ""
        var openQuotes: [Bool] = []
        var openLists: [NSTextList] = []
        var pre: [String]?

        func flushPre() {
            guard let lines = pre else { return }
            out += "<pre>" + lines.joined(separator: "\n") + "</pre>"
            pre = nil
        }
        func closeLists(to depth: Int) {
            while openLists.count > depth {
                let l = openLists.removeLast()
                out += "</li>" + (isOrdered(l) ? "</ol>" : "</ul>")
            }
        }
        func openList(_ l: NSTextList) {
            if isOrdered(l) {
                out += l.startingItemNumber != 1 ? #"<ol start="\#(l.startingItemNumber)">"# : "<ol>"
            } else {
                out += "<ul>"
            }
            out += "<li>"
            openLists.append(l)
        }

        for p in paras {
            if p.quotes != openQuotes {
                flushPre()
                closeLists(to: 0)
                var common = 0
                while common < openQuotes.count, common < p.quotes.count, openQuotes[common] == p.quotes[common] { common += 1 }
                while openQuotes.count > common { out += "</blockquote>"; openQuotes.removeLast() }
                for cite in p.quotes[common...] {
                    out += cite ? #"<blockquote type="cite">"# : "<blockquote>"
                    openQuotes.append(cite)
                }
            }
            if p.lists.isEmpty {
                closeLists(to: 0)
                if p.codeBlock, p.block == nil {
                    if pre == nil { pre = [] }
                    pre?.append(preText(text, p.content))
                    continue
                }
                flushPre()
                if let b = p.block as? TableAttachment { out += b.html; continue }
                if p.block is HorizontalRuleAttachment { out += "<hr>"; continue }
                let tag = p.heading > 0 ? "h\(p.heading)" : "p"
                var style: [String] = []
                if let a = p.align { style.append("text-align:\(a)") }
                if p.indent > 0 { style.append("margin-left:\(p.indent * 40)px") }
                let open = style.isEmpty ? "<\(tag)>" : #"<\#(tag) style="\#(style.joined(separator: ";"))">"#
                let inline = inlineHTML(text, p.content, heading: p.heading > 0)
                out += open + (inline.isEmpty ? "<br>" : inline) + "</\(tag)>"
                continue
            }
            flushPre()
            // Keep the lists this paragraph shares with the previous one; close or open the rest.
            var common = 0
            while common < openLists.count, common < p.lists.count, openLists[common] === p.lists[common] { common += 1 }
            if common == openLists.count, common == p.lists.count {
                out += "</li><li>"
            } else if common == openLists.count {
                for l in p.lists[common...] { openList(l) }
            } else {
                closeLists(to: common)
                if common == p.lists.count {
                    out += "</li><li>"
                } else {
                    for l in p.lists[common...] { openList(l) }
                }
            }
            let inline = inlineHTML(text, p.content)
            out += inline.isEmpty ? "<br>" : inline
        }
        flushPre()
        closeLists(to: 0)
        while !openQuotes.isEmpty { out += "</blockquote>"; openQuotes.removeLast() }
        return out
    }

    /// `format` with a period after the number ("1." instead of "1"); lists in the editor on iOS
    /// draw their markers from it.
    public static func dotted(_ format: NSTextList.MarkerFormat) -> NSTextList.MarkerFormat {
        format.rawValue.hasSuffix(".") ? format : NSTextList.MarkerFormat(rawValue: format.rawValue + ".")
    }

    public static func isOrdered(_ l: NSTextList) -> Bool {
        let f = l.markerFormat
        switch f.rawValue.hasSuffix(".") ? NSTextList.MarkerFormat(rawValue: String(f.rawValue.dropLast())) : f {
        case .decimal, .lowercaseAlpha, .uppercaseAlpha, .lowercaseRoman, .uppercaseRoman, .octal, .lowercaseHexadecimal, .uppercaseHexadecimal:
            return true
        default:
            return false
        }
    }

    /// A code block line: plain text, escaped.
    static func preText(_ text: NSAttributedString, _ range: NSRange) -> String {
        var out = ""
        for ch in (text.string as NSString).substring(with: range) {
            switch ch {
            case "&": out += "&amp;"
            case "<": out += "&lt;"
            case ">": out += "&gt;"
            case "\u{00A0}": out += "&nbsp;"
            case "\u{2028}", "\u{0B}": out += "\n"
            case "\u{FFFC}": break
            default: out.append(ch)
            }
        }
        return out
    }

    struct Mark: Equatable {
        var open: String
        var close: String
    }

    /// The marks of a run, outermost first (§2 nesting order).
    static func marks(_ attrs: [NSAttributedString.Key: Any], heading: Bool, imageOnly: Bool = false) -> [Mark] {
        var m: [Mark] = []
        let link: String? = (attrs[.link] as? URL)?.absoluteString ?? (attrs[.link] as? String)
        if let link, isSafeLink(link) { m.append(Mark(open: #"<a href="\#(escapeAttr(link))">"#, close: "</a>")) }
        if imageOnly { return m }
        var style: [String] = []
        if let fam = attrs[.posternFontFamily] as? String, ComposeFonts.canonicalStack(fam) != nil { style.append("font-family:\(fam)") }
        if let px = attrs[.posternFontSize] as? Int, px > 0, px < 400 { style.append("font-size:\(px)px") }
        if let hex = attrs[.posternColor] as? String, isHexColor(hex) { style.append("color:\(hex.lowercased())") }
        if let hex = attrs[.posternBackground] as? String, isHexColor(hex) { style.append("background-color:\(hex.lowercased())") }
        if !style.isEmpty { m.append(Mark(open: #"<span style="\#(escapeAttr(style.joined(separator: ";")))">"#, close: "</span>")) }
        let font = attrs[.font] as? PlatformFont
        // A heading is bold by itself: its font says nothing about <b>.
        if !heading, let font, ComposeFonts.isBold(font) { m.append(Mark(open: "<b>", close: "</b>")) }
        if let font, ComposeFonts.isItalic(font) { m.append(Mark(open: "<i>", close: "</i>")) }
        if (attrs[.underlineStyle] as? Int ?? 0) != 0, !(m.first?.open.hasPrefix("<a ") ?? false) { m.append(Mark(open: "<u>", close: "</u>")) }
        if (attrs[.strikethroughStyle] as? Int ?? 0) != 0 { m.append(Mark(open: "<s>", close: "</s>")) }
        if attrs[.posternCode] as? Bool == true { m.append(Mark(open: "<code>", close: "</code>")) }
        switch attrs[.posternScript] as? Int ?? 0 {
        case 1: m.append(Mark(open: "<sup>", close: "</sup>"))
        case -1: m.append(Mark(open: "<sub>", close: "</sub>"))
        default: break
        }
        return m
    }

    /// One paragraph's runs as inline HTML.
    static func inlineHTML(_ text: NSAttributedString, _ range: NSRange, heading: Bool = false) -> String {
        guard range.length > 0 else { return "" }
        let ns = text.string as NSString
        // Spaces written as &nbsp;: every second one of a run, and those at the start or end of a line.
        var nbsp = Set<Int>()
        var prevPlain = false
        for k in 0..<range.length {
            let c = ns.character(at: range.location + k)
            guard c == 0x20 else { prevPlain = false; continue }
            let before: unichar? = k > 0 ? ns.character(at: range.location + k - 1) : nil
            let after: unichar? = k + 1 < range.length ? ns.character(at: range.location + k + 1) : nil
            let atStart = before == nil || before == 0x2028 || before == 0x0B
            let atEnd = after == nil || after == 0x2028 || after == 0x0B
            if prevPlain || atStart || atEnd { nbsp.insert(k); prevPlain = false } else { prevPlain = true }
        }
        var out = ""
        var open: [Mark] = []
        func setMarks(_ want: [Mark]) {
            var common = 0
            while common < open.count, common < want.count, open[common] == want[common] { common += 1 }
            for m in open[common...].reversed() { out += m.close }
            for m in want[common...] { out += m.open }
            open = want
        }
        text.enumerateAttributes(in: range) { attrs, r, _ in
            if let att = attrs[.attachment] as? NSTextAttachment {
                if let inline = att as? InlineImageAttachment {
                    let tag = imageTag(inline)
                    if !tag.isEmpty {
                        setMarks(marks(attrs, heading: heading, imageOnly: true))
                        out += tag
                    }
                } else if let t = att as? TableAttachment {
                    setMarks([])
                    out += t.html
                } else if att is HorizontalRuleAttachment {
                    setMarks([])
                    out += "<hr>"
                }
                return
            }
            var s = ""
            var units: [UInt16] = []
            func plain() {
                if !units.isEmpty { s += String(decoding: units, as: UTF16.self); units.removeAll(keepingCapacity: true) }
            }
            for k in r.location..<NSMaxRange(r) {
                let c = ns.character(at: k)
                let special: String? = switch c {
                case 0x26: "&amp;"
                case 0x3C: "&lt;"
                case 0x3E: "&gt;"
                case 0x00A0: "&nbsp;"
                case 0x2028, 0x0B, 0x0A, 0x0D: "<br>"
                case 0x09: "&nbsp;&nbsp;&nbsp;&nbsp;"
                case 0x20: nbsp.contains(k - range.location) ? "&nbsp;" : " "
                case 0xFFFC: ""
                default: nil
                }
                if let special { plain(); s += special } else { units.append(c) }
            }
            plain()
            if s.isEmpty { return }
            setMarks(marks(attrs, heading: heading))
            out += s
        }
        setMarks([])
        return out
    }

    /// `<img>` for a picture in the text; "" when it has nothing that can be sent.
    static func imageTag(_ a: InlineImageAttachment) -> String {
        let src: String
        if let cid = a.contentId { src = "cid:" + cid } else if let kept = a.src, isSafeImageSource(kept) { src = kept } else { return "" }
        var tag = #"<img src="\#(escapeAttr(src))" alt="\#(escapeAttr(a.altText))""#
        if let w = a.width, w > 0 {
            tag += #" width="\#(w)""#
            if let h = a.height, h > 0 { tag += #" height="\#(h)""# }
        }
        return tag + ">"
    }

    /// Picture sources a message may carry: its own uploads, web addresses, the Hub's signed
    /// links and asset store, and embedded pictures.
    public static func isSafeImageSource(_ s: String) -> Bool {
        let l = s.lowercased()
        return l.hasPrefix("cid:") || l.hasPrefix("https://") || l.hasPrefix("http://") || l.hasPrefix("/api/") || l.hasPrefix("data:image/") || l.hasPrefix("postern-asset:")
    }

    static func isHexColor(_ s: String) -> Bool {
        s.wholeMatch(of: /#[0-9a-fA-F]{6}/) != nil
    }

    /// "#rrggbb" of a colour in sRGB.
    public static func hex(_ c: PlatformColor) -> String? {
        #if os(macOS)
        guard let c = c.usingColorSpace(.sRGB) else { return nil }
        return String(format: "#%02x%02x%02x", Int((c.redComponent * 255).rounded()), Int((c.greenComponent * 255).rounded()), Int((c.blueComponent * 255).rounded()))
        #else
        var r: CGFloat = 0, g: CGFloat = 0, b: CGFloat = 0, a: CGFloat = 0
        guard c.getRed(&r, green: &g, blue: &b, alpha: &a) else { return nil }
        let clamp = { (v: CGFloat) in max(0, min(255, Int((v * 255).rounded()))) }
        return String(format: "#%02x%02x%02x", clamp(r), clamp(g), clamp(b))
        #endif
    }

    static func isSafeLink(_ s: String) -> Bool {
        guard let scheme = URL(string: s)?.scheme?.lowercased() else { return false }
        return ["http", "https", "mailto", "tel"].contains(scheme)
    }

    public static func escapeText(_ s: String) -> String {
        var out = ""
        out.reserveCapacity(s.count)
        var lastWasSpace = false
        for ch in s {
            switch ch {
            case "&": out += "&amp;"; lastWasSpace = false
            case "<": out += "&lt;"; lastWasSpace = false
            case ">": out += "&gt;"; lastWasSpace = false
            case "\u{2028}", "\u{0B}": out += "<br>"; lastWasSpace = false
            case "\t": out += "&nbsp;&nbsp;&nbsp;&nbsp;"; lastWasSpace = false
            case " ":
                // Runs of spaces survive in HTML only as alternating nbsp.
                out += lastWasSpace ? "&nbsp;" : " "
                lastWasSpace = !lastWasSpace
            case "\u{FFFC}": break
            default: out.append(ch); lastWasSpace = false
            }
        }
        return out
    }

    public static func escapeAttr(_ s: String) -> String {
        s.replacingOccurrences(of: "&", with: "&amp;").replacingOccurrences(of: "\"", with: "&quot;")
            .replacingOccurrences(of: "<", with: "&lt;").replacingOccurrences(of: ">", with: "&gt;")
    }

    /// Plain text of an HTML body, for "is this empty" checks and snippets.
    public static func plainText(_ html: String) -> String {
        html.replacingOccurrences(of: #"(?i)<br\s*/?>|</p>|</li>|</div>|</h[1-6]>|</tr>|</pre>"#, with: "\n", options: .regularExpression)
            .replacingOccurrences(of: #"(?i)</t[dh]>"#, with: "\t", options: .regularExpression)
            .replacingOccurrences(of: "<[^>]*>", with: "", options: .regularExpression)
            .replacingOccurrences(of: "&nbsp;", with: " ").replacingOccurrences(of: "&lt;", with: "<")
            .replacingOccurrences(of: "&gt;", with: ">").replacingOccurrences(of: "&quot;", with: "\"")
            .replacingOccurrences(of: "&amp;", with: "&")
    }

    // MARK: Plain text (COMPOSE-HTML.md §7)

    /// The editor's text as plain text for a plain-text message: quotes as "> ", list items as
    /// "- " / "1. " (nested two spaces deeper), rules as a line of dashes, table rows with tabs
    /// between cells. Pictures and formatting go.
    public static func plainText(from text: NSAttributedString, listMarkers: Bool = defaultListMarkers) -> String {
        let ns = text.string as NSString
        var lines: [String] = []
        var counters: [ObjectIdentifier: Int] = [:]
        var location = 0
        while location < ns.length {
            let para = ns.paragraphRange(for: NSRange(location: location, length: 0))
            location = NSMaxRange(para)
            var content = para
            while content.length > 0, [0x0A, 0x0D, 0x2029].contains(ns.character(at: NSMaxRange(content) - 1)) { content.length -= 1 }
            let attrs = para.length > 0 ? text.attributes(at: para.location, effectiveRange: nil) : [:]
            let lists = (attrs[.paragraphStyle] as? NSParagraphStyle)?.textLists ?? []
            if !lists.isEmpty, listMarkers {
                let head = ns.substring(with: NSRange(location: content.location, length: min(16, content.length)))
                if let m = head.firstMatch(of: /^\t?[^\t\n]{0,10}\t/) {
                    let cut = (String(m.output) as NSString).length
                    content = NSRange(location: content.location + cut, length: content.length - cut)
                }
            }
            var body = ""
            text.enumerateAttributes(in: content) { a, r, _ in
                if let t = a[.attachment] as? TableAttachment {
                    body += t.rows.map { $0.map { $0.text.replacingOccurrences(of: "\n", with: " ") }.joined(separator: "\t") }.joined(separator: "\n")
                } else if a[.attachment] is HorizontalRuleAttachment {
                    body += String(repeating: "-", count: 20)
                } else if a[.attachment] == nil {
                    body += ns.substring(with: r)
                }
            }
            body = body.replacingOccurrences(of: "\u{2028}", with: "\n").replacingOccurrences(of: "\u{0B}", with: "\n").replacingOccurrences(of: "\u{FFFC}", with: "")
            var prefix = ""
            if let list = lists.last {
                let id = ObjectIdentifier(list)
                let n = counters[id, default: 0]
                counters[id] = n + 1
                prefix = String(repeating: "  ", count: lists.count - 1) + (isOrdered(list) ? "\(list.startingItemNumber + n). " : "- ")
            }
            let quote = String(repeating: "> ", count: max(0, attrs[.posternQuote] as? Int ?? 0))
            for (i, line) in body.split(separator: "\n", omittingEmptySubsequences: false).enumerated() {
                let lead = i == 0 ? prefix : String(repeating: " ", count: prefix.count)
                lines.append((quote + lead + line).replacingOccurrences(of: "> $", with: ">", options: .regularExpression))
            }
        }
        return lines.joined(separator: "\n")
    }

    /// Plain text as editor HTML: each line a paragraph (Make Rich Text).
    public static func html(fromPlainText text: String) -> String {
        guard !text.isEmpty else { return DraftHTML.emptyBody }
        return text.replacingOccurrences(of: "\r\n", with: "\n").split(separator: "\n", omittingEmptySubsequences: false).map { line in
            let e = escapeText(String(line))
            return e.isEmpty ? "<p><br></p>" : "<p>\(e)</p>"
        }.joined()
    }

    // MARK: HTML → attributed string

    /// Placeholder for each <img> in `attributedString(from:)`; the caller swaps them for attachments.
    public static func imagePlaceholder(_ n: Int) -> String { "\u{2063}IMG\(n)\u{2063}" }

    /// The attributes (src, width, height, alt) of each <img>, in the order attributedString
    /// lists their placeholders.
    public static func imageAttributes(_ html: String) -> [[String: String]] {
        html.matches(of: /(?i)<img\b[^>]*>/).map { m in
            let tag = String(m.output)
            var out: [String: String] = [:]
            for name in ["src", "width", "height", "alt"] {
                let re = try! Regex("(?i)\\s\(name)\\s*=\\s*\"([^\"]*)\"")
                if let v = tag.firstMatch(of: re)?.output[1].substring { out[name] = unescapeAttr(String(v)) }
            }
            return out
        }
    }

    static func unescapeAttr(_ s: String) -> String {
        s.replacingOccurrences(of: "&quot;", with: "\"").replacingOccurrences(of: "&lt;", with: "<")
            .replacingOccurrences(of: "&gt;", with: ">").replacingOccurrences(of: "&amp;", with: "&")
    }

    /// The editor's default text colour.
    public static var defaultTextColor: PlatformColor {
        #if os(macOS)
        .textColor
        #else
        .label
        #endif
    }

    public static var defaultBaseFont: PlatformFont {
        PlatformFont.systemFont(ofSize: ComposeFonts.normalPointSize)
    }

    /// Reads HTML into editor text. Pictures become placeholders listed in `images` (their src
    /// values, in order).
    public static func attributedString(from html: String, baseFont: PlatformFont = defaultBaseFont, textColor: PlatformColor = defaultTextColor) -> (text: NSMutableAttributedString, images: [String]) {
        var srcs: [String] = []
        let text = parse(html, baseFont: baseFont, textColor: textColor, listMarkers: defaultListMarkers) { ref in
            srcs.append(ref.src)
            return NSAttributedString(string: imagePlaceholder(srcs.count - 1))
        }
        return (text, srcs)
    }

    /// A picture as the HTML has it.
    public struct ImageRef: Equatable, Sendable {
        public var src: String
        public var alt: String?
        public var width: Int?
        public var height: Int?

        public init(src: String, alt: String? = nil, width: Int? = nil, height: Int? = nil) {
            self.src = src
            self.alt = alt
            self.width = width
            self.height = height
        }
    }

    /// Reads HTML into editor text with every picture in place: `attachment` supplies the ones the
    /// caller has (uploads of this draft); the rest are kept as they came (see `keptImage`), so
    /// nothing is lost when the text is saved again. Rules and tables become their attachments.
    public static func editorText(from html: String, baseFont: PlatformFont = defaultBaseFont, textColor: PlatformColor = defaultTextColor,
                                  listMarkers: Bool = defaultListMarkers,
                                  attachment: (ImageRef) -> NSTextAttachment? = { _ in nil }) -> NSMutableAttributedString {
        parse(html, baseFont: baseFont, textColor: textColor, listMarkers: listMarkers) { ref in
            (attachment(ref) ?? keptImage(ref)).map { NSAttributedString(attachment: $0) }
        }
    }

    /// A picture the editor shows and writes back as it came: `cid:` keeps its Content-ID, other
    /// sources their address. Embedded (`data:`) pictures are drawn; web pictures are not fetched
    /// while writing (no request leaves the device), they show as a placeholder of their size.
    /// nil for sources that can't be sent (javascript:, file:, blob:).
    public static func keptImage(_ ref: ImageRef) -> InlineImageAttachment? {
        guard isSafeImageSource(ref.src) else { return nil }
        let att = InlineImageAttachment()
        if ref.src.lowercased().hasPrefix("cid:") { att.contentId = String(ref.src.dropFirst(4)) } else { att.src = ref.src }
        att.alt = ref.alt
        var image: PlatformImage?
        if ref.src.lowercased().hasPrefix("data:image/"), let comma = ref.src.firstIndex(of: ","),
           ref.src[..<comma].lowercased().hasSuffix(";base64"), let data = Data(base64Encoded: String(ref.src[ref.src.index(after: comma)...]), options: .ignoreUnknownCharacters) {
            image = PlatformImage(data: data)
        }
        att.width = ref.width
        att.height = ref.width != nil ? ref.height : nil
        att.image = image ?? placeholderImage(size: displaySize(width: ref.width, height: ref.height, natural: image?.size))
        att.bounds = CGRect(origin: .zero, size: displaySize(width: ref.width, height: ref.height, natural: image?.size))
        return att
    }

    /// The size a picture is shown at: its `width` (or natural size), at most `maxImageWidth`.
    public static func displaySize(width: Int?, height: Int? = nil, natural: CGSize?) -> CGSize {
        var size: CGSize
        if let w = width, w > 0 {
            let h = height.map(CGFloat.init) ?? natural.map { CGFloat(w) * $0.height / max(1, $0.width) } ?? CGFloat(w) * 0.6
            size = CGSize(width: CGFloat(w), height: max(1, h))
        } else if let natural, natural.width > 0 {
            size = natural
        } else {
            size = CGSize(width: 160, height: 100)
        }
        if size.width > maxImageWidth { size = CGSize(width: maxImageWidth, height: size.height * maxImageWidth / size.width) }
        return size
    }

    /// A grey box with a picture symbol, for pictures that aren't loaded.
    static func placeholderImage(size: CGSize) -> PlatformImage {
        #if os(macOS)
        return NSImage(size: size, flipped: false) { rect in
            NSColor.quaternaryLabelColor.setFill()
            NSBezierPath(roundedRect: rect.insetBy(dx: 0.5, dy: 0.5), xRadius: 6, yRadius: 6).fill()
            if let symbol = NSImage(systemSymbolName: "photo", accessibilityDescription: nil) {
                let side = min(28, rect.width * 0.4, rect.height * 0.4)
                let r = NSRect(x: rect.midX - side / 2, y: rect.midY - side / 2, width: side, height: side)
                symbol.draw(in: r, from: .zero, operation: .sourceOver, fraction: 0.5)
            }
            return true
        }
        #else
        return UIGraphicsImageRenderer(size: size).image { _ in
            let rect = CGRect(origin: .zero, size: size)
            UIColor.quaternaryLabel.setFill()
            UIBezierPath(roundedRect: rect.insetBy(dx: 0.5, dy: 0.5), cornerRadius: 6).fill()
            if let symbol = UIImage(systemName: "photo") {
                let side = min(28, rect.width * 0.4, rect.height * 0.4)
                symbol.draw(in: CGRect(x: rect.midX - side / 2, y: rect.midY - side / 2, width: side, height: side), blendMode: .normal, alpha: 0.5)
            }
        }
        #endif
    }

    static func parse(_ html: String, baseFont: PlatformFont, textColor: PlatformColor, listMarkers: Bool, image: (ImageRef) -> NSAttributedString?) -> NSMutableAttributedString {
        let root = HTMLParser.parse(html)
        return withoutActuallyEscaping(image) { image in
            let b = HTMLReader(base: baseFont, textColor: textColor, listMarkers: listMarkers, image: image)
            b.walkChildren(root, InlineState())
            b.flush()
            return b.assemble()
        }
    }

    // MARK: Runs and paragraphs on screen

    /// The font a run is shown in, from its attributes. Bold and italic come from `bold`/`italic`.
    public static func runFont(_ attrs: [NSAttributedString.Key: Any], heading: Int, codeBlock: Bool, bold: Bool, italic: Bool, base: PlatformFont) -> PlatformFont {
        let script = attrs[.posternScript] as? Int ?? 0
        let px = attrs[.posternFontSize] as? Int
        var points: CGFloat? = px.map { ComposeFonts.points(px: $0) }
        let style = RichTextStyle(rawValue: heading) ?? .body
        if style != .body { points = (base.pointSize * style.scale).rounded() }
        if script != 0 { points = ((points ?? base.pointSize) * 0.75).rounded() }
        if codeBlock || attrs[.posternCode] as? Bool == true {
            var f = PlatformFont.monospacedSystemFont(ofSize: ((points ?? base.pointSize) * 0.92).rounded(), weight: bold || style != .body ? .bold : .regular)
            if italic {
                #if os(macOS)
                f = NSFontManager.shared.convert(f, toHaveTrait: .italicFontMask)
                #else
                if let d = f.fontDescriptor.withSymbolicTraits(f.fontDescriptor.symbolicTraits.union(.traitItalic)) { f = UIFont(descriptor: d, size: f.pointSize) }
                #endif
            }
            return f
        }
        return ComposeFonts.font(stack: attrs[.posternFontFamily] as? String, points: points, bold: bold, italic: italic, base: base,
                                 weight: style == .body ? nil : style.weight)
    }

    /// Shows the runs of `range` in the fonts, colours and offsets their attributes ask for:
    /// call after changing a family, size, code, script, heading or the base font. Bold and italic
    /// are read from each run's current font (headings: italic only).
    public static func restyle(_ s: NSMutableAttributedString, range: NSRange? = nil, base: PlatformFont) {
        let r = range ?? NSRange(location: 0, length: s.length)
        guard r.length > 0, NSMaxRange(r) <= s.length else { return }
        let ns = s.string as NSString
        let paras = ns.paragraphRange(for: r)
        s.enumerateAttributes(in: paras) { attrs, run, _ in
            if attrs[.attachment] != nil { return }
            let heading = attrs[.posternHeading] as? Int ?? 0
            let font = attrs[.font] as? PlatformFont ?? base
            let bold = heading == 0 && ComposeFonts.isBold(font)
            let f = runFont(attrs, heading: heading, codeBlock: attrs[.posternCodeBlock] as? Bool ?? false, bold: bold, italic: ComposeFonts.isItalic(font), base: base)
            s.addAttribute(.font, value: f, range: run)
            let script = attrs[.posternScript] as? Int ?? 0
            if script != 0 { s.addAttribute(.baselineOffset, value: script > 0 ? f.pointSize * 0.45 : -f.pointSize * 0.2, range: run) } else { s.removeAttribute(.baselineOffset, range: run) }
        }
    }

    /// The paragraph style (indents, list, alignment) for a paragraph's block attributes.
    public static func paragraphStyle(quote: Int, indent: Int, lists: [NSTextList], alignment: NSTextAlignment, listMarkers: Bool = defaultListMarkers) -> NSParagraphStyle {
        let m = NSMutableParagraphStyle()
        m.textLists = lists
        m.alignment = alignment
        let q = CGFloat(max(0, quote)) * 14
        if !lists.isEmpty {
            let base = q + CGFloat(lists.count - 1) * indentStep
            m.headIndent = base + indentStep
            if listMarkers {
                m.firstLineHeadIndent = base
                m.tabStops = [NSTextTab(textAlignment: .right, location: base + indentStep / 2), NSTextTab(textAlignment: .left, location: base + indentStep)]
            } else {
                m.firstLineHeadIndent = base + indentStep
            }
        } else {
            let left = q + CGFloat(max(0, min(maxIndent, indent))) * indentStep
            m.headIndent = left
            m.firstLineHeadIndent = left
        }
        return m
    }

    /// Puts what is typed next at quote `level` (0 = not quoted): the attribute, the indent and
    /// the colour together, so no trace of a quote stays behind on an empty line.
    public static func setTypingQuote(_ t: inout [NSAttributedString.Key: Any], level: Int) {
        t[.posternQuote] = level > 0 ? level : nil
        if level == 0 { t[.posternQuotePlain] = nil }
        let old = t[.paragraphStyle] as? NSParagraphStyle
        t[.paragraphStyle] = paragraphStyle(quote: level, indent: t[.posternIndent] as? Int ?? 0, lists: old?.textLists ?? [],
                                            alignment: old?.alignment ?? .natural)
        if t[.posternColor] == nil {
            #if os(macOS)
            t[.foregroundColor] = level > 0 ? NSColor.secondaryLabelColor : defaultTextColor
            #else
            t[.foregroundColor] = level > 0 ? UIColor.secondaryLabel : defaultTextColor
            #endif
        }
    }

    /// Re-applies `paragraphStyle` to every paragraph touching `range` from its attributes
    /// (keeps each paragraph's lists and alignment).
    public static func applyParagraphLayout(_ s: NSMutableAttributedString, range: NSRange? = nil, listMarkers: Bool = defaultListMarkers) {
        let ns = s.string as NSString
        let r = range ?? NSRange(location: 0, length: s.length)
        guard s.length > 0 else { return }
        var loc = min(r.location, s.length)
        let end = min(s.length, NSMaxRange(r))
        repeat {
            let p = ns.paragraphRange(for: NSRange(location: min(loc, max(0, s.length - 1)), length: 0))
            guard p.length > 0 else { break }
            let a = s.attributes(at: p.location, effectiveRange: nil)
            let old = a[.paragraphStyle] as? NSParagraphStyle
            let style = paragraphStyle(quote: a[.posternQuote] as? Int ?? 0, indent: a[.posternIndent] as? Int ?? 0, lists: old?.textLists ?? [],
                                       alignment: old?.alignment ?? .natural, listMarkers: listMarkers)
            s.addAttribute(.paragraphStyle, value: style, range: p)
            loc = NSMaxRange(p)
        } while loc < end
    }

    // MARK: Pasted text

    /// Brings text pasted from another app (RTF, RTFD, Pages, Word) to what the editor sends, so
    /// what shows is what is sent (§ "pasted content"): fonts of the menu keep their stack, other
    /// fonts become the editor's; bold, italic, underline, strike, colours, highlights, links,
    /// lists, alignment, indents and sub/superscript stay; large text becomes a heading.
    public static func normalizePasted(_ s: NSMutableAttributedString, in range: NSRange, baseFont: PlatformFont, textColor: PlatformColor = defaultTextColor, listMarkers: Bool = defaultListMarkers) {
        guard range.length > 0, NSMaxRange(range) <= s.length else { return }
        let part = NSMutableAttributedString(attributedString: s.attributedSubstring(from: range))
        normalize(part, baseFont: baseFont, textColor: textColor, listMarkers: listMarkers)
        s.replaceCharacters(in: range, with: part)
    }

    static func normalize(_ s: NSMutableAttributedString, baseFont: PlatformFont, textColor: PlatformColor, listMarkers: Bool) {
        let full = NSRange(location: 0, length: s.length)
        let own = hex(textColor)
        var updates: [(NSRange, [NSAttributedString.Key: Any])] = []
        s.enumerateAttributes(in: full) { attrs, r, _ in
            var out: [NSAttributedString.Key: Any] = [:]
            if let a = attrs[.attachment] { out[.attachment] = a }
            let f = attrs[.font] as? PlatformFont
            let bold = f.map(ComposeFonts.isBold) ?? false
            let italic = f.map(ComposeFonts.isItalic) ?? false
            // <h1>–<h3> and large text come in as larger fonts: they become the editor's headings.
            let size = f?.pointSize ?? baseFont.pointSize
            var heading = attrs[.posternHeading] as? Int ?? 0
            if heading == 0 { heading = size >= baseFont.pointSize * 1.6 ? 1 : size >= baseFont.pointSize * 1.35 ? 2 : size >= baseFont.pointSize * 1.12 && bold ? 3 : 0 }
            if heading > 0 { out[.posternHeading] = heading }
            for k in [NSAttributedString.Key.posternFontFamily, .posternFontSize, .posternCode, .posternScript, .posternQuote, .posternQuotePlain,
                      .posternIndent, .posternCodeBlock, .posternColor, .posternBackground] {
                if let v = attrs[k] { out[k] = v }
            }
            let familyName: String? = f?.familyName
            if out[.posternFontFamily] == nil, let f, let fam = familyName {
                if let stack = ComposeFonts.stack(forFamilyName: fam) { out[.posternFontFamily] = stack } else if ComposeFonts.isMonospace(f), heading == 0 { out[.posternCode] = true }
            }
            #if os(macOS)
            let sup = attrs[.superscript] as? Int ?? 0
            #else
            let sup = 0
            #endif
            let offset = attrs[.baselineOffset] as? CGFloat ?? 0
            if out[.posternScript] == nil, sup != 0 || abs(offset) > 1 { out[.posternScript] = (sup != 0 ? sup : Int(offset)) > 0 ? 1 : -1 }
            if (attrs[.underlineStyle] as? Int ?? 0) != 0 { out[.underlineStyle] = NSUnderlineStyle.single.rawValue }
            if (attrs[.strikethroughStyle] as? Int ?? 0) != 0 { out[.strikethroughStyle] = NSUnderlineStyle.single.rawValue }
            if let link = attrs[.link] { out[.link] = link }
            // Coloured text keeps its colour (anything but near-black or the editor's own text colour).
            if out[.posternColor] == nil, out[.link] == nil, let c = (attrs[.foregroundColor] as? PlatformColor).flatMap(hex), !ComposeColor.isDefaultText(c), !near(c, own) {
                out[.posternColor] = c
            }
            if out[.posternBackground] == nil, let c = (attrs[.backgroundColor] as? PlatformColor), alpha(c) > 0.05, let h = hex(c), !near(h, "#ffffff") {
                out[.posternBackground] = h
            }
            if let p = attrs[.paragraphStyle] as? NSParagraphStyle {
                let m = NSMutableParagraphStyle()
                m.textLists = p.textLists
                if [.center, .right, .justified].contains(p.alignment) { m.alignment = p.alignment }
                if p.textLists.isEmpty, out[.posternIndent] == nil, out[.posternQuote] == nil, p.headIndent >= 20 {
                    out[.posternIndent] = min(maxIndent, Int((p.headIndent / 36).rounded()))
                }
                out[.paragraphStyle] = m
            }
            updates.append((r, out))
        }
        for (r, attrs) in updates { s.setAttributes(attrs, range: r) }
        finishAttributes(s, base: baseFont, textColor: textColor, listMarkers: listMarkers)
    }

    /// Display attributes (font, colours) for canonical ones; paragraph layout.
    static func finishAttributes(_ s: NSMutableAttributedString, base: PlatformFont, textColor: PlatformColor, listMarkers: Bool) {
        let full = NSRange(location: 0, length: s.length)
        guard full.length > 0 else { return }
        s.enumerateAttributes(in: full) { attrs, r, _ in
            if attrs[.attachment] != nil { return }
            let heading = attrs[.posternHeading] as? Int ?? 0
            let f = attrs[.font] as? PlatformFont
            let font = runFont(attrs, heading: heading, codeBlock: attrs[.posternCodeBlock] as? Bool ?? false,
                               bold: heading == 0 && (f.map(ComposeFonts.isBold) ?? false), italic: f.map(ComposeFonts.isItalic) ?? false, base: base)
            s.addAttribute(.font, value: font, range: r)
            if attrs[.link] != nil {
                s.removeAttribute(.foregroundColor, range: r)
            } else {
                s.addAttribute(.foregroundColor, value: (attrs[.posternColor] as? String).flatMap(ComposeColor.color) ?? textColor, range: r)
            }
            if let bg = (attrs[.posternBackground] as? String).flatMap(ComposeColor.color) { s.addAttribute(.backgroundColor, value: bg, range: r) } else { s.removeAttribute(.backgroundColor, range: r) }
            let script = attrs[.posternScript] as? Int ?? 0
            if script != 0 { s.addAttribute(.baselineOffset, value: script > 0 ? font.pointSize * 0.45 : -font.pointSize * 0.2, range: r) }
        }
        applyParagraphLayout(s, listMarkers: listMarkers)
    }

    static func alpha(_ c: PlatformColor) -> CGFloat {
        #if os(macOS)
        c.usingColorSpace(.sRGB)?.alphaComponent ?? c.alphaComponent
        #else
        var a: CGFloat = 0
        c.getWhite(nil, alpha: &a)
        return a
        #endif
    }

    static func near(_ a: String, _ b: String?) -> Bool {
        guard let b, let x = UInt32(a.dropFirst(), radix: 16), let y = UInt32(b.dropFirst(), radix: 16) else { return false }
        let d = [16, 8, 0].map { abs(Int((x >> $0) & 0xff) - Int((y >> $0) & 0xff)) }
        return d.allSatisfy { $0 < 11 }
    }

    // MARK: Pictures sent inline

    /// The picture made smaller for sending inline when it is much larger than it is shown:
    /// at most `maxPixelWidth` wide, JPEG stays JPEG, everything else becomes PNG. Animated
    /// GIFs and pictures already small enough come back nil (send the original).
    public static func scaledForMail(_ data: Data, maxPixelWidth: Int) -> (data: Data, contentType: String)? {
        guard maxPixelWidth > 0, let source = CGImageSourceCreateWithData(data as CFData, nil) else { return nil }
        if CGImageSourceGetCount(source) > 1 { return nil }
        guard let props = CGImageSourceCopyPropertiesAtIndex(source, 0, nil) as? [CFString: Any],
              let pw = (props[kCGImagePropertyPixelWidth] as? NSNumber)?.intValue, let ph = (props[kCGImagePropertyPixelHeight] as? NSNumber)?.intValue,
              pw > maxPixelWidth else { return nil }
        let h = max(1, Int((Double(ph) * Double(maxPixelWidth) / Double(pw)).rounded()))
        let opts: [CFString: Any] = [
            kCGImageSourceCreateThumbnailFromImageAlways: true,
            kCGImageSourceThumbnailMaxPixelSize: max(maxPixelWidth, h),
            kCGImageSourceCreateThumbnailWithTransform: false,
        ]
        guard let thumb = CGImageSourceCreateThumbnailAtIndex(source, 0, opts as CFDictionary) else { return nil }
        let isJPEG = data.starts(with: [0xFF, 0xD8, 0xFF])
        let out = NSMutableData()
        let type = (isJPEG ? UTType.jpeg : UTType.png).identifier as CFString
        guard let dest = CGImageDestinationCreateWithData(out, type, 1, nil) else { return nil }
        var destOpts: [CFString: Any] = [:]
        if isJPEG {
            destOpts[kCGImageDestinationLossyCompressionQuality] = 0.85
            if let o = props[kCGImagePropertyOrientation] { destOpts[kCGImagePropertyOrientation] = o }
        }
        CGImageDestinationAddImage(dest, thumb, destOpts as CFDictionary)
        guard CGImageDestinationFinalize(dest) else { return nil }
        return (out as Data, isJPEG ? "image/jpeg" : "image/png")
    }
}

// MARK: - Reader

struct InlineState {
    var bold = false, italic = false, underline = false, strike = false, code = false
    var script = 0
    var link: String?
    var family: String?
    var size: Int?
    var color: String?
    var background: String?
}

struct BlockState {
    var quote = 0
    var quotePlain = 0
    var lists: [NSTextList] = []
    var indent = 0
    var align: NSTextAlignment?
    var heading = 0
    var codeBlock = false
}

/// Walks the HTML tree into paragraphs of editor text.
final class HTMLReader {
    let base: PlatformFont
    let textColor: PlatformColor
    let listMarkers: Bool
    let image: (RichTextHTML.ImageRef) -> NSAttributedString?
    var paras: [(text: NSMutableAttributedString, block: BlockState)] = []
    var cur: NSMutableAttributedString?
    var curBlock = BlockState()
    var block = BlockState()

    init(base: PlatformFont, textColor: PlatformColor, listMarkers: Bool, image: @escaping (RichTextHTML.ImageRef) -> NSAttributedString?) {
        self.base = base
        self.textColor = textColor
        self.listMarkers = listMarkers
        self.image = image
    }

    // MARK: Text

    func attributes(_ s: InlineState, _ b: BlockState) -> [NSAttributedString.Key: Any] {
        var a: [NSAttributedString.Key: Any] = [:]
        if let f = s.family { a[.posternFontFamily] = f }
        if let px = s.size { a[.posternFontSize] = px }
        if s.code, !b.codeBlock { a[.posternCode] = true }
        if s.script != 0, !b.codeBlock { a[.posternScript] = s.script }
        a[.font] = RichTextHTML.runFont(a, heading: b.heading, codeBlock: b.codeBlock, bold: s.bold && !b.codeBlock, italic: s.italic && !b.codeBlock, base: base)
        if let link = s.link, !b.codeBlock {
            a[.link] = URL(string: link) ?? link
        }
        if let c = s.color, !b.codeBlock {
            a[.posternColor] = c
            if s.link == nil { a[.foregroundColor] = ComposeColor.color(c) }
        }
        if a[.foregroundColor] == nil, s.link == nil || b.codeBlock { a[.foregroundColor] = textColor }
        if let bg = s.background, !b.codeBlock {
            a[.posternBackground] = bg
            a[.backgroundColor] = ComposeColor.color(bg)
        }
        if s.underline, !b.codeBlock { a[.underlineStyle] = NSUnderlineStyle.single.rawValue }
        if s.strike, !b.codeBlock { a[.strikethroughStyle] = NSUnderlineStyle.single.rawValue }
        if s.script != 0, !b.codeBlock, let f = a[.font] as? PlatformFont { a[.baselineOffset] = s.script > 0 ? f.pointSize * 0.45 : -f.pointSize * 0.2 }
        return a
    }

    func ensure() -> NSMutableAttributedString {
        if let cur { return cur }
        let n = NSMutableAttributedString()
        cur = n
        curBlock = block
        return n
    }

    func appendText(_ raw: String, _ s: InlineState) {
        var t = ""
        var lastSpace = false
        for ch in raw {
            if ch == " " || ch == "\t" || ch == "\n" || ch == "\r" || ch == "\u{0C}" {
                if !lastSpace { t.append(" ") }
                lastSpace = true
            } else {
                t.append(ch)
                lastSpace = false
            }
        }
        if t.isEmpty { return }
        if t.hasPrefix(" ") {
            let last: unichar? = cur.flatMap { $0.length > 0 ? ($0.string as NSString).character(at: $0.length - 1) : nil }
            if last == nil || last == 0x20 || last == 0x2028 { t.removeFirst() }
        }
        if t.isEmpty { return }
        ensure().append(NSAttributedString(string: t, attributes: attributes(s, curBlockFor())))
    }

    func curBlockFor() -> BlockState { cur == nil ? block : curBlock }

    func trimTrailingSpaces(_ m: NSMutableAttributedString) {
        while m.length > 0, (m.string as NSString).character(at: m.length - 1) == 0x20 { m.deleteCharacters(in: NSRange(location: m.length - 1, length: 1)) }
    }

    func flush() {
        guard let c = cur else { return }
        trimTrailingSpaces(c)
        if c.length > 0, (c.string as NSString).character(at: c.length - 1) == 0x2028 { c.deleteCharacters(in: NSRange(location: c.length - 1, length: 1)) }
        trimTrailingSpaces(c)
        paras.append((c, curBlock))
        cur = nil
    }

    func emitBlock(_ att: NSTextAttachment) {
        flush()
        var b = block
        b.heading = 0
        b.codeBlock = false
        paras.append((NSMutableAttributedString(attachment: att), b))
    }

    // MARK: Tree

    func walkChildren(_ n: HTMLNode, _ s: InlineState) {
        for c in n.children { walk(c, s) }
    }

    func walk(_ n: HTMLNode, _ inherited: InlineState) {
        guard let tag = n.tag else {
            appendText(n.text, inherited)
            return
        }
        var s = inherited
        applyInlineStyle(n, &s)
        switch tag {
        case "br":
            let c = ensure()
            trimTrailingSpaces(c)
            c.append(NSAttributedString(string: "\u{2028}", attributes: attributes(s, curBlock)))
        case "img":
            func num(_ k: String) -> Int? { n.attrs[k].flatMap { Int($0.trimmingCharacters(in: CharacterSet(charactersIn: "px "))) } }
            let ref = RichTextHTML.ImageRef(src: n.attrs["src"] ?? "", alt: n.attrs["alt"], width: num("width"), height: num("height"))
            if let a = image(ref) {
                let m = NSMutableAttributedString(attributedString: a)
                var attrs = attributes(s, curBlockFor())
                attrs[.posternCode] = nil
                for (k, v) in attrs where m.length > 0 && m.attribute(k, at: 0, effectiveRange: nil) == nil { m.addAttribute(k, value: v, range: NSRange(location: 0, length: m.length)) }
                ensure().append(m)
            }
        case "hr":
            emitBlock(HorizontalRuleAttachment())
        case "table":
            emitBlock(table(n))
        case "pre":
            flush()
            let saved = block
            block.codeBlock = true
            block.heading = 0
            var text = n.textContent
            if text.hasPrefix("\r\n") { text.removeFirst(2) } else if text.hasPrefix("\n") { text.removeFirst() }
            text = text.replacingOccurrences(of: "\r\n", with: "\n")
            for line in text.split(separator: "\n", omittingEmptySubsequences: false) {
                let m = NSMutableAttributedString(string: String(line), attributes: attributes(InlineState(), block))
                paras.append((m, block))
            }
            block = saved
        case "ul", "ol", "menu":
            flush()
            let saved = block
            let ordered = tag == "ol"
            let start = n.attrs["start"].flatMap { Int($0.trimmingCharacters(in: .whitespaces)) } ?? 1
            let typeAttr = n.attrs["type"] ?? ""
            let format: NSTextList.MarkerFormat = ordered
                ? (typeAttr == "a" ? .lowercaseAlpha : typeAttr == "A" ? .uppercaseAlpha : typeAttr == "i" ? .lowercaseRoman : typeAttr == "I" ? .uppercaseRoman : .decimal)
                : (block.lists.count % 3 == 0 ? .disc : block.lists.count % 3 == 1 ? .circle : .square)
            // Numbers get their period where the editor draws the markers itself (iOS).
            block.lists.append(NSTextList(markerFormat: ordered && !listMarkers ? RichTextHTML.dotted(format) : format, options: [],
                                          startingItemNumber: ordered ? start : 1))
            block.heading = 0
            walkChildren(n, s)
            flush()
            block = saved
        case "li":
            flush()
            let saved = block
            block.heading = 0
            if block.lists.isEmpty { block.lists = [NSTextList(markerFormat: .disc, options: 0)] }
            let before = paras.count
            walkChildren(n, s)
            if cur != nil { flush() } else if paras.count == before { paras.append((NSMutableAttributedString(), block)) }
            block = saved
        case "blockquote":
            flush()
            let saved = block
            let st = n.style
            let gmailIndent = n.attrs["type"]?.lowercased() != "cite" && (st["border"].map { $0.contains("none") || $0 == "0" } ?? false)
                && (st["margin"] != nil || st["margin-left"] != nil)
            if gmailIndent {
                block.indent = min(RichTextHTML.maxIndent, block.indent + max(1, indentLevel(st)))
            } else {
                block.quote += 1
                if n.attrs["type"]?.lowercased() != "cite" { block.quotePlain |= 1 << (block.quote - 1) }
                block.indent = 0
            }
            walkChildren(n, s)
            flush()
            block = saved
        case "td", "th", "tr", "tbody", "thead", "tfoot", "caption":
            // Outside a table: their text as paragraphs.
            blockElement(n, s, forcesParagraph: false)
        default:
            if HTMLParser.blockish.contains(tag) {
                blockElement(n, s, forcesParagraph: tag == "p" || tag.first == "h")
            } else {
                walkChildren(n, s)
            }
        }
    }

    func blockElement(_ n: HTMLNode, _ s: InlineState, forcesParagraph: Bool) {
        flush()
        let saved = block
        let tag = n.tag ?? ""
        if tag.count == 2, tag.first == "h", let level = Int(String(tag.last!)), (1...6).contains(level), block.lists.isEmpty {
            block.heading = min(3, level)
        }
        let st = n.style
        if let a = alignment(st["text-align"] ?? n.attrs["align"]) { block.align = a }
        if tag == "center" { block.align = .center }
        if block.lists.isEmpty {
            block.indent = min(RichTextHTML.maxIndent, block.indent + indentLevel(st))
        }
        let before = paras.count
        walkChildren(n, s)
        if cur != nil { flush() } else if forcesParagraph, paras.count == before { paras.append((NSMutableAttributedString(), block)) }
        block = saved
    }

    func alignment(_ v: String?) -> NSTextAlignment?? {
        guard let v = v?.trimmingCharacters(in: .whitespaces).lowercased() else { return nil }
        switch v {
        case "center", "-webkit-center", "middle": return .some(.center)
        case "right", "end", "-webkit-right": return .some(.right)
        case "justify": return .some(.justified)
        case "left", "start", "-webkit-left": return .some(nil)
        default: return nil
        }
    }

    /// Indent levels from margin-left (or the margin shorthand) and padding-left.
    func indentLevel(_ st: [String: String]) -> Int {
        var px: Double = 0
        if let m = st["margin-left"] {
            px += length(m)
        } else if let m = st["margin"] {
            let parts = m.split(separator: " ").map(String.init)
            let left = parts.count == 4 ? parts[3] : parts.count >= 2 ? parts[1] : parts.first ?? "0"
            px += length(left)
        }
        var levels = Int((px / 40).rounded())
        if let p = st["padding-left"], length(p) > 0 { levels += max(1, Int((length(p) / 40).rounded())) }
        return max(0, min(RichTextHTML.maxIndent, levels))
    }

    func length(_ v: String) -> Double {
        let t = v.trimmingCharacters(in: .whitespaces).lowercased()
        func num(_ suffix: String) -> Double? { t.hasSuffix(suffix) ? Double(t.dropLast(suffix.count).trimmingCharacters(in: .whitespaces)) : nil }
        if let n = num("px") { return n }
        if let n = num("pt") { return n * 4 / 3 }
        if let n = num("rem") { return n * 16 }
        if let n = num("em") { return n * 16 }
        if let n = num("in") { return n * 96 }
        if let n = num("cm") { return n * 96 / 2.54 }
        return Double(t) ?? 0
    }

    func applyInlineStyle(_ n: HTMLNode, _ s: inout InlineState) {
        switch n.tag ?? "" {
        case "b", "strong": s.bold = true
        case "i", "em": s.italic = true
        case "u", "ins": s.underline = true
        case "s", "strike", "del": s.strike = true
        case "code", "tt", "kbd", "samp": s.code = true
        case "sub": s.script = -1
        case "sup": s.script = 1
        case "mark": s.background = "#ffff00"
        case "a":
            if let href = n.attrs["href"]?.trimmingCharacters(in: .whitespacesAndNewlines), RichTextHTML.isSafeLink(href) { s.link = href }
        case "font":
            if let c = n.attrs["color"].flatMap(ComposeColor.hex(css:)) { s.color = ComposeColor.isDefaultText(c) ? nil : c }
            if let f = n.attrs["face"].flatMap(ComposeFonts.canonicalStack) { s.family = f }
            if let size = n.attrs["size"].flatMap({ Int($0.trimmingCharacters(in: .whitespaces)) }) {
                switch size {
                case ...2: s.size = 12
                case 3: s.size = nil
                case 4: s.size = 18
                case 5: s.size = 24
                case 6: s.size = 32
                default: s.size = 48
                }
            }
        default: break
        }
        let st = n.style
        guard !st.isEmpty else { return }
        if let w = st["font-weight"]?.lowercased() {
            if w == "bold" || w == "bolder" { s.bold = true } else if w == "normal" || w == "lighter" { s.bold = false } else if let n = Int(w) { s.bold = n >= 600 }
        }
        if let fs = st["font-style"]?.lowercased() { s.italic = fs.contains("italic") || fs.contains("oblique") }
        let deco = (st["text-decoration"] ?? st["text-decoration-line"])?.lowercased()
        if let deco {
            if deco.contains("underline") { s.underline = true }
            if deco.contains("line-through") { s.strike = true }
            if deco == "none" { s.underline = false; s.strike = false }
        }
        if let c = st["color"].flatMap(ComposeColor.hex(css:)) { s.color = ComposeColor.isDefaultText(c) ? nil : c }
        if let bg = (st["background-color"] ?? st["background"]).flatMap(ComposeColor.hex(css:)) {
            s.background = bg == "#ffffff" ? nil : bg
        } else if let v = st["background-color"]?.lowercased(), v.contains("transparent") || v == "none" || v == "initial" || v == "inherit" {
            s.background = nil
        }
        if let f = st["font-family"].flatMap(ComposeFonts.canonicalStack) { s.family = f }
        if let size = st["font-size"]?.trimmingCharacters(in: .whitespaces).lowercased() {
            if size.hasSuffix("px"), let v = Double(size.dropLast(2).trimmingCharacters(in: .whitespaces)) {
                s.size = Int(v.rounded())
            } else if size.hasSuffix("pt"), let v = Double(size.dropLast(2).trimmingCharacters(in: .whitespaces)) {
                s.size = Int((v * 4 / 3).rounded())
            }
        }
        if let va = st["vertical-align"]?.lowercased() {
            if va == "super" { s.script = 1 } else if va == "sub" { s.script = -1 }
        }
    }

    // MARK: Tables

    func table(_ n: HTMLNode) -> TableAttachment {
        var rows: [[TableAttachment.Cell]] = []
        func collect(_ node: HTMLNode) {
            for c in node.children {
                switch c.tag {
                case "tr":
                    var row: [TableAttachment.Cell] = []
                    for cell in c.children where cell.tag == "td" || cell.tag == "th" {
                        let span = { (k: String) in max(1, min(100, cell.attrs[k].flatMap { Int($0.trimmingCharacters(in: .whitespaces)) } ?? 1)) }
                        let align = alignment(cell.style["text-align"] ?? cell.attrs["align"]).flatMap { $0 }
                        let a: String? = align == .center ? "center" : align == .right ? "right" : align == .justified ? "justify" : nil
                        row.append(TableAttachment.Cell(html: cellHTML(cell), isHeader: cell.tag == "th", colspan: span("colspan"), rowspan: span("rowspan"), align: a))
                    }
                    rows.append(row)
                case "thead", "tbody", "tfoot": collect(c)
                case "table": break // a table in a table: not in the subset
                default: break
                }
            }
        }
        collect(n)
        let t = TableAttachment(rows: rows)
        t.fontSize = (base.pointSize * 0.92).rounded()
        return t
    }

    /// A cell's content as inline HTML: its paragraphs become lines.
    func cellHTML(_ cell: HTMLNode) -> String {
        let sub = HTMLReader(base: base, textColor: textColor, listMarkers: false, image: image)
        sub.walkChildren(cell, InlineState())
        sub.flush()
        return sub.paras.map { p in
            RichTextHTML.inlineHTML(p.text, NSRange(location: 0, length: p.text.length))
        }.joined(separator: "<br>")
    }

    // MARK: Assembling

    func assemble() -> NSMutableAttributedString {
        let out = NSMutableAttributedString()
        var counters: [ObjectIdentifier: Int] = [:]
        var ranges: [(NSRange, BlockState)] = []
        let plain = attributes(InlineState(), BlockState())
        for (i, p) in paras.enumerated() {
            if i > 0 {
                let prev = ranges[i - 1]
                var a = out.length > 0 && prev.0.length > 0 ? out.attributes(at: out.length - 1, effectiveRange: nil) : plain
                a[.attachment] = nil
                a[.link] = nil
                if a[.font] == nil { a = plain }
                out.append(NSAttributedString(string: "\n", attributes: a))
                ranges[i - 1].0.length += 1
            }
            let start = out.length
            if let list = p.block.lists.last {
                let id = ObjectIdentifier(list)
                let n = counters[id, default: 0]
                counters[id] = n + 1
                if listMarkers {
                    var a = p.text.length > 0 ? p.text.attributes(at: 0, effectiveRange: nil) : attributes(InlineState(), p.block)
                    a[.attachment] = nil
                    a[.link] = nil
                    let marker = list.marker(forItemNumber: list.startingItemNumber + n)
                    out.append(NSAttributedString(string: "\t\(marker)\(RichTextHTML.isOrdered(list) && !marker.hasSuffix(".") ? "." : "")\t", attributes: a))
                }
            }
            if p.text.length == 0, !(listMarkers && !p.block.lists.isEmpty) {
                // Empty paragraph: its newline carries the paragraph's attributes.
            }
            out.append(p.text)
            ranges.append((NSRange(location: start, length: out.length - start), p.block))
        }
        for (r, b) in ranges {
            // An empty last paragraph has no characters to hold its attributes.
            guard r.length > 0 else { continue }
            var attrs: [NSAttributedString.Key: Any] = [
                .paragraphStyle: RichTextHTML.paragraphStyle(quote: b.quote, indent: b.lists.isEmpty ? b.indent : 0, lists: b.lists, alignment: b.align ?? .natural, listMarkers: listMarkers),
            ]
            if b.quote > 0 { attrs[.posternQuote] = b.quote }
            if b.quotePlain != 0 { attrs[.posternQuotePlain] = b.quotePlain }
            if b.heading > 0 { attrs[.posternHeading] = b.heading }
            if b.indent > 0, b.lists.isEmpty { attrs[.posternIndent] = b.indent }
            if b.codeBlock { attrs[.posternCodeBlock] = true }
            out.addAttributes(attrs, range: r)
            if b.heading > 0 || b.codeBlock {
                // The newline of a heading takes the heading's font.
                let last = NSMaxRange(r) - 1
                if last >= r.location, (out.string as NSString).character(at: last) == 0x0A {
                    out.addAttribute(.font, value: RichTextHTML.runFont([:], heading: b.heading, codeBlock: b.codeBlock, bold: false, italic: false, base: base), range: NSRange(location: last, length: 1))
                }
            }
        }
        return out
    }
}
