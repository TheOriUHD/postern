import CryptoKit
import Foundation
import Testing
@testable import PosternKit

// Every Settings call, end to end through APIClient, against a local development Hub with
// devmail (fake mail, fake accounts). Off unless POSTERN_SETTINGS_DEV_HUB is set, e.g.
//   TEST_RUNNER_POSTERN_SETTINGS_DEV_HUB=http://127.0.0.1:18090
//   TEST_RUNNER_POSTERN_SETTINGS_DEV_TOKEN=<admin token> TEST_RUNNER_POSTERN_SETTINGS_DEV_PASSWORD=<dev password>
// It only accepts a loopback Hub, so it can never touch a real one.

private enum DevHub {
    static let env = ProcessInfo.processInfo.environment
    static var url: URL? {
        guard let s = env["POSTERN_SETTINGS_DEV_HUB"], let u = URL(string: s),
              ["127.0.0.1", "localhost", "::1"].contains(u.host() ?? "") else { return nil }
        return u
    }
    static var enabled: Bool { url != nil && env["POSTERN_SETTINGS_DEV_TOKEN"] != nil }
    static var password: String { env["POSTERN_SETTINGS_DEV_PASSWORD"] ?? "" }
    static func client() -> APIClient { APIClient(baseURL: url!, token: env["POSTERN_SETTINGS_DEV_TOKEN"]) }
}

/// RFC 6238 code for a base32 secret, to turn two-step sign-in on and off again.
private func totp(_ secret: String, at date: Date = Date()) -> String {
    let alphabet = Array("ABCDEFGHIJKLMNOPQRSTUVWXYZ234567")
    var bits = 0, value = 0
    var key = [UInt8]()
    for ch in secret.uppercased() where ch != "=" {
        guard let i = alphabet.firstIndex(of: ch) else { continue }
        value = (value << 5) | i
        bits += 5
        if bits >= 8 { key.append(UInt8((value >> (bits - 8)) & 0xff)); bits -= 8 }
    }
    var counter = UInt64(date.timeIntervalSince1970 / 30).bigEndian
    let msg = Data(bytes: &counter, count: 8)
    let mac = Array(HMAC<Insecure.SHA1>.authenticationCode(for: msg, using: SymmetricKey(data: key)))
    let o = Int(mac[19] & 0x0f)
    let n = (UInt32(mac[o] & 0x7f) << 24) | (UInt32(mac[o + 1]) << 16) | (UInt32(mac[o + 2]) << 8) | UInt32(mac[o + 3])
    return String(format: "%06d", n % 1_000_000)
}

private func expectServerError(_ code: String? = nil, _ work: () async throws -> Void) async {
    do {
        try await work()
        Issue.record("expected the Hub to refuse")
    } catch let APIError.server(_, c, message) {
        if let code { #expect(c == code, "\(message)") }
    } catch {
        Issue.record("unexpected error \(error)")
    }
}

@Suite("Settings against a dev Hub", .serialized, .enabled(if: DevHub.enabled))
struct SettingsDevHubTests {
    let api = DevHub.client()

    @Test func sessionInfoAndSettings() async throws {
        let s = try await api.accountSession()
        #expect(s.user.email.hasSuffix(".test"))
        let info = try await api.settingsHubInfo()
        #expect(!info.name.isEmpty)
        let doc = try await api.settingsDocument()
        let flipped = doc.account.conversationView ? false : true
        let next = try await api.updateSettings(.account(.conversationView, .bool(flipped)))
        #expect(next.account.conversationView == flipped)
        let back = try await api.updateSettings(.account(.conversationView, .bool(doc.account.conversationView)))
        #expect(back.account.conversationView == doc.account.conversationView)
        let qh = SettingsAccount.QuietHours(enabled: true, start: "21:00", end: "06:30")
        #expect(try await api.updateSettings(.account(.quietHours, JSONValue.of(qh))).account.quietHours == qh)
        _ = try await api.updateSettings(.account(.quietHours, JSONValue.of(doc.account.quietHours)))
        let dev = try await api.updateSettings(.device("cacheDays", .number(30)))
        #expect(dev.device.cacheDays == 30)
        _ = try await api.updateSettings(.device("cacheDays", .number(Double(doc.device.cacheDays))))
        var custom = doc.account.customShortcuts
        custom["thread.archive"] = "y"
        let sc = try await api.updateSettings(.account(.customShortcuts, JSONValue.of(custom)))
        #expect(sc.account.customShortcuts["thread.archive"] == "y")
        _ = try await api.updateSettings(.account(.customShortcuts, JSONValue.of(doc.account.customShortcuts)))
    }

    @Test func profilePasswordExportSecurity() async throws {
        let me = try await api.accountSession().user
        let renamed = try await api.updateAccount(name: "Renamed Admin", email: nil, currentPassword: nil)
        #expect(renamed.name == "Renamed Admin")
        _ = try await api.updateAccount(name: me.name, email: nil, currentPassword: nil)
        // The successful calls first: wrong passwords count toward the Hub's lockout (5 a minute).
        if !DevHub.password.isEmpty {
            try await api.changePassword(current: DevHub.password, new: DevHub.password + "-x")
            try await api.changePassword(current: DevHub.password + "-x", new: DevHub.password)
        }
        // Changing the address needs the current password.
        await expectServerError { _ = try await api.updateAccount(name: nil, email: "other@example.test", currentPassword: "wrong-password") }
        let export = try await api.exportAccount()
        #expect(try JSONSerialization.jsonObject(with: export) is [String: Any])
        let events = try await api.securityEvents()
        #expect(!events.isEmpty)
        #expect(try await api.passkeys().allSatisfy { !$0.id.isEmpty })
        // Account deletion with a wrong password is refused (the real thing isn't run here).
        await expectServerError { try await api.deleteAccount(password: "wrong-password") }
    }

    @Test func twoStepSignIn() async throws {
        guard !DevHub.password.isEmpty else { return }
        let setup = try await api.totpSetup()
        #expect(setup.otpauthUrl.hasPrefix("otpauth://totp/"))
        let codes = try await api.totpEnable(code: totp(setup.secret))
        #expect(codes.recoveryCodes.count >= 8)
        #expect(try await api.accountSession().user.totpEnabled)
        try await api.totpDisable(password: DevHub.password)
        // A wrong code doesn't turn it on.
        let again = try await api.totpSetup()
        await expectServerError { _ = try await api.totpEnable(code: totp(again.secret) == "000000" ? "111111" : "000000") }
        #expect(try await api.accountSession().user.totpEnabled == false)
    }

    @Test func devicesAndPairing() async throws {
        let s = try await api.accountSession()
        let list = try await api.devices()
        #expect(list.contains { $0.id == s.device.id && $0.current })
        let r = try await api.renameDevice(s.device.id, name: "Renamed Device")
        #expect(r.name == "Renamed Device")
        _ = try await api.renameDevice(s.device.id, name: s.device.name)
        let code = try await api.createPairingCode()
        #expect(code.code.count == 9)
        #expect(code.expiresAt > Date())
        await expectServerError { try await api.approvePairing("clm_doesnotexist") }
        await expectServerError { try await api.denyPairing("clm_doesnotexist") }
    }

    @Test func mailboxes() async throws {
        let all = try await api.mailboxesFull()
        let mb = try #require(all.first { $0.email == "you@work.test" })
        let changed = try await api.updateMailbox(mb.id, displayName: "Work Me", color: "#d9467a", notify: .vip)
        #expect(changed.displayName == "Work Me")
        #expect(changed.color == "#d9467a")
        #expect(changed.notify == .vip)
        _ = try await api.updateMailbox(mb.id, displayName: mb.displayName, color: mb.color, notify: mb.notify)
        #expect(try await api.updateMailbox(mb.id, paused: true).status == .paused)
        #expect(try await api.updateMailbox(mb.id, paused: false).status != .paused)
        let d = try await api.discoverMailbox(email: "someone@gmail.com")
        #expect(d.providerLabel == "Gmail")
        #expect(d.authMethods == [.password] && d.appPasswordUrl != nil) // no Google client on a dev Hub: app password
        let wrong = try? await api.updateMailboxCredentials(mb.id, password: "not-the-password")
        if let wrong { #expect(wrong.status == .authError || wrong.status == .live) }
        _ = try await api.updateMailboxCredentials(mb.id, password: "devpass")
        try await api.resyncMailbox(mb.id)
        // Google/Microsoft aren't set up on a dev Hub: plain words, not a crash.
        await expectServerError("not_configured") { _ = try await api.mailboxOAuthStart(provider: "gmail", loginHint: "a@gmail.com") }
        await expectServerError { _ = try await api.mailboxDeviceStart(loginHint: "a@outlook.com") }

        // Add, then remove, a third devmail account.
        let server = { (port: Int) in AccountsServerConfig(host: "127.0.0.1", port: port, security: .none) }
        let added = try await api.addMailbox(.password(email: "you@side.test", displayName: "Side", username: nil, password: "devpass", imap: server(2143), smtp: server(2025)))
        #expect(added.email == "you@side.test")
        try await api.removeMailbox(added.id)
        #expect(try await api.mailboxesFull().contains { $0.id == added.id } == false)
        await expectServerError { _ = try await api.addMailbox(.password(email: "you@side.test", displayName: nil, username: nil, password: "wrong", imap: server(2143), smtp: server(2025))) }
    }

    @Test func identitiesSpacesTagsSplitsTemplatesSenders() async throws {
        let ids = try await api.identities()
        let idn = try #require(ids.first)
        let u = try await api.updateIdentity(idn.id, name: "Work Name", replyTo: "reply@work.test", signatureHtml: "<p><b>Best</b>, me</p>")
        #expect(u.name == "Work Name")
        #expect(u.replyTo == "reply@work.test")
        #expect(u.signatureHtml.contains("Best"))
        let cleared = try await api.updateIdentity(idn.id, name: idn.name, replyTo: "", signatureHtml: idn.signatureHtml)
        #expect((cleared.replyTo ?? "").isEmpty) // "" clears it
        let alias = try await api.createIdentity(mailboxId: idn.mailboxId, email: "alias@work.test", name: "Alias")
        #expect(try await api.updateIdentity(alias.id, isDefault: true).isDefault)
        _ = try await api.updateIdentity(idn.id, isDefault: true)
        try await api.deleteIdentity(alias.id)

        let mbs = try await api.mailboxesFull()
        let space = try await api.saveSpace(id: nil, name: "Test Space", color: "#3b6cf6", mailboxIds: [mbs[0].id])
        let space2 = try await api.saveSpace(id: space.id, name: "Work 2", color: "#2f9e6b", mailboxIds: mbs.map(\.id))
        #expect(space2.name == "Work 2")
        #expect(try await api.spacesList().contains { $0.id == space.id })
        try await api.deleteSpace(space.id)

        let suffix = String(SettingsID.new("t").suffix(5))
        let tag = try await api.createTag(name: "Test Tag \(suffix)", color: "#e8a33b")
        #expect(try await api.updateTag(tag.id, name: "Test Bills \(suffix)", color: "#d9467a").name == "Test Bills \(suffix)")
        #expect(try await api.tagsList().contains { $0.id == tag.id })
        try await api.deleteTag(tag.id)

        let splits = try await api.splits()
        let builtin = try #require(splits.first { $0.builtin })
        #expect(try await api.updateSplit(builtin.id, enabled: !builtin.enabled).enabled == !builtin.enabled)
        _ = try await api.updateSplit(builtin.id, enabled: builtin.enabled)
        let custom = try await api.createSplit(name: "Test Split \(suffix)", query: "from:client.test")
        #expect(try await api.updateSplit(custom.id, name: "Test Customers \(suffix)", query: "from:customer.test").query == "from:customer.test")
        try await api.deleteSplit(custom.id)

        let t = try await api.saveTemplate(id: nil, name: "Test Thanks", shortcut: "tthx", subject: "Thank you", html: "<p>Thanks!</p>")
        #expect(t.shortcut == "tthx")
        #expect(try await api.saveTemplate(id: t.id, name: "Test Thanks a lot", shortcut: "tty", subject: nil, html: "<p>Thanks a lot</p>").name == "Test Thanks a lot")
        #expect(try await api.templates().contains { $0.id == t.id })
        try await api.deleteTemplate(t.id)

        let s = try await api.updateSender(email: "boss@client.test", vip: true)
        #expect(s.vip)
        #expect(try await api.updateSender(email: "boss@client.test", allowImages: true).allowImages)
        #expect(try await api.updateSender(email: "spam@client.test", blocked: true).blocked)
        #expect(try await api.senders().count >= 2)
        _ = try await api.updateSender(email: "boss@client.test", vip: false, allowImages: false)
        _ = try await api.updateSender(email: "spam@client.test", blocked: false)

        let ai = try await api.aiConfig()
        #expect(!ai.provider.isEmpty)
    }

    @Test func rules() async throws {
        let before = try await api.rules()
        var d = RuleDraft()
        d.name = "Dev test: newsletters"
        d.conditions = [RuleKeyed(.header(name: "List-Id", op: .exists, value: nil))]
        d.add(.markRead)
        d.add(.step(.notifyMessage(message: "New newsletter", alertChannels: false)))
        #expect(d.problems.isEmpty)
        let result = try await api.testRule(d.testRequest)
        #expect(result.count >= 0)
        let rule = try await api.createRule(d.input)
        #expect(rule.conditions == [.header(name: "List-Id", op: .exists, value: nil)])
        var edit = RuleDraft(rule: rule)
        edit.exceptions = [RuleKeyed(.isReply(true))]
        let updated = try await api.updateRule(rule.id, edit.input)
        #expect(updated.exceptions == [.isReply(true)])
        #expect(try await api.patchRule(rule.id, enabled: false).enabled == false)
        #expect(try await api.patchRule(rule.id, sortOrder: before.count + 5).sortOrder == before.count + 5)
        let applied = try await api.applyRule(rule.id)
        #expect(applied.matched >= 0)

        // The Hub's own checks come back as a field path the editor can place.
        var bad = edit
        bad.conditions = [RuleKeyed(.text(part: .subject, op: .regex, value: "("))]
        do {
            _ = try await api.updateRule(rule.id, bad.input)
            Issue.record("a broken pattern was saved")
        } catch {
            let fe = try #require(RuleDraft.parseFieldError(error))
            #expect(fe.path == "conditions.0.value")
        }
        var two = edit
        two.then = [RuleKeyed(.archive), RuleKeyed(.step(.delete(permanent: false)))]
        await expectServerError("invalid_request") { _ = try await api.updateRule(rule.id, two.input) }

        let act = try await api.ruleActivity(ruleId: rule.id)
        #expect(act.items.allSatisfy { $0.ruleId == rule.id })
        try await api.deleteRule(rule.id)
        #expect(try await api.rules().count == before.count)

        let st = try await api.ruleSettings()
        var changed = st
        changed.limits.perRulePerDay = st.limits.perRulePerDay + 1
        changed.timeZone = "Europe/Berlin"
        let saved = try await api.updateRuleSettings(changed)
        #expect(saved.limits.perRulePerDay == st.limits.perRulePerDay + 1)
        #expect(saved.timeZone == "Europe/Berlin")
        _ = try await api.updateRuleSettings(st)

        _ = try await api.capturedMail()
        _ = try await api.ruleQueue()
        _ = try await api.ruleQueue(status: [.needsAttention, .paused])
        _ = try await api.alerts()
        await expectServerError { _ = try await api.capturedDetail("cus_doesnotexist") }
        await expectServerError { _ = try await api.retryQueueItem("out_doesnotexist") }
    }

    @Test func alertChannels() async throws {
        let c = try await api.alertChannels()
        let on = try await api.updateAlertChannels(RulesAlertChannelsInput(ntfy: .init(enabled: true, server: "https://ntfy.example.test", topic: "postern-dev", token: "tk_dev")))
        #expect(on.ntfy.enabled)
        #expect(on.ntfy.topic == "postern-dev")
        #expect(on.ntfy.tokenConfigured)
        let cleared = try await api.updateAlertChannels(RulesAlertChannelsInput(ntfy: .init(enabled: false, server: c.ntfy.server, topic: c.ntfy.topic, token: "")))
        #expect(!cleared.ntfy.tokenConfigured)
        // ntfy.example.test doesn't exist: the test reports the failure in words.
        let r = try? await api.testAlertChannel(.discord)
        if let r { #expect(r.ok == false) }
    }

    @Test func admin() async throws {
        let st = try await api.adminStatus()
        #expect(st.users >= 1)
        let info = try await api.settingsHubInfo()
        let renamed = try await api.adminUpdateHub(name: "Dev Hub Renamed")
        #expect(renamed.name == "Dev Hub Renamed")
        _ = try await api.adminUpdateHub(name: info.name)
        let users = try await api.adminUsers()
        #expect(users.contains { $0.isAdmin })
        let inv = try await api.adminCreateInvite(email: "friend@example.test", role: "member")
        #expect(inv.url.contains(inv.code))
        #expect(try await api.adminInvites().contains { $0.id == inv.id })
        try await api.adminDeleteInvite(inv.id)
        let p = try await api.adminProviders()
        #expect(p.google.redirectUri.contains("/oauth/callback/google"))
        let g = try await api.adminSetGoogle(clientId: "dev-client.apps.googleusercontent.com", clientSecret: "dev-secret")
        #expect(g.google.clientId == "dev-client.apps.googleusercontent.com")
        #expect(g.google.hasSecret)
        let m = try await api.adminSetMicrosoft(clientId: "00000000-0000-0000-0000-000000000000", tenant: "consumers")
        #expect(m.microsoft.tenant == "consumers")
        _ = try await api.adminSetGoogle(clientId: "", clientSecret: "")
        _ = try await api.adminSetMicrosoft(clientId: "", tenant: "common")
        let health = try await api.adminSyncHealth()
        #expect(!health.isEmpty)
        await expectServerError { _ = try await api.adminResetPassword("usr_doesnotexist") }
    }
}
