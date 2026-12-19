using Postern.Core.Desktop;
using Postern.Core.Search;

namespace Postern.Core.Tests;

/// <summary>Search box rules (ported from the web's searchModel / query tests) and the desktop rules.</summary>
public class DesktopAndSearchTests
{
    [Theory]
    [InlineData("from:an", 0, "from:an")]
    [InlineData("hello wor", 6, "wor")]
    [InlineData("subject:\"big pla", 0, "subject:\"big pla")]
    [InlineData("", 0, "")]
    [InlineData("a ", 2, "")]
    public void CurrentToken_IsTheWordAtTheEnd(string q, int start, string text)
    {
        var t = SearchModel.CurrentToken(q);
        Assert.Equal(start, t.Start);
        Assert.Equal(text, t.Text);
    }

    [Fact]
    public void ReplaceCurrentToken_AddsASpaceUnlessAnOperatorNeedsItsValue()
    {
        Assert.Equal("invoice from:", SearchModel.ReplaceCurrentToken("invoice fr", "from:"));
        Assert.Equal("from:anna@example.com ", SearchModel.ReplaceCurrentToken("from:an", "from:anna@example.com"));
        Assert.Equal("has:attachment ", SearchModel.ReplaceCurrentToken("has", "has:attachment"));
    }

    [Fact]
    public void LocalSuggestions_CompleteOperatorsByPrefix()
    {
        var s = SearchModel.LocalSuggestions("report is");
        Assert.Equal(4, s.Count);
        Assert.All(s, x => Assert.StartsWith("is:", x.Insert));
        Assert.Equal("operator", s[0].Kind);
        Assert.Empty(SearchModel.LocalSuggestions("from:x"));
        Assert.Empty(SearchModel.LocalSuggestions("from: "));
        // An operator typed out completely is not suggested again.
        Assert.DoesNotContain(SearchModel.LocalSuggestions("to:"), x => x.Insert == "to:");
    }

    [Fact]
    public void Merge_KeepsOperatorsFirstWithoutRepeatsAndAtMostEight()
    {
        var local = SearchModel.LocalSuggestions("f");
        var server = Enumerable.Range(0, 10).Select(i => new SearchSuggestion("contact", $"c{i}", $"from:c{i}@x.test")).Prepend(new SearchSuggestion("operator", "from:", "from:")).ToList();
        var all = SearchModel.Merge(local, server);
        Assert.Equal(8, all.Count);
        Assert.Single(all, x => x.Insert == "from:");
        Assert.Equal(local[0], all[0]);
    }

    [Fact]
    public void Completes_OnlyWhenNoValueIsMissing()
    {
        Assert.False(SearchModel.Completes(new SearchSuggestion("operator", "from:", "from:")));
        Assert.True(SearchModel.Completes(new SearchSuggestion("contact", "Anna", "from:anna@example.com")));
        Assert.True(SearchModel.Completes(new SearchSuggestion("recent", "x", "in:")));
    }

    [Fact]
    public void Remember_NewestFirstEightAtMost()
    {
        var r = SearchModel.Remember(["a", "b", "c", "d", "e", "f", "g", "h"], "c");
        Assert.Equal(["c", "a", "b", "d", "e", "f", "g", "h"], r);
        Assert.Equal(8, SearchModel.Remember(r, "z").Count);
        Assert.Equal("z", SearchModel.Remember(r, "z")[0]);
    }

    [Theory]
    [InlineData("invoice", "sent", null, "in:sent invoice")]
    [InlineData("invoice", "starred", null, "is:starred invoice")]
    [InlineData("invoice", "inbox", null, "invoice")]
    [InlineData("invoice", "all", null, "invoice")]
    [InlineData("invoice", "search", null, "invoice")]
    [InlineData("in:trash invoice", "sent", null, "in:trash invoice")]
    [InlineData("invoice", "folder:fld_1", "in:\"Clients/Acme\"", "in:\"Clients/Acme\" invoice")]
    [InlineData("invoice", "tag:tag_1", null, "tag:tag_1 invoice")]
    [InlineData("  ", "sent", null, "")]
    public void ScopedQuery_SearchesTheListItStartedFrom(string typed, string view, string? scope, string expected) =>
        Assert.Equal(expected, SearchModel.ScopedQuery(typed, view, scope));

    [Fact]
    public void Quote_OnlyWhenNeeded()
    {
        Assert.Equal("Work", SearchModel.Quote("Work"));
        Assert.Equal("\"Big Clients\"", SearchModel.Quote("Big Clients"));
    }

    [Theory]
    // Away (behind another window, minimized, in the tray) with notifications on: a Windows notification.
    [InlineData(false, true, true, NotifyChannel.System)]
    [InlineData(false, false, true, NotifyChannel.System)]
    // Looking at the window: a notice inside it.
    [InlineData(true, true, true, NotifyChannel.InApp)]
    [InlineData(true, true, false, NotifyChannel.InApp)]
    // Notifications off: inside the window when it can be seen, otherwise nothing.
    [InlineData(false, true, false, NotifyChannel.InApp)]
    [InlineData(false, false, false, NotifyChannel.None)]
    public void Channel_FollowsTheWebDesktopRule(bool focused, bool visible, bool enabled, NotifyChannel expected) =>
        Assert.Equal(expected, DesktopRules.Channel(focused, visible, enabled));

    [Fact]
    public void WindowTitle_BadgeAndTooltip()
    {
        Assert.Equal("Postern", DesktopRules.WindowTitle(0, null));
        Assert.Equal("Sent · Postern", DesktopRules.WindowTitle(0, "Sent"));
        Assert.Equal("(3) Inbox · Postern", DesktopRules.WindowTitle(3, "Inbox"));
        Assert.Equal("(999+) Inbox · Postern", DesktopRules.WindowTitle(5000, "Inbox"));
        Assert.Equal("", DesktopRules.BadgeText(0));
        Assert.Equal("7", DesktopRules.BadgeText(7));
        Assert.Equal("99+", DesktopRules.BadgeText(100));
        Assert.Equal("Postern", DesktopRules.TrayTooltip(0));
        Assert.Contains("4 unread", DesktopRules.TrayTooltip(4));
    }

    [Fact]
    public void ParseLaunch_ReadsMailtoAndPosternSwitches()
    {
        var r = DesktopRules.ParseLaunch(["--dev-hub", "http://x", "\"mailto:anna@example.com?subject=Hi\""]);
        Assert.Equal("mailto:anna@example.com?subject=Hi", r.Mailto);
        Assert.False(r.Compose);
        Assert.True(DesktopRules.ParseLaunch(["--compose"]).Compose);
        Assert.True(DesktopRules.ParseLaunch(["--INBOX"]).Inbox);
        Assert.True(DesktopRules.ParseLaunch(["--background"]).Background);
        Assert.True(DesktopRules.ParseLaunch([]).IsEmpty);
    }

    [Fact]
    public void SplitCommandLine_FollowsWindowsQuoting()
    {
        Assert.Equal(["C:\\Program Files\\Postern\\Postern.exe", "mailto:a@b.test?subject=Hello world"],
            DesktopRules.SplitCommandLine("\"C:\\Program Files\\Postern\\Postern.exe\" \"mailto:a@b.test?subject=Hello world\""));
        Assert.Equal(["a", "b\"c", "d\\"], DesktopRules.SplitCommandLine("a b\\\"c d\\"));
        Assert.Empty(DesktopRules.SplitCommandLine(null));
        Assert.Equal(["x", ""], DesktopRules.SplitCommandLine("x \"\""));
    }

    [Fact]
    public void Command_QuotesTheProgram() =>
        Assert.Equal("\"C:\\P\\Postern.exe\" \"%1\"", DesktopRules.Command("C:\\P\\Postern.exe", "\"%1\""));

    [Fact]
    public void InstanceKey_IsMainOrOnePerDataFolder()
    {
        Assert.Equal("main", DesktopRules.InstanceKey(null));
        var a = DesktopRules.InstanceKey("C:\\build\\devdata-1\\app");
        Assert.StartsWith("main-", a);
        Assert.Equal(a, DesktopRules.InstanceKey("c:\\BUILD\\devdata-1\\app\\"));
        Assert.NotEqual(a, DesktopRules.InstanceKey("C:\\build\\devdata-2\\app"));
    }
}
