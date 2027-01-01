using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Input;
using Microsoft.Web.WebView2.Core;
using Postern.App.Services;
using Postern.Core.Api;
using Postern.Core.Localization;
using Postern.Core.Models;
using Postern.Core.Rendering;
using Postern.Core.Search;
using Postern.Core.State;
using Postern.Core.Settings;

namespace Postern.App.Views;

/// <summary>
/// The mail window's content: navigation pane (views, spaces, mailboxes with their colours and
/// folders), conversation list, reading pane. Read-only in this first slice.
/// </summary>
public sealed partial class MailPage : UserControl
{
    private static Task<CoreWebView2Environment>? _bodyEnvironment;

    private readonly AppSession _s;
    private readonly AutoSuggestBox _search;
    private readonly Func<nint> _windowHandle;
    private readonly HashSet<string> _collapsed = [];
    private readonly List<NavItem> _nav = [];
    private NavItem? _currentNav;
    private string? _followWait;
    private ThreadListQuery _query = new() { View = "inbox" };
    private string _listTitle = Loc.Get("MailNav_Inbox");
    private ThreadCollection? _threads;
    private CancellationTokenSource? _listCts;
    private CancellationTokenSource? _readerCts;
    private CancellationTokenSource? _refreshDebounce;
    private Counts? _counts;
    // The section tabs of a list narrowed to a space or an account have counts of their own.
    private (string Key, Counts Counts)? _narrow;
    private string? _narrowAsked;
    private bool _suppressNav;
    private bool _suppressThread;
    private bool _restarting;
    private string? _shownThreadId;
    private ThreadDetail? _detail;
    private Message? _shownMessage;
    private bool _bodyReady;
    private bool _internalNavigation;
    private string _lastBodyResult = "none";
    private string? _searchText;
    private int _draftCount, _outboxCount, _outboxFailed;
    private bool _listFocused;

    public event Action? SignOutRequested;
    /// <summary>Where the user is ("Inbox", a folder, "Search"), for the window title.</summary>
    public event Action<string>? PlaceChanged;
    /// <summary>A conversation was opened in the reading pane (id, subject): the jump list's "Recent".</summary>
    public event Action<string, string?>? ThreadOpened;

    /// <param name="search">The search box (in the window's title bar).</param>
    /// <param name="windowHandle">The window's HWND, for the save dialog.</param>
    public MailPage(AppSession session, AutoSuggestBox search, Func<nint> windowHandle)
    {
        _s = session;
        _search = search;
        _windowHandle = windowHandle;
        InitializeComponent();
        UpdateAccountLine();

        _s.NavigationChanged += BuildNav;
        _s.MailChanged += OnMailChanged;
        _s.ConnectionChanged += UpdateConnectionBar;
        _search.QuerySubmitted += OnSearchSubmitted;
        _search.TextChanged += OnSearchTextChanged;
        _search.GettingFocus += OnSearchGettingFocus;
        _search.PointerEntered += OnSearchPointerEntered;
        _search.PointerExited += OnSearchPointerExited;
        ComposeWindow.Notice += OnComposeNotice;
        InitComposePlace();
        Services.Desktop.DesktopSettings.ComposePlaceChanged += OnComposePlaceChanged;
        Services.Updates.Updater.Current.Changed += UpdateUpdateLink;
        UpdateUpdateLink();
        Unloaded += (_, _) =>
        {
            Services.Updates.Updater.Current.Changed -= UpdateUpdateLink;
            ComposeWindow.Notice -= OnComposeNotice;
            if (ComposeWindow.Placer == PlaceCompose) ComposeWindow.Placer = null;
            Services.Desktop.DesktopSettings.ComposePlaceChanged -= OnComposePlaceChanged;
            _s.NavigationChanged -= BuildNav;
            _s.MailChanged -= OnMailChanged;
            _s.ConnectionChanged -= UpdateConnectionBar;
            _search.QuerySubmitted -= OnSearchSubmitted;
            _search.TextChanged -= OnSearchTextChanged;
            _search.GettingFocus -= OnSearchGettingFocus;
            _search.PointerEntered -= OnSearchPointerEntered;
            _search.PointerExited -= OnSearchPointerExited;
            _search.GotFocus -= OnSearchFocus;
        };
        Loaded += async (_, _) => await InitBodyAsync();
        // Ctrl+, opens Settings (VirtualKey has no name for the comma key, so not in XAML).
        var settingsKey = new KeyboardAccelerator { Key = (Windows.System.VirtualKey)188, Modifiers = Windows.System.VirtualKeyModifiers.Control };
        settingsKey.Invoked += (_, e) => { e.Handled = true; Settings.SettingsView.Open(_s); };
        KeyboardAccelerators.Add(settingsKey);

        InitActions();
        InitReading();
        InitAdaptive();
        InitFolderNotify();
        InitList();
        InitColumns();
        InitRisk();
        InitThread();
        InitDepth();
        InitSearchDepth();
        InitSavedSearches();
        InitQuickSteps();
        InitFeatures();
#if DEBUG
        AddDropHook();
#endif
        BuildNav();
        SelectNav("view:inbox");
        _ = LoadCountsAsync();
        _ = LoadDraftCountsAsync();
        UpdateConnectionBar();
    }

    // ───────────────────────────────────────────── status ──

    public void SetRestarting(bool restarting)
    {
        _restarting = restarting;
        UpdateConnectionBar();
        if (!restarting) _ = ReloadListAsync(keepSelection: true);
    }

    private void UpdateConnectionBar()
    {
        var broken = _s.State.Mailboxes.FirstOrDefault(m => m.Status == "auth_error");
        if (_restarting)
            ShowBar(InfoBarSeverity.Warning, Loc.Get("MailBar_ReconnectingTitle"), Loc.Get("MailBar_ReconnectingMessage"), null);
        else if (_s.IsUpdatingHub)
            ShowBar(InfoBarSeverity.Informational, Loc.Get("MailBar_HubUpdatingTitle"), "", null);
        else if (!_s.HubOnline)
            ShowBar(InfoBarSeverity.Informational, Loc.Get("MailBar_HubOfflineTitle"), Loc.Get("MailBar_HubOfflineMessage"), null);
        else if (broken is not null)
            ShowBar(InfoBarSeverity.Warning, Loc.Format("MailBar_SignInAgainTitle", broken.Email),
                broken.StatusMessage ?? Loc.Get("MailBar_SignInAgainMessage"), (Loc.Get("MailBar_OpenHub"), OpenHub));
        else
            ConnectionBar.IsOpen = false;
        UpdateSyncStatus();
    }

    /// <summary>The sidebar's "Downloading mail" line: shown while a mailbox is still fetching its mail.</summary>
    private void UpdateSyncStatus()
    {
        var busy = _s.State.Mailboxes.Where(m => m.Status is "connecting" or "backfilling").ToList();
        if (busy.Count == 0 || !_s.HubOnline)
        {
            SyncStatus.Visibility = Visibility.Collapsed;
            return;
        }
        var pct = ListModel.SyncPercent(_s.State.Mailboxes);
        var connecting = busy.All(m => m.Status == "connecting");
        SyncStatusText.Text = connecting ? Loc.Get("MailNav_Connecting") : Loc.Plural("MailNav_Downloading", busy.Count, busy[0].Email);
        SyncStatusPercent.Text = connecting ? "" : Loc.Format("MailNav_Percent", pct);
        SyncStatusBar.IsIndeterminate = connecting;
        SyncStatusBar.Value = pct;
        var tip = string.Join("\n", busy.Select(m => m.Status == "connecting" ? Loc.Format("MailNav_SyncTipConnecting", m.Email) : Loc.Format("MailNav_SyncTipProgress", m.Email, Math.Round(m.Backfill.Progress * 100))));
        ToolTipService.SetToolTip(SyncStatus, tip);
        AutomationProperties.SetName(SyncStatus, connecting ? Loc.Get("MailNav_Connecting") : Loc.Format("MailNav_DownloadingAutomation", pct));
        SyncStatus.Visibility = Visibility.Visible;
    }

    /// <summary>The account at the foot of the sidebar: the person, then their Hub's name (its address in the tooltip).</summary>
    private void UpdateAccountLine()
    {
        var user = _s.State.User;
        AccountName.Text = user?.Name is { Length: > 0 } n ? n : user?.Email ?? "";
        var hubName = _s.State.Hub?.Name is { Length: > 0 } h ? h : _s.Account.HubName;
        var host = _s.Account.Hub.Host;
        PlusWordmark.SetName(AccountHub, string.IsNullOrEmpty(hubName) ? host : hubName);
        var tip = string.Join("\n", new[] { user?.Email, string.IsNullOrEmpty(hubName) ? host : $"{hubName} · {host}" }.Where(t => !string.IsNullOrEmpty(t)));
        ToolTipService.SetToolTip(AccountButton, tip);
        AutomationProperties.SetName(AccountButton, Loc.Format("MailNav_AccountAutomation", AccountName.Text, tip.Replace("\n", ", ")));
    }

    private void ShowBar(InfoBarSeverity severity, string title, string message, (string Label, Action Act)? action)
    {
        ConnectionBar.Severity = severity;
        ConnectionBar.Title = title;
        ConnectionBar.Message = message;
        if (action is { } a)
        {
            var b = new Button { Content = a.Label };
            b.Click += (_, _) => a.Act();
            ConnectionBar.ActionButton = b;
        }
        else ConnectionBar.ActionButton = null;
        ConnectionBar.IsOpen = true;
    }

    // ───────────────────────────────────────── navigation ──

    private static string FolderGlyph(string role) => role switch
    {
        FolderRoles.Inbox => "",
        FolderRoles.Sent => "",
        FolderRoles.Drafts => "",
        FolderRoles.Archive => "",
        FolderRoles.Trash => "",
        FolderRoles.Spam => "",
        FolderRoles.Starred => "",
        FolderRoles.Important => "",
        FolderRoles.All => "",
        _ => "",
    };

    private string UnreadText(int n) => n > 0 ? (n > 999 ? "999+" : n.ToString(System.Globalization.CultureInfo.CurrentCulture)) : "";

    private void BuildNav()
    {
        var state = _s.State;
        var items = new List<NavItem>();
        int ViewUnread(string v) => _counts?.Views.GetValueOrDefault(v)?.Unread ?? 0;
        void View(string id, string label, string glyph, bool unread) => items.Add(new NavItem
        {
            Kind = NavKind.View, Key = "view:" + id, Label = label, Title = label, Glyph = glyph,
            Unread = unread ? UnreadText(ViewUnread(id)) : "",
            Query = new ThreadListQuery { View = id },
        });
        // The web's UNIFIED_VIEWS order; Drafts and Scheduled (not conversation lists) before Sent,
        // with how many they hold; Screener only while it is on; Scheduled only when something is in it.
        void Special(string id, string label, string glyph, int n, string kind) => items.Add(new NavItem
        {
            Kind = NavKind.View, Key = "view:" + id, Label = label, Title = label, Glyph = glyph,
            Unread = n > 0 ? UnreadText(n) : "", CountKind = kind,
            Query = new ThreadListQuery { View = id },
        });
        View("inbox", Loc.Get("MailNav_Inbox"), "\uE715", true);
        View("starred", Loc.Get("MailNav_Starred"), "\uE734", true);
        View("snoozed", Loc.Get("MailNav_Snoozed"), "\uE823", true);
        View("followups", Loc.Get("MailNav_Followups"), "\uEA8F", true);
        if (_s.SettingBool("screener", false)) View("screener", Loc.Get("MailNav_Screener"), "\uE8FA", true);
        Special("drafts", Loc.Get("MailNav_Drafts"), "\uE70F", _draftCount, "items");
        if (_outboxCount + _outboxFailed > 0 || _query.View == "scheduled")
            Special("scheduled", Loc.Get("MailNav_Scheduled"), "\uE916", _outboxFailed > 0 ? _outboxFailed : _outboxCount, _outboxFailed > 0 ? "failed" : "items");
        View("sent", Loc.Get("MailNav_Sent"), "\uE724", false);
        View("all", Loc.Get("MailNav_AllMail"), "\uE8F1", false);
        View("archive", Loc.Get("MailNav_Archive"), "\uE7B8", false);
        View("spam", Loc.Get("MailNav_Spam"), "\uE7BA", false);
        View("trash", Loc.Get("MailNav_Trash"), "\uE74D", false);
        // Not a list: opens Settings → Subscriptions (every mailing list and newsletter).
        items.Add(new NavItem { Kind = NavKind.View, Key = "open:subscriptions", Label = Loc.Get("MailNav_Subscriptions"), Title = Loc.Get("MailNav_Subscriptions"), Glyph = "\uE7BC" });
        AddAttachmentsNav(items);
        AddFavorites(items);
        AddSavedSearches(items);

        if (state.Spaces.Count > 0)
        {
            items.Add(new NavItem { Kind = NavKind.Section, Key = "section:spaces", Label = Loc.Get("MailNav_Spaces") });
            foreach (var sp in state.Spaces)
                items.Add(new NavItem
                {
                    Kind = NavKind.Space, Key = "space:" + sp.Id, Label = sp.Name, Title = sp.Name, Marker = Ui.Brush(sp.Color),
                    Query = new ThreadListQuery { View = "inbox", Space = sp.Id },
                });
        }

        if (state.Tags.Count > 0)
        {
            items.Add(new NavItem { Kind = NavKind.Section, Key = "section:tags", Label = Loc.Get("MailNav_Tags") });
            foreach (var tag in state.Tags)
                items.Add(new NavItem
                {
                    Kind = NavKind.Tag, Key = "tag:" + tag.Id, TagId = tag.Id, Label = tag.Name, Title = tag.Name, Marker = Ui.Brush(tag.Color),
                    Unread = UnreadText(_counts?.Tags.GetValueOrDefault(tag.Id)?.Unread ?? 0),
                    Query = new ThreadListQuery { View = "tag:" + tag.Id },
                });
        }

        // The heading stays without mailboxes too: its "+" adds the first one.
        items.Add(new NavItem { Kind = NavKind.Section, Key = "section:mailboxes", Label = Loc.Get("MailNav_Mailboxes"), SectionAction = Loc.Get("MailNav_AddMailbox") });
        if (state.Mailboxes.Count > 0)
        {
            foreach (var mb in state.Mailboxes)
            {
                var (problem, needsYou) = MailboxProblem(Seen(mb));
                var expanded = !_collapsed.Contains(mb.Id);
                items.Add(new NavItem
                {
                    // Its inbox, narrowed to it: the list says "Inbox" with an "Only {email}" chip (web).
                    Kind = NavKind.Mailbox, Key = "mailbox:" + mb.Id, MailboxId = mb.Id, Label = mb.Email, Title = Loc.Get("MailNav_Inbox"),
                    Marker = Ui.Brush(mb.Color), Expandable = true, Expanded = expanded,
                    Problem = problem, ProblemIsError = needsYou,
                    Unread = UnreadText(_counts?.Mailboxes.GetValueOrDefault(mb.Id)?.InboxUnread ?? 0),
                    Query = new ThreadListQuery { View = "inbox", Mailbox = mb.Id },
                });
                if (!expanded) continue;
                // The folder tree (system folders, each with what is inside it, then the user's own); hidden ones when shown.
                foreach (var (f, depth) in FolderModel.SidebarOrder(state.AllFolders.Where(f => f.MailboxId == mb.Id && (ShowHiddenFolders || !f.Hidden))))
                {
                    var showUnread = FolderRoles.ShowsUnread(f.Role);
                    items.Add(new NavItem
                    {
                        Kind = NavKind.Folder, Key = "folder:" + f.Id, FolderId = f.Id, MailboxId = mb.Id, Label = f.Title, Title = $"{f.Title} · {mb.Email}",
                        Glyph = FolderGlyph(f.Role), Indent = new Thickness(14 + depth * 14, 0, 0, 0),
                        Unread = showUnread ? UnreadText(f.UnreadCount) : "",
                        Query = f.Selectable ? new ThreadListQuery { View = "folder:" + f.Id } : null,
                        Tint = string.IsNullOrEmpty(f.Color) ? null : Ui.Brush(f.Color), Dimmed = f.Hidden,
                    });
                }
            }
        }

        foreach (var i in items) i.Compact = Rail;
        if (ReferenceEquals(NavList.ItemsSource, _nav) && _nav.Select(i => i.Key).SequenceEqual(items.Select(i => i.Key)))
        {
            // Same rows, new counts or names: update them where they are, so the list doesn't redraw
            // and jump (it used to on every count change, all through a sync and on every opened mail).
            for (var i = 0; i < items.Count; i++) _nav[i].Take(items[i]);
        }
        else
        {
            _nav.Clear();
            _nav.AddRange(items);
            _suppressNav = true;
            var scroll = FindChild<ScrollViewer>(NavList);
            var offset = scroll?.VerticalOffset ?? 0;
            NavList.ItemsSource = null;
            NavList.ItemsSource = _nav;
            if (_currentNav is not null && _searchText is null)
                NavList.SelectedItem = _nav.FirstOrDefault(i => i.Key == _currentNav.Key);
            _suppressNav = false;
            // A mailbox's folders shown or hidden, a tag added: keep the place in the list.
            if (scroll is not null && offset > 0)
                DispatcherQueue.TryEnqueue(Microsoft.UI.Dispatching.DispatcherQueuePriority.Low, () => scroll.ChangeView(null, offset, null, true));
        }
        // The row on screen as it is now: the header's "N unread" reads its count.
        if (_currentNav is { } shownNav && _nav.FirstOrDefault(i => i.Key == shownNav.Key) is { } rebuilt) _currentNav = rebuilt;
        UpdateListSubtitle();
        UpdateConnectionBar();
        UpdateAccountLine();
        AccountAvatar.Address = _s.State.User is { } me ? new Address { Name = me.Name, Email = me.Email } : null;
        UpdateListChrome();
        // The space, tag, folder or mailbox on screen was deleted (here or on another device): back to the Inbox.
        // A folder that was renamed or moved (new id on IMAP) is followed instead (MailPage.Folders.cs).
        if (_currentNav is { Kind: NavKind.Space or NavKind.Tag or NavKind.Folder or NavKind.Favorite or NavKind.Mailbox } gone && _nav.All(i => i.Key != gone.Key))
        {
            var follow = FollowFolder(gone);
            if (follow == "")
            {
                if (_followWait != gone.Key) GiveUpFollowing(gone);
                _followWait = gone.Key;
                return;
            }
            _followWait = null;
            Log.Info(follow is null ? $"nav: {gone.Kind} is gone, showing the Inbox" : $"nav: {gone.Kind} moved, following it");
            _currentNav = null;
            DispatcherQueue.TryEnqueue(() => SelectNav(follow ?? "view:inbox"));
        }
        else RememberShownFolder();
    }

    private void SelectNav(string key)
    {
        var item = _nav.FirstOrDefault(i => i.Key == key);
        if (item is not null) NavList.SelectedItem = item;
    }

    /// <summary>What is wrong with a mailbox: the Hub's sentence, else ours; (null, false) when it works.</summary>
    private static (string? Text, bool NeedsYou) MailboxProblem(Mailbox m) => m.Status is "auth_error" or "degraded"
        ? (string.IsNullOrWhiteSpace(m.StatusMessage)
            ? Loc.Get(m.Status == "auth_error" ? "MailNav_ProblemAuth" : "MailNav_ProblemDegraded")
            : m.StatusMessage.Trim(), m.Status == "auth_error")
        : (null, false);

    /// <summary>A click on a mailbox's "!": what is wrong, and the way to fix it.</summary>
    private void OnNavProblem(object sender, RoutedEventArgs e)
    {
        if (sender is not FrameworkElement { DataContext: NavItem { MailboxId: { } id, Problem: { } problem } item } anchor) return;
        var signIn = item.ProblemIsError;
        var flyout = new Flyout();
        var panel = new StackPanel { Spacing = 10, MaxWidth = 300 };
        panel.Children.Add(new TextBlock { Text = item.Label, FontWeight = Microsoft.UI.Text.FontWeights.SemiBold, TextWrapping = TextWrapping.Wrap });
        var text = new TextBlock { Text = problem, TextWrapping = TextWrapping.Wrap };
        AutomationProperties.SetAutomationId(text, "NavProblemText");
        panel.Children.Add(text);
        var fix = new Button { Content = Loc.Get(signIn ? "MailNav_ProblemSignIn" : "MailNav_ProblemSettings"), Style = (Style)Application.Current.Resources["AccentButtonStyle"] };
        AutomationProperties.SetAutomationId(fix, "NavProblemFix");
        fix.Click += (_, _) =>
        {
            flyout.Hide();
            Settings.SettingsView.Open(_s, (signIn ? "mailboxes/reconnect:" : "mailboxes/show:") + id);
        };
        panel.Children.Add(fix);
        flyout.Content = panel;
        flyout.ShowAt(anchor);
    }

    private void OnNavSelectionChanged(object sender, SelectionChangedEventArgs e)
    {
        if (_suppressNav) return;
        if (NavList.SelectedItem is not NavItem item) return;
        if (item.Query is null)
        {
            if (item.Key == "open:subscriptions") Settings.SettingsView.Open(_s, "subscriptions");
            // Section headers and folders that hold no mail can't be opened: keep what was selected.
            _suppressNav = true;
            NavList.SelectedItem = _currentNav is null ? null : _nav.FirstOrDefault(i => i.Key == _currentNav.Key);
            _suppressNav = false;
            return;
        }
        CloseSidebar();
        if (_searchText is not null)
        {
            _searchText = null;
            _search.Text = "";
        }
        _currentNav = item;
        RememberShownFolder();
        _query = item.Query;
        _listTitle = item.Title;
        _ = ReloadListAsync(keepSelection: false);
    }

    private void OnToggleMailbox(object sender, RoutedEventArgs e)
    {
        if ((sender as FrameworkElement)?.DataContext is not NavItem { MailboxId: { } id }) return;
        if (!_collapsed.Add(id)) _collapsed.Remove(id);
        BuildNav();
    }

    // ───────────────────────────────────────────── search ──

    private void EndSearch()
    {
        _searchText = null;
        var back = _currentNav?.Key ?? "view:inbox";
        _currentNav = null;
        _suppressNav = true;
        NavList.SelectedItem = null;
        _suppressNav = false;
        SelectNav(back);
    }

    private void OnFindAccelerator(KeyboardAccelerator sender, KeyboardAcceleratorInvokedEventArgs args)
    {
        args.Handled = true;
        // The Outlook set has Ctrl+F for Forward (search: Ctrl+E, F3); in a text field it still finds.
        if (OwnAccelerator("mod+f", "nav.search") is { } id) _ = RunShortcutAsync(id);
        else FocusSearch();
    }

    /// <summary>The action bound to a combo that is also a window accelerator, when it is another one than the accelerator's own.</summary>
    private string? OwnAccelerator(string combo, string own) =>
        XamlRoot is not null && !Typing(FocusManager.GetFocusedElement(XamlRoot)) && _keys.Lookup(combo) is { } id && id != own ? id : null;

    private bool _searchFocusRequested;
    // Read by OnSearchFocus, which runs after FocusSearch has returned.
    private bool _searchAsked;
    private bool _pointerOnSearch;

    private void OnSearchPointerEntered(object sender, PointerRoutedEventArgs e) => _pointerOnSearch = true;
    private void OnSearchPointerExited(object sender, PointerRoutedEventArgs e) => _pointerOnSearch = false;

    /// <summary>
    /// The focus came from a click into the box. "Pointer" alone isn't enough: when the focused row
    /// goes away (the list changing to columns), WinUI moves the focus to the box and calls it that,
    /// because the mouse was used last.
    /// </summary>
    private bool ClickedSearch(FocusState? state) => state == FocusState.Pointer && _pointerOnSearch;

    /// <summary>Ctrl+F and /: into the search box (recent searches open).</summary>
    private void FocusSearch()
    {
        // Already in the box: no focus event will come.
        if (XamlRoot is not null && Typing(FocusManager.GetFocusedElement(XamlRoot)) && _search.FocusState != FocusState.Unfocused)
        {
            if (_search.Text.Trim().Length == 0) ShowRecentSearches();
            return;
        }
        _searchAsked = true;
        _searchFocusRequested = true;
        try
        {
            _search.Focus(FocusState.Keyboard);
        }
        finally
        {
            _searchFocusRequested = false;
        }
    }

    /// <summary>
    /// When the focused control goes away (the Undo button as its bar closes, a command bar button
    /// being replaced), WinUI hands focus to the first control, the search box in the title bar,
    /// which then opens recent searches. Focus that no device and no shortcut asked for goes to the
    /// conversation list instead; clicks, Tab, Ctrl+F and / still reach the box.
    /// </summary>
    private void OnSearchGettingFocus(UIElement sender, GettingFocusEventArgs e)
    {
        if (_searchFocusRequested || ClickedSearch(e.FocusState) || e.Direction != FocusNavigationDirection.None) return;
        // With the list hidden (a conversation in its place) the focus stays where it is.
        if (ThreadList.Visibility == Visibility.Visible ? e.TrySetNewFocusedElement(ThreadList) : e.TryCancel()) e.Handled = true;
    }

    // ────────────────────────────────────── conversation list ──

    private ThreadItem Wrap(ThreadSummary t)
    {
        var mb = t.MailboxIds.Select(_s.State.Mailbox).FirstOrDefault(m => m is not null);
        var tags = t.TagIds.Select(_s.State.Tag).Where(x => x is not null).Take(2)
            .Select(x => new TagChip(x!.Name, Ui.Brush(x.Color, 0.18), Ui.Brush(x.Color))).ToList();
        // In Snoozed, the time column says when it comes back.
        var item = new ThreadItem(t, Ui.Brush(_s.State.ColorFor(t.MailboxIds)), mb?.Email ?? "")
        {
            TagChips = tags,
            PreviewLines = _ls.ShownPreviewLines,
            ShowAvatar = _ls.ShowAvatars,
            Risk = HasScamCheck ? t.Risk : null,
            Recipients = InSentView && t.SentTo is { Count: > 0 } sentTo ? sentTo : null,
        };
        if (_query.View == "snoozed" && t.SnoozedUntil is { } su) item.DateOverride = Postern.Core.Commands.Presets.Describe(su.LocalDateTime, DateTime.Now);
        else if (DateSlot(t) is { } size) item.DateOverride = size;
        return item;
    }

    private async Task ReloadListAsync(bool keepSelection)
    {
        var api = _s.Api;
        if (api is null) return;
        _listCts?.Cancel();
        var cts = _listCts = new CancellationTokenSource();
        var query = _query;
        ListTitle.Text = _listTitle;
        FitListHeader();
        UpdateListSubtitle();
        PlaceChanged?.Invoke(_searchText is null ? _listTitle : Loc.Get("MailSearch_Title"));
        UpdateSearchPlaceholder();
        UpdateSplitTabs();
        UpdateSearchChrome();
        if (ShowAttachmentsView()) return;
        if (IsSpecialView)
        {
            ColumnHeader.Visibility = Visibility.Collapsed;
            await LoadSpecialAsync();
            return;
        }
        SpecialList.Visibility = Visibility.Collapsed;
        ThreadList.Visibility = Visibility.Visible;
        UpdateColumns();
        UpdateListChrome();
        UpdateListPowerChrome();
        _ = LoadNudgesAsync();
        var selectedId = keepSelection ? (ThreadList.SelectedItem as ThreadItem)?.Key : null;
        if (!keepSelection || _threads is null)
        {
            _terms = query.View == "search" ? SearchModel.SearchTerms(query.Q) : [];
            ResetSearchExtras(query);
            // The Hub gets the list's order, quick filters and unit (messages when conversations are off).
            var asked = EffectiveQuery(query);
            _threads = new ThreadCollection((cursor, ct) => LoadPageAsync(api, asked, cursor, ct), Wrap, GroupsFor(query))
            {
                ByDateDesc = asked.Sort is null && asked.Order is null,
            };
            _threads.LoadFailed += e => Log.Info("threads: " + e.Message);
            _threads.PagingChanged += UpdatePaging;
            // A different list: it starts at its top with nothing selected (web ThreadList placeKey).
            _suppressThread = true;
            ThreadList.SelectionMode = ListViewSelectionMode.Extended;
            ThreadList.ItemsSource = _threads;
            _suppressThread = false;
            _anchorId = null;
            ScrollListToTop();
            UpdatePaging();
            UpdateSelectionUi();
            ListBusy.IsActive = true;
            ListEmpty.Visibility = Visibility.Collapsed;
            if (!keepSelection) ShowReaderEmpty();
        }
        try
        {
            await _threads.RefreshAsync(cts.Token);
            if (cts.IsCancellationRequested) return;
            _lastListIds = _threads.Rows.Select(t => t.Id).ToList();
            if (!_listFocused && _threads.RowCount > 0 && XamlRoot is not null)
            {
                // At start the window hands focus to the first control, the search box in the title
                // bar: the list should have it, so j/k/e work at once and no suggestions pop up.
                // But not when the person already clicked or tabbed into the box (a slow first load):
                // their typing would land in the list as single-key shortcuts.
                _listFocused = true;
                var focused = FocusManager.GetFocusedElement(XamlRoot);
                var userTyping = focused is Control { FocusState: FocusState.Pointer or FocusState.Keyboard } || !string.IsNullOrEmpty(_search.Text);
                if (focused is null || (focused is TextBox or AutoSuggestBox && !userTyping))
                {
                    _search.IsSuggestionListOpen = false;
                    ThreadList.Focus(FocusState.Programmatic);
                }
            }
            RenderTop();
            UpdateEmpty();
            UpdatePaging();
            UpdateEmptyViewButton();
            if (selectedId is not null)
            {
                _suppressThread = true;
                ThreadList.SelectedItem = _threads.FirstOrDefault(t => t.Key == selectedId);
                _suppressThread = false;
            }
        }
        catch (OperationCanceledException)
        {
        }
        catch (PosternApiException e)
        {
            Log.Info("threads: " + e.Message);
            if (_threads.RowCount == 0)
            {
                SetEmpty("\uE783", Loc.Get("MailList_LoadFailed"), SettingsText.ErrorText(e));
                ListEmpty.Visibility = Visibility.Visible;
            }
        }
        finally
        {
            if (_listCts == cts) ListBusy.IsActive = false;
        }
    }

    private void UpdateListSubtitle()
    {
        SetListSubtitle();
        TidyEmptySubtitle();
    }

    /// <summary>No empty line between the title and "Empty Trash". Elsewhere it stays, so the list doesn't jump when the last mail is read.</summary>
    private void TidyEmptySubtitle() =>
        ListSubtitle.Visibility = ListSubtitle.Text.Length == 0 && EmptyViewButton.Visibility == Visibility.Visible ? Visibility.Collapsed : Visibility.Visible;

    private void SetListSubtitle()
    {
        if (_query.View == "search")
        {
            ListSubtitle.Text = Loc.Get("MailList_SearchSubtitle");
            return;
        }
        var count = _currentNav?.Unread;
        ListSubtitle.Text = string.IsNullOrEmpty(count) ? "" : _currentNav!.CountKind switch
        {
            "failed" => Loc.Format("MailList_SubtitleFailed", count),
            "items" when _query.View == "drafts" => Loc.Format(count == "1" ? "MailList_SubtitleDraftOne" : "MailList_SubtitleDraftOther", count),
            "items" => Loc.Format("MailList_SubtitleWaiting", count),
            _ => Loc.Format("MailList_SubtitleUnread", count),
        };
    }

    private async Task LoadCountsAsync()
    {
        var api = _s.Api;
        if (api is null) return;
        try
        {
            _counts = await api.GetCountsAsync();
            _narrowAsked = null;
            _s.SetInboxUnread(_counts.Views.GetValueOrDefault("inbox")?.Unread ?? 0);
            BuildNav();
            UpdateSplitTabs();
            UpdateListSubtitle();
            UpdateListChrome();
            UpdatePosition();
        }
        catch (PosternApiException e)
        {
            Log.Info("counts: " + e.Message);
        }
    }

    private void OnMailChanged(ChangeSummary c)
    {
        if (c.Threads) _prefetched.Clear();
        if (c.Counts) _ = LoadCountsAsync();
        if (c.Threads) _ = LoadDraftCountsAsync();
        if (c.Threads)
        {
            // Bursts of changes (a sync, a batch of new mail) refresh once.
            _refreshDebounce?.Cancel();
            var cts = _refreshDebounce = new CancellationTokenSource();
            _ = Task.Delay(300, cts.Token).ContinueWith(_ => DispatcherQueue.TryEnqueue(async () =>
            {
                if (cts.IsCancellationRequested) return;
                await ReloadListAsync(keepSelection: true);
                if (_shownThreadId is not null && (c.ThreadIds.Contains(_shownThreadId) || c.ThreadIds.Count == 0))
                    await LoadThreadAsync(_shownThreadId, keepMessage: true);
            }), TaskContinuationOptions.OnlyOnRanToCompletion);
        }
    }

    private async void OnRefresh(object sender, RoutedEventArgs e) => await CheckMailAsync();

    private async void OnRefreshAccelerator(KeyboardAccelerator sender, KeyboardAcceleratorInvokedEventArgs args)
    {
        args.Handled = true;
        await CheckMailAsync();
    }

    private async Task CheckMailAsync()
    {
        var api = _s.Api;
        if (api is null) return;
        RefreshButton.IsEnabled = false;
        try
        {
            await api.CheckMailAsync(_query.Mailbox);
            await ReloadListAsync(keepSelection: true);
        }
        catch (PosternApiException ex)
        {
            Log.Info("check mail: " + ex.Message);
        }
        finally
        {
            RefreshButton.IsEnabled = true;
        }
    }

    private void OnThreadSelectionChanged(object sender, SelectionChangedEventArgs e)
    {
        RepaintRows(e.AddedItems.Concat(e.RemovedItems));
        if (_suppressThread) return;
        // Section headers are never part of a selection (Shift+click across one, Ctrl+A).
        foreach (var h in e.AddedItems.OfType<ThreadItem>().Where(x => x.IsHeader).ToList()) ThreadList.SelectedItems.Remove(h);
        UpdateSelectionUi();
        if (ThreadList.SelectionMode == ListViewSelectionMode.Multiple || ThreadList.SelectedItems.Count != 1) return;
        if (ThreadList.SelectedItem is ThreadItem t)
        {
            if (t.IsHeader) return;
            _anchorId = t.Key;
            OpenRow(t);
        }
    }

    // ─────────────────────────────────────────── reading pane ──

    private void ShowReaderEmpty()
    {
        _readerCts?.Cancel();
        _shownThreadId = null;
        _detail = null;
        _shownMessage = null;
        Reader.Visibility = Visibility.Collapsed;
        ReaderEmpty.Visibility = Visibility.Visible;
        ReaderEmptyText.Text = Loc.Get("MailRead_SelectPrompt");
        _selectionShown = false;
        OnThreadClosed();
        UpdatePaneVisibility();
    }

    /// <summary>
    /// Opens a row: its conversation, and in message lists that message in it (or, when its
    /// conversation is already open, just that message).
    /// </summary>
    private void OpenRow(ThreadItem t)
    {
        if (t.Summary.MessageId is { } mid)
        {
            if (t.Id == _shownThreadId && _detail is not null)
            {
                if (_shownMessage?.Id != mid && MessageList.Items.OfType<MessageItem>().FirstOrDefault(m => m.Message.Id == mid) is { } mi)
                {
                    MessageList.SelectedItem = mi;
                    MessageList.ScrollIntoView(mi);
                }
                else if (_shownMessage?.Id != mid) _ = LoadThreadAsync(t.Id, keepMessage: false, focusMessage: mid);
                return;
            }
            _ = LoadThreadAsync(t.Id, keepMessage: false, focusMessage: mid);
            return;
        }
        if (t.Id == _shownThreadId) return;
        // In Sent, a conversation opens at the user's own message.
        _ = LoadThreadAsync(t.Id, keepMessage: false, focusMessage: _query.View == "sent" ? t.Summary.SentMessageId : null);
    }

    /// <param name="focusMessage">The message to show in the conversation (a message list's row); else the newest, or the one shown before with <paramref name="keepMessage"/>.</param>
    private async Task LoadThreadAsync(string threadId, bool keepMessage, string? focusMessage = null)
    {
        var api = _s.Api;
        if (api is null) return;
        if (threadId != _shownThreadId || !keepMessage) PutOwnAside();
        _readerCts?.Cancel();
        var cts = _readerCts = new CancellationTokenSource();
        var keepId = focusMessage ?? (keepMessage ? _shownMessage?.Id : null);
        _shownThreadId = threadId;
        if (_inline is not null && _inlineThreadId != threadId) CloseInline();
        try
        {
            await DevReadingHookAsync("thread", cts.Token);
            var d = await FetchThreadAsync(api, threadId, cts.Token);
            if (cts.IsCancellationRequested) return;
            _detail = d;
            SettleRisk(d);
            ReaderEmpty.Visibility = Visibility.Collapsed;
            ReaderFailed.Visibility = Visibility.Collapsed;
            Reader.Visibility = Visibility.Visible;
            UpdatePaneVisibility();
            var subject = string.IsNullOrWhiteSpace(d.Thread.Subject) ? Loc.Get("Mail_NoSubject") : d.Thread.Subject;
            if (ReaderSubject.Text != subject) ReaderSubject.MaxLines = 3;
            ReaderSubject.Text = subject;
            var mb = d.Thread.MailboxIds.Select(_s.State.Mailbox).FirstOrDefault(m => m is not null);
            ReaderMailbox.Text = mb?.Email ?? "";
            ReaderMailboxChip.Background = Ui.Brush(mb?.Color);
            ReaderMailboxChip.Visibility = mb is null ? Visibility.Collapsed : Visibility.Visible;
            var shownMessages = ShownMessages(d);
            ReaderCount.Text = shownMessages.Count > 1 ? Loc.Plural("MailRead_MessageCount", shownMessages.Count) : "";

            UpdateReaderChrome();
            if (!keepMessage)
            {
                _ = MarkReadOnOpenAsync(d);
                ThreadOpened?.Invoke(threadId, d.Thread.Subject);
            }
            var items = shownMessages.Select(m => new MessageItem(m, Ui.Brush(_s.State.Mailbox(m.MailboxId)?.Color))).ToList();
            var pick = items.FirstOrDefault(i => i.Message.Id == keepId)
                ?? items.LastOrDefault(i => !i.Message.IsDraft)
                ?? items.LastOrDefault();
            if (ShowsWholeConversation && focusMessage is null && items.Count > 0) pick = items.LastOrDefault(i => !i.Message.IsDraft) ?? items[^1];
            _suppressMessage = true;
            MessageList.ItemsSource = FoldMessages(d, items, pick);
            _suppressMessage = false;
            MessageList.Visibility = items.Count > 1 && !ShowsWholeConversation ? Visibility.Visible : Visibility.Collapsed;
            OnThreadShown(d);
            if (pick is null) return;
            if (items.Count > 1 && !ShowsWholeConversation)
            {
                MessageList.SelectedItem = pick; // shows it through OnMessageSelectionChanged
                MessageList.ScrollIntoView(pick);
            }
            else await ShowMessageAsync(pick.Message, null);
        }
        catch (OperationCanceledException)
        {
        }
        catch (PosternApiException e)
        {
            Log.Info("thread: " + e.Message);
            if (cts.IsCancellationRequested) return;
            if (e.Code == "not_found") ShowReaderEmpty();
            // A refresh of the conversation already shown keeps it; opening one that fails says so.
            else if (!keepMessage || _detail?.Thread.Id != threadId) ShowReaderFailed(threadId, e);
        }
    }

    private void OnMessageSelectionChanged(object sender, SelectionChangedEventArgs e)
    {
        if (_suppressMessage) return;
        if (MessageList.SelectedItem is FoldItem)
        {
            UnfoldMessages();
            return;
        }
        if (MessageList.SelectedItem is MessageItem m && m.Message.Id != _shownMessage?.Id)
        {
            _foldOpen.Add(m.Message.Id);
            _ = ShowMessageAsync(m.Message, null);
        }
    }

    private async Task ShowMessageAsync(Message m, string? remote)
    {
        var api = _s.Api;
        if (api is null) return;
        _shownMessage = m;
        ResetMessageView(m);
        ShowFrom(m);
        MsgAvatar.Address = m.From;
        ShowBrand(m);
        var to = new List<string>();
        if (m.To.Count > 0) to.Add(Loc.Format("MailRead_To", Ui.People(m.To)));
        if (m.Cc.Count > 0) to.Add(Loc.Format("MailRead_Cc", Ui.People(m.Cc)));
        MsgTo.Text = string.Join("  ·  ", to);
        MsgDate.Text = Ui.LongDate(m.Date);
        ShowSafety(m);
        ShowTrackers(null);
        ShowAttachments(m);
        ShowInvite(m);
        ShowMessageExtras(m, null);
        _ = LoadSenderVipAsync(m.From.Email);
        ImagesShown = false;

        var cts = _readerCts ?? new CancellationTokenSource();
        // A message that is probably fake gets no pictures from outside until "This is safe".
        var dangerous = IsDangerous(m);
        if (dangerous) remote = "block";
        var cached = remote is null && _detail?.NewestBody is { } nb && nb.MessageId == m.Id ? nb : null;
        // The text is on its way: three quiet lines instead of the previous message (web msg-loading).
        if (cached is null && remote is null) ShowBodySkeleton(true);
        try
        {
            if (cached is null) await DevReadingHookAsync("body", cts.Token);
            var body = cached ?? await api.GetMessageBodyAsync(m.Id, remote, cts.Token);
            if (cts.IsCancellationRequested || _shownMessage?.Id != m.Id) return;
            ShowSignature(body.Signature);
            ShowMessageExtras(m, body);
            ImagesShown = !dangerous && body.RemoteContent == "blocked";
            if (ImagesShown) BuildImagesBar(m);
            ShowTrackers(body);
            if (ShowsWholeConversation) await RenderConversationAsync(remote, cts.Token);
            else await RenderAsync(body);
        }
        catch (OperationCanceledException)
        {
        }
        catch (PosternApiException e)
        {
            Log.Info("body: " + e.Message);
            if (!cts.IsCancellationRequested && _shownMessage?.Id == m.Id) ShowBodyError(m, e);
        }
        finally
        {
            if (_shownMessage?.Id == m.Id) ShowBodySkeleton(false);
        }
    }

    // ───────────────────────────────── message body (WebView2) ──

    /// <summary>
    /// The body view: scripts off, no dev tools, no host objects, no web messages, no downloads,
    /// no permissions. Only our own document is shown; links open in the default browser; every
    /// request except data: images and the engine's signed image/attachment links is refused
    /// (on top of the document's CSP). See docs/dev/mail-rendering-security.md.
    /// </summary>
    private Task? _bodyInit;

    /// <summary>Once per page: Loaded can fire more than once, and a second set of handlers would cancel our own navigations.</summary>
    private Task InitBodyAsync() => _bodyInit ??= InitBodyCoreAsync();

    private async Task InitBodyCoreAsync()
    {
        try
        {
            _bodyEnvironment ??= CreateBodyEnvironmentAsync();
            var env = await _bodyEnvironment;
            await Body.EnsureCoreWebView2Async(env);
            var core = Body.CoreWebView2;
            var st = core.Settings;
            st.IsScriptEnabled = false;
            st.AreDefaultScriptDialogsEnabled = false;
            st.IsWebMessageEnabled = false;
            st.AreDevToolsEnabled = false;
            st.AreHostObjectsAllowed = false;
            st.IsStatusBarEnabled = false;
            st.IsGeneralAutofillEnabled = false;
            st.IsPasswordAutosaveEnabled = false;
            st.AreBrowserAcceleratorKeysEnabled = false;
            st.IsSwipeNavigationEnabled = false;
            // The text size is the app's own (Depth.cs): the browser's page zoom would fight it.
            st.IsZoomControlEnabled = false;
            core.AddWebResourceRequestedFilter("*", CoreWebView2WebResourceContext.All);
            core.WebResourceRequested += (_, e) =>
            {
                if (e.ResourceContext == CoreWebView2WebResourceContext.Document)
                {
                    // Navigations are checked in NavigationStarting; a long message is served from memory.
                    if (ServedDocument(env, e.Request.Uri) is { } served) e.Response = served;
                    return;
                }
                var engine = _s.Api?.BaseUrl;
                if (engine is null || !MailDocument.IsAllowedResource(e.Request.Uri, engine))
                    e.Response = env.CreateWebResourceResponse(null, 403, "Blocked", "");
            };
            core.NavigationStarting += (_, e) =>
            {
                if (_internalNavigation)
                {
                    _internalNavigation = false;
                    return;
                }
                e.Cancel = true;
                OpenExternal(e.Uri);
            };
            core.NewWindowRequested += (_, e) =>
            {
                e.Handled = true;
                OpenExternal(e.Uri);
            };
            core.NavigationCompleted += (sender, e) =>
            {
                _lastBodyResult = e.IsSuccess ? "ok" : e.WebErrorStatus.ToString();
                if (e.IsSuccess) _ = FitBodyAsync();
                if (e.IsSuccess) _ = ListenForZoomKeysAsync(core);
            };
            core.DocumentTitleChanged += (_, _) => OnZoomTitle(core.DocumentTitle);
            core.DownloadStarting += (_, e) => e.Cancel = true;
            core.PermissionRequested += (_, e) => e.State = CoreWebView2PermissionState.Deny;
            core.ContextMenuRequested += (_, e) =>
            {
                var keep = new HashSet<string> { "copy", "selectAll", "copyLinkLocation", "copyImage", "copyImageLocation" };
                var items = e.MenuItems;
                for (var i = items.Count - 1; i >= 0; i--)
                    if (!keep.Contains(items[i].Name)) items.RemoveAt(i);
            };
            InitDepthBody(core);
            _bodyReady = true;
            Log.Info("reading pane: WebView2 " + env.BrowserVersionString + " ready");
        }
        catch (Exception e)
        {
            Log.Info("reading pane: WebView2 failed: " + e.Message);
            ShowBodyMessage(Loc.Get("MailRead_WebViewMissing"));
        }
    }

    private static Task<CoreWebView2Environment> CreateBodyEnvironmentAsync()
    {
        Directory.CreateDirectory(AppPaths.WebViewData);
        var options = new CoreWebView2EnvironmentOptions
        {
            // No background networking, no sync, no spell check service for mail that is only read.
            AdditionalBrowserArguments = "--disable-background-networking --disable-sync --disable-features=msSmartScreenProtection",
        };
        return CoreWebView2Environment.CreateWithOptionsAsync(null, AppPaths.WebViewData, options).AsTask();
    }

    /// <summary>The message body as formatted (not the plain-text view or a translation of it).</summary>
    private MessageBody? _renderedBody;

    /// <param name="keepView">The plain-text view or a translation: the formatted body stays what "Show formatted" returns to.</param>
    private async Task RenderAsync(MessageBody body, bool keepView = false)
    {
        await InitBodyAsync();
        if (!_bodyReady) return;
        if (!keepView) _renderedBody = body;
        var dark = ActualTheme == ElementTheme.Dark;
        var doc = BuildBody(body, dark);
        if (doc is null)
        {
            ShowLargeMessage(body);
            return;
        }
        _servedDoc = null;
        BodyMessagePanel.Visibility = Visibility.Collapsed;
        Body.Visibility = Visibility.Visible;
        Body.DefaultBackgroundColor = string.IsNullOrEmpty(body.Html) && dark ? Windows.UI.Color.FromArgb(255, 0x20, 0x20, 0x20) : Microsoft.UI.Colors.White;
        _internalNavigation = true;
        Body.CoreWebView2.NavigateToString(doc);
    }

    private void ShowBodyMessage(string text)
    {
        Body.Visibility = Visibility.Collapsed;
        ShowBodySkeleton(false);
        BodyMessage.Text = text;
        BodyRetry.Visibility = Visibility.Collapsed;
        if (_largeButton is not null) _largeButton.Visibility = Visibility.Collapsed;
        BodyMessagePanel.Visibility = Visibility.Visible;
    }

    private void OpenExternal(string uri) => OpenLink(uri);

    /// <summary>A very long subject shows three lines; a click shows all of it, another folds it.</summary>
    private void OnSubjectTapped(object sender, Microsoft.UI.Xaml.Input.TappedRoutedEventArgs e)
    {
        if (ReaderSubject.SelectedText.Length == 0) ReaderSubject.MaxLines = ReaderSubject.MaxLines == 0 ? 3 : 0;
    }

    private void OnSubjectTrimmedChanged(TextBlock sender, IsTextTrimmedChangedEventArgs args) =>
        ToolTipService.SetToolTip(sender, sender.IsTextTrimmed ? sender.Text : null);

    // ─────────────────────────────────────────────── account ──

    private void OpenHub() => _ = Windows.System.Launcher.LaunchUriAsync(_s.Account.Hub);

    private void OnOpenHub(object sender, RoutedEventArgs e) => OpenHub();

    private void OnOpenSettings(object sender, RoutedEventArgs e) => Settings.SettingsView.Open(_s);

    /// <summary>"Restart to update" in the sidebar while a downloaded update waits.</summary>
    private void UpdateUpdateLink()
    {
        var u = Services.Updates.Updater.Current;
        var ready = u.State == Services.Updates.UpdateState.Ready;
        UpdateLink.Visibility = ready ? Visibility.Visible : Visibility.Collapsed;
        if (ready) ToolTipService.SetToolTip(UpdateLink, Loc.Format("MailNav_UpdateReadyTip", u.NewVersion));
    }

    private void OnRestartToUpdate(object sender, RoutedEventArgs e) => Services.Updates.Updater.Current.RestartToUpdate();

    private void OnOpenLogs(object sender, RoutedEventArgs e)
    {
        Directory.CreateDirectory(AppPaths.Logs);
        _ = Windows.System.Launcher.LaunchFolderPathAsync(AppPaths.Logs);
    }

    private async void OnSignOut(object sender, RoutedEventArgs e)
    {
        var confirm = new ContentDialog
        {
            XamlRoot = XamlRoot,
            Title = Loc.Get("MailNav_SignOutTitle"),
            Content = Loc.Get("MailNav_SignOutBody"),
            PrimaryButtonText = Loc.Get("MailNav_SignOutButton"),
            CloseButtonText = Loc.Get("MailAct_Cancel"),
        };
        DialogLook.Buttons(confirm, danger: true);
        if (await confirm.ShowAsync() == ContentDialogResult.Primary) SignOutRequested?.Invoke();
    }

    // ───────────────────────────────────────────── compose ──

    private void OnNewMessage(object sender, RoutedEventArgs e) => NewMessage();

    private void OnNewMessageAccelerator(KeyboardAccelerator sender, KeyboardAcceleratorInvokedEventArgs args)
    {
        args.Handled = true;
        if (OwnAccelerator("mod+n", "compose.new") is { } id) _ = RunShortcutAsync(id);
        else NewMessage();
    }

    /// <summary>What a compose window says here: "Sending… Undo", "Saved to Drafts", errors.</summary>
    private void OnComposeNotice(AppSession s, ComposeNotice n)
    {
        if (s != _s) return;
        ShowNote(n.Text, n.Error, n.Ms > 0 ? n.Ms : null, n.ActionLabel, n.Action);
        if (IsSpecialView) _ = LoadSpecialAsync();
        _ = LoadDraftCountsAsync();
    }

    /// <summary>
    /// --open (Debug, UI tests): compose[:new|reply|replyAll|forward] (reply and forward answer the
    /// first conversation in the list), palette, shortcuts, conversation (the first conversation).
    /// </summary>
    public async void OpenDevTarget(string what, string? arg)
    {
        Log.Info($"dev: open {what} {arg}");
        switch (what)
        {
            case "compose" when arg is null or "" or "new":
                NewMessage();
                break;
            case "compose":
                if (await FirstThreadIdAsync() is { } t) await ComposeForThreadAsync(t, arg!);
                break;
            case "palette":
                await ShowPaletteAsync();
                break;
            case "shortcuts":
                await ShowShortcutHelpAsync();
                break;
            case "conversation":
            case "print":
                if (await FirstThreadIdAsync() is { } c) ConversationWindow.Open(_s, c, print: what == "print");
                break;
        }
    }

    private async Task<string?> FirstThreadIdAsync()
    {
        for (var i = 0; i < 80 && (_threads is null || _threads.RowCount == 0); i++) await Task.Delay(250);
        return _threads?.Rows.FirstOrDefault()?.Id;
    }

    // ───────────────────────────────────────────────── smoke ──

    /// <summary>For --smoke-seconds: what the window shows right now, in the log. True when mail was listed and a message body rendered.</summary>
    public bool SmokeReport()
    {
        var threads = _threads?.RowCount ?? 0;
        Log.Info($"smoke: nav items={_nav.Count} (mailboxes={_nav.Count(n => n.Kind == NavKind.Mailbox)}, folders={_nav.Count(n => n.Kind == NavKind.Folder)}, spaces={_nav.Count(n => n.Kind == NavKind.Space)})");
        Log.Info($"smoke: list '{_listTitle}' threads={threads} first='{_threads?.Rows.FirstOrDefault()?.Subject}'");
        Log.Info($"smoke: reading pane thread={_shownThreadId} messages={_detail?.Messages.Count} body={_lastBodyResult} webview={_bodyReady}");
        return threads > 0 && _bodyReady && _lastBodyResult == "ok";
    }

    /// <summary>For --smoke-seconds: open the first conversation so the reading pane is exercised too.</summary>
    public async Task SmokeOpenFirstAsync()
    {
        for (var i = 0; i < 40 && (_threads is null || _threads.RowCount == 0); i++) await Task.Delay(250);
        if (_threads?.Rows.FirstOrDefault() is { } first) ThreadList.SelectedItem = first;
    }
}
