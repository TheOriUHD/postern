using System.Text.Json;
using System.Text.Json.Nodes;
using Postern.Core.Commands;
using Postern.Core.Display;
using Postern.Core.Json;
using Postern.Core.Models;
using Postern.Core.Settings;
using Postern.Core.State;

namespace Postern.Core.Tests;

/// <summary>Fake-mail warnings ("scamCheck", "aiScreening") and the column layout ("listColumns").</summary>
public class ScamAndColumnsTests
{
    private sealed class Threads(params ThreadSummary[] all) : ICommandContext
    {
        public ThreadSummary? Thread(string id) => all.FirstOrDefault(t => t.Id == id);
        public Message? Message(string id) => null;
        public Folder? Folder(string id) => null;
        public IEnumerable<Folder> Folders => [];
    }

    private static Message Decode(string json) => JsonSerializer.Deserialize(json, PosternJsonContext.Default.Message)!;

    [Fact]
    public void Message_DecodesRiskDomainAndAiCheck()
    {
        var m = Decode("""{"id":"m","risk":"dangerous","senderDomain":"x7kqz2.top","markedSafe":false,"aiCheck":{"verdict":"dangerous","score":94,"reason":"Fee link.","checkedAt":"2026-12-25T10:00:00Z"},"warnings":[{"kind":"brand_impersonation","message":"Not DHL."}]}""");
        Assert.Equal(RiskLevel.Dangerous, m.Risk);
        Assert.Equal("x7kqz2.top", m.SenderDomain);
        Assert.Equal(94, m.AiCheck!.Score);
        Assert.False(m.AiCheck.IsLegit);
        Assert.Equal(SecurityWarning.BrandImpersonation, Assert.Single(m.DangerWarnings).Kind);
    }

    [Fact]
    public void OlderHub_MissingFieldsStayEmpty()
    {
        var m = Decode("""{"id":"m","warnings":[]}""");
        Assert.Null(m.Risk);
        Assert.Null(m.SenderDomain);
        Assert.Null(m.AiCheck);
        Assert.Null(m.MarkedSafe);
        Assert.Null(JsonSerializer.Deserialize("""{"id":"t"}""", PosternJsonContext.Default.ThreadSummary)!.Risk);
        var ls = ListSettings.From(new JsonObject());
        Assert.Equal("rows", ls.ListLayout);
        Assert.Equal(["flag", "attachment", "from", "subject", "tags", "date", "mailbox"], ls.Columns);
    }

    [Fact]
    public void Thread_DecodesRiskAndSentTo_AndOlderHubsLeaveThemOut()
    {
        var t = JsonSerializer.Deserialize("""{"id":"t","risk":"suspicious","sentTo":[{"name":"Sam","email":"sam@work.test"}]}""", PosternJsonContext.Default.ThreadSummary)!;
        Assert.Equal(RiskLevel.Suspicious, t.Risk);
        Assert.Equal("sam@work.test", Assert.Single(t.SentTo!).Email);
        Assert.Null(JsonSerializer.Deserialize("""{"id":"t"}""", PosternJsonContext.Default.ThreadSummary)!.SentTo);
    }

    [Fact]
    public void MarkSafe_SendsAppliesAtOnce_AndUndoBringsTheRiskBack()
    {
        var a = new ThreadSummary { Id = "a", Risk = RiskLevel.Dangerous };
        var b = new ThreadSummary { Id = "b" };
        var cmd = MailCommand.MarkSafe(["a", "b"], true);
        Assert.Equal("""{"id":"c","type":"thread.markSafe","threadIds":["a","b"],"safe":true}""", (cmd with { Id = "c" }).ToJson().ToJsonString());
        var ctx = new Threads(a, b);
        var after = CommandLogic.Apply(cmd, a, ctx)!;
        Assert.Null(after.Risk);
        var undo = Assert.Single(CommandLogic.Inverse(cmd, ctx)!);
        Assert.Equal(["a"], undo.ThreadIds);
        Assert.Equal("""{"id":"c","type":"thread.markSafe","threadIds":["a"],"safe":false}""", (undo with { Id = "c" }).ToJson().ToJsonString());
        Assert.Equal(RiskLevel.Dangerous, CommandLogic.Apply(undo, after, ctx)!.Risk);
    }

    [Fact]
    public void ColumnSettings_RoundTripAndAreCleanedUp()
    {
        var order = ColumnModel.Move(ColumnModel.Default, ColumnModel.Date, ColumnModel.From);
        var account = new JsonObject { ["listLayout"] = "columns", ["listColumns"] = new JsonArray(order.Select(c => (JsonNode?)JsonValue.Create(c)).ToArray()) };
        var ls = ListSettings.From(JsonNode.Parse(account.ToJsonString())!.AsObject());
        Assert.Equal("columns", ls.ListLayout);
        Assert.Equal(["flag", "attachment", "date", "from", "subject", "tags", "mailbox"], ls.Columns);
        Assert.Equal(["from", "subject", "size"], ColumnModel.Normalize(["from", "nonsense", "from", "size"]));
        Assert.Equal(ColumnModel.Default, ColumnModel.Normalize([]));
    }

    [Fact]
    public void Columns_ToggleKeepsSubject_AndNarrowListsDropThree()
    {
        Assert.Contains("subject", ColumnModel.Toggle(ColumnModel.Default, "subject"));
        var without = ColumnModel.Toggle(ColumnModel.Default, "from");
        Assert.DoesNotContain("from", without);
        Assert.Equal(ColumnModel.Default, ColumnModel.Toggle(without, "from"));
        Assert.Equal("size", ColumnModel.Toggle(ColumnModel.Default, "size")[^1]);
        Assert.Equal(["flag", "attachment", "from", "subject", "date"], ColumnModel.Shown(ColumnModel.Default, 500));
        Assert.Equal(["flag", "attachment", "from", "subject", "tags", "date"], ColumnModel.Shown(ColumnModel.Default, 650));
        Assert.Equal(ColumnModel.Default, ColumnModel.Shown(ColumnModel.Default, 760));
        // Narrower still, the marks move behind the subject; the list stays a table.
        Assert.Equal(["flag", "from", "subject", "date"], ColumnModel.Shown(ColumnModel.Default, 460));
        Assert.Equal(["from", "subject", "date"], ColumnModel.Shown(ColumnModel.Default, ColumnModel.RowsBelow));
        Assert.Equal(["attachment", "flag"], ColumnModel.BesideSubject(ColumnModel.Default, 400).Order());
        Assert.Empty(ColumnModel.BesideSubject(ColumnModel.Default, 480));
    }

    [Fact]
    public void Columns_SubjectTakesTheRest_AndTheOthersGiveWay()
    {
        var wide = ColumnModel.Layout(ColumnModel.Default, null, 1200);
        Assert.Equal(1200, wide.Sum(s => s.Width), 3);
        Assert.Equal("dot", wide[0].Id);
        var tight = ColumnModel.Layout(ColumnModel.Default, null, 600);
        Assert.Equal(600, tight.Sum(s => s.Width), 3);
        Assert.Equal(ColumnModel.SubjectComfort, tight.First(s => s.Id == "subject").Width, 3);
        Assert.All(tight, s => Assert.True(s.Width >= 20));
        var tiny = ColumnModel.Layout(ColumnModel.Default, null, 492); // every other column at its minimum
        Assert.Equal(ColumnModel.SubjectMin, tiny.First(s => s.Id == "subject").Width, 3);
    }

    /// <summary>At every width the columns appear at, the subject is the widest one.</summary>
    [Theory]
    [InlineData(380)]
    [InlineData(440)]
    [InlineData(480)]
    [InlineData(600)]
    [InlineData(640)]
    [InlineData(680)]
    [InlineData(700)]
    [InlineData(720)]
    [InlineData(760)]
    [InlineData(900)]
    public void Columns_SubjectHasTheMostRoom(double width)
    {
        foreach (var order in new[] { ColumnModel.Default, ColumnModel.All })
        {
            var slots = ColumnModel.Layout(ColumnModel.Shown(order, width), null, width - 16);
            var subject = slots.First(s => s.Id == "subject").Width;
            Assert.All(slots, s => Assert.True(s.Width <= subject, $"{s.Id} {s.Width:0} > subject {subject:0} at {width}"));
        }
    }

    [Fact]
    public void Columns_AResizedColumnKeepsItsWidth_TheOthersGiveWayAroundIt()
    {
        var widths = new Dictionary<string, double> { ["from"] = 250 };
        var slots = ColumnModel.Layout(ColumnModel.Default, widths, 780);
        Assert.Equal(250, slots.First(s => s.Id == "from").Width, 3);
        Assert.Equal(ColumnModel.SubjectComfort, slots.First(s => s.Id == "subject").Width, 3);
    }

    [Fact]
    public void Columns_ResizeTheSideThatCanMove()
    {
        IReadOnlyList<string> shown = ["from", "subject", "date", "size"];
        Assert.Equal(("from", 1), ColumnModel.ResizeTarget(shown, 0));
        Assert.Equal(("date", -1), ColumnModel.ResizeTarget(shown, 1));
        Assert.Null(ColumnModel.ResizeTarget(shown, 3));
    }

    [Fact]
    public void ColumnWidths_StayOnTheDevice_RoundTripAndIgnoreNonsense()
    {
        var widths = new Dictionary<string, double> { ["from"] = 220, ["date"] = 100 };
        Assert.Equal(widths, ColumnModel.ParseWidths(ColumnModel.WriteWidths(widths)));
        var parsed = ColumnModel.ParseWidths("""{"from":9999,"subject":50,"x":1,"date":"a"}""");
        Assert.Equal(ColumnModel.MaxWidth, Assert.Single(parsed).Value);
        Assert.Empty(ColumnModel.ParseWidths("not json"));
    }

    [Fact]
    public void OpenAiPreset_IsTheCompatibleProviderWithItsAddress()
    {
        Assert.Equal(("openai-compatible", "https://api.openai.com"), AiProviders.Values(AiProviders.OpenAi, ""));
        Assert.Equal(AiProviders.OpenAi, AiProviders.Choice("openai-compatible", "https://api.openai.com/"));
        Assert.Equal(AiProviders.Other, AiProviders.Choice("openai-compatible", "http://localhost:11434"));
        Assert.Equal(AiProviders.Anthropic, AiProviders.Choice("anthropic", null));
        Assert.Equal(("openai-compatible", null), AiProviders.Values(AiProviders.Other, "https://api.openai.com"));
        Assert.Equal(("anthropic", null), AiProviders.Values(AiProviders.Anthropic, "http://x"));
    }

    [Theory]
    [InlineData("service@dhl.paket-status.x7kqz2.top", "x7kqz2.top", "service@dhl.paket-status.", "x7kqz2.top")]
    [InlineData("a@Example.COM", "example.com", "a@", "Example.COM")]
    [InlineData("a@notexample.com", "example.com", "a@notexample.com", "")]
    [InlineData("a@example.com", null, "a@example.com", "")]
    public void SenderAddress_EmphasisesTheOwningPart(string email, string? domain, string before, string strong)
    {
        var p = SenderAddress.Split(email, domain);
        Assert.Equal((before, strong), (p.Before, p.Domain));
    }
}
