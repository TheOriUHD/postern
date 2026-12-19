using System.Security.Cryptography;
using System.Text;
using System.Text.Json;
using System.Text.RegularExpressions;
using Postern.Core.Json;
using Postern.Core.Localization;

namespace Postern.Core.Auth;

/// <summary>PKCE S256 values for one sign-in (RFC 7636).</summary>
public sealed record Pkce(string Verifier, string Challenge, string State)
{
    public static Pkce Create()
    {
        var verifier = Base64Url(RandomNumberGenerator.GetBytes(32));
        return new Pkce(verifier, ChallengeFor(verifier), Base64Url(RandomNumberGenerator.GetBytes(16)));
    }

    public static string ChallengeFor(string verifier) => Base64Url(SHA256.HashData(Encoding.ASCII.GetBytes(verifier)));

    internal static string Base64Url(byte[] bytes) =>
        Convert.ToBase64String(bytes).TrimEnd('=').Replace('+', '-').Replace('/', '_');
}

/// <summary>What the Hub's sign-in page sent back to postern://auth.</summary>
public abstract record AuthRedirect
{
    public sealed record Success(string Code, IReadOnlyDictionary<string, string>? EdgeHeaders) : AuthRedirect;

    /// <param name="Error">"access_denied", "state_mismatch" or "invalid".</param>
    public sealed record Failure(string Error, string? Message = null) : AuthRedirect;
}

/// <summary>
/// Sign-in through the Hub's own pages, as the desktop app does it
/// (apps/desktop/src/main/app-login.ts): {hub}/app-login?redirect_uri=postern://auth&amp;…
/// with PKCE; the page ends at postern://auth?code=…&amp;state=…[&amp;edge=…], which the
/// sign-in window intercepts; the code is exchanged at POST /api/v1/auth/app-token.
/// </summary>
public static partial class AppLogin
{
    public const string RedirectUri = "postern://auth";

    /// <param name="deviceKey">This computer's public key, base64url (<see cref="DeviceKey.PublicKeyBase64Url"/>):
    /// the page seals the account key to it for a zero-access account (docs/dev/ZERO-ACCESS.md).</param>
    public static Uri LoginUrl(Uri hub, Pkce pkce, string deviceName, string? deviceKey = null)
    {
        var parts = new List<(string, string)>
        {
            ("redirect_uri", RedirectUri),
            ("state", pkce.State),
            ("code_challenge", pkce.Challenge),
            ("code_challenge_method", "S256"),
            ("client", "desktop"),
            ("device_name", deviceName),
        };
        if (!string.IsNullOrEmpty(deviceKey)) parts.Add(("device_key", deviceKey));
        var q = string.Join("&", parts.Select(p => p.Item1 + "=" + Uri.EscapeDataString(p.Item2)));
        return new Uri(hub.GetLeftPart(UriPartial.Authority) + "/app-login?" + q);
    }

    /// <summary>"Postern on DESKTOP-1234".</summary>
    public static string DeviceName(string machineName) =>
        Loc.Format("Device_Name", string.IsNullOrWhiteSpace(machineName) ? "Windows" : machineName.Trim());

    /// <summary>postern://auth… (or the legacy mailclient://auth…), any casing of the scheme.</summary>
    public static bool IsAuthRedirect(string url) => AuthRedirectRegex().IsMatch(url);

    public static AuthRedirect ParseRedirect(string url, string expectedState)
    {
        if (!IsAuthRedirect(url)) return new AuthRedirect.Failure("invalid");
        var q = QueryOf(url);
        if (!q.TryGetValue("state", out var state) || state != expectedState) return new AuthRedirect.Failure("state_mismatch");
        if (q.TryGetValue("error", out var err) && err.Length > 0)
            return new AuthRedirect.Failure(err == "access_denied" ? "access_denied" : "invalid", q.GetValueOrDefault("error_description") ?? err);
        if (!q.TryGetValue("code", out var code) || code.Length == 0) return new AuthRedirect.Failure("invalid");
        return new AuthRedirect.Success(code, EdgeHeaders.Decode(q.GetValueOrDefault("edge")));
    }

    internal static Dictionary<string, string> QueryOf(string url)
    {
        var result = new Dictionary<string, string>(StringComparer.Ordinal);
        var qi = url.IndexOf('?');
        if (qi < 0) return result;
        var query = url[(qi + 1)..];
        var hash = query.IndexOf('#');
        if (hash >= 0) query = query[..hash];
        foreach (var part in query.Split('&', StringSplitOptions.RemoveEmptyEntries))
        {
            var eq = part.IndexOf('=');
            var k = Uri.UnescapeDataString((eq < 0 ? part : part[..eq]).Replace('+', ' '));
            var v = eq < 0 ? "" : Uri.UnescapeDataString(part[(eq + 1)..].Replace('+', ' '));
            result.TryAdd(k, v);
        }
        return result;
    }

    [GeneratedRegex(@"^(?:postern|mailclient)://auth(?:[/?#]|$)", RegexOptions.IgnoreCase)]
    private static partial Regex AuthRedirectRegex();
}

/// <summary>
/// Access-gateway headers (Cloudflare Access service token) in front of a Hub. Same rules
/// as packages/core/src/util/edge.ts and hub/internal/edge: at most 4 headers, safe names
/// and values, never one of the reserved headers.
/// </summary>
public static partial class EdgeHeaders
{
    private static readonly HashSet<string> Reserved = new(StringComparer.OrdinalIgnoreCase)
    {
        "authorization", "cookie", "host", "x-mc-client", "content-type", "content-length", "connection", "upgrade",
        "transfer-encoding", "te", "origin", "user-agent", "accept",
    };

    public static bool IsValid(IReadOnlyDictionary<string, string>? headers)
    {
        if (headers is null || headers.Count > 4) return false;
        foreach (var (k, v) in headers)
        {
            if (!HeaderName().IsMatch(k)) return false;
            if (Reserved.Contains(k) || k.StartsWith("sec-", StringComparison.OrdinalIgnoreCase) || k.StartsWith("proxy-", StringComparison.OrdinalIgnoreCase)) return false;
            if (string.IsNullOrEmpty(v) || v.Length > 1024 || !HeaderValue().IsMatch(v)) return false;
        }
        return true;
    }

    /// <summary>Non-empty valid headers, or null.</summary>
    public static Dictionary<string, string>? Usable(IReadOnlyDictionary<string, string>? headers) =>
        IsValid(headers) && headers!.Count > 0 ? new Dictionary<string, string>(headers) : null;

    /// <summary>Parses base64url(JSON) from the `edge` query parameter; null when absent or invalid.</summary>
    public static Dictionary<string, string>? Decode(string? value)
    {
        var t = (value ?? "").Trim().TrimEnd('=');
        if (t.Length == 0 || !Base64UrlChars().IsMatch(t)) return null;
        try
        {
            var b64 = t.Replace('-', '+').Replace('_', '/');
            b64 += new string('=', (4 - b64.Length % 4) % 4);
            var json = Encoding.UTF8.GetString(Convert.FromBase64String(b64));
            return Usable(JsonSerializer.Deserialize(json, PosternJsonContext.Default.DictionaryStringString));
        }
        catch (Exception e) when (e is FormatException or JsonException or ArgumentException)
        {
            return null;
        }
    }

    /// <summary>
    /// The headers to add to a request: only to the Hub's own host and only over TLS, so the
    /// service token never travels in the clear or to anyone else.
    /// </summary>
    public static IReadOnlyDictionary<string, string>? For(Uri request, Uri hub, IReadOnlyDictionary<string, string>? headers)
    {
        if (headers is null || headers.Count == 0) return null;
        if (hub.Scheme != "https" || (request.Scheme != "https" && request.Scheme != "wss")) return null;
        return string.Equals(request.Authority, hub.Authority, StringComparison.OrdinalIgnoreCase) ? headers : null;
    }

    [GeneratedRegex("^[A-Za-z0-9-]{1,64}$")]
    private static partial Regex HeaderName();

    [GeneratedRegex(@"^[\x20-\x7e]+$")]
    private static partial Regex HeaderValue();

    [GeneratedRegex("^[A-Za-z0-9_-]+$")]
    private static partial Regex Base64UrlChars();
}

/// <summary>Hub addresses as people type them.</summary>
public static class HubAddress
{
    /// <summary>
    /// "mail.example.com" → https://mail.example.com; keeps an explicit http:// (LAN Hubs,
    /// development); drops paths, queries and a trailing slash. Null when it is no usable address.
    /// </summary>
    public static Uri? Normalize(string? input)
    {
        var s = (input ?? "").Trim();
        if (s.Length == 0 || s.Any(char.IsWhiteSpace)) return null;
        if (!s.Contains("://", StringComparison.Ordinal)) s = "https://" + s;
        if (!Uri.TryCreate(s, UriKind.Absolute, out var u)) return null;
        if (u.Scheme != Uri.UriSchemeHttps && u.Scheme != Uri.UriSchemeHttp) return null;
        if (string.IsNullOrEmpty(u.Host) || !string.IsNullOrEmpty(u.UserInfo)) return null;
        return new Uri(u.GetLeftPart(UriPartial.Authority));
    }

    /// <summary>The origin without a trailing slash, as the engine's --hub flag and the Hub's own URLs write it.</summary>
    public static string Origin(Uri hub) => hub.GetLeftPart(UriPartial.Authority);

    /// <summary>
    /// Stable, file-system-safe id for a Hub origin: "&lt;host&gt;[-port]-&lt;hash8&gt;", the same as the
    /// desktop app's hubIdFor (engine data folders are named after it).
    /// </summary>
    public static string IdFor(Uri hub)
    {
        var origin = Origin(hub);
        var host = hub.Host + (hub.IsDefaultPort ? "" : "-" + hub.Port);
        host = Regex.Replace(host, "[^a-zA-Z0-9.-]", "_");
        if (host.Length > 60) host = host[..60];
        var hash = Convert.ToHexStringLower(SHA256.HashData(Encoding.UTF8.GetBytes(origin.ToLowerInvariant())))[..8];
        return host + "-" + hash;
    }
}
