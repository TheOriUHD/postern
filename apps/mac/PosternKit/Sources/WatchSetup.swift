import Foundation

/// The phone's part in connecting an Apple Watch (the watch's side is apps/watch).
public enum WatchRelay {
    /// A request the watch asks the phone to pass on may only go to the phone's own Hub: same
    /// scheme, host and port, and a path under its /api/v1/.
    public static func allows(_ url: URL, hub: URL) -> Bool {
        func port(_ u: URL) -> Int { u.port ?? (u.scheme?.lowercased() == "https" ? 443 : 80) }
        guard url.scheme?.lowercased() == hub.scheme?.lowercased(),
              url.host()?.lowercased() == hub.host()?.lowercased(),
              port(url) == port(hub), url.user() == nil, url.password() == nil
        else { return false }
        let base = hub.path().hasSuffix("/") ? String(hub.path().dropLast()) : hub.path()
        let path = url.path(percentEncoded: false)
        return path.hasPrefix(base + "/api/v1/") && !path.contains("/../") && !path.hasSuffix("/..")
    }
}

extension APIClient {
    /// A device sign-in of its own for the watch, which the Hub removes together with this phone's.
    public func createWatchSignIn() async throws -> AuthResult {
        try await send("POST", "/api/v1/devices/current/companions", json: ["client": "watchos", "deviceName": "Apple Watch"])
    }
}
