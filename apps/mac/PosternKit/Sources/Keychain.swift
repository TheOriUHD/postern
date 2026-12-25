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
            let text = SecCopyErrorMessageString(s, nil) as String? ?? String(localized: "error \(s)")
            return String(localized: "Keychain: \(text)")
        }
    }
}

/// A generic-password item in the user's login keychain, readable only by this app
/// (the item's access control list names the app's code signature).
public struct SessionKeychain: Sendable {
    public let service: String
    public let account: String

    /// The item a release build used before 0.9.3. It was often created by a development build of the app, whose
    /// signature isn't the release's: macOS then asked for the login password on every launch. Read once more (that
    /// asks one last time), copied into the release's own item and removed.
    let legacyService: String?

    #if DEBUG
    /// Debug builds never touch the release's item: their own (`….debug`), or POSTERN_DEV_KEYCHAIN_SERVICE so
    /// parallel dev copies don't collide.
    public static let standard = SessionKeychain(
        service: ProcessInfo.processInfo.environment["POSTERN_DEV_KEYCHAIN_SERVICE"] ?? "\(defaultService).debug", account: "default")
    #else
    public static let standard = SessionKeychain(service: defaultService, account: "default", legacyService: legacyDefaultService)
    #endif

    /// `app.postern.hub-session.2`; a copy with another bundle id (the update test builds of
    /// scripts/package.sh --test) keeps its own item and never reads the real app's sign-in.
    static var defaultService: String { "\(legacyDefaultService).2" }

    static var legacyDefaultService: String {
        let id = Bundle.main.bundleIdentifier ?? "app.postern"
        return id.hasPrefix("app.postern.") ? "\(id).hub-session" : "app.postern.hub-session"
    }

    public init(service: String, account: String, legacyService: String? = nil) {
        self.service = service
        self.account = account
        self.legacyService = legacyService
    }

    private var query: [String: Any] { query(service: service) }

    private func query(service: String) -> [String: Any] {
        [kSecClass as String: kSecClassGenericPassword,
         kSecAttrService as String: service,
         kSecAttrAccount as String: account]
    }

    private func read(service: String) -> StoredSession? {
        var q = query(service: service)
        q[kSecReturnData as String] = true
        q[kSecMatchLimit as String] = kSecMatchLimitOne
        var out: CFTypeRef?
        guard SecItemCopyMatching(q as CFDictionary, &out) == errSecSuccess, let data = out as? Data else { return nil }
        return try? JSONDecoder().decode(StoredSession.self, from: data)
    }

    /// Whether an item exists, without reading it (no password prompt).
    private func exists(service: String) -> Bool {
        var q = query(service: service)
        q[kSecReturnAttributes as String] = true
        return SecItemCopyMatching(q as CFDictionary, nil) == errSecSuccess
    }

    /// Removes an item if that needs no prompt; otherwise it stays (never read again).
    private func removeQuietly(service: String) {
        var q = query(service: service)
        q[kSecUseAuthenticationUI as String] = kSecUseAuthenticationUIFail
        SecItemDelete(q as CFDictionary)
    }

    public func load() -> StoredSession? {
        #if DEBUG
        // POSTERN_DEV_KEYCHAIN_SERVICE=env: the dev sign-in comes from the environment only
        // (works while the login keychain is locked; nothing is stored).
        if service == "env" {
            let env = ProcessInfo.processInfo.environment
            guard let hub = env["POSTERN_DEV_HUB_URL"], let token = env["POSTERN_DEV_HUB_TOKEN"] else { return nil }
            return StoredSession(hubURL: hub, token: token, hubName: "Development Hub")
        }
        #endif
        if let s = read(service: service) { return s }
        guard let legacy = legacyService, exists(service: legacy), let s = read(service: legacy) else { return nil }
        // Moved into an item this build creates itself, which it can read without asking.
        if (try? save(s)) != nil { removeQuietly(service: legacy) }
        return s
    }

    public func save(_ session: StoredSession) throws {
        #if DEBUG
        if service == "env" { return }
        #endif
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
        #if DEBUG
        if service == "env" { return }
        #endif
        SecItemDelete(query as CFDictionary)
        if let legacy = legacyService { removeQuietly(service: legacy) }
    }
}
