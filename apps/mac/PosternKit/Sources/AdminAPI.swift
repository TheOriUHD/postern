import Foundation

/// Hub administration (forwarded to the Hub by the engine; admins only, others get 403).
extension APIClient {
    public func adminStatus() async throws -> AdminStatus {
        try await send("GET", "/api/v1/admin/status")
    }

    /// PATCH /admin/settings {hubName?, registration?} → HubInfo
    public func adminUpdateHub(name: String? = nil, registration: String? = nil) async throws -> SettingsHubInfo {
        var body: [String: JSONValue] = [:]
        if let name { body["hubName"] = .string(name) }
        if let registration { body["registration"] = .string(registration) }
        return try await send("PATCH", "/api/v1/admin/settings", json: body)
    }

    public func adminUsers() async throws -> [AdminUser] { try await list("/api/v1/admin/users", key: "users") }

    public func adminUpdateUser(_ id: ID, role: String? = nil, disabled: Bool? = nil) async throws -> AdminUser {
        var body: [String: JSONValue] = [:]
        if let role { body["role"] = .string(role) }
        if let disabled { body["disabled"] = .bool(disabled) }
        return try await send("PATCH", "/api/v1/admin/users/\(Self.escape(id))", json: body)
    }

    public func adminDeleteUser(_ id: ID) async throws {
        try await sendNoContent("DELETE", "/api/v1/admin/users/\(Self.escape(id))")
    }

    public struct TemporaryPassword: Decodable, Sendable { public var temporaryPassword: String }

    /// startOver: for a user with an encryption password who lost it and the recovery key.
    public func adminResetPassword(_ id: ID, startOver: Bool = false) async throws -> TemporaryPassword {
        if startOver {
            let body: [String: JSONValue] = ["startOver": .bool(true)]
            return try await send("POST", "/api/v1/admin/users/\(Self.escape(id))/reset-password", json: body)
        }
        return try await send("POST", "/api/v1/admin/users/\(Self.escape(id))/reset-password")
    }

    public func adminInvites() async throws -> [AdminInvite] { try await list("/api/v1/admin/invites", key: "invites") }

    public func adminCreateInvite(email: String?, role: String) async throws -> AdminInvite {
        var body: [String: JSONValue] = ["role": .string(role)]
        if let email, !email.isEmpty { body["email"] = .string(email) }
        return try await send("POST", "/api/v1/admin/invites", json: body)
    }

    public func adminDeleteInvite(_ id: ID) async throws {
        try await sendNoContent("DELETE", "/api/v1/admin/invites/\(Self.escape(id))")
    }

    public func adminProviders() async throws -> AdminProviderApps {
        try await send("GET", "/api/v1/admin/providers")
    }

    public func adminSetGoogle(clientId: String, clientSecret: String) async throws -> AdminProviderApps {
        try await send("PUT", "/api/v1/admin/providers/google", json: ["clientId": clientId, "clientSecret": clientSecret])
    }

    public func adminSetMicrosoft(clientId: String, tenant: String?) async throws -> AdminProviderApps {
        var body: [String: String] = ["clientId": clientId]
        if let tenant, !tenant.isEmpty { body["tenant"] = tenant }
        return try await send("PUT", "/api/v1/admin/providers/microsoft", json: body)
    }

    public func adminSyncHealth() async throws -> [AdminSyncHealth] { try await list("/api/v1/admin/sync-health", key: "mailboxes") }
}
