using System.Net;
using System.Text.RegularExpressions;

namespace Postern.Core.Compose;

/// <summary>
/// Cleans HTML pasted into the composer (from a web page, Word, another mail) into the compose
/// subset (<see cref="ComposeHtml"/>, docs/dev/COMPOSE-HTML.md): paragraphs, headings, lists,
/// quotes, code, tables, marks, fonts, colours, links and pictures, in their one canonical form.
/// Scripts, styles, frames, forms, comments, classes and every event handler go; links keep only
/// web, mail and phone addresses; pictures only web and embedded (data:) ones, which
/// <see cref="TakeDataImages"/> takes out to be uploaded.
/// </summary>
public static partial class PasteSanitizer
{
    public static string Sanitize(string? html) => ComposeHtml.Normalize(html, ComposeHtml.Pictures.Paste);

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
    public static bool IsSafeLink(string href) => ComposeHtml.IsSafeLink(href);

    /// <summary>Pictures from the web, pasted ones inline (data:image/…, never data:text/html), or a signature picture (/api/v1/uploads/upl_…).</summary>
    public static bool IsSafeImage(string src) => SignaturePictures.IsUploadSrc(src.Trim()) || ComposeHtml.IsSafeImage(src, ComposeHtml.Pictures.Paste);
}

/// <summary>An embedded picture taken out of pasted HTML (<see cref="PasteSanitizer.TakeDataImages"/>): its temporary id, type and bytes.</summary>
public sealed record PastedPicture(string Id, string ContentType, byte[] Data)
{
    /// <summary>A file name for the upload ("picture.png").</summary>
    public string FileName => "picture." + ContentType switch { "image/jpeg" => "jpg", var t => t["image/".Length..] };
}
