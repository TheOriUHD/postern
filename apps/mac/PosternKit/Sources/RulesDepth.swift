import Foundation

// Batch 2I on the wire: running a rule by hand (Quick Steps, Run on folder), importing rules
// from other mail apps, a mailbox's own server filters, and out-of-office.

// MARK: - Run

/// POST /api/v1/rules/{id}/run: exactly one of the selection or a folder.
public struct RuleRunRequest: Encodable, Sendable, Hashable {
    public var threadIds: [ID]?
    public var messageIds: [ID]?
    public var folderId: ID?
    public var includeSubfolders: Bool?

    public static func threads(_ ids: [ID]) -> RuleRunRequest { RuleRunRequest(threadIds: ids) }
    public static func folder(_ id: ID, includeSubfolders: Bool) -> RuleRunRequest {
        RuleRunRequest(folderId: id, includeSubfolders: includeSubfolders ? true : nil)
    }
}

public struct RuleRunResult: Decodable, Sendable, Hashable {
    public var matched: Int
    public var simulated: Bool?
    public var notRun: [String]?

    public init(matched: Int, simulated: Bool? = nil, notRun: [String]? = nil) {
        self.matched = matched
        self.simulated = simulated
        self.notRun = notRun
    }

    enum CodingKeys: String, CodingKey { case matched, simulated, notRun }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        matched = try c.int(.matched)
        simulated = try c.decodeIfPresent(Bool.self, forKey: .simulated)
        notRun = try c.decodeIfPresent([String].self, forKey: .notRun).flatMap { $0.isEmpty ? nil : $0 }
    }
}

// MARK: - Import

public enum RuleImportFormat: String, Codable, Sendable, CaseIterable {
    case gmail, sieve, thunderbird, thunderbirdPrefs = "thunderbird-prefs"

    public var label: String {
        switch self {
        case .gmail: String(localized: "Gmail filters")
        case .sieve: String(localized: "Sieve script")
        case .thunderbird: String(localized: "Thunderbird filters")
        case .thunderbirdPrefs: String(localized: "Thunderbird signatures")
        }
    }
}

public struct RuleImportRequest: Encodable, Sendable, Hashable {
    public var format: RuleImportFormat?
    public var content: String
    public var filename: String?
    public var mailboxId: ID?
    public var dryRun: Bool?
    public var signatures: Bool?

    public init(content: String, filename: String?, mailboxId: ID?, dryRun: Bool, signatures: Bool, format: RuleImportFormat? = nil) {
        self.format = format
        self.content = content
        self.filename = filename
        self.mailboxId = mailboxId
        self.dryRun = dryRun ? true : nil
        self.signatures = signatures ? true : nil
    }

    /// The Hub takes at most 2 MB.
    public static let maxBytes = 2 * 1024 * 1024
}

/// One rule in an import preview: only what the preview shows (the Hub creates them).
public struct RuleImportedRule: Decodable, Sendable, Hashable {
    public var name: String
    public var query: String
    public var conditions: [RuleCondition]
    public var exceptions: [RuleCondition]
    public var match: RuleMatch

    enum CodingKeys: String, CodingKey { case name, query, conditions, exceptions, match }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = try c.string(.name)
        query = try c.string(.query)
        conditions = (try? c.list(.conditions)) ?? []
        exceptions = (try? c.list(.exceptions)) ?? []
        match = try c.lenient(.match, fallback: .all)
    }

    public var summary: String { RuleWords.matchText(query: query, conditions: conditions, exceptions: exceptions, match: match) }
}

public struct RuleImportResult: Decodable, Sendable {
    public struct Skipped: Decodable, Sendable, Hashable { public var name: String; public var reason: String }
    public struct Warning: Decodable, Sendable, Hashable { public var name: String; public var message: String }
    public struct Signature: Decodable, Sendable, Hashable {
        public var email: String
        public var name: String?
        public var html: String
        public var applied: Bool
    }

    public var format: RuleImportFormat?
    public var rules: [RuleImportedRule]
    public var created: Int
    public var skipped: [Skipped]
    public var warnings: [Warning]
    public var signatures: [Signature]

    enum CodingKeys: String, CodingKey { case format, rules, created, skipped, warnings, signatures }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        format = (try? c.decodeIfPresent(String.self, forKey: .format)).flatMap { $0 }.flatMap(RuleImportFormat.init(rawValue:))
        rules = try c.list(.rules)
        created = try c.int(.created)
        skipped = try c.list(.skipped)
        warnings = try c.list(.warnings)
        signatures = try c.list(.signatures)
    }
}

// MARK: - Server filters

public struct ServerFilterList: Decodable, Sendable, Hashable {
    public struct Filter: Decodable, Sendable, Hashable, Identifiable {
        public var id: String
        public var name: String
        public var summary: String
        public var enabled: Bool

        enum CodingKeys: String, CodingKey { case id, name, summary, enabled }
        public init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            id = try c.string(.id)
            name = try c.string(.name)
            summary = try c.string(.summary)
            enabled = (try? c.decodeIfPresent(Bool.self, forKey: .enabled)).flatMap { $0 } ?? true
        }
    }

    /// gmail, graph, jmap, sieve, none.
    public var source: String
    public var filters: [Filter]
    public var manageUrl: String?
    public var needsPermission: Bool
    public var error: String?

    enum CodingKeys: String, CodingKey { case source, filters, manageUrl, needsPermission, error }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        source = try c.string(.source, default: "none")
        filters = try c.list(.filters)
        manageUrl = try c.decodeIfPresent(String.self, forKey: .manageUrl).flatMap { $0.isEmpty ? nil : $0 }
        needsPermission = try c.bool(.needsPermission)
        error = try c.decodeIfPresent(String.self, forKey: .error).flatMap { $0.isEmpty ? nil : $0 }
    }

    /// Worth a row on the Rules page.
    public var isShown: Bool { source != "none" && (!filters.isEmpty || needsPermission || error != nil) }

    /// "Gmail", "Outlook", "Fastmail", "your mail provider".
    public var providerName: String {
        switch source {
        case "gmail": "Gmail"
        case "graph": "Outlook"
        case "jmap": "Fastmail"
        default: String(localized: "your mail provider")
        }
    }
}

// MARK: - Out of office

public struct OutOfOffice: Decodable, Sendable, Hashable {
    public var enabled: Bool
    public var start: Date?
    public var end: Date?
    public var subject: String
    public var message: String
    public var externalMessage: String?
    public var contactsOnly: Bool?
    /// gmail, graph, jmap, sieve, hub.
    public var via: String
    public var active: Bool
    public var needsPermission: Bool
    public var error: String?

    enum CodingKeys: String, CodingKey { case enabled, start, end, subject, message, externalMessage, contactsOnly, via, active, needsPermission, error }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        enabled = try c.bool(.enabled)
        start = try c.date(.start)
        end = try c.date(.end)
        subject = try c.string(.subject)
        message = try c.string(.message)
        externalMessage = try c.decodeIfPresent(String.self, forKey: .externalMessage)
        contactsOnly = try c.decodeIfPresent(Bool.self, forKey: .contactsOnly)
        via = try c.string(.via, default: "hub")
        active = try c.bool(.active)
        needsPermission = try c.bool(.needsPermission)
        error = try c.decodeIfPresent(String.self, forKey: .error).flatMap { $0.isEmpty ? nil : $0 }
    }

    /// What can be changed, for the editor.
    public var input: OutOfOfficeInput {
        OutOfOfficeInput(enabled: enabled, start: start, end: end, subject: subject, message: message, externalMessage: externalMessage, contactsOnly: contactsOnly)
    }

    /// Outlook keeps no subject of its own.
    public var hasSubject: Bool { via != "graph" }
    public var hasExternalMessage: Bool { via == "graph" }
    /// Gmail "Only people in my contacts", Outlook "Only people in my organisation".
    public var contactsOnlyLabel: String? {
        switch via {
        case "gmail": String(localized: "Only people in my contacts")
        case "graph": String(localized: "Only people in my organisation")
        default: nil
        }
    }

    /// The footer: where the automatic reply runs.
    public var runsAt: String {
        switch via {
        case "gmail": String(localized: "Runs at Gmail")
        case "graph": String(localized: "Runs at Outlook")
        case "jmap", "sieve": String(localized: "Runs at your mail provider (Sieve)")
        default: String(localized: "Postern's Hub answers for this mailbox (it has no out-of-office of its own)")
        }
    }
}

/// PUT /api/v1/mailboxes/{id}/out-of-office.
public struct OutOfOfficeInput: Encodable, Sendable, Hashable {
    public var enabled: Bool
    public var start: Date?
    public var end: Date?
    public var subject: String
    public var message: String
    public var externalMessage: String?
    public var contactsOnly: Bool?

    public init(enabled: Bool, start: Date? = nil, end: Date? = nil, subject: String = "", message: String = "", externalMessage: String? = nil, contactsOnly: Bool? = nil) {
        self.enabled = enabled
        self.start = start
        self.end = end
        self.subject = subject
        self.message = message
        self.externalMessage = externalMessage
        self.contactsOnly = contactsOnly
    }

    enum CodingKeys: String, CodingKey { case enabled, start, end, subject, message, externalMessage, contactsOnly }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(enabled, forKey: .enabled)
        if let start { try c.encode(APIJSON.formatDate(start), forKey: .start) }
        if let end { try c.encode(APIJSON.formatDate(end), forKey: .end) }
        try c.encode(subject, forKey: .subject)
        try c.encode(message, forKey: .message)
        if let externalMessage, !externalMessage.isEmpty { try c.encode(externalMessage, forKey: .externalMessage) }
        if let contactsOnly { try c.encode(contactsOnly, forKey: .contactsOnly) }
    }

    /// Checked before asking the Hub (the Hub checks the same).
    public var problem: String? {
        if let start, let end, end <= start { return String(localized: "The end has to be after the start.") }
        if enabled, message.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { return String(localized: "Write the message people get.") }
        if subject.count > 300 { return String(localized: "Use at most 300 characters for the subject.") }
        if message.count > 20_000 { return String(localized: "Use at most 20,000 characters for the message.") }
        return nil
    }
}

// MARK: - Endpoints

extension APIClient {
    /// Runs a rule on the selection (a Quick Step) or on a folder ("Run on folder…").
    public func runRule(_ id: ID, _ request: RuleRunRequest) async throws -> RuleRunResult {
        try await send("POST", "/api/v1/rules/\(Self.escape(id))/run", json: request)
    }

    /// Imports rules (or Thunderbird signatures) from another mail app's file; dryRun previews.
    public func importRules(_ request: RuleImportRequest) async throws -> RuleImportResult {
        try await send("POST", "/api/v1/rules/import", json: request)
    }

    public func serverFilters(mailboxId: ID) async throws -> ServerFilterList {
        try await send("GET", "/api/v1/mailboxes/\(Self.escape(mailboxId))/server-filters")
    }

    public func outOfOffice(mailboxId: ID) async throws -> OutOfOffice {
        try await send("GET", "/api/v1/mailboxes/\(Self.escape(mailboxId))/out-of-office")
    }

    public func updateOutOfOffice(mailboxId: ID, _ input: OutOfOfficeInput) async throws -> OutOfOffice {
        try await send("PUT", "/api/v1/mailboxes/\(Self.escape(mailboxId))/out-of-office", json: input)
    }
}

// MARK: - Quick Steps

public enum QuickSteps {
    /// The manual rules, in rule order (enabled ones only; a turned-off Quick Step isn't offered).
    public static func list(_ rules: [Rule]) -> [Rule] {
        rules.filter { $0.trigger == .manual && $0.enabled }.sorted { $0.sortOrder < $1.sortOrder }
    }

    /// The Quick Steps shown as toolbar buttons.
    public static func toolbar(_ rules: [Rule]) -> [Rule] { list(rules).filter { $0.quickStep?.toolbar == true } }

    /// The Quick Step on ⌃⌘n.
    public static func forShortcut(_ n: Int, in rules: [Rule]) -> Rule? { list(rules).first { $0.quickStep?.shortcut == n } }

    public static func symbol(_ r: Rule) -> String { (r.quickStep?.icon ?? .bolt).symbol }

    /// "Name: done" (+ "simulated").
    public static func doneText(_ r: Rule, _ result: RuleRunResult) -> String {
        result.simulated == true ? String(localized: "\(r.name): simulated (Test mode)") : String(localized: "\(r.name): done")
    }
}
