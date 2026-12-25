using System.Text.Json.Nodes;
using Postern.Core.Api;
using Postern.Core.Commands;
using Postern.Core.Models;
using Postern.Core.Settings;
using Postern.Core.State;

namespace Postern.Core.Tests;

/// <summary>Conversation colors ("threadColor"): the command, its undo, the rule action, and errors in words.</summary>
public class ThreadColorTests
{
    private sealed class Threads(params ThreadSummary[] all) : ICommandContext
    {
        public ThreadSummary? Thread(string id) => all.FirstOrDefault(t => t.Id == id);
        public Message? Message(string id) => null;
        public Folder? Folder(string id) => null;
        public IEnumerable<Folder> Folders => [];
    }

    [Fact]
    public void Command_SendsTheColorOrNull()
    {
        Assert.Equal("""{"id":"c","type":"thread.color","threadIds":["t1"],"color":3}""", (MailCommand.SetColor(["t1"], 3) with { Id = "c" }).ToJson().ToJsonString());
        Assert.Equal("""{"id":"c","type":"thread.color","threadIds":["t1"],"color":null}""", (MailCommand.SetColor(["t1"], null) with { Id = "c" }).ToJson().ToJsonString());
    }

    [Fact]
    public void Color_AppliesAndUndoesToWhatEachWas_AndLeavesTheFlagAlone()
    {
        var a = new ThreadSummary { Id = "a", Color = 1, Flagged = true, FlagColor = 4 };
        var b = new ThreadSummary { Id = "b" };
        var c = new ThreadSummary { Id = "c", Color = 5 };
        var cmd = MailCommand.SetColor(["a", "b", "c"], 5);
        var ctx = new Threads(a, b, c);
        var after = CommandLogic.Apply(cmd, a, ctx)!;
        Assert.Equal(5, after.Color);
        Assert.Equal(4, after.FlagColor);
        var undo = CommandLogic.Inverse(cmd, ctx)!;
        Assert.Equal(2, undo.Count);
        Assert.Contains(undo, u => u.Color == 1 && u.ThreadIds.SequenceEqual(["a"]));
        Assert.Contains(undo, u => u.Color is null && u.ThreadIds.SequenceEqual(["b"]));
    }

    [Fact]
    public void RowTint_HoverAndSelectionCanBeToldApart()
    {
        foreach (var dark in new[] { false, true })
        {
            double[] states = [FlagColors.RowTint(dark, false, false), FlagColors.RowTint(dark, true, false), FlagColors.RowTint(dark, false, true), FlagColors.RowTint(dark, true, true)];
            Assert.Equal(states.Order(), states);
            Assert.Equal(4, states.Distinct().Count());
            Assert.True(states[^1] < 0.6);
        }
    }

    [Fact]
    public void Rule_ColorAction_RoundTrips_AndIsNamed()
    {
        var rule = JsonNode.Parse("""{"name":"Dad","actions":{"color":0,"markRead":true},"conditions":[]}""")!.AsObject();
        var d = RuleModel.FromRule(rule);
        Assert.Equal(["markRead", "color"], d.Then.Select(i => i.Type));
        Assert.Equal("""{"markRead":true,"color":0}""", RuleModel.InputFromDraft(d)["actions"]!.ToJsonString());
        Assert.Empty(RuleModel.InputFromDraft(d)["steps"]!.AsArray());
        Assert.Equal("Color: Red", RuleModel.ThenSummary(d.Then[1].A));
        d.Then[1].A["color"] = 4;
        Assert.Equal("""{"markRead":true,"color":4}""", RuleModel.ActionsFromDraft(d).ToJsonString());
        Assert.Equal("already", RuleModel.CannotAdd(d, "color"));
        Assert.Contains(RuleModel.AddGroups, g => g.Types.Contains("color"));
        Assert.Equal("Color: Purple", RuleModel.ActionSummary("color", "Color purple"));
        Assert.Equal("Move to Trash", RuleModel.ActionSummary("trash", "Move to Trash"));
    }

    [Fact]
    public void ErrorText_NeverShowsSystemExceptionText()
    {
        Assert.DoesNotContain("Could not find", SettingsText.ErrorText(new FileNotFoundException("Could not find file 'C:\\x'.")));
        Assert.DoesNotContain("denied", SettingsText.ErrorText(new UnauthorizedAccessException("Access to the path is denied.")));
        Assert.Equal("Something went wrong. Try again.", SettingsText.ErrorText(new ArgumentException("Value does not fall within the expected range.")));
    }
}
