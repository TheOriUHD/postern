using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Input;
using Microsoft.UI.Xaml.Media;
using Microsoft.UI.Xaml.Media.Animation;
using Postern.App.Services;
using Postern.Core.Localization;
using Postern.Core.Settings;
using Windows.System;

namespace Postern.App.Views.Settings;

/// <summary>
/// The settings, in the main window in the mail's place, laid out like the Windows 11 Settings app: a
/// navigation pane grouped like the web app (You, Mail, Rules, App, Hub) with a search box, and
/// one page per section.
///
/// Section ids for <see cref="Open"/> and <c>--open settings:&lt;id&gt;</c> (the web's
/// /settings/&lt;id&gt;; see <see cref="SettingsSections"/>):
/// account, security, devices, mailboxes, identities, spaces, tags, senders, subscriptions, splits, templates,
/// rules, rule-activity, captured, rule-queue, notifications, appearance, reading, shortcuts, ai,
/// admin (admins only). Also accepted: profile→account, sending→reading, activity→rule-activity,
/// queue→rule-queue, capture→captured, signatures→identities, theme→appearance.
/// Two extra targets open a dialog over their section: "devices/pair" (connect a phone or
/// computer) and "mailboxes/add" (add a mailbox).
/// </summary>
public sealed partial class SettingsView : Grid
{
    private static SettingsView? _open;
    private static string? _last;

    /// <summary>The window the settings open in, and how it shows them over the mail (null: back to the mail). Set by the main window.</summary>
    internal static (Window Window, Action<SettingsView?> Show)? Place { get; set; }

    /// <summary>The settings are on screen.</summary>
    public static bool IsOpen => _open is not null;

    /// <summary>Signing out closes the settings of the old account, whatever is unsaved in them.</summary>
    public static void CloseOpen() => _open?.Remove();

    /// <summary>Back to the mail (a notification was pressed, say): false when an unsaved change keeps the settings open.</summary>
    public static async Task<bool> TryCloseAsync()
    {
        if (_open is not { } o) return true;
        if (o._ctx.CanLeave is { } can && !await can()) return false;
        o.Remove();
        return true;
    }

    /// <summary>Opens the settings in the main window, at <paramref name="section"/> when given.</summary>
    public static void Open(AppSession session, string? section = null)
    {
        Log.Info($"settings: open {section ?? "(last)"}");
        if (Place is not { } place) return;
        if (_open is not null && _open._session != session) CloseOpen();
        if (_open is null)
        {
            _open = new SettingsView(session, place.Window);
            place.Show(_open);
        }
        place.Window.Activate();
        _open.Navigate(section ?? _open._current ?? _last ?? "account");
        Log.Info("settings: shown");
    }

    private void Remove()
    {
        if (_open != this) return;
        _last = _current;
        _open = null;
        _toastTimer.Stop();
        AppTheme.Changed -= OnThemeChanged;
        _session.NavigationChanged -= OnNavigationChanged;
        _session.ConnectionChanged -= OnConnectionChanged;
        _host.Content = null; // the pages let go of their events as they leave the tree
        Place?.Show(null);
        Log.Info("settings: closed");
    }

    private readonly AppSession _session;
    private readonly SettingsContext _ctx;
    private readonly NavigationView _nav;
    private readonly ContentControl _host = new() { HorizontalContentAlignment = HorizontalAlignment.Stretch, VerticalContentAlignment = VerticalAlignment.Stretch, IsTabStop = false };
    private readonly BreadcrumbBar _crumbs = new() { Margin = new Thickness(40, 20, 40, 0), Visibility = Visibility.Collapsed };
    private readonly Dictionary<string, SettingsPage> _pages = [];
    private readonly List<(string Title, UIElement Page)> _stack = [];
    private readonly InfoBar _toast = new() { IsOpen = false, IsClosable = true, MaxWidth = 640, Margin = new Thickness(24), HorizontalAlignment = HorizontalAlignment.Center, VerticalAlignment = VerticalAlignment.Bottom };
    private readonly DispatcherTimer _toastTimer = new();
    private readonly InfoBadge _queueBadge = new() { Visibility = Visibility.Collapsed };
    private readonly AutoSuggestBox _search;
    private string? _current;
    private bool _selecting;

    private SettingsView(AppSession session, Window window)
    {
        _session = session;
        _ctx = new SettingsContext(session, window, this);

        _search = new AutoSuggestBox { PlaceholderText = Loc.Get("SettingsWindow_Find"), QueryIcon = new SymbolIcon(Symbol.Find) };
        AutomationProperties.SetAutomationId(_search, "settings-search");
        AutomationProperties.SetName(_search, Loc.Get("SettingsWindow_Find"));
        _search.TextChanged += (s, e) =>
        {
            if (e.Reason != AutoSuggestionBoxTextChangeReason.UserInput) return;
            var hits = SettingsSections.Search(s.Text, _ctx.IsAdmin);
            s.ItemsSource = hits.Count > 0 ? hits.Select(h => h.Label).ToList() : s.Text.Trim().Length > 0 ? [Loc.Get("SettingsWindow_NoResults")] : null;
        };
        _search.QuerySubmitted += (s, e) =>
        {
            var label = e.ChosenSuggestion as string ?? SettingsSections.Search(s.Text, _ctx.IsAdmin).FirstOrDefault()?.Label;
            var hit = SettingsSections.All.FirstOrDefault(x => x.Label == label);
            if (hit is null) return;
            s.Text = "";
            Navigate(hit.Id);
        };

        _nav = new NavigationView
        {
            // Auto: a narrow window keeps only the icons, so the page keeps its room.
            PaneDisplayMode = NavigationViewPaneDisplayMode.Auto,
            IsSettingsVisible = false,
            IsBackButtonVisible = NavigationViewBackButtonVisible.Visible,
            // Always there: from a page inside a section to the section, from a section back to the mail.
            IsBackEnabled = true,
            IsPaneToggleButtonVisible = true,
            PaneTitle = Loc.Get("SettingsWindow_TitleBar"),
            OpenPaneLength = 300,
            AutoSuggestBox = _search,
            IsTitleBarAutoPaddingEnabled = false,
            CompactModeThresholdWidth = 640,
            ExpandedModeThresholdWidth = 900,
        };
        AutomationProperties.SetAutomationId(_nav, "settings-nav");
        BuildMenu();
        _nav.SelectionChanged += (nv, e) =>
        {
            if (_selecting) return;
            if (e.SelectedItemContainer?.Tag is string id) _ = ShowSectionAsync(id);
        };
        _nav.BackRequested += (_, _) => _ = BackAsync();
        _nav.PaneOpening += (_, _) => ShowFooter(true);
        _nav.PaneClosing += (_, _) => ShowFooter(false);
        _nav.DisplayModeChanged += (_, _) => ShowFooter(_nav.IsPaneOpen);

        var contentGrid = new Grid();
        contentGrid.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
        contentGrid.RowDefinitions.Add(new RowDefinition { Height = new GridLength(1, GridUnitType.Star) });
        contentGrid.Children.Add(_crumbs);
        Grid.SetRow(_host, 1);
        contentGrid.Children.Add(_host);
        _crumbs.ItemClicked += async (_, e) =>
        {
            while (_stack.Count > e.Index)
                if (!await PopAsync()) break;
        };
        _host.ContentTransitions = [new ContentThemeTransition { VerticalOffset = 16 }];
        _nav.Content = contentGrid;

        // Shortcuts: without Hidden, WinUI shows "Ctrl+F" as the tooltip of whatever the pointer rests on
        // that has no tooltip of its own (the MailPage does the same).
        KeyboardAcceleratorPlacementMode = KeyboardAcceleratorPlacementMode.Hidden;
        Children.Add(_nav);
        AutomationProperties.SetAutomationId(_toast, "settings-toast");
        Children.Add(_toast);
        KeyboardAccelerators.Add(Accel(VirtualKey.F, VirtualKeyModifiers.Control, () =>
        {
            _nav.IsPaneOpen = true;
            DispatcherQueue.TryEnqueue(() => _search.Focus(FocusState.Keyboard));
        }));
        KeyboardAccelerators.Add(Accel(VirtualKey.W, VirtualKeyModifiers.Control, () => _ = TryCloseAsync()));
        KeyboardAccelerators.Add(Accel(VirtualKey.Left, VirtualKeyModifiers.Menu, () => _ = BackAsync()));
        KeyDown += (_, e) =>
        {
            if (e.Key != VirtualKey.Escape || e.Handled) return;
            e.Handled = true;
            _ = BackAsync();
        };

        // Esc and the shortcuts need the focus in here: when the settings open, and when a window made
        // narrower took away the control that had it.
        Loaded += (_, _) => KeepFocus();
        SizeChanged += (_, _) => KeepFocus();
        _nav.DisplayModeChanged += (_, _) => KeepFocus();

        _toastTimer.Tick += (_, _) =>
        {
            _toastTimer.Stop();
            _toast.IsOpen = false;
        };

        // Pages take theme brushes when built (see SettingsUi.Res): build them again when the theme changes.
        _builtTheme = SettingsUi.ThemeKey;
        AppTheme.Changed += OnThemeChanged;
        ActualThemeChanged += (_, _) => OnThemeChanged();
        _session.NavigationChanged += OnNavigationChanged;
        _session.ConnectionChanged += OnConnectionChanged;
        _ = LoadAsync();
    }

    private void KeepFocus() => DispatcherQueue.TryEnqueue(Microsoft.UI.Dispatching.DispatcherQueuePriority.Low, () =>
    {
        if (_open != this || XamlRoot is not { } root || VisualTreeHelper.GetOpenPopupsForXamlRoot(root).Count > 0) return;
        for (var at = FocusManager.GetFocusedElement(root) as DependencyObject; at is not null; at = VisualTreeHelper.GetParent(at))
            if (at == this) return;
        ((_nav.SelectedItem as Control) ?? _nav).Focus(FocusState.Programmatic);
    });

    private static KeyboardAccelerator Accel(VirtualKey key, VirtualKeyModifiers mods, Action a)
    {
        var k = new KeyboardAccelerator { Key = key, Modifiers = mods };
        k.Invoked += (_, e) =>
        {
            e.Handled = true;
            a();
        };
        return k;
    }

    private async Task LoadAsync()
    {
        try
        {
            await _ctx.LoadSettingsAsync();
        }
        catch (Exception e)
        {
            Log.Info("settings: couldn't load settings: " + e.Message);
            ShowToast(Loc.Format("SettingsWindow_LoadFailed", SettingsText.ErrorText(e)), Loc.Get("SettingsUi_TryAgain"), LoadAsync, true, 10000);
        }
        await RefreshQueueBadgeAsync();
    }

    private void BuildMenu()
    {
        _nav.MenuItems.Clear();
        string? group = null;
        foreach (var s in SettingsSections.Visible(_ctx.IsAdmin))
        {
            if (s.Group != group)
            {
                group = s.Group;
                _nav.MenuItems.Add(new NavigationViewItemHeader { Content = group });
            }
            var item = new NavigationViewItem { Content = s.Label, Tag = s.Id, Icon = new FontIcon { Glyph = s.Glyph } };
            AutomationProperties.SetAutomationId(item, "nav-" + s.Id);
            if (s.Id == "rule-queue") item.InfoBadge = _queueBadge;
            _nav.MenuItems.Add(item);
        }
        _nav.PaneFooter = _ctx.IsEngine ? HubIndicator() : null;
        ShowFooter(_nav.IsPaneOpen);
    }

    /// <summary>The Hub line needs the open pane: beside the icons alone it would be cut off.</summary>
    private void ShowFooter(bool open)
    {
        if (_nav.PaneFooter is UIElement f) f.Visibility = open ? Visibility.Visible : Visibility.Collapsed;
    }

    /// <summary>This device gets mail itself: whether its Hub is reachable (web: HubIndicator).</summary>
    private UIElement HubIndicator()
    {
        var online = _session.HubOnline;
        var dot = new Microsoft.UI.Xaml.Shapes.Ellipse { Width = 8, Height = 8, Fill = SettingsUi.Res(online ? "SystemFillColorSuccessBrush" : "SystemFillColorCautionBrush"), VerticalAlignment = VerticalAlignment.Center };
        var host = _ctx.HubHost ?? "";
        var link = new HyperlinkButton { Content = host, Padding = new Thickness(0), FontSize = 12 };
        ToolTipService.SetToolTip(link, Loc.Format("SettingsWindow_OpenWebApp", host));
        link.Click += (_, _) =>
        {
            if (_ctx.HubUrl is { } u) _ctx.OpenUrl(u);
        };
        var sp = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 6, Margin = new Thickness(16, 8, 12, 12) };
        sp.Children.Add(dot);
        sp.Children.Add(new TextBlock { Text = Loc.Get("SettingsWindow_YourHub"), FontSize = 12, VerticalAlignment = VerticalAlignment.Center, Foreground = SettingsUi.Res("TextFillColorSecondaryBrush") });
        sp.Children.Add(link);
        sp.Children.Add(new TextBlock { Text = "· " + Loc.Get(online ? "SettingsWindow_Connected" : "SettingsWindow_Unreachable"), FontSize = 12, VerticalAlignment = VerticalAlignment.Center, Foreground = SettingsUi.Res("TextFillColorSecondaryBrush") });
        ToolTipService.SetToolTip(sp, Loc.Get("SettingsWindow_HubTip"));
        AutomationProperties.SetAutomationId(sp, "settings-hub-indicator");
        return sp;
    }

    private void OnNavigationChanged()
    {
        // The signed-in user (role) or Hub may have arrived after the window opened.
        var visible = SettingsSections.Visible(_ctx.IsAdmin).Count;
        if (_nav.MenuItems.OfType<NavigationViewItem>().Count() != visible)
        {
            BuildMenu();
            if (_current is not null) Select(_current);
        }
    }

    private string _builtTheme;

    private void OnThemeChanged()
    {
        var key = SettingsUi.ThemeKey;
        if (key == _builtTheme) return;
        _builtTheme = key;
        _ctx.CanLeave = null;
        _stack.Clear();
        _pages.Clear();
        BuildMenu();
        if (_current is { } c)
        {
            Select(c);
            _ = ShowSectionAsync(c);
        }
    }

    private void OnConnectionChanged()
    {
        if (!_ctx.IsEngine) return;
        _nav.PaneFooter = HubIndicator();
        ShowFooter(_nav.IsPaneOpen);
    }

    /// <summary>Shows a section (id or alias; "devices/pair" and "mailboxes/add" open their dialog too).</summary>
    public void Navigate(string target)
    {
        var parts = target.Split('/', 2);
        var s = SettingsSections.Find(parts[0]);
        if (s is null || (s.AdminOnly && !_ctx.IsAdmin)) s = SettingsSections.Find("account")!;
        Select(s.Id);
        _ = ShowSectionAsync(s.Id, parts.Length > 1 ? parts[1] : null);
    }

    private void Select(string id)
    {
        _selecting = true;
        _nav.SelectedItem = _nav.MenuItems.OfType<NavigationViewItem>().FirstOrDefault(i => (string)i.Tag == id);
        _selecting = false;
    }

    private async Task ShowSectionAsync(string id, string? sub = null)
    {
        if (_current != id && _stack.Count > 0)
        {
            if (_ctx.CanLeave is { } can && !await can())
            {
                Select(_current!);
                return;
            }
            _ctx.CanLeave = null;
            _stack.Clear();
        }
        _current = id;
        if (!_pages.TryGetValue(id, out var page))
        {
            try
            {
                page = Create(id, _ctx);
            }
            catch (Exception e)
            {
                Log.Info($"settings: {id} failed to open: {e}");
                _host.Content = SettingsUi.State(Glyphs.Error, Loc.Get("SettingsWindow_PageFailed"), SettingsText.ErrorText(e));
                return;
            }
            _pages[id] = page;
        }
        ShowTop();
        page.OnShown();
        if (sub is not null && page is ISettingsTarget t)
        {
            // A dialog needs the page on screen (its XamlRoot): open it once the page has loaded.
            if (page.IsLoaded && page.XamlRoot is not null) t.OpenTarget(sub);
            else
            {
                RoutedEventHandler? h = null;
                h = (s, e) =>
                {
                    page.Loaded -= h;
                    DispatcherQueue.TryEnqueue(() => t.OpenTarget(sub));
                };
                page.Loaded += h;
            }
        }
    }

    /// <summary>Every section's page.</summary>
    private static SettingsPage Create(string id, SettingsContext ctx) => id switch
    {
        "account" => new AccountPage(ctx),
        "security" => new SecurityPage(ctx),
        "devices" => new DevicesPage(ctx),
        "mailboxes" => new MailboxesPage(ctx),
        "identities" => new IdentitiesPage(ctx),
        "signatures" => new SignaturesPage(ctx),
        "certificates" => new SigningPage(ctx),
        "spaces" => new SpacesPage(ctx),
        "tags" => new TagsPage(ctx),
        "senders" => new SendersPage(ctx),
        "subscriptions" => new SubscriptionsPage(ctx),
        "splits" => new SplitsPage(ctx),
        "templates" => new TemplatesPage(ctx),
        "import-export" => new ImportExportPage(ctx),
        "rules" => new RulesPage(ctx),
        "rule-import" => new RuleImportPage(ctx),
        "out-of-office" => new OutOfOfficePage(ctx),
        "rule-activity" => new RuleActivityPage(ctx),
        "captured" => new CapturedPage(ctx),
        "rule-queue" => new RuleQueuePage(ctx),
        "notifications" => new NotificationsPage(ctx),
        "appearance" => new AppearancePage(ctx),
        "reading" => new ReadingPage(ctx),
        "shortcuts" => new ShortcutsPage(ctx),
        "ai" => new AiPage(ctx),
        "updates" => new UpdatesPage(ctx),
        "admin" => new AdminPage(ctx),
        _ => new AccountPage(ctx),
    };

    private void ShowTop()
    {
        if (_stack.Count == 0)
        {
            _host.Content = _current is not null && _pages.TryGetValue(_current, out var p) ? p : null;
            _crumbs.Visibility = Visibility.Collapsed;
            _ctx.CanLeave = null;
        }
        else
        {
            _host.Content = _stack[^1].Page;
            var label = SettingsSections.Find(_current)?.Label ?? Loc.Get("SettingsWindow_TitleBar");
            // A long title (a mail's subject) ends in "…": the bar cuts it off without one.
            _crumbs.ItemsSource = new[] { label }.Concat(_stack.Select(s => s.Title.Length > 48 ? s.Title[..47].TrimEnd() + "…" : s.Title)).ToList();
            _crumbs.Visibility = Visibility.Visible;
        }
    }

    internal void Push(string title, UIElement page)
    {
        _stack.Add((title, page));
        ShowTop();
    }

    internal void Pop() => _ = PopAsync();

    /// <summary>Back: to the section, or from there to the mail.</summary>
    private async Task BackAsync()
    {
        if (_stack.Count > 0) await PopAsync();
        else await TryCloseAsync();
    }

    private async Task<bool> PopAsync()
    {
        if (_stack.Count == 0) return false;
        if (_ctx.CanLeave is { } can && !await can()) return false;
        _ctx.CanLeave = null;
        _stack.RemoveAt(_stack.Count - 1);
        ShowTop();
        if (_stack.Count == 0 && _current is not null && _pages.TryGetValue(_current, out var p)) p.OnShown();
        return true;
    }

    /// <summary>The snackbar (see <see cref="SettingsContext.Toast"/>).</summary>
    internal void ShowToast(string message, string? actionLabel, Func<Task>? action, bool error, int milliseconds)
    {
        _toastTimer.Stop();
        _toast.IsOpen = false;
        _toast.Title = "";
        _toast.Message = message;
        _toast.Severity = error ? InfoBarSeverity.Error : InfoBarSeverity.Informational;
        _toast.IsIconVisible = error;
        _toast.Background = SettingsUi.Res(error ? "SystemFillColorCriticalBackgroundBrush" : "SolidBackgroundFillColorTertiaryBrush");
        if (actionLabel is not null && action is not null)
        {
            var b = new Button { Content = actionLabel };
            AutomationProperties.SetAutomationId(b, "settings-toast-action");
            b.Click += async (_, _) =>
            {
                _toast.IsOpen = false;
                try
                {
                    await action();
                }
                catch (Exception e)
                {
                    ShowToast(SettingsText.ErrorText(e), null, null, true, 7000);
                }
            };
            _toast.ActionButton = b;
        }
        else
        {
            _toast.ActionButton = null;
        }
        _toast.IsOpen = true;
        _toastTimer.Interval = TimeSpan.FromMilliseconds(milliseconds);
        _toastTimer.Start();
    }

    private async Task RefreshQueueBadgeAsync()
    {
        try
        {
            var n = await RuleQueuePage.AttentionCountAsync(_ctx);
            _queueBadge.Value = n;
            _queueBadge.Visibility = n > 0 ? Visibility.Visible : Visibility.Collapsed;
            AutomationProperties.SetName(_queueBadge, Loc.Plural("SettingsWindow_QueueBadge", n));
        }
        catch
        {
            _queueBadge.Visibility = Visibility.Collapsed;
        }
    }

    /// <summary>Called by the queue page after it changed something.</summary>
    internal void QueueChanged() => _ = RefreshQueueBadgeAsync();
}

/// <summary>A page that can open a dialog or item named after the section in --open settings:&lt;id&gt;/&lt;target&gt;.</summary>
public interface ISettingsTarget
{
    void OpenTarget(string target);
}
