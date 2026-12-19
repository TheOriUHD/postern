using System.Globalization;
using System.Net;
using System.Text.RegularExpressions;

namespace Postern.Core.Rendering;

/// <summary>What the Hub said about one link: the real host, and the domain its text pretends to be.</summary>
public sealed record LinkInfo(string Host, string? Mismatch);

/// <summary>A piece of the hover text; the registrable domain is the strong part.</summary>
public sealed record LinkPart(string Text, bool Strong = false, bool Dim = false);

/// <summary>
/// Where a link really goes (contract 2D §2). The Hub's sanitiser marks every http(s) link with
/// data-host (lowercase ASCII, punycode kept so lookalikes show) and, when the link's text is
/// itself a different domain, data-mismatch. The reader has scripts off, so the app reads those
/// attributes from the HTML it renders (<see cref="Index"/>) and computes the host itself when
/// the Hub sent none.
/// </summary>
public static partial class LinkSafety
{
    private static readonly HashSet<string> SecondLevel = new(StringComparer.Ordinal) { "co", "com", "org", "net", "ac", "gov", "edu", "ne", "or", "gv", "ltd", "plc", "nhs", "sch" };

    /// <summary>
    /// The host of an http(s) address as the Hub writes it: lowercase, ASCII (an international
    /// name stays punycode), with the port only when it is not the scheme's default. Null for
    /// anything else (mailto:, relative, garbage). An address without a scheme counts as http.
    /// </summary>
    public static string? HostOf(string? url)
    {
        if (string.IsNullOrWhiteSpace(url)) return null;
        var s = url.Trim();
        if (!s.Contains("://", StringComparison.Ordinal))
        {
            if (OtherScheme().IsMatch(s)) return null; // mailto:, tel:, javascript:, …
            s = "http://" + s;
        }
        if (!Uri.TryCreate(s, UriKind.Absolute, out var u) || u.Scheme is not ("http" or "https") || string.IsNullOrEmpty(u.Host)) return null;
        string host;
        try
        {
            host = u.IdnHost.ToLowerInvariant();
        }
        catch (UriFormatException)
        {
            return null;
        }
        if (host.StartsWith('[') is false && host.Contains(':')) host = "[" + host + "]";
        return u.IsDefaultPort ? host : host + ":" + u.Port.ToString(CultureInfo.InvariantCulture);
    }

    /// <summary>
    /// "login.secure.paypal.co.uk" → "paypal.co.uk": the part of a host someone registered (the
    /// same rule the apps use for "Always load from"). IP addresses and single labels stay whole.
    /// </summary>
    public static string RegistrableDomain(string host)
    {
        var h = host;
        var colon = h.LastIndexOf(':');
        if (colon > 0 && !h.EndsWith(']') && h.IndexOf(':') == colon) h = h[..colon];
        if (h.StartsWith('[') || IPAddress.TryParse(h, out _)) return h;
        var labels = h.TrimEnd('.').Split('.', StringSplitOptions.RemoveEmptyEntries);
        if (labels.Length <= 2) return string.Join('.', labels);
        var three = SecondLevel.Contains(labels[^2]) && labels[^1].Length == 2;
        return string.Join('.', labels[^(three ? 3 : 2)..]);
    }

    /// <summary>
    /// The hover text for an address: scheme, host (the registrable domain strong), then the rest
    /// of the address dimmed and shortened. <paramref name="host"/> is the Hub's data-host when it
    /// sent one. mailto: and other addresses come back as one plain part.
    /// </summary>
    public static IReadOnlyList<LinkPart> HoverParts(string url, string? host = null, int maxRest = 60)
    {
        var computed = HostOf(url);
        var shownHost = string.IsNullOrEmpty(host) ? computed : host;
        if (shownHost is null) return [new LinkPart(Shorten(url, 120))];
        var s = url.Trim();
        if (!s.Contains("://", StringComparison.Ordinal)) s = "http://" + s;
        var parts = new List<LinkPart>();
        string rest = "";
        string scheme = "http";
        if (Uri.TryCreate(s, UriKind.Absolute, out var u))
        {
            scheme = u.Scheme;
            rest = u.PathAndQuery + u.Fragment;
            if (rest == "/") rest = "";
        }
        parts.Add(new LinkPart(scheme + "://", Dim: true));
        var domain = RegistrableDomain(shownHost);
        var hostOnly = shownHost;
        var port = "";
        var colon = shownHost.LastIndexOf(':');
        if (colon > 0 && !shownHost.EndsWith(']')) (hostOnly, port) = (shownHost[..colon], shownHost[colon..]);
        if (hostOnly.EndsWith(domain, StringComparison.Ordinal) && hostOnly.Length > domain.Length)
            parts.Add(new LinkPart(hostOnly[..^domain.Length]));
        parts.Add(new LinkPart(hostOnly.EndsWith(domain, StringComparison.Ordinal) ? domain : hostOnly, Strong: true));
        if (port.Length > 0) parts.Add(new LinkPart(port));
        if (rest.Length > 0) parts.Add(new LinkPart(Shorten(rest, maxRest), Dim: true));
        return parts;
    }

    private static string Shorten(string s, int max) => s.Length <= max ? s : s[..(max - 1)] + "…";

    /// <summary>A link address in a comparable form (what the WebView reports when it is clicked).</summary>
    public static string Normalize(string url)
    {
        var s = url.Trim();
        return Uri.TryCreate(s, UriKind.Absolute, out var u) ? u.AbsoluteUri : s;
    }

    /// <summary>
    /// Every http(s) link of a message's HTML with what the Hub marked on it, by its address.
    /// A link with a mismatch wins over a plain one to the same address.
    /// </summary>
    public static Dictionary<string, LinkInfo> Index(string? html)
    {
        var map = new Dictionary<string, LinkInfo>(StringComparer.Ordinal);
        if (string.IsNullOrEmpty(html)) return map;
        foreach (Match a in AnchorTag().Matches(html))
        {
            string? href = null, host = null, mismatch = null;
            foreach (Match at in Attribute().Matches(a.Groups[1].Value))
            {
                var name = at.Groups[1].Value.ToLowerInvariant();
                var value = WebUtility.HtmlDecode(at.Groups[3].Success ? at.Groups[3].Value : at.Groups[4].Success ? at.Groups[4].Value : at.Groups[5].Value);
                switch (name)
                {
                    case "href": href = value; break;
                    case "data-host": host = value; break;
                    case "data-mismatch": mismatch = value; break;
                }
            }
            if (string.IsNullOrWhiteSpace(href)) continue;
            var key = Normalize(href);
            var computed = host is { Length: > 0 } ? host : HostOf(href);
            if (computed is null) continue;
            var info = new LinkInfo(computed, string.IsNullOrWhiteSpace(mismatch) ? null : mismatch.Trim());
            if (!map.TryGetValue(key, out var had) || had.Mismatch is null) map[key] = info;
        }
        return map;
    }

    /// <summary>The Hub's word on a clicked or hovered address, or null when it is not one of the message's links.</summary>
    public static LinkInfo? Find(IReadOnlyDictionary<string, LinkInfo> index, string url)
    {
        if (index.Count == 0 || string.IsNullOrWhiteSpace(url)) return null;
        var key = Normalize(url);
        if (index.TryGetValue(key, out var i)) return i;
        var trimmed = key.TrimEnd('/');
        foreach (var (k, v) in index)
            if (string.Equals(k.TrimEnd('/'), trimmed, StringComparison.Ordinal)) return v;
        return null;
    }

    [GeneratedRegex("""<a\b([^>]*)>""", RegexOptions.IgnoreCase)]
    private static partial Regex AnchorTag();

    [GeneratedRegex("""^[a-zA-Z][a-zA-Z0-9+.-]*:(?![0-9])""")]
    private static partial Regex OtherScheme();

    // Groups: 1 name, 3 double-quoted, 4 single-quoted, 5 bare (2 wraps the double-quoted value).
    [GeneratedRegex("""([a-zA-Z_:][-a-zA-Z0-9_:.]*)\s*=\s*(?:("([^"]*)")|'([^']*)'|([^\s"'>]+))""")]
    private static partial Regex Attribute();
}
