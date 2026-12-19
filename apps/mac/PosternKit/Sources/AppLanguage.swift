import Foundation
import Observation

/// Which language the app shows. The account setting (`AccountSettings.language`, synced:
/// "system", "en", "de" or any BCP 47 tag) applies to every device; this device can override it.
public enum AppLanguageResolver {
    /// The local override that means "use the account's language" (the default).
    public static let followAccount = "account"
    /// Follow the device's own language.
    public static let system = "system"

    /// The language to show: the local override unless it follows the account, else the account
    /// setting, else the system's. Returns "system" or a language tag.
    public static func effective(local: String?, account: String?) -> String {
        let l = normalized(local)
        if let l, l != followAccount { return l }
        return normalized(account).flatMap { $0 == followAccount ? nil : $0 } ?? system
    }

    /// The app's `AppleLanguages` for an effective language: nil follows the system.
    public static func appleLanguages(for effective: String) -> [String]? {
        guard let tag = normalized(effective), tag != system, tag != followAccount else { return nil }
        return [tag]
    }

    private static func normalized(_ s: String?) -> String? {
        guard let t = s?.trimmingCharacters(in: .whitespaces), !t.isEmpty else { return nil }
        return t
    }
}

/// This device's language: the local override, the last known account language, and the app's
/// `AppleLanguages`, which macOS reads at launch. A change while running takes effect after a
/// restart (`needsRestart`).
@MainActor
@Observable
public final class AppLanguage {
    public static let shared = AppLanguage(defaults: .standard)

    /// UserDefaults keys.
    static let localKey = "languageOverride"
    static let accountKey = "accountLanguage"
    /// The `AppleLanguages` value Postern last wrote, so it only removes its own (a choice made in
    /// System Settings ▸ General ▸ Language & Region stays).
    static let appliedKey = "appliedAppleLanguages"
    static let appleLanguagesKey = "AppleLanguages"

    @ObservationIgnored private let defaults: UserDefaults
    /// "account" (default), "system" or a language tag.
    public private(set) var local: String
    /// The account setting as last synced.
    public private(set) var account: String
    /// The language this run started in.
    public let launchEffective: String

    public init(defaults: UserDefaults) {
        self.defaults = defaults
        let l = defaults.string(forKey: Self.localKey) ?? AppLanguageResolver.followAccount
        let a = defaults.string(forKey: Self.accountKey) ?? AppLanguageResolver.system
        local = l
        account = a
        launchEffective = AppLanguageResolver.effective(local: l, account: a)
        apply()
    }

    public var effective: String { AppLanguageResolver.effective(local: local, account: account) }

    /// The language changed since launch: it shows after Postern restarts.
    public var needsRestart: Bool { effective != launchEffective }

    public func setLocal(_ value: String) {
        guard value != local else { return }
        local = value
        defaults.set(value, forKey: Self.localKey)
        apply()
    }

    /// The account setting arrived (sign-in, sync, a change on another device or here).
    public func noteAccount(_ value: String) {
        guard value != account else { return }
        account = value
        defaults.set(value, forKey: Self.accountKey)
        apply()
    }

    private func apply() {
        let applied = defaults.stringArray(forKey: Self.appliedKey)
        if let want = AppLanguageResolver.appleLanguages(for: effective) {
            defaults.set(want, forKey: Self.appleLanguagesKey)
            defaults.set(want, forKey: Self.appliedKey)
        } else if let applied {
            if defaults.stringArray(forKey: Self.appleLanguagesKey) == applied {
                defaults.removeObject(forKey: Self.appleLanguagesKey)
            }
            defaults.removeObject(forKey: Self.appliedKey)
        }
    }
}
