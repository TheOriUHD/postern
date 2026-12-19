import Foundation

// Batch 2J: answering invitations (a note, a new time, without telling the organizer), the
// mailbox's calendar around the invite, and what happened in that calendar.

/// GET /api/v1/messages/{id}/invite/conflicts.
public struct InviteConflicts: Decodable, Sendable, Hashable {
    public struct Event: Decodable, Sendable, Hashable {
        public var start: Date
        public var end: Date
        public var allDay: Bool
        public var summary: String?
        /// busy, tentative, oof (conflicts only).
        public var status: String?

        public init(start: Date, end: Date, allDay: Bool, summary: String?, status: String? = "busy") {
            self.start = start
            self.end = end
            self.allDay = allDay
            self.summary = summary
            self.status = status
        }

        enum CodingKeys: String, CodingKey { case start, end, allDay, summary, status }
        public init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            start = try c.date(.start) ?? Date(timeIntervalSince1970: 0)
            end = try c.date(.end) ?? start
            allDay = try c.bool(.allDay)
            summary = try c.decodeIfPresent(String.self, forKey: .summary).flatMap { $0.isEmpty ? nil : $0 }
            status = try c.decodeIfPresent(String.self, forKey: .status)
        }

        /// "Team sync 10:00–11:00" (all-day: "Holiday, all day").
        public var text: String {
            let name = summary ?? String(localized: "Busy")
            if allDay { return String(localized: "\(name), all day") }
            return "\(name) \(start.formatted(date: .omitted, time: .shortened))–\(end.formatted(date: .omitted, time: .shortened))"
        }
    }

    /// connected, not_connected, unsupported.
    public var calendar: String
    public var conflicts: [Event]
    public var dayEvents: [Event]
    public var error: String?

    public init(calendar: String, conflicts: [Event], dayEvents: [Event] = [], error: String? = nil) {
        self.calendar = calendar
        self.conflicts = conflicts
        self.dayEvents = dayEvents
        self.error = error
    }

    enum CodingKeys: String, CodingKey { case calendar, conflicts, dayEvents, error }
    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        calendar = try c.string(.calendar, default: "unsupported")
        conflicts = try c.list(.conflicts)
        dayEvents = try c.list(.dayEvents)
        error = try c.decodeIfPresent(String.self, forKey: .error).flatMap { $0.isEmpty ? nil : $0 }
    }

    public var isConnected: Bool { calendar == "connected" }
    public var canConnect: Bool { calendar == "not_connected" }
}

/// data of invite.respond / invite.propose / invite.removeEvent.
public struct InviteActionResult: Decodable, Sendable, Hashable {
    public var status: String?
    public var sent: Bool
    /// updated, not_connected, not_found, unsupported, failed.
    public var calendar: String
    public var calendarError: String?

    public init(status: String? = nil, sent: Bool, calendar: String, calendarError: String? = nil) {
        self.status = status
        self.sent = sent
        self.calendar = calendar
        self.calendarError = calendarError
    }

    enum CodingKeys: String, CodingKey { case status, sent, calendar, calendarError }
    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        status = try c.decodeIfPresent(String.self, forKey: .status)
        sent = try c.bool(.sent)
        calendar = try c.string(.calendar, default: "unsupported")
        calendarError = try c.decodeIfPresent(String.self, forKey: .calendarError).flatMap { $0.isEmpty ? nil : $0 }
    }

    /// The command's data in a batch answer (nil from older Hubs that send none).
    public static func from(_ batch: CommandBatchResult) -> InviteActionResult? {
        guard let data = batch.results.first?.data, case .object = data,
              let bytes = try? APIJSON.encoder().encode(data) else { return nil }
        return try? APIJSON.decoder().decode(InviteActionResult.self, from: bytes)
    }
}

public enum InviteWords {
    /// The answer as a button / toast word: Going, Maybe, Can't go.
    public static func answer(_ status: String) -> String {
        switch status {
        case "accepted": String(localized: "Going")
        case "tentative": String(localized: "Maybe")
        default: String(localized: "Can't go")
        }
    }

    public static let answers = ["accepted", "tentative", "declined"]

    /// "Answered: Going" (+ "Updated your calendar"), or what happened instead.
    public static func toast(answer: String, result: InviteActionResult?, sent: Bool = true) -> String {
        var s = String(localized: "Answered: \(Self.answer(answer))")
        if let r = result {
            if r.calendar == "updated" { s += " · " + String(localized: "Updated your calendar") }
            if r.calendar == "failed" { s += " · " + String(localized: "Your calendar wasn't updated") }
            if !r.sent, sent { s += " · " + String(localized: "No reply was sent") }
        }
        return s
    }

    public static func proposedToast(_ result: InviteActionResult?) -> String {
        var s = String(localized: "New time proposed")
        if result?.calendar == "updated" { s += " · " + String(localized: "Updated your calendar") }
        return s
    }

    public static func removedToast(_ result: InviteActionResult?, local: Bool) -> String {
        if result?.calendar == "updated" || local { return String(localized: "Removed from your calendar") }
        if result?.calendar == "not_found" { return String(localized: "It wasn't in your calendar") }
        return String(localized: "Canceled")
    }

    /// A short summary of an RRULE: "Every week", "Every 2 weeks on Monday", "Every month".
    public static func repeats(_ rrule: String?) -> String {
        guard let rule = RRule(rrule) else { return String(localized: "Repeats") }
        let n = rule.interval
        var s: String
        switch rule.freq {
        case "DAILY": s = n == 1 ? String(localized: "Every day") : String(localized: "Every \(n) days")
        case "WEEKLY": s = n == 1 ? String(localized: "Every week") : String(localized: "Every \(n) weeks")
        case "MONTHLY": s = n == 1 ? String(localized: "Every month") : String(localized: "Every \(n) months")
        case "YEARLY": s = n == 1 ? String(localized: "Every year") : String(localized: "Every \(n) years")
        default: return String(localized: "Repeats")
        }
        if rule.freq == "WEEKLY", !rule.byDay.isEmpty {
            let names = Calendar.current.weekdaySymbols
            let days = rule.byDay.compactMap { $0.weekday }.map { names[$0 - 1] }
            if !days.isEmpty { s += " " + String(localized: "on \(ListFormatter.localizedString(byJoining: days))") }
        }
        if let count = rule.count { s += ", " + String(localized: "\(count) times") }
        else if let until = rule.until { s += ", " + String(localized: "until \(until.formatted(date: .abbreviated, time: .omitted))") }
        return s
    }
}

/// The parts of an RRULE the apps use (summary and EventKit).
public struct RRule: Sendable, Hashable {
    public struct Day: Sendable, Hashable {
        /// 1 = Sunday … 7 = Saturday (Calendar weekday).
        public var weekday: Int?
        /// 2MO = second Monday; -1FR = last Friday.
        public var position: Int?
    }

    public var freq: String
    public var interval: Int
    public var byDay: [Day]
    public var byMonthDay: [Int]
    public var count: Int?
    public var until: Date?

    public init?(_ text: String?) {
        guard let text, !text.isEmpty else { return nil }
        var parts: [String: String] = [:]
        for p in text.replacingOccurrences(of: "RRULE:", with: "").split(separator: ";") {
            let kv = p.split(separator: "=", maxSplits: 1)
            if kv.count == 2 { parts[kv[0].uppercased()] = String(kv[1]) }
        }
        guard let f = parts["FREQ"]?.uppercased(), ["DAILY", "WEEKLY", "MONTHLY", "YEARLY"].contains(f) else { return nil }
        freq = f
        interval = max(1, Int(parts["INTERVAL"] ?? "") ?? 1)
        let codes = ["SU": 1, "MO": 2, "TU": 3, "WE": 4, "TH": 5, "FR": 6, "SA": 7]
        byDay = (parts["BYDAY"] ?? "").split(separator: ",").map { raw in
            let s = raw.uppercased()
            let code = String(s.suffix(2))
            let pos = Int(s.dropLast(2))
            return Day(weekday: codes[code], position: pos)
        }.filter { $0.weekday != nil }
        byMonthDay = (parts["BYMONTHDAY"] ?? "").split(separator: ",").compactMap { Int($0) }
        count = parts["COUNT"].flatMap { Int($0) }
        until = parts["UNTIL"].flatMap(Self.parseUntil)
    }

    static func parseUntil(_ s: String) -> Date? {
        let f = DateFormatter()
        f.locale = Locale(identifier: "en_US_POSIX")
        f.timeZone = TimeZone(identifier: "UTC")
        for format in ["yyyyMMdd'T'HHmmss'Z'", "yyyyMMdd'T'HHmmss", "yyyyMMdd"] {
            f.dateFormat = format
            if let d = f.date(from: s) { return d }
        }
        return nil
    }
}

extension APIClient {
    public func inviteConflicts(messageId: ID) async throws -> InviteConflicts {
        try await send("GET", "/api/v1/messages/\(Self.escape(messageId))/invite/conflicts")
    }

    /// The invite's calendar object as sent (text/calendar).
    public func inviteICS(messageId: ID) async throws -> Data {
        try await download("/api/v1/messages/\(Self.escape(messageId))/invite.ics")
    }

    /// Re-consent for an existing Google / Outlook mailbox with extra permissions
    /// ("calendar", "mailSettings"); the mailbox's other grants are kept.
    public func mailboxGrant(_ mailbox: ID, provider: String, email: String, grants: [String]) async throws -> AccountsOAuthStart {
        var body: [String: JSONValue] = ["provider": .string(provider == "microsoft" ? "microsoft" : "gmail"), "returnTo": .string("/settings/mailboxes"),
                                         "loginHint": .string(email), "mailboxId": .string(mailbox)]
        body["grants"] = .array(grants.map(JSONValue.string))
        return try await send("POST", "/api/v1/mailboxes/oauth/start", json: body)
    }
}

extension CalendarInvite {
    /// Attachments that carry the invite itself (kept out of sight next to the card).
    public static func isCalendarFile(_ a: Attachment) -> Bool {
        let type = a.contentType.lowercased()
        let name = a.filename.lowercased()
        return type.hasPrefix("text/calendar") || type == "application/ics" || name.hasSuffix(".ics") || name.hasSuffix(".vcs")
    }

    /// The default for "Propose new time": the invite's own times (an hour when it has no end).
    public var proposalRange: (start: Date, end: Date) {
        (start, end ?? start.addingTimeInterval(3600))
    }

    /// The invite was sent by its own organizer's mailbox? (can't propose a new time to yourself).
    public func isOrganizer(_ email: String) -> Bool {
        organizer?.email.caseInsensitiveCompare(email) == .orderedSame
    }
}
