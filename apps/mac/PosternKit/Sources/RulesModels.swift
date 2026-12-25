import Foundation

// Rules (protocol "Rules, splits, templates" and RULES-PLAN): conditions, steps, the activity
// log, captured mail, the sending queue, rule settings and alerts. Conditions and steps are
// tagged unions on the wire ({"kind": …} / {"type": …}); optional fields are left out exactly
// where the protocol leaves them out.

// MARK: - Conditions

public enum RuleAddressPart: String, Codable, Sendable, CaseIterable { case from, to, cc, replyTo = "reply_to", anyRecipient = "any_recipient" }
public enum RuleAddressOp: String, Codable, Sendable, CaseIterable { case contains, notContains = "not_contains", equals, domain, regex }
public enum RuleTextPart: String, Codable, Sendable, CaseIterable { case subject, body, attachmentName = "attachment_name" }
public enum RuleTextOp: String, Codable, Sendable, CaseIterable { case contains, notContains = "not_contains", equals, startsWith = "starts_with", endsWith = "ends_with", regex }
public enum RuleHeaderOp: String, Codable, Sendable, CaseIterable { case exists, notExists = "not_exists", contains, equals, regex }
public enum RuleSizeOp: String, Codable, Sendable, CaseIterable { case gt, lt }

public enum RuleConditionKind: String, Codable, Sendable, CaseIterable {
    case address, text, header, hasAttachments = "has_attachments", size, receivedTime = "received_time", isReply = "is_reply", isAutomated = "is_automated"
    case age, dateRange = "date_range"
}

/// `age`: received more ("older") or less ("newer") than count units ago.
public enum RuleAgeOp: String, Codable, Sendable, CaseIterable { case older, newer }
public enum RuleAgeUnit: String, Codable, Sendable, CaseIterable { case hours, days, weeks, months }

public enum RuleCondition: Codable, Sendable, Hashable {
    case address(part: RuleAddressPart, op: RuleAddressOp, value: String)
    case text(part: RuleTextPart, op: RuleTextOp, value: String)
    /// `value` only when op is not exists / not_exists.
    case header(name: String, op: RuleHeaderOp, value: String?)
    case hasAttachments(Bool)
    case size(op: RuleSizeOp, kb: Int)
    /// Weekdays 0 = Sunday … 6 = Saturday; "HH:MM" to "HH:MM", wrapping over midnight when `to` < `from`.
    case receivedTime(days: [Int], from: String, to: String)
    case isReply(Bool)
    case isAutomated(Bool)
    /// count 1–1000. "older" is refused on newMail and send rules (use it on periodic or manual ones).
    case age(op: RuleAgeOp, count: Int, unit: RuleAgeUnit)
    /// "YYYY-MM-DD", inclusive, in the rules' time zone; at least one of them.
    case dateRange(from: String?, to: String?)
    /// A kind this build does not know: kept as it came so saving the rule does not drop it.
    case unknown(JSONValue)

    enum CodingKeys: String, CodingKey { case kind, part, op, value, name, kb, days, from, to, count, unit }

    public var kind: RuleConditionKind? {
        switch self {
        case .address: .address
        case .text: .text
        case .header: .header
        case .hasAttachments: .hasAttachments
        case .size: .size
        case .receivedTime: .receivedTime
        case .isReply: .isReply
        case .isAutomated: .isAutomated
        case .age: .age
        case .dateRange: .dateRange
        case .unknown: nil
        }
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        let kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? ""
        switch RuleConditionKind(rawValue: kind) {
        case .age:
            self = .age(op: try c.lenient(.op, fallback: .older), count: try c.int(.count), unit: try c.lenient(.unit, fallback: .days))
        case .dateRange:
            func day(_ k: CodingKeys) -> String? { (try? c.decodeIfPresent(String.self, forKey: k)).flatMap { $0 }.flatMap { $0.isEmpty ? nil : $0 } }
            self = .dateRange(from: day(.from), to: day(.to))
        case .address:
            self = .address(part: try c.lenient(.part, fallback: .from), op: try c.lenient(.op, fallback: .contains), value: try c.string(.value))
        case .text:
            self = .text(part: try c.lenient(.part, fallback: .subject), op: try c.lenient(.op, fallback: .contains), value: try c.string(.value))
        case .header:
            self = .header(name: try c.string(.name), op: try c.lenient(.op, fallback: .contains), value: try c.decodeIfPresent(String.self, forKey: .value))
        case .hasAttachments:
            self = .hasAttachments(try c.decodeIfPresent(Bool.self, forKey: .value) ?? true)
        case .size:
            self = .size(op: try c.lenient(.op, fallback: .gt), kb: try c.int(.kb))
        case .receivedTime:
            self = .receivedTime(days: try c.list(.days), from: try c.string(.from), to: try c.string(.to))
        case .isReply:
            self = .isReply(try c.decodeIfPresent(Bool.self, forKey: .value) ?? true)
        case .isAutomated:
            self = .isAutomated(try c.decodeIfPresent(Bool.self, forKey: .value) ?? true)
        case nil:
            self = .unknown(try JSONValue(from: decoder))
        }
    }

    public func encode(to encoder: Encoder) throws {
        if case .unknown(let raw) = self {
            try raw.encode(to: encoder)
            return
        }
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(kind!.rawValue, forKey: .kind)
        switch self {
        case let .address(part, op, value):
            try c.encode(part, forKey: .part)
            try c.encode(op, forKey: .op)
            try c.encode(value, forKey: .value)
        case let .text(part, op, value):
            try c.encode(part, forKey: .part)
            try c.encode(op, forKey: .op)
            try c.encode(value, forKey: .value)
        case let .header(name, op, value):
            try c.encode(name, forKey: .name)
            try c.encode(op, forKey: .op)
            if op != .exists, op != .notExists { try c.encode(value ?? "", forKey: .value) }
        case let .hasAttachments(v), let .isReply(v), let .isAutomated(v):
            try c.encode(v, forKey: .value)
        case let .size(op, kb):
            try c.encode(op, forKey: .op)
            try c.encode(kb, forKey: .kb)
        case let .receivedTime(days, from, to):
            try c.encode(days, forKey: .days)
            try c.encode(from, forKey: .from)
            try c.encode(to, forKey: .to)
        case let .age(op, count, unit):
            try c.encode(op, forKey: .op)
            try c.encode(count, forKey: .count)
            try c.encode(unit, forKey: .unit)
        case let .dateRange(from, to):
            if let from { try c.encode(from, forKey: .from) }
            if let to { try c.encode(to, forKey: .to) }
        case .unknown:
            break
        }
    }

    /// A new condition of this kind with the web editor's defaults.
    public static func make(_ kind: RuleConditionKind) -> RuleCondition {
        switch kind {
        case .address: .address(part: .from, op: .contains, value: "")
        case .text: .text(part: .subject, op: .contains, value: "")
        case .header: .header(name: "", op: .contains, value: "")
        case .hasAttachments: .hasAttachments(true)
        case .size: .size(op: .gt, kb: 1024)
        case .receivedTime: .receivedTime(days: [1, 2, 3, 4, 5], from: "18:00", to: "08:00")
        case .isReply: .isReply(true)
        case .isAutomated: .isAutomated(true)
        case .age: .age(op: .older, count: 30, unit: .days)
        case .dateRange: .dateRange(from: RuleDay.string(Calendar.current.date(byAdding: .month, value: -1, to: Date()) ?? Date()), to: nil)
        }
    }
}

/// "YYYY-MM-DD" in the device's calendar (date_range conditions).
public enum RuleDay {
    static func formatter() -> DateFormatter {
        let f = DateFormatter()
        f.calendar = Calendar(identifier: .gregorian)
        f.locale = Locale(identifier: "en_US_POSIX")
        f.timeZone = .current
        f.dateFormat = "yyyy-MM-dd"
        return f
    }
    public static func string(_ d: Date) -> String { formatter().string(from: d) }
    public static func date(_ s: String?) -> Date? { s.flatMap { formatter().date(from: $0) } }
}

// MARK: - When a rule runs

/// When a rule runs. Absent on older Hubs: newMail.
public enum RuleTrigger: String, Codable, Sendable, CaseIterable, Hashable {
    case newMail, periodic, manual, send
}

/// The icons a Quick Step can show (protocol QUICK_STEP_ICONS), with their SF Symbols.
public enum QuickStepIcon: String, Codable, Sendable, CaseIterable, Hashable {
    case bolt, archive, folder, tag, flag, read, unread, trash, forward, reply, check, star, person, clock

    public var symbol: String {
        switch self {
        case .bolt: "bolt"
        case .archive: "archivebox"
        case .folder: "folder"
        case .tag: "tag"
        case .flag: "flag"
        case .read: "envelope.open"
        case .unread: "envelope.badge"
        case .trash: "trash"
        case .forward: "arrowshape.turn.up.right"
        case .reply: "arrowshape.turn.up.left"
        case .check: "checkmark.circle"
        case .star: "star"
        case .person: "person"
        case .clock: "clock"
        }
    }
}

/// A manual rule shown as a Quick Step: in the reading toolbar (`toolbar`), the Quick Steps menu, and on ⌃⌘`shortcut`.
public struct QuickStepOptions: Codable, Sendable, Hashable {
    public var toolbar: Bool
    public var shortcut: Int?
    public var icon: QuickStepIcon?

    public init(toolbar: Bool = true, shortcut: Int? = nil, icon: QuickStepIcon? = nil) {
        self.toolbar = toolbar
        self.shortcut = shortcut
        self.icon = icon
    }

    enum CodingKeys: String, CodingKey { case toolbar, shortcut, icon }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        toolbar = try c.bool(.toolbar)
        shortcut = try c.decodeIfPresent(Int.self, forKey: .shortcut).flatMap { (1...9).contains($0) ? $0 : nil }
        icon = (try? c.decodeIfPresent(String.self, forKey: .icon)).flatMap { $0 }.flatMap(QuickStepIcon.init(rawValue:))
    }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(toolbar, forKey: .toolbar)
        if let shortcut { try c.encode(shortcut, forKey: .shortcut) }
        if let icon { try c.encode(icon, forKey: .icon) }
    }
}

// MARK: - Steps and the older actions

public enum RuleStepType: String, Codable, Sendable, CaseIterable {
    case redirect, forward, reply, capture, copy, delete, markUnread, unflag, webhook, notifyMessage
}

/// Who a redirected message comes from: the mailbox's own address (the default, and what an
/// absent or unknown value means) or the original sender.
public enum RuleRedirectFrom: String, Codable, Sendable, Hashable, CaseIterable {
    case mailbox, original
}

public enum RuleStep: Codable, Sendable, Hashable {
    /// `from` is nil for the default (`.mailbox`); only `.original` goes on the wire.
    case redirect(to: [String], subjectPrefix: String?, from: RuleRedirectFrom? = nil)
    case forward(to: [String], comment: String?, asAttachment: Bool?, keepSentCopy: Bool?)
    case reply(text: String, keepSentCopy: Bool?)
    case capture
    case copy(folderId: ID)
    case delete(permanent: Bool)
    case markUnread
    case unflag
    case webhook(url: String)
    case notifyMessage(message: String?, alertChannels: Bool?)
    case unknown(JSONValue)

    enum CodingKeys: String, CodingKey { case type, to, subjectPrefix, from, comment, asAttachment, keepSentCopy, text, folderId, permanent, url, message, alertChannels }

    public var type: RuleStepType? {
        switch self {
        case .redirect: .redirect
        case .forward: .forward
        case .reply: .reply
        case .capture: .capture
        case .copy: .copy
        case .delete: .delete
        case .markUnread: .markUnread
        case .unflag: .unflag
        case .webhook: .webhook
        case .notifyMessage: .notifyMessage
        case .unknown: nil
        }
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        let type = try c.decodeIfPresent(String.self, forKey: .type) ?? ""
        switch RuleStepType(rawValue: type) {
        case .redirect:
            let from = (try? c.decodeIfPresent(String.self, forKey: .from)).flatMap { $0 }.flatMap(RuleRedirectFrom.init(rawValue:))
            self = .redirect(to: try c.list(.to), subjectPrefix: try c.decodeIfPresent(String.self, forKey: .subjectPrefix), from: from == .original ? .original : nil)
        case .forward:
            self = .forward(to: try c.list(.to), comment: try c.decodeIfPresent(String.self, forKey: .comment),
                            asAttachment: try c.decodeIfPresent(Bool.self, forKey: .asAttachment), keepSentCopy: try c.decodeIfPresent(Bool.self, forKey: .keepSentCopy))
        case .reply: self = .reply(text: try c.string(.text), keepSentCopy: try c.decodeIfPresent(Bool.self, forKey: .keepSentCopy))
        case .capture: self = .capture
        case .copy: self = .copy(folderId: try c.string(.folderId))
        case .delete: self = .delete(permanent: try c.bool(.permanent))
        case .markUnread: self = .markUnread
        case .unflag: self = .unflag
        case .webhook: self = .webhook(url: try c.string(.url))
        case .notifyMessage: self = .notifyMessage(message: try c.decodeIfPresent(String.self, forKey: .message), alertChannels: try c.decodeIfPresent(Bool.self, forKey: .alertChannels))
        case nil: self = .unknown(try JSONValue(from: decoder))
        }
    }

    public func encode(to encoder: Encoder) throws {
        if case .unknown(let raw) = self {
            try raw.encode(to: encoder)
            return
        }
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(type!.rawValue, forKey: .type)
        switch self {
        case let .redirect(to, prefix, from):
            try c.encode(to, forKey: .to)
            if let prefix { try c.encode(prefix, forKey: .subjectPrefix) }
            if from == .original { try c.encode(RuleRedirectFrom.original, forKey: .from) }
        case let .forward(to, comment, asAttachment, keepSentCopy):
            try c.encode(to, forKey: .to)
            if let comment { try c.encode(comment, forKey: .comment) }
            if let asAttachment { try c.encode(asAttachment, forKey: .asAttachment) }
            if let keepSentCopy { try c.encode(keepSentCopy, forKey: .keepSentCopy) }
        case let .reply(text, keepSentCopy):
            try c.encode(text, forKey: .text)
            if let keepSentCopy { try c.encode(keepSentCopy, forKey: .keepSentCopy) }
        case let .copy(folderId):
            try c.encode(folderId, forKey: .folderId)
        case let .delete(permanent):
            if permanent { try c.encode(true, forKey: .permanent) }
        case let .webhook(url):
            try c.encode(url, forKey: .url)
        case let .notifyMessage(message, alertChannels):
            if let message { try c.encode(message, forKey: .message) }
            if let alertChannels { try c.encode(alertChannels, forKey: .alertChannels) }
        case .capture, .markUnread, .unflag, .unknown:
            break
        }
    }
}

/// protocol `RuleActions` (the older actions, merged across matching rules on the Hub).
public struct RuleActions: Codable, Sendable, Hashable {
    public var archive: Bool?
    public var markRead: Bool?
    public var flag: Bool?
    public var trash: Bool?
    public var spam: Bool?
    public var addTagIds: [ID]?
    public var moveToFolderId: ID?
    public var category: InboxCategory?
    public var notify: String? // "always" | "never"
    /// Row colour in the mail list, 0–6 ("threadColor").
    public var color: Int?

    public init(archive: Bool? = nil, markRead: Bool? = nil, flag: Bool? = nil, trash: Bool? = nil, spam: Bool? = nil, addTagIds: [ID]? = nil, moveToFolderId: ID? = nil, category: InboxCategory? = nil, notify: String? = nil, color: Int? = nil) {
        self.color = color
        self.archive = archive
        self.markRead = markRead
        self.flag = flag
        self.trash = trash
        self.spam = spam
        self.addTagIds = addTagIds
        self.moveToFolderId = moveToFolderId
        self.category = category
        self.notify = notify
    }

    enum CodingKeys: String, CodingKey { case archive, markRead, flag, trash, spam, addTagIds, moveToFolderId, category, notify, color }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        archive = try c.decodeIfPresent(Bool.self, forKey: .archive)
        markRead = try c.decodeIfPresent(Bool.self, forKey: .markRead)
        flag = try c.decodeIfPresent(Bool.self, forKey: .flag)
        trash = try c.decodeIfPresent(Bool.self, forKey: .trash)
        spam = try c.decodeIfPresent(Bool.self, forKey: .spam)
        addTagIds = try c.decodeIfPresent([ID].self, forKey: .addTagIds)
        moveToFolderId = try c.decodeIfPresent(String.self, forKey: .moveToFolderId).flatMap { $0.isEmpty ? nil : $0 }
        category = try c.decodeIfPresent(String.self, forKey: .category).flatMap(InboxCategory.init(rawValue:))
        notify = try c.decodeIfPresent(String.self, forKey: .notify)
        color = try c.decodeIfPresent(Int.self, forKey: .color)
    }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        if archive == true { try c.encode(true, forKey: .archive) }
        if markRead == true { try c.encode(true, forKey: .markRead) }
        if flag == true { try c.encode(true, forKey: .flag) }
        if trash == true { try c.encode(true, forKey: .trash) }
        if spam == true { try c.encode(true, forKey: .spam) }
        if let addTagIds, !addTagIds.isEmpty { try c.encode(addTagIds, forKey: .addTagIds) }
        if let moveToFolderId { try c.encode(moveToFolderId, forKey: .moveToFolderId) }
        if let category { try c.encode(category.rawValue, forKey: .category) }
        if let notify { try c.encode(notify, forKey: .notify) }
        if let color { try c.encode(color, forKey: .color) }
    }
}

public enum RuleMode: String, Codable, Sendable, CaseIterable { case live, test }
public enum RuleMatch: String, Codable, Sendable, CaseIterable { case all, any }

public struct Rule: Codable, Sendable, Hashable, Identifiable {
    public var id: ID
    public var name: String
    public var enabled: Bool
    public var query: String
    public var mailboxIds: [ID]
    public var conditions: [RuleCondition]
    public var exceptions: [RuleCondition]
    public var match: RuleMatch
    public var mode: RuleMode
    public var actions: RuleActions
    public var steps: [RuleStep]
    public var stopProcessing: Bool
    /// Absent on older Hubs: newMail.
    public var trigger: RuleTrigger
    /// periodic: minutes between runs (15–10080).
    public var intervalMinutes: Int?
    /// periodic: the folders it looks in (empty: each mailbox's Inbox).
    public var folderIds: [ID]
    public var lastRunAt: Date?
    /// manual: shown as a Quick Step.
    public var quickStep: QuickStepOptions?
    public var sortOrder: Int
    public var matchCount: Int
    public var lastMatchedAt: Date?
    public var createdAt: Date?
    public var updatedAt: Date?

    enum CodingKeys: String, CodingKey {
        case id, name, enabled, query, mailboxIds, conditions, exceptions, match, mode, actions, steps, stopProcessing, sortOrder, matchCount, lastMatchedAt, createdAt, updatedAt
        case trigger, intervalMinutes, folderIds, lastRunAt, quickStep
    }

    /// A manual rule: runs only when the user runs it (Quick Step, Run on folder).
    public var isQuickStep: Bool { trigger == .manual }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(ID.self, forKey: .id)
        name = try c.string(.name)
        enabled = try c.decodeIfPresent(Bool.self, forKey: .enabled) ?? true
        query = try c.string(.query)
        mailboxIds = try c.list(.mailboxIds)
        conditions = try c.list(.conditions)
        exceptions = try c.list(.exceptions)
        match = try c.lenient(.match, fallback: .all)
        mode = try c.lenient(.mode, fallback: .live)
        actions = try c.decodeIfPresent(RuleActions.self, forKey: .actions) ?? RuleActions()
        steps = try c.list(.steps)
        stopProcessing = try c.bool(.stopProcessing)
        trigger = try c.lenient(.trigger, fallback: .newMail)
        intervalMinutes = try c.decodeIfPresent(Int.self, forKey: .intervalMinutes)
        folderIds = try c.list(.folderIds)
        lastRunAt = try c.date(.lastRunAt)
        quickStep = try? c.decodeIfPresent(QuickStepOptions.self, forKey: .quickStep)
        sortOrder = try c.int(.sortOrder)
        matchCount = try c.int(.matchCount)
        lastMatchedAt = try c.date(.lastMatchedAt)
        createdAt = try c.date(.createdAt)
        updatedAt = try c.date(.updatedAt)
    }
}

/// POST /api/v1/rules and PATCH /api/v1/rules/{id}: protocol `RuleInput`.
public struct RuleInput: Encodable, Sendable, Hashable {
    public var id: ID?
    public var name: String
    public var enabled: Bool
    public var query: String
    public var mailboxIds: [ID]
    public var conditions: [RuleCondition]
    public var exceptions: [RuleCondition]
    public var match: RuleMatch
    public var mode: RuleMode
    public var actions: RuleActions
    public var steps: [RuleStep]
    public var stopProcessing: Bool
    /// nil: leave it out (older Hubs, or keep what the rule has).
    public var trigger: RuleTrigger?
    public var intervalMinutes: Int?
    public var folderIds: [ID]?
    /// Sent as `null` when `clearQuickStep` (a manual rule that no longer shows as a Quick Step).
    public var quickStep: QuickStepOptions?
    public var clearQuickStep: Bool

    public init(id: ID? = nil, name: String, enabled: Bool, query: String, mailboxIds: [ID], conditions: [RuleCondition], exceptions: [RuleCondition],
                match: RuleMatch, mode: RuleMode, actions: RuleActions, steps: [RuleStep], stopProcessing: Bool,
                trigger: RuleTrigger? = nil, intervalMinutes: Int? = nil, folderIds: [ID]? = nil, quickStep: QuickStepOptions? = nil, clearQuickStep: Bool = false) {
        self.id = id
        self.name = name
        self.enabled = enabled
        self.query = query
        self.mailboxIds = mailboxIds
        self.conditions = conditions
        self.exceptions = exceptions
        self.match = match
        self.mode = mode
        self.actions = actions
        self.steps = steps
        self.stopProcessing = stopProcessing
        self.trigger = trigger
        self.intervalMinutes = intervalMinutes
        self.folderIds = folderIds
        self.quickStep = quickStep
        self.clearQuickStep = clearQuickStep
    }

    enum CodingKeys: String, CodingKey { case id, name, enabled, query, mailboxIds, conditions, exceptions, match, mode, actions, steps, stopProcessing, trigger, intervalMinutes, folderIds, quickStep }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        if let id { try c.encode(id, forKey: .id) }
        try c.encode(name, forKey: .name)
        try c.encode(enabled, forKey: .enabled)
        try c.encode(query, forKey: .query)
        try c.encode(mailboxIds, forKey: .mailboxIds)
        try c.encode(conditions, forKey: .conditions)
        try c.encode(exceptions, forKey: .exceptions)
        try c.encode(match, forKey: .match)
        try c.encode(mode, forKey: .mode)
        try c.encode(actions, forKey: .actions)
        try c.encode(steps, forKey: .steps)
        try c.encode(stopProcessing, forKey: .stopProcessing)
        if let trigger { try c.encode(trigger, forKey: .trigger) }
        if let intervalMinutes { try c.encode(intervalMinutes, forKey: .intervalMinutes) }
        if let folderIds { try c.encode(folderIds, forKey: .folderIds) }
        if let quickStep { try c.encode(quickStep, forKey: .quickStep) } else if clearQuickStep { try c.encodeNil(forKey: .quickStep) }
    }

    /// POST /api/v1/rules/test: protocol `RuleTestRequest` (no name, no enabled).
    public var testRequest: RuleTestRequest {
        RuleTestRequest(query: query, mailboxIds: mailboxIds, conditions: conditions, exceptions: exceptions, match: match, mode: mode, actions: actions, steps: steps,
                        stopProcessing: stopProcessing, trigger: trigger == .newMail ? nil : trigger)
    }
}

public struct RuleTestRequest: Encodable, Sendable, Hashable {
    public var query: String
    public var mailboxIds: [ID]
    public var conditions: [RuleCondition]
    public var exceptions: [RuleCondition]
    public var match: RuleMatch
    public var mode: RuleMode
    public var actions: RuleActions
    public var steps: [RuleStep]
    public var stopProcessing: Bool
    /// Lets "older than" be tried on periodic and manual rules.
    public var trigger: RuleTrigger?
}

public struct RuleTestAction: Decodable, Sendable, Hashable {
    public var action: String
    public var summary: String
    public var outcome: String // simulated | skipped
    public var detail: String?
}

public struct RuleTestMessage: Decodable, Sendable, Hashable, Identifiable {
    public var messageId: ID
    public var threadId: ID
    public var mailboxId: ID
    public var subject: String
    public var from: Address
    public var date: Date?
    public var matched: Bool
    public var undecided: Bool
    public var actions: [RuleTestAction]

    public var id: ID { messageId }

    enum CodingKeys: String, CodingKey { case messageId, threadId, mailboxId, subject, from, date, matched, undecided, actions }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        messageId = try c.string(.messageId)
        threadId = try c.string(.threadId)
        mailboxId = try c.string(.mailboxId)
        subject = try c.string(.subject)
        from = try c.decodeIfPresent(Address.self, forKey: .from) ?? Address(name: nil, email: "")
        date = try c.date(.date)
        matched = try c.bool(.matched)
        undecided = try c.bool(.undecided)
        actions = try c.list(.actions)
    }
}

public struct RuleTestResult: Decodable, Sendable {
    public var count: Int
    public var sample: [ThreadSummary]
    public var messages: [RuleTestMessage]
    public var scanned: Int

    enum CodingKeys: String, CodingKey { case count, sample, messages, scanned }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        count = try c.int(.count)
        sample = (try? c.list(.sample)) ?? []
        messages = try c.list(.messages)
        scanned = try c.int(.scanned)
    }
}

// MARK: - Activity

public enum RuleActivityOutcome: String, Codable, Sendable, CaseIterable {
    case done, simulated, skipped, failed

    public var label: String {
        switch self {
        case .done: String(localized: "Done")
        case .simulated: String(localized: "Simulated")
        case .skipped: String(localized: "Skipped")
        case .failed: String(localized: "Failed")
        }
    }
}

public struct RuleActivity: Decodable, Sendable, Hashable, Identifiable {
    public var id: ID
    public var ruleId: ID?
    public var ruleName: String
    public var mode: RuleMode
    /// newMail, existingMail, aged, periodic, manual, send (nil on older Hubs).
    public var trigger: String?
    public var mailboxId: ID
    public var messageId: ID?
    public var threadId: ID?
    public var subject: String
    public var from: String
    public var action: String
    public var summary: String
    public var outcome: RuleActivityOutcome
    public var detail: String?
    public var undoable: Bool
    public var undoneAt: Date?
    public var createdAt: Date?

    enum CodingKeys: String, CodingKey { case id, ruleId, ruleName, mode, trigger, mailboxId, messageId, threadId, subject, from, action, summary, outcome, detail, undoable, undoneAt, createdAt }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(ID.self, forKey: .id)
        ruleId = try c.decodeIfPresent(String.self, forKey: .ruleId)
        ruleName = try c.string(.ruleName)
        mode = try c.lenient(.mode, fallback: .live)
        trigger = try c.decodeIfPresent(String.self, forKey: .trigger)
        mailboxId = try c.string(.mailboxId)
        messageId = try c.decodeIfPresent(String.self, forKey: .messageId)
        threadId = try c.decodeIfPresent(String.self, forKey: .threadId)
        subject = try c.string(.subject)
        from = try c.string(.from)
        action = try c.string(.action)
        summary = try c.string(.summary)
        outcome = try c.lenient(.outcome, fallback: .done)
        detail = try c.decodeIfPresent(String.self, forKey: .detail).flatMap { $0.isEmpty ? nil : $0 }
        undoable = try c.bool(.undoable)
        undoneAt = try c.date(.undoneAt)
        createdAt = try c.date(.createdAt)
    }
}

/// A page of a list, newest first, with the cursor for the next (older) page.
public struct RulesPage<T: Decodable & Sendable>: Decodable, Sendable {
    public var items: [T]
    public var nextCursor: String?
    /// The sending queue only: items waiting for the user.
    public var attention: Int?

    enum CodingKeys: String, CodingKey { case items, nextCursor, attention }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        items = try c.list(.items)
        nextCursor = try c.decodeIfPresent(String.self, forKey: .nextCursor).flatMap { $0.isEmpty ? nil : $0 }
        attention = try c.decodeIfPresent(Int.self, forKey: .attention)
    }
}

// MARK: - Settings (limits and storage)

public struct RuleLimits: Codable, Sendable, Hashable {
    public var perRulePerDay: Int
    public var perMailboxPerDay: Int
    public var breakerPerMinute: Int
    public var breakerPauseMinutes: Int
}

public struct RuleSettings: Codable, Sendable, Hashable {
    public var timeZone: String
    public var limits: RuleLimits
    public var custodyRetentionDays: Int
    public var activityRetentionDays: Int

    /// Whole numbers of 1 or more everywhere (the web checks the same before saving).
    public var isValid: Bool {
        [limits.perRulePerDay, limits.perMailboxPerDay, limits.breakerPerMinute, limits.breakerPauseMinutes, custodyRetentionDays, activityRetentionDays].allSatisfy { $0 >= 1 }
            && custodyRetentionDays <= 3650 && activityRetentionDays <= 3650
    }
}

// MARK: - Captured mail (custody)

public enum RuleCustodyKind: String, Codable, Sendable, CaseIterable {
    case capture, redirectSource = "redirect_source", deleted, outgoing

    public var label: String {
        switch self {
        case .capture: String(localized: "Captured")
        case .redirectSource: String(localized: "Redirected")
        case .deleted: String(localized: "Deleted for good")
        case .outgoing: String(localized: "Sent by a rule")
        }
    }
}

public struct RuleCustodyItem: Decodable, Sendable, Hashable, Identifiable {
    public var id: ID
    public var kind: RuleCustodyKind
    public var mailboxId: ID
    public var ruleId: ID?
    public var ruleName: String?
    public var subject: String
    public var from: Address
    public var receivedAt: Date?
    public var size: Int
    public var createdAt: Date?
    public var expiresAt: Date?
    public var restoredAt: Date?

    enum CodingKeys: String, CodingKey { case id, kind, mailboxId, ruleId, ruleName, subject, from, receivedAt, size, createdAt, expiresAt, restoredAt }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(ID.self, forKey: .id)
        kind = try c.lenient(.kind, fallback: .capture)
        mailboxId = try c.string(.mailboxId)
        ruleId = try c.decodeIfPresent(String.self, forKey: .ruleId)
        ruleName = try c.decodeIfPresent(String.self, forKey: .ruleName)
        subject = try c.string(.subject)
        from = try c.decodeIfPresent(Address.self, forKey: .from) ?? Address(name: nil, email: "")
        receivedAt = try c.date(.receivedAt)
        size = try c.int(.size)
        createdAt = try c.date(.createdAt)
        expiresAt = try c.date(.expiresAt)
        restoredAt = try c.date(.restoredAt)
    }
}

public struct RuleCustodyDetail: Decodable, Sendable {
    public struct File: Decodable, Sendable, Hashable { public var filename: String; public var contentType: String; public var size: Int }

    public var item: RuleCustodyItem
    public var to: [Address]
    public var cc: [Address]
    public var text: String
    public var attachments: [File]

    enum CodingKeys: String, CodingKey { case to, cc, text, attachments }

    public init(from decoder: Decoder) throws {
        item = try RuleCustodyItem(from: decoder)
        let c = try decoder.container(keyedBy: CodingKeys.self)
        to = try c.list(.to)
        cc = try c.list(.cc)
        text = try c.string(.text)
        attachments = try c.list(.attachments)
    }
}

// MARK: - Sending queue

public enum RuleOutboundStatus: String, Codable, Sendable, CaseIterable {
    case waiting, sending, paused, needsAttention = "needs_attention", sent, restored

    public var label: String {
        switch self {
        case .waiting: String(localized: "Waiting")
        case .sending: String(localized: "Sending")
        case .paused: String(localized: "Paused")
        case .needsAttention: String(localized: "Needs you")
        case .sent: String(localized: "Sent")
        case .restored: String(localized: "Put back")
        }
    }
}

public enum RuleOutboundStage: String, Codable, Sendable, CaseIterable {
    case pending, custodySaved = "custody_saved", sourceRemoved = "source_removed", queued, sent, done

    public var label: String {
        switch self {
        case .pending: String(localized: "Not started")
        case .custodySaved: String(localized: "Copy saved")
        case .sourceRemoved: String(localized: "Taken out of the mailbox")
        case .queued: String(localized: "Ready to send")
        case .sent: String(localized: "Sent")
        case .done: String(localized: "Done")
        }
    }

    /// The stages shown as progress (web STAGES).
    public static let shown: [RuleOutboundStage] = [.custodySaved, .sourceRemoved, .queued, .sent, .done]
}

public struct RuleOutboundItem: Decodable, Sendable, Hashable, Identifiable {
    public struct Bounce: Decodable, Sendable, Hashable {
        public var at: Date?
        public var reason: String

        enum CodingKeys: String, CodingKey { case at, reason }
        public init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            at = try c.date(.at)
            reason = try c.string(.reason)
        }
    }

    public var id: ID
    public var kind: String // redirect | forward | reply | capture | delete | copy
    public var mailboxId: ID
    public var ruleId: ID?
    public var ruleName: String?
    public var stage: RuleOutboundStage
    public var status: RuleOutboundStatus
    public var to: [String]
    public var subject: String
    public var attempts: Int
    public var nextAttemptAt: Date?
    public var errorClass: String?
    public var error: String?
    public var custodyId: ID?
    public var bounce: Bounce?
    public var createdAt: Date?
    public var updatedAt: Date?

    enum CodingKeys: String, CodingKey { case id, kind, mailboxId, ruleId, ruleName, stage, status, to, subject, attempts, nextAttemptAt, errorClass, error, custodyId, bounce, createdAt, updatedAt }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(ID.self, forKey: .id)
        kind = try c.string(.kind)
        mailboxId = try c.string(.mailboxId)
        ruleId = try c.decodeIfPresent(String.self, forKey: .ruleId)
        ruleName = try c.decodeIfPresent(String.self, forKey: .ruleName)
        stage = try c.lenient(.stage, fallback: .pending)
        status = try c.lenient(.status, fallback: .waiting)
        to = try c.list(.to)
        subject = try c.string(.subject)
        attempts = try c.int(.attempts)
        nextAttemptAt = try c.date(.nextAttemptAt)
        errorClass = try c.decodeIfPresent(String.self, forKey: .errorClass)
        error = try c.decodeIfPresent(String.self, forKey: .error).flatMap { $0.isEmpty ? nil : $0 }
        custodyId = try c.decodeIfPresent(String.self, forKey: .custodyId)
        bounce = try c.decodeIfPresent(Bounce.self, forKey: .bounce)
        createdAt = try c.date(.createdAt)
        updatedAt = try c.date(.updatedAt)
    }

    public var isOpen: Bool { status != .sent && status != .restored }
    public var isSending: Bool { kind == "redirect" || kind == "forward" || kind == "reply" }
    public var canChangeRecipients: Bool { kind == "redirect" || kind == "forward" }

    public var kindLabel: String {
        switch kind {
        case "redirect": String(localized: "Redirect")
        case "forward": String(localized: "Forward")
        case "reply": String(localized: "Automatic reply")
        case "capture": String(localized: "Capture")
        case "delete": String(localized: "Permanent delete")
        case "copy": String(localized: "Copy")
        default: kind.capitalized
        }
    }

    /// The web's ERROR_LABEL.
    public var errorLabel: String? {
        switch errorClass {
        case "temporary": String(localized: "The mail server had a problem. It is tried again.")
        case "auth": String(localized: "The mailbox needs you to sign in again.")
        case "rejected": String(localized: "The mail was refused.")
        case "limit": String(localized: "A daily limit was reached.")
        case "breaker": String(localized: "Sending is paused because many messages went out in a short time.")
        case "unconfirmed": String(localized: "We could not confirm whether this was sent. Check your Sent folder or ask a recipient; Retry sends it again.")
        default: nil
        }
    }
}

// MARK: - Alerts

public struct RulesAlert: Decodable, Sendable, Hashable, Identifiable {
    public var id: ID
    public var kind: String // sending_paused | queue_needs_attention | mailbox_needs_signin | rule_failed
    public var message: String
    public var mailboxId: ID?
    public var ruleId: ID?
    public var outboundId: ID?
    public var createdAt: Date?
    public var dismissedAt: Date?

    enum CodingKeys: String, CodingKey { case id, kind, message, mailboxId, ruleId, outboundId, createdAt, dismissedAt }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(ID.self, forKey: .id)
        kind = try c.string(.kind)
        message = try c.string(.message)
        mailboxId = try c.decodeIfPresent(String.self, forKey: .mailboxId)
        ruleId = try c.decodeIfPresent(String.self, forKey: .ruleId)
        outboundId = try c.decodeIfPresent(String.self, forKey: .outboundId)
        createdAt = try c.date(.createdAt)
        dismissedAt = try c.date(.dismissedAt)
    }
}

public enum RulesAlertChannelKind: String, Codable, Sendable, CaseIterable, Identifiable {
    case ntfy, discord, gotify
    public var id: String { rawValue }
    public var name: String {
        switch self {
        case .ntfy: "ntfy"
        case .discord: "Discord"
        case .gotify: "Gotify"
        }
    }
}

/// GET /api/v1/alerts/channels. Secrets are write-only: only whether one is set comes back.
public struct RulesAlertChannels: Decodable, Sendable, Hashable {
    public struct Ntfy: Decodable, Sendable, Hashable { public var enabled: Bool; public var server: String; public var topic: String; public var tokenConfigured: Bool }
    public struct Discord: Decodable, Sendable, Hashable { public var enabled: Bool; public var webhookConfigured: Bool }
    public struct Gotify: Decodable, Sendable, Hashable { public var enabled: Bool; public var server: String; public var tokenConfigured: Bool }

    public var ntfy: Ntfy
    public var discord: Discord
    public var gotify: Gotify
}

/// PUT /api/v1/alerts/channels: absent secrets keep their value, "" clears.
public struct RulesAlertChannelsInput: Encodable, Sendable, Hashable {
    public struct Channel: Encodable, Sendable, Hashable {
        public var enabled: Bool?
        public var server: String?
        public var topic: String?
        public var token: String?
        public var webhookUrl: String?

        public init(enabled: Bool? = nil, server: String? = nil, topic: String? = nil, token: String? = nil, webhookUrl: String? = nil) {
            self.enabled = enabled
            self.server = server
            self.topic = topic
            self.token = token
            self.webhookUrl = webhookUrl
        }
    }

    public var ntfy: Channel?
    public var discord: Channel?
    public var gotify: Channel?

    public init(ntfy: Channel? = nil, discord: Channel? = nil, gotify: Channel? = nil) {
        self.ntfy = ntfy
        self.discord = discord
        self.gotify = gotify
    }
}

public struct RulesAlertTestResult: Decodable, Sendable {
    public var ok: Bool
    public var error: String?
}
