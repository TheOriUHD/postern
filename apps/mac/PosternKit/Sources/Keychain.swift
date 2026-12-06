import Foundation
import Security

/// What this Mac needs to reach its Hub: the address, the device token and, behind
/// Cloudflare Access, the gateway's service-token headers. Kept as one Keychain item.
public struct StoredSession: Codable, Sendable, Hashable {
    public var hubURL: String
    public var token: String
    public var edgeHeaders: [String: String]?
    public var hubName: String?
    public var userEmail: String?

    public init(hubURL: String, token: String, edgeHeaders: [String: String]? = nil, hubName: String? = nil, userEmail: String? = nil) {
        self.hubURL = hubURL
        self.token = token
        self.edgeHeaders = edgeHeaders
        self.hubName = hubName
        self.userEmail = userEmail
    }
}

public enum KeychainError: Error, LocalizedError, Sendable {
    case status(OSStatus)

    public var errorDescription: String? {
        switch self {
        case .status(let s):
            let text = SecCopyErrorMessageString(s, nil) as String? ?? "error \(s)"
            return "Keychain: \(text)"
        }
    }
}

/// A generic-password item in the user's login keychain, readable only by this app
/// (the item's access control list names the app's code signature).
public struct SessionKeychain: Sendable {
    public let service: String
    public let account: String

    public static let standard = SessionKeychain(service: "app.postern.hub-session", account: "default")

    public init(service: String, account: String) {
        self.service = service
        self.account = account
    }

    private var query: [String: Any] {
        [kSecClass as String: kSecClassGenericPassword,
         kSecAttrService as String: service,
         kSecAttrAccount as String: account]
    }

    public func load() -> StoredSession? {
        var q = query
        q[kSecReturnData as String] = true
        q[kSecMatchLimit as String] = kSecMatchLimitOne
        var out: CFTypeRef?
        guard SecItemCopyMatching(q as CFDictionary, &out) == errSecSuccess, let data = out as? Data else { return nil }
        return try? JSONDecoder().decode(StoredSession.self, from: data)
    }

    public func save(_ session: StoredSession) throws {
        let data = try JSONEncoder().encode(session)
        let update: [String: Any] = [kSecValueData as String: data]
        var status = SecItemUpdate(query as CFDictionary, update as CFDictionary)
        if status == errSecItemNotFound {
            var add = query
            add[kSecValueData as String] = data
            add[kSecAttrLabel as String] = "Postern Hub sign-in"
            add[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
            status = SecItemAdd(add as CFDictionary, nil)
        }
        guard status == errSecSuccess else { throw KeychainError.status(status) }
    }

    public func delete() {
        SecItemDelete(query as CFDictionary)
    }
}
