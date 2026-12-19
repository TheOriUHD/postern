using System.Text.Json.Nodes;
using Postern.Core.Api;
using Postern.Core.Commands;
using Postern.Core.Json;
using Postern.Core.Models;

namespace Postern.Core.Tests;

/// <summary>Command batches, optimistic application, inverses (undo) and view membership, against the captured fixtures.</summary>
public class CommandTests
{
    private sealed class Ctx : ICommandContext
    {
        public Dictionary<string, ThreadSummary> ThreadMap { get; } = [];
        public Dictionary<string, Message> MessageMap { get; } = [];
        public List<Folder> FolderList { get; } = Fixture.Decode("folders.json", PosternJsonContext.Default.FolderList).Folders;

        public Ctx()
        {
            foreach (var t in Fixture.Decode("threads_inbox.json", PosternJsonContext.Default.ThreadPage).Threads) ThreadMap[t.Id] = t;
            foreach (var m in Fixture.Decode("thread_detail.json", PosternJsonContext.Default.ThreadDetail).Messages) MessageMap[m.Id] = m;
        }

        public ThreadSummary? Thread(string id) => ThreadMap.GetValueOrDefault(id);
        public Message? Message(string id) => MessageMap.GetValueOrDefault(id);
        public Folder? Folder(string id) => FolderList.FirstOrDefault(f => f.Id == id);
        public IEnumerable<Folder> Folders => FolderList;

        public ThreadSummary First => ThreadMap.Values.First(t => t.InInbox);
        public Folder Role(string mailboxId, string role) => FolderList.First(f => f.MailboxId == mailboxId && f.Role == role);
        public Folder Custom(string mailboxId) => FolderList.First(f => f.MailboxId == mailboxId && f.Role == FolderRoles.Custom);
    }

    private sealed class FakeSender : ICommandSender
    {
        public List<List<MailCommand>> Batches { get; } = [];
        public Func<MailCommand, CommandResult>? Answer { get; set; }
        public bool Offline { get; set; }

        public Task<CommandBatchResult> SendAsync(IReadOnlyList<MailCommand> commands, CancellationToken ct)
        {
            if (Offline) throw new PosternApiException(null, "network", "offline");
            Batches.Add([.. commands]);
            return Task.FromResult(new CommandBatchResult
            {
                Results = commands.Select(c => Answer?.Invoke(c) ?? new CommandResult { Id = c.Id, Ok = true }).ToList(),
                Cursor = 400,
            });
        }
    }

    [Fact]
    public void WireForm_MatchesTheProtocol()
    {
        var mark = MailCommand.MarkRead(["thr_1", "thr_2"], true).ToJson();
        Assert.Equal("thread.markRead", (string?)mark["type"]);
        Assert.Equal(2, mark["threadIds"]!.AsArray().Count);
        Assert.True((bool)mark["read"]!);
        Assert.StartsWith("cmd_", (string?)mark["id"]);

        // Clearing a snooze or follow-up sends an explicit null.
        var unsnooze = MailCommand.Snooze(["thr_1"], null).ToJson();
        Assert.True(unsnooze.ContainsKey("until"));
        Assert.Null(unsnooze["until"]);
        var follow = MailCommand.FollowUp(["thr_1"], new DateTimeOffset(2026, 12, 8, 9, 0, 0, TimeSpan.FromHours(1))).ToJson();
        Assert.Equal("2026-12-08T08:00:00.000Z", (string?)follow["at"]);

        Assert.Equal("{\"id\":\"x\",\"type\":\"sender.block\",\"email\":\"a@b.test\",\"blocked\":true}",
            (MailCommand.Block("a@b.test", true) with { Id = "x" }).ToJson().ToJsonString());
        Assert.Equal("{\"id\":\"x\",\"type\":\"thread.tag\",\"threadIds\":[\"t\"],\"tagId\":\"tag_1\",\"add\":false}",
            (MailCommand.Tag(["t"], "tag_1", false) with { Id = "x" }).ToJson().ToJsonString());
        Assert.Equal("{\"id\":\"x\",\"type\":\"invite.respond\",\"messageId\":\"m\",\"response\":\"accepted\"}",
            (MailCommand.RespondToInvite("m", "accepted") with { Id = "x" }).ToJson().ToJsonString());
    }

    [Fact]
    public void Archive_AppliesAndUndoesBackToTheInbox()
    {
        var c = new Ctx();
        var t = c.First;
        var mb = t.MailboxIds[0];
        var cmd = MailCommand.Archive([t.Id]);
        var after = CommandLogic.Apply(cmd, t, c)!;
        Assert.False(after.InInbox);
        Assert.Contains(c.Role(mb, FolderRoles.Archive).Id, after.FolderIds);
        Assert.DoesNotContain(c.Role(mb, FolderRoles.Inbox).Id, after.FolderIds);

        var inv = CommandLogic.Inverse(cmd, c)!;
        var back = Assert.Single(inv);
        Assert.Equal("thread.moveToInbox", back.Type);
        Assert.Equal([t.Id], back.ThreadIds);

        var q = new ThreadListQuery { View = "inbox" };
        Assert.True(ViewMembership.Matches(t, q, c, null, DateTimeOffset.UtcNow));
        Assert.False(ViewMembership.Matches(after, q, c, null, DateTimeOffset.UtcNow));
        Assert.True(ViewMembership.Matches(after, new ThreadListQuery { View = "archive" }, c, null, DateTimeOffset.UtcNow));
    }

    [Fact]
    public void Trash_FromACustomFolder_UndoesIntoThatFolder()
    {
        var c = new Ctx();
        var t0 = c.First;
        var mb = t0.MailboxIds[0];
        var custom = c.Custom(mb);
        var t = t0 with { InInbox = false, FolderIds = [custom.Id] };
        c.ThreadMap[t.Id] = t;
        var cmd = MailCommand.Trash([t.Id]);
        Assert.Equal([c.Role(mb, FolderRoles.Trash).Id], CommandLogic.Apply(cmd, t, c)!.FolderIds);
        var inv = Assert.Single(CommandLogic.Inverse(cmd, c)!);
        Assert.Equal("thread.move", inv.Type);
        Assert.Equal(custom.Id, inv.FolderId);
    }

    [Fact]
    public void Inverses_OnlyTouchWhatChanged()
    {
        var c = new Ctx();
        var threads = c.ThreadMap.Values.Take(3).ToList();
        c.ThreadMap[threads[0].Id] = threads[0] with { UnreadCount = 0, Flagged = true, SnoozedUntil = null };
        c.ThreadMap[threads[1].Id] = threads[1] with { UnreadCount = 2, Flagged = false };
        c.ThreadMap[threads[2].Id] = threads[2] with { UnreadCount = 1, Flagged = false };
        var ids = threads.Select(t => t.Id).ToList();

        var read = Assert.Single(CommandLogic.Inverse(MailCommand.MarkRead(ids, true), c)!);
        Assert.False(read.Value);
        Assert.Equal(ids.Skip(1), read.ThreadIds);

        var flag = Assert.Single(CommandLogic.Inverse(MailCommand.Flag(ids, true), c)!);
        Assert.Equal(ids.Skip(1), flag.ThreadIds);

        // Already all as asked: nothing to undo.
        Assert.Empty(CommandLogic.Inverse(MailCommand.Flag([ids[0]], true), c)!);

        // Snooze restores each thread's previous time, grouped.
        var until = DateTimeOffset.UtcNow.AddDays(1);
        c.ThreadMap[ids[2]] = c.ThreadMap[ids[2]] with { SnoozedUntil = until.AddHours(-5) };
        var snooze = CommandLogic.Inverse(MailCommand.Snooze(ids, until), c)!;
        Assert.Equal(2, snooze.Count);
        Assert.Contains(snooze, s => s.When is null && s.ThreadIds.SequenceEqual(ids.Take(2)));
        Assert.Contains(snooze, s => s.When == until.AddHours(-5) && s.ThreadIds.SequenceEqual([ids[2]]));

        // Delete forever and unsubscribe cannot be undone.
        Assert.Null(CommandLogic.Inverse(MailCommand.DeleteForever(ids), c));
        Assert.Null(CommandLogic.Inverse(MailCommand.Unsubscribe(ids[0]), c));
    }

    [Fact]
    public void MessageMarkRead_InverseUsesSeen()
    {
        var c = new Ctx();
        var m = c.MessageMap.Values.First();
        var cmd = MailCommand.MarkMessagesRead([m.Id], !m.Seen);
        var inv = Assert.Single(CommandLogic.Inverse(cmd, c)!);
        Assert.Equal(m.Seen, inv.Value);
        Assert.Empty(CommandLogic.Inverse(MailCommand.MarkMessagesRead([m.Id], m.Seen), c)!);
    }

    [Fact]
    public async Task Runner_SendsOneBatchPerAction_AndUndoesNewestFirst()
    {
        var c = new Ctx();
        var t = c.First;
        var sender = new FakeSender();
        var runner = new CommandRunner(sender, () => c);
        var applied = new List<string>();
        runner.Applied += cmds => applied.AddRange(cmds.Select(x => x.Type));

        // Mute takes the conversation out of the inbox too: one action, two commands.
        var (undo, result) = await runner.RunAsync("Muted", [MailCommand.Mute([t.Id], true), MailCommand.Archive([t.Id])]);
        Assert.NotNull(undo);
        Assert.Equal(400, result!.Cursor);
        Assert.Single(sender.Batches);
        Assert.Equal(["thread.mute", "thread.archive"], sender.Batches[0].Select(x => x.Type));
        Assert.Equal(1, runner.UndoDepth);

        Assert.True(await runner.UndoAsync());
        Assert.Equal(2, sender.Batches.Count);
        // Inverses in reverse order: back to the inbox, then unmute.
        Assert.Equal(["thread.moveToInbox", "thread.mute"], sender.Batches[1].Select(x => x.Type));
        Assert.False(sender.Batches[1][1].Value);
        Assert.Equal(0, runner.UndoDepth);
        // The undo button and Z must not undo twice.
        Assert.False(await runner.UndoAsync(undo));
        Assert.Equal(["thread.mute", "thread.archive", "thread.moveToInbox", "thread.mute"], applied);
    }

    [Fact]
    public async Task Runner_Rejected_ReportsAndDropsTheUndo()
    {
        var c = new Ctx();
        var t = c.First;
        var sender = new FakeSender { Answer = cmd => new CommandResult { Id = cmd.Id, Ok = false, Error = new ApiError { Code = "not_found", Message = "That conversation is gone." } } };
        var runner = new CommandRunner(sender, () => c);
        string? failure = null;
        runner.Failed += (_, msg) => failure = msg;
        var (undo, result) = await runner.RunAsync("Archived", [MailCommand.Archive([t.Id])]);
        Assert.Null(undo);
        Assert.Null(result);
        Assert.Equal("That conversation is gone.", failure);
        Assert.Equal(0, runner.UndoDepth);

        sender.Answer = null;
        sender.Offline = true;
        failure = null;
        (undo, _) = await runner.RunAsync("Archived", [MailCommand.Archive([t.Id])]);
        Assert.Null(undo);
        Assert.Equal("offline", failure);
    }

    [Fact]
    public async Task Runner_CustomUndo_ForScreeningOut()
    {
        var runner = new CommandRunner(new FakeSender(), () => new Ctx());
        var undone = 0;
        var e = runner.PushCustom("Screened out", () => { undone++; return Task.CompletedTask; });
        Assert.Same(e, runner.Peek());
        Assert.True(await runner.UndoAsync());
        Assert.False(await runner.UndoAsync(e));
        Assert.Equal(1, undone);
    }

    [Fact]
    public void ViewMembership_FollowsTheWebRules()
    {
        var c = new Ctx();
        var t = c.First;
        var now = DateTimeOffset.UtcNow;
        Assert.False(ViewMembership.Matches(t with { SnoozedUntil = now.AddHours(1) }, new ThreadListQuery { View = "inbox" }, c, null, now));
        Assert.True(ViewMembership.Matches(t with { SnoozedUntil = now.AddHours(1) }, new ThreadListQuery { View = "snoozed" }, c, null, now));
        Assert.True(ViewMembership.Matches(t with { Flagged = true }, new ThreadListQuery { View = "starred" }, c, null, now));
        Assert.False(ViewMembership.Matches(t, new ThreadListQuery { View = "inbox", Mailbox = "mbx_other" }, c, null, now));
        Assert.Null(ViewMembership.Matches(t, new ThreadListQuery { View = "search", Q = "x" }, c, null, now));
        Assert.Null(ViewMembership.Matches(t, new ThreadListQuery { View = "inbox", Space = "spc_1" }, c, null, now));
        Assert.False(ViewMembership.Matches(t, new ThreadListQuery { View = "inbox", Space = "spc_1" }, c, ["mbx_other"], now));
    }
}

public class ShortcutMatcherTests
{
    [Fact]
    public void Defaults_SequencesAndTheOffSwitch()
    {
        var m = new ShortcutMatcher();
        var t = DateTimeOffset.UtcNow;
        Assert.Equal("thread.archive", m.Feed("e", t));
        Assert.Equal("thread.trash", m.Feed("#", t));
        Assert.Equal("thread.read", m.Feed("shift+i", t));
        Assert.Equal("app.undo", m.Feed("mod+z", t));
        Assert.Equal("", m.Feed("g", t));
        Assert.Equal("go.inbox", m.Feed("i", t.AddMilliseconds(300)));
        // Too slow: the second key counts alone.
        Assert.Equal("", m.Feed("g", t));
        Assert.Null(m.Feed("i", t.AddSeconds(2)));
        // Typing in a field: only global shortcuts.
        Assert.Null(m.Feed("e", t, typing: true));
        Assert.Equal("app.palette", m.Feed("mod+k", t, typing: true));
        m.SingleKeysOff = true;
        Assert.Null(m.Feed("e", t));
        Assert.Equal("app.undo", m.Feed("mod+z", t));
    }

    [Fact]
    public void CustomBindings_ReplaceTheDefault()
    {
        var m = new ShortcutMatcher();
        m.SetBindings(new Dictionary<string, string> { ["thread.archive"] = "y", ["thread.trash"] = "" });
        var t = DateTimeOffset.UtcNow;
        Assert.Equal("thread.archive", m.Feed("y", t));
        Assert.Null(m.Feed("e", t));
        Assert.Null(m.Feed("#", t));
        Assert.Equal("y", m.KeysFor("thread.archive"));
    }
    [Fact]
    public void PresetHints_DropTheDayTheLabelAlreadySays()
    {
        var c = System.Globalization.CultureInfo.InvariantCulture;
        var now = new DateTime(2026, 12, 3, 10, 0, 0); // a Thursday
        var hints = Presets.Snooze(now).ToDictionary(p => p.Id, p => Presets.Hint(p, now, c));
        Assert.Equal("13:00", hints["laterToday"]);
        Assert.Equal("18:00", hints["thisEvening"]);
        Assert.Equal("08:00", hints["tomorrow"]);
        Assert.Equal("Sat 09:00", hints["thisWeekend"]);
        Assert.Equal("Mon 08:00", hints["nextWeek"]);
        var later = Presets.SendLater(now).ToDictionary(p => p.Id, p => Presets.Hint(p, now, c));
        Assert.Equal("08:00", later["tomorrowMorning"]);
        Assert.Equal("18:00", later["evening"]);
    }
}

public class MarkAllReadPlanTests
{
    private static Folder Inbox(string id, string mb) => new() { Id = id, MailboxId = mb, Role = FolderRoles.Inbox, Name = "Inbox", Path = "INBOX", Selectable = true };

    [Fact]
    public void FolderUsesTheFolderCommand()
    {
        var c = MailCommand.MarkAllRead("folder:f1", null, null, null, false, [], null)!;
        Assert.Equal("folder.markAllRead", Assert.Single(c).Type);
    }

    [Fact]
    public void OtherListsSendTheViewCommandWithTheListQuery()
    {
        var c = Assert.Single(MailCommand.MarkAllRead("inbox", "people", null, "mb_1", true, [], null)!);
        var json = c.ToJson().ToJsonString();
        Assert.Contains("\"type\":\"view.markAllRead\"", json);
        Assert.Contains("\"view\":\"inbox\"", json);
        Assert.Contains("\"split\":\"people\"", json);
        Assert.Contains("\"mailbox\":\"mb_1\"", json);
        Assert.DoesNotContain("threadIds", (c with { ThreadIds = ["t1"] }).ToJson().ToJsonString());
    }

    [Fact]
    public void OlderHubReadsTheInboxFolderByFolder()
    {
        var folders = new[] { Inbox("fa", "a"), Inbox("fb", "b") };
        Assert.Equal(["fa", "fb"], MailCommand.MarkAllRead("inbox", null, null, null, false, folders, null)!.Select(c => c.FolderId));
        Assert.Equal(["fb"], MailCommand.MarkAllRead("inbox", null, "s", null, false, folders, ["b"])!.Select(c => c.FolderId));
        Assert.Null(MailCommand.MarkAllRead("starred", null, null, null, false, folders, null));
        foreach (var v in new[] { "search", "sent", "drafts", "scheduled" }) Assert.Null(MailCommand.MarkAllRead(v, null, null, null, true, folders, null));
    }

    [Fact]
    public void FolderUnreadCountRule()
    {
        Assert.True(FolderRoles.ShowsUnread(FolderRoles.Starred));
        Assert.False(FolderRoles.ShowsUnread(FolderRoles.Archive));
        Assert.False(FolderRoles.ShowsUnread(FolderRoles.Sent));
    }
}
