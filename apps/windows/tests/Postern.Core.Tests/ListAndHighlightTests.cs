using Postern.Core.Display;
using Postern.Core.Models;
using Postern.Core.Search;
using Postern.Core.State;

namespace Postern.Core.Tests;

/// <summary>
/// Search highlighting (web test/mail-search-sidebar.test.ts R-13), the conversation list's rules
/// (web listModel.ts: pinned sections, empty states, Shift selection; ThreadList.tsx spectrumNames)
/// and avatars (packages/core util/address.ts initials and hueFor).
/// </summary>
public class ListAndHighlightTests
{
    // ───────────────────────────── search highlighting ──

    [Fact]
    public void SearchTerms_MarksTheWordsOfAQueryNotItsFilters()
    {
        Assert.Equal(["next week", "budget"], SearchModel.SearchTerms("budget from:anna \"next week\" has:attachment -spam older_than:30d"));
    }

    [Theory]
    [InlineData(null, new string[0])]
    [InlineData("", new string[0])]
    [InlineData("a OR b", new string[0])]
    [InlineData("invoice OR receipt", new[] { "invoice", "receipt" })]
    [InlineData("to:@acme.example subject:(Report)", new[] { "report" })]
    [InlineData("body:\"quarterly plan\" from:anna -draft OR AND", new[] { "quarterly plan" })]
    [InlineData("cc:bob BOB bob", new[] { "bob" })]
    [InlineData("-from:spam is:unread in:inbox tag:x", new string[0])]
    [InlineData("Plan plans", new[] { "plans", "plan" })]
    public void SearchTerms_FreeWordsQuotesAndValueOperators(string? q, string[] expected)
    {
        Assert.Equal(expected, SearchModel.SearchTerms(q));
    }

    [Fact]
    public void HighlightParts_SplitsIntoPlainAndMatchingParts()
    {
        Assert.Equal(
            [new TextPart("The ", false), new TextPart("Budget", true), new TextPart(" for ", false), new TextPart("next week", true)],
            SearchModel.HighlightParts("The Budget for next week", ["next week", "budget"]));
        Assert.Equal([new TextPart("nothing", false)], SearchModel.HighlightParts("nothing", ["zz"]));
        Assert.Equal([new TextPart("text", false)], SearchModel.HighlightParts("text", []));
        Assert.Equal([new TextPart("", false)], SearchModel.HighlightParts("", ["a"]));
    }

    [Fact]
    public void HighlightParts_EarliestMatchWinsThenTheLongerTerm()
    {
        Assert.Equal(
            [new TextPart("Plans", true), new TextPart(" and ", false), new TextPart("plan", true)],
            SearchModel.HighlightParts("Plans and plan", ["plans", "plan"]));
        Assert.Equal([(0, 5), (10, 4)], SearchModel.HighlightRanges("Plans and plan", ["plans", "plan"]));
    }

    // ───────────────────────────── the list ──

    [Fact]
    public void PinnedPrefix_CountsThePinnedRowsAtTheTop()
    {
        Assert.Equal(2, ListModel.PinnedPrefix([true, true, false, true], x => x));
        Assert.Equal(0, ListModel.PinnedPrefix([false, true], x => x));
        Assert.Equal(0, ListModel.PinnedPrefix(Array.Empty<bool>(), x => x));
    }

    [Fact]
    public void SectionHeaders_PinnedAndEverythingElseOnlyWithPinnedRows()
    {
        Assert.Empty(ListModel.SectionHeaders(5, 0));
        Assert.Equal([(0, "pinned"), (3, "rest")], ListModel.SectionHeaders(5, 2));
        // Everything is pinned: no "Everything else".
        Assert.Equal([(0, "pinned")], ListModel.SectionHeaders(2, 2));
    }

    [Fact]
    public void EmptyKind_TheCelebrationIsOnlyForASortedInbox()
    {
        string[] live = ["live", "live"];
        Assert.Equal(EmptyKind.Loading, ListModel.EmptyKindFor("inbox", null, false, live, false));
        Assert.Equal(EmptyKind.Plain, ListModel.EmptyKindFor("starred", null, true, live, false));
        Assert.Equal(EmptyKind.NoMailboxes, ListModel.EmptyKindFor("inbox", null, true, [], false));
        Assert.Equal(EmptyKind.Syncing, ListModel.EmptyKindFor("inbox", null, true, ["live", "backfilling"], false));
        Assert.Equal(EmptyKind.Syncing, ListModel.EmptyKindFor("inbox", "people", true, ["connecting"], false));
        Assert.Equal(EmptyKind.Reconnect, ListModel.EmptyKindFor("inbox", null, true, ["auth_error", "auth_error"], false));
        // One of two mailboxes can't sign in: the inbox is still sorted.
        Assert.Equal(EmptyKind.Zero, ListModel.EmptyKindFor("inbox", null, true, ["auth_error", "live"], false));
        Assert.Equal(EmptyKind.Split, ListModel.EmptyKindFor("inbox", "people", true, live, false));
        Assert.Equal(EmptyKind.Filtered, ListModel.EmptyKindFor("inbox", null, true, ["live"], true));
        Assert.Equal(EmptyKind.Zero, ListModel.EmptyKindFor("inbox", null, true, live, false));
    }

    [Fact]
    public void SyncPercent_AveragesTheMailboxesStillDownloading()
    {
        Mailbox Mb(string status, double p) => new() { Status = status, Backfill = new BackfillState { Progress = p } };
        Assert.Equal(0, ListModel.SyncPercent([Mb("live", 1)]));
        Assert.Equal(42, ListModel.SyncPercent([Mb("backfilling", 0.42), Mb("live", 1)]));
        Assert.Equal(50, ListModel.SyncPercent([Mb("backfilling", 0.6), Mb("connecting", 0.4)]));
    }

    [Fact]
    public void ExtendSelection_GrowsFromTheAnchorInEitherDirection()
    {
        string[] ids = ["a", "b", "c", "d", "e"];
        Assert.Equal(new HashSet<string> { "b", "c", "d" }, ListModel.ExtendSelection(ids, ["b"], "b", "d"));
        Assert.Equal(new HashSet<string> { "b", "c", "d", "e" }, ListModel.ExtendSelection(ids, ["e"], "d", "b"));
        // No anchor (or one no longer in the list): just the row.
        Assert.Equal(new HashSet<string> { "a", "c" }, ListModel.ExtendSelection(ids, ["a"], null, "c"));
        Assert.Equal(new HashSet<string> { "c" }, ListModel.ExtendSelection(ids, [], "gone", "c"));
    }

    [Fact]
    public void SpectrumNames_ShortNamesThatStillTellMailboxesApart()
    {
        Mailbox Mb(string id, string email, string provider = "IMAP") => new() { Id = id, Email = email, ProviderLabel = provider };
        // Unique domains: the domain.
        Assert.Equal(new Dictionary<string, string> { ["1"] = "work.test", ["2"] = "personal.test" },
            ListModel.SpectrumNames([Mb("1", "you@work.test"), Mb("2", "you@personal.test")]));
        // Same domain: the part before the @.
        Assert.Equal(new Dictionary<string, string> { ["1"] = "anna", ["2"] = "ben" },
            ListModel.SpectrumNames([Mb("1", "anna@gmail.com"), Mb("2", "ben@gmail.com")]));
        // Same address twice: the provider too.
        Assert.Equal(new Dictionary<string, string> { ["1"] = "x.example · Gmail", ["2"] = "x.example · IMAP", ["3"] = "y.example" },
            ListModel.SpectrumNames([Mb("1", "me@x.example", "Gmail"), Mb("2", "me@x.example", "IMAP"), Mb("3", "me@y.example")]));
        // A shared domain and a shared local part: the whole address.
        Assert.Equal(new Dictionary<string, string> { ["1"] = "me@a.example", ["2"] = "a.example2", ["3"] = "you" },
            ListModel.SpectrumNames([Mb("1", "me@a.example"), Mb("2", "me@a.example2"), Mb("3", "you@a.example")]));
    }

    [Fact]
    public void SpectrumWeight_EmptyMailboxesStillShow()
    {
        Assert.Equal(1, ListModel.SpectrumWeight(0, 0));
        Assert.Equal(4, ListModel.SpectrumWeight(0, 100));
        Assert.Equal(60, ListModel.SpectrumWeight(60, 100));
    }

    // ───────────────────────────── avatars ──

    [Theory]
    [InlineData("Ada Lovelace", "ada@example.com", "AL")]
    [InlineData("  ada  ", "ada@example.com", "AD")]
    [InlineData("Dr. Jean-Luc Picard (Captain)", "jl@example.com", "DC")]
    [InlineData("", "zoe@example.com", "Z")]
    [InlineData(null, "", "?")]
    [InlineData("Ünal Öz", "u@example.com", "ÜÖ")]
    public void Initials_FirstAndLastWordOrTheAddress(string? name, string email, string expected)
    {
        Assert.Equal(expected, Avatar.Initials(new Address { Name = name, Email = email }));
    }

    [Fact]
    public void HueFor_IsTheWebsHash()
    {
        // (h * 31 + code) >>> 0, then % 360; values computed with the web's function.
        Assert.Equal(0, Avatar.HueFor(""));
        Assert.Equal(97 % 360, Avatar.HueFor("a"));
        Assert.Equal((97 * 31 + 98) % 360, Avatar.HueFor("ab"));
        // Long strings wrap at 32 bits like JavaScript's >>> 0.
        uint h = 0;
        foreach (var c in "tess@acme-test.example") h = unchecked(h * 31 + c);
        Assert.Equal((int)(h % 360), Avatar.HueFor("tess@acme-test.example"));
        Assert.InRange(Avatar.HueFor("someone.with.a.long.address@very-long-domain.example"), 0, 359);
    }

    [Fact]
    public void Hsl_MatchesCss()
    {
        Assert.Equal(new Rgb(255, 0, 0), Avatar.Hsl(0, 1, 0.5));
        Assert.Equal(new Rgb(0, 0, 255), Avatar.Hsl(240, 1, 0.5));
        Assert.Equal(new Rgb(128, 128, 128), Avatar.Hsl(90, 0, 0.5));
        // The light avatar fill for hue 210: hsl(210 55% 88%).
        Assert.Equal(new Rgb(208, 224, 241), Avatar.Hsl(210, 0.55, 0.88));
    }

    // ─────────────────────────────── select menu ──

    [Fact]
    public void IndexRanges_GroupsRunsAroundHeaders()
    {
        Assert.Equal([(1, 3), (5, 2)], ListModel.IndexRanges([6, 1, 2, 3, 5, 2]));
        Assert.Empty(ListModel.IndexRanges([]));
        Assert.Equal([(0, 1)], ListModel.IndexRanges([0]));
    }

    [Theory]
    [InlineData(0, 60, 300, true)]
    [InlineData(240, 60, 300, true)]
    [InlineData(250, 60, 300, false)]
    [InlineData(-10, 60, 300, false)]
    [InlineData(10, 0, 300, false)]
    public void FullyVisible_OnlyWholeRows(double top, double height, double viewport, bool want) =>
        Assert.Equal(want, ListModel.FullyVisible(top, height, viewport));

    [Fact]
    public async Task LoadUntil_StopsOnceEnoughAreLoaded()
    {
        var loaded = 50;
        var pages = await ListModel.LoadUntilAsync(() => loaded >= 100, () => true, () => false, () => { loaded += 20; return Task.FromResult(20); }, 20);
        Assert.Equal(3, pages);
        Assert.Equal(110, loaded);
    }

    [Fact]
    public async Task LoadUntil_StopsAtTheEndOfTheListOrTheCap()
    {
        var left = 3;
        var pages = await ListModel.LoadUntilAsync(() => false, () => left > 0, () => false, () => { left--; return Task.FromResult(50); }, ListModel.SelectAllMaxPages);
        Assert.Equal(3, pages);
        pages = await ListModel.LoadUntilAsync(() => false, () => true, () => false, () => Task.FromResult(50), 5);
        Assert.Equal(5, pages);
    }

    [Fact]
    public async Task LoadUntil_StopsWhenAPageAddsNothing()
    {
        var calls = 0;
        var pages = await ListModel.LoadUntilAsync(() => false, () => true, () => false, () => Task.FromResult(++calls < 2 ? 50 : 0), 100);
        Assert.Equal(2, pages);
    }

    [Fact]
    public async Task LoadUntil_WaitsForAPageAlreadyOnItsWay()
    {
        var busy = 2;
        var waited = 0;
        var loaded = 0;
        var pages = await ListModel.LoadUntilAsync(() => loaded >= 1, () => true, () => busy > 0,
            () => { loaded++; return Task.FromResult(50); }, 10, () => { busy--; waited++; return Task.CompletedTask; });
        Assert.Equal((1, 2), (pages, waited));
        // A page that never finishes: give up after the waits run out.
        pages = await ListModel.LoadUntilAsync(() => false, () => true, () => true, () => Task.FromResult(50), 10, () => Task.CompletedTask, maxWaits: 3);
        Assert.Equal(0, pages);
    }

    [Fact]
    public void SelectFirstCounts_MatchTheWebAndMac() => Assert.Equal([10, 25, 50, 100], ListModel.SelectFirstCounts);
}
