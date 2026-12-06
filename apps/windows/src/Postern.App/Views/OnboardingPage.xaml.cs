using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Input;
using Postern.App.Services;
using Postern.Core.Api;
using Postern.Core.Auth;

namespace Postern.App.Views;

/// <summary>First run: the Hub's address, then the Hub's own sign-in page in a separate window.</summary>
public sealed partial class OnboardingPage : UserControl
{
    private static readonly HttpClient HubHttp = new(new SocketsHttpHandler { AllowAutoRedirect = false }) { Timeout = TimeSpan.FromSeconds(15) };

    private SignInWindow? _signIn;
    private CancellationTokenSource? _check;
    private Uri? _hub;

    public event Action<Account>? SignedIn;

    public OnboardingPage((string Title, string Detail)? message)
    {
        InitializeComponent();
        if (message is { } m) Show(InfoBarSeverity.Warning, m.Title, m.Detail);
        Loaded += (_, _) => HubBox.Focus(FocusState.Programmatic);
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
            Show(InfoBarSeverity.Error, "That doesn't look like an address", "Enter your Hub's address as you open it in the browser, for example mail.example.com.");
            return;
        }
        _hub = hub;
        _check = new CancellationTokenSource();
        SetBusy("Looking for your Hub…", cancellable: true);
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
                    Show(InfoBarSeverity.Informational, $"{(string.IsNullOrEmpty(info.Name) ? "This Hub" : info.Name)} isn't set up yet",
                        "Open it in your browser to create the first account, then come back and continue.");
                    OpenHubLink.Visibility = Visibility.Visible;
                    return;
                }
                hubName = info.Name;
            }
            catch (PosternApiException ex) when (ex.Code == "gateway")
            {
                Log.Info($"{hub} is behind an access gateway; signing in through it");
            }
            SetBusy("Finish signing in in the window that opened…", cancellable: true);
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
                "not_a_hub" => "That's not a Postern Hub",
                "gateway" => "Your Hub's access gateway turned this computer away",
                "network" when hub.Scheme == "https" => "Your Hub didn't answer",
                "network" => "Your Hub didn't answer",
                _ => "Couldn't connect to your Hub",
            };
            var detail = ex.Code == "network" && hub.Scheme == "https" && !HubBox.Text.Contains("://", StringComparison.Ordinal)
                ? ex.Message + " If your Hub only uses plain http on your home network, type http:// in front of the address."
                : ex.Message;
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
