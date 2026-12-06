import Foundation

/// A `mailto:` link (RFC 6068) as a new message: recipients, subject and text.
/// Port of packages/core `parseMailto` and `textToHtml`.
public struct MailtoLink: Sendable, Hashable, Codable {
    public var to: [Address] = []
    public var cc: [Address] = []
    public var bcc: [Address] = []
    public var subject = ""
    public var body = ""

    public init(to: [Address] = [], cc: [Address] = [], bcc: [Address] = [], subject: String = "", body: String = "") {
        self.to = to
        self.cc = cc
        self.bcc = bcc
        self.subject = subject
        self.body = body
    }

    /// nil when `url` is not a mailto: link.
    public static func parse(_ url: String) -> MailtoLink? {
        let trimmed = url.trimmingCharacters(in: .whitespacesAndNewlines)
        guard trimmed.lowercased().hasPrefix("mailto:") else { return nil }
        let rest = String(trimmed.dropFirst(7))
        let q = rest.firstIndex(of: "?")
        let path = q.map { String(rest[..<$0]) } ?? rest
        let query = q.map { String(rest[rest.index(after: $0)...]) } ?? ""
        var out = MailtoLink()
        if !path.isEmpty { out.to += addresses(decode(path)) }
        for pair in query.split(separator: "&") where !pair.isEmpty {
            let eq = pair.firstIndex(of: "=")
            let key = decode(eq.map { String(pair[..<$0]) } ?? String(pair)).lowercased()
            let value = decode(eq.map { String(pair[pair.index(after: $0)...]) } ?? "")
            switch key {
            case "to": out.to += addresses(value)
            case "cc": out.cc += addresses(value)
            case "bcc": out.bcc += addresses(value)
            case "subject": out.subject = value
            case "body": out.body = value.replacingOccurrences(of: "\r\n", with: "\n")
            default: break
            }
        }
        return out
    }

    /// The body as minimal safe HTML paragraphs.
    public var bodyHTML: String { Self.textToHTML(body) }

    public static func textToHTML(_ text: String) -> String {
        guard !text.isEmpty else { return "" }
        func esc(_ s: String) -> String {
            s.replacingOccurrences(of: "&", with: "&amp;").replacingOccurrences(of: "<", with: "&lt;").replacingOccurrences(of: ">", with: "&gt;")
        }
        return text.split(separator: /\n{2,}/, omittingEmptySubsequences: false)
            .map { "<p>\(esc(String($0)).replacingOccurrences(of: "\n", with: "<br>"))</p>" }
            .joined()
    }

    static func decode(_ s: String) -> String {
        let plus = s.replacingOccurrences(of: "+", with: "%20")
        return plus.removingPercentEncoding ?? s
    }

    /// "Ada <ada@x.test>, bob@y.test" → addresses; anything that is not an address is dropped.
    static func addresses(_ raw: String) -> [Address] {
        raw.split(whereSeparator: { $0 == "," || $0 == ";" }).compactMap { part in
            let s = part.trimmingCharacters(in: .whitespaces)
            if let m = s.wholeMatch(of: /^"?([^"<]*?)"?\s*<([^>]+)>$/) {
                let name = String(m.1).trimmingCharacters(in: .whitespaces)
                let email = String(m.2).trimmingCharacters(in: .whitespaces)
                return isEmail(email) ? Address(name: name.isEmpty ? nil : name, email: email) : nil
            }
            return isEmail(s) ? Address(email: s) : nil
        }
    }

    static func isEmail(_ s: String) -> Bool {
        s.wholeMatch(of: /[^\s@<>(),;:"\[\]]+@[^\s@<>(),;:"\[\]]+\.[^\s@<>(),;:"\[\]]+/) != nil
    }
}
