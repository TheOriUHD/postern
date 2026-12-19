import Foundation

/// The words of a search worth marking in a result row (web searchModel.ts `searchTerms`): free
/// words, quoted phrases and the values of from: / to: / cc: / subject:. Negated terms, OR / AND,
/// and filters such as has:attachment or before:2026-01-01 are left out. Lower-cased, longest
/// first, without duplicates.
public enum SearchTerms {
    private static let valueOperators: Set<String> = ["from", "to", "cc", "subject"]

    public static func of(_ query: String?) -> [String] {
        guard let query, !query.isEmpty else { return [] }
        var out = Set<String>()
        let re = /(-?)(?:([A-Za-z_]+):)?(?:"([^"]*)"|(\S+))/
        for m in query.matches(of: re) {
            let negated = m.1 == "-"
            let op = m.2.map { String($0).lowercased() }
            var value = String(m.3 ?? m.4 ?? "").trimmingCharacters(in: .whitespaces)
            if negated || value.isEmpty { continue }
            if let op, !valueOperators.contains(op) { continue }
            if op == nil, ["or", "and"].contains(value.lowercased()) { continue }
            value = value.trimmingCharacters(in: CharacterSet(charactersIn: "()"))
            if value.hasPrefix("@") { value.removeFirst() }
            if value.count < 2 { continue }
            out.insert(value.lowercased())
        }
        return out.sorted { $0.count != $1.count ? $0.count > $1.count : $0 < $1 }
    }
}

/// Searching from a list searches that list, like Gmail (web searchModel.ts `searchScope` /
/// `scopedQuery`): the list's operator goes in front of the words. The Inbox and All Mail search
/// everything.
public enum SearchScope {
    /// The operator for a list view ("" when it has none).
    public static func scope(view: String, folderPath: (ID) -> String?, tagName: (ID) -> String?) -> String {
        switch view {
        case "sent", "archive", "trash", "spam", "drafts": return "in:\(view)"
        case "starred": return "is:starred"
        case "snoozed": return "is:snoozed"
        default: break
        }
        if view.hasPrefix("folder:"), let path = folderPath(String(view.dropFirst(7))) { return "in:\"\(path)\"" }
        if view.hasPrefix("tag:"), let name = tagName(String(view.dropFirst(4))) { return "tag:\"\(name)\"" }
        return ""
    }

    /// `typed` limited by `scope`, unless it already names a place itself.
    public static func scoped(_ typed: String, scope: String) -> String {
        let q = typed.trimmingCharacters(in: .whitespaces)
        guard !q.isEmpty, !scope.isEmpty, q.firstMatch(of: /(^|\s)-?(in|is|tag|mailbox|space):\S/.ignoresCase()) == nil else { return q }
        return "\(scope) \(q)"
    }
}
