using System.Net;
using System.Text;
using System.Text.RegularExpressions;

namespace Postern.Core.Compose;

/// <summary>
/// Cleans HTML pasted into the composer (from a web page, Word, another mail) down to basic
/// formatting: paragraphs, line breaks, bold/italic/underline/strike, lists, quotes, headings,
/// links, simple tables and pictures from the web. Scripts, styles, frames, forms, comments,
/// classes, inline styles and every event handler go; links keep only web, mail and phone
/// addresses. Embedded (data:) pictures are taken out by <see cref="TakeDataImages"/> and uploaded.
/// </summary>
public static partial class PasteSanitizer
{
    /// <summary>Tags kept (without their attributes, except the ones in <see cref="Attributes"/>).</summary>
    private static readonly HashSet<string> Allowed =
    [
        "p", "br", "div", "span", "b", "strong", "i", "em", "u", "s", "strike", "del", "sub", "sup",
        "ul", "ol", "li", "blockquote", "pre", "code", "h1", "h2", "h3", "h4", "h5", "h6", "hr",
        "a", "img", "table", "thead", "tbody", "tfoot", "tr", "td", "th",
    ];

    /// <summary>Elements dropped together with everything inside them.</summary>
    private static readonly HashSet<string> DropWithContent =
    [
        "script", "style", "head", "title", "iframe", "frame", "frameset", "object", "embed", "applet",
        "template", "noscript", "svg", "math", "xml", "form", "button", "select", "textarea", "input",
        "canvas", "audio", "video", "meta", "link", "base",
    ];

    private static readonly Dictionary<string, string[]> Attributes = new()
    {
        ["a"] = ["href"],
        ["img"] = ["src", "alt", "width", "height"],
        ["td"] = ["colspan", "rowspan"],
        ["th"] = ["colspan", "rowspan"],
        ["ol"] = ["start"],
    };

    private static readonly HashSet<string> Void = ["br", "hr", "img"];

    [GeneratedRegex(@"<!--[\s\S]*?(-->|$)|<!\[CDATA\[[\s\S]*?\]\]>|<![^>]*>|<\?[^>]*>")] private static partial Regex Comments();
    [GeneratedRegex(@"<(/?)([a-zA-Z][a-zA-Z0-9:_-]*)((?:[^>""']|""[^""]*""|'[^']*')*)>")] private static partial Regex Tag();
    [GeneratedRegex(@"([a-zA-Z_:][-a-zA-Z0-9_:.]*)(?:\s*=\s*(?:""([^""]*)""|'([^']*)'|([^\s""'>]+)))?")] private static partial Regex Attr();
    [GeneratedRegex(@"^\d{1,4}$")] private static partial Regex Number();

    public static string Sanitize(string? html)
    {
        if (string.IsNullOrEmpty(html)) return "";
        var s = Comments().Replace(html, "");
        var o = new StringBuilder(s.Length);
        var pos = 0;
        string? skipping = null; // inside an element dropped with its content
        var skipDepth = 0;
        foreach (Match m in Tag().Matches(s))
        {
            if (skipping is null) AppendText(o, s[pos..m.Index]);
            pos = m.Index + m.Length;
            var closing = m.Groups[1].Value == "/";
            var name = m.Groups[2].Value.ToLowerInvariant();
            if (name.Contains(':')) name = ""; // Office namespaces (o:p, v:shape): the tag goes, its text stays
            if (skipping is not null)
            {
                if (name == skipping)
                {
                    if (closing) skipDepth--;
                    else if (!m.Value.EndsWith("/>", StringComparison.Ordinal)) skipDepth++;
                    if (skipDepth == 0) skipping = null;
                }
                continue;
            }
            if (DropWithContent.Contains(name))
            {
                if (!closing && !m.Value.EndsWith("/>", StringComparison.Ordinal) && name is not ("meta" or "link" or "base" or "input"))
                {
                    skipping = name;
                    skipDepth = 1;
                }
                continue;
            }
            if (!Allowed.Contains(name)) continue;
            if (closing)
            {
                if (!Void.Contains(name)) o.Append("</").Append(name).Append('>');
                continue;
            }
            var attrs = new StringBuilder();
            var kept = Attributes.TryGetValue(name, out var keep) ? AppendAttributes(attrs, m.Groups[3].Value, keep) : [];
            if (name == "img" && !kept.Contains("src")) continue; // a picture from nowhere (file:, cid: of another mail)
            o.Append('<').Append(name).Append(attrs).Append('>');
        }
        if (skipping is null) AppendText(o, s[pos..]);
        return o.ToString().Trim();
    }

    private static void AppendText(StringBuilder o, string text)
    {
        // Text between tags is already HTML; a stray "<" that starts no tag is made harmless.
        o.Append(text.Replace("<", "&lt;", StringComparison.Ordinal));
    }

    private static HashSet<string> AppendAttributes(StringBuilder o, string raw, string[] keep)
    {
        var seen = new HashSet<string>();
        var kept = new HashSet<string>();
        foreach (Match a in Attr().Matches(raw))
        {
            var name = a.Groups[1].Value.ToLowerInvariant();
            if (!keep.Contains(name) || !seen.Add(name)) continue;
            var value = WebUtility.HtmlDecode(a.Groups[2].Success ? a.Groups[2].Value : a.Groups[3].Success ? a.Groups[3].Value : a.Groups[4].Value).Trim();
            switch (name)
            {
                case "href":
                    if (!IsSafeLink(value)) continue;
                    break;
                case "src":
                    if (!IsSafeImage(value)) continue;
                    break;
                case "width" or "height" or "colspan" or "rowspan" or "start":
                    if (!Number().IsMatch(value)) continue;
                    break;
            }
            o.Append(' ').Append(name).Append("=\"").Append(WebUtility.HtmlEncode(value)).Append('"');
            kept.Add(name);
        }
        return kept;
    }

    [GeneratedRegex(@"<img\b[^>]*?\ssrc=""(data:[^""]*)""[^>]*>", RegexOptions.IgnoreCase)] private static partial Regex DataImg();
    [GeneratedRegex(@"^data:(image/(?:png|jpeg|gif|webp|bmp));base64,([A-Za-z0-9+/=\s]+)$", RegexOptions.IgnoreCase)] private static partial Regex DataUrl();

    /// <summary>
    /// Takes embedded (data:) pictures out of cleaned HTML. Each one is pointed at
    /// <paramref name="urlPrefix"/> + a new id and added to <paramref name="into"/>, to be uploaded
    /// inline (cid:) like a picture dropped in. Kept as data: they would bloat the draft toward its
    /// size limit and other apps drop them. Pictures of other types, unreadable ones, and ones
    /// larger than <paramref name="maxBytes"/> are left out.
    /// </summary>
    public static string TakeDataImages(string html, string urlPrefix, List<PastedPicture> into, long maxBytes)
    {
        return DataImg().Replace(html, m =>
        {
            var d = DataUrl().Match(WebUtility.HtmlDecode(m.Groups[1].Value));
            if (!d.Success) return "";
            byte[] data;
            try { data = Convert.FromBase64String(d.Groups[2].Value.Replace(" ", "", StringComparison.Ordinal).Replace("\n", "", StringComparison.Ordinal).Replace("\r", "", StringComparison.Ordinal)); }
            catch (FormatException) { return ""; }
            if (data.Length == 0 || data.Length > maxBytes) return "";
            var id = "paste-" + Guid.NewGuid().ToString("N");
            var type = d.Groups[1].Value.ToLowerInvariant();
            into.Add(new PastedPicture(id, type, data));
            var g = m.Groups[1];
            return m.Value[..(g.Index - m.Index)] + urlPrefix + id + m.Value[(g.Index - m.Index + g.Length)..];
        });
    }

    /// <summary>Links a message may carry: web, mail and phone addresses.</summary>
    public static bool IsSafeLink(string href)
    {
        var v = href.Trim();
        return v.StartsWith("http://", StringComparison.OrdinalIgnoreCase) || v.StartsWith("https://", StringComparison.OrdinalIgnoreCase)
            || v.StartsWith("mailto:", StringComparison.OrdinalIgnoreCase) || v.StartsWith("tel:", StringComparison.OrdinalIgnoreCase);
    }

    /// <summary>Pictures from the web, pasted ones inline (data:image/…, never data:text/html), or a signature picture (/api/v1/uploads/upl_…).</summary>
    public static bool IsSafeImage(string src)
    {
        var v = src.Trim();
        return SignaturePictures.IsUploadSrc(v) || v.StartsWith("https://", StringComparison.OrdinalIgnoreCase) || v.StartsWith("http://", StringComparison.OrdinalIgnoreCase)
            || (v.StartsWith("data:image/", StringComparison.OrdinalIgnoreCase) && !v.StartsWith("data:image/svg", StringComparison.OrdinalIgnoreCase));
    }
}

/// <summary>An embedded picture taken out of pasted HTML (<see cref="PasteSanitizer.TakeDataImages"/>): its temporary id, type and bytes.</summary>
public sealed record PastedPicture(string Id, string ContentType, byte[] Data)
{
    /// <summary>A file name for the upload ("picture.png").</summary>
    public string FileName => "picture." + ContentType switch { "image/jpeg" => "jpg", var t => t["image/".Length..] };
}
