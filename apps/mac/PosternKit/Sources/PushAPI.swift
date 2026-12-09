import Foundation

extension APIClient {
    /// This device's APNs token, for the Hub to send new-mail pushes through the relay.
    public func registerPush(token: String) async throws {
        try await sendNoContent("POST", "/api/v1/devices/current/push", json: ["kind": "relay", "platform": "ios", "token": token])
    }

    public func unregisterPush() async throws {
        try await sendNoContent("DELETE", "/api/v1/devices/current/push")
    }
}
