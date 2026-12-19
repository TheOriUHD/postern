import Foundation

/// The search query as the user sees it, edited by the filter chips: each chip writes an
/// operator token (from:, to:, newer_than:/after:/before:, has:, is:unread, in:, mailbox:) in
/// place of the one already there, and reads whether the query has it. The Hub parses the
/// query (protocol "Search query language"); this only edits text.
public enum SearchQuery {
    /// One word of a query: `from:"Anna Berg"`, `-subject:x`, `"exact phrase"`, `OR`.
    public struct Token: Equatable, Sendable {
        public var raw: String
        public var negated: Bool
        /// Lower-cased operator name ("from"), nil for free text.
        public var op: String?
        /// The value without its quotes.
        public var value: String
    }

    /// The query's words; quoted parts stay together.
    public static func tokens(_ q: String) -> [Token] {
        var raws: [String] = []
        var current = ""
        var quoted = false
        for ch in q {
            if ch == "\"" { quoted.toggle() }
            if ch.isWhitespace && !quoted {
                if !current.isEmpty { raws.append(current) }
                current = ""
            } else {
                current.append(ch)
            }
        }
        if !current.isEmpty { raws.append(current) }
        return raws.map(token)
    }

    static func token(_ raw: String) -> Token {
        let negated = raw.count > 1 && raw.hasPrefix("-")
        let body = negated ? String(raw.dropFirst()) : raw
        if let colon = body.firstIndex(of: ":"), colon != body.startIndex,
           body[..<colon].allSatisfy({ $0.isLetter || $0 == "_" }), !body.hasPrefix("\"") {
            let op = body[..<colon].lowercased()
            return Token(raw: raw, negated: negated, op: op, value: unquote(String(body[body.index(after: colon)...])))
        }
        return Token(raw: raw, negated: negated, op: nil, value: unquote(body))
    }

    static func unquote(_ s: String) -> String {
        var v = s
        if v.hasPrefix("\"") { v.removeFirst() }
        if v.hasSuffix("\"") { v.removeLast() }
        return v
    }

    /// A value as the query needs it: quoted when it has spaces or brackets.
    public static func quoted(_ value: String) -> String {
        let v = value.replacingOccurrences(of: "\"", with: "").trimmingCharacters(in: .whitespaces)
        return v.contains(where: { $0.isWhitespace || "(){}".contains($0) }) ? "\"\(v)\"" : v
    }

    /// The value of the first (not negated) `op:` token.
    public static func value(of op: String, in q: String) -> String? {
        tokens(q).first { !$0.negated && $0.op == op }?.value
    }

    /// Replaces every (not negated) token `match` accepts by `new`, where the first of them
    /// stood (else at the end). The rest of the query is kept as typed.
    public static func replacing(in q: String, where match: (Token) -> Bool, with new: [String]) -> String {
        var out: [String] = []
        var placed = false
        for t in tokens(q) {
            if !t.negated && match(t) {
                if !placed { out.append(contentsOf: new); placed = true }
            } else {
                out.append(t.raw)
            }
        }
        if !placed { out.append(contentsOf: new) }
        return out.joined(separator: " ")
    }

    /// `op:value` in place of the query's `op:` token; nil or empty removes it.
    public static func setting(_ op: String, to value: String?, in q: String) -> String {
        let v = value?.trimmingCharacters(in: .whitespaces) ?? ""
        return replacing(in: q, where: { $0.op == op }, with: v.isEmpty ? [] : ["\(op):\(quoted(v))"])
    }

    // MARK: Chips

    /// has: values that are about attachments (has:invite and has:link are not).
    public static let attachmentKinds = ["attachment", "pdf", "document", "spreadsheet", "presentation", "image"]

    /// The attachment filter in the query ("attachment", "pdf", …), nil when none.
    public static func attachment(in q: String) -> String? {
        tokens(q).first { !$0.negated && $0.op == "has" && attachmentKinds.contains($0.value.lowercased()) }?.value.lowercased()
    }

    public static func settingAttachment(_ kind: String?, in q: String) -> String {
        replacing(in: q, where: { $0.op == "has" && attachmentKinds.contains($0.value.lowercased()) },
                  with: kind.map { ["has:\($0)"] } ?? [])
    }

    public static func isUnread(_ q: String) -> Bool {
        tokens(q).contains { !$0.negated && $0.op == "is" && $0.value.lowercased() == "unread" }
    }

    public static func settingUnread(_ on: Bool, in q: String) -> String {
        replacing(in: q, where: { $0.op == "is" && ["unread", "read"].contains($0.value.lowercased()) }, with: on ? ["is:unread"] : [])
    }

    static let dateOps: Set<String> = ["after", "before", "newer", "older", "newer_than", "older_than"]

    public static func dateFilter(in q: String) -> SearchDateFilter {
        let ts = tokens(q).filter { !$0.negated && dateOps.contains($0.op ?? "") }
        guard !ts.isEmpty else { return .any }
        if ts.count == 1, ts[0].op == "newer_than" {
            switch ts[0].value.lowercased() {
            case "7d", "1w": return .pastWeek
            case "1m", "30d": return .pastMonth
            case "1y", "12m", "365d": return .pastYear
            default: break
            }
        }
        let after = ts.first { $0.op == "after" || $0.op == "newer" }?.value
        let before = ts.first { $0.op == "before" || $0.op == "older" }?.value
        if after != nil || before != nil, ts.allSatisfy({ ["after", "before", "newer", "older"].contains($0.op ?? "") }) {
            return .range(after: after, before: before)
        }
        return .other(ts.map(\.raw).joined(separator: " "))
    }

    /// Relative choices stay relative (newer_than:), so a saved search keeps meaning "the past week".
    public static func settingDate(_ filter: SearchDateFilter, in q: String) -> String {
        let new: [String]
        switch filter {
        case .any, .other: new = []
        case .pastWeek: new = ["newer_than:7d"]
        case .pastMonth: new = ["newer_than:1m"]
        case .pastYear: new = ["newer_than:1y"]
        case .range(let after, let before):
            new = [after.map { "after:\($0)" }, before.map { "before:\($0)" }].compactMap { $0 }
        }
        if case .other = filter { return q }
        return replacing(in: q, where: { dateOps.contains($0.op ?? "") }, with: new)
    }

    /// "2026-12-19" in the user's calendar: the date format before:/after: take.
    public static func day(_ date: Date, calendar: Calendar = .current) -> String {
        let c = calendar.dateComponents([.year, .month, .day], from: date)
        return String(format: "%04d-%02d-%02d", c.year ?? 1970, c.month ?? 1, c.day ?? 1)
    }

    /// A custom range from the first day to the last, both included (before: is exclusive).
    public static func range(from: Date?, to: Date?, calendar: Calendar = .current) -> SearchDateFilter {
        let end = to.flatMap { calendar.date(byAdding: .day, value: 1, to: calendar.startOfDay(for: $0)) }
        return .range(after: from.map { day($0, calendar: calendar) }, before: end.map { day($0, calendar: calendar) })
    }

    // MARK: Highlighting

    /// The words of a query worth marking in a result row: free words, quoted phrases and the
    /// values of body: and subject:. Never other operators, OR/AND, or negated (-word) terms.
    /// Lower-cased, longest first, without duplicates.
    public static func highlightTerms(_ q: String) -> [String] {
        var out: [String] = []
        for t in tokens(q) where !t.negated {
            if let op = t.op, op != "body" && op != "subject" { continue }
            let v = t.value.trimmingCharacters(in: CharacterSet(charactersIn: "(){}\"")).trimmingCharacters(in: .whitespaces)
            if t.op == nil, ["or", "and"].contains(v.lowercased()) { continue }
            if v.count < 2 { continue }
            let lower = v.lowercased()
            if !out.contains(lower) { out.append(lower) }
        }
        return out.sorted { $0.count > $1.count }
    }

    /// Whether the query has words to rank by (top results need them; operators alone have none).
    public static func hasFreeText(_ q: String) -> Bool {
        tokens(q).contains { t in
            guard !t.negated, t.op == nil else { return false }
            let v = t.value.trimmingCharacters(in: CharacterSet(charactersIn: "(){}\""))
            return !v.isEmpty && !["or", "and"].contains(v.lowercased())
        }
    }

    // MARK: Scope

    /// Search inside a list: the operator for the list goes in front of what was typed, like the
    /// web app (searchModel.ts). Inbox, Spaces, mailboxes and All Mail search everything there.
    /// `folderPath`, `tagName`, `savedQuery`: for folder:, tag: and saved: views.
    public static func scoped(_ q: String, view: String, folderPath: String? = nil, tagName: String? = nil, savedQuery: String? = nil) -> String {
        let prefix: String?
        switch view {
        case "sent", "archive", "trash", "spam", "drafts": prefix = "in:\(view)"
        case "starred": prefix = "is:starred"
        case "snoozed": prefix = "is:snoozed"
        case let v where v.hasPrefix("folder:"): prefix = folderPath.map { "in:\(quoted($0))" }
        case let v where v.hasPrefix("tag:"): prefix = tagName.map { "tag:\(quoted($0))" }
        case let v where v.hasPrefix("saved:"): prefix = savedQuery.flatMap { $0.isEmpty ? nil : "(\($0))" }
        default: prefix = nil
        }
        guard let prefix else { return q }
        return "\(prefix) \(q)"
    }
}

/// The date chip's choices.
public enum SearchDateFilter: Hashable, Sendable {
    case any, pastWeek, pastMonth, pastYear
    /// after: / before: as YYYY-MM-DD.
    case range(after: String?, before: String?)
    /// Something typed that the chip has no choice for (newer_than:3d): shown, kept as typed.
    case other(String)
}

/// Marks the terms of a search in a row's text.
public enum SearchHighlight {
    /// Where the terms occur, earliest first; at the same place the longest term wins.
    public static func ranges(in text: String, terms: [String]) -> [Range<String.Index>] {
        guard !text.isEmpty, !terms.isEmpty else { return [] }
        var out: [Range<String.Index>] = []
        var pos = text.startIndex
        while pos < text.endIndex {
            var best: Range<String.Index>?
            for term in terms where !term.isEmpty {
                guard let r = text.range(of: term, options: [.caseInsensitive, .diacriticInsensitive], range: pos..<text.endIndex) else { continue }
                if best == nil || r.lowerBound < best!.lowerBound || (r.lowerBound == best!.lowerBound && r.upperBound > best!.upperBound) { best = r }
            }
            guard let best else { break }
            out.append(best)
            pos = best.upperBound
        }
        return out
    }

    /// The text with `mark` applied to every match.
    public static func attributed(_ text: String, terms: [String], mark: (inout AttributedString, Range<AttributedString.Index>) -> Void) -> AttributedString {
        var a = AttributedString(text)
        for r in ranges(in: text, terms: terms) {
            if let ar = Range(r, in: a) { mark(&a, ar) }
        }
        return a
    }
}

/// The last searches on this device (newest first, at most eight). Same key and format as the
/// iPhone app has used: one search per line.
public enum RecentSearches {
    public static let key = "recentSearches"
    public static let limit = 8

    public static func list(_ defaults: UserDefaults = .standard) -> [String] {
        parse(defaults.string(forKey: key) ?? "")
    }

    public static func remember(_ query: String, in defaults: UserDefaults = .standard) {
        let q = query.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !q.isEmpty else { return }
        defaults.set(adding(q, to: list(defaults)).joined(separator: "\n"), forKey: key)
    }

    public static func clear(_ defaults: UserDefaults = .standard) {
        defaults.removeObject(forKey: key)
    }

    public static func parse(_ stored: String) -> [String] {
        stored.split(separator: "\n").map(String.init).filter { !$0.isEmpty }
    }

    /// The list with `query` in front, once.
    public static func adding(_ query: String, to list: [String]) -> [String] {
        Array(([query] + list.filter { $0 != query }).prefix(limit))
    }
}
