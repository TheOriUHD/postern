using System.Net;
using System.Text.Json.Nodes;
using Postern.Core.Localization;
using Postern.Core.Models;

namespace Postern.Core.Compose;

/// <summary>One entry of a person's signature library (protocol LibrarySignature, capability "signatureLibrary").</summary>
public sealed record LibrarySignature(string Id, string Name, string Html, int SortOrder = 0);

/// <summary>What one address uses a signature for.</summary>
public sealed record SignatureUses(bool New, bool Reply)
{
    public bool Any => New || Reply;
}

/// <summary>A new signature's plain starting point.</summary>
public enum SignatureStart { Closing, Company, Handwritten, Empty }

/// <summary>
/// One signature library per person, shared by their addresses: editing an entry changes it
/// everywhere it is used; an address only says which entry new mail gets and which replies get.
/// </summary>
public static class SignatureLibrary
{
    /// <summary>GET /api/v1/signatures, in its order.</summary>
    public static List<LibrarySignature> Parse(JsonNode? answer) =>
        (answer?["signatures"] as JsonArray ?? []).OfType<JsonObject>()
            .Select(o => new LibrarySignature((string?)o["id"] ?? "", (string?)o["name"] ?? "", (string?)o["html"] ?? "",
                o["sortOrder"] is JsonValue v && v.TryGetValue<int>(out var n) ? n : 0))
            .Where(s => s.Id.Length > 0)
            .OrderBy(s => s.SortOrder)
            .ToList();

    public static SignatureUses Uses(Identity identity, string id) => new(identity.SignatureNewId == id, identity.SignatureReplyId == id);

    /// <summary>The addresses that use a signature.</summary>
    public static List<Identity> Users(IEnumerable<Identity> identities, string id) => identities.Where(i => Uses(i, id).Any).ToList();

    /// <summary>"a@x.com · b@y.com (replies and forwards)", or that no address uses it.</summary>
    public static string UsedByText(IEnumerable<Identity> identities, string id)
    {
        var parts = Users(identities, id).Select(i =>
        {
            var u = Uses(i, id);
            return u is { New: true, Reply: true } ? i.Email : Loc.Format(u.New ? "Signatures_UsedNew" : "Signatures_UsedReply", i.Email);
        }).ToList();
        return parts.Count == 0 ? Loc.Get("Signatures_NotUsed") : string.Join(" · ", parts);
    }

    /// <summary>What deleting it does, in words.</summary>
    public static string DeleteBody(IEnumerable<Identity> identities, string id)
    {
        var users = Users(identities, id).Select(i => i.Email).ToList();
        return users.Count switch
        {
            0 => Loc.Get("Signatures_DeleteUnused"),
            1 => Loc.Format("Signatures_DeleteOne", users[0]),
            _ => Loc.Format("Signatures_DeleteMany", string.Join(", ", users)),
        };
    }

    /// <summary>A sender's choices in the compose window: the whole library, the assigned one first.</summary>
    public static List<LibrarySignature> Choices(IReadOnlyList<LibrarySignature> library, Identity? identity, bool reply)
    {
        var first = reply ? identity?.SignatureReplyId : identity?.SignatureNewId;
        return [.. library.Where(s => s.Id == first), .. library.Where(s => s.Id != first)];
    }

    /// <summary>The PATCH for one address after "Used by" changed; null when nothing does.</summary>
    public static JsonObject? AssignmentPatch(Identity identity, string id, SignatureUses want)
    {
        var has = Uses(identity, id);
        var patch = new JsonObject();
        if (want.New != has.New) patch["signatureNewId"] = want.New ? id : "";
        if (want.Reply != has.Reply) patch["signatureReplyId"] = want.Reply ? id : "";
        return patch.Count == 0 ? null : patch;
    }

    /// <summary>The new signature's name.</summary>
    public static string StartName(SignatureStart start) => Loc.Get(start switch
    {
        SignatureStart.Company => "Signatures_Company",
        SignatureStart.Handwritten => "Signatures_Handwritten",
        _ => "Identities_SignatureDefaultName",
    });

    /// <summary>The starting point's label in the "New signature" menu.</summary>
    public static string StartLabel(SignatureStart start) => Loc.Get(start switch
    {
        SignatureStart.Closing => "Signatures_Closing",
        SignatureStart.Company => "Signatures_Company",
        SignatureStart.Handwritten => "Signatures_Handwritten",
        _ => "Signatures_Empty",
    });

    /// <summary>Plain, ordinary text to change; nothing fills itself in.</summary>
    public static string StartHtml(SignatureStart start, string userName)
    {
        static string E(string s) => WebUtility.HtmlEncode(s);
        var me = E(userName.Trim().Length > 0 ? userName.Trim() : Loc.Get("Signatures_YourName"));
        return start switch
        {
            SignatureStart.Closing => $"<p>{E(Loc.Get("Signatures_Regards"))}<br>{me}</p>",
            SignatureStart.Company => $"<p><strong>{me}</strong><br>{E(Loc.Get("Signatures_Role"))}</p><p>{E(Loc.Get("Signatures_CompanyName"))}<br>"
                + $"{E(Loc.Get("Signatures_Phone"))}<br>{E(Loc.Get("Signatures_Website"))}</p><p>{E(Loc.Get("Signatures_Legal"))}</p>",
            SignatureStart.Handwritten => $"<p>{me}</p>",
            _ => "",
        };
    }
}
