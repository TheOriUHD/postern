import EventKit
import Foundation

/// The device's own calendar (EventKit) for invitations: "Add to Calendar", removing a cancelled
/// event that was added here, and conflicts when the Hub can't read the mailbox's calendar.
/// Access is asked for only when the user adds an event; conflicts are read only once granted.
public final class InviteCalendar: @unchecked Sendable {
    public static let shared = InviteCalendar()

    private let store = EKEventStore()
    private let lock = NSLock()

    public enum Failure: LocalizedError {
        case denied, noCalendar

        public var errorDescription: String? {
            switch self {
            case .denied: String(localized: "Postern can't use your calendar. Allow it in System Settings → Privacy & Security → Calendars.")
            case .noCalendar: String(localized: "There's no calendar to add the event to.")
            }
        }
    }

    /// Full access was granted (needed to read conflicts and remove events).
    public var hasAccess: Bool { EKEventStore.authorizationStatus(for: .event) == .fullAccess }

    /// The user already said no (asking again shows nothing).
    public var isDenied: Bool {
        let s = EKEventStore.authorizationStatus(for: .event)
        return s == .denied || s == .restricted
    }

    /// Asks for full access the first time; true when granted.
    public func requestAccess() async -> Bool {
        if hasAccess { return true }
        if isDenied { return false }
        return await withCheckedContinuation { (cont: CheckedContinuation<Bool, Never>) in
            store.requestFullAccessToEvents { granted, _ in cont.resume(returning: granted) }
        }
    }

    /// The event this invite already has in the calendar (added here or by the provider's sync).
    public func existingEvent(_ invite: CalendarInvite) -> EKEvent? {
        guard hasAccess else { return nil }
        lock.lock(); defer { lock.unlock() }
        let day: TimeInterval = 86_400
        let from = (invite.recurrenceId ?? invite.start).addingTimeInterval(-day)
        let to = (invite.end ?? invite.start).addingTimeInterval(day)
        let events = store.events(matching: store.predicateForEvents(withStart: from, end: to, calendars: nil))
        if !invite.uid.isEmpty, let e = events.first(where: { $0.calendarItemExternalIdentifier == invite.uid }) { return e }
        let title = invite.summary.trimmingCharacters(in: .whitespaces)
        return events.first { ($0.title ?? "").trimmingCharacters(in: .whitespaces) == title && abs($0.startDate.timeIntervalSince(invite.start)) < 60 }
    }

    /// Adds the invite as an event (with its repeat rule when EventKit can express it, no alarms).
    @discardableResult
    public func add(_ invite: CalendarInvite) async throws -> Bool {
        guard await requestAccess() else { throw Failure.denied }
        if existingEvent(invite) != nil { return false }
        try save(invite)
        return true
    }

    private func save(_ invite: CalendarInvite) throws {
        lock.lock(); defer { lock.unlock() }
        guard let calendar = store.defaultCalendarForNewEvents else { throw Failure.noCalendar }
        let e = EKEvent(eventStore: store)
        e.calendar = calendar
        e.title = invite.summary.isEmpty ? String(localized: "Invitation") : invite.summary
        e.startDate = invite.start
        e.endDate = invite.end ?? invite.start.addingTimeInterval(invite.allDay ? 86_400 : 3600)
        e.isAllDay = invite.allDay
        e.location = invite.location
        e.notes = invite.description
        if let tz = invite.timeZone.flatMap(TimeZone.init(identifier:)), !invite.allDay { e.timeZone = tz }
        e.alarms = nil
        if invite.recurrenceId == nil, let rule = Self.recurrence(RRule(invite.rrule)) { e.recurrenceRules = [rule] }
        try store.save(e, span: .futureEvents, commit: true)
    }

    /// Removes the cancelled event from this device's calendar, if it is there. True when removed.
    @discardableResult
    public func remove(_ invite: CalendarInvite) throws -> Bool {
        guard let e = existingEvent(invite) else { return false }
        lock.lock(); defer { lock.unlock() }
        try store.remove(e, span: invite.recurrenceId == nil ? .futureEvents : .thisEvent, commit: true)
        return true
    }

    /// Conflicts from this device's calendars (only when access was granted before), in the
    /// Hub's shape, the invite's own event left out.
    public func conflicts(_ invite: CalendarInvite) -> InviteConflicts? {
        guard hasAccess else { return nil }
        let start = invite.start
        let end = invite.end ?? start.addingTimeInterval(invite.allDay ? 86_400 : 3600)
        let own = existingEvent(invite)
        lock.lock(); defer { lock.unlock() }
        let cal = Calendar.current
        let dayStart = cal.startOfDay(for: start)
        let dayEnd = cal.date(byAdding: .day, value: 1, to: dayStart) ?? end
        let events = store.events(matching: store.predicateForEvents(withStart: min(dayStart, start), end: max(dayEnd, end), calendars: nil))
            .filter { $0.eventIdentifier != own?.eventIdentifier && $0.status != .canceled }
        func event(_ e: EKEvent) -> InviteConflicts.Event {
            InviteConflicts.Event(start: e.startDate, end: e.endDate, allDay: e.isAllDay, summary: e.title,
                                  status: e.availability == .tentative ? "tentative" : e.availability == .unavailable ? "oof" : "busy")
        }
        let overlapping = events.filter { $0.availability != .free && $0.startDate < end && $0.endDate > start && !(invite.allDay == false && $0.isAllDay) }
        let day = events.filter { $0.startDate < dayEnd && $0.endDate > dayStart }.prefix(10)
        return InviteConflicts(calendar: "connected", conflicts: overlapping.map(event), dayEvents: day.map(event))
    }

    /// An EventKit repeat rule for an RRULE, when it can express it.
    static func recurrence(_ r: RRule?) -> EKRecurrenceRule? {
        guard let r else { return nil }
        let freq: EKRecurrenceFrequency
        switch r.freq {
        case "DAILY": freq = .daily
        case "WEEKLY": freq = .weekly
        case "MONTHLY": freq = .monthly
        case "YEARLY": freq = .yearly
        default: return nil
        }
        let end: EKRecurrenceEnd? = r.count.map { EKRecurrenceEnd(occurrenceCount: $0) } ?? r.until.map { EKRecurrenceEnd(end: $0) }
        let days: [EKRecurrenceDayOfWeek]? = r.byDay.isEmpty ? nil : r.byDay.compactMap { d in
            guard let w = d.weekday, let wd = EKWeekday(rawValue: w) else { return nil }
            return d.position.map { EKRecurrenceDayOfWeek(wd, weekNumber: $0) } ?? EKRecurrenceDayOfWeek(wd)
        }
        let monthDays: [NSNumber]? = r.byMonthDay.isEmpty ? nil : r.byMonthDay.map { NSNumber(value: $0) }
        return EKRecurrenceRule(recurrenceWith: freq, interval: r.interval, daysOfTheWeek: days, daysOfTheMonth: monthDays,
                                monthsOfTheYear: nil, weeksOfTheYear: nil, daysOfTheYear: nil, setPositions: nil, end: end)
    }
}
