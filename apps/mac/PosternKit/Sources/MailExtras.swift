import Foundation

// Protocol types for send and archive, read receipts, reactions, nudges, conversation clean up,
// cloud links, provider contacts and person cards, shared mailboxes and alias discovery
// (packages/protocol/src/index.ts). Decoded leniently, like the rest of the kit.

/// protocol MessageReaction: one emoji on a message, with who reacted when known.
public struct MessageReaction: Codable, Sendable, Hashable {
    public var emoji: String
    public var from: [Address]
    public var count: Int
    public var mine: Bool

    enum CodingKeys: String, CodingKey { case emoji, from, count, mine }

    public init(emoji: String, from: [Address] = [], count: Int = 1, mine: Bool = false) {
        self.emoji = emoji
        self.from = from
        self.count = count
        self.mine = mine
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        emoji = try c.string(.emoji)
        from = (try? c.list(.from)) ?? []
        count = max(try c.int(.count), 1)
        mine = try c.bool(.mine)
    }

    /// "Anna, Ben" or "3 people" for accessibility and tooltips.
    public var whoText: String {
        let names = from.map { ($0.name?.isEmpty == false ? $0.name! : $0.email) }
        if !names.isEmpty, names.count >= count { return names.joined(separator: ", ") }
        return String(localized: "\(count) people")
    }

    /// The emoji the reaction palette offers.
    public static let palette = ["👍", "❤️", "😂", "😮", "😢", "🎉"]
}

/// MessageBody.readReceipt: the sender asked for a read receipt.
public struct ReadReceiptRequestState: Codable, Sendable, Hashable {
    public enum State: String, Codable, Sendable { case pending, sent, declined }
    public var to: String
    public var state: State

    enum CodingKeys: String, CodingKey { case to, state }

    public init(to: String, state: State) {
        self.to = to
        self.state = state
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        to = try c.string(.to)
        state = try c.lenient(.state, fallback: State.pending)
    }

    public var isPending: Bool { state == .pending }
}

/// protocol Nudge: a conversation where your message is still unanswered.
public struct Nudge: Decodable, Sendable, Hashable, Identifiable {
    public var thread: ThreadSummary
    public var sentAt: Date
    public var to: [Address]

    public var id: ID { thread.id }

    enum CodingKeys: String, CodingKey { case thread, sentAt, to }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        thread = try c.decode(ThreadSummary.self, forKey: .thread)
        sentAt = try c.date(.sentAt) ?? thread.lastMessageAt
        to = (try? c.list(.to)) ?? []
    }

    /// "Anna Schmidt, Ben" — the recipients by name.
    public var recipientsText: String {
        to.map { ($0.name?.isEmpty == false ? $0.name! : $0.email) }.joined(separator: ", ")
    }

    /// Whole days since it was sent (at least 1).
    public func daysAgo(now: Date = Date()) -> Int {
        max(1, Int(now.timeIntervalSince(sentAt) / 86_400))
    }
}

/// protocol CloudLink: a file put in the account's OneDrive / Google Drive.
public struct CloudLink: Decodable, Sendable, Hashable {
    public var url: String
    public var filename: String
    public var size: Int64
    public var provider: String // onedrive | googledrive
    public var scope: String // anyone | organization

    enum CodingKeys: String, CodingKey { case url, filename, size, provider, scope }

    public init(url: String, filename: String, size: Int64, provider: String, scope: String) {
        self.url = url
        self.filename = filename
        self.size = size
        self.provider = provider
        self.scope = scope
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        url = try c.string(.url)
        filename = try c.string(.filename)
        size = Int64(try c.int(.size))
        provider = try c.string(.provider, default: "onedrive")
        scope = try c.string(.scope, default: "anyone")
    }

    /// The paragraph the composer puts into the message for this link.
    public var html: String {
        let size = ByteCountFormatter.string(fromByteCount: self.size, countStyle: .file)
        var out = "<p><a href=\"\(Self.escape(url))\">\(Self.escape(filename))</a> (\(Self.escape(size)))"
        if scope == "organization" {
            out += Self.escape(String(localized: " – only people in your organization can open it"))
        }
        return out + "</p>"
    }

    static func escape(_ s: String) -> String {
        s.replacingOccurrences(of: "&", with: "&amp;").replacingOccurrences(of: "<", with: "&lt;")
            .replacingOccurrences(of: ">", with: "&gt;").replacingOccurrences(of: "\"", with: "&quot;")
    }
}

/// Mailbox.grants (beyond calendar / mailSettings): optional provider features ("contacts", "cloudFiles", "sharedMailboxes").
public struct MailboxExtras: Codable, Sendable, Hashable {
    public static let contacts = "contacts"
    public static let cloudFiles = "cloudFiles"
    public static let sharedMailboxes = "sharedMailboxes"

    public var available: [String]
    public var granted: [String]

    enum CodingKeys: String, CodingKey { case available, granted }

    public init(available: [String] = [], granted: [String] = []) {
        self.available = available
        self.granted = granted
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        available = (try? c.list(.available)) ?? []
        granted = (try? c.list(.granted)) ?? []
    }

    public func has(_ extra: String) -> Bool { granted.contains(extra) }
    public func offers(_ extra: String) -> Bool { available.contains(extra) }
}

/// Mailbox.contacts: the provider address book's state.
public struct MailboxContactsState: Codable, Sendable, Hashable {
    public var count: Int
    public var syncedAt: Date?
    public var error: String?

    enum CodingKeys: String, CodingKey { case count, syncedAt, error }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        count = try c.int(.count)
        syncedAt = try c.date(.syncedAt)
        error = try c.decodeIfPresent(String.self, forKey: .error).flatMap { $0.isEmpty ? nil : $0 }
    }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(count, forKey: .count)
        try c.encodeIfPresent(syncedAt.map(APIJSON.formatDate), forKey: .syncedAt)
        try c.encodeIfPresent(error, forKey: .error)
    }
}

public struct ContactPhone: Codable, Sendable, Hashable {
    public var label: String?
    public var number: String
}

public struct ContactPostalAddress: Codable, Sendable, Hashable {
    public var label: String?
    public var text: String
}

/// protocol PersonCard (GET /contacts/{id}, GET /contacts/lookup?email=).
public struct PersonCard: Decodable, Sendable, Hashable {
    public struct RecentFile: Decodable, Sendable, Hashable, Identifiable {
        public var attachment: Attachment
        public var messageId: ID
        public var threadId: ID
        public var date: Date
        public var fromMe: Bool
        public var id: ID { attachment.id }

        enum CodingKeys: String, CodingKey { case attachment, messageId, threadId, date, fromMe }

        public init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            attachment = try c.decode(Attachment.self, forKey: .attachment)
            messageId = try c.string(.messageId)
            threadId = try c.string(.threadId)
            date = try c.date(.date) ?? Date(timeIntervalSince1970: 0)
            fromMe = try c.bool(.fromMe)
        }
    }

    public var contact: Contact
    public var recentThreads: [ThreadSummary]
    public var recentFiles: [RecentFile]

    enum CodingKeys: String, CodingKey { case contact, recentThreads, recentFiles }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        contact = try c.decode(Contact.self, forKey: .contact)
        recentThreads = (try? c.list(.recentThreads)) ?? []
        recentFiles = (try? c.list(.recentFiles)) ?? []
    }

    /// Where the person is known from, in words ("From your Google contacts").
    public var sourceTexts: [String] {
        contact.sources.compactMap { s in
            switch s {
            case "google": return String(localized: "From your Google contacts")
            case "microsoft": return String(localized: "From your Microsoft contacts")
            case "carddav": return String(localized: "From CardDAV")
            case "mail": return String(localized: "Collected from your mail")
            default: return nil
            }
        }
    }
}

/// protocol DiscoveredAlias (GET /mailboxes/{id}/aliases).
public struct DiscoveredAlias: Decodable, Sendable, Hashable, Identifiable {
    public var email: String
    public var name: String?
    public var verified: Bool
    public var primary: Bool
    public var hasIdentity: Bool
    public var id: String { email.lowercased() }

    enum CodingKeys: String, CodingKey { case email, name, verified, primary, hasIdentity }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        email = try c.string(.email)
        name = try c.decodeIfPresent(String.self, forKey: .name).flatMap { $0.isEmpty ? nil : $0 }
        verified = try c.bool(.verified)
        primary = try c.bool(.primary)
        hasIdentity = try c.bool(.hasIdentity)
    }
}

public struct DiscoveredAliases: Decodable, Sendable, Hashable {
    public var aliases: [DiscoveredAlias]
    public var supported: Bool

    enum CodingKeys: String, CodingKey { case aliases, supported }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        aliases = (try? c.list(.aliases)) ?? []
        supported = (try c.decodeIfPresent(Bool.self, forKey: .supported)) ?? true
    }
}

/// Capability names of the T1 features (HubInfo.capabilities).
public enum MailCapability {
    public static let sendAndArchive = "sendAndArchive"
    public static let readReceipts = "readReceipts"
    public static let templateAttachments = "templateAttachments"
    public static let nudges = "nudges"
    public static let threadCleanup = "threadCleanup"
    public static let reactions = "reactions"
    public static let cloudLinks = "cloudLinks"
    public static let providerContacts = "providerContacts"
    public static let sharedMailboxes = "sharedMailboxes"
    public static let aliasDiscovery = "aliasDiscovery"
    public static let signatureLibrary = "signatureLibrary"
}

extension Message {
    /// Whether the reaction button applies: not list mail, not a reaction itself.
    public var canReact: Bool { listUnsubscribe == nil && !isReaction && !isDraft }
}

extension Array where Element == Message {
    /// The messages shown as cards: reaction mails are folded into their target's chips.
    public var withoutReactionMails: [Message] { filter { !$0.isReaction } }
}

// MARK: - API

extension APIClient {
    /// GET /nudges: conversations still waiting for a reply.
    public func nudges() async throws -> [Nudge] {
        struct R: Decodable { var nudges: [Nudge]? }
        return try await send("GET", "/api/v1/nudges", as: R.self).nudges ?? []
    }

    public func dismissNudge(threadId: ID) async throws {
        try await sendNoContentOrJSON("POST", "/api/v1/nudges/\(Self.escape(threadId))/dismiss")
    }

    /// POST /threads/{id}/cleanup: the messages moved to Trash (or that would be, with dryRun).
    public func cleanUpThread(_ id: ID, dryRun: Bool) async throws -> [ID] {
        struct Body: Encodable { var dryRun: Bool }
        struct R: Decodable { var messageIds: [ID]? }
        return try await send("POST", "/api/v1/threads/\(Self.escape(id))/cleanup", json: Body(dryRun: dryRun), as: R.self).messageIds ?? []
    }

    /// POST /messages/{id}/react: queues a reaction mail (with the undo window).
    public func react(messageId: ID, emoji: String) async throws -> OutboxItem {
        struct Body: Encodable { var emoji: String }
        return try await send("POST", "/api/v1/messages/\(Self.escape(messageId))/react", json: Body(emoji: emoji))
    }

    /// POST /messages/{id}/read-receipt: send it, or remember that you don't want to.
    public func answerReadReceipt(messageId: ID, send: Bool) async throws -> ReadReceiptRequestState.State {
        struct Body: Encodable { var send: Bool }
        struct R: Decodable { var state: String? }
        let r: R = try await self.send("POST", "/api/v1/messages/\(Self.escape(messageId))/read-receipt", json: Body(send: send))
        return ReadReceiptRequestState.State(rawValue: r.state ?? "") ?? (send ? .sent : .declined)
    }

    /// POST /templates/{id}/use: fresh copies of the template's files for a draft.
    public func useTemplate(_ id: ID) async throws -> [Upload] {
        struct R: Decodable { var attachments: [Upload]? }
        return try await send("POST", "/api/v1/templates/\(Self.escape(id))/use", as: R.self).attachments ?? []
    }

    /// GET /contacts/lookup?email=: the person card for an address (nil when nobody has it).
    public func personCard(email: String) async throws -> PersonCard? {
        do {
            return try await send("GET", "/api/v1/contacts/lookup", query: [URLQueryItem(name: "email", value: email)])
        } catch let e as APIError where e.isNotFound {
            return nil
        }
    }

    /// GET /contacts/{id}: the person card for a contact.
    public func personCard(contactId: ID) async throws -> PersonCard {
        try await send("GET", "/api/v1/contacts/\(Self.escape(contactId))")
    }

    /// PATCH /contacts/{id}: VIP / block for everything of one person.
    public func updateContact(_ id: ID, vip: Bool? = nil, blocked: Bool? = nil) async throws -> Contact {
        var body: [String: JSONValue] = [:]
        if let vip { body["vip"] = .bool(vip) }
        if let blocked { body["blocked"] = .bool(blocked) }
        return try await send("PATCH", "/api/v1/contacts/\(Self.escape(id))", json: body)
    }

    /// POST /mailboxes/{id}/contacts/sync: read the address book again now.
    public func syncMailboxContacts(_ mailboxId: ID) async throws {
        try await sendNoContentOrJSON("POST", "/api/v1/mailboxes/\(Self.escape(mailboxId))/contacts/sync")
    }

    /// GET /mailboxes/{id}/aliases: the send-as addresses the provider knows.
    public func discoverAliases(mailboxId: ID) async throws -> DiscoveredAliases {
        try await send("GET", "/api/v1/mailboxes/\(Self.escape(mailboxId))/aliases")
    }

    /// POST /mailboxes/{id}/shared: adds a Microsoft shared or delegated mailbox.
    public func addSharedMailbox(via mailboxId: ID, email: String, displayName: String?) async throws -> AccountsMailbox {
        var body: [String: JSONValue] = ["email": .string(email)]
        if let displayName, !displayName.isEmpty { body["displayName"] = .string(displayName) }
        return try await send("POST", "/api/v1/mailboxes/\(Self.escape(mailboxId))/shared", json: body)
    }

    /// POST /mailboxes/oauth/start with grants: a new consent that also grants these features.
    public func mailboxOAuthExtras(provider: String, mailboxId: ID, extras: [String], loginHint: String? = nil) async throws -> AccountsOAuthStart {
        var body: [String: JSONValue] = [
            "provider": .string(provider), "returnTo": .string("/settings/mailboxes"),
            "mailboxId": .string(mailboxId), "grants": .array(extras.map { .string($0) }),
        ]
        if let loginHint { body["loginHint"] = .string(loginHint) }
        return try await send("POST", "/api/v1/mailboxes/oauth/start", json: body)
    }

    /// PATCH /identities/{id} {delegation}: "sendAs" or "onBehalf".
    public func setIdentityDelegation(_ id: ID, _ delegation: String) async throws -> SettingsIdentity {
        try await send("PATCH", "/api/v1/identities/\(Self.escape(id))", json: ["delegation": JSONValue.string(delegation)])
    }

    /// PATCH /templates/{id} {attachmentIds}: the template's files.
    public func setTemplateFiles(_ id: ID, uploadIds: [ID]) async throws -> SettingsTemplate {
        try await send("PATCH", "/api/v1/templates/\(Self.escape(id))", json: ["attachmentIds": JSONValue.array(uploadIds.map { .string($0) })])
    }

    /// POST /cloud-links: puts a file in the mailbox account's cloud and returns a link.
    /// Pass the bytes of a new file, or the id of a file already uploaded for the draft.
    public func cloudLink(mailboxId: ID, data: Data? = nil, filename: String = "", contentType: String? = nil, uploadId: ID? = nil) async throws -> CloudLink {
        let boundary = "postern-\(UUID().uuidString)"
        var body = Data()
        func line(_ s: String) { body.append(Data((s + "\r\n").utf8)) }
        func field(_ name: String, _ value: String) {
            line("--\(boundary)")
            line("Content-Disposition: form-data; name=\"\(name)\"")
            line("")
            line(value)
        }
        field("mailboxId", mailboxId)
        if let uploadId { field("uploadId", uploadId) }
        if let data {
            let safeName = filename.replacingOccurrences(of: "\"", with: "'").replacingOccurrences(of: "\r", with: "").replacingOccurrences(of: "\n", with: "")
            line("--\(boundary)")
            line("Content-Disposition: form-data; name=\"file\"; filename=\"\(safeName)\"")
            line("Content-Type: \(contentType ?? "application/octet-stream")")
            line("")
            body.append(data)
            line("")
        }
        line("--\(boundary)--")
        var r = request("POST", "/api/v1/cloud-links")
        r.httpBody = body
        r.timeoutInterval = 1800
        r.setValue("multipart/form-data; boundary=\(boundary)", forHTTPHeaderField: "Content-Type")
        let answer = try await perform(r)
        do {
            return try APIJSON.decoder().decode(CloudLink.self, from: answer)
        } catch {
            throw APIError.decoding("/cloud-links: \(error)")
        }
    }
}
