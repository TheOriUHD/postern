using Microsoft.UI;
using Microsoft.UI.Input;
using Microsoft.UI.Windowing;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Postern.App.Services;
using Postern.App.Views;
using Windows.Graphics;

namespace Postern.App;

/// <summary>
/// The one main window: onboarding until a Hub is connected, then the mail window. Owns
/// the session (engine, API, live updates) and switches screens when its status changes.
/// </summary>
public sealed partial class MainWindow : Window
{
    private readonly DevOptions _dev;
    private AppSession? _session;
    private MailPage? _mail;

    public MainWindow(DevOptions dev)
    {
        _dev = dev;
        InitializeComponent();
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
        Activated += (_, e) => TitleText.Opacity = e.WindowActivationState == WindowActivationState.Deactivated ? 0.55 : 1;
        Closed += async (_, _) =>
        {
            if (_session is not null) await _session.DisposeAsync();
        };

        var account = DevAccount() ?? AccountStore.Load();
        if (account is null) ShowOnboarding(null);
        else StartSession(account);

        if (_dev.IsSmoke) _ = SmokeAsync();
    }

    public AutoSuggestBox Search => SearchBox;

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
        _session = new AppSession(account, DispatcherQueue);
        _session.StatusChanged += OnStatusChanged;
        Host.Content = new StatusPage(StatusPage.Mode.Starting, account.HubName);
        _ = _session.StartAsync();
    }

    private void OnStatusChanged()
    {
        var s = _session!;
        switch (s.Status)
        {
            case SessionStatus.Ready:
                if (_mail is null)
                {
                    _mail = new MailPage(s, SearchBox, () => WinRT.Interop.WindowNative.GetWindowHandle(this));
                    _mail.SignOutRequested += async () =>
                    {
                        Host.Content = new StatusPage(StatusPage.Mode.SigningOut, s.Account.HubName);
                        await s.SignOutAsync();
                    };
                    Host.Content = _mail;
                    SearchBox.Visibility = Visibility.Visible;
                    UpdateTitleBarRegions();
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
                ShowOnboarding(problem);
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
