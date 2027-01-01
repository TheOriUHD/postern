using System.Globalization;
using Microsoft.UI.Input;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Controls.Primitives;
using Microsoft.UI.Xaml.Input;
using Microsoft.UI.Xaml.Media;
using Postern.App.Services;
using Postern.Core.Api;
using Postern.Core.Commands;
using Postern.Core.Localization;
using Postern.Core.Models;
using Postern.Core.State;
using Windows.ApplicationModel.DataTransfer;
using Windows.System;
using Windows.UI.Core;
using Postern.Core.Settings;

namespace Postern.App.Views;

/// <summary>
/// Conversation actions, as in the web app (features/mail/actions.ts): applied on screen at once,
/// sent to the engine as one command batch, said in the undo bar with Undo (Z / Ctrl+Z too),
/// moving on to the next conversation when the open one leaves the list. Menus: the reading pane's
/// command bar, the row context menu, the bulk bar for a selection, drag and drop onto folders.
/// </summary>
public sealed partial class MailPage : ICommandContext
{
    private const int UndoMs = 6000;
    private CommandRunner _runner = null!;
    private Microsoft.UI.Dispatching.DispatcherQueueTimer? _undoTimer;
    private UndoEntry? _undoShown;
    private Func<Task>? _noteAction;
    private readonly Dictionary<string, ThreadSummary> _removed = [];
    private readonly ShortcutMatcher _keys = new();
    private DateTimeOffset _openedAt;

    // ───────────────────────────────────────── command context ──

    ThreadSummary? ICommandContext.Thread(string id) =>
        _threads?.FirstOrDefault(t => !t.IsHeader && (t.Key == id || t.Id == id))?.Summary ?? (_detail?.Thread.Id == id ? _detail.Thread : _removed.GetValueOrDefault(id));

    Message? ICommandContext.Message(string id) => _detail?.Messages.FirstOrDefault(m => m.Id == id);
    Folder? ICommandContext.Folder(string id) => _s.State.Folder(id);
    IEnumerable<Folder> ICommandContext.Folders => _s.State.AllFolders;
    bool ICommandContext.CanRestore => _s.State.Hub?.Capabilities.Contains("commandRestore") == true;
    private ICommandContext Ctx => this;

    /// <summary>Reader bar buttons shown as an icon only while they sit in the bar.</summary>
    private readonly HashSet<AppBarButton> _iconOnly = [];

    private static void IconOnly(AppBarButton c, bool iconOnly)
    {
        if (iconOnly)
        {
            // As narrow as the icon (the default keeps the room of the hidden label).
            c.LabelPosition = CommandBarLabelPosition.Collapsed;
            c.Width = 44;
            c.MinWidth = 0;
        }
        else
        {
            // In "See more" a command needs its name.
            c.LabelPosition = CommandBarLabelPosition.Default;
            c.ClearValue(WidthProperty);
            c.ClearValue(MinWidthProperty);
        }
    }

    private void InitActions()
    {
        // The event names no items: once the bar has moved them, each button says where it is.
        ReaderBar.DynamicOverflowItemsChanging += (_, _) => DispatcherQueue.TryEnqueue(() =>
        {
            foreach (var c in _iconOnly) IconOnly(c, !c.IsInOverflow);
        });
        _runner = new CommandRunner(new ApiCommandSender(() => _s.Api), () => this);
        _runner.Applied += cmds => OnUi(() =>
        {
            ApplyRiskLocally(cmds);
            ApplyLocally(cmds);
        });
        _runner.Failed += (cmds, message) => OnUi(() =>
        {
            ShowNote(Loc.Format(FailKey(cmds[0].Type), message), error: true);
            _ = ReloadListAsync(keepSelection: true);
            if (_shownThreadId is { } id) _ = LoadThreadAsync(id, keepMessage: true);
        });
        _s.SettingsChanged += ApplySettings;
        ApplySettings();

        PreviewKeyDown += OnShortcutKeyDown;
        CharacterReceived += OnShortcutCharacter;
        BuildBulkBar();
    }

    private void OnUi(Action a)
    {
        if (DispatcherQueue.HasThreadAccess) a();
        else DispatcherQueue.TryEnqueue(() => a());
    }

    private void ApplySettings()
    {
        _keys.SingleKeysOff = _s.Setting("shortcuts", "default") == "off";
        var custom = new Dictionary<string, string>();
        if (_s.AccountSettings["customShortcuts"] is System.Text.Json.Nodes.JsonObject o)
            foreach (var (k, v) in o) if (v?.GetValueKind() == System.Text.Json.JsonValueKind.String) custom[k] = v.GetValue<string>();
        _keys.SetBindings(custom, _s.Setting("shortcuts", "default"));
        ApplyDensity();
        ApplyListSettings();
        ApplyReading();
        // The Screener entry follows its setting.
        if (_nav.Count > 0) BuildNav();
    }

    private static string FailKey(string type) => type switch
    {
        "thread.archive" => "MailFail_Archive",
        "thread.moveToInbox" => "MailFail_MoveToInbox",
        "thread.trash" => "MailFail_Trash",
        "thread.markRead" => "MailFail_MarkRead",
        "thread.flag" => "MailFail_Flag",
        "thread.color" => "MailFail_Color",
        "thread.markSafe" => "MailFail_MarkSafe",
        "thread.move" => "MailFail_Move",
        "thread.snooze" => "MailFail_Snooze",
        "thread.followUp" => "MailFail_FollowUp",
        "thread.spam" => "MailFail_Spam",
        "thread.tag" => "MailFail_Tag",
        "thread.pin" => "MailFail_Pin",
        "thread.mute" => "MailFail_Mute",
        "thread.notifyReplies" => "MailFail_NotifyReplies",
        "thread.reportPhishing" => "MailFail_ReportPhishing",
        "thread.delete" => "MailFail_Delete",
        "message.archive" => "MailFail_Archive",
        "message.moveToInbox" => "MailFail_MoveToInbox",
        "message.trash" => "MailFail_Trash",
        "message.markRead" => "MailFail_MarkRead",
        "message.flag" => "MailFail_Flag",
        "message.move" => "MailFail_Move",
        "message.spam" => "MailFail_Spam",
        "view.empty" => "MailFail_Empty",
        _ => "MailFail_Other",
    };

    // ───────────────────────────────────────────── targets ──

    private List<ThreadItem> SelectedThreads => ThreadList.SelectedItems.OfType<ThreadItem>().Where(t => !t.IsHeader).ToList();

    /// <summary>The selection first (its rows: messages in message lists), then the open conversation.</summary>
    private List<string> Targets()
    {
        var sel = SelectedThreads;
        if (sel.Count > 0) return sel.Select(t => t.Key).ToList();
        return _shownThreadId is { } id ? [id] : [];
    }

    private ThreadSummary? Summary(string id) => Ctx.Thread(id);

    private bool InTrashOrSpam => _query.View is "trash" or "spam"
        || (_query.View.StartsWith("folder:", StringComparison.Ordinal) && _s.State.Folder(_query.View[7..])?.Role is FolderRoles.Trash or FolderRoles.Spam);

    /// <summary>"trash" or "spam" when the list on screen is one of them: moving from it moves what is there.</summary>
    private string? DiscardedRole => !InTrashOrSpam ? null
        : _query.View is "trash" or "spam" ? _query.View : _s.State.Folder(_query.View[7..])?.Role;

    private static string Count(int n, string key) => Loc.Plural(key, n);

    // ───────────────────────────────────────────── actions ──

    private async Task RunAsync(string label, IReadOnlyList<MailCommand> commands, bool undoable = true)
    {
        var (undo, _) = await _runner.RunAsync(label, commands, undoable);
        if (undo is not null) ShowUndo(undo);
        else if (label.Length > 0) ShowNote(label);
    }

    // Each action takes row keys: conversations, or messages in message lists (conversations off),
    // which use the message commands. Pin, mute, snooze, follow-up and tags act on the conversation.

    public Task Archive(IReadOnlyList<string> ids) => ids.Count == 0 ? Task.CompletedTask
        : InTrashOrSpam ? MoveToInbox(ids)
        : AreMessages(ids) ? RunOnMessagesAsync(Count(ids.Count, "MailAct_ArchivedMessages"), MailCommand.ArchiveMessages(ids), removes: true, undoable: _query.View == "inbox")
        : RunAsync(Count(ids.Count, "MailAct_Archived"), [MailCommand.Archive(ids)]);

    public Task MoveToInbox(IReadOnlyList<string> ids) => AreMessages(ids)
        ? RunOnMessagesAsync(Count(ids.Count, "MailAct_MovedInboxMessages"), MailCommand.MessagesToInbox(ids), removes: _query.View != "inbox", undoable: false)
        : RunAsync(Count(ids.Count, "MailAct_MovedInbox"), [MailCommand.MoveToInbox(ids) with { View = DiscardedRole }]);

    public Task Trash(IReadOnlyList<string> ids) => ids.Count == 0 ? Task.CompletedTask
        : AreMessages(ids) ? RunOnMessagesAsync(Count(ids.Count, "MailAct_MovedTrashMessages"), MailCommand.TrashMessages(ids), removes: true, undoable: false)
        : RunAsync(Count(ids.Count, "MailAct_MovedTrash"), [MailCommand.Trash(ids)]);

    public async Task DeleteForever(IReadOnlyList<string> ids)
    {
        ids = ThreadIdsOf(ids);
        if (ids.Count == 0) return;
        var ok = await ConfirmAsync(Count(ids.Count, "MailAct_DeleteTitle"),
            Loc.Get("MailAct_DeleteBody"), Loc.Get("MailAct_DeleteForever"), danger: true);
        if (!ok) return;
        await RunAsync("", [MailCommand.DeleteForever(ids)], undoable: false);
        ShowNote(Count(ids.Count, "MailAct_Deleted"));
    }

    public Task Spam(IReadOnlyList<string> ids, bool spam) => ids.Count == 0 ? Task.CompletedTask
        : AreMessages(ids) ? RunOnMessagesAsync(spam ? Count(ids.Count, "MailAct_ReportedSpamMessages") : Count(ids.Count, "MailAct_MovedInboxMessages"), MailCommand.SpamMessages(ids, spam), removes: true)
        : RunAsync(spam
        ? Count(ids.Count, "MailAct_ReportedSpam")
        : Count(ids.Count, "MailAct_MovedInbox"), [MailCommand.Spam(ids, spam)]);

    public async Task MarkRead(IReadOnlyList<string> ids, bool read)
    {
        if (ids.Count == 0) return;
        if (AreMessages(ids))
        {
            PatchRows(ids, t => t with { UnreadCount = read ? 0 : 1 });
            var mlabel = read ? Count(ids.Count, "MailAct_MarkedReadMessages") : Count(ids.Count, "MailAct_MarkedUnreadMessages");
            var (mundo, _) = await _runner.RunAsync(mlabel, [MailCommand.MarkMessagesRead(ids, read)], undoable: false);
            if (ids.Count > 1) ShowNote(mlabel);
            return;
        }
        var label = read ? Count(ids.Count, "MailAct_MarkedRead") : Count(ids.Count, "MailAct_MarkedUnread");
        if (!read && _shownThreadId is { } open && ids.Contains(open))
        {
            // Marked unread while reading it: back to the list, where the change can be seen.
            LeaveReader(open);
        }
        var (undo, _) = await _runner.RunAsync(label, [MailCommand.MarkRead(ids, read)]);
        if (undo is not null && (ids.Count > 1 || !read)) ShowUndo(undo);
    }

    public Task Star(IReadOnlyList<string> ids, bool? flagged = null)
    {
        if (ids.Count == 0) return Task.CompletedTask;
        var next = flagged ?? !ids.All(id => Summary(id)?.Flagged == true);
        if (AreMessages(ids))
        {
            PatchRows(ids, t => t with { Flagged = next, FlagColor = next ? t.FlagColor : null, FlagDueAt = next ? t.FlagDueAt : null });
            return _runner.RunAsync("", [MailCommand.FlagMessages(ids, next)], undoable: false);
        }
        return _runner.RunAsync("", [MailCommand.Flag(ids, next)], undoable: false);
    }

    public Task Pin(IReadOnlyList<string> ids, bool? pinned = null)
    {
        ids = ThreadIdsOf(ids);
        if (ids.Count == 0) return Task.CompletedTask;
        var next = pinned ?? !ids.All(id => Summary(id)?.Pinned == true);
        return RunAsync(Loc.Get(next ? "MailAct_Pinned" : "MailAct_Unpinned"), [MailCommand.Pin(ids, next)]);
    }

    public Task Mute(IReadOnlyList<string> ids, bool? muted = null)
    {
        ids = ThreadIdsOf(ids);
        if (ids.Count == 0) return Task.CompletedTask;
        var next = muted ?? !ids.All(id => Summary(id)?.Muted == true);
        // Muting also takes the conversation out of the Inbox; Undo puts it back there too.
        return next
            ? RunAsync(Loc.Get("MailAct_Muted"), [MailCommand.Mute(ids, true), MailCommand.Archive(ids)])
            : RunAsync(Loc.Get("MailAct_Unmuted"), [MailCommand.Mute(ids, false)]);
    }

    public Task Snooze(IReadOnlyList<string> ids, DateTime local)
    {
        ids = ThreadIdsOf(ids);
        var until = new DateTimeOffset(local);
        return RunAsync(Loc.Format("MailAct_SnoozedUntil", Presets.Describe(local, DateTime.Now)), [MailCommand.Snooze(ids, until)]);
    }

    public Task Unsnooze(IReadOnlyList<string> ids) => RunAsync(Loc.Get("MailAct_BackInInbox"), [MailCommand.Snooze(ThreadIdsOf(ids), null)]);

    public Task FollowUp(IReadOnlyList<string> ids, DateTime? local) => local is { } at
        ? RunAsync(Loc.Format("MailAct_FollowUpSet", Presets.Describe(at, DateTime.Now)), [MailCommand.FollowUp(ThreadIdsOf(ids), new DateTimeOffset(at))])
        : RunAsync(Loc.Get("MailAct_FollowUpRemoved"), [MailCommand.FollowUp(ThreadIdsOf(ids), null)]);

    public Task Move(IReadOnlyList<string> ids, Folder folder)
    {
        if (ids.Count == 0) return Task.CompletedTask;
        if (AreMessages(ids)) return RunOnMessagesAsync(Loc.Format("MailAct_MovedTo", folder.Title), MailCommand.MoveMessages(ids, folder.Id), removes: true, undoable: false);
        RememberMoveTarget(folder.Id);
        // Another mailbox: the Hub copies the mail there and trashes the originals. No undo for that (web actions.move).
        var across = ids.Any(id => Summary(id) is { } t && !t.MailboxIds.Contains(folder.MailboxId));
        return across
            ? RunAsync(Loc.Format("MailAct_MovedAcross", folder.Title, _s.State.Mailbox(folder.MailboxId)?.Email ?? ""), [MailCommand.Move(ids, folder.Id)], undoable: false)
            : RunAsync(Loc.Format("MailAct_MovedTo", folder.Title), [MailCommand.Move(ids, folder.Id) with { View = DiscardedRole }]);
    }

    public Task TagThreads(IReadOnlyList<string> ids, Tag tag, bool? add = null)
    {
        ids = ThreadIdsOf(ids);
        var next = add ?? !ids.All(id => Summary(id)?.TagIds.Contains(tag.Id) == true);
        return RunAsync(Loc.Format(next ? "MailAct_Tagged" : "MailAct_TagRemoved", tag.Name), [MailCommand.Tag(ids, tag.Id, next)]);
    }

    private readonly Postern.Core.State.SenderVips _senderVips = new();

    /// <summary>Looks the sender's VIP flag up once, for the per-message menu.</summary>
    private async Task LoadSenderVipAsync(string email)
    {
        if (email.Length == 0 || _senderVips.Has(email) || _s.Api is not { } api) return;
        try
        {
            _senderVips.NoteFromContacts(email, await api.GetJsonAsync("/api/v1/contacts?limit=5&q=" + Uri.EscapeDataString(email)));
        }
        catch (Exception e) when (e is PosternApiException or HttpRequestException or TaskCanceledException)
        {
            Log.Info("vip: " + e.Message); // asked again next time
        }
    }

    public Task Vip(string email, bool vip)
    {
        _senderVips.Note(email, vip);
        return VipCommand(email, vip);
    }

    private Task VipCommand(string email, bool vip) => RunAsync(Loc.Format(vip ? "MailAct_VipOn" : "MailAct_VipOff", email), [MailCommand.Vip(email, vip)]);

    public Task Block(string email) => RunAsync(Loc.Format("MailAct_Blocked", email), [MailCommand.Block(email, true)]);

    public async Task AllowImages(string emailOrDomain)
    {
        var domain = emailOrDomain.StartsWith('@');
        await RunAsync(Loc.Format("MailAct_ImagesAlways", domain ? emailOrDomain[1..] : emailOrDomain),
            [MailCommand.AllowImages(emailOrDomain, true)]);
        if (_shownMessage is { } m) await ShowMessageAsync(m, "load");
    }

    public async Task Screen(string email, string decision, IReadOnlyList<string> ids)
    {
        var screened = MailCommand.Screen(email, decision);
        await _runner.RunAsync("", [screened], undoable: false);
        var left = ids.Contains(_shownThreadId ?? "") ? _shownThreadId : null;
        RemoveFromList(ids);
        if (decision == "allow")
        {
            ShowNote(Loc.Format("MailAct_ScreenAllowed", email));
            return;
        }
        // Screening out has no inverse command. It blocks the sender and moves their Inbox mail to
        // Spam, so undo lets them in, unblocks them and brings these conversations back from Spam
        // (letting them in alone would leave the mail in Spam).
        var undo = _runner.PushCustom(Loc.Format("MailAct_ScreenedOut", email), async () =>
        {
            // Their mail comes back from where it was, not all of it into the Inbox.
            var mail = Ctx.CanRestore ? MailCommand.Restore(screened.Id, []) : MailCommand.Spam(ids, false);
            await _runner.RunAsync("", [MailCommand.Screen(email, "allow"), MailCommand.Block(email, false), mail], undoable: false);
            OnUi(() =>
            {
                _ = ReloadListAsync(keepSelection: true);
                if (left is not null) _ = OpenThreadAsync(left);
            });
        });
        ShowUndo(undo);
    }

    public async Task Unsubscribe(string threadId)
    {
        // Archiving comes along only when it is chosen, and only where it means something: mail in the bin
        // or the archive stays where it is.
        var inInbox = (_detail?.Thread is { } open && open.Id == threadId ? open : null)?.InInbox == true;
        var d = new ContentDialog
        {
            XamlRoot = XamlRoot,
            Title = Loc.Get("MailAct_UnsubscribeTitle"),
            Content = new TextBlock { Text = Loc.Get("MailAct_UnsubscribeBody"), TextWrapping = TextWrapping.Wrap },
            PrimaryButtonText = Loc.Get(inInbox ? "Subs_UnsubscribeArchive" : "Subs_UnsubscribeOnly"),
            SecondaryButtonText = inInbox ? Loc.Get("MailAct_UnsubscribeOnly") : "",
            CloseButtonText = Loc.Get("MailAct_Cancel"),
            RequestedTheme = ActualTheme,
        };
        DialogLook.Buttons(d, danger: false);
        var choice = await d.ShowAsync();
        if (choice == ContentDialogResult.None) return;
        var archive = inInbox && choice == ContentDialogResult.Primary;
        var (_, result) = await _runner.RunAsync("", [MailCommand.Unsubscribe(threadId)], undoable: false);
        var r = result?.Results.FirstOrDefault();
        if (r is null || !r.Ok)
        {
            ShowNote(Loc.Format("MailAct_UnsubscribeFailed", r?.Error?.Message ?? Loc.Get("MailAct_ServiceNoAnswer")), error: true);
            return;
        }
        // One-click, the sender's https page, or the email the engine sent: say which. Archived only now that it worked.
        var outcome = Postern.Core.Settings.UnsubscribeOutcome.From(r.Data);
        if (archive) await Archive([threadId]);
        if (outcome.Page is { } page) await Launcher.LaunchUriAsync(page);
        ShowNote(outcome.Text(archived: archive));
    }

    public async Task TrashMessage(Message m)
    {
        var only = (_detail?.Messages.Count ?? 2) <= 1;
        if (only)
        {
            await Trash([m.ThreadId]);
            return;
        }
        await RunAsync(Loc.Get("MailAct_MessageTrashed"), [MailCommand.TrashMessages([m.Id])], undoable: false);
        if (_shownThreadId is { } id) _ = LoadThreadAsync(id, keepMessage: false);
    }

    /// <summary>This message and every later one become unread; the conversation closes like "Mark as unread".</summary>
    public async Task MarkUnreadFrom(Message m)
    {
        if (_detail is null) return;
        var ids = _detail.Messages.SkipWhile(x => x.Id != m.Id).Select(x => x.Id).ToList();
        LeaveReader(m.ThreadId);
        var (undo, _) = await _runner.RunAsync(Loc.Get("MailAct_MarkedUnread_One"), [MailCommand.MarkMessagesRead(ids, false)]);
        if (undo is not null) ShowUndo(undo);
    }

    public async Task UndoLastAsync()
    {
        var entry = _runner.Peek();
        if (entry is null)
        {
            ShowNote(Loc.Get("MailAct_NothingToUndo"), ms: 2000);
            return;
        }
        HideUndo();
        await _runner.UndoAsync(entry);
        if (entry.Inverse.Count > 0) ShowNote(Loc.Format("MailAct_Undone", entry.Label), ms: 2000);
        if (_leftThreadId is { } left)
        {
            _leftThreadId = null;
            await OpenThreadAsync(left);
        }
    }

    // ─────────────────────────────────────── optimistic update ──

    private string? _leftThreadId;

    private void ApplyLocally(IReadOnlyList<MailCommand> cmds)
    {
        if (_threads is null) return;
        var now = DateTimeOffset.UtcNow;
        var space = _query.Space is { } sp ? _s.State.Space(sp)?.MailboxIds : null;
        var touched = cmds.SelectMany(c => c.ThreadIds).ToHashSet();
        if (touched.Count == 0)
        {
            // Message commands: the thread's read state / list is refreshed from the change feed.
            return;
        }
        var selected = SelectedThreads.Select(t => t.Key).ToHashSet();
        var removed = new List<string>();
        _suppressThread = true;
        try
        {
            for (var i = _threads.Count - 1; i >= 0; i--)
            {
                var item = _threads[i];
                if (item.IsHeader || !touched.Contains(item.Id)) continue;
                ThreadSummary? t = item.Summary;
                foreach (var c in cmds) if (t is not null) t = CommandLogic.Apply(c, t, Ctx);
                if (t is null || ViewMembership.Matches(t, _query, Ctx, space, now) == false)
                {
                    _removed[item.Id] = t ?? item.Summary;
                    _threads.RemoveAt(i);
                    if (!removed.Contains(item.Id)) removed.Add(item.Id);
                }
                else if (!ReferenceEquals(t, item.Summary))
                {
                    _threads[i] = Wrap(t);
                    if (selected.Contains(item.Key)) ThreadList.SelectedItems.Add(_threads[i]);
                }
            }
            // Back into this list (an undo): from what was removed before.
            foreach (var id in touched.Where(id => _removed.ContainsKey(id) && _threads.All(x => x.Id != id)))
            {
                ThreadSummary? t = _removed[id];
                foreach (var c in cmds) if (t is not null) t = CommandLogic.Apply(c, t, Ctx);
                if (t is null || ViewMembership.Matches(t, _query, Ctx, space, now) != true) continue;
                _removed.Remove(id);
                InsertSorted(Wrap(t));
            }
        }
        finally
        {
            _suppressThread = false;
        }
        if (_detail is { } d && touched.Contains(d.Thread.Id))
        {
            ThreadSummary? t = d.Thread;
            foreach (var c in cmds) if (t is not null) t = CommandLogic.Apply(c, t, Ctx);
            if (t is not null)
            {
                _detail = d with { Thread = t };
                UpdateReaderChrome();
            }
        }
        if (_shownThreadId is { } open && removed.Contains(open))
        {
            // A bulk action on several conversations opens none of the rest (as on the web and the Mac).
            if (selected.Count > 1) LeaveReader(open);
            else MoveOnFrom(open, removed);
        }
        UpdateEmpty();
        UpdateSelectionUi();
    }

    /// <summary>Puts a row back where the list's order has it (pinned first in the inbox, then the chosen sort).</summary>
    private void InsertSorted(ThreadItem item)
    {
        if (_threads is null) return;
        var pinFirst = _query.View == "inbox";
        var (by, order) = HasListPower ? (_ls.SortBy, _ls.SortOrder) : ("date", "desc");
        var i = 0;
        for (; i < _threads.Count; i++)
        {
            if (_threads[i].IsHeader) continue;
            var o = _threads[i].Summary;
            if (pinFirst && o.Pinned != item.Summary.Pinned) { if (item.Summary.Pinned) break; continue; }
            if (ListPower.Compare(item.Summary, o, by, order, CultureInfo.CurrentCulture) < 0) break;
        }
        _threads.Insert(i, item);
    }

    private void RemoveFromList(IReadOnlyList<string> ids)
    {
        if (_threads is null) return;
        var open = _shownThreadId;
        foreach (var item in _threads.Where(t => ids.Contains(t.Id)).ToList())
        {
            _removed[item.Id] = item.Summary;
            _threads.Remove(item);
        }
        if (open is not null && ids.Contains(open)) MoveOnFrom(open, ids);
    }

    /// <summary>The open conversation left the list: next, previous or back to the list (setting "After archiving or deleting").</summary>
    private void MoveOnFrom(string open, IReadOnlyCollection<string> gone)
    {
        _leftThreadId = open;
        var mode = _s.Setting("afterArchive", "next");
        var ids = _lastListIds;
        var at = ids.IndexOf(open);
        string? target = null;
        if (at >= 0 && mode != "list")
        {
            IEnumerable<string> order = mode == "previous" ? ids.Take(at).Reverse().Concat(ids.Skip(at + 1)) : ids.Skip(at + 1).Concat(ids.Take(at).Reverse());
            target = order.FirstOrDefault(id => !gone.Contains(id) && _threads!.Any(t => t.Id == id));
        }
        if (target is not null && _threads!.FirstOrDefault(t => t.Id == target) is { } next)
        {
            ThreadList.SelectedItems.Clear();
            ThreadList.SelectedItem = next;
            ThreadList.ScrollIntoView(next);
        }
        else
        {
            ThreadList.SelectedItems.Clear();
            ShowReaderEmpty();
        }
    }

    private List<string> _lastListIds = [];

    private void LeaveReader(string threadId)
    {
        _leftThreadId = threadId;
        _suppressThread = true;
        ThreadList.SelectedItems.Clear();
        _suppressThread = false;
        ShowReaderEmpty();
    }

    private async Task OpenThreadAsync(string id)
    {
        if (_threads?.FirstOrDefault(t => t.Id == id) is { } item)
        {
            ThreadList.SelectedItems.Clear();
            ThreadList.SelectedItem = item;
            ThreadList.ScrollIntoView(item);
        }
        else await LoadThreadAsync(id, keepMessage: false);
    }

    // ──────────────────────────────────────────── undo bar ──

    private void ShowUndo(UndoEntry entry)
    {
        _undoShown = entry;
        _noteAction = null;
        UndoBar.Severity = InfoBarSeverity.Informational;
        UndoBar.Title = entry.Label;
        UndoBar.Message = "";
        UndoButton.Content = Loc.Get("MailAct_Undo");
        UndoButton.Visibility = Visibility.Visible;
        UndoBar.IsOpen = true;
        StartUndoTimer(UndoMs);
    }

    /// <summary>A plain note in the undo bar (no Undo): 3 s, errors 7 s.</summary>
    private void ShowNote(string text, bool error = false, int? ms = null, string? actionLabel = null, Func<Task>? action = null)
    {
        _undoShown = null;
        _noteAction = action;
        UndoBar.Severity = error ? InfoBarSeverity.Error : InfoBarSeverity.Informational;
        UndoBar.Title = text;
        UndoBar.Message = "";
        UndoButton.Content = actionLabel ?? Loc.Get("MailAct_Undo");
        UndoButton.Visibility = action is null ? Visibility.Collapsed : Visibility.Visible;
        UndoBar.IsOpen = true;
        StartUndoTimer(ms ?? (error ? 7000 : action is null ? 3000 : 6000));
    }

    private void StartUndoTimer(int ms)
    {
        _undoTimer ??= DispatcherQueue.CreateTimer();
        _undoTimer.Stop();
        _undoTimer.Interval = TimeSpan.FromMilliseconds(ms);
        _undoTimer.IsRepeating = false;
        _undoTimer.Tick -= OnUndoTimer;
        _undoTimer.Tick += OnUndoTimer;
        _undoTimer.Start();
    }

    private void OnUndoTimer(Microsoft.UI.Dispatching.DispatcherQueueTimer t, object o) => HideUndo();

    /// <summary>Keeps keyboard focus in the list when the focused control is about to go away.</summary>
    private void RescueFocusFrom(DependencyObject container)
    {
        if (XamlRoot is null) return;
        for (var el = FocusManager.GetFocusedElement(XamlRoot) as DependencyObject; el is not null; el = Microsoft.UI.Xaml.Media.VisualTreeHelper.GetParent(el))
        {
            if (el != container) continue;
            if (ThreadList.Visibility == Visibility.Visible) ThreadList.Focus(FocusState.Programmatic);
            else Focus(FocusState.Programmatic);
            return;
        }
    }

    private void HideUndo()
    {
        RescueFocusFrom(UndoBar);
        _undoTimer?.Stop();
        UndoBar.IsOpen = false;
        _undoShown = null;
    }

    private async void OnUndoClick(object sender, RoutedEventArgs e)
    {
        if (_noteAction is { } a)
        {
            HideUndo();
            await a();
            return;
        }
        var entry = _undoShown;
        HideUndo();
        if (entry is null) return;
        await _runner.UndoAsync(entry);
        if (_leftThreadId is { } left)
        {
            _leftThreadId = null;
            await OpenThreadAsync(left);
        }
    }

    // ─────────────────────────────────────────── dialogs ──

    private async Task<bool> ConfirmAsync(string title, string text, string primary, bool danger = false)
    {
        var d = new ContentDialog
        {
            XamlRoot = XamlRoot,
            Title = title,
            Content = text,
            PrimaryButtonText = primary,
            CloseButtonText = Loc.Get("MailAct_Cancel"),
            RequestedTheme = ActualTheme,
        };
        DialogLook.Buttons(d, danger);
        return await d.ShowAsync() == ContentDialogResult.Primary;
    }

    // ───────────────────────────────────────────── menus ──

    private static FontIcon Icon(string glyph) => new() { Glyph = glyph };

    private string KeyHint(string id) => _keys.KeysFor(id) is { Length: > 0 } k ? Postern.Core.Settings.ShortcutModel.Display(k) : "";

    private MenuFlyoutItem Item(string text, string glyph, Func<Task> act, string? shortcut = null, string? auto = null)
    {
        var i = new MenuFlyoutItem { Text = text, Icon = Icon(glyph) };
        if (shortcut is not null && KeyHint(shortcut) is { Length: > 0 } hint) i.KeyboardAcceleratorTextOverride = hint;
        if (auto is not null) AutomationProperties.SetAutomationId(i, auto);
        i.Tag = act; // for ToCommand (the reading pane's "See more")
        i.Click += async (_, _) => await act();
        return i;
    }

    private MenuFlyoutSubItem SnoozeMenu(IReadOnlyList<string> ids)
    {
        var sub = new MenuFlyoutSubItem { Text = Loc.Get("MailMenu_Snooze"), Icon = Icon(Glyph.Snooze) };
        AutomationProperties.SetAutomationId(sub, "MenuSnooze");
        foreach (var p in Presets.Snooze(DateTime.Now, _ls.SnoozeTimes))
        {
            var p1 = p;
            var i = Item(p.Label, Glyph.Clock, () => Snooze(ids, p1.Local), auto: "Snooze-" + p.Id);
            i.KeyboardAcceleratorTextOverride = Presets.Hint(p, DateTime.Now);
            sub.Items.Add(i);
        }
        sub.Items.Add(new MenuFlyoutSeparator());
        sub.Items.Add(Item(Loc.Get("MailMenu_PickDateTime"), Glyph.Calendar, async () =>
        {
            if (await PickWhenAsync(Loc.Get("MailMenu_SnoozeUntil"), Loc.Get("MailMenu_Snooze"), Presets.Snooze(DateTime.Now, _ls.SnoozeTimes)) is { } when) await Snooze(ids, when);
        }, auto: "Snooze-custom"));
        if (ids.Any(id => Summary(id)?.SnoozedUntil is not null))
            sub.Items.Add(Item(Loc.Get("MailMenu_Unsnooze"), Glyph.Inbox, () => Unsnooze(ids), auto: "Snooze-remove"));
        return sub;
    }

    private MenuFlyoutSubItem FollowUpMenu(IReadOnlyList<string> ids)
    {
        var sub = new MenuFlyoutSubItem { Text = Loc.Get("MailMenu_FollowUp"), Icon = Icon(Glyph.Bell) };
        AutomationProperties.SetAutomationId(sub, "MenuFollowUp");
        sub.Items.Add(new MenuFlyoutItem { Text = Loc.Get("MailMenu_RemindIfNoReply"), IsEnabled = false });
        foreach (var p in Presets.FollowUp(DateTime.Now))
        {
            var p1 = p;
            var i = Item(p.Label, Glyph.Clock, () => FollowUp(ids, p1.Local), auto: "FollowUp-" + p.Id);
            i.KeyboardAcceleratorTextOverride = Presets.Hint(p, DateTime.Now);
            sub.Items.Add(i);
        }
        sub.Items.Add(new MenuFlyoutSeparator());
        sub.Items.Add(Item(Loc.Get("MailMenu_PickDateTime"), Glyph.Calendar, async () =>
        {
            if (await PickWhenAsync(Loc.Get("MailMenu_RemindIfNoReplyTitle"), Loc.Get("MailMenu_SetFollowUp"), Presets.FollowUp(DateTime.Now)) is { } when) await FollowUp(ids, when);
        }, auto: "FollowUp-custom"));
        if (ids.Any(id => Summary(id)?.FollowUpAt is not null))
            sub.Items.Add(Item(Loc.Get("MailMenu_RemoveFollowUp"), Glyph.Cancel, () => FollowUp(ids, null), auto: "FollowUp-remove"));
        return sub;
    }

    // MoveMenu and the searchable move picker: MailPage.Folders.cs.

    private MenuFlyoutSubItem TagMenu(IReadOnlyList<string> ids)
    {
        var sub = new MenuFlyoutSubItem { Text = Loc.Get("MailMenu_Tags"), Icon = Icon(Glyph.Tag) };
        AutomationProperties.SetAutomationId(sub, "MenuTags");
        foreach (var tag in _s.State.Tags)
        {
            var t1 = tag;
            var all = ids.Count > 0 && ids.All(id => Summary(id)?.TagIds.Contains(tag.Id) == true);
            var item = new ToggleMenuFlyoutItem { Text = tag.Name, IsChecked = all };
            // Tags 1–9 have their digit as a key (not when shortcuts are off).
            var place = sub.Items.Count + 1;
            if (place <= 9 && !_keys.SingleKeysOff && _keys.Lookup(place.ToString(CultureInfo.InvariantCulture)) is null)
                item.KeyboardAcceleratorTextOverride = place.ToString(CultureInfo.InvariantCulture);
            AutomationProperties.SetAutomationId(item, "Tag-" + tag.Id);
            item.Click += async (_, _) => await TagThreads(ids, t1, !all);
            sub.Items.Add(item);
        }
        if (_s.State.Tags.Count > 0) sub.Items.Add(new MenuFlyoutSeparator());
        sub.Items.Add(Item(Loc.Get("MailMenu_NewTag"), Glyph.Add, () => NewTagAsync(ids), auto: "Tag-new"));
        return sub;
    }

    private static readonly string[] TagSwatches = ["#e0623f", "#d9467a", "#8b5cf6", "#4b63e6", "#0ea5e9", "#169873", "#65a30d", "#c98a06", "#64748b"];

    private async Task NewTagAsync(IReadOnlyList<string> ids)
    {
        var name = new TextBox { Header = Loc.Get("MailTag_Name"), PlaceholderText = Loc.Get("MailTag_NamePlaceholder") };
        AutomationProperties.SetAutomationId(name, "NewTagName");
        var colors = new GridView { SelectionMode = ListViewSelectionMode.Single, Header = Loc.Get("MailTag_Colour") };
        // All colours on one line (the default item is wider, which left three on a line of their own).
        var swatch = new Style(typeof(GridViewItem)) { BasedOn = (Style)Application.Current.Resources["DefaultGridViewItemStyle"] };
        swatch.Setters.Add(new Setter(FrameworkElement.MinWidthProperty, 34.0));
        swatch.Setters.Add(new Setter(FrameworkElement.MinHeightProperty, 34.0));
        swatch.Setters.Add(new Setter(FrameworkElement.WidthProperty, 34.0));
        swatch.Setters.Add(new Setter(FrameworkElement.MarginProperty, new Thickness(0)));
        swatch.Setters.Add(new Setter(Control.HorizontalContentAlignmentProperty, HorizontalAlignment.Center));
        colors.ItemContainerStyle = swatch;
        foreach (var c in TagSwatches)
            colors.Items.Add(new Border { Width = 26, Height = 26, CornerRadius = new CornerRadius(13), Background = Ui.Brush(c), Tag = c });
        colors.SelectedIndex = 3;
        var d = new ContentDialog
        {
            XamlRoot = XamlRoot,
            Title = Loc.Get("MailTag_DialogTitle"),
            Content = new StackPanel { Spacing = 12, Width = 320, Children = { name, colors } },
            PrimaryButtonText = ids.Count > 0 ? Loc.Get("MailTag_CreateAndTag") : Loc.Get("MailTag_Create"),
            CloseButtonText = Loc.Get("MailAct_Cancel"),
            DefaultButton = ContentDialogButton.Primary,
            RequestedTheme = ActualTheme,
        };
        if (await d.ShowAsync() != ContentDialogResult.Primary || name.Text.Trim().Length == 0) return;
        var color = (colors.SelectedItem as Border)?.Tag as string ?? TagSwatches[3];
        try
        {
            var created = await _s.Api!.SendJsonAsync(HttpMethod.Post, "/api/v1/tags", new System.Text.Json.Nodes.JsonObject { ["name"] = name.Text.Trim(), ["color"] = color });
            var tag = created is null ? null : System.Text.Json.JsonSerializer.Deserialize(created.ToJsonString(), Postern.Core.Json.PosternJsonContext.Default.Tag);
            // The tag is made on the Hub; this computer's engine knows it once it has synced it
            // (it then shows in the navigation). Tagging before that would be refused.
            for (var i = 0; tag is not null && i < 100 && _s.State.Tag(tag.Id) is null; i++) await Task.Delay(100);
            if (tag is not null && ids.Count > 0) await TagThreads(ids, tag, true);
            else ShowNote(Loc.Format("MailTag_Created", name.Text.Trim()));
        }
        catch (PosternApiException e)
        {
            ShowNote(Loc.Format("MailTag_CreateFailed", SettingsText.ErrorText(e)), error: true);
        }
    }

    /// <summary>The menu for conversations: the row context menu, the reading pane's More, the bulk bar's More.</summary>
    private MenuFlyout ThreadMenu(IReadOnlyList<string> ids, bool includeQuick)
    {
        var f = new MenuFlyout();
        var single = ids.Count == 1 ? Summary(ids[0]) : null;
        var all = ids.Select(Summary).Where(t => t is not null).Select(t => t!).ToList();
        if (includeQuick)
        {
            if (single is not null)
            {
                f.Items.Add(Item(Loc.Get("MailMenu_Reply"), Glyph.Reply, () => ComposeFromThreadAsync(ids[0], "reply"), "thread.reply", "MenuReply"));
                f.Items.Add(Item(Loc.Get("MailMenu_ReplyAll"), Glyph.ReplyAll, () => ComposeFromThreadAsync(ids[0], "replyAll"), "thread.replyAll", "MenuReplyAll"));
                f.Items.Add(Item(Loc.Get("MailMenu_Forward"), Glyph.Forward, () => ComposeFromThreadAsync(ids[0], "forward"), "thread.forward", "MenuForward"));
                f.Items.Add(new MenuFlyoutSeparator());
            }
            f.Items.Add(InTrashOrSpam
                ? Item(Loc.Get("MailMenu_MoveToInbox"), Glyph.Inbox, () => MoveToInbox(ids), "thread.archive", "MenuArchive")
                : Item(Loc.Get("MailMenu_Archive"), Glyph.Archive, () => Archive(ids), "thread.archive", "MenuArchive"));
            f.Items.Add(InTrashOrSpam
                ? Item(Loc.Get("MailMenu_DeleteForever"), Glyph.Delete, () => DeleteForever(ids), auto: "MenuDeleteForever")
                : Item(Loc.Get("MailMenu_MoveToTrash"), Glyph.Delete, () => Trash(ids), "thread.trash", "MenuTrash"));
            var anyUnread = all.Any(t => t.UnreadCount > 0);
            f.Items.Add(anyUnread
                ? Item(Loc.Get("MailMenu_MarkRead"), Glyph.Read, () => MarkRead(ids, true), "thread.read", "MenuRead")
                : Item(Loc.Get("MailMenu_MarkUnread"), Glyph.Unread, () => MarkRead(ids, false), "thread.unread", "MenuUnread"));
            var starred = all.Count > 0 && all.All(t => t.Flagged);
            f.Items.Add(Item(Loc.Get(starred ? "MailMenu_Unstar" : "MailMenu_Star"), starred ? Glyph.StarFilled : Glyph.Star, () => Star(ids, !starred), "thread.star", "MenuStar"));
            f.Items.Add(FlagMenu(ids));
            if (HasThreadColor) f.Items.Add(ColorMenu(ids));
            f.Items.Add(SnoozeMenu(ids));
            f.Items.Add(MoveMenu(ids));
            f.Items.Add(TagMenu(ids));
            f.Items.Add(new MenuFlyoutSeparator());
        }
        var pinned = all.Count > 0 && all.All(t => t.Pinned);
        f.Items.Add(Item(Loc.Get(pinned ? "MailMenu_Unpin" : "MailMenu_Pin"), Glyph.Pin, () => Pin(ids, !pinned), "thread.pin", "MenuPin"));
        var muted = all.Count > 0 && all.All(t => t.Muted);
        f.Items.Add(Item(Loc.Get(muted ? "MailMenu_Unmute" : "MailMenu_Mute"), Glyph.Mute, () => Mute(ids, !muted), "thread.mute", "MenuMute"));
        if (NotifyRepliesItem(ids, all) is { } notify) f.Items.Add(notify);
        f.Items.Add(FollowUpMenu(ids));
        if (!includeQuick) f.Items.Add(TagMenu(ids));
        if (!includeQuick && HasThreadColor) f.Items.Add(ColorMenu(ids));
        var inSpam = _query.View == "spam";
        f.Items.Add(inSpam
            ? Item(Loc.Get("MailMenu_NotSpam"), Glyph.Inbox, () => Spam(ids, false), auto: "MenuNotSpam")
            : Item(Loc.Get("MailMenu_ReportSpam"), Glyph.Spam, () => Spam(ids, true), "thread.spam", "MenuSpam"));
        if (!inSpam) f.Items.Add(Item(Loc.Get("MailMenu_ReportPhishing"), Glyph.Phishing, () => ReportPhishing(ids), auto: "MenuReportPhishing"));
        if (InTrashOrSpam && !includeQuick) f.Items.Add(Item(Loc.Get("MailMenu_DeleteForever"), Glyph.Delete, () => DeleteForever(ids), auto: "MenuDeleteForever"));
        if (single is not null)
        {
            f.Items.Add(new MenuFlyoutSeparator());
            f.Items.Add(Item(Loc.Get("MailMenu_NewWindow"), Glyph.NewWindow, () => OpenConversationWindowAsync(ids[0], print: false), auto: "MenuNewWindow"));
            f.Items.Add(Item(Loc.Get("MailMenu_Print"), Glyph.Print, () => OpenConversationWindowAsync(ids[0], print: true), auto: "MenuPrint"));
        }
        return f;
    }

    // ──────────────────────────────────────────── list UI ──

    private void OnThreadContextRequested(UIElement sender, ContextRequestedEventArgs e)
    {
        var item = (e.OriginalSource as FrameworkElement)?.DataContext as ThreadItem;
        if (item is null) return;
        e.Handled = true;
        var sel = SelectedThreads;
        IReadOnlyList<string> ids = sel.Any(t => t.Key == item.Key) ? sel.Select(t => t.Key).ToList() : [item.Key];
        var menu = ThreadMenu(ids, includeQuick: true);
        if (e.TryGetPosition(ThreadList, out var p)) menu.ShowAt(ThreadList, new FlyoutShowOptions { Position = p });
        else menu.ShowAt(e.OriginalSource as FrameworkElement ?? ThreadList);
    }

    private void OnThreadDragStarting(object sender, DragItemsStartingEventArgs e)
    {
        var ids = e.Items.OfType<ThreadItem>().Select(t => t.Key).ToList();
        if (ids.Count == 0)
        {
            e.Cancel = true;
            return;
        }
        e.Data.Properties["postern/threads"] = string.Join(",", ids);
        e.Data.SetText(string.Join("\n", e.Items.OfType<ThreadItem>().Select(t => t.Subject)));
        // Dropped outside Postern (Explorer, another app): the newest message of each as an .eml file.
        AddThreadEmlData(e.Data, e.Items.OfType<ThreadItem>().ToList());
        e.Data.RequestedOperation = DataPackageOperation.Move | DataPackageOperation.Copy;
    }

    private static NavItem? NavTarget(object source)
    {
        for (var el = source as DependencyObject; el is not null; el = Microsoft.UI.Xaml.Media.VisualTreeHelper.GetParent(el))
            if (el is FrameworkElement { DataContext: NavItem n }) return n;
        return null;
    }

    /// <summary>Where a dragged conversation can go: a folder, a mailbox (its inbox), Inbox, Archive, Trash, Spam, Starred, a tag.</summary>
    private bool CanDropOn(NavItem? n) => n is not null && (n.Kind is NavKind.Folder or NavKind.Favorite && n.Query is not null
            && (n.FolderId is null || _s.State.Folder(n.FolderId) is not { } f || IsConversationDropTarget(f))
        || n.Key is "view:inbox" or "view:archive" or "view:trash" or "view:spam" or "view:starred" || n.Kind is NavKind.Tag or NavKind.Mailbox);

    private static bool IsConversationDropTarget(Folder f) => f.Role is not (FolderRoles.Drafts or FolderRoles.Sent or FolderRoles.All or FolderRoles.Starred);

    private void OnNavDragOver(object sender, DragEventArgs e)
    {
        if (FolderDragOver(e)) return;
        var target = NavTarget(e.OriginalSource);
        if (!e.DataView.Properties.ContainsKey("postern/threads") || !CanDropOn(target))
        {
            e.AcceptedOperation = DataPackageOperation.None;
            return;
        }
        e.AcceptedOperation = DataPackageOperation.Move;
        e.DragUIOverride.Caption = target!.Kind == NavKind.Tag ? Loc.Format("MailDrop_Tag", target.Label) : target.Key == "view:starred" ? Loc.Get("MailDrop_Star") : Loc.Format("MailDrop_MoveTo", target.Label);
        e.DragUIOverride.IsCaptionVisible = true;
    }

    private async void OnNavDrop(object sender, DragEventArgs e)
    {
        if (await FolderDropAsync(e)) return;
        var target = NavTarget(e.OriginalSource);
        if (!CanDropOn(target) || !e.DataView.Properties.TryGetValue("postern/threads", out var raw) || raw is not string list) return;
        await DropOnAsync(target!, list.Split(',', StringSplitOptions.RemoveEmptyEntries));
    }

    /// <summary>What dropping conversations on a sidebar entry does (also the UI tests' drop hook).</summary>
    private async Task DropOnAsync(NavItem target, string[] ids)
    {
        switch (target.Key)
        {
            case "view:inbox": await MoveToInbox(ids); break;
            case "view:archive": await RunAsync(Count(ids.Length, "MailAct_Archived"), [MailCommand.Archive(ids)]); break;
            case "view:trash": await Trash(ids); break;
            case "view:spam": await Spam(ids, true); break;
            case "view:starred": await Star(ids, true); break;
            default:
                if (target.Kind == NavKind.Tag && target.TagId is { } tagId && _s.State.Tag(tagId) is { } tag) await TagThreads(ids, tag, true);
                else if (target.Kind is NavKind.Folder or NavKind.Favorite && target.FolderId is { } folderId && _s.State.Folder(folderId) is { } folder) await DropOnFolderAsync(ids, folder);
                else if (target.Kind == NavKind.Mailbox && target.MailboxId is { } mailboxId) await DropOnMailboxAsync(ids, mailboxId);
                break;
        }
    }

#if DEBUG
    /// <summary>
    /// UI tests only (Debug, --dev-engine-file): WinUI drag and drop does not start while the app runs
    /// elevated, so injected mouse drags never become a drop. A test writes a sidebar label to
    /// dev-drop.txt beside the engine file; the app drops the selected conversations there through
    /// the same routing as a real drop, then deletes the file.
    /// </summary>
    private void AddDropHook()
    {
        if (DevOptions.EngineFile is null) return;
        var file = Path.Combine(Path.GetDirectoryName(DevOptions.EngineFile) ?? ".", "dev-drop.txt");
        var timer = new DispatcherTimer { Interval = TimeSpan.FromMilliseconds(300) };
        timer.Tick += async (_, _) =>
        {
            if (!File.Exists(file)) return;
            string label;
            try { label = File.ReadAllText(file).Trim(); File.Delete(file); }
            catch (IOException) { return; }
            var target = _nav.FirstOrDefault(n => n.Label == label && CanDropOn(n));
            var ids = SelectedThreads.Select(t => t.Key).ToArray();
            if (target is not null && ids.Length > 0) await DropOnAsync(target, ids);
        };
        timer.Start();
        Unloaded += (_, _) => timer.Stop();
    }
#endif

    private void OnClearSelection(object sender, RoutedEventArgs e) => ClearSelection();

    private void ClearSelection()
    {
        var keep = _shownThreadId;
        ThreadList.SelectedItems.Clear();
        ThreadList.SelectionMode = ListViewSelectionMode.Extended;
        if (keep is not null && _threads?.FirstOrDefault(t => t.Id == keep) is { } item && SelectedThreads.Count == 0)
        {
            _suppressThread = true;
            ThreadList.SelectedItem = item;
            _suppressThread = false;
        }
        UpdateSelectionUi();
    }

    private void UpdateSelectionUi()
    {
        var n = SelectedThreads.Count;
        var bulk = n > 1 || ThreadList.SelectionMode == ListViewSelectionMode.Multiple;
        var focused = XamlRoot is null ? null : FocusManager.GetFocusedElement(XamlRoot) as DependencyObject;
        BulkHeader.Visibility = bulk ? Visibility.Visible : Visibility.Collapsed;
        ListHeader.Visibility = bulk ? Visibility.Collapsed : Visibility.Visible;
        BulkCount.Text = n == 0 ? Loc.Get("MailBulk_SelectConversations") : Loc.Format("MailBulk_Selected", n);
        // "Select all 50 loaded" while more can be loaded, "Select all 12" once the list is complete (web BulkBar).
        // "All 50" (every loaded conversation) while not all of them are selected (web BulkBar, Mac SelectionBar).
        var loaded = _threads?.RowCount ?? 0;
        var count = loaded.ToString("N0", CultureInfo.CurrentCulture);
        BulkSelectAll.Visibility = bulk && n < loaded ? Visibility.Visible : Visibility.Collapsed;
        BulkSelectAll.Content = Loc.Format("MailBulk_AllN", count);
        var allTip = _threads?.Complete == true ? Loc.Format("MailBulk_SelectAll", count) : Loc.Format("MailBulk_SelectAllLoaded", count);
        ToolTipService.SetToolTip(BulkSelectAll, allTip);
        AutomationProperties.SetHelpText(BulkSelectAll, allTip);
        SelectButton.IsEnabled = !_selectingAll && loaded > 0;
        // The header flipped (or "All N" went) under the focused button: the list keeps the focus, so Esc,
        // Ctrl+A and the single keys still work, instead of Windows moving it on to the search box.
        if (focused is not null && !ShownNow(focused)) ThreadList.Focus(FocusState.Programmatic);
        foreach (var c in BulkBar.PrimaryCommands.OfType<AppBarButton>()) c.IsEnabled = n > 0;
        if (n > 1) ShowReaderSelection(n);
        // The selection is gone (or down to one, which opens): "2 conversations selected" must not stay.
        else if (_selectionShown) ShowReaderEmpty();
    }

    private static bool ShownNow(DependencyObject d)
    {
        for (var e = d; e is not null; e = VisualTreeHelper.GetParent(e))
            if (e is UIElement { Visibility: Visibility.Collapsed } || e is Control { IsEnabled: false }) return false;
        return true;
    }

    private void ShowReaderSelection(int n)
    {
        _readerCts?.Cancel();
        _shownThreadId = null;
        _detail = null;
        _shownMessage = null;
        Reader.Visibility = Visibility.Collapsed;
        ReaderEmpty.Visibility = Visibility.Visible;
        ReaderEmptyText.Text = Loc.Plural("MailBulk_ReaderSelected", n);
        _selectionShown = true;
        UpdatePaneVisibility();
    }

    private bool _selectionShown;

    private AppBarButton Bar(string label, string glyph, Func<Task>? act, string auto, string? shortcut = null, FlyoutBase? flyout = null)
    {
        var b = new AppBarButton { Label = label, Icon = Icon(glyph) };
        AutomationProperties.SetAutomationId(b, auto);
        var hint = shortcut is null ? "" : KeyHint(shortcut);
        ToolTipService.SetToolTip(b, hint.Length > 0 ? $"{label} ({hint})" : label);
        if (flyout is not null) b.Flyout = flyout;
        else if (act is not null) b.Click += async (_, _) => await act();
        return b;
    }

    /// <summary>A button whose menu is built when it opens, for the targets at that moment.</summary>
    private AppBarButton LazyMenu(string label, string glyph, string auto, Func<IReadOnlyList<string>, MenuFlyoutSubItem> sub, Func<List<string>>? targets = null)
    {
        var flyout = new MenuFlyout();
        flyout.Opening += (_, _) =>
        {
            flyout.Items.Clear();
            var s = sub((targets ?? Targets)());
            foreach (var i in s.Items.ToList())
            {
                s.Items.Remove(i);
                flyout.Items.Add(i);
            }
        };
        return Bar(label, glyph, null, auto, flyout: flyout);
    }

    private void BuildBulkBar()
    {
        List<string> Sel() => SelectedThreads.Select(t => t.Key).ToList();
        BulkBar.PrimaryCommands.Add(Bar(Loc.Get("MailBulk_Archive"), Glyph.Archive, () => Archive(Sel()), "BulkArchive", "thread.archive"));
        BulkBar.PrimaryCommands.Add(Bar(Loc.Get("MailBulk_Delete"), Glyph.Delete, () => InTrashOrSpam ? DeleteForever(Sel()) : Trash(Sel()), "BulkTrash", "thread.trash"));
        BulkBar.PrimaryCommands.Add(Bar(Loc.Get("MailBulk_MarkRead"), Glyph.Read, () => MarkRead(Sel(), true), "BulkRead", "thread.read"));
        BulkBar.PrimaryCommands.Add(Bar(Loc.Get("MailBulk_MarkUnread"), Glyph.Unread, () => MarkRead(Sel(), false), "BulkUnread", "thread.unread"));
        BulkBar.PrimaryCommands.Add(LazyMenu(Loc.Get("MailMenu_Snooze"), Glyph.Snooze, "BulkSnooze", SnoozeMenu, Sel));
        var more = new MenuFlyout();
        more.Opening += (_, _) =>
        {
            more.Items.Clear();
            var ids = Sel();
            var starred = ids.Count > 0 && ids.All(id => Summary(id)?.Flagged == true);
            more.Items.Add(Item(Loc.Get(starred ? "MailMenu_Unstar" : "MailMenu_Star"), Glyph.Star, () => Star(ids, !starred), "thread.star", "BulkStar"));
            more.Items.Add(FlagMenu(ids));
            if (HasThreadColor) more.Items.Add(ColorMenu(ids));
            more.Items.Add(MoveMenu(ids));
            more.Items.Add(TagMenu(ids));
            more.Items.Add(_query.View == "spam" ? Item(Loc.Get("MailMenu_NotSpam"), Glyph.Inbox, () => Spam(ids, false)) : Item(Loc.Get("MailMenu_ReportSpam"), Glyph.Spam, () => Spam(ids, true), auto: "BulkSpam"));
        };
        BulkBar.PrimaryCommands.Add(Bar(Loc.Get("MailBulk_More"), Glyph.More, null, "BulkMore", flyout: more));
        // Narrow icon buttons, so the actions keep their room beside the count in a narrow list.
        foreach (var b in BulkBar.PrimaryCommands.OfType<AppBarButton>()) b.Width = 44;
    }

    // ──────────────────────────────────────── reading pane ──

    private string? _readerBarKey;

    /// <summary>
    /// The reading pane's command bar: Reply, Reply all, Forward | Archive, Delete, Snooze, Move,
    /// Star, Mark as unread, and the rest of the conversation menu as the bar's own "See more"
    /// (secondary commands), which also takes what doesn't fit when the pane is narrow. Rebuilt
    /// only when what it shows changes, so a change-feed refresh never swaps a button mid-click.
    /// </summary>
    private void BuildReaderBar()
    {
        if (_detail is null)
        {
            ReaderBar.PrimaryCommands.Clear();
            ReaderBar.SecondaryCommands.Clear();
            _readerBarKey = null;
            return;
        }
        var id = _detail.Thread.Id;
        IReadOnlyList<string> ids = [id];
        var t = _detail.Thread;
        var reply = _s.Setting("defaultReply", "reply");
        var blockable = _detail.Messages.LastOrDefault(m => !m.IsDraft && m.From.Email.Length > 0 && !IsOwnAddress(m.From.Email))?.From.Email;
        var key = string.Join("|", id, t.Flagged, t.Pinned, t.Muted, t.NotifyReplies, t.FollowUpAt, t.SnoozedUntil, string.Join(",", t.TagIds), string.Join(",", _s.State.Tags.Select(x => x.Id + x.Name)),
            InTrashOrSpam, _query.View, reply, blockable, _keys.SingleKeysOff, QuickStepsKey, ShownMessages(_detail).Count, string.Join(",", Caps()));
        if (key == _readerBarKey) return;
        _readerBarKey = key;
        RescueFocusFrom(ReaderBar);
        ReaderBar.PrimaryCommands.Clear();
        ReaderBar.SecondaryCommands.Clear();
        ReaderBar.PrimaryCommands.Add(reply == "replyAll"
            ? Bar(Loc.Get("MailMenu_ReplyAll"), Glyph.ReplyAll, () => ComposeFromThreadAsync(id, "replyAll"), "ReaderReplyAll", "thread.replyAll")
            : Bar(Loc.Get("MailMenu_Reply"), Glyph.Reply, () => ComposeFromThreadAsync(id, "reply"), "ReaderReply", "thread.reply"));
        ReaderBar.PrimaryCommands.Add(reply == "replyAll"
            ? Bar(Loc.Get("MailMenu_Reply"), Glyph.Reply, () => ComposeFromThreadAsync(id, "reply"), "ReaderReply", "thread.reply")
            : Bar(Loc.Get("MailMenu_ReplyAll"), Glyph.ReplyAll, () => ComposeFromThreadAsync(id, "replyAll"), "ReaderReplyAll", "thread.replyAll"));
        ReaderBar.PrimaryCommands.Add(Bar(Loc.Get("MailMenu_Forward"), Glyph.Forward, () => ComposeFromThreadAsync(id, "forward"), "ReaderForward", "thread.forward"));
        ReaderBar.PrimaryCommands.Add(new AppBarSeparator());
        ReaderBar.PrimaryCommands.Add(InTrashOrSpam
            ? Bar(Loc.Get("MailMenu_MoveToInbox"), Glyph.Inbox, () => MoveToInbox(ids), "ReaderArchive", "thread.archive")
            : Bar(Loc.Get("MailMenu_Archive"), Glyph.Archive, () => Archive(ids), "ReaderArchive", "thread.archive"));
        ReaderBar.PrimaryCommands.Add(InTrashOrSpam
            ? Bar(Loc.Get("MailReader_DeleteForever"), Glyph.Delete, () => DeleteForever(ids), "ReaderDelete")
            : Bar(Loc.Get("MailBulk_Delete"), Glyph.Delete, () => Trash(ids), "ReaderDelete", "thread.trash"));
        ReaderBar.PrimaryCommands.Add(LazyMenu(Loc.Get("MailMenu_Snooze"), Glyph.Snooze, "ReaderSnooze", SnoozeMenu, () => [id]));
        ReaderBar.PrimaryCommands.Add(LazyMenu(Loc.Get("MailReader_Move"), Glyph.Move, "ReaderMove", MoveMenu, () => [id]));
        ReaderBar.PrimaryCommands.Add(Bar(Loc.Get(t.Flagged ? "MailReader_Unstar" : "MailMenu_Star"), t.Flagged ? Glyph.StarFilled : Glyph.Star, () => Star(ids, !t.Flagged), "ReaderStar", "thread.star"));
        ReaderBar.PrimaryCommands.Add(Bar(Loc.Get("MailMenu_MarkUnread"), Glyph.Unread, () => MarkRead(ids, false), "ReaderUnread", "thread.unread"));
        AddQuickStepsToReaderBar(ids);

        // The rest of the conversation menu: pin, mute, follow-up, tags, spam, new window, print, block.
        var menu = ThreadMenu(ids, includeQuick: false);
        if (CleanUpItem(id) is { } cleanUp) menu.Items.Add(cleanUp);
        if (blockable is not null)
        {
            menu.Items.Add(new MenuFlyoutSeparator());
            menu.Items.Add(Item(Loc.Format("MailReader_Block", blockable), Glyph.Block, () => Block(blockable), auto: "MenuBlock"));
        }
        foreach (var item in menu.Items.ToList())
        {
            menu.Items.Remove(item);
            ReaderBar.SecondaryCommands.Add(ToCommand(item));
        }

        // When the pane is narrow, the CommandBar moves commands into "See more": the least used
        // first, Reply, Archive and Delete last (lower order overflows first).
        foreach (var c in ReaderBar.PrimaryCommands.OfType<ICommandBarElement>())
        {
            var auto = c is DependencyObject d ? AutomationProperties.GetAutomationId(d) : "";
            c.DynamicOverflowOrder = auto switch
            {
                "ReaderStar" => 1,
                "ReaderUnread" => 2,
                "ReaderForward" => 3,
                "ReaderMove" => 4,
                "ReaderSnooze" => 5,
                "ReaderReplyAll" when reply != "replyAll" => 6,
                "ReaderReply" when reply == "replyAll" => 6,
                "" => 7, // the separator
                "ReaderDelete" => 8,
                "ReaderArchive" => 9,
                "ReaderQuickSteps" => 4,
                var a when a.StartsWith("ReaderQuickStep-", StringComparison.Ordinal) => 3,
                _ => 11, // the default reply
            };
        }
        _iconOnly.Clear();
        foreach (var c in ReaderBar.PrimaryCommands.OfType<AppBarButton>())
            if (AutomationProperties.GetAutomationId(c) is not ("ReaderReplyAll" or "ReaderReply" or "ReaderForward" or "ReaderDelete" or "ReaderArchive"))
            {
                _iconOnly.Add(c);
                IconOnly(c, true);
            }
    }

    /// <summary>A conversation-menu entry as a command bar entry ("See more"); submenus become a button with that menu.</summary>
    private static ICommandBarElement ToCommand(MenuFlyoutItemBase item)
    {
        static IconElement? CopyIcon(IconElement? i) => i is FontIcon f ? new FontIcon { Glyph = f.Glyph } : null;
        AppBarButton b;
        switch (item)
        {
            case MenuFlyoutSeparator:
                return new AppBarSeparator();
            case MenuFlyoutSubItem sub:
                var flyout = new MenuFlyout();
                foreach (var i in sub.Items.ToList())
                {
                    sub.Items.Remove(i);
                    flyout.Items.Add(i);
                }
                b = new AppBarButton { Label = sub.Text, Icon = CopyIcon(sub.Icon), Flyout = flyout };
                break;
            case MenuFlyoutItem mi:
                b = new AppBarButton { Label = mi.Text, Icon = CopyIcon(mi.Icon), IsEnabled = mi.IsEnabled };
                if (!string.IsNullOrEmpty(mi.KeyboardAcceleratorTextOverride)) b.KeyboardAcceleratorTextOverride = mi.KeyboardAcceleratorTextOverride;
                if (mi.Tag is Func<Task> act) b.Click += async (_, _) => await act();
                break;
            default:
                return new AppBarSeparator();
        }
        AutomationProperties.SetAutomationId(b, AutomationProperties.GetAutomationId(item));
        return b;
    }

    private bool IsOwnAddress(string email) =>
        _s.State.Mailboxes.Any(m => string.Equals(m.Email, email, StringComparison.OrdinalIgnoreCase))
        || string.Equals(_s.State.User?.Email, email, StringComparison.OrdinalIgnoreCase);

    /// <summary>Chips under the subject: snoozed, follow-up, muted, tags (with remove), unsubscribe.</summary>
    private void UpdateReaderChrome()
    {
        if (_detail is null) return;
        var t = _detail.Thread;
        IReadOnlyList<string> ids = [t.Id];
        ReaderChips.Items.Clear();
        Button Chip(string text, string glyph, string auto, string tip, Func<Task>? act, Microsoft.UI.Xaml.Media.Brush? dot = null)
        {
            var content = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 5 };
            if (dot is not null) content.Children.Add(new Microsoft.UI.Xaml.Shapes.Ellipse { Width = 8, Height = 8, Fill = dot, VerticalAlignment = VerticalAlignment.Center });
            else content.Children.Add(new FontIcon { Glyph = glyph, FontSize = 11 });
            content.Children.Add(new TextBlock { Text = text, Style = (Style)Application.Current.Resources["CaptionTextBlockStyle"] });
            if (act is not null) content.Children.Add(new FontIcon { Glyph = Glyph.Cancel, FontSize = 9, Opacity = 0.7 });
            var b = new Button { Content = content, Padding = new Thickness(8, 2, 8, 3), CornerRadius = new CornerRadius(10), MinHeight = 0 };
            AutomationProperties.SetAutomationId(b, auto);
            AutomationProperties.SetName(b, tip);
            ToolTipService.SetToolTip(b, tip);
            if (act is not null) b.Click += async (_, _) => await act();
            else b.IsHitTestVisible = false;
            return b;
        }
        var now = DateTime.Now;
        if (t.SnoozedUntil is { } su && su > DateTimeOffset.UtcNow)
            ReaderChips.Items.Add(Chip(Loc.Format("MailChip_SnoozedUntil", Presets.Describe(su.LocalDateTime, now)), Glyph.Snooze, "ChipSnoozed", Loc.Get("MailMenu_Unsnooze"), () => Unsnooze(ids)));
        if (t.FollowUpAt is { } fu)
            ReaderChips.Items.Add(Chip(Loc.Format("MailChip_FollowUp", Presets.Describe(fu.LocalDateTime, now)), Glyph.Bell, "ChipFollowUp", Loc.Get("MailChip_RemoveFollowUp"), () => FollowUp(ids, null)));
        if (t.Muted) ReaderChips.Items.Add(Chip(Loc.Get("MailChip_Muted"), Glyph.Mute, "ChipMuted", Loc.Get("MailMenu_Unmute"), () => Mute(ids, false)));
        else if (t.NotifyReplies == true) ReaderChips.Items.Add(Chip(Loc.Get("MailChip_NotifyReplies"), Glyph.NotifyReplies, "ChipNotifyReplies", Loc.Get("MailMenu_StopNotifyReplies"), () => NotifyReplies(ids, false)));
        foreach (var tagId in t.TagIds)
        {
            if (_s.State.Tag(tagId) is not { } tag) continue;
            ReaderChips.Items.Add(Chip(tag.Name, "", "ChipTag-" + tag.Id, Loc.Format("MailChip_RemoveTag", tag.Name), () => TagThreads(ids, tag, false), Ui.Brush(tag.Color)));
        }
        if (_detail.Messages.Any(m => m.ListUnsubscribe is not null))
            ReaderChips.Items.Add(Chip(Loc.Get("MailChip_Unsubscribe"), Glyph.Unsubscribe, "ChipUnsubscribe", Loc.Get("MailChip_UnsubscribeTip"), () => Unsubscribe(t.Id)));
        ReaderChips.Visibility = ReaderChips.Items.Count > 0 ? Visibility.Visible : Visibility.Collapsed;
        BuildReaderBar();
        UpdateScreener();
    }

    /// <summary>
    /// InfoBars inside the reading pane (collapsed until a conversation opens) can resolve their
    /// severity brushes against the app's theme instead of the window's: pin them to what is shown.
    /// </summary>
    private void PinTheme(FrameworkElement e) => e.RequestedTheme = ActualTheme == ElementTheme.Dark ? ElementTheme.Dark : ElementTheme.Light;

    private void UpdateScreener()
    {
        var t = _detail?.Thread;
        if (t is null || !t.Screened || _detail!.Messages.Count == 0)
        {
            ScreenerBar.IsOpen = false;
            return;
        }
        var from = _detail.Messages[0].From;
        ScreenerBar.Title = Loc.Format("MailScreener_Title", string.IsNullOrEmpty(from.Name) ? from.Email : from.Name);
        ScreenerBar.Message = Loc.Get("MailScreener_Message");
        var allow = new Button { Content = Loc.Get("MailScreener_Allow"), Style = (Style)Application.Current.Resources["AccentButtonStyle"] };
        AutomationProperties.SetAutomationId(allow, "ScreenerAllow");
        allow.Click += async (_, _) => await Screen(from.Email, "allow", [t.Id]);
        var block = new Button { Content = Loc.Get("MailScreener_Block") };
        AutomationProperties.SetAutomationId(block, "ScreenerBlock");
        block.Click += async (_, _) => await Screen(from.Email, "block", [t.Id]);
        ScreenerBar.Content = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 8, Margin = new Thickness(0, 0, 0, 12), Children = { allow, block } };
        PinTheme(ScreenerBar);
        ScreenerBar.IsOpen = true;
    }

    /// <summary>Mark read on open, per the setting "markReadOnOpen" (immediately, after 2 s, never).</summary>
    private async Task MarkReadOnOpenAsync(ThreadDetail d)
    {
        if (d.Thread.UnreadCount == 0) return;
        var mode = _s.Setting("markReadOnOpen", "immediately");
        if (mode == "never") return;
        var opened = _openedAt = DateTimeOffset.UtcNow;
        if (mode == "delay")
        {
            await Task.Delay(2000);
            if (_openedAt != opened || _shownThreadId != d.Thread.Id) return;
        }
        await _runner.RunAsync("", [MailCommand.MarkRead([d.Thread.Id], true)], undoable: false);
    }

    private void OnMessageMore(object sender, RoutedEventArgs e)
    {
        if (_shownMessage is not { } m) return;
        MessageMenu(m).ShowAt(MsgMore);
    }

    private void OnMessageContextRequested(UIElement sender, ContextRequestedEventArgs e)
    {
        if ((e.OriginalSource as FrameworkElement)?.DataContext is not MessageItem mi) return;
        e.Handled = true;
        var menu = MessageMenu(mi.Message);
        if (e.TryGetPosition(MessageList, out var p)) menu.ShowAt(MessageList, new FlyoutShowOptions { Position = p });
        else menu.ShowAt(MessageList);
    }

    private async void OnReplyMessage(object sender, RoutedEventArgs e)
    {
        if (_shownMessage is { } m) await ComposeFromMessageAsync(m.Id, _s.Setting("defaultReply", "reply"));
    }

    /// <summary>The per-message menu (web MessageMenu).</summary>
    private MenuFlyout MessageMenu(Message m)
    {
        var f = new MenuFlyout();
        f.Items.Add(Item(Loc.Get("MailMenu_Reply"), Glyph.Reply, () => ComposeFromMessageAsync(m.Id, "reply"), auto: "MsgMenuReply"));
        f.Items.Add(Item(Loc.Get("MailMenu_ReplyAll"), Glyph.ReplyAll, () => ComposeFromMessageAsync(m.Id, "replyAll"), auto: "MsgMenuReplyAll"));
        f.Items.Add(Item(Loc.Get("MailMenu_Forward"), Glyph.Forward, () => ComposeFromMessageAsync(m.Id, "forward"), auto: "MsgMenuForward"));
        f.Items.Add(new MenuFlyoutSeparator());
        f.Items.Add(Item(Loc.Get("MailMsg_MarkUnreadFromHere"), Glyph.Unread, () => MarkUnreadFrom(m), auto: "MsgMenuUnread"));
        f.Items.Add(Item(Loc.Get("MailMsg_CopyAddress"), Glyph.Copy, () =>
        {
            var p = new DataPackage();
            p.SetText(m.From.Email);
            Clipboard.SetContent(p);
            ShowNote(Loc.Get("MailMsg_AddressCopied"));
            return Task.CompletedTask;
        }, auto: "MsgMenuCopy"));
        var own = IsOwnAddress(m.From.Email);
        if (!own)
        {
            // The sender's own flag: the conversation's IsVip only says one of its people is a VIP.
            var vip = _senderVips.Shown(m.From.Email, _detail?.Thread);
            f.Items.Add(Item(vip ? Loc.Get("MailMsg_RemoveVip") : Loc.Format("MailMsg_MarkVip", m.From.Email), Glyph.Vip, () => Vip(m.From.Email, !vip), auto: "MsgMenuVip"));
        }
        f.Items.Add(Item(Loc.Get("MailMsg_ViewSource"), Glyph.Code, () => ViewSourceAsync(m), auto: "MsgMenuSource"));
        AddDepthItems(f, m);
        if (CanCheckWithAi && !own && !m.IsDraft) f.Items.Add(Item(Loc.Get("MailMsg_CheckAi"), "\uE945", () => CheckWithAiAsync(m), auto: "MsgMenuCheckAi"));
        f.Items.Add(new MenuFlyoutSeparator());
        f.Items.Add(Item(Loc.Get("MailMsg_TrashMessage"), Glyph.Delete, () => TrashMessage(m), auto: "MsgMenuTrash"));
        if (!own) f.Items.Add(Item(Loc.Format("MailReader_Block", m.From.Email), Glyph.Block, () => Block(m.From.Email), auto: "MsgMenuBlock"));
        if (!own && _query.View != "spam") f.Items.Add(Item(Loc.Get("MailMenu_ReportPhishing"), Glyph.Phishing, () => ReportPhishing([m.ThreadId]), auto: "MsgMenuReportPhishing"));
        return f;
    }

    private async Task ViewSourceAsync(Message m)
    {
        var box = new TextBox
        {
            IsReadOnly = true,
            AcceptsReturn = true,
            TextWrapping = TextWrapping.NoWrap,
            FontFamily = new Microsoft.UI.Xaml.Media.FontFamily("Cascadia Mono, Consolas"),
            FontSize = 12,
            Height = DialogListHeight(460, 230),
            Width = XamlRoot.Size.Width is > 0 and var room ? Math.Max(320, Math.Min(720, room - 96)) : 720,
        };
        ScrollViewer.SetHorizontalScrollBarVisibility(box, ScrollBarVisibility.Auto);
        ScrollViewer.SetVerticalScrollBarVisibility(box, ScrollBarVisibility.Auto);
        AutomationProperties.SetAutomationId(box, "SourceText");
        byte[] raw = [];
        try
        {
            using var ms = new MemoryStream();
            await _s.Api!.DownloadAsync($"/api/v1/messages/{Uri.EscapeDataString(m.Id)}/raw", ms);
            raw = ms.ToArray();
            box.Text = System.Text.Encoding.UTF8.GetString(raw);
        }
        catch (PosternApiException e)
        {
            box.Text = Loc.Format("MailMsg_SourceFailed", SettingsText.ErrorText(e));
        }
        var d = new ContentDialog
        {
            XamlRoot = XamlRoot,
            Title = Loc.Get("MailMsg_SourceTitle"),
            Content = box,
            PrimaryButtonText = raw.Length > 0 ? Loc.Get("MailMsg_SaveEml") : "",
            CloseButtonText = Loc.Get("MailAct_Close"),
            RequestedTheme = ActualTheme,
        };
        d.Resources["ContentDialogMaxWidth"] = 800.0;
        if (await d.ShowAsync() == ContentDialogResult.Primary)
        {
            try
            {
                if (await Postern.App.Services.Desktop.Pickers.SaveAsync(_windowHandle(), SafeName(m.Subject), Loc.Get("MailMsg_EmailFileType"), ".eml") is { } path)
                    await File.WriteAllBytesAsync(path, raw);
            }
            catch (Exception e)
            {
                Log.Info("original: save: " + e.Message);
                ShowNotice(Loc.Format("MailMsg_SaveFailed", SettingsText.ErrorText(e)), error: true);
            }
        }
    }

    private static string SafeName(string s)
    {
        var name = string.Concat((string.IsNullOrWhiteSpace(s) ? "message" : s).Select(c => Path.GetInvalidFileNameChars().Contains(c) ? '_' : c));
        return name.Length > 80 ? name[..80] : name;
    }

    private Task OpenConversationWindowAsync(string threadId, bool print)
    {
        if (_s.Api is null) return Task.CompletedTask;
        ConversationWindow.Open(_s, threadId, print);
        return Task.CompletedTask;
    }

    // ───────────────────────────────────────────── compose ──

    private Task ComposeFromThreadAsync(string threadId, string mode)
    {
        // The reply goes to the newest message that isn't a draft (web: reply bar / toolbar).
        var target = _detail?.Thread.Id == threadId ? _detail.Messages.LastOrDefault(m => !m.IsDraft && m.IsReaction != true) : null;
        if (target is not null) return ComposeFromMessageAsync(target.Id, mode);
        return ComposeForThreadAsync(threadId, mode);
    }

    private async Task ComposeForThreadAsync(string threadId, string mode)
    {
        try
        {
            var d = await _s.Api!.GetThreadAsync(threadId);
            if (d.Messages.LastOrDefault(m => !m.IsDraft && m.IsReaction != true) is { } m) await ComposeFromMessageAsync(m.Id, mode);
        }
        catch (PosternApiException e)
        {
            ShowNote(Loc.Format("MailAct_OpenConversationFailed", SettingsText.ErrorText(e)), error: true);
        }
    }

    private Task ComposeFromMessageAsync(string messageId, string mode)
    {
        ComposeWindow.Open(_s, new ComposeRequest(mode, MessageId: messageId));
        return Task.CompletedTask;
    }

    public void NewMessage() => ComposeWindow.Open(_s, new ComposeRequest("new"));

    // ──────────────────────────────────────────── shortcuts ──

    private static bool Typing(object? focused) => focused is TextBox or AutoSuggestBox or PasswordBox or RichEditBox or WebView2 or ComboBox;

    /// <summary>A menu, flyout or dialog is open: it owns the keyboard (Esc closes it, not the conversation).</summary>
    private bool PopupOpen() => XamlRoot is not null
        && Microsoft.UI.Xaml.Media.VisualTreeHelper.GetOpenPopupsForXamlRoot(XamlRoot).Any(p => p.IsOpen && p.Child is not ToolTip);

    private void OnShortcutKeyDown(object sender, KeyRoutedEventArgs e)
    {
        if (PopupOpen()) return;
        var vk = e.Key;
        if (Settings.ShortcutRecorderDialog.Modifiers.Contains(vk)) return;
        var ctrl = Settings.ShortcutRecorderDialog.Down(VirtualKey.Control);
        var alt = Settings.ShortcutRecorderDialog.Down(VirtualKey.Menu);
        var shift = Settings.ShortcutRecorderDialog.Down(VirtualKey.Shift);
        if (ctrl && alt) return; // AltGr: a typed character, read in CharacterReceived
        var named = Settings.ShortcutRecorderDialog.Named.ContainsKey(vk) || vk is >= VirtualKey.F1 and <= VirtualKey.F24;
        if (!named && !ctrl && !alt) return;
        var name = Settings.ShortcutRecorderDialog.KeyName(vk);
        if (name is null) return;
        var focused = FocusManager.GetFocusedElement(XamlRoot);
        var typing = Typing(focused);
        // Ctrl+Shift+1–9: the Quick Step with that number.
        if (ctrl && shift && !alt && !typing && (vk is >= VirtualKey.Number1 and <= VirtualKey.Number9 || vk is >= VirtualKey.NumberPad1 and <= VirtualKey.NumberPad9))
        {
            var digit = vk >= VirtualKey.NumberPad1 ? vk - VirtualKey.NumberPad0 : vk - VirtualKey.Number0;
            if (RunQuickStepShortcut((int)digit))
            {
                e.Handled = true;
                return;
            }
        }
        if (vk == VirtualKey.Escape && _sidebarOpen)
        {
            CloseSidebar();
            SidebarButton.Focus(FocusState.Programmatic);
            e.Handled = true;
            return;
        }
        // Back to the list where the conversation is shown in its place.
        if (vk == VirtualKey.Left && alt && !ctrl && !shift && _paneMode == "off" && _shownThreadId is not null)
        {
            OnReaderBack(this, new RoutedEventArgs());
            e.Handled = true;
            return;
        }
        if (vk == VirtualKey.Escape && !typing)
        {
            if (ThreadList.SelectedItems.Count > 1 || ThreadList.SelectionMode == ListViewSelectionMode.Multiple)
            {
                ClearSelection();
                e.Handled = true;
            }
            else if (_shownThreadId is { } open)
            {
                LeaveReader(open);
                _leftThreadId = null;
                ThreadList.Focus(FocusState.Keyboard);
                e.Handled = true;
            }
            return;
        }
        // Enter on a row of the list opens it (web: o or Enter); arrows are the ListView's own.
        if (vk == VirtualKey.Enter && !ctrl && !alt && !shift && FocusedThread(focused) is not null)
        {
            _ = RunShortcutAsync("nav.open");
            e.Handled = true;
            return;
        }
        if (vk is VirtualKey.Enter or VirtualKey.Up or VirtualKey.Down && !ctrl) return;
        if (Dispatch(Postern.Core.Settings.ShortcutModel.Combo(name, ctrl, alt, shift), typing)) e.Handled = true;
    }

    private void OnShortcutCharacter(UIElement sender, CharacterReceivedRoutedEventArgs e)
    {
        var c = e.Character;
        if (char.IsControl(c) || char.IsWhiteSpace(c) || char.IsSurrogate(c)) return;
        if (PopupOpen()) return;
        var ctrl = Settings.ShortcutRecorderDialog.Down(VirtualKey.Control);
        var alt = Settings.ShortcutRecorderDialog.Down(VirtualKey.Menu);
        if ((ctrl || alt) && !(ctrl && alt)) return;
        var focused = FocusManager.GetFocusedElement(XamlRoot);
        if (Typing(focused)) return;
        var combo = Postern.Core.Settings.ShortcutModel.Combo(c.ToString(), ctrl, alt, Settings.ShortcutRecorderDialog.Down(VirtualKey.Shift), altGr: ctrl && alt);
        if (Dispatch(combo, false)) e.Handled = true;
    }

    private bool Dispatch(string combo, bool typing)
    {
        // Shift with the "Select conversation" key (Shift+X) extends the selection from the anchor (web listModel extendSelection).
        if (!typing && !_keys.SingleKeysOff && _keys.KeysFor("select.toggle") is { Length: 1 } toggle && combo == "shift+" + toggle)
        {
            _ = RunShortcutAsync("select.extend");
            return true;
        }
        // Ctrl+F and Ctrl+N are the window's own accelerators (OnFindAccelerator, OnNewMessageAccelerator), which ask the bindings.
        if (combo is "mod+f" or "mod+n") return false;
        if (TagByDigit(combo, typing)) return true;
        var id = _keys.Feed(combo, DateTimeOffset.UtcNow, typing);
        if (id is null) return false;
        if (id.Length == 0) return true; // first key of a sequence
        _ = RunShortcutAsync(id);
        return true;
    }

    /// <summary>Runs a shortcut or palette command by id (lib/shortcuts.ts ids).</summary>
    public async Task RunShortcutAsync(string id)
    {
        var ids = Targets();
        switch (id)
        {
            case "nav.next": MoveFocus(+1); break;
            case "nav.prev": MoveFocus(-1); break;
            case "nav.open": OpenFocused(); break;
            case "nav.back": if (_shownThreadId is { } s) { LeaveReader(s); _leftThreadId = null; ThreadList.Focus(FocusState.Keyboard); } break;
            case "nav.search": FocusSearch(); break;
            case "select.toggle":
            {
                // x checks the focused (or open) row; again unchecks it (web: the row's checkbox).
                var row = FocusedThread(FocusManager.GetFocusedElement(XamlRoot)) ?? ThreadList.SelectedItem as ThreadItem;
                var entering = ThreadList.SelectionMode != ListViewSelectionMode.Multiple;
                _suppressThread = true;
                if (entering) ThreadList.SelectionMode = ListViewSelectionMode.Multiple;
                if (row is not null)
                {
                    if (!ThreadList.SelectedItems.Contains(row)) ThreadList.SelectedItems.Add(row);
                    else if (!entering) ThreadList.SelectedItems.Remove(row);
                    _anchorId = row.Key;
                }
                _suppressThread = false;
                UpdateSelectionUi();
                break;
            }
            case "select.all": ThreadList.SelectionMode = ListViewSelectionMode.Multiple; SelectAllRows(); UpdateSelectionUi(); break;
            case "select.extend": ExtendSelectionByKey(); break;
            case "thread.archive": await Archive(ids); break;
            case "thread.trash": if (InTrashOrSpam) await DeleteForever(ids); else await Trash(ids); break;
            case "thread.delete": if (InTrashOrSpam) await DeleteForever(ids); break;
            case "thread.spam": await Spam(ids, _query.View != "spam"); break;
            case "thread.star": await Star(ids); break;
            case "thread.snooze": ShowMenuFor("ReaderSnooze", () => SnoozeMenu(ids)); break;
            case "thread.followUp": ShowMenuFor("ReaderBar", () => FollowUpMenu(ids)); break;
            case "thread.pin": await Pin(ids); break;
            case "thread.mute": await Mute(ids); break;
            case "thread.move": await MovePickerAsync(ids); break;
            case "thread.tag": ShowMenuFor("ReaderBar", () => TagMenu(ids)); break;
            case "thread.read": await MarkRead(ids, true); break;
            case "thread.unread": await MarkRead(ids, false); break;
            case "app.undo": await UndoLastAsync(); break;
            case "thread.reply": if (ids.Count == 1) await ComposeFromThreadAsync(ids[0], "reply"); break;
            case "thread.replyAll": if (ids.Count == 1) await ComposeFromThreadAsync(ids[0], "replyAll"); break;
            case "thread.forward": if (ids.Count == 1) await ComposeFromThreadAsync(ids[0], "forward"); break;
            case "compose.new": NewMessage(); break;
            case "go.inbox": SelectNav("view:inbox"); break;
            case "go.starred": SelectNav("view:starred"); break;
            case "go.snoozed": SelectNav("view:snoozed"); break;
            case "go.sent": SelectNav("view:sent"); break;
            case "go.drafts": SelectNav("view:drafts"); break;
            case "go.archive": SelectNav("view:archive"); break;
            case "go.all": SelectNav("view:all"); break;
            case "go.settings": Settings.SettingsView.Open(_s); break;
            case "app.palette": await ShowPaletteAsync(); break;
            case "app.help": await ShowShortcutHelpAsync(); break;
            case "app.sidebar": ToggleSidebar(); break;
        }
    }

    /// <summary>The conversation whose row has the keyboard focus, if any.</summary>
    private ThreadItem? FocusedThread(object? focused) =>
        focused is ListViewItem lvi && ThreadList.ItemFromContainer(lvi) is ThreadItem { IsHeader: false } t ? t : null;

    /// <summary>o / Enter: the row with the keyboard focus, else the selected one.</summary>
    private void OpenFocused()
    {
        var target = FocusedThread(FocusManager.GetFocusedElement(XamlRoot)) ?? ThreadList.SelectedItem as ThreadItem;
        if (target is null || target.IsHeader) return;
        if (ThreadList.SelectionMode == ListViewSelectionMode.Multiple) ThreadList.SelectionMode = ListViewSelectionMode.Extended;
        if (_shownThreadId == target.Id && (!target.IsMessage || _shownMessage?.Id == target.Summary.MessageId)) return;
        ThreadList.SelectedItems.Clear();
        ThreadList.SelectedItem = target;
        OpenRow(target);
    }

    private void MoveFocus(int delta)
    {
        if (_threads is null) return;
        var rows = _threads.Rows.ToList();
        if (rows.Count == 0) return;
        var at = ThreadList.SelectedItem is ThreadItem cur ? rows.IndexOf(cur) : -1;
        var next = rows[Math.Clamp(at + delta, 0, rows.Count - 1)];
        ThreadList.SelectedItems.Clear();
        ThreadList.SelectedItem = next;
        ThreadList.ScrollIntoView(next);
    }

    /// <summary>Opens a picker from the keyboard, under the reading pane's button when it is there.</summary>
    private void ShowMenuFor(string anchorId, Func<MenuFlyoutSubItem> build)
    {
        if (Targets().Count == 0) return;
        var f = new MenuFlyout();
        var s = build();
        foreach (var i in s.Items.ToList()) { s.Items.Remove(i); f.Items.Add(i); }
        var anchor = Reader.Visibility != Visibility.Visible ? null
            : anchorId == "ReaderBar" ? ReaderBar
            : ReaderBar.PrimaryCommands.OfType<AppBarButton>().FirstOrDefault(b => AutomationProperties.GetAutomationId(b) == anchorId && b.IsInOverflow == false) as FrameworkElement;
        f.ShowAt(anchor ?? (FrameworkElement)ThreadList);
    }

    private bool? _compact;

    private void ApplyDensity()
    {
        var compact = _s.Setting("density", "comfortable") == "compact";
        if (_compact == compact) return;
        _compact = compact;
        ApplyRowTemplate();
    }

    /// <summary>The list's rows: comfortable, compact, or the column layout's one-line cells.</summary>
    private void ApplyRowTemplate()
    {
        var columns = _columnsOn;
        // A new selector: the ListView only re-templates its rows when the selector itself changes.
        ThreadList.ItemContainerStyle = (Style)Resources[columns ? "ThreadContainerColumns" : "ThreadContainer"];
        ThreadList.ItemTemplateSelector = new ThreadTemplateSelector
        {
            Row = (DataTemplate)Resources[columns ? "ThreadTemplateColumns" : _compact == true ? "ThreadTemplateCompact" : "ThreadTemplate"],
            Header = (DataTemplate)Resources[columns ? "ThreadHeaderColumns" : "ThreadHeaderTemplate"],
        };
    }
}

/// <summary>Segoe Fluent Icons code points used by the mail window.</summary>
internal static class Glyph
{
    public const string Reply = "", ReplyAll = "", Forward = "", Archive = "", Delete = "", Inbox = "",
        Read = "", Unread = "", Star = "", StarFilled = "", Snooze = "", Clock = "", Calendar = "",
        Bell = "", Move = "", Tag = "", Add = "", Pin = "", Mute = "", Spam = "", Cancel = "",
        Print = "", NewWindow = "", More = "", Block = "", Copy = "", Vip = "", Code = "",
        Dot = "", SelectAll = "", Unsubscribe = "", Compose = "", Save = "",
        BellOff = "", Phishing = "", NotifyReplies = "";
}
