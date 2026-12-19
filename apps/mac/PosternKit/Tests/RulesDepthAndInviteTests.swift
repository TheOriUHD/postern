import Foundation
import Testing
@testable import PosternKit

// Batches 2I (rule triggers, Quick Steps, run, import, server filters, out-of-office) and 2J
// (invite answers, conflicts) on the wire, shaped as the Hub writes them.

private func decode<T: Decodable>(_ type: T.Type, _ json: String) throws -> T {
    try APIJSON.decoder().decode(T.self, from: Data(json.utf8))
}

private func object(_ value: some Encodable) throws -> NSDictionary {
    let data = try APIJSON.encoder().encode(value)
    return try #require(try JSONSerialization.jsonObject(with: data) as? NSDictionary)
}

private func object(_ json: String) throws -> NSDictionary {
    try #require(try JSONSerialization.jsonObject(with: Data(json.utf8)) as? NSDictionary)
}

private let baseRule = """
"id":"rul_1","name":"Clean up","enabled":true,"query":"","mailboxIds":[],"conditions":[],"exceptions":[],"match":"all","mode":"live",
"actions":{"archive":true},"steps":[],"stopProcessing":false,"sortOrder":1,"matchCount":0
"""

@Suite("Rule triggers and Quick Steps")
struct RuleTriggerTests {
    @Test func olderHubsMeanNewMail() throws {
        let r = try decode(Rule.self, "{\(baseRule)}")
        #expect(r.trigger == .newMail)
        #expect(r.quickStep == nil)
        #expect(r.folderIds.isEmpty)
    }

    @Test func periodicAndManualRules() throws {
        let p = try decode(Rule.self, #"{\#(baseRule),"trigger":"periodic","intervalMinutes":120,"folderIds":["fld_a"],"lastRunAt":"2026-12-19T10:00:00Z"}"#)
        #expect(p.trigger == .periodic)
        #expect(p.intervalMinutes == 120)
        #expect(p.folderIds == ["fld_a"])
        #expect(p.lastRunAt != nil)
        #expect(RuleWords.triggerLabel(p) == "Every 2 h")
        let m = try decode(Rule.self, #"{\#(baseRule),"trigger":"manual","quickStep":{"toolbar":true,"shortcut":3,"icon":"archive"}}"#)
        #expect(m.quickStep == QuickStepOptions(toolbar: true, shortcut: 3, icon: .archive))
        #expect(QuickSteps.forShortcut(3, in: [p, m])?.id == "rul_1")
        #expect(QuickSteps.toolbar([p, m]).count == 1)
        #expect(QuickSteps.symbol(m) == "archivebox")
        // An unknown trigger or icon from a newer Hub doesn't break the rule.
        let odd = try decode(Rule.self, #"{\#(baseRule),"trigger":"someday","quickStep":{"toolbar":false,"icon":"rocket","shortcut":12}}"#)
        #expect(odd.trigger == .newMail)
        #expect(odd.quickStep?.icon == nil)
        #expect(odd.quickStep?.shortcut == nil)
    }

    @Test func manualDraftNeedsNoCondition() throws {
        var d = RuleDraft.newQuickStep()
        d.name = "Done"
        d.add(.archive)
        #expect(d.conditions.isEmpty)
        #expect(d.problems.isEmpty)
        #expect(d.mode == .live)
        let json = try object(d.input)
        #expect(json["trigger"] as? String == "manual")
        #expect((json["quickStep"] as? NSDictionary) == (try object(#"{"toolbar":true,"icon":"bolt"}"#)))
        #expect(json["intervalMinutes"] == nil)
        // Back to new mail: a condition is needed again and the Quick Step options go.
        d.setTrigger(.newMail)
        #expect(d.quickStep == nil)
        #expect(d.conditions.count == 1)
        #expect(try object(d.input)["quickStep"] == nil)
    }

    @Test func clearingAQuickStepSendsNull() throws {
        let m = try decode(Rule.self, #"{\#(baseRule),"trigger":"manual","quickStep":{"toolbar":true}}"#)
        var d = RuleDraft(rule: m)
        d.quickStep = nil
        let json = try object(d.input)
        #expect(json["quickStep"] is NSNull)
    }

    @Test func periodicDraftSendsItsSchedule() throws {
        var d = RuleDraft()
        d.name = "Old newsletters"
        d.conditions = [RuleKeyed(.age(op: .older, count: 30, unit: .days))]
        d.add(.archive)
        #expect(d.problems.keys.contains { $0.hasSuffix(".op") }, "older than is refused on new mail")
        d.setTrigger(.periodic)
        d.intervalMinutes = 1440
        d.folderIds = ["fld_news"]
        #expect(d.problems.isEmpty)
        let json = try object(d.input)
        #expect(json["intervalMinutes"] as? Int == 1440)
        #expect(json["folderIds"] as? [String] == ["fld_news"])
        #expect(d.skippedPeriodically(.step(.forward(to: ["a@b.test"], comment: nil, asAttachment: nil, keepSentCopy: nil))))
        #expect(d.skippedPeriodically(.step(.delete(permanent: true))))
        #expect(!d.skippedPeriodically(.archive))
        #expect(d.testRequest.trigger == .periodic)
    }

    @Test func ageAndDateConditions() throws {
        let age = #"{"kind":"age","op":"newer","count":6,"unit":"hours"}"#
        #expect(try decode(RuleCondition.self, age) == .age(op: .newer, count: 6, unit: .hours))
        #expect(try object(RuleCondition.age(op: .newer, count: 6, unit: .hours)) == object(age))
        let range = #"{"kind":"date_range","from":"2026-01-01"}"#
        #expect(try decode(RuleCondition.self, range) == .dateRange(from: "2026-01-01", to: nil))
        #expect(try object(RuleCondition.dateRange(from: "2026-01-01", to: nil)) == object(range))
        #expect(RuleWords.text(.age(op: .older, count: 2, unit: .weeks)) == "Older than 2 weeks")
        var d = RuleDraft()
        d.name = "x"
        d.add(.archive)
        d.conditions = [RuleKeyed(.dateRange(from: "2026-02-01", to: "2026-01-01"))]
        #expect(d.problems.keys.contains { $0.hasSuffix(".to") })
        d.conditions = [RuleKeyed(.dateRange(from: nil, to: nil))]
        #expect(d.problems.keys.contains { $0.hasSuffix(".from") })
    }

    @Test func runResultAndRequest() throws {
        let r = try decode(RuleRunResult.self, #"{"matched":3,"simulated":true,"notRun":["forward","delete.permanent"]}"#)
        #expect(r.matched == 3)
        let text = RuleWords.runResult(r)
        #expect(text.contains("Ran on 3 conversations"))
        #expect(text.contains("Forward"))
        #expect(text.contains("Delete for good"))
        #expect(try object(RuleRunRequest.folder("fld_1", includeSubfolders: true)) == object(#"{"folderId":"fld_1","includeSubfolders":true}"#))
        #expect(try object(RuleRunRequest.threads(["thr_1"])) == object(#"{"threadIds":["thr_1"]}"#))
    }

    @Test func activityTrigger() throws {
        let a = try decode(RuleActivity.self, #"{"id":"act_1","ruleName":"x","mode":"live","trigger":"manual","mailboxId":"mbx","subject":"s","from":"f","action":"archive","summary":"Archive","outcome":"done","undoable":true}"#)
        #expect(a.trigger == "manual")
    }
}

@Suite("Import, server filters, out-of-office")
struct RuleImportAndMailboxTests {
    @Test func importPreview() throws {
        let r = try decode(RuleImportResult.self, """
        {"format":"gmail","rules":[{"name":"From boss","query":"","mailboxIds":[],"conditions":[{"kind":"address","part":"from","op":"contains","value":"boss@x.test"}],
         "exceptions":[],"match":"all","mode":"test","actions":{"flag":true},"steps":[],"stopProcessing":false}],"created":0,
         "skipped":[{"name":"Weird","reason":"Gmail's “has:userlabels” has no Postern equivalent"}],"warnings":[{"name":"From boss","message":"The folder “Boss” will be created"}],"signatures":null}
        """)
        #expect(r.format == .gmail)
        #expect(r.rules.first?.summary == "From contains “boss@x.test”")
        #expect(r.skipped.count == 1)
        #expect(r.warnings.count == 1)
        #expect(r.signatures.isEmpty)
        let req = RuleImportRequest(content: "<feed/>", filename: "mailFilters.xml", mailboxId: "mbx_1", dryRun: true, signatures: false)
        #expect(try object(req) == object(#"{"content":"<feed/>","filename":"mailFilters.xml","mailboxId":"mbx_1","dryRun":true}"#))
    }

    @Test func serverFilters() throws {
        let f = try decode(ServerFilterList.self, ##"{"source":"gmail","filters":[{"id":"1","name":"Newsletters","summary":"from:news → skip Inbox","enabled":true}],"manageUrl":"https://mail.google.com/mail/#settings/filters"}"##)
        #expect(f.isShown)
        #expect(f.providerName == "Gmail")
        #expect(!(try decode(ServerFilterList.self, #"{"source":"none","filters":null}"#)).isShown)
        #expect(try decode(ServerFilterList.self, #"{"source":"graph","filters":[],"needsPermission":true}"#).isShown)
    }

    @Test func outOfOffice() throws {
        let o = try decode(OutOfOffice.self, #"{"enabled":true,"end":"2026-12-31T23:00:00Z","subject":"","message":"Away","via":"graph","active":true,"contactsOnly":false}"#)
        #expect(o.active)
        #expect(!o.hasSubject)
        #expect(o.hasExternalMessage)
        #expect(o.contactsOnlyLabel == "Only people in my organisation")
        var input = o.input
        #expect(input.problem == nil)
        input.message = " "
        #expect(input.problem != nil)
        input.message = "Back soon"
        input.start = Date(timeIntervalSince1970: 2_000_000_000)
        input.end = Date(timeIntervalSince1970: 1_900_000_000)
        #expect(input.problem != nil)
        let json = try object(OutOfOfficeInput(enabled: false, subject: "Away", message: "Hi"))
        #expect(json == (try object(#"{"enabled":false,"subject":"Away","message":"Hi"}"#)))
    }

    @Test func mailboxGrants() throws {
        let m = try decode(Mailbox.self, #"{"id":"mbx_1","email":"a@gmail.com","displayName":"A","provider":"gmail","providerLabel":"Gmail","color":"black","status":"ok","sortOrder":0,"calendar":"available","mailSettings":"connected"}"#)
        #expect(m.calendar == "available")
        #expect(m.mailSettings == "connected")
    }
}

@Suite("Invites")
struct InviteTests {
    @Test func inviteFields() throws {
        let i = try decode(CalendarInvite.self, """
        {"method":"REQUEST","uid":"evt-1@x","summary":"Standup","start":"2026-12-21T09:00:00Z","end":"2026-12-21T09:15:00Z","allDay":false,
         "attendees":[],"recurring":true,"rrule":"FREQ=WEEKLY;BYDAY=MO,WE","description":"Daily","timeZone":"Europe/Berlin"}
        """)
        #expect(i.recurring)
        #expect(i.recurrenceId == nil)
        #expect(i.timeZone == "Europe/Berlin")
        #expect(!i.counter)
        #expect(InviteWords.repeats(i.rrule).hasPrefix("Every week on"))
        #expect(InviteWords.repeats("FREQ=MONTHLY;INTERVAL=2") == "Every 2 months")
        #expect(InviteWords.repeats("FREQ=DAILY;COUNT=5") == "Every day, 5 times")
        #expect(InviteWords.repeats("FREQ=SECONDLY") == "Repeats")
        let rule = try #require(RRule("FREQ=MONTHLY;BYDAY=-1FR"))
        #expect(rule.byDay == [RRule.Day(weekday: 6, position: -1)])
        #expect(InviteCalendar.recurrence(rule)?.frequency == .monthly)
    }

    @Test func commandsCarryNotesAndNewTimes() throws {
        let respond = MailCommand.inviteRespond(messageId: "m1", response: "declined", comment: "Sorry", sendResponse: false).json(id: "c")
        #expect(respond["comment"] == .string("Sorry"))
        #expect(respond["sendResponse"] == .bool(false))
        #expect(MailCommand.inviteRespond(messageId: "m1", response: "accepted").json(id: "c")["comment"] == nil)
        let start = Date(timeIntervalSince1970: 1_794_132_000)
        let propose = MailCommand.invitePropose(messageId: "m1", start: start, end: start.addingTimeInterval(1800)).json(id: "c")
        #expect(propose["type"] == .string("invite.propose"))
        #expect(propose["start"] == .string(APIJSON.formatDate(start)))
        #expect(MailCommand.inviteRemoveEvent(messageId: "m1").json(id: "c")["type"] == .string("invite.removeEvent"))
    }

    @Test func actionResultAndConflicts() throws {
        let batch = try decode(CommandBatchResult.self, #"{"results":[{"id":"c","ok":true,"data":{"status":"accepted","sent":true,"calendar":"updated"}}]}"#)
        let r = try #require(InviteActionResult.from(batch))
        #expect(r.calendar == "updated")
        #expect(InviteWords.toast(answer: "accepted", result: r) == "Answered: Going · Updated your calendar")
        #expect(InviteActionResult.from(try decode(CommandBatchResult.self, #"{"results":[{"id":"c","ok":true}]}"#)) == nil)
        let c = try decode(InviteConflicts.self, #"{"calendar":"connected","conflicts":[{"start":"2026-12-21T09:00:00Z","end":"2026-12-21T10:00:00Z","allDay":false,"summary":"Dentist","status":"busy"}],"dayEvents":null}"#)
        #expect(c.isConnected)
        #expect(c.conflicts.first?.text.hasPrefix("Dentist ") == true)
        #expect(try decode(InviteConflicts.self, #"{"calendar":"not_connected","conflicts":[],"dayEvents":[]}"#).canConnect)
    }
}
