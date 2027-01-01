import Foundation

/// Account and mailbox endpoints. `/account/*`, `/auth/*` and mailbox changes go to the Hub
/// through the engine; GET /mailboxes is the engine's own (configuration merged with its sync state).
extension APIClient {
    // MARK: Account

    public func accountSession() async throws -> AccountsSession {
        try await send("GET", "/api/v1/auth/session")
    }

    /// PATCH /account. Changing the email needs the current password (the Hub asks again after 10 minutes).
    public func updateAccount(name: String?, email: String?, currentPassword: String?) async throws -> AccountsUser {
        var body: [String: JSONValue] = [:]
        if let name { body["name"] = .string(name) }
        if let email { body["email"] = .string(email) }
        if let currentPassword, !currentPassword.isEmpty { body["currentPassword"] = .string(currentPassword) }
        return try await send("PATCH", "/api/v1/account", json: body)
    }

    public func changePassword(current: String, new: String) async throws {
        try await sendNoContent("POST", "/api/v1/account/password", json: ["currentPassword": current, "newPassword": new])
    }

    /// GET /account/export: a JSON file with the account's configuration (no passwords).
    public func exportAccount() async throws -> Data {
        try await download("/api/v1/account/export")
    }

    public func deleteAccount(password: String) async throws {
        try await sendNoContent("DELETE", "/api/v1/account", json: ["password": password])
    }

    /// Throws `PlusStepUp` when the Hub wants the password first (signed in a while ago).
    public func totpSetup(password: String? = nil) async throws -> AccountsTotpSetup {
        let path = "/api/v1/account/totp/setup"
        let body = try password.map { try APIJSON.encoder().encode(["password": $0]) }
        let (data, http) = try await performRaw(request("POST", path, body: body))
        if let step = PlusStepUp(status: http.statusCode, body: data) { throw step }
        try check(data, http)
        do {
            return try APIJSON.decoder().decode(AccountsTotpSetup.self, from: data)
        } catch {
            throw APIError.decoding("\(path): \(error)")
        }
    }

    public func totpEnable(code: String) async throws -> AccountsRecoveryCodes {
        try await send("POST", "/api/v1/account/totp/enable", json: ["code": code])
    }

    public func totpDisable(password: String) async throws {
        try await sendNoContent("POST", "/api/v1/account/totp/disable", json: ["password": password])
    }

    public func passkeys() async throws -> [AccountsPasskey] { try await list("/api/v1/account/passkeys") }

    public func deletePasskey(_ id: ID) async throws {
        try await sendNoContent("DELETE", "/api/v1/account/passkeys/\(Self.escape(id))")
    }

    public func securityEvents(limit: Int = 50) async throws -> [AccountsSecurityEvent] {
        try await list("/api/v1/account/security-events", key: "events", query: [.init(name: "limit", value: String(limit))])
    }

    // MARK: Mailboxes

    public func mailboxesFull() async throws -> [AccountsMailbox] { try await list("/api/v1/mailboxes") }

    public func discoverMailbox(email: String) async throws -> AccountsDiscoverResult {
        try await send("POST", "/api/v1/mailboxes/discover", json: ["email": email])
    }

    public func addMailbox(_ req: AccountsAddMailbox) async throws -> AccountsMailbox {
        try await send("POST", "/api/v1/mailboxes", json: req)
    }

    /// PATCH /mailboxes/{id}: protocol `UpdateMailboxRequest`.
    public func updateMailbox(_ id: ID, displayName: String? = nil, color: String? = nil, notify: AccountsMailbox.Notify? = nil, sound: AccountsMailbox.Sound? = nil, paused: Bool? = nil) async throws -> AccountsMailbox {
        var body: [String: JSONValue] = [:]
        if let sound { body["sound"] = .string(sound.rawValue) }
        if let displayName { body["displayName"] = .string(displayName) }
        if let color { body["color"] = .string(color) }
        if let notify { body["notify"] = .string(notify.rawValue) }
        if let paused { body["paused"] = .bool(paused) }
        return try await send("PATCH", "/api/v1/mailboxes/\(Self.escape(id))", json: body)
    }

    /// PUT /mailboxes/{id}/credentials (password or JMAP token; the Hub verifies first).
    public func updateMailboxCredentials(_ id: ID, password: String? = nil, token: String? = nil) async throws -> AccountsMailbox {
        var body: [String: JSONValue] = [:]
        if let password { body["password"] = .string(password) }
        if let token { body["token"] = .string(token) }
        return try await send("PUT", "/api/v1/mailboxes/\(Self.escape(id))/credentials", json: body)
    }

    public func resyncMailbox(_ id: ID) async throws {
        try await sendNoContent("POST", "/api/v1/mailboxes/\(Self.escape(id))/resync")
    }

    public func removeMailbox(_ id: ID) async throws {
        try await sendNoContent("DELETE", "/api/v1/mailboxes/\(Self.escape(id))")
    }

    /// POST /mailboxes/oauth/start → the provider's sign-in page. It returns to the Hub, which
    /// adds (or reconnects) the mailbox; the change feed then brings it here.
    public func mailboxOAuthStart(provider: String, loginHint: String?, mailboxId: ID? = nil) async throws -> AccountsOAuthStart {
        var body: [String: JSONValue] = ["provider": .string(provider), "returnTo": .string("/settings/mailboxes")]
        if let loginHint { body["loginHint"] = .string(loginHint) }
        if let mailboxId { body["mailboxId"] = .string(mailboxId) }
        return try await send("POST", "/api/v1/mailboxes/oauth/start", json: body)
    }

    public func mailboxDeviceStart(loginHint: String?, mailboxId: ID? = nil) async throws -> AccountsDeviceFlowStart {
        var body: [String: JSONValue] = ["provider": .string("microsoft")]
        if let loginHint { body["loginHint"] = .string(loginHint) }
        if let mailboxId { body["mailboxId"] = .string(mailboxId) }
        return try await send("POST", "/api/v1/mailboxes/oauth/device/start", json: body)
    }

    public func mailboxDeviceStatus(_ flowId: ID) async throws -> AccountsDeviceFlowStatus {
        try await send("GET", "/api/v1/mailboxes/oauth/device/\(Self.escape(flowId))")
    }
}
