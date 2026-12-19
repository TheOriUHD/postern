import Foundation
import UniformTypeIdentifiers

/// Compose, outbox, contacts, attachments and the other mail calls beyond reading
/// (paths as the engine serves them; see docs/dev/CONTRACT.md and packages/protocol).
extension APIClient {
    // MARK: Drafts

    /// GET /threads/lookup?messageIdHeader=: this device's thread for a Message-ID (nil: none).
    public func lookupThread(messageIdHeader: String) async throws -> ID? {
        struct Lookup: Decodable { var threadId: String? }
        let r: Lookup = try await send("GET", "/api/v1/threads/lookup", query: [URLQueryItem(name: "messageIdHeader", value: messageIdHeader)])
        return r.threadId
    }

    public func drafts() async throws -> [Draft] {
        struct R: Decodable { var drafts: [Draft]? }
        return try await send("GET", "/api/v1/drafts", as: R.self).drafts ?? []
    }

    public func createDraft(_ input: DraftInput) async throws -> Draft {
        try await send("POST", "/api/v1/drafts", json: input)
    }

    /// 409 `conflict` when the stored draft is newer than `input.baseUpdatedAt`.
    public func updateDraft(_ id: ID, _ input: DraftInput) async throws -> Draft {
        try await send("PUT", "/api/v1/drafts/\(Self.escape(id))", json: input)
    }

    public func deleteDraft(_ id: ID) async throws {
        try await sendNoContent("DELETE", "/api/v1/drafts/\(Self.escape(id))")
    }

    /// Queues a saved draft. The engine sends after the undo window, or at `sendAt`.
    public func sendDraft(_ id: ID, _ request: SendRequest) async throws -> OutboxItem {
        try await send("POST", "/api/v1/drafts/\(Self.escape(id))/send", json: request)
    }

    /// `plainText`: the answer's `text` holds the quote and signature as plain text, `html` is "" (COMPOSE-HTML.md §7).
    public func prefill(mode: ReplyMode, messageId: ID, plainText: Bool = false) async throws -> DraftInput {
        struct Body: Encodable { var mode: String; var messageId: String; var plainText: Bool? }
        return try await send("POST", "/api/v1/compose/prefill", json: Body(mode: mode.rawValue, messageId: messageId, plainText: plainText ? true : nil))
    }

    /// Smart From: the identity you usually write to these people from (nil: no opinion).
    public func suggestIdentity(to: [Address]) async throws -> ID? {
        struct Body: Encodable { var to: [Address] }
        struct R: Decodable { var identityId: String? }
        return try await send("POST", "/api/v1/compose/identity", json: Body(to: to), as: R.self).identityId
    }

    // MARK: Outbox

    public func outbox() async throws -> [OutboxItem] {
        struct R: Decodable { var items: [OutboxItem]? }
        return try await send("GET", "/api/v1/outbox", as: R.self).items ?? []
    }

    /// Calls a message back (undo send, or stop a scheduled one); it returns to the drafts.
    public func cancelOutbox(_ id: ID) async throws -> Draft {
        try await send("POST", "/api/v1/outbox/\(Self.escape(id))/cancel")
    }

    public func sendNow(_ id: ID) async throws -> OutboxItem {
        try await send("POST", "/api/v1/outbox/\(Self.escape(id))/send-now")
    }

    // MARK: Uploads and attachments

    /// POST /uploads (multipart, field "file", "inline=1" for pictures in the text).
    public func upload(data: Data, filename: String, contentType: String?, inline: Bool = false, signature: SignaturePictureKind? = nil) async throws -> Upload {
        let boundary = "postern-\(UUID().uuidString)"
        var body = Data()
        func line(_ s: String) { body.append(Data((s + "\r\n").utf8)) }
        if let signature {
            // A signature picture: the Hub re-encodes it and keeps it for signatures.
            line("--\(boundary)")
            line("Content-Disposition: form-data; name=\"signature\"")
            line("")
            line(signature.rawValue)
        }
        if inline {
            line("--\(boundary)")
            line("Content-Disposition: form-data; name=\"inline\"")
            line("")
            line("1")
        }
        let type = contentType ?? UTType(filenameExtension: (filename as NSString).pathExtension)?.preferredMIMEType ?? "application/octet-stream"
        let safeName = filename.replacingOccurrences(of: "\"", with: "'").replacingOccurrences(of: "\r", with: "").replacingOccurrences(of: "\n", with: "")
        line("--\(boundary)")
        line("Content-Disposition: form-data; name=\"file\"; filename=\"\(safeName)\"")
        line("Content-Type: \(type)")
        line("")
        body.append(data)
        line("")
        line("--\(boundary)--")
        var r = request("POST", "/api/v1/uploads")
        r.httpBody = body
        r.timeoutInterval = 300
        r.setValue("multipart/form-data; boundary=\(boundary)", forHTTPHeaderField: "Content-Type")
        let answer = try await perform(r)
        do {
            return try APIJSON.decoder().decode(Upload.self, from: answer)
        } catch {
            throw APIError.decoding("/uploads: \(error)")
        }
    }

    /// The bytes of a received attachment.
    public func attachmentData(_ id: ID, thumbnail: Int? = nil) async throws -> Data {
        var q: [URLQueryItem] = [.init(name: "download", value: thumbnail == nil ? "1" : nil)]
        if let thumbnail { q.append(.init(name: "thumb", value: String(thumbnail))) }
        var r = request("GET", "/api/v1/attachments/\(Self.escape(id))", query: q)
        r.timeoutInterval = 300
        r.setValue("*/*", forHTTPHeaderField: "Accept")
        return try await perform(r)
    }

    /// The icon of a company's site for sender pictures ("amazon.de"), fetched by the Hub so
    /// the device never contacts a third party. Throws for public mail services and when the
    /// site has no icon.
    public func siteIcon(_ site: String) async throws -> Data {
        var r = request("GET", "/api/v1/proxy/site-icon", query: [.init(name: "site", value: site)])
        r.setValue("image/*", forHTTPHeaderField: "Accept")
        return try await perform(r)
    }

    /// A sender's BIMI logo (protocol Message.brand.logo: a signed Hub-relative URL serving
    /// SVG). The bytes; callers cache them per URL.
    public func brandLogo(_ logo: String) async throws -> Data {
        var r: URLRequest
        if let abs = URL(string: logo), let scheme = abs.scheme?.lowercased(), scheme == "https" || scheme == "http" {
            r = URLRequest(url: abs)
            r.setValue(APIClient.clientKind, forHTTPHeaderField: "X-MC-Client")
        } else {
            let parts = URLComponents(string: logo)
            r = request("GET", parts?.path ?? logo, query: parts?.queryItems ?? [])
        }
        r.setValue("image/svg+xml, image/*", forHTTPHeaderField: "Accept")
        return try await perform(r)
    }

    /// The bytes of a file uploaded for a draft (to show it again).
    public func uploadData(_ id: ID) async throws -> Data {
        var r = request("GET", "/api/v1/uploads/\(Self.escape(id))")
        r.setValue("*/*", forHTTPHeaderField: "Accept")
        return try await perform(r)
    }

    /// The message as it arrived (message/rfc822).
    public func rawMessage(_ id: ID) async throws -> Data {
        var r = request("GET", "/api/v1/messages/\(Self.escape(id))/raw")
        r.timeoutInterval = 120
        r.setValue("message/rfc822, */*", forHTTPHeaderField: "Accept")
        return try await perform(r)
    }

    // MARK: Contacts and search

    public func contacts(matching q: String, limit: Int = 8) async throws -> [Contact] {
        struct R: Decodable { var contacts: [Contact]? }
        return try await send("GET", "/api/v1/contacts", query: [.init(name: "q", value: q), .init(name: "limit", value: String(limit))], as: R.self).contacts ?? []
    }

    /// The contact behind one address, when the Hub knows it.
    public func contact(email: String) async throws -> Contact? {
        try await contacts(matching: email, limit: 5).first { $0.emails.contains { $0.caseInsensitiveCompare(email) == .orderedSame } }
    }

    public func messageHeaders(_ id: ID) async throws -> MessageHeaders {
        try await send("GET", "/api/v1/messages/\(Self.escape(id))/headers")
    }

    public func searchSuggestions(_ q: String) async throws -> [SearchSuggestion] {
        struct R: Decodable { var suggestions: [SearchSuggestion]? }
        return try await send("GET", "/api/v1/search/suggest", query: [.init(name: "q", value: q)], as: R.self).suggestions ?? []
    }

    public func counts(space: ID?, mailbox: ID? = nil) async throws -> Counts {
        var query: [URLQueryItem] = []
        if let space { query.append(.init(name: "space", value: space)) }
        if let mailbox { query.append(.init(name: "mailbox", value: mailbox)) }
        return try await send("GET", "/api/v1/counts", query: query)
    }

    /// Asks the engine to look for new mail now (all mailboxes, or one).
    public func checkMail(mailbox: ID? = nil) async throws {
        _ = try await startMailCheck(mailbox: mailbox)
    }

    func startMailCheck(mailbox: ID?) async throws -> [ID] {
        struct Body: Encodable { var mailboxId: String? }
        struct Check: Decodable { var mailboxIds: [ID] }
        let check: Check = try await send("POST", "/api/v1/mailboxes/check", json: Body(mailboxId: mailbox))
        return check.mailboxIds
    }

    /// PATCH /folders/{id}: the folder's own preferences (protocol FolderPref). Direct-mode
    /// engines forward them to the Hub like the other preferences.
    public func updateFolder(_ id: ID, favorite: Bool? = nil, hidden: Bool? = nil, notify: Bool? = nil) async throws -> Folder {
        var body: [String: JSONValue] = [:]
        if let favorite { body["favorite"] = .bool(favorite) }
        if let hidden { body["hidden"] = .bool(hidden) }
        if let notify { body["notify"] = .bool(notify) }
        return try await send("PATCH", "/api/v1/folders/\(Self.escape(id))", json: body)
    }

    /// Runs commands and returns each result (thread.unsubscribe answers with data).
    public func runReturningResults(_ commands: [MailCommand]) async throws -> CommandBatchResult {
        try await run(commands)
    }

    func sendNoContentOrJSON(_ method: String, _ path: String, json: (any Encodable)? = nil) async throws {
        let body = try json.map { try APIJSON.encoder().encode($0) }
        _ = try await perform(request(method, path, body: body))
    }
}

extension APIError {
    /// A 409 conflict on a draft carries the stored version in details.draft.
    public var isConflict: Bool { status == 409 }
    public var isNotFound: Bool { status == 404 }
}
