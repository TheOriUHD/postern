import Foundation

/// Draft HTML layout: [the user's text][signature block][quoted original], the same format the
/// web app writes (apps/web/src/features/compose/draftHtml.ts), so a draft started on one device
/// opens on the other.
///
/// Markers are the Hub's (`hub/internal/mail/compose/prefill.go`):
///   signature  <div class="mc-signature" data-mc-signature="…">…</div>
///   reply      <div class="mc-quote">…</div>
///   forward    <div class="mc-forward">…</div>
/// Plain byte scanning, no DOM: everything from the quote's first tag on is taken as is.
public enum DraftHTML {
    public struct Parts: Equatable, Sendable {
        public var body: String
        /// Inner HTML of the signature block; nil when there is none.
        public var signature: String?
        /// The user took the signature off: an empty marker is written so the Hub adds none.
        public var signatureRemoved: Bool
        /// Quoted original or forwarded message, wrapper included. "" when none.
        public var quote: String
        /// The signature goes under the quote (bottom-posting), not above it.
        public var signatureBelow: Bool

        public init(body: String, signature: String? = nil, signatureRemoved: Bool = false, quote: String = "", signatureBelow: Bool = false) {
            self.body = body
            self.signature = signature
            self.signatureRemoved = signatureRemoved
            self.quote = quote
            self.signatureBelow = signatureBelow
        }

        public var bodyIsEmpty: Bool {
            let text = body.replacingOccurrences(of: "<[^>]*>", with: "", options: .regularExpression)
                .replacingOccurrences(of: "&nbsp;", with: " ")
            return text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && !body.contains("<img")
        }
    }

    public static let emptyBody = "<p></p>"
    public static let signatureOpen = #"<div class="mc-signature" data-mc-signature="1" data-signature="1">"#
    /// A span, not a div: the Hub writes "-- " into the plain-text part for a signature div, even an empty one.
    public static let signatureRemovedMarker = #"<span data-mc-signature="none"></span>"#
    static let quoteOpen = #"<div data-quote="1">"#

    static let voidTags: Set<String> = ["area", "base", "br", "col", "embed", "hr", "img", "input", "link", "meta", "param", "source", "track", "wbr"]
    static let rawText: Set<String> = ["script", "style", "textarea", "title"]

    struct Node {
        var start: Int
        var end: Int
        var tag: String?
        var open: String
    }

    enum Visit { case go, stop, skip }

    static func isTagStart(_ b: UInt8?) -> Bool {
        guard let b else { return false }
        return (b >= 65 && b <= 90) || (b >= 97 && b <= 122) || b == 33 || b == 47 || b == 63 // A-Z a-z ! / ?
    }

    static func isLetter(_ b: UInt8?) -> Bool {
        guard let b else { return false }
        return (b >= 65 && b <= 90) || (b >= 97 && b <= 122)
    }

    /// Index just past the ">" that ends the tag starting at `from`, honouring quoted attribute values.
    static func tagEnd(_ h: [UInt8], _ from: Int) -> Int {
        var quote: UInt8 = 0
        var i = from + 1
        while i < h.count {
            let ch = h[i]
            if quote != 0 {
                if ch == quote { quote = 0 }
            } else if ch == 34 || ch == 39 {
                quote = ch
            } else if ch == 62 {
                return i + 1
            }
            i += 1
        }
        return h.count
    }

    static func str(_ h: [UInt8], _ a: Int, _ b: Int) -> String {
        String(decoding: h[max(0, a)..<min(h.count, b)], as: UTF8.self)
    }

    static func indexOf(_ h: [UInt8], _ needle: String, from: Int, caseInsensitive: Bool = false) -> Int? {
        let n = Array(needle.utf8)
        guard !n.isEmpty, from <= h.count - n.count else { return nil }
        var i = max(0, from)
        while i <= h.count - n.count {
            var ok = true
            for j in 0..<n.count {
                var a = h[i + j], b = n[j]
                if caseInsensitive {
                    if a >= 65 && a <= 90 { a += 32 }
                    if b >= 65 && b <= 90 { b += 32 }
                }
                if a != b { ok = false; break }
            }
            if ok { return i }
            i += 1
        }
        return nil
    }

    static func tagName(_ open: String) -> String {
        guard let m = open.firstMatch(of: /^<([a-zA-Z][^\s\/>]*)/) else { return "" }
        return String(m.1).lowercased()
    }

    /// Walks the top-level nodes of an HTML fragment. For an element, `visit` is first called
    /// with end == -1 (only the opening tag known): `.stop` ends the walk, `.skip` moves past the
    /// element without a second call, `.go` continues to a second call with the full extent.
    static func eachTopNode(_ h: [UInt8], _ visit: (Node) -> Visit) {
        var i = 0
        let n = h.count
        while i < n {
            if h[i] != 60 || !isTagStart(i + 1 < n ? h[i + 1] : nil) {
                var j = i + 1
                while j < n, !(h[j] == 60 && isTagStart(j + 1 < n ? h[j + 1] : nil)) { j += 1 }
                if visit(Node(start: i, end: j, tag: nil, open: "")) == .stop { return }
                i = j
                continue
            }
            if indexOf(h, "<!--", from: i) == i {
                let close = indexOf(h, "-->", from: i + 4)
                let end = close.map { $0 + 3 } ?? n
                if visit(Node(start: i, end: end, tag: nil, open: "")) == .stop { return }
                i = end
                continue
            }
            if h[i + 1] == 47 || h[i + 1] == 33 || h[i + 1] == 63 {
                i = tagEnd(h, i)
                continue
            }
            let start = i
            let openEnd = tagEnd(h, i)
            let open = str(h, i, openEnd)
            let tag = tagName(open)
            let peek = visit(Node(start: start, end: -1, tag: tag, open: open))
            if peek == .stop { return }
            var end = openEnd
            if !voidTags.contains(tag) && !open.hasSuffix("/>") {
                var depth = 1
                var k = openEnd
                var raw = rawText.contains(tag) ? tag : ""
                while k < n && depth > 0 {
                    if !raw.isEmpty {
                        guard let close = indexOf(h, "</\(raw)", from: k, caseInsensitive: true) else { k = n; break }
                        k = tagEnd(h, close)
                        depth -= 1
                        raw = ""
                        continue
                    }
                    guard let lt = h[k...].firstIndex(of: 60) else { k = n; break }
                    if indexOf(h, "<!--", from: lt) == lt {
                        k = indexOf(h, "-->", from: lt + 4).map { $0 + 3 } ?? n
                        continue
                    }
                    let next: UInt8? = lt + 1 < n ? h[lt + 1] : nil
                    if next == 47 {
                        depth -= 1
                        k = tagEnd(h, lt)
                        continue
                    }
                    if !isLetter(next) {
                        k = lt + 1
                        continue
                    }
                    let e = tagEnd(h, lt)
                    let inner = str(h, lt, e)
                    let name = tagName(inner)
                    k = e
                    if voidTags.contains(name) || inner.hasSuffix("/>") { continue }
                    depth += 1
                    if rawText.contains(name) { raw = name }
                }
                end = k
            }
            i = end
            if peek == .skip { continue }
            if visit(Node(start: start, end: end, tag: tag, open: open)) == .stop { return }
        }
    }

    static func isSignatureTag(_ open: String) -> Bool {
        open.contains(/(?i)\sdata-(?:mc-)?signature(?=[\s=>\/])/)
    }

    static func isQuoteTag(_ open: String) -> Bool {
        open.contains(/(?i)\sdata-(?:quote|mc-tail)(?=[\s=>\/])/)
            || open.contains(/(?i)\sclass\s*=\s*["'][^"']*\b(?:mc-quote|mc-forward|gmail_quote)\b/)
    }

    static func stripTags(_ s: String) -> String {
        s.replacingOccurrences(of: "<[^>]*>", with: " ", options: .regularExpression)
    }

    /// The inside of an element given as its full outer HTML.
    static func innerOf(_ outer: String) -> String {
        let h = Array(outer.utf8)
        let openEnd = tagEnd(h, 0)
        guard let close = lastIndexOf(h, "</"), close >= openEnd else { return "" }
        return str(h, openEnd, close)
    }

    static func lastIndexOf(_ h: [UInt8], _ needle: String) -> Int? {
        let n = Array(needle.utf8)
        guard h.count >= n.count else { return nil }
        var i = h.count - n.count
        while i >= 0 {
            if Array(h[i..<(i + n.count)]) == n { return i }
            i -= 1
        }
        return nil
    }

    static func cleanBody(_ html: String) -> String {
        let body = html.trimmingCharacters(in: .whitespacesAndNewlines)
        if body.isEmpty || body == emptyBody || body.wholeMatch(of: /(?i)<p>\s*<br\s*\/?>\s*<\/p>/) != nil { return emptyBody }
        return body
    }

    /// Splits a draft into text, signature and quote. `reply`: a bare "… wrote:" line followed by
    /// a blockquote counts as the quoted original only in a reply or forward.
    public static func split(_ html: String, reply: Bool = false) -> Parts {
        if html.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { return Parts(body: emptyBody) }
        if !html.contains(/(?i)data-(?:mc-)?signature|data-quote|data-mc-tail|mc-quote|mc-forward|gmail_quote|<blockquote/) {
            return Parts(body: cleanBody(html))
        }
        let h = Array(html.utf8)
        var bodyEnd = h.count
        var signature: String?
        var signatureRemoved = false
        var sigEnd = -1
        var quoteStart = -1
        var prev: Node?
        var attributed = -1

        eachTopNode(h) { node in
            if node.tag == nil {
                if node.end >= 0, !str(h, node.start, node.end).trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { prev = node }
                return .go
            }
            if node.end < 0 {
                if isQuoteTag(node.open) {
                    quoteStart = node.start
                    return .stop
                }
                return .go
            }
            if sigEnd < 0 && isSignatureTag(node.open) {
                let inner = innerOf(str(h, node.start, node.end)).trimmingCharacters(in: .whitespacesAndNewlines)
                if inner.isEmpty { signatureRemoved = true } else { signature = inner }
                bodyEnd = node.start
                sigEnd = node.end
                return .go
            }
            if reply && sigEnd < 0 && attributed < 0 && node.tag == "blockquote" {
                if let before = prev, before.end >= 0, stripTags(str(h, before.start, before.end)).contains(/(?i)wrote:|\bschrieb\b.*:\s*$|forwarded message|weitergeleitete nachricht/) {
                    attributed = before.start
                }
            }
            prev = node
            return .go
        }

        var quote = ""
        if quoteStart >= 0 {
            quote = str(h, quoteStart, h.count).trimmingCharacters(in: .whitespacesAndNewlines)
            if sigEnd < 0 {
                bodyEnd = quoteStart
            } else {
                let between = str(h, sigEnd, quoteStart).trimmingCharacters(in: .whitespacesAndNewlines)
                if !between.isEmpty { quote = between + quote }
            }
        } else if sigEnd >= 0 {
            let rest = str(h, sigEnd, h.count).trimmingCharacters(in: .whitespacesAndNewlines)
            if !rest.isEmpty { quote = "\(quoteOpen)\(rest)</div>" }
        } else if attributed >= 0 {
            bodyEnd = attributed
            quote = "\(quoteOpen)\(str(h, attributed, h.count).trimmingCharacters(in: .whitespacesAndNewlines))</div>"
        }
        var below = false
        if signature == nil, !signatureRemoved, !quote.isEmpty, let (inner, rest) = trailingSignature(quote) {
            // Bottom-posting: the signature block comes after the quote.
            below = true
            if inner.isEmpty { signatureRemoved = true } else { signature = inner }
            quote = rest
        }
        return Parts(body: cleanBody(str(h, 0, bodyEnd)), signature: signature, signatureRemoved: signatureRemoved, quote: quote, signatureBelow: below)
    }

    /// A signature block that is the last top-level element: its inner HTML and what comes before.
    static func trailingSignature(_ html: String) -> (String, String)? {
        let h = Array(html.utf8)
        var last: Node?
        eachTopNode(h) { node in
            if node.tag == nil {
                if !str(h, node.start, node.end).trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { last = node }
                return .go
            }
            if node.end < 0 { return .go }
            last = node
            return .go
        }
        guard let node = last, node.tag != nil, isSignatureTag(node.open) else { return nil }
        let inner = innerOf(str(h, node.start, node.end)).trimmingCharacters(in: .whitespacesAndNewlines)
        return (inner, str(h, 0, node.start).trimmingCharacters(in: .whitespacesAndNewlines))
    }

    public static func join(_ p: Parts) -> String {
        let sig = p.signatureRemoved ? signatureRemovedMarker : (p.signature.map { "\(signatureOpen)\($0)</div>" } ?? "")
        if p.signatureBelow && !p.quote.isEmpty { return p.body + p.quote + sig }
        return p.body + sig + p.quote
    }

    /// What is inside the quote wrapper, for showing it or moving it into the text.
    public static func quoteInner(_ quote: String) -> String {
        let trimmed = quote.trimmingCharacters(in: .whitespacesAndNewlines)
        guard trimmed.hasPrefix("<") else { return trimmed }
        let h = Array(trimmed.utf8)
        var first: Node?
        var count = 0
        eachTopNode(h) { node in
            if node.tag != nil && node.end < 0 { return .go }
            if node.tag == nil && str(h, node.start, node.end).trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { return .go }
            count += 1
            if first == nil { first = node }
            return count < 2 ? .go : .stop
        }
        if count == 1, let only = first, only.tag == "div", isQuoteTag(only.open) {
            return innerOf(str(h, only.start, only.end)).trimmingCharacters(in: .whitespacesAndNewlines)
        }
        return trimmed
    }

    /// HTML that is safe to put in the editor from a quoted mail: scripts and styles go, and
    /// pictures become their description, so editing a quote never loads anything remote.
    public static func quoteForEditing(_ quote: String) -> String {
        quoteInner(quote)
            .replacingOccurrences(of: #"(?is)<(script|style)[^>]*>.*?</\1>"#, with: "", options: .regularExpression)
            .replacing(/(?i)<img\b[^>]*>/) { m in
                let tag = String(m.output)
                if let alt = tag.firstMatch(of: /(?i)\salt\s*=\s*["']([^"']*)["']/)?.1, !alt.trimmingCharacters(in: .whitespaces).isEmpty {
                    return "[\(alt.trimmingCharacters(in: .whitespaces))]"
                }
                return ""
            }
    }

    /// Replaces image sources (display URL ↔ cid:) using `map`.
    public static func mapImageSources(_ html: String, _ map: [String: String]) -> String {
        guard !map.isEmpty else { return html }
        return html.replacing(/(<img[^>]*?\ssrc=")([^"]+)(")/) { m in
            let src = String(m.output.2)
            if let to = map[src] ?? map[src.replacingOccurrences(of: "&amp;", with: "&")] {
                return "\(m.output.1)\(to)\(m.output.3)"
            }
            return String(m.output.0)
        }
    }
}
