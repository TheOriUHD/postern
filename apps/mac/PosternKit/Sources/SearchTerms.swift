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
