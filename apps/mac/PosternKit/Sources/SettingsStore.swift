import Foundation
import Observation
import os

/// State shared by the Settings window, the rule editor and the Hub administration window:
/// the settings document (account + this device), who is signed in, the Hub's description and
/// the full mailbox list. Settings changes are applied at once and put back if the Hub refuses
/// them (the web's optimistic `useUpdateSettings`).
@MainActor
@Observable
public final class SettingsStore {
    public let api: APIClient
    public private(set) var doc: SettingsDocument = .defaults
    public private(set) var loaded = false
    public private(set) var hub: SettingsHubInfo?
    public private(set) var user: AccountsUser?
    public private(set) var device: DevicesDevice?
    public private(set) var mailboxes: [AccountsMailbox] = []
    /// Why the first load failed, in words (nil once loaded).
    public private(set) var loadError: String?
    /// The last failed change, shown as a banner until dismissed or the next change.
    public var changeError: String?
    /// Bumped when rules change in any window, so lists reload.
    public private(set) var rulesRevision = 0

    private static let log = Logger(subsystem: "app.postern", category: "settings")
    private var pending = 0

    public init(api: APIClient) {
        self.api = api
    }

    /// Posted (object: the new `SettingsDevice`) when this Mac's own settings were saved, so the
    /// notification code follows them at once.
    public static let deviceSettingsChanged = Notification.Name("app.postern.deviceSettingsChanged")

    public var account: SettingsAccount { doc.account }
    public var deviceSettings: SettingsDevice { doc.device }
    public var isAdmin: Bool { user?.isAdmin == true }

    /// Loads everything the sections share. Safe to call again (refresh).
    public func load() async {
        do {
            async let d = api.settingsDocument()
            async let s = api.accountSession()
            async let h = api.settingsHubInfo()
            let (doc, session, hub) = try await (d, s, h)
            if pending == 0 { self.doc = doc }
            user = session.user
            device = session.device
            self.hub = hub
            loaded = true
            loadError = nil
        } catch {
            Self.log.error("settings load failed: \(String(describing: error), privacy: .public)")
            if !loaded { loadError = SettingsErrorText.describe(error, fallback: String(localized: "Your settings couldn't be loaded. Try again.")) }
        }
        await reloadMailboxes()
    }

    public func reloadMailboxes() async {
        if let list = try? await api.mailboxesFull() { mailboxes = list.sorted { ($0.sortOrder, $0.email) < ($1.sortOrder, $1.email) } }
    }

    public func noteMailbox(_ m: AccountsMailbox) {
        if let i = mailboxes.firstIndex(where: { $0.id == m.id }) { mailboxes[i] = m } else { mailboxes.append(m) }
    }

    public func forgetMailbox(_ id: ID) { mailboxes.removeAll { $0.id == id } }

    public func noteUser(_ u: AccountsUser) { user = u }
    public func noteHub(_ h: SettingsHubInfo) { hub = h }
    public func rulesChanged() {
        rulesRevision += 1
        NotificationCenter.default.post(name: .posternRulesChanged, object: nil)
    }

    /// Applies `patch` now and sends it; on failure the previous values come back and the
    /// reason is shown.
    public func set(_ patch: SettingsPatch) async {
        let before = doc
        doc = patch.applied(to: doc)
        changeError = nil
        pending += 1
        defer { pending -= 1 }
        do {
            let saved = try await api.updateSettings(patch)
            if pending == 1 { doc = saved }
            if !patch.device.isEmpty { NotificationCenter.default.post(name: Self.deviceSettingsChanged, object: saved.device) }
        } catch {
            doc = before
            changeError = SettingsErrorText.describe(error, fallback: String(localized: "That change wasn't saved. Try again."))
        }
    }

    public func setAccount(_ key: SettingsAccount.CodingKeysPublic, _ value: JSONValue) async {
        await set(.account(key, value))
    }

    public func setDevice(_ key: String, _ value: JSONValue) async {
        await set(.device(key, value))
    }
}

extension Notification.Name {
    /// Rules were saved, deleted or imported (mail windows reload their Quick Steps).
    public static let posternRulesChanged = Notification.Name("PosternRulesChanged")
}
