using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Input;
using Microsoft.UI.Xaml.Media;
using Postern.App.Services;
using Postern.App.Services.Desktop;
using Postern.Core.Api;
using Postern.Core.Localization;
using Postern.Core.Models;
using Postern.Core.Rendering;
using Postern.Core.Search;
using Windows.ApplicationModel.DataTransfer;
using Windows.Storage;
using Postern.Core.Settings;

namespace Postern.App.Views;

/// <summary>
/// The reading settings in the mail window (reading pane right / bottom / off, fold read
/// messages, swipe actions, split inbox tabs), the search box with suggestions, attachments in the
/// reading pane, and what the desktop side asks the mail window for (notices, opening a thread).
/// </summary>
public sealed partial class MailPage
{
    private string _paneMode = "";
    private string _swipeKey = "";
    private SwipeItems? _leftItems, _rightItems;
    private List<(string Id, string Name)> _splits = [];
    private bool _splitsLoaded;
    private bool _suppressSplit;
    private CancellationTokenSource? _suggestCts;
    private bool _readingInit;

    private void InitReading()
    {
        _readingInit = true;
        _search.UpdateTextOnSelect = false;
        _search.GotFocus += OnSearchFocus;
        _s.MailChanged += c =>
        {
            if (c.Splits) _ = LoadSplitsAsync();
        };
        ApplyReading();
        _ = CleanAttachmentCacheAsync();
    }

    /// <summary>Settings → Appearance / Reading, applied to this window (also when changed on another device).</summary>
    private void ApplyReading()
    {
        if (!_readingInit) return;
        ApplyPaneMode(_s.Setting("readingPane", "right"));
        ApplyColumnsPane();
        ApplySwipe(Postern.Core.Settings.ListSettings.From(_s.AccountSettings));
        if (_s.SettingBool("splitInbox", false) && !_splitsLoaded) _ = LoadSplitsAsync();
        UpdateSplitTabs();
    }

    /// <summary>"Fold messages you've read" off: every message of the conversation open in the reading pane.</summary>
    /// <remarks>
    /// On a Hub with "listPower", conversations off means message lists instead (each row a message,
    /// which opens in its conversation): the reading pane then lists the messages as usual.
    /// </remarks>
    private bool ShowsWholeConversation => !_s.SettingBool("conversationView", true) && !HasListPower && (_detail?.Messages.Count(m => !m.IsDraft) ?? 0) > 1;

    // ───────────────────────────────────────────── reading pane layout ──

    private void ApplyPaneMode(string mode)
    {
        if (mode is not ("right" or "bottom" or "off")) mode = "right";
        _paneSetting = mode;
        // Too narrow (or too low) for a useful second pane: the conversation takes the list's place.
        // The stored setting stays, and comes back as the window grows.
        mode = EffectivePane(mode);
        if (mode == _paneMode) return;
        _paneMode = mode;
        Log.Info("reading pane: " + mode);
        switch (mode)
        {
            case "bottom":
                ListRow.Height = new GridLength(2, GridUnitType.Star);
                ReaderRow.Height = new GridLength(3, GridUnitType.Star);
                Place(ListPane, 1, 1, 2, new Thickness(0, 0, 8, 4));
                Place(ReaderPane, 2, 1, 2, new Thickness(0, 4, 8, 8));
                break;
            case "off":
                ListRow.Height = new GridLength(1, GridUnitType.Star);
                ReaderRow.Height = new GridLength(0);
                Place(ListPane, 1, 1, 2, new Thickness(0, 0, 8, 8));
                Place(ReaderPane, 1, 1, 2, new Thickness(0, 0, 8, 8));
                break;
            default:
                ListRow.Height = new GridLength(1, GridUnitType.Star);
                ReaderRow.Height = new GridLength(0);
                Place(ListPane, 1, 1, 1, new Thickness(0, 0, 4, 8));
                Place(ReaderPane, 1, 2, 1, new Thickness(4, 0, 8, 8));
                break;
        }
        ApplyColumnsPane();
        PlaceDivider();
        SizePanes();
        UpdatePaneVisibility();
        UpdateListChrome();
        LayoutOwn();
    }

    private static void Place(FrameworkElement e, int row, int col, int span, Thickness margin)
    {
        Grid.SetRow(e, row);
        Grid.SetColumn(e, col);
        Grid.SetColumnSpan(e, span);
        e.Margin = margin;
    }

    /// <summary>Reading pane off: the list, or the open conversation in its place with a back button.</summary>
    private void UpdatePaneVisibility()
    {
        // "Back" goes away under the focus: the list takes it (see below).
        var backFocused = XamlRoot is not null && ReferenceEquals(FocusManager.GetFocusedElement(XamlRoot), ReaderBack);
        if (_paneMode != "off")
        {
            ListPane.Visibility = Visibility.Visible;
            ReaderPane.Visibility = Visibility.Visible;
            ReaderBack.Visibility = Visibility.Collapsed;
            if (backFocused) ThreadList.Focus(FocusState.Programmatic);
            return;
        }
        var reading = Reader.Visibility == Visibility.Visible || ReaderFailed.Visibility == Visibility.Visible;
        var hadFocus = reading && ListPane.Visibility == Visibility.Visible && FocusInList();
        ListPane.Visibility = reading ? Visibility.Collapsed : Visibility.Visible;
        ReaderPane.Visibility = reading ? Visibility.Visible : Visibility.Collapsed;
        ReaderBack.Visibility = reading ? Visibility.Visible : Visibility.Collapsed;
        if (!reading && backFocused)
        {
            ListPane.UpdateLayout();
            ThreadList.Focus(FocusState.Programmatic);
        }
        // The focus goes with the eye. Left to itself Windows takes it from the hidden list to the
        // search box, which then drops its suggestions over the message.
        if (hadFocus)
        {
            ReaderPane.UpdateLayout();
            ReaderBack.Focus(FocusState.Programmatic);
        }
    }

    private bool FocusInList()
    {
        if (XamlRoot is null) return false;
        for (var e = FocusManager.GetFocusedElement(XamlRoot) as DependencyObject; e is not null; e = VisualTreeHelper.GetParent(e))
            if (e == ListPane) return true;
        return false;
    }

    private void OnReaderBack(object sender, RoutedEventArgs e)
    {
        if (_shownThreadId is not { } open) return;
        LeaveReader(open);
        _leftThreadId = null;
        ThreadList.Focus(FocusState.Programmatic);
    }

    /// <summary>The conversation, every message open (fold off), in the body view.</summary>
    private async Task RenderConversationAsync(string? remote, CancellationToken ct)
    {
        if (_s.Api is not { } api || _detail is not { } d) return;
        var messages = ShownMessages(d).Where(m => !m.IsDraft).ToList();
        // One message that is probably fake: no outside pictures anywhere on this page.
        if (messages.Any(IsDangerous)) remote = "block";
        var bodies = await Task.WhenAll(messages.Select(async m =>
        {
            try
            {
                return remote is null && d.NewestBody is { } nb && nb.MessageId == m.Id ? nb : await api.GetMessageBodyAsync(m.Id, remote, ct);
            }
            catch (PosternApiException e)
            {
                Log.Info("conversation: body " + m.Id + ": " + e.Message);
                return null;
            }
        }));
        if (ct.IsCancellationRequested || _detail != d) return;
        _links = LinkSafety.Index(string.Concat(bodies.Select(b => b?.Html)));
        ImagesShown = remote is null && bodies.Any(b => b?.RemoteContent == "blocked");
        var risky = messages.Any(IsDangerous);
        _confirmLinks = risky;
        if (risky) ImagesShown = false;
        if (ImagesShown && _shownMessage is { } sm) BuildImagesBar(sm);
        string F(Address a) => string.IsNullOrWhiteSpace(a.Name) ? a.Email : $"{a.Name} <{a.Email}>";
        var parts = messages.Select((m, i) => new MailDocument.ConversationPart(
            F(m.From),
            m.To.Count > 0 ? string.Join(", ", m.To.Select(F)) : null,
            m.Cc.Count > 0 ? string.Join(", ", m.Cc.Select(F)) : null,
            Ui.LongDate(m.Date),
            bodies[i],
            m.Attachments.Where(a => !a.Inline && !(m.Invite is not null && IsCalendar(a))).Select(a => a.Filename).ToList())).ToList();
        await InitBodyAsync();
        if (!_bodyReady) return;
        var dark = ActualTheme == ElementTheme.Dark;
        var doc = MailDocument.BuildConversation(d.Thread.Subject, parts, api.BaseUrl, dark);
        if (doc is null)
        {
            ShowBodyMessage(Loc.Get("MailRead_ConversationTooLarge"));
            return;
        }
        BodyMessagePanel.Visibility = Visibility.Collapsed;
        Body.Visibility = Visibility.Visible;
        _internalNavigation = true;
        Body.CoreWebView2.NavigateToString(doc);
        Log.Info($"reading pane: whole conversation ({messages.Count} messages)");
    }

    // ───────────────────────────────────────────── swipe actions ──

    private static (string Label, string Glyph, string Color)? SwipeLook(string action) => action switch
    {
        "archive" => (Loc.Get("MailSwipe_Archive"), Glyph.Archive, "#169873"),
        "trash" => (Loc.Get("MailSwipe_Trash"), Glyph.Delete, "#d13438"),
        "read" => (Loc.Get("MailSwipe_Read"), Glyph.Read, "#2f5fe8"),
        "flag" => (Loc.Get("MailSwipe_Star"), Glyph.Star, "#c98a06"),
        "snooze" => (Loc.Get("MailSwipe_Snooze"), Glyph.Snooze, "#7a5af8"),
        _ => null,
    };

    /// <summary>
    /// Swipes on rows (touch and pen), per the account's swipe settings: swiping left runs
    /// "swipeLeft" (its items show on the right), swiping right runs "swipeRight". Each side has a
    /// short and a long (full) swipe (swipeLeftLong / swipeRightLong, "same" = the short one's action).
    /// A SwipeControl either runs one action on a full swipe (Execute) or reveals buttons (Reveal):
    /// one action per side runs on the full swipe, as before; a full swipe of its own with no short
    /// one runs too; two different actions are revealed side by side, the long one outermost, to tap.
    /// </summary>
    private void ApplySwipe(Postern.Core.Settings.ListSettings ls)
    {
        var key = string.Join("|", ls.SwipeLeft, ls.LongLeft, ls.SwipeRight, ls.LongRight);
        if (key == _swipeKey && _leftItems is not null) return;
        _swipeKey = key;
        _rightItems = BuildSwipe(ls.SwipeLeft, ls.LongLeft);
        _leftItems = BuildSwipe(ls.SwipeRight, ls.LongRight);
        Log.Info($"swipe: left={ls.SwipeLeft}/{ls.LongLeft} right={ls.SwipeRight}/{ls.LongRight}");
        if (ThreadList.ItemsPanelRoot is { } panel)
            foreach (var c in panel.Children.OfType<ListViewItem>())
                if (c.ContentTemplateRoot is SwipeControl sc) ConfigureSwipe(sc);
    }

    private SwipeItems BuildSwipe(string shortAction, string longAction)
    {
        var hasShort = SwipeLook(shortAction) is not null;
        var hasLong = SwipeLook(longAction) is not null;
        // One action (or only a long one): a full swipe runs it. A short one alone, or two: revealed.
        var execute = shortAction == longAction || !hasShort;
        var items = new SwipeItems { Mode = execute ? SwipeMode.Execute : SwipeMode.Reveal };
        if (execute)
        {
            if (hasLong) items.Add(SwipeButton(longAction));
            return items;
        }
        items.Add(SwipeButton(shortAction));
        if (hasLong) items.Add(SwipeButton(longAction));
        return items;
    }

    private SwipeItem SwipeButton(string action)
    {
        var look = SwipeLook(action)!.Value;
        var item = new SwipeItem
        {
            Text = look.Label,
            IconSource = new FontIconSource { Glyph = look.Glyph },
            Background = Ui.Brush(look.Color),
            Foreground = new SolidColorBrush(Microsoft.UI.Colors.White),
            BehaviorOnInvoked = SwipeBehaviorOnInvoked.Close,
        };
        item.Invoked += (sender, e) => _ = OnSwipeAsync(action, e.SwipeControl);
        return item;
    }

    private void ConfigureSwipe(SwipeControl sc)
    {
        sc.LeftItems = _leftItems is { Count: > 0 } ? _leftItems : null;
        sc.RightItems = _rightItems is { Count: > 0 } ? _rightItems : null;
    }

    private void OnThreadContainerChanging(ListViewBase sender, ContainerContentChangingEventArgs args)
    {
        if (args.ItemContainer?.ContentTemplateRoot is SwipeControl sc) ConfigureSwipe(sc);
        // What a screen reader says for the row (otherwise the item's type name).
        if (args.Item is ThreadItem t && args.ItemContainer is { } c)
        {
            Microsoft.UI.Xaml.Automation.AutomationProperties.SetName(c, t.AutomationName);
            PrepareRow(c, t);
        }
    }

    private async Task OnSwipeAsync(string action, SwipeControl sc)
    {
        if (sc.DataContext is not ThreadItem t) return;
        Log.Info($"swipe: {action} on a {(t.IsMessage ? "message" : "conversation")}");
        IReadOnlyList<string> ids = [t.Key];
        switch (action)
        {
            case "archive": await Archive(ids); break;
            case "trash": await Trash(ids); break;
            case "read": await MarkRead(ids, t.IsUnread); break;
            case "flag": await Star(ids); break;
            case "snooze":
                var f = new MenuFlyout();
                var sub = SnoozeMenu(ids);
                foreach (var i in sub.Items.ToList()) { sub.Items.Remove(i); f.Items.Add(i); }
                f.ShowAt(sc);
                break;
        }
    }

    // ───────────────────────────────────────────── split inbox ──

    private async Task LoadSplitsAsync()
    {
        if (_s.Api is not { } api) return;
        try
        {
            var r = await api.GetJsonAsync("/api/v1/splits");
            var list = new List<(string, string, int)>();
            if (r?["splits"] is JsonArray a)
                foreach (var n in a)
                {
                    // Saved searches (placement "sidebar") live in the sidebar, never as inbox tabs.
                    if (n is not JsonObject o || (bool?)o["enabled"] == false || (string?)o["placement"] == "sidebar") continue;
                    var id = (string?)o["id"];
                    if (string.IsNullOrEmpty(id)) continue;
                    list.Add((id, (string?)o["name"] ?? id, (int?)o["sortOrder"] ?? 0));
                }
            _splits = list.OrderBy(x => x.Item3).Select(x => (x.Item1, x.Item2)).ToList();
            _splitsLoaded = true;
            Log.Info($"splits: {_splits.Count} enabled");
            // The tab on screen was removed: back to Everything.
            if (_query.Split is { } cur && _splits.All(x => x.Id != cur))
            {
                _query = _query with { Split = null };
                _ = ReloadListAsync(keepSelection: false);
            }
            UpdateSplitTabs();
        }
        catch (PosternApiException e)
        {
            Log.Info("splits: " + e.Message);
        }
    }

    private void UpdateSplitTabs()
    {
        if (!_readingInit) return;
        var show = _s.SettingBool("splitInbox", false) && _searchText is null && _query.View == "inbox" && _splits.Count > 0;
        SplitTabs.Visibility = show ? Visibility.Visible : Visibility.Collapsed;
        if (!show)
        {
            if (_query.Split is not null && _query.View == "inbox" && _searchText is null)
            {
                _query = _query with { Split = null };
                _ = ReloadListAsync(keepSelection: false);
            }
            return;
        }
        var counts = SplitCounts();
        _suppressSplit = true;
        try
        {
            string Label(string name, string? id)
            {
                var n = id is null ? 0 : counts?.Splits.GetValueOrDefault(id)?.Unread ?? 0;
                return n > 0 ? $"{name}  {UnreadText(n)}" : name;
            }
            var want = new List<(string? Id, string Text)> { (null, Loc.Get("MailSplit_Everything")) };
            want.AddRange(_splits.Select(x => ((string?)x.Id, Label(x.Name, x.Id))));
            var same = SplitTabs.Items.Count == want.Count && SplitTabs.Items.Select((it, i) => (it.Tag as string) == want[i].Id).All(x => x);
            if (!same)
            {
                SplitTabs.Items.Clear();
                foreach (var (id, text) in want)
                {
                    var item = new SelectorBarItem { Text = text, Tag = id };
                    AutomationProperties.SetAutomationId(item, "SplitTab-" + (id ?? "all"));
                    AutomationProperties.SetName(item, text);
                    SplitTabs.Items.Add(item);
                }
            }
            else
            {
                for (var i = 0; i < want.Count; i++)
                {
                    SplitTabs.Items[i].Text = want[i].Text;
                    AutomationProperties.SetName(SplitTabs.Items[i], want[i].Text);
                }
            }
            SplitTabs.SelectedItem = SplitTabs.Items.FirstOrDefault(i => (i.Tag as string) == _query.Split) ?? SplitTabs.Items[0];
        }
        finally
        {
            _suppressSplit = false;
        }
    }

    private Counts? SplitCounts()
    {
        var (space, mailbox) = (_query.Space, _query.Mailbox);
        if (space is null && mailbox is null) return _counts;
        var key = $"{space}|{mailbox}";
        if (_narrowAsked != key)
        {
            _narrowAsked = key;
            _ = LoadNarrowCountsAsync(key, space, mailbox);
        }
        return _narrow?.Key == key ? _narrow?.Counts : null;
    }

    private async Task LoadNarrowCountsAsync(string key, string? space, string? mailbox)
    {
        if (_s.Api is not { } api) return;
        try
        {
            var counts = await api.GetCountsAsync(space, mailbox);
            if (_narrowAsked != key) return;
            _narrow = (key, counts);
            UpdateSplitTabs();
        }
        catch (PosternApiException e)
        {
            Log.Info("counts: " + e.Message);
        }
    }

    private void OnSplitTabChanged(SelectorBar sender, SelectorBarSelectionChangedEventArgs args)
    {
        if (_suppressSplit || sender.SelectedItem is not { } item) return;
        var id = item.Tag as string;
        if (id == _query.Split) return;
        Log.Info("splits: tab " + (id ?? "everything"));
        _query = _query with { Split = id, Cursor = null };
        _ = ReloadListAsync(keepSelection: false);
    }

    // ───────────────────────────────────────────── search ──

    private void UpdateSearchPlaceholder()
    {
        if (_searchText is not null) return;
        var view = _query.View;
        var scoped = SearchModel.ScopedQuery("x", view, ScopeOverride()) != "x";
        var space = _query.Space is { } sid ? _s.State.Space(sid)?.Name : null;
        _search.PlaceholderText = scoped ? Loc.Format("MailSearch_PlaceholderScoped", _listTitle) : space is not null ? Loc.Format("MailSearch_PlaceholderSpace", space) : Loc.Get("MailSearch_PlaceholderAll");
        AutomationProperties.SetName(_search, space is not null ? Loc.Format("MailSearch_AutomationSpace", space) : Loc.Get("MailSearch_Automation"));
    }

    /// <summary>A folder is searched by its path, a tag by its name (readable in the box, like the web).</summary>
    private string? ScopeOverride()
    {
        if (_query.View.StartsWith("folder:", StringComparison.Ordinal) && _s.State.Folder(_query.View[7..]) is { } f)
            return "in:" + SearchModel.Quote(string.IsNullOrEmpty(f.Path) ? f.Name : f.Path);
        if (_query.View.StartsWith("tag:", StringComparison.Ordinal) && _s.State.Tag(_query.View[4..]) is { } t)
            return "tag:" + SearchModel.Quote(t.Name);
        return null;
    }

    private void OnSearchFocus(object sender, RoutedEventArgs e)
    {
        // Queries like from:sam are not prose: no red squiggles under them.
        if (e.OriginalSource is TextBox { IsSpellCheckEnabled: true } box) box.IsSpellCheckEnabled = false;
        // Suggestions open when asked for: a click into the box, Ctrl+F or /. Not when Windows hands it
        // the focus (at start, after a dialog, coming back from another window).
        var asked = _searchAsked;
        _searchAsked = false;
        if (!asked && !ClickedSearch((e.OriginalSource as Control)?.FocusState))
        {
            // Only the empty box's recent searches: suggestions for what was typed stay.
            if (_search.Text.Trim().Length == 0)
            {
                _search.IsSuggestionListOpen = false;
                _search.ItemsSource = null;
            }
            return;
        }
        if (_search.Text.Trim().Length == 0) ShowRecentSearches();
    }

    private void ShowRecentSearches()
    {
        var recent = DesktopSettings.RecentSearches.Select(r => new SearchSuggestion("recent", r, r)).ToList();
        if (recent.Count > 0) recent.Add(new SearchSuggestion("clear", Loc.Get("MailSearch_ClearRecent"), ""));
        _search.ItemsSource = recent.Count > 0 ? recent : null;
        _search.IsSuggestionListOpen = recent.Count > 0;
    }

    private void OnSearchTextChanged(AutoSuggestBox sender, AutoSuggestBoxTextChangedEventArgs args)
    {
        if (args.Reason != AutoSuggestionBoxTextChangeReason.UserInput) return;
        if (sender.Text.Length == 0 && _searchText is not null) EndSearch();
        _ = UpdateSuggestionsAsync(sender.Text);
    }

    /// <summary>Operators by prefix at once, then the engine's suggestions (140 ms after the last key).</summary>
    private async Task UpdateSuggestionsAsync(string value)
    {
        _suggestCts?.Cancel();
        if (value.Trim().Length == 0)
        {
            ShowRecentSearches();
            return;
        }
        var cts = _suggestCts = new CancellationTokenSource();
        var local = SearchModel.LocalSuggestions(value);
        _search.ItemsSource = local.Count > 0 ? local : null;
        if (SearchModel.CurrentToken(value).Text.Length < 1 || _s.Api is not { } api) return;
        try
        {
            await Task.Delay(140, cts.Token);
            var server = await api.SuggestAsync(value, cts.Token);
            if (cts.IsCancellationRequested || _search.Text != value) return;
            var all = SearchModel.Merge(local, server);
            _search.ItemsSource = all.Count > 0 ? all : null;
            _search.IsSuggestionListOpen = all.Count > 0;
            Log.Info($"search: {all.Count} suggestions");
        }
        catch (OperationCanceledException)
        {
        }
        catch (PosternApiException e)
        {
            Log.Info("search suggest: " + e.Message);
        }
    }

    /// <summary>Enter searches for what is typed; a suggestion picked with the arrows or a click is applied first.</summary>
    private void OnSearchSubmitted(AutoSuggestBox sender, AutoSuggestBoxQuerySubmittedEventArgs args)
    {
        if (args.ChosenSuggestion is SearchSuggestion s)
        {
            if (s.Kind == "clear")
            {
                DesktopSettings.RecentSearches = [];
                sender.ItemsSource = null;
                sender.IsSuggestionListOpen = false;
                Log.Info("search: recent searches cleared");
                return;
            }
            if (s.Kind == "recent")
            {
                SubmitSearch(s.Insert);
                return;
            }
            var next = SearchModel.ReplaceCurrentToken(sender.Text, s.Insert);
            sender.Text = next;
            if (SearchModel.Completes(s)) SubmitSearch(next);
            else
            {
                sender.Focus(FocusState.Programmatic);
                _ = UpdateSuggestionsAsync(next);
            }
            return;
        }
        var q = args.QueryText.Trim();
        if (q.Length == 0)
        {
            EndSearch();
            return;
        }
        SubmitSearch(q);
    }

    /// <param name="allMail">"Search all mail instead": no folder's mailbox, no list's scope.</param>
    private void SubmitSearch(string typed, bool allMail = false)
    {
        var q = typed.Trim();
        if (q.Length == 0) return;
        // Suggestions still on their way must not open the list over the results.
        _suggestCts?.Cancel();
        DesktopSettings.RecentSearches = SearchModel.Remember(DesktopSettings.RecentSearches, q);
        var fromView = _searchText is not null || allMail ? "search" : _query.View;
        var mailbox = allMail ? null : _searchText is not null ? _query.Mailbox
            : _query.View.StartsWith("folder:", StringComparison.Ordinal) ? _s.State.Folder(_query.View[7..])?.MailboxId ?? _query.Mailbox : _query.Mailbox;
        var scoped = SearchModel.ScopedQuery(q, fromView, fromView == "search" ? null : ScopeOverride());
        _search.Text = q;
        _search.IsSuggestionListOpen = false;
        _searchText = q;
        _query = new ThreadListQuery { View = "search", Q = scoped, Mailbox = mailbox, Space = _query.Space };
        _listTitle = Loc.Format("MailSearch_ListTitle", q);
        Log.Info("search: submitted" + (scoped != q ? " (scoped)" : ""));
        _suppressNav = true;
        NavList.SelectedItem = null;
        _suppressNav = false;
        _ = ReloadListAsync(keepSelection: false);
        // Results are next: the list takes the keyboard so J / K / Enter work straight away.
        ThreadList.Focus(FocusState.Programmatic);
    }

    // ───────────────────────────────────────────── attachments ──

    private List<Attachment> _shownAttachments = [];

    private void ShowAttachments(Message m)
    {
        var source = ShowsWholeConversation && _detail is { } d ? d.Messages.Where(x => !x.IsDraft).SelectMany(x => x.Attachments) : m.Attachments;
        // Inline pictures are part of the text; the invite's .ics is shown as the invite card.
        _shownAttachments = source.Where(a => !a.Inline && !(m.Invite is not null && IsCalendar(a))).ToList();
        var items = _shownAttachments.Select(a => new AttachmentItem(a)).ToList();
        // Pictures as thumbnails, everything else as file tiles (web Attachments: att-grid and att-list).
        var pictures = items.Where(i => i.IsImage).ToList();
        AttachmentThumbs.ItemsSource = pictures;
        AttachmentThumbs.Visibility = pictures.Count > 0 ? Visibility.Visible : Visibility.Collapsed;
        var files = items.Where(i => !i.IsImage).ToList();
        Attachments.ItemsSource = files;
        Attachments.Visibility = files.Count > 0 ? Visibility.Visible : Visibility.Collapsed;
        foreach (var p in pictures) _ = LoadThumbAsync(p, m.Id);
        var n = _shownAttachments.Count;
        var total = _shownAttachments.Sum(a => a.Size);
        AttachmentsTitle.Text = Loc.Plural("MailRead_AttachmentsTitle", n, Ui.SizeText(_shownAttachments.Any(a => a.SizeEstimated == true), total));
        SaveAllButton.Visibility = n > 1 ? Visibility.Visible : Visibility.Collapsed;
        AttachmentsArea.Visibility = n > 0 ? Visibility.Visible : Visibility.Collapsed;
    }

    private static bool IsCalendar(Attachment a) =>
        a.ContentType.StartsWith("text/calendar", StringComparison.OrdinalIgnoreCase) || a.ContentType.Equals("application/ics", StringComparison.OrdinalIgnoreCase)
        || a.Filename.EndsWith(".ics", StringComparison.OrdinalIgnoreCase);

    private static string CachePath(Attachment a) =>
        Path.Combine(AppPaths.AttachmentCache, SafeName(a.Id), SafeFile(a.Filename));

    private static string SafeFile(string name)
    {
        var n = string.Concat((string.IsNullOrWhiteSpace(name) ? "attachment" : name).Select(c => Path.GetInvalidFileNameChars().Contains(c) ? '_' : c)).Trim().TrimEnd('.');
        return n.Length == 0 ? "attachment" : n.Length > 120 ? n[..120] : n;
    }

    /// <summary>Downloads an attachment once into the app's attachment folder; returns the file.</summary>
    private async Task<StorageFile> CachedAsync(Attachment a)
    {
        var path = CachePath(a);
        if (!File.Exists(path))
        {
            Directory.CreateDirectory(Path.GetDirectoryName(path)!);
            var tmp = path + ".part";
            await using (var fs = File.Create(tmp))
                await _s.Api!.DownloadAttachmentAsync(a.Id, fs);
            File.Move(tmp, path, true);
        }
        // From the internet (also for a file cached before the mark was written): SmartScreen and
        // Office Protected View apply when it is opened.
        Postern.Core.Desktop.MarkOfTheWeb.Apply(path);
        return await StorageFile.GetFileFromPathAsync(path);
    }

    private static async Task CleanAttachmentCacheAsync()
    {
        await Task.Run(() =>
        {
            try
            {
                if (!Directory.Exists(AppPaths.AttachmentCache)) return;
                foreach (var dir in Directory.GetDirectories(AppPaths.AttachmentCache))
                    if (Directory.GetLastWriteTimeUtc(dir) < DateTime.UtcNow.AddDays(-2)) Directory.Delete(dir, true);
            }
            catch (Exception e) when (e is IOException or UnauthorizedAccessException)
            {
                Log.Info("attachments: clean: " + e.Message);
            }
        });
    }

    private async void OnAttachmentClick(object sender, ItemClickEventArgs e)
    {
        if (e.ClickedItem is not AttachmentItem item) return;
        // Pictures and PDFs are previewed here (web AttachmentPreview); Office files, text and the
        // like with Windows' own preview handler where it has one; other files open in their app.
        if (item.Attachment.IsMessage) OpenAttachedMessage(item.Attachment);
        else if (item.IsPreviewable) await ShowPreviewAsync(item.Attachment);
        else if (!await ShowShellPreviewAsync(item.Attachment)) await OpenAttachmentAsync(item.Attachment);
    }

    /// <summary>Windows' preview handler for the file's type (as in Explorer's preview pane), in its own window; false when there is none.</summary>
    private async Task<bool> ShowShellPreviewAsync(Attachment a)
    {
        if (Services.Desktop.ShellPreview.HandlerFor(a.Filename) is not { } handler) return false;
        try
        {
            var file = await CachedAsync(a);
            Log.Info($"attachment: shell preview {Path.GetExtension(a.Filename)}");
            ShellPreviewWindow.Show(file.Path, a.Filename, handler, () => OpenAttachmentAsync(a), () => SaveAttachmentAsAsync(a));
            return true;
        }
        catch (Exception e) when (e is PosternApiException or IOException or UnauthorizedAccessException)
        {
            Log.Info("attachment: " + e.Message);
            ShowNote(Loc.Format("MailRead_OpenAttachmentFailed", SettingsText.ErrorText(e)), error: true);
            return true;
        }
    }

    /// <summary>Opens the attachment in the app Windows uses for its type (Windows itself refuses programs).</summary>
    private async Task OpenAttachmentAsync(Attachment a)
    {
        try
        {
            var file = await CachedAsync(a);
            var ok = await Windows.System.Launcher.LaunchFileAsync(file, new Windows.System.LauncherOptions { DisplayApplicationPicker = false });
            Log.Info($"attachment: open {Path.GetExtension(a.Filename)} -> {ok}");
            if (!ok) ShowNote(Loc.Format("MailRead_OpenFailedWindows", a.Filename), error: true);
        }
        catch (Exception e) when (e is PosternApiException or IOException or UnauthorizedAccessException)
        {
            Log.Info("attachment: " + e.Message);
            ShowNote(Loc.Format("MailRead_OpenAttachmentFailed", SettingsText.ErrorText(e)), error: true);
        }
    }

    private async Task SaveAttachmentAsAsync(Attachment a)
    {
        var ext = Path.GetExtension(a.Filename);
        if (string.IsNullOrEmpty(ext)) ext = ".bin";
        string? path;
        try
        {
            path = await Pickers.SaveAsync(_windowHandle(), Path.GetFileNameWithoutExtension(a.Filename), Loc.Format("MailRead_FileType", ext.TrimStart('.').ToUpperInvariant()), ext);
        }
        catch (Exception e)
        {
            Log.Info("attachment: save as: " + e.Message);
            ShowNote(Loc.Format("MailRead_SaveAttachmentFailed", SettingsText.ErrorText(e)), error: true);
            return;
        }
        if (path is null) return;
        try
        {
            await using (var stream = new FileStream(path, FileMode.Create, FileAccess.Write, FileShare.None))
                await _s.Api!.DownloadAttachmentAsync(a.Id, stream);
            Postern.Core.Desktop.MarkOfTheWeb.Apply(path);
            Log.Info("attachment: saved as " + Path.GetExtension(path));
            ShowNote(Loc.Format("MailRead_SavedFile", Path.GetFileName(path)));
        }
        catch (Exception e) when (e is PosternApiException or IOException or UnauthorizedAccessException)
        {
            Log.Info("attachment: " + e.Message);
            ShowNote(Loc.Format("MailRead_SaveAttachmentFailed", SettingsText.ErrorText(e)), error: true);
        }
    }

    private async void OnSaveAllAttachments(object sender, RoutedEventArgs e)
    {
        var list = _shownAttachments.ToList();
        if (list.Count == 0) return;
        try
        {
            var folder = await Pickers.FolderAsync(_windowHandle());
            if (folder is null)
            {
                Log.Info("attachments: save all cancelled");
                return;
            }
            await SaveAllToAsync(list, folder);
        }
        catch (Exception ex)
        {
            Log.Info($"attachments: save all: {ex.GetType().Name} 0x{ex.HResult:x8} {ex.Message}");
            ShowNotice(Loc.Format("MailRead_SaveAllFailed", SettingsText.ErrorText(ex)), error: true);
        }
    }

    /// <summary>Every attachment into a folder; a name that is taken gets " (2)" and so on.</summary>
    private async Task SaveAllToAsync(IReadOnlyList<Attachment> list, string dir)
    {
        var saved = 0;
        foreach (var a in list)
        {
            try
            {
                var name = SafeFile(a.Filename);
                var path = Path.Combine(dir, name);
                for (var i = 2; File.Exists(path); i++)
                    path = Path.Combine(dir, $"{Path.GetFileNameWithoutExtension(name)} ({i}){Path.GetExtension(name)}");
                await using (var fs = File.Create(path))
                    await _s.Api!.DownloadAttachmentAsync(a.Id, fs);
                Postern.Core.Desktop.MarkOfTheWeb.Apply(path);
                saved++;
            }
            catch (Exception e) when (e is PosternApiException or IOException or UnauthorizedAccessException)
            {
                Log.Info("attachment: save all: " + e.Message);
            }
        }
        Log.Info($"attachments: saved {saved} of {list.Count}");
        ShowNote(saved == list.Count ? Loc.Plural("MailRead_SavedAttachments", saved) : Loc.Format("MailRead_SavedPartial", saved, list.Count), error: saved < list.Count);
    }

    private void OnAttachmentContextRequested(UIElement sender, ContextRequestedEventArgs e)
    {
        if ((e.OriginalSource as FrameworkElement)?.DataContext is not AttachmentItem item) return;
        e.Handled = true;
        var f = new MenuFlyout();
        if (item.Attachment.IsMessage)
            f.Items.Add(Item(Loc.Get("MailRead_AttachmentOpen"), Glyph.NewWindow, () => { OpenAttachedMessage(item.Attachment); return Task.CompletedTask; }, auto: "AttachmentOpen"));
        else
            f.Items.Add(Item(Loc.Get("MailRead_AttachmentOpen"), Glyph.NewWindow, () => OpenAttachmentAsync(item.Attachment), auto: "AttachmentOpen"));
        f.Items.Add(Item(Loc.Get("MailRead_AttachmentSaveAs"), Glyph.Save, () => SaveAttachmentAsAsync(item.Attachment), auto: "AttachmentSaveAs"));
        if (_shownAttachments.Count > 1)
            f.Items.Add(Item(Loc.Get("MailRead_AttachmentSaveAll"), Glyph.Save, () => { OnSaveAllAttachments(this, new RoutedEventArgs()); return Task.CompletedTask; }, auto: "AttachmentSaveAll"));
        if (_shownMessage is { } shown && !ShowsWholeConversation && shown.Attachments.Any(a => !a.Inline))
            f.Items.Add(Item(Loc.Get("MailRead_SaveZip"), "\uF012", () => SaveZipAsync(shown), auto: "AttachmentSaveZip"));
        if (e.TryGetPosition(sender, out var p)) f.ShowAt(sender, p);
        else f.ShowAt(e.OriginalSource as FrameworkElement ?? sender as FrameworkElement);
    }

    /// <summary>Drag an attachment out to Explorer or another app: the file is downloaded when it is dropped.</summary>
    private void OnAttachmentDragStarting(object sender, DragItemsStartingEventArgs e)
    {
        var items = e.Items.OfType<AttachmentItem>().ToList();
        if (items.Count == 0 || _s.Api is null)
        {
            e.Cancel = true;
            return;
        }
        e.Data.RequestedOperation = DataPackageOperation.Copy;
        e.Data.Properties.Title = items[0].Name;
        e.Data.SetDataProvider(StandardDataFormats.StorageItems, async request =>
        {
            var deferral = request.GetDeferral();
            try
            {
                var files = new List<IStorageItem>();
                foreach (var i in items) files.Add(await CachedAsync(i.Attachment));
                request.SetData(files);
                Log.Info($"attachment: dragged out {files.Count}");
            }
            catch (Exception ex)
            {
                Log.Info("attachment: drag: " + ex.Message);
            }
            finally
            {
                deferral.Complete();
            }
        });
    }

    // ───────────────────────────────────────────── for the desktop side ──

    /// <summary>A notice in the mail window's snackbar (also for the pairing dialog's results).</summary>
    public void ShowNotice(string text, bool error = false, int? ms = null, string? actionLabel = null, Func<Task>? action = null) =>
        ShowNote(text, error, ms, actionLabel, action);

    /// <summary>New mail while the user is looking at the window: a notice with Open (web: the in-app toast).</summary>
    public void ShowNotification(MailNotification n, Func<Task>? open)
    {
        var text = string.IsNullOrWhiteSpace(n.Body) ? n.Title : $"{n.Title}: {n.Body}";
        if (n.Kind == "sendFailed") ShowNote(text, error: true, ms: 5000);
        else ShowNote(text, ms: 5000, actionLabel: open is null ? null : Loc.Get("MailRead_AttachmentOpen"), action: open);
    }

    /// <summary>Opens a conversation from outside (a notification): selected in the list when it is there.</summary>
    public async Task ShowThreadAsync(string threadId)
    {
        if (_threads?.FirstOrDefault(t => t.Id == threadId) is null && _searchText is null && _query.View != "inbox") SelectNav("view:inbox");
        await OpenThreadAsync(threadId);
    }

    public Task ReplyToThreadAsync(string threadId) => ComposeForThreadAsync(threadId, _s.Setting("defaultReply", "reply") == "replyAll" ? "replyAll" : "reply");

    public void GoInbox()
    {
        if (_searchText is not null) EndSearch();
        SelectNav("view:inbox");
    }
}

/// <summary>One attachment in the reading pane.</summary>
public sealed class AttachmentItem(Attachment a) : System.ComponentModel.INotifyPropertyChanged
{
    public Attachment Attachment { get; } = a;
    public string Name => string.IsNullOrWhiteSpace(Attachment.Filename) ? Loc.Get("MailRead_Attachment") : Attachment.Filename;
    public bool IsImage => Attachment.ContentType.StartsWith("image/", StringComparison.OrdinalIgnoreCase);
    /// <summary>Shown in the preview (web: image/* and application/pdf).</summary>
    public bool IsPreviewable => IsImage || Attachment.ContentType.Equals("application/pdf", StringComparison.OrdinalIgnoreCase);
    public string PreviewName => Loc.Format("MailRead_PreviewName", Name);

    public event System.ComponentModel.PropertyChangedEventHandler? PropertyChanged;
    private ImageSource? _thumb;
    private bool _loading = true, _failed;

    /// <summary>The picture's thumbnail, once it is here.</summary>
    public ImageSource? Thumb
    {
        get => _thumb;
        set
        {
            _thumb = value;
            _loading = false;
            Changed(nameof(Thumb), nameof(Loading), nameof(Paper));
        }
    }

    public bool Loading => _loading;

    /// <summary>White behind the picture: some draw only black lines on nothing.</summary>
    public Visibility Paper => _thumb is null ? Visibility.Collapsed : Visibility.Visible;

    /// <summary>The thumbnail couldn't be loaded: a picture-off icon instead (web ImageOff).</summary>
    public bool Failed
    {
        get => _failed;
        set
        {
            _failed = value;
            _loading = false;
            Changed(nameof(Failed), nameof(FailedVisibility), nameof(Loading));
        }
    }

    public Visibility FailedVisibility => _failed ? Visibility.Visible : Visibility.Collapsed;

    private void Changed(params string[] names)
    {
        foreach (var n in names) PropertyChanged?.Invoke(this, new System.ComponentModel.PropertyChangedEventArgs(n));
    }

    public string SizeText => Ui.SizeText(Attachment.SizeEstimated == true, Attachment.Size);
    public string AutomationName => $"{Name}, {SizeText}";
    public string Tooltip => Loc.Format(IsPreviewable ? "MailRead_AttachmentTipPreview" : "MailRead_AttachmentTip", Name);

    private string Kind
    {
        get
        {
            var t = Attachment.ContentType.ToLowerInvariant();
            var ext = Path.GetExtension(Name).ToLowerInvariant();
            if (t.StartsWith("image/", StringComparison.Ordinal)) return "image";
            if (t == "application/pdf" || ext == ".pdf") return "pdf";
            if (ext is ".doc" or ".docx" or ".odt" or ".rtf" || t.Contains("word")) return "doc";
            if (ext is ".xls" or ".xlsx" or ".csv" or ".ods" || t.Contains("sheet") || t.Contains("excel")) return "sheet";
            if (ext is ".ppt" or ".pptx" or ".key" or ".odp" || t.Contains("presentation")) return "slides";
            if (ext is ".zip" or ".7z" or ".rar" or ".gz" or ".tar" || t.Contains("zip") || t.Contains("compressed")) return "archive";
            if (t.StartsWith("audio/", StringComparison.Ordinal)) return "audio";
            if (t.StartsWith("video/", StringComparison.Ordinal)) return "video";
            if (t.StartsWith("text/calendar", StringComparison.Ordinal) || ext == ".ics") return "calendar";
            return "file";
        }
    }

    public string Glyph => Kind switch
    {
        "image" => "",
        "pdf" => "",
        "doc" => "",
        "sheet" => "",
        "slides" => "",
        "archive" => "",
        "audio" => "",
        "video" => "",
        "calendar" => "",
        _ => "",
    };

    public Brush TypeBrush => Ui.Brush(Kind switch
    {
        "image" => "#0e7490",
        "pdf" => "#d13438",
        "doc" => "#2b579a",
        "sheet" => "#217346",
        "slides" => "#c43e1c",
        "archive" => "#8a6d3b",
        "audio" or "video" => "#7a5af8",
        "calendar" => "#2f5fe8",
        _ => "#6b7280",
    });
}
