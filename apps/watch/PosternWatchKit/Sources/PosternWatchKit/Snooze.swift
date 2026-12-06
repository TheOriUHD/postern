import Foundation

/// The three snooze times the watch offers. Same rules as the other apps
/// (packages/core/src/util/snooze.ts, apps/mac TimePresets.snooze): "Later Today" is three hours
/// from now on the hour, offered until 18:00 and only when that is still today; after that the
/// evening is gone and the list starts with tomorrow.
public enum SnoozeOptions {
    public struct Option: Identifiable, Hashable, Sendable {
        public var id: String
        public var title: String
        public var date: Date
    }

    public static let morningHour = 8

    public static func options(now: Date = Date(), calendar cal: Calendar = .current) -> [Option] {
        var out: [Option] = []
        let hour = cal.component(.hour, from: now)
        if hour < 18 {
            let raw = now.addingTimeInterval(3 * 3600)
            let later = cal.dateInterval(of: .hour, for: raw)?.start ?? raw
            if cal.component(.hour, from: later) >= hour + 2, cal.isDate(later, inSameDayAs: now) {
                out.append(Option(id: "laterToday", title: String(localized: "Later Today"), date: later))
            }
        }
        let tomorrow = cal.date(byAdding: .day, value: 1, to: now) ?? now
        out.append(Option(id: "tomorrow", title: String(localized: "Tomorrow"), date: at(tomorrow, morningHour, cal)))
        // Next Monday, at least two days away (on a Sunday that is the Monday after).
        let dow = cal.component(.weekday, from: now) - 1 // 0 = Sunday
        var toMonday = (8 - dow) % 7
        if toMonday == 0 { toMonday = 7 }
        if toMonday < 2 { toMonday += 7 }
        let monday = cal.date(byAdding: .day, value: toMonday, to: now) ?? now
        out.append(Option(id: "nextWeek", title: String(localized: "Next Week"), date: at(monday, morningHour, cal)))
        return out
    }

    static func at(_ d: Date, _ hour: Int, _ cal: Calendar) -> Date {
        cal.date(bySettingHour: hour, minute: 0, second: 0, of: d) ?? d
    }

    /// "15:00", "Tue 08:00": short enough for one line on the smallest watch.
    public static func subtitle(for date: Date, now: Date = Date(), calendar cal: Calendar = .current, locale: Locale = .current) -> String {
        var time = Date.FormatStyle(date: .omitted, time: .shortened)
        time.locale = locale
        time.calendar = cal
        time.timeZone = cal.timeZone
        if cal.isDate(date, inSameDayAs: now) || cal.isDate(date, inSameDayAs: cal.date(byAdding: .day, value: 1, to: now) ?? now) {
            return date.formatted(time)
        }
        var day = Date.FormatStyle().weekday(.abbreviated)
        day.locale = locale
        day.calendar = cal
        day.timeZone = cal.timeZone
        return "\(date.formatted(day)) \(date.formatted(time))"
    }
}
