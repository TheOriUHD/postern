import Foundation

/// What the complication and Smart Stack widget show, written by the app after every Inbox load
/// and read by the widget extension (shared through the app group).
public struct InboxSnapshot: Codable, Sendable, Equatable {
    public enum State: String, Codable, Sendable {
        case ready
        /// Not set up yet, or signed out.
        case signedOut
    }

    public var state: State
    public var unread: Int
    /// Who wrote the newest unread mail (or the newest mail when nothing is unread).
    public var newestSender: String?
    public var newestSubject: String?
    public var newestThreadId: String?
    public var updatedAt: Date

    public init(state: State, unread: Int = 0, newestSender: String? = nil, newestSubject: String? = nil, newestThreadId: String? = nil, updatedAt: Date = Date()) {
        self.state = state
        self.unread = unread
        self.newestSender = newestSender
        self.newestSubject = newestSubject
        self.newestThreadId = newestThreadId
        self.updatedAt = updatedAt
    }

    public static let signedOut = InboxSnapshot(state: .signedOut)
    public static let placeholder = InboxSnapshot(state: .ready, unread: 3, newestSender: "Ada Lovelace", newestSubject: "Notes on the engine")

    /// Builds the snapshot from the first Inbox page and the Hub's unread count.
    public static func from(threads: [ThreadSummary], unread: Int, me: Set<String> = [], now: Date = Date()) -> InboxSnapshot {
        let newest = threads.first(where: \.isUnread) ?? threads.first
        return InboxSnapshot(state: .ready, unread: unread, newestSender: newest.map { MailFormat.senders($0, me: me) },
                             newestSubject: newest.map { MailFormat.subject($0.subject) }, newestThreadId: newest?.id, updatedAt: now)
    }

    // MARK: Storage

    /// The app group both the app and the widget extension belong to.
    public static let appGroup = "group.app.postern.watch"
    static let key = "inboxSnapshot.v1"

    /// The shared defaults; the app's own when the group is not available (unsigned simulator builds).
    public static var defaults: UserDefaults { UserDefaults(suiteName: appGroup) ?? .standard }

    public static func load(from d: UserDefaults = InboxSnapshot.defaults) -> InboxSnapshot? {
        guard let data = d.data(forKey: key) else { return nil }
        return try? APIJSON.decoder().decode(InboxSnapshot.self, from: data)
    }

    public func save(to d: UserDefaults = InboxSnapshot.defaults) {
        if let data = try? APIJSON.encoder().encode(self) { d.set(data, forKey: Self.key) }
    }
}
