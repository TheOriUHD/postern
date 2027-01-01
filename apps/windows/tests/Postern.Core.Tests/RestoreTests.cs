using Postern.Core.Commands;
using Postern.Core.Json;
using Postern.Core.Models;

namespace Postern.Core.Tests;

/// <summary>Undo with a Hub that takes commands back ("commandRestore"), and without one.</summary>
public class RestoreTests
{
    private sealed class Ctx(bool restore) : ICommandContext
    {
        public List<ThreadSummary> All { get; } = Fixture.Decode("threads_inbox.json", PosternJsonContext.Default.ThreadPage).Threads;
        private readonly List<Folder> _folders = Fixture.Decode("folders.json", PosternJsonContext.Default.FolderList).Folders;

        public ThreadSummary? Thread(string id) => All.FirstOrDefault(t => t.Id == id);
        public Message? Message(string id) => null;
        public Folder? Folder(string id) => _folders.FirstOrDefault(f => f.Id == id);
        public IEnumerable<Folder> Folders => _folders;
        public bool CanRestore => restore;
    }

    [Fact]
    public void Restore_TakesTheCommandBack()
    {
        var c = new Ctx(true);
        var t = c.All.First(x => x.InInbox);
        var trash = MailCommand.Trash([t.Id]);
        var undo = Assert.Single(CommandLogic.Inverse(trash, c)!);
        Assert.Equal("command.restore", undo.Type);
        Assert.Equal(trash.Id, (string?)undo.ToJson()["commandId"]);

        var moved = CommandLogic.Apply(trash, t, c)!;
        var back = CommandLogic.Apply(undo, moved, c)!;
        Assert.True(back.InInbox);
        Assert.Equal(t.FolderIds, back.FolderIds);
        Assert.Equal(moved.UnreadCount, back.UnreadCount);

        Assert.NotNull(CommandLogic.Inverse(MailCommand.TrashMessages(["msg_1"]), c));
        Assert.Null(CommandLogic.Inverse(MailCommand.DeleteForever([t.Id]), c));
    }

    [Fact]
    public void Restore_OlderHubGetsTheInverseCommands()
    {
        var c = new Ctx(false);
        var t = c.All.First(x => x.InInbox);
        Assert.Equal("thread.moveToInbox", Assert.Single(CommandLogic.Inverse(MailCommand.Archive([t.Id]), c)!).Type);
        Assert.Null(CommandLogic.Inverse(MailCommand.TrashMessages(["msg_1"]), c));
    }

    [Fact]
    public void Restore_ViewIsSentWithMoves()
    {
        var move = MailCommand.MoveToInbox(["thr_1"]) with { View = "trash" };
        Assert.Equal("trash", (string?)move.ToJson()["view"]);
        Assert.Null(MailCommand.MoveToInbox(["thr_1"]).ToJson()["view"]);
    }
}
