import Foundation
import Testing
@testable import PosternKit

// JSON captured from a development Hub (hub/cmd/postern-hub with POSTERN_DEV=1 and
// hub/cmd/devmail), field for field as the Hub writes it.

private func decode<T: Decodable>(_ type: T.Type, _ json: String) throws -> T {
    try APIJSON.decoder().decode(T.self, from: Data(json.utf8))
}

/// An encoded value as a plain JSON object, for comparing key by key.
private func object(_ value: some Encodable) throws -> NSDictionary {
    let data = try APIJSON.encoder().encode(value)
    return try #require(JSONSerialization.jsonObject(with: data) as? NSDictionary)
}

private func object(_ json: String) throws -> NSDictionary {
    try #require(JSONSerialization.jsonObject(with: Data(json.utf8)) as? NSDictionary)
}

private let ruleJSON = """
{"id":"rul_01m9sample0000000000000000","name":"Sample","enabled":true,"query":"","mailboxIds":[],
 "conditions":[{"kind":"address","part":"from","op":"domain","value":"client.test"},{"kind":"header","op":"exists","name":"List-Id"},
   {"kind":"received_time","days":[1,2,3],"from":"18:00","to":"08:00"},{"kind":"size","op":"gt","kb":500}],
 "exceptions":[{"kind":"is_reply","value":true}],"match":"all","mode":"test","actions":{"markRead":true,"category":"newsletters"},
 "steps":[{"type":"forward","to":["a@example.test"],"keepSentCopy":false},{"type":"delete","permanent":true},{"type":"notifyMessage","message":"hi","alertChannels":true}],
 "stopProcessing":false,"sortOrder":0,"matchCount":0,"createdAt":"2026-12-05T17:00:58.486Z","updatedAt":"2026-12-05T17:00:58.486Z"}
"""

@Suite("Settings decoding")
struct SettingsDecodingTests {
    @Test func settingsDocument() throws {
        let d = try decode(SettingsDocument.self, """
        {"account":{"theme":"system","accent":"#3b6cf6","density":"comfortable","readingPane":"right","conversationView":true,"markReadOnOpen":"immediately",
         "undoSendSeconds":10,"remoteImages":"known","splitInbox":false,"screener":false,"swipeLeft":"archive","swipeRight":"read","shortcuts":"default",
         "customShortcuts":{},"notifyMode":"all","quietHours":{"enabled":false,"start":"22:00","end":"07:00"},"notifyPreviewOnMobile":true,
         "defaultReply":"reply","sendShortcut":"mod+enter","afterArchive":"next","language":"system","timeFormat":"system","aiEnabled":false,"hubMailCopy":"auto"},
         "device":{"notifications":true,"sound":true,"cacheDays":90,"appLock":false}}
        """)
        #expect(d.account.theme == .system)
        #expect(d.account.undoSendSeconds == 10)
        #expect(d.account.sendShortcut == .modEnter)
        #expect(d.account.quietHours.start == "22:00")
        #expect(d.account.hubMailCopy == .auto)
        #expect(d.account.timeZone == "")
        #expect(d.device.cacheDays == 90)
    }

    @Test func settingsTimeZone() throws {
        let d = try decode(SettingsDocument.self, #"{"account":{"timeZone":"Europe/Berlin"},"device":{}}"#)
        #expect(d.account.timeZone == "Europe/Berlin")
        let p = SettingsPatch.account(.timeZone, .of("Asia/Tokyo"))
        #expect(try object(p) == object(#"{"account":{"timeZone":"Asia/Tokyo"}}"#))
    }

    @Test func settingsUnknownValuesFallBack() throws {
        // A newer Hub may add choices; the app keeps working with its defaults.
        let d = try decode(SettingsDocument.self, #"{"account":{"theme":"sepia","timeFormat":"24h","customShortcuts":{"thread.archive":"y"}},"device":{}}"#)
        #expect(d.account.theme == SettingsAccount.defaults.theme)
        #expect(d.account.timeFormat == .twentyFour)
        #expect(d.account.customShortcuts["thread.archive"] == "y")
        #expect(d.device == SettingsDevice.defaults)
    }

    @Test func settingsPatchEncodesOnlyChangedKeys() throws {
        let p = SettingsPatch.account(.quietHours, JSONValue.of(SettingsAccount.QuietHours(enabled: true, start: "21:30", end: "06:00")))
        #expect(try object(p) == object(#"{"account":{"quietHours":{"enabled":true,"start":"21:30","end":"06:00"}}}"#))
        let applied = p.applied(to: .defaults)
        #expect(applied.account.quietHours.enabled)
        #expect(applied.account.quietHours.start == "21:30")
        #expect(applied.account.theme == SettingsAccount.defaults.theme)
        let dev = SettingsPatch.device("sound", .bool(false))
        #expect(try object(dev) == object(#"{"device":{"sound":false}}"#))
        #expect(dev.applied(to: .defaults).device.sound == false)
    }

    @Test func session() throws {
        let s = try decode(AccountsSession.self, """
        {"user":{"id":"usr_01m93gvwz3zysw0s6t10a115em","email":"admin@example.test","name":"Dev Admin","role":"admin","totpEnabled":false,"passkeyCount":0,"createdAt":"2026-12-05T16:33:46.467Z"},
         "device":{"id":"dev_01m93gw73bwe577736g75nepfd","name":"Curl Admin","client":"desktop","platform":"Unknown","createdAt":"2026-12-05T16:33:56.843Z","lastSeenAt":"2026-12-05T17:00:36.570Z","lastIp":"127.0.0.1","current":true,"pushEnabled":false}}
        """)
        #expect(s.user.isAdmin)
        #expect(s.device.current)
        #expect(s.device.shownPlatform == nil) // "Unknown" isn't shown
    }

    @Test func devicesSortCurrentFirst() throws {
        let list = try decode([DevicesDevice].self, """
        [{"id":"dev_b","name":"Browser","client":"web","platform":"Unknown","createdAt":"2026-12-05T16:34:04.354Z","lastSeenAt":"2026-12-05T16:34:04.354Z","lastIp":"127.0.0.1","current":false,"pushEnabled":false},
         {"id":"dev_a","name":"Curl Admin","client":"desktop","platform":"macOS","createdAt":"2026-12-05T16:33:56.843Z","lastSeenAt":"2026-12-05T17:00:36.570Z","lastIp":"127.0.0.1","current":true,"pushEnabled":false}]
        """)
        #expect(DevicesDevice.sorted(list, current: "dev_a").first?.id == "dev_a")
        #expect(list[1].shownPlatform == "macOS")
    }

    @Test func openPairingsFromWebSocket() {
        #expect(ServerMessage.parse(Data(#"{"type":"pairing.open","claimIds":["clm_1"]}"#.utf8)) == .pairingOpen(["clm_1"]))
        #expect(ServerMessage.parse(Data(#"{"type":"pairing.open","claimIds":[]}"#.utf8)) == .pairingOpen([]))
    }

    @Test func pairingRequestFromWebSocket() {
        let r = DevicesPairingRequest.parse(#"{"type":"pairing.request","claimId":"clm_1","deviceName":"Pat's iPhone","client":"ios","expiresAt":"2026-12-05T17:10:00.000Z","code":"K7QF-2M9X"}"#)
        #expect(r?.claimId == "clm_1")
        #expect(r?.code == "K7QF-2M9X")
        #expect(DevicesPairingRequest.parse(#"{"type":"changes","changes":[]}"#) == nil)
    }

    @Test func securityEvents() throws {
        let e = try decode([AccountsSecurityEvent].self, """
        [{"id":"evt_1","kind":"login","at":"2026-12-05T16:34:04.449Z","deviceName":"Settings Dev Mac","ip":"127.0.0.1","detail":"app sign-in"},
         {"id":"evt_2","kind":"login_failed","at":"2026-12-05T16:34:00.963Z","ip":"10.0.0.9"}]
        """)
        #expect(e[0].meta == "Settings Dev Mac · 127.0.0.1 · app sign-in")
        #expect(!e[0].isWarning)
        #expect(e[1].isWarning)
    }

    @Test func mailboxWithBackfillAndServers() throws {
        let m = try decode(AccountsMailbox.self, """
        {"id":"mbx_01m93gwb3hn2mdph1adeep77jd","email":"you@work.test","displayName":"","provider":"imap","providerLabel":"IMAP","color":"#3b6cf6","status":"live",
         "lastSyncAt":"2026-12-05T17:00:03.327Z","backfill":{"done":true,"progress":1},"notify":"default","sortOrder":0,"createdAt":"2026-12-05T16:34:00.945Z",
         "imap":{"host":"127.0.0.1","port":2143,"security":"none"},"smtp":{"host":"127.0.0.1","port":2025,"security":"none"},"username":"you@work.test"}
        """)
        #expect(m.backfillDone)
        #expect(m.backfillProgress == 1)
        #expect(m.imap?.port == 2143)
        #expect(m.smtp?.security == AccountsServerConfig.Security.none)
        #expect(m.statusText.text == "Up to date")
        #expect(!m.isOAuth)
    }

    @Test func mailboxNeedingSignIn() throws {
        let m = try decode(AccountsMailbox.self, ##"{"id":"mbx_2","email":"me@gmail.example","displayName":"Me","provider":"gmail","providerLabel":"Google","color":"#d9467a","status":"auth_error","statusMessage":"invalid_grant","backfill":{"done":false,"progress":0.4},"notify":"vip","sortOrder":1}"##)
        #expect(m.status == .authError)
        #expect(m.statusText.tone == .error)
        #expect(m.statusText.details == "invalid_grant")
        #expect(m.notify == .vip)
        #expect(m.isOAuth)
    }

    @Test func identitiesAndSplits() throws {
        let i = try decode(SettingsIdentity.self, #"{"id":"idn_1","mailboxId":"mbx_1","email":"you@work.test","name":"","signatureHtml":"","isDefault":true,"sortOrder":0}"#)
        #expect(i.isDefault)
        #expect(i.replyTo == nil)
        let s = try decode(SettingsSplit.self, #"{"id":"people","name":"People","builtin":true,"enabled":true,"sortOrder":0}"#)
        #expect(s.builtin)
        #expect(s.query == nil)
    }

    @Test func aiConfigAndAlertChannels() throws {
        let ai = try decode(SettingsAIConfig.self, #"{"provider":"anthropic","model":"","hasKey":false}"#)
        #expect(ai.provider == "anthropic")
        #expect(ai.baseUrl == nil)
        let c = try decode(RulesAlertChannels.self, #"{"ntfy":{"enabled":false,"server":"https://ntfy.sh","topic":"","tokenConfigured":false},"discord":{"enabled":false,"webhookConfigured":false},"gotify":{"enabled":false,"server":"","tokenConfigured":false}}"#)
        #expect(c.ntfy.server == "https://ntfy.sh")
        #expect(!c.discord.webhookConfigured)
    }

    @Test func alertChannelInputLeavesSecretsAlone() throws {
        let keep = RulesAlertChannelsInput(ntfy: .init(enabled: true, server: "https://ntfy.sh", topic: "mail"))
        #expect(try object(keep) == object(#"{"ntfy":{"enabled":true,"server":"https://ntfy.sh","topic":"mail"}}"#))
        let clear = RulesAlertChannelsInput(discord: .init(enabled: false, webhookUrl: ""))
        #expect(try object(clear) == object(#"{"discord":{"enabled":false,"webhookUrl":""}}"#))
    }

    @Test func ruleSettings() throws {
        let s = try decode(RuleSettings.self, #"{"timeZone":"","limits":{"perRulePerDay":100,"perMailboxPerDay":200,"breakerPerMinute":20,"breakerPauseMinutes":15},"custodyRetentionDays":30,"activityRetentionDays":90}"#)
        #expect(s.limits.breakerPauseMinutes == 15)
        #expect(s.isValid)
        var bad = s
        bad.limits.perRulePerDay = 0
        #expect(!bad.isValid)
    }

    @Test func adminStatusUsersProvidersHealth() throws {
        let st = try decode(AdminStatus.self, """
        {"version":"dev","uptimeSeconds":1617,"dataDir":"/tmp/hub","dbSizeBytes":3044688,"blobSizeBytes":0,"freeDiskBytes":11448467456,"users":1,"publicUrl":null,"tls":false,
         "relay":{"configured":false,"ok":false},"lastBackupAt":"2026-12-05T16:39:39.407Z","warnings":["Development mode is on (POSTERN_DEV): security checks are relaxed."]}
        """)
        #expect(st.publicUrl == nil)
        #expect(st.warnings.count == 1)
        #expect(st.lastBackupAt != nil)
        let u = try decode(AdminUser.self, #"{"id":"usr_1","email":"admin@example.test","name":"Dev Admin","role":"admin","totpEnabled":false,"passkeyCount":0,"createdAt":"2026-12-05T16:33:46.467Z","disabled":false,"mailboxCount":2,"lastSeenAt":"2026-12-05T17:00:36.570Z"}"#)
        #expect(u.isAdmin)
        #expect(u.mailboxCount == 2)
        let p = try decode(AdminProviderApps.self, #"{"google":{"clientId":"","hasSecret":false,"redirectUri":"http://127.0.0.1:18090/api/v1/oauth/callback/google","source":"none"},"microsoft":{"clientId":"","tenant":"common","source":"none"}}"#)
        #expect(p.google.redirectUri.hasSuffix("/oauth/callback/google"))
        #expect(p.microsoft.tenant == "common")
        let h = try decode(AdminSyncHealth.self, """
        {"mailbox":{"id":"mbx_1","email":"you@work.test","displayName":"","provider":"imap","providerLabel":"IMAP","color":"#3b6cf6","status":"live","lastSyncAt":"2026-12-05T17:00:03.327Z",
         "backfill":{"done":true,"progress":1},"notify":"default","sortOrder":0,"createdAt":"2026-12-05T16:34:00.945Z"},"ownerEmail":"admin@example.test","messageCount":18,"lagSeconds":33}
        """)
        #expect(h.id == "mbx_1")
        #expect(h.lagSeconds == 33)
        #expect(AccountsMailboxStatusText.lag(33) == "under a minute")
        #expect(AccountsMailboxStatusText.lag(7200) == "2 hours")
    }

    @Test func rulesPages() throws {
        let q = try decode(RulesPage<RuleOutboundItem>.self, #"{"items":[],"attention":0}"#)
        #expect(q.items.isEmpty)
        #expect(q.attention == 0)
        #expect(q.nextCursor == nil)
        let c = try decode(RulesPage<RuleCustodyItem>.self, #"{"items":[]}"#)
        #expect(c.items.isEmpty)
    }

    @Test func ruleTestResult() throws {
        let r = try decode(RuleTestResult.self, """
        {"count":36,"messages":[{"messageId":"msg_x","threadId":"thr_1","mailboxId":"mbx_1","subject":"Aggregation theory, revisited",
          "from":{"name":"Weekly Insights","email":"newsletter@weekly-insights.example"},"date":"2026-12-05T13:16:09.000Z","matched":true,
          "actions":[{"action":"markRead","summary":"Mark as read","outcome":"simulated"}]}]}
        """)
        #expect(r.count == 36)
        #expect(r.messages.first?.matched == true)
        #expect(r.messages.first?.undecided == false)
        #expect(r.messages.first?.actions.first?.summary == "Mark as read")
        #expect(r.sample.isEmpty)
    }

    @Test func ruleFromHub() throws {
        let r = try decode(Rule.self, ruleJSON)
        #expect(r.conditions.count == 4)
        #expect(r.conditions[0] == .address(part: .from, op: .domain, value: "client.test"))
        #expect(r.conditions[1] == .header(name: "List-Id", op: .exists, value: nil))
        #expect(r.conditions[2] == .receivedTime(days: [1, 2, 3], from: "18:00", to: "08:00"))
        #expect(r.exceptions == [.isReply(true)])
        #expect(r.actions.markRead == true)
        #expect(r.actions.category == .newsletters)
        #expect(r.steps[0] == .forward(to: ["a@example.test"], comment: nil, asAttachment: nil, keepSentCopy: false))
        #expect(r.steps[1] == .delete(permanent: true))
        #expect(r.mode == .test)
        #expect(RuleWords.matchText(r).hasPrefix("From is at domain"))
    }
}

@Suite("Rule encoding")
struct RuleEncodingTests {
    @Test func conditionsEncodeLikeTheProtocol() throws {
        #expect(try object(RuleCondition.header(name: "List-Id", op: .exists, value: "ignored")) == object(#"{"kind":"header","name":"List-Id","op":"exists"}"#))
        #expect(try object(RuleCondition.header(name: "X-Spam-Flag", op: .equals, value: "YES")) == object(#"{"kind":"header","name":"X-Spam-Flag","op":"equals","value":"YES"}"#))
        #expect(try object(RuleCondition.address(part: .anyRecipient, op: .notContains, value: "x")) == object(#"{"kind":"address","part":"any_recipient","op":"not_contains","value":"x"}"#))
        #expect(try object(RuleCondition.text(part: .attachmentName, op: .endsWith, value: ".pdf")) == object(#"{"kind":"text","part":"attachment_name","op":"ends_with","value":".pdf"}"#))
        #expect(try object(RuleCondition.size(op: .lt, kb: 20)) == object(#"{"kind":"size","op":"lt","kb":20}"#))
        #expect(try object(RuleCondition.hasAttachments(false)) == object(#"{"kind":"has_attachments","value":false}"#))
        #expect(try object(RuleCondition.receivedTime(days: [0, 6], from: "09:00", to: "17:00")) == object(#"{"kind":"received_time","days":[0,6],"from":"09:00","to":"17:00"}"#))
    }

    @Test func unknownConditionsAndStepsPassThrough() throws {
        let raw = #"{"kind":"language","value":"de"}"#
        let c = try decode(RuleCondition.self, raw)
        #expect(c.kind == nil)
        #expect(try object(c) == object(raw))
        let s = try decode(RuleStep.self, #"{"type":"label","name":"x"}"#)
        #expect(s.type == nil)
        #expect(try object(s) == object(#"{"type":"label","name":"x"}"#))
    }

    @Test func stepsLeaveOutEmptyOptions() throws {
        #expect(try object(RuleStep.delete(permanent: false)) == object(#"{"type":"delete"}"#))
        #expect(try object(RuleStep.delete(permanent: true)) == object(#"{"type":"delete","permanent":true}"#))
        #expect(try object(RuleStep.redirect(to: ["a@b.test"], subjectPrefix: "[REDIR]")) == object(#"{"type":"redirect","to":["a@b.test"],"subjectPrefix":"[REDIR]"}"#))
        #expect(try object(RuleStep.copy(folderId: "fld_1")) == object(#"{"type":"copy","folderId":"fld_1"}"#))
        #expect(try object(RuleStep.markUnread) == object(#"{"type":"markUnread"}"#))
        #expect(try object(RuleStep.notifyMessage(message: nil, alertChannels: nil)) == object(#"{"type":"notifyMessage"}"#))
    }

    @Test func redirectSenderChoice() throws {
        // Absent means the mailbox's address; only "original" goes on the wire.
        #expect(try object(RuleStep.redirect(to: ["a@b.test"], subjectPrefix: nil, from: .mailbox)) == object(#"{"type":"redirect","to":["a@b.test"]}"#))
        let original = #"{"type":"redirect","to":["a@b.test"],"subjectPrefix":"[R]","from":"original"}"#
        let s = try decode(RuleStep.self, original)
        #expect(s == .redirect(to: ["a@b.test"], subjectPrefix: "[R]", from: .original))
        #expect(try object(s) == object(original))
        #expect(try decode(RuleStep.self, #"{"type":"redirect","to":[],"from":"mailbox"}"#) == .redirect(to: [], subjectPrefix: nil, from: nil))
        #expect(try decode(RuleStep.self, #"{"type":"redirect","to":[],"from":"somebody"}"#) == .redirect(to: [], subjectPrefix: nil, from: nil))
        #expect(RuleDraft.clean(.redirect(to: [" a@b.test ", ""], subjectPrefix: nil, from: .original)) == .redirect(to: ["a@b.test"], subjectPrefix: nil, from: .original))
        #expect(RuleDraft.clean(.redirect(to: ["a@b.test"], subjectPrefix: nil, from: .mailbox)) == .redirect(to: ["a@b.test"], subjectPrefix: nil, from: nil))
    }

    @Test func actionsEncodeOnlyWhatIsSet() throws {
        #expect(try object(RuleActions(archive: true, addTagIds: ["tag_1"])) == object(#"{"archive":true,"addTagIds":["tag_1"]}"#))
        #expect(try object(RuleActions()) == object("{}"))
    }

    @Test func draftRoundTripsARule() throws {
        let r = try decode(Rule.self, ruleJSON)
        let d = RuleDraft(rule: r)
        #expect(d.problems.isEmpty)
        let input = d.input
        #expect(input.conditions == r.conditions)
        #expect(input.exceptions == r.exceptions)
        #expect(input.steps == r.steps)
        #expect(input.actions == r.actions)
        let json = try object(input)
        #expect(json["id"] == nil)
        #expect(json["name"] as? String == "Sample")
        #expect((json["actions"] as? NSDictionary) == (try object(#"{"markRead":true,"category":"newsletters"}"#)))
    }

    @Test func draftThenItemsBecomeActionsAndSteps() throws {
        var d = RuleDraft()
        d.name = "  Receipts "
        d.conditions = [RuleKeyed(.text(part: .subject, op: .contains, value: " receipt "))]
        d.add(.addTag("tag_1"))
        d.add(.archive)
        d.add(.step(.forward(to: [" bookkeeping@example.test ", ""], comment: "  ", asAttachment: false, keepSentCopy: true)))
        #expect(d.mode == .test) // the first sending step switches a new rule to Test
        let input = d.input
        #expect(input.name == "Receipts")
        #expect(input.conditions == [.text(part: .subject, op: .contains, value: "receipt")])
        #expect(input.actions == RuleActions(archive: true, addTagIds: ["tag_1"]))
        #expect(input.steps == [.forward(to: ["bookkeeping@example.test"], comment: nil, asAttachment: nil, keepSentCopy: nil)])
        #expect(d.problems.isEmpty)
    }

    @Test func modePickedByHandStays() {
        var d = RuleDraft()
        d.mode = .live
        d.modeTouched = true
        d.add(.step(.reply(text: "Away", keepSentCopy: nil)))
        #expect(d.mode == .live)
    }

    @Test func draftProblems() {
        var d = RuleDraft()
        #expect(d.problems["name"] == "Give the rule a name.")
        #expect(d.problems["then"] == "Add at least one step.")
        let key = d.conditions[0].key
        #expect(d.problems["conditions.\(key).value"] == "Enter something to look for.")
        d.conditions[0].value = .address(part: .from, op: .regex, value: "(")
        #expect(d.problems["conditions.\(key).value"] == "This pattern isn't valid.")
        d.name = "x"
        d.conditions[0].value = .address(part: .from, op: .contains, value: "a")
        d.add(.archive)
        #expect(d.cannotAdd(.delete) == .terminal)
        #expect(d.cannotAdd(.archive) == .already)
        d.add(.markRead)
        #expect(d.cannotAdd(.markUnread) == .conflict)
        #expect(d.problems.isEmpty)
        // Two steps that take the message out of its folder are refused, as the Hub does.
        d.then.append(RuleKeyed(.step(.delete(permanent: false))))
        #expect(d.problems["then"]?.hasPrefix("Only one step can take the message out of its folder.") == true)
        d.then.removeLast()
        d.add(.step(.webhook(url: "ftp://x")))
        let hook = d.then.last!.key
        #expect(d.problems["then.\(hook).url"] == "Enter a web address that starts with https://")
        // A test still runs: the unfinished step is left out.
        #expect(d.testable)
        #expect(d.testRequest.steps.isEmpty)
    }

    @Test func hubFieldErrorsLandOnTheRow() {
        var d = RuleDraft()
        d.conditions = [RuleKeyed(.address(part: .from, op: .contains, value: "a"), key: "c0"), RuleKeyed(.text(part: .subject, op: .regex, value: "("), key: "c1")]
        d.then = [RuleKeyed(.archive, key: "t0"), RuleKeyed(.step(.forward(to: ["x"], comment: nil, asAttachment: nil, keepSentCopy: nil)), key: "t1")]
        let e = APIError.server(status: 400, code: "invalid_request", message: "conditions.1.value: Not a valid regular expression: missing closing )")
        let fe = RuleDraft.parseFieldError(e)
        #expect(fe?.path == "conditions.1.value")
        #expect(fe?.message == "Not a valid regular expression: missing closing ).")
        #expect(d.fieldKey(forPath: "conditions.1.value") == "conditions.c1.value")
        // Steps are counted among steps only: the archive action isn't one.
        #expect(d.fieldKey(forPath: "steps.0.to") == "then.t1.to")
        #expect(d.fieldKey(forPath: "steps.7") == "then")
        #expect(d.fieldKey(forPath: "actions.moveToFolderId") == "then")
        #expect(RuleDraft.parseFieldError(APIError.server(status: 503, code: "provider_error", message: "Your Hub is unreachable")) == nil)
        #expect(RuleDraft.error(["then.t1.to": "Add at least one address."], at: "then.t1") == "Add at least one address.")
    }
}

@Suite("Settings helpers")
struct SettingsHelperTests {
    @Test func errorsInWords() {
        #expect(SettingsErrorText.describe(APIError.server(status: 503, code: "provider_error", message: "Your Hub is unreachable")) == "Your Hub can't be reached right now. Try again once it's back.")
        #expect(SettingsErrorText.describe(APIError.server(status: 400, code: "invalid_request", message: "that address is already in use")) == "That address is already in use.")
        #expect(SettingsErrorText.describe(APIError.server(status: 400, code: "invalid_request", message: "dial tcp 127.0.0.1:993: connection refused"), fallback: "F") == "F")
        #expect(SettingsErrorText.describe(APIError.server(status: 500, code: "internal", message: "boom")) == "Something went wrong on your Hub. Try again in a moment.")
        #expect(SettingsErrorText.readable("invalid_request") == nil)
    }

    @Test func emailCheck() {
        #expect(SettingsEmail.isValid("you@work.test"))
        #expect(!SettingsEmail.isValid("you@work"))
        #expect(!SettingsEmail.isValid("a b@c.d"))
        #expect(SettingsEmail.list("a@b.test, c@d.test; e@f.test") == ["a@b.test", "c@d.test", "e@f.test"])
    }

    @Test func clientIDs() {
        let id = SettingsID.new("rul")
        #expect(id.hasPrefix("rul_"))
        #expect(id.count == 30)
        #expect(id == id.lowercased())
    }

    @Test func senderFilters() {
        let all = [SettingsSender(id: "s1", email: "boss@work.test", vip: true),
                   SettingsSender(id: "s2", email: "spam@x.test", blocked: true),
                   SettingsSender(id: "s3", email: "news@y.test", allowImages: true, screening: .allowed),
                   SettingsSender(id: "s4", email: "gone@z.test")]
        let c = SenderFilter.counts(all)
        #expect(c[.vip] == 1)
        #expect(c[.screened] == 1)
        #expect(SenderFilter.visible(all, query: "", filter: .all, keep: []).map(\.id) == ["s1", "s3", "s2"])
        #expect(SenderFilter.visible(all, query: "", filter: .all, keep: ["s4"]).contains { $0.id == "s4" })
        #expect(SenderFilter.visible(all, query: "NEWS", filter: .all).map(\.id) == ["s3"])
    }

    @Test func shortcuts() {
        #expect(SettingsShortcuts.display("mod+k") == ["⌘K"])
        #expect(SettingsShortcuts.display("g i") == ["G", "then", "I"])
        #expect(SettingsShortcuts.conflict(for: "thread.archive", keys: "j", custom: [:]) == "nav.next")
        #expect(SettingsShortcuts.conflict(for: "thread.archive", keys: "g", custom: [:]) == "go.inbox")
        #expect(SettingsShortcuts.conflict(for: "thread.archive", keys: "y", custom: [:]) == nil)
        #expect(SettingsShortcuts.conflict(for: "thread.archive", keys: "esc", custom: [:]) == "fixed.esc")
        // A removed binding frees its key; the alternative default goes with it.
        #expect(SettingsShortcuts.conflict(for: "thread.archive", keys: "j", custom: ["nav.next": ""]) == nil)
        #expect(SettingsShortcuts.conflict(for: "thread.archive", keys: "mod+z", custom: ["app.undo": "u"]) == nil)
        #expect(SettingsShortcuts.record(first: nil, combo: "g") == .wait("g"))
        #expect(SettingsShortcuts.record(first: "g", combo: "x") == .done("g x"))
        #expect(SettingsShortcuts.record(first: nil, combo: "mod+j") == .done("mod+j"))
        #expect(SettingsShortcuts.record(first: nil, combo: "esc") == .cancel)
        #expect(SettingsShortcuts.combo(characters: "#", command: false, option: false, shift: true) == "#")
        #expect(SettingsShortcuts.combo(characters: "I", command: false, option: false, shift: true) == "shift+i")
        #expect(SettingsShortcuts.combo(characters: "k", command: true, option: false, shift: false) == "mod+k")
    }
}
