import Foundation

/// Addresses out of what someone typed or pasted into To, Cc or Bcc.
public enum Recipients {
    /// Spaces of every kind, and the invisible characters web pages and chats put around an address.
    private static let padding = CharacterSet.whitespacesAndNewlines
        .union(CharacterSet(charactersIn: "\u{00A0}\u{200B}\u{200C}\u{200D}\u{200E}\u{200F}\u{2060}\u{FEFF}\u{202A}\u{202B}\u{202C},;"))

    public static func isAddress(_ s: String) -> Bool {
        s.wholeMatch(of: /[^\s@<>()\[\],;:\\"]+@[^\s@<>()\[\],;:\\"]+\.[^\s@<>()\[\],;:\\".]+/) != nil
    }

    /// The text a pill goes back to when it is edited.
    public static func text(for a: Address) -> String {
        guard let name = a.name, !name.isEmpty else { return a.email }
        let quoted = name.contains(where: { ",;<>".contains($0) }) ? "\"\(name)\"" : name
        return "\(quoted) <\(a.email)>"
    }

    /// Every address in `raw`: one, or a list split by commas, semicolons, lines or spaces.
    /// Something that is no address comes back as it is, so the field can mark it.
    public static func parse(_ raw: String) -> [Address] {
        var pieces: [String] = []
        // "Doe, Jane <jane@x.test>", as some mail programs copy it: the first comma is part of the name.
        var surname: String?
        for piece in split(raw) {
            if !piece.contains("@") && !piece.contains("<") && piece.wholeMatch(of: /[\p{L}'’. -]+/) != nil {
                if let s = surname { pieces.append(s) }
                surname = piece
                continue
            }
            if let s = surname {
                if piece.contains("<") && !piece.hasPrefix("<") { pieces.append("\"\(s), \(piece.prefix { $0 != "<" }.trimmingCharacters(in: padding))\" <\(piece.drop { $0 != "<" }.dropFirst())") }
                else { pieces.append(s); pieces.append(piece) }
                surname = nil
            } else {
                pieces.append(piece)
            }
        }
        if let s = surname { pieces.append(s) }

        var seen = Set<String>()
        return pieces.flatMap(addresses).filter { seen.insert($0.email.lowercased()).inserted }
    }

    /// At commas, semicolons and line ends, except inside quotes or angle brackets, and where two
    /// addresses stand side by side with only a space between them.
    private static func split(_ raw: String) -> [String] {
        var out: [String] = []
        var current = ""
        var quoted = false, angled = false
        for (i, c) in zip(raw.indices, raw) {
            if c == "\"" { quoted.toggle() }
            if !quoted && c == "<" {
                // A bare address in front of "Name <a@b.c>".
                if !angled, let first = current.prefixMatch(of: /\s*([^\s"<>,;]+@[^\s"<>,;]+)\s+/), first.range.upperBound < current.endIndex {
                    out.append(String(first.1))
                    current.removeSubrange(first.range)
                }
                angled = true
            }
            if !quoted && c == ">" {
                angled = false
                // Another address before the next separator (a quoted name may hold commas).
                if raw[raw.index(after: i)...].prefixMatch(of: /(?:"[^"]*"|[^,;\n\r"])*?@/) != nil {
                    out.append(current + ">")
                    current = ""
                    continue
                }
            }
            if !quoted && !angled && (c == "," || c == ";" || c.isNewline) {
                out.append(current)
                current = ""
            } else {
                current.append(c)
            }
        }
        out.append(current)
        return out.map { $0.trimmingCharacters(in: padding) }.filter { !$0.isEmpty }
    }

    private static func addresses(_ piece: String) -> [Address] {
        // Name <address>, also with the closing bracket missing.
        if let open = piece.lastIndex(of: "<") {
            let email = clean(String(piece[piece.index(after: open)...].prefix { $0 != ">" }))
            let name = String(piece[..<open]).trimmingCharacters(in: padding.union(CharacterSet(charactersIn: "\"'")))
            if !email.isEmpty { return [Address(name: name.isEmpty || name.lowercased() == email.lowercased() ? nil : name, email: email)] }
        }
        let words = piece.components(separatedBy: padding).map(clean).filter { !$0.isEmpty }
        if words.count > 1 && words.allSatisfy(isAddress) { return words.map { Address(name: nil, email: $0) } }
        let whole = clean(piece)
        return whole.isEmpty ? [] : [Address(name: nil, email: whole)]
    }

    private static func clean(_ s: String) -> String {
        var s = s.trimmingCharacters(in: padding.union(CharacterSet(charactersIn: "\"'<>()[]")))
        if s.lowercased().hasPrefix("mailto:") {
            s = String(s.dropFirst(7).prefix { $0 != "?" })
            s = s.removingPercentEncoding ?? s
        }
        // A full stop picked up from the end of a sentence.
        while s.hasSuffix(".") && s.contains("@") { s.removeLast() }
        return s.trimmingCharacters(in: padding)
    }
}
