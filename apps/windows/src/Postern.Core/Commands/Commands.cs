using System.Text.Json.Nodes;
using Postern.Core.Models;

using System.Text.Json;
namespace Postern.Core.Commands;

/// <summary>
/// One mail command, as in packages/protocol's <c>Command</c> union (POST /api/v1/commands).
/// Only the fields of its type are written; <c>until</c>/<c>at</c> are written even when null
/// (null means "clear").
/// </summary>
public sealed record MailCommand
{
    public string Id { get; init; } = NewId();
    public required string Type { get; init; }
    public IReadOnlyList<string> ThreadIds { get; init; } = [];
    public IReadOnlyList<string> MessageIds { get; init; } = [];
    public string? ThreadId { get; init; }
    public string? MessageId { get; init; }
    public bool? Value { get; init; }
    public string? FolderId { get; init; }
    public string? TagId { get; init; }
    public DateTimeOffset? When { get; init; }
    public string? Email { get; init; }
    public string? Decision { get; init; }
    public string? Response { get; init; }
    /// <summary>thread.flag: the flag colour 0–6 (null: unchanged).</summary>
    public int? Color { get; init; }
    /// <summary>thread.flag: the due date when <see cref="SetsDue"/> (null: clear it).</summary>
    public DateTimeOffset? DueAt { get; init; }
    /// <summary>thread.flag: dueAt is sent (a date or null); otherwise the due date stays as it is.</summary>
    public bool SetsDue { get; init; }
    /// <summary>view.markAllRead: the list as in GET /threads; view.empty: "trash" | "spam".</summary>
    public string? View { get; init; }
    public string? Split { get; init; }
    public string? Space { get; init; }
    /// <summary>view.empty: only this mailbox's Trash or Spam.</summary>
    public string? Mailbox { get; init; }
    /// <summary>invite.respond / invite.propose: a note to the organizer.</summary>
    public string? Comment { get; init; }
    /// <summary>invite.respond: false records the answer without telling the organizer.</summary>
    public bool? SendResponse { get; init; }
    /// <summary>invite.propose: the new time.</summary>
    public DateTimeOffset? Start { get; init; }
    public DateTimeOffset? End { get; init; }

    /// <summary>command.restore: the command to take back.</summary>
    public string? CommandId { get; init; }
    /// <summary>command.restore: the conversations as they were, shown while it is on its way (never sent).</summary>
    public IReadOnlyDictionary<string, ThreadSummary>? Before { get; init; }

    /// <summary>Takes a command back (capability "commandRestore"); <paramref name="read"/>: it changed the read state.</summary>
    public static MailCommand Restore(string commandId, IReadOnlyList<ThreadSummary> before, bool read = false) => new()
    {
        Type = "command.restore", CommandId = commandId, Value = read,
        ThreadIds = before.Select(t => t.Id).ToList(), Before = before.ToDictionary(t => t.Id),
    };

    /// <summary>Commands the Hub can take back exactly.</summary>
    public bool IsRestorable => Type switch
    {
        "thread.archive" or "thread.moveToInbox" or "thread.trash" or "thread.spam" or "thread.reportPhishing" or "thread.move"
            or "thread.markRead" or "message.archive" or "message.moveToInbox" or "message.trash" or "message.spam"
            or "message.move" or "message.markRead" => true,
        "thread.mute" => Value == true, // muting archives
        _ => false,
    };

    public static string NewId() => "cmd_" + Guid.NewGuid().ToString("N");

    public static MailCommand MarkRead(IReadOnlyList<string> t, bool read) => new() { Type = "thread.markRead", ThreadIds = t, Value = read };
    public static MailCommand Flag(IReadOnlyList<string> t, bool flagged) => new() { Type = "thread.flag", ThreadIds = t, Value = flagged };
    /// <summary>Flags with a colour and/or due date (capability "listPower"); <paramref name="setDue"/> sends dueAt (null clears it).</summary>
    public static MailCommand FlagWith(IReadOnlyList<string> t, int? color, bool setDue = false, DateTimeOffset? dueAt = null) =>
        new() { Type = "thread.flag", ThreadIds = t, Value = true, Color = color, SetsDue = setDue, DueAt = setDue ? dueAt : null };
    /// <summary>Colours conversations in the mail list (capability "threadColor"); null takes the colour off.</summary>
    public static MailCommand SetColor(IReadOnlyList<string> t, int? color) => new() { Type = "thread.color", ThreadIds = t, Color = color };
    /// <summary>"This is safe" ("scamCheck"): takes the risk off the conversations; safe: false brings it back.</summary>
    public static MailCommand MarkSafe(IReadOnlyList<string> t, bool safe) => new() { Type = "thread.markSafe", ThreadIds = t, Value = safe };
    /// <summary>For the undo of <see cref="MarkSafe"/> on screen: each conversation's risk before (never sent).</summary>
    public IReadOnlyDictionary<string, string>? Risks { get; init; }
    public static MailCommand Archive(IReadOnlyList<string> t) => new() { Type = "thread.archive", ThreadIds = t };
    public static MailCommand MoveToInbox(IReadOnlyList<string> t) => new() { Type = "thread.moveToInbox", ThreadIds = t };
    public static MailCommand Trash(IReadOnlyList<string> t) => new() { Type = "thread.trash", ThreadIds = t };
    public static MailCommand Spam(IReadOnlyList<string> t, bool spam) => new() { Type = "thread.spam", ThreadIds = t, Value = spam };
    public static MailCommand DeleteForever(IReadOnlyList<string> t) => new() { Type = "thread.delete", ThreadIds = t };
    public static MailCommand Move(IReadOnlyList<string> t, string folderId) => new() { Type = "thread.move", ThreadIds = t, FolderId = folderId };
    public static MailCommand Tag(IReadOnlyList<string> t, string tagId, bool add) => new() { Type = "thread.tag", ThreadIds = t, TagId = tagId, Value = add };
    public static MailCommand Snooze(IReadOnlyList<string> t, DateTimeOffset? until) => new() { Type = "thread.snooze", ThreadIds = t, When = until };
    public static MailCommand Pin(IReadOnlyList<string> t, bool pinned) => new() { Type = "thread.pin", ThreadIds = t, Value = pinned };
    public static MailCommand Mute(IReadOnlyList<string> t, bool muted) => new() { Type = "thread.mute", ThreadIds = t, Value = muted };
    /// <summary>"Notify me about replies" on or off (a control command like mute).</summary>
    public static MailCommand NotifyReplies(IReadOnlyList<string> t, bool on) => new() { Type = "thread.notifyReplies", ThreadIds = t, Value = on };
    /// <summary>Moves to spam and reports (Microsoft: Graph reportMessage; elsewhere forwarded to phishingReportAddress when set).</summary>
    public static MailCommand ReportPhishing(IReadOnlyList<string> t) => new() { Type = "thread.reportPhishing", ThreadIds = t };
    public static MailCommand FollowUp(IReadOnlyList<string> t, DateTimeOffset? at) => new() { Type = "thread.followUp", ThreadIds = t, When = at };
    public static MailCommand Unsubscribe(string threadId) => new() { Type = "thread.unsubscribe", ThreadId = threadId };
    /// <summary>The undo of a "mark all as read": what the Hub answers it read, unread again
    /// (in pieces, since it can be thousands of messages).</summary>
    public static IReadOnlyList<MailCommand> UnreadAgain(CommandBatchResult? result)
    {
        var ids = new List<string>();
        foreach (var r in result?.Results ?? [])
        {
            if (!r.Ok || r.Data is not { ValueKind: JsonValueKind.Object } data) continue;
            if (!data.TryGetProperty("messageIds", out var list) || list.ValueKind != JsonValueKind.Array) continue;
            ids.AddRange(list.EnumerateArray().Select(e => e.GetString()).OfType<string>());
        }
        return ids.Chunk(500).Select(c => MarkMessagesRead(c, false)).ToList();
    }

    public static MailCommand MarkMessagesRead(IReadOnlyList<string> m, bool read) => new() { Type = "message.markRead", MessageIds = m, Value = read };
    public static MailCommand FlagMessages(IReadOnlyList<string> m, bool flagged) => new() { Type = "message.flag", MessageIds = m, Value = flagged };
    public static MailCommand TrashMessages(IReadOnlyList<string> m) => new() { Type = "message.trash", MessageIds = m };
    public static MailCommand ArchiveMessages(IReadOnlyList<string> m) => new() { Type = "message.archive", MessageIds = m };
    public static MailCommand MessagesToInbox(IReadOnlyList<string> m) => new() { Type = "message.moveToInbox", MessageIds = m };
    public static MailCommand MoveMessages(IReadOnlyList<string> m, string folderId) => new() { Type = "message.move", MessageIds = m, FolderId = folderId };
    public static MailCommand SpamMessages(IReadOnlyList<string> m, bool spam) => new() { Type = "message.spam", MessageIds = m, Value = spam };
    /// <summary>Permanently deletes everything in Trash or Spam (of one mailbox, or of all). Not undoable; data {count}.</summary>
    public static MailCommand EmptyView(string view, string? mailbox = null) => new() { Type = "view.empty", View = view, Mailbox = mailbox };
    public static MailCommand MarkFolderRead(string folderId) => new() { Type = "folder.markAllRead", FolderId = folderId };
    /// <summary>Every unread message of a list (capability "viewMarkAllRead").</summary>
    public static MailCommand MarkViewRead(string view, string? split = null, string? space = null, string? mailbox = null) =>
        new() { Type = "view.markAllRead", View = view, Split = split, Space = space, Mailbox = mailbox };

    /// <summary>
    /// "Mark all as read" for a list (web listModel.ts markAllReadPlan): a folder is one folder
    /// command (every Hub knows it); any other list, the unified Inbox included, is one view command
    /// where the Hub lists "viewMarkAllRead", and an older Hub reads the Inbox folder by folder.
    /// Null where it isn't offered (search, Sent, Drafts, Scheduled).
    /// </summary>
    public static IReadOnlyList<MailCommand>? MarkAllRead(string view, string? split, string? space, string? mailbox, bool viewCommand,
        IEnumerable<Folder> inboxFolders, IReadOnlyCollection<string>? spaceMailboxIds)
    {
        if (view.StartsWith("folder:", StringComparison.Ordinal)) return [MarkFolderRead(view[7..])];
        if (view is "search" or "sent" or "drafts" or "scheduled") return null;
        if (viewCommand) return [MarkViewRead(view, split, space, mailbox)];
        if (view != "inbox" || split is not null) return null;
        var only = mailbox?.Split(',').ToHashSet();
        var ids = inboxFolders.Where(f => (only is null || only.Contains(f.MailboxId)) && (spaceMailboxIds is null || spaceMailboxIds.Contains(f.MailboxId)))
            .Select(f => MarkFolderRead(f.Id)).ToList();
        return ids.Count == 0 ? null : ids;
    }
    public static MailCommand Vip(string email, bool vip) => new() { Type = "sender.vip", Email = email, Value = vip };
    public static MailCommand Block(string email, bool blocked) => new() { Type = "sender.block", Email = email, Value = blocked };
    public static MailCommand AllowImages(string email, bool allow) => new() { Type = "sender.allowImages", Email = email, Value = allow };
    public static MailCommand Screen(string email, string decision) => new() { Type = "sender.screen", Email = email, Decision = decision };
    public static MailCommand RespondToInvite(string messageId, string response, string? comment = null, bool sendResponse = true) =>
        new() { Type = "invite.respond", MessageId = messageId, Response = response, Comment = string.IsNullOrWhiteSpace(comment) ? null : comment.Trim(), SendResponse = sendResponse ? null : false };
    /// <summary>Propose a new time; the answer is "tentative" unless <paramref name="response"/> says "declined".</summary>
    public static MailCommand ProposeInviteTime(string messageId, DateTimeOffset start, DateTimeOffset end, string? comment = null, string? response = null) =>
        new() { Type = "invite.propose", MessageId = messageId, Start = start, End = end, Comment = string.IsNullOrWhiteSpace(comment) ? null : comment.Trim(), Response = response };
    /// <summary>A canceled invite: take the event out of the mailbox's calendar.</summary>
    public static MailCommand RemoveInviteEvent(string messageId) => new() { Type = "invite.removeEvent", MessageId = messageId };

    /// <summary>The wire form, field names as in packages/protocol.</summary>
    public JsonObject ToJson()
    {
        var o = new JsonObject { ["id"] = Id, ["type"] = Type };
        static JsonArray Arr(IEnumerable<string> xs) => new(xs.Select(x => (JsonNode)JsonValue.Create(x)!).ToArray());
        static JsonNode? Date(DateTimeOffset? d) => d is { } v ? JsonValue.Create(v.ToUniversalTime().ToString("yyyy-MM-dd'T'HH:mm:ss.fff'Z'", System.Globalization.CultureInfo.InvariantCulture)) : null;
        switch (Type)
        {
            case "thread.markRead": o["threadIds"] = Arr(ThreadIds); o["read"] = Value ?? true; break;
            case "thread.flag":
                o["threadIds"] = Arr(ThreadIds);
                o["flagged"] = Value ?? true;
                if (Color is { } col) o["color"] = col;
                if (SetsDue) o["dueAt"] = Date(DueAt);
                break;
            case "thread.color": o["threadIds"] = Arr(ThreadIds); o["color"] = Color; break;
            case "thread.markSafe": o["threadIds"] = Arr(ThreadIds); o["safe"] = Value ?? true; break;
            case "thread.archive" or "thread.trash" or "thread.delete": o["threadIds"] = Arr(ThreadIds); break;
            case "thread.moveToInbox":
                o["threadIds"] = Arr(ThreadIds);
                if (View is not null) o["view"] = View;
                break;
            case "thread.spam": o["threadIds"] = Arr(ThreadIds); o["spam"] = Value ?? true; break;
            case "thread.move":
                o["threadIds"] = Arr(ThreadIds);
                o["folderId"] = FolderId;
                if (View is not null) o["view"] = View;
                break;
            case "command.restore": o["commandId"] = CommandId; break;
            case "thread.tag": o["threadIds"] = Arr(ThreadIds); o["tagId"] = TagId; o["add"] = Value ?? true; break;
            case "thread.snooze": o["threadIds"] = Arr(ThreadIds); o["until"] = Date(When); break;
            case "thread.pin": o["threadIds"] = Arr(ThreadIds); o["pinned"] = Value ?? true; break;
            case "thread.mute": o["threadIds"] = Arr(ThreadIds); o["muted"] = Value ?? true; break;
            case "thread.notifyReplies": o["threadIds"] = Arr(ThreadIds); o["notifyReplies"] = Value ?? true; break;
            case "thread.reportPhishing": o["threadIds"] = Arr(ThreadIds); break;
            case "thread.followUp": o["threadIds"] = Arr(ThreadIds); o["at"] = Date(When); break;
            case "thread.unsubscribe": o["threadId"] = ThreadId; break;
            case "message.markRead": o["messageIds"] = Arr(MessageIds); o["read"] = Value ?? true; break;
            case "message.flag": o["messageIds"] = Arr(MessageIds); o["flagged"] = Value ?? true; break;
            case "message.trash" or "message.archive" or "message.moveToInbox": o["messageIds"] = Arr(MessageIds); break;
            case "message.move": o["messageIds"] = Arr(MessageIds); o["folderId"] = FolderId; break;
            case "message.spam": o["messageIds"] = Arr(MessageIds); o["spam"] = Value ?? true; break;
            case "view.empty":
                o["view"] = View;
                if (!string.IsNullOrEmpty(Mailbox)) o["mailbox"] = Mailbox;
                break;
            case "folder.markAllRead": o["folderId"] = FolderId; break;
            case "view.markAllRead":
                o["view"] = View;
                if (Split is not null) o["split"] = Split;
                if (Space is not null) o["space"] = Space;
                if (Mailbox is not null) o["mailbox"] = Mailbox;
                break;
            case "sender.vip": o["email"] = Email; o["vip"] = Value ?? true; break;
            case "sender.block": o["email"] = Email; o["blocked"] = Value ?? true; break;
            case "sender.allowImages": o["email"] = Email; o["allow"] = Value ?? true; break;
            case "sender.screen": o["email"] = Email; o["decision"] = Decision; break;
            case "invite.respond":
                o["messageId"] = MessageId;
                o["response"] = Response;
                if (Comment is not null) o["comment"] = Comment;
                if (SendResponse is false) o["sendResponse"] = false;
                break;
            case "invite.propose":
                o["messageId"] = MessageId;
                o["start"] = Date(Start);
                o["end"] = Date(End);
                if (Comment is not null) o["comment"] = Comment;
                if (Response is not null) o["response"] = Response;
                break;
            case "invite.removeEvent": o["messageId"] = MessageId; break;
            default: throw new ArgumentException("unknown command type " + Type);
        }
        return o;
    }
}

/// <summary>What the client knows about the entities a command touches, for the optimistic update and the undo.</summary>
public interface ICommandContext
{
    ThreadSummary? Thread(string id);
    Message? Message(string id);
    Folder? Folder(string id);
    IEnumerable<Folder> Folders { get; }
    /// <summary>The Hub takes commands back itself (capability "commandRestore").</summary>
    bool CanRestore => false;
}

/// <summary>Optimistic application and inverses, ported from packages/core/src/outbox.ts (overlayFor, inverseOf).</summary>
public static class CommandLogic
{
    private static string? RoleOf(ICommandContext c, string folderId) => c.Folder(folderId)?.Role;

    private static List<string> WithoutRoles(ICommandContext c, IEnumerable<string> folderIds, params string[] roles) =>
        folderIds.Where(id => RoleOf(c, id) is not { } r || !roles.Contains(r)).ToList();

    private static List<string> FoldersByRole(ICommandContext c, IEnumerable<string> mailboxIds, string role) =>
        c.Folders.Where(f => f.Role == role && mailboxIds.Contains(f.MailboxId)).Select(f => f.Id).ToList();

    private static List<string> Uniq(IEnumerable<string> xs) => xs.Distinct().ToList();

    /// <summary>The thread as it looks after the command (null: deleted). Unchanged when the command does not touch it.</summary>
    public static ThreadSummary? Apply(MailCommand cmd, ThreadSummary t, ICommandContext c)
    {
        if (!cmd.ThreadIds.Contains(t.Id)) return t;
        return cmd.Type switch
        {
            "command.restore" => cmd.Before?.GetValueOrDefault(t.Id) is { } was
                ? t with { InInbox = was.InInbox, FolderIds = was.FolderIds, Pinned = was.Pinned, Screened = was.Screened, UnreadCount = cmd.Value == true ? was.UnreadCount : t.UnreadCount }
                : t,
            "thread.markRead" => t with { UnreadCount = cmd.Value == true ? 0 : Math.Max(1, t.UnreadCount) },
            "thread.flag" => cmd.Value != true
                ? t with { Flagged = false, FlagColor = null, FlagDueAt = null }
                : t with { Flagged = true, FlagColor = cmd.Color ?? t.FlagColor, FlagDueAt = cmd.SetsDue ? cmd.DueAt : t.FlagDueAt },
            "thread.color" => t with { Color = cmd.Color },
            "thread.markSafe" => t with { Risk = cmd.Value != false ? null : cmd.Risks?.GetValueOrDefault(t.Id) ?? t.Risk },
            "thread.archive" => t with { InInbox = false, FolderIds = Uniq(WithoutRoles(c, t.FolderIds, FolderRoles.Inbox).Concat(FoldersByRole(c, t.MailboxIds, FolderRoles.Archive))) },
            "thread.moveToInbox" => t with { InInbox = true, Screened = false, FolderIds = Uniq(WithoutRoles(c, t.FolderIds, FolderRoles.Trash, FolderRoles.Spam, FolderRoles.Archive).Concat(FoldersByRole(c, t.MailboxIds, FolderRoles.Inbox))) },
            "thread.trash" => t with { InInbox = false, Pinned = false, FolderIds = FoldersByRole(c, t.MailboxIds, FolderRoles.Trash) },
            "thread.spam" => cmd.Value == true
                ? t with { InInbox = false, Pinned = false, FolderIds = FoldersByRole(c, t.MailboxIds, FolderRoles.Spam) }
                : t with { InInbox = true, FolderIds = Uniq(WithoutRoles(c, t.FolderIds, FolderRoles.Spam).Concat(FoldersByRole(c, t.MailboxIds, FolderRoles.Inbox))) },
            "thread.reportPhishing" => t with { InInbox = false, Pinned = false, FolderIds = FoldersByRole(c, t.MailboxIds, FolderRoles.Spam) },
            "thread.delete" => null,
            "thread.move" => c.Folder(cmd.FolderId!) is { } target
                ? t with { InInbox = target.Role == FolderRoles.Inbox, FolderIds = Uniq(t.FolderIds.Where(id => c.Folder(id) is not { } f || f.MailboxId != target.MailboxId).Append(target.Id)) }
                : t,
            "thread.tag" => t with { TagIds = cmd.Value == true ? Uniq(t.TagIds.Append(cmd.TagId!)) : t.TagIds.Where(x => x != cmd.TagId).ToList() },
            "thread.snooze" => cmd.When is { } u ? t with { SnoozedUntil = u } : t with { SnoozedUntil = null, InInbox = true },
            "thread.pin" => t with { Pinned = cmd.Value == true },
            "thread.mute" => t with { Muted = cmd.Value == true },
            "thread.notifyReplies" => t with { NotifyReplies = cmd.Value == true },
            "thread.followUp" => t with { FollowUpAt = cmd.When },
            // ThreadIds here are only the loaded rows to show read at once (not sent).
            "view.markAllRead" or "folder.markAllRead" => t with { UnreadCount = 0 },
            _ => t,
        };
    }

    /// <summary>Commands that undo <paramref name="cmd"/>, computed from the state before it was applied; null when it cannot be undone.</summary>
    public static List<MailCommand>? Inverse(MailCommand cmd, ICommandContext c)
    {
        List<ThreadSummary> Threads() => cmd.ThreadIds.Select(c.Thread).Where(t => t is not null).Select(t => t!).ToList();
        static List<string> Ids(IEnumerable<ThreadSummary> ts) => ts.Select(t => t.Id).ToList();
        if (c.CanRestore && cmd.IsRestorable)
        {
            var restore = MailCommand.Restore(cmd.Id, Threads(), cmd.Type is "thread.markRead" or "message.markRead");
            // The inverses run newest first (CommandRunner reverses them): the unmute comes first.
            return cmd.Type == "thread.mute" ? [restore, MailCommand.Mute(cmd.ThreadIds, false)] : [restore];
        }
        static List<MailCommand> NonEmpty(params MailCommand[] xs) => xs.Where(x => x.ThreadIds.Count > 0).ToList();
        List<MailCommand> RestoreLocation(List<ThreadSummary> ts, params string[] ignore)
        {
            var o = new List<MailCommand>();
            var inbox = ts.Where(t => t.InInbox).ToList();
            if (inbox.Count > 0) o.Add(MailCommand.MoveToInbox(Ids(inbox)));
            foreach (var g in ts.Where(t => !t.InInbox).GroupBy(t => WithoutRoles(c, t.FolderIds, ignore).FirstOrDefault() ?? ""))
                o.Add(g.Key.Length > 0 ? MailCommand.Move(Ids(g), g.Key) : MailCommand.Archive(Ids(g)));
            return o;
        }
        bool read = cmd.Value == true;
        switch (cmd.Type)
        {
            case "thread.markRead":
                return NonEmpty(MailCommand.MarkRead(Ids(Threads().Where(t => (t.UnreadCount == 0) != read)), !read));
            case "thread.flag":
            {
                // A plain toggle: back the other way. A colour or due date: each conversation as it was.
                if (cmd.Color is null && !cmd.SetsDue)
                    return NonEmpty(MailCommand.Flag(Ids(Threads().Where(t => t.Flagged != read)), !read));
                var o = new List<MailCommand>();
                var ts = Threads();
                var unflagged = ts.Where(t => !t.Flagged).ToList();
                if (unflagged.Count > 0) o.Add(MailCommand.Flag(Ids(unflagged), false));
                foreach (var g in ts.Where(t => t.Flagged).GroupBy(t => (t.FlagColor, t.FlagDueAt)))
                {
                    if (g.Key.FlagColor == (cmd.Color ?? g.Key.FlagColor) && (!cmd.SetsDue || g.Key.FlagDueAt == cmd.DueAt) && read) continue;
                    o.Add(MailCommand.FlagWith(Ids(g), g.Key.FlagColor ?? 0, cmd.SetsDue, g.Key.FlagDueAt));
                }
                return o;
            }
            case "thread.color":
                // Each conversation back to the colour (or none) it had.
                return Threads().Where(t => t.Color != cmd.Color).GroupBy(t => t.Color).Select(g => MailCommand.SetColor(Ids(g), g.Key)).ToList();
            case "thread.markSafe":
                if (cmd.Value != false)
                {
                    // Only the conversations that carried a mark get it back.
                    var risky = Threads().Where(t => t.Risk is not null).ToList();
                    return risky.Count == 0 ? [] : [MailCommand.MarkSafe(Ids(risky), false) with { Risks = risky.ToDictionary(t => t.Id, t => t.Risk!) }];
                }
                return NonEmpty(MailCommand.MarkSafe(cmd.ThreadIds, true));
            case "thread.archive":
                return NonEmpty(MailCommand.MoveToInbox(Ids(Threads().Where(t => t.InInbox))));
            case "thread.moveToInbox":
                return RestoreLocation(Threads().Where(t => !t.InInbox).ToList(), FolderRoles.Inbox);
            case "thread.trash":
                return RestoreLocation(Threads(), FolderRoles.Trash);
            case "thread.spam":
                return read ? RestoreLocation(Threads(), FolderRoles.Spam) : NonEmpty(MailCommand.Spam(cmd.ThreadIds, true));
            case "thread.reportPhishing":
                // The report itself can't be taken back; the conversation comes back out of Spam.
                return RestoreLocation(Threads(), FolderRoles.Spam);
            case "thread.notifyReplies":
                return NonEmpty(MailCommand.NotifyReplies(Ids(Threads().Where(t => (t.NotifyReplies == true) != read)), !read));
            case "thread.move":
                return RestoreLocation(Threads());
            case "thread.tag":
                return NonEmpty(MailCommand.Tag(Ids(Threads().Where(t => t.TagIds.Contains(cmd.TagId!) != read)), cmd.TagId!, !read));
            case "thread.snooze":
                return Threads().GroupBy(t => t.SnoozedUntil).Where(g => g.Key != cmd.When).Select(g => MailCommand.Snooze(Ids(g), g.Key)).ToList();
            case "thread.pin":
                return NonEmpty(MailCommand.Pin(Ids(Threads().Where(t => t.Pinned != read)), !read));
            case "thread.mute":
                return NonEmpty(MailCommand.Mute(Ids(Threads().Where(t => t.Muted != read)), !read));
            case "thread.followUp":
                return Threads().GroupBy(t => t.FollowUpAt).Where(g => g.Key != cmd.When).Select(g => MailCommand.FollowUp(Ids(g), g.Key)).ToList();
            case "message.markRead":
            {
                var changed = cmd.MessageIds.Where(id => c.Message(id) is { } m && m.Seen != read).ToList();
                return changed.Count > 0 ? [MailCommand.MarkMessagesRead(changed, !read)] : [];
            }
            case "message.flag":
            {
                var changed = cmd.MessageIds.Where(id => c.Message(id) is { } m && m.Flagged != read).ToList();
                return changed.Count > 0 ? [MailCommand.FlagMessages(changed, !read)] : [];
            }
            case "message.archive": return [MailCommand.MessagesToInbox(cmd.MessageIds)];
            case "message.spam": return [MailCommand.SpamMessages(cmd.MessageIds, !read)];
            case "sender.vip": return [MailCommand.Vip(cmd.Email!, !read)];
            case "sender.block": return [MailCommand.Block(cmd.Email!, !read)];
            case "sender.allowImages": return [MailCommand.AllowImages(cmd.Email!, !read)];
            default: return null;
        }
    }
}

/// <summary>Client-side view membership, ported from packages/core/src/views.ts (matchesQuery).</summary>
public static class ViewMembership
{
    private static bool HasRole(ThreadSummary t, string role, ICommandContext c) => t.FolderIds.Any(id => c.Folder(id)?.Role == role);

    /// <summary>Does <paramref name="t"/> belong in the list for <paramref name="q"/>? Null when the client can't tell (search, custom splits).</summary>
    public static bool? Matches(ThreadSummary t, Api.ThreadListQuery q, ICommandContext c, IReadOnlyList<string>? spaceMailboxIds, DateTimeOffset now)
    {
        if (q.Mailbox is { } mb && !t.MailboxIds.Contains(mb)) return false;
        if (q.Space is not null)
        {
            if (spaceMailboxIds is null) return null;
            if (!t.MailboxIds.Any(spaceMailboxIds.Contains)) return false;
        }
        var trash = HasRole(t, FolderRoles.Trash, c);
        var spam = HasRole(t, FolderRoles.Spam, c);
        var snoozed = t.SnoozedUntil is { } u && u > now;
        var v = q.View;
        if (v.StartsWith("folder:", StringComparison.Ordinal)) return t.FolderIds.Contains(v[7..]);
        if (v.StartsWith("tag:", StringComparison.Ordinal)) return t.TagIds.Contains(v[4..]) && !trash && !spam;
        switch (v)
        {
            case "inbox":
                if (!(t.InInbox && !snoozed && !t.Screened && !trash && !spam)) return false;
                if (q.Split is null) return true;
                if (q.Split is "people" or "notifications" or "newsletters") return t.Category == q.Split;
                return null;
            case "starred": return t.Flagged && !trash && !spam;
            case "snoozed": return snoozed;
            case "followups": return t.FollowUpAt is not null;
            case "screener": return t.Screened && !trash && !spam;
            case "sent": return HasRole(t, FolderRoles.Sent, c);
            case "archive":
                return !t.InInbox && !trash && !spam && !snoozed && !t.Screened
                    && t.FolderIds.Any(id => c.Folder(id)?.Role is FolderRoles.Archive or FolderRoles.All or FolderRoles.Custom or FolderRoles.Important or FolderRoles.Starred);
            case "all": return !trash && !spam;
            case "spam": return spam;
            case "trash": return trash;
            default: return null;
        }
    }
}
