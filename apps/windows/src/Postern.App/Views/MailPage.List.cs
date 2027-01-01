using System.Globalization;
using Microsoft.UI.Input;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Documents;
using Microsoft.UI.Xaml.Input;
using Microsoft.UI.Xaml.Media;
using Microsoft.UI.Xaml.Shapes;
using Postern.App.Services;
using Postern.Core.Api;
using Postern.Core.Commands;
using Postern.Core.Localization;
using Postern.Core.Models;
using Postern.Core.Search;
using Postern.Core.State;

namespace Postern.App.Views;

/// <summary>
/// The conversation list's parts beyond the rows themselves, as in the web app
/// (features/mail/ThreadList.tsx, ThreadRow.tsx, EmptyView.tsx, Sidebar.tsx): the "Only {email}"
/// filter chip and the unread spectrum, the empty states (downloading, reconnect, split, filtered),
/// "Loading older conversations" and its error with Try again, scroll anchoring, search words
/// marked in the rows, quick actions under the pointer (which also fetch the conversation ahead),
/// "Select all" in the bulk bar and Shift+X, Favorites and "+" in the sidebar, and the
/// "Rule mail needs you" link.
/// </summary>
public sealed partial class MailPage
{
    /// <summary>The window this page is in (set by MainWindow): dialogs that need a settings context go over it.</summary>
    public Window? HostWindow { get; set; }

    private IReadOnlyList<string> _terms = [];
    private string? _anchorId;
    private ScrollViewer? _listScroll;
    private Microsoft.UI.Dispatching.DispatcherQueueTimer? _hoverTimer;
    private FrameworkElement? _hoverRow;
    private string? _hoverId;
    private readonly Dictionary<string, (DateTime At, Task<ThreadDetail> Task)> _prefetched = [];
    private DispatcherTimer? _ruleTimer;
    private static readonly SolidColorBrush HighlightBrush = new(Windows.UI.Color.FromArgb(0x5C, 0xE8, 0xA3, 0x17));

    private void InitList()
    {
        ThreadList.Loaded += (_, _) => HookListScroll();
        ThreadList.ActualThemeChanged += (_, _) => RepaintRows();
        _ruleTimer = new DispatcherTimer { Interval = TimeSpan.FromSeconds(60) };
        _ruleTimer.Tick += async (_, _) => await LoadRuleAttentionAsync();
        _ruleTimer.Start();
        Unloaded += (_, _) => _ruleTimer?.Stop();
        _s.ConnectionChanged += OnListConnectionChanged;
        Unloaded += (_, _) => _s.ConnectionChanged -= OnListConnectionChanged;
        // The Hub's capabilities (sorting, filters, message lists) can arrive after the window: the list follows.
        _s.NavigationChanged += ApplyListSettingsOnUi;
        Unloaded += (_, _) => _s.NavigationChanged -= ApplyListSettingsOnUi;
        _ = LoadRuleAttentionAsync();
    }

    private void ApplyListSettingsOnUi() => OnUi(ApplyListSettings);

    private void OnListConnectionChanged() => OnUi(() =>
    {
        UpdateListChrome();
        UpdateEmpty();
    });

    // ───────────────────────────────────────────── sidebar ──

    /// <summary>Favorites: folders marked as favourite, with their mailbox's colour (web Sidebar "Favorites").</summary>
    private void AddFavorites(List<NavItem> items)
    {
        var state = _s.State;
        var favorites = FolderModel.Favorites(state.AllFolders, state.Mailboxes, ShowHiddenFolders);
        if (favorites.Count == 0) return;
        items.Add(new NavItem { Kind = NavKind.Section, Key = "section:favorites", Label = Loc.Get("MailNav_Favorites") });
        foreach (var f in favorites)
        {
            var mb = state.Mailbox(f.MailboxId);
            // Spam, Drafts and Trash are not unread lists (web folderCount).
            var count = f.Role is FolderRoles.Spam or FolderRoles.Drafts or FolderRoles.Trash ? 0 : f.UnreadCount;
            items.Add(new NavItem
            {
                Kind = NavKind.Favorite, Key = "fav:" + f.Id, FolderId = f.Id, MailboxId = f.MailboxId, Label = f.Title, Title = f.Title,
                Marker = Ui.Brush(mb?.Color), Tip = $"{f.ShownPath} · {mb?.Email ?? ""}", Unread = UnreadText(count),
                Query = f.Selectable ? new ThreadListQuery { View = "folder:" + f.Id } : null, Dimmed = f.Hidden,
            });
        }
    }

    /// <summary>A section header's button: "+" after Mailboxes adds a mailbox.</summary>
    private void OnNavSectionAction(object sender, RoutedEventArgs e)
    {
        if ((sender as FrameworkElement)?.DataContext is NavItem { Key: "section:mailboxes" }) ShowAddMailbox();
    }

    /// <summary>The add-mailbox dialog over the mail window (web: ui.addMailboxOpen), else in Settings.</summary>
    private void ShowAddMailbox()
    {
        Log.Info("mailboxes: add from the mail window");
        if (HostWindow is null)
        {
            Settings.SettingsView.Open(_s, "mailboxes/add");
            return;
        }
        var ctx = new Settings.SettingsContext(_s, HostWindow, (message, label, action, error, ms) => ShowNotice(message, error, ms, label, action));
        _ = Settings.AddMailboxDialog.ShowAsync(ctx);
    }

    /// <summary>Rule mail that couldn't be sent waits for the person: a way to it from the mail window (web RuleQueueLink).</summary>
    private async Task LoadRuleAttentionAsync()
    {
        var n = 0;
#if DEBUG
        if (DevOptions.RuleAttention is { } dev) n = dev;
        else
#endif
        if (_s.Api is { } api) n = await Settings.RuleQueuePage.AttentionCountAsync(api);
        RuleQueueLink.Visibility = n > 0 ? Visibility.Visible : Visibility.Collapsed;
        RuleQueueCount.Text = n.ToString("N0", CultureInfo.CurrentCulture);
        AutomationProperties.SetName(RuleQueueLink, Loc.Format("MailList_RuleMailAutomation", RuleQueueCount.Text));
    }

    private void OnRuleQueueLink(object sender, RoutedEventArgs e) => Settings.SettingsView.Open(_s, "rule-queue");

    // ─────────────────────────────── filter chip and unread spectrum ──

    /// <summary>Mailboxes as the list sees them (Debug: --dev-mailbox-status shows states devmail can't produce).</summary>
    private Mailbox Seen(Mailbox m)
    {
#if DEBUG
        if (DevOptions.MailboxStatus.TryGetValue(m.Email, out var o))
            return m with { Status = o.Status, Backfill = new BackfillState { Progress = o.Progress } };
#endif
        return m;
    }

    /// <summary>The mailboxes of the space on screen (all without one), in sidebar order.</summary>
    private List<Mailbox> SpaceMailboxes()
    {
        var ids = _query.Space is { } sp ? _s.State.Space(sp)?.MailboxIds : null;
        return _s.State.Mailboxes.Where(m => ids is null || ids.Contains(m.Id)).Select(Seen).ToList();
    }

    private Mailbox? FilterMailbox => _query.Mailbox is { } id && _s.State.Mailbox(id) is { } m ? Seen(m) : null;

    /// <summary>The chip and the spectrum under the list title.</summary>
    private void UpdateListChrome()
    {
        var filter = !IsAttachmentsView && (_searchText is null || _query.View == "search") ? FilterMailbox : null;
        FilterChip.Visibility = filter is null ? Visibility.Collapsed : Visibility.Visible;
        if (filter is not null)
        {
            FilterChipDot.Fill = Ui.Brush(filter.Color);
            FilterChipText.Text = Loc.Format("MailList_OnlyMailbox", filter.Email);
        }
        UpdateSpectrum();
        UpdateListAccountButton();
    }

    /// <summary>"All accounts ▾" / the mailbox's address under the title: narrows the list on screen.</summary>
    private void UpdateListAccountButton()
    {
        var show = _query.View != "search" && _searchText is null && !IsSpecialView && !IsAttachmentsView && SpaceMailboxes().Count > 1;
        ListAccountButton.Visibility = show ? Visibility.Visible : Visibility.Collapsed;
        if (show)
        {
            // An icon and a short label: "All", or the mailbox's name before the @.
            var email = FilterMailbox?.Email;
            var label = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 5 };
            label.Children.Add(new FontIcon { Glyph = email is null ? "\uE716" : "\uE77B", FontSize = 13 });
            label.Children.Add(_accountLabel = new TextBlock { Text = email?.Split('@')[0] ?? Loc.Get("MailList_All"), MaxWidth = 90, TextTrimming = TextTrimming.CharacterEllipsis });
            ListAccountButton.Content = label;
            var full = email ?? Loc.Get("MailList_AllAccounts");
            ToolTipService.SetToolTip(ListAccountButton, full);
            AutomationProperties.SetName(ListAccountButton, full);
        }
        UpdateListPill();
    }

    private void UpdateListPill()
    {
        ListPill.Visibility = ListAccountButton.Visibility == Visibility.Visible || SortButton.Visibility == Visibility.Visible ? Visibility.Visible : Visibility.Collapsed;
        FitListHeader();
    }

    private TextBlock? _accountLabel;

    /// <summary>
    /// The title comes first: when it doesn't fit beside the buttons, the account button drops to its
    /// icon, then Refresh goes (F5 and the automatic sync stay).
    /// </summary>
    private void FitListHeader()
    {
        var room = ListHeader.ActualWidth - ListHeader.Padding.Left - ListHeader.Padding.Right;
        if (room <= 0) return;
        if (_accountLabel is not null) _accountLabel.Visibility = Visibility.Visible;
        RefreshButton.Visibility = Visibility.Visible;
        double Width(FrameworkElement e)
        {
            if (e.Visibility != Visibility.Visible) return 0;
            e.Measure(new Windows.Foundation.Size(double.PositiveInfinity, double.PositiveInfinity));
            return e.DesiredSize.Width;
        }
        var title = Width(ListTitle);
        bool Fits() => title + Width(FilterButton) + Width(ListPill) + Width(RefreshButton) + Width(SelectButton) + ListHeader.ColumnSpacing * 5 <= room;
        if (!Fits() && _accountLabel is not null) _accountLabel.Visibility = Visibility.Collapsed;
        if (!Fits()) RefreshButton.Visibility = Visibility.Collapsed;
        ListHeader.InvalidateMeasure();
    }

    private void OnAccountMenuOpening(object? sender, object e)
    {
        ListAccountMenu.Items.Clear();
        var active = _query.Mailbox;
        var all = new RadioMenuFlyoutItem { Text = Loc.Get("MailList_AllAccounts"), GroupName = "account", IsChecked = active is null };
        AutomationProperties.SetAutomationId(all, "Account-all");
        all.Click += (_, _) => PickMailbox(null);
        ListAccountMenu.Items.Add(all);
        ListAccountMenu.Items.Add(new MenuFlyoutSeparator());
        foreach (var m in SpaceMailboxes())
        {
            var id = m.Id;
            var item = new RadioMenuFlyoutItem { Text = m.Email, GroupName = "account", IsChecked = active == id };
            AutomationProperties.SetAutomationId(item, "Account-" + id);
            item.Click += (_, _) => PickMailbox(id);
            ListAccountMenu.Items.Add(item);
        }
    }

    private string _spectrumKey = "";

    /// <summary>
    /// How the inbox's unread mail is spread across the mailboxes (web UnreadSpectrum): one band per
    /// mailbox, as wide as its unread count, and a legend; a click shows only that mailbox, again all.
    /// Inbox without a split, with more than one mailbox.
    /// </summary>
    private void UpdateSpectrum()
    {
        var mailboxes = SpaceMailboxes();
        var show = _query.View == "inbox" && _query.Split is null && _searchText is null && mailboxes.Count > 1 && !IsSpecialView && !ShortList;
        Spectrum.Visibility = show ? Visibility.Visible : Visibility.Collapsed;
        if (!show) return;
        var active = _query.Mailbox;
        var bands = mailboxes.Select(m => (M: m, N: _counts?.Mailboxes.GetValueOrDefault(m.Id)?.InboxUnread ?? 0)).ToList();
        var key = string.Join("|", bands.Select(b => $"{b.M.Id}={b.N}={b.M.Color}={b.M.Email}")) + "|" + active + "|" + ActualTheme;
        if (key == _spectrumKey) return;
        _spectrumKey = key;
        var total = bands.Sum(b => b.N);
        var names = ListModel.SpectrumNames(mailboxes);
        Spectrum.Children.Clear();

        var bar = new Grid { Height = 10, ColumnSpacing = 3 };
        AutomationProperties.SetAccessibilityView(bar, Microsoft.UI.Xaml.Automation.Peers.AccessibilityView.Raw);
        var legend = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 12 };
        for (var i = 0; i < bands.Count; i++)
        {
            var (m, n) = bands[i];
            var isActive = active == m.Id;
            var dim = active is not null && !isActive;
            bar.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(ListModel.SpectrumWeight(n, total), GridUnitType.Star), MinWidth = 10 });
            var band = new Border
            {
                Height = isActive ? 10 : 6, CornerRadius = new CornerRadius(3), Background = Ui.Brush(m.Color), Opacity = dim ? 0.35 : 1,
                VerticalAlignment = VerticalAlignment.Center,
            };
            ToolTipService.SetToolTip(band, Loc.Format("MailList_BandTip", m.Email, n.ToString("N0", CultureInfo.CurrentCulture)));
            var id = m.Id;
            band.Tapped += (_, _) => PickMailbox(active == id ? null : id);
            Grid.SetColumn(band, i);
            bar.Children.Add(band);

            var keyButton = new Button
            {
                Background = Ui.Transparent, BorderThickness = new Thickness(0), Padding = new Thickness(2, 1, 4, 1), MinHeight = 24,
                Opacity = dim ? 0.35 : 1,
                Content = new StackPanel
                {
                    Orientation = Orientation.Horizontal, Spacing = 6,
                    Children =
                    {
                        new Rectangle { Width = 7, Height = 7, RadiusX = 2, RadiusY = 2, Fill = Ui.Brush(m.Color), VerticalAlignment = VerticalAlignment.Center },
                        new TextBlock
                        {
                            Text = names.GetValueOrDefault(m.Id, m.Email), Style = (Style)Application.Current.Resources["CaptionTextBlockStyle"],
                            Foreground = (Brush)Application.Current.Resources[isActive ? "TextFillColorPrimaryBrush" : "TextFillColorSecondaryBrush"],
                            VerticalAlignment = VerticalAlignment.Center,
                        },
                        new TextBlock
                        {
                            Text = n.ToString("N0", CultureInfo.CurrentCulture), Style = (Style)Application.Current.Resources["CaptionTextBlockStyle"],
                            FontWeight = Microsoft.UI.Text.FontWeights.SemiBold, VerticalAlignment = VerticalAlignment.Center,
                        },
                    },
                },
            };
            ToolTipService.SetToolTip(keyButton, m.Email);
            AutomationProperties.SetName(keyButton, isActive ? Loc.Get("MailList_ShowAllMailboxes") : Loc.Format("MailList_ShowOnlyMailbox", m.Email, n.ToString("N0", CultureInfo.CurrentCulture)));
            AutomationProperties.SetAutomationId(keyButton, "SpectrumKey-" + m.Email);
            keyButton.Click += (_, _) => PickMailbox(active == id ? null : id);
            legend.Children.Add(keyButton);
        }
        Spectrum.Children.Add(bar);
        Spectrum.Children.Add(legend);
    }

    /// <summary>Narrows the inbox to one mailbox (null: all of them again).</summary>
    private void PickMailbox(string? id)
    {
        Log.Info("list: mailbox filter " + (id is null ? "off" : "on"));
        // Outside a space the sidebar has an entry for each case: the mailbox (its inbox) or the Inbox.
        if (_query.Space is null && _searchText is null && _query.View == "inbox")
        {
            SelectNav(id is null ? "view:inbox" : "mailbox:" + id);
            return;
        }
        _query = _query with { Mailbox = id, Cursor = null };
        _ = ReloadListAsync(keepSelection: false);
    }

    private void OnClearMailboxFilter(object sender, RoutedEventArgs e)
    {
        if (_query.View == "inbox") PickMailbox(null);
        else
        {
            _query = _query with { Mailbox = null, Cursor = null };
            _ = ReloadListAsync(keepSelection: false);
        }
    }

    // ───────────────────────────────────────────── empty states ──

    private Action? _emptyAction;

    /// <summary>
    /// What an empty list says (web EmptyView, kind from listModel.emptyKind): downloading with its
    /// progress, a mailbox that needs signing in again, a split that's done, a list narrowed to one
    /// mailbox, the celebration for a sorted inbox, or the view's own sentence.
    /// </summary>
    private void UpdateEmpty()
    {
        UpdateSearchFooter();
        if (_threads is null || IsSpecialView || IsAttachmentsView) return;
        if (!_threads.Loaded || _threads.RowCount > 0)
        {
            ListEmpty.Visibility = Visibility.Collapsed;
            return;
        }
        var q = _query;
        var filter = FilterMailbox;
        List<Mailbox> feeding = filter is not null ? [filter] : SpaceMailboxes();
        var ready = _s.State.Mailboxes.Count > 0 || _s.State.Cursor > 0;
        var kind = q.View == "search" ? EmptyKind.Plain : ListModel.EmptyKindFor(q.View, q.Split, ready, feeding.Select(m => m.Status).ToList(), filter is not null);
        if (kind == EmptyKind.Loading)
        {
            ListEmpty.Visibility = Visibility.Collapsed;
            return;
        }
        ListEmptyProgress.Visibility = Visibility.Collapsed;
        ListEmptyIcon.Visibility = Visibility.Visible;
        SetAction(null, null);
        switch (kind)
        {
            case EmptyKind.NoMailboxes:
                SetEmpty("", Loc.Get("MailList_EmptyNoMailboxesTitle"), Loc.Get("MailList_EmptyNoMailboxesBody"));
                SetAction(Loc.Get("MailList_AddMailbox"), ShowAddMailbox);
                break;
            case EmptyKind.Syncing:
            {
                var busy = feeding.Where(m => m.Status is "connecting" or "backfilling").ToList();
                var pct = ListModel.SyncPercent(feeding);
                SetEmpty("", Loc.Get("MailList_EmptySyncingTitle"), busy.Count == 1
                    ? Loc.Format("MailList_EmptySyncingOne", busy[0].Email, pct)
                    : Loc.Format("MailList_EmptySyncingMany", pct));
                ListEmptyIcon.Visibility = Visibility.Collapsed;
                ListEmptyProgress.Visibility = Visibility.Visible;
                ListEmptyProgress.Value = Math.Max(4, pct);
                AutomationProperties.SetName(ListEmptyProgress, Loc.Format("MailNav_DownloadingAutomation", pct));
                break;
            }
            case EmptyKind.Reconnect:
            {
                var mb = feeding.FirstOrDefault();
                SetEmpty("", Loc.Get("MailList_EmptyReconnectTitle"), mb is not null
                    ? Loc.Format("MailList_EmptyReconnectBody", mb.Email)
                    : Loc.Get("MailList_EmptyReconnectBodyNone"));
                SetAction(Loc.Get("MailList_Reconnect"), () => Settings.SettingsView.Open(_s, mb is null ? "mailboxes" : "mailboxes/reconnect:" + mb.Id));
                break;
            }
            case EmptyKind.Filtered:
                SetEmpty("", Loc.Get("MailList_EmptyFilteredTitle"), filter is not null ? Loc.Format("MailList_EmptyFilteredBodyMailbox", filter.Email) : Loc.Get("MailList_EmptyFilteredBody"));
                SetAction(Loc.Get("MailList_ShowAllMailboxes"), () => OnClearMailboxFilter(this, new RoutedEventArgs()));
                break;
            case EmptyKind.Split:
                SetEmpty("", Loc.Get("MailList_EmptySplitTitle"), Loc.Get("MailList_EmptySplitBody"));
                break;
            case EmptyKind.Zero:
                SetEmpty("", Loc.Get("MailList_EmptyZeroTitle"), feeding.Count > 1 ? Loc.Format("MailList_EmptyZeroBodyMany", feeding.Count) : Loc.Get("MailList_EmptyZeroBodyOne"));
                break;
            default:
                SetEmptyFor(q);
                if (filter is not null) SetAction(Loc.Get("MailList_ShowAllMailboxes"), () => OnClearMailboxFilter(this, new RoutedEventArgs()));
                break;
        }
        ListEmpty.Visibility = ServerFoundSomething ? Visibility.Collapsed : Visibility.Visible;

        void SetAction(string? label, Action? act)
        {
            _emptyAction = act;
            ListEmptyAction.Content = label;
            ListEmptyAction.Style = (Style)Application.Current.Resources[kind is EmptyKind.NoMailboxes or EmptyKind.Reconnect ? "AccentButtonStyle" : "DefaultButtonStyle"];
            ListEmptyAction.Visibility = label is null ? Visibility.Collapsed : Visibility.Visible;
        }
    }

    private void OnEmptyAction(object sender, RoutedEventArgs e) => _emptyAction?.Invoke();

    // ───────────────────────────────────────────── paging ──

    /// <summary>A page of the list. Debug: dev-paging.txt beside the engine file ("delay MS", "fail", "fail offline") slows or breaks the next pages.</summary>
    private static async Task<ThreadPage> LoadPageAsync(PosternApiClient api, ThreadListQuery query, string? cursor, CancellationToken ct)
    {
#if DEBUG
        if (cursor is not null && DevOptions.EngineFile is { } ef && System.IO.Path.Combine(System.IO.Path.GetDirectoryName(ef) ?? ".", "dev-paging.txt") is var hook && File.Exists(hook))
        {
            var what = (await File.ReadAllTextAsync(hook, ct)).Trim();
            Log.Info("dev: paging hook " + what);
            if (what.StartsWith("delay", StringComparison.Ordinal) && int.TryParse(what[5..].Trim(), out var ms)) await Task.Delay(ms, ct);
            else if (what == "fail offline") throw new PosternApiException(null, "network", "The engine can't be reached.");
            else if (what == "fail") throw new PosternApiException(System.Net.HttpStatusCode.InternalServerError, "internal", "Something went wrong.");
        }
#endif
        var page = await api.GetThreadsAsync(query with { Cursor = cursor, Limit = 50 }, ct);
        return page with { Threads = page.Threads.Select(t => t.ListedIn(query.View)).ToList() };
    }

    /// <summary>"Loading older conversations", or "Couldn't load older conversations." with Try again (web list-more).</summary>
    private void UpdatePaging()
    {
        var t = _threads;
        UpdatePosition();
        var error = t?.LoadMoreError;
        var loading = t?.LoadingMore == true;
        ListMore.Visibility = t is not null && t.RowCount > 0 && (loading || error is not null) ? Visibility.Visible : Visibility.Collapsed;
        ListMoreRing.IsActive = loading && error is null;
        ListMoreRing.Visibility = loading && error is null ? Visibility.Visible : Visibility.Collapsed;
        ListMoreRetry.Visibility = error is not null ? Visibility.Visible : Visibility.Collapsed;
        ListMoreText.Text = error is null ? Loc.Get("MailList_Loading")
            : error.Code == "network" ? Loc.Get("MailList_LoadMoreOffline") : Loc.Get("MailList_LoadMoreFailed");
        if (error is not null) Log.Info("list: a page failed: " + error.Message);
    }

    private async void OnRetryPage(object sender, RoutedEventArgs e)
    {
        if (_threads is { } t) await t.RetryLoadMoreAsync();
    }

    // ───────────────────────────────────────────── scrolling ──

    private void HookListScroll()
    {
        if (_listScroll is not null) return;
        _listScroll = FindChild<ScrollViewer>(ThreadList);
        if (_listScroll is null) return;
        _listScroll.ViewChanged += (_, _) => AnchorRows();
        AnchorRows();
    }

    /// <summary>
    /// Rows that arrive above the first visible one (new mail while scrolled down) would push the list
    /// down: the rows on screen stay where they are. At the very top new mail simply appears (web
    /// ThreadList anchoredScrollTop).
    /// </summary>
    private void AnchorRows()
    {
        if (_listScroll is null || ThreadList.ItemsPanelRoot is not ItemsStackPanel panel) return;
        var mode = _listScroll.VerticalOffset <= 1 ? ItemsUpdatingScrollMode.KeepScrollOffset : ItemsUpdatingScrollMode.KeepItemsInView;
        if (panel.ItemsUpdatingScrollMode != mode) panel.ItemsUpdatingScrollMode = mode;
    }

    private void ScrollListToTop()
    {
        HookListScroll();
        _listScroll?.ChangeView(null, 0, null, true);
        AnchorRows();
    }

    private static T? FindChild<T>(DependencyObject root) where T : DependencyObject
    {
        for (var i = 0; i < VisualTreeHelper.GetChildrenCount(root); i++)
        {
            var c = VisualTreeHelper.GetChild(root, i);
            if (c is T t) return t;
            if (FindChild<T>(c) is { } found) return found;
        }
        return null;
    }

    // ───────────────────────────────────────── rows: headers and search words ──

    /// <summary>Per row as it is shown: section headers can't be selected or focused; search words are marked.</summary>
    private void PrepareRow(Microsoft.UI.Xaml.Controls.Primitives.SelectorItem container, ThreadItem item)
    {
        if (item.IsHeader)
        {
            container.IsEnabled = false;
            container.IsTabStop = false;
            container.MinHeight = 0;
            AutomationProperties.SetName(container, item.HeaderLabel);
            return;
        }
        container.IsEnabled = true;
        container.ClearValue(Control.IsTabStopProperty);
        // The column layout's rows are as low as a Windows details view's.
        if (_columnsOn) container.MinHeight = 28;
        else container.ClearValue(FrameworkElement.MinHeightProperty);
        if (container.ContentTemplateRoot is not FrameworkElement root) return;
        if (root.FindName("Cells") is ColumnsPanel cells) cells.Layout = _columnLayout;
        Mark(root.FindName("SubjectText") as TextBlock, (item.Subject, 0));
        Mark(root.FindName("SnippetText") as TextBlock, (item.Snippet, 0));
        // Compact rows: subject, two spaces, snippet in one line (the snippet only with preview lines).
        if (item.CompactSnippet.Length > 0) Mark(root.FindName("CompactText") as TextBlock, (item.Subject, 0), (item.Snippet, item.Subject.Length + 2));
        else Mark(root.FindName("CompactText") as TextBlock, (item.Subject, 0));
        PaintRow(root, item, container.IsSelected, item.Key == _hoverId);
        // The sender's initials (Settings → Appearance → Sender pictures).
        if (root.FindName("RowAvatar") is AvatarView avatar && item.ShowAvatar)
        {
            avatar.Size = root.FindName("CompactText") is null ? 32 : 20;
            avatar.Address = item.AvatarAddress;
        }
        // A row that is re-created or re-used under the pointer keeps (or loses) its quick actions by conversation.
        if (root.FindName("RowHover") is FrameworkElement hover)
        {
            var over = item.Key == _hoverId;
            if (over && FindRowGrid(hover) is { } grid) _hoverRow = grid;
            if (over) ShowHover(root, true);
            else hover.Visibility = Visibility.Collapsed;
        }
    }

    /// <summary>Marks the search words in a text block (web ThreadRow Marked).</summary>
    private void Mark(TextBlock? tb, params (string Text, int Offset)[] parts)
    {
        if (tb is null) return;
        tb.TextHighlighters.Clear();
        if (_terms.Count == 0) return;
        TextHighlighter? h = null;
        foreach (var (text, offset) in parts)
            foreach (var (start, length) in SearchModel.HighlightRanges(text, _terms))
            {
                h ??= new TextHighlighter { Background = HighlightBrush };
                h.Ranges.Add(new TextRange { StartIndex = start + offset, Length = length });
            }
        if (h is not null) tb.TextHighlighters.Add(h);
    }

    // ───────────────────────────────────────────── row colours ──

    /// <summary>
    /// Tints a coloured conversation's whole row. The tint is see-through over the list's own hover
    /// and selection fill, and gets stronger (with a frame when selected) so the states stay apart.
    /// </summary>
    private void PaintRow(FrameworkElement root, ThreadItem item, bool selected, bool hover)
    {
        if (root.FindName("RowTint") is not Border tint) return;
        if (item.RowColor is not { } color)
        {
            tint.Background = null;
            tint.BorderThickness = new Thickness(0);
            return;
        }
        var opacity = FlagColors.RowTint(root.ActualTheme == ElementTheme.Dark, hover, selected);
        // High contrast keeps Windows' own colours: a frame only, never a fill under the text.
        var contrast = _accessibility.HighContrast;
        tint.Background = contrast ? null : new SolidColorBrush(color) { Opacity = opacity };
        tint.BorderBrush = new SolidColorBrush(color);
        tint.BorderThickness = new Thickness(selected || contrast ? 1.5 : 0);
    }

    private readonly Windows.UI.ViewManagement.AccessibilitySettings _accessibility = new();

    /// <summary>Paints the rows on screen again (selection or theme changed).</summary>
    private void RepaintRows(IEnumerable<object>? items = null)
    {
        var rows = items?.OfType<ThreadItem>() ?? _threads?.Rows;
        if (rows is null) return;
        foreach (var item in rows)
            if (!item.IsHeader && ThreadList.ContainerFromItem(item) is ListViewItem { ContentTemplateRoot: FrameworkElement root } container)
                PaintRow(root, item, container.IsSelected, item.Key == _hoverId);
    }

    // ───────────────────────────────────────────── quick actions ──

    private static FrameworkElement? FindRowGrid(FrameworkElement hover) => hover.Parent as FrameworkElement;

    /// <summary>The pointer rests on a row: its quick actions show, and after 120 ms the conversation is fetched ahead (web ThreadRow).</summary>
    private void OnRowPointerEntered(object sender, PointerRoutedEventArgs e)
    {
        if (e.Pointer.PointerDeviceType != PointerDeviceType.Mouse || sender is not FrameworkElement row || row.DataContext is not ThreadItem { IsHeader: false } t) return;
        if (_hoverRow is not null && !ReferenceEquals(_hoverRow, row)) ShowHover(_hoverRow, false);
        _hoverRow = row;
        _hoverId = t.Key;
        ShowHover(row, true);
        _hoverTimer ??= DispatcherQueue.CreateTimer();
        _hoverTimer.Stop();
        _hoverTimer.Interval = TimeSpan.FromMilliseconds(120);
        _hoverTimer.IsRepeating = false;
        _hoverTimer.Tick -= OnHoverTick;
        _hoverTimer.Tick += OnHoverTick;
        _hoverTimer.Start();
    }

    private void OnHoverTick(Microsoft.UI.Dispatching.DispatcherQueueTimer sender, object args)
    {
        if (_hoverRow?.DataContext is ThreadItem { IsHeader: false } t) Prefetch(t.Id);
    }

    private void OnRowPointerExited(object sender, PointerRoutedEventArgs e)
    {
        if (sender is not FrameworkElement row) return;
        // The row also hears "exited" when something over it changes (a tooltip, a re-layout) while
        // the pointer has not moved off: only leaving its bounds hides the quick actions.
        var p = e.GetCurrentPoint(row).Position;
        var inside = p.X >= 0 && p.Y >= 0 && p.X < row.ActualWidth && p.Y < row.ActualHeight;
        if (inside && e.Pointer.PointerDeviceType == PointerDeviceType.Mouse) return;
        // A row taken off the screen (the list replaced it with a fresh one for a changed conversation)
        // says "exited" too: the new row under the pointer keeps the quick actions (PrepareRow).
        if (!row.IsLoaded || row.ActualWidth <= 0) return;
        ShowHover(row, false);
        if (ReferenceEquals(row, _hoverRow) || (row.DataContext as ThreadItem)?.Key == _hoverId)
        {
            _hoverRow = null;
            _hoverId = null;
            _hoverTimer?.Stop();
        }
    }

    private void ShowHover(FrameworkElement row, bool show)
    {
        if (row.FindName("RowHover") is not FrameworkElement hover) return;
        hover.Visibility = show ? Visibility.Visible : Visibility.Collapsed;
        if (row.DataContext is ThreadItem item) PaintRow(row, item, ThreadList.SelectedItems.Contains(item), show);
        if (!show || hover is not Border { Child: Panel buttons }) return;
        foreach (var b in buttons.Children.OfType<Button>())
        {
            var shortcut = b.Tag switch
            {
                "archive" => "thread.archive",
                "trash" => "thread.trash",
                "read" => (row.DataContext as ThreadItem)?.IsUnread == true ? "thread.read" : "thread.unread",
                "snooze" => "thread.snooze",
                _ => "thread.star",
            };
            var name = AutomationProperties.GetName(b);
            var hint = KeyHint(shortcut);
            ToolTipService.SetToolTip(b, hint.Length > 0 ? $"{name} ({hint})" : name);
        }
    }

    private async void OnRowQuickAction(object sender, RoutedEventArgs e)
    {
        if (sender is not Button b || b.DataContext is not ThreadItem { IsHeader: false } t) return;
        IReadOnlyList<string> ids = [t.Key];
        Log.Info($"list: quick action {b.Tag}");
        switch (b.Tag as string)
        {
            case "archive": await Archive(ids); break;
            case "trash": await Trash(ids); break;
            case "read": await MarkRead(ids, t.IsUnread); break;
            case "star": await Star(ids, !t.Summary.Flagged); break;
            case "snooze":
                var f = new MenuFlyout();
                var sub = SnoozeMenu(ids);
                foreach (var i in sub.Items.ToList()) { sub.Items.Remove(i); f.Items.Add(i); }
                f.ShowAt(b);
                break;
        }
    }

    /// <summary>Fetches a conversation ahead (the pointer rests on its row); opening it soon after uses the answer.</summary>
    private void Prefetch(string id)
    {
        if (_s.Api is not { } api || id == _shownThreadId) return;
        if (_prefetched.TryGetValue(id, out var p) && DateTime.UtcNow - p.At < TimeSpan.FromSeconds(30)) return;
        var task = api.GetThreadAsync(id);
        _prefetched[id] = (DateTime.UtcNow, task);
        Log.Info("prefetch: thread " + id);
        // Keep the cache small: the newest few.
        foreach (var old in _prefetched.OrderByDescending(x => x.Value.At).Skip(8).Select(x => x.Key).ToList()) _prefetched.Remove(old);
        _ = task.ContinueWith(_ => { }, TaskScheduler.Default);
    }

    /// <summary>The conversation: from a fetch ahead when it is fresh, else from the engine.</summary>
    private Task<ThreadDetail> FetchThreadAsync(PosternApiClient api, string id, CancellationToken ct)
    {
        if (_prefetched.Remove(id, out var p) && DateTime.UtcNow - p.At < TimeSpan.FromSeconds(30) && !p.Task.IsFaulted && !p.Task.IsCanceled)
        {
            Log.Info("prefetch: used for " + id);
            return p.Task.WaitAsync(ct);
        }
        return api.GetThreadAsync(id, ct);
    }

    // ───────────────────────────────────────────── selection ──

    private void OnBulkSelectAll(object sender, RoutedEventArgs e)
    {
        ThreadList.SelectionMode = ListViewSelectionMode.Multiple;
        SelectAllRows();
        UpdateSelectionUi();
    }

    /// <summary>Selects every loaded conversation (never the section headers).</summary>
    private void SelectAllRows()
    {
        if (_threads is null) return;
        if (!_threads.Any(t => t.IsHeader))
        {
            ThreadList.SelectAll();
            return;
        }
        SelectRanges(_threads.Select((t, i) => (t, i)).Where(x => !x.t.IsHeader).Select(x => x.i));
    }

    private void SelectRanges(IEnumerable<int> indices)
    {
        foreach (var (start, length) in ListModel.IndexRanges(indices))
            ThreadList.SelectRange(new Microsoft.UI.Xaml.Data.ItemIndexRange(start, (uint)length));
    }

    // ──────────────────────────────────────── select menu ──

    private bool _selectingAll;

    /// <summary>The select button's menu (web ThreadList select-all, Mac SelectMenu): the first 10/25/50/100, the visible ones, all.</summary>
    private void OnSelectMenuOpening(object? sender, object e)
    {
        SelectMenu.Items.Clear();
        var first = new MenuFlyoutSubItem { Text = Loc.Get("MailSelect_First"), Icon = new FontIcon { Glyph = "\uE762" } };
        AutomationProperties.SetAutomationId(first, "SelectFirst");
        foreach (var n in ListModel.SelectFirstCounts)
        {
            var item = new MenuFlyoutItem { Text = n.ToString(CultureInfo.CurrentCulture) };
            AutomationProperties.SetAutomationId(item, "SelectFirst" + n);
            item.Click += async (_, _) => await SelectFirstAsync(n);
            first.Items.Add(item);
        }
        SelectMenu.Items.Add(first);
        var visible = new MenuFlyoutItem { Text = Loc.Get("MailSelect_Visible"), Icon = new FontIcon { Glyph = "\uE7B3" } };
        AutomationProperties.SetAutomationId(visible, "SelectVisible");
        visible.Click += (_, _) => SelectVisible();
        SelectMenu.Items.Add(visible);
        var all = new MenuFlyoutItem { Text = Loc.Get("MailSelect_All"), Icon = new FontIcon { Glyph = "\uE8B3" } };
        AutomationProperties.SetAutomationId(all, "SelectEverything");
        all.Click += async (_, _) => await SelectEverythingAsync();
        var hint = KeyHint("select.all");
        if (hint.Length > 0) all.KeyboardAcceleratorTextOverride = hint;
        SelectMenu.Items.Add(all);
        if (MarkAllReadCommands() is not null)
        {
            SelectMenu.Items.Add(new MenuFlyoutSeparator());
            var read = new MenuFlyoutItem { Text = Loc.Get("MailList_MarkAllRead"), Icon = new FontIcon { Glyph = "\uE8C3" } };
            AutomationProperties.SetAutomationId(read, "MarkAllRead");
            read.Click += async (_, _) => await MarkAllReadAsync();
            SelectMenu.Items.Add(read);
        }
    }

    /// <summary>"Mark all as read" for the list on screen (null where it isn't offered).</summary>
    private IReadOnlyList<MailCommand>? MarkAllReadCommands() => MarkAllReadCommands(_query);

    /// <summary>"Mark all as read" for a list (the one on screen, or a sidebar row's).</summary>
    private IReadOnlyList<MailCommand>? MarkAllReadCommands(ThreadListQuery q)
    {
        var state = _s.State;
        var space = q.Space is { } sp ? state.Space(sp)?.MailboxIds : null;
        return MailCommand.MarkAllRead(q.View, q.Split, q.Space, q.Mailbox,
            state.Hub?.Capabilities.Contains("viewMarkAllRead") == true,
            state.AllFolders.Where(f => f.Role == FolderRoles.Inbox), space?.ToList());
    }

    /// <summary>"Mark all as read" for a sidebar row's view, folder, mailbox or space (added to its right-click menu).</summary>
    private MenuFlyoutItem NavMarkAllReadItem(ThreadListQuery q, IReadOnlyList<MailCommand> commands, string key)
    {
        var read = new MenuFlyoutItem { Text = Loc.Get("MailList_MarkAllRead"), Icon = new FontIcon { Glyph = "\uE8C3" } };
        AutomationProperties.SetAutomationId(read, "NavMarkAllRead");
        read.Click += async (_, _) =>
        {
            // The rows of that list already on screen show it at once.
            var shown = q.Equals(_query) ? _threads?.Where(t => !t.IsHeader && t.Summary.UnreadCount > 0).Select(t => t.Summary.Id).ToList() ?? [] : [];
            var withRows = commands.Select((c, i) => i == 0 ? c with { ThreadIds = shown } : c).ToList();
            Log.Info($"nav: mark all as read in {key}");
            await RunMarkAllReadAsync(withRows);
        };
        return read;
    }

    /// <summary>Reads every unread conversation of the list, not only the loaded rows (those show it at once).</summary>
    private async Task MarkAllReadAsync()
    {
        if (MarkAllReadCommands() is not { } commands) return;
        var shown = _threads?.Where(t => !t.IsHeader && t.Summary.UnreadCount > 0).Select(t => t.Summary.Id).ToList() ?? [];
        var withRows = commands.Select((c, i) => i == 0 ? c with { ThreadIds = shown } : c).ToList();
        await RunMarkAllReadAsync(withRows);
    }

    /// <summary>"Mark all as read" with an Undo: the Hub says which messages it read.</summary>
    private async Task RunMarkAllReadAsync(IReadOnlyList<MailCommand> commands)
    {
        var (_, result) = await _runner.RunAsync(Loc.Get("MailList_MarkedAllRead"), commands, undoable: false);
        if (result is null) return;
        var unread = MailCommand.UnreadAgain(result);
        ShowNote(Loc.Get("MailList_MarkedAllRead"), ms: 15000, action: unread.Count == 0 ? null : async () =>
        {
            await RunAsync("", unread, undoable: false);
            await ReloadListAsync(keepSelection: true);
        });
    }

    /// <summary>The menu gives the focus back to the select button, which the bulk header may just have hidden: the list takes it.</summary>
    private void OnSelectMenuClosed(object? sender, object e) =>
        DispatcherQueue.TryEnqueue(() =>
        {
            if (ListHeader.Visibility != Visibility.Visible) ThreadList.Focus(FocusState.Programmatic);
        });

    /// <summary>Loads pages of the current list until <paramref name="done"/>; false when the list was replaced meanwhile.</summary>
    private async Task<bool> LoadPagesAsync(ThreadCollection t, Func<bool> done, int maxPages)
    {
        await ListModel.LoadUntilAsync(
            () => _threads != t || done(),
            () => t.CanLoadMore,
            () => t.LoadingMore,
            async () => (int)(await t.LoadMoreItemsAsync(50).AsTask()).Count,
            maxPages);
        return _threads == t;
    }

    /// <summary>The first <paramref name="n"/> conversations, loading more pages when fewer are loaded (Mac selectFirst).</summary>
    private async Task SelectFirstAsync(int n)
    {
        if (_threads is not { } t) return;
        if (!await LoadPagesAsync(t, () => t.RowCount >= n, ListModel.SelectFirstMaxPages)) return;
        var rows = t.Select((x, i) => (x, i)).Where(r => !r.x.IsHeader).Take(n).Select(r => r.i).ToList();
        SelectRows(rows);
        Log.Info($"list: select the first {n}, {rows.Count} selected");
    }

    /// <summary>The conversations wholly on screen now (web, Mac selectVisible).</summary>
    private void SelectVisible()
    {
        if (_threads is null) return;
        var rows = new List<int>();
        var height = ThreadList.ActualHeight;
        for (var i = 0; i < _threads.Count; i++)
        {
            if (_threads[i].IsHeader || ThreadList.ContainerFromIndex(i) is not ListViewItem c || c.Visibility != Visibility.Visible) continue;
            var top = c.TransformToVisual(ThreadList).TransformPoint(new Windows.Foundation.Point(0, 0)).Y;
            if (ListModel.FullyVisible(top, c.ActualHeight, height)) rows.Add(i);
        }
        SelectRows(rows);
        Log.Info($"list: select visible, {rows.Count} selected");
    }

    /// <summary>Every conversation here: loads the rest of the list first, up to 100 pages, with a spinner meanwhile (Mac selectEverything).</summary>
    private async Task SelectEverythingAsync()
    {
        if (_selectingAll || _threads is not { } t) return;
        _selectingAll = true;
        SelectButtonIcon.Visibility = Visibility.Collapsed;
        SelectButtonRing.Visibility = Visibility.Visible;
        SelectButtonRing.IsActive = true;
        UpdateSelectionUi();
        try
        {
            if (!await LoadPagesAsync(t, () => false, ListModel.SelectAllMaxPages)) return;
            ThreadList.SelectionMode = ListViewSelectionMode.Multiple;
            SelectAllRows();
            // The select button was disabled meanwhile, so the focus may have gone anywhere: back to the list (Esc, keys).
            ThreadList.Focus(FocusState.Programmatic);
            Log.Info($"list: select all, {SelectedThreads.Count} selected");
        }
        finally
        {
            _selectingAll = false;
            SelectButtonRing.IsActive = false;
            SelectButtonRing.Visibility = Visibility.Collapsed;
            SelectButtonIcon.Visibility = Visibility.Visible;
            UpdateSelectionUi();
        }
    }

    /// <summary>Exactly these rows, checked (the selection mode with checkboxes, so a click adds or removes one).</summary>
    private void SelectRows(IReadOnlyList<int> rows)
    {
        if (rows.Count == 0) return;
        _suppressThread = true;
        try
        {
            ThreadList.SelectionMode = ListViewSelectionMode.Multiple;
            ThreadList.SelectedItems.Clear();
            SelectRanges(rows);
            _anchorId = _threads?[rows[0]].Key;
        }
        finally
        {
            _suppressThread = false;
        }
        UpdateSelectionUi();
        ThreadList.Focus(FocusState.Programmatic);
    }

    /// <summary>Shift+X: the selection grows from the anchor to the focused row (web listModel extendSelection).</summary>
    private void ExtendSelectionByKey()
    {
        if (_threads is null) return;
        var row = FocusedThread(FocusManager.GetFocusedElement(XamlRoot)) ?? ThreadList.SelectedItem as ThreadItem;
        if (row is null || row.IsHeader) return;
        var ids = _threads.Rows.Select(t => t.Key).ToList();
        var next = ListModel.ExtendSelection(ids, SelectedThreads.Select(t => t.Key), _anchorId ?? _shownThreadId, row.Key);
        _anchorId ??= row.Key;
        _suppressThread = true;
        try
        {
            ThreadList.SelectionMode = ListViewSelectionMode.Multiple;
            foreach (var t in _threads.Rows.Where(t => next.Contains(t.Key) && !ThreadList.SelectedItems.Contains(t)).ToList())
                ThreadList.SelectedItems.Add(t);
        }
        finally
        {
            _suppressThread = false;
        }
        Log.Info($"list: Shift+X, {next.Count} selected");
        UpdateSelectionUi();
    }
}
