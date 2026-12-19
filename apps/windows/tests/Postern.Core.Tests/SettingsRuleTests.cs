using System.Net;
using System.Text.Json.Nodes;
using Postern.Core.Api;
using Postern.Core.Settings;

namespace Postern.Core.Tests;

/// <summary>The rule editor's model (port of apps/web/src/features/settings/ruleModel.ts).</summary>
public class SettingsRuleTests
{
    // Shaped like GET /api/v1/rules items (packages/protocol Rule).
    private const string RuleJson = """
    {"id":"rul_1","name":"Receipts","enabled":true,"query":"","mailboxIds":["mbx_1"],
     "conditions":[{"kind":"address","part":"from","op":"domain","value":"shop.example"},{"kind":"text","part":"subject","op":"contains","value":"receipt"}],
     "exceptions":[{"kind":"has_attachments","value":false}],
     "match":"any","mode":"live",
     "actions":{"archive":true,"markRead":true,"addTagIds":["tag_a","tag_b"],"category":"notifications"},
     "steps":[{"type":"webhook","url":"https://hook.example/x"},{"type":"forward","to":["a@b.de"],"keepSentCopy":false}],
     "stopProcessing":true,"sortOrder":3,"matchCount":12,"createdAt":"2026-12-01T10:00:00Z"}
    """;

    private static JsonObject Rule() => JsonNode.Parse(RuleJson)!.AsObject();

    [Fact]
    public void FromRule_ThenToInput_RoundTrips()
    {
        var d = RuleModel.FromRule(Rule());
        Assert.Equal("Receipts", d.Name);
        Assert.Equal("any", d.Match);
        Assert.True(d.ModeTouched);
        Assert.Equal(["archive", "markRead", "addTag", "addTag", "category", "webhook", "forward"], d.Then.Select(i => i.Type));
        var input = RuleModel.InputFromDraft(d);
        Assert.Equal("""{"archive":true,"markRead":true,"category":"notifications","addTagIds":["tag_a","tag_b"]}""", input["actions"]!.ToJsonString());
        Assert.Equal("""[{"type":"webhook","url":"https://hook.example/x"},{"type":"forward","to":["a@b.de"],"keepSentCopy":false}]""", input["steps"]!.ToJsonString());
        Assert.Equal(2, input["conditions"]!.AsArray().Count);
        Assert.True((bool)input["stopProcessing"]!);
        Assert.Null(input["id"]);
        Assert.Null(input["matchCount"]);
    }

    [Fact]
    public void NewRule_StartsWithOneEmptyCondition_AndNeedsNameAndStep()
    {
        var d = RuleModel.FromRule(null);
        Assert.Single(d.Conditions);
        var p = RuleModel.Problems(d);
        Assert.Equal("Give the rule a name.", p["name"]);
        Assert.Equal("Add at least one step.", p["then"]);
        Assert.Equal("Enter something to look for.", p[$"conditions.{d.Conditions[0].Key}.value"]);
        Assert.False(RuleModel.Testable(d));
        d.Conditions[0].C["value"] = "@acme.com";
        Assert.True(RuleModel.Testable(d));
    }

    [Fact]
    public void AddingTheFirstSendingStep_SwitchesToTest_UnlessPickedByHand()
    {
        var d = RuleModel.FromRule(null);
        RuleModel.AddAction(d, RuleModel.DefaultAction("redirect"));
        Assert.Equal("test", d.Mode);
        var e = RuleModel.FromRule(null);
        e.Mode = "live";
        e.ModeTouched = true;
        RuleModel.AddAction(e, RuleModel.DefaultAction("reply"));
        Assert.Equal("live", e.Mode);
        Assert.True(RuleModel.HasSendingStep(e));
    }

    [Fact]
    public void Terminals_OnlyOne_AndConflicts()
    {
        var d = RuleModel.FromRule(null);
        RuleModel.AddAction(d, RuleModel.DefaultAction("archive"));
        Assert.Equal("already", RuleModel.CannotAdd(d, "archive"));
        Assert.Equal("terminal", RuleModel.CannotAdd(d, "trash"));
        Assert.Equal("terminal", RuleModel.CannotAdd(d, "capture"));
        RuleModel.AddAction(d, RuleModel.DefaultAction("markRead"));
        Assert.Equal("conflict", RuleModel.CannotAdd(d, "markUnread"));
        Assert.Null(RuleModel.CannotAdd(d, "addTag"));
        RuleModel.AddAction(d, RuleModel.DefaultAction("delete"));
        Assert.StartsWith("Only one step can take the message out of its folder", RuleModel.Problems(d)["then"]);
        Assert.Equal("archive", RuleModel.TerminalItem(d)!.Type);
    }

    [Fact]
    public void StepProblems_PerField()
    {
        var d = RuleModel.FromRule(null);
        d.Name = "x";
        d.Conditions[0].C["value"] = "a";
        RuleModel.AddAction(d, RuleModel.DefaultAction("forward"));
        RuleModel.AddAction(d, RuleModel.DefaultAction("webhook"));
        RuleModel.AddAction(d, RuleModel.DefaultAction("addTag"));
        var keys = d.Then.Select(i => i.Key).ToArray();
        var p = RuleModel.Problems(d);
        Assert.Equal("Add at least one address.", p[$"then.{keys[0]}.to"]);
        Assert.Equal("Enter a web address that starts with https://", p[$"then.{keys[1]}.url"]);
        Assert.Equal("Pick a tag.", p[$"then.{keys[2]}.tagId"]);
        d.Then[0].A["to"] = new JsonArray("not-an-address");
        Assert.Equal("“not-an-address” isn't an email address.", RuleModel.Problems(d)[$"then.{keys[0]}.to"]);
        // The test request leaves out the steps that aren't filled in, so the test still runs.
        var req = RuleModel.TestRequestFromDraft(d);
        Assert.Equal("[]", req["steps"]!.ToJsonString());
        Assert.Null(req["name"]);
    }

    [Fact]
    public void ConditionProblems_SizeTimeRegexHeader()
    {
        var d = RuleModel.FromRule(null);
        d.Conditions = [
            new("a", new JsonObject { ["kind"] = "size", ["op"] = "gt", ["kb"] = 0 }),
            new("b", new JsonObject { ["kind"] = "received_time", ["days"] = new JsonArray(), ["from"] = "18:00", ["to"] = "8" }),
            new("c", new JsonObject { ["kind"] = "text", ["part"] = "subject", ["op"] = "regex", ["value"] = "(" }),
            new("d", new JsonObject { ["kind"] = "header", ["name"] = "List-Id", ["op"] = "exists" }),
        ];
        var p = RuleModel.Problems(d);
        Assert.Contains("conditions.a.kb", p.Keys);
        Assert.Contains("conditions.b.days", p.Keys);
        Assert.Contains("conditions.b.to", p.Keys);
        Assert.DoesNotContain("conditions.b.from", p.Keys);
        Assert.Equal("This pattern isn't valid.", p["conditions.c.value"]);
        Assert.DoesNotContain(p.Keys, k => k.StartsWith("conditions.d", StringComparison.Ordinal));
        Assert.Equal("This pattern isn't valid.", RuleModel.ErrorAt(p, "conditions.c"));
    }

    [Fact]
    public void CleanCondition_HeaderExistsDropsValue_DaysSorted()
    {
        var h = RuleModel.CleanCondition(new JsonObject { ["kind"] = "header", ["name"] = " List-Id ", ["op"] = "exists", ["value"] = "x" });
        Assert.Equal("""{"kind":"header","name":"List-Id","op":"exists"}""", h.ToJsonString());
        var t = RuleModel.CleanCondition(new JsonObject { ["kind"] = "received_time", ["days"] = new JsonArray(5, 1, 3), ["from"] = "18:00", ["to"] = "08:00" });
        Assert.Equal("[1,3,5]", t["days"]!.ToJsonString());
    }

    [Fact]
    public void ServerErrorPaths_MapToRows()
    {
        var d = RuleModel.FromRule(Rule());
        Assert.Equal($"conditions.{d.Conditions[1].Key}.value", RuleModel.FieldKeyForPath(d, "conditions.1.value"));
        // Steps are numbered among steps only: steps.1 is the forward row (after five older actions).
        Assert.Equal($"then.{d.Then[6].Key}.to", RuleModel.FieldKeyForPath(d, "steps.1.to"));
        Assert.Equal("then", RuleModel.FieldKeyForPath(d, "steps.9"));
        Assert.Equal("then", RuleModel.FieldKeyForPath(d, "actions.addTagIds"));
        Assert.Equal("name", RuleModel.FieldKeyForPath(d, "name"));
        Assert.Equal("form", RuleModel.FieldKeyForPath(d, "whatever"));
        var fe = SettingsText.ParseFieldError(new PosternApiException(HttpStatusCode.BadRequest, "invalid_request", "steps.1.to: needs 1 to 5 recipients"));
        Assert.Equal("steps.1.to", fe!.Value.Path);
    }

    [Fact]
    public void MatchText_ReadsLikeASentence()
    {
        Assert.Equal("From is at domain “shop.example” or subject contains “receipt”, except has no attachments", RuleModel.MatchText(Rule()));
        var q = JsonNode.Parse("""{"query":"from:@acme.com","conditions":[],"exceptions":[],"match":"all"}""")!.AsObject();
        Assert.Equal("from:@acme.com", RuleModel.MatchText(q));
        var t = JsonNode.Parse("""{"query":"","conditions":[{"kind":"received_time","days":[0,1,2,3,4,5,6],"from":"18:00","to":"08:00"},{"kind":"header","name":"List-Id","op":"exists"}],"match":"all"}""")!.AsObject();
        Assert.Equal("Received any day, 18:00 to 08:00 and List-Id is present", RuleModel.MatchText(t));
    }

    [Fact]
    public void CleanStep_LeavesOutEmptyOptionalFields()
    {
        var f = RuleModel.CleanStep(new JsonObject { ["type"] = "forward", ["to"] = new JsonArray(" a@b.de ", ""), ["comment"] = "  ", ["asAttachment"] = false, ["keepSentCopy"] = true });
        Assert.Equal("""{"type":"forward","to":["a@b.de"]}""", f.ToJsonString());
        var n = RuleModel.CleanStep(new JsonObject { ["type"] = "notifyMessage", ["message"] = " Hi ", ["alertChannels"] = true });
        Assert.Equal("""{"type":"notifyMessage","message":"Hi","alertChannels":true}""", n.ToJsonString());
        Assert.Equal("""{"type":"redirect","to":["x@y.de"],"subjectPrefix":""}""", RuleModel.CleanStep(new JsonObject { ["type"] = "redirect", ["to"] = new JsonArray("x@y.de"), ["subjectPrefix"] = "" }).ToJsonString());
        Assert.True(RuleModel.NeedsBody(new JsonObject { ["kind"] = "text", ["part"] = "body" }));
        Assert.False(RuleModel.NeedsBody(new JsonObject { ["kind"] = "header", ["name"] = "List-Unsubscribe" }));
        Assert.True(RuleModel.NeedsBody(new JsonObject { ["kind"] = "header", ["name"] = "X-Mailer" }));
    }

    [Fact]
    public void CleanStep_RedirectSendsFromOnlyWhenOriginal()
    {
        JsonObject R(string? from)
        {
            var o = new JsonObject { ["type"] = "redirect", ["to"] = new JsonArray("x@y.de") };
            if (from is not null) o["from"] = from;
            return o;
        }
        Assert.Equal("""{"type":"redirect","to":["x@y.de"],"from":"original"}""", RuleModel.CleanStep(R("original")).ToJsonString());
        Assert.Equal("""{"type":"redirect","to":["x@y.de"]}""", RuleModel.CleanStep(R("mailbox")).ToJsonString());
        Assert.Equal("""{"type":"redirect","to":["x@y.de"]}""", RuleModel.CleanStep(R("somebody")).ToJsonString());
        Assert.Equal("""{"type":"redirect","to":["x@y.de"]}""", RuleModel.CleanStep(R(null)).ToJsonString());
        var rule = JsonNode.Parse("""{"name":"r","query":"","conditions":[],"actions":{},"steps":[{"type":"redirect","to":["x@y.de"],"from":"original"}]}""")!.AsObject();
        var d = RuleModel.FromRule(rule);
        Assert.Equal("""[{"type":"redirect","to":["x@y.de"],"from":"original"}]""", RuleModel.StepsFromDraft(d).ToJsonString());
    }
}
