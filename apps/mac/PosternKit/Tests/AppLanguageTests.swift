import Foundation
import Testing
@testable import PosternKit

struct AppLanguageResolverTests {
    @Test func localOverrideWins() {
        #expect(AppLanguageResolver.effective(local: "de", account: "en") == "de")
        #expect(AppLanguageResolver.effective(local: "system", account: "de") == "system")
        #expect(AppLanguageResolver.effective(local: "fr-CA", account: "de") == "fr-CA")
    }

    @Test func followsAccountByDefault() {
        #expect(AppLanguageResolver.effective(local: "account", account: "de") == "de")
        #expect(AppLanguageResolver.effective(local: nil, account: "en") == "en")
        #expect(AppLanguageResolver.effective(local: "", account: "de") == "de")
    }

    @Test func fallsBackToSystem() {
        #expect(AppLanguageResolver.effective(local: "account", account: nil) == "system")
        #expect(AppLanguageResolver.effective(local: nil, account: "") == "system")
        #expect(AppLanguageResolver.effective(local: "account", account: "system") == "system")
    }

    @Test func appleLanguages() {
        #expect(AppLanguageResolver.appleLanguages(for: "system") == nil)
        #expect(AppLanguageResolver.appleLanguages(for: "de") == ["de"])
        #expect(AppLanguageResolver.appleLanguages(for: "pt-BR") == ["pt-BR"])
    }
}

@MainActor
struct AppLanguageStoreTests {
    private func fresh() -> (UserDefaults, String) {
        let name = "AppLanguageTests.\(UUID().uuidString)"
        return (UserDefaults(suiteName: name)!, name)
    }

    private func own(_ d: UserDefaults, _ name: String) -> [String]? {
        d.persistentDomain(forName: name)?[AppLanguage.appleLanguagesKey] as? [String]
    }

    @Test func accountLanguageIsAppliedAndRestartFlagged() {
        let (d, name) = fresh()
        defer { d.removePersistentDomain(forName: name) }
        let lang = AppLanguage(defaults: d)
        #expect(lang.effective == "system")
        #expect(!lang.needsRestart)
        lang.noteAccount("de")
        #expect(own(d, name) == ["de"])
        #expect(lang.needsRestart)

        // Next launch starts in German and follows it.
        let next = AppLanguage(defaults: d)
        #expect(next.launchEffective == "de")
        #expect(!next.needsRestart)
    }

    @Test func localOverrideAndBackToSystem() {
        let (d, name) = fresh()
        defer { d.removePersistentDomain(forName: name) }
        let lang = AppLanguage(defaults: d)
        lang.noteAccount("de")
        lang.setLocal("en")
        #expect(own(d, name) == ["en"])
        lang.setLocal("system")
        #expect(own(d, name) == nil)
        lang.setLocal("account")
        #expect(own(d, name) == ["de"])
    }

    @Test func leavesALanguageItDidNotSet() {
        let (d, name) = fresh()
        defer { d.removePersistentDomain(forName: name) }
        d.set(["fr"], forKey: AppLanguage.appleLanguagesKey) // chosen in System Settings
        let lang = AppLanguage(defaults: d)
        lang.setLocal("system")
        #expect(own(d, name) == ["fr"])
    }
}
