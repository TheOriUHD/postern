import Foundation

/// Checks on the text of a message being written, the same in every app: the word list and the
/// shortcut rule are packages/core `util/compose.ts` (web) and Postern.Core `ComposeRules.cs`
/// (Windows). Change all three together.
public enum ComposeText {
    /// Words and phrases that mean "there is a file with this message". Whole words, any case.
    public static let attachmentWords: [String] = [
        // English
        "attach", "attached", "attaching", "attachment", "attachments", "enclosed", "see the file", "i've included the file",
        // German
        "anbei", "angehängt", "anhang", "anhänge", "beigefügt", "beiliegend",
        // French
        "ci-joint", "ci-jointe", "pièce jointe", "pièces jointes",
        // Spanish
        "adjunto", "adjunta", "adjuntos", "archivo adjunto",
        // Italian
        "allegato", "allegati", "in allegato",
        // Dutch
        "bijgevoegd", "bijlage",
        // Portuguese
        "anexo", "anexado", "em anexo",
    ]

    nonisolated(unsafe) private static let attachmentRegex: NSRegularExpression = {
        let alternatives = attachmentWords.sorted { $0.count > $1.count }
            .map { NSRegularExpression.escapedPattern(for: $0).replacingOccurrences(of: " ", with: "\\s+") }
            .joined(separator: "|")
        // swiftlint:disable:next force_try
        return try! NSRegularExpression(pattern: "(?<![\\p{L}\\p{N}])(?:\(alternatives))(?![\\p{L}\\p{N}])", options: [.caseInsensitive])
    }()

    /// True when plain text mentions an attachment.
    public static func textMentionsAttachment(_ text: String) -> Bool {
        attachmentRegex.firstMatch(in: text, range: NSRange(text.startIndex..., in: text)) != nil
    }

    /// True when the message HTML mentions an attachment outside quoted text (<blockquote>, nested too).
    public static func mentionsAttachment(html: String) -> Bool {
        textMentionsAttachment(plainText(stripQuotes(html)))
    }

    /// The HTML without any <blockquote> and what is inside it.
    public static func stripQuotes(_ html: String) -> String {
        var out = ""
        var depth = 0
        var last = html.startIndex
        for m in html.matches(of: /(?i)<(\/?)blockquote\b[^>]*>/) {
            if depth == 0 { out += html[last..<m.range.lowerBound] }
            depth = m.output.1.isEmpty ? depth + 1 : max(0, depth - 1)
            last = m.range.upperBound
        }
        if depth == 0 { out += html[last...] }
        return out
    }

    /// Rough text of an HTML fragment (tags out, common entities decoded).
    public static func plainText(_ html: String) -> String {
        html.replacingOccurrences(of: #"(?is)<(style|script)[^>]*>.*?</\1>"#, with: "", options: .regularExpression)
            .replacingOccurrences(of: #"(?i)<br\s*/?>|</p>|</li>|</div>|</h[1-6]>|</tr>"#, with: "\n", options: .regularExpression)
            .replacingOccurrences(of: "<[^>]*>", with: "", options: .regularExpression)
            .replacingOccurrences(of: "&nbsp;", with: " ").replacingOccurrences(of: "&lt;", with: "<")
            .replacingOccurrences(of: "&gt;", with: ">").replacingOccurrences(of: "&quot;", with: "\"")
            .replacingOccurrences(of: "&#39;", with: "'").replacingOccurrences(of: "&amp;", with: "&")
    }

    // MARK: Template shortcuts

    /// The Hub's rule for a shortcut (`compose/templates.go`): 1 to 32 letters, digits, _ or -.
    nonisolated(unsafe) private static let shortcutRegex = /(?:^|\s);([\p{L}\p{N}_-]{1,32})$/

    /// The `;shortcut` typed right before the caret, with its length (";" included) in UTF-16
    /// units, when a template uses it. The `;` must start a word: "a;b" never fires.
    public static func templateAtCaret<T>(_ textBefore: String, templates: [T], shortcut: (T) -> String?) -> (template: T, length: Int)? {
        guard let m = textBefore.firstMatch(of: shortcutRegex) else { return nil }
        let typed = String(m.output.1)
        guard let t = templates.first(where: { shortcut($0)?.lowercased() == typed.lowercased() }) else { return nil }
        return (t, typed.utf16.count + 1)
    }
}
