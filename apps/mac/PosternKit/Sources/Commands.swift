import Foundation

/// POST /api/v1/commands: every command type the engine accepts
/// (hub/internal/mail/commands.go `applyCommand`, protocol Command union).
public enum MailCommand: Sendable, Hashable {
    /// What a coloured flag does to the due date: leave it, take it away, or set it.
    public enum Due: Sendable, Hashable {
        case keep, clear
        case at(Date)
    }

    case markRead(threadIds: [ID], read: Bool)
    case flag(threadIds: [ID], flagged: Bool)
    /// thread.flag with flagged=true and a colour (nil = keep) and/or a due date (capability "listPower").
    case flagWith(threadIds: [ID], color: Int?, due: Due)
    /// The row colour in the mail list (capability "threadColor"); nil takes it off.
    case color(threadIds: [ID], color: Int?)
    /// "This is safe" on a conversation marked risky ("scamCheck"); safe: false takes it back.
    case markSafe(threadIds: [ID], safe: Bool)
    case archive(threadIds: [ID])
    case moveToInbox(threadIds: [ID])
    case trash(threadIds: [ID])
    case spam(threadIds: [ID], spam: Bool)
    /// Permanent; every message must already be in Trash or Spam.
    case delete(threadIds: [ID])
    case move(threadIds: [ID], folderId: ID)
    case tag(threadIds: [ID], tagId: ID, add: Bool)
    /// nil clears the snooze.
    case snooze(threadIds: [ID], until: Date?)
    case pin(threadIds: [ID], pinned: Bool)
    case mute(threadIds: [ID], muted: Bool)
    /// "Notify me about replies" (a control command like mute).
    case notifyReplies(threadIds: [ID], notifyReplies: Bool)
    /// Moves to Spam and reports (Microsoft: to Microsoft; elsewhere forwarded to
    /// AccountSettings.phishingReportAddress when set). data: {reported, forwarded}.
    case reportPhishing(threadIds: [ID])
    /// nil clears the reminder.
    case followUp(threadIds: [ID], at: Date?)
    case messageMarkRead(messageIds: [ID], read: Bool)
    case messageFlag(messageIds: [ID], flagged: Bool)
    case messageTrash(messageIds: [ID])
    case messageArchive(messageIds: [ID])
    case messageMoveToInbox(messageIds: [ID])
    case messageMove(messageIds: [ID], folderId: ID)
    case messageSpam(messageIds: [ID], spam: Bool)
    /// Permanently deletes everything in Trash or Spam ("trash" / "spam"), of one mailbox (or
    /// several, comma separated) or of all. Not undoable; data = {count}.
    case viewEmpty(view: String, mailbox: ID?)
    case folderMarkAllRead(folderId: ID)
    /// Every unread message of a list as GET /threads shows it (capability "viewMarkAllRead").
    case viewMarkAllRead(view: String, split: String?, space: ID?, mailbox: String?)
    case senderVIP(email: String, vip: Bool)
    case senderBlock(email: String, blocked: Bool)
    /// `email` may be a domain key ("@example.com").
    case senderAllowImages(email: String, allow: Bool)
    /// decision: "allow" or "block".
    case senderScreen(email: String, decision: String)
    case unsubscribe(threadId: ID)
    /// response: accepted, tentative or declined. comment: a note to the organizer. sendResponse
    /// false: record the answer (and update the calendar) without telling the organizer.
    case inviteRespond(messageId: ID, response: String, comment: String? = nil, sendResponse: Bool? = nil)
    /// Proposes a new time; answers tentative unless `response` says declined.
    case invitePropose(messageId: ID, start: Date, end: Date, comment: String? = nil, response: String? = nil)
    /// A cancelled invite: removes the event from the mailbox's provider calendar.
    case inviteRemoveEvent(messageId: ID)
    /// Takes an earlier command back (capability "commandRestore"): the Hub puts every message
    /// back where it was. `before` is what its conversations looked like, shown while it is on
    /// its way; `read`: the command changed the read state.
    case restore(commandId: String, before: [ThreadSummary], read: Bool)

    /// Commands the Hub can take back exactly.
    public var isRestorable: Bool {
        switch self {
        case .archive, .moveToInbox, .trash, .spam, .reportPhishing, .move, .markRead, .messageArchive, .messageMoveToInbox,
             .messageTrash, .messageSpam, .messageMove, .messageMarkRead, .mute(_, true): true
        default: false
        }
    }

    public var threadIds: [ID] {
        switch self {
        case .markRead(let t, _), .flag(let t, _), .flagWith(let t, _, _), .color(let t, _), .markSafe(let t, _), .archive(let t), .moveToInbox(let t), .trash(let t), .spam(let t, _), .delete(let t),
             .move(let t, _), .tag(let t, _, _), .snooze(let t, _), .pin(let t, _), .mute(let t, _), .followUp(let t, _),
             .notifyReplies(let t, _), .reportPhishing(let t):
            return t
        case .restore(_, let before, _): return before.map(\.id)
        case .unsubscribe(let t): return [t]
        default: return []
        }
    }

    public var type: String {
        switch self {
        case .markRead: "thread.markRead"
        case .flag, .flagWith: "thread.flag"
        case .color: "thread.color"
        case .markSafe: "thread.markSafe"
        case .archive: "thread.archive"
        case .moveToInbox: "thread.moveToInbox"
        case .trash: "thread.trash"
        case .spam: "thread.spam"
        case .delete: "thread.delete"
        case .move: "thread.move"
        case .tag: "thread.tag"
        case .snooze: "thread.snooze"
        case .pin: "thread.pin"
        case .mute: "thread.mute"
        case .notifyReplies: "thread.notifyReplies"
        case .reportPhishing: "thread.reportPhishing"
        case .followUp: "thread.followUp"
        case .messageMarkRead: "message.markRead"
        case .messageFlag: "message.flag"
        case .messageTrash: "message.trash"
        case .messageArchive: "message.archive"
        case .messageMoveToInbox: "message.moveToInbox"
        case .messageMove: "message.move"
        case .messageSpam: "message.spam"
        case .viewEmpty: "view.empty"
        case .folderMarkAllRead: "folder.markAllRead"
        case .viewMarkAllRead: "view.markAllRead"
        case .senderVIP: "sender.vip"
        case .senderBlock: "sender.block"
        case .senderAllowImages: "sender.allowImages"
        case .senderScreen: "sender.screen"
        case .unsubscribe: "thread.unsubscribe"
        case .inviteRespond: "invite.respond"
        case .invitePropose: "invite.propose"
        case .inviteRemoveEvent: "invite.removeEvent"
        case .restore: "command.restore"
        }
    }

    /// The JSON object for the batch, with a client-generated id (retries are idempotent).
    public func json(id: String) -> [String: JSONValue] {
        var o: [String: JSONValue] = ["id": .string(id), "type": .string(type)]
        func ids(_ key: String, _ v: [ID]) { o[key] = .array(v.map(JSONValue.string)) }
        func date(_ key: String, _ d: Date?) { o[key] = d.map { .string(APIJSON.formatDate($0)) } ?? .null }
        switch self {
        case .markRead(let t, let read): ids("threadIds", t); o["read"] = .bool(read)
        case .flag(let t, let flagged): ids("threadIds", t); o["flagged"] = .bool(flagged)
        case .flagWith(let t, let color, let due):
            ids("threadIds", t)
            o["flagged"] = .bool(true)
            if let color { o["color"] = .number(Double(FlagColors.clamp(color))) }
            switch due {
            case .keep: break
            case .clear: o["dueAt"] = .null
            case .at(let d): o["dueAt"] = .string(APIJSON.formatDate(d))
            }
        case .archive(let t), .moveToInbox(let t), .trash(let t), .delete(let t), .reportPhishing(let t): ids("threadIds", t)
        case .color(let t, let color): ids("threadIds", t); o["color"] = color.map { .number(Double(FlagColors.clamp($0))) } ?? .null
        case .spam(let t, let spam): ids("threadIds", t); o["spam"] = .bool(spam)
        case .markSafe(let t, let safe): ids("threadIds", t); o["safe"] = .bool(safe)
        case .move(let t, let f): ids("threadIds", t); o["folderId"] = .string(f)
        case .tag(let t, let tag, let add): ids("threadIds", t); o["tagId"] = .string(tag); o["add"] = .bool(add)
        case .snooze(let t, let until): ids("threadIds", t); date("until", until)
        case .pin(let t, let pinned): ids("threadIds", t); o["pinned"] = .bool(pinned)
        case .mute(let t, let muted): ids("threadIds", t); o["muted"] = .bool(muted)
        case .notifyReplies(let t, let on): ids("threadIds", t); o["notifyReplies"] = .bool(on)
        case .followUp(let t, let at): ids("threadIds", t); date("at", at)
        case .messageMarkRead(let m, let read): ids("messageIds", m); o["read"] = .bool(read)
        case .messageFlag(let m, let flagged): ids("messageIds", m); o["flagged"] = .bool(flagged)
        case .messageTrash(let m), .messageArchive(let m), .messageMoveToInbox(let m): ids("messageIds", m)
        case .messageMove(let m, let f): ids("messageIds", m); o["folderId"] = .string(f)
        case .messageSpam(let m, let spam): ids("messageIds", m); o["spam"] = .bool(spam)
        case .viewEmpty(let view, let mailbox):
            o["view"] = .string(view)
            if let mailbox { o["mailbox"] = .string(mailbox) }
        case .folderMarkAllRead(let f): o["folderId"] = .string(f)
        case .viewMarkAllRead(let v, let split, let space, let mailbox):
            o["view"] = .string(v)
            if let split { o["split"] = .string(split) }
            if let space { o["space"] = .string(space) }
            if let mailbox { o["mailbox"] = .string(mailbox) }
        case .senderVIP(let e, let vip): o["email"] = .string(e); o["vip"] = .bool(vip)
        case .senderBlock(let e, let blocked): o["email"] = .string(e); o["blocked"] = .bool(blocked)
        case .senderAllowImages(let e, let allow): o["email"] = .string(e); o["allow"] = .bool(allow)
        case .senderScreen(let e, let d): o["email"] = .string(e); o["decision"] = .string(d)
        case .unsubscribe(let t): o["threadId"] = .string(t)
        case let .inviteRespond(m, r, comment, sendResponse):
            o["messageId"] = .string(m)
            o["response"] = .string(r)
            if let comment, !comment.isEmpty { o["comment"] = .string(comment) }
            if let sendResponse { o["sendResponse"] = .bool(sendResponse) }
        case let .invitePropose(m, start, end, comment, response):
            o["messageId"] = .string(m)
            o["start"] = .string(APIJSON.formatDate(start))
            o["end"] = .string(APIJSON.formatDate(end))
            if let comment, !comment.isEmpty { o["comment"] = .string(comment) }
            if let response { o["response"] = .string(response) }
        case .inviteRemoveEvent(let m): o["messageId"] = .string(m)
        case .restore(let c, _, _): o["commandId"] = .string(c)
        }
        return o
    }

    /// Commands whose effect on the list is shown before the engine answers.
    public var removesFromInbox: Bool {
        switch self {
        case .archive, .trash, .spam(_, true), .delete, .move, .snooze(_, .some), .mute(_, true), .reportPhishing,
             .messageArchive, .messageTrash, .messageMove, .messageSpam(_, true): true
        default: false
        }
    }
}

/// Folder roles by id and by mailbox, for working out where a thread goes.
public struct FolderIndex: Sendable {
    let byId: [ID: Folder]

    public init(_ folders: [Folder]) {
        byId = Dictionary(folders.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
    }

    public func role(_ id: ID) -> FolderRole? { byId[id]?.role }

    func folders(_ mailboxIds: [ID], role: FolderRole) -> [ID] {
        byId.values.filter { mailboxIds.contains($0.mailboxId) && $0.role == role }.map(\.id).sorted()
    }

    func without(_ ids: [ID], roles: Set<FolderRole>) -> [ID] {
        ids.filter { id in role(id).map { !roles.contains($0) } ?? true }
    }

    func isIn(_ t: ThreadSummary, _ role: FolderRole) -> Bool {
        t.folderIds.contains { self.role($0) == role }
    }
}

/// What a command does to a thread summary right away (packages/core outbox.ts
/// `applyOptimistic`). The change feed brings the server's version shortly after.
public enum Optimistic {
    /// nil when the thread is gone for good (delete).
    public static func apply(_ cmd: MailCommand, to t: ThreadSummary, folders: FolderIndex) -> ThreadSummary? {
        guard cmd.threadIds.contains(t.id) else { return t }
        var t = t
        func uniq(_ a: [ID]) -> [ID] { var seen = Set<ID>(); return a.filter { seen.insert($0).inserted } }
        switch cmd {
        case .restore(_, let before, let read):
            if let was = before.first(where: { $0.id == t.id }) {
                t.inInbox = was.inInbox
                t.folderIds = was.folderIds
                t.pinned = was.pinned
                t.screened = was.screened
                if read { t.unreadCount = was.unreadCount }
            }
        case .markRead(_, let read): t.unreadCount = read ? 0 : max(1, t.unreadCount)
        case .flag(_, let f):
            t.flagged = f
            // Unflagging takes the colour and the due date with it.
            if !f {
                t.flagColor = nil
                t.flagDueAt = nil
            }
        case .flagWith(_, let color, let due):
            t.flagged = true
            if let color { t.flagColor = FlagColors.clamp(color) }
            switch due {
            case .keep: break
            case .clear: t.flagDueAt = nil
            case .at(let d): t.flagDueAt = d
            }
        case .color(_, let color): t.color = color.map(FlagColors.clamp)
        // Taking it back needs the level it had: MailStore keeps it.
        case .markSafe(_, let safe): if safe { t.risk = nil }
        case .archive:
            t.inInbox = false
            t.folderIds = uniq(folders.without(t.folderIds, roles: [.inbox]) + folders.folders(t.mailboxIds, role: .archive))
        case .moveToInbox:
            t.inInbox = true
            t.folderIds = uniq(folders.without(t.folderIds, roles: [.trash, .spam, .archive]) + folders.folders(t.mailboxIds, role: .inbox))
        case .trash:
            t.inInbox = false
            t.pinned = false
            t.folderIds = folders.folders(t.mailboxIds, role: .trash)
        case .notifyReplies(_, let on): t.notifyReplies = on
        case .reportPhishing:
            t.inInbox = false
            t.pinned = false
            t.folderIds = folders.folders(t.mailboxIds, role: .spam)
        case .spam(_, let spam):
            if spam {
                t.inInbox = false
                t.pinned = false
                t.folderIds = folders.folders(t.mailboxIds, role: .spam)
            } else {
                t.inInbox = true
                t.folderIds = uniq(folders.without(t.folderIds, roles: [.spam]) + folders.folders(t.mailboxIds, role: .inbox))
            }
        case .delete: return nil
        case .move(_, let folderId):
            guard let target = folders.byId[folderId] else { return t }
            if !t.mailboxIds.contains(target.mailboxId) {
                // To another mailbox: copied there, the original goes to its trash.
                t.inInbox = false
                t.pinned = false
                t.folderIds = folders.folders(t.mailboxIds, role: .trash)
                return t
            }
            let kept = t.folderIds.filter { folders.byId[$0].map { $0.mailboxId != target.mailboxId } ?? false }
            t.folderIds = uniq(kept + [folderId])
            t.inInbox = target.role == .inbox
        case .tag(_, let tag, let add):
            if add { if !t.tagIds.contains(tag) { t.tagIds.append(tag) } } else { t.tagIds.removeAll { $0 == tag } }
        case .snooze(_, let until):
            t.snoozedUntil = until
            if until == nil { t.inInbox = true }
        case .pin(_, let p): t.pinned = p
        case .mute(_, let m):
            t.muted = m
            if m { t.inInbox = false }
        case .followUp(_, let at): t.followUpAt = at
        case .unsubscribe: break
        default: break
        }
        return t
    }
}

/// The commands that undo a command, worked out from the threads as they were before it
/// (packages/core outbox.ts `inverseOf`). nil: cannot be undone.
public enum Inverse {
    public static func of(_ cmd: MailCommand, before: [ThreadSummary], folders: FolderIndex) -> [MailCommand]? {
        let threads = before.filter { cmd.threadIds.contains($0.id) }
        func ids(_ ts: [ThreadSummary]) -> [ID] { ts.map(\.id) }
        func nonEmpty(_ cs: [MailCommand]) -> [MailCommand] { cs.filter { $0.threadIds.isEmpty == false || !$0.isThreadCommand } }
        func restoreLocation(_ ts: [ThreadSummary], ignore: Set<FolderRole>) -> [MailCommand] {
            var out: [MailCommand] = []
            let inbox = ts.filter(\.inInbox)
            if !inbox.isEmpty { out.append(.moveToInbox(threadIds: ids(inbox))) }
            let skip = ignore.union([.inbox, .all, .starred, .important, .drafts, .sent])
            var groups: [(ID, [ThreadSummary])] = []
            for t in ts where !t.inInbox {
                let key: ID
                if folders.isIn(t, .trash), !ignore.contains(.trash) { key = "#trash" }
                else if folders.isIn(t, .spam), !ignore.contains(.spam) { key = "#spam" }
                else { key = folders.without(t.folderIds, roles: skip.union([.trash, .spam])).first ?? "" }
                if let i = groups.firstIndex(where: { $0.0 == key }) { groups[i].1.append(t) } else { groups.append((key, [t])) }
            }
            for (key, group) in groups {
                switch key {
                case "#trash": out.append(.trash(threadIds: ids(group)))
                case "#spam": out.append(.spam(threadIds: ids(group), spam: true))
                case "": out.append(.archive(threadIds: ids(group)))
                default:
                    if folders.role(key) == .archive { out.append(.archive(threadIds: ids(group))) }
                    else { out.append(.move(threadIds: ids(group), folderId: key)) }
                }
            }
            return out
        }
        func restoreFlags(_ ts: [ThreadSummary]) -> [MailCommand] {
            var out: [MailCommand] = []
            var groups: [(key: String, threads: [ThreadSummary])] = []
            for t in ts {
                let key = t.flagged ? "1|\(t.flagColor ?? 0)|\(t.flagDueAt?.timeIntervalSince1970 ?? -1)" : "0"
                if let i = groups.firstIndex(where: { $0.key == key }) { groups[i].threads.append(t) } else { groups.append((key, [t])) }
            }
            for g in groups {
                let t = g.threads[0]
                if !t.flagged { out.append(.flag(threadIds: ids(g.threads), flagged: false)) }
                else { out.append(.flagWith(threadIds: ids(g.threads), color: t.flagColor ?? 0, due: t.flagDueAt.map { .at($0) } ?? .clear)) }
            }
            return out
        }
        func grouped<K: Hashable>(_ key: (ThreadSummary) -> K) -> [(K, [ThreadSummary])] {
            var out: [(K, [ThreadSummary])] = []
            for t in threads {
                let k = key(t)
                if let i = out.firstIndex(where: { $0.0 == k }) { out[i].1.append(t) } else { out.append((k, [t])) }
            }
            return out
        }

        switch cmd {
        case .markRead(_, let read):
            return nonEmpty([.markRead(threadIds: ids(threads.filter { ($0.unreadCount == 0) != read }), read: !read)])
        case .flag(_, let f):
            // Unflagging a coloured flag or one with a due date: put back exactly what it was.
            let rich = f ? [] : threads.filter { $0.flagged && ($0.flagColor != nil || $0.flagDueAt != nil) }
            let plain = threads.filter { $0.flagged != f && !rich.contains($0) }
            return nonEmpty([.flag(threadIds: ids(plain), flagged: !f)]) + restoreFlags(rich)
        case .flagWith:
            // Each conversation gets back exactly what it had.
            return restoreFlags(threads)
        case .color(_, let color):
            return grouped(\.color).filter { $0.0 != color }.map { .color(threadIds: ids($0.1), color: $0.0) }
        case .markSafe(_, let safe):
            return nonEmpty([.markSafe(threadIds: ids(threads.filter { ($0.risk != nil) == safe }), safe: !safe)])
        case .archive:
            return nonEmpty([.moveToInbox(threadIds: ids(threads.filter(\.inInbox)))])
        case .moveToInbox:
            return restoreLocation(threads.filter { !$0.inInbox }, ignore: [.inbox])
        case .trash:
            return restoreLocation(threads, ignore: [.trash])
        case .spam(let t, let spam):
            return spam ? restoreLocation(threads, ignore: [.spam]) : [.spam(threadIds: t, spam: true)]
        case .move:
            return restoreLocation(threads, ignore: [])
        case .tag(_, let tag, let add):
            return nonEmpty([.tag(threadIds: ids(threads.filter { $0.tagIds.contains(tag) != add }), tagId: tag, add: !add)])
        case .snooze(_, let until):
            return grouped(\.snoozedUntil).filter { $0.0 != until }.map { .snooze(threadIds: ids($0.1), until: $0.0) }
        case .pin(_, let p):
            return nonEmpty([.pin(threadIds: ids(threads.filter { $0.pinned != p }), pinned: !p)])
        case .mute(_, let m):
            var out = nonEmpty([.mute(threadIds: ids(threads.filter { $0.muted != m }), muted: !m)])
            // Mute also archives: bring back what was in the Inbox.
            if m { out += nonEmpty([.moveToInbox(threadIds: ids(threads.filter(\.inInbox)))]) }
            return out
        case .notifyReplies(_, let on):
            return nonEmpty([.notifyReplies(threadIds: ids(threads.filter { $0.notifyReplies != on }), notifyReplies: !on)])
        case .reportPhishing(let t):
            // The report itself can't be taken back; the move to Spam can (as web does).
            return [.spam(threadIds: t, spam: false)]
        case .followUp(_, let at):
            return grouped(\.followUpAt).filter { $0.0 != at }.map { .followUp(threadIds: ids($0.1), at: $0.0) }
        case .senderVIP(let e, let v): return [.senderVIP(email: e, vip: !v)]
        case .senderBlock(let e, let b): return [.senderBlock(email: e, blocked: !b)]
        case .senderAllowImages(let e, let a): return [.senderAllowImages(email: e, allow: !a)]
        case .senderScreen(let e, let d):
            guard d == "block" else { return nil }
            // Screening out blocks the sender and moves their mail to Spam: undo lets them in,
            // unblocks them and brings that mail back (as web and Windows do).
            let theirs = before.filter { t in
                (t.screened || t.inInbox) && t.participants.contains { $0.email.caseInsensitiveCompare(e) == .orderedSame }
            }
            return [.senderScreen(email: e, decision: "allow"), .senderBlock(email: e, blocked: false)]
                + nonEmpty([.spam(threadIds: ids(theirs), spam: false)])
        case .messageMarkRead(let m, let read): return [.messageMarkRead(messageIds: m, read: !read)]
        case .messageFlag(let m, let f): return [.messageFlag(messageIds: m, flagged: !f)]
        case .messageArchive(let m): return [.messageMoveToInbox(messageIds: m)]
        case .messageSpam(let m, let spam): return [.messageSpam(messageIds: m, spam: !spam)]
        case .delete, .messageTrash, .messageMoveToInbox, .messageMove, .viewEmpty, .folderMarkAllRead, .viewMarkAllRead, .unsubscribe, .inviteRespond, .invitePropose, .inviteRemoveEvent, .restore:
            return nil
        }
    }
}

extension MailCommand {
    public var isThreadCommand: Bool {
        switch self {
        case .markRead, .flag, .flagWith, .color, .markSafe, .archive, .moveToInbox, .trash, .spam, .delete, .move, .tag, .snooze, .pin, .mute, .followUp, .notifyReplies, .reportPhishing: true
        default: false
        }
    }
}

/// "Mark all as read" for a list (web listModel.ts `markAllReadPlan`): a folder is one folder
/// command (every Hub knows it); any other list, the unified Inbox included, is one view command
/// where the Hub lists "viewMarkAllRead", and an older Hub reads the Inbox folder by folder.
/// nil: not offered (search, Sent, Drafts, Scheduled).
public enum MarkAllRead {
    public static func commands(for q: ThreadQuery, viewCommand: Bool, inboxFolders: [Folder], spaceMailboxIds: [ID]?) -> [MailCommand]? {
        if q.view.hasPrefix("folder:") { return [.folderMarkAllRead(folderId: String(q.view.dropFirst(7)))] }
        if ["search", "sent", "drafts", "scheduled"].contains(q.view) { return nil }
        if viewCommand { return [.viewMarkAllRead(view: q.view, split: q.split, space: q.space, mailbox: q.mailbox)] }
        guard q.view == "inbox", q.split == nil else { return nil }
        let only = q.mailbox.map { Set($0.split(separator: ",").map(String.init)) }
        let space = spaceMailboxIds.map(Set.init)
        let ids = inboxFolders.filter { (only?.contains($0.mailboxId) ?? true) && (space?.contains($0.mailboxId) ?? true) }.map(\.id)
        return ids.isEmpty ? nil : ids.map { .folderMarkAllRead(folderId: $0) }
    }
}

public extension MailCommand {
    /// The undo of a "mark all as read": what the Hub answers it read, unread again (in pieces,
    /// since it can be thousands of messages).
    static func unreadAgain(_ result: CommandBatchResult) -> [MailCommand] {
        let ids: [ID] = result.results.flatMap { r -> [ID] in
            guard r.ok, case .object(let o)? = r.data, case .array(let a)? = o["messageIds"] else { return [] }
            return a.compactMap { if case .string(let s) = $0 { s } else { nil } }
        }
        return stride(from: 0, to: ids.count, by: 500).map {
            .messageMarkRead(messageIds: Array(ids[$0..<min($0 + 500, ids.count)]), read: false)
        }
    }
}
