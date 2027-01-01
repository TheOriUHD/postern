import Foundation

// Protocol types for writing and sending mail, contacts, invites and the outbox
// (packages/protocol/src/index.ts). Decoded leniently, the way MailStore reads everything else.

/// A sender identity: one address (and signature) of a mailbox.
public struct Identity: Codable, Sendable, Hashable, Identifiable {
    public var id: ID
    public var mailboxId: ID
    public var email: String
    public var name: String
    public var signatureHtml: String
    public var replyTo: String?
    public var isDefault: Bool
    public var sortOrder: Int
    /// All signatures, which one is for new mail and which for replies, and the placement.
    public var signatureSet: SignatureSet

    /// "sendAs" or "onBehalf" for addresses you send for someone else (shared mailboxes); nil = your own.
    public var delegation: String? = nil

    /// Default compose font (a `ComposeFonts` key); nil = the app's default (COMPOSE-HTML.md §5).
    public var composeFont: String?
    /// Default compose size in px (12, 18, 24); nil = normal.
    public var composeFontSize: Int?

    enum CodingKeys: String, CodingKey {
        case id, mailboxId, email, name, signatureHtml, replyTo, isDefault, sortOrder
        case signatures, signatureNewId, signatureReplyId, signaturePlacement, delegation, composeFont, composeFontSize
    }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(id, forKey: .id)
        try c.encode(mailboxId, forKey: .mailboxId)
        try c.encode(email, forKey: .email)
        try c.encode(name, forKey: .name)
        try c.encode(signatureHtml, forKey: .signatureHtml)
        try c.encodeIfPresent(replyTo, forKey: .replyTo)
        try c.encode(isDefault, forKey: .isDefault)
        try c.encode(sortOrder, forKey: .sortOrder)
        try c.encode(signatureSet.signatures, forKey: .signatures)
        try c.encode(signatureSet.newId, forKey: .signatureNewId)
        try c.encode(signatureSet.replyId, forKey: .signatureReplyId)
        try c.encode(signatureSet.placement, forKey: .signaturePlacement)
        try c.encodeIfPresent(composeFont, forKey: .composeFont)
        try c.encodeIfPresent(composeFontSize, forKey: .composeFontSize)
    }

    public init(id: ID, mailboxId: ID, email: String, name: String, signatureHtml: String = "", replyTo: String? = nil, isDefault: Bool = false, sortOrder: Int = 0,
                signatureSet: SignatureSet? = nil, composeFont: String? = nil, composeFontSize: Int? = nil) {
        self.signatureSet = signatureSet ?? SignatureSet(decoding: nil, newId: "", replyId: "", placement: "", legacyHTML: signatureHtml)
        self.id = id
        self.mailboxId = mailboxId
        self.email = email
        self.name = name
        self.signatureHtml = signatureHtml
        self.replyTo = replyTo
        self.isDefault = isDefault
        self.sortOrder = sortOrder
        self.composeFont = composeFont
        self.composeFontSize = composeFontSize
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(ID.self, forKey: .id)
        mailboxId = try c.string(.mailboxId)
        email = try c.string(.email)
        name = try c.string(.name)
        signatureHtml = try c.string(.signatureHtml)
        replyTo = try c.decodeIfPresent(String.self, forKey: .replyTo).flatMap { $0.isEmpty ? nil : $0 }
        isDefault = try c.bool(.isDefault)
        sortOrder = try c.int(.sortOrder)
        signatureSet = SignatureSet(decoding: try c.decodeIfPresent([Signature].self, forKey: .signatures),
                                    newId: try c.string(.signatureNewId), replyId: try c.string(.signatureReplyId),
                                    placement: try c.string(.signaturePlacement), legacyHTML: signatureHtml)
        delegation = try c.decodeIfPresent(String.self, forKey: .delegation).flatMap { $0.isEmpty ? nil : $0 }
        composeFont = try? c.decodeIfPresent(String.self, forKey: .composeFont).flatMap { $0.isEmpty ? nil : $0 }
        composeFontSize = (try? c.decodeIfPresent(Int.self, forKey: .composeFontSize)).flatMap { $0 > 0 ? $0 : nil }
    }

    /// The composer's base font for this identity (§5), from the platform's own.
    public func composeBaseFont(system: PlatformFont) -> PlatformFont {
        ComposeFonts.baseFont(key: composeFont, px: composeFontSize, system: system)
    }

    /// Sends "on behalf of" the address (From shows it, Sender is you).
    public var isOnBehalf: Bool { delegation == "onBehalf" }

    public var address: Address { Address(name: name.isEmpty ? nil : name, email: email) }
    /// "Pat Doe <pat@example.com>"
    public var label: String { name.isEmpty ? email : "\(name) <\(email)>" }
}

/// An uploaded file for a draft (POST /uploads). Inline images carry a contentId for `cid:`.
public struct Upload: Codable, Sendable, Hashable, Identifiable {
    public var id: ID
    public var filename: String
    public var contentType: String
    public var size: Int64
    public var contentId: String?
    /// Signature pictures: the size to show it at (the bitmap may be up to twice as large).
    public var width: Int?
    public var height: Int?

    enum CodingKeys: String, CodingKey { case id, filename, contentType, size, contentId, width, height }

    public init(id: ID, filename: String, contentType: String, size: Int64, contentId: String? = nil, width: Int? = nil, height: Int? = nil) {
        self.width = width
        self.height = height
        self.id = id
        self.filename = filename
        self.contentType = contentType
        self.size = size
        self.contentId = contentId
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(ID.self, forKey: .id)
        filename = try c.string(.filename)
        contentType = try c.string(.contentType, default: "application/octet-stream")
        size = Int64(try c.int(.size))
        contentId = try c.decodeIfPresent(String.self, forKey: .contentId).flatMap { $0.isEmpty ? nil : $0 }
        width = try c.decodeIfPresent(Int.self, forKey: .width).flatMap { $0 > 0 ? $0 : nil }
        height = try c.decodeIfPresent(Int.self, forKey: .height).flatMap { $0 > 0 ? $0 : nil }
    }
}

public enum ReplyMode: String, Codable, Sendable, Hashable {
    case reply, replyAll, forward
}

/// POST /drafts and PUT /drafts/{id} body (DraftInput, plus baseUpdatedAt on PUT).
public struct DraftInput: Codable, Sendable, Hashable {
    public var id: ID?
    public var identityId: ID?
    public var to: [Address]
    public var cc: [Address]
    public var bcc: [Address]
    public var subject: String
    public var html: String
    /// The body of a plain-text draft (`plainText`), or nil (the Hub derives it from `html`).
    public var text: String?
    /// A plain-text draft: `text` is the body, `html` is "" (COMPOSE-HTML.md §7).
    public var plainText: Bool?
    public var attachmentIds: [ID]
    public var replyMode: ReplyMode?
    public var inReplyToMessageId: ID?
    public var forwardOfMessageId: ID?
    public var includeOriginalAttachments: Bool?
    public var inReplyToHeader: String?
    public var referencesHeader: [String]?
    public var baseUpdatedAt: String?
    /// Ask the recipients for a read receipt (capability "readReceipts").
    public var requestReadReceipt: Bool? = nil
    /// S/MIME sign this message; nil leaves it to the sender's certificate (docs/dev/SMIME.md).
    public var sign: Bool? = nil

    public init(id: ID? = nil, identityId: ID? = nil, to: [Address] = [], cc: [Address] = [], bcc: [Address] = [], subject: String = "", html: String = "",
                attachmentIds: [ID] = [], replyMode: ReplyMode? = nil, inReplyToMessageId: ID? = nil, forwardOfMessageId: ID? = nil,
                includeOriginalAttachments: Bool? = nil, inReplyToHeader: String? = nil, referencesHeader: [String]? = nil, baseUpdatedAt: String? = nil,
                text: String? = nil, plainText: Bool? = nil) {
        self.id = id
        self.text = text
        self.plainText = plainText
        self.identityId = identityId
        self.to = to
        self.cc = cc
        self.bcc = bcc
        self.subject = subject
        self.html = html
        self.attachmentIds = attachmentIds
        self.replyMode = replyMode
        self.inReplyToMessageId = inReplyToMessageId
        self.forwardOfMessageId = forwardOfMessageId
        self.includeOriginalAttachments = includeOriginalAttachments
        self.inReplyToHeader = inReplyToHeader
        self.referencesHeader = referencesHeader
        self.baseUpdatedAt = baseUpdatedAt
    }

    enum CodingKeys: String, CodingKey {
        case id, identityId, to, cc, bcc, subject, html, text, plainText, attachmentIds, replyMode, inReplyToMessageId, forwardOfMessageId
        case includeOriginalAttachments, inReplyToHeader, referencesHeader, baseUpdatedAt, requestReadReceipt, sign
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(ID.self, forKey: .id)
        identityId = try c.decodeIfPresent(ID.self, forKey: .identityId).flatMap { $0.isEmpty ? nil : $0 }
        to = try c.list(.to)
        cc = try c.list(.cc)
        bcc = try c.list(.bcc)
        subject = try c.string(.subject)
        html = try c.string(.html)
        text = try? c.decodeIfPresent(String.self, forKey: .text)
        plainText = try? c.decodeIfPresent(Bool.self, forKey: .plainText)
        attachmentIds = try c.list(.attachmentIds)
        replyMode = try? c.decodeIfPresent(ReplyMode.self, forKey: .replyMode)
        inReplyToMessageId = try c.decodeIfPresent(ID.self, forKey: .inReplyToMessageId).flatMap { $0.isEmpty ? nil : $0 }
        forwardOfMessageId = try c.decodeIfPresent(ID.self, forKey: .forwardOfMessageId).flatMap { $0.isEmpty ? nil : $0 }
        includeOriginalAttachments = try c.decodeIfPresent(Bool.self, forKey: .includeOriginalAttachments)
        inReplyToHeader = try c.decodeIfPresent(String.self, forKey: .inReplyToHeader).flatMap { $0.isEmpty ? nil : $0 }
        referencesHeader = try c.decodeIfPresent([String].self, forKey: .referencesHeader)
        baseUpdatedAt = try c.decodeIfPresent(String.self, forKey: .baseUpdatedAt)
        requestReadReceipt = try c.decodeIfPresent(Bool.self, forKey: .requestReadReceipt)
        sign = try c.decodeIfPresent(Bool.self, forKey: .sign)
    }

    /// Omits nil keys (the Hub treats a missing key and null the same, but keeps requests small).
    public func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encodeIfPresent(id, forKey: .id)
        if let identityId { try c.encode(identityId, forKey: .identityId) } else { try c.encodeNil(forKey: .identityId) }
        try c.encode(to, forKey: .to)
        try c.encode(cc, forKey: .cc)
        try c.encode(bcc, forKey: .bcc)
        try c.encode(subject, forKey: .subject)
        try c.encode(html, forKey: .html)
        try c.encodeIfPresent(text, forKey: .text)
        if plainText == true { try c.encode(true, forKey: .plainText) }
        try c.encode(attachmentIds, forKey: .attachmentIds)
        try c.encodeIfPresent(replyMode, forKey: .replyMode)
        try c.encodeIfPresent(inReplyToMessageId, forKey: .inReplyToMessageId)
        try c.encodeIfPresent(forwardOfMessageId, forKey: .forwardOfMessageId)
        try c.encodeIfPresent(includeOriginalAttachments, forKey: .includeOriginalAttachments)
        try c.encodeIfPresent(inReplyToHeader, forKey: .inReplyToHeader)
        try c.encodeIfPresent(referencesHeader, forKey: .referencesHeader)
        try c.encodeIfPresent(baseUpdatedAt, forKey: .baseUpdatedAt)
        if requestReadReceipt == true { try c.encode(true, forKey: .requestReadReceipt) }
        try c.encodeIfPresent(sign, forKey: .sign)
    }
}

/// A saved draft (GET /drafts, POST/PUT answers, change feed entity "draft").
public struct Draft: Decodable, Sendable, Hashable, Identifiable {
    public var id: ID
    public var identityId: ID?
    public var to: [Address]
    public var cc: [Address]
    public var bcc: [Address]
    public var subject: String
    public var html: String
    /// Body of a plain-text draft (COMPOSE-HTML.md §7).
    public var text: String
    public var plainText: Bool
    public var attachments: [Upload]
    public var replyMode: ReplyMode?
    public var inReplyToMessageId: ID?
    public var forwardOfMessageId: ID?
    public var includeOriginalAttachments: Bool
    public var inReplyToHeader: String?
    public var referencesHeader: [String]
    public var threadId: ID?
    public var requestReadReceipt: Bool
    public var sign: Bool?
    /// The server's own string, sent back verbatim as baseUpdatedAt (no precision lost).
    public var updatedAtRaw: String
    public var updatedAt: Date
    public var createdAt: Date

    enum CodingKeys: String, CodingKey {
        case id, identityId, to, cc, bcc, subject, html, text, plainText, attachments, replyMode, inReplyToMessageId, forwardOfMessageId
        case includeOriginalAttachments, inReplyToHeader, referencesHeader, threadId, updatedAt, createdAt, requestReadReceipt, sign
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(ID.self, forKey: .id)
        identityId = try c.decodeIfPresent(ID.self, forKey: .identityId).flatMap { $0.isEmpty ? nil : $0 }
        to = try c.list(.to)
        cc = try c.list(.cc)
        bcc = try c.list(.bcc)
        subject = try c.string(.subject)
        html = try c.string(.html)
        text = (try? c.decodeIfPresent(String.self, forKey: .text)) ?? ""
        plainText = (try? c.decodeIfPresent(Bool.self, forKey: .plainText)) ?? false
        attachments = try c.list(.attachments)
        replyMode = try? c.decodeIfPresent(ReplyMode.self, forKey: .replyMode)
        inReplyToMessageId = try c.decodeIfPresent(ID.self, forKey: .inReplyToMessageId).flatMap { $0.isEmpty ? nil : $0 }
        forwardOfMessageId = try c.decodeIfPresent(ID.self, forKey: .forwardOfMessageId).flatMap { $0.isEmpty ? nil : $0 }
        includeOriginalAttachments = try c.bool(.includeOriginalAttachments)
        inReplyToHeader = try c.decodeIfPresent(String.self, forKey: .inReplyToHeader).flatMap { $0.isEmpty ? nil : $0 }
        referencesHeader = try c.list(.referencesHeader)
        threadId = try c.decodeIfPresent(ID.self, forKey: .threadId).flatMap { $0.isEmpty ? nil : $0 }
        requestReadReceipt = try c.bool(.requestReadReceipt)
        sign = try? c.decodeIfPresent(Bool.self, forKey: .sign)
        updatedAtRaw = try c.string(.updatedAt)
        updatedAt = APIJSON.parseDate(updatedAtRaw) ?? Date(timeIntervalSince1970: 0)
        createdAt = try c.date(.createdAt) ?? updatedAt
    }

    /// The draft as a PUT body, based on this version.
    public var input: DraftInput {
        var d = DraftInput(id: id, identityId: identityId, to: to, cc: cc, bcc: bcc, subject: subject, html: html, attachmentIds: attachments.map(\.id),
                   replyMode: replyMode, inReplyToMessageId: inReplyToMessageId, forwardOfMessageId: forwardOfMessageId,
                   includeOriginalAttachments: includeOriginalAttachments ? true : nil, inReplyToHeader: inReplyToHeader,
                   referencesHeader: referencesHeader.isEmpty ? nil : referencesHeader, baseUpdatedAt: updatedAtRaw,
                   text: plainText ? text : nil, plainText: plainText ? true : nil)
        d.requestReadReceipt = requestReadReceipt ? true : nil
        d.sign = sign
        return d
    }

    public var isEmpty: Bool {
        to.isEmpty && cc.isEmpty && bcc.isEmpty && subject.isEmpty && attachments.isEmpty
            && (plainText ? text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty : DraftHTML.split(html, reply: replyMode != nil).bodyIsEmpty)
    }
}

/// POST /drafts/{id}/send body. The engine reads only these three fields.
public struct SendRequest: Encodable, Sendable, Hashable {
    public var sendAt: Date?
    public var undoSeconds: Int?
    public var followUpAt: Date?
    /// Send and archive: the engine archives the conversation once the message has gone out.
    public var archive: Bool

    public init(sendAt: Date? = nil, undoSeconds: Int? = nil, followUpAt: Date? = nil, archive: Bool = false) {
        self.sendAt = sendAt
        self.undoSeconds = undoSeconds
        self.followUpAt = followUpAt
        self.archive = archive
    }

    enum CodingKeys: String, CodingKey { case sendAt, undoSeconds, followUpAt, archive }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encodeIfPresent(sendAt.map(APIJSON.formatDate), forKey: .sendAt)
        try c.encodeIfPresent(undoSeconds, forKey: .undoSeconds)
        try c.encodeIfPresent(followUpAt.map(APIJSON.formatDate), forKey: .followUpAt)
        if archive { try c.encode(true, forKey: .archive) }
    }
}

/// A message on its way out (GET /outbox, send answers, change feed entity "outbox").
public struct OutboxItem: Decodable, Sendable, Hashable, Identifiable {
    public enum Status: String, Sendable, Hashable { case scheduled, sending, sent, failed, canceled }

    public var id: ID
    public var owner: String?
    public var draftId: ID
    public var identityId: ID
    public var subject: String
    public var to: [Address]
    public var status: Status
    public var sendAt: Date
    public var isUndoWindow: Bool
    public var error: String?
    /// Failed only: it may have been delivered; sending it again asks first.
    public var maybeSent: Bool
    public var sentMessageId: ID?
    public var createdAt: Date
    /// The conversation is archived once this is sent.
    public var archive: Bool

    enum CodingKeys: String, CodingKey { case id, owner, draftId, identityId, subject, to, status, sendAt, isUndoWindow, error, maybeSent, sentMessageId, createdAt, archive }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(ID.self, forKey: .id)
        owner = try c.decodeIfPresent(String.self, forKey: .owner)
        draftId = try c.string(.draftId)
        identityId = try c.string(.identityId)
        subject = try c.string(.subject)
        to = try c.list(.to)
        status = try c.lenient(.status, fallback: Status.scheduled)
        sendAt = try c.date(.sendAt) ?? Date()
        isUndoWindow = try c.bool(.isUndoWindow)
        error = try c.decodeIfPresent(String.self, forKey: .error).flatMap { $0.isEmpty ? nil : $0 }
        maybeSent = try c.bool(.maybeSent)
        sentMessageId = try c.decodeIfPresent(String.self, forKey: .sentMessageId).flatMap { $0.isEmpty ? nil : $0 }
        createdAt = try c.date(.createdAt) ?? sendAt
        archive = try c.bool(.archive)
    }

    /// Still waiting to go out (scheduled or failed), and not just inside the undo window.
    public var isPending: Bool { status == .scheduled || status == .failed || status == .sending }
}

public struct Contact: Decodable, Sendable, Hashable, Identifiable {
    public var id: ID
    public var name: String?
    public var emails: [String]
    public var vip: Bool
    public var blocked: Bool
    public var allowImages: Bool
    public var screening: String
    public var messageCount: Int
    public var sentCount: Int
    public var lastContactedAt: Date?
    /// Provider address-book data (capability "providerContacts"): "mail", "google", "microsoft", "carddav".
    public var sources: [String]
    public var phones: [ContactPhone]
    public var company: String?
    public var jobTitle: String?
    public var addresses: [ContactPostalAddress]
    public var birthday: String?
    public var webUrl: String?

    enum CodingKeys: String, CodingKey {
        case id, name, emails, vip, blocked, allowImages, screening, messageCount, sentCount, lastContactedAt
        case sources, phones, company, jobTitle, addresses, birthday, webUrl
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(ID.self, forKey: .id)
        name = try c.decodeIfPresent(String.self, forKey: .name).flatMap { $0.isEmpty ? nil : $0 }
        emails = try c.list(.emails)
        vip = try c.bool(.vip)
        blocked = try c.bool(.blocked)
        allowImages = try c.bool(.allowImages)
        screening = try c.string(.screening, default: "none")
        messageCount = try c.int(.messageCount)
        sentCount = try c.int(.sentCount)
        lastContactedAt = try c.date(.lastContactedAt)
        sources = (try? c.list(.sources)) ?? []
        phones = (try? c.list(.phones)) ?? []
        company = try c.decodeIfPresent(String.self, forKey: .company).flatMap { $0.isEmpty ? nil : $0 }
        jobTitle = try c.decodeIfPresent(String.self, forKey: .jobTitle).flatMap { $0.isEmpty ? nil : $0 }
        addresses = (try? c.list(.addresses)) ?? []
        birthday = try c.decodeIfPresent(String.self, forKey: .birthday).flatMap { $0.isEmpty ? nil : $0 }
        webUrl = try c.decodeIfPresent(String.self, forKey: .webUrl).flatMap { $0.isEmpty ? nil : $0 }
    }
}

public struct CalendarInvite: Decodable, Sendable, Hashable {
    public struct Attendee: Decodable, Sendable, Hashable {
        public var name: String?
        public var email: String
        public var status: String
    }

    public var method: String
    public var uid: String
    public var summary: String
    public var start: Date
    public var end: Date?
    public var allDay: Bool
    public var location: String?
    public var organizer: Address?
    public var attendees: [Attendee]
    public var myStatus: String?
    /// The invite is about one occurrence of a repeating event (its original start).
    public var recurrenceId: Date?
    public var recurring: Bool
    /// "FREQ=WEEKLY;BYDAY=MO" as sent.
    public var rrule: String?
    public var description: String?
    /// The organizer's IANA zone (start/end are instants either way).
    public var timeZone: String?
    /// A COUNTER: someone proposed a new time (start/end).
    public var counter: Bool

    enum CodingKeys: String, CodingKey { case method, uid, summary, start, end, allDay, location, organizer, attendees, myStatus, recurrenceId, recurring, rrule, description, timeZone, counter }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        method = try c.string(.method, default: "REQUEST")
        uid = try c.string(.uid)
        summary = try c.string(.summary)
        start = try c.date(.start) ?? Date(timeIntervalSince1970: 0)
        end = try c.date(.end)
        allDay = try c.bool(.allDay)
        location = try c.decodeIfPresent(String.self, forKey: .location).flatMap { $0.isEmpty ? nil : $0 }
        organizer = try c.decodeIfPresent(Address.self, forKey: .organizer)
        attendees = try c.list(.attendees)
        myStatus = try c.decodeIfPresent(String.self, forKey: .myStatus)
        recurrenceId = try c.date(.recurrenceId)
        rrule = try c.decodeIfPresent(String.self, forKey: .rrule).flatMap { $0.isEmpty ? nil : $0 }
        recurring = try c.bool(.recurring) || rrule != nil
        description = try c.decodeIfPresent(String.self, forKey: .description).flatMap { $0.isEmpty ? nil : $0 }
        timeZone = try c.decodeIfPresent(String.self, forKey: .timeZone).flatMap { $0.isEmpty ? nil : $0 }
        counter = try c.bool(.counter)
    }

    public var canRespond: Bool { method == "REQUEST" }
    public var isCanceled: Bool { method == "CANCEL" }
}

public struct ListUnsubscribe: Decodable, Sendable, Hashable {
    public var url: String?
    public var mailto: String?
    public var oneClick: Bool

    enum CodingKeys: String, CodingKey { case url, mailto, oneClick }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        url = try c.decodeIfPresent(String.self, forKey: .url)
        mailto = try c.decodeIfPresent(String.self, forKey: .mailto)
        oneClick = try c.bool(.oneClick)
    }
}

/// Split Inbox section (built-ins use their category name as id).
public struct Split: Decodable, Sendable, Hashable, Identifiable {
    public var id: ID
    public var name: String
    public var builtin: Bool
    public var enabled: Bool
    public var sortOrder: Int
    /// The search query (custom splits and saved searches).
    public var query: String?
    /// "sidebar": a saved search (smart folder) in the sidebar, view "saved:<id>"; nil or
    /// "inbox": a section of the Inbox.
    public var placement: String?

    /// The built-in tabs carry English names on the Hub; show them in the app's language.
    public var displayName: String { builtin ? Self.builtinName(id) ?? name : name }

    public static func builtinName(_ id: ID) -> String? {
        switch id {
        case "people": String(localized: "People")
        case "notifications": String(localized: "Notifications")
        case "newsletters": String(localized: "Newsletters")
        default: nil
        }
    }

    /// A saved search shown in the sidebar rather than a section of the Inbox.
    public var isSavedSearch: Bool { placement == "sidebar" }

    enum CodingKeys: String, CodingKey { case id, name, builtin, enabled, sortOrder, query, placement }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(ID.self, forKey: .id)
        name = try c.string(.name)
        builtin = try c.bool(.builtin)
        enabled = try c.bool(.enabled)
        sortOrder = try c.int(.sortOrder)
        query = try c.decodeIfPresent(String.self, forKey: .query)
        placement = try c.decodeIfPresent(String.self, forKey: .placement)
    }
}

/// A reusable reply ("template"; typed as ;shortcut in the composer).
public struct MailTemplate: Decodable, Sendable, Hashable, Identifiable {
    public var id: ID
    public var name: String
    public var shortcut: String?
    public var subject: String?
    public var html: String
    public var sortOrder: Int
    /// Files that come with the template (capability "templateAttachments").
    public var attachments: [Upload]

    enum CodingKeys: String, CodingKey { case id, name, shortcut, subject, html, sortOrder, attachments }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(ID.self, forKey: .id)
        name = try c.string(.name)
        shortcut = try c.decodeIfPresent(String.self, forKey: .shortcut).flatMap { $0.isEmpty ? nil : $0 }
        subject = try c.decodeIfPresent(String.self, forKey: .subject).flatMap { $0.isEmpty ? nil : $0 }
        html = try c.string(.html)
        sortOrder = try c.int(.sortOrder)
        attachments = (try? c.list(.attachments)) ?? []
    }
}

/// GET /search/suggest entries.
public struct SearchSuggestion: Decodable, Sendable, Hashable {
    public var kind: String
    public var label: String
    public var insert: String

    public init(kind: String, label: String, insert: String) {
        self.kind = kind
        self.label = label
        self.insert = insert
    }
}

/// A notification the engine relays over the WebSocket (protocol MailNotification).
public struct MailNotification: Decodable, Sendable, Hashable {
    public var id: String
    public var kind: String
    public var threadId: ID?
    public var messageId: ID?
    public var mailboxId: ID?
    /// Who sent it (new mail only).
    public var from: Address?
    public var title: String
    public var body: String
    /// The Message-ID header (without <>), to find this device's own thread for it.
    public var messageIdHeader: String?
    /// The mailbox's sound (protocol MailboxSound): absent = "default", "none" = silent.
    public var sound: String?
    /// A summary of mail that got no notification of its own: how many (threadId is absent).
    public var count: Int?

    /// The bundled sound file for this notification ("chime.wav"), "default" for the system
    /// sound, nil when it should be silent.
    public var soundFile: String? { NotificationSound.file(for: sound) }

    /// The identifier a delivered notification gets: per message, so a newer one never
    /// replaces an older one of the same conversation; summaries share one ("summary") so a
    /// newer summary replaces the older.
    public var notificationIdentifier: String { NotificationSound.identifier(messageId: messageId, count: count, fallback: id) }
}

/// Notification sounds and identifiers, shared by the Mac app, the iPhone app and its
/// notification service extension (protocol MailboxSound / RelayPushPayload.sound).
public enum NotificationSound {
    /// The sounds bundled with every app (apps/shared/sounds).
    public static let bundled = ["chime", "bell", "ping"]

    /// "chime" / "chime.wav" → "chime.wav"; "default" or absent → "default"; "none" → nil.
    public static func file(for sound: String?) -> String? {
        guard let s = sound?.trimmingCharacters(in: .whitespaces).lowercased(), !s.isEmpty, s != "default" else { return "default" }
        if s == "none" { return nil }
        let name = s.hasSuffix(".wav") ? String(s.dropLast(4)) : s
        return bundled.contains(name) ? "\(name).wav" : "default"
    }

    public static let summaryIdentifier = "summary"

    public static func identifier(messageId: String?, count: Int?, fallback: String) -> String {
        if let count, count > 0 { return summaryIdentifier }
        if let messageId, !messageId.isEmpty { return "msg-\(messageId)" }
        return fallback
    }
}

/// GET /messages/{id}/headers: where a message came from and its header lines (protocol MessageHeaders).
public struct MessageHeaders: Decodable, Sendable, Hashable {
    public struct Origin: Decodable, Sendable, Hashable {
        /// The sending domain (envelope sender) and the domain whose DKIM signature verified.
        public var mailedBy: String?
        public var signedBy: String?
        /// pass, fail, softfail, neutral, none, …; nil when the receiving server said nothing.
        public var spf: String?
        public var dkim: String?
        public var dmarc: String?
        /// Whether it reached the receiving provider over TLS; nil when the headers don't say.
        public var encrypted: Bool?
        public var returnPath: String?
        public var listId: String?
        public var mailer: String?
    }
    public struct Line: Decodable, Sendable, Hashable {
        public var name: String
        public var value: String
    }
    public var origin: Origin
    public var headers: [Line]
}
