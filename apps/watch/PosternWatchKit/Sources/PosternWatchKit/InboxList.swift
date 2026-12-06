import Foundation

/// The Inbox as the watch holds it: pages in the Hub's order, rows removed or changed at once when
/// the user acts, and the first page replaced on refresh without losing what was loaded below it.
public struct InboxList: Sendable, Equatable {
    public private(set) var threads: [ThreadSummary] = []
    public private(set) var nextCursor: String?
    /// Rows acted on locally whose change the Hub may not show yet: kept out of refreshed pages
    /// until they come back changed or a later refresh no longer lists them.
    public private(set) var hidden: Set<ID> = []

    public init() {}

    /// A list restored from the on-disk cache.
    public init(threads: [ThreadSummary], nextCursor: String?) {
        self.threads = threads
        self.nextCursor = nextCursor
    }

    public var hasMore: Bool { nextCursor != nil }
    public var unreadCount: Int { threads.filter(\.isUnread).count }

    /// The first page, freshly loaded: replaces the rows it covers, keeps older rows already loaded
    /// further down only when the page reached them (so nothing jumps while scrolling).
    public mutating func replaceFirstPage(_ page: ThreadPage) {
        let fresh = page.threads.filter { !hidden.contains($0.id) }
        let freshIds = Set(fresh.map(\.id))
        // Anything older than the page's last row that was already loaded stays (it is still below).
        var keep: [ThreadSummary] = []
        if let last = page.threads.last, page.nextCursor != nil {
            keep = threads.filter { !freshIds.contains($0.id) && $0.lastMessageAt < last.lastMessageAt }
        }
        threads = fresh + keep
        if keep.isEmpty { nextCursor = page.nextCursor }
        // Hidden rows the Hub no longer lists are done.
        hidden = hidden.intersection(Set(page.threads.map(\.id)))
    }

    public mutating func appendPage(_ page: ThreadPage) {
        let have = Set(threads.map(\.id))
        threads += page.threads.filter { !have.contains($0.id) && !hidden.contains($0.id) }
        nextCursor = page.nextCursor
    }

    /// Applies a command at once. Returns the rows as they were, to put back if the Hub refuses.
    @discardableResult
    public mutating func apply(_ cmd: MailCommand) -> [ThreadSummary] {
        let before = threads
        if cmd.removesFromInbox {
            threads.removeAll { cmd.threadIds.contains($0.id) }
            hidden.formUnion(cmd.threadIds)
        } else {
            threads = threads.map { cmd.applied(to: $0) }
        }
        return before
    }

    /// The Hub refused: the rows come back as they were.
    public mutating func restore(_ before: [ThreadSummary], ids: [ID]) {
        threads = before
        hidden.subtract(ids)
    }

    public mutating func update(_ t: ThreadSummary) {
        if let i = threads.firstIndex(where: { $0.id == t.id }) { threads[i] = t }
    }

    public mutating func clear() {
        threads = []
        nextCursor = nil
        hidden = []
    }

    public func thread(_ id: ID) -> ThreadSummary? { threads.first { $0.id == id } }
}

/// How rows and the conversation word things.
public enum MailFormat {
    /// "10:42" today, "Yesterday", "Tue" this week, "3 Dec" this year, "3 Dec 2025" before.
    public static func rowDate(_ d: Date, now: Date = Date(), calendar cal: Calendar = .current, locale: Locale = .current) -> String {
        func style(_ s: Date.FormatStyle) -> Date.FormatStyle {
            var s = s
            s.locale = locale
            s.calendar = cal
            s.timeZone = cal.timeZone
            return s
        }
        if cal.isDate(d, inSameDayAs: now) { return d.formatted(style(Date.FormatStyle(date: .omitted, time: .shortened))) }
        if let y = cal.date(byAdding: .day, value: -1, to: now), cal.isDate(d, inSameDayAs: y) { return String(localized: "Yesterday") }
        if let days = cal.dateComponents([.day], from: cal.startOfDay(for: d), to: cal.startOfDay(for: now)).day, days >= 0, days < 7 {
            return d.formatted(style(Date.FormatStyle().weekday(.abbreviated)))
        }
        if cal.component(.year, from: d) == cal.component(.year, from: now) {
            return d.formatted(style(Date.FormatStyle().day().month(.abbreviated)))
        }
        return d.formatted(style(Date.FormatStyle().day().month(.abbreviated).year()))
    }

    /// The sender as a row shows it: the name, else the part of the address before the @.
    public static func sender(_ a: Address) -> String {
        if let n = a.name?.trimmingCharacters(in: .whitespacesAndNewlines.union(CharacterSet(charactersIn: "\"'"))), !n.isEmpty { return n }
        return a.email.split(separator: "@").first.map(String.init) ?? a.email
    }

    /// A row's sender line, like Mail on the watch: who wrote last ("Ada Lovelace"). When that was
    /// the user, the person they wrote to; "me" only when nobody else is in the conversation.
    public static func senders(_ t: ThreadSummary, me: Set<String>) -> String {
        if !me.contains(t.lastFrom.email.lowercased()) { return sender(t.lastFrom) }
        if let other = t.participants.last(where: { !me.contains($0.email.lowercased()) }) { return sender(other) }
        return String(localized: "me")
    }

    /// The row's preview line: the snippet without the subject newsletters repeat at its start.
    public static func preview(snippet: String, subject: String) -> String {
        let s = PlainText.oneLine(snippet)
        let subj = PlainText.oneLine(subject)
        guard subj.count >= 4, s.lowercased().hasPrefix(subj.lowercased()) else { return s }
        return String(s.dropFirst(subj.count)).trimmingCharacters(in: CharacterSet.whitespaces.union(CharacterSet(charactersIn: "-–—:|·")))
    }

    /// The subject, or a placeholder.
    public static func subject(_ s: String) -> String {
        let t = s.trimmingCharacters(in: .whitespacesAndNewlines)
        return t.isEmpty ? String(localized: "(No Subject)") : t
    }
}

/// "#2f5fe8" → (r, g, b) in 0…1. nil for anything else.
public enum HexColor {
    public static func rgb(_ hex: String) -> (r: Double, g: Double, b: Double)? {
        var s = hex.trimmingCharacters(in: .whitespaces)
        if s.hasPrefix("#") { s.removeFirst() }
        if s.count == 3 { s = s.map { "\($0)\($0)" }.joined() }
        guard s.count == 6, let v = UInt32(s, radix: 16) else { return nil }
        return (Double((v >> 16) & 0xff) / 255, Double((v >> 8) & 0xff) / 255, Double(v & 0xff) / 255)
    }
}

/// Whether opening a conversation marks it read, and when (AccountSettings.markReadOnOpen).
public enum ReadOnOpen {
    /// Seconds to wait before marking read; nil: leave it unread.
    public static func delay(_ setting: AccountSettings.MarkReadOnOpen) -> Double? {
        switch setting {
        case .immediately: 0
        case .delay: 2
        case .never: nil
        }
    }
}

/// The last Inbox the watch saw, kept on disk so the app opens with mail at once and still shows
/// it while the Hub can't be reached.
public struct InboxCache: Codable, Sendable, Equatable {
    public var hubURL: String
    public var threads: [ThreadSummary]
    public var nextCursor: String?
    public var mailboxes: [Mailbox]
    public var userEmail: String?
    public var savedAt: Date

    public init(hubURL: String, threads: [ThreadSummary], nextCursor: String?, mailboxes: [Mailbox], userEmail: String?, savedAt: Date = Date()) {
        self.hubURL = hubURL
        self.threads = threads
        self.nextCursor = nextCursor
        self.mailboxes = mailboxes
        self.userEmail = userEmail
        self.savedAt = savedAt
    }

    public func encoded() throws -> Data { try APIJSON.encoder().encode(self) }

    public static func decode(_ data: Data) -> InboxCache? { try? APIJSON.decoder().decode(InboxCache.self, from: data) }
}
