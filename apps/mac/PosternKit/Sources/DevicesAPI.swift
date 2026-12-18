import Foundation

/// Devices and pairing (forwarded to the Hub by the engine).
extension APIClient {
    public func devices() async throws -> [DevicesDevice] { try await list("/api/v1/devices") }

    public func renameDevice(_ id: ID, name: String) async throws -> DevicesDevice {
        try await send("PATCH", "/api/v1/devices/\(Self.escape(id))", json: ["name": name])
    }

    public func revokeDevice(_ id: ID) async throws {
        try await sendNoContent("DELETE", "/api/v1/devices/\(Self.escape(id))")
    }

    /// POST /pairing: a code and QR code another device can claim for 5 minutes.
    public func createPairingCode() async throws -> DevicesPairingCode {
        try await send("POST", "/api/v1/pairing")
    }

    /// Approve a claim. `password`: needed when the Hub answers 403 `reauth_required` (the engine
    /// turns it into the derived sign-in key for an account with an encryption password).
    /// `sealedAccountKey`: the account key sealed to the new device (ZeroAccessKeys.sealAccountKey).
    public func approvePairing(_ claimId: ID, password: String? = nil, sealedAccountKey: String? = nil) async throws {
        var body: [String: String] = [:]
        if let password { body["password"] = password }
        if let sealedAccountKey { body["sealedAccountKey"] = sealedAccountKey }
        try await sendNoContent("POST", "/api/v1/pairing/claims/\(Self.escape(claimId))/approve", json: body.isEmpty ? nil : body)
    }

    public func denyPairing(_ claimId: ID) async throws {
        try await sendNoContent("POST", "/api/v1/pairing/claims/\(Self.escape(claimId))/deny")
    }
}
