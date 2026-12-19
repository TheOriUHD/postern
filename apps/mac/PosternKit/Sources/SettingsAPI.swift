import Foundation

/// Settings endpoints (protocol ENDPOINTS). Served by the in-app engine: the Hub-owned ones
/// (settings, identities, spaces, tags, splits, templates, senders, AI) are forwarded to the
/// Hub by the engine (hub/internal/clientmode/proxy.go), so they need the Hub to be reachable.
extension APIClient {
    struct AnyKey: CodingKey {
        var stringValue: String
        var intValue: Int? { nil }
        init(stringValue: String) { self.stringValue = stringValue }
        init?(intValue: Int) { nil }
    }

    /// `{"identities": [...]}`: the list under `key` (null or missing = empty).
    struct Envelope<T: Decodable & Sendable>: Decodable, Sendable {
        var value: [T]
        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: AnyKey.self)
            let key = decoder.userInfo[Self.keyInfo] as? String ?? ""
            value = try c.decodeIfPresent([T].self, forKey: AnyKey(stringValue: key)) ?? []
        }
        static var keyInfo: CodingUserInfoKey { CodingUserInfoKey(rawValue: "postern.envelopeKey")! }
    }

    /// GET a `{key: [T]}` list ("{identities: [...]}"); the key is the path's last segment
    /// unless given.
    func list<T: Decodable & Sendable>(_ path: String, key: String? = nil, query: [URLQueryItem] = []) async throws -> [T] {
        let data = try await perform(request("GET", path, query: query))
        let d = APIJSON.decoder()
        d.userInfo[Envelope<T>.keyInfo] = key ?? String(path.split(separator: "/").last ?? "")
        do {
            return try d.decode(Envelope<T>.self, from: data).value
        } catch {
            throw APIError.decoding("\(path): \(error)")
        }
    }

    /// The raw bytes of a download (exports, .eml files).
    public func download(_ path: String) async throws -> Data {
        try await perform(request("GET", path))
    }

    // MARK: Settings

    public func settingsDocument() async throws -> SettingsDocument {
        try await send("GET", "/api/v1/settings")
    }

    public func updateSettings(_ patch: SettingsPatch) async throws -> SettingsDocument {
        try await send("PATCH", "/api/v1/settings", json: patch)
    }

    public func settingsHubInfo() async throws -> SettingsHubInfo {
        try await send("GET", "/api/v1/info")
    }

    // MARK: Identities

    public func identities() async throws -> [SettingsIdentity] { try await list("/api/v1/identities") }

    public func createIdentity(mailboxId: ID, email: String, name: String) async throws -> SettingsIdentity {
        struct Body: Encodable { var id: ID; var mailboxId: ID; var email: String; var name: String; var signatureHtml = ""; var isDefault = false }
        return try await send("POST", "/api/v1/identities", json: Body(id: SettingsID.new("idn"), mailboxId: mailboxId, email: email, name: name))
    }

    /// PATCH /identities/{id}. `replyTo: ""` clears it; `composeFont: ""` and `composeFontSize: 0`
    /// go back to the app's default font and size (COMPOSE-HTML.md §5).
    public func updateIdentity(_ id: ID, name: String? = nil, replyTo: String? = nil, signatureHtml: String? = nil, isDefault: Bool? = nil,
                               composeFont: String? = nil, composeFontSize: Int? = nil) async throws -> SettingsIdentity {
        var body: [String: JSONValue] = [:]
        if let composeFont { body["composeFont"] = .string(composeFont) }
        if let composeFontSize { body["composeFontSize"] = .number(Double(composeFontSize)) }
        if let name { body["name"] = .string(name) }
        if let replyTo { body["replyTo"] = .string(replyTo) } // the Hub: "" clears, null leaves it
        if let signatureHtml { body["signatureHtml"] = .string(signatureHtml) }
        if let isDefault { body["isDefault"] = .bool(isDefault) }
        return try await send("PATCH", "/api/v1/identities/\(Self.escape(id))", json: body)
    }

    /// Saves an address's signatures: the whole list, the one for new mail, the one for replies
    /// and forwards ("" for none) and the placement in replies.
    public func updateSignatures(_ id: ID, _ set: SignatureSet) async throws -> SettingsIdentity {
        let list: [JSONValue] = set.signatures.map { .object(["id": .string($0.id), "name": .string($0.name), "html": .string($0.html)]) }
        let body: [String: JSONValue] = ["signatures": .array(list), "signatureNewId": .string(set.newId),
                                         "signatureReplyId": .string(set.replyId), "signaturePlacement": .string(set.placement.rawValue)]
        return try await send("PATCH", "/api/v1/identities/\(Self.escape(id))", json: body)
    }

    public func deleteIdentity(_ id: ID) async throws {
        try await sendNoContent("DELETE", "/api/v1/identities/\(Self.escape(id))")
    }

    // MARK: Spaces

    public func spacesList() async throws -> [Space] { try await list("/api/v1/spaces") }

    public func saveSpace(id: ID?, name: String, color: String, mailboxIds: [ID]) async throws -> Space {
        struct Body: Encodable { var id: ID?; var name: String; var color: String; var mailboxIds: [ID] }
        if let id {
            return try await send("PATCH", "/api/v1/spaces/\(Self.escape(id))", json: Body(id: nil, name: name, color: color, mailboxIds: mailboxIds))
        }
        return try await send("POST", "/api/v1/spaces", json: Body(id: SettingsID.new("spc"), name: name, color: color, mailboxIds: mailboxIds))
    }

    public func deleteSpace(_ id: ID) async throws {
        try await sendNoContent("DELETE", "/api/v1/spaces/\(Self.escape(id))")
    }

    // MARK: Tags

    public func tagsList() async throws -> [Tag] { try await list("/api/v1/tags") }

    public func createTag(name: String, color: String) async throws -> Tag {
        struct Body: Encodable { var id: ID; var name: String; var color: String }
        return try await send("POST", "/api/v1/tags", json: Body(id: SettingsID.new("tag"), name: name, color: color))
    }

    public func updateTag(_ id: ID, name: String? = nil, color: String? = nil) async throws -> Tag {
        var body: [String: JSONValue] = [:]
        if let name { body["name"] = .string(name) }
        if let color { body["color"] = .string(color) }
        return try await send("PATCH", "/api/v1/tags/\(Self.escape(id))", json: body)
    }

    public func deleteTag(_ id: ID) async throws {
        try await sendNoContent("DELETE", "/api/v1/tags/\(Self.escape(id))")
    }

    // MARK: Split inbox

    public func splits() async throws -> [SettingsSplit] { try await list("/api/v1/splits") }

    public func createSplit(name: String, query: String) async throws -> SettingsSplit {
        struct Body: Encodable { var id: ID; var name: String; var query: String; var enabled = true }
        return try await send("POST", "/api/v1/splits", json: Body(id: SettingsID.new("spl"), name: name, query: query))
    }

    public func updateSplit(_ id: ID, name: String? = nil, query: String? = nil, enabled: Bool? = nil) async throws -> SettingsSplit {
        var body: [String: JSONValue] = [:]
        if let name { body["name"] = .string(name) }
        if let query { body["query"] = .string(query) }
        if let enabled { body["enabled"] = .bool(enabled) }
        return try await send("PATCH", "/api/v1/splits/\(Self.escape(id))", json: body)
    }

    public func deleteSplit(_ id: ID) async throws {
        try await sendNoContent("DELETE", "/api/v1/splits/\(Self.escape(id))")
    }

    // MARK: Templates

    public func templates() async throws -> [SettingsTemplate] { try await list("/api/v1/templates") }

    public func saveTemplate(id: ID?, name: String, shortcut: String?, subject: String?, html: String) async throws -> SettingsTemplate {
        var body: [String: JSONValue] = ["name": .string(name), "html": .string(html)]
        // PATCH replaces what is given: an emptied field is sent empty so it is cleared.
        if let id {
            body["shortcut"] = .string(shortcut ?? "")
            body["subject"] = .string(subject ?? "")
            return try await send("PATCH", "/api/v1/templates/\(Self.escape(id))", json: body)
        }
        body["id"] = .string(SettingsID.new("tpl"))
        if let shortcut, !shortcut.isEmpty { body["shortcut"] = .string(shortcut) }
        if let subject, !subject.isEmpty { body["subject"] = .string(subject) }
        return try await send("POST", "/api/v1/templates", json: body)
    }

    public func deleteTemplate(_ id: ID) async throws {
        try await sendNoContent("DELETE", "/api/v1/templates/\(Self.escape(id))")
    }

    // MARK: Senders

    public func senders() async throws -> [SettingsSender] { try await list("/api/v1/senders") }

    /// POST /api/v1/senders: protocol `SenderUpdate` (absent field = unchanged).
    public func updateSender(email: String, vip: Bool? = nil, blocked: Bool? = nil, allowImages: Bool? = nil, screening: SettingsSender.Screening? = nil) async throws -> SettingsSender {
        var body: [String: JSONValue] = ["email": .string(email)]
        if let vip { body["vip"] = .bool(vip) }
        if let blocked { body["blocked"] = .bool(blocked) }
        if let allowImages { body["allowImages"] = .bool(allowImages) }
        if let screening { body["screening"] = .string(screening.rawValue) }
        return try await send("POST", "/api/v1/senders", json: body)
    }

    // MARK: AI assist

    public func aiConfig() async throws -> SettingsAIConfig {
        try await send("GET", "/api/v1/ai/config")
    }

    public func setAIConfig(provider: String, model: String?, baseUrl: String?, apiKey: String?) async throws -> SettingsAIConfig {
        var body: [String: JSONValue] = ["provider": .string(provider)]
        if let model, !model.isEmpty { body["model"] = .string(model) }
        if let baseUrl, !baseUrl.isEmpty { body["baseUrl"] = .string(baseUrl) }
        if let apiKey, !apiKey.isEmpty { body["apiKey"] = .string(apiKey) }
        return try await send("PUT", "/api/v1/ai/config", json: body)
    }
}
