using System.Security.Cryptography;
using System.Text.Json;
using System.Text.Json.Nodes;
using System.Text.RegularExpressions;
using Postern.Core.Json;
using Postern.Core.Models;

namespace Postern.Core.Compose;

/// <summary>
/// Several signatures per address (protocol: Identity.signatures, signatureFor): one is used for
/// new mail, one for replies and forwards (either may be none), and replies put the signature
/// above or below the quoted text. An older Hub has no <c>signatures</c>: its one signature is
/// used for everything, above the quote.
/// </summary>
public static partial class IdentitySignatures
{
    public const int Max = 20;
    public const string Above = "above";
    public const string Below = "below";

    [GeneratedRegex("^[a-z0-9_]{1,40}$")] private static partial Regex IdPattern();

    public static bool IsValidId(string? id) => id is not null && IdPattern().IsMatch(id);

    /// <summary>A new signature id: "sig_" and 12 random letters and digits.</summary>
    public static string NewId()
    {
        const string alphabet = "abcdefghijklmnopqrstuvwxyz0123456789";
        Span<char> c = stackalloc char[12];
        for (var i = 0; i < c.Length; i++) c[i] = alphabet[RandomNumberGenerator.GetInt32(alphabet.Length)];
        return "sig_" + new string(c);
    }

    /// <summary>The Hub knows several signatures per address.</summary>
    public static bool HasList(Identity identity) => identity.Signatures is not null;

    /// <summary>The signature HTML for new mail (<paramref name="replyMode"/> null) or for a reply or forward ("" = none).</summary>
    public static string SignatureFor(Identity identity, string? replyMode)
    {
        if (string.IsNullOrEmpty(replyMode)) return identity.SignatureHtml;
        // An older Hub without separate signatures: the one signature is used for replies too.
        return identity.Signatures is null ? identity.SignatureHtml : identity.SignatureReplyHtml ?? "";
    }

    /// <summary>In a reply or forward from this address, the signature goes below the quoted text.</summary>
    public static bool PlacesBelow(Identity identity, string? replyMode) =>
        !string.IsNullOrEmpty(replyMode) && identity.SignaturePlacement == Below;

    /// <summary>Decodes an identity as the API sends it.</summary>
    public static Identity? Parse(JsonNode? node)
    {
        if (node is not JsonObject o) return null;
        try
        {
            return o.Deserialize(PosternJsonContext.Default.Identity);
        }
        catch (JsonException)
        {
            return null;
        }
    }

    /// <summary>
    /// PATCH /identities/{id} for a new list: the list itself, and the new-mail and reply choices
    /// (kept when they still name a signature of the list, else none: the Hub refuses others).
    /// </summary>
    public static JsonObject ListPatch(IReadOnlyList<Signature> signatures, string? newId, string? replyId)
    {
        if (signatures.Count > Max) throw new ArgumentException($"At most {Max} signatures.", nameof(signatures));
        var ids = signatures.Select(s => s.Id).ToHashSet();
        return new JsonObject
        {
            ["signatures"] = new JsonArray(signatures.Select(s => (JsonNode)new JsonObject { ["id"] = s.Id, ["name"] = s.Name, ["html"] = s.Html }).ToArray()),
            ["signatureNewId"] = newId is { Length: > 0 } && ids.Contains(newId) ? newId : "",
            ["signatureReplyId"] = replyId is { Length: > 0 } && ids.Contains(replyId) ? replyId : "",
        };
    }

    /// <summary>A name for a new signature that isn't taken: "{base}", then "{base} 2", "{base} 3"…</summary>
    public static string FreeName(IEnumerable<string> taken, string baseName)
    {
        var set = taken.Select(n => n.Trim()).ToHashSet(StringComparer.CurrentCultureIgnoreCase);
        if (!set.Contains(baseName)) return baseName;
        for (var i = 2; ; i++)
            if (!set.Contains($"{baseName} {i}")) return $"{baseName} {i}";
    }
}
