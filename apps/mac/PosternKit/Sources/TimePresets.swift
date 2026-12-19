import Foundation

/// Times offered by Snooze, Follow-up and Send Later, and the parser behind their text field
/// (packages/core/src/util/snooze.ts, apps/web/src/features/compose/WhenPicker.tsx).
public enum TimePresets {
    public struct Preset: Identifiable, Hashable, Sendable {
        public var id: String
        public var label: String
        public var date: Date
    }

    /// Hour used when a parsed date names a day but no time.
    public static let defaultHour = 8

    static func at(_ d: Date, _ hour: Int, _ minute: Int = 0, _ cal: Calendar) -> Date {
        cal.date(bySettingHour: hour, minute: minute, second: 0, of: d) ?? d
    }

    static func days(_ d: Date, _ n: Int, _ cal: Calendar) -> Date {
        cal.date(byAdding: .day, value: n, to: d) ?? d
    }

    /// 1 = Sunday … 7 = Saturday (Calendar), converted to JS 0…6.
    static func dow(_ d: Date, _ cal: Calendar) -> Int { cal.component(.weekday, from: d) - 1 }

    /// Snooze presets relative to `now`, at the user's own times (`times`: morning, evening,
    /// weekend day and time). Presets that would be in the past (or redundant) are left out.
    public static func snooze(now: Date = Date(), times: SnoozeTimes = .defaults, calendar cal: Calendar = .current) -> [Preset] {
        var out: [Preset] = []
        let hour = cal.component(.hour, from: now)
        let dow = dow(now, cal)
        let morning = times.morningClock, evening = times.eveningClock, weekend = times.weekendClock
        if hour < 18 {
            let raw = now.addingTimeInterval(3 * 3600)
            let later = cal.dateInterval(of: .hour, for: raw)?.start ?? raw
            let lh = cal.component(.hour, from: later)
            if lh >= hour + 2, cal.isDate(later, inSameDayAs: now) {
                out.append(.init(id: "laterToday", label: String(localized: "Later Today"), date: later))
            }
        }
        // At least an hour away, else it is hardly "this evening".
        let tonight = at(now, evening.hour, evening.minute, cal)
        if tonight.timeIntervalSince(now) > 3600 {
            out.append(.init(id: "thisEvening", label: String(localized: "This Evening"), date: tonight))
        }
        out.append(.init(id: "tomorrow", label: String(localized: "Tomorrow"), date: at(days(now, 1, cal), morning.hour, morning.minute, cal)))
        // The coming weekend day, when it is at least two days away and still this week.
        let weekendDay = times.weekend == .sun ? 0 : 6
        let toWeekend = (weekendDay - dow + 7) % 7
        var toMonday = (8 - dow) % 7
        if toMonday == 0 { toMonday = 7 }
        if toWeekend >= 2 && toWeekend < toMonday {
            out.append(.init(id: "thisWeekend", label: String(localized: "This Weekend"), date: at(days(now, toWeekend, cal), weekend.hour, weekend.minute, cal)))
        }
        // Next Monday at least two days away, so "Next Week" never equals "Tomorrow".
        if toMonday < 2 { toMonday += 7 }
        out.append(.init(id: "nextWeek", label: String(localized: "Next Week"), date: at(days(now, toMonday, cal), morning.hour, morning.minute, cal)))
        let month = cal.date(byAdding: .month, value: 1, to: now) ?? now
        out.append(.init(id: "nextMonth", label: String(localized: "In a Month"), date: at(month, morning.hour, morning.minute, cal)))
        return out
    }

    public static func followUp(now: Date = Date(), calendar cal: Calendar = .current) -> [Preset] {
        [
            .init(id: "1d", label: String(localized: "Tomorrow"), date: at(days(now, 1, cal), defaultHour, 0, cal)),
            .init(id: "3d", label: String(localized: "In 3 Days"), date: at(days(now, 3, cal), defaultHour, 0, cal)),
            .init(id: "1w", label: String(localized: "In a Week"), date: at(days(now, 7, cal), defaultHour, 0, cal)),
            .init(id: "2w", label: String(localized: "In 2 Weeks"), date: at(days(now, 14, cal), defaultHour, 0, cal)),
        ]
    }

    public static func sendLater(now: Date = Date(), calendar cal: Calendar = .current) -> [Preset] {
        var out: [Preset] = []
        if cal.component(.hour, from: now) < 16 {
            out.append(.init(id: "evening", label: String(localized: "This Evening"), date: at(now, 18, 0, cal)))
        }
        let dow = dow(now, cal)
        var toMonday = (8 - dow) % 7
        if toMonday == 0 { toMonday = 7 }
        out += [
            .init(id: "tomorrowMorning", label: String(localized: "Tomorrow Morning"), date: at(days(now, 1, cal), 8, 0, cal)),
            .init(id: "tomorrowAfternoon", label: String(localized: "Tomorrow Afternoon"), date: at(days(now, 1, cal), 13, 0, cal)),
            .init(id: "monday", label: String(localized: "Monday Morning"), date: at(days(now, toMonday, cal), 8, 0, cal)),
        ]
        return out
    }

    // MARK: Parsing

    static let weekdays = ["sun", "mon", "tue", "wed", "thu", "fri", "sat"]
    static let months = ["jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec"]

    /// "tomorrow 9am", "next monday", "in 3 days", "friday at 5pm", "dec 24", "in 2 hours",
    /// "2026-12-24". A day without a time means 08:00. nil for text it cannot read or the past.
    public static func parse(_ text: String, now: Date = Date(), calendar cal: Calendar = .current) -> Date? {
        let input = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !input.isEmpty else { return nil }
        guard let (parsed, hasHour) = parseBasic(input.lowercased(), now: now, cal: cal) ?? detect(input, now: now) else { return nil }
        var date = parsed
        let relativeUnit = input.lowercased().contains(/\b(in|after)\s+\d+\s*(min|minute|minutes|hour|hours|hr|hrs|h)\b/)
        if !hasHour && !relativeUnit {
            date = at(date, defaultHour, 0, cal)
            if date <= now { date = days(date, 1, cal) }
        }
        date = cal.date(bySetting: .second, value: 0, of: date) ?? date
        if relativeUnit { date = parsed }
        return date > now ? date : nil
    }

    static func parseBasic(_ input: String, now: Date, cal: Calendar) -> (Date, Bool)? {
        var s = input
        if let rel = s.firstMatch(of: /^(?:in|after)\s+(\d+|an?|one)\s*(min|minutes?|h|hrs?|hours?|d|days?|w|weeks?|months?)$/) {
            let n = Int(rel.1) ?? 1
            let unit = String(rel.2)
            if unit.hasPrefix("min") { return (now.addingTimeInterval(Double(n) * 60), true) }
            if unit.hasPrefix("h") { return (now.addingTimeInterval(Double(n) * 3600), true) }
            if unit.hasPrefix("month") { return (cal.date(byAdding: .month, value: n, to: now) ?? now, false) }
            return (days(now, n * (unit.hasPrefix("w") ? 7 : 1), cal), false)
        }
        var hour: Int?
        var minute = 0
        if let t = s.firstMatch(of: /(?:\bat\s+)?\b(\d{1,2})(?::(\d{2}))?\s*(am|pm)\b/) {
            hour = (Int(t.1)! % 12) + (t.3 == "pm" ? 12 : 0)
            minute = t.2.flatMap { Int($0) } ?? 0
            s.replaceSubrange(t.range, with: " ")
        } else if let t = s.firstMatch(of: /(?:\bat\s+)?\b(\d{1,2}):(\d{2})\b/) {
            hour = Int(t.1)
            minute = Int(t.2) ?? 0
            s.replaceSubrange(t.range, with: " ")
        } else if let t = s.firstMatch(of: /\b(noon|midnight)\b/) {
            hour = t.1 == "noon" ? 12 : 0
            s.replaceSubrange(t.range, with: " ")
        }
        if let h = hour, h > 23 || minute > 59 { return nil }
        s = s.replacing(/\b(on|at|this|the)\b/, with: " ").replacing(/\s+/, with: " ").trimmingCharacters(in: .whitespaces)

        var date: Date?
        if s.isEmpty {
            guard let h = hour else { return nil }
            date = now
            if at(now, h, minute, cal) <= now { date = days(now, 1, cal) }
        } else if s == "today" {
            date = now
        } else if s == "tonight" {
            date = now
            if hour == nil { hour = 20 }
        } else if ["tomorrow", "tmrw", "tmr"].contains(s) {
            date = days(now, 1, cal)
        } else if s == "next week" {
            date = days(now, 7, cal)
        } else if s == "next month" {
            date = cal.date(byAdding: .month, value: 1, to: now)
        } else if let m = s.wholeMatch(of: /(next\s+)?(sun|mon|tue|wed|thu|fri|sat)[a-z]*/) {
            let target = weekdays.firstIndex(of: String(m.2))!
            if m.1 != nil {
                let base = days(now, 7, cal)
                date = days(base, target - dow(base, cal), cal)
            } else {
                var d = (target - dow(now, cal) + 7) % 7
                if d == 0 { d = 7 }
                date = days(now, d, cal)
            }
        } else if let m = s.wholeMatch(of: /(jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]*\s+(\d{1,2})(?:st|nd|rd|th)?(?:\s+(\d{4}))?/) {
            date = monthDay(month: String(m.1), day: Int(m.2)!, year: m.3.flatMap { Int($0) }, now: now, cal: cal)
            if date == nil { return nil }
        } else if let m = s.wholeMatch(of: /(\d{1,2})(?:st|nd|rd|th)?\s+(jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]*(?:\s+(\d{4}))?/) {
            date = monthDay(month: String(m.2), day: Int(m.1)!, year: m.3.flatMap { Int($0) }, now: now, cal: cal)
            if date == nil { return nil }
        } else if let m = s.wholeMatch(of: /(\d{4})-(\d{1,2})-(\d{1,2})/) {
            var c = cal.dateComponents([.hour, .minute], from: now)
            c.year = Int(m.1); c.month = Int(m.2); c.day = Int(m.3)
            guard let d = cal.date(from: c), cal.component(.month, from: d) == Int(m.2) else { return nil }
            date = d
        }
        guard var d = date else { return nil }
        if let h = hour { d = at(d, h, minute, cal) }
        return (d, hour != nil)
    }

    static func monthDay(month: String, day: Int, year: Int?, now: Date, cal: Calendar) -> Date? {
        guard let mi = months.firstIndex(of: month) else { return nil }
        var c = cal.dateComponents([.hour, .minute], from: now)
        c.year = year ?? cal.component(.year, from: now)
        c.month = mi + 1
        c.day = day
        guard var d = cal.date(from: c), cal.component(.month, from: d) == mi + 1 else { return nil }
        if year == nil, at(d, 23, 59, cal) < now { d = cal.date(byAdding: .year, value: 1, to: d) ?? d }
        return d
    }

    /// Anything else the system's date detector understands ("next Friday at noon", other languages).
    static func detect(_ input: String, now: Date) -> (Date, Bool)? {
        guard let det = try? NSDataDetector(types: NSTextCheckingResult.CheckingType.date.rawValue) else { return nil }
        let range = NSRange(input.startIndex..., in: input)
        guard let m = det.firstMatch(in: input, options: [], range: range), let d = m.date else { return nil }
        let hasTime = input.contains(/\d/) && (input.lowercased().contains(/\d\s*(am|pm|:\d\d|h)\b/) || input.lowercased().contains("noon"))
        return (d, hasTime)
    }
}
