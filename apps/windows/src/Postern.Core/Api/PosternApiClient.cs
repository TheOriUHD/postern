using System.Net;
using System.Net.Http.Headers;
using System.Text;
using System.Text.Json;
using System.Text.Json.Serialization.Metadata;
using Postern.Core.Json;
using Postern.Core.Models;
using Postern.Core.Localization;

namespace Postern.Core.Api;

/// <summary>An error answer from the engine or the Hub ({"error":{"code","message"}}), or a transport failure.</summary>
public sealed class PosternApiException : Exception
{
    public PosternApiException(HttpStatusCode? status, string code, string message, Exception? inner = null)
        : base(message, inner)
    {
        Status = status;
        Code = code;
    }

    /// <summary>Null when the request never got an answer.</summary>
    public HttpStatusCode? Status { get; }

    /// <summary>Protocol ErrorCode ("not_found", "unauthorized", …), or "network" / "invalid_response".</summary>
    public string Code { get; }

    public bool IsUnauthorized => Code == "unauthorized" || Status == HttpStatusCode.Unauthorized;

    /// <summary>Zero-access: the Hub keeps this account's data locked (423 "locked") until a device unlocks it.</summary>
    public bool IsLocked => Code == "locked" || (int?)Status == 423;

    /// <summary>The error's details as the server sent them (a 409 conflict on a draft carries {draft}).</summary>
    public System.Text.Json.JsonElement? Details { get; init; }

    /// <summary>The Hub wrote the message for the person: it is shown as it is.</summary>
    public bool UserText { get; init; }

    /// <summary>The technical cause, when the Hub sent one.</summary>
    public string? Detail { get; init; }
}

/// <summary>Arguments of GET /api/v1/threads (protocol ThreadListQuery).</summary>
public sealed record ThreadListQuery
{
    /// <summary>"inbox", "starred", "sent", "search", "folder:&lt;id&gt;", "tag:&lt;id&gt;", …</summary>
    public required string View { get; init; }
    public string? Q { get; init; }
    public string? Space { get; init; }
    public string? Mailbox { get; init; }
    public string? Split { get; init; }
    public string? Cursor { get; init; }
    public int? Limit { get; init; }
    /// <summary>"date" | "from" | "subject" | "size" (capability "listPower"); null or "date" is the default and is not sent.</summary>
    public string? Sort { get; init; }
    /// <summary>"desc" | "asc"; null or "desc" is the default and is not sent.</summary>
    public string? Order { get; init; }
    /// <summary>Quick filters, comma separated (unread, flagged, attachments, tome, vip).</summary>
    public string? Filter { get; init; }
    /// <summary>"message": one row per message (conversations off); null = conversations.</summary>
    public string? Unit { get; init; }

    public string ToQueryString()
    {
        var parts = new List<string> { "view=" + Uri.EscapeDataString(View) };
        void Add(string k, string? v)
        {
            if (!string.IsNullOrEmpty(v)) parts.Add(k + "=" + Uri.EscapeDataString(v));
        }
        Add("q", Q);
        Add("space", Space);
        Add("mailbox", Mailbox);
        Add("split", Split);
        Add("cursor", Cursor);
        if (Limit is { } l) parts.Add("limit=" + l);
        if (Sort is not (null or "date")) Add("sort", Sort);
        if (Order is not (null or "desc")) Add("order", Order);
        Add("filter", Filter);
        if (Unit is not (null or "thread")) Add("unit", Unit);
        return string.Join("&", parts);
    }
}

/// <summary>
/// Typed client for the API the local engine serves on 127.0.0.1 (the same API as the
/// Hub, docs/dev/DIRECT-MODE.md). Authenticates with the engine's local token.
/// </summary>
public sealed partial class PosternApiClient
{
    /// <summary>Value of the X-MC-Client header (protocol CLIENT_HEADER); the Windows app is a "desktop" client.</summary>
    public const string ClientKind = "desktop";

    private readonly HttpClient _http;

    public PosternApiClient(HttpClient http, Uri baseUrl, string token)
    {
        _http = http;
        BaseUrl = new Uri(baseUrl.GetLeftPart(UriPartial.Authority));
        Token = token;
    }

    public Uri BaseUrl { get; }
    public string Token { get; }

    /// <summary>ws://127.0.0.1:PORT/api/v1/ws</summary>
    public Uri WebSocketUrl
    {
        get
        {
            var b = new UriBuilder(BaseUrl) { Scheme = BaseUrl.Scheme == "https" ? "wss" : "ws", Path = "/api/v1/ws" };
            return b.Uri;
        }
    }

    public Task<HubInfo> GetInfoAsync(CancellationToken ct = default) =>
        SendAsync(HttpMethod.Get, "/api/v1/info", null, PosternJsonContext.Default.HubInfo, ct);

    public Task<Bootstrap> GetBootstrapAsync(CancellationToken ct = default) =>
        SendAsync(HttpMethod.Get, "/api/v1/sync/bootstrap", null, PosternJsonContext.Default.Bootstrap, ct);

    public Task<ChangesPage> GetChangesAsync(long cursor, int limit = 1000, CancellationToken ct = default) =>
        SendAsync(HttpMethod.Get, $"/api/v1/sync/changes?cursor={cursor}&limit={limit}", null, PosternJsonContext.Default.ChangesPage, ct);

    public async Task<List<Mailbox>> GetMailboxesAsync(CancellationToken ct = default) =>
        (await SendAsync(HttpMethod.Get, "/api/v1/mailboxes", null, PosternJsonContext.Default.MailboxList, ct)).Mailboxes;

    public async Task<List<Folder>> GetFoldersAsync(CancellationToken ct = default) =>
        (await SendAsync(HttpMethod.Get, "/api/v1/folders", null, PosternJsonContext.Default.FolderList, ct)).Folders;

    public async Task<List<Space>> GetSpacesAsync(CancellationToken ct = default) =>
        (await SendAsync(HttpMethod.Get, "/api/v1/spaces", null, PosternJsonContext.Default.SpaceList, ct)).Spaces;

    public Task<Counts> GetCountsAsync(string? space = null, string? mailbox = null, CancellationToken ct = default)
    {
        var q = new List<string>();
        if (!string.IsNullOrEmpty(space)) q.Add("space=" + Uri.EscapeDataString(space));
        if (!string.IsNullOrEmpty(mailbox)) q.Add("mailbox=" + Uri.EscapeDataString(mailbox));
        var path = "/api/v1/counts" + (q.Count > 0 ? "?" + string.Join("&", q) : "");
        return SendAsync(HttpMethod.Get, path, null, PosternJsonContext.Default.Counts, ct);
    }

    public Task<ThreadPage> GetThreadsAsync(ThreadListQuery query, CancellationToken ct = default) =>
        SendAsync(HttpMethod.Get, "/api/v1/threads?" + query.ToQueryString(), null, PosternJsonContext.Default.ThreadPage, ct);

    public Task<ThreadDetail> GetThreadAsync(string threadId, CancellationToken ct = default) =>
        SendAsync(HttpMethod.Get, "/api/v1/threads/" + Uri.EscapeDataString(threadId), null, PosternJsonContext.Default.ThreadDetail, ct);

    /// <param name="remote">null: the user's default; "load" or "block" remote images for this request.</param>
    public Task<MessageBody> GetMessageBodyAsync(string messageId, string? remote = null, CancellationToken ct = default)
    {
        var path = "/api/v1/messages/" + Uri.EscapeDataString(messageId) + "/body";
        if (remote is "load" or "block") path += "?remote=" + remote;
        return SendAsync(HttpMethod.Get, path, null, PosternJsonContext.Default.MessageBody, ct);
    }

    /// <summary>"Check for new mail now" for one mailbox or (null) all of them.</summary>
    public Task<CheckMailResult> CheckMailAsync(string? mailboxId = null, CancellationToken ct = default)
    {
        var body = JsonSerializer.Serialize(new CheckMailRequest { MailboxId = mailboxId }, PosternJsonContext.Default.CheckMailRequest);
        return SendAsync(HttpMethod.Post, "/api/v1/mailboxes/check", body, PosternJsonContext.Default.CheckMailResult, ct);
    }

    /// <summary>Writes an attachment (GET /api/v1/attachments/{id}?download=1) to <paramref name="destination"/>.</summary>
    public async Task DownloadAttachmentAsync(string attachmentId, Stream destination, CancellationToken ct = default)
    {
        using var req = NewRequest(HttpMethod.Get, "/api/v1/attachments/" + Uri.EscapeDataString(attachmentId) + "?download=1", null);
        req.Headers.Accept.Clear();
        using var res = await SendRawAsync(req, ct, HttpCompletionOption.ResponseHeadersRead).ConfigureAwait(false);
        if (!res.IsSuccessStatusCode) throw Seen(await ErrorFromAsync(res, ct).ConfigureAwait(false));
        await using var body = await res.Content.ReadAsStreamAsync(ct).ConfigureAwait(false);
        await body.CopyToAsync(destination, ct).ConfigureAwait(false);
    }

    /// <summary>Signs this device out of the Hub (proxied by the engine; the engine then wipes its data and exits).</summary>
    public async Task LogoutAsync(CancellationToken ct = default)
    {
        using var req = NewRequest(HttpMethod.Post, "/api/v1/auth/logout", null);
        using var res = await SendRawAsync(req, ct).ConfigureAwait(false);
        if (!res.IsSuccessStatusCode) throw Seen(await ErrorFromAsync(res, ct).ConfigureAwait(false));
    }

    private HttpRequestMessage NewRequest(HttpMethod method, string path, string? jsonBody)
    {
        var req = new HttpRequestMessage(method, new Uri(BaseUrl, path));
        req.Headers.Authorization = new AuthenticationHeaderValue("Bearer", Token);
        req.Headers.Accept.Add(new MediaTypeWithQualityHeaderValue("application/json"));
        req.Headers.TryAddWithoutValidation("X-MC-Client", ClientKind);
        // The Hub writes its own text (notifications, reply and forward headers) in this language
        // and its dates in this time zone.
        req.Headers.TryAddWithoutValidation("Accept-Language", DeviceLocale.AcceptLanguage);
        if (DeviceLocale.TimeZone is { Length: > 0 } zone) req.Headers.TryAddWithoutValidation("X-MC-Time-Zone", zone);
        if (jsonBody is not null) req.Content = new StringContent(jsonBody, Encoding.UTF8, "application/json");
        return req;
    }

    private async Task<HttpResponseMessage> SendRawAsync(HttpRequestMessage req, CancellationToken ct, HttpCompletionOption completion = HttpCompletionOption.ResponseContentRead)
    {
        try
        {
            return await _http.SendAsync(req, completion, ct).ConfigureAwait(false);
        }
        catch (HttpRequestException e)
        {
            throw new PosternApiException(null, "network", Loc.Get("Api_NoAnswer"), e);
        }
        catch (TaskCanceledException e) when (!ct.IsCancellationRequested)
        {
            throw new PosternApiException(null, "network", Loc.Get("Api_NoAnswerInTime"), e);
        }
    }

    private async Task<T> SendAsync<T>(HttpMethod method, string path, string? jsonBody, JsonTypeInfo<T> type, CancellationToken ct)
    {
        using var req = NewRequest(method, path, jsonBody);
        using var res = await SendRawAsync(req, ct).ConfigureAwait(false);
        if (!res.IsSuccessStatusCode) throw Seen(await ErrorFromAsync(res, ct).ConfigureAwait(false));
        var bytes = await res.Content.ReadAsByteArrayAsync(ct).ConfigureAwait(false);
        try
        {
            return JsonSerializer.Deserialize(bytes, type)
                ?? throw new PosternApiException(res.StatusCode, "invalid_response", Loc.Get("Api_EmptyAnswer"));
        }
        catch (JsonException e)
        {
            throw new PosternApiException(res.StatusCode, "invalid_response", Loc.Get("Api_UnexpectedAnswer"), e);
        }
    }

    internal static async Task<PosternApiException> ErrorFromAsync(HttpResponseMessage res, CancellationToken ct)
    {
        string text = "";
        try
        {
            text = await res.Content.ReadAsStringAsync(ct).ConfigureAwait(false);
        }
        catch (HttpRequestException)
        {
            // no body
        }
        return ErrorFromBody(res.StatusCode, text);
    }

    /// <summary>Maps an error answer to an exception; tolerant of bodies that are not the protocol shape.</summary>
    public static PosternApiException ErrorFromBody(HttpStatusCode status, string body)
    {
        try
        {
            var parsed = JsonSerializer.Deserialize(body, PosternJsonContext.Default.ApiErrorBody);
            if (parsed?.Error is { } e && !string.IsNullOrEmpty(e.Code))
                return new PosternApiException(status, e.Code, string.IsNullOrEmpty(e.Message) ? e.Code : e.Message) { Details = e.Details, Detail = e.Detail, UserText = e.UserText && !string.IsNullOrEmpty(e.Message) };
        }
        catch (JsonException)
        {
            // not JSON
        }
        return new PosternApiException(status, status == HttpStatusCode.Unauthorized ? "unauthorized" : "http_" + (int)status, $"HTTP {(int)status}");
    }
}
