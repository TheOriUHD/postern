using System.Text.Json;
using System.Text.Json.Nodes;
using Postern.Core.Json;
using Postern.Core.Models;

namespace Postern.Core.Api;

/// <summary>Arguments of GET /api/v1/attachments (the attachment list across mailboxes).</summary>
public sealed record AttachmentQuery
{
    /// <summary>An AttachmentKind; "all" (or null) for every kind.</summary>
    public string? Kind { get; init; }
    /// <summary>Part of the sender's address or name.</summary>
    public string? From { get; init; }
    /// <summary>Part of the file name.</summary>
    public string? Q { get; init; }
    public string? Space { get; init; }
    public string? Mailbox { get; init; }
    public string? Cursor { get; init; }
    public int? Limit { get; init; }

    public string ToQueryString()
    {
        var parts = new List<string>();
        void Add(string k, string? v)
        {
            if (!string.IsNullOrWhiteSpace(v)) parts.Add(k + "=" + Uri.EscapeDataString(v.Trim()));
        }
        if (Kind is { Length: > 0 } k && k != AttachmentKinds.All) Add("kind", k);
        Add("from", From);
        Add("q", Q);
        Add("space", Space);
        Add("mailbox", Mailbox);
        Add("cursor", Cursor);
        if (Limit is { } l) parts.Add("limit=" + l);
        return string.Join("&", parts);
    }
}

/// <summary>Search depth: top results, "Search on server", saved searches and the attachment list.</summary>
public sealed partial class PosternApiClient
{
    /// <summary>GET /search/top: the best matches by relevance (capability "searchTop").</summary>
    public async Task<List<ThreadSummary>> GetTopResultsAsync(string q, string? space = null, string? mailbox = null, int limit = 3, CancellationToken ct = default)
    {
        var parts = new List<string> { "q=" + Uri.EscapeDataString(q) };
        if (!string.IsNullOrEmpty(space)) parts.Add("space=" + Uri.EscapeDataString(space));
        if (!string.IsNullOrEmpty(mailbox)) parts.Add("mailbox=" + Uri.EscapeDataString(mailbox));
        parts.Add("limit=" + limit);
        var r = await SendAsync(HttpMethod.Get, "/api/v1/search/top?" + string.Join("&", parts), null, PosternJsonContext.Default.TopResults, ct).ConfigureAwait(false);
        return r.Threads;
    }

    /// <summary>POST /search/server: asks each mailbox's provider (capability "searchServer"). Takes seconds.</summary>
    public Task<ServerSearchResult> SearchServerAsync(ServerSearchRequest request, CancellationToken ct = default) =>
        SendAsync(HttpMethod.Post, "/api/v1/search/server", JsonSerializer.Serialize(request, PosternJsonContext.Default.ServerSearchRequest),
            PosternJsonContext.Default.ServerSearchResult, ct);

    /// <summary>GET /splits: inbox tabs and saved searches.</summary>
    public async Task<List<Split>> GetSplitsAsync(CancellationToken ct = default) =>
        (await SendAsync(HttpMethod.Get, "/api/v1/splits", null, PosternJsonContext.Default.SplitList, ct).ConfigureAwait(false)).Splits;

    /// <summary>POST /splits {name, query, placement:"sidebar"}: saves a search for the sidebar.</summary>
    public Task<Split> CreateSavedSearchAsync(string name, string query, CancellationToken ct = default)
    {
        var body = new JsonObject { ["name"] = name, ["query"] = query, ["placement"] = Split.Sidebar };
        return SendAsync(HttpMethod.Post, "/api/v1/splits", body.ToJsonString(), PosternJsonContext.Default.Split, ct);
    }

    /// <summary>PATCH /splits/{id} with only the fields that change (name, query, placement…).</summary>
    public Task<JsonNode?> UpdateSplitAsync(string id, JsonObject change, CancellationToken ct = default) =>
        SendJsonAsync(HttpMethod.Patch, "/api/v1/splits/" + Uri.EscapeDataString(id), change, ct);

    public Task<JsonNode?> DeleteSplitAsync(string id, CancellationToken ct = default) =>
        SendJsonAsync(HttpMethod.Delete, "/api/v1/splits/" + Uri.EscapeDataString(id), null, ct);

    /// <summary>GET /attachments: one page of every attachment, newest message first (capability "attachmentList").</summary>
    public Task<AttachmentPage> GetAttachmentsAsync(AttachmentQuery query, CancellationToken ct = default)
    {
        var qs = query.ToQueryString();
        return SendAsync(HttpMethod.Get, "/api/v1/attachments" + (qs.Length > 0 ? "?" + qs : ""), null, PosternJsonContext.Default.AttachmentPage, ct);
    }
}
