import AppKit
import PosternKit
import SwiftUI

extension Color {
    /// "#2f5fe8" / "2f5fe8" / "#abc"; nil for anything else.
    init?(hex: String) {
        var s = hex.trimmingCharacters(in: .whitespaces)
        if s.hasPrefix("#") { s.removeFirst() }
        if s.count == 3 { s = s.map { "\($0)\($0)" }.joined() }
        guard s.count == 6, let v = UInt32(s, radix: 16) else { return nil }
        self.init(.sRGB, red: Double((v >> 16) & 0xff) / 255, green: Double((v >> 8) & 0xff) / 255, blue: Double(v & 0xff) / 255, opacity: 1)
    }

    /// The brand accent, #2f5fe8.
    static let brand = Color(.sRGB, red: 0x2f / 255, green: 0x5f / 255, blue: 0xe8 / 255, opacity: 1)
}

extension Mailbox {
    var swiftColor: Color { Color(hex: color) ?? .brand }
}

extension Tag {
    var swiftColor: Color { Color(hex: color) ?? .secondary }
}

extension Space {
    var swiftColor: Color { Color(hex: color) ?? .brand }
}

enum DeviceName {
    /// "Postern on Pat's MacBook Pro", as the Electron app names itself.
    static var current: String {
        let raw = Host.current().localizedName ?? ProcessInfo.processInfo.hostName
        let host = raw.replacingOccurrences(of: #"\.(local|lan|home|localdomain)$"#, with: "", options: [.regularExpression, .caseInsensitive])
            .trimmingCharacters(in: .whitespaces)
        return host.isEmpty ? String(localized: "Postern on macOS") : String(localized: "Postern on \(host)")
    }
}

enum MailDate {
    /// List dates: time today, "Yesterday", weekday this week, "Dec 3" this year, else numeric.
    static func short(_ date: Date, now: Date = .now) -> String {
        let cal = Calendar.current
        if cal.isDateInToday(date) { return date.formatted(date: .omitted, time: .shortened) }
        if cal.isDateInYesterday(date) { return String(localized: "Yesterday") }
        if let days = cal.dateComponents([.day], from: cal.startOfDay(for: date), to: cal.startOfDay(for: now)).day, days >= 0, days < 7 {
            return date.formatted(.dateTime.weekday(.wide))
        }
        if cal.component(.year, from: date) == cal.component(.year, from: now) {
            return date.formatted(.dateTime.month(.abbreviated).day())
        }
        return date.formatted(date: .numeric, time: .omitted)
    }

    /// Message header dates: "Today at 10:41", "3 December 2026 at 10:41".
    static func long(_ date: Date) -> String {
        let cal = Calendar.current
        let time = date.formatted(date: .omitted, time: .shortened)
        if cal.isDateInToday(date) { return String(localized: "Today at \(time)") }
        if cal.isDateInYesterday(date) { return String(localized: "Yesterday at \(time)") }
        return date.formatted(date: .abbreviated, time: .shortened)
    }
}

enum Avatar {
    /// Initials from a display name or address: "Alex Rivera" → "AR", "billing@acme.com" → "B".
    static func initials(_ a: Address) -> String {
        let source = a.name?.trimmingCharacters(in: .whitespaces).isEmpty == false ? a.name! : a.email
        let words = source.split(whereSeparator: { $0 == " " || $0 == "." || $0 == "_" || $0 == "-" || $0 == "@" })
            .filter { $0.first?.isLetter == true }
        if a.name == nil || a.name?.isEmpty == true { return words.first.map { String($0.prefix(1)).uppercased() } ?? "?" }
        let letters = words.prefix(2).compactMap { $0.first }.map { String($0).uppercased() }
        return letters.isEmpty ? "?" : letters.joined()
    }

    /// A stable, pleasant colour per address.
    static func color(_ email: String) -> Color {
        var h: UInt32 = 2166136261
        for b in email.lowercased().utf8 { h = (h ^ UInt32(b)) &* 16777619 }
        let hue = Double(h % 360) / 360
        return Color(hue: hue, saturation: 0.45, brightness: 0.78)
    }
}
