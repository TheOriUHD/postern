import Foundation

/// The POST /api/v1/commands the watch sends (a subset of apps/mac/PosternKit/Sources/Commands.swift,
/// same JSON; protocol Command union, hub/internal/mail/commands.go).
public enum MailCommand: Sendable, Hashable {
    case markRead(threadIds: [ID], read: Bool)
    case flag(threadIds: [ID], flagged: Bool)
    case archive(threadIds: [ID])
    case moveToInbox(threadIds: [ID])
    case trash(threadIds: [ID])
    /// nil clears the snooze.
    case snooze(threadIds: [ID], until: Date?)

    public var threadIds: [ID] {
        switch self {
        case .markRead(let t, _), .flag(let t, _), .archive(let t), .moveToInbox(let t), .trash(let t), .snooze(let t, _): t
        }
    }

    public var type: String {
        switch self {
        case .markRead: "thread.markRead"
        case .flag: "thread.flag"
        case .archive: "thread.archive"
        case .moveToInbox: "thread.moveToInbox"
        case .trash: "thread.trash"
        case .snooze: "thread.snooze"
        }
    }

    /// The JSON object for the batch, with a client-generated id (a retried batch is idempotent).
    public func json(id: String) -> [String: JSONValue] {
        var o: [String: JSONValue] = ["id": .string(id), "type": .string(type), "threadIds": .array(threadIds.map(JSONValue.string))]
        switch self {
        case .markRead(_, let read): o["read"] = .bool(read)
        case .flag(_, let flagged): o["flagged"] = .bool(flagged)
        case .snooze(_, let until): o["until"] = until.map { .string(APIJSON.formatDate($0)) } ?? .null
        case .archive, .moveToInbox, .trash: break
        }
        return o
    }

    /// Whether the thread leaves the Inbox list.
    public var removesFromInbox: Bool {
        switch self {
        case .archive, .trash: true
        case .snooze(_, let until): until != nil
        default: false
        }
    }

    /// What the command does to a row right away; the Hub's answer stays the authority.
    public func applied(to t: ThreadSummary) -> ThreadSummary {
        guard threadIds.contains(t.id) else { return t }
        var t = t
        switch self {
        case .markRead(_, let read): t.unreadCount = read ? 0 : max(1, t.unreadCount)
        case .flag(_, let f): t.flagged = f
        case .archive, .trash: t.inInbox = false
        case .moveToInbox: t.inInbox = true
        case .snooze(_, let until):
            t.snoozedUntil = until
            if until == nil { t.inInbox = true }
        }
        return t
    }
}

/// The one-tap actions the watch offers on a conversation, in the order the action sheet lists them.
public enum ThreadAction: String, CaseIterable, Sendable, Identifiable {
    case reply, archive, trash, toggleRead, toggleStar, snooze

    public var id: String { rawValue }

    /// The command for a thread in its current state (nil for actions that need more input).
    public func command(for t: ThreadSummary) -> MailCommand? {
        switch self {
        case .archive: .archive(threadIds: [t.id])
        case .trash: .trash(threadIds: [t.id])
        case .toggleRead: .markRead(threadIds: [t.id], read: t.isUnread)
        case .toggleStar: .flag(threadIds: [t.id], flagged: !t.flagged)
        case .reply, .snooze: nil
        }
    }

    public func title(for t: ThreadSummary) -> String {
        switch self {
        case .reply: String(localized: "Reply")
        case .archive: String(localized: "Archive")
        case .trash: String(localized: "Trash")
        case .toggleRead: t.isUnread ? String(localized: "Mark as Read") : String(localized: "Mark as Unread")
        case .toggleStar: t.flagged ? String(localized: "Unstar") : String(localized: "Star")
        case .snooze: String(localized: "Snooze")
        }
    }

    /// SF Symbol name.
    public func symbol(for t: ThreadSummary) -> String {
        switch self {
        case .reply: "arrowshape.turn.up.left.fill"
        case .archive: "archivebox.fill"
        case .trash: "trash.fill"
        case .toggleRead: t.isUnread ? "envelope.open.fill" : "envelope.badge.fill"
        case .toggleStar: t.flagged ? "star.slash.fill" : "star.fill"
        case .snooze: "clock.fill"
        }
    }

    /// Past tense for the confirmation the watch shows ("Archived").
    public func done(for t: ThreadSummary) -> String {
        switch self {
        case .archive: String(localized: "Archived")
        case .trash: String(localized: "Moved to Trash")
        case .toggleRead: t.isUnread ? String(localized: "Marked as Read") : String(localized: "Marked as Unread")
        case .toggleStar: t.flagged ? String(localized: "Unstarred") : String(localized: "Starred")
        case .snooze: String(localized: "Snoozed")
        case .reply: String(localized: "Sent")
        }
    }
}

public extension AccountSettings.SwipeAction {
    /// The row action for this swipe setting; nil for "none".
    var threadAction: ThreadAction? {
        switch self {
        case .archive: .archive
        case .trash: .trash
        case .read: .toggleRead
        case .flag: .toggleStar
        case .snooze: .snooze
        case .none: nil
        }
    }
}
