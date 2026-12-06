using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Input;
using Microsoft.Web.WebView2.Core;
using Postern.App.Services;
using Postern.Core.Api;
using Postern.Core.Models;
using Postern.Core.Rendering;
using Postern.Core.State;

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
    private ThreadListQuery _query = new() { View = "inbox" };
    private string _listTitle = "Inbox";
    private ThreadCollection? _threads;
    private CancellationTokenSource? _listCts;
    private CancellationTokenSource? _readerCts;
    private CancellationTokenSource? _refreshDebounce;
    private Counts? _counts;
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

    public event Action? SignOutRequested;

    /// <param name="search">The search box (in the window's title bar).</param>
    /// <param name="windowHandle">The window's HWND, for the save dialog.</param>
    public MailPage(AppSession session, AutoSuggestBox search, Func<nint> windowHandle)
    {
        _s = session;
        _search = search;
        _windowHandle = windowHandle;
        InitializeComponent();
        AccountName.Text = _s.State.User?.Name is { Length: > 0 } n ? n : _s.State.User?.Email ?? "";
        AccountHub.Text = string.IsNullOrEmpty(_s.Account.HubName) ? _s.Account.Hub.Host : $"{_s.Account.HubName} · {_s.Account.Hub.Host}";

        _s.NavigationChanged += BuildNav;
        _s.MailChanged += OnMailChanged;
        _s.ConnectionChanged += UpdateConnectionBar;
        _search.QuerySubmitted += OnSearchSubmitted;
        _search.TextChanged += OnSearchTextChanged;
        Unloaded += (_, _) =>
        {
            _s.NavigationChanged -= BuildNav;
            _s.MailChanged -= OnMailChanged;
            _s.ConnectionChanged -= UpdateConnectionBar;
            _search.QuerySubmitted -= OnSearchSubmitted;
            _search.TextChanged -= OnSearchTextChanged;
        };
        Loaded += async (_, _) => await InitBodyAsync();

        BuildNav();
        SelectNav("view:inbox");
        _ = LoadCountsAsync();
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
            ShowBar(InfoBarSeverity.Warning, "Reconnecting to your mail…", "Postern's mail service stopped and is starting again.", null);
        else if (!_s.HubOnline)
            ShowBar(InfoBarSeverity.Informational, "Your Hub can't be reached", "Mail still arrives on this computer. Changes are saved and sync when the Hub is back.", null);
        else if (broken is not null)
            ShowBar(InfoBarSeverity.Warning, $"{broken.Email} needs you to sign in again",
                broken.StatusMessage ?? "Its mail provider stopped accepting the saved sign-in. Fix it in your Hub's settings.", ("Open the Hub", OpenHub));
        else
            ConnectionBar.IsOpen = false;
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
        View("inbox", "Inbox", "", true);
        View("starred", "Starred", "", false);
        View("snoozed", "Snoozed", "", false);
        View("sent", "Sent", "", false);
        View("archive", "Archive", "", false);
        View("spam", "Spam", "", false);
        View("trash", "Trash", "", false);

        if (state.Spaces.Count > 0)
        {
            items.Add(new NavItem { Kind = NavKind.Section, Key = "section:spaces", Label = "Spaces" });
            foreach (var sp in state.Spaces)
                items.Add(new NavItem
                {
                    Kind = NavKind.Space, Key = "space:" + sp.Id, Label = sp.Name, Title = sp.Name, Marker = Ui.Brush(sp.Color),
                    Query = new ThreadListQuery { View = "inbox", Space = sp.Id },
                });
        }

        if (state.Mailboxes.Count > 0)
        {
            items.Add(new NavItem { Kind = NavKind.Section, Key = "section:mailboxes", Label = "Mailboxes" });
            foreach (var mb in state.Mailboxes)
            {
                var expanded = !_collapsed.Contains(mb.Id);
                items.Add(new NavItem
                {
                    Kind = NavKind.Mailbox, Key = "mailbox:" + mb.Id, MailboxId = mb.Id, Label = mb.Email, Title = mb.Email,
                    Marker = Ui.Brush(mb.Color), Expandable = true, Expanded = expanded,
                    Unread = UnreadText(_counts?.Mailboxes.GetValueOrDefault(mb.Id)?.InboxUnread ?? 0),
                    Query = new ThreadListQuery { View = "inbox", Mailbox = mb.Id },
                });
                if (!expanded) continue;
                foreach (var f in state.FoldersOf(mb.Id))
                {
                    var depth = Math.Max(0, f.Path.Count(c => c == '/'));
                    var showUnread = f.Role is FolderRoles.Inbox or FolderRoles.Custom or FolderRoles.Important;
                    items.Add(new NavItem
                    {
                        Kind = NavKind.Folder, Key = "folder:" + f.Id, MailboxId = mb.Id, Label = f.Name, Title = $"{f.Name} · {mb.Email}",
                        Glyph = FolderGlyph(f.Role), Indent = new Thickness(14 + depth * 14, 0, 0, 0),
                        Unread = showUnread ? UnreadText(f.UnreadCount) : "",
                        Query = f.Selectable ? new ThreadListQuery { View = "folder:" + f.Id } : null,
                    });
                }
            }
        }

        _nav.Clear();
        _nav.AddRange(items);
        _suppressNav = true;
        NavList.ItemsSource = null;
        NavList.ItemsSource = _nav;
        if (_currentNav is not null && _searchText is null)
            NavList.SelectedItem = _nav.FirstOrDefault(i => i.Key == _currentNav.Key);
        _suppressNav = false;
        UpdateConnectionBar();
    }

    private void SelectNav(string key)
    {
        var item = _nav.FirstOrDefault(i => i.Key == key);
        if (item is not null) NavList.SelectedItem = item;
    }

    private void OnNavSelectionChanged(object sender, SelectionChangedEventArgs e)
    {
        if (_suppressNav) return;
        if (NavList.SelectedItem is not NavItem item) return;
        if (item.Query is null)
        {
            // Section headers and folders that hold no mail can't be opened: keep what was selected.
            _suppressNav = true;
            NavList.SelectedItem = _currentNav is null ? null : _nav.FirstOrDefault(i => i.Key == _currentNav.Key);
            _suppressNav = false;
            return;
        }
        if (_searchText is not null)
        {
            _searchText = null;
            _search.Text = "";
        }
        _currentNav = item;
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

    private void OnSearchSubmitted(AutoSuggestBox sender, AutoSuggestBoxQuerySubmittedEventArgs args)
    {
        var q = args.QueryText.Trim();
        if (q.Length == 0)
        {
            EndSearch();
            return;
        }
        _searchText = q;
        _query = new ThreadListQuery { View = "search", Q = q };
        _listTitle = $"Search: {q}";
        _suppressNav = true;
        NavList.SelectedItem = null;
        _suppressNav = false;
        _ = ReloadListAsync(keepSelection: false);
    }

    private void OnSearchTextChanged(AutoSuggestBox sender, AutoSuggestBoxTextChangedEventArgs args)
    {
        if (args.Reason == AutoSuggestionBoxTextChangeReason.UserInput && sender.Text.Length == 0 && _searchText is not null) EndSearch();
    }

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
        _search.Focus(FocusState.Keyboard);
    }

    // ────────────────────────────────────── conversation list ──

    private ThreadItem Wrap(ThreadSummary t)
    {
        var mb = t.MailboxIds.Select(_s.State.Mailbox).FirstOrDefault(m => m is not null);
        return new ThreadItem(t, Ui.Brush(_s.State.ColorFor(t.MailboxIds)), mb?.Email ?? "");
    }

    private async Task ReloadListAsync(bool keepSelection)
    {
        var api = _s.Api;
        if (api is null) return;
        _listCts?.Cancel();
        var cts = _listCts = new CancellationTokenSource();
        var query = _query;
        ListTitle.Text = _listTitle;
        UpdateListSubtitle();
        var selectedId = keepSelection ? (ThreadList.SelectedItem as ThreadItem)?.Id : null;
        if (!keepSelection || _threads is null)
        {
            _threads = new ThreadCollection((cursor, ct) => api.GetThreadsAsync(query with { Cursor = cursor, Limit = 50 }, ct), Wrap);
            _threads.LoadFailed += e => Log.Info("threads: " + e.Message);
            _suppressThread = true;
            ThreadList.ItemsSource = _threads;
            _suppressThread = false;
            ListBusy.IsActive = true;
            ListEmpty.Visibility = Visibility.Collapsed;
            if (!keepSelection) ShowReaderEmpty();
        }
        try
        {
            await _threads.RefreshAsync(cts.Token);
            if (cts.IsCancellationRequested) return;
            ListEmptyText.Text = query.View == "search" ? "Nothing found" : "No conversations here";
            ListEmpty.Visibility = _threads.Count == 0 ? Visibility.Visible : Visibility.Collapsed;
            if (selectedId is not null)
            {
                _suppressThread = true;
                ThreadList.SelectedItem = _threads.FirstOrDefault(t => t.Id == selectedId);
                _suppressThread = false;
            }
        }
        catch (OperationCanceledException)
        {
        }
        catch (PosternApiException e)
        {
            Log.Info("threads: " + e.Message);
            if (_threads.Count == 0)
            {
                ListEmptyText.Text = "Couldn't load this list. " + e.Message;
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
        if (_query.View == "search")
        {
            ListSubtitle.Text = "All mailboxes";
            return;
        }
        var unread = _currentNav?.Unread;
        ListSubtitle.Text = string.IsNullOrEmpty(unread) ? "" : $"{unread} unread";
    }

    private async Task LoadCountsAsync()
    {
        var api = _s.Api;
        if (api is null) return;
        try
        {
            _counts = await api.GetCountsAsync();
            BuildNav();
            UpdateListSubtitle();
        }
        catch (PosternApiException e)
        {
            Log.Info("counts: " + e.Message);
        }
    }

    private void OnMailChanged(ChangeSummary c)
    {
        if (c.Counts) _ = LoadCountsAsync();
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
        if (_suppressThread) return;
        if (ThreadList.SelectedItem is ThreadItem t)
        {
            if (t.Id == _shownThreadId) return;
            _ = LoadThreadAsync(t.Id, keepMessage: false);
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
    }

    private async Task LoadThreadAsync(string threadId, bool keepMessage)
    {
        var api = _s.Api;
        if (api is null) return;
        _readerCts?.Cancel();
        var cts = _readerCts = new CancellationTokenSource();
        var keepId = keepMessage ? _shownMessage?.Id : null;
        _shownThreadId = threadId;
        try
        {
            var d = await api.GetThreadAsync(threadId, cts.Token);
            if (cts.IsCancellationRequested) return;
            _detail = d;
            ReaderEmpty.Visibility = Visibility.Collapsed;
            Reader.Visibility = Visibility.Visible;
            ReaderSubject.Text = string.IsNullOrWhiteSpace(d.Thread.Subject) ? "(no subject)" : d.Thread.Subject;
            var mb = d.Thread.MailboxIds.Select(_s.State.Mailbox).FirstOrDefault(m => m is not null);
            ReaderMailbox.Text = mb?.Email ?? "";
            ReaderMailboxChip.Background = Ui.Brush(mb?.Color);
            ReaderMailboxChip.Visibility = mb is null ? Visibility.Collapsed : Visibility.Visible;
            ReaderCount.Text = d.Messages.Count > 1 ? $"{d.Messages.Count} messages" : "";

            var items = d.Messages.Select(m => new MessageItem(m, Ui.Brush(_s.State.Mailbox(m.MailboxId)?.Color))).ToList();
            MessageList.ItemsSource = items;
            MessageList.Visibility = items.Count > 1 ? Visibility.Visible : Visibility.Collapsed;
            var pick = items.FirstOrDefault(i => i.Message.Id == keepId)
                ?? items.LastOrDefault(i => !i.Message.IsDraft)
                ?? items.LastOrDefault();
            if (pick is null) return;
            if (items.Count > 1)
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
            if (e.Code == "not_found") ShowReaderEmpty();
        }
    }

    private void OnMessageSelectionChanged(object sender, SelectionChangedEventArgs e)
    {
        if (MessageList.SelectedItem is MessageItem m && m.Message.Id != _shownMessage?.Id) _ = ShowMessageAsync(m.Message, null);
    }

    private async Task ShowMessageAsync(Message m, string? remote)
    {
        var api = _s.Api;
        if (api is null) return;
        _shownMessage = m;
        MsgFrom.Text = string.IsNullOrEmpty(m.From.Name) ? m.From.Email : $"{m.From.Name} <{m.From.Email}>";
        var to = new List<string>();
        if (m.To.Count > 0) to.Add("To " + Ui.People(m.To));
        if (m.Cc.Count > 0) to.Add("Cc " + Ui.People(m.Cc));
        MsgTo.Text = string.Join("  ·  ", to);
        MsgDate.Text = Ui.LongDate(m.Date);
        WarningBar.IsOpen = m.Warnings.Count > 0;
        if (m.Warnings.Count > 0)
        {
            WarningBar.Title = "Be careful with this message";
            WarningBar.Message = string.Join(" ", m.Warnings.Select(w => w.Message));
        }
        Attachments.Items.Clear();
        foreach (var a in m.Attachments.Where(a => !a.Inline))
        {
            var b = new Button
            {
                Content = new StackPanel
                {
                    Orientation = Orientation.Horizontal,
                    Spacing = 6,
                    Children =
                    {
                        new FontIcon { Glyph = "", FontSize = 13 },
                        new TextBlock { Text = a.Filename, MaxWidth = 220, TextTrimming = TextTrimming.CharacterEllipsis },
                        new TextBlock { Text = Ui.Size(a.Size), Foreground = (Microsoft.UI.Xaml.Media.Brush)Application.Current.Resources["TextFillColorSecondaryBrush"] },
                    },
                },
            };
            ToolTipService.SetToolTip(b, "Save " + a.Filename);
            AutomationProperties.SetName(b, "Save attachment " + a.Filename);
            b.Click += async (_, _) => await SaveAttachmentAsync(a);
            Attachments.Items.Add(b);
        }
        Attachments.Visibility = Attachments.Items.Count > 0 ? Visibility.Visible : Visibility.Collapsed;
        ImagesBar.IsOpen = false;

        var cts = _readerCts ?? new CancellationTokenSource();
        BodyBusy.IsActive = true;
        try
        {
            var body = remote is null && _detail?.NewestBody is { } nb && nb.MessageId == m.Id
                ? nb
                : await api.GetMessageBodyAsync(m.Id, remote, cts.Token);
            if (cts.IsCancellationRequested || _shownMessage?.Id != m.Id) return;
            ImagesBar.IsOpen = body.RemoteContent == "blocked";
            await RenderAsync(body);
        }
        catch (OperationCanceledException)
        {
        }
        catch (PosternApiException e)
        {
            Log.Info("body: " + e.Message);
            ShowBodyMessage(m.BodyState == "unavailable"
                ? "This message's text isn't available on this computer."
                : "Couldn't load this message. " + e.Message);
        }
        finally
        {
            BodyBusy.IsActive = false;
        }
    }

    private async void OnShowImages(object sender, RoutedEventArgs e)
    {
        if (_shownMessage is { } m) await ShowMessageAsync(m, "load");
    }

    private async Task SaveAttachmentAsync(Attachment a)
    {
        var api = _s.Api;
        if (api is null) return;
        var picker = new Windows.Storage.Pickers.FileSavePicker { SuggestedFileName = Path.GetFileNameWithoutExtension(a.Filename) };
        var ext = Path.GetExtension(a.Filename);
        picker.FileTypeChoices.Add(string.IsNullOrEmpty(ext) ? "File" : ext.TrimStart('.').ToUpperInvariant() + " file", [string.IsNullOrEmpty(ext) ? ".bin" : ext]);
        WinRT.Interop.InitializeWithWindow.Initialize(picker, _windowHandle());
        var file = await picker.PickSaveFileAsync();
        if (file is null) return;
        try
        {
            await using var stream = await file.OpenStreamForWriteAsync();
            stream.SetLength(0);
            await api.DownloadAttachmentAsync(a.Id, stream);
        }
        catch (Exception e) when (e is PosternApiException or IOException or UnauthorizedAccessException)
        {
            Log.Info("attachment: " + e.Message);
            await new ContentDialog
            {
                XamlRoot = XamlRoot,
                Title = "Couldn't save the attachment",
                Content = e.Message,
                CloseButtonText = "OK",
            }.ShowAsync();
        }
    }

    // ───────────────────────────────── message body (WebView2) ──

    /// <summary>
    /// The body view: scripts off, no dev tools, no host objects, no web messages, no downloads,
    /// no permissions. Only our own document is shown; links open in the default browser; every
    /// request except data: images and the engine's signed image/attachment links is refused
    /// (on top of the document's CSP). See docs/dev/mail-rendering-security.md.
    /// </summary>
    private async Task InitBodyAsync()
    {
        if (_bodyReady) return;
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
            st.IsZoomControlEnabled = true;
            core.AddWebResourceRequestedFilter("*", CoreWebView2WebResourceContext.All);
            core.WebResourceRequested += (_, e) =>
            {
                if (e.ResourceContext == CoreWebView2WebResourceContext.Document) return; // navigations are checked in NavigationStarting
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
            core.NavigationCompleted += (_, e) => _lastBodyResult = e.IsSuccess ? "ok" : e.WebErrorStatus.ToString();
            core.DownloadStarting += (_, e) => e.Cancel = true;
            core.PermissionRequested += (_, e) => e.State = CoreWebView2PermissionState.Deny;
            core.ContextMenuRequested += (_, e) =>
            {
                var keep = new HashSet<string> { "copy", "selectAll", "copyLinkLocation", "copyImage", "copyImageLocation" };
                var items = e.MenuItems;
                for (var i = items.Count - 1; i >= 0; i--)
                    if (!keep.Contains(items[i].Name)) items.RemoveAt(i);
            };
            _bodyReady = true;
            Log.Info("reading pane: WebView2 " + env.BrowserVersionString + " ready");
            if (_shownMessage is { } m) await ShowMessageAsync(m, null);
        }
        catch (Exception e)
        {
            Log.Info("reading pane: WebView2 failed: " + e.Message);
            ShowBodyMessage("Postern needs the Microsoft Edge WebView2 Runtime to show messages. It comes with Windows 11; install it from microsoft.com/edge/webview2.");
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

    private async Task RenderAsync(MessageBody body)
    {
        if (!_bodyReady)
        {
            await InitBodyAsync();
            if (!_bodyReady) return;
        }
        var dark = ActualTheme == ElementTheme.Dark;
        var doc = MailDocument.Build(body, _s.Api?.BaseUrl, dark);
        if (doc is null)
        {
            ShowBodyMessage(body.Text is { Length: > 0 } t ? t : "This message is too large to show here.");
            return;
        }
        BodyMessage.Visibility = Visibility.Collapsed;
        Body.Visibility = Visibility.Visible;
        Body.DefaultBackgroundColor = string.IsNullOrEmpty(body.Html) && dark ? Windows.UI.Color.FromArgb(255, 0x20, 0x20, 0x20) : Microsoft.UI.Colors.White;
        _internalNavigation = true;
        Body.CoreWebView2.NavigateToString(doc);
    }

    private void ShowBodyMessage(string text)
    {
        Body.Visibility = Visibility.Collapsed;
        BodyMessage.Text = text;
        BodyMessage.Visibility = Visibility.Visible;
    }

    private static void OpenExternal(string uri)
    {
        if (!MailDocument.IsExternalLink(uri)) return;
        _ = Windows.System.Launcher.LaunchUriAsync(new Uri(uri));
    }

    // ─────────────────────────────────────────────── account ──

    private void OpenHub() => _ = Windows.System.Launcher.LaunchUriAsync(_s.Account.Hub);

    private void OnOpenHub(object sender, RoutedEventArgs e) => OpenHub();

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
            Title = "Sign out of this computer?",
            Content = "Postern removes the copy of your mail on this computer. Your mail stays in your mailboxes and on your other devices.",
            PrimaryButtonText = "Sign out",
            CloseButtonText = "Cancel",
            DefaultButton = ContentDialogButton.Close,
        };
        if (await confirm.ShowAsync() == ContentDialogResult.Primary) SignOutRequested?.Invoke();
    }

    // ───────────────────────────────────────────────── smoke ──

    /// <summary>For --smoke-seconds: what the window shows right now, in the log. True when mail was listed and a message body rendered.</summary>
    public bool SmokeReport()
    {
        var threads = _threads?.Count ?? 0;
        Log.Info($"smoke: nav items={_nav.Count} (mailboxes={_nav.Count(n => n.Kind == NavKind.Mailbox)}, folders={_nav.Count(n => n.Kind == NavKind.Folder)}, spaces={_nav.Count(n => n.Kind == NavKind.Space)})");
        Log.Info($"smoke: list '{_listTitle}' threads={threads} first='{_threads?.FirstOrDefault()?.Subject}'");
        Log.Info($"smoke: reading pane thread={_shownThreadId} messages={_detail?.Messages.Count} body={_lastBodyResult} webview={_bodyReady}");
        return threads > 0 && _bodyReady && _lastBodyResult == "ok";
    }

    /// <summary>For --smoke-seconds: open the first conversation so the reading pane is exercised too.</summary>
    public async Task SmokeOpenFirstAsync()
    {
        for (var i = 0; i < 40 && (_threads is null || _threads.Count == 0); i++) await Task.Delay(250);
        if (_threads is { Count: > 0 }) ThreadList.SelectedIndex = 0;
    }
}
