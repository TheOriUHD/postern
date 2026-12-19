import Foundation

// Reading depth and import/export (batch 2D): signatures, attached messages, import jobs.
// Mirrors of packages/protocol/src/index.ts; older Hubs leave these out.

/// A PGP or S/MIME signature as the Hub checked it.
public struct MessageSignature: Codable, Sendable, Hashable {
    public enum Kind: String, Codable, Sendable, Hashable { case pgp, smime }
    public enum Status: String, Codable, Sendable, Hashable { case valid, invalid, untrusted, unknownKey }

    public var kind: Kind
    public var status: Status
    /// "Name <email>" or the email from the certificate / key UID.
    public var signer: String?
    public var email: String?
    /// PGP fingerprint, or the S/MIME certificate's SHA-256 fingerprint (hex, upper case).
    public var keyId: String?
    /// English technical detail ("certificate expired 2025-03-01").
    public var detail: String?

    public init(kind: Kind, status: Status, signer: String? = nil, email: String? = nil, keyId: String? = nil, detail: String? = nil) {
        self.kind = kind
        self.status = status
        self.signer = signer
        self.email = email
        self.keyId = keyId
        self.detail = detail
    }

    enum CodingKeys: String, CodingKey { case kind, status, signer, email, keyId, detail }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        kind = try c.lenient(.kind, fallback: Kind.pgp)
        // A status this build doesn't know is shown as the most cautious one.
        status = try c.lenient(.status, fallback: Status.invalid)
        signer = try c.decodeIfPresent(String.self, forKey: .signer).flatMap { $0.isEmpty ? nil : $0 }
        email = try c.decodeIfPresent(String.self, forKey: .email).flatMap { $0.isEmpty ? nil : $0 }
        keyId = try c.decodeIfPresent(String.self, forKey: .keyId).flatMap { $0.isEmpty ? nil : $0 }
        detail = try c.decodeIfPresent(String.self, forKey: .detail).flatMap { $0.isEmpty ? nil : $0 }
    }
}

/// A file inside an attached message.
public struct EmbeddedAttachment: Decodable, Sendable, Hashable, Identifiable {
    public var id: ID
    public var filename: String
    public var contentType: String
    public var size: Int64
    public var inline: Bool
    /// Itself a message (open it with `APIClient.embeddedMessage`).
    public var message: Bool
    /// Signed, relative to the Hub origin; works without a session.
    public var url: String

    enum CodingKeys: String, CodingKey { case id, filename, contentType, size, inline, message, url }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(ID.self, forKey: .id)
        filename = try c.string(.filename)
        contentType = try c.string(.contentType)
        size = try c.decodeIfPresent(Int64.self, forKey: .size) ?? 0
        inline = try c.bool(.inline)
        message = try c.bool(.message)
        url = try c.string(.url)
    }

    /// As an `Attachment`, for the views that list and download attachments.
    public var asAttachment: Attachment {
        Attachment(id: id, filename: filename, contentType: contentType, size: size, inline: inline, message: message)
    }
}

/// A message attached to another one (GET /attachments/{id}/message).
public struct EmbeddedMessage: Decodable, Sendable, Hashable {
    public var subject: String
    public var from: Address
    public var to: [Address]
    public var cc: [Address]
    /// nil when the message has no usable date.
    public var date: Date?
    public var html: String?
    public var text: String?
    public var quoteLine: Int?
    public var remoteContent: MessageBody.RemoteContent
    public var trackersBlocked: Int
    public var signature: MessageSignature?
    public var attachments: [EmbeddedAttachment]

    enum CodingKeys: String, CodingKey { case subject, from, to, cc, date, html, text, quoteLine, remoteContent, trackersBlocked, signature, attachments }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        subject = try c.string(.subject)
        from = try c.decodeIfPresent(Address.self, forKey: .from) ?? Address(email: "")
        to = try c.list(.to)
        cc = try c.list(.cc)
        date = (try? c.date(.date)) ?? nil
        let h = try c.decodeIfPresent(String.self, forKey: .html)
        html = (h?.isEmpty ?? true) ? nil : h
        let t = try c.decodeIfPresent(String.self, forKey: .text)
        text = (t?.isEmpty ?? true) ? nil : t
        quoteLine = try c.decodeIfPresent(Int.self, forKey: .quoteLine)
        remoteContent = try c.lenient(.remoteContent, fallback: MessageBody.RemoteContent.none)
        trackersBlocked = try c.int(.trackersBlocked)
        signature = try? c.decodeIfPresent(MessageSignature.self, forKey: .signature)
        attachments = try c.list(.attachments)
    }

    /// Its body in the shape the reading views take.
    public func body(id: ID) -> MessageBody {
        MessageBody(messageId: id, html: html, text: text, remoteContent: remoteContent, trackersBlocked: trackersBlocked, quoteLine: quoteLine, signature: signature)
    }

    /// Files a reader sees (inline pictures are part of the body).
    public var fileAttachments: [EmbeddedAttachment] { attachments.filter { !$0.inline } }
}

/// What an import reads.
public enum ImportFormat: String, Codable, Sendable, Hashable, CaseIterable {
    case mbox, eml, pst

    /// The format of a file by its extension (nil: not something Postern imports).
    public init?(fileExtension ext: String) {
        switch ext.lowercased() {
        case "mbox", "mbx": self = .mbox
        case "eml": self = .eml
        case "pst": self = .pst
        default: return nil
        }
    }
}

/// An import on the Hub (POST /import, then data, then finish).
public struct ImportJob: Decodable, Sendable, Hashable, Identifiable {
    public enum State: String, Decodable, Sendable, Hashable { case uploading, running, done, failed, cancelled }

    public var id: ID
    public var folderId: ID
    public var format: ImportFormat
    public var state: State
    /// Bytes received so far.
    public var received: Int64
    public var imported: Int
    public var failed: Int
    /// Messages found, once known.
    public var total: Int?
    public var error: String?

    public var isFinished: Bool { state == .done || state == .failed || state == .cancelled }

    enum CodingKeys: String, CodingKey { case id, folderId, format, state, received, imported, failed, total, error }

    public init(id: ID, folderId: ID, format: ImportFormat, state: State, received: Int64 = 0, imported: Int = 0, failed: Int = 0, total: Int? = nil, error: String? = nil) {
        self.id = id
        self.folderId = folderId
        self.format = format
        self.state = state
        self.received = received
        self.imported = imported
        self.failed = failed
        self.total = total
        self.error = error
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(ID.self, forKey: .id)
        folderId = try c.string(.folderId)
        format = try c.lenient(.format, fallback: ImportFormat.mbox)
        state = try c.lenient(.state, fallback: State.running)
        received = try c.decodeIfPresent(Int64.self, forKey: .received) ?? 0
        imported = try c.int(.imported)
        failed = try c.int(.failed)
        total = try c.decodeIfPresent(Int.self, forKey: .total)
        error = try c.decodeIfPresent(String.self, forKey: .error).flatMap { $0.isEmpty ? nil : $0 }
    }
}
