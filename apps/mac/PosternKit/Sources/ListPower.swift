import Foundation

// "List power" (capability "listPower", batch 2G): list order, quick filters, date headers,
// flag colours and due dates, message lists. The same rules as packages/core (views.ts,
// util/dateGroups.ts) and the Windows app (Postern.Core/State/ListPower.cs).

/// How lists are ordered (protocol ListSort).
public enum ListSort: String, Codable, Sendable, Hashable, CaseIterable {
    case date, from, subject, size

    /// "Date", "Sender", "Subject", "Size".
    public var label: String {
        switch self {
        case .date: String(localized: "Date")
        case .from: String(localized: "Sender")
        case .subject: String(localized: "Subject")
        case .size: String(localized: "Size")
        }
    }

    /// The order a sort starts in when chosen: newest and largest first, names A to Z.
    public var naturalOrder: ListOrder { self == .from || self == .subject ? .asc : .desc }

    /// "Newest First", "Oldest First", "A to Z", "Z to A", "Largest First", "Smallest First".
    public func orderLabel(_ order: ListOrder) -> String {
        switch (self, order) {
        case (.date, .desc): String(localized: "Newest First")
        case (.date, .asc): String(localized: "Oldest First")
        case (.size, .desc): String(localized: "Largest First")
        case (.size, .asc): String(localized: "Smallest First")
        case (_, .asc): String(localized: "A to Z")
        case (_, .desc): String(localized: "Z to A")
        }
    }
}

/// protocol ListOrder.
public enum ListOrder: String, Codable, Sendable, Hashable, CaseIterable {
    case desc, asc
}

/// Quick filters of a list (GET /threads filter=, comma separated; all must hold). Per window,
/// not synced.
public enum QuickFilter: String, Codable, Sendable, Hashable, CaseIterable, Identifiable {
    case unread, flagged, attachments, tome, vip

    public var id: String { rawValue }

    public var label: String {
        switch self {
        case .unread: String(localized: "Unread")
        case .flagged: String(localized: "Flagged")
        case .attachments: String(localized: "With Attachments")
        case .tome: String(localized: "To Me")
        case .vip: String(localized: "From VIPs")
        }
    }

    /// The `filter` parameter: known filters in a fixed order (the same set is the same list); nil for none.
    public static func param(_ on: Set<QuickFilter>) -> String? {
        let list = allCases.filter(on.contains)
        return list.isEmpty ? nil : list.map(\.rawValue).joined(separator: ",")
    }

    public static func parse(_ value: String?) -> Set<QuickFilter> {
        Set((value ?? "").split(separator: ",").compactMap { QuickFilter(rawValue: String($0)) })
    }

    /// "Filtered by: Unread, Flagged" (nil when no filter is on).
    public static func caption(_ on: Set<QuickFilter>) -> String? {
        let names = allCases.filter(on.contains).map(\.label)
        guard !names.isEmpty else { return nil }
        return String(localized: "Filtered by: \(names.formatted(.list(type: .and, width: .narrow)))")
    }

    /// Whether a row passes this filter on what the device knows (nil: only the Hub can tell, "To Me").
    public func matches(_ t: ThreadSummary) -> Bool? {
        switch self {
        case .unread: t.unreadCount > 0
        case .flagged: t.flagged
        case .attachments: t.hasAttachments
        case .vip: t.isVip
        case .tome: nil
        }
    }
}

/// A long (full) swipe: an action, or "same" = the short swipe's action (protocol LongSwipeAction).
public enum LongSwipe {
    public static let same = "same"

    /// The action a long swipe performs: its own, or the short swipe's for "same".
    public static func resolve(long: String, short: String) -> String {
        long == same || long.isEmpty ? short : long
    }
}

/// protocol SnoozeTimes: the times the snooze presets use.
public struct SnoozeTimes: Codable, Sendable, Hashable {
    public enum Weekend: String, Codable, Sendable, Hashable, CaseIterable { case sat, sun }

    public var morning: String
    public var evening: String
    public var weekend: Weekend
    public var weekendTime: String

    public static let defaults = SnoozeTimes(morning: "08:00", evening: "18:00", weekend: .sat, weekendTime: "09:00")

    public init(morning: String, evening: String, weekend: Weekend, weekendTime: String) {
        self.morning = morning
        self.evening = evening
        self.weekend = weekend
        self.weekendTime = weekendTime
    }

    enum CodingKeys: String, CodingKey { case morning, evening, weekend, weekendTime }

    /// Missing or unreadable parts take the defaults.
    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        let d = SnoozeTimes.defaults
        morning = (try? c.decodeIfPresent(String.self, forKey: .morning)) ?? nil ?? d.morning
        evening = (try? c.decodeIfPresent(String.self, forKey: .evening)) ?? nil ?? d.evening
        weekend = ((try? c.decodeIfPresent(String.self, forKey: .weekend)) ?? nil).flatMap(Weekend.init(rawValue:)) ?? d.weekend
        weekendTime = (try? c.decodeIfPresent(String.self, forKey: .weekendTime)) ?? nil ?? d.weekendTime
    }

    /// "08:30" → (8, 30); anything unreadable → the fallback's.
    public static func clock(_ value: String, fallback: String) -> (hour: Int, minute: Int) {
        func parse(_ s: String) -> (Int, Int)? {
            let p = s.trimmingCharacters(in: .whitespaces).split(separator: ":")
            guard p.count == 2, p[1].count == 2, let h = Int(p[0]), let m = Int(p[1]), (0..<24).contains(h), (0..<60).contains(m) else { return nil }
            return (h, m)
        }
        let r = parse(value) ?? parse(fallback) ?? (8, 0)
        return (r.0, r.1)
    }

    public var morningClock: (hour: Int, minute: Int) { Self.clock(morning, fallback: Self.defaults.morning) }
    public var eveningClock: (hour: Int, minute: Int) { Self.clock(evening, fallback: Self.defaults.evening) }
    public var weekendClock: (hour: Int, minute: Int) { Self.clock(weekendTime, fallback: Self.defaults.weekendTime) }

    /// "HH:mm" for a time.
    public static func format(hour: Int, minute: Int) -> String { String(format: "%02d:%02d", hour, minute) }
}

/// Apple Mail's flag colours (protocol FLAG_COLORS), 0 red … 6 gray.
public enum FlagColors {
    public static let count = 7
    public static let hex = ["#ff3b30", "#ff9500", "#ffcc00", "#34c759", "#007aff", "#af52de", "#8e8e93"]

    public static func clamp(_ color: Int?) -> Int { (0..<count).contains(color ?? 0) ? (color ?? 0) : 0 }

    public static func hex(_ color: Int?) -> String { hex[clamp(color)] }

    /// How strong a coloured conversation's row is tinted: enough to see at a glance, light
    /// enough that the row's text stays readable. Yellow and gray are faint colours on white.
    public static func rowTintOpacity(_ color: Int, dark: Bool) -> Double {
        switch clamp(color) {
        case 2: dark ? 0.24 : 0.30
        case 6: dark ? 0.32 : 0.24
        case 4, 5: dark ? 0.34 : 0.17
        default: dark ? 0.27 : 0.18
        }
    }

    /// "Red", "Orange" … ("Rot", "Orange" … in German).
    public static func name(_ color: Int?) -> String {
        switch clamp(color) {
        case 1: String(localized: "Orange")
        case 2: String(localized: "Yellow")
        case 3: String(localized: "Green")
        case 4: String(localized: "Blue")
        case 5: String(localized: "Purple")
        case 6: String(localized: "Gray")
        default: String(localized: "Red")
        }
    }
}

/// Flag due dates (Outlook's Today / Tomorrow / This Week / Next Week), at 17:00 local.
public enum FlagDue {
    public static let hour = 17

    /// The due-date presets relative to `now`; ones already past (or the same as an earlier one) are left out.
    public static func presets(now: Date = Date(), calendar cal: Calendar = .current) -> [TimePresets.Preset] {
        func at17(_ d: Date) -> Date { cal.date(bySettingHour: hour, minute: 0, second: 0, of: d) ?? d }
        var out: [TimePresets.Preset] = []
        func add(_ id: String, _ label: String, _ date: Date) {
            if date > now, !out.contains(where: { $0.date == date }) { out.append(.init(id: id, label: label, date: date)) }
        }
        add("today", String(localized: "Today"), at17(now))
        add("tomorrow", String(localized: "Tomorrow"), at17(cal.date(byAdding: .day, value: 1, to: now) ?? now))
        let weekday = cal.component(.weekday, from: now) // 1 Sunday … 7 Saturday
        let toFriday = (6 - weekday + 7) % 7
        let friday = at17(cal.date(byAdding: .day, value: toFriday, to: now) ?? now)
        // On a weekend this week's Friday is behind us: no "This Week".
        if weekday != 1 && weekday != 7 { add("thisWeek", String(localized: "This Week"), friday) }
        add("nextWeek", String(localized: "Next Week"), at17(cal.date(byAdding: .day, value: toFriday + 7, to: now) ?? now))
        return out
    }

    /// "Due today", "Due tomorrow", "Due Tue", "Due 24 Dec" for a row.
    public static func label(_ due: Date, now: Date = Date(), calendar cal: Calendar = .current, locale: Locale = .current) -> String {
        let days = cal.dateComponents([.day], from: cal.startOfDay(for: now), to: cal.startOfDay(for: due)).day ?? 0
        switch days {
        case 0: return String(localized: "Due today")
        case 1: return String(localized: "Due tomorrow")
        case -1: return String(localized: "Due yesterday")
        default:
            let f = DateFormatter()
            f.locale = locale
            f.calendar = cal
            f.timeZone = cal.timeZone
            if days > 1 && days < 7 {
                f.setLocalizedDateFormatFromTemplate("EEE")
            } else {
                f.setLocalizedDateFormatFromTemplate(cal.component(.year, from: due) == cal.component(.year, from: now) ? "dMMM" : "dMMMyyyy")
            }
            return String(localized: "Due \(f.string(from: due))")
        }
    }

    public static func overdue(_ due: Date, now: Date = Date()) -> Bool { due < now }
}

/// A date header between list rows: its key (for comparing) and what it says.
public struct DateBucket: Hashable, Sendable {
    public var key: String
    public var label: String
}

/// "Today / Yesterday / This Week / Last Week / Earlier This Month / November / 2024" headers in
/// lists sorted by date, bucketed on `sortKey` (which falls back to lastMessageAt), local time.
public enum DateGroups {
    /// The header a date sorts under, seen from `now`. Future dates count as today. The week
    /// starts on the calendar's first weekday (the locale's).
    public static func bucket(_ date: Date, now: Date = Date(), calendar cal: Calendar = .current, locale: Locale = .current) -> DateBucket {
        let today = cal.startOfDay(for: now)
        if date >= today { return DateBucket(key: "today", label: String(localized: "Today")) }
        let yesterday = cal.date(byAdding: .day, value: -1, to: today) ?? today
        if date >= yesterday { return DateBucket(key: "yesterday", label: String(localized: "Yesterday")) }
        let back = (cal.component(.weekday, from: today) - cal.firstWeekday + 7) % 7
        let week = cal.date(byAdding: .day, value: -back, to: today) ?? today
        if date >= week { return DateBucket(key: "thisWeek", label: String(localized: "This Week")) }
        let lastWeek = cal.date(byAdding: .day, value: -7, to: week) ?? week
        if date >= lastWeek { return DateBucket(key: "lastWeek", label: String(localized: "Last Week")) }
        let month = cal.dateInterval(of: .month, for: now)?.start ?? today
        if date >= month { return DateBucket(key: "thisMonth", label: String(localized: "Earlier This Month")) }
        let y = cal.component(.year, from: date), m = cal.component(.month, from: date)
        let monthsBack = (cal.component(.year, from: now) - y) * 12 + (cal.component(.month, from: now) - m)
        let f = DateFormatter()
        f.locale = locale
        f.calendar = cal
        f.timeZone = cal.timeZone
        if monthsBack < 12 {
            f.setLocalizedDateFormatFromTemplate(y == cal.component(.year, from: now) ? "LLLL" : "LLLLyyyy")
            return DateBucket(key: "m:\(y)-\(m)", label: f.string(from: date))
        }
        return DateBucket(key: "y:\(y)", label: String(y))
    }

    /// Where headers go among rows in list order: before the first row and wherever the bucket
    /// changes. Returned as (row index, bucket): the header goes right before that row.
    public static func headers(_ dates: [Date], now: Date = Date(), calendar: Calendar = .current, locale: Locale = .current) -> [(row: Int, bucket: DateBucket)] {
        var out: [(row: Int, bucket: DateBucket)] = []
        var last: String?
        for (i, d) in dates.enumerated() {
            let b = bucket(d, now: now, calendar: calendar, locale: locale)
            if b.key == last { continue }
            last = b.key
            out.append((i, b))
        }
        return out
    }

    /// Date headers make sense only in lists ordered by date.
    public static func shown(enabled: Bool, sort: ListSort) -> Bool { enabled && sort == .date }
}

/// How rows compare in a list (the Hub's ORDER BY): pinned first in the Inbox, then the sort,
/// ties by the newest first and then by row key.
public enum ListOrdering {
    /// The sender a list sorted by sender orders by: the name, else the address, lower case.
    public static func senderKey(_ t: ThreadSummary) -> String {
        let name = t.lastFrom.name?.trimmingCharacters(in: .whitespaces) ?? ""
        return (name.isEmpty ? t.lastFrom.email : name).lowercased()
    }

    nonisolated(unsafe) private static let replyPrefix = /^\s*(?:(?:re|fwd?|aw|wg|sv|antw)\s*(?:\[\d+\])?\s*:\s*)+/.ignoresCase()

    /// The subject without "Re:" / "Fwd:" / "AW:" … prefixes, lower case.
    public static func subjectKey(_ t: ThreadSummary) -> String {
        t.subject.replacing(replyPrefix, with: "", maxReplacements: 1).trimmingCharacters(in: .whitespaces).lowercased()
    }

    /// True when `a` comes before `b`.
    public static func before(_ a: ThreadSummary, _ b: ThreadSummary, view: String, sort: ListSort, order: ListOrder) -> Bool {
        if view == "inbox", a.pinned != b.pinned { return a.pinned }
        let asc = order == .asc
        switch sort {
        case .from, .subject:
            let sa = sort == .from ? senderKey(a) : subjectKey(a)
            let sb = sort == .from ? senderKey(b) : subjectKey(b)
            if sa != sb { return asc ? sa < sb : sa > sb }
            if a.sortKey != b.sortKey { return a.sortKey > b.sortKey }
        case .size:
            let za = a.size ?? 0, zb = b.size ?? 0
            if za != zb { return asc ? za < zb : za > zb }
            if a.sortKey != b.sortKey { return a.sortKey > b.sortKey }
        case .date:
            if a.sortKey != b.sortKey { return asc ? a.sortKey < b.sortKey : a.sortKey > b.sortKey }
        }
        return asc ? a.rowKey < b.rowKey : a.rowKey > b.rowKey
    }
}

/// "1.2 MB" for a row sorted by size.
public enum ByteSize {
    public static func label(_ bytes: Int64) -> String {
        ByteCountFormatter.string(fromByteCount: bytes, countStyle: .file)
    }
}

extension JSONValue {
    /// A member of an object (nil for anything else).
    public subscript(key: String) -> JSONValue? {
        if case .object(let o) = self { return o[key] }
        return nil
    }

    /// A number as an Int (nil for anything else).
    public var intValue: Int? {
        if case .number(let n) = self { return Int(n) }
        return nil
    }
}
