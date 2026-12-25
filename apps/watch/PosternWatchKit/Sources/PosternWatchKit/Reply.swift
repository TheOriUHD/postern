import Foundation

/// A quick reply from the watch: the Hub's prefill (recipients, "Re:" subject, the identity Smart
/// From picks, signature and quoted original) with the spoken or written text put where the
/// cursor would be — the empty first paragraph the Hub writes (hub/internal/mail/compose/prefill.go).
public enum QuickReply {
    /// Ready-made answers when the account has no templates of its own.
    public static let defaultTexts: [String] = [
        String(localized: "Thanks!"),
        String(localized: "Sounds good."),
        String(localized: "On my way."),
        String(localized: "I'll get back to you soon."),
        String(localized: "Can't talk now."),
    ]

    /// Canned replies: the user's templates (as plain text, short ones only) first, then the defaults.
    public static func cannedReplies(templates: [MailTemplate], maxLength: Int = 160) -> [CannedReply] {
        var out: [CannedReply] = []
        for t in templates {
            let text = PlainText.short(html: t.html)
            guard !text.isEmpty, text.count <= maxLength else { continue }
            out.append(CannedReply(id: "tpl:\(t.id)", label: t.name.isEmpty ? text : t.name, text: text))
        }
        for (i, text) in defaultTexts.enumerated() where !out.contains(where: { $0.text == text }) {
            out.append(CannedReply(id: "default:\(i)", label: text, text: text))
        }
        return out
    }

    /// The draft to save: `prefill` with `text` as the reply's first paragraphs.
    public static func draft(text: String, prefill: DraftInput, id: ID? = nil) -> DraftInput {
        var d = prefill
        d.id = id ?? d.id
        d.html = html(text: text, prefillHTML: prefill.html)
        d.replyMode = prefill.replyMode ?? .reply
        return d
    }

    static let emptyFirstParagraph = "<p><br></p>"

    public static func html(text: String, prefillHTML: String) -> String {
        let body = paragraphs(text)
        let rest = prefillHTML.trimmingCharacters(in: .whitespaces)
        if rest.hasPrefix(emptyFirstParagraph) {
            return body + rest.dropFirst(emptyFirstParagraph.count)
        }
        return rest.isEmpty ? body : body + "\n" + rest
    }

    /// Text as HTML paragraphs: blank lines separate paragraphs, single line breaks stay.
    public static func paragraphs(_ text: String) -> String {
        let blocks = text.trimmingCharacters(in: .whitespacesAndNewlines)
            .replacingOccurrences(of: "\r\n", with: "\n")
            .components(separatedBy: "\n\n")
            .map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }
            .filter { !$0.isEmpty }
        if blocks.isEmpty { return emptyFirstParagraph }
        return blocks.map { "<p>" + escape($0).replacingOccurrences(of: "\n", with: "<br>") + "</p>" }.joined(separator: "\n")
    }

    public static func escape(_ s: String) -> String {
        var out = ""
        out.reserveCapacity(s.count)
        for c in s {
            switch c {
            case "&": out += "&amp;"
            case "<": out += "&lt;"
            case ">": out += "&gt;"
            case "\"": out += "&quot;"
            default: out.append(c)
            }
        }
        return out
    }

    /// "To Ada, Grace" for the reply screen.
    public static func recipientsLine(_ d: DraftInput, me: Set<String> = []) -> String {
        let names = (d.to + d.cc).map { $0.shortName(me: me, meLabel: String(localized: "recipient.me", defaultValue: "me")) }
        return names.isEmpty ? "" : names.joined(separator: ", ")
    }
}

public struct CannedReply: Identifiable, Hashable, Sendable {
    public var id: String
    /// What the button says (a template's name, or the text itself).
    public var label: String
    public var text: String
}
