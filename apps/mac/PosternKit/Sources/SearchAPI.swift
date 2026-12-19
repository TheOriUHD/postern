import Foundation

// Search depth (protocol: TopResults, ServerSearchRequest/Result, saved searches, the
// attachment list). Each call is offered only when HubInfo has its capability.

/// GET /search/top: the best matches by relevance.
public struct TopResults: Decodable, Sendable {
    public var threads: [ThreadSummary]

    enum CodingKeys: String, CodingKey { case threads }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        threads = try c.list(.threads)
    }
}

/// POST /search/server body.
public struct ServerSearchRequest: Encodable, Sendable, Hashable {
    public var q: String
    public var space: ID?
    /// One id, or several joined by commas.
    public var mailbox: String?
    public var limit: Int?

    public init(q: String, space: ID? = nil, mailbox: String? = nil, limit: Int? = nil) {
        self.q = q
        self.space = space
        self.mailbox = mailbox
        self.limit = limit
    }
}

/// POST /search/server answer: the conversations the providers found, and how each mailbox did.
public struct ServerSearchResult: Decodable, Sendable {
    public struct MailboxStatus: Decodable, Sendable, Hashable, Identifiable {
        public enum Status: String, Sendable { case searched, unsupported, failed }
        public var mailboxId: ID
        public var status: Status
        public var matches: Int?
        public var error: String?
        public var id: ID { mailboxId }

        enum CodingKeys: String, CodingKey { case mailboxId, status, matches, error }

        public init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            mailboxId = try c.decode(ID.self, forKey: .mailboxId)
            status = Status(rawValue: try c.string(.status)) ?? .failed
            matches = try c.decodeIfPresent(Int.self, forKey: .matches)
            error = try c.decodeIfPresent(String.self, forKey: .error)
        }
    }

    public var threads: [ThreadSummary]
    public var mailboxes: [MailboxStatus]

    enum CodingKeys: String, CodingKey { case threads, mailboxes }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        threads = try c.list(.threads)
        mailboxes = try c.list(.mailboxes)
    }

    /// Mailboxes that failed or can't search, for a short note under the results.
    public var problems: [MailboxStatus] { mailboxes.filter { $0.status != .searched } }
}

/// What kind of file an attachment is (protocol AttachmentKind).
public enum AttachmentKind: String, Sendable, CaseIterable, Identifiable {
    case all, image, pdf, document, spreadsheet, presentation, archive, audio, video, other
    public var id: String { rawValue }

    /// The filters the Attachments view offers, in order.
    public static let filters: [AttachmentKind] = [.all, .image, .pdf, .document, .spreadsheet, .presentation, .archive, .other]
}

/// One file of the attachment list: the attachment and the message it came with.
public struct AttachmentListItem: Decodable, Sendable, Hashable, Identifiable {
    public var attachment: Attachment
    public var kind: AttachmentKind
    public var messageId: ID
    public var threadId: ID
    public var mailboxId: ID
    public var from: Address
    public var subject: String
    public var date: Date

    public var id: ID { attachment.id }
    public var filename: String { attachment.filename }
    public var contentType: String { attachment.contentType }
    public var size: Int64 { attachment.size }

    enum CodingKeys: String, CodingKey { case kind, messageId, threadId, mailboxId, from, subject, date }

    public init(from decoder: Decoder) throws {
        attachment = try Attachment(from: decoder)
        let c = try decoder.container(keyedBy: CodingKeys.self)
        kind = AttachmentKind(rawValue: try c.string(.kind)) ?? .other
        messageId = try c.string(.messageId)
        threadId = try c.string(.threadId)
        mailboxId = try c.string(.mailboxId)
        from = try c.decodeIfPresent(Address.self, forKey: .from) ?? Address(name: nil, email: "")
        subject = try c.string(.subject)
        date = try c.date(.date) ?? Date(timeIntervalSince1970: 0)
    }
}

/// GET /attachments answer.
public struct AttachmentPage: Decodable, Sendable {
    public var attachments: [AttachmentListItem]
    public var nextCursor: String?

    enum CodingKeys: String, CodingKey { case attachments, nextCursor }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        attachments = try c.list(.attachments)
        let n = try c.decodeIfPresent(String.self, forKey: .nextCursor)
        nextCursor = (n?.isEmpty ?? true) ? nil : n
    }
}

/// What the attachment list shows.
public struct AttachmentFilter: Hashable, Sendable {
    public var kind: AttachmentKind
    /// Part of the sender's address or name.
    public var from: String
    /// Part of the file name.
    public var q: String
    public var space: ID?
    public var mailbox: ID?

    public init(kind: AttachmentKind = .all, from: String = "", q: String = "", space: ID? = nil, mailbox: ID? = nil) {
        self.kind = kind
        self.from = from
        self.q = q
        self.space = space
        self.mailbox = mailbox
    }
}

extension APIClient {
    // MARK: Search depth

    /// GET /search/top (capability "searchTop"): at most `limit` best matches, empty without free text.
    public func searchTop(_ q: String, space: ID? = nil, mailbox: ID? = nil, limit: Int = 3) async throws -> [ThreadSummary] {
        var query: [URLQueryItem] = [.init(name: "q", value: q), .init(name: "limit", value: String(limit))]
        if let space { query.append(.init(name: "space", value: space)) }
        if let mailbox { query.append(.init(name: "mailbox", value: mailbox)) }
        return try await send("GET", "/api/v1/search/top", query: query, as: TopResults.self).threads
    }

    /// POST /search/server (capability "searchServer"): asks the mail providers. Takes seconds.
    public func searchServer(_ request: ServerSearchRequest) async throws -> ServerSearchResult {
        var r = self.request("POST", "/api/v1/search/server", body: try APIJSON.encoder().encode(request))
        r.timeoutInterval = 120
        let data = try await perform(r)
        do {
            return try APIJSON.decoder().decode(ServerSearchResult.self, from: data)
        } catch {
            throw APIError.decoding("/search/server: \(error)")
        }
    }

    /// GET /attachments (capability "attachmentList"): one page, newest message first.
    public func attachmentList(_ filter: AttachmentFilter, cursor: String? = nil, limit: Int = 50) async throws -> AttachmentPage {
        var query: [URLQueryItem] = [.init(name: "limit", value: String(limit))]
        if filter.kind != .all { query.append(.init(name: "kind", value: filter.kind.rawValue)) }
        let from = filter.from.trimmingCharacters(in: .whitespaces)
        if !from.isEmpty { query.append(.init(name: "from", value: from)) }
        let q = filter.q.trimmingCharacters(in: .whitespaces)
        if !q.isEmpty { query.append(.init(name: "q", value: q)) }
        if let space = filter.space { query.append(.init(name: "space", value: space)) }
        if let mailbox = filter.mailbox { query.append(.init(name: "mailbox", value: mailbox)) }
        if let cursor { query.append(.init(name: "cursor", value: cursor)) }
        return try await send("GET", "/api/v1/attachments", query: query)
    }

    // MARK: Saved searches

    /// POST /splits with placement "sidebar" (capability "savedSearches").
    public func createSavedSearch(name: String, query: String) async throws -> Split {
        struct Body: Encodable { var id: ID; var name: String; var query: String; var enabled = true; var placement = "sidebar" }
        return try await send("POST", "/api/v1/splits", json: Body(id: SettingsID.new("spl"), name: name, query: query), as: SplitAnswer.self).split
    }

    /// PATCH /splits/{id}: rename, change the query, or move between the sidebar and the Inbox.
    public func updateSavedSearch(_ id: ID, name: String? = nil, query: String? = nil, placement: String? = nil) async throws -> Split {
        var body: [String: JSONValue] = [:]
        if let name { body["name"] = .string(name) }
        if let query { body["query"] = .string(query) }
        if let placement { body["placement"] = .string(placement) }
        return try await send("PATCH", "/api/v1/splits/\(Self.escape(id))", json: body, as: SplitAnswer.self).split
    }

    // MARK: Forwarding a file

    /// Downloads a received attachment, uploads it again and saves a new draft with it
    /// ("Fwd: <filename>"), ready to open in the composer. Returns the draft.
    public func draftForwarding(_ attachment: Attachment) async throws -> Draft {
        let data = try await attachmentData(attachment.id)
        let upload = try await upload(data: data, filename: attachment.filename, contentType: attachment.contentType)
        return try await createDraft(DraftInput(subject: "Fwd: \(attachment.filename)", html: "<p></p>", attachmentIds: [upload.id]))
    }
}

/// The Hub answers a split either bare or as {split: …} (settings envelope).
private struct SplitAnswer: Decodable {
    var split: Split

    enum CodingKeys: String, CodingKey { case split }

    init(from decoder: Decoder) throws {
        if let c = try? decoder.container(keyedBy: CodingKeys.self), let s = try? c.decode(Split.self, forKey: .split) {
            split = s
        } else {
            split = try Split(from: decoder)
        }
    }
}
