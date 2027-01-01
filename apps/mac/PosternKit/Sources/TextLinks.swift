import Foundation

/// Links in plain text. The same rule as the web app (core util/textLinks.ts) and Windows
/// (TextLinks.cs): web addresses (with or without "https://" when they start with "www.") and
/// e-mail addresses; punctuation that ends the sentence is not part of the address, and a closing
/// bracket only is when the address opened it.
public enum TextLinks {
    public struct Piece: Equatable, Sendable {
        public var text: String
        /// Set when the piece is a link.
        public var href: String?

        public init(_ text: String, _ href: String? = nil) {
            self.text = text
            self.href = href
        }
    }

    private static let candidate = try! NSRegularExpression(
        pattern: #"(?:https?://|www\.)[^\s<>"。、，；：！？（）「」『』【】]+|[\p{L}\p{N}._%+-]+@[\p{L}\p{N}-]+(?:\.[\p{L}\p{N}-]+)*\.\p{L}{2,}"#,
        options: [.caseInsensitive])

    private static func trimEnd(_ s: Substring) -> Substring {
        var s = s
        let pairs: [Character: Character] = [")": "(", "]": "[", "}": "{"]
        while let c = s.last {
            if ".,;:!?'’”»*_~|".contains(c) {
                s = s.dropLast()
            } else if let open = pairs[c], s.filter({ $0 == c }).count > s.filter({ $0 == open }).count {
                s = s.dropLast()
            } else {
                break
            }
        }
        return s
    }

    public static func pieces(in text: String) -> [Piece] {
        var out: [Piece] = []
        var at = text.startIndex
        for m in candidate.matches(in: text, range: NSRange(text.startIndex..., in: text)) {
            guard let range = Range(m.range, in: text), range.lowerBound >= at else { continue }
            var found = text[range]
            let lower = found.lowercased()
            let href: String
            if lower.hasPrefix("http://") || lower.hasPrefix("https://") || lower.hasPrefix("www.") {
                // "awww.example" is not an address.
                if lower.hasPrefix("www."), range.lowerBound > text.startIndex {
                    let before = text[text.index(before: range.lowerBound)]
                    if before.isLetter || before.isNumber || "@./-".contains(before) { continue }
                }
                found = trimEnd(found)
                let prefix = lower.hasPrefix("www.") ? 4 : lower.hasPrefix("https://") ? 8 : 7
                if found.count <= prefix { continue }
                href = lower.hasPrefix("www.") ? "https://\(found)" : String(found)
            } else {
                href = "mailto:\(found)"
            }
            if range.lowerBound > at { out.append(Piece(String(text[at..<range.lowerBound]))) }
            out.append(Piece(String(found), href))
            at = found.endIndex
        }
        if at < text.endIndex { out.append(Piece(String(text[at...]))) }
        return out
    }
}
