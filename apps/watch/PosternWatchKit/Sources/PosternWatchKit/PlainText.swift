import Foundation

/// A message body as the watch shows it: plain text, no web view.
public struct PlainBody: Equatable, Sendable {
    /// Readable paragraphs separated by blank lines; quoted history removed.
    public var text: String
    /// Pictures in the message (inline or remote). The watch only says they are there.
    public var imageCount: Int
    /// The text was cut to keep the watch quick; the rest is on the phone.
    public var truncated: Bool

    public init(text: String, imageCount: Int = 0, truncated: Bool = false) {
        self.text = text
        self.imageCount = imageCount
        self.truncated = truncated
    }
}

/// Turns the Hub's cleaned body (MessageBody) into text for a small screen: tags become line
/// breaks and bullets, entities are decoded, quoted replies ("On … wrote:", blockquotes, Gmail and
/// Postern quote blocks) are dropped, long links shrink to their host. Byte scanning, no DOM: the
/// HTML has already been sanitised by the Hub, this only has to read well.
public enum PlainText {
    /// Characters kept; long newsletters are cut here (the phone has the rest).
    public static let limit = 4000

    public static func body(html: String?, text: String?, limit: Int = PlainText.limit) -> PlainBody {
        var images = 0
        var out: String
        if let html, !html.isEmpty {
            let r = fromHTML(html)
            out = r.text
            images = r.images
            // Some senders put everything in a picture: fall back to the text part when it says more.
            if out.trimmingCharacters(in: .whitespacesAndNewlines).count < 2, let text, !text.isEmpty { out = text }
        } else {
            out = text ?? ""
        }
        out = stripQuotedTail(normalize(out))
        out = shortenLinks(out)
        var truncated = false
        if out.count > limit {
            var cut = String(out.prefix(limit))
            if let space = cut.lastIndex(where: { $0 == " " || $0 == "\n" }) { cut = String(cut[..<space]) }
            out = cut + "…"
            truncated = true
        }
        return PlainBody(text: out, imageCount: images, truncated: truncated)
    }

    // MARK: HTML

    static let blockTags: Set<String> = [
        "p", "div", "br", "li", "ul", "ol", "tr", "table", "h1", "h2", "h3", "h4", "h5", "h6", "hr", "section", "article",
        "header", "footer", "pre", "dd", "dt", "dl", "center", "address", "figure", "figcaption", "main", "aside", "nav",
    ]
    /// Elements whose whole content is skipped.
    static let skipTags: Set<String> = ["head", "style", "script", "title", "template", "noscript", "blockquote", "svg", "object", "iframe"]
    /// Classes of quote wrappers mail programs write around the previous message.
    static let quoteClasses = ["gmail_quote", "mc-quote", "mc-forward-quote", "yahoo_quoted", "moz-cite-prefix", "protonmail_quote", "x_gmail_quote", "divRplyFwdMsg", "OutlookMessageHeader"]

    static func fromHTML(_ html: String) -> (text: String, images: Int) {
        var out = ""
        out.reserveCapacity(min(html.utf8.count, 64_000))
        var images = 0
        // A stack of open elements being skipped: (tag, depth of that tag inside the skip).
        var skipping: (tag: String, depth: Int)? = nil
        var lastWasSpace = true
        var listDepth = 0

        func newline(_ n: Int = 1) {
            // Never more than one blank line in a row.
            let trailing = out.reversed().prefix(while: { $0 == "\n" || $0 == " " }).filter { $0 == "\n" }.count
            if out.isEmpty { return }
            for _ in 0..<max(0, n - trailing) { out.append("\n") }
            lastWasSpace = true
        }

        var i = html.startIndex
        let end = html.endIndex
        while i < end {
            let c = html[i]
            if c == "<" {
                // Comment
                if html[i...].hasPrefix("<!--") {
                    if let close = html.range(of: "-->", range: i..<end) { i = close.upperBound } else { i = end }
                    continue
                }
                guard let close = html[i...].firstIndex(of: ">") else { break }
                let inner = html[html.index(after: i)..<close]
                i = html.index(after: close)
                let closing = inner.hasPrefix("/")
                let nameChars = inner.drop(while: { $0 == "/" }).prefix(while: { $0.isLetter || $0.isNumber })
                let name = nameChars.lowercased()
                if name.isEmpty { continue }
                if var s = skipping {
                    if name == s.tag {
                        if closing { s.depth -= 1 } else if !inner.hasSuffix("/") { s.depth += 1 }
                        skipping = s.depth == 0 ? nil : s
                    }
                    continue
                }
                if !closing {
                    if skipTags.contains(name) && !inner.hasSuffix("/") {
                        skipping = (name, 1)
                        if name == "blockquote" { newline() }
                        continue
                    }
                    if name == "div" || name == "span" || name == "table" || name == "section" {
                        let attrs = inner.lowercased()
                        if quoteClasses.contains(where: { attrs.contains($0.lowercased()) }) || attrs.contains("data-quote") {
                            skipping = (name, 1)
                            continue
                        }
                    }
                }
                switch name {
                case "img":
                    if !closing {
                        // Tracking pixels and spacers are not pictures anyone would miss.
                        let attrs = inner.lowercased()
                        let tiny = attrs.contains("width=\"1\"") || attrs.contains("height=\"1\"") || attrs.contains("width:1px") || attrs.contains("display:none")
                        if !tiny { images += 1 }
                    }
                case "br":
                    out.append("\n")
                    lastWasSpace = true
                case "li":
                    if !closing {
                        newline()
                        out.append(listDepth > 1 ? "  • " : "• ")
                        lastWasSpace = true
                    }
                case "ul", "ol":
                    listDepth += closing ? -1 : 1
                    listDepth = max(0, listDepth)
                    newline(listDepth == 0 && closing ? 2 : 1)
                case "p", "h1", "h2", "h3", "h4", "h5", "h6", "hr", "pre":
                    newline(2)
                case "td", "th":
                    if !closing, !lastWasSpace { out.append(" "); lastWasSpace = true }
                default:
                    if blockTags.contains(name) { newline() }
                }
                continue
            }
            if skipping != nil {
                i = html.index(after: i)
                continue
            }
            if c == "&" {
                let (decoded, next) = entity(html, at: i)
                i = next
                appendText(decoded, to: &out, lastWasSpace: &lastWasSpace)
                continue
            }
            appendText(String(c), to: &out, lastWasSpace: &lastWasSpace)
            i = html.index(after: i)
        }
        return (out, images)
    }

    static func appendText(_ s: String, to out: inout String, lastWasSpace: inout Bool) {
        for ch in stripInvisible(s) {
            if ch.isWhitespace && ch != "\u{00A0}" {
                if !lastWasSpace { out.append(" "); lastWasSpace = true }
            } else {
                out.append(ch == "\u{00A0}" ? " " : ch)
                lastWasSpace = ch == "\u{00A0}"
            }
        }
    }

    /// Invisible padding newsletters use to push the preheader out of the preview. Compared as
    /// scalars: most of them join the character before them into one grapheme.
    static let ignorable: Set<Unicode.Scalar> = ["\u{200B}", "\u{200C}", "\u{200D}", "\u{2060}", "\u{FEFF}", "\u{034F}", "\u{00AD}", "\u{180E}"]

    static func stripInvisible(_ s: String) -> String {
        guard s.unicodeScalars.contains(where: { ignorable.contains($0) }) else { return s }
        var scalars = String.UnicodeScalarView()
        scalars.append(contentsOf: s.unicodeScalars.filter { !ignorable.contains($0) })
        return String(scalars)
    }

    static let named: [String: String] = [
        "nbsp": "\u{00A0}", "amp": "&", "lt": "<", "gt": ">", "quot": "\"", "apos": "'", "#39": "'", "hellip": "…", "mdash": "—",
        "ndash": "–", "rsquo": "’", "lsquo": "‘", "ldquo": "“", "rdquo": "”", "laquo": "«", "raquo": "»", "copy": "©", "reg": "®",
        "trade": "™", "euro": "€", "pound": "£", "yen": "¥", "cent": "¢", "deg": "°", "middot": "·", "bull": "•", "times": "×",
        "zwnj": "\u{200C}", "zwj": "\u{200D}", "shy": "\u{00AD}", "auml": "ä", "ouml": "ö", "uuml": "ü", "Auml": "Ä", "Ouml": "Ö",
        "Uuml": "Ü", "szlig": "ß", "eacute": "é", "egrave": "è", "agrave": "à", "aacute": "á", "ccedil": "ç", "ntilde": "ñ",
        "iacute": "í", "oacute": "ó", "uacute": "ú", "ecirc": "ê", "thinsp": "\u{2009}", "ensp": " ", "emsp": " ",
    ]

    static func entity(_ s: String, at i: String.Index) -> (String, String.Index) {
        let after = s.index(after: i)
        guard let semi = s[after...].prefix(12).firstIndex(of: ";") else { return ("&", after) }
        let name = String(s[after..<semi])
        let next = s.index(after: semi)
        if name.hasPrefix("#") {
            let digits = name.dropFirst()
            let value: UInt32? = digits.first == "x" || digits.first == "X" ? UInt32(digits.dropFirst(), radix: 16) : UInt32(digits)
            if let value, let scalar = Unicode.Scalar(value) { return (String(Character(scalar)), next) }
            return ("", next)
        }
        if let v = named[name] ?? named[name.lowercased()] { return (v, next) }
        return ("&", after)
    }

    // MARK: Text

    /// Trims every line, keeps at most one blank line between paragraphs.
    static func normalize(_ s: String) -> String {
        var lines: [String] = []
        var blank = 0
        for raw in s.replacingOccurrences(of: "\r\n", with: "\n").replacingOccurrences(of: "\r", with: "\n").split(separator: "\n", omittingEmptySubsequences: false) {
            let line = stripInvisible(String(raw)).trimmingCharacters(in: .whitespaces)
            if line.isEmpty {
                blank += 1
                continue
            }
            if !lines.isEmpty, blank > 0 { lines.append("") }
            blank = 0
            lines.append(line)
        }
        return lines.joined(separator: "\n")
    }

    /// Drops the quoted history at the end of a reply: "> " lines and the "On … wrote:" line above
    /// them, Outlook's "-----Original Message-----" and the header block that starts with "From:".
    public static func stripQuotedTail(_ s: String) -> String {
        var lines = s.components(separatedBy: "\n")
        if let cut = lines.firstIndex(where: { isOriginalMarker($0) }), cut > 0 {
            lines = Array(lines[..<cut])
        }
        // Trailing "> …" lines (and blank lines between them).
        var end = lines.count
        while end > 0, lines[end - 1].hasPrefix(">") || lines[end - 1].isEmpty { end -= 1 }
        let quoted = lines[end...].contains { $0.hasPrefix(">") }
        if quoted {
            lines = Array(lines[..<end])
            if let last = lines.last, isAttribution(last) { lines.removeLast() }
        }
        while let last = lines.last, last.isEmpty { lines.removeLast() }
        let result = lines.joined(separator: "\n")
        return result.isEmpty ? s : result
    }

    static func isOriginalMarker(_ line: String) -> Bool {
        let l = line.lowercased()
        return l.hasPrefix("-----original message-----") || l.hasPrefix("-----ursprüngliche nachricht-----")
    }

    /// "On Tue, 3 Dec 2026 at 10:00, Ada <ada@x.test> wrote:", "Am … schrieb …:".
    static func isAttribution(_ line: String) -> Bool {
        let l = line.lowercased()
        guard l.hasSuffix(":") else { return false }
        return (l.hasPrefix("on ") && l.contains("wrote")) || (l.hasPrefix("am ") && l.contains("schrieb")) || (l.hasPrefix("le ") && l.contains("écrit"))
    }

    /// "https://example.com/a/very/long/path?with=tracking" → "example.com/…".
    public static func shortenLinks(_ s: String, longerThan max: Int = 34) -> String {
        guard s.contains("http") else { return s }
        var out = ""
        out.reserveCapacity(s.count)
        for (n, token) in s.split(separator: " ", omittingEmptySubsequences: false).enumerated() {
            if n > 0 { out.append(" ") }
            out.append(shortenToken(token, max: max))
        }
        return out
    }

    static func shortenToken(_ token: Substring, max: Int) -> String {
        // A token may hold line breaks.
        token.split(separator: "\n", omittingEmptySubsequences: false).map { part -> String in
            guard part.count > max, part.hasPrefix("http://") || part.hasPrefix("https://") || part.hasPrefix("(http") || part.hasPrefix("<http") else { return String(part) }
            let trimmed = part.trimmingCharacters(in: CharacterSet(charactersIn: "()<>[]"))
            guard let url = URL(string: trimmed), let host = url.host else { return String(part) }
            let short = host.hasPrefix("www.") ? String(host.dropFirst(4)) : host
            return url.path.count > 1 || url.query != nil ? "\(short)/…" : short
        }.joined(separator: "\n")
    }

    /// The body without a first paragraph that only repeats the subject (newsletters do).
    public static func droppingLeadingSubject(_ b: PlainBody, subject: String) -> PlainBody {
        let subj = oneLine(subject).lowercased()
        guard subj.count >= 4 else { return b }
        let paragraphs = b.text.components(separatedBy: "\n\n")
        guard paragraphs.count > 1, oneLine(paragraphs[0]).lowercased() == subj else { return b }
        var out = b
        out.text = paragraphs.dropFirst().joined(separator: "\n\n")
        return out
    }

    /// One line for a row: whitespace collapsed.
    public static func oneLine(_ s: String) -> String {
        stripInvisible(s).split(whereSeparator: { $0.isWhitespace }).joined(separator: " ")
    }

    /// Plain text of a template or other short HTML (for canned replies).
    public static func short(html: String) -> String {
        normalize(fromHTML(html).text)
    }
}
