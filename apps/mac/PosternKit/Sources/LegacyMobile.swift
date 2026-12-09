import Foundation
import Security

/// What the React Native app (up to 0.9.x) left on an iPhone or iPad. The native app has the same
/// bundle id, so updating finds the same Keychain item and the same files: people stay signed in.
public enum LegacyMobile {
    /// expo-secure-store's item for `lib/session.ts`.
    static let keychainService = "app:no-auth"
    static let keychainKey = "mailclient.session.v1"

    /// `{mode:"hub", hubUrl, token, hubName?, edgeHeaders?}`; a saved demo has nothing to keep.
    static func session(from data: Data) -> StoredSession? {
        struct Old: Decodable {
            var mode: String
            var hubUrl: String?
            var token: String?
            var hubName: String?
            var edgeHeaders: [String: String]?
        }
        guard let old = try? JSONDecoder().decode(Old.self, from: data), old.mode == "hub",
              let hub = old.hubUrl, !hub.isEmpty, let token = old.token, !token.isEmpty else { return nil }
        return StoredSession(hubURL: hub, token: token, edgeHeaders: old.edgeHeaders, hubName: old.hubName)
    }

    /// What the old app remembered about this device (apps/mobile/src/data/prefs.ts).
    struct Preferences: Decodable {
        var pushAsked: Bool?
        var appLock: Bool?
        var watchDeviceId: String?
    }

    static func preferences(in database: URL) -> Preferences? {
        LegacyDrafts.values(database)["mailclient.prefs.v1"].flatMap { try? JSONDecoder().decode(Preferences.self, from: Data($0.utf8)) }
    }

    /// Carries them over: App Lock must be up from the first launch, the notification question
    /// is not asked again, and a connected watch can still be disconnected.
    static func takePreferences(from database: URL = LegacyDrafts.database, into defaults: UserDefaults = .standard) {
        guard let old = preferences(in: database) else { return }
        if old.appLock == true { defaults.set(true, forKey: "appLock") }
        if old.pushAsked == true { defaults.set(true, forKey: "pushAsked") }
        if let watch = old.watchDeviceId, !watch.isEmpty { defaults.set(watch, forKey: "watchDeviceId") }
    }

    private static var query: [String: Any] {
        [kSecClass as String: kSecClassGenericPassword,
         kSecAttrService as String: keychainService,
         kSecAttrAccount as String: Data(keychainKey.utf8)]
    }

    #if os(iOS)
    /// Moves the old sign-in into the native app's own item. The old item goes only once the new
    /// one is saved.
    static func takeSession(into keychain: SessionKeychain) -> StoredSession? {
        var q = query
        q[kSecReturnData as String] = true
        q[kSecMatchLimit as String] = kSecMatchLimitOne
        var out: CFTypeRef?
        guard SecItemCopyMatching(q as CFDictionary, &out) == errSecSuccess, let data = out as? Data,
              let s = session(from: data), (try? keychain.save(s)) != nil else { return nil }
        SecItemDelete(query as CFDictionary)
        return s
    }

    private static var documents: URL { FileManager.default.urls(for: .documentDirectory, in: .userDomainMask)[0] }

    /// The old app kept the engine's copy of the mail in Documents/engine/<hub>, with changes that
    /// may not have reached the Hub yet. It moves to where this app keeps it.
    static func moveEngineData(for hubURL: String) {
        let fm = FileManager.default
        let old = documents.appendingPathComponent("engine", isDirectory: true)
        let from = old.appendingPathComponent(EngineHost.hubKey(hubURL), isDirectory: true)
        let to = EngineHost.dataDir(for: hubURL)
        if fm.fileExists(atPath: from.path), !fm.fileExists(atPath: to.path) {
            try? fm.createDirectory(at: to.deletingLastPathComponent(), withIntermediateDirectories: true)
            try? fm.moveItem(at: from, to: to)
        }
        try? fm.removeItem(at: old)
    }
    #endif
}
