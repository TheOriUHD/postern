using Postern.Core.Commands;
using Postern.Core.Models;
using Postern.Core.State;

namespace Postern.Core.Tests;

/// <summary>
/// The reading pane's rules without UI: natural-language times (ported from packages/core
/// test/utils.test.ts "snooze parsing" and "snooze parser is loaded on demand"), the position
/// "{at} of {of}", neighbours, replies on their way (web listModel.ts), the fold of earlier
/// messages (web ThreadView) and the thumbnail size (core attachments.ts thumbSize).
/// </summary>
public class ReadingPaneTests
{
    // Wednesday 2026-11-04 10:30 local time, as in the web's tests.
    private static readonly DateTime Now = new(2026, 11, 4, 10, 30, 0);

    // ───────────────────────────── natural-language times ──

    [Fact]
    public void Parse_DayAndTime()
    {
        var d = SnoozeParser.Parse("tomorrow 9am", Now)!.Value;
        Assert.Equal(5, d.Day);
        Assert.Equal(9, d.Hour);
        Assert.Equal(0, d.Minute);
    }

    [Fact]
    public void Parse_DayOnlyMeansEightOClock()
    {
        var d = SnoozeParser.Parse("next monday", Now)!.Value;
        Assert.Equal(DayOfWeek.Monday, d.DayOfWeek);
        Assert.True(d > Now);
        Assert.Equal(8, d.Hour);
        var t = SnoozeParser.Parse("tomorrow", Now)!.Value;
        Assert.Equal(5, t.Day);
        Assert.Equal(8, t.Hour);
    }

    [Fact]
    public void Parse_RelativeOffsets()
    {
        var d = SnoozeParser.Parse("in 3 days", Now)!.Value;
        Assert.Equal(7, d.Day);
        Assert.Equal(8, d.Hour);
        var h = SnoozeParser.Parse("in 2 hours", Now)!.Value;
        Assert.Equal(TimeSpan.FromHours(2), h - Now);
    }

    [Fact]
    public void Parse_WeekdayWithTime()
    {
        var d = SnoozeParser.Parse("friday at 5pm", Now)!.Value;
        Assert.Equal(DayOfWeek.Friday, d.DayOfWeek);
        Assert.Equal(17, d.Hour);
    }

    [Theory]
    [InlineData("banana")]
    [InlineData("")]
    [InlineData("   ")]
    [InlineData("yesterday 9am")]
    [InlineData("in 0 days")]
    [InlineData("feb 30")]
    [InlineData("2026-02-30")]
    [InlineData("25:00")]
    [InlineData("2026-01-02")]
    public void Parse_RejectsGarbageAndThePast(string text)
    {
        Assert.Null(SnoozeParser.Parse(text, Now));
    }

    /// <summary>The web's list of common phrases, with what its built-in parser answers for them.</summary>
    [Theory]
    [InlineData("tomorrow 9am", "2026-11-05 09:00")]
    [InlineData("tomorrow", "2026-11-05 08:00")]
    [InlineData("next monday", "2026-11-09 08:00")]
    [InlineData("in 3 days", "2026-11-07 08:00")]
    [InlineData("in 2 hours", "2026-11-04 12:30")]
    [InlineData("in 45 minutes", "2026-11-04 11:15")]
    [InlineData("friday at 5pm", "2026-11-06 17:00")]
    [InlineData("friday", "2026-11-06 08:00")]
    [InlineData("dec 24", "2026-12-24 08:00")]
    [InlineData("dec 24 3pm", "2026-12-24 15:00")]
    [InlineData("24 dec", "2026-12-24 08:00")]
    [InlineData("today 6pm", "2026-11-04 18:00")]
    [InlineData("today 18:00", "2026-11-04 18:00")]
    [InlineData("next week", "2026-11-11 08:00")]
    [InlineData("2026-12-24", "2026-12-24 08:00")]
    [InlineData("9:30am", "2026-11-05 09:30")]
    [InlineData("11am", "2026-11-04 11:00")]
    [InlineData("noon", "2026-11-04 12:00")]
    [InlineData("tonight", "2026-11-04 20:00")]
    [InlineData("in a week", "2026-11-11 08:00")]
    [InlineData("in two weeks", "2026-11-18 08:00")]
    [InlineData("in 1 month", "2026-12-04 08:00")]
    [InlineData("next month", "2026-12-04 08:00")]
    [InlineData("Friday, 5 PM", "2026-11-06 17:00")]
    [InlineData("oct 1", "2027-10-01 08:00")]
    [InlineData("1st jan 2027 7:15", "2027-01-01 07:15")]
    [InlineData("today", "2026-11-05 08:00")]
    [InlineData("wednesday", "2026-11-11 08:00")]
    [InlineData("next wednesday", "2026-11-11 08:00")]
    public void Parse_CommonPhrases(string text, string expected)
    {
        var d = SnoozeParser.Parse(text, Now);
        Assert.Equal(expected, d?.ToString("yyyy-MM-dd HH:mm", System.Globalization.CultureInfo.InvariantCulture));
    }

    [Fact]
    public void Parse_NoSecondsAreKept()
    {
        var now = new DateTime(2026, 11, 4, 10, 30, 42);
        Assert.Equal(0, SnoozeParser.Parse("in 2 hours", now)!.Value.Second);
    }

    // ───────────────────────────── position ──

    [Fact]
    public void Position_UsesTheTotalWhenKnown()
    {
        Assert.Equal((2, 10995, false), ListModel.PositionOf(1, 50, 10995, false));
        Assert.Equal("2 of 10,995", ListModel.PositionText(ListModel.PositionOf(1, 50, 10995, false)!.Value, System.Globalization.CultureInfo.GetCultureInfo("en-US")));
    }

    [Fact]
    public void Position_ShowsWhatIsLoadedPlusWhileTheTotalIsUnknown()
    {
        var p = ListModel.PositionOf(1, 450, null, false)!.Value;
        Assert.Equal((2, 450, true), p);
        Assert.Equal("2 of 450+", ListModel.PositionText(p, System.Globalization.CultureInfo.InvariantCulture));
        // A counter that lags behind the list never says "451 of 450".
        Assert.Equal((451, 460, true), ListModel.PositionOf(450, 460, 450, false));
        Assert.Equal((3, 3, false), ListModel.PositionOf(2, 3, null, true));
        Assert.Null(ListModel.PositionOf(-1, 3, 3, true));
        Assert.Null(ListModel.PositionOf(0, 0, null, true));
    }

    [Fact]
    public void ViewTotal_FromCountersOrTheCompleteList()
    {
        var counts = new Counts
        {
            Views = new() { ["inbox"] = new CountPair { Total = 120, Unread = 3 } },
            Splits = new() { ["s1"] = new CountPair { Total = 7 } },
            Tags = new() { ["t1"] = new CountPair { Total = 9 } },
        };
        Assert.Equal(42, ListModel.ViewTotal("inbox", null, null, counts, 42, complete: true));
        Assert.Equal(120, ListModel.ViewTotal("inbox", null, null, counts, 50, false));
        Assert.Equal(7, ListModel.ViewTotal("inbox", "s1", null, counts, 5, false));
        Assert.Equal(9, ListModel.ViewTotal("tag:t1", null, null, counts, 5, false));
        Assert.Null(ListModel.ViewTotal("inbox", null, "mb1", counts, 50, false));
        Assert.Null(ListModel.ViewTotal("folder:x", null, null, counts, 50, false));
        Assert.Null(ListModel.ViewTotal("inbox", null, null, null, 50, false));
    }

    [Fact]
    public void Neighbours_AfterThenBefore()
    {
        string[] ids = ["a", "b", "c"];
        Assert.Equal(["c", "a"], ListModel.Neighbours(ids, "b"));
        Assert.Equal(["b"], ListModel.Neighbours(ids, "a"));
        Assert.Equal(["b"], ListModel.Neighbours(ids, "c"));
        Assert.Empty(ListModel.Neighbours(ids, "x"));
        Assert.Empty(ListModel.Neighbours(ids, null));
    }

    [Fact]
    public void ReplyBelongsTo_ByDraftElseBySubject()
    {
        Assert.True(ListModel.ReplyBelongsTo("Re: Budget", true, "t1", "t1", "Budget"));
        Assert.False(ListModel.ReplyBelongsTo("Re: Budget", true, "t2", "t1", "Budget"));
        Assert.True(ListModel.ReplyBelongsTo("RE: Fwd: AW: budget ", false, null, "t1", "Budget"));
        Assert.False(ListModel.ReplyBelongsTo("Re: Other", false, null, "t1", "Budget"));
        Assert.False(ListModel.ReplyBelongsTo("Re:", false, null, "t1", ""));
    }

    // ───────────────────────────── fold ──

    private static string Shape(List<ListModel.FoldEntry> f) => string.Join(" ", f.Select(e => e.IsMore ? $"+{e.More}" : e.Index.ToString(System.Globalization.CultureInfo.InvariantCulture)));

    [Fact]
    public void Fold_RunsOfThreeOrMoreReadMessages()
    {
        // Five read messages and the open last one: the first stays, three fold.
        Assert.Equal("0 +4 5", Shape(ListModel.Fold([true, true, true, true, true, false], false)));
        Assert.Equal("0 +2 3", Shape(ListModel.Fold([true, true, true, true], false)));
        // Two in a row stay as they are.
        Assert.Equal("0 1 2", Shape(ListModel.Fold([true, true, false], false)));
        // An unread one in the middle breaks the run.
        Assert.Equal("0 1 2 3 +2 6", Shape(ListModel.Fold([true, true, false, true, true, true, false], false)));
        Assert.Equal("0 +2 3 4", Shape(ListModel.Fold([true, true, true, false, true], false)));
        // The last message never folds, even when collapsed.
        Assert.Equal("0 1 2", Shape(ListModel.Fold([true, true, true], false)));
        Assert.Equal("0 1 2 3 4", Shape(ListModel.Fold([true, true, true, true, false], showAll: true)));
        Assert.Equal("1 earlier message", ListModel.EarlierText(1));
        Assert.Equal("4 earlier messages", ListModel.EarlierText(4));
    }

    // ───────────────────────────── thumbnails ──

    [Theory]
    [InlineData(132, 1, 256)]
    [InlineData(132, 1.5, 256)]
    [InlineData(132, 2, 512)]
    [InlineData(64, 1, 64)]
    [InlineData(60, 1, 64)]
    [InlineData(600, 2, 1024)]
    [InlineData(0, 1, 64)]
    [InlineData(132, double.NaN, 256)]
    [InlineData(132, 0.5, 256)]
    public void ThumbSize_SmallestAllowedThatIsSharp(double px, double scale, int expected)
    {
        Assert.Equal(expected, ListModel.ThumbSize(px, scale));
    }
}
