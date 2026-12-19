import Foundation

/// A small, forgiving HTML reader for compose text (COMPOSE-HTML.md): a tree of elements and
/// text, built the way browsers close unclosed paragraphs, list items and table cells. No
/// scripts, styles or comments survive. Used by `RichTextHTML` on Mac and iOS alike.
final class HTMLNode {
    /// Lowercased tag name; nil for a text node.
    let tag: String?
    var attrs: [String: String]
    var text: String
    var children: [HTMLNode] = []
    weak var parent: HTMLNode?

    init(tag: String?, attrs: [String: String] = [:], text: String = "") {
        self.tag = tag
        self.attrs = attrs
        self.text = text
    }

    func append(_ n: HTMLNode) {
        n.parent = self
        children.append(n)
    }

    /// Text of the node and its descendants (`<br>` as a newline).
    var textContent: String {
        if tag == nil { return text }
        if tag == "br" { return "\n" }
        return children.map(\.textContent).joined()
    }

    /// Parsed `style` declarations, property names lowercased.
    var style: [String: String] {
        guard let s = attrs["style"] else { return [:] }
        var out: [String: String] = [:]
        for decl in s.split(separator: ";") {
            guard let colon = decl.firstIndex(of: ":") else { continue }
            let k = decl[..<colon].trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            let v = decl[decl.index(after: colon)...].trimmingCharacters(in: .whitespacesAndNewlines)
            if !k.isEmpty { out[k] = v }
        }
        return out
    }
}

enum HTMLParser {
    static let void: Set<String> = ["area", "base", "br", "col", "embed", "hr", "img", "input", "link", "meta", "param", "source", "track", "wbr"]
    /// Content dropped whole.
    static let dropped: Set<String> = ["script", "style", "title", "textarea", "template", "noscript", "head", "xml", "svg", "math", "object", "iframe"]
    static let blockish: Set<String> = ["p", "div", "h1", "h2", "h3", "h4", "h5", "h6", "ul", "ol", "li", "blockquote", "pre", "table", "hr",
                                        "dl", "dt", "dd", "section", "article", "header", "footer", "main", "nav", "aside", "address", "center", "figure", "form", "fieldset"]
    /// Elements a `<p>` search does not look past.
    static let scopes: Set<String> = ["td", "th", "li", "blockquote", "div", "table", "ul", "ol", "body", "#root", "dd", "center"]

    static func parse(_ html: String) -> HTMLNode {
        let root = HTMLNode(tag: "#root")
        var stack: [HTMLNode] = [root]
        let b = Array(html.utf8)
        var i = 0
        var textStart = 0

        func flushText(_ end: Int) {
            guard end > textStart else { return }
            let raw = String(decoding: b[textStart..<end], as: UTF8.self)
            stack.last!.append(HTMLNode(tag: nil, text: decodeEntities(raw)))
        }

        func popTo(_ tag: String, stopAt: Set<String>) -> Bool {
            var j = stack.count - 1
            while j > 0 {
                let t = stack[j].tag ?? ""
                if t == tag { stack.removeSubrange(j...); return true }
                if stopAt.contains(t) { return false }
                j -= 1
            }
            return false
        }

        func isAlpha(_ c: UInt8) -> Bool { (c >= 65 && c <= 90) || (c >= 97 && c <= 122) }

        while i < b.count {
            guard b[i] == UInt8(ascii: "<"), i + 1 < b.count else { i += 1; continue }
            let next = b[i + 1]
            if next == UInt8(ascii: "!") || next == UInt8(ascii: "?") {
                flushText(i)
                // Comment, doctype, CDATA, processing instruction.
                if b[i...].starts(with: Array("<!--".utf8)) {
                    var j = i + 4
                    while j + 2 < b.count, !(b[j] == UInt8(ascii: "-") && b[j + 1] == UInt8(ascii: "-") && b[j + 2] == UInt8(ascii: ">")) { j += 1 }
                    i = min(b.count, j + 3)
                } else {
                    var j = i + 2
                    while j < b.count, b[j] != UInt8(ascii: ">") { j += 1 }
                    i = min(b.count, j + 1)
                }
                textStart = i
                continue
            }
            let closing = next == UInt8(ascii: "/")
            let nameStart = closing ? i + 2 : i + 1
            guard nameStart < b.count, isAlpha(b[nameStart]) else { i += 1; continue }
            flushText(i)
            var j = nameStart
            while j < b.count, !(b[j] == 0x20 || b[j] == 0x09 || b[j] == 0x0A || b[j] == 0x0D || b[j] == 0x0C || b[j] == UInt8(ascii: "/") || b[j] == UInt8(ascii: ">")) { j += 1 }
            let name = String(decoding: b[nameStart..<j], as: UTF8.self).lowercased()
            // Attributes.
            var attrs: [String: String] = [:]
            var selfClosing = false
            while j < b.count, b[j] != UInt8(ascii: ">") {
                let c = b[j]
                if c == 0x20 || c == 0x09 || c == 0x0A || c == 0x0D || c == 0x0C { j += 1; continue }
                if c == UInt8(ascii: "/") { selfClosing = true; j += 1; continue }
                selfClosing = false
                let aStart = j
                while j < b.count, !(b[j] == 0x20 || b[j] == 0x09 || b[j] == 0x0A || b[j] == 0x0D || b[j] == UInt8(ascii: "=") || b[j] == UInt8(ascii: ">") || b[j] == UInt8(ascii: "/")) { j += 1 }
                let aName = String(decoding: b[aStart..<j], as: UTF8.self).lowercased()
                while j < b.count, b[j] == 0x20 || b[j] == 0x09 || b[j] == 0x0A || b[j] == 0x0D { j += 1 }
                var value = ""
                if j < b.count, b[j] == UInt8(ascii: "=") {
                    j += 1
                    while j < b.count, b[j] == 0x20 || b[j] == 0x09 || b[j] == 0x0A || b[j] == 0x0D { j += 1 }
                    if j < b.count, b[j] == UInt8(ascii: "\"") || b[j] == UInt8(ascii: "'") {
                        let q = b[j]
                        let vStart = j + 1
                        j = vStart
                        while j < b.count, b[j] != q { j += 1 }
                        value = String(decoding: b[vStart..<min(j, b.count)], as: UTF8.self)
                        j += 1
                    } else {
                        let vStart = j
                        while j < b.count, !(b[j] == 0x20 || b[j] == 0x09 || b[j] == 0x0A || b[j] == 0x0D || b[j] == UInt8(ascii: ">")) { j += 1 }
                        value = String(decoding: b[vStart..<j], as: UTF8.self)
                    }
                }
                if !aName.isEmpty, attrs[aName] == nil { attrs[aName] = decodeEntities(value) }
            }
            i = min(b.count, j + 1)
            textStart = i

            if closing {
                switch name {
                case "p": _ = popTo("p", stopAt: scopes)
                case "li": _ = popTo("li", stopAt: ["ul", "ol", "table"])
                case "td", "th": _ = popTo(name, stopAt: ["table"])
                case "tr": _ = popTo("tr", stopAt: ["table"])
                case "br": stack.last!.append(HTMLNode(tag: "br")) // </br> is a <br> to browsers
                default: _ = popTo(name, stopAt: ["table", "tbody", "thead", "tfoot", "tr", "td", "th"].contains(name) ? [] : ["td", "th"])
                }
                continue
            }

            if dropped.contains(name) {
                // Skip to the matching end tag.
                let end = Array("</\(name)".utf8)
                var k = i
                while k + end.count <= b.count {
                    if b[k] == UInt8(ascii: "<"), b[k + 1] == UInt8(ascii: "/"), zip(b[k..<(k + end.count)], end).allSatisfy({ lower($0) == $1 }) { break }
                    k += 1
                }
                if k + end.count > b.count { i = b.count } else {
                    var m = k
                    while m < b.count, b[m] != UInt8(ascii: ">") { m += 1 }
                    i = min(b.count, m + 1)
                }
                textStart = i
                continue
            }

            // Implied end tags.
            if blockish.contains(name) { _ = popTo("p", stopAt: scopes) }
            switch name {
            case "li": _ = popTo("li", stopAt: ["ul", "ol", "table", "blockquote"])
            case "dt", "dd": _ = popTo("dt", stopAt: ["dl"]); _ = popTo("dd", stopAt: ["dl"])
            case "tr": _ = popTo("tr", stopAt: ["table", "tbody", "thead", "tfoot"])
            case "td", "th": _ = popTo("td", stopAt: ["tr", "table"]); _ = popTo("th", stopAt: ["tr", "table"])
            case "tbody", "thead", "tfoot": for t in ["tbody", "thead", "tfoot"] { _ = popTo(t, stopAt: ["table"]) }
            default: break
            }
            let node = HTMLNode(tag: name, attrs: attrs)
            stack.last!.append(node)
            if !void.contains(name), !selfClosing { stack.append(node) }
        }
        flushText(b.count)
        return root
    }

    private static func lower(_ c: UInt8) -> UInt8 { c >= 65 && c <= 90 ? c + 32 : c }

    static let entities: [String: String] = [
        "amp": "&", "lt": "<", "gt": ">", "quot": "\"", "apos": "'", "nbsp": "\u{00A0}", "copy": "©", "reg": "®", "trade": "™",
        "hellip": "…", "mdash": "—", "ndash": "–", "lsquo": "‘", "rsquo": "’", "ldquo": "“", "rdquo": "”", "sbquo": "‚", "bdquo": "„",
        "bull": "•", "middot": "·", "euro": "€", "pound": "£", "yen": "¥", "cent": "¢", "sect": "§", "para": "¶", "deg": "°",
        "laquo": "«", "raquo": "»", "lsaquo": "‹", "rsaquo": "›", "times": "×", "divide": "÷", "plusmn": "±", "shy": "\u{00AD}",
        "zwj": "\u{200D}", "zwnj": "\u{200C}", "ensp": "\u{2002}", "emsp": "\u{2003}", "thinsp": "\u{2009}", "iexcl": "¡", "iquest": "¿",
        "auml": "ä", "ouml": "ö", "uuml": "ü", "Auml": "Ä", "Ouml": "Ö", "Uuml": "Ü", "szlig": "ß", "eacute": "é", "egrave": "è",
        "Eacute": "É", "aacute": "á", "agrave": "à", "ccedil": "ç", "ntilde": "ñ", "oacute": "ó", "uacute": "ú", "iacute": "í",
        "ecirc": "ê", "acirc": "â", "ocirc": "ô", "larr": "←", "rarr": "→", "uarr": "↑", "darr": "↓", "check": "✓", "hearts": "♥",
    ]

    static func decodeEntities(_ s: String) -> String {
        guard s.contains("&") else { return s }
        var out = ""
        out.reserveCapacity(s.count)
        var idx = s.startIndex
        while idx < s.endIndex {
            let ch = s[idx]
            guard ch == "&" else { out.append(ch); idx = s.index(after: idx); continue }
            // Find ";" within a short distance.
            var j = s.index(after: idx)
            var n = 0
            while j < s.endIndex, s[j] != ";", s[j] != "&", s[j] != " ", n < 32 { j = s.index(after: j); n += 1 }
            if j < s.endIndex, s[j] == ";" {
                let name = String(s[s.index(after: idx)..<j])
                var decoded: String?
                if name.hasPrefix("#x") || name.hasPrefix("#X") {
                    decoded = UInt32(name.dropFirst(2), radix: 16).flatMap(Unicode.Scalar.init).map { String(Character($0)) }
                } else if name.hasPrefix("#") {
                    decoded = UInt32(name.dropFirst()).flatMap(Unicode.Scalar.init).map { String(Character($0)) }
                } else {
                    decoded = entities[name] ?? entities[name.lowercased()]
                }
                if let decoded {
                    out += decoded
                    idx = s.index(after: j)
                    continue
                }
            }
            out.append("&")
            idx = s.index(after: idx)
        }
        return out
    }
}
