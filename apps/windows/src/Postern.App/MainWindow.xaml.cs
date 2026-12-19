using Microsoft.UI;
using Microsoft.UI.Input;
using Microsoft.UI.Windowing;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Postern.App.Services;
using Postern.App.Services.Desktop;
using Postern.App.Services.Updates;
using Postern.App.Views;
using Postern.Core.Compose;
using Postern.Core.Desktop;
using Postern.Core.Models;
using Windows.Graphics;
using Postern.Core.Localization;

namespace Postern.App;

/// <summary>
/// The one main window: onboarding until a Hub is connected, then the mail window. Owns
/// the session (engine, API, live updates) and switches screens when its status changes.
/// Also the app's desktop side: notifications, the notification-area icon (keep running in the
/// background), the taskbar badge and title, pairing approvals and what a second start asks for.
/// </summary>
public sealed partial class MainWindow : Window
{
    private readonly DevOptions _dev;
    private AppSession? _session;
    private MailPage? _mail;
    private readonly TrayIcon? _tray;
    private bool _focused;
    private bool _quitting;
    private string _place = "";
    private readonly List<Func<Task>> _whenReady = [];
    /// <summary>Started by a notification button (Archive, Mark as read, Reply): the window stays away, and Postern quits afterwards unless it keeps running.</summary>
    private bool _quietStart;
    private readonly DesktopGuard? _guard;
    private readonly AppLock? _lock;
    private readonly List<Func<Task>> _afterUnlock = [];
    private Grid? _lockScreen;
    private string? _extrasApplied;

    public MainWindow(DevOptions dev, bool startHidden = false, bool quietStart = false)
    {
        _dev = dev;
        _quietStart = quietStart;
        InitializeComponent();
        AppTheme.Register(this);
        if (_dev.Theme is { } theme)
        {
            AppTheme.Set(AppTheme.Parse(theme), remember: false);
            AppSession.ThemeForced = true;
        }
        ExtendsContentIntoTitleBar = true;
        SetTitleBar(AppTitleBar);
        AppWindow.TitleBar.PreferredHeightOption = TitleBarHeightOption.Tall;
        AppWindow.SetIcon(Path.Combine(AppContext.BaseDirectory, "Assets", "Postern.ico"));
        AppWindow.Resize(new SizeInt32(1360, 860));
        if (AppWindow.Presenter is OverlappedPresenter p)
        {
            p.PreferredMinimumWidth = 760;
            p.PreferredMinimumHeight = 480;
        }
        AppTitleBar.SizeChanged += (_, _) => UpdateTitleBarRegions();
        SearchBox.SizeChanged += (_, _) => UpdateTitleBarRegions();
        Activated += (_, e) =>
        {
            _focused = e.WindowActivationState != WindowActivationState.Deactivated;
            TitleText.Opacity = _focused ? 1 : 0.55;
            if (_focused) UpdateBadge(force: true);
            // Back to a locked Postern: Windows Hello asks at once (not again right after a cancel).
            if (_focused && _lock?.Locked == true) DispatcherQueue.TryEnqueue(() => _ = _lock.UnlockAsync(automatic: true));
        };

        try
        {
            _tray = new TrayIcon();
            _tray.OpenRequested += () => DispatcherQueue.TryEnqueue(BringToFront);
            _tray.ComposeRequested += () => DispatcherQueue.TryEnqueue(() => WhenReady(() => { _mail?.NewMessage(); return Task.CompletedTask; }));
            _tray.QuitRequested += () => DispatcherQueue.TryEnqueue(Quit);
            _tray.UpdateRequested += () => DispatcherQueue.TryEnqueue(Updater.Current.RestartToUpdate);
        }
        catch (Exception e)
        {
            Log.Info("tray: " + e.Message);
        }
        UpdateTray();
        DesktopSettings.Changed += OnDesktopSettingsChanged;

        // App Lock, screen-capture exclusion and the global "New message" shortcut (batch 3C).
        try
        {
            _guard = new DesktopGuard();
            _guard.HotkeyPressed += () => DispatcherQueue.TryEnqueue(OnQuickCompose);
            _lock = new AppLock(DispatcherQueue, _guard, () => Hwnd);
            _lock.Changed += ApplyLock;
            _lock.LockAtStart();
            ApplyDesktopExtras();
        }
        catch (Exception e)
        {
            Log.Info("guard: " + e.Message);
        }

        // Closing the window keeps Postern in the notification area when "Keep running" is on.
        AppWindow.Closing += (_, e) =>
        {
            if (_quitting || !DesktopSettings.KeepRunning || _tray is null) return;
            e.Cancel = true;
            AppWindow.Hide();
            Log.Info("window: hidden to the notification area");
        };
        // Updates: checked in the background; a ready one installs as the main window closes (Updater.OnExit; Program.Main calls it again at the very end, a no-op then).
        Updater.Current.Changed += OnUpdateChanged;
        Updater.Current.RestartRequested += Quit;
        Updater.Current.Start(DispatcherQueue);
        OnUpdateChanged();
        Closed += async (_, _) =>
        {
            _quitting = true;
            Updater.Current.Changed -= OnUpdateChanged;
            Updater.Current.RestartRequested -= Quit;
            // A waiting update installs now: the installer waits until this process and its engine are gone.
            Updater.Current.OnExit();
            DesktopSettings.Changed -= OnDesktopSettingsChanged;
            _tray?.Dispose();
            _guard?.Dispose();
            Toasts.Unregister();
            if (_session is not null) await _session.DisposeAsync();
        };

        var account = DevAccount() ?? AccountStore.Load();
        if (account is null && _quietStart)
        {
            // Nothing to act on without an account: show the window after all.
            _quietStart = false;
            DispatcherQueue.TryEnqueue(BringToFront);
        }
        if (account is null) ShowOnboarding(null);
        else StartSession(account);

        if (_dev.IsSmoke) _ = SmokeAsync();
        if (startHidden) Log.Info("window: started in the background (notification area)");
    }

    public AutoSuggestBox Search => SearchBox;

    private nint Hwnd => WinRT.Interop.WindowNative.GetWindowHandle(this);

    /// <summary>The search box is the only interactive element in the title bar: let clicks through to it.</summary>
    private void UpdateTitleBarRegions()
    {
        var scale = Content.XamlRoot?.RasterizationScale ?? 1.0;
        CaptionColumn.Width = new GridLength(AppWindow.TitleBar.RightInset / scale);
        var source = InputNonClientPointerSource.GetForWindowId(AppWindow.Id);
        if (SearchBox.Visibility != Visibility.Visible || SearchBox.ActualWidth <= 0)
        {
            source.ClearRegionRects(NonClientRegionKind.Passthrough);
            return;
        }
        var t = SearchBox.TransformToVisual(null).TransformBounds(new Windows.Foundation.Rect(0, 0, SearchBox.ActualWidth, SearchBox.ActualHeight));
        source.SetRegionRects(NonClientRegionKind.Passthrough,
        [
            new RectInt32((int)Math.Round(t.X * scale), (int)Math.Round(t.Y * scale), (int)Math.Round(t.Width * scale), (int)Math.Round(t.Height * scale)),
        ]);
    }

    private Account? DevAccount()
    {
        if (_dev.Hub is null || _dev.TokenFile is null) return null;
        try
        {
            var token = File.ReadAllText(_dev.TokenFile).Trim();
            Log.Info($"dev: signing in to {_dev.Hub} with a token file");
            var a = new Account(_dev.Hub, "", token, null, AccountStore.Load()?.EnginePort ?? 0);
            AccountStore.Save(a);
            return a;
        }
        catch (IOException e)
        {
            Log.Info("dev: token file: " + e.Message);
            return null;
        }
    }

    private void ShowOnboarding((string Title, string Detail)? message)
    {
        _mail = null;
        SearchBox.Visibility = Visibility.Collapsed;
        UpdateTitleBarRegions();
        var page = new OnboardingPage(message);
        page.SignedIn += StartSession;
        Host.Content = page;
    }

    private void StartSession(Account account)
    {
        var s = _session = new AppSession(account, DispatcherQueue);
        s.StatusChanged += OnStatusChanged;
        s.Notified += n => { if (_session == s) OnNotified(s, n); };
        s.PairingRequested += p => { if (_session == s) OnPairingRequested(s, p); };
        s.AccountLockChanged += locked => { if (_session == s) OnAccountLockChanged(s, locked); };
        s.InboxUnreadChanged += _ => { if (_session == s) UpdateBadge(); };
        s.SettingsChanged += () =>
        {
            if (_session != s) return;
            AppAccent.Apply(s.Setting("accent", AppAccent.Default));
            UpdateBadge(force: true);
            // App Lock is the account's device setting for this computer (as on the Mac and iPhone).
            _lock?.SetEnabled(s.DeviceBool("appLock", false));
            UpdateJumpList();
        };
        Host.Content = new StatusPage(StatusPage.Mode.Starting, account.HubName);
        _ = s.StartAsync();
    }

    private void OnStatusChanged()
    {
        var s = _session!;
        switch (s.Status)
        {
            case SessionStatus.Ready:
                if (_mail is null)
                {
                    _mail = new MailPage(s, SearchBox, () => Hwnd) { HostWindow = this };
                    _mail.SignOutRequested += async () =>
                    {
                        Host.Content = new StatusPage(StatusPage.Mode.SigningOut, s.Account.HubName);
                        await s.SignOutAsync();
                    };
                    _mail.PlaceChanged += place =>
                    {
                        _place = place;
                        UpdateBadge();
                    };
                    _mail.ThreadOpened += (id, subject) =>
                    {
                        DesktopSettings.RecentThreads = Postern.Core.Desktop.RecentThreads.Add(DesktopSettings.RecentThreads, id, subject);
                        UpdateJumpList();
                    };
                    Host.Content = _mail;
                    SearchBox.Visibility = _lock?.Locked == true ? Visibility.Collapsed : Visibility.Visible;
                    UpdateTitleBarRegions();
                    if (_dev.Open is { } open) DispatcherQueue.TryEnqueue(() => OpenDevTarget(open));
                    RunWhenReady();
                    // Messages that were still open, unsaved, when Postern last stopped (compose local copies).
                    DispatcherQueue.TryEnqueue(() => ComposeWindow.RestoreLocalCopies(s));
                }
                _mail.SetRestarting(false);
                break;
            case SessionStatus.Restarting:
                _mail?.SetRestarting(true);
                break;
            case SessionStatus.Starting:
                if (_mail is null) Host.Content = new StatusPage(StatusPage.Mode.Starting, s.Account.HubName);
                else _mail.SetRestarting(true);
                break;
            case SessionStatus.Failed:
                _mail = null;
                SearchBox.Visibility = Visibility.Collapsed;
                UpdateTitleBarRegions();
                var failed = new StatusPage(StatusPage.Mode.Failed, s.Account.HubName, s.Problem, s.ProblemTechnical);
                failed.RetryRequested += s.Retry;
                failed.SignOutRequested += async () => await s.SignOutAsync();
                Host.Content = failed;
                break;
            case SessionStatus.SignedOut:
                var problem = s.Problem;
                _session = null;
                Views.ComposeWindow.CloseAll();
                Views.ConversationWindow.CloseAll();
                Views.Settings.SettingsWindow.CloseOpen();
                _place = "";
                Taskbar.SetUnread(Hwnd, 0, AppAccent.Current);
                // Nothing of the old account stays: no recent conversations, no lock.
                DesktopSettings.RecentThreads = [];
                _lock?.SetEnabled(false);
                UpdateJumpList();
                ShowOnboarding(problem);
                break;
        }
    }

    // ───────────────────────────────────────── desktop: window ──

    /// <summary>Shows the window (from the notification area, minimized or behind others) and brings it to the front.</summary>
    public void BringToFront()
    {
        _quietStart = false;
        AppWindow.Show();
        if (AppWindow.Presenter is OverlappedPresenter { State: OverlappedPresenterState.Minimized } p) p.Restore();
        Activate();
        Native.SetForegroundWindow(Hwnd);
        Taskbar.Invalidate();
        UpdateBadge();
    }

    private bool WindowVisible => AppWindow.IsVisible && AppWindow.Presenter is not OverlappedPresenter { State: OverlappedPresenterState.Minimized };

    /// <summary>Quit from the notification area or "Restart to update": really closes, whatever "Keep running" says.</summary>
    private void Quit()
    {
        if (_quitting) return;
        Log.Info("quit");
        _quitting = true;
        Close();
        Application.Current.Exit();
    }

    private void OnUpdateChanged()
    {
        if (_tray is not null) _tray.UpdateReady = Updater.Current.State == UpdateState.Ready;
    }

    private void OnDesktopSettingsChanged() => DispatcherQueue.TryEnqueue(() =>
    {
        UpdateTray();
        ApplyDesktopExtras();
    });

    private void UpdateTray()
    {
        if (_tray is null) return;
        if (DesktopSettings.KeepRunning) _tray.Show();
        else
        {
            _tray.Hide();
            // Nothing to come back to: a hidden window without the icon would be unreachable.
            if (!AppWindow.IsVisible && !_quitting && !_quietStart) BringToFront();
        }
    }

    /// <summary>Taskbar overlay with the Inbox unread count, the tray tooltip and the window title.</summary>
    private void UpdateBadge(bool force = false)
    {
        var unread = _session?.InboxUnread ?? 0;
        // Locked: nothing about the mail, not even where the user was.
        Title = _lock?.Locked == true ? "Postern" : DesktopRules.WindowTitle(unread, _place);
        _tray?.SetTooltip(DesktopRules.TrayTooltip(unread));
        if (force) Taskbar.Invalidate();
        Taskbar.SetUnread(Hwnd, DesktopSettings.Badge == "off" ? 0 : unread, AppAccent.Current);
    }

    // ───────────────────────────────────────── desktop: lock, capture, shortcut ──

    /// <summary>The palette offers "Lock Postern" while App Lock is on.</summary>
    public bool CanLock => _lock?.Enabled == true;

    public void LockNow() => _lock?.Lock("asked");

    /// <summary>The settings of this computer that live outside the window: capture exclusion, the global shortcut, the badge.</summary>
    private void ApplyDesktopExtras()
    {
        if (_guard is null) return;
        var applied = $"{DesktopSettings.HideFromCapture}|{DesktopSettings.QuickCompose}|{DesktopSettings.QuickComposeKeys}|{DesktopSettings.Badge}";
        if (applied == _extrasApplied) return;
        _extrasApplied = applied;
        _guard.SetExcludeFromCapture(DesktopSettings.HideFromCapture);
        var (_, mods, key) = Postern.Core.Desktop.GlobalHotkey.Parse(DesktopSettings.QuickComposeKeys);
        _guard.SetHotkey(DesktopSettings.QuickCompose, mods, key);
        UpdateBadge(force: true);
        UpdateJumpList();
    }

    /// <summary>The jump list: no recent conversations while App Lock is on (their subjects would show on the taskbar).</summary>
    private void UpdateJumpList() =>
        Taskbar.SetJumpList(_lock?.Enabled == true || _session is null ? null : DesktopSettings.RecentThreads);

    /// <summary>The global shortcut: a new message, wherever the user is.</summary>
    private void OnQuickCompose()
    {
        if (_lock?.Locked == true) BringToFront();
        WhenReady(() =>
        {
            _mail?.NewMessage();
            return Task.CompletedTask;
        });
    }

    /// <summary>Shows or hides the lock screen over the mail window.</summary>
    private void ApplyLock()
    {
        var locked = _lock?.Locked == true;
        if (locked && _lockScreen is null) _lockScreen = BuildLockScreen();
        if (_lockScreen is not null) _lockScreen.Visibility = locked ? Visibility.Visible : Visibility.Collapsed;
        // Collapsed, not covered: nothing of the mail can be read, tabbed to or reached by a screen reader.
        Host.Visibility = locked ? Visibility.Collapsed : Visibility.Visible;
        SearchBox.Visibility = locked || _mail is null ? Visibility.Collapsed : Visibility.Visible;
        UpdateTitleBarRegions();
        UpdateBadge(force: true);
        if (locked)
        {
            Views.Settings.UnlockDialog.Dismiss();
            // Dialogs, menus and flyouts of the mail window are drawn above it: close them too.
            if (Content?.XamlRoot is { } root)
                foreach (var popup in Microsoft.UI.Xaml.Media.VisualTreeHelper.GetOpenPopupsForXamlRoot(root))
                {
                    if (popup.Child is ContentDialog dialog) dialog.Hide();
                    else popup.IsOpen = false;
                }
            if (_focused && AppWindow.IsVisible) DispatcherQueue.TryEnqueue(() => _ = _lock!.UnlockAsync(automatic: true));
            return;
        }
        var later = _afterUnlock.ToList();
        _afterUnlock.Clear();
        foreach (var a in later) WhenReady(a);
    }

    private Grid BuildLockScreen()
    {
        var panel = new StackPanel { Spacing = 16, HorizontalAlignment = HorizontalAlignment.Center, VerticalAlignment = VerticalAlignment.Center, MaxWidth = 420 };
        panel.Children.Add(new Microsoft.UI.Xaml.Controls.Image
        {
            Source = new Microsoft.UI.Xaml.Media.Imaging.BitmapImage(new Uri("ms-appx:///Assets/Postern-256.png")),
            Width = 72, Height = 72, HorizontalAlignment = HorizontalAlignment.Center,
        });
        var title = new TextBlock { Text = Loc.Get("AppLock_Locked"), Style = (Style)Application.Current.Resources["SubtitleTextBlockStyle"], HorizontalAlignment = HorizontalAlignment.Center };
        Microsoft.UI.Xaml.Automation.AutomationProperties.SetAutomationId(title, "AppLockTitle");
        Microsoft.UI.Xaml.Automation.AutomationProperties.SetHeadingLevel(title, Microsoft.UI.Xaml.Automation.Peers.AutomationHeadingLevel.Level1);
        panel.Children.Add(title);
        panel.Children.Add(new TextBlock
        {
            Text = Loc.Get("AppLock_LockedDetail"), TextWrapping = TextWrapping.Wrap, TextAlignment = TextAlignment.Center,
            Foreground = (Microsoft.UI.Xaml.Media.Brush)Application.Current.Resources["TextFillColorSecondaryBrush"],
        });
        var content = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 8 };
        content.Children.Add(new FontIcon { Glyph = "\uE928", FontSize = 16 });
        content.Children.Add(new TextBlock { Text = Loc.Get("AppLock_Unlock") });
        var unlock = new Button { Content = content, Style = (Style)Application.Current.Resources["AccentButtonStyle"], HorizontalAlignment = HorizontalAlignment.Center, Padding = new Thickness(16, 8, 16, 8) };
        Microsoft.UI.Xaml.Automation.AutomationProperties.SetAutomationId(unlock, "AppLockUnlock");
        Microsoft.UI.Xaml.Automation.AutomationProperties.SetName(unlock, Loc.Get("AppLock_Unlock"));
        unlock.Click += async (_, _) => await _lock!.UnlockAsync();
        panel.Children.Add(unlock);
        var grid = new Grid { Visibility = Visibility.Collapsed };
        grid.Children.Add(panel);
        Grid.SetRow(grid, 1);
        RootGrid.Children.Add(grid);
        grid.Loaded += (_, _) => unlock.Focus(FocusState.Programmatic);
        return grid;
    }

    // ───────────────────────────────────────── desktop: activation ──

    private void WhenReady(Func<Task> a)
    {
        // Locked: notification buttons, jump list tasks and the shortcut wait for Windows Hello.
        if (_lock?.Locked == true)
        {
            _afterUnlock.Add(a);
            return;
        }
        if (_mail is not null && _session?.Api is not null)
        {
            _ = Run(a);
            return;
        }
        _whenReady.Add(a);
    }

    private void RunWhenReady()
    {
        var list = _whenReady.ToList();
        _whenReady.Clear();
        foreach (var a in list) _ = Run(a);
    }

    private static async Task Run(Func<Task> a)
    {
        try
        {
            await a();
        }
        catch (Exception e)
        {
            Log.Info("desktop action: " + e.Message);
        }
    }

    /// <summary>A start of Postern asked for something: finish a Postern+ sign-in, write to a mailto: link, a new message, the Inbox.</summary>
    public void HandleLaunch(DesktopRules.LaunchRequest req, bool redirected)
    {
        if (req.PlusCallback is { } callback)
        {
            // The browser finished a Postern+ sign-in: the waiting onboarding page takes it from here.
            PlusConnect.Deliver(callback);
            BringToFront();
            return;
        }
        if (req.Mailto is { } url)
        {
            var parts = Addresses.ParseMailto(url);
            Log.Info("launch: mailto " + (parts is null ? "(unreadable)" : $"to={parts.To.Count}"));
            if (parts is not null)
                WhenReady(() =>
                {
                    ComposeWindow.Open(_session!, new ComposeRequest("mailto", Mailto: parts));
                    return Task.CompletedTask;
                });
            else if (redirected) BringToFront();
            return;
        }
        if (req.Compose)
        {
            WhenReady(() =>
            {
                _mail!.NewMessage();
                return Task.CompletedTask;
            });
            return;
        }
        if (req.ThreadId is { } thread)
        {
            BringToFront();
            WhenReady(() => _mail!.ShowThreadAsync(thread));
            return;
        }
        if (req.Inbox)
        {
            BringToFront();
            WhenReady(() =>
            {
                _mail!.GoInbox();
                return Task.CompletedTask;
            });
            return;
        }
        if (redirected) BringToFront();
    }

    /// <summary>
    /// A notification (or one of its buttons) was pressed. Archive, Mark as read and the inline
    /// Reply work in the background: the window doesn't come up for them.
    /// </summary>
    public void HandleToast(ToastAction a)
    {
        var background = a.Action is "archive" or "read" or "send";
        if (!background) BringToFront();
        if (a.Action == "app") return;
        WhenReady(async () =>
        {
            var s = _session!;
            var wait = TimeSpan.Zero;
            try
            {
                if (a.Action == "inbox")
                {
                    _mail!.GoInbox();
                    return;
                }
                var id = await s.Api!.ResolveNotificationThreadAsync(a.ThreadId, a.MessageIdHeader, TimeSpan.FromSeconds(4));
                Log.Info($"notification: {a.Action} -> thread {(id is null ? "(none)" : "found")}");
                if (id is null)
                {
                    if (a.Action is "open" or "reply") _mail?.ShowNotice(Loc.Get("Shell_MessageNotOnDevice"));
                    else if (a.Action == "send") ReplyFailed(Loc.Get("Toast_ReplyNotOnDevice"));
                    return;
                }
                switch (a.Action)
                {
                    case "archive":
                        await _mail!.Archive([id]);
                        Toasts.Remove(a.ThreadId ?? id);
                        break;
                    case "read":
                        await _mail!.MarkRead([id], true);
                        Toasts.Remove(a.ThreadId ?? id);
                        break;
                    case "send":
                        wait = await SendQuickReplyAsync(s, a, id);
                        break;
                    case "reply":
                        await _mail!.ReplyToThreadAsync(id);
                        break;
                    default:
                        await _mail!.ShowThreadAsync(id);
                        break;
                }
            }
            finally
            {
                if (background) await QuitAfterQuietStartAsync(wait);
            }
        });
    }

    /// <summary>The reply typed into a notification: sent at once (with the undo-send delay), the conversation marked read.</summary>
    private async Task<TimeSpan> SendQuickReplyAsync(AppSession s, ToastAction a, string threadId)
    {
        if (string.IsNullOrWhiteSpace(a.ReplyText))
        {
            // Reply pressed with an empty box: write it in the composer instead.
            BringToFront();
            await _mail!.ReplyToThreadAsync(threadId);
            return TimeSpan.Zero;
        }
        try
        {
            var messageId = a.MessageId;
            if (messageId is null)
            {
                // Answer the message the notification was about, else the newest one.
                var detail = await s.Api!.GetThreadAsync(threadId);
                var sent = detail.Messages.Where(m => !m.IsDraft).ToList();
                static string Bare(string? h) => (h ?? "").Trim().Trim('<', '>');
                messageId = (sent.LastOrDefault(m => a.MessageIdHeader is not null && Bare(m.MessageIdHeader) == Bare(a.MessageIdHeader)) ?? sent.LastOrDefault())?.Id;
            }
            if (messageId is null)
            {
                ReplyFailed(Loc.Get("Toast_ReplyNotOnDevice"));
                return TimeSpan.Zero;
            }
            var undo = s.AccountSettings["undoSendSeconds"] is System.Text.Json.Nodes.JsonValue v && v.TryGetValue<int>(out var n) ? Math.Clamp(n, 0, 60) : 10;
            await QuickReply.SendAsync(s.Api!, messageId, a.ReplyText, undo);
            Log.Info("notification: reply sent");
            await _mail!.MarkRead([threadId], true);
            Toasts.Remove(a.ThreadId ?? threadId);
            if (WindowVisible) _mail.ShowNotice(Loc.Get("Toast_ReplySent"));
            // The engine on this computer sends it once the undo time is over: stay until then.
            return TimeSpan.FromSeconds(undo + 5);
        }
        catch (Exception e) when (e is Postern.Core.Api.PosternApiException or HttpRequestException)
        {
            Log.Info("notification: reply failed: " + e.Message);
            ReplyFailed(Postern.Core.Settings.SettingsText.ErrorText(e));
            return TimeSpan.Zero;
        }
    }

    /// <summary>A reply from a notification didn't go: said where the person is looking.</summary>
    private void ReplyFailed(string why)
    {
        if (WindowVisible) _mail?.ShowNotice(Loc.Format("Toast_ReplyFailedBody", why), error: true);
        else Toasts.ShowMessage(Loc.Get("Toast_ReplyFailed"), Loc.Format("Toast_ReplyFailedBody", why));
    }

    /// <summary>After a background action that started Postern: quit again unless it keeps running (or the window came up meanwhile).</summary>
    private async Task QuitAfterQuietStartAsync(TimeSpan wait)
    {
        if (!_quietStart) return;
        // Let the change reach the engine and the Hub before the engine stops.
        await Task.Delay(wait > TimeSpan.FromSeconds(3) ? wait : TimeSpan.FromSeconds(3));
        if (!_quietStart || WindowVisible || DesktopSettings.KeepRunning) return;
        Log.Info("notification: done in the background, quitting");
        Quit();
    }

    // ───────────────────────────────────────── desktop: notifications ──

    private void OnNotified(AppSession s, MailNotification n)
    {
        var visible = WindowVisible;
        var channel = DesktopRules.Channel(focused: _focused && visible, visible, enabled: s.DeviceBool("notifications", true));
        Log.Info($"notify: {n.Kind} {n.Id} -> {channel} (focused={_focused}, visible={visible})");
        var mailbox = n.MailboxId is { } mb ? s.State.Mailbox(mb)?.Email : null;
        var sound = NotificationRules.SoundFile(n.Sound ?? (n.MailboxId is { } m ? s.State.Mailbox(m)?.Sound : null), s.DeviceBool("sound", true));
        if (channel == NotifyChannel.System && Toasts.Show(n, mailbox, sound)) return;
        if (channel == NotifyChannel.None || !visible) return;
        if (NotificationRules.IsSummary(n))
        {
            _mail?.ShowNotification(n, () => { HandleToast(new ToastAction("inbox", null, null)); return Task.CompletedTask; });
            return;
        }
        var canOpen = n.ThreadId is not null || n.MessageIdHeader is not null;
        _mail?.ShowNotification(n, canOpen ? () => { HandleToast(new ToastAction("open", n.ThreadId, n.MessageIdHeader, n.MessageId)); return Task.CompletedTask; } : null);
    }

    private void OnPairingRequested(AppSession s, WsPairingRequest p)
    {
        if (!WindowVisible) BringToFront();
        var ctx = new Views.Settings.SettingsContext(s, this, (message, label, action, error, ms) =>
        {
            if (_mail is not null) _mail.ShowNotice(message, error, ms, label, action);
        });
        _ = Views.Settings.PairingApprovalDialog.ShowAsync(ctx, p.ClaimId, p.DeviceName, p.Client, p.ExpiresAt, p.Code ?? "", p.PublicKey);
    }

    private DateTimeOffset _unlockDeclinedAt = DateTimeOffset.MinValue;

    /// <summary>
    /// Zero-access: the Hub is locked and this computer holds no key that unlocks it: ask for the
    /// password. After "Not now", ask again only after a while (the engine keeps reporting it).
    /// </summary>
    private void OnAccountLockChanged(AppSession s, bool locked)
    {
        if (!locked)
        {
            Views.Settings.UnlockDialog.Dismiss();
            _unlockDeclinedAt = DateTimeOffset.MinValue;
            return;
        }
        if (DateTimeOffset.UtcNow - _unlockDeclinedAt < TimeSpan.FromMinutes(15)) return;
        var ctx = new Views.Settings.SettingsContext(s, this, (message, label, action, error, ms) =>
        {
            if (_mail is not null) _mail.ShowNotice(message, error, ms, label, action);
        });
        _ = ShowUnlockAsync(s, ctx);
    }

    private async Task ShowUnlockAsync(AppSession s, Views.Settings.SettingsContext ctx)
    {
        if (_lock?.Locked == true) return; // asked again once Postern is unlocked (the engine keeps reporting it)
        if (await Views.Settings.UnlockDialog.ShowAsync(ctx) && _session == s && s.AccountLocked) _unlockDeclinedAt = DateTimeOffset.UtcNow;
    }

    /// <summary>--open TARGET (Debug): settings[:section], compose, palette.</summary>
    private void OpenDevTarget(string target)
    {
        var (what, arg) = target.Split(':', 2) is [var a, var b] ? (a, b) : (target, null);
        switch (what)
        {
            case "settings":
                Views.Settings.SettingsWindow.Open(_session!, arg);
                break;
            default:
                _mail?.OpenDevTarget(what, arg);
                break;
        }
    }

    /// <summary>--smoke-seconds: logs what is on screen, then exits (Debug builds; see DevOptions).</summary>
    private async Task SmokeAsync()
    {
        var deadline = DateTimeOffset.UtcNow.AddSeconds(_dev.SmokeSeconds);
        while (_mail is null && DateTimeOffset.UtcNow < deadline) await Task.Delay(250);
        if (_mail is not null) await _mail.SmokeOpenFirstAsync();
        var rest = deadline - DateTimeOffset.UtcNow;
        if (rest > TimeSpan.Zero) await Task.Delay(rest);
        var ok = _mail?.SmokeReport() ?? false;
        Log.Info($"smoke: screen={Host.Content?.GetType().Name} status={_session?.Status} ok={ok}");
        if (_session is not null) await _session.DisposeAsync();
        Environment.Exit(ok ? 0 : 1);
    }
}
