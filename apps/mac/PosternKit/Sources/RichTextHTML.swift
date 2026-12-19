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

/// A picture in the text of a message being written: uploaded inline and referenced as `cid:`,
/// or kept as it came (a web address or `data:` picture in a draft, template, signature or quote).
public final class InlineImageAttachment: NSTextAttachment {
    public var contentId: String?
    public var uploadId: ID?
    /// The picture's own source when it is not an upload of this message: written back unchanged.
    public var src: String?
    /// Width the picture is shown at, in points (also the `width` it is sent with).
    public var width: Int?
    /// Still on its way to the Hub: sending waits for it.
    public var isUploading = false
    /// The size the picture is shown at in the message (the img's width/height), read from the
    /// HTML: a signature picture on the Hub (`/api/v1/uploads/<id>`) or a web picture keeps it.
    public var htmlWidth: Int?
    public var htmlHeight: Int?
    public var filename: String = "image.png"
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
                if let inline = att as? InlineImageAttachment { out += imageTag(inline) }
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

    /// `<img>` for a picture in the text; "" when it has nothing that can be sent.
    static func imageTag(_ a: InlineImageAttachment) -> String {
        let src: String
        if let cid = a.contentId { src = "cid:" + cid } else if let kept = a.src, isSafeImageSource(kept) { src = kept } else { return "" }
        let width = a.width ?? a.htmlWidth ?? (a.bounds.width > 0 ? Int(a.bounds.width.rounded()) : nil)
        var size = width.map { #" width="\#($0)""# } ?? ""
        // The height only with the width it was given with (a resized picture keeps its ratio).
        if a.width == nil, a.htmlWidth != nil, let h = a.htmlHeight { size += #" height="\#(h)""# }
        return #"<img src="\#(escapeAttr(src))" alt="\#(escapeAttr(a.altText))"\#(size)>"#
    }

    /// Picture sources a message may carry: its own uploads, web addresses, the Hub's signed
    /// links, and embedded pictures.
    public static func isSafeImageSource(_ s: String) -> Bool {
        let l = s.lowercased()
        return l.hasPrefix("cid:") || l.hasPrefix("https://") || l.hasPrefix("http://") || l.hasPrefix("/api/") || l.hasPrefix("data:image/")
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
        let (text, refs) = parse(html, baseFont: baseFont, textColor: textColor)
        return (text, refs.map(\.src))
    }

    /// A picture as the HTML has it.
    public struct ImageRef: Equatable, Sendable {
        public var src: String
        public var alt: String?
        public var width: Int?
        public var height: Int?
    }

    /// Reads HTML into editor text with every picture in place: `attachment` supplies the ones the
    /// caller has (uploads of this draft); the rest are kept as they came (see `keptImage`), so
    /// nothing is lost when the text is saved again.
    @MainActor
    public static func editorText(from html: String, baseFont: NSFont = .systemFont(ofSize: NSFont.systemFontSize), textColor: NSColor = .textColor,
                                  attachment: (ImageRef) -> NSTextAttachment? = { _ in nil }) -> NSMutableAttributedString {
        let (text, refs) = parse(html, baseFont: baseFont, textColor: textColor)
        for (i, ref) in refs.enumerated().reversed() {
            let r = (text.string as NSString).range(of: imagePlaceholder(i))
            guard r.location != NSNotFound else { continue }
            if let att = attachment(ref) ?? keptImage(ref) {
                text.replaceCharacters(in: r, with: NSAttributedString(attachment: att))
            } else {
                text.replaceCharacters(in: r, with: "")
            }
        }
        return text
    }

    /// Widest a picture is shown in the editor, in points.
    public static let maxImageWidth: CGFloat = 480

    /// A picture the editor shows and writes back as it came: `cid:` keeps its Content-ID, other
    /// sources their address. Embedded (`data:`) pictures are drawn; web pictures are not fetched
    /// while writing (no request leaves the device), they show as a placeholder of their size.
    /// nil for sources that can't be sent (javascript:, file:, blob:).
    @MainActor
    public static func keptImage(_ ref: ImageRef) -> InlineImageAttachment? {
        guard isSafeImageSource(ref.src) else { return nil }
        let att = InlineImageAttachment()
        if ref.src.lowercased().hasPrefix("cid:") { att.contentId = String(ref.src.dropFirst(4)) } else { att.src = ref.src }
        att.alt = ref.alt
        var image: NSImage?
        if ref.src.lowercased().hasPrefix("data:image/"), let comma = ref.src.firstIndex(of: ","),
           ref.src[..<comma].lowercased().hasSuffix(";base64"), let data = Data(base64Encoded: String(ref.src[ref.src.index(after: comma)...]), options: .ignoreUnknownCharacters) {
            image = NSImage(data: data)
        }
        var size: NSSize
        if let w = ref.width, w > 0 {
            let h = ref.height.map(CGFloat.init) ?? image.map { CGFloat(w) * $0.size.height / max(1, $0.size.width) } ?? CGFloat(w) * 0.6
            size = NSSize(width: CGFloat(w), height: max(1, h))
        } else if let image {
            size = image.size
        } else {
            size = NSSize(width: 160, height: 100)
        }
        if size.width > maxImageWidth { size = NSSize(width: maxImageWidth, height: size.height * maxImageWidth / size.width) }
        att.width = ref.width
        att.image = image ?? placeholderImage(size: size)
        att.bounds = NSRect(origin: .zero, size: size)
        return att
    }

    /// A grey box with a picture symbol, for pictures that aren't loaded.
    static func placeholderImage(size: NSSize) -> NSImage {
        NSImage(size: size, flipped: false) { rect in
            NSColor.quaternaryLabelColor.setFill()
            NSBezierPath(roundedRect: rect.insetBy(dx: 0.5, dy: 0.5), xRadius: 6, yRadius: 6).fill()
            if let symbol = NSImage(systemSymbolName: "photo", accessibilityDescription: nil) {
                let side = min(28, rect.width * 0.4, rect.height * 0.4)
                let r = NSRect(x: rect.midX - side / 2, y: rect.midY - side / 2, width: side, height: side)
                symbol.draw(in: r, from: .zero, operation: .sourceOver, fraction: 0.5)
            }
            return true
        }
    }

    @MainActor
    static func parse(_ html: String, baseFont: NSFont, textColor: NSColor) -> (NSMutableAttributedString, [ImageRef]) {
        var images: [ImageRef] = []
        let marked = html.replacing(/(?i)<img\b[^>]*>/) { m in
            let tag = String(m.output)
            func attr(_ name: String) -> String? {
                guard let r = try? Regex(#"(?i)\s"# + name + #"\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))"#), let m = tag.firstMatch(of: r) else { return nil }
                for i in 1...3 { if let v = m.output[i].substring { return String(v) } }
                return nil
            }
            func number(_ name: String) -> Int? { attr(name).flatMap { Int($0.trimmingCharacters(in: CharacterSet(charactersIn: "px "))) } }
            let src = (attr("src") ?? "").replacingOccurrences(of: "&amp;", with: "&")
            images.append(ImageRef(src: src, alt: attr("alt"), width: number("width"), height: number("height")))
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

    /// Brings text pasted from another app to what the editor can send (see `normalize`): fonts
    /// become the editor's, backgrounds go, bold, italic, colours, links and lists stay.
    @MainActor
    public static func normalizePasted(_ s: NSMutableAttributedString, in range: NSRange, baseFont: NSFont, textColor: NSColor = .textColor) {
        guard range.length > 0, NSMaxRange(range) <= s.length else { return }
        let part = NSMutableAttributedString(attributedString: s.attributedSubstring(from: range))
        normalize(part, baseFont: baseFont, textColor: textColor)
        s.replaceCharacters(in: range, with: part)
    }

    // MARK: Pictures sent inline

    /// The picture made smaller for sending inline when it is much larger than it is shown:
    /// at most `maxPixelWidth` wide, JPEG stays JPEG, everything else becomes PNG. Animated
    /// GIFs and pictures already small enough come back nil (send the original).
    public static func scaledForMail(_ data: Data, maxPixelWidth: Int) -> (data: Data, contentType: String)? {
        guard let rep = NSBitmapImageRep(data: data), rep.pixelsWide > maxPixelWidth, maxPixelWidth > 0 else { return nil }
        if let frames = rep.value(forProperty: .frameCount) as? Int, frames > 1 { return nil }
        let w = maxPixelWidth
        let h = max(1, Int((Double(rep.pixelsHigh) * Double(w) / Double(rep.pixelsWide)).rounded()))
        guard let out = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: w, pixelsHigh: h, bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true,
                                         isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0) else { return nil }
        NSGraphicsContext.saveGraphicsState()
        NSGraphicsContext.current = NSGraphicsContext(bitmapImageRep: out)
        NSGraphicsContext.current?.imageInterpolation = .high
        rep.draw(in: NSRect(x: 0, y: 0, width: w, height: h), from: .zero, operation: .copy, fraction: 1, respectFlipped: false, hints: nil)
        NSGraphicsContext.restoreGraphicsState()
        let isJPEG = data.starts(with: [0xFF, 0xD8, 0xFF])
        if isJPEG, let jpg = out.representation(using: .jpeg, properties: [.compressionFactor: 0.85]) { return (jpg, "image/jpeg") }
        guard let png = out.representation(using: .png, properties: [:]) else { return nil }
        return (png, "image/png")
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
            // Text in the editor's own colour (copied from it, in dark mode too) is default text as well.
            let own = textColor.usingColorSpace(.sRGB)
            let isDefault = colour.map { c in
                (c.redComponent < 0.13 && c.greenComponent < 0.13 && c.blueComponent < 0.13)
                    || own.map { abs($0.redComponent - c.redComponent) < 0.04 && abs($0.greenComponent - c.greenComponent) < 0.04 && abs($0.blueComponent - c.blueComponent) < 0.04 } == true
            } ?? true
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
