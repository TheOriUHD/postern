import Foundation

// Swift mirrors of packages/protocol/src/index.ts, the parts the watch reads. A trimmed copy of
// apps/mac/PosternKit/Sources/Models.swift (same decoding rules: unknown fields ignored, arrays
// the Go side may send as null decode as empty, unknown enum values fall back).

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

    /// The name when there is one, else the address.
    public var displayName: String {
        if let name, !name.trimmingCharacters(in: .whitespaces).isEmpty { return name }
        return email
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

public struct HubInfo: Decodable, Sendable, Hashable {
    public var name: String
    public var version: String
    public var capabilities: [String]

    enum CodingKeys: String, CodingKey { case name, version, capabilities }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = try c.string(.name)
        version = try c.string(.version)
        capabilities = try c.list(.capabilities)
    }
}

public struct User: Decodable, Sendable, Hashable {
    public var id: ID
    public var email: String
    public var name: String
}

public struct Device: Decodable, Sendable, Hashable {
    public var id: ID
    public var name: String
    public var client: String
}

/// GET /auth/session.
public struct SessionInfo: Decodable, Sendable {
    public var user: User
    public var device: Device
}

// MARK: - Settings

/// The account settings the watch follows. Missing keys take the protocol's defaults.
public struct AccountSettings: Decodable, Sendable, Hashable {
    public enum MarkReadOnOpen: String, Sendable { case immediately, delay, never }
    /// What a swipe on a list row does (protocol SwipeAction).
    public enum SwipeAction: String, Sendable { case archive, trash, read, flag, snooze, none }

    public var markReadOnOpen: MarkReadOnOpen
    public var accent: String
    /// Seconds a sent message waits in the outbox so it can be called back (0, 5, 10, 20, 30).
    public var undoSendSeconds: Int
    /// Swiping a row to the left (the trailing edge's action) and to the right.
    public var swipeLeft: SwipeAction = .archive
    public var swipeRight: SwipeAction = .read

    public static let defaults = AccountSettings(markReadOnOpen: .immediately, accent: "#3b6cf6", undoSendSeconds: 10)

    public init(markReadOnOpen: MarkReadOnOpen, accent: String, undoSendSeconds: Int = 10, swipeLeft: SwipeAction = .archive, swipeRight: SwipeAction = .read) {
        self.markReadOnOpen = markReadOnOpen
        self.accent = accent
        self.undoSendSeconds = undoSendSeconds
        self.swipeLeft = swipeLeft
        self.swipeRight = swipeRight
    }

    enum CodingKeys: String, CodingKey { case markReadOnOpen, accent, undoSendSeconds, swipeLeft, swipeRight }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        let d = AccountSettings.defaults
        markReadOnOpen = try c.lenient(.markReadOnOpen, fallback: d.markReadOnOpen)
        accent = (try? c.decodeIfPresent(String.self, forKey: .accent)) ?? nil ?? d.accent
        undoSendSeconds = (try? c.decodeIfPresent(Int.self, forKey: .undoSendSeconds)) ?? nil ?? d.undoSendSeconds
        swipeLeft = try c.lenient(.swipeLeft, fallback: d.swipeLeft)
        swipeRight = try c.lenient(.swipeRight, fallback: d.swipeRight)
    }
}

/// GET /settings → {account, device}; only the account part matters here.
public struct Settings: Decodable, Sendable {
    public var account: AccountSettings

    enum CodingKeys: String, CodingKey { case account }

    public init(account: AccountSettings) { self.account = account }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        account = (try? c.decodeIfPresent(AccountSettings.self, forKey: .account)) ?? nil ?? .defaults
    }
}

// MARK: - Mailboxes

public struct Mailbox: Codable, Sendable, Hashable, Identifiable {
    public var id: ID
    public var email: String
    public var displayName: String
    /// Hex colour ("#2f5fe8"): the marker on every row of this mailbox.
    public var color: String
    public var sortOrder: Int

    public init(id: ID, email: String, displayName: String = "", color: String, sortOrder: Int = 0) {
        self.id = id
        self.email = email
        self.displayName = displayName
        self.color = color
        self.sortOrder = sortOrder
    }

    enum CodingKeys: String, CodingKey { case id, email, displayName, color, sortOrder }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(ID.self, forKey: .id)
        email = try c.string(.email)
        displayName = try c.string(.displayName)
        color = try c.string(.color)
        sortOrder = try c.int(.sortOrder)
    }
}

// MARK: - Threads and messages

public struct ThreadSummary: Codable, Sendable, Hashable, Identifiable {
    public var id: ID
    public var subject: String
    public var snippet: String
    public var participants: [Address]
    public var lastFrom: Address
    public var messageCount: Int
    public var unreadCount: Int
    public var lastMessageAt: Date
    public var mailboxIds: [ID]
    public var flagged: Bool
    public var hasAttachments: Bool
    public var inInbox: Bool
    public var snoozedUntil: Date?
    public var isVip: Bool

    public var isUnread: Bool { unreadCount > 0 }

    public init(id: ID, subject: String, snippet: String = "", participants: [Address] = [], lastFrom: Address, messageCount: Int = 1,
                unreadCount: Int = 0, lastMessageAt: Date = Date(), mailboxIds: [ID] = [], flagged: Bool = false, hasAttachments: Bool = false,
                inInbox: Bool = true, snoozedUntil: Date? = nil, isVip: Bool = false) {
        self.id = id
        self.subject = subject
        self.snippet = snippet
        self.participants = participants
        self.lastFrom = lastFrom
        self.messageCount = messageCount
        self.unreadCount = unreadCount
        self.lastMessageAt = lastMessageAt
        self.mailboxIds = mailboxIds
        self.flagged = flagged
        self.hasAttachments = hasAttachments
        self.inInbox = inInbox
        self.snoozedUntil = snoozedUntil
        self.isVip = isVip
    }

    enum CodingKeys: String, CodingKey {
        case id, subject, snippet, participants, lastFrom, messageCount, unreadCount, lastMessageAt, mailboxIds
        case flagged, hasAttachments, inInbox, snoozedUntil, isVip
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
        flagged = try c.bool(.flagged)
        hasAttachments = try c.bool(.hasAttachments)
        inInbox = try c.bool(.inInbox)
        snoozedUntil = try c.date(.snoozedUntil)
        isVip = try c.bool(.isVip)
    }
}

public struct Attachment: Decodable, Sendable, Hashable, Identifiable {
    public var id: ID
    public var filename: String
    public var contentType: String
    public var inline: Bool

    enum CodingKeys: String, CodingKey { case id, filename, contentType, inline }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(ID.self, forKey: .id)
        filename = try c.string(.filename)
        contentType = try c.string(.contentType)
        inline = try c.bool(.inline)
    }
}

public struct Message: Decodable, Sendable, Hashable, Identifiable {
    public var id: ID
    public var threadId: ID
    public var mailboxId: ID
    public var from: Address
    public var to: [Address]
    public var cc: [Address]
    public var subject: String
    public var date: Date
    public var snippet: String
    public var seen: Bool
    public var isDraft: Bool
    public var attachments: [Attachment]
    public var messageIdHeader: String

    public init(id: ID, threadId: ID, mailboxId: ID = "", from: Address, to: [Address] = [], cc: [Address] = [], subject: String = "",
                date: Date = Date(), snippet: String = "", seen: Bool = true, isDraft: Bool = false, attachments: [Attachment] = [],
                messageIdHeader: String = "") {
        self.id = id
        self.threadId = threadId
        self.mailboxId = mailboxId
        self.from = from
        self.to = to
        self.cc = cc
        self.subject = subject
        self.date = date
        self.snippet = snippet
        self.seen = seen
        self.isDraft = isDraft
        self.attachments = attachments
        self.messageIdHeader = messageIdHeader
    }

    enum CodingKeys: String, CodingKey {
        case id, threadId, mailboxId, from, to, cc, subject, date, snippet, seen, isDraft, attachments, messageIdHeader
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(ID.self, forKey: .id)
        threadId = try c.string(.threadId)
        mailboxId = try c.string(.mailboxId)
        from = try c.decodeIfPresent(Address.self, forKey: .from) ?? Address(email: "")
        to = try c.list(.to)
        cc = try c.list(.cc)
        subject = try c.string(.subject)
        date = try c.date(.date) ?? Date(timeIntervalSince1970: 0)
        snippet = try c.string(.snippet)
        seen = try c.bool(.seen)
        isDraft = try c.bool(.isDraft)
        attachments = try c.list(.attachments)
        messageIdHeader = try c.string(.messageIdHeader)
    }

    /// Attachments a reader sees as files (inline images are part of the body).
    public var fileAttachments: [Attachment] { attachments.filter { !$0.inline } }
}

public struct MessageBody: Decodable, Sendable, Hashable {
    public var messageId: ID
    /// Sanitised HTML from the Hub. The watch never renders it; it is turned into text.
    public var html: String?
    public var text: String?

    public init(messageId: ID, html: String? = nil, text: String? = nil) {
        self.messageId = messageId
        self.html = html
        self.text = text
    }

    enum CodingKeys: String, CodingKey { case messageId, html, text }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        messageId = try c.string(.messageId)
        let h = try c.decodeIfPresent(String.self, forKey: .html)
        html = (h?.isEmpty ?? true) ? nil : h
        let t = try c.decodeIfPresent(String.self, forKey: .text)
        text = (t?.isEmpty ?? true) ? nil : t
    }
}

public struct ThreadDetail: Decodable, Sendable {
    public var thread: ThreadSummary
    /// Oldest first.
    public var messages: [Message]
    /// The newest message's body when the Hub already has it (saves a round trip).
    public var newestBody: MessageBody?

    public init(thread: ThreadSummary, messages: [Message], newestBody: MessageBody? = nil) {
        self.thread = thread
        self.messages = messages
        self.newestBody = newestBody
    }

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

    public init(threads: [ThreadSummary], nextCursor: String? = nil) {
        self.threads = threads
        self.nextCursor = nextCursor
    }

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

    public init(views: [String: CountPair]) { self.views = views }

    enum CodingKeys: String, CodingKey { case views }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        views = try c.decodeIfPresent([String: CountPair].self, forKey: .views) ?? [:]
    }

    public func unread(view: String) -> Int { views[view]?.unread ?? 0 }
}

// MARK: - Compose

/// A saved reply text (protocol Template; GET /templates).
public struct MailTemplate: Decodable, Sendable, Hashable, Identifiable {
    public var id: ID
    public var name: String
    public var html: String
    public var sortOrder: Int

    public init(id: ID, name: String, html: String, sortOrder: Int = 0) {
        self.id = id
        self.name = name
        self.html = html
        self.sortOrder = sortOrder
    }

    enum CodingKeys: String, CodingKey { case id, name, html, sortOrder }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(ID.self, forKey: .id)
        name = try c.string(.name)
        html = try c.string(.html)
        sortOrder = try c.int(.sortOrder)
    }
}

public enum ReplyMode: String, Codable, Sendable, Hashable {
    case reply, replyAll, forward
}

/// POST /drafts body (protocol DraftInput); also what POST /compose/prefill answers.
public struct DraftInput: Codable, Sendable, Hashable {
    public var id: ID?
    public var identityId: ID?
    public var to: [Address]
    public var cc: [Address]
    public var bcc: [Address]
    public var subject: String
    public var html: String
    public var attachmentIds: [ID]
    public var replyMode: ReplyMode?
    public var inReplyToMessageId: ID?
    public var inReplyToHeader: String?
    public var referencesHeader: [String]?

    public init(id: ID? = nil, identityId: ID? = nil, to: [Address] = [], cc: [Address] = [], bcc: [Address] = [], subject: String = "",
                html: String = "", attachmentIds: [ID] = [], replyMode: ReplyMode? = nil, inReplyToMessageId: ID? = nil,
                inReplyToHeader: String? = nil, referencesHeader: [String]? = nil) {
        self.id = id
        self.identityId = identityId
        self.to = to
        self.cc = cc
        self.bcc = bcc
        self.subject = subject
        self.html = html
        self.attachmentIds = attachmentIds
        self.replyMode = replyMode
        self.inReplyToMessageId = inReplyToMessageId
        self.inReplyToHeader = inReplyToHeader
        self.referencesHeader = referencesHeader
    }

    enum CodingKeys: String, CodingKey {
        case id, identityId, to, cc, bcc, subject, html, attachmentIds, replyMode, inReplyToMessageId, inReplyToHeader, referencesHeader
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(ID.self, forKey: .id).flatMap { $0.isEmpty ? nil : $0 }
        identityId = try c.decodeIfPresent(ID.self, forKey: .identityId).flatMap { $0.isEmpty ? nil : $0 }
        to = try c.list(.to)
        cc = try c.list(.cc)
        bcc = try c.list(.bcc)
        subject = try c.string(.subject)
        html = try c.string(.html)
        attachmentIds = try c.list(.attachmentIds)
        replyMode = try? c.decodeIfPresent(ReplyMode.self, forKey: .replyMode)
        inReplyToMessageId = try c.decodeIfPresent(ID.self, forKey: .inReplyToMessageId).flatMap { $0.isEmpty ? nil : $0 }
        inReplyToHeader = try c.decodeIfPresent(String.self, forKey: .inReplyToHeader).flatMap { $0.isEmpty ? nil : $0 }
        referencesHeader = try? c.decodeIfPresent([String].self, forKey: .referencesHeader)
    }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encodeIfPresent(id, forKey: .id)
        // The protocol wants an explicit null for "no identity".
        if let identityId { try c.encode(identityId, forKey: .identityId) } else { try c.encodeNil(forKey: .identityId) }
        try c.encode(to, forKey: .to)
        try c.encode(cc, forKey: .cc)
        try c.encode(bcc, forKey: .bcc)
        try c.encode(subject, forKey: .subject)
        try c.encode(html, forKey: .html)
        try c.encode(attachmentIds, forKey: .attachmentIds)
        try c.encodeIfPresent(replyMode, forKey: .replyMode)
        try c.encodeIfPresent(inReplyToMessageId, forKey: .inReplyToMessageId)
        try c.encodeIfPresent(inReplyToHeader, forKey: .inReplyToHeader)
        try c.encodeIfPresent(referencesHeader, forKey: .referencesHeader)
    }
}

/// The parts of a saved draft the watch needs to send it.
public struct Draft: Decodable, Sendable, Hashable, Identifiable {
    public var id: ID
}

/// POST /drafts/{id}/send body.
public struct SendRequest: Encodable, Sendable, Hashable {
    public var undoSeconds: Int?

    public init(undoSeconds: Int? = nil) { self.undoSeconds = undoSeconds }
}

/// A message on its way out (POST /drafts/{id}/send answers with it).
public struct OutboxItem: Decodable, Sendable, Hashable, Identifiable {
    public var id: ID
    public var status: String
    public var sendAt: Date?

    enum CodingKeys: String, CodingKey { case id, status, sendAt }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(ID.self, forKey: .id)
        status = try c.string(.status)
        sendAt = try c.date(.sendAt)
    }
}

// MARK: - Commands

public struct CommandResult: Decodable, Sendable {
    public var id: String
    public var ok: Bool
    public var error: APIErrorBody.Inner?
}

public struct CommandBatchResult: Decodable, Sendable {
    public var results: [CommandResult]
}
