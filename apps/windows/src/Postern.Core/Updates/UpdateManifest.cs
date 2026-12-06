using System.Text.Json;

namespace Postern.Core.Updates;

/// <summary>
/// One package in the manifest: its path below the channel folder, size, sha512 and signature (both
/// base64). <see cref="Sig"/> is empty when the entry has none: such a package is refused when it is offered.
/// </summary>
public sealed record UpdateFile(string File, long Size, string Sha512, string Sig)
{
    /// <summary>The file name without folders: what the signature covers and what the download is saved as.</summary>
    public string Name => File[(File.LastIndexOf('/') + 1)..];
}

/// <summary>
/// &lt;channel&gt;/latest.json (docs/dev/UPDATES.md): schema 1, the version, its date and notes, and the
/// packages per target ("windows-x64-setup", …). Unknown fields and targets are ignored; a target
/// whose entry is incomplete or unsafe (absolute path, "..", no size or sha512) is left out, as if it
/// weren't there.
/// </summary>
public sealed record UpdateManifest(SemVersion Version, DateTimeOffset? Date, string? Notes, IReadOnlyDictionary<string, UpdateFile> Files)
{
    public const int Schema = 1;

    public static UpdateManifest Parse(string json)
    {
        JsonDocument doc;
        try
        {
            doc = JsonDocument.Parse(json);
        }
        catch (JsonException e)
        {
            throw new UpdateException("The update information couldn't be read.", e.Message);
        }
        using (doc)
        {
            var root = doc.RootElement;
            if (root.ValueKind != JsonValueKind.Object) throw new UpdateException("The update information couldn't be read.", "not an object");
            if (!root.TryGetProperty("schema", out var schema) || schema.ValueKind != JsonValueKind.Number || !schema.TryGetInt32(out var s))
                throw new UpdateException("The update information couldn't be read.", "no schema");
            if (s != Schema) throw new UpdateException("This version of Postern can't read the new update information. Download Postern again from the website.", $"schema {s}");
            if (Str(root, "version") is not { } vs || !SemVersion.TryParse(vs, out var version))
                throw new UpdateException("The update information couldn't be read.", "no valid version");
            DateTimeOffset? date = Str(root, "date") is { } ds && DateTimeOffset.TryParse(ds, System.Globalization.CultureInfo.InvariantCulture, System.Globalization.DateTimeStyles.AssumeUniversal, out var d) ? d : null;
            var files = new Dictionary<string, UpdateFile>(StringComparer.Ordinal);
            if (root.TryGetProperty("files", out var fs) && fs.ValueKind == JsonValueKind.Object)
            {
                foreach (var p in fs.EnumerateObject())
                {
                    if (p.Value.ValueKind != JsonValueKind.Object) continue;
                    var e = p.Value;
                    if (Str(e, "file") is not { } file || !SafePath(file)) continue;
                    if (!e.TryGetProperty("size", out var size) || size.ValueKind != JsonValueKind.Number || !size.TryGetInt64(out var n) || n <= 0) continue;
                    if (Str(e, "sha512") is not { } sha || !IsBase64(sha, 64)) continue;
                    // A missing or malformed signature is kept as "" so the check can say why it refuses.
                    var sig = Str(e, "sig") is { } sg && IsBase64(sg, 64) ? sg.Trim() : "";
                    files[p.Name] = new UpdateFile(file, n, sha.Trim(), sig);
                }
            }
            return new UpdateManifest(version, date, Str(root, "notes"), files);
        }
    }

    private static string? Str(JsonElement e, string name) =>
        e.TryGetProperty(name, out var v) && v.ValueKind == JsonValueKind.String && v.GetString() is { Length: > 0 } s ? s : null;

    /// <summary>A relative path of plain segments: no "..", no backslash, no drive, nothing absolute, a file name we can save.</summary>
    internal static bool SafePath(string file)
    {
        if (file.StartsWith('/') || file.Contains('\\') || file.Contains(':') || file.Length > 300) return false;
        foreach (var seg in file.Split('/'))
        {
            if (seg.Length == 0 || seg == "." || seg == "..") return false;
            foreach (var c in seg)
                if (!(char.IsAsciiLetterOrDigit(c) || c is '.' or '-' or '_' or '+')) return false;
        }
        return true;
    }

    private static bool IsBase64(string s, int bytes)
    {
        var buf = new byte[bytes + 3];
        return Convert.TryFromBase64String(s.Trim(), buf, out var n) && n == bytes;
    }
}

/// <summary>An update step that failed: <see cref="Exception.Message"/> is for people, <see cref="Detail"/> for the log.</summary>
public sealed class UpdateException(string message, string? detail = null, Exception? inner = null) : Exception(message, inner)
{
    public string? Detail { get; } = detail;
}
