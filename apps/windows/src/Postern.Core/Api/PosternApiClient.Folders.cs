using System.Text.Json.Nodes;
using Postern.Core.Json;
using Postern.Core.Models;

namespace Postern.Core.Api;

/// <summary>
/// Folder management (protocol: POST/PUT/PATCH/DELETE /api/v1/folders). Only custom folders can be
/// created, renamed, moved and deleted; preferences (favourite, hidden, order, colour) work on every
/// folder and sync to every device. The engine proxies these to the Hub in direct mode.
/// </summary>
public sealed partial class PosternApiClient
{
    /// <summary>POST /api/v1/folders: a new folder at the top level or under <paramref name="parentId"/>. 409 when the name is taken there.</summary>
    public Task<Folder> CreateFolderAsync(string mailboxId, string name, string? parentId = null, CancellationToken ct = default)
    {
        var body = new JsonObject { ["mailboxId"] = mailboxId, ["name"] = name.Trim() };
        if (!string.IsNullOrEmpty(parentId)) body["parentId"] = parentId;
        return SendAsync(HttpMethod.Post, "/api/v1/folders", body.ToJsonString(), PosternJsonContext.Default.Folder, ct);
    }

    /// <summary>
    /// PUT /api/v1/folders/{id}: renames and/or moves a custom folder with its subfolders. Pass
    /// <paramref name="move"/> true to move it under <paramref name="parentId"/> (null: the top level,
    /// sent as an explicit null). IMAP folders come back with a new id.
    /// </summary>
    public Task<Folder> UpdateFolderAsync(string folderId, string? name = null, bool move = false, string? parentId = null, CancellationToken ct = default) =>
        SendAsync(HttpMethod.Put, "/api/v1/folders/" + Uri.EscapeDataString(folderId), UpdateFolderBody(name, move, parentId), PosternJsonContext.Default.Folder, ct);

    /// <summary>The PUT body; a move to the top level keeps "parentId": null (the default options drop nulls).</summary>
    public static string UpdateFolderBody(string? name, bool move, string? parentId)
    {
        var body = new JsonObject();
        if (name is not null) body["name"] = name.Trim();
        if (move) body["parentId"] = string.IsNullOrEmpty(parentId) ? null : JsonValue.Create(parentId);
        return body.ToJsonString();
    }

    /// <summary>DELETE /api/v1/folders/{id}: the folder and its subfolders; returns every id that went.</summary>
    public async Task<List<string>> DeleteFolderAsync(string folderId, CancellationToken ct = default) =>
        (await SendAsync(HttpMethod.Delete, "/api/v1/folders/" + Uri.EscapeDataString(folderId), null, PosternJsonContext.Default.DeleteFolderResult, ct).ConfigureAwait(false)).DeletedIds;

    /// <summary>PATCH /api/v1/folders/{id}: preferences; only what is given changes. Colour "" removes it.</summary>
    public Task<Folder> UpdateFolderPrefsAsync(string folderId, bool? favorite = null, bool? hidden = null, int? sortOrder = null, string? color = null, CancellationToken ct = default)
    {
        var body = new JsonObject();
        if (favorite is { } f) body["favorite"] = f;
        if (hidden is { } h) body["hidden"] = h;
        if (sortOrder is { } o) body["sortOrder"] = o;
        if (color is not null) body["color"] = color;
        return SendAsync(HttpMethod.Patch, "/api/v1/folders/" + Uri.EscapeDataString(folderId), body.ToJsonString(), PosternJsonContext.Default.Folder, ct);
    }
}
