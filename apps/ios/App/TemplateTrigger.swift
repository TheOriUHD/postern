import PosternKit

/// `;shortcut` in the message text: the templates to suggest while it is typed, with the same
/// rules as the web (`templateAtCaret` in packages/core) and the Mac (`ComposeText.templateAtCaret`):
/// the `;` must start a word, a shortcut is 1 to 32 letters, digits, `_` or `-`, and case doesn't
/// matter. Tab or Return puts in the template whose shortcut is typed in full.
struct TemplateTrigger: Equatable {
    /// What follows the `;` (may be empty right after typing it).
    var typed: String
    /// The `;` and what follows, in UTF-16 units: what the template replaces.
    var length: Int
    /// Templates whose shortcut starts with what is typed; the exact one first.
    var suggestions: [MailTemplate]
    /// The template whose whole shortcut is typed (Tab and Return put it in).
    var exact: MailTemplate?

    nonisolated(unsafe) private static let pattern = /(?:^|\s);([\p{L}\p{N}_-]{0,32})$/

    /// nil when the text right before the caret isn't a `;shortcut` some template could use.
    static func find(before text: String, templates: [MailTemplate]) -> TemplateTrigger? {
        guard let m = text.firstMatch(of: pattern) else { return nil }
        let typed = String(m.output.1)
        let low = typed.lowercased()
        let matching = templates.filter { $0.shortcut?.lowercased().hasPrefix(low) == true }
        guard !matching.isEmpty else { return nil }
        let exact = ComposeText.templateAtCaret(text, templates: templates, shortcut: \.shortcut)?.template
        let ordered = exact.map { e in [e] + matching.filter { $0.id != e.id } } ?? matching
        return TemplateTrigger(typed: typed, length: typed.utf16.count + 1, suggestions: ordered, exact: exact)
    }
}
