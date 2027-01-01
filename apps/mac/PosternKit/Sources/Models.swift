import Foundation

// Swift mirrors of packages/protocol/src/index.ts (the single source of truth) as the Go
// handlers encode them (hub/internal/mail/types.go, hub/internal/mail/mailapi/types.go).
// Only the fields this app reads are decoded; unknown fields are ignored, as the protocol
// asks. Arrays the Go side may send as null decode as empty arrays.

public typealias ID = String

// MARK: - Common

public struct Address: Codable, Sendable, Hashable {
    public var name: String?
    public var email: String

    public init(name: String? = nil, email: String) {
        self.name = name
        self.email = email
    }

    enum CodingKeys: String, CodingKey { case name, email }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        let n = try c.decodeIfPresent(String.self, forKey: .name)
        name = (n?.isEmpty ?? true) ? nil : n
        email = try c.string(.email)
    }

    /// The name when there is one, else the address; "Unknown sender" for a message that says
    /// neither.
    public var displayName: String {
        if let name, !name.trimmingCharacters(in: .whitespaces).isEmpty { return name }
        return email.isEmpty ? String(localized: "Unknown sender") : email
    }
}

/// Error body of every non-2xx answer: {"error": {code, message, details?}}.
public struct APIErrorBody: Decodable, Sendable {
    public struct Inner: Decodable, Sendable {
        public var code: String
        public var message: String
        /// The Hub wrote `message` for the person, in their language.
        public var userText: Bool?
    }
    public var error: Inner
}

// MARK: - Hub, user, device

public struct HubInfo: Decodable, Sendable, Hashable {
    public var name: String
    public var version: String
    public var apiVersion: Int
    public var capabilities: [String]
    public var setupRequired: Bool
    public var publicUrl: String?
    /// "hub" from a Hub, "engine" from a device engine.
    public var mode: String?
    public var hubUrl: String?
    public var engineVersion: String?
    public var hubOnline: Bool?
    public var pendingChanges: Int?
    /// Largest file, and the most all files of one message may add up to (nil: an older Hub, 25 MB).
    public var maxUploadBytes: Int64?

    enum CodingKeys: String, CodingKey {
        case name, version, apiVersion, capabilities, setupRequired, publicUrl, mode, hubUrl, engineVersion, hubOnline, pendingChanges, maxUploadBytes
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = try c.string(.name)
        version = try c.string(.version)
        apiVersion = try c.int(.apiVersion)
        capabilities = try c.list(.capabilities)
        setupRequired = try c.bool(.setupRequired)
        publicUrl = try c.decodeIfPresent(String.self, forKey: .publicUrl)
        mode = try c.decodeIfPresent(String.self, forKey: .mode)
        hubUrl = try c.decodeIfPresent(String.self, forKey: .hubUrl)
        engineVersion = try c.decodeIfPresent(String.self, forKey: .engineVersion)
        hubOnline = try c.decodeIfPresent(Bool.self, forKey: .hubOnline)
        pendingChanges = try c.decodeIfPresent(Int.self, forKey: .pendingChanges)
        maxUploadBytes = (try? c.decodeIfPresent(Int64.self, forKey: .maxUploadBytes)) ?? nil
    }

    public func has(_ capability: String) -> Bool { capabilities.contains(capability) }

    /// The upload limit, with the protocol's default for Hubs that don't say.
    public var uploadLimit: Int64 { maxUploadBytes.flatMap { $0 > 0 ? $0 : nil } ?? 25 * 1024 * 1024 }
}

public struct User: Decodable, Sendable, Hashable {
    public var id: ID
    public var email: String
    public var name: String
    public var role: String
}

public struct Device: Decodable, Sendable, Hashable {
    public var id: ID
    public var name: String
    public var client: String
    public var platform: String?
    public var current: Bool?
}

/// Result of every successful sign-in; native apps get `token` (and `edgeHeaders` behind a gateway).
public struct AuthResult: Decodable, Sendable {
    public var user: User
    public var device: Device
    public var token: String?
    public var edgeHeaders: [String: String]?
    /// Zero-access: the account key sealed to the device key this sign-in sent (base64).
    public var sealedAccountKey: String?
}

// MARK: - Settings

/// The subset of protocol AccountSettings this app follows. Missing keys take the
/// protocol's DEFAULT_ACCOUNT_SETTINGS values.
public struct AccountSettings: Decodable, Sendable, Hashable {
    public enum MarkReadOnOpen: String, Sendable { case immediately, delay, never }
    public enum DefaultReply: String, Sendable { case reply, replyAll }
    public enum AfterArchive: String, Sendable { case next, previous, list }

    public var markReadOnOpen: MarkReadOnOpen
    public var conversationView: Bool
    public var splitInbox: Bool
    public var screener: Bool
    public var remoteImages: String
    public var accent: String
    /// Seconds a sent message waits in the outbox so it can be called back (0, 5, 10, 20, 30).
    public var undoSendSeconds: Int = 10
    public var defaultReply: DefaultReply = .reply
    public var afterArchive: AfterArchive = .next
    /// "comfortable" or "compact".
    public var density: String = "comfortable"
    /// "system", "light" or "dark".
    public var theme: String = "system"
    /// "system", "12h" or "24h".
    public var timeFormat: String = "system"
    /// "system", "en", "de" or another BCP 47 tag: the app language for all devices.
    public var language: String = "system"
    /// "default" (Gmail's keys), "outlook" (Outlook's) or "off".
    public var shortcuts: String = "default"
    /// Swipe actions on list rows: archive, trash, read, flag, snooze, none.
    public var swipeLeft: String = "archive"
    public var swipeRight: String = "read"
    /// Long (full) swipes: an action, or "same" (the short swipe's; `LongSwipe.resolve`).
    public var swipeLeftLong: String = LongSwipe.same
    public var swipeRightLong: String = LongSwipe.same
    /// List order. Pinned conversations stay on top of the Inbox in every order.
    public var sortBy: ListSort = .date
    public var sortOrder: ListOrder = .desc
    /// "Today / Yesterday / This Week…" headers in lists sorted by date.
    public var dateGroups: Bool = true
    /// Lines of preview text under the subject, 0–3 (compact density shows at most 1).
    public var previewLines: Int = 2
    /// Sender pictures (or initials) in lists.
    public var showAvatars: Bool = true
    /// The times the snooze presets use.
    public var snoozeTimes: SnoozeTimes = .defaults
    /// The user's own keys for shortcut actions ("thread.archive" → "y"; "" = removed).
    public var customShortcuts: [String: String] = [:]
    /// "mod+enter" (⌘↩ sends) or "enter" (↩ sends, ⇧↩ starts a new line).
    public var sendShortcut: String = "mod+enter"
    /// Remove tracking parameters from links (the engine does it for HTML; apps for what they linkify).
    public var stripLinkTracking: Bool = true
    /// Compose: mark recipients outside the sending identity's organisation.
    public var warnExternalRecipients: Bool = false
    /// Compose: ask "Send this message?" before every send.
    public var confirmBeforeSend: Bool = false
    /// Replies and forwards show a "Send and archive" button.
    public var sendAndArchive: Bool = false
    /// "ask" or "never": how read-receipt requests are answered (never automatically).
    public var readReceipts: String = "ask"
    /// New messages start with "Request read receipt" on.
    public var requestReadReceipts: Bool = false
    /// "No reply yet" suggestions in the Inbox.
    public var nudges: Bool = true
    /// "right", "bottom" or "off": where an open conversation appears.
    public var readingPane: String = "right"
    public var aiEnabled: Bool = false
    public var aiScreening: AiScreening = .off
    /// The mail list as rows or as a table with columns ("listColumns").
    public var listLayout: ListLayout = .rows
    /// The table's columns, in order (Subject is always among them).
    public var listColumns: [ListColumn] = ListColumn.standard

    public static let defaults = AccountSettings(markReadOnOpen: .immediately, conversationView: true, splitInbox: false, screener: false, remoteImages: "known", accent: "#3b6cf6")

    public init(markReadOnOpen: MarkReadOnOpen, conversationView: Bool, splitInbox: Bool, screener: Bool, remoteImages: String, accent: String) {
        self.markReadOnOpen = markReadOnOpen
        self.conversationView = conversationView
        self.splitInbox = splitInbox
        self.screener = screener
        self.remoteImages = remoteImages
        self.accent = accent
    }

    enum CodingKeys: String, CodingKey {
        case readingPane, aiEnabled, aiScreening, listLayout, listColumns
        case markReadOnOpen, conversationView, splitInbox, screener, remoteImages, accent
        case undoSendSeconds, defaultReply, afterArchive, density, theme, timeFormat, language, shortcuts, swipeLeft, swipeRight, customShortcuts, sendShortcut
        case stripLinkTracking, warnExternalRecipients, confirmBeforeSend
        case swipeLeftLong, swipeRightLong, sortBy, sortOrder, dateGroups, previewLines, showAvatars, snoozeTimes
        case sendAndArchive, readReceipts, requestReadReceipts, nudges
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        let d = AccountSettings.defaults
        markReadOnOpen = try c.lenient(.markReadOnOpen, fallback: d.markReadOnOpen)
        conversationView = try c.decodeIfPresent(Bool.self, forKey: .conversationView) ?? d.conversationView
        splitInbox = try c.decodeIfPresent(Bool.self, forKey: .splitInbox) ?? d.splitInbox
        screener = try c.decodeIfPresent(Bool.self, forKey: .screener) ?? d.screener
        remoteImages = try c.decodeIfPresent(String.self, forKey: .remoteImages) ?? d.remoteImages
        accent = try c.decodeIfPresent(String.self, forKey: .accent) ?? d.accent
        undoSendSeconds = (try? c.decodeIfPresent(Int.self, forKey: .undoSendSeconds)) ?? nil ?? d.undoSendSeconds
        defaultReply = try c.lenient(.defaultReply, fallback: d.defaultReply)
        afterArchive = try c.lenient(.afterArchive, fallback: d.afterArchive)
        density = (try? c.decodeIfPresent(String.self, forKey: .density)) ?? nil ?? d.density
        theme = (try? c.decodeIfPresent(String.self, forKey: .theme)) ?? nil ?? d.theme
        timeFormat = (try? c.decodeIfPresent(String.self, forKey: .timeFormat)) ?? nil ?? d.timeFormat
        language = (try? c.decodeIfPresent(String.self, forKey: .language)) ?? nil ?? d.language
        shortcuts = (try? c.decodeIfPresent(String.self, forKey: .shortcuts)) ?? nil ?? d.shortcuts
        swipeLeft = (try? c.decodeIfPresent(String.self, forKey: .swipeLeft)) ?? nil ?? d.swipeLeft
        swipeRight = (try? c.decodeIfPresent(String.self, forKey: .swipeRight)) ?? nil ?? d.swipeRight
        customShortcuts = (try? c.decodeIfPresent([String: String].self, forKey: .customShortcuts)) ?? nil ?? [:]
        sendShortcut = (try? c.decodeIfPresent(String.self, forKey: .sendShortcut)) ?? nil ?? d.sendShortcut
        stripLinkTracking = (try? c.decodeIfPresent(Bool.self, forKey: .stripLinkTracking)) ?? nil ?? d.stripLinkTracking
        warnExternalRecipients = (try? c.decodeIfPresent(Bool.self, forKey: .warnExternalRecipients)) ?? nil ?? d.warnExternalRecipients
        confirmBeforeSend = (try? c.decodeIfPresent(Bool.self, forKey: .confirmBeforeSend)) ?? nil ?? d.confirmBeforeSend
        swipeLeftLong = (try? c.decodeIfPresent(String.self, forKey: .swipeLeftLong)) ?? nil ?? d.swipeLeftLong
        swipeRightLong = (try? c.decodeIfPresent(String.self, forKey: .swipeRightLong)) ?? nil ?? d.swipeRightLong
        sortBy = (try? c.lenient(.sortBy, fallback: d.sortBy)) ?? d.sortBy
        sortOrder = (try? c.lenient(.sortOrder, fallback: d.sortOrder)) ?? d.sortOrder
        dateGroups = (try? c.decodeIfPresent(Bool.self, forKey: .dateGroups)) ?? nil ?? d.dateGroups
        previewLines = min(3, max(0, (try? c.decodeIfPresent(Int.self, forKey: .previewLines)) ?? nil ?? d.previewLines))
        showAvatars = (try? c.decodeIfPresent(Bool.self, forKey: .showAvatars)) ?? nil ?? d.showAvatars
        snoozeTimes = (try? c.decodeIfPresent(SnoozeTimes.self, forKey: .snoozeTimes)) ?? nil ?? d.snoozeTimes
        sendAndArchive = (try? c.decodeIfPresent(Bool.self, forKey: .sendAndArchive)) ?? nil ?? d.sendAndArchive
        readReceipts = (try? c.decodeIfPresent(String.self, forKey: .readReceipts)) ?? nil ?? d.readReceipts
        requestReadReceipts = (try? c.decodeIfPresent(Bool.self, forKey: .requestReadReceipts)) ?? nil ?? d.requestReadReceipts
        nudges = (try? c.decodeIfPresent(Bool.self, forKey: .nudges)) ?? nil ?? d.nudges
        readingPane = (try? c.decodeIfPresent(String.self, forKey: .readingPane)) ?? nil ?? d.readingPane
        aiEnabled = (try? c.decodeIfPresent(Bool.self, forKey: .aiEnabled)) ?? nil ?? d.aiEnabled
        aiScreening = (try? c.lenient(.aiScreening, fallback: d.aiScreening)) ?? d.aiScreening
        listLayout = (try? c.lenient(.listLayout, fallback: d.listLayout)) ?? d.listLayout
        listColumns = ColumnLayout.cleaned((try? c.decodeIfPresent([String].self, forKey: .listColumns)) ?? nil)
    }

    /// The action a swipe performs: `right` = a swipe to the right (the row's leading edge);
    /// `long` for a full swipe ("same" falls back to the short one).
    public func swipeAction(right: Bool, long: Bool) -> String {
        let short = right ? swipeRight : swipeLeft
        guard long else { return short }
        return LongSwipe.resolve(long: right ? swipeRightLong : swipeLeftLong, short: short)
    }
}

public struct Settings: Decodable, Sendable, Hashable {
    public var account: AccountSettings
}

// MARK: - Mailboxes, folders, spaces, tags

public enum MailboxStatus: String, Sendable, Hashable {
    case connecting, backfilling, live, degraded, authError = "auth_error", paused, unknown
}

public struct Mailbox: Decodable, Sendable, Hashable, Identifiable {
    public var id: ID
    public var email: String
    public var displayName: String
    public var provider: String
    public var providerLabel: String
    /// Hex colour ("#2f5fe8"): the marker on every row of this mailbox.
    public var color: String
    public var status: MailboxStatus
    public var statusMessage: String?
    public var lastSyncAt: Date?
    public var backfillDone: Bool
    public var backfillProgress: Double
    public var sortOrder: Int
    /// What deleting one of its folders does with the mail in it (missing: to the trash).
    public var folderDelete: FolderDeleteMail
    /// Google / Outlook: "connected" (Postern may use the provider calendar), "available" ("Connect
    /// calendar" can ask for it), nil (not possible for this mailbox).
    public var calendar: String?
    /// The same for the provider's mailbox settings (out-of-office, server filters).
    public var mailSettings: String?

    /// Optional provider features (contacts, cloud files, shared mailboxes).
    public var extras: MailboxExtras
    /// A Microsoft shared or delegated mailbox: the mailbox whose sign-in opens it.
    public var sharedVia: ID?

    enum CodingKeys: String, CodingKey {
        case id, email, displayName, provider, providerLabel, color, status, statusMessage, lastSyncAt, backfill, sortOrder, folderDelete, calendar, mailSettings
        case extras = "grants", sharedVia
    }
    enum BackfillKeys: String, CodingKey { case done, progress }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(ID.self, forKey: .id)
        email = try c.string(.email)
        displayName = try c.string(.displayName)
        provider = try c.string(.provider)
        providerLabel = try c.string(.providerLabel)
        color = try c.string(.color)
        status = try c.lenient(.status, fallback: MailboxStatus.unknown)
        statusMessage = try c.decodeIfPresent(String.self, forKey: .statusMessage)
        lastSyncAt = try c.date(.lastSyncAt)
        if c.contains(.backfill), try !c.decodeNil(forKey: .backfill) {
            let b = try c.nestedContainer(keyedBy: BackfillKeys.self, forKey: .backfill)
            backfillDone = try b.bool(.done)
            backfillProgress = try b.decodeIfPresent(Double.self, forKey: .progress) ?? 0
        } else {
            backfillDone = true
            backfillProgress = 1
        }
        sortOrder = try c.int(.sortOrder)
        folderDelete = try c.lenient(.folderDelete, fallback: FolderDeleteMail.trash)
        calendar = try c.decodeIfPresent(String.self, forKey: .calendar)
        mailSettings = try c.decodeIfPresent(String.self, forKey: .mailSettings)
        extras = (try? c.decodeIfPresent(MailboxExtras.self, forKey: .extras)) ?? nil ?? MailboxExtras()
        sharedVia = try c.decodeIfPresent(String.self, forKey: .sharedVia).flatMap { $0.isEmpty ? nil : $0 }
    }

    /// The name shown in the sidebar: the account's address (display names repeat across accounts).
    public var title: String { email.isEmpty ? displayName : email }
}

public enum FolderRole: String, Sendable, Hashable, CaseIterable {
    case inbox, sent, drafts, archive, trash, spam, all, important, starred, custom

    /// Whether a folder of this role shows its unread count in a sidebar, the same in every app:
    /// mail still to read (Inbox, own folders, Important, Starred), not stores of old or
    /// unwanted mail (Sent, Drafts, Archive, Trash, Spam, All Mail).
    public var showsUnreadCount: Bool {
        switch self {
        case .inbox, .custom, .important, .starred: true
        case .sent, .drafts, .archive, .trash, .spam, .all: false
        }
    }
}

extension Folder {
    /// The name to show: the app's own for the standard folders ("INBOX", "Deleted Items", "[Gmail]/All Mail"
    /// are the provider's), the folder's for the rest. Searches and rules use `path`.
    public var title: String { standardTitle ?? name }

    /// The same with the folders it is in ("Clients/Acme").
    public var shownPath: String { standardTitle ?? (path.isEmpty ? name : path) }

    private var standardTitle: String? {
        switch role {
        case .inbox: String(localized: "folder.inbox", defaultValue: "Inbox")
        case .sent: String(localized: "folder.sent", defaultValue: "Sent")
        case .drafts: String(localized: "folder.drafts", defaultValue: "Drafts")
        case .archive: String(localized: "folder.archive", defaultValue: "Archive")
        case .trash: String(localized: "folder.trash", defaultValue: "Trash")
        case .spam: String(localized: "folder.spam", defaultValue: "Spam")
        case .all: String(localized: "folder.all", defaultValue: "All mail")
        case .important, .starred, .custom: nil
        }
    }

    /// Found by the name shown and by the provider's.
    public func matches(_ words: String) -> Bool {
        words.isEmpty || path.localizedCaseInsensitiveContains(words) || title.localizedCaseInsensitiveContains(words)
    }
}

public struct Folder: Decodable, Sendable, Hashable, Identifiable {
    public var id: ID
    public var mailboxId: ID
    public var name: String
    public var path: String
    public var parentId: ID?
    public var role: FolderRole
    public var selectable: Bool
    public var unreadCount: Int
    public var totalCount: Int
    public var favorite: Bool
    public var hidden: Bool
    public var sortOrder: Int
    /// Hex colour the user picked for the folder (nil: none).
    public var color: String?
    /// New mail that lands here (by a rule or a server filter) notifies like inbox mail.
    public var notify: Bool

    enum CodingKeys: String, CodingKey {
        case id, mailboxId, name, path, parentId, role, selectable, unreadCount, totalCount, favorite, hidden, sortOrder, color, notify
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(ID.self, forKey: .id)
        mailboxId = try c.string(.mailboxId)
        name = try c.string(.name)
        path = try c.string(.path)
        let p = try c.decodeIfPresent(String.self, forKey: .parentId)
        parentId = (p?.isEmpty ?? true) ? nil : p
        role = try c.lenient(.role, fallback: FolderRole.custom)
        selectable = try c.decodeIfPresent(Bool.self, forKey: .selectable) ?? true
        unreadCount = try c.int(.unreadCount)
        totalCount = try c.int(.totalCount)
        favorite = try c.bool(.favorite)
        hidden = try c.bool(.hidden)
        sortOrder = try c.int(.sortOrder)
        let col = try c.decodeIfPresent(String.self, forKey: .color)
        color = (col?.isEmpty ?? true) ? nil : col
        notify = (try? c.decodeIfPresent(Bool.self, forKey: .notify)) ?? nil ?? false
    }

    /// Folders whose mail always notifies (or never can): no per-folder switch for these.
    public var offersNotifyToggle: Bool {
        switch role {
        case .inbox, .sent, .drafts, .trash, .spam: false
        default: selectable
        }
    }
}

/// What deleting a folder does with its mail: "trash" (moved to the trash) or "keep" (Gmail: only
/// the label goes; the conversations stay in All Mail with their other labels).
public enum FolderDeleteMail: String, Sendable, Hashable {
    case trash, keep
}

public struct Space: Decodable, Sendable, Hashable, Identifiable {
    public var id: ID
    public var name: String
    public var color: String
    public var icon: String?
    public var mailboxIds: [ID]
    public var sortOrder: Int

    enum CodingKeys: String, CodingKey { case id, name, color, icon, mailboxIds, sortOrder }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(ID.self, forKey: .id)
        name = try c.string(.name)
        color = try c.string(.color)
        let i = try c.decodeIfPresent(String.self, forKey: .icon)
        icon = (i?.isEmpty ?? true) ? nil : i
        mailboxIds = try c.list(.mailboxIds)
        sortOrder = try c.int(.sortOrder)
    }
}

public struct Tag: Decodable, Sendable, Hashable, Identifiable {
    public var id: ID
    public var name: String
    public var color: String
    public var sortOrder: Int
}

// MARK: - Threads and messages

public enum InboxCategory: String, Sendable, Hashable, CaseIterable {
    case people, notifications, newsletters
}

public struct ThreadSummary: Decodable, Sendable, Hashable, Identifiable {
    public var id: ID
    public var subject: String
    public var snippet: String
    public var participants: [Address]
    public var lastFrom: Address
    public var messageCount: Int
    public var unreadCount: Int
    public var lastMessageAt: Date
    public var mailboxIds: [ID]
    public var folderIds: [ID]
    public var tagIds: [ID]
    public var flagged: Bool
    public var hasAttachments: Bool
    public var draftCount: Int
    public var inInbox: Bool
    public var pinned: Bool
    public var muted: Bool
    /// "Notify me about replies" is on (protocol ThreadSummary.notifyReplies).
    public var notifyReplies: Bool
    public var snoozedUntil: Date?
    public var followUpAt: Date?
    public var category: InboxCategory
    public var isVip: Bool
    public var screened: Bool
    /// The server's ordering key (absent on older engines: lastMessageAt).
    public var sortKey: Date
    /// Flag colour 0–6 (FlagColors) while flagged, from Hubs with "listPower"; nil = red.
    public var flagColor: Int?
    /// Row colour in the mail list, 0–6 (FlagColors), from Hubs with "threadColor". nil = none.
    public var color: Int?
    /// The highest risk of the conversation's messages ("scamCheck"); nil = nothing found.
    public var risk: RiskLevel?
    /// Due date of the flag, if one was set.
    public var flagDueAt: Date?
    /// Bytes of all messages (of this message in message lists); nil from older Hubs.
    public var size: Int64?
    /// Message lists (conversations off, `unit=message`): the message this row stands for.
    /// `id` is still the conversation; counts are of this message only.
    public var messageId: ID?
    /// The newest message the user sent in the conversation (set while it has one in Sent,
    /// absent on older Hubs): the Sent view orders by it, shows it and opens there.
    public var sentAt: Date?
    public var sentMessageId: ID?
    public var sentSnippet: String?
    /// Who that message went to (max 5): the people of the row in Sent. nil from older Hubs.
    public var sentTo: [Address]?

    /// The row as the Sent view lists it: at the time and with the words of the user's own
    /// message, not of a reply that came later. Unchanged in every other view.
    public func listed(in view: String) -> ThreadSummary {
        var t = self
        // Sent names who you wrote to, message rows of your own messages too.
        if view == "sent", let sentTo, !sentTo.isEmpty { t.participants = sentTo }
        guard view == "sent", messageId == nil, let sentAt else { return t }
        t.sortKey = sentAt
        t.lastMessageAt = sentAt
        if let sentSnippet { t.snippet = sentSnippet }
        return t
    }

    public var isUnread: Bool { unreadCount > 0 }

    /// The key a list row goes by: the message in message lists, else the conversation.
    public var rowKey: ID { messageId ?? id }

    /// True for a row of a message list (conversations off).
    public var isMessageRow: Bool { messageId != nil }

    /// The flag colour to show (red when the Hub didn't say).
    public var shownFlagColor: Int { FlagColors.clamp(flagColor) }

    enum CodingKeys: String, CodingKey {
        case id, subject, snippet, participants, lastFrom, messageCount, unreadCount, lastMessageAt, mailboxIds, folderIds, tagIds
        case flagged, hasAttachments, draftCount, inInbox, pinned, muted, notifyReplies, snoozedUntil, followUpAt, category, isVip, screened, sortKey
        case color, risk, flagColor, flagDueAt, size, messageId, sentAt, sentMessageId, sentSnippet, sentTo
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(ID.self, forKey: .id)
        subject = try c.string(.subject)
        snippet = try c.string(.snippet)
        participants = try c.list(.participants)
        lastFrom = try c.decodeIfPresent(Address.self, forKey: .lastFrom) ?? participants.last ?? Address(email: "")
        messageCount = try c.int(.messageCount)
        unreadCount = try c.int(.unreadCount)
        lastMessageAt = try c.date(.lastMessageAt) ?? Date(timeIntervalSince1970: 0)
        mailboxIds = try c.list(.mailboxIds)
        folderIds = try c.list(.folderIds)
        tagIds = try c.list(.tagIds)
        flagged = try c.bool(.flagged)
        hasAttachments = try c.bool(.hasAttachments)
        draftCount = try c.int(.draftCount)
        inInbox = try c.bool(.inInbox)
        pinned = try c.bool(.pinned)
        muted = try c.bool(.muted)
        notifyReplies = (try? c.decodeIfPresent(Bool.self, forKey: .notifyReplies)) ?? nil ?? false
        snoozedUntil = try c.date(.snoozedUntil)
        followUpAt = try c.date(.followUpAt)
        category = try c.lenient(.category, fallback: InboxCategory.people)
        isVip = try c.bool(.isVip)
        screened = try c.bool(.screened)
        sortKey = try c.date(.sortKey) ?? lastMessageAt
        flagColor = (try? c.decodeIfPresent(Int.self, forKey: .flagColor)) ?? nil
        color = ((try? c.decodeIfPresent(Int.self, forKey: .color)) ?? nil).flatMap { (0..<FlagColors.count).contains($0) ? $0 : nil }
        flagDueAt = (try? c.date(.flagDueAt)) ?? nil
        risk = ((try? c.decodeIfPresent(String.self, forKey: .risk)) ?? nil).flatMap(RiskLevel.init(rawValue:))
        size = (try? c.decodeIfPresent(Int64.self, forKey: .size)) ?? nil
        let mid = try c.decodeIfPresent(String.self, forKey: .messageId)
        messageId = (mid?.isEmpty ?? true) ? nil : mid
        sentAt = (try? c.date(.sentAt)) ?? nil
        sentMessageId = (try? c.decodeIfPresent(String.self, forKey: .sentMessageId)) ?? nil
        sentSnippet = (try? c.decodeIfPresent(String.self, forKey: .sentSnippet)) ?? nil
        sentTo = (try? c.decodeIfPresent([Address].self, forKey: .sentTo)) ?? nil
    }

    /// Newest first, then id: the order the server lists threads in.
    public static func listOrder(_ a: ThreadSummary, _ b: ThreadSummary) -> Bool {
        if a.sortKey != b.sortKey { return a.sortKey > b.sortKey }
        return a.rowKey > b.rowKey
    }
}

public struct Attachment: Decodable, Sendable, Hashable, Identifiable {
    public var id: ID
    public var filename: String
    public var contentType: String
    public var size: Int64
    public var inline: Bool
    public var contentId: String?
    /// A forwarded message (message/rfc822 part or .eml file): the Hub can open it as a
    /// message (GET /attachments/{id}/message). False from older Hubs.
    public var message: Bool

    enum CodingKeys: String, CodingKey { case id, filename, contentType, size, inline, contentId, message }

    public init(id: ID, filename: String, contentType: String, size: Int64, inline: Bool = false, contentId: String? = nil, message: Bool = false) {
        self.id = id
        self.filename = filename
        self.contentType = contentType
        self.size = size
        self.inline = inline
        self.contentId = contentId
        self.message = message
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(ID.self, forKey: .id)
        filename = try c.string(.filename)
        contentType = try c.string(.contentType)
        size = try c.decodeIfPresent(Int64.self, forKey: .size) ?? 0
        inline = try c.bool(.inline)
        contentId = try c.decodeIfPresent(String.self, forKey: .contentId)
        message = try c.bool(.message)
    }
}

public struct SecurityWarning: Decodable, Sendable, Hashable {
    public var kind: String
    public var message: String

    public static let firstTimeSender = "first_time_sender"
    /// A contact's name from an address that contact never used.
    public static let impersonation = "impersonation"
    public static let replyToMismatch = "reply_to_mismatch"
    public static let brandImpersonation = "brand_impersonation"
    public static let suspiciousDomain = "suspicious_domain"
    public static let suspiciousLink = "suspicious_link"

    public init(kind: String, message: String) {
        self.kind = kind
        self.message = message
    }

    enum CodingKeys: String, CodingKey { case kind, message }

    /// Lenient: a kind this build does not know still shows (as a generic warning), and a
    /// missing message never drops the warning.
    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        kind = (try? c.decodeIfPresent(String.self, forKey: .kind)) ?? nil ?? ""
        message = (try? c.decodeIfPresent(String.self, forKey: .message)) ?? nil ?? ""
    }
}

/// protocol Message.brand: the sender's BIMI logo (a signed Hub URL serving SVG).
public struct BrandLogo: Decodable, Sendable, Hashable {
    /// Hub-relative ("/api/v1/proxy/bimi?…") or absolute.
    public var logo: String
    /// A Verified Mark Certificate backs it: show a check mark.
    public var verified: Bool

    public init(logo: String, verified: Bool) {
        self.logo = logo
        self.verified = verified
    }

    enum CodingKeys: String, CodingKey { case logo, verified }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        logo = try c.string(.logo)
        verified = (try? c.decodeIfPresent(Bool.self, forKey: .verified)) ?? nil ?? false
    }

    /// The logo's URL against the API base (relative paths resolve against it).
    public func url(base: URL) -> URL? {
        guard !logo.isEmpty else { return nil }
        if let abs = URL(string: logo), let scheme = abs.scheme?.lowercased(), scheme == "https" || scheme == "http" { return abs }
        return URL(string: logo, relativeTo: base)?.absoluteURL
    }
}

public enum BodyState: String, Sendable, Hashable { case available, fetchable, unavailable }

public struct Message: Decodable, Sendable, Hashable, Identifiable {
    public var id: ID
    public var threadId: ID
    public var mailboxId: ID
    public var folderIds: [ID]
    public var from: Address
    public var to: [Address]
    public var cc: [Address]
    public var bcc: [Address]
    public var replyTo: [Address]
    public var subject: String
    public var date: Date
    public var snippet: String
    public var seen: Bool
    public var flagged: Bool
    public var answered: Bool
    public var isDraft: Bool
    public var tagIds: [ID]
    public var attachments: [Attachment]
    public var messageIdHeader: String
    public var warnings: [SecurityWarning]
    public var bodyState: BodyState
    /// Received mail ("scamCheck").
    public var risk: RiskLevel?
    /// The part of the sender's address that says who owns it.
    public var senderDomain: String?
    public var aiCheck: AiCheck?
    /// You said this message is safe; `risk` stays absent.
    public var markedSafe: Bool
    public var inReplyTo: String?
    public var references: [String]
    public var size: Int64
    public var listUnsubscribe: ListUnsubscribe?
    public var invite: CalendarInvite?
    /// BIMI logo: only when the message passed DMARC for its From domain.
    public var brand: BrandLogo?
    /// Emoji reactions to this message (capability "reactions").
    public var reactions: [MessageReaction]
    /// This message is itself a reaction to another one: show it as a chip there, not as a card.
    public var isReaction: Bool

    enum CodingKeys: String, CodingKey {
        case id, threadId, mailboxId, folderIds, from, to, cc, bcc, replyTo, subject, date, snippet, seen, flagged, answered
        case isDraft, tagIds, attachments, messageIdHeader, warnings, bodyState, risk, senderDomain, aiCheck, markedSafe
        case inReplyTo, references, size, listUnsubscribe, invite, brand, reactions, isReaction
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(ID.self, forKey: .id)
        threadId = try c.string(.threadId)
        mailboxId = try c.string(.mailboxId)
        folderIds = try c.list(.folderIds)
        from = try c.decodeIfPresent(Address.self, forKey: .from) ?? Address(email: "")
        to = try c.list(.to)
        cc = try c.list(.cc)
        bcc = try c.list(.bcc)
        replyTo = try c.list(.replyTo)
        subject = try c.string(.subject)
        date = try c.date(.date) ?? Date(timeIntervalSince1970: 0)
        snippet = try c.string(.snippet)
        seen = try c.bool(.seen)
        flagged = try c.bool(.flagged)
        answered = try c.bool(.answered)
        isDraft = try c.bool(.isDraft)
        tagIds = try c.list(.tagIds)
        attachments = try c.list(.attachments)
        messageIdHeader = try c.string(.messageIdHeader)
        warnings = try c.list(.warnings)
        bodyState = try c.lenient(.bodyState, fallback: BodyState.available)
        risk = ((try? c.decodeIfPresent(String.self, forKey: .risk)) ?? nil).flatMap(RiskLevel.init(rawValue:))
        senderDomain = (try? c.decodeIfPresent(String.self, forKey: .senderDomain)) ?? nil
        aiCheck = (try? c.decodeIfPresent(AiCheck.self, forKey: .aiCheck)) ?? nil
        markedSafe = (try? c.decodeIfPresent(Bool.self, forKey: .markedSafe)) ?? nil ?? false
        inReplyTo = try c.decodeIfPresent(String.self, forKey: .inReplyTo)
        references = try c.list(.references)
        size = Int64(try c.int(.size))
        listUnsubscribe = try? c.decodeIfPresent(ListUnsubscribe.self, forKey: .listUnsubscribe)
        invite = try? c.decodeIfPresent(CalendarInvite.self, forKey: .invite)
        brand = (try? c.decodeIfPresent(BrandLogo.self, forKey: .brand)) ?? nil
        if brand?.logo.isEmpty == true { brand = nil }
        reactions = (try? c.list(.reactions)) ?? []
        isReaction = try c.bool(.isReaction)
    }

    /// Attachments a reader sees as files (inline images are part of the body).
    public var fileAttachments: [Attachment] { attachments.filter { !$0.inline } }
}

public struct MessageBody: Decodable, Sendable, Hashable {
    public enum RemoteContent: String, Sendable, Hashable { case none, blocked, loaded }

    public var messageId: ID
    /// Sanitised HTML from the engine (no scripts, forms or handlers; remote images rewritten
    /// to the signed proxy or removed). Still rendered with scripts off and a strict CSP.
    public var html: String?
    public var text: String?
    public var remoteContent: RemoteContent
    public var trackersBlocked: Int
    /// Text bodies: 0-based index of the first line (split on "\n") of the trailing quoted
    /// history. nil when there is none, or from older Hubs (the client then looks itself).
    public var quoteLine: Int?
    /// "smime" or "pgp": the message is encrypted and can't be read here.
    public var encrypted: String?
    /// PGP or S/MIME signature check; nil when the message is not signed (or the Hub is older).
    public var signature: MessageSignature?
    /// Companies behind the blocked trackers, in order found (unnamed ones only count).
    public var trackers: [String]
    /// Links whose tracking parameters the engine removed.
    public var linksCleaned: Int
    /// The sender asked for a read receipt (capability "readReceipts"); nil = no request to answer.
    public var readReceipt: ReadReceiptRequestState?

    enum CodingKeys: String, CodingKey { case messageId, html, text, remoteContent, trackersBlocked, quoteLine, encrypted, signature, trackers, linksCleaned, readReceipt }

    public init(messageId: ID, html: String?, text: String?, remoteContent: RemoteContent = .none, trackersBlocked: Int = 0, quoteLine: Int? = nil, signature: MessageSignature? = nil, trackers: [String] = [], linksCleaned: Int = 0) {
        self.messageId = messageId
        self.html = html
        self.text = text
        self.remoteContent = remoteContent
        self.trackersBlocked = trackersBlocked
        self.quoteLine = quoteLine
        self.signature = signature
        self.trackers = trackers
        self.linksCleaned = linksCleaned
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        messageId = try c.string(.messageId)
        let h = try c.decodeIfPresent(String.self, forKey: .html)
        html = (h?.isEmpty ?? true) ? nil : h
        let t = try c.decodeIfPresent(String.self, forKey: .text)
        text = (t?.isEmpty ?? true) ? nil : t
        remoteContent = try c.lenient(.remoteContent, fallback: RemoteContent.none)
        trackersBlocked = try c.int(.trackersBlocked)
        quoteLine = try c.decodeIfPresent(Int.self, forKey: .quoteLine)
        encrypted = try? c.decodeIfPresent(String.self, forKey: .encrypted)
        signature = try? c.decodeIfPresent(MessageSignature.self, forKey: .signature)
        trackers = ((try? c.decodeIfPresent([String].self, forKey: .trackers)) ?? nil ?? []).filter { !$0.isEmpty }
        linksCleaned = (try? c.decodeIfPresent(Int.self, forKey: .linksCleaned)) ?? nil ?? 0
        readReceipt = try? c.decodeIfPresent(ReadReceiptRequestState.self, forKey: .readReceipt)
    }
}

extension MessageBody {
    /// What to say instead of an empty message when it is encrypted; nil when it isn't.
    public var encryptedNotice: String? {
        switch encrypted {
        case "smime": String(localized: "This message is encrypted and Postern can't open it. Open it with a mail program that has your certificate, such as Apple Mail or Outlook.")
        case "pgp": String(localized: "This message is encrypted and Postern can't open it. Open it with a program that has your PGP key, such as Thunderbird.")
        default: nil
        }
    }
}

public struct ThreadDetail: Decodable, Sendable {
    public var thread: ThreadSummary
    /// Oldest first.
    public var messages: [Message]
    /// The newest message's body when the engine already has it (saves a round trip).
    public var newestBody: MessageBody?

    enum CodingKeys: String, CodingKey { case thread, messages, newestBody }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        thread = try c.decode(ThreadSummary.self, forKey: .thread)
        messages = try c.list(.messages)
        newestBody = try c.decodeIfPresent(MessageBody.self, forKey: .newestBody)
    }
}

public struct ThreadPage: Decodable, Sendable {
    public var threads: [ThreadSummary]
    public var nextCursor: String?

    enum CodingKeys: String, CodingKey { case threads, nextCursor }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        threads = try c.list(.threads)
        let n = try c.decodeIfPresent(String.self, forKey: .nextCursor)
        nextCursor = (n?.isEmpty ?? true) ? nil : n
    }
}

public struct CountPair: Decodable, Sendable, Hashable {
    public var total: Int
    public var unread: Int
}

public struct Counts: Decodable, Sendable, Hashable {
    public var views: [String: CountPair]
    public var splits: [String: CountPair]
    public var mailboxes: [ID: Int]
    public var tags: [ID: CountPair]

    public static let empty = Counts(views: [:], splits: [:], mailboxes: [:], tags: [:])

    public init(views: [String: CountPair], splits: [String: CountPair], mailboxes: [ID: Int], tags: [ID: CountPair]) {
        self.views = views
        self.splits = splits
        self.mailboxes = mailboxes
        self.tags = tags
    }

    enum CodingKeys: String, CodingKey { case views, splits, mailboxes, tags }
    struct MailboxCount: Decodable { var inboxUnread: Int }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        views = try c.decodeIfPresent([String: CountPair].self, forKey: .views) ?? [:]
        splits = try c.decodeIfPresent([String: CountPair].self, forKey: .splits) ?? [:]
        let mb = try c.decodeIfPresent([String: MailboxCount].self, forKey: .mailboxes) ?? [:]
        mailboxes = mb.mapValues(\.inboxUnread)
        tags = try c.decodeIfPresent([String: CountPair].self, forKey: .tags) ?? [:]
    }

    public func unread(view: String) -> Int { views[view]?.unread ?? 0 }
}

/// When the section chips of a list narrowed to one account or Space need their
/// own counts again: the scope changed, or the synced (all-account) counts did.
public struct ListCountsKey: Equatable, Sendable {
    public var space: ID?
    public var mailbox: ID?
    public var all: Counts

    public init(space: ID?, mailbox: ID?, all: Counts) {
        self.space = space
        self.mailbox = mailbox
        self.all = all
    }

    public var isNarrowed: Bool { space != nil || mailbox != nil }
    public var scope: String { "\(space ?? "")|\(mailbox ?? "")" }
}

// MARK: - Sync

/// GET /api/v1/sync/bootstrap, the parts this app keeps.
public struct Bootstrap: Decodable, Sendable {
    public var cursor: Int64
    public var hub: HubInfo
    public var user: User
    public var device: Device
    public var settings: Settings
    public var mailboxes: [Mailbox]
    public var folders: [Folder]
    public var spaces: [Space]
    public var tags: [Tag]
    public var identities: [Identity]
    public var drafts: [Draft]
    public var outbox: [OutboxItem]
    public var splits: [Split]
    public var templates: [MailTemplate]
    /// The signature library (older Hubs: none).
    public var signatures: [LibrarySignature]

    enum CodingKeys: String, CodingKey { case cursor, hub, user, device, settings, mailboxes, folders, spaces, tags, identities, drafts, outbox, splits, templates, signatures }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        cursor = try c.decode(Int64.self, forKey: .cursor)
        hub = try c.decode(HubInfo.self, forKey: .hub)
        user = try c.decode(User.self, forKey: .user)
        device = try c.decode(Device.self, forKey: .device)
        settings = try c.decodeIfPresent(Settings.self, forKey: .settings) ?? Settings(account: .defaults)
        mailboxes = try c.list(.mailboxes)
        folders = try c.list(.folders)
        spaces = try c.list(.spaces)
        tags = try c.list(.tags)
        identities = (try? c.list(.identities)) ?? []
        drafts = (try? c.list(.drafts)) ?? []
        outbox = (try? c.list(.outbox)) ?? []
        splits = (try? c.list(.splits)) ?? []
        templates = (try? c.list(.templates)) ?? []
        signatures = (try? c.list(.signatures)) ?? []
    }
}

/// One entry of the change feed, with the payloads this app applies decoded.
public struct Change: Decodable, Sendable {
    public enum Payload: Sendable {
        case mailbox(Mailbox)
        case folder(Folder)
        case space(Space)
        case tag(Tag)
        case thread(ThreadSummary)
        case settings(AccountSettings)
        case identity(Identity)
        case draft(Draft)
        case outbox(OutboxItem)
        case split(Split)
        case template(MailTemplate)
        case signature(LibrarySignature)
        case message(Message)
        case invalidate(what: String, mailboxId: ID?)
        case none
    }

    public var seq: Int64
    public var entity: String
    public var op: String
    public var id: ID
    public var payload: Payload

    public var isDelete: Bool { op == "delete" }

    enum CodingKeys: String, CodingKey { case seq, entity, op, id, data }
    struct InvalidateData: Decodable { var mailboxId: String? }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        seq = try c.decode(Int64.self, forKey: .seq)
        entity = try c.string(.entity)
        op = try c.string(.op, default: "upsert")
        id = try c.string(.id)
        // A payload this build cannot read must not stop the feed: it becomes .none.
        let hasData = c.contains(.data) && (try? c.decodeNil(forKey: .data)) == false
        guard hasData, op != "delete" else {
            payload = entity == "invalidate" ? .invalidate(what: id, mailboxId: nil) : .none
            return
        }
        switch entity {
        case "mailbox": payload = (try? c.decode(Mailbox.self, forKey: .data)).map(Payload.mailbox) ?? .none
        case "folder": payload = (try? c.decode(Folder.self, forKey: .data)).map(Payload.folder) ?? .none
        case "space": payload = (try? c.decode(Space.self, forKey: .data)).map(Payload.space) ?? .none
        case "tag": payload = (try? c.decode(Tag.self, forKey: .data)).map(Payload.tag) ?? .none
        case "thread": payload = (try? c.decode(ThreadSummary.self, forKey: .data)).map(Payload.thread) ?? .none
        case "settings": payload = (try? c.decode(AccountSettings.self, forKey: .data)).map(Payload.settings) ?? .none
        case "identity": payload = (try? c.decode(Identity.self, forKey: .data)).map(Payload.identity) ?? .none
        case "draft": payload = (try? c.decode(Draft.self, forKey: .data)).map(Payload.draft) ?? .none
        case "outbox": payload = (try? c.decode(OutboxItem.self, forKey: .data)).map(Payload.outbox) ?? .none
        case "split": payload = (try? c.decode(Split.self, forKey: .data)).map(Payload.split) ?? .none
        case "signature": payload = (try? c.decode(LibrarySignature.self, forKey: .data)).map(Payload.signature) ?? .none
        case "template": payload = (try? c.decode(MailTemplate.self, forKey: .data)).map(Payload.template) ?? .none
        case "message": payload = (try? c.decode(Message.self, forKey: .data)).map(Payload.message) ?? .none
        case "invalidate":
            let d = try? c.decode(InvalidateData.self, forKey: .data)
            payload = .invalidate(what: id, mailboxId: d?.mailboxId)
        default: payload = .none
        }
    }
}

public struct ChangesPage: Decodable, Sendable {
    public var cursor: Int64
    public var changes: [Change]
    public var hasMore: Bool

    enum CodingKeys: String, CodingKey { case cursor, changes, hasMore }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        cursor = try c.decode(Int64.self, forKey: .cursor)
        changes = try c.list(.changes)
        hasMore = try c.bool(.hasMore)
    }
}

/// Messages the engine sends on /api/v1/ws (protocol ServerWsMessage).
public enum ServerMessage: Sendable, Equatable {
    /// `locked`: the Hub keeps the account's data locked and the engine has no key to open it.
    case hello(cursor: Int64, deviceId: ID, locked: Bool = false)
    case changes(cursor: Int64)
    case engineStatus(hubOnline: Bool, pendingChanges: Int)
    /// The Hub is about to restart (an update, usually), or won't after all.
    case hubUpdating(Bool)
    case sessionRevoked
    case notification(MailNotification)
    /// Someone used a "Connect a device" code: approve or deny it (shown wherever the user is).
    case pairingRequest(DevicesPairingRequest)
    /// The sign-in requests still waiting for an answer; any other question can close.
    case pairingOpen([ID])
    /// Zero-access: the Hub is locked and the engine can't unlock it (it needs the password).
    case accountLocked
    case accountUnlocked
    case pong
    case error(code: String, message: String)
    case other(type: String)

    struct Raw: Decodable {
        var type: String
        var cursor: Int64?
        var deviceId: String?
        var hubOnline: Bool?
        var pendingChanges: Int?
        var code: String?
        var message: String?
        var notification: MailNotification?
        var locked: Bool?
        var updating: Bool?
        var claimIds: [ID]?

        enum CodingKeys: String, CodingKey { case type, cursor, deviceId, hubOnline, pendingChanges, code, message, notification, locked, updating, claimIds }

        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            type = try c.decode(String.self, forKey: .type)
            cursor = try? c.decodeIfPresent(Int64.self, forKey: .cursor)
            deviceId = try? c.decodeIfPresent(String.self, forKey: .deviceId)
            hubOnline = try? c.decodeIfPresent(Bool.self, forKey: .hubOnline)
            pendingChanges = try? c.decodeIfPresent(Int.self, forKey: .pendingChanges)
            code = try? c.decodeIfPresent(String.self, forKey: .code)
            message = try? c.decodeIfPresent(String.self, forKey: .message)
            notification = try? c.decodeIfPresent(MailNotification.self, forKey: .notification)
            locked = try? c.decodeIfPresent(Bool.self, forKey: .locked)
            updating = try? c.decodeIfPresent(Bool.self, forKey: .updating)
            claimIds = try? c.decodeIfPresent([ID].self, forKey: .claimIds)
        }
    }

    public static func parse(_ data: Data) -> ServerMessage? {
        guard let r = try? JSONDecoder().decode(Raw.self, from: data) else { return nil }
        switch r.type {
        case "pairing.request":
            return DevicesPairingRequest.parse(String(decoding: data, as: UTF8.self)).map(ServerMessage.pairingRequest) ?? .other(type: r.type)
        case "pairing.open": return r.claimIds.map(ServerMessage.pairingOpen) ?? .other(type: r.type)
        case "hello": return .hello(cursor: r.cursor ?? 0, deviceId: r.deviceId ?? "", locked: r.locked ?? false)
        case "account.locked": return .accountLocked
        case "account.unlocked": return .accountUnlocked
        case "changes": return .changes(cursor: r.cursor ?? 0)
        case "engine.status": return .engineStatus(hubOnline: r.hubOnline ?? false, pendingChanges: r.pendingChanges ?? 0)
        case "session.revoked": return .sessionRevoked
        case "hub.updating": return .hubUpdating(r.updating ?? false)
        case "notification": return r.notification.map(ServerMessage.notification) ?? .other(type: r.type)
        case "pong": return .pong
        case "error": return .error(code: r.code ?? "", message: r.message ?? "")
        default: return .other(type: r.type)
        }
    }
}

// MARK: - Commands (MailCommand lives in Commands.swift)

public struct CommandResult: Decodable, Sendable {
    public var id: String
    public var ok: Bool
    public var error: APIErrorBody.Inner?
    /// thread.unsubscribe: {method, url?}; sender.*: the Contact.
    public var data: JSONValue?
}

public struct CommandBatchResult: Decodable, Sendable {
    public var results: [CommandResult]
    public var cursor: Int64?
}

public extension Message {
    /// The warnings shown as a "be careful" banner: all but first_time_sender, which is only a
    /// hint (web shows it nowhere as a danger), so real warnings keep their weight. Every app
    /// uses this.
    var dangerWarnings: [SecurityWarning] { warnings.filter { $0.kind != SecurityWarning.firstTimeSender } }
}

// A mailbox that needs attention (the "!" in the mailbox lists, and what it says).
public extension Mailbox {
    var hasTrouble: Bool { status == .authError || status == .degraded }

    var troubleTitle: String {
        status == .authError ? String(localized: "Sign-in needed") : String(localized: "Trouble getting mail")
    }

    /// The Hub's sentence in the user's language, or our own.
    var troubleReason: String {
        if let m = statusMessage, !m.isEmpty { return m }
        return status == .authError
            ? String(localized: "The sign-in for this mailbox no longer works, so no new mail arrives. Sign in again to fix it.")
            : String(localized: "Your Hub can't get new mail from this mailbox right now. It keeps trying on its own.")
    }
}
