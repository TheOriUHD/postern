import Foundation

/// A mailing list or newsletter (GET /api/v1/subscriptions, packages/protocol Subscription):
/// grouped by List-Id, or by sender when there is none.
public struct Subscription: Decodable, Identifiable, Hashable, Sendable {
    /// "list:<List-Id>" or "from:<address>".
    public var id: String
    public var name: String
    public var email: String
    public var listId: String?
    public var mailboxIds: [ID]
    /// Messages in the last 30 days (the `days` asked for).
    public var recentCount: Int
    public var lastDate: Date
    /// The newest conversation with unsubscribe information; nil when the list offers none.
    public var threadId: ID?
    /// What the list offers, in the order the engine uses it: oneclick | url | mailto; nil when none.
    public var unsubscribe: String?
    /// Conversations from it still in the Inbox (at most 500).
    public var inboxThreadIds: [ID]
    public var blocked: Bool
    /// When the engine unsubscribed (one-click or email).
    public var unsubscribedAt: Date?

    public init(id: String, name: String, email: String, listId: String? = nil, mailboxIds: [ID] = [], recentCount: Int = 0, lastDate: Date,
                threadId: ID? = nil, unsubscribe: String? = nil, inboxThreadIds: [ID] = [], blocked: Bool = false, unsubscribedAt: Date? = nil) {
        self.id = id
        self.name = name
        self.email = email
        self.listId = listId
        self.mailboxIds = mailboxIds
        self.recentCount = recentCount
        self.lastDate = lastDate
        self.threadId = threadId
        self.unsubscribe = unsubscribe
        self.inboxThreadIds = inboxThreadIds
        self.blocked = blocked
        self.unsubscribedAt = unsubscribedAt
    }

    /// The list's name, or its address when it has none.
    public var displayName: String {
        let n = name.trimmingCharacters(in: .whitespaces)
        return n.isEmpty ? email : n
    }

    public var canUnsubscribe: Bool { threadId != nil }

    public func matches(_ query: String) -> Bool {
        let q = query.trimmingCharacters(in: .whitespaces).lowercased()
        guard !q.isEmpty else { return true }
        return [name, email, listId ?? ""].contains { $0.lowercased().contains(q) }
    }
}

/// How a finished "thread.unsubscribe" went (its command data: method oneclick | url | mailto_sent).
/// The engine tries one-click, then the sender's https page, then the email.
public enum UnsubscribeOutcome: Equatable, Sendable {
    /// The engine posted the one-click request.
    case done
    /// The engine sent the unsubscribe email (to that address, when known).
    case emailed(to: String?)
    /// Nothing was sent: open the sender's page, the user finishes there.
    case openPage(URL)

    public init(data: JSONValue?) {
        guard case .object(let o)? = data, case .string(let method)? = o["method"] else {
            self = .done
            return
        }
        switch method {
        case "mailto_sent":
            if case .string(let to)? = o["to"], !to.isEmpty { self = .emailed(to: to) } else { self = .emailed(to: nil) }
        case "url":
            // https only: a page the engine hands over is opened in the browser.
            if case .string(let u)? = o["url"], let url = URL(string: u), url.scheme?.lowercased() == "https" {
                self = .openPage(url)
            } else {
                self = .done
            }
        default: self = .done
        }
    }
}

/// What a bulk action on several subscriptions does.
public struct SubscriptionPlan: Equatable, Sendable {
    public enum Action: Sendable { case unsubscribe, unsubscribeAndArchive, archive, block }

    /// Lists to unsubscribe from (those that offer a way).
    public var unsubscribe: [Subscription] = []
    /// Inbox conversations to archive, each once.
    public var archive: [ID] = []
    /// Senders to block, each once, not those blocked already.
    public var block: [String] = []

    public init(_ subs: [Subscription], _ action: Action) {
        if action == .unsubscribe || action == .unsubscribeAndArchive { unsubscribe = subs.filter(\.canUnsubscribe) }
        if action == .archive || action == .unsubscribeAndArchive {
            var seen = Set<ID>()
            archive = subs.flatMap(\.inboxThreadIds).filter { seen.insert($0).inserted }
        }
        if action == .block {
            var seen = Set<String>()
            block = subs.filter { !$0.blocked }.map(\.email).filter { seen.insert($0.lowercased()).inserted }
        }
    }
}

extension APIClient {
    /// GET /subscriptions?days=: every mailing list and newsletter, most mail lately first.
    public func subscriptions(days: Int = 30) async throws -> [Subscription] {
        struct R: Decodable { var subscriptions: [Subscription]? }
        return try await send("GET", "/api/v1/subscriptions", query: [URLQueryItem(name: "days", value: String(days))], as: R.self).subscriptions ?? []
    }
}
