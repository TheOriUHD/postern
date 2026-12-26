using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Input;
using Microsoft.UI.Xaml.Media;
using Microsoft.UI.Xaml.Media.Animation;
using Microsoft.UI.Xaml.Media.Imaging;
using Postern.App.Services;
using Postern.Core.Api;
using Postern.Core.Commands;
using Postern.Core.Localization;
using Postern.Core.Models;
using Postern.Core.State;
using Postern.Core.Settings;

namespace Postern.App.Views;

/// <summary>
/// The open conversation, past the basics in MailPage.xaml.cs (web ReadingPane, ThreadView,
/// MessageBody, Attachments): "3 of 450+" with Newer / Older, the neighbours fetched ahead, the
/// error banner with Try again, AI Summarize, the loading skeleton and "Couldn't load this
/// message" with Try again, wide mail scaled to fit, the fold of earlier read messages, replies on
/// their way, the reply bar and the reply written right here, picture thumbnails and the preview.
///
/// Debug: dev-reading.txt beside the engine file breaks or slows parts of it for the UI tests, one
/// rule a line: "thread fail", "thread fail offline", "body delay 3000", "body fail", "thumb fail",
/// "preview fail".
/// </summary>
public sealed partial class MailPage
{
    private bool _loadingOlder;
    private string? _failedThreadId;
    private Storyboard? _skeletonPulse;
    private DispatcherTimer? _fitTimer;
    private DispatcherTimer? _sendingTimer;

    // The fold: per conversation, the messages that stay open (unread when it was opened, or picked since).
    private string? _foldThreadId;
    private HashSet<string> _foldOpen = [];
    private bool _foldShowAll;
    private List<MessageItem> _messageItems = [];

    // Drafts and the outbox (GET /drafts, GET /outbox), for the reply bar and "Sending your reply…".
    private List<(string Id, string? ThreadId, string? ReplyTo, string? ForwardOf)> _draftList = [];
    private List<JsonObject> _outboxItems = [];

    // The reply being written in the conversation (web InlineCompose).
    private ComposeWindow? _inline;
    private string? _inlineThreadId;

    // AI summary of the open conversation.
    private string? _aiThreadId;
    private int _aiRun;

    private void InitThread()
    {
        _s.SettingsChanged += OnThreadSettingsChanged;
        Unloaded += (_, _) => _s.SettingsChanged -= OnThreadSettingsChanged;
        Reader.SizeChanged += (_, _) => SizeInline();
        if (new Windows.UI.ViewManagement.UISettings().AnimationsEnabled)
        {
            var pulse = new DoubleAnimation { From = 0.45, To = 0.9, Duration = TimeSpan.FromMilliseconds(900), AutoReverse = true, RepeatBehavior = RepeatBehavior.Forever };
            Storyboard.SetTarget(pulse, BodySkeletonBars);
            Storyboard.SetTargetProperty(pulse, "Opacity");
            _skeletonPulse = new Storyboard { Children = { pulse } };
        }
    }

    private void OnThreadSettingsChanged() => DispatcherQueue.TryEnqueue(() =>
    {
        UpdateAi();
        UpdateReplyBar();
    });

    /// <summary>Called by LoadThreadAsync once the conversation is shown.</summary>
    private void OnThreadShown(ThreadDetail d)
    {
        ReaderFailed.Visibility = Visibility.Collapsed;
        _failedThreadId = null;
        if (_inline is not null && _inlineThreadId != d.Thread.Id) CloseInline();
        if (_aiThreadId != d.Thread.Id)
        {
            _aiThreadId = d.Thread.Id;
            _aiRun++;
            ResetAi();
        }
        UpdateAi();
        UpdatePosition();
        UpdateSending();
        UpdateReplyBar();
        // The conversations next to this one are fetched ahead: J / K open them without waiting.
        foreach (var id in ListModel.Neighbours(ListIds(), d.Thread.Id)) Prefetch(id);
    }

    /// <summary>The reading pane was emptied (nothing open).</summary>
    private void OnThreadClosed()
    {
        ReaderFailed.Visibility = Visibility.Collapsed;
        _failedThreadId = null;
        if (_inline is not null) CloseInline();
        UpdatePosition();
    }

    // ───────────────────────────────────────── debug hook ──

    /// <summary>Debug: dev-reading.txt beside the engine file slows or breaks one part of the reading pane.</summary>
    private static async Task DevReadingHookAsync(string part, CancellationToken ct)
    {
#if DEBUG
        if (DevOptions.EngineFile is not { } ef) return;
        var hook = Path.Combine(Path.GetDirectoryName(ef) ?? ".", "dev-reading.txt");
        if (!File.Exists(hook)) return;
        foreach (var raw in await File.ReadAllLinesAsync(hook, ct))
        {
            var line = raw.Trim();
            if (!line.StartsWith(part + " ", StringComparison.Ordinal)) continue;
            var what = line[(part.Length + 1)..].Trim();
            Log.Info($"dev: reading hook {part} {what}");
            if (what.StartsWith("delay", StringComparison.Ordinal) && int.TryParse(what[5..].Trim(), out var ms)) await Task.Delay(ms, ct);
            else if (what == "fail offline") throw new PosternApiException(null, "network", "The mail service on this computer did not answer.");
            else if (what == "fail") throw new PosternApiException(System.Net.HttpStatusCode.InternalServerError, "internal", "Something went wrong.");
        }
#else
        await Task.CompletedTask;
#endif
    }

    // ───────────────────────────────────── position, Newer / Older ──

    private List<string> ListIds() => _threads?.Rows.Select(t => t.Id).ToList() ?? [];

    /// <summary>"3 of 450+" and the Newer / Older buttons (web ThreadToolbar reading-pos).</summary>
    private void UpdatePosition()
    {
        if (ReaderPos is null) return;
        var id = _shownThreadId;
        var t = _threads;
        if (id is null || t is null || IsSpecialView)
        {
            ReaderPos.Text = "";
            ReaderNewer.IsEnabled = ReaderOlder.IsEnabled = false;
            return;
        }
        var ids = ListIds();
        var idx = ids.IndexOf(id);
        var complete = t.Complete;
        // The counters are for the whole account: in a space the total is only known once the list is complete.
        var total = _query.Space is null ? ListModel.ViewTotal(_query.View, _query.Split, _query.Mailbox, _counts, ids.Count, complete) : complete ? ids.Count : null;
        var pos = ListModel.PositionOf(idx, ids.Count, total, complete);
        var text = pos is { } p ? ListModel.PositionText(p) : "";
        ReaderPos.Text = text;
        AutomationProperties.SetName(ReaderPos, text.Length > 0 ? Loc.Format("MailRead_PositionAutomation", text) : "");
        ReaderNewer.IsEnabled = idx > 0;
        ReaderOlder.IsEnabled = !(idx < 0 || (idx >= ids.Count - 1 && complete) || _loadingOlder);
        ReaderOlderIcon.Visibility = _loadingOlder ? Visibility.Collapsed : Visibility.Visible;
        ReaderOlderRing.Visibility = _loadingOlder ? Visibility.Visible : Visibility.Collapsed;
        ReaderOlderRing.IsActive = _loadingOlder;
        AutomationProperties.SetItemStatus(ReaderOlder, _loadingOlder ? Loc.Get("MailRead_Loading") : "");
        ToolTipService.SetToolTip(ReaderNewer, KeyHint("nav.prev") is { Length: > 0 } kp ? Loc.Format("MailRead_NewerTip", kp) : Loc.Get("MailRead_Newer"));
        ToolTipService.SetToolTip(ReaderOlder, KeyHint("nav.next") is { Length: > 0 } kn ? Loc.Format("MailRead_OlderTip", kn) : Loc.Get("MailRead_Older"));
    }

    private void GoToThread(string? id)
    {
        if (id is null || _threads?.Rows.FirstOrDefault(t => t.Id == id) is not { } row) return;
        if (ThreadList.SelectionMode == ListViewSelectionMode.Multiple) ThreadList.SelectionMode = ListViewSelectionMode.Extended;
        ThreadList.SelectedItems.Clear();
        ThreadList.SelectedItem = row;
        ThreadList.ScrollIntoView(row);
        if (_shownThreadId != id) _ = LoadThreadAsync(id, keepMessage: false);
    }

    private void OnReaderNewer(object sender, RoutedEventArgs e)
    {
        var ids = ListIds();
        var idx = _shownThreadId is null ? -1 : ids.IndexOf(_shownThreadId);
        if (idx > 0) GoToThread(ids[idx - 1]);
    }

    /// <summary>Older: the next conversation; at the last loaded one the next page is loaded first (web ThreadToolbar older).</summary>
    private async void OnReaderOlder(object sender, RoutedEventArgs e)
    {
        var t = _threads;
        var current = _shownThreadId;
        if (t is null || current is null) return;
        var ids = ListIds();
        var idx = ids.IndexOf(current);
        if (idx < 0) return;
        if (idx < ids.Count - 1)
        {
            GoToThread(ids[idx + 1]);
            return;
        }
        if (t.Complete) return;
        _loadingOlder = true;
        UpdatePosition();
        Log.Info("reading pane: older loads the next page");
        try
        {
            if (t.LoadMoreError is not null) await t.RetryLoadMoreAsync();
            else if (t.LoadingMore)
                while (t.LoadingMore) await Task.Delay(50);
            else await t.LoadMoreItemsAsync(50).AsTask();
        }
        finally
        {
            _loadingOlder = false;
        }
        UpdatePosition();
        if (t != _threads || _shownThreadId != current) return;
        var now = ListIds();
        var at = now.IndexOf(current);
        if (at >= 0 && at + 1 < now.Count) GoToThread(now[at + 1]);
    }

    // ───────────────────────────────────────── load error ──

    /// <summary>"Couldn't open this conversation. {reason}" with Try again (web ThreadView status error).</summary>
    private void ShowReaderFailed(string threadId, PosternApiException e)
    {
        _failedThreadId = threadId;
        _detail = null;
        _shownMessage = null;
        Reader.Visibility = Visibility.Collapsed;
        ReaderEmpty.Visibility = Visibility.Collapsed;
        ReaderFailed.Visibility = Visibility.Visible;
        var subject = _threads?.Rows.FirstOrDefault(t => t.Id == threadId)?.Subject;
        ReaderFailedSubject.Text = string.IsNullOrWhiteSpace(subject) ? "" : subject;
        ReaderFailedSubject.Visibility = string.IsNullOrWhiteSpace(subject) ? Visibility.Collapsed : Visibility.Visible;
        PinTheme(ReaderErrorBar);
        ReaderErrorBar.Message = Loc.Format("MailRead_OpenConversationFailed", SettingsText.ErrorText(e));
        ReaderErrorRetry.IsEnabled = true;
        UpdatePaneVisibility();
        Log.Info("reading pane: couldn't open the conversation: " + e.Message);
    }

    private void OnReaderRetry(object sender, RoutedEventArgs e)
    {
        if (_failedThreadId is not { } id) return;
        ReaderErrorRetry.IsEnabled = false;
        _ = LoadThreadAsync(id, keepMessage: false);
    }

    // ──────────────────────────────────────────── AI summary ──

    private bool AiAvailable
    {
        get
        {
            IEnumerable<string> caps = _s.State.Hub?.Capabilities ?? [];
#if DEBUG
            caps = caps.Concat(DevOptions.ExtraCapabilities);
#endif
            return caps.Contains("ai") && _s.SettingBool("aiEnabled", false);
        }
    }

    /// <summary>Summarize is offered when the Hub has AI and the AI buttons setting is on (web aiAvailable).</summary>
    private void UpdateAi()
    {
        if (!AiAvailable || _detail is null)
        {
            AiSummarize.Visibility = Visibility.Collapsed;
            AiSummary.Visibility = Visibility.Collapsed;
            return;
        }
        if (AiSummary.Visibility == Visibility.Collapsed) AiSummarize.Visibility = Visibility.Visible;
    }

    private void ResetAi()
    {
        AiSummary.Visibility = Visibility.Collapsed;
        AiSummaryRing.IsActive = false;
        AiSummarize.Visibility = AiAvailable && _detail is not null ? Visibility.Visible : Visibility.Collapsed;
    }

    private async void OnAiSummarize(object sender, RoutedEventArgs e)
    {
        if (_s.Api is not { } api || _detail is not { } d) return;
        var run = ++_aiRun;
        var threadId = d.Thread.Id;
        AiSummarize.Visibility = Visibility.Collapsed;
        AiSummary.Visibility = Visibility.Visible;
        AiSummaryRing.Visibility = Visibility.Visible;
        AiSummaryRing.IsActive = true;
        AiSummaryText.Visibility = Visibility.Collapsed;
        AiSummaryRetry.Visibility = Visibility.Collapsed;
        Log.Info("ai: summarize " + threadId);
        string text;
        var failed = false;
        try
        {
            using var cts = new CancellationTokenSource(TimeSpan.FromMinutes(2));
            var r = await api.SendJsonAsync(HttpMethod.Post, "/api/v1/ai/summarize", new JsonObject { ["threadId"] = threadId }, cts.Token);
            text = (string?)r?["summary"] ?? "";
            Log.Info("ai: summary " + text.Length + " characters");
        }
        catch (Exception ex) when (ex is PosternApiException or OperationCanceledException)
        {
            failed = true;
            var reason = ex is PosternApiException pe ? pe.Message : Loc.Get("MailRead_SummaryTookTooLong");
            text = Loc.Format("MailRead_SummaryFailed", reason);
            Log.Info("ai: summarize failed: " + (ex is PosternApiException p2 ? p2.Code + " " : "") + reason);
        }
        if (run != _aiRun || _detail?.Thread.Id != threadId) return;
        AiSummaryRing.IsActive = false;
        AiSummaryRing.Visibility = Visibility.Collapsed;
        AiSummaryText.Text = text;
        AiSummaryText.Visibility = Visibility.Visible;
        AiSummaryRetry.Visibility = failed ? Visibility.Visible : Visibility.Collapsed;
    }

    private void OnAiDismiss(object sender, RoutedEventArgs e)
    {
        _aiRun++;
        ResetAi();
    }

    // ─────────────────────────────────── body: skeleton, error, fit ──

    /// <summary>Three quiet lines while the message's text is on its way (web MessageBody msg-loading).</summary>
    private void ShowBodySkeleton(bool on)
    {
        if (on)
        {
            Body.Visibility = Visibility.Collapsed;
            BodyMessagePanel.Visibility = Visibility.Collapsed;
            BodySkeleton.Visibility = Visibility.Visible;
            _skeletonPulse?.Begin();
        }
        else
        {
            _skeletonPulse?.Stop();
            BodySkeleton.Visibility = Visibility.Collapsed;
        }
    }

    /// <summary>"Couldn't load this message. {reason}" with Try again, or the provider has no content for it (web MessageBody msg-error).</summary>
    private void ShowBodyError(Message m, PosternApiException e)
    {
        var unavailable = m.BodyState == "unavailable";
        ShowBodyMessage(unavailable ? Loc.Get("MailRead_BodyUnavailable") : Loc.Format("MailRead_BodyLoadFailed", SettingsText.ErrorText(e)));
        BodyRetry.Visibility = unavailable ? Visibility.Collapsed : Visibility.Visible;
    }

    private void OnBodyRetry(object sender, RoutedEventArgs e)
    {
        if (_shownMessage is { } m) _ = ShowMessageAsync(m, null);
    }

    private void OnBodySizeChanged(object sender, SizeChangedEventArgs e)
    {
        if (Math.Abs(e.NewSize.Width - e.PreviousSize.Width) < 1) return;
        _fitTimer ??= NewFitTimer();
        _fitTimer.Stop();
        _fitTimer.Start();
    }

    private DispatcherTimer NewFitTimer()
    {
        var t = new DispatcherTimer { Interval = TimeSpan.FromMilliseconds(150) };
        t.Tick += (_, _) =>
        {
            t.Stop();
            _ = FitBodyAsync();
        };
        return t;
    }

    /// <summary>
    /// A message wider than the pane (a fixed 600 px layout) is scaled down to fit instead of
    /// scrolling sideways, never below 40 % (web MailBody fit). Scripts stay off in the document:
    /// this runs as the host's own script, which WebView2 allows with scripts disabled.
    /// </summary>
    private async Task FitBodyAsync()
    {
        if (!_bodyReady || Body.CoreWebView2 is not { } core || Body.Visibility != Visibility.Visible) return;
        const string script = """
            (function () {
              var b = document.body; if (!b) return '';
              b.style.removeProperty('zoom');
              // The mail's own background across its whole width: the page's margin would only
              // draw a frame around it. White doesn't count (its text may rely on the margin).
              b.style.removeProperty('padding'); b.style.removeProperty('background-color'); document.documentElement.style.removeProperty('background-color');
              var cs = getComputedStyle(b), w = b.clientWidth - parseFloat(cs.paddingLeft) - parseFloat(cs.paddingRight);
              var el = b, tall = b.scrollHeight - parseFloat(cs.paddingTop) - parseFloat(cs.paddingBottom), own = '';
              for (var d = 0; d < 8 && !own; d++) {
                var kids = Array.prototype.filter.call(el.children, function (k) { return k.offsetWidth > 0 && k.offsetHeight > 0; });
                if (!kids.length) break;
                var k = kids.reduce(function (a, c) { return c.offsetHeight > a.offsetHeight ? c : a; });
                if (k.offsetWidth < w - 2 || k.offsetHeight < tall * 0.9) break;
                var c = getComputedStyle(k).backgroundColor, n = (c.match(/[\d.]+/g) || []).map(Number);
                if (n.length >= 3 && (n.length < 4 || n[3] === 1) && !(n[0] >= 254 && n[1] >= 254 && n[2] >= 254)) own = c;
                el = k; tall = k.offsetHeight;
              }
              if (own) { b.style.setProperty('padding', '0', 'important'); b.style.setProperty('background-color', own, 'important'); document.documentElement.style.setProperty('background-color', own, 'important'); }
              var room = document.documentElement.clientWidth;
              var need = Math.max(b.scrollWidth, document.documentElement.scrollWidth);
              var z = room > 0 && need > room + 1 ? Math.max(0.4, room / need) : 1;
              if (z < 1) b.style.setProperty('zoom', String(z));
              return room + ' ' + need + ' ' + z.toFixed(2);
            })()
            """;
        try
        {
            var r = (await core.ExecuteScriptAsync(script)).Trim('"');
            var parts = r.Split(' ');
            if (parts.Length == 3 && parts[2] != "1.00") Log.Info($"reading pane: fit room={parts[0]} need={parts[1]} zoom={parts[2]}");
        }
        catch (Exception e)
        {
            Log.Info("reading pane: fit: " + e.Message);
        }
    }

    // ───────────────────────────────────── fold of earlier messages ──

    /// <summary>
    /// The message list with runs of three or more read messages folded into "{n} earlier messages"
    /// (web ThreadView). Open stay: the last message, the ones unread when the conversation was
    /// opened, and the ones picked since.
    /// </summary>
    private List<object> FoldMessages(ThreadDetail d, List<MessageItem> items, MessageItem? pick)
    {
        _messageItems = items;
        if (_foldThreadId != d.Thread.Id)
        {
            _foldThreadId = d.Thread.Id;
            _foldShowAll = false;
            _foldOpen = items.Where(i => !i.Message.Seen).Select(i => i.Message.Id).ToHashSet();
        }
        if (pick is not null) _foldOpen.Add(pick.Message.Id);
        var collapsed = items.Select(i => !_foldOpen.Contains(i.Message.Id)).ToList();
        var shown = new List<object>();
        foreach (var f in ListModel.Fold(collapsed, _foldShowAll))
            shown.Add(f.IsMore ? new FoldItem(f.More) : items[f.Index]);
        return shown;
    }

    /// <summary>"{n} earlier messages" clicked: every message of the conversation in the list.</summary>
    private void UnfoldMessages()
    {
        _foldShowAll = true;
        var keep = _messageItems.FirstOrDefault(i => i.Message.Id == _shownMessage?.Id);
        _suppressMessage = true;
        MessageList.ItemsSource = _messageItems.Cast<object>().ToList();
        MessageList.SelectedItem = keep;
        _suppressMessage = false;
        Log.Info($"reading pane: unfolded {_messageItems.Count} messages");
    }

    private bool _suppressMessage;

    // ───────────────────────────── replies on their way, reply bar ──

    /// <summary>Drafts and outbox items from LoadDraftCountsAsync.</summary>
    private void SetDraftsAndOutbox(JsonArray? drafts, List<JsonObject> outbox)
    {
        _draftList = (drafts ?? []).OfType<JsonObject>()
            .Select(o => ((string?)o["id"] ?? "", (string?)o["threadId"], (string?)o["inReplyToMessageId"], (string?)o["forwardOfMessageId"]))
            .Where(x => x.Item1.Length > 0).ToList();
        _outboxItems = outbox;
        UpdateSending();
        UpdateReplyBar();
    }

    /// <summary>
    /// The conversation a draft belongs to: the open conversation when the draft answers or forwards
    /// one of its messages (direct mode drafts carry no threadId), else its threadId.
    /// </summary>
    private string? ThreadOfDraft((string Id, string? ThreadId, string? ReplyTo, string? ForwardOf) draft)
    {
        // The message it answers wins: a conversation can get a new id when the Hub rethreads it.
        if (_detail is { } d && d.Messages.Any(m => m.Id == draft.ReplyTo || m.Id == draft.ForwardOf)) return d.Thread.Id;
        return string.IsNullOrEmpty(draft.ThreadId) ? null : draft.ThreadId;
    }

    private string? ThreadDraftId(string threadId) => _draftList.FirstOrDefault(x => ThreadOfDraft(x) == threadId).Id;

    private static string DisplayName(JsonNode? a)
    {
        var name = ((string?)a?["name"])?.Trim();
        if (!string.IsNullOrEmpty(name)) return name;
        var email = (string?)a?["email"] ?? "";
        var at = email.IndexOf('@');
        return at > 0 ? email[..at] : email;
    }

    /// <summary>"Sending your reply to {names}…" under the conversation while it is in the undo window or being sent (web SendingReplies).</summary>
    private void UpdateSending()
    {
        var d = _detail;
        SendingList.Children.Clear();
        if (d is null)
        {
            SendingList.Visibility = Visibility.Collapsed;
            return;
        }
        var drafts = _draftList.Select(x => (x.Id, Thread: ThreadOfDraft(x))).Where(x => x.Thread is not null).ToDictionary(x => x.Id, x => x.Thread);
        var items = _outboxItems.Where(o =>
        {
            var status = (string?)o["status"];
            if (!(status == "sending" || (status == "scheduled" && (bool?)o["isUndoWindow"] == true))) return false;
            var draftId = (string?)o["draftId"] ?? "";
            var known = drafts.TryGetValue(draftId, out var draftThread);
            return ListModel.ReplyBelongsTo((string?)o["subject"], known, draftThread, d.Thread.Id, d.Thread.Subject);
        }).ToList();
        foreach (var o in items)
        {
            var names = string.Join(", ", (o["to"] as JsonArray ?? []).Select(DisplayName).Where(n => n.Length > 0));
            var text = Loc.Format("MailRead_SendingReply", names.Length > 0 ? names : Loc.Get("MailRead_NoRecipients"));
            var row = new Grid
            {
                ColumnSpacing = 10,
                Padding = new Thickness(14, 10, 14, 10),
                CornerRadius = new CornerRadius(8),
                BorderThickness = new Thickness(1),
                BorderBrush = Settings.SettingsUi.Res("CardStrokeColorDefaultBrush"),
                Background = Settings.SettingsUi.Res("CardBackgroundFillColorDefaultBrush"),
            };
            row.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
            row.ColumnDefinitions.Add(new ColumnDefinition());
            row.Children.Add(new ProgressRing { IsActive = true, Width = 12, Height = 12, VerticalAlignment = VerticalAlignment.Center });
            var tb = new TextBlock { Text = text, TextWrapping = TextWrapping.Wrap, Foreground = Settings.SettingsUi.Res("TextFillColorSecondaryBrush") };
            AutomationProperties.SetAutomationId(tb, "SendingReply");
            Grid.SetColumn(tb, 1);
            row.Children.Add(tb);
            SendingList.Children.Add(row);
        }
        SendingList.Visibility = items.Count > 0 ? Visibility.Visible : Visibility.Collapsed;
        if (items.Count > 0) Log.Info($"reading pane: sending {items.Count} replies");
        // While a reply is on its way, look again soon: it leaves the list once it is sent.
        if (_outboxItems.Any(o => (string?)o["status"] == "sending" || ((string?)o["status"] == "scheduled" && (bool?)o["isUndoWindow"] == true)))
        {
            if (_sendingTimer is null)
            {
                _sendingTimer = new DispatcherTimer { Interval = TimeSpan.FromMilliseconds(1500) };
                _sendingTimer.Tick += (_, _) =>
                {
                    _sendingTimer.Stop();
                    _ = LoadDraftCountsAsync();
                };
            }
            if (!_sendingTimer.IsEnabled) _sendingTimer.Start();
        }
    }

    /// <summary>"Reply…" / "Reply all…" per the Default reply setting, or "Continue your draft…", with the other reply and Forward (web reply-bar).</summary>
    private void UpdateReplyBar()
    {
        var d = _detail;
        if (d is null || _inline is not null || !d.Messages.Any(m => !m.IsDraft))
        {
            ReplyBar.Visibility = Visibility.Collapsed;
            return;
        }
        var replyAll = _s.Setting("defaultReply", "reply") == "replyAll";
        var draft = ThreadDraftId(d.Thread.Id);
        ReplyBarText.Text = draft is not null ? Loc.Get("MailRead_ContinueDraft") : replyAll ? Loc.Get("MailRead_ReplyAllBar") : Loc.Get("MailRead_ReplyBar");
        AutomationProperties.SetName(ReplyBarMain, ReplyBarText.Text);
        var keys = KeyHint(replyAll ? "thread.replyAll" : "thread.reply");
        ReplyBarKeysText.Text = keys;
        ReplyBarKeys.Visibility = keys.Length > 0 ? Visibility.Visible : Visibility.Collapsed;
        ReplyBarAltText.Text = replyAll ? Loc.Get("MailRead_Reply") : Loc.Get("MailRead_ReplyAll");
        ReplyBarAltIcon.Glyph = replyAll ? Glyph.Reply : Glyph.ReplyAll;
        AutomationProperties.SetName(ReplyBarAlt, ReplyBarAltText.Text);
        ReplyBar.Visibility = Visibility.Visible;
    }

    private void OnReplyBarMain(object sender, RoutedEventArgs e) => ReplyHere(_s.Setting("defaultReply", "reply") == "replyAll" ? "replyAll" : "reply");

    private void OnReplyBarAlt(object sender, RoutedEventArgs e) => ReplyHere(_s.Setting("defaultReply", "reply") == "replyAll" ? "reply" : "replyAll");

    private void OnReplyBarForward(object sender, RoutedEventArgs e) => ReplyHere("forward");

    /// <summary>
    /// Writes the reply inside the conversation (web ThreadView reply): the conversation's draft
    /// when there is one (not for a forward), else a new reply to the newest message.
    /// </summary>
    private void ReplyHere(string mode)
    {
        if (_detail is not { } d || _s.Api is null) return;
        if (_inline is not null)
        {
            _inline.Activate();
            return;
        }
        var draft = ThreadDraftId(d.Thread.Id);
        ComposeRequest r;
        if (draft is not null && mode != "forward")
        {
            if (ComposeWindow.BringForward(_s, draft)) return;
            r = new ComposeRequest("draft", DraftId: draft, ThreadId: d.Thread.Id);
        }
        else if (d.Messages.LastOrDefault(m => !m.IsDraft && m.IsReaction != true) is { } last) r = new ComposeRequest(mode, MessageId: last.Id, ThreadId: d.Thread.Id);
        else return;
        ReplyBar.Visibility = Visibility.Collapsed;
        InlineHost.Visibility = Visibility.Visible;
        SizeInline();
        var w = ComposeWindow.OpenInline(_s, r, InlineHost, _windowHandle);
        if (w is null)
        {
            InlineHost.Visibility = Visibility.Collapsed;
            UpdateReplyBar();
            return;
        }
        _inline = w;
        _inlineThreadId = d.Thread.Id;
        w.Closed += (_, _) =>
        {
            if (_inline != w) return;
            _inline = null;
            _inlineThreadId = null;
            InlineHost.Visibility = Visibility.Collapsed;
            UpdateReplyBar();
            _ = LoadDraftCountsAsync();
        };
        w.Activate();
        Log.Info($"reading pane: reply here ({r.Mode})");
    }

    /// <summary>Another conversation opens (or none): the reply written here is saved to Drafts and closed.</summary>
    private void CloseInline()
    {
        if (_inline is not { } w) return;
        Log.Info("reading pane: the reply here is kept as a draft");
        _ = w.CloseAndKeepDraftAsync();
    }

    /// <summary>The reply takes the lower part of the reading pane; the conversation keeps the rest.</summary>
    private void SizeInline()
    {
        if (InlineHost.Visibility != Visibility.Visible) return;
        var h = Reader.ActualHeight;
        InlineHost.Height = h <= 0 ? 360 : Math.Clamp(h * 0.55, Math.Min(260, h * 0.8), 560);
    }

    // ─────────────────────────────────── thumbnails and preview ──

    /// <summary>A picture's thumbnail at the tile's size for this screen (GET /attachments/{id}?thumb=px; web Thumb).</summary>
    private async Task LoadThumbAsync(AttachmentItem item, string messageId)
    {
        if (_s.Api is not { } api) return;
        var px = ListModel.ThumbSize(132, XamlRoot?.RasterizationScale ?? 1);
        try
        {
            await DevReadingHookAsync("thumb", CancellationToken.None);
            using var ms = new MemoryStream();
            await api.DownloadAsync($"/api/v1/attachments/{Uri.EscapeDataString(item.Attachment.Id)}?thumb={px}", ms);
            if (_shownMessage?.Id != messageId && !ShowsWholeConversation) return;
            ms.Position = 0;
            var bmp = new BitmapImage { DecodePixelWidth = px, DecodePixelType = DecodePixelType.Physical };
            await bmp.SetSourceAsync(ms.AsRandomAccessStream());
            item.Thumb = bmp;
            Log.Info($"attachment: thumb {Path.GetExtension(item.Name)} {px}px");
        }
        catch (Exception e)
        {
            Log.Info($"attachment: thumb {Path.GetExtension(item.Name)} failed: {e.Message}");
            item.Failed = true;
        }
    }

    /// <summary>
    /// The preview of a picture or a PDF (web AttachmentPreview): the name and size, Open (in its
    /// Windows app), Download and Close (Esc). A file that can't be shown says so.
    /// </summary>
    private async Task ShowPreviewAsync(Attachment a)
    {
        if (_s.Api is null || XamlRoot is null) return;
        var item = new AttachmentItem(a);
        Log.Info($"attachment: preview {Path.GetExtension(item.Name)}");
        var root = XamlRoot.Size;
        var width = Math.Max(360, root.Width - 120);
        var height = Math.Max(300, root.Height - 140);

        var dialog = new ContentDialog { XamlRoot = XamlRoot, RequestedTheme = ActualTheme, Padding = new Thickness(0) };
        dialog.Resources["ContentDialogMaxWidth"] = width + 48;
        dialog.Resources["ContentDialogMaxHeight"] = height + 48;
        dialog.Resources["ContentDialogPadding"] = new Thickness(12);

        var title = new TextBlock { Text = item.Name, Style = Settings.SettingsUi.StyleRes("BodyStrongTextBlockStyle"), TextTrimming = TextTrimming.CharacterEllipsis, VerticalAlignment = VerticalAlignment.Center };
        AutomationProperties.SetAutomationId(title, "PreviewTitle");
        var size = new TextBlock { Text = item.SizeText, Style = Settings.SettingsUi.StyleRes("CaptionTextBlockStyle"), VerticalAlignment = VerticalAlignment.Center, Foreground = Settings.SettingsUi.Res("TextFillColorSecondaryBrush") };
        Button Bar(string glyph, string? label, string name, string auto)
        {
            var content = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 6 };
            content.Children.Add(new FontIcon { Glyph = glyph, FontSize = 14 });
            if (label is not null) content.Children.Add(new TextBlock { Text = label });
            var b = new Button { Content = content, Padding = new Thickness(10, 6, 10, 6) };
            if (label is null) b.Background = new SolidColorBrush(Microsoft.UI.Colors.Transparent);
            if (label is null) b.BorderThickness = new Thickness(0);
            AutomationProperties.SetName(b, name);
            AutomationProperties.SetAutomationId(b, auto);
            ToolTipService.SetToolTip(b, name);
            return b;
        }
        var open = Bar(Glyph.NewWindow, null, Loc.Format("MailPreview_Open", item.Name), "PreviewOpen");
        var download = Bar(Glyph.Save, Loc.Get("MailPreview_Download"), Loc.Format("MailPreview_DownloadName", item.Name), "PreviewDownload");
        var close = Bar(Glyph.Cancel, null, Loc.Get("MailPreview_CloseTip"), "PreviewClose");
        AutomationProperties.SetName(close, Loc.Get("MailAct_Close"));
        open.Click += async (_, _) => await OpenAttachmentAsync(a);
        download.Click += async (_, _) =>
        {
            dialog.Hide();
            await SaveAttachmentAsAsync(a);
        };
        close.Click += (_, _) => dialog.Hide();

        var bar = new Grid { ColumnSpacing = 10 };
        foreach (var w in new[] { GridLength.Auto, GridLength.Auto, new GridLength(1, GridUnitType.Star), GridLength.Auto, GridLength.Auto, GridLength.Auto })
            bar.ColumnDefinitions.Add(new ColumnDefinition { Width = w });
        bar.ColumnDefinitions[0].MaxWidth = width * 0.6;
        var col = 0;
        foreach (var el in new FrameworkElement[] { title, size })
        {
            Grid.SetColumn(el, col++);
            bar.Children.Add(el);
        }
        col = 3;
        foreach (var el in new FrameworkElement[] { open, download, close })
        {
            Grid.SetColumn(el, col++);
            bar.Children.Add(el);
        }

        var body = new Grid { Width = width, Height = height - 56 };
        var ring = new ProgressRing { IsActive = true, Width = 28, Height = 28 };
        AutomationProperties.SetName(ring, Loc.Format("MailPreview_LoadingName", item.Name));
        body.Children.Add(ring);
        var layout = new Grid { RowSpacing = 10 };
        layout.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
        layout.RowDefinitions.Add(new RowDefinition());
        layout.Children.Add(bar);
        Grid.SetRow(body, 1);
        layout.Children.Add(body);
        dialog.Content = layout;

        void Failed(string why)
        {
            Log.Info($"attachment: preview {Path.GetExtension(item.Name)} can't be shown: {why}");
            body.Children.Clear();
            var t = new TextBlock
            {
                Text = Loc.Get("MailPreview_CantShow"),
                Foreground = Settings.SettingsUi.Res("TextFillColorSecondaryBrush"),
                HorizontalAlignment = HorizontalAlignment.Center,
                VerticalAlignment = VerticalAlignment.Center,
                TextWrapping = TextWrapping.Wrap,
            };
            AutomationProperties.SetAutomationId(t, "PreviewFailed");
            body.Children.Add(t);
        }

        async Task LoadAsync()
        {
            try
            {
                await DevReadingHookAsync("preview", CancellationToken.None);
                var file = await CachedAsync(a);
                if (item.IsImage)
                {
                    var bmp = new BitmapImage();
                    using (var stream = await file.OpenReadAsync()) await bmp.SetSourceAsync(stream);
                    // Never larger than the picture itself (web lightbox-img: max-width / max-height 100 %).
                    var scale = XamlRoot?.RasterizationScale ?? 1;
                    var img = new Image
                    {
                        Source = bmp,
                        Stretch = Stretch.Uniform,
                        MaxWidth = Math.Min(width, bmp.PixelWidth / scale),
                        MaxHeight = Math.Min(height - 56, bmp.PixelHeight / scale),
                    };
                    AutomationProperties.SetName(img, item.Name);
                    AutomationProperties.SetAutomationId(img, "PreviewImage");
                    body.Children.Clear();
                    body.Children.Add(img);
                    Log.Info($"attachment: preview {Path.GetExtension(item.Name)} shown {bmp.PixelWidth}x{bmp.PixelHeight}");
                }
                else
                {
                    // A PDF: its pages as pictures (Windows.Data.Pdf), one under the other.
                    var pdf = await Windows.Data.Pdf.PdfDocument.LoadFromFileAsync(file);
                    var pages = new StackPanel { Spacing = 12, HorizontalAlignment = HorizontalAlignment.Center };
                    var scale = XamlRoot?.RasterizationScale ?? 1;
                    var shown = (int)Math.Min(pdf.PageCount, 30u);
                    for (uint i = 0; i < shown; i++)
                    {
                        using var page = pdf.GetPage(i);
                        var pageWidth = Math.Min(width - 40, 900);
                        using var ras = new Windows.Storage.Streams.InMemoryRandomAccessStream();
                        await page.RenderToStreamAsync(ras, new Windows.Data.Pdf.PdfPageRenderOptions { DestinationWidth = (uint)(pageWidth * scale) });
                        var bmp = new BitmapImage();
                        ras.Seek(0);
                        await bmp.SetSourceAsync(ras);
                        var img = new Image { Source = bmp, Width = pageWidth, Stretch = Stretch.Uniform };
                        AutomationProperties.SetName(img, Loc.Format("MailPreview_Page", i + 1));
                        pages.Children.Add(new Border { Child = img, Background = new SolidColorBrush(Microsoft.UI.Colors.White), BorderThickness = new Thickness(1), BorderBrush = Settings.SettingsUi.Res("CardStrokeColorDefaultBrush") });
                    }
                    var scroll = new ScrollViewer { Content = pages, HorizontalScrollBarVisibility = ScrollBarVisibility.Auto };
                    AutomationProperties.SetAutomationId(scroll, "PreviewPdf");
                    AutomationProperties.SetName(scroll, item.Name);
                    body.Children.Clear();
                    body.Children.Add(scroll);
                    Log.Info($"attachment: preview .pdf shown {pdf.PageCount} pages");
                }
            }
            catch (Exception e)
            {
                Failed(SettingsText.ErrorText(e));
            }
        }

        dialog.Opened += (_, _) => _ = LoadAsync();
        await dialog.ShowAsync();
    }

    // ─────────────────────────────────────── when picker ──

    /// <summary>
    /// "Pick a date and time…": a typed time ("tomorrow 9am", "next monday", "in 3 days") with a
    /// live preview, or one of the presets (web WhenPicker). Enter picks; Up / Down move through the
    /// presets while nothing is typed. Null when cancelled.
    /// </summary>
    private async Task<DateTime?> PickWhenAsync(string title, string primary, IReadOnlyList<TimePreset> presets)
    {
        var now = DateTime.Now;
        var input = new TextBox { PlaceholderText = Loc.Get("MailWhen_Placeholder"), HorizontalAlignment = HorizontalAlignment.Stretch };
        AutomationProperties.SetName(input, Loc.Get("MailWhen_Name"));
        AutomationProperties.SetAutomationId(input, "WhenText");
        var parsedText = new TextBlock { TextWrapping = TextWrapping.Wrap };
        AutomationProperties.SetAutomationId(parsedText, "WhenParsed");
        var parsedRow = new Border
        {
            Padding = new Thickness(12, 8, 12, 8),
            CornerRadius = new CornerRadius(6),
            Background = Settings.SettingsUi.Res("SubtleFillColorSecondaryBrush"),
            Child = parsedText,
            Visibility = Visibility.Collapsed,
        };
        var list = new ListView { SelectionMode = ListViewSelectionMode.Single, IsItemClickEnabled = true, MaxHeight = 280 };
        AutomationProperties.SetName(list, title);
        AutomationProperties.SetAutomationId(list, "WhenPresets");
        foreach (var p in presets)
        {
            var row = new Grid { ColumnSpacing = 16, Tag = p };
            row.ColumnDefinitions.Add(new ColumnDefinition());
            row.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
            row.Children.Add(new TextBlock { Text = p.Label });
            var when = new TextBlock { Text = Presets.Describe(p.Local, now), Foreground = Settings.SettingsUi.Res("TextFillColorSecondaryBrush") };
            Grid.SetColumn(when, 1);
            row.Children.Add(when);
            var li = new ListViewItem { Content = row, Tag = p, HorizontalContentAlignment = HorizontalAlignment.Stretch };
            AutomationProperties.SetName(li, p.Label);
            list.Items.Add(li);
        }
        if (list.Items.Count > 0) list.SelectedIndex = 0;

        var d = new ContentDialog
        {
            XamlRoot = XamlRoot,
            Title = title,
            Content = new StackPanel { Spacing = 10, Width = 340, Children = { input, parsedRow, list } },
            PrimaryButtonText = primary,
            CloseButtonText = Loc.Get("MailAct_Cancel"),
            DefaultButton = ContentDialogButton.Primary,
            RequestedTheme = ActualTheme,
        };
        DateTime? parsed = null;
        DateTime? result = null;
        void Update()
        {
            var text = input.Text;
            parsed = SnoozeParser.Parse(text, DateTime.Now);
            var typed = text.Trim().Length > 0;
            parsedRow.Visibility = typed ? Visibility.Visible : Visibility.Collapsed;
            list.Visibility = typed ? Visibility.Collapsed : Visibility.Visible;
            parsedText.Text = parsed is { } p ? Presets.Describe(p, DateTime.Now) : Loc.Get("MailWhen_NotUnderstood");
            parsedText.Foreground = Settings.SettingsUi.Res(parsed is null ? "SystemFillColorCriticalBrush" : "TextFillColorPrimaryBrush");
            d.IsPrimaryButtonEnabled = typed ? parsed is not null : list.SelectedItem is not null;
        }
        DateTime? Chosen() => input.Text.Trim().Length > 0 ? parsed : (list.SelectedItem as FrameworkElement)?.Tag is TimePreset tp ? tp.Local : null;
        input.TextChanged += (_, _) => Update();
        input.KeyDown += (_, e) =>
        {
            if (input.Text.Length > 0 || list.Items.Count == 0) return;
            if (e.Key == Windows.System.VirtualKey.Down)
            {
                list.SelectedIndex = Math.Min(list.Items.Count - 1, list.SelectedIndex + 1);
                e.Handled = true;
            }
            else if (e.Key == Windows.System.VirtualKey.Up)
            {
                list.SelectedIndex = Math.Max(0, list.SelectedIndex - 1);
                e.Handled = true;
            }
        };
        list.ItemClick += (_, e) =>
        {
            if ((e.ClickedItem as FrameworkElement)?.Tag is TimePreset tp)
            {
                result = tp.Local;
                d.Hide();
            }
        };
        d.PrimaryButtonClick += (_, e) =>
        {
            if (Chosen() is { } when) result = when;
            else e.Cancel = true;
        };
        d.Opened += (_, _) => input.Focus(FocusState.Programmatic);
        Update();
        await d.ShowAsync();
        if (result is { } r) Log.Info($"when: picked {r:yyyy-MM-dd HH:mm}");
        return result;
    }
}
