import Foundation

/// Fills template placeholders ({first name}, {Datum}, …) when a template is inserted
/// (protocol TEMPLATE_PLACEHOLDERS; the same rules as the web and Windows apps, checked against
/// packages/protocol/testdata/template-placeholders.json).
public enum TemplateFill {
    public struct Context: Sendable {
        /// The first To recipient (prefer the address-book name for `name`).
        public var recipient: Address?
        /// The sending identity's name and address.
        public var identityName: String
        public var identityEmail: String
        public var now: Date
        /// "en" or "de" (anything else uses English formats).
        public var language: String
        public var timeZone: TimeZone

        public init(recipient: Address?, identityName: String = "", identityEmail: String = "", now: Date = Date(), language: String = "en", timeZone: TimeZone = .current) {
            self.recipient = recipient
            self.identityName = identityName
            self.identityEmail = identityEmail
            self.now = now
            self.language = language
            self.timeZone = timeZone
        }
    }

    enum Key: String { case firstName, lastName, name, email, myName, myFirstName, myEmail, date, weekday, time, cursor }

    static let keys: [String: Key] = [
        "firstname": .firstName, "vorname": .firstName,
        "lastname": .lastName, "nachname": .lastName,
        "name": .name, "fullname": .name, "vollständigername": .name,
        "email": .email, "emailadresse": .email,
        "myname": .myName, "meinname": .myName,
        "myfirstname": .myFirstName, "meinvorname": .myFirstName,
        "myemail": .myEmail, "meineemail": .myEmail,
        "date": .date, "datum": .date,
        "weekday": .weekday, "day": .weekday, "wochentag": .weekday, "tag": .weekday,
        "time": .time, "uhrzeit": .time, "zeit": .time,
        "cursor": .cursor,
    ]

    static let pattern = try! NSRegularExpression(pattern: "\\{\\{([^{}\\n]{1,40})\\}\\}|\\{([^{}\\n]{1,40})\\}")

    /// The text with every known placeholder filled in. Unknown placeholders, and known ones
    /// without a value, stay as written. `{cursor}` becomes `cursorMarker` (default: removed).
    /// `html`: the text is HTML, so values are escaped.
    public static func fill(_ text: String, _ ctx: Context, html: Bool, cursorMarker: String = "") -> String {
        let values = self.values(ctx)
        let ns = text as NSString
        var out = ""
        var last = 0
        for m in pattern.matches(in: text, range: NSRange(location: 0, length: ns.length)) {
            out += ns.substring(with: NSRange(location: last, length: m.range.location - last))
            last = m.range.location + m.range.length
            let inner = m.range(at: 1).location != NSNotFound ? ns.substring(with: m.range(at: 1)) : ns.substring(with: m.range(at: 2))
            let whole = ns.substring(with: m.range)
            guard let key = keys[normalize(inner)] else { out += whole; continue }
            if key == .cursor { out += cursorMarker; continue }
            guard let v = values[key], !v.isEmpty else { out += whole; continue }
            out += html ? escape(v) : v
        }
        out += ns.substring(from: last)
        return out
    }

    /// Whether the text has any placeholder Postern fills (to skip work for plain templates).
    public static func hasPlaceholders(_ text: String) -> Bool {
        let ns = text as NSString
        return pattern.matches(in: text, range: NSRange(location: 0, length: ns.length)).contains { m in
            let inner = m.range(at: 1).location != NSNotFound ? ns.substring(with: m.range(at: 1)) : ns.substring(with: m.range(at: 2))
            return keys[normalize(inner)] != nil
        }
    }

    static func normalize(_ s: String) -> String {
        String(s.lowercased().unicodeScalars.filter { !CharacterSet.whitespacesAndNewlines.contains($0) && $0 != "_" && $0 != "-" })
    }

    static func escape(_ s: String) -> String {
        s.replacingOccurrences(of: "&", with: "&amp;").replacingOccurrences(of: "<", with: "&lt;")
            .replacingOccurrences(of: ">", with: "&gt;").replacingOccurrences(of: "\"", with: "&quot;")
    }

    /// First, last and full name of a display name (and, with an address, its local part).
    public static func nameParts(_ displayName: String?, email: String?) -> (first: String?, last: String?, full: String?) {
        var n = (displayName ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        while n.count >= 2, let f = n.first, let l = n.last, (f == "\"" && l == "\"") || (f == "'" && l == "'") {
            n = String(n.dropFirst().dropLast()).trimmingCharacters(in: .whitespacesAndNewlines)
        }
        if n.isEmpty || (email != nil && n.caseInsensitiveCompare(email!) == .orderedSame) {
            guard let email, let at = email.firstIndex(of: "@") else { return (nil, nil, nil) }
            let local = String(email[..<at])
            guard local.range(of: "^[A-Za-z]+[._][A-Za-z]+$", options: .regularExpression) != nil else { return (nil, nil, nil) }
            let parts = local.split(whereSeparator: { $0 == "." || $0 == "_" }).map { cap(String($0)) }
            return (parts[0], parts[1], parts[0] + " " + parts[1])
        }
        if let comma = n.firstIndex(of: ",") {
            let last = n[..<comma].trimmingCharacters(in: .whitespaces)
            let first = n[n.index(after: comma)...].trimmingCharacters(in: .whitespaces)
            let full = [first, last].filter { !$0.isEmpty }.joined(separator: " ")
            return (first.isEmpty ? nil : first, last.isEmpty ? nil : last, full)
        }
        let words = n.split(whereSeparator: { $0.isWhitespace }).map(String.init)
        return (words.first, words.count >= 2 ? words.last : nil, n)
    }

    static func cap(_ s: String) -> String { s.prefix(1).uppercased() + s.dropFirst().lowercased() }

    static func values(_ ctx: Context) -> [Key: String] {
        var v: [Key: String] = [:]
        if let r = ctx.recipient {
            let p = nameParts(r.name, email: r.email)
            v[.firstName] = p.first
            v[.lastName] = p.last
            v[.name] = p.full
            v[.email] = r.email
        }
        let me = nameParts(ctx.identityName, email: nil)
        v[.myName] = me.full
        v[.myFirstName] = me.first
        v[.myEmail] = ctx.identityEmail
        let de = ctx.language.lowercased().hasPrefix("de")
        let f = DateFormatter()
        f.locale = Locale(identifier: de ? "de_DE" : "en_US")
        f.timeZone = ctx.timeZone
        f.dateFormat = de ? "d. MMMM yyyy" : "MMMM d, yyyy"
        v[.date] = f.string(from: ctx.now)
        f.dateFormat = "EEEE"
        v[.weekday] = f.string(from: ctx.now)
        f.dateFormat = de ? "HH:mm" : "h:mm a"
        f.amSymbol = "AM"
        f.pmSymbol = "PM"
        v[.time] = f.string(from: ctx.now)
        return v
    }
}
