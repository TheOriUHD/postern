import Foundation
import Security

/// The watch's Hub sign-in (WatchCredentials) in the watch's keychain, readable after the first
/// unlock so background refreshes can update the complication. Never leaves this watch.
///
/// Debug builds can take the sign-in from the environment instead (the simulator has no phone to
/// hand one over): POSTERN_DEV_HUB_URL and POSTERN_DEV_HUB_TOKEN, see apps/watch/README.md.
enum CredentialStore {
    static let service = "app.postern.watch.hub"
    static let account = "session"

    static func load() -> WatchCredentials? {
        #if DEBUG
        if let dev = devCredentials() { return dev }
        #endif
        var query = baseQuery()
        query[kSecReturnData as String] = true
        query[kSecMatchLimit as String] = kSecMatchLimitOne
        var out: CFTypeRef?
        guard SecItemCopyMatching(query as CFDictionary, &out) == errSecSuccess, let data = out as? Data else { return nil }
        return try? JSONDecoder().decode(WatchCredentials.self, from: data)
    }

    @discardableResult
    static func save(_ c: WatchCredentials) -> Bool {
        #if DEBUG
        if devCredentials() != nil { return true }
        #endif
        guard let data = try? JSONEncoder().encode(c) else { return false }
        SecItemDelete(baseQuery() as CFDictionary)
        var add = baseQuery()
        add[kSecValueData as String] = data
        add[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
        return SecItemAdd(add as CFDictionary, nil) == errSecSuccess
    }

    static func clear() {
        SecItemDelete(baseQuery() as CFDictionary)
    }

    private static func baseQuery() -> [String: Any] {
        [kSecClass as String: kSecClassGenericPassword, kSecAttrService as String: service, kSecAttrAccount as String: account]
    }

    #if DEBUG
    /// The DEBUG hook: a dev Hub's address and a device token from the launch environment.
    static func devCredentials() -> WatchCredentials? {
        let env = ProcessInfo.processInfo.environment
        guard let hub = env["POSTERN_DEV_HUB_URL"], let token = env["POSTERN_DEV_HUB_TOKEN"], !hub.isEmpty, !token.isEmpty else { return nil }
        return WatchCredentials(hubURL: hub, token: token, deviceId: env["POSTERN_DEV_DEVICE_ID"] ?? "dev", hubName: "Dev Hub", setupId: "dev")
    }
    #endif
}
