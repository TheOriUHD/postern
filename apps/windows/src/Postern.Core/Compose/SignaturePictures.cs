using System.Net;
using System.Text.RegularExpressions;
using Postern.Core.Models;

namespace Postern.Core.Compose;

/// <summary>What a signature picture is: a logo or photo, or a drawn or scanned signature.</summary>
public enum SignaturePictureKind
{
    Picture,
    Handwriting,
}

/// <summary>
/// Pictures in signatures (Hub: compose/uploads.go storeSignatureImage). A picture is uploaded
/// with POST /api/v1/uploads (signature=picture|handwriting) and kept in the signature as
/// <c>&lt;p&gt;&lt;img src="/api/v1/uploads/upl_…" width height alt&gt;&lt;/p&gt;</c>; the Hub's sanitizer keeps
/// exactly that src form, and sending turns it into an inline cid: part. The picture itself is
/// served only to its owner, so editors show it from a display address of their own (a WebView2
/// resource handler that loads it through the authenticated API) and map it back on save.
/// </summary>
public static partial class SignaturePictures
{
    public const string UploadPath = "/api/v1/uploads/";
    public const string HandwritingAlt = "Handwritten signature";

    /// <summary>The Hub stores PNG, JPEG and GIF only; anything else is turned into PNG on this device first.</summary>
    public static readonly IReadOnlyList<string> PickerTypes = [".png", ".jpg", ".jpeg", ".gif", ".bmp", ".webp", ".heic", ".heif", ".tif", ".tiff", ".ico", ".jxr"];

    [GeneratedRegex(@"^/api/v1/uploads/(upl_[0-9a-z]+)$")] private static partial Regex UploadSrc();
    [GeneratedRegex(@"(<img\b[^>]*?\ssrc\s*=\s*"")([^""]*)("")", RegexOptions.IgnoreCase)] private static partial Regex ImgSrc();

    /// <summary>The form value of the "signature" field.</summary>
    public static string FormValue(SignaturePictureKind kind) => kind == SignaturePictureKind.Handwriting ? "handwriting" : "picture";

    /// <summary>The upload id when <paramref name="src"/> is a signature picture's address (/api/v1/uploads/upl_…), else null.</summary>
    public static string? UploadIdOf(string? src) => src is not null && UploadSrc().Match(src.Trim()) is { Success: true } m ? m.Groups[1].Value : null;

    public static bool IsUploadSrc(string? src) => UploadIdOf(src) is not null;

    /// <summary>The ids of the signature pictures in <paramref name="html"/>, each once, in order.</summary>
    public static IReadOnlyList<string> UploadIds(string? html)
    {
        if (string.IsNullOrEmpty(html)) return [];
        var ids = new List<string>();
        foreach (Match m in ImgSrc().Matches(html))
            if (UploadIdOf(WebUtility.HtmlDecode(m.Groups[2].Value)) is { } id && !ids.Contains(id)) ids.Add(id);
        return ids;
    }

    /// <summary>Alt text: "Handwritten signature", or the picture's file name without its extension.</summary>
    public static string AltText(SignaturePictureKind kind, string? fileName, string handwriting = HandwritingAlt)
    {
        if (kind == SignaturePictureKind.Handwriting) return handwriting;
        var name = Path.GetFileNameWithoutExtension((fileName ?? "").Replace('\\', '/').Split('/')[^1]).Trim();
        return name.Length > 0 ? name : "Picture";
    }

    /// <summary>The paragraph that goes into the signature HTML for an uploaded picture.</summary>
    public static string ImgTag(UploadResult upload, string alt)
    {
        var size = "";
        if (upload.Width > 0) size += $" width=\"{upload.Width}\"";
        if (upload.Height > 0) size += $" height=\"{upload.Height}\"";
        return $"<p><img src=\"{UploadPath}{WebUtility.HtmlEncode(upload.Id)}\"{size} alt=\"{WebUtility.HtmlEncode(alt)}\"></p>";
    }

    /// <summary>Signature picture addresses → <paramref name="displayHost"/> + id, for an editor that loads them itself.</summary>
    public static string ToDisplay(string html, string displayHost) =>
        string.IsNullOrEmpty(html) ? html : ImgSrc().Replace(html, m =>
            UploadIdOf(WebUtility.HtmlDecode(m.Groups[2].Value)) is { } id ? m.Groups[1].Value + displayHost + id + m.Groups[3].Value : m.Value);

    /// <summary>Back from <see cref="ToDisplay"/>: <paramref name="displayHost"/> + upl_… → /api/v1/uploads/upl_….</summary>
    public static string FromDisplay(string html, string displayHost) =>
        string.IsNullOrEmpty(html) ? html : ImgSrc().Replace(html, m =>
        {
            var src = WebUtility.HtmlDecode(m.Groups[2].Value);
            if (!src.StartsWith(displayHost, StringComparison.Ordinal)) return m.Value;
            var path = UploadPath + src[displayHost.Length..];
            return IsUploadSrc(path) ? m.Groups[1].Value + path + m.Groups[3].Value : m.Value;
        });

    /// <summary>The upload id behind a display address, or null.</summary>
    public static string? IdOfDisplay(string uri, string displayHost) =>
        uri.StartsWith(displayHost, StringComparison.Ordinal) ? UploadIdOf(UploadPath + uri[displayHost.Length..]) : null;

    /// <summary>The content type the Hub takes as it is (PNG, JPEG, GIF), from the file name; null means "convert to PNG first".</summary>
    public static string? HubContentType(string fileName) => Path.GetExtension(fileName).ToLowerInvariant() switch
    {
        ".png" => "image/png",
        ".jpg" or ".jpeg" or ".jpe" or ".jfif" => "image/jpeg",
        ".gif" => "image/gif",
        _ => null,
    };

    /// <summary>The picture type from its first bytes (PNG, JPEG, GIF, WebP, BMP), or null.</summary>
    public static string? SniffContentType(ReadOnlySpan<byte> data)
    {
        if (data.Length >= 8 && data[..8].SequenceEqual(new byte[] { 0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A })) return "image/png";
        if (data.Length >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF) return "image/jpeg";
        if (data.Length >= 6 && data[0] == 'G' && data[1] == 'I' && data[2] == 'F' && data[3] == '8') return "image/gif";
        if (data.Length >= 12 && data[0] == 'R' && data[1] == 'I' && data[2] == 'F' && data[3] == 'F' && data[8] == 'W' && data[9] == 'E' && data[10] == 'B' && data[11] == 'P') return "image/webp";
        if (data.Length >= 2 && data[0] == 'B' && data[1] == 'M') return "image/bmp";
        return null;
    }

    /// <summary>The file name sent for a picture converted to PNG.</summary>
    public static string PngName(string fileName)
    {
        var name = Path.GetFileNameWithoutExtension(fileName);
        return (name.Length > 0 ? name : "picture") + ".png";
    }
}
