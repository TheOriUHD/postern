using System.Net.Http.Headers;
using System.Text.Json;
using System.Text.Json.Nodes;
using Postern.Core.Commands;
using Postern.Core.Json;
using Postern.Core.Models;
using Postern.Core.Localization;

namespace Postern.Core.Api;

/// <summary>
/// Untyped access for the many settings-style endpoints (identities, templates, rules, admin…):
/// the JSON is passed through as it comes, so the app never drops or invents fields it does not
/// model. Commands and the hot mail paths are typed.
/// </summary>
public sealed partial class PosternApiClient
{
    /// <summary>Sends a request with an optional JSON body; returns the parsed answer (null for 204 / empty).</summary>
    public async Task<JsonNode?> SendJsonAsync(HttpMethod method, string path, JsonNode? body = null, CancellationToken ct = default)
    {
        using var req = NewRequest(method, path, body?.ToJsonString());
        using var res = await SendRawAsync(req, ct).ConfigureAwait(false);
        if (!res.IsSuccessStatusCode) throw Seen(await ErrorFromAsync(res, ct).ConfigureAwait(false));
        var text = await res.Content.ReadAsStringAsync(ct).ConfigureAwait(false);
        if (string.IsNullOrWhiteSpace(text)) return null;
        try
        {
            return JsonNode.Parse(text);
        }
        catch (JsonException e)
        {
            throw new PosternApiException(res.StatusCode, "invalid_response", Loc.Get("Api_UnexpectedAnswer"), e);
        }
    }

    public Task<JsonNode?> GetJsonAsync(string path, CancellationToken ct = default) => SendJsonAsync(HttpMethod.Get, path, null, ct);

    /// <summary>
    /// PATCH /identities/{id} with the default compose font (COMPOSE-HTML.md §5): a font key of
    /// <see cref="Compose.ComposeFonts"/> or "" for the app's default, and 12/18/24 px or 0 for
    /// normal. Returns the identity as the Hub stored it.
    /// </summary>
    public async Task<Identity> SetIdentityComposeFontAsync(string identityId, string font, int sizePx, CancellationToken ct = default)
    {
        if (font.Length > 0 && Compose.ComposeFonts.ByKey(font) is null) throw new ArgumentException("unknown compose font: " + font, nameof(font));
        if (!Compose.ComposeFonts.IsKnownSize(sizePx)) throw new ArgumentException("unknown compose size: " + sizePx, nameof(sizePx));
        var answer = await SendJsonAsync(HttpMethod.Patch, "/api/v1/identities/" + Uri.EscapeDataString(identityId),
            new JsonObject { ["composeFont"] = font, ["composeFontSize"] = sizePx }, ct).ConfigureAwait(false);
        return answer is JsonObject o ? Identity.FromJson(o) : new Identity { Id = identityId, ComposeFont = font, ComposeFontSize = sizePx };
    }

    /// <summary>GET /search/suggest?q=: contacts, folders, tags and operators for what is typed.</summary>
    public async Task<List<Search.SearchSuggestion>> SuggestAsync(string q, CancellationToken ct = default)
    {
        var r = await GetJsonAsync("/api/v1/search/suggest?q=" + Uri.EscapeDataString(q), ct).ConfigureAwait(false);
        var list = new List<Search.SearchSuggestion>();
        if (r?["suggestions"] is not JsonArray a) return list;
        foreach (var n in a)
        {
            if (n is not JsonObject o) continue;
            var kind = (string?)o["kind"] ?? "";
            var label = (string?)o["label"] ?? "";
            var insert = (string?)o["insert"] ?? "";
            if (insert.Length > 0) list.Add(new Search.SearchSuggestion(kind, label.Length > 0 ? label : insert, insert));
        }
        return list;
    }

    /// <summary>
    /// The thread on this device for a notification (web: resolveNotificationThread). Thread ids are
    /// local to each engine, so a notification with a Message-ID header is looked up with
    /// GET /threads/lookup?messageIdHeader=, retried while the message is not synced yet (up to
    /// <paramref name="wait"/>); the notification's own thread id is the fallback.
    /// </summary>
    public async Task<string?> ResolveNotificationThreadAsync(string? threadId, string? messageIdHeader, TimeSpan wait, CancellationToken ct = default)
    {
        if (string.IsNullOrEmpty(messageIdHeader)) return threadId;
        var header = messageIdHeader.Trim().TrimStart('<').TrimEnd('>').Trim().ToLowerInvariant();
        var deadline = DateTimeOffset.UtcNow + wait;
        while (true)
        {
            try
            {
                var r = await GetJsonAsync("/api/v1/threads/lookup?messageIdHeader=" + Uri.EscapeDataString(header), ct).ConfigureAwait(false);
                return (string?)r?["threadId"] is { Length: > 0 } id ? id : threadId;
            }
            catch (PosternApiException e)
            {
                var waitable = e.Code == "not_found" || e.Status is null || ((int)e.Status >= 500 && (int)e.Status != 501);
                if (!waitable || DateTimeOffset.UtcNow >= deadline) return threadId;
            }
            await Task.Delay(500, ct).ConfigureAwait(false);
        }
    }

    /// <summary>GET and decode with the source-generated context.</summary>
    public Task<T> GetAsync<T>(string path, System.Text.Json.Serialization.Metadata.JsonTypeInfo<T> type, CancellationToken ct = default) =>
        SendAsync(HttpMethod.Get, path, null, type, ct);

    /// <summary>POST /api/v1/commands with one batch.</summary>
    public Task<CommandBatchResult> SendCommandsAsync(IEnumerable<MailCommand> commands, CancellationToken ct = default)
    {
        var body = new JsonObject { ["commands"] = new JsonArray(commands.Select(c => (JsonNode)c.ToJson()).ToArray()) };
        return SendAsync(HttpMethod.Post, "/api/v1/commands", body.ToJsonString(), PosternJsonContext.Default.CommandBatchResult, ct);
    }

    /// <summary>Downloads any engine URL (raw message, export, .eml) into a stream.</summary>
    public async Task DownloadAsync(string path, Stream destination, CancellationToken ct = default)
    {
        using var req = NewRequest(HttpMethod.Get, path, null);
        req.Headers.Accept.Clear();
        req.Headers.Accept.Add(new MediaTypeWithQualityHeaderValue("*/*"));
        using var res = await SendRawAsync(req, ct, HttpCompletionOption.ResponseHeadersRead).ConfigureAwait(false);
        if (!res.IsSuccessStatusCode) throw Seen(await ErrorFromAsync(res, ct).ConfigureAwait(false));
        await res.Content.CopyToAsync(destination, ct).ConfigureAwait(false);
    }

    /// <summary>POST /api/v1/uploads (multipart, field "file", optional inline=1) → the Upload as JSON.</summary>
    public async Task<JsonNode?> UploadAsync(Stream content, string filename, string contentType, bool inline, CancellationToken ct = default)
    {
        using var req = NewRequest(HttpMethod.Post, "/api/v1/uploads", null);
        var form = new MultipartFormDataContent();
        var file = new StreamContent(content);
        file.Headers.ContentType = MediaTypeHeaderValue.TryParse(contentType, out var ctv) ? ctv : new MediaTypeHeaderValue("application/octet-stream");
        form.Add(file, "file", filename);
        if (inline) form.Add(new StringContent("1"), "inline");
        req.Content = form;
        using var res = await SendRawAsync(req, ct).ConfigureAwait(false);
        if (!res.IsSuccessStatusCode) throw Seen(await ErrorFromAsync(res, ct).ConfigureAwait(false));
        return JsonNode.Parse(await res.Content.ReadAsStringAsync(ct).ConfigureAwait(false));
    }

    /// <summary>
    /// POST /api/v1/uploads with signature=picture|handwriting: the Hub re-encodes the picture
    /// (PNG, JPEG or GIF only), strips its metadata, scales it down and, for handwriting, takes
    /// away the paper and the margins. The answer carries the display size.
    /// </summary>
    public async Task<UploadResult> UploadSignaturePictureAsync(Stream content, string filename, string contentType, Compose.SignaturePictureKind kind, CancellationToken ct = default)
    {
        using var req = NewRequest(HttpMethod.Post, "/api/v1/uploads", null);
        var form = new MultipartFormDataContent();
        var file = new StreamContent(content);
        file.Headers.ContentType = MediaTypeHeaderValue.TryParse(contentType, out var ctv) ? ctv : new MediaTypeHeaderValue("application/octet-stream");
        form.Add(file, "file", filename);
        form.Add(new StringContent(Compose.SignaturePictures.FormValue(kind)), "signature");
        req.Content = form;
        using var res = await SendRawAsync(req, ct).ConfigureAwait(false);
        if (!res.IsSuccessStatusCode) throw Seen(await ErrorFromAsync(res, ct).ConfigureAwait(false));
        var bytes = await res.Content.ReadAsByteArrayAsync(ct).ConfigureAwait(false);
        try
        {
            var up = JsonSerializer.Deserialize(bytes, PosternJsonContext.Default.UploadResult);
            if (up is null || up.Id.Length == 0) throw new PosternApiException(res.StatusCode, "invalid_response", "Unexpected answer from the mail service.");
            return up;
        }
        catch (JsonException e)
        {
            throw new PosternApiException(res.StatusCode, "invalid_response", "Unexpected answer from the mail service.", e);
        }
    }
}
