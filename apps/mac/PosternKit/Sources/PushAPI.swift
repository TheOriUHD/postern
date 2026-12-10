import Foundation

extension APIClient {
    /// This device's APNs token, for the Hub to send new-mail pushes through the relay. A Mac gets
    /// them only while Postern is quit; while it runs, its own connection announces new mail.
    public func registerPush(token: String) async throws {
        try await sendNoContent("POST", "/api/v1/devices/current/push", json: ["kind": "relay", "platform": Self.pushPlatform, "token": token])
    }

    #if os(macOS)
    static let pushPlatform = "macos"
    #else
    static let pushPlatform = "ios"
    #endif

    public func unregisterPush() async throws {
        try await sendNoContent("DELETE", "/api/v1/devices/current/push")
    }
}
