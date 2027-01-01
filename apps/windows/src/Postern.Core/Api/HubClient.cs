using System.Net;
using System.Text;
using System.Text.Json;
using Postern.Core.Auth;
using Postern.Core.Json;
using Postern.Core.Models;
using Postern.Core.Localization;

namespace Postern.Core.Api;

/// <summary>
/// The few calls the app makes to the Hub itself (everything else goes through the local
/// engine): reading its public info before sign-in, and exchanging the sign-in code for a
/// device token. Give it an HttpClient whose handler does not follow redirects, so an
/// access gateway's redirect to its sign-in page is recognised instead of followed.
/// </summary>
public sealed class HubClient(HttpClient http)
{
    /// <summary>GET {hub}/api/v1/info. Throws <see cref="PosternApiException"/> with code "not_a_hub" for anything else answering.</summary>
    public async Task<HubInfo> GetInfoAsync(Uri hub, IReadOnlyDictionary<string, string>? edgeHeaders = null, CancellationToken ct = default)
    {
        using var req = new HttpRequestMessage(HttpMethod.Get, new Uri(hub, "/api/v1/info"));
        req.Headers.TryAddWithoutValidation("Accept", "application/json");
        AddEdge(req, hub, edgeHeaders);
        using var res = await SendAsync(req, ct).ConfigureAwait(false);
        ThrowIfGateway(req.RequestUri!, res);
        var address = hub.GetLeftPart(UriPartial.Authority);
        if (res.StatusCode == HttpStatusCode.NotFound) throw new PosternApiException(res.StatusCode, "not_a_hub", Loc.Format("HubApi_NotAHub", address));
        if (!res.IsSuccessStatusCode) throw await PosternApiClient.ErrorFromAsync(res, ct).ConfigureAwait(false);
        var text = await res.Content.ReadAsStringAsync(ct).ConfigureAwait(false);
        try
        {
            var info = JsonSerializer.Deserialize(text, PosternJsonContext.Default.HubInfo);
            if (info is null || info.ApiVersion < 1 || info.Auth is null) throw new JsonException("not HubInfo");
            return info;
        }
        catch (JsonException e)
        {
            throw new PosternApiException(res.StatusCode, "not_a_hub", Loc.Format("HubApi_NotAHub", address), e);
        }
    }

    /// <summary>POST {hub}/api/v1/auth/app-token {code, codeVerifier} → AuthResult with a device token.</summary>
    public async Task<AuthResult> ExchangeAppTokenAsync(Uri hub, string code, string codeVerifier, IReadOnlyDictionary<string, string>? redirectEdgeHeaders, CancellationToken ct = default)
    {
        using var req = new HttpRequestMessage(HttpMethod.Post, new Uri(hub, "/api/v1/auth/app-token"));
        req.Headers.TryAddWithoutValidation("Accept", "application/json");
        req.Headers.TryAddWithoutValidation("X-MC-Client", PosternApiClient.ClientKind);
        req.Content = new StringContent(
            JsonSerializer.Serialize(new AppTokenRequest(code, codeVerifier), PosternJsonContext.Default.AppTokenRequest),
            Encoding.UTF8, "application/json");
        AddEdge(req, hub, redirectEdgeHeaders);
        using var res = await SendAsync(req, ct).ConfigureAwait(false);
        ThrowIfGateway(req.RequestUri!, res);
        var address = hub.GetLeftPart(UriPartial.Authority);
        if (res.StatusCode == HttpStatusCode.NotFound) throw new PosternApiException(res.StatusCode, "not_a_hub", Loc.Format("HubApi_NotAHub", address));
        if (!res.IsSuccessStatusCode) throw await PosternApiClient.ErrorFromAsync(res, ct).ConfigureAwait(false);
        var text = await res.Content.ReadAsStringAsync(ct).ConfigureAwait(false);
        AuthResult? auth;
        try
        {
            auth = JsonSerializer.Deserialize(text, PosternJsonContext.Default.AuthResult);
        }
        catch (JsonException e)
        {
            throw new PosternApiException(res.StatusCode, "invalid_response", Loc.Get("HubApi_NoSignIn"), e);
        }
        if (auth is null || string.IsNullOrEmpty(auth.Token))
            throw new PosternApiException(res.StatusCode, "invalid_response", Loc.Get("HubApi_NoDeviceSignIn"));
        // The headers in the answer win; the ones from the redirect were needed to get here at all.
        return auth with { EdgeHeaders = EdgeHeaders.Usable(auth.EdgeHeaders) ?? EdgeHeaders.Usable(redirectEdgeHeaders) };
    }

    /// <summary>
    /// GET {hub}/api/v1/plus with this device's token: the Postern+ plan, or null on a self-hosted Hub
    /// (404, or 405 from a Hub too old to know the route). Other failures throw. Asked of the Hub
    /// itself, not the local engine, which serves only mail and the account routes it knows.
    /// </summary>
    public async Task<PlusStatus?> GetPlusStatusAsync(Uri hub, string token, IReadOnlyDictionary<string, string>? edgeHeaders, CancellationToken ct = default)
    {
        using var req = SessionRequest(HttpMethod.Get, hub, "/api/v1/plus", token, edgeHeaders, null);
        using var res = await SendAsync(req, ct).ConfigureAwait(false);
        ThrowIfGateway(req.RequestUri!, res);
        if (res.StatusCode is HttpStatusCode.NotFound or HttpStatusCode.MethodNotAllowed) return null;
        var address = hub.GetLeftPart(UriPartial.Authority);
        if (res.StatusCode == HttpStatusCode.NotFound) throw new PosternApiException(res.StatusCode, "not_a_hub", Loc.Format("HubApi_NotAHub", address));
        if (!res.IsSuccessStatusCode) throw await PosternApiClient.ErrorFromAsync(res, ct).ConfigureAwait(false);
        var text = await res.Content.ReadAsStringAsync(ct).ConfigureAwait(false);
        try
        {
            var s = JsonSerializer.Deserialize(text, PosternJsonContext.Default.PlusStatus);
            return s is { Hosted: true } ? s : null;
        }
        catch (JsonException e)
        {
            throw new PosternApiException(res.StatusCode, "invalid_response", Loc.Get("HubApi_NoPlan"), e);
        }
    }

    /// <summary>
    /// POST {hub}/api/v1/plus/delete-account. A 403 reauth_required (see <see cref="PlusSignIn.StepUp"/>)
    /// asks for the password or a 2FA code in <paramref name="request"/>.
    /// </summary>
    public async Task<PlusDeleteAccountResponse> DeletePlusAccountAsync(Uri hub, string token, IReadOnlyDictionary<string, string>? edgeHeaders, PlusDeleteAccountRequest request, CancellationToken ct = default)
    {
        var body = JsonSerializer.Serialize(request, PosternJsonContext.Default.PlusDeleteAccountRequest);
        using var req = SessionRequest(HttpMethod.Post, hub, "/api/v1/plus/delete-account", token, edgeHeaders, body);
        using var res = await SendAsync(req, ct).ConfigureAwait(false);
        ThrowIfGateway(req.RequestUri!, res);
        var address = hub.GetLeftPart(UriPartial.Authority);
        if (res.StatusCode == HttpStatusCode.NotFound) throw new PosternApiException(res.StatusCode, "not_a_hub", Loc.Format("HubApi_NotAHub", address));
        if (!res.IsSuccessStatusCode) throw await PosternApiClient.ErrorFromAsync(res, ct).ConfigureAwait(false);
        var text = await res.Content.ReadAsStringAsync(ct).ConfigureAwait(false);
        try
        {
            return JsonSerializer.Deserialize(text, PosternJsonContext.Default.PlusDeleteAccountResponse)
                ?? throw new JsonException("empty");
        }
        catch (JsonException e)
        {
            throw new PosternApiException(res.StatusCode, "invalid_response", Loc.Get("HubApi_NoDeletion"), e);
        }
    }

    private static HttpRequestMessage SessionRequest(HttpMethod method, Uri hub, string path, string token, IReadOnlyDictionary<string, string>? edgeHeaders, string? jsonBody)
    {
        var req = new HttpRequestMessage(method, new Uri(hub, path));
        req.Headers.TryAddWithoutValidation("Accept", "application/json");
        req.Headers.TryAddWithoutValidation("X-MC-Client", PosternApiClient.ClientKind);
        req.Headers.Authorization = new System.Net.Http.Headers.AuthenticationHeaderValue("Bearer", token);
        if (jsonBody is not null) req.Content = new StringContent(jsonBody, Encoding.UTF8, "application/json");
        AddEdge(req, hub, edgeHeaders);
        return req;
    }

    private async Task<HttpResponseMessage> SendAsync(HttpRequestMessage req, CancellationToken ct)
    {
        try
        {
            return await http.SendAsync(req, ct).ConfigureAwait(false);
        }
        catch (HttpRequestException e)
        {
            throw new PosternApiException(null, "network", Loc.Get("HubApi_Unreachable"), e);
        }
        catch (TaskCanceledException e) when (!ct.IsCancellationRequested)
        {
            throw new PosternApiException(null, "network", Loc.Get("HubApi_NoAnswerInTime"), e);
        }
    }

    private static void AddEdge(HttpRequestMessage req, Uri hub, IReadOnlyDictionary<string, string>? headers)
    {
        var h = EdgeHeaders.For(req.RequestUri!, hub, headers);
        if (h is null) return;
        foreach (var (k, v) in h) req.Headers.TryAddWithoutValidation(k, v);
    }

    /// <summary>
    /// The Hub's API never redirects to another host; such a redirect (or one to /cdn-cgi/access/)
    /// is an access gateway asking for its own sign-in.
    /// </summary>
    public static bool IsGatewayRedirect(Uri request, HttpStatusCode status, Uri? location)
    {
        var code = (int)status;
        if (code < 300 || code > 399 || location is null) return false;
        var loc = location.IsAbsoluteUri ? location : new Uri(request, location);
        return !string.Equals(loc.Authority, request.Authority, StringComparison.OrdinalIgnoreCase)
            || loc.AbsolutePath.StartsWith("/cdn-cgi/access/", StringComparison.Ordinal);
    }

    private static void ThrowIfGateway(Uri request, HttpResponseMessage res)
    {
        if (IsGatewayRedirect(request, res.StatusCode, res.Headers.Location))
            throw new PosternApiException(res.StatusCode, "gateway",
                Loc.Get("HubApi_Gateway"));
        var code = (int)res.StatusCode;
        if (code is >= 300 and <= 399)
            throw new PosternApiException(res.StatusCode, "redirect", Loc.Get("HubApi_Redirect"));
    }
}
