using System.Net.Http.Headers;
using System.Text.Json;
using System.Text.Json.Nodes;
using Postern.Core.Json;
using Postern.Core.Models;

namespace Postern.Core.Api;

/// <summary>
/// Reading depth and import/export (batch 2D): plain-text bodies, message details, attached
/// messages, attachments as one zip, translation, and the chunked import / mbox export routes.
/// Older Hubs answer 404 for the new routes; callers hide the feature then.
/// </summary>
public sealed partial class PosternApiClient
{
    /// <summary>The largest chunk of an mbox / PST upload (Cloudflare allows 100 MB per request).</summary>
    public const int ImportChunkBytes = 32 * 1024 * 1024;

    /// <summary>The largest single .eml file the Hub takes.</summary>
    public const long ImportEmlMaxBytes = 50L * 1024 * 1024;

    /// <summary>GET …/body?format=text: the text/plain part (or the HTML as text), never remote content.</summary>
    public Task<MessageBody> GetMessageTextAsync(string messageId, CancellationToken ct = default) =>
        SendAsync(HttpMethod.Get, "/api/v1/messages/" + Uri.EscapeDataString(messageId) + "/body?format=text", null, PosternJsonContext.Default.MessageBody, ct);

    /// <summary>GET …/headers: where the message came from (mailed-by, signed-by, SPF/DKIM/DMARC, TLS) and every header.</summary>
    public Task<MessageHeaders> GetMessageHeadersAsync(string messageId, CancellationToken ct = default) =>
        SendAsync(HttpMethod.Get, "/api/v1/messages/" + Uri.EscapeDataString(messageId) + "/headers", null, PosternJsonContext.Default.MessageHeaders, ct);

    /// <summary>GET /attachments/{id}/message: an attached message (message/rfc822 or .eml) as a body.</summary>
    public Task<EmbeddedMessage> GetEmbeddedMessageAsync(string attachmentId, string? remote = null, CancellationToken ct = default)
    {
        var path = "/api/v1/attachments/" + Uri.EscapeDataString(attachmentId) + "/message";
        if (remote is "load" or "block") path += "?remote=" + remote;
        return SendAsync(HttpMethod.Get, path, null, PosternJsonContext.Default.EmbeddedMessage, ct);
    }

    /// <summary>Path of every non-inline attachment of a message as one zip.</summary>
    public static string AttachmentsZipPath(string messageId) => "/api/v1/messages/" + Uri.EscapeDataString(messageId) + "/attachments.zip";

    /// <summary>Path of a message's original source (message/rfc822).</summary>
    public static string RawPath(string messageId) => "/api/v1/messages/" + Uri.EscapeDataString(messageId) + "/raw";

    /// <summary>POST /ai/translate: the message's text in <paramref name="target"/> (BCP-47), quoted history left out.</summary>
    public Task<TranslateResult> TranslateAsync(string messageId, string target, CancellationToken ct = default)
    {
        var body = new JsonObject { ["messageId"] = messageId, ["target"] = target };
        return SendAsync(HttpMethod.Post, "/api/v1/ai/translate", body.ToJsonString(), PosternJsonContext.Default.TranslateResult, ct);
    }

    /// <summary>
    /// Whether the Hub has an AI service set up (GET /ai/config): a key, or an OpenAI-compatible
    /// server of its own. False when the route is missing or refuses.
    /// </summary>
    public async Task<bool> IsAiConfiguredAsync(CancellationToken ct = default)
    {
        try
        {
            return AiConfigured(await GetJsonAsync("/api/v1/ai/config", ct).ConfigureAwait(false) as JsonObject);
        }
        catch (PosternApiException)
        {
            return false;
        }
    }

    /// <summary>An AiConfig with a provider that can answer: a stored key, or an OpenAI-compatible base URL.</summary>
    public static bool AiConfigured(JsonObject? config)
    {
        if (config is null) return false;
        if (config["hasKey"] is JsonValue k && k.TryGetValue<bool>(out var hasKey) && hasKey) return true;
        var provider = config["provider"] is JsonValue p && p.TryGetValue<string>(out var ps) ? ps : "";
        var baseUrl = config["baseUrl"] is JsonValue b && b.TryGetValue<string>(out var bs) ? bs : "";
        return provider == "openai-compatible" && !string.IsNullOrWhiteSpace(baseUrl);
    }

    // ─────────────────────────────────────────────── import / export ──

    /// <summary>POST /import: a new job that takes files for one folder.</summary>
    public Task<ImportJob> CreateImportAsync(string folderId, string format, CancellationToken ct = default)
    {
        var body = new JsonObject { ["folderId"] = folderId, ["format"] = format };
        return SendAsync(HttpMethod.Post, "/api/v1/import", body.ToJsonString(), PosternJsonContext.Default.ImportJob, ct);
    }

    /// <summary>PUT /import/{id}/data?offset=: the next chunk of an mbox or PST file.</summary>
    public Task<ImportJob> PutImportChunkAsync(string jobId, long offset, ReadOnlyMemory<byte> chunk, CancellationToken ct = default) =>
        SendBytesAsync(HttpMethod.Put, "/api/v1/import/" + Uri.EscapeDataString(jobId) + "/data?offset=" + offset, chunk, ct);

    /// <summary>POST /import/{id}/files: one whole .eml file.</summary>
    public Task<ImportJob> PostImportFileAsync(string jobId, ReadOnlyMemory<byte> file, CancellationToken ct = default) =>
        SendBytesAsync(HttpMethod.Post, "/api/v1/import/" + Uri.EscapeDataString(jobId) + "/files", file, ct);

    /// <summary>POST /import/{id}/finish: everything is uploaded; the Hub stores the messages in the background.</summary>
    public Task<ImportJob> FinishImportAsync(string jobId, CancellationToken ct = default) =>
        SendAsync(HttpMethod.Post, "/api/v1/import/" + Uri.EscapeDataString(jobId) + "/finish", null, PosternJsonContext.Default.ImportJob, ct);

    public Task<ImportJob> GetImportAsync(string jobId, CancellationToken ct = default) =>
        SendAsync(HttpMethod.Get, "/api/v1/import/" + Uri.EscapeDataString(jobId), null, PosternJsonContext.Default.ImportJob, ct);

    /// <summary>DELETE /import/{id}: cancels the job and drops what was uploaded.</summary>
    public async Task CancelImportAsync(string jobId, CancellationToken ct = default) =>
        await SendJsonAsync(HttpMethod.Delete, "/api/v1/import/" + Uri.EscapeDataString(jobId), null, ct).ConfigureAwait(false);

    /// <summary>POST /folders/{id}/export → the signed path that streams the folder as mbox.</summary>
    public async Task<string> ExportFolderAsync(string folderId, CancellationToken ct = default) =>
        (await SendAsync(HttpMethod.Post, "/api/v1/folders/" + Uri.EscapeDataString(folderId) + "/export", null, PosternJsonContext.Default.ExportLink, ct).ConfigureAwait(false)).Url;

    private async Task<ImportJob> SendBytesAsync(HttpMethod method, string path, ReadOnlyMemory<byte> bytes, CancellationToken ct)
    {
        using var req = NewRequest(method, path, null);
        var content = new ReadOnlyMemoryContent(bytes);
        content.Headers.ContentType = new MediaTypeHeaderValue("application/octet-stream");
        req.Content = content;
        using var res = await SendRawAsync(req, ct).ConfigureAwait(false);
        if (!res.IsSuccessStatusCode) throw Seen(await ErrorFromAsync(res, ct).ConfigureAwait(false));
        var text = await res.Content.ReadAsByteArrayAsync(ct).ConfigureAwait(false);
        try
        {
            return JsonSerializer.Deserialize(text, PosternJsonContext.Default.ImportJob) ?? new ImportJob();
        }
        catch (JsonException e)
        {
            throw new PosternApiException(res.StatusCode, "invalid_response", Localization.Loc.Get("Api_UnexpectedAnswer"), e);
        }
    }
}
