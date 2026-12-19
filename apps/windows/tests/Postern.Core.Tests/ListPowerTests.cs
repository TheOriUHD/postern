using System.Globalization;
using System.Text.Json.Nodes;
using Postern.Core.Api;
using Postern.Core.Commands;
using Postern.Core.Json;
using Postern.Core.Models;
using Postern.Core.Settings;
using Postern.Core.State;

namespace Postern.Core.Tests;

/// <summary>Batch 2G: list settings, sorting and filters on the wire, date headers, snooze times, flag colours and due dates, the Outlook keys.</summary>
public class ListPowerTests
{
    private static readonly CultureInfo En = CultureInfo.GetCultureInfo("en-US");

    // ───────────────────────────── settings ──

    [Fact]
    public void Settings_OlderHubWithoutTheNewKeys_GetsTheDefaults()
    {
        var s = ListSettings.From(JsonNode.Parse("""{"theme":"dark","swipeLeft":"trash","density":"compact","shortcuts":"off"}""")!.AsObject());
        Assert.Equal("date", s.SortBy);
        Assert.Equal("desc", s.SortOrder);
        Assert.True(s.DateGroups);
        Assert.Equal(2, s.PreviewLines);
        Assert.Equal(1, s.ShownPreviewLines); // compact: at most one
        Assert.True(s.ShowAvatars);
        Assert.Equal("trash", s.SwipeLeft);
        Assert.Equal("same", s.SwipeLeftLong);
        Assert.Equal("trash", s.LongLeft);
        Assert.Equal("read", s.LongRight);
        Assert.Equal("off", s.Shortcuts);
        Assert.True(s.ConversationView);
        Assert.Equal(SnoozeTimes.Default, s.SnoozeTimes);
        Assert.True(s.DefaultOrder);
        Assert.Equal(new ListSettings(), ListSettings.From(null));
    }

    [Fact]
    public void Settings_WithTheNewKeys_AndUnknownValuesFallBack()
    {
        var s = ListSettings.From(JsonNode.Parse("""
            {"sortBy":"size","sortOrder":"asc","dateGroups":false,"previewLines":0,"showAvatars":false,
             "swipeLeftLong":"trash","swipeRightLong":"snooze","shortcuts":"outlook","conversationView":false,
             "snoozeTimes":{"morning":"07:30","evening":"19:00","weekend":"sun","weekendTime":"10:15"}}
            """)!.AsObject());
        Assert.Equal("size", s.SortBy);
        Assert.Equal("asc", s.SortOrder);
        Assert.False(s.DateGroups);
        Assert.Equal(0, s.PreviewLines);
        Assert.False(s.ShowAvatars);
        Assert.Equal("trash", s.LongLeft);
        Assert.Equal("snooze", s.LongRight);
        Assert.Equal("outlook", s.Shortcuts);
        Assert.False(s.ConversationView);
        Assert.Equal(new SnoozeTimes("07:30", "19:00", "sun", "10:15"), s.SnoozeTimes);

        var odd = ListSettings.From(JsonNode.Parse("""
            {"sortBy":"importance","sortOrder":"up","previewLines":7,"swipeLeftLong":"explode","shortcuts":"yahoo",
             "snoozeTimes":{"morning":"25:00","weekend":"fri","evening":"18:30"}}
            """)!.AsObject());
        Assert.Equal("date", odd.SortBy);
        Assert.Equal("desc", odd.SortOrder);
        Assert.Equal(2, odd.PreviewLines);
        Assert.Equal("same", odd.SwipeLeftLong);
        Assert.Equal("default", odd.Shortcuts);
        Assert.Equal(new SnoozeTimes("08:00", "18:30", "sat", "09:00"), odd.SnoozeTimes);
        Assert.Equal(3, ListSettings.From(JsonNode.Parse("""{"previewLines":3.0}""")!.AsObject()).PreviewLines);
    }

    [Fact]
    public void SnoozeTimes_RoundTrip()
    {
        var t = new SnoozeTimes("06:45", "20:00", "sun", "11:00");
        Assert.Equal(t, SnoozeTimes.From(t.ToJson()));
        Assert.Equal("""{"morning":"06:45","evening":"20:00","weekend":"sun","weekendTime":"11:00"}""", t.ToJson().ToJsonString());
    }

    // ───────────────────────────── the list query ──

    [Fact]
    public void Query_OnlyWithTheCapability_DefaultsLeftOut()
    {
        var q = new ThreadListQuery { View = "inbox" };
        var s = new ListSettings { SortBy = "from", SortOrder = "asc", ConversationView = false };
        var filters = new[] { "vip", "unread", "bogus" };
        Assert.Equal("view=inbox", ListPower.Apply(q, s, filters, hasCapability: false).ToQueryString());
        Assert.Equal("view=inbox&sort=from&order=asc&filter=unread%2Cvip&unit=message", ListPower.Apply(q, s, filters, hasCapability: true).ToQueryString());
        Assert.Equal("view=inbox", ListPower.Apply(q, new ListSettings(), [], true).ToQueryString());
        Assert.Equal("view=trash&order=asc", ListPower.Apply(new ThreadListQuery { View = "trash" }, new ListSettings { SortOrder = "asc" }, [], true).ToQueryString());
    }

    [Fact]
    public void QuickFilters_ParamAndCaption()
    {
        Assert.Null(QuickFilters.Param([]));
        Assert.Equal("unread,flagged,tome", QuickFilters.Param(["tome", "flagged", "unread"]));
        Assert.Equal("Filtered by: Unread, With attachments", QuickFilters.Caption(["attachments", "unread"]));
    }

    [Fact]
    public void Compare_FollowsTheChosenSort()
    {
        ThreadSummary T(string id, string from, string subject, long size, int day) => new()
        {
            Id = id, Subject = subject, Size = size, LastFrom = new Address { Name = from, Email = from.ToLowerInvariant() + "@x.test" },
            LastMessageAt = new DateTimeOffset(2026, 12, day, 9, 0, 0, TimeSpan.Zero),
        };
        var a = T("a", "anna", "Zebra", 10, 1);
        var b = T("b", "Bert", "apple", 500, 2);
        Assert.True(ListPower.Compare(b, a, "date", "desc", En) < 0); // newer first
        Assert.True(ListPower.Compare(a, b, "date", "asc", En) < 0);
        Assert.True(ListPower.Compare(a, b, "from", "asc", En) < 0); // anna before Bert, case ignored
        Assert.True(ListPower.Compare(b, a, "subject", "asc", En) < 0);
        Assert.True(ListPower.Compare(b, a, "size", "desc", En) < 0); // largest first
        Assert.Equal("asc", ListPower.NaturalOrder("from"));
        Assert.Equal("desc", ListPower.NaturalOrder("size"));
        Assert.Equal("Largest first", ListPower.OrderLabel("size", "desc"));
        Assert.Equal("Z to A", ListPower.OrderLabel("subject", "desc"));
        Assert.Equal("Oldest first", ListPower.OrderLabel("date", "asc"));
    }

    // ───────────────────────────── date headers ──

    [Fact]
    public void DateBuckets_FromTodayToOlderYears()
    {
        var now = new DateTime(2026, 12, 17, 15, 0, 0); // a Thursday
        string B(int y, int m, int d, DayOfWeek first = DayOfWeek.Monday) => DateGroups.Bucket(new DateTime(y, m, d, 12, 0, 0), now, first, En).Key;
        Assert.Equal("today", B(2026, 12, 17));
        Assert.Equal("today", B(2026, 12, 18)); // the future counts as today
        Assert.Equal("yesterday", B(2026, 12, 16));
        Assert.Equal("thisWeek", B(2026, 12, 14)); // Monday
        Assert.Equal("lastWeek", B(2026, 12, 13)); // Sunday, a week starting Monday
        Assert.Equal("thisWeek", B(2026, 12, 13, DayOfWeek.Sunday)); // a week starting Sunday
        Assert.Equal("lastWeek", B(2026, 12, 7));
        Assert.Equal("thisMonth", B(2026, 12, 6));
        Assert.Equal("thisMonth", B(2026, 12, 1));
        Assert.Equal("month:2026-11", B(2026, 11, 30));
        Assert.Equal("month:2026-01", B(2026, 1, 3));
        Assert.Equal("year:2025", B(2025, 12, 31));
        Assert.Equal("year:2024", B(2024, 6, 1));
        Assert.Equal("November", DateGroups.Bucket(new DateTime(2026, 11, 30), now, DayOfWeek.Monday, En).Label);
        Assert.Equal("2024", DateGroups.Bucket(new DateTime(2024, 6, 1), now, DayOfWeek.Monday, En).Label);
        Assert.Equal("Earlier This Month", DateGroups.Bucket(new DateTime(2026, 12, 2), now, DayOfWeek.Monday, En).Label);
        // At the start of a month, last week reaches back into the month before.
        var early = new DateTime(2026, 12, 2, 9, 0, 0); // a Wednesday
        Assert.Equal("lastWeek", DateGroups.Bucket(new DateTime(2026, 11, 25), early, DayOfWeek.Monday, En).Key);
        Assert.Equal("month:2026-11", DateGroups.Bucket(new DateTime(2026, 11, 20), early, DayOfWeek.Monday, En).Key);
    }

    [Fact]
    public void DateHeaders_OnlyWhereTheBucketChanges_AlsoAscending()
    {
        var now = new DateTime(2026, 12, 17, 15, 0, 0);
        DateTimeOffset At(int m, int d) => new(new DateTime(2026, m, d, 10, 0, 0));
        var desc = new[] { At(12, 17), At(12, 17), At(12, 16), At(12, 2), At(11, 3), At(11, 1) };
        var h = DateGroups.Headers(desc, now, DayOfWeek.Monday, En);
        Assert.Equal([0, 2, 3, 4], h.Select(x => x.Row));
        Assert.Equal(["today", "yesterday", "thisMonth", "month:2026-11"], h.Select(x => x.Bucket.Key));
        var asc = desc.Reverse().ToArray();
        Assert.Equal(["month:2026-11", "thisMonth", "yesterday", "today"], DateGroups.Headers(asc, now, DayOfWeek.Monday, En).Select(x => x.Bucket.Key));
    }

    [Fact]
    public void Groups_PinnedFirst_ThenDates_OrEverythingElse()
    {
        var now = new DateTime(2026, 12, 17, 15, 0, 0);
        ThreadSummary T(string id, bool pinned, int day) => new() { Id = id, Pinned = pinned, LastMessageAt = new DateTimeOffset(new DateTime(2026, 12, day, 10, 0, 0)) };
        var rows = new[] { T("p", true, 1), T("a", false, 17), T("b", false, 16) };
        var withDates = ListModel.Groups(rows, pinnedSections: true, dateGroups: true, now, DayOfWeek.Monday);
        Assert.Equal([(0, "pinned"), (1, "date:today"), (2, "date:yesterday")], withDates.Select(x => (x.Row, x.Key)));
        var plain = ListModel.Groups(rows, pinnedSections: true, dateGroups: false, now, DayOfWeek.Monday);
        Assert.Equal([(0, "pinned"), (1, "rest")], plain.Select(x => (x.Row, x.Key)));
        Assert.Empty(ListModel.Groups(rows.Skip(1).ToList(), pinnedSections: true, dateGroups: false, now, DayOfWeek.Monday));
        // Outside the inbox, pinned rows are not set apart.
        Assert.Equal([(0, "date:thisMonth"), (1, "date:today"), (2, "date:yesterday")], ListModel.Groups(rows, false, true, now, DayOfWeek.Monday).Select(x => (x.Row, x.Key)));
    }

    // ───────────────────────────── snooze times ──

    [Fact]
    public void SnoozePresets_UseTheSnoozeTimes()
    {
        var now = new DateTime(2026, 12, 15, 10, 0, 0); // a Tuesday
        var times = new SnoozeTimes("07:00", "20:30", "sun", "10:00");
        var p = Presets.Snooze(now, times).ToDictionary(x => x.Id, x => x.Local);
        Assert.Equal(new DateTime(2026, 12, 15, 13, 0, 0), p["laterToday"]);
        Assert.Equal(new DateTime(2026, 12, 15, 20, 30, 0), p["thisEvening"]);
        Assert.Equal(new DateTime(2026, 12, 16, 7, 0, 0), p["tomorrow"]);
        Assert.Equal(new DateTime(2026, 12, 20, 10, 0, 0), p["thisWeekend"]); // Sunday
        Assert.Equal(new DateTime(2026, 12, 21, 7, 0, 0), p["nextWeek"]);
        Assert.Equal(new DateTime(2027, 1, 15, 7, 0, 0), p["nextMonth"]);
    }

    [Fact]
    public void SnoozePresets_DefaultsAsBefore_AndLeaveOutWhatIsPast()
    {
        var thursday = new DateTime(2026, 12, 3, 10, 0, 0);
        Assert.Equal(Presets.Snooze(thursday).Select(x => (x.Id, x.Local)), Presets.Snooze(thursday, SnoozeTimes.Default).Select(x => (x.Id, x.Local)));
        Assert.Equal(new DateTime(2026, 12, 5, 9, 0, 0), Presets.Snooze(thursday).Single(x => x.Id == "thisWeekend").Local);
        // An hour before the evening time, "This evening" goes.
        Assert.DoesNotContain(Presets.Snooze(new DateTime(2026, 12, 3, 17, 30, 0)), x => x.Id == "thisEvening");
        Assert.Contains(Presets.Snooze(new DateTime(2026, 12, 3, 17, 30, 0), new SnoozeTimes(Evening: "21:00")), x => x.Id == "thisEvening");
        // Friday: Saturday is tomorrow, so no "This weekend"; Sunday as the weekend day is two days off.
        var friday = new DateTime(2026, 12, 4, 10, 0, 0);
        Assert.DoesNotContain(Presets.Snooze(friday), x => x.Id == "thisWeekend");
        Assert.Contains(Presets.Snooze(friday, new SnoozeTimes(Weekend: "sun")), x => x.Id == "thisWeekend");
        Assert.DoesNotContain(Presets.Snooze(new DateTime(2026, 12, 5, 10, 0, 0)), x => x.Id == "thisWeekend"); // on the weekend
    }

    // ───────────────────────────── flags ──

    [Fact]
    public void FlagCommand_ColourAndDueOnTheWire()
    {
        var due = new DateTimeOffset(2026, 12, 18, 16, 0, 0, TimeSpan.Zero);
        Assert.Equal("""{"id":"c","type":"thread.flag","threadIds":["t1"],"flagged":true,"color":4,"dueAt":"2026-12-18T16:00:00.000Z"}""",
            (MailCommand.FlagWith(["t1"], 4, true, due) with { Id = "c" }).ToJson().ToJsonString());
        Assert.Equal("""{"id":"c","type":"thread.flag","threadIds":["t1"],"flagged":true,"dueAt":null}""",
            (MailCommand.FlagWith(["t1"], null, true, null) with { Id = "c" }).ToJson().ToJsonString());
        Assert.Equal("""{"id":"c","type":"thread.flag","threadIds":["t1"],"flagged":false}""",
            (MailCommand.Flag(["t1"], false) with { Id = "c" }).ToJson().ToJsonString());
        Assert.Equal("""{"id":"c","type":"view.empty","view":"trash","mailbox":"mb1"}""", (MailCommand.EmptyView("trash", "mb1") with { Id = "c" }).ToJson().ToJsonString());
        Assert.Equal("""{"id":"c","type":"view.empty","view":"spam"}""", (MailCommand.EmptyView("spam") with { Id = "c" }).ToJson().ToJsonString());
        Assert.Equal("""{"id":"c","type":"message.move","messageIds":["m1"],"folderId":"f1"}""", (MailCommand.MoveMessages(["m1"], "f1") with { Id = "c" }).ToJson().ToJsonString());
        Assert.Equal("""{"id":"c","type":"message.spam","messageIds":["m1"],"spam":true}""", (MailCommand.SpamMessages(["m1"], true) with { Id = "c" }).ToJson().ToJsonString());
        Assert.Equal("""{"id":"c","type":"message.archive","messageIds":["m1"]}""", (MailCommand.ArchiveMessages(["m1"]) with { Id = "c" }).ToJson().ToJsonString());
        Assert.Equal("""{"id":"c","type":"message.moveToInbox","messageIds":["m1"]}""", (MailCommand.MessagesToInbox(["m1"]) with { Id = "c" }).ToJson().ToJsonString());
    }

    private sealed class OneThread(ThreadSummary t) : ICommandContext
    {
        public ThreadSummary T = t;
        public ThreadSummary? Thread(string id) => id == T.Id ? T : null;
        public Message? Message(string id) => null;
        public Folder? Folder(string id) => null;
        public IEnumerable<Folder> Folders => [];
    }

    [Fact]
    public void FlagColour_AppliesAndUndoesToWhatItWas()
    {
        var due = new DateTimeOffset(2026, 12, 18, 16, 0, 0, TimeSpan.Zero);
        var ctx = new OneThread(new ThreadSummary { Id = "t1", Flagged = true, FlagColor = 2 });
        var blue = MailCommand.FlagWith(["t1"], 4);
        var after = CommandLogic.Apply(blue, ctx.T, ctx)!;
        Assert.Equal(4, after.FlagColor);
        Assert.True(after.Flagged);
        var undo = CommandLogic.Inverse(blue, ctx)!;
        Assert.Equal(2, Assert.Single(undo).Color);

        var withDue = CommandLogic.Apply(MailCommand.FlagWith(["t1"], null, true, due), after, ctx)!;
        Assert.Equal(due, withDue.FlagDueAt);
        Assert.Equal(4, withDue.FlagColor);
        Assert.Null(CommandLogic.Apply(MailCommand.Flag(["t1"], false), withDue, ctx)!.FlagDueAt);

        // Not flagged before: undo unflags.
        var plain = new OneThread(new ThreadSummary { Id = "t1" });
        var inv = Assert.Single(CommandLogic.Inverse(blue, plain)!);
        Assert.Equal("thread.flag", inv.Type);
        Assert.False(inv.Value);
        // The plain toggle undoes as before.
        Assert.Single(CommandLogic.Inverse(MailCommand.Flag(["t1"], true), plain)!);
    }

    [Fact]
    public void FlagDue_PresetsAndRowLabel()
    {
        var wednesday = new DateTime(2026, 12, 16, 10, 0, 0);
        var p = FlagDue.Presets(wednesday).ToDictionary(x => x.Id, x => x.Local);
        Assert.Equal(new DateTime(2026, 12, 16, 17, 0, 0), p["today"]);
        Assert.Equal(new DateTime(2026, 12, 17, 17, 0, 0), p["tomorrow"]);
        Assert.Equal(new DateTime(2026, 12, 18, 17, 0, 0), p["thisWeek"]);
        Assert.Equal(new DateTime(2026, 12, 25, 17, 0, 0), p["nextWeek"]);
        var evening = FlagDue.Presets(new DateTime(2026, 12, 18, 18, 0, 0)); // Friday evening
        Assert.DoesNotContain(evening, x => x.Id is "today" or "thisWeek");
        Assert.DoesNotContain(FlagDue.Presets(new DateTime(2026, 12, 19, 10, 0, 0)), x => x.Id == "thisWeek"); // Saturday
        Assert.Equal("Due Fri", FlagDue.Label(new DateTimeOffset(new DateTime(2026, 12, 18, 17, 0, 0)), wednesday, En));
        Assert.Equal("Due today", FlagDue.Label(new DateTimeOffset(new DateTime(2026, 12, 16, 17, 0, 0)), wednesday, En));
        Assert.True(FlagDue.Overdue(new DateTimeOffset(wednesday.AddHours(-1)), new DateTimeOffset(wednesday)));
        Assert.Equal("Purple", FlagColors.Name(5));
        Assert.Equal("#ff3b30", FlagColors.HexOf(null));
        Assert.Equal("#8e8e93", FlagColors.HexOf(6));
    }

    [Fact]
    public void ThreadSummary_DecodesTheNewFields()
    {
        var t = System.Text.Json.JsonSerializer.Deserialize("""
            {"id":"t1","subject":"s","flagged":true,"flagColor":3,"flagDueAt":"2026-12-18T16:00:00Z","size":12345,"messageId":"m9",
             "lastMessageAt":"2026-12-17T10:00:00Z","lastFrom":{"email":"a@x.test"}}
            """, PosternJsonContext.Default.ThreadSummary)!;
        Assert.Equal(3, t.FlagColor);
        Assert.Equal(12345, t.Size);
        Assert.Equal("m9", t.RowKey);
        Assert.Equal(new DateTimeOffset(2026, 12, 18, 16, 0, 0, TimeSpan.Zero), t.FlagDueAt);
        Assert.Equal("t1", (t with { MessageId = null }).RowKey);
    }

    // ───────────────────────────── Outlook keys ──

    [Fact]
    public void OutlookSet_MatchesOutlooksKeys()
    {
        var m = new ShortcutMatcher();
        m.SetBindings(null, "outlook");
        var t = DateTimeOffset.UtcNow;
        Assert.Equal("outlook", m.Set);
        Assert.Equal("thread.reply", m.Feed("mod+r", t));
        Assert.Equal("thread.replyAll", m.Feed("mod+shift+r", t));
        Assert.Equal("thread.forward", m.Feed("mod+f", t));
        Assert.Equal("compose.new", m.Feed("mod+n", t));
        Assert.Equal("thread.archive", m.Feed("e", t));
        Assert.Equal("thread.archive", m.Feed("backspace", t));
        Assert.Equal("thread.trash", m.Feed("delete", t));
        Assert.Equal("thread.delete", m.Feed("shift+delete", t));
        Assert.Equal("thread.read", m.Feed("mod+q", t));
        Assert.Equal("thread.unread", m.Feed("mod+u", t));
        Assert.Equal("thread.star", m.Feed("insert", t));
        Assert.Equal("thread.move", m.Feed("mod+shift+v", t));
        Assert.Equal("nav.search", m.Feed("mod+e", t));
        Assert.Equal("nav.search", m.Feed("f3", t));
        Assert.Equal("go.inbox", m.Feed("mod+shift+i", t));
        Assert.Equal("app.undo", m.Feed("mod+z", t));
        Assert.Equal("app.palette", m.Feed("mod+k", t, typing: true));
        // No Gmail single letters, no "g" sequences.
        Assert.Null(m.Feed("r", t));
        Assert.Null(m.Feed("#", t));
        Assert.Null(m.Feed("g", t));
        Assert.Null(m.Feed("s", t));
        // While typing, Delete and Backspace are the field's.
        Assert.Null(m.Feed("delete", t, typing: true));
        Assert.Null(m.Feed("backspace", t, typing: true));
        Assert.Equal("Ctrl+Shift+R", ShortcutModel.Display(m.KeysFor("thread.replyAll")));
        Assert.Equal("Ins", ShortcutModel.Display(m.KeysFor("thread.star")));
    }

    [Fact]
    public void OutlookSet_CustomKeysOnTop_AndConflictsPerSet()
    {
        var custom = new Dictionary<string, string> { ["thread.star"] = "mod+shift+g", ["thread.trash"] = "" };
        var m = new ShortcutMatcher();
        m.SetBindings(custom, "outlook");
        var t = DateTimeOffset.UtcNow;
        Assert.Equal("thread.star", m.Feed("mod+shift+g", t));
        Assert.Null(m.Feed("insert", t));
        Assert.Null(m.Feed("delete", t));
        Assert.Equal("thread.reply", m.Lookup("mod+r"));
        Assert.Null(m.Lookup("r"));
        // "r" is free in the Outlook set, taken in the Gmail one.
        Assert.Null(ShortcutModel.FindConflict("thread.pin", "r", null, "outlook"));
        Assert.Equal("thread.reply", ShortcutModel.FindConflict("thread.pin", "r", null));
        Assert.Equal("thread.reply", ShortcutModel.FindConflict("thread.pin", "mod+r", null, "outlook"));
        Assert.Equal("", ShortcutModel.Resolve(null)["thread.delete"]);
        Assert.Equal("shift+delete", ShortcutModel.Resolve(null, "outlook")["thread.delete"]);
        // "off" is the Gmail set with its single keys off.
        Assert.Equal("default", ShortcutModel.SetOf("off"));
        // No action has the same key twice in a set.
        foreach (var set in new[] { "default", "outlook" })
        {
            var all = ShortcutModel.ResolveAll(null, set).Select(b => b.Keys).ToList();
            Assert.Equal(all.Count, all.Distinct().Count());
        }
    }

    [Fact]
    public void TagDigits()
    {
        Assert.Equal(1, ShortcutModel.TagDigit("1"));
        Assert.Equal(9, ShortcutModel.TagDigit("9"));
        Assert.Null(ShortcutModel.TagDigit("0"));
        Assert.Null(ShortcutModel.TagDigit("mod+1"));
        Assert.Null(ShortcutModel.TagDigit("e"));
    }
}
