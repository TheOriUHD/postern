using Microsoft.UI.Dispatching;
using Microsoft.UI.Xaml;
using Microsoft.Windows.AppLifecycle;
using Microsoft.Windows.AppNotifications;
using Postern.App.Services;
using Postern.App.Services.Desktop;
using Postern.Core.Desktop;

namespace Postern.App;

public partial class App : Application
{
    private static App? _current;
    private static readonly List<AppActivationArguments> Early = [];
    private MainWindow? _window;
    private DispatcherQueue? _ui;

    public App()
    {
        _current = this;
        Localizer.Initialize();
        if (AppTheme.Startup(Environment.GetCommandLineArgs()) is { } theme) RequestedTheme = theme;
        InitializeComponent();
        UnhandledException += (_, e) => Log.Info("unhandled: " + e.Exception);
        AppDomain.CurrentDomain.UnhandledException += (_, e) => Log.Info("unhandled (domain): " + e.ExceptionObject);
        TaskScheduler.UnobservedTaskException += (_, e) => Log.Info("unobserved task: " + e.Exception.GetBaseException().Message);
    }

    protected override void OnLaunched(LaunchActivatedEventArgs args)
    {
        Log.Info($"--- Postern {Services.Updates.Installation.VersionText} starting ({Environment.OSVersion}, {(Environment.Is64BitProcess ? "64" : "32")}-bit, key {DesktopRules.InstanceKey(AppPaths.DevDataFolder)})");
        _ui = DispatcherQueue.GetForCurrentThread();
        var cmd = Environment.GetCommandLineArgs();
        if (cmd.Contains("--register-test")) Registration.TestScope = AppPaths.IsDevData;
        // Notifications first: clicks are only delivered to a process that registered.
        Toasts.Invoked += a => _ui.TryEnqueue(() => _window?.HandleToast(a));
        Toasts.Register();
        Registration.RegisterMailto();
        Registration.RegisterPosternLinks();
        // Focus rectangles only while the user moves with Tab (every window).
        TabFocus.Start();
        try
        {
            var first = Program.FirstActivation;
            var launch = DesktopRules.ParseLaunch(cmd.Skip(1));
            // Started by Archive, Mark as read or Reply on a notification: do it without the window.
            var quiet = first is { Kind: ExtendedActivationKind.AppNotification, Data: AppNotificationActivatedEventArgs fa }
                && Toasts.Parse(fa.Arguments, fa.UserInput)?.Action is "archive" or "read" or "send";
            var hidden = (launch.Background && DesktopSettings.KeepRunning) || quiet;
            _window = new MainWindow(DevOptions.Parse(cmd), startHidden: hidden, quietStart: quiet);
            if (!hidden) _window.Activate();
            Log.Info("window shown");
            Taskbar.SetJumpList(DesktopSettings.AppLockSeen ? null : DesktopSettings.RecentThreads);
            if (first is not null) Handle(first);
            lock (Early)
            {
                foreach (var e in Early) Handle(e);
                Early.Clear();
            }
        }
        catch (Exception e)
        {
            Log.Info("could not open the window: " + e);
            throw;
        }
    }

    /// <summary>A second start handed its activation over (called on a background thread).</summary>
    public static void OnRedirected(AppActivationArguments e)
    {
        var app = _current;
        if (app?._ui is null || app._window is null)
        {
            lock (Early) Early.Add(e);
            return;
        }
        app._ui.TryEnqueue(() => app.Handle(e));
    }

    private void Handle(AppActivationArguments e)
    {
        if (_window is null) return;
        try
        {
            switch (e.Kind)
            {
                case ExtendedActivationKind.AppNotification when e.Data is AppNotificationActivatedEventArgs n:
                    Log.Info("activation: notification");
                    if (Toasts.Parse(n.Arguments, n.UserInput) is { } a) _window.HandleToast(a);
                    else _window.BringToFront();
                    break;
                case ExtendedActivationKind.Protocol when e.Data is Windows.ApplicationModel.Activation.IProtocolActivatedEventArgs p:
                    Log.Info("activation: protocol " + p.Uri.Scheme);
                    _window.HandleLaunch(DesktopRules.ParseLaunch([p.Uri.OriginalString]), redirected: true);
                    break;
                case ExtendedActivationKind.Launch when e.Data is Windows.ApplicationModel.Activation.ILaunchActivatedEventArgs l:
                    var args = DesktopRules.SplitCommandLine(l.Arguments);
                    var req = DesktopRules.ParseLaunch(args);
                    // The first start's own launch was read from the command line already; it only matters when redirected.
                    if (ReferenceEquals(e, Program.FirstActivation))
                    {
                        if (req.Mailto is not null || req.Compose || req.Inbox || req.PlusCallback is not null) _window.HandleLaunch(req, redirected: false);
                        break;
                    }
                    Log.Info($"activation: launch (mailto={req.Mailto is not null}, compose={req.Compose}, inbox={req.Inbox}, postern+={req.PlusCallback is not null})");
                    _window.HandleLaunch(req, redirected: true);
                    break;
                default:
                    if (!ReferenceEquals(e, Program.FirstActivation)) _window.BringToFront();
                    break;
            }
        }
        catch (Exception ex)
        {
            Log.Info("activation: " + ex.Message);
        }
    }
}
