using System.Net;
using System.Text;
using System.Text.RegularExpressions;
using Postern.Core.Models;
using Postern.Core.Localization;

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

    /// <summary>
    /// Quoted history folds behind a "…" toggle, like the web's MailBody: the Gmail and Apple Mail
    /// markers (and our own data-quote) are hidden until the toggle is pressed. Scripts are off in
    /// the reader, so this is a checkbox and CSS only. A quote that is the first thing in its parent
    /// (a forward without a note) stays shown, as on the web.
    /// </summary>
    private const string QuoteFold = "#mc-root :is([data-quote],.gmail_quote,blockquote[type=cite]):not(:first-child)";
    private const string QuoteFoldCss =
        "#mc-q{position:absolute;opacity:0;pointer-events:none;width:0;height:0;margin:0;}" +
        "#mc-q:not(:checked)~" + QuoteFold + "{display:none!important;}" +
        ".mc-qt{display:none;cursor:pointer;user-select:none;margin:4px 0 0;padding:0 8px 2px;border-radius:4px;background:#ececec;color:#444;font-size:13px;line-height:16px;letter-spacing:1px;}" +
        ".mc-qt:hover{background:#dedede;}" +
        "body:has(" + QuoteFold + ") .mc-qt{display:inline-block;}" +
        "#mc-q:checked~.mc-qt{background:#dbe4ff;}";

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
        if (!plain) sb.Append(QuoteFoldCss);
        sb.Append("</style></head><body>");
        if (!plain) sb.Append("<input type=\"checkbox\" id=\"mc-q\" aria-hidden=\"true\">");
        sb.Append("<div id=\"mc-root\">").Append(inner).Append("</div>");
        if (!plain) sb.Append("<label for=\"mc-q\" class=\"mc-qt\" title=\"" + WebUtility.HtmlEncode(Loc.Get("Doc_ShowQuoted")) + "\" aria-label=\"" + WebUtility.HtmlEncode(Loc.Get("Doc_ShowQuoted")) + "\">&#8230;</label>");
        sb.Append("</body></html>");
        return sb.Length > MaxDocumentChars ? null : sb.ToString();
    }

    /// <summary>One message of a conversation document: its header lines and its body (null: not loaded).</summary>
    public sealed record ConversationPart(string From, string? To, string? Cc, string Date, MessageBody? Body, IReadOnlyList<string> Attachments);

    /// <summary>
    /// The whole conversation in one document, for the conversation window and printing: the
    /// subject, then per message a clean header (from, to, cc, date, attachments) and its body on
    /// a white sheet. Same CSP and rules as <see cref="Build"/>. Null when too large; bodies that
    /// would not fit are shown as their plain text first.
    /// </summary>
    /// <summary>The page's own rules a message body needs inside its shadow root.</summary>
    private const string SheetCss = ":host{display:block;} a{color:#2f5fe8;} img{max-width:100%!important;height:auto!important;} table{max-width:100%!important;}"
        + " pre,code{white-space:pre-wrap;} blockquote{margin:0 0 0 .6em;padding-left:.8em;border-left:3px solid #d0d0d0;}"
        + " .mc-text{font:inherit;margin:0;white-space:pre-wrap;} .mc-missing{color:#6b6b6b;font-style:italic;}";

    public static string? BuildConversation(string subject, IReadOnlyList<ConversationPart> parts, Uri? engineOrigin, bool dark = false)
    {
        string Inner(MessageBody? b, bool textOnly)
        {
            if (b is null) return "<p class=\"mc-missing\">" + E(Loc.Get("Doc_MissingBody")).Replace("&#39;", "'") + "</p>";
            if (!textOnly && !string.IsNullOrEmpty(b.Html)) return engineOrigin is null ? b.Html! : AbsolutizeApiUrls(b.Html!, engineOrigin);
            return TextAsHtml(b.Text ?? "");
        }
        static string E(string s) => WebUtility.HtmlEncode(s);
        string Doc(bool textOnly)
        {
            var sb = new StringBuilder(4096);
            sb.Append("<!doctype html><html><head><meta charset=\"utf-8\">");
            sb.Append("<meta http-equiv=\"Content-Security-Policy\" content=\"").Append(ContentSecurityPolicy(engineOrigin)).Append("\">");
            sb.Append("<meta name=\"referrer\" content=\"no-referrer\">");
            sb.Append("<meta name=\"color-scheme\" content=\"").Append(dark ? "dark" : "light").Append("\">");
            sb.Append("<title>").Append(E(subject)).Append("</title><style>");
            sb.Append(dark
                ? "html,body{background:#202020;color:#e6e6e6;} .mc-head{color:#c8c8c8;} .mc-head b{color:#ffffff;} .mc-sep{border-color:#3a3a3a;}"
                : "html,body{background:#f7f7f7;color:#1b1b1b;} .mc-head{color:#5c5c5c;} .mc-head b{color:#1b1b1b;} .mc-sep{border-color:#e3e3e3;}");
            sb.Append("html,body{margin:0;padding:0;}");
            sb.Append("body{font-family:'Segoe UI Variable Text','Segoe UI',system-ui,sans-serif;font-size:14px;line-height:1.5;word-wrap:break-word;overflow-wrap:anywhere;padding:20px 24px 32px;}");
            sb.Append("h1.mc-subject{font-family:'Segoe UI Variable Display','Segoe UI',sans-serif;font-size:22px;font-weight:600;margin:0 0 16px;}");
            sb.Append(".mc-msg{margin:0 0 18px;}");
            sb.Append(".mc-head{font-size:13px;line-height:1.45;margin:0 0 8px;} .mc-head b{font-size:14px;font-weight:600;} .mc-date{float:right;margin-left:12px;}");
            sb.Append(".mc-sheet{background:#ffffff;color:#1b1b1b;border-radius:8px;padding:16px 20px;box-shadow:0 0 0 1px rgba(0,0,0,.08);}");
            sb.Append(".mc-sheet a{color:#2f5fe8;} .mc-att{margin-top:4px;} .mc-missing{color:#6b6b6b;font-style:italic;}");
            sb.Append("img{max-width:100%!important;height:auto!important;}table{max-width:100%!important;}");
            sb.Append("pre,code{white-space:pre-wrap;}blockquote{margin:0 0 0 .6em;padding-left:.8em;border-left:3px solid #d0d0d0;}");
            sb.Append(".mc-text{font:inherit;margin:0;white-space:pre-wrap;}");
            sb.Append("@media print{html,body{background:#fff!important;color:#000!important;padding:0;} .mc-head,.mc-head b{color:#000!important;}");
            sb.Append(" .mc-sheet{box-shadow:none;border-radius:0;padding:8px 0 0;border-top:1px solid #999;} .mc-msg{margin-bottom:24px;}}");
            sb.Append("</style></head><body><h1 class=\"mc-subject\">").Append(E(string.IsNullOrWhiteSpace(subject) ? Loc.Get("Doc_NoSubject") : subject)).Append("</h1>");
            foreach (var p in parts)
            {
                sb.Append("<section class=\"mc-msg\"><div class=\"mc-head\"><span class=\"mc-date\">").Append(E(p.Date)).Append("</span>");
                sb.Append("<b>").Append(E(p.From)).Append("</b>");
                if (!string.IsNullOrEmpty(p.To)) sb.Append("<br>").Append(E(Loc.Get("Doc_To"))).Append(' ').Append(E(p.To));
                if (!string.IsNullOrEmpty(p.Cc)) sb.Append("<br>").Append(E(Loc.Get("Doc_Cc"))).Append(' ').Append(E(p.Cc));
                if (p.Attachments.Count > 0) sb.Append("<div class=\"mc-att\">").Append(E(Loc.Get("Doc_Attachments"))).Append(' ').Append(E(string.Join(", ", p.Attachments))).Append("</div>");
                // Each message in its own shadow root: one mail's <style> can't restyle the others or the headers.
                sb.Append("</div><div class=\"mc-sheet\"><template shadowrootmode=\"open\"><style>").Append(SheetCss).Append("</style>")
                    .Append(Inner(p.Body, textOnly)).Append("</template></div></section>");
            }
            sb.Append("</body></html>");
            return sb.ToString();
        }
        var doc = Doc(false);
        if (doc.Length <= MaxDocumentChars) return doc;
        doc = Doc(true);
        return doc.Length <= MaxDocumentChars ? doc : null;
    }

    /// <summary>Plain text as escaped HTML with http(s) links made clickable.</summary>
    public static string TextAsHtml(string text)
    {
        var escaped = WebUtility.HtmlEncode(text);
        var linked = UrlInText().Replace(escaped, m => $"<a href=\"{m.Value}\">{m.Value}</a>");
        return "<pre class=\"mc-text\" dir=\"auto\">" + linked + "</pre>";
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
