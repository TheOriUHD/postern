import Foundation

/// What the app shares with its widgets, controls, intents and share extension through the App
/// Group: a small picture of the Inbox (counts and the newest conversations), actions taken in a
/// widget while the app wasn't running, and files shared into a new message.
///
/// Pure Foundation, no engine: extensions link this module alone and stay small. The app writes
/// the snapshot (PosternKit `SharedSnapshotWriter`); extensions only read it and queue actions.
public enum SharedContainer {
    /// The App Group, from the target's Info.plist (`PosternAppGroup`), so iOS (`group.app.postern`)
    /// and the Mac (`<team>.app.postern.shared`) can each use their own form.
    public static let groupId: String = {
        if let id = Bundle.main.object(forInfoDictionaryKey: "PosternAppGroup") as? String, !id.isEmpty, !id.contains("$(") { return id }
        #if os(macOS)
        return "WG7XM5NA8P.app.postern.shared"
        #else
        return "group.app.postern"
        #endif
    }()

    /// The group's folder; nil when the build has no App Group (unsigned builds, tests).
    public static var url: URL? {
        if let override = testOverride { return override }
        return FileManager.default.containerURL(forSecurityApplicationGroupIdentifier: groupId)
    }

    /// Tests point the container at a temporary folder.
    nonisolated(unsafe) public static var testOverride: URL?

    static func file(_ name: String) -> URL? {
        guard let dir = url?.appendingPathComponent("Postern", isDirectory: true) else { return nil }
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        return dir.appendingPathComponent(name)
    }

    static let encoder: JSONEncoder = {
        let e = JSONEncoder()
        e.dateEncodingStrategy = .secondsSince1970
        return e
    }()

    static let decoder: JSONDecoder = {
        let d = JSONDecoder()
        d.dateDecodingStrategy = .secondsSince1970
        return d
    }()

    /// Reads and writes one file under a file coordinator: the app and an extension may touch it at once.
    static func coordinated<T>(_ file: URL, write: Bool, _ body: (URL) throws -> T) rethrows -> T? {
        var result: T?
        var thrown: Error?
        var error: NSError?
        let c = NSFileCoordinator(filePresenter: nil)
        let run: (URL) -> Void = { u in
            do { result = try body(u) } catch { thrown = error }
        }
        if write {
            c.coordinate(writingItemAt: file, options: .forMerging, error: &error, byAccessor: run)
        } else {
            c.coordinate(readingItemAt: file, options: [], error: &error, byAccessor: run)
        }
        if let thrown { try { throw thrown }() }
        return result
    }
}

// MARK: - Snapshot

/// One conversation as a widget shows it.
public struct SharedThread: Codable, Hashable, Identifiable, Sendable {
    public var id: String
    public var subject: String
    public var senderName: String
    public var senderEmail: String
    public var snippet: String
    public var date: Date
    public var unread: Bool
    public var vip: Bool
    public var flagged: Bool
    public var mailboxIds: [String]

    public init(id: String, subject: String, senderName: String, senderEmail: String, snippet: String, date: Date,
                unread: Bool, vip: Bool, flagged: Bool, mailboxIds: [String]) {
        self.id = id
        self.subject = subject
        self.senderName = senderName
        self.senderEmail = senderEmail
        self.snippet = snippet
        self.date = date
        self.unread = unread
        self.vip = vip
        self.flagged = flagged
        self.mailboxIds = mailboxIds
    }
}

/// One mailbox (account) as a widget shows it.
public struct SharedMailbox: Codable, Hashable, Identifiable, Sendable {
    public var id: String
    public var title: String
    public var email: String
    /// Hex colour ("#2f5fe8").
    public var color: String
    public var unread: Int

    public init(id: String, title: String, email: String, color: String, unread: Int) {
        self.id = id
        self.title = title
        self.email = email
        self.color = color
        self.unread = unread
    }
}

/// The Inbox as the app last saw it.
public struct SharedSnapshot: Codable, Hashable, Sendable {
    public static let currentVersion = 1

    public var version = SharedSnapshot.currentVersion
    public var updatedAt: Date
    public var signedIn: Bool
    public var demo: Bool
    /// App Lock is on: widgets show counts, never senders or subjects.
    public var contentHidden: Bool
    public var inboxUnread: Int
    public var mailboxes: [SharedMailbox]
    /// The newest conversations in the Inbox, newest first.
    public var inbox: [SharedThread]

    public init(updatedAt: Date = Date(), signedIn: Bool, demo: Bool = false, contentHidden: Bool = false, inboxUnread: Int = 0,
                mailboxes: [SharedMailbox] = [], inbox: [SharedThread] = []) {
        self.updatedAt = updatedAt
        self.signedIn = signedIn
        self.demo = demo
        self.contentHidden = contentHidden
        self.inboxUnread = inboxUnread
        self.mailboxes = mailboxes
        self.inbox = inbox
    }

    public static let signedOut = SharedSnapshot(updatedAt: .distantPast, signedIn: false)

    /// Unread conversations in one mailbox's Inbox, or in all of them (nil).
    public func unread(mailbox: String?) -> Int {
        guard let mailbox else { return inboxUnread }
        return mailboxes.first { $0.id == mailbox }?.unread ?? 0
    }

    /// The newest conversations in one mailbox's Inbox, or in all of them (nil).
    public func threads(mailbox: String?, vipOnly: Bool = false, limit: Int = .max) -> [SharedThread] {
        var list = inbox
        if let mailbox { list = list.filter { $0.mailboxIds.contains(mailbox) } }
        if vipOnly { list = list.filter(\.vip) }
        return Array(list.prefix(limit))
    }

    /// What a queued action changes at once, before the app has sent it.
    public mutating func apply(_ action: SharedAction) {
        guard let i = inbox.firstIndex(where: { $0.id == action.threadId }) else { return }
        let wasUnread = inbox[i].unread
        func countDown() {
            guard wasUnread else { return }
            inboxUnread = max(0, inboxUnread - 1)
            for m in inbox[i].mailboxIds {
                if let j = mailboxes.firstIndex(where: { $0.id == m }) { mailboxes[j].unread = max(0, mailboxes[j].unread - 1) }
            }
        }
        switch action.kind {
        case .archive, .trash, .snooze:
            countDown()
            inbox.remove(at: i)
        case .markRead:
            countDown()
            inbox[i].unread = false
        case .markUnread:
            if !wasUnread {
                inboxUnread += 1
                for m in inbox[i].mailboxIds {
                    if let j = mailboxes.firstIndex(where: { $0.id == m }) { mailboxes[j].unread += 1 }
                }
            }
            inbox[i].unread = true
        case .flag:
            inbox[i].flagged = true
        case .unflag:
            inbox[i].flagged = false
        }
    }
}

public enum SharedSnapshotStore {
    static var file: URL? { SharedContainer.file("snapshot.json") }

    public static func read() -> SharedSnapshot {
        guard let file, let data = SharedContainer.coordinated(file, write: false, { try? Data(contentsOf: $0) }) ?? nil,
              let s = try? SharedContainer.decoder.decode(SharedSnapshot.self, from: data), s.version == SharedSnapshot.currentVersion
        else { return .signedOut }
        return s
    }

    public static func write(_ snapshot: SharedSnapshot) {
        guard let file, let data = try? SharedContainer.encoder.encode(snapshot) else { return }
        _ = SharedContainer.coordinated(file, write: true) { u in
            // Readable by the widget while the phone is locked (until first unlock): the Lock Screen
            // shows the count. The text is left out when App Lock is on.
            try? data.write(to: u, options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
        }
    }

    /// Signed out: nothing about the mail stays behind.
    public static func clear() {
        guard let file else { return }
        _ = SharedContainer.coordinated(file, write: true) { try? FileManager.default.removeItem(at: $0) }
    }

    /// Applies an action to the saved snapshot (a widget button, before the app sends it).
    public static func apply(_ action: SharedAction) {
        var s = read()
        guard s.signedIn else { return }
        s.apply(action)
        write(s)
    }
}

// MARK: - Actions from widgets

/// An action taken outside the app (a widget button), sent by the app when it next runs.
public struct SharedAction: Codable, Hashable, Identifiable, Sendable {
    public enum Kind: String, Codable, Sendable { case archive, trash, markRead, markUnread, flag, unflag, snooze }

    public var id = UUID()
    public var kind: Kind
    public var threadId: String
    /// For snooze.
    public var until: Date?
    public var createdAt = Date()

    public init(kind: Kind, threadId: String, until: Date? = nil) {
        self.kind = kind
        self.threadId = threadId
        self.until = until
    }
}

public enum SharedActionQueue {
    /// Posted (Darwin notification) when an action is queued, so a running app sends it at once.
    public static let notificationName = "app.postern.shared.actions"

    static var file: URL? { SharedContainer.file("actions.json") }

    /// Actions older than this are dropped: the mail has moved on.
    public static let maxAge: TimeInterval = 7 * 24 * 3600

    /// `notify: false` when the app puts back what it couldn't send (no wake-up loop).
    public static func append(_ action: SharedAction, notify: Bool = true) {
        guard let file else { return }
        _ = SharedContainer.coordinated(file, write: true) { u in
            var list = (try? SharedContainer.decoder.decode([SharedAction].self, from: Data(contentsOf: u))) ?? []
            list.append(action)
            if let data = try? SharedContainer.encoder.encode(list) { try? data.write(to: u, options: .atomic) }
        }
        if notify { post() }
    }

    /// Every queued action, oldest first; the queue is empty afterwards.
    public static func takeAll(now: Date = Date()) -> [SharedAction] {
        guard let file else { return [] }
        let list = SharedContainer.coordinated(file, write: true) { u -> [SharedAction] in
            let list = (try? SharedContainer.decoder.decode([SharedAction].self, from: Data(contentsOf: u))) ?? []
            try? FileManager.default.removeItem(at: u)
            return list
        } ?? []
        return list.filter { now.timeIntervalSince($0.createdAt) < maxAge }
    }

    public static func post() {
        CFNotificationCenterPostNotification(CFNotificationCenterGetDarwinNotifyCenter(), CFNotificationName(notificationName as CFString), nil, nil, true)
    }
}

// MARK: - Shared into a new message

/// Text, links and files shared into Postern from another app, waiting for the composer.
public struct PendingShare: Codable, Hashable, Identifiable, Sendable {
    public var id: String
    public var subject: String
    public var text: String
    /// File names inside the share's folder.
    public var files: [String]
    public var createdAt: Date

    public init(id: String = UUID().uuidString, subject: String = "", text: String = "", files: [String] = [], createdAt: Date = Date()) {
        self.id = id
        self.subject = subject
        self.text = text
        self.files = files
        self.createdAt = createdAt
    }
}

public enum PendingShares {
    static var root: URL? { SharedContainer.file("Shares") }

    static func folder(_ id: String) -> URL? {
        // The id names a folder: only the share's own UUID form is accepted.
        guard UUID(uuidString: id) != nil else { return nil }
        return root?.appendingPathComponent(id, isDirectory: true)
    }

    /// Saves a share with its files; returns it, or nil when there is no App Group.
    @discardableResult
    public static func save(subject: String, text: String, files: [(name: String, data: Data)]) -> PendingShare? {
        var share = PendingShare(subject: subject, text: text)
        guard let dir = folder(share.id) else { return nil }
        do {
            try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
            var used = Set<String>()
            for f in files {
                let name = uniqueName(safeName(f.name), used: &used)
                try f.data.write(to: dir.appendingPathComponent(name), options: .atomic)
                share.files.append(name)
            }
            try SharedContainer.encoder.encode(share).write(to: dir.appendingPathComponent("share.json"), options: .atomic)
            return share
        } catch {
            try? FileManager.default.removeItem(at: dir)
            return nil
        }
    }

    /// A share by id, with the files' locations.
    public static func load(_ id: String) -> (share: PendingShare, files: [URL])? {
        guard let dir = folder(id), let data = try? Data(contentsOf: dir.appendingPathComponent("share.json")),
              let share = try? SharedContainer.decoder.decode(PendingShare.self, from: data) else { return nil }
        return (share, share.files.map { dir.appendingPathComponent($0) })
    }

    /// Every waiting share, oldest first.
    public static func all() -> [PendingShare] {
        guard let root, let names = try? FileManager.default.contentsOfDirectory(atPath: root.path) else { return [] }
        return names.compactMap { load($0)?.share }.sorted { $0.createdAt < $1.createdAt }
    }

    /// Done with it (the composer has its own copies of the files by now).
    public static func remove(_ id: String) {
        guard let dir = folder(id) else { return }
        try? FileManager.default.removeItem(at: dir)
    }

    /// The last part of a name, without path tricks; "file" when nothing is left.
    public static func safeName(_ name: String) -> String {
        let last = (name as NSString).lastPathComponent.replacingOccurrences(of: ":", with: "-")
        let trimmed = last.trimmingCharacters(in: .whitespacesAndNewlines)
        if trimmed.isEmpty || trimmed == "." || trimmed == ".." { return "file" }
        // No hidden files.
        return trimmed.hasPrefix(".") ? "file" + trimmed : trimmed
    }

    static func uniqueName(_ name: String, used: inout Set<String>) -> String {
        var candidate = name
        var n = 2
        let ext = (name as NSString).pathExtension
        let base = (name as NSString).deletingPathExtension
        while used.contains(candidate) || candidate == "share.json" {
            candidate = ext.isEmpty ? "\(base) \(n)" : "\(base) \(n).\(ext)"
            n += 1
        }
        used.insert(candidate)
        return candidate
    }
}

// MARK: - Links into the app

/// postern:// links the widgets, controls, Spotlight and the share extension open.
public enum PosternLink: Equatable, Sendable {
    case compose
    case share(id: String)
    case thread(id: String)
    case search(String)
    /// A list: "inbox", "starred", … or "mailbox:<id>".
    case place(String)

    public var url: URL {
        var c = URLComponents()
        c.scheme = "postern"
        switch self {
        case .compose: c.host = "compose"
        case .share(let id): c.host = "compose"; c.queryItems = [URLQueryItem(name: "share", value: id)]
        case .thread(let id): c.host = "thread"; c.queryItems = [URLQueryItem(name: "id", value: id)]
        case .search(let q): c.host = "search"; c.queryItems = [URLQueryItem(name: "q", value: q)]
        case .place(let p): c.host = "open"; c.queryItems = [URLQueryItem(name: "place", value: p)]
        }
        return c.url!
    }

    public init?(url: URL) {
        guard url.scheme?.lowercased() == "postern", let c = URLComponents(url: url, resolvingAgainstBaseURL: false) else { return nil }
        func value(_ name: String) -> String? { c.queryItems?.first { $0.name == name }?.value }
        switch url.host()?.lowercased() {
        case "compose":
            if let id = value("share") { self = .share(id: id) } else { self = .compose }
        case "thread":
            guard let id = value("id"), !id.isEmpty else { return nil }
            self = .thread(id: id)
        case "search":
            guard let q = value("q"), !q.isEmpty else { return nil }
            self = .search(q)
        case "open":
            guard let p = value("place"), !p.isEmpty else { return nil }
            self = .place(p)
        default:
            return nil
        }
    }
}

// MARK: - Handoff

/// The activity types every Postern app understands (Info.plist NSUserActivityTypes).
public enum PosternActivity {
    /// The conversation on screen; userInfo: messageIdHeader (and hubUrl).
    public static let conversation = "app.postern.conversation"
    /// The draft being written; userInfo: draftId (and hubUrl).
    public static let draft = "app.postern.draft"

    /// Whether an activity from another device belongs to this device's Hub. A missing hubUrl
    /// (older apps) is taken as the same Hub.
    public static func sameHub(_ theirs: String?, _ mine: String?) -> Bool {
        guard let theirs, !theirs.isEmpty, let mine, !mine.isEmpty else { return true }
        func norm(_ s: String) -> String {
            var t = s.lowercased()
            while t.hasSuffix("/") { t.removeLast() }
            return t
        }
        return norm(theirs) == norm(mine)
    }
}
