import AppKit

extension NSAttributedString.Key {
    /// Paragraphs inside a quote block (Format ▸ Quote Level). Value: nesting level (Int ≥ 1).
    public static let posternQuote = NSAttributedString.Key("app.postern.quote")
    /// Heading paragraphs (Format ▸ Style): 2 = Heading (<h2>), 3 = Subheading (<h3>), as the web editor writes.
    public static let posternHeading = NSAttributedString.Key("app.postern.heading")
    /// A colour chosen for the text, as "#rrggbb" (the run's foregroundColor shows it).
    public static let posternColor = NSAttributedString.Key("app.postern.color")
}

/// Text styles of the compose format bar.
public enum RichTextStyle: Int, CaseIterable, Sendable {
    case body = 0, heading = 2, subheading = 3

    public var title: String {
        switch self {
        case .body: String(localized: "Body")
        case .heading: String(localized: "Heading")
        case .subheading: String(localized: "Subheading")
        }
    }

    /// The editor font for this style, from the body font.
    public func font(base: NSFont) -> NSFont {
        switch self {
        case .body: base
        case .heading: NSFont.systemFont(ofSize: (base.pointSize * 1.45).rounded(), weight: .bold)
        case .subheading: NSFont.systemFont(ofSize: (base.pointSize * 1.18).rounded(), weight: .semibold)
        }
    }
}

/// A picture in the text of a message being written: uploaded inline, referenced as `cid:`.
public final class InlineImageAttachment: NSTextAttachment {
    public var contentId: String?
    public var uploadId: ID?
    public var filename: String = "image.png"
    /// A picture kept by its address, not uploaded with the draft: a signature picture on the Hub
    /// (`/api/v1/uploads/<id>`, sent as a cid: part by the Hub) or a web picture. Written back as is.
    public var src: String?
    /// The size the picture is shown at in the message (the img's width/height).
    public var htmlWidth: Int?
    public var htmlHeight: Int?
    public var alt: String?
    public var altText: String { alt ?? (filename as NSString).deletingPathExtension }
}

/// The HTML a message is sent with, from the editor's attributed text, and back.
///
/// Output uses only tags every mail client and the Hub's sanitizer keep: p, h2, h3, br, b, i, u,
/// s, a, ul, ol, li, blockquote, img, and `<span style="color:…">` for coloured text. The web
/// editor writes the same subset (it has no colour button, but keeps coloured text).
public enum RichTextHTML {
    // MARK: Attributed string → HTML

    public static func html(from text: NSAttributedString) -> String {
        let ns = text.string as NSString
        guard ns.length > 0 else { return DraftHTML.emptyBody }
        var out = ""
        // Open block structure: quote depth, then the list stack.
        var quoteDepth = 0
        var openLists: [NSTextList] = []

        func closeLists(to depth: Int) {
            while openLists.count > depth {
                let l = openLists.removeLast()
                out += "</li>" + (isOrdered(l) ? "</ol>" : "</ul>")
            }
        }

        var location = 0
        while location < ns.length {
            let para = ns.paragraphRange(for: NSRange(location: location, length: 0))
            location = NSMaxRange(para)
            // Content without the paragraph's trailing newline.
            var contentRange = para
            while contentRange.length > 0 {
                let last = ns.character(at: NSMaxRange(contentRange) - 1)
                if last == 0x0A || last == 0x0D || last == 0x2029 || last == 0x2028 { contentRange.length -= 1 } else { break }
            }
            let attrs = para.length > 0 ? text.attributes(at: para.location, effectiveRange: nil) : [:]
            let style = attrs[.paragraphStyle] as? NSParagraphStyle
            let lists = style?.textLists ?? []
            let quote = attrs[.posternQuote] as? Int ?? 0

            // Quote level changes close every list first.
            if quote != quoteDepth {
                closeLists(to: 0)
                while quoteDepth > quote { out += "</blockquote>"; quoteDepth -= 1 }
                while quoteDepth < quote { out += #"<blockquote type="cite">"#; quoteDepth += 1 }
            }

            if !lists.isEmpty {
                // TextKit writes list markers into the text as "\t•\t" / "\t1.\t": drop them.
                let head = ns.substring(with: NSRange(location: contentRange.location, length: min(16, contentRange.length)))
                if let m = head.firstMatch(of: /^\t?[^\t\n]{0,10}\t/) {
                    let cut = (String(m.output) as NSString).length
                    contentRange = NSRange(location: contentRange.location + cut, length: contentRange.length - cut)
                }
            }
            let heading = lists.isEmpty ? (attrs[.posternHeading] as? Int).flatMap(RichTextStyle.init(rawValue:)) ?? .body : .body
            let inline = inlineHTML(text, contentRange, heading: heading != .body)
            if lists.isEmpty {
                closeLists(to: 0)
                let tag = heading == .heading ? "h2" : heading == .subheading ? "h3" : "p"
                out += inline.isEmpty ? "<\(tag)><br></\(tag)>" : "<\(tag)>\(inline)</\(tag)>"
                continue
            }
            // Keep the lists this paragraph shares with the previous one; close or open the rest.
            var common = 0
            while common < openLists.count, common < lists.count, openLists[common] === lists[common] { common += 1 }
            if common == openLists.count, common == lists.count {
                out += "</li><li>"
            } else if common == openLists.count {
                for l in lists[common...] {
                    out += (isOrdered(l) ? "<ol>" : "<ul>") + "<li>"
                    openLists.append(l)
                }
            } else {
                closeLists(to: common)
                if common == lists.count {
                    out += "</li><li>"
                } else {
                    for l in lists[common...] {
                        out += (isOrdered(l) ? "<ol>" : "<ul>") + "<li>"
                        openLists.append(l)
                    }
                }
            }
            out += inline.isEmpty ? "<br>" : inline
        }
        closeLists(to: 0)
        while quoteDepth > 0 { out += "</blockquote>"; quoteDepth -= 1 }
        return out
    }

    static func isOrdered(_ l: NSTextList) -> Bool {
        switch l.markerFormat {
        case .decimal, .lowercaseAlpha, .uppercaseAlpha, .lowercaseRoman, .uppercaseRoman, .octal, .lowercaseHexadecimal, .uppercaseHexadecimal:
            return true
        default:
            return false
        }
    }

    /// One paragraph's runs as inline HTML.
    static func inlineHTML(_ text: NSAttributedString, _ range: NSRange, heading: Bool = false) -> String {
        guard range.length > 0 else { return "" }
        var out = ""
        // List markers NSTextView draws are not part of the string; tabs it inserts before list
        // items are: drop a leading "\t•\t"-style marker if present.
        text.enumerateAttributes(in: range) { attrs, r, _ in
            if let att = attrs[.attachment] as? NSTextAttachment {
                if let inline = att as? InlineImageAttachment, let src = inline.src {
                    var tag = #"<img src="\#(escapeAttr(src))""#
                    if let w = inline.htmlWidth { tag += #" width="\#(w)""# }
                    if let h = inline.htmlHeight { tag += #" height="\#(h)""# }
                    out += tag + #" alt="\#(escapeAttr(inline.altText))">"#
                } else if let inline = att as? InlineImageAttachment, let cid = inline.contentId {
                    out += #"<img src="cid:\#(escapeAttr(cid))" alt="\#(escapeAttr(inline.altText))">"#
                }
                return
            }
            var s = escapeText((text.string as NSString).substring(with: r))
            if s.isEmpty { return }
            let font = attrs[.font] as? NSFont
            let traits = font.map { NSFontManager.shared.traits(of: $0) } ?? []
            // A heading is bold by itself: its font says nothing about <b>.
            let bold = !heading && traits.contains(.boldFontMask)
            let italic = traits.contains(.italicFontMask)
            let underline = (attrs[.underlineStyle] as? Int ?? 0) != 0
            let strike = (attrs[.strikethroughStyle] as? Int ?? 0) != 0
            if bold { s = "<b>\(s)</b>" }
            if italic { s = "<i>\(s)</i>" }
            if strike { s = "<s>\(s)</s>" }
            if let hex = attrs[.posternColor] as? String, isHexColor(hex) { s = #"<span style="color:\#(hex)">\#(s)</span>"# }
            let link: String? = (attrs[.link] as? URL)?.absoluteString ?? (attrs[.link] as? String)
            if let link, isSafeLink(link) {
                s = #"<a href="\#(escapeAttr(link))">\#(s)</a>"#
            } else if underline {
                s = "<u>\(s)</u>"
            }
            out += s
        }
        return out
    }

    static func isHexColor(_ s: String) -> Bool {
        s.wholeMatch(of: /#[0-9a-fA-F]{6}/) != nil
    }

    /// "#rrggbb" of a colour in sRGB.
    public static func hex(_ c: NSColor) -> String? {
        guard let c = c.usingColorSpace(.sRGB) else { return nil }
        return String(format: "#%02x%02x%02x", Int((c.redComponent * 255).rounded()), Int((c.greenComponent * 255).rounded()), Int((c.blueComponent * 255).rounded()))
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
        html.replacingOccurrences(of: #"(?i)<br\s*/?>|</p>|</li>|</div>"#, with: "\n", options: .regularExpression)
            .replacingOccurrences(of: "<[^>]*>", with: "", options: .regularExpression)
            .replacingOccurrences(of: "&nbsp;", with: " ").replacingOccurrences(of: "&lt;", with: "<")
            .replacingOccurrences(of: "&gt;", with: ">").replacingOccurrences(of: "&quot;", with: "\"")
            .replacingOccurrences(of: "&amp;", with: "&")
    }

    // MARK: HTML → attributed string

    /// Placeholder for each <img> while WebKit's importer reads the HTML; the caller swaps them
    /// for attachments (it knows which pictures it can show).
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

    /// Reads HTML into editor text in the system font. Pictures become placeholders listed in
    /// `images` (their src values, in order). Runs on the main thread (WebKit importer).
    @MainActor
    public static func attributedString(from html: String, baseFont: NSFont = .systemFont(ofSize: NSFont.systemFontSize), textColor: NSColor = .textColor) -> (text: NSMutableAttributedString, images: [String]) {
        var images: [String] = []
        let marked = html.replacing(/(?i)<img\b[^>]*>/) { m in
            let tag = String(m.output)
            let src = tag.firstMatch(of: /(?i)\ssrc\s*=\s*"([^"]*)"/).map { String($0.1) } ?? ""
            images.append(src)
            return imagePlaceholder(images.count - 1)
        }
        // Mark quote blocks so they come back as quote levels, not as WebKit's margins.
        let quoted = marked
            .replacingOccurrences(of: #"(?i)<blockquote\b[^>]*>"#, with: "<blockquote>\u{2063}QS\u{2063}", options: .regularExpression)
            .replacingOccurrences(of: #"(?i)</blockquote>"#, with: "\u{2063}QE\u{2063}</blockquote>", options: .regularExpression)
        let doc = "<!doctype html><meta charset=\"utf-8\"><style>body{font-family:-apple-system;font-size:\(Int(baseFont.pointSize))px} p{margin:0 0 0 0}</style><body>\(quoted)</body>"
        let opts: [NSAttributedString.DocumentReadingOptionKey: Any] = [.documentType: NSAttributedString.DocumentType.html, .characterEncoding: String.Encoding.utf8.rawValue]
        let parsed = (try? NSMutableAttributedString(data: Data(doc.utf8), options: opts, documentAttributes: nil)) ?? NSMutableAttributedString(string: plainText(html))
        normalize(parsed, baseFont: baseFont, textColor: textColor)
        applyQuoteMarkers(parsed)
        // WebKit ends the document with a newline; the editor does not need it.
        while parsed.length > 0, parsed.string.hasSuffix("\n") { parsed.deleteCharacters(in: NSRange(location: parsed.length - 1, length: 1)) }
        return (parsed, images)
    }

    /// Keeps bold, italic, underline, strike, links and lists; everything else becomes the
    /// editor's own font, size and colour.
    @MainActor
    static func normalize(_ s: NSMutableAttributedString, baseFont: NSFont, textColor: NSColor) {
        let full = NSRange(location: 0, length: s.length)
        s.enumerateAttributes(in: full) { attrs, r, _ in
            var traits: NSFontTraitMask = []
            if let f = attrs[.font] as? NSFont {
                let t = NSFontManager.shared.traits(of: f)
                if t.contains(.boldFontMask) { traits.insert(.boldFontMask) }
                if t.contains(.italicFontMask) { traits.insert(.italicFontMask) }
            }
            // <h2>/<h3> come in as larger fonts: they become the editor's heading styles.
            let size = (attrs[.font] as? NSFont)?.pointSize ?? baseFont.pointSize
            let style: RichTextStyle = size >= baseFont.pointSize * 1.35 ? .heading : size >= baseFont.pointSize * 1.12 ? .subheading : .body
            var font = style.font(base: baseFont)
            if style == .body, !traits.isEmpty { font = NSFontManager.shared.convert(baseFont, toHaveTrait: traits) }
            if style != .body, traits.contains(.italicFontMask) { font = NSFontManager.shared.convert(font, toHaveTrait: .italicFontMask) }
            s.addAttribute(.font, value: font, range: r)
            if style != .body { s.addAttribute(.posternHeading, value: style.rawValue, range: r) }
            // Coloured text keeps its colour (anything but the default black); the rest takes the editor's.
            let colour = (attrs[.foregroundColor] as? NSColor).flatMap { $0.usingColorSpace(.sRGB) }
            let isDefault = colour.map { $0.redComponent < 0.13 && $0.greenComponent < 0.13 && $0.blueComponent < 0.13 } ?? true
            if attrs[.link] != nil {
                s.removeAttribute(.foregroundColor, range: r)
            } else if let colour, !isDefault, let hex = hex(colour) {
                s.addAttribute(.foregroundColor, value: colour, range: r)
                s.addAttribute(.posternColor, value: hex, range: r)
            } else {
                s.addAttribute(.foregroundColor, value: textColor, range: r)
            }
            s.removeAttribute(.backgroundColor, range: r)
            if let p = attrs[.paragraphStyle] as? NSParagraphStyle {
                let m = NSMutableParagraphStyle()
                m.textLists = p.textLists
                if !p.textLists.isEmpty {
                    m.headIndent = p.headIndent
                    m.firstLineHeadIndent = p.firstLineHeadIndent
                    m.tabStops = p.tabStops
                }
                m.paragraphSpacing = 0
                s.addAttribute(.paragraphStyle, value: m, range: r)
            }
        }
    }

    /// Turns the QS/QE markers into posternQuote levels and removes them.
    static func applyQuoteMarkers(_ s: NSMutableAttributedString) {
        let start = "\u{2063}QS\u{2063}", end = "\u{2063}QE\u{2063}"
        var depth = 0
        var events: [(Int, Int)] = [] // (location in final string, new depth)
        var i = 0
        let str = s.string as NSString
        var removals: [NSRange] = []
        var removed = 0
        while i < str.length {
            let r1 = str.range(of: start, options: [], range: NSRange(location: i, length: str.length - i))
            let r2 = str.range(of: end, options: [], range: NSRange(location: i, length: str.length - i))
            let next = [r1, r2].filter { $0.location != NSNotFound }.min { $0.location < $1.location }
            guard var r = next else { break }
            depth += (r == r1) ? 1 : -1
            // A marker alone on its line takes the line with it.
            let atLineStart = r.location == 0 || str.character(at: r.location - 1) == 0x0A
            let atLineEnd = NSMaxRange(r) == str.length || str.character(at: NSMaxRange(r)) == 0x0A
            if atLineStart && atLineEnd {
                if NSMaxRange(r) < str.length { r.length += 1 } else if r.location > 0 { r.location -= 1; r.length += 1 }
            }
            events.append((r.location - removed, max(0, depth)))
            removals.append(r)
            removed += r.length
            i = NSMaxRange(r)
        }
        for r in removals.reversed() { s.deleteCharacters(in: r) }
        guard !events.isEmpty else { return }
        // Apply levels paragraph by paragraph: a paragraph takes the depth in effect at its start
        // (or right after a marker inside it).
        let ns = s.string as NSString
        var loc = 0
        while loc < ns.length {
            let para = ns.paragraphRange(for: NSRange(location: loc, length: 0))
            let level = events.last { $0.0 <= para.location + max(0, min(para.length - 1, 1)) }?.1 ?? 0
            if level > 0 { s.addAttribute(.posternQuote, value: level, range: para) }
            loc = NSMaxRange(para)
        }
    }
}
