using Microsoft.UI.Windowing;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.Web.WebView2.Core;
using Postern.App.Services;
using Postern.Core.Api;
using Postern.Core.Auth;
using Postern.Core.Models;
using Windows.Graphics;

namespace Postern.App.Views;

public abstract record SignInResult
{
    public sealed record Success(AuthResult Auth) : SignInResult;
    public sealed record Failure(bool Cancelled, string Title, string Detail) : SignInResult;
}

/// <summary>
/// Sign-in through the Hub's own pages (passkeys and SSO are bound to the Hub's origin): a
/// separate window with WebView2 shows {hub}/app-login with PKCE; the page ends at
/// postern://auth?code=…, which this window intercepts (no protocol handler involved), and
/// the code is exchanged for a device token. The browser session is signed out and its
/// data cleared afterwards. Same flow as apps/desktop/src/main/app-login.ts.
/// </summary>
public sealed class SignInWindow : Window
{
    private static readonly HttpClient HubHttp = new(new SocketsHttpHandler { AllowAutoRedirect = false }) { Timeout = TimeSpan.FromSeconds(20) };

    private readonly Uri _hub;
    private readonly Pkce _pkce = Pkce.Create();
    private readonly Uri _start;
    private readonly WebView2 _web = new();
    private readonly TaskCompletionSource<SignInResult> _done = new();
    private bool _exchanging;
    private int _returns;

    private SignInWindow(Uri hub, string hubName)
    {
        _hub = hub;
        // Zero-access: the page seals the account key to this computer's device key (docs/dev/ZERO-ACCESS.md).
        _start = AppLogin.LoginUrl(hub, _pkce, AppLogin.DeviceName(Environment.MachineName), KeyStore.Device().PublicKeyBase64Url);
        Title = "Sign in to " + (string.IsNullOrEmpty(hubName) ? hub.Host : hubName);
        Content = new Grid { Children = { _web } };
        SystemBackdrop = new Microsoft.UI.Xaml.Media.MicaBackdrop();
        AppWindow.Resize(new SizeInt32(520, 720));
        AppWindow.SetIcon(Path.Combine(AppContext.BaseDirectory, "Assets", "Postern.ico"));
        if (AppWindow.Presenter is OverlappedPresenter p)
        {
            p.IsMinimizable = false;
            p.IsMaximizable = false;
        }
        Closed += (_, _) =>
        {
            if (!_exchanging) _done.TrySetResult(new SignInResult.Failure(true, "Sign-in cancelled", "The sign-in window was closed before you finished."));
        };
    }

    /// <summary>Opens the window; <see cref="Result"/> completes with a device token, or why not.</summary>
    public static SignInWindow Open(Uri hub, string hubName)
    {
        var w = new SignInWindow(hub, hubName);
        w.Activate();
        w.Result = w.RunAsync();
        return w;
    }

    public Task<SignInResult> Result { get; private set; } = Task.FromResult<SignInResult>(new SignInResult.Failure(true, "", ""));

    /// <summary>Cancels a sign-in that has not finished (the Cancel button next to it).</summary>
    public void Cancel()
    {
        if (_exchanging) return;
        _done.TrySetResult(new SignInResult.Failure(true, "Sign-in cancelled", "You cancelled the sign-in."));
    }

    private async Task<SignInResult> RunAsync()
    {
        try
        {
            await InitAsync();
        }
        catch (Exception e)
        {
            Log.Info("sign-in: WebView2 failed: " + e.Message);
            _done.TrySetResult(new SignInResult.Failure(false, "Couldn't open the sign-in page",
                "Postern needs the Microsoft Edge WebView2 Runtime, which comes with Windows 11. Install it from microsoft.com/edge/webview2 and try again."));
        }
        var result = await _done.Task;
        try { Close(); } catch (Exception) { }
        return result;
    }

    private async Task InitAsync()
    {
        Directory.CreateDirectory(AppPaths.SignInWebViewData);
        var env = await CoreWebView2Environment.CreateWithOptionsAsync(null, AppPaths.SignInWebViewData, new CoreWebView2EnvironmentOptions());
        await _web.EnsureCoreWebView2Async(env);
        var core = _web.CoreWebView2;
        var s = core.Settings;
        s.AreDevToolsEnabled = false;
        s.AreHostObjectsAllowed = false;
        s.IsWebMessageEnabled = false;
        s.IsStatusBarEnabled = false;
        s.IsPasswordAutosaveEnabled = false;
        s.IsGeneralAutofillEnabled = false;
        s.UserAgent += " PosternWindows/" + typeof(App).Assembly.GetName().Version?.ToString(3);
        core.NavigationStarting += OnNavigationStarting;
        core.LaunchingExternalUriScheme += (sender, e) =>
        {
            e.Cancel = true;
            if (AppLogin.IsAuthRedirect(e.Uri)) _ = HandleRedirectAsync(e.Uri);
        };
        core.NewWindowRequested += (_, e) =>
        {
            // Pop-ups (some SSO providers) stay in this window.
            e.Handled = true;
            if (Uri.TryCreate(e.Uri, UriKind.Absolute, out var u) && u.Scheme == "https") core.Navigate(e.Uri);
        };
        core.PermissionRequested += (_, e) => e.State = CoreWebView2PermissionState.Deny;
        core.DownloadStarting += (_, e) => e.Cancel = true;
        core.NavigationCompleted += OnNavigationCompleted;
        core.SourceChanged += (_, _) => ResumeIfInMailbox(core.Source);
        core.Navigate(_start.AbsoluteUri);
    }

    private void OnNavigationStarting(CoreWebView2 sender, CoreWebView2NavigationStartingEventArgs e)
    {
        if (AppLogin.IsAuthRedirect(e.Uri))
        {
            e.Cancel = true;
            _ = HandleRedirectAsync(e.Uri);
            return;
        }
        if (!Uri.TryCreate(e.Uri, UriKind.Absolute, out var u) || (u.Scheme != "https" && u.Scheme != "http"))
        {
            e.Cancel = true;
            return;
        }
        // Plain http only to the Hub itself (a LAN or development Hub); identity providers are https.
        if (u.Scheme == "http" && !string.Equals(u.Authority, _hub.Authority, StringComparison.OrdinalIgnoreCase)) e.Cancel = true;
    }

    private void OnNavigationCompleted(CoreWebView2 sender, CoreWebView2NavigationCompletedEventArgs e)
    {
        if (e.IsSuccess || _exchanging || _done.Task.IsCompleted) return;
        if (e.WebErrorStatus == CoreWebView2WebErrorStatus.OperationCanceled) return;
        if (!Uri.TryCreate(sender.Source, UriKind.Absolute, out var u) || !string.Equals(u.Authority, _hub.Authority, StringComparison.OrdinalIgnoreCase)) return;
        _done.TrySetResult(new SignInResult.Failure(false, "Couldn't open your Hub's sign-in page",
            $"Check that your Hub is reachable from this computer, then try again. ({e.WebErrorStatus})"));
    }

    /// <summary>Signed in, but the Hub's web app went to the mailbox instead of back to the consent page: go back.</summary>
    private void ResumeIfInMailbox(string source)
    {
        if (_exchanging || _done.Task.IsCompleted) return;
        if (!Uri.TryCreate(source, UriKind.Absolute, out var u) || !string.Equals(u.Authority, _hub.Authority, StringComparison.OrdinalIgnoreCase)) return;
        if (!(u.AbsolutePath == "/mail" || u.AbsolutePath.StartsWith("/mail/", StringComparison.Ordinal))) return;
        if (++_returns > 3)
        {
            _done.TrySetResult(new SignInResult.Failure(false, "Couldn't finish signing in",
                "Your Hub kept opening your mailbox instead of asking to connect this computer. Try again; if it keeps happening, update your Hub."));
            return;
        }
        Title = "Finishing sign-in…";
        _web.CoreWebView2.Navigate(_start.AbsoluteUri);
    }

    private async Task HandleRedirectAsync(string url)
    {
        if (_exchanging || _done.Task.IsCompleted) return;
        switch (AppLogin.ParseRedirect(url, _pkce.State))
        {
            case AuthRedirect.Failure { Error: "access_denied" }:
                _done.TrySetResult(new SignInResult.Failure(true, "Sign-in cancelled", "You didn't allow Postern on this computer. Connect again whenever you like."));
                return;
            case AuthRedirect.Failure { Error: "state_mismatch" }:
                _done.TrySetResult(new SignInResult.Failure(false, "Couldn't finish signing in", "The answer from the sign-in page didn't match this request. Try again."));
                return;
            case AuthRedirect.Failure f:
                _done.TrySetResult(new SignInResult.Failure(false, "Couldn't finish signing in", f.Message ?? "The sign-in page sent an incomplete answer. Try again."));
                return;
            case AuthRedirect.Success ok:
                _exchanging = true;
                AppWindow.Hide();
                SignInResult result;
                try
                {
                    var auth = await new HubClient(HubHttp).ExchangeAppTokenAsync(_hub, ok.Code, _pkce.Verifier, ok.EdgeHeaders);
                    KeepAccountKey(auth);
                    result = new SignInResult.Success(auth);
                }
                catch (PosternApiException e)
                {
                    Log.Info($"sign-in: exchange failed: {e.Code}");
                    result = new SignInResult.Failure(false, "Couldn't finish signing in", e.Message);
                }
                await DropBrowserSessionAsync();
                _done.TrySetResult(result);
                return;
        }
    }

    /// <summary>
    /// Zero-access: the account key the page sealed to this computer, kept with DPAPI so the engine
    /// unlocks the Hub by itself. Without one (no encryption password, passkey or SSO sign-in) a key
    /// from an earlier account is dropped; the app asks for the password when the Hub is locked.
    /// </summary>
    private static void KeepAccountKey(AuthResult auth)
    {
        var k = KeyStore.Device().OpenAccountKey(auth.SealedAccountKey);
        if (k is not null)
        {
            KeyStore.SetAccountKey(k);
            System.Security.Cryptography.CryptographicOperations.ZeroMemory(k);
            Log.Info("sign-in: received the account key");
            return;
        }
        if (!string.IsNullOrEmpty(auth.SealedAccountKey)) Log.Info("sign-in: the sealed account key didn't open with this computer's key");
        KeyStore.DeleteAccountKey();
    }

    /// <summary>The Hub's browser session was only needed for consent: sign it out and forget the profile's data.</summary>
    private async Task DropBrowserSessionAsync()
    {
        try
        {
            var core = _web.CoreWebView2;
            if (Uri.TryCreate(core.Source, UriKind.Absolute, out var u) && string.Equals(u.Authority, _hub.Authority, StringComparison.OrdinalIgnoreCase))
            {
                await Task.WhenAny(
                    core.ExecuteScriptAsync("fetch('/api/v1/auth/logout',{method:'POST',credentials:'include',headers:{'X-MC-Client':'web'}}).then(()=>1,()=>0)").AsTask(),
                    Task.Delay(3000));
            }
            await core.Profile.ClearBrowsingDataAsync();
        }
        catch (Exception e)
        {
            Log.Info("sign-in: clearing the browser session: " + e.Message);
        }
    }
}
