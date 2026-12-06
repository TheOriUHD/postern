using System.Net;
using System.Text;
using System.Text.RegularExpressions;
using Postern.Core.Models;

namespace Postern.Core.Rendering;

/// <summary>
/// Builds the document the reading pane's WebView2 shows for one message. The engine has
/// already sanitised the HTML (docs/dev/mail-rendering-security.md); this adds the second
/// line the native apps use (apps/mobile/src/lib/emailDocument.ts): a CSP that forbids every
/// script, form, frame, font and network fetch except images from data: and the engine's
/// own signed image and attachment links, and no referrer. The WebView2 also runs with
/// scripts disabled and refuses every other request (see <see cref="IsAllowedResource"/>).
/// </summary>
public static partial class MailDocument
{
    /// <summary>WebView2's NavigateToString limit is 2 MB of UTF-16; stay under it.</summary>
    public const int MaxDocumentChars = 1_900_000;

    public static string ContentSecurityPolicy(Uri? engineOrigin)
    {
        var img = engineOrigin is null ? "data:" : "data: " + Origin(engineOrigin);
        return string.Join("; ",
            "default-src 'none'",
            "img-src " + img,
            "style-src 'unsafe-inline'",
            "font-src data:",
            "script-src 'none'",
            "connect-src 'none'",
            "media-src 'none'",
            "object-src 'none'",
            "form-action 'none'",
            "frame-src 'none'",
            "base-uri 'none'");
    }

    /// <summary>The full document, or null when it would be too large for the WebView (show the text instead).</summary>
    public static string? Build(MessageBody body, Uri? engineOrigin, bool dark = false)
    {
        string inner;
        if (!string.IsNullOrEmpty(body.Html)) inner = engineOrigin is null ? body.Html! : AbsolutizeApiUrls(body.Html!, engineOrigin);
        else inner = TextAsHtml(body.Text ?? "");
        var csp = ContentSecurityPolicy(engineOrigin);
        // Mail keeps its own look on a white sheet; plain text follows the app theme.
        var plain = string.IsNullOrEmpty(body.Html);
        var page = plain && dark
            ? "html,body{background:#202020;color:#e6e6e6;}a{color:#8ab4ff;}"
            : "html,body{background:#ffffff;color:#1b1b1b;}a{color:#2f5fe8;}";
        var sb = new StringBuilder(inner.Length + 1600);
        sb.Append("<!doctype html><html><head><meta charset=\"utf-8\">");
        sb.Append("<meta http-equiv=\"Content-Security-Policy\" content=\"").Append(csp).Append("\">");
        sb.Append("<meta name=\"referrer\" content=\"no-referrer\">");
        sb.Append("<meta name=\"color-scheme\" content=\"").Append(plain && dark ? "dark" : "light").Append("\">");
        sb.Append("<style>");
        sb.Append(page);
        sb.Append("html,body{margin:0;padding:0;}");
        sb.Append("body{font-family:'Segoe UI Variable Text','Segoe UI',system-ui,sans-serif;font-size:14px;line-height:1.5;word-wrap:break-word;overflow-wrap:anywhere;padding:16px 20px;}");
        sb.Append("img{max-width:100%!important;height:auto!important;}table{max-width:100%!important;}");
        sb.Append("pre,code{white-space:pre-wrap;}blockquote{margin:0 0 0 .6em;padding-left:.8em;border-left:3px solid #d0d0d0;}");
        sb.Append(".mc-text{font:inherit;margin:0;white-space:pre-wrap;}");
        sb.Append("</style></head><body><div id=\"mc-root\">").Append(inner).Append("</div></body></html>");
        return sb.Length > MaxDocumentChars ? null : sb.ToString();
    }

    /// <summary>Plain text as escaped HTML with http(s) links made clickable.</summary>
    public static string TextAsHtml(string text)
    {
        var escaped = WebUtility.HtmlEncode(text);
        var linked = UrlInText().Replace(escaped, m => $"<a href=\"{m.Value}\">{m.Value}</a>");
        return "<pre class=\"mc-text\">" + linked + "</pre>";
    }

    /// <summary>
    /// Message HTML refers to images by signed links relative to the API ("/api/v1/proxy/image?…",
    /// "/api/v1/attachments/…?exp=…&amp;sig=…"); they need no session, so the WebView loads them from
    /// the engine once they are absolute. Bodies cached by an earlier run may carry the engine's
    /// previous port: those are pointed at the current one.
    /// </summary>
    public static string AbsolutizeApiUrls(string html, Uri engineOrigin)
    {
        var origin = Origin(engineOrigin);
        var s = SrcApi().Replace(html, m => m.Groups[1].Value + origin + "/api/");
        s = CssUrlApi().Replace(s, m => m.Groups[1].Value + origin + "/api/");
        return LoopbackApi().Replace(s, origin + "/api/");
    }

    /// <summary>
    /// Whether the reading pane may load a sub-resource: data: images, and from the engine only
    /// the image proxy and attachments. Everything else (trackers that slipped through, fonts,
    /// other local services) is refused.
    /// </summary>
    public static bool IsAllowedResource(string uri, Uri engineOrigin)
    {
        if (uri.StartsWith("data:image/", StringComparison.OrdinalIgnoreCase)) return true;
        if (!Uri.TryCreate(uri, UriKind.Absolute, out var u)) return false;
        if (!string.Equals(u.Scheme, engineOrigin.Scheme, StringComparison.OrdinalIgnoreCase)) return false;
        if (!string.Equals(u.Authority, engineOrigin.Authority, StringComparison.OrdinalIgnoreCase)) return false;
        var path = u.AbsolutePath; // normalised: "..", "%2e%2e" are resolved by Uri
        return path == "/api/v1/proxy/image" || path.StartsWith("/api/v1/attachments/", StringComparison.Ordinal);
    }

    /// <summary>A link the user clicked in a message: opened in the default browser or mail app, never in the pane.</summary>
    public static bool IsExternalLink(string uri) =>
        Uri.TryCreate(uri, UriKind.Absolute, out var u) && (u.Scheme is "http" or "https" or "mailto");

    private static string Origin(Uri u) => u.GetLeftPart(UriPartial.Authority);

    [GeneratedRegex("""((?:\ssrc|\sbackground|\sposter)\s*=\s*["'])/api/""", RegexOptions.IgnoreCase)]
    private static partial Regex SrcApi();

    [GeneratedRegex("""(url\(\s*["']?)/api/""", RegexOptions.IgnoreCase)]
    private static partial Regex CssUrlApi();

    [GeneratedRegex(@"https?://(?:127\.0\.0\.1|localhost|\[::1\]):\d+/api/", RegexOptions.IgnoreCase)]
    private static partial Regex LoopbackApi();

    [GeneratedRegex("""\bhttps?://[^\s<>"']*[^\s<>"'.,;:!?)\]]""")]
    private static partial Regex UrlInText();
}
