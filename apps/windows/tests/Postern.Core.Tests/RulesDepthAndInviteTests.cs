using System.Net;
using System.Text.Json;
using System.Text.Json.Nodes;
using Postern.Core.Api;
using Postern.Core.Commands;
using Postern.Core.Display;
using Postern.Core.Json;
using Postern.Core.Localization;
using Postern.Core.Models;
using Postern.Core.Settings;

namespace Postern.Core.Tests;

/// <summary>Batches 2I (rule triggers, Quick Steps, import, server filters, out-of-office) and 2J (calendar invites).</summary>
public class RulesDepthAndInviteTests
{
    private static readonly Uri Engine = new("http://127.0.0.1:63009/");

    private static JsonObject Parse(string json) => JsonNode.Parse(json)!.AsObject();

    private static HttpResponseMessage Json(string body, HttpStatusCode status = HttpStatusCode.OK) =>
        new(status) { Content = new StringContent(body, System.Text.Encoding.UTF8, "application/json") };

    // ───────────────────────────── rules ──

    [Fact]
    public void RuleWithoutTrigger_IsNewMail_AndSaysSo()
    {
        var d = RuleModel.FromRule(Parse("""{"id":"r","name":"x","conditions":[{"kind":"is_reply","value":true}],"actions":{},"steps":[]}"""));
        Assert.Equal("newMail", d.Trigger);
        var input = RuleModel.InputFromDraft(d);
        Assert.Equal("newMail", (string?)input["trigger"]);
        Assert.Null(input["intervalMinutes"]);
        Assert.Null(input["quickStep"]);
    }

    [Fact]
    public void PeriodicRule_RoundTripsIntervalAndFolders()
    {
        var d = RuleModel.FromRule(Parse("""{"id":"r","name":"Old news","trigger":"periodic","intervalMinutes":120,"folderIds":["f1","f2"],"lastRunAt":"2026-12-01T10:00:00Z","conditions":[{"kind":"age","op":"older","count":2,"unit":"weeks"}],"actions":{"archive":true},"steps":[]}"""));
        Assert.Equal(120, d.IntervalMinutes);
        Assert.Equal(["f1", "f2"], d.FolderIds);
        var input = RuleModel.InputFromDraft(d);
        Assert.Equal(120, (int)input["intervalMinutes"]!);
        Assert.Equal("""["f1","f2"]""", input["folderIds"]!.ToJsonString());
        Assert.Null(input["lastRunAt"]);
        Assert.Empty(RuleModel.Problems(d));
        Assert.Equal("Every 2 h", RuleModel.TriggerBadge(Parse("""{"trigger":"periodic","intervalMinutes":120}""")));
        Assert.Equal("Every hour", RuleModel.IntervalLabel(60));
        Assert.Equal("Every week", RuleModel.IntervalLabel(10080));
        Assert.Equal("Every day", RuleModel.IntervalLabel(1440));
        Assert.Equal("Every 90 min", RuleModel.IntervalLabel(90));
        Assert.Null(RuleModel.TriggerBadge(Parse("""{"trigger":"newMail"}""")));
    }

    [Fact]
    public void ManualRule_NeedsNoCondition_AndSendsQuickStep()
    {
        var d = RuleModel.FromRule(null);
        d.Name = "To the CRM";
        RuleModel.AddAction(d, RuleModel.DefaultAction("archive"));
        Assert.Contains("conditions.", string.Join(",", RuleModel.Problems(d).Keys));
        RuleModel.SetTrigger(d, "manual");
        Assert.Empty(d.Conditions); // the unfilled "From contains" row went
        Assert.Empty(RuleModel.Problems(d));
        d.QuickToolbar = true;
        d.QuickShortcut = 3;
        d.QuickIcon = "forward";
        Assert.Equal("""{"toolbar":true,"shortcut":3,"icon":"forward"}""", RuleModel.InputFromDraft(d)["quickStep"]!.ToJsonString());
        Assert.True(RuleModel.Testable(d));

        var back = RuleModel.FromRule(Parse("""{"id":"r","name":"q","trigger":"manual","quickStep":{"toolbar":false,"shortcut":7,"icon":"tag"},"actions":{},"steps":[]}"""));
        Assert.Equal((false, 7, "tag"), (back.QuickToolbar, back.QuickShortcut, back.QuickIcon));
        Assert.Equal("Quick Step", RuleModel.TriggerBadge(Parse("""{"trigger":"manual","quickStep":{"toolbar":true}}""")));
    }

    [Fact]
    public void OlderThan_IsRefusedOnNewMail_ButFineAsAnException()
    {
        var d = RuleModel.FromRule(Parse("""{"id":"r","name":"x","conditions":[{"kind":"age","op":"older","count":30,"unit":"days"}],"exceptions":[{"kind":"age","op":"older","count":1,"unit":"months"}],"actions":{"archive":true},"steps":[]}"""));
        var p = RuleModel.Problems(d);
        var key = $"conditions.{d.Conditions[0].Key}.op";
        Assert.True(p.ContainsKey(key));
        Assert.DoesNotContain(p.Keys, k => k.StartsWith("exceptions.", StringComparison.Ordinal));
        RuleModel.SetTrigger(d, "periodic");
        Assert.Empty(RuleModel.Problems(d));
        Assert.Equal("Received more than 30 days ago", RuleModel.ConditionText(d.Conditions[0].C));
        Assert.Equal("Received less than 1 hour ago", RuleModel.ConditionText(Parse("""{"kind":"age","op":"newer","count":1,"unit":"hours"}""")));
    }

    [Fact]
    public void AgeAndDateRange_AreChecked()
    {
        var d = RuleModel.FromRule(null);
        d.Name = "x";
        d.Trigger = "periodic";
        RuleModel.AddAction(d, RuleModel.DefaultAction("archive"));
        d.Conditions = [new("a", Parse("""{"kind":"age","op":"older","count":0,"unit":"days"}""")), new("b", Parse("""{"kind":"date_range"}""")),
            new("c", Parse("""{"kind":"date_range","from":"2026-05-02","to":"2026-05-01"}"""))];
        var p = RuleModel.Problems(d);
        Assert.True(p.ContainsKey("conditions.a.count"));
        Assert.True(p.ContainsKey("conditions.b.from"));
        Assert.True(p.ContainsKey("conditions.c.to"));
        d.IntervalMinutes = 5;
        Assert.True(RuleModel.Problems(d).ContainsKey("intervalMinutes"));
        Assert.Equal("Received on or after 5/1/2026", RuleModel.ConditionText(Parse("""{"kind":"date_range","from":"2026-05-01"}""")));
        Assert.Equal("Received from 5/1/2026 to 5/3/2026", RuleModel.ConditionText(Parse("""{"kind":"date_range","from":"2026-05-01","to":"2026-05-03"}""")));
        Assert.Equal("older", (string?)RuleModel.DefaultCondition("age", "periodic")["op"]);
        Assert.Equal("newer", (string?)RuleModel.DefaultCondition("age")["op"]);
    }

    [Fact]
    public void UnknownConditionsAndFields_StayOnSave()
    {
        var d = RuleModel.FromRule(Parse("""{"id":"r","name":"x","trigger":"send","conditions":[{"kind":"future_kind","x":{"y":1}}],"actions":{},"steps":[{"type":"futureStep","z":2}]}"""));
        var input = RuleModel.InputFromDraft(d);
        Assert.Equal("""[{"kind":"future_kind","x":{"y":1}}]""", input["conditions"]!.ToJsonString());
        Assert.Equal("""[{"type":"futureStep","z":2}]""", input["steps"]!.ToJsonString());
        Assert.Equal("send", (string?)input["trigger"]);
    }

    [Fact]
    public void StepsThatDontRun_AreMarked()
    {
        Assert.NotNull(RuleModel.NotRunNote("periodic", Parse("""{"type":"forward","to":[]}""")));
        Assert.NotNull(RuleModel.NotRunNote("periodic", Parse("""{"type":"delete","permanent":true}""")));
        Assert.Null(RuleModel.NotRunNote("periodic", Parse("""{"type":"delete"}""")));
        Assert.Equal("Only for mail as it arrives", RuleModel.NotRunNote("periodic", Parse("""{"type":"category","category":"people"}""")));
        Assert.Null(RuleModel.NotRunNote("send", Parse("""{"type":"forward","to":[]}""")));
        Assert.NotNull(RuleModel.NotRunNote("send", Parse("""{"type":"reply","text":""}""")));
        Assert.Null(RuleModel.NotRunNote("newMail", Parse("""{"type":"reply","text":""}""")));
    }

    [Fact]
    public void QuickSteps_AreEnabledManualRulesInOrder()
    {
        var rules = new[]
        {
            Parse("""{"id":"b","name":"B","trigger":"manual","enabled":true,"sortOrder":2,"quickStep":{"toolbar":true,"shortcut":2,"icon":"archive"}}"""),
            Parse("""{"id":"a","name":"A","trigger":"manual","enabled":true,"sortOrder":1,"mode":"test"}"""),
            Parse("""{"id":"c","name":"C","trigger":"manual","enabled":false,"sortOrder":0}"""),
            Parse("""{"id":"d","name":"D","trigger":"newMail","enabled":true,"sortOrder":0}"""),
            Parse("""{"id":"e","name":"E","trigger":"manual","enabled":true,"sortOrder":3,"quickStep":{"toolbar":false,"icon":"rocket"}}"""),
        };
        var q = QuickSteps.From(rules);
        Assert.Equal(["a", "b", "e"], q.Select(x => x.Id));
        Assert.Equal("bolt", q[0].Icon);
        Assert.True(q[0].Test);
        Assert.Equal("archive", q[1].Icon);
        Assert.Equal("bolt", q[2].Icon); // not one of QUICK_STEP_ICONS
        Assert.Equal("b", QuickSteps.ForShortcut(q, 2)!.Id);
        Assert.Null(QuickSteps.ForShortcut(q, 5));
        Assert.Equal("B: done", QuickSteps.DoneText(q[1], new RuleRunResult { Matched = 2 }));
        Assert.Equal("B: done Didn't run: Delete for good, Forward.", QuickSteps.DoneText(q[1], new RuleRunResult { Matched = 2, NotRun = ["delete.permanent", "forward"] }));
        Assert.Equal("Ran on 1 conversation", QuickSteps.FolderRunText(new RuleRunResult { Matched = 1 }));
    }

    [Fact]
    public async Task RunRule_PostsThreadsOrFolder()
    {
        var h = new StubHandler(_ => Json("""{"matched":3,"simulated":true,"notRun":["forward"]}"""));
        var api = new PosternApiClient(new HttpClient(h), Engine, "t");
        var r = await api.RunRuleOnThreadsAsync("rul 1", ["thr_1", "thr_2"]);
        Assert.Equal(3, r.Matched);
        Assert.True(r.Simulated);
        Assert.Equal(["forward"], r.NotRun);
        Assert.Equal("http://127.0.0.1:63009/api/v1/rules/rul%201/run", h.Requests[0].RequestUri!.AbsoluteUri);
        Assert.Equal("""{"threadIds":["thr_1","thr_2"]}""", h.Bodies[0]);
        await api.RunRuleOnFolderAsync("r", "fld_1", includeSubfolders: true);
        Assert.Equal("""{"folderId":"fld_1","includeSubfolders":true}""", h.Bodies[1]);
    }

    [Fact]
    public async Task OutOfOffice_ReadsAndWrites()
    {
        var h = new StubHandler(r => Json("""{"enabled":true,"start":"2026-12-20T08:00:00Z","subject":"Away","message":"Back in January","via":"graph","active":false,"contactsOnly":true}"""));
        var api = new PosternApiClient(new HttpClient(h), Engine, "t");
        var o = await api.GetOutOfOfficeAsync("mbx_1");
        Assert.Equal("graph", o.Via);
        Assert.True(o.ContactsOnly);
        Assert.False(OutOfOfficeText.HasSubject(o.Via));
        Assert.Equal("Only people in my organisation", OutOfOfficeText.ContactsOnlyLabel(o.Via));
        await api.SetOutOfOfficeAsync("mbx_1", o with { End = new DateTimeOffset(2027, 1, 6, 9, 0, 0, TimeSpan.FromHours(1)), ExternalMessage = "Hi" });
        Assert.Equal(HttpMethod.Put, h.Requests[1].Method);
        Assert.Equal("""{"enabled":true,"subject":"Away","message":"Back in January","start":"2026-12-20T08:00:00Z","end":"2027-01-06T08:00:00Z","externalMessage":"Hi","contactsOnly":true}""", h.Bodies[1]);
    }

    [Fact]
    public async Task ServerFilters_Decode()
    {
        var h = new StubHandler(_ => Json("""{"source":"gmail","filters":[{"id":"1","name":"Receipts","summary":"from:shop → label","enabled":true}],"manageUrl":"https://mail.google.com/#settings/filters","needsPermission":false}"""));
        var f = await new PosternApiClient(new HttpClient(h), Engine, "t").GetServerFiltersAsync("mbx_1");
        Assert.Equal("gmail", f.Source);
        Assert.Equal("Receipts", Assert.Single(f.Filters).Name);
        Assert.Equal("http://127.0.0.1:63009/api/v1/mailboxes/mbx_1/server-filters", h.Requests[0].RequestUri!.AbsoluteUri);
    }

    [Fact]
    public async Task ImportRules_SendsTheFile()
    {
        var h = new StubHandler(_ => Json("""{"format":"sieve","rules":[{"name":"x"}],"created":0,"skipped":[],"warnings":[],"signatures":[]}"""));
        var r = await new PosternApiClient(new HttpClient(h), Engine, "t").ImportRulesAsync("require \"fileinto\";", "my.sieve", "mbx_1", dryRun: true, signatures: false);
        Assert.Equal("sieve", (string?)r["format"]);
        Assert.Equal("""{"content":"require \u0022fileinto\u0022;","dryRun":true,"filename":"my.sieve","mailboxId":"mbx_1"}""", h.Bodies[0]);
    }

    [Fact]
    public async Task MailboxGrant_StartsOAuthWithGrants()
    {
        var h = new StubHandler(_ => Json("""{"authUrl":"https://accounts.example/auth"}"""));
        var api = new PosternApiClient(new HttpClient(h), Engine, "t");
        var url = await api.StartMailboxGrantAsync(new Mailbox { Id = "mbx_1", Provider = "gmail", Email = "a@gmail.com" }, ["calendar"]);
        Assert.Equal("https://accounts.example/auth", url);
        Assert.Equal("""{"provider":"gmail","mailboxId":"mbx_1","loginHint":"a@gmail.com","grants":["calendar"],"returnTo":"/settings/mailboxes"}""", h.Bodies[0]);
    }

    [Fact]
    public void Mailbox_KnowsItsCalendarAndSettingsPermissions()
    {
        var m = JsonSerializer.Deserialize("""{"id":"m","email":"a@b.de","provider":"microsoft","calendar":"connected","mailSettings":"available"}""", PosternJsonContext.Default.Mailbox)!;
        Assert.Equal("connected", m.Calendar);
        Assert.Equal("available", m.MailSettings);
    }

    // ───────────────────────────── invites ──

    [Fact]
    public void InviteCommands_WriteTheirFields()
    {
        Assert.Equal("""{"id":"c","type":"invite.respond","messageId":"m","response":"accepted"}""", (MailCommand.RespondToInvite("m", "accepted") with { Id = "c" }).ToJson().ToJsonString());
        Assert.Equal("""{"id":"c","type":"invite.respond","messageId":"m","response":"declined","comment":"Sorry","sendResponse":false}""",
            (MailCommand.RespondToInvite("m", "declined", " Sorry ", sendResponse: false) with { Id = "c" }).ToJson().ToJsonString());
        var start = new DateTimeOffset(2027, 1, 5, 10, 0, 0, TimeSpan.FromHours(1));
        Assert.Equal("""{"id":"c","type":"invite.propose","messageId":"m","start":"2027-01-05T09:00:00.000Z","end":"2027-01-05T10:00:00.000Z","comment":"Later?"}""",
            (MailCommand.ProposeInviteTime("m", start, start.AddHours(1), "Later?") with { Id = "c" }).ToJson().ToJsonString());
        Assert.Equal("""{"id":"c","type":"invite.removeEvent","messageId":"m"}""", (MailCommand.RemoveInviteEvent("m") with { Id = "c" }).ToJson().ToJsonString());
    }

    [Fact]
    public void InviteDecodes_NewFields_AndActionResult()
    {
        var msg = JsonSerializer.Deserialize("""{"id":"m","invite":{"method":"REQUEST","uid":"u","summary":"Sync","start":"2027-01-05T09:00:00Z","allDay":false,"attendees":[],"recurring":true,"rrule":"FREQ=WEEKLY;BYDAY=MO,TH","recurrenceId":"2027-01-05T09:00:00Z","timeZone":"Europe/Berlin","description":"Agenda","counter":false}}""", PosternJsonContext.Default.Message)!;
        Assert.True(msg.Invite!.Recurring);
        Assert.Equal("FREQ=WEEKLY;BYDAY=MO,TH", msg.Invite.Rrule);
        Assert.NotNull(msg.Invite.RecurrenceId);
        var data = JsonDocument.Parse("""{"status":"accepted","sent":true,"calendar":"updated"}""").RootElement.Clone();
        var r = PosternApiClient.InviteResult(new CommandResult { Id = "c", Ok = true, Data = data })!;
        Assert.Equal("updated", r.Calendar);
        Assert.Equal("Answered: Going · Updated your calendar", InviteText.AnsweredText("accepted", r));
        Assert.Equal("Answered: Maybe", InviteText.AnsweredText("tentative", r with { Calendar = "not_connected" }));
        Assert.Null(PosternApiClient.InviteResult(new CommandResult { Id = "c", Ok = true }));
    }

    [Fact]
    public void RepeatSummaries()
    {
        Assert.Equal("Every week", InviteText.RepeatSummary("FREQ=WEEKLY"));
        Assert.Equal("Every 2 weeks on Monday, Thursday", InviteText.RepeatSummary("FREQ=WEEKLY;INTERVAL=2;BYDAY=MO,TH"));
        Assert.Equal("Every day", InviteText.RepeatSummary("RRULE:FREQ=DAILY;COUNT=5"));
        Assert.Equal("Every 3 months", InviteText.RepeatSummary("FREQ=MONTHLY;INTERVAL=3;BYMONTHDAY=1"));
        Assert.Equal("Repeats", InviteText.RepeatSummary("FREQ=SECONDLY"));
        Assert.Equal("Repeats", InviteText.RepeatSummary(null));
    }

    [Fact]
    public async Task Conflicts_DecodeAndSayWhatClashes()
    {
        var h = new StubHandler(_ => Json("""{"calendar":"connected","conflicts":[{"start":"2027-01-05T09:00:00Z","end":"2027-01-05T10:00:00Z","allDay":false,"summary":"Team sync","status":"busy"}],"dayEvents":[]}"""));
        var c = await new PosternApiClient(new HttpClient(h), Engine, "t").GetInviteConflictsAsync("msg_1");
        Assert.Equal("http://127.0.0.1:63009/api/v1/messages/msg_1/invite/conflicts", h.Requests[0].RequestUri!.AbsoluteUri);
        Assert.Equal("Conflicts with: Team sync 9:00 AM–10:00 AM", InviteText.ConflictLine(c, TimeZoneInfo.Utc));
        Assert.Equal("No conflicts", InviteText.ConflictLine(c with { Conflicts = [] }));
        Assert.Null(InviteText.ConflictLine(c with { Calendar = "not_connected" }));
    }

    [Fact]
    public async Task InviteIcs_IsFetchedAsText()
    {
        var h = new StubHandler(_ => new HttpResponseMessage(HttpStatusCode.OK) { Content = new StringContent("BEGIN:VCALENDAR\r\nEND:VCALENDAR\r\n", System.Text.Encoding.UTF8, "text/calendar") });
        var ics = await new PosternApiClient(new HttpClient(h), Engine, "t").GetInviteIcsAsync("msg_1");
        Assert.StartsWith("BEGIN:VCALENDAR", ics);
        Assert.Equal("text/calendar", Assert.Single(h.Requests[0].Headers.Accept).MediaType);
    }
}
