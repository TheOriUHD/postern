using System.Net;
using System.Net.Http.Headers;
using System.Text.Json;
using System.Text.Json.Nodes;
using Postern.Core.Json;
using Postern.Core.Models;

namespace Postern.Core.Api;

/// <summary>
/// Read receipts, reactions, conversation clean up, nudges, cloud links, template files, the
/// person card, provider address books, shared mailboxes and alias discovery.
/// </summary>
public sealed partial class PosternApiClient
{
    private static string E(string s) => Uri.EscapeDataString(s);

    /// <summary>POST /messages/{id}/read-receipt {send} → "sent" or "declined". Never automatic.</summary>
    public async Task<string> AnswerReadReceiptAsync(string messageId, bool send, CancellationToken ct = default)
    {
        var body = new JsonObject { ["send"] = send }.ToJsonString();
        var r = await SendAsync(HttpMethod.Post, $"/api/v1/messages/{E(messageId)}/read-receipt", body, PosternJsonContext.Default.ReadReceiptAnswer, ct).ConfigureAwait(false);
        return r.State.Length > 0 ? r.State : send ? "sent" : "declined";
    }

    /// <summary>POST /messages/{id}/react {emoji} → the OutboxItem (it goes out after the undo window).</summary>
    public Task<JsonNode?> ReactAsync(string messageId, string emoji, CancellationToken ct = default) =>
        SendJsonAsync(HttpMethod.Post, $"/api/v1/messages/{E(messageId)}/react", new JsonObject { ["emoji"] = emoji }, ct);

    /// <summary>POST /threads/{id}/cleanup {dryRun}: the messages whose text is quoted later (moved to Trash unless dryRun).</summary>
    public async Task<List<string>> CleanUpThreadAsync(string threadId, bool dryRun, CancellationToken ct = default)
    {
        var body = new JsonObject { ["dryRun"] = dryRun }.ToJsonString();
        return (await SendAsync(HttpMethod.Post, $"/api/v1/threads/{E(threadId)}/cleanup", body, PosternJsonContext.Default.ThreadCleanupResult, ct).ConfigureAwait(false)).MessageIds;
    }

    /// <summary>GET /nudges: "no reply yet" suggestions, newest first.</summary>
    public async Task<List<Nudge>> GetNudgesAsync(CancellationToken ct = default) =>
        (await SendAsync(HttpMethod.Get, "/api/v1/nudges", null, PosternJsonContext.Default.NudgeList, ct).ConfigureAwait(false)).Nudges;

    /// <summary>POST /nudges/{threadId}/dismiss: hidden until someone writes again.</summary>
    public Task DismissNudgeAsync(string threadId, CancellationToken ct = default) =>
        SendJsonAsync(HttpMethod.Post, $"/api/v1/nudges/{E(threadId)}/dismiss", null, ct);

    /// <summary>POST /cloud-links (multipart: mailboxId + file): the file in the account's cloud storage, as a link.</summary>
    public async Task<CloudLink> CreateCloudLinkAsync(string mailboxId, Stream file, string filename, string contentType, CancellationToken ct = default)
    {
        var form = new MultipartFormDataContent { { new StringContent(mailboxId), "mailboxId" } };
        var part = new StreamContent(file);
        part.Headers.ContentType = MediaTypeHeaderValue.TryParse(contentType, out var ctv) ? ctv : new MediaTypeHeaderValue("application/octet-stream");
        form.Add(part, "file", filename);
        return await SendFormAsync("/api/v1/cloud-links", form, PosternJsonContext.Default.CloudLink, ct).ConfigureAwait(false);
    }

    /// <summary>POST /cloud-links (multipart: mailboxId + uploadId): a file already uploaded for the draft, as a link.</summary>
    public Task<CloudLink> CreateCloudLinkFromUploadAsync(string mailboxId, string uploadId, CancellationToken ct = default)
    {
        var form = new MultipartFormDataContent { { new StringContent(mailboxId), "mailboxId" }, { new StringContent(uploadId), "uploadId" } };
        return SendFormAsync("/api/v1/cloud-links", form, PosternJsonContext.Default.CloudLink, ct);
    }

    /// <summary>POST /templates/{id}/use → fresh copies of the template's files for a draft.</summary>
    public async Task<List<UploadInfo>> UseTemplateAsync(string templateId, CancellationToken ct = default) =>
        (await SendAsync(HttpMethod.Post, $"/api/v1/templates/{E(templateId)}/use", "{}", PosternJsonContext.Default.TemplateUseResult, ct).ConfigureAwait(false)).Attachments;

    /// <summary>GET /contacts/lookup?email= → the person card, or null when nobody has that address.</summary>
    public async Task<PersonCard?> LookupContactAsync(string email, CancellationToken ct = default)
    {
        try
        {
            return await SendAsync(HttpMethod.Get, "/api/v1/contacts/lookup?email=" + E(email), null, PosternJsonContext.Default.PersonCard, ct).ConfigureAwait(false);
        }
        catch (PosternApiException e) when (e.Code == "not_found" || e.Status == HttpStatusCode.NotFound)
        {
            return null;
        }
    }

    /// <summary>GET /contacts/{id} → the person card.</summary>
    public Task<PersonCard> GetPersonCardAsync(string contactId, CancellationToken ct = default) =>
        SendAsync(HttpMethod.Get, "/api/v1/contacts/" + E(contactId), null, PosternJsonContext.Default.PersonCard, ct);

    /// <summary>
    /// The person card for an address: GET /contacts/lookup on Hubs with provider contacts, else the
    /// contact search (GET /contacts?q=) and its card. Null when nobody has that address.
    /// </summary>
    public async Task<PersonCard?> PersonCardForAsync(string email, bool lookup, CancellationToken ct = default)
    {
        if (lookup) return await LookupContactAsync(email, ct).ConfigureAwait(false);
        var r = await GetJsonAsync("/api/v1/contacts?limit=10&q=" + E(email), ct).ConfigureAwait(false);
        var match = (r?["contacts"] as JsonArray ?? []).OfType<JsonObject>()
            .FirstOrDefault(c => (c["emails"] as JsonArray ?? []).Any(x => string.Equals((string?)x, email, StringComparison.OrdinalIgnoreCase)));
        if ((string?)match?["id"] is not { Length: > 0 } id) return null;
        try
        {
            return await GetPersonCardAsync(id, ct).ConfigureAwait(false);
        }
        catch (PosternApiException e) when (e.Code == "not_found")
        {
            return null;
        }
    }

    /// <summary>POST /mailboxes/{id}/contacts/sync: read the provider's address book again now.</summary>
    public Task SyncContactsAsync(string mailboxId, CancellationToken ct = default) =>
        SendJsonAsync(HttpMethod.Post, $"/api/v1/mailboxes/{E(mailboxId)}/contacts/sync", null, ct);

    /// <summary>POST /mailboxes/{id}/shared {email, displayName?} → the new shared mailbox.</summary>
    public Task<Mailbox> AddSharedMailboxAsync(string mailboxId, string email, string? displayName, CancellationToken ct = default)
    {
        var body = new JsonObject { ["email"] = email };
        if (!string.IsNullOrWhiteSpace(displayName)) body["displayName"] = displayName.Trim();
        return SendAsync(HttpMethod.Post, $"/api/v1/mailboxes/{E(mailboxId)}/shared", body.ToJsonString(), PosternJsonContext.Default.Mailbox, ct);
    }

    /// <summary>GET /mailboxes/{id}/aliases: the send-as addresses the provider knows.</summary>
    public Task<AliasList> GetAliasesAsync(string mailboxId, CancellationToken ct = default) =>
        SendAsync(HttpMethod.Get, $"/api/v1/mailboxes/{E(mailboxId)}/aliases", null, PosternJsonContext.Default.AliasList, ct);

    /// <summary>
    /// POST /mailboxes/oauth/start for more access ({provider, mailboxId, extras}): a new consent at
    /// the provider. Returns the page to open in the browser.
    /// </summary>
    public async Task<string?> StartExtrasConsentAsync(Mailbox mailbox, IEnumerable<string> extras, CancellationToken ct = default)
    {
        var req = new JsonObject
        {
            ["provider"] = mailbox.Provider,
            ["mailboxId"] = mailbox.Id,
            ["loginHint"] = mailbox.Email,
            ["returnTo"] = "/settings/mailboxes",
            ["grants"] = new JsonArray(extras.Distinct().Select(x => (JsonNode)x).ToArray()),
        };
        var r = await SendJsonAsync(HttpMethod.Post, "/api/v1/mailboxes/oauth/start", req, ct).ConfigureAwait(false);
        return (string?)r?["authUrl"] is { Length: > 0 } url ? url : null;
    }

    private async Task<T> SendFormAsync<T>(string path, MultipartFormDataContent form, System.Text.Json.Serialization.Metadata.JsonTypeInfo<T> type, CancellationToken ct)
    {
        using var req = NewRequest(HttpMethod.Post, path, null);
        req.Content = form;
        using var res = await SendRawAsync(req, ct).ConfigureAwait(false);
        if (!res.IsSuccessStatusCode) throw Seen(await ErrorFromAsync(res, ct).ConfigureAwait(false));
        var bytes = await res.Content.ReadAsByteArrayAsync(ct).ConfigureAwait(false);
        try
        {
            return JsonSerializer.Deserialize(bytes, type) ?? throw new PosternApiException(res.StatusCode, "invalid_response", Localization.Loc.Get("Api_EmptyAnswer"));
        }
        catch (JsonException e)
        {
            throw new PosternApiException(res.StatusCode, "invalid_response", Localization.Loc.Get("Api_UnexpectedAnswer"), e);
        }
    }
}
