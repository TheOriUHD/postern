using System.Globalization;
using System.Text.Json;
using System.Text.Json.Nodes;
using Postern.Core.Json;
using Postern.Core.Models;

namespace Postern.Core.Api;

/// <summary>
/// Batches 2I and 2J: running rules by hand (Quick Steps, "Run on folder…"), importing rules from
/// other mail apps, the mailbox's own server filters and out-of-office, the calendar around an
/// invite, the invite's .ics, and asking a Google or Outlook mailbox for an extra permission.
/// </summary>
public sealed partial class PosternApiClient
{
    private static string Enc(string s) => Uri.EscapeDataString(s);

    /// <summary>POST /rules/{id}/run on conversations: a Quick Step on the selection.</summary>
    public Task<RuleRunResult> RunRuleOnThreadsAsync(string ruleId, IReadOnlyList<string> threadIds, CancellationToken ct = default) =>
        SendAsync(HttpMethod.Post, $"/api/v1/rules/{Enc(ruleId)}/run", RunBody(threadIds, null, false), PosternJsonContext.Default.RuleRunResult, ct);

    /// <summary>POST /rules/{id}/run on a folder ("Run on folder…"): matched like mail already there.</summary>
    public Task<RuleRunResult> RunRuleOnFolderAsync(string ruleId, string folderId, bool includeSubfolders, CancellationToken ct = default) =>
        SendAsync(HttpMethod.Post, $"/api/v1/rules/{Enc(ruleId)}/run", RunBody(null, folderId, includeSubfolders), PosternJsonContext.Default.RuleRunResult, ct);

    /// <summary>The RuleRunRequest: exactly one of threadIds or folderId.</summary>
    public static string RunBody(IReadOnlyList<string>? threadIds, string? folderId, bool includeSubfolders)
    {
        var o = new JsonObject();
        if (threadIds is not null) o["threadIds"] = new JsonArray([.. threadIds.Select(t => (JsonNode)t)]);
        else
        {
            o["folderId"] = folderId;
            if (includeSubfolders) o["includeSubfolders"] = true;
        }
        return o.ToJsonString();
    }

    /// <summary>POST /rules/import: a preview (<paramref name="dryRun"/>) or the import itself. The answer stays JSON (rules are RuleInput).</summary>
    public async Task<JsonObject> ImportRulesAsync(string content, string? filename, string? mailboxId, bool dryRun, bool signatures, CancellationToken ct = default)
    {
        var body = new JsonObject { ["content"] = content, ["dryRun"] = dryRun };
        if (!string.IsNullOrEmpty(filename)) body["filename"] = filename;
        if (!string.IsNullOrEmpty(mailboxId)) body["mailboxId"] = mailboxId;
        if (signatures) body["signatures"] = true;
        return await SendJsonAsync(HttpMethod.Post, "/api/v1/rules/import", body, ct).ConfigureAwait(false) as JsonObject ?? new JsonObject();
    }

    public Task<ServerFilterList> GetServerFiltersAsync(string mailboxId, CancellationToken ct = default) =>
        SendAsync(HttpMethod.Get, $"/api/v1/mailboxes/{Enc(mailboxId)}/server-filters", null, PosternJsonContext.Default.ServerFilterList, ct);

    public Task<OutOfOffice> GetOutOfOfficeAsync(string mailboxId, CancellationToken ct = default) =>
        SendAsync(HttpMethod.Get, $"/api/v1/mailboxes/{Enc(mailboxId)}/out-of-office", null, PosternJsonContext.Default.OutOfOffice, ct);

    public Task<OutOfOffice> SetOutOfOfficeAsync(string mailboxId, OutOfOffice input, CancellationToken ct = default) =>
        SendAsync(HttpMethod.Put, $"/api/v1/mailboxes/{Enc(mailboxId)}/out-of-office", OutOfOfficeBody(input), PosternJsonContext.Default.OutOfOffice, ct);

    /// <summary>OutOfOfficeInput: only the fields the user sets; dates as UTC instants.</summary>
    public static string OutOfOfficeBody(OutOfOffice o)
    {
        static string Iso(DateTimeOffset d) => d.ToUniversalTime().ToString("yyyy-MM-dd'T'HH:mm:ss'Z'", CultureInfo.InvariantCulture);
        var b = new JsonObject { ["enabled"] = o.Enabled, ["subject"] = o.Subject, ["message"] = o.Message };
        if (o.Start is { } s) b["start"] = Iso(s);
        if (o.End is { } e) b["end"] = Iso(e);
        if (o.ExternalMessage is not null) b["externalMessage"] = o.ExternalMessage;
        if (o.ContactsOnly is { } c) b["contactsOnly"] = c;
        return b.ToJsonString();
    }

    public Task<InviteConflicts> GetInviteConflictsAsync(string messageId, CancellationToken ct = default) =>
        SendAsync(HttpMethod.Get, $"/api/v1/messages/{Enc(messageId)}/invite/conflicts", null, PosternJsonContext.Default.InviteConflicts, ct);

    /// <summary>GET /messages/{id}/invite.ics: the invite's calendar object as sent.</summary>
    public async Task<string> GetInviteIcsAsync(string messageId, CancellationToken ct = default)
    {
        using var req = NewRequest(HttpMethod.Get, $"/api/v1/messages/{Enc(messageId)}/invite.ics", null);
        req.Headers.Accept.Clear();
        req.Headers.Accept.Add(new System.Net.Http.Headers.MediaTypeWithQualityHeaderValue("text/calendar"));
        using var res = await SendRawAsync(req, ct).ConfigureAwait(false);
        if (!res.IsSuccessStatusCode) throw Seen(await ErrorFromAsync(res, ct).ConfigureAwait(false));
        return await res.Content.ReadAsStringAsync(ct).ConfigureAwait(false);
    }

    /// <summary>
    /// POST /mailboxes/oauth/start for an existing Google or Outlook mailbox with extra permissions
    /// ("calendar", "mailSettings"): the sign-in page to open in the browser, exactly like a reconnect.
    /// </summary>
    public async Task<string?> StartMailboxGrantAsync(Mailbox mailbox, IReadOnlyList<string> grants, CancellationToken ct = default)
    {
        var r = await SendJsonAsync(HttpMethod.Post, "/api/v1/mailboxes/oauth/start", GrantBody(mailbox, grants), ct).ConfigureAwait(false);
        return r is JsonObject o && o["authUrl"] is JsonValue v && v.TryGetValue<string>(out var url) && url.Length > 0 ? url : null;
    }

    public static JsonObject GrantBody(Mailbox mailbox, IReadOnlyList<string> grants) => new()
    {
        ["provider"] = mailbox.Provider,
        ["mailboxId"] = mailbox.Id,
        ["loginHint"] = mailbox.Email,
        ["grants"] = new JsonArray([.. grants.Select(g => (JsonNode)g)]),
        ["returnTo"] = "/settings/mailboxes",
    };

    /// <summary>The InviteActionResult in a command's data (null when the Hub sent none).</summary>
    public static InviteActionResult? InviteResult(CommandResult? r)
    {
        if (r?.Data is not { ValueKind: JsonValueKind.Object } d) return null;
        try
        {
            return d.Deserialize(PosternJsonContext.Default.InviteActionResult);
        }
        catch (JsonException)
        {
            return null;
        }
    }
}
