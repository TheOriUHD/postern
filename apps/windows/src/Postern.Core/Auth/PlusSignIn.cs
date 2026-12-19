using System.Globalization;
using System.Text.Json;
using System.Text.RegularExpressions;
using Postern.Core.Api;

namespace Postern.Core.Auth;

/// <summary>What the Postern+ portal (through the customer's Hub) sent back to postern://plus-callback.</summary>
public abstract record PlusCallback
{
    public sealed record Code(Uri Hub, string Value, Dictionary<string, string>? EdgeHeaders) : PlusCallback;
    public sealed record Denied : PlusCallback;
    public sealed record StateMismatch : PlusCallback;
    /// <summary>The callback named a Hub that isn't one of this portal's.</summary>
    public sealed record BadHub : PlusCallback;
    public sealed record Invalid(string? Message = null) : PlusCallback;
}

/// <summary>A step-up request from delete-account (403 reauth_required): whether a password can confirm (else a 2FA code or the browser).</summary>
public sealed record PlusStepUp(bool Password, string Message);

/// <summary>
/// Postern+ (the hosted Hub): the sign-in through the browser and the hosted-mode helpers. The same
/// logic as packages/core/src/plus.ts; contract in docs/dev/private/PLUS-CONTRACTS.md.
///
/// 1. The app makes a PKCE verifier + S256 challenge, a random state, and uses its P-256 device key.
/// 2. It opens &lt;portal&gt;/app/connect?client=windows&amp;… in the system browser.
/// 3. The portal signs the person in (or up) and hands over to their Hub, whose app-login page ends at
///    postern://plus-callback?hub=&lt;hub&gt;&amp;code=…&amp;state=…[&amp;edge=…] (Windows starts Postern with it).
/// 4. The app checks state and the Hub, then redeems the code at &lt;hub&gt;/api/v1/auth/app-token.
/// </summary>
public static partial class PlusSignIn
{
    public const string DefaultPortal = "https://plus.posternmail.app";
    public const string RedirectUri = "postern://plus-callback";
    /// <summary>Environment variable that points the app at another portal (development).</summary>
    public const string PortalEnvironmentVariable = "POSTERN_PLUS_URL";
    /// <summary>The `client` this app sends to the portal.</summary>
    public const string Client = "windows";

    /// <summary>The portal's origin from a configured value ("" or invalid → the default). https, or http on this computer.</summary>
    public static string PortalUrl(string? configured)
    {
        var raw = (configured ?? "").Trim();
        if (raw.Length == 0) return DefaultPortal;
        if (Uri.TryCreate(raw, UriKind.Absolute, out var u) && !string.IsNullOrEmpty(u.Host)
            && (u.Scheme == Uri.UriSchemeHttps || (u.Scheme == Uri.UriSchemeHttp && IsLocalHost(u.Host))))
            return Origin(u);
        return DefaultPortal;
    }

    /// <summary>The portal this app uses: POSTERN_PLUS_URL when set (and acceptable), else the default.</summary>
    public static string Portal() => PortalUrl(Environment.GetEnvironmentVariable(PortalEnvironmentVariable));

    public static bool IsLocalHost(string host)
    {
        var h = host.ToLowerInvariant().TrimStart('[').TrimEnd(']');
        return h is "localhost" or "127.0.0.1" or "::1" || h.EndsWith(".localhost", StringComparison.Ordinal) || h.EndsWith(".test", StringComparison.Ordinal);
    }

    /// <summary>"en" or "de" for a UI language tag ("de-AT" → "de").</summary>
    public static string Lang(string? uiLanguage) =>
        (uiLanguage ?? "").StartsWith("de", StringComparison.OrdinalIgnoreCase) ? "de" : "en";

    /// <summary>The portal page that starts an app sign-in.</summary>
    /// <param name="publicKey">The device key as the Hub's app-login takes device_key (<see cref="DeviceKey.PublicKeyBase64Url"/>).</param>
    public static Uri ConnectUrl(string portal, string deviceName, string codeChallenge, string state, string? publicKey, string lang)
    {
        var parts = new List<(string, string)>
        {
            ("client", Client),
            ("device", deviceName),
            ("redirect_uri", RedirectUri),
            ("code_challenge", codeChallenge),
            ("code_challenge_method", "S256"),
        };
        if (!string.IsNullOrEmpty(publicKey)) parts.Add(("public_key", publicKey));
        parts.Add(("state", state));
        parts.Add(("lang", lang == "de" ? "de" : "en"));
        var q = string.Join("&", parts.Select(p => p.Item1 + "=" + Uri.EscapeDataString(p.Item2)));
        return new Uri(PortalUrl(portal) + "/app/connect?" + q);
    }

    /// <summary>A page of the portal ("/", "/delete"), on the configured portal.</summary>
    public static Uri PortalPage(string portal, string path) => new(PortalUrl(portal) + (path.StartsWith('/') ? path : "/" + path));

    /// <summary>
    /// The Hub address from a callback, as an origin, or null when it isn't a Postern+ Hub of this
    /// portal: https://&lt;id&gt;.hub.&lt;portal's parent domain&gt; (portal plus.posternmail.app →
    /// *.hub.posternmail.app), no port, path, query or user info. A portal on this computer
    /// (development) accepts Hubs on this computer only.
    /// </summary>
    public static Uri? AllowedHub(string? hub, string portal)
    {
        if (string.IsNullOrEmpty(hub)) return null;
        if (!Uri.TryCreate(hub, UriKind.Absolute, out var u) || !Uri.TryCreate(PortalUrl(portal), UriKind.Absolute, out var p)) return null;
        if (u.Scheme != Uri.UriSchemeHttps && u.Scheme != Uri.UriSchemeHttp) return null;
        if (string.IsNullOrEmpty(u.Host) || !string.IsNullOrEmpty(u.UserInfo)) return null;
        if (u.Query.Length > 0 || u.Fragment.Length > 0 || (u.AbsolutePath != "/" && u.AbsolutePath != "")) return null;
        var host = u.Host.ToLowerInvariant();
        if (IsLocalHost(p.Host)) return IsLocalHost(host) ? new Uri(Origin(u)) : null;
        if (u.Scheme != Uri.UriSchemeHttps || !u.IsDefaultPort) return null;
        var labels = p.Host.ToLowerInvariant().Split('.');
        var parent = string.Join('.', labels.Skip(1));
        if (!parent.Contains('.')) return null;
        var suffix = ".hub." + parent;
        if (!host.EndsWith(suffix, StringComparison.Ordinal)) return null;
        var label = host[..^suffix.Length];
        return HubLabel().IsMatch(label) ? new Uri(Origin(u)) : null;
    }

    /// <summary>True for postern://plus-callback… (any query, any casing of the scheme).</summary>
    public static bool IsCallback(string? url) => url is not null && CallbackRegex().IsMatch(url.Trim());

    /// <summary>Reads postern://plus-callback?hub=…&amp;code=…&amp;state=…[&amp;edge=…] (or error=access_denied). State is checked first.</summary>
    public static PlusCallback ParseCallback(string url, string expectedState, string portal)
    {
        if (!IsCallback(url)) return new PlusCallback.Invalid();
        var q = AppLogin.QueryOf(url.Trim());
        if (string.IsNullOrEmpty(expectedState) || !q.TryGetValue("state", out var state) || state != expectedState) return new PlusCallback.StateMismatch();
        if (q.TryGetValue("error", out var error) && error.Length > 0)
            return error == "access_denied" ? new PlusCallback.Denied() : new PlusCallback.Invalid(q.GetValueOrDefault("error_description"));
        if (!q.TryGetValue("code", out var code) || code.Length == 0) return new PlusCallback.Invalid();
        var hub = AllowedHub(q.GetValueOrDefault("hub"), portal);
        if (hub is null) return new PlusCallback.BadHub();
        return new PlusCallback.Code(hub, code, EdgeHeaders.Decode(q.GetValueOrDefault("edge")));
    }

    /// <summary>The product name of a plan, as the apps show it (never translated).</summary>
    public static string PlanName(string? plan) => plan == "family" ? "Postern+ Family" : "Postern+";

    /// <summary>A step-up request of delete-account, or null when <paramref name="e"/> isn't one.</summary>
    public static PlusStepUp? StepUp(Exception e)
    {
        if (e is not PosternApiException { Code: "reauth_required" } api) return null;
        var password = api.Details is { ValueKind: JsonValueKind.Object } d
            && d.TryGetProperty("password", out var p) && p.ValueKind == JsonValueKind.True;
        return new PlusStepUp(password, api.Message);
    }

    /// <summary>A date as the Account section writes it, in the UI language: "Dec 19, 2026" / "19.12.2026".</summary>
    public static string FormatDate(DateTimeOffset when, CultureInfo culture)
    {
        var local = when.ToLocalTime();
        return culture.TwoLetterISOLanguageName switch
        {
            "de" => local.ToString("dd.MM.yyyy", culture),
            "en" => local.ToString("MMM d, yyyy", culture),
            _ => local.ToString("d", culture),
        };
    }

    private static string Origin(Uri u) => u.GetLeftPart(UriPartial.Authority).ToLowerInvariant();

    [GeneratedRegex("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$")]
    private static partial Regex HubLabel();

    [GeneratedRegex(@"^postern://plus-callback(?:[/?#]|$)", RegexOptions.IgnoreCase)]
    private static partial Regex CallbackRegex();
}
