import Foundation

/// Short names for compact participant lists ("Ada, Grace, me").
///
/// Only a person's name is shortened to its first word. A sender name that is not a person's
/// ("The Daily Byte", "GitHub Notifications", "ACME Support", "Weekly Insights") stays whole:
/// cutting it to its first word gives "The" or "Weekly", which says nothing.
public enum PersonName {
    /// Words that start a name that is not a person's (articles in the common mail languages).
    static let articles: Set<String> = [
        "the", "a", "an", "die", "der", "das", "den", "le", "la", "les", "l", "el", "los", "las",
        "il", "lo", "gli", "de", "het", "een", "o", "os", "as", "your", "my", "our", "team", "dein", "ihr", "mein", "unser",
    ]

    /// Words that mark an organisation, a service or a publication.
    static let organisation: Set<String> = [
        "inc", "inc.", "ltd", "ltd.", "llc", "gmbh", "ag", "co", "co.", "corp", "corp.", "plc", "sa", "bv", "ab", "oy",
        "team", "support", "help", "helpdesk", "service", "services", "customer", "customers", "news", "newsletter", "newsletters",
        "digest", "daily", "weekly", "monthly", "notifications", "notification", "alerts", "alert", "updates", "update",
        "info", "information", "mail", "mailer", "noreply", "no-reply", "bot", "app", "store", "shop", "bank", "group",
        "club", "magazine", "insights", "billing", "accounts", "account", "security", "sales", "marketing", "office",
        "admin", "administrator", "community", "foundation", "university", "school", "hotel", "airlines", "via", "and", "&",
        "online", "official", "hq", "labs", "studio", "media", "press", "times", "post", "journal", "report", "review",
    ]

    /// Lower-case name particles that may appear inside a person's name ("Ludwig van Beethoven").
    static let particles: Set<String> = ["van", "von", "der", "den", "de", "da", "di", "du", "del", "della", "la", "le", "ter", "ten", "bin", "al", "zu", "y", "e"]

    /// Whether `name` reads as a person's name ("Ada Lovelace", "Jean-Luc Picard", "Mary O'Brien").
    public static func looksPersonal(_ name: String) -> Bool {
        let words = name.split(whereSeparator: { $0.isWhitespace }).map(String.init)
        guard words.count >= 2, words.count <= 4 else { return false }
        if articles.contains(normalized(words[0])) { return false }
        for (i, w) in words.enumerated() {
            let lower = normalized(w)
            if organisation.contains(lower) { return false }
            // Letters, apostrophes, hyphens and a trailing dot (initials) only.
            let allowed = w.allSatisfy { $0.isLetter || $0 == "'" || $0 == "’" || $0 == "-" || $0 == "." }
            if !allowed { return false }
            guard let first = w.first else { return false }
            if i > 0, particles.contains(lower) { continue }
            if !first.isUppercase { return false }
            // An acronym ("IBM", "AWS") is a company, not a first name.
            let letters = w.filter(\.isLetter)
            if letters.count >= 2, letters.allSatisfy(\.isUppercase) { return false }
        }
        return true
    }

    /// The short form for a participant list: the first name of a person, else the whole name.
    /// "Lovelace, Ada" gives "Ada".
    public static func short(_ name: String) -> String {
        let trimmed = name.trimmingCharacters(in: CharacterSet.whitespacesAndNewlines.union(CharacterSet(charactersIn: "\"'")))
        guard !trimmed.isEmpty else { return trimmed }
        // "Last, First" (one comma, both sides look like names).
        let parts = trimmed.split(separator: ",", omittingEmptySubsequences: true).map { $0.trimmingCharacters(in: .whitespaces) }
        if parts.count == 2, looksPersonal("\(parts[1]) \(parts[0])"), let first = parts[1].split(separator: " ").first {
            return String(first)
        }
        guard looksPersonal(trimmed), let first = trimmed.split(whereSeparator: { $0.isWhitespace }).first else { return trimmed }
        return String(first)
    }

    private static func normalized(_ w: String) -> String {
        w.lowercased().trimmingCharacters(in: CharacterSet(charactersIn: ",:;"))
    }
}

public extension Address {
    /// The short name for a participant list (`PersonName.short`), "me" for the user's own
    /// addresses, else the part of the address before the @.
    func shortName(me: Set<String>, meLabel: String) -> String {
        if me.contains(email.lowercased()) { return meLabel }
        if let n = name?.trimmingCharacters(in: .whitespaces), !n.isEmpty { return PersonName.short(n) }
        return email.split(separator: "@").first.map(String.init) ?? email
    }
}

/// Short labels that still tell mailboxes apart (the filter pills, the new-mail banner).
///
/// The domain when no other mailbox shares it ("work.example", "gmail.com"); the whole address
/// when one does, so two Gmail accounts read "ada@gmail.com" and "ada.l@gmail.com", not
/// "gmail.com" twice. The same address connected twice also gets its provider.
public enum MailboxNames {
    public static func short(_ mailboxes: [Mailbox]) -> [ID: String] {
        short(mailboxes.map { ($0.id, $0.email, $0.providerLabel) })
    }

    static func short(_ mailboxes: [(id: ID, email: String, provider: String)]) -> [ID: String] {
        let emails = mailboxes.map { $0.email.lowercased() }
        let domain = { (e: String) in e.split(separator: "@", maxSplits: 1).last.map(String.init) ?? e }
        var perDomain: [String: Int] = [:]
        for e in Set(emails) { perDomain[domain(e), default: 0] += 1 }
        var perEmail: [String: Int] = [:]
        for e in emails { perEmail[e, default: 0] += 1 }

        var out: [ID: String] = [:]
        for (m, e) in zip(mailboxes, emails) {
            var name = perDomain[domain(e)] == 1 && e.contains("@") ? domain(m.email) : m.email
            if perEmail[e, default: 0] > 1, !m.provider.isEmpty { name += " · \(m.provider)" }
            out[m.id] = name
        }
        return out
    }
}
