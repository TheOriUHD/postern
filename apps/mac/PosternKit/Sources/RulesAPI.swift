import Foundation

/// Rule endpoints. Rules, their activity, captured mail, the queue and alerts live on the Hub;
/// /rules/test and /rules/{id}/apply run in the engine against the mail on this Mac.
extension APIClient {
    public func rules() async throws -> [Rule] { try await list("/api/v1/rules") }

    public func createRule(_ input: RuleInput) async throws -> Rule {
        var body = input
        if body.id == nil { body.id = SettingsID.new("rul") }
        return try await send("POST", "/api/v1/rules", json: body)
    }

    public func updateRule(_ id: ID, _ input: RuleInput) async throws -> Rule {
        var body = input
        body.id = nil
        return try await send("PATCH", "/api/v1/rules/\(Self.escape(id))", json: body)
    }

    /// A partial PATCH (enabled, sortOrder).
    public func patchRule(_ id: ID, enabled: Bool? = nil, sortOrder: Int? = nil) async throws -> Rule {
        var body: [String: JSONValue] = [:]
        if let enabled { body["enabled"] = .bool(enabled) }
        if let sortOrder { body["sortOrder"] = .number(Double(sortOrder)) }
        return try await send("PATCH", "/api/v1/rules/\(Self.escape(id))", json: body)
    }

    public func deleteRule(_ id: ID) async throws {
        try await sendNoContent("DELETE", "/api/v1/rules/\(Self.escape(id))")
    }

    /// Tries a (saved or unsaved) rule on recent mail. Nothing is changed or logged.
    public func testRule(_ req: RuleTestRequest) async throws -> RuleTestResult {
        try await send("POST", "/api/v1/rules/test", json: req)
    }

    /// POST /rules/{id}/apply. `notRun`: actions and step types that run only on new mail;
    /// `nothingToApply`: none of the rule's actions runs on existing mail, so nothing changed.
    public struct RuleApplyResult: Decodable, Sendable {
        public var matched: Int
        public var simulated: Bool?
        public var notRun: [String]?
        public var nothingToApply: Bool?
    }

    public func applyRule(_ id: ID) async throws -> RuleApplyResult {
        try await send("POST", "/api/v1/rules/\(Self.escape(id))/apply")
    }

    public func ruleActivity(ruleId: ID? = nil, outcomes: [RuleActivityOutcome] = [], cursor: String? = nil, limit: Int = 50) async throws -> RulesPage<RuleActivity> {
        var q: [URLQueryItem] = [.init(name: "limit", value: String(limit))]
        if let ruleId, !ruleId.isEmpty { q.append(.init(name: "ruleId", value: ruleId)) }
        if !outcomes.isEmpty { q.append(.init(name: "outcome", value: outcomes.map(\.rawValue).joined(separator: ","))) }
        if let cursor { q.append(.init(name: "cursor", value: cursor)) }
        return try await send("GET", "/api/v1/rules/activity", query: q)
    }

    public func undoRuleActivity(_ id: ID) async throws -> RuleActivity {
        try await send("POST", "/api/v1/rules/activity/\(Self.escape(id))/undo")
    }

    public func ruleSettings() async throws -> RuleSettings {
        try await send("GET", "/api/v1/rules/settings")
    }

    public func updateRuleSettings(_ s: RuleSettings) async throws -> RuleSettings {
        try await send("PUT", "/api/v1/rules/settings", json: s)
    }

    // MARK: Captured mail

    public func capturedMail(kind: RuleCustodyKind? = nil, cursor: String? = nil, limit: Int = 50) async throws -> RulesPage<RuleCustodyItem> {
        var q: [URLQueryItem] = [.init(name: "limit", value: String(limit))]
        if let kind { q.append(.init(name: "kind", value: kind.rawValue)) }
        if let cursor { q.append(.init(name: "cursor", value: cursor)) }
        return try await send("GET", "/api/v1/rules/captured", query: q)
    }

    public func capturedDetail(_ id: ID) async throws -> RuleCustodyDetail {
        try await send("GET", "/api/v1/rules/captured/\(Self.escape(id))")
    }

    public func capturedEML(_ id: ID) async throws -> Data {
        try await download("/api/v1/rules/captured/\(Self.escape(id))/eml")
    }

    public func restoreCaptured(_ id: ID) async throws -> RuleCustodyItem {
        try await send("POST", "/api/v1/rules/captured/\(Self.escape(id))/restore")
    }

    public func deleteCaptured(_ id: ID) async throws {
        try await sendNoContent("DELETE", "/api/v1/rules/captured/\(Self.escape(id))")
    }

    // MARK: Sending queue

    public func ruleQueue(status: [RuleOutboundStatus] = [], cursor: String? = nil, limit: Int = 50) async throws -> RulesPage<RuleOutboundItem> {
        var q: [URLQueryItem] = [.init(name: "limit", value: String(limit))]
        if !status.isEmpty { q.append(.init(name: "status", value: status.map(\.rawValue).joined(separator: ","))) }
        if let cursor { q.append(.init(name: "cursor", value: cursor)) }
        return try await send("GET", "/api/v1/rules/queue", query: q)
    }

    public func retryQueueItem(_ id: ID) async throws -> RuleOutboundItem {
        try await send("POST", "/api/v1/rules/queue/\(Self.escape(id))/retry")
    }

    public func changeQueueRecipients(_ id: ID, to: [String]) async throws -> RuleOutboundItem {
        try await send("POST", "/api/v1/rules/queue/\(Self.escape(id))/recipients", json: ["to": to])
    }

    public func restoreQueueItem(_ id: ID) async throws -> RuleOutboundItem {
        try await send("POST", "/api/v1/rules/queue/\(Self.escape(id))/restore")
    }

    public func queueEML(_ id: ID) async throws -> Data {
        try await download("/api/v1/rules/queue/\(Self.escape(id))/eml")
    }

    // MARK: Alerts

    public func alerts() async throws -> [RulesAlert] { try await list("/api/v1/alerts") }

    public func dismissAlert(_ id: ID) async throws {
        try await sendNoContent("POST", "/api/v1/alerts/\(Self.escape(id))/dismiss")
    }

    public func alertChannels() async throws -> RulesAlertChannels {
        try await send("GET", "/api/v1/alerts/channels")
    }

    public func updateAlertChannels(_ input: RulesAlertChannelsInput) async throws -> RulesAlertChannels {
        try await send("PUT", "/api/v1/alerts/channels", json: input)
    }

    public func testAlertChannel(_ kind: RulesAlertChannelKind) async throws -> RulesAlertTestResult {
        try await send("POST", "/api/v1/alerts/channels/test", json: ["channel": kind.rawValue])
    }
}
