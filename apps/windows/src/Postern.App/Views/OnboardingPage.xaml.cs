using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Input;
using Postern.App.Services;
using Postern.Core.Api;
using Postern.Core.Auth;
using Postern.Core.Localization;
using Postern.Core.Settings;

namespace Postern.App.Views;

/// <summary>
/// First run: "Continue with Postern+" (the hosted Hub; sign-in in the system browser, which hands
/// back through postern://plus-callback), or "Use my own Hub": the Hub's address, then the Hub's own
/// sign-in page in a separate window.
/// </summary>
public sealed partial class OnboardingPage : UserControl
{
    private static readonly HttpClient HubHttp = new(new SocketsHttpHandler { AllowAutoRedirect = false }) { Timeout = TimeSpan.FromSeconds(15) };

    private SignInWindow? _signIn;
    private CancellationTokenSource? _check;
    private Uri? _hub;
    private PlusConnectFlow? _plus;

    public event Action<Account>? SignedIn;

    public OnboardingPage((string Title, string Detail)? message)
    {
        InitializeComponent();
        PlusMark.Content = new PlusWordmark(28);
        PlusSubtitle.Text = Loc.Get("Plus_ContinueSubtitle");
        PlusButton.Content = Loc.Get("Plus_ContinueButton");
        AutomationProperties.SetName(PlusButton, Loc.Get("Plus_ContinueButton"));
        PlusCancelButton.Content = Loc.Get("Plus_Cancel");
        OrText.Text = Loc.Get("Plus_Or");
        OwnHubButton.Content = Loc.Get("Plus_UseOwnHub");
        OwnHubTitle.Text = Loc.Get("Plus_UseOwnHub");
        if (message is { } m) Show(InfoBarSeverity.Warning, m.Title, m.Detail);
        Loaded += (_, _) => PlusButton.Focus(FocusState.Programmatic);
        Unloaded += (_, _) => _plus?.Cancel();
    }

    // ───────────────────────────── Postern+ ──

    private async void OnContinueWithPlus(object sender, RoutedEventArgs e)
    {
        if (_plus is not null) return;
        Message.IsOpen = false;
        var flow = _plus = PlusConnect.Start();
        SetPlusBusy(Loc.Get("Plus_Waiting"));
        try
        {
            var outcome = await flow.RunAsync(PlusConnect.OpenInBrowserAsync);
            switch (outcome)
            {
                case PlusSignInOutcome.SignedIn ok:
                    SetPlusBusy(Loc.Get("Plus_SettingUp"), cancellable: false);
                    await FinishPlusAsync(ok);
                    return;
                case PlusSignInOutcome.Cancelled:
                    Log.Info("postern+: sign-in cancelled");
                    break;
                case PlusSignInOutcome.Failed f:
                    Log.Info($"postern+: sign-in failed: {f.Error}{(f.Message is null ? "" : " (" + f.Message + ")")}");
                    var (title, detail) = PlusError(f);
                    Show(f.Error == PlusSignInError.Denied ? InfoBarSeverity.Informational : InfoBarSeverity.Error, title, detail);
                    break;
            }
        }
        catch (Exception ex)
        {
            Log.Info("postern+: sign-in: " + ex);
            Show(InfoBarSeverity.Error, Loc.Get("Plus_NotFinishedTitle"), SettingsText.ErrorText(ex));
        }
        finally
        {
            PlusConnect.Finished(flow);
            if (ReferenceEquals(_plus, flow)) _plus = null;
            SetPlusBusy(null);
        }
    }

    /// <summary>Signed in at the Postern+ Hub: keep the account key (unlocked), name the Hub, and open the mail.</summary>
    private async Task FinishPlusAsync(PlusSignInOutcome.SignedIn ok)
    {
        if (ok.AccountKey is { } k)
        {
            KeyStore.SetAccountKey(k);
            System.Security.Cryptography.CryptographicOperations.ZeroMemory(k);
            Log.Info("postern+: received the account key");
        }
        else
        {
            if (!string.IsNullOrEmpty(ok.Auth.SealedAccountKey)) Log.Info("postern+: the sealed account key didn't open with this computer's key");
            KeyStore.DeleteAccountKey();
        }
        var hubName = "";
        try
        {
            hubName = (await new HubClient(HubHttp).GetInfoAsync(ok.Hub, ok.Auth.EdgeHeaders)).Name;
        }
        catch (Exception nameError) when (nameError is PosternApiException or HttpRequestException)
        {
            Log.Info($"hub name after sign-in: {nameError.Message}");
        }
        var account = new Account(ok.Hub, hubName, ok.Auth.Token!, ok.Auth.EdgeHeaders, 0);
        AccountStore.Save(account);
        Log.Info($"postern+: signed in to {ok.Hub} as device {ok.Auth.Device.Id}");
        SignedIn?.Invoke(account);
    }

    private static (string Title, string Detail) PlusError(PlusSignInOutcome.Failed f) => f.Error switch
    {
        PlusSignInError.Denied => (Loc.Get("Plus_DeniedTitle"), Loc.Get("Plus_DeniedDetail")),
        PlusSignInError.StateMismatch => (Loc.Get("Plus_NotFinishedTitle"), Loc.Get("Plus_StateMismatchDetail")),
        PlusSignInError.UnknownHub => (Loc.Get("Plus_NotFinishedTitle"), Loc.Get("Plus_UnknownHubDetail")),
        PlusSignInError.Expired => (Loc.Get("Plus_NotFinishedTitle"), Loc.Get("Plus_ExpiredDetail")),
        PlusSignInError.Offline => (Loc.Get("Plus_OfflineTitle"), Loc.Get("Plus_OfflineDetail")),
        PlusSignInError.Timeout => (Loc.Get("Plus_NotFinishedTitle"), Loc.Get("Plus_TimeoutDetail")),
        _ => (Loc.Get("Plus_NotFinishedTitle"), SettingsText.Readable(f.Message) ?? Loc.Get("Err_Generic")),
    };

    private void OnCancelPlus(object sender, RoutedEventArgs e) => _plus?.Cancel();

    /// <summary>The waiting state: a ring, what happens, Cancel; null shows the buttons again.</summary>
    private void SetPlusBusy(string? text, bool cancellable = true)
    {
        var busy = text is not null;
        PlusWaitingText.Text = text ?? "";
        PlusWaitingPanel.Visibility = busy ? Visibility.Visible : Visibility.Collapsed;
        PlusCancelButton.Visibility = busy && cancellable ? Visibility.Visible : Visibility.Collapsed;
        PlusButton.Visibility = busy ? Visibility.Collapsed : Visibility.Visible;
        OwnHubButton.IsEnabled = !busy;
        ContinueButton.IsEnabled = !busy && !IsBusy && HubBox.Text.Trim().Length > 0;
        HubBox.IsEnabled = !busy && !IsBusy;
        if (busy && cancellable) PlusCancelButton.Focus(FocusState.Programmatic);
    }

    // ───────────────────────────── your own Hub ──

    private void OnShowOwnHub(object sender, RoutedEventArgs e)
    {
        OwnHubButton.Visibility = Visibility.Collapsed;
        OwnHubPanel.Visibility = Visibility.Visible;
        HubBox.Focus(FocusState.Programmatic);
    }

    private void OnHubTextChanged(object sender, TextChangedEventArgs e)
    {
        ContinueButton.IsEnabled = HubBox.Text.Trim().Length > 0 && !IsBusy;
        OpenHubLink.Visibility = Visibility.Collapsed;
    }

    private void OnHubKeyDown(object sender, KeyRoutedEventArgs e)
    {
        if (e.Key == Windows.System.VirtualKey.Enter && ContinueButton.IsEnabled)
        {
            e.Handled = true;
            OnContinue(sender, e);
        }
    }

    private bool IsBusy => Busy.IsActive;

    private void SetBusy(string? text, bool cancellable)
    {
        Busy.IsActive = text is not null;
        BusyText.Text = text ?? "";
        HubBox.IsEnabled = text is null;
        ContinueButton.IsEnabled = text is null && HubBox.Text.Trim().Length > 0;
        CancelButton.Visibility = cancellable ? Visibility.Visible : Visibility.Collapsed;
        PlusButton.IsEnabled = text is null;
    }

    private void Show(InfoBarSeverity severity, string title, string detail)
    {
        Message.Severity = severity;
        Message.Title = title;
        Message.Message = detail;
        Message.IsOpen = true;
    }

    private async void OnContinue(object sender, RoutedEventArgs e)
    {
        Message.IsOpen = false;
        OpenHubLink.Visibility = Visibility.Collapsed;
        var hub = HubAddress.Normalize(HubBox.Text);
        if (hub is null)
        {
            Show(InfoBarSeverity.Error, Loc.Get("Onboarding_BadAddressTitle"), Loc.Get("Onboarding_BadAddressDetail"));
            return;
        }
        _hub = hub;
        _check = new CancellationTokenSource();
        SetBusy(Loc.Get("Onboarding_Looking"), cancellable: true);
        try
        {
            // A Hub behind Cloudflare Access answers this check with the gateway's sign-in page
            // instead. That's fine: the sign-in window shows the gateway's page first, then the
            // Hub's, as the Mac app does. The Hub's name is fetched once signed in.
            string hubName = "";
            try
            {
                var info = await new HubClient(HubHttp).GetInfoAsync(hub, ct: _check.Token);
                if (info.SetupRequired)
                {
                    Show(InfoBarSeverity.Informational, string.IsNullOrEmpty(info.Name) ? Loc.Get("Onboarding_NotSetUpThisHub") : Loc.Format("Onboarding_NotSetUpNamed", info.Name),
                        Loc.Get("Onboarding_NotSetUpDetail"));
                    OpenHubLink.Visibility = Visibility.Visible;
                    return;
                }
                hubName = info.Name;
            }
            catch (PosternApiException ex) when (ex.Code == "gateway")
            {
                Log.Info($"{hub} is behind an access gateway; signing in through it");
            }
            SetBusy(Loc.Get("Onboarding_FinishSignIn"), cancellable: true);
            _signIn = SignInWindow.Open(hub, hubName);
            var result = await _signIn.Result;
            _signIn = null;
            switch (result)
            {
                case SignInResult.Success ok:
                    if (hubName.Length == 0)
                    {
                        try { hubName = (await new HubClient(HubHttp).GetInfoAsync(hub, ok.Auth.EdgeHeaders, _check.Token)).Name; }
                        catch (Exception nameError) when (nameError is PosternApiException or HttpRequestException) { Log.Info($"hub name after sign-in: {nameError.Message}"); }
                    }
                    var account = new Account(hub, hubName, ok.Auth.Token!, ok.Auth.EdgeHeaders, 0);
                    AccountStore.Save(account);
                    Log.Info($"signed in to {hub} as device {ok.Auth.Device.Id}");
                    SignedIn?.Invoke(account);
                    return;
                case SignInResult.Failure { Cancelled: true } f when f.Title.Length > 0:
                    Show(InfoBarSeverity.Informational, f.Title, f.Detail);
                    break;
                case SignInResult.Failure f:
                    Show(InfoBarSeverity.Error, f.Title, f.Detail);
                    break;
            }
        }
        catch (OperationCanceledException)
        {
            // Cancel
        }
        catch (PosternApiException ex)
        {
            var title = ex.Code switch
            {
                "not_a_hub" => Loc.Get("Onboarding_NotAHub"),
                "gateway" => Loc.Get("Onboarding_GatewayDenied"),
                "network" => Loc.Get("Onboarding_NoAnswer"),
                _ => Loc.Get("Onboarding_CouldntConnect"),
            };
            // These are the app's own sentences; anything else is the Hub's (or a bare "HTTP 502").
            var why = ex.Code is "not_a_hub" or "gateway" or "network" or "redirect" or "invalid_response" ? ex.Message : SettingsText.ErrorText(ex);
            var detail = ex.Code == "network" && hub.Scheme == "https" && !HubBox.Text.Contains("://", StringComparison.Ordinal)
                ? why + " " + Loc.Get("Onboarding_HttpHint")
                : why;
            Show(InfoBarSeverity.Error, title, detail);
        }
        finally
        {
            SetBusy(null, cancellable: false);
        }
    }

    private void OnCancel(object sender, RoutedEventArgs e)
    {
        _check?.Cancel();
        _signIn?.Cancel();
    }

    private async void OnOpenHub(object sender, RoutedEventArgs e)
    {
        if (_hub is not null) await Windows.System.Launcher.LaunchUriAsync(_hub);
    }
}
