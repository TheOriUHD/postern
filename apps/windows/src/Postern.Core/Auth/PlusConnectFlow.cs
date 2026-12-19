using Postern.Core.Api;
using Postern.Core.Models;

namespace Postern.Core.Auth;

/// <summary>Why a Postern+ sign-in didn't finish (the app words each one).</summary>
public enum PlusSignInError
{
    /// <summary>The person didn't allow Postern on this computer (error=access_denied).</summary>
    Denied,
    /// <summary>The callback's state didn't match this sign-in.</summary>
    StateMismatch,
    /// <summary>The callback named a Hub that isn't one of this portal's.</summary>
    UnknownHub,
    /// <summary>The Hub turned the code down (app-token 400): expired or used.</summary>
    Expired,
    /// <summary>The Hub couldn't be reached to redeem the code.</summary>
    Offline,
    /// <summary>No answer from the browser within the time limit.</summary>
    Timeout,
    /// <summary>Anything else; the message says what.</summary>
    Other,
}

public abstract record PlusSignInOutcome
{
    /// <param name="AccountKey">Zero-access: the account key the Hub sealed to this computer's device key, opened; null without one.</param>
    public sealed record SignedIn(Uri Hub, AuthResult Auth, byte[]? AccountKey) : PlusSignInOutcome;
    /// <summary>Cancelled in the app: no message.</summary>
    public sealed record Cancelled : PlusSignInOutcome;
    public sealed record Failed(PlusSignInError Error, string? Message = null) : PlusSignInOutcome;
}

/// <summary>
/// One "Continue with Postern+" sign-in: holds the PKCE verifier, the state and the device key while
/// the person signs in in the system browser, takes the postern://plus-callback Windows hands to the
/// app (<see cref="Deliver"/>), and redeems the code at the Hub's /api/v1/auth/app-token like the
/// Hub's own app-login does. Gives up after <see cref="DefaultTimeout"/>; <see cref="Cancel"/> stops it.
/// </summary>
public sealed class PlusConnectFlow : IDisposable
{
    public static readonly TimeSpan DefaultTimeout = TimeSpan.FromMinutes(15);

    private readonly string _portal;
    private readonly DeviceKey _deviceKey;
    private readonly HubClient _hub;
    private readonly TimeSpan _timeout;
    private readonly Pkce _pkce;
    private readonly TaskCompletionSource<string?> _callback = new(TaskCreationOptions.RunContinuationsAsynchronously);
    private readonly CancellationTokenSource _cancel = new();

    /// <param name="lang">"en" or "de": the portal's language.</param>
    public PlusConnectFlow(string portal, DeviceKey deviceKey, string deviceName, string lang, HubClient hub, TimeSpan? timeout = null, Pkce? pkce = null)
    {
        _portal = PlusSignIn.PortalUrl(portal);
        _deviceKey = deviceKey;
        _hub = hub;
        _timeout = timeout ?? DefaultTimeout;
        _pkce = pkce ?? Pkce.Create();
        ConnectUrl = PlusSignIn.ConnectUrl(_portal, deviceName, _pkce.Challenge, _pkce.State, deviceKey.PublicKeyBase64Url, lang);
    }

    /// <summary>The portal page to open in the browser.</summary>
    public Uri ConnectUrl { get; }

    public string Portal => _portal;

    /// <summary>Whether it still waits for the browser.</summary>
    public bool IsWaiting => !_callback.Task.IsCompleted;

    /// <summary>
    /// A postern://plus-callback from the browser (Windows started Postern with it). True when it was
    /// for a waiting sign-in; any other link is left alone.
    /// </summary>
    public bool Deliver(string url) => PlusSignIn.IsCallback(url) && _callback.TrySetResult(url.Trim());

    /// <summary>Stops waiting (the Cancel button): the sign-in ends as <see cref="PlusSignInOutcome.Cancelled"/>.</summary>
    public void Cancel()
    {
        _callback.TrySetResult(null);
        try
        {
            _cancel.Cancel();
        }
        catch (ObjectDisposedException)
        {
        }
    }

    /// <summary>Opens the portal with <paramref name="openBrowser"/>, waits for the callback and redeems it.</summary>
    public async Task<PlusSignInOutcome> RunAsync(Func<Uri, Task> openBrowser, CancellationToken ct = default)
    {
        using var linked = CancellationTokenSource.CreateLinkedTokenSource(ct, _cancel.Token);
        try
        {
            await openBrowser(ConnectUrl).ConfigureAwait(false);
        }
        catch (Exception e) when (e is not OperationCanceledException)
        {
            return new PlusSignInOutcome.Failed(PlusSignInError.Other, e.Message);
        }

        string? url;
        using (var timer = CancellationTokenSource.CreateLinkedTokenSource(linked.Token))
        {
            var timeout = Task.Delay(_timeout, timer.Token);
            var done = await Task.WhenAny(_callback.Task, timeout).ConfigureAwait(false);
            timer.Cancel();
            if (done != _callback.Task)
            {
                if (linked.IsCancellationRequested) return new PlusSignInOutcome.Cancelled();
                _callback.TrySetResult(null);
                return new PlusSignInOutcome.Failed(PlusSignInError.Timeout);
            }
            url = await _callback.Task.ConfigureAwait(false);
        }
        if (url is null) return new PlusSignInOutcome.Cancelled();

        switch (PlusSignIn.ParseCallback(url, _pkce.State, _portal))
        {
            case PlusCallback.StateMismatch:
                return new PlusSignInOutcome.Failed(PlusSignInError.StateMismatch);
            case PlusCallback.Denied:
                return new PlusSignInOutcome.Failed(PlusSignInError.Denied);
            case PlusCallback.BadHub:
                return new PlusSignInOutcome.Failed(PlusSignInError.UnknownHub);
            case PlusCallback.Invalid inv:
                return new PlusSignInOutcome.Failed(PlusSignInError.Other, inv.Message);
            case PlusCallback.Code code:
                try
                {
                    var auth = await _hub.ExchangeAppTokenAsync(code.Hub, code.Value, _pkce.Verifier, code.EdgeHeaders, linked.Token).ConfigureAwait(false);
                    return new PlusSignInOutcome.SignedIn(code.Hub, auth, _deviceKey.OpenAccountKey(auth.SealedAccountKey));
                }
                catch (OperationCanceledException) when (linked.IsCancellationRequested)
                {
                    return new PlusSignInOutcome.Cancelled();
                }
                catch (PosternApiException e) when (e.Status == System.Net.HttpStatusCode.BadRequest)
                {
                    return new PlusSignInOutcome.Failed(PlusSignInError.Expired, e.Message);
                }
                catch (PosternApiException e) when (e.Code == "network")
                {
                    return new PlusSignInOutcome.Failed(PlusSignInError.Offline, e.Message);
                }
                catch (PosternApiException e)
                {
                    return new PlusSignInOutcome.Failed(PlusSignInError.Other, e.Message);
                }
        }
        return new PlusSignInOutcome.Failed(PlusSignInError.Other);
    }

    public void Dispose() => _cancel.Dispose();
}
