import Foundation
import PosternKit
import Security

/// This account's Hub and sign-in where the notification service extension can read them, so it
/// can ask the Hub for a sender's company icon: one keychain item in the group the two share
/// (`PosternKeychainGroup`), kept on this device only and removed on sign-out.
enum NotificationHubAccess {
    /// The item's service; NotificationService.swift reads the same name.
    static let service = "app.postern.notification-hub"

    private static func query() -> [String: Any] {
        var q: [String: Any] = [kSecClass as String: kSecClassGenericPassword,
                                kSecAttrService as String: service,
                                kSecAttrAccount as String: "default"]
        if let g = Bundle.main.object(forInfoDictionaryKey: "PosternKeychainGroup") as? String,
           !g.isEmpty, !g.hasPrefix("$"), !g.hasPrefix(".") {
            q[kSecAttrAccessGroup as String] = g
        }
        return q
    }

    static func store(_ session: StoredSession?) {
        SecItemDelete(query() as CFDictionary)
        guard let session, let data = try? JSONEncoder().encode(session) else { return }
        var add = query()
        add[kSecValueData as String] = data
        // Pushes come while the phone is locked.
        add[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
        SecItemAdd(add as CFDictionary, nil)
    }
}
