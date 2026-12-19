import Foundation
import Security

/// This device's Sound setting where the notification service extension can read it: a tiny
/// keychain item in the group the two share (`PosternKeychainGroup`). The relay asks for the
/// default sound on every push; the extension takes it away when Sound is off.
enum NotificationSound {
    /// The item's service; NotificationService.swift reads the same name.
    static let service = "app.postern.notification-sound"

    private static var group: String? {
        guard let g = Bundle.main.object(forInfoDictionaryKey: "PosternKeychainGroup") as? String,
              !g.isEmpty, !g.hasPrefix("$"), !g.hasPrefix(".") else { return nil }
        return g
    }

    private static func query() -> [String: Any] {
        var q: [String: Any] = [kSecClass as String: kSecClassGenericPassword,
                                kSecAttrService as String: service,
                                kSecAttrAccount as String: "default"]
        if let group { q[kSecAttrAccessGroup as String] = group }
        return q
    }

    /// Off is stored; on (the default) removes the item, so a missing item means sound.
    static func store(_ on: Bool) {
        SecItemDelete(query() as CFDictionary)
        guard !on else { return }
        var add = query()
        add[kSecValueData as String] = Data("0".utf8)
        // Pushes come while the phone is locked.
        add[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
        SecItemAdd(add as CFDictionary, nil)
    }
}
