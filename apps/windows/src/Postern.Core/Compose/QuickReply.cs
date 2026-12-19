using System.Text.Json.Nodes;
using Postern.Core.Api;

namespace Postern.Core.Compose;

/// <summary>
/// A reply typed into a notification (Windows toast text box): the Hub's reply prefill with the
/// text on top, saved as a draft and sent with the account's undo-send delay, without opening a
/// window (Mac: ComposeModel.quickReply). Errors leave the draft in Drafts.
/// </summary>
public static class QuickReply
{
    private static readonly string[] Fields =
    [
        "identityId", "to", "cc", "bcc", "subject", "html", "attachmentIds", "replyMode", "inReplyToMessageId",
        "forwardOfMessageId", "includeOriginalAttachments", "inReplyToHeader", "referencesHeader",
    ];

    /// <summary>The draft for POST /drafts: the prefill's fields, its text replaced by <paramref name="text"/> (signature and quote kept).</summary>
    public static JsonObject Input(JsonObject prefill, string text)
    {
        var o = new JsonObject();
        foreach (var f in Fields)
            if (prefill[f] is { } v) o[f] = v.DeepClone();
        var parts = DraftHtml.Split((string?)prefill["html"] ?? "", reply: true);
        o["html"] = DraftHtml.Join(parts with { Body = DraftHtml.FromText(text.Trim()) });
        o["replyMode"] ??= "reply";
        if (o["attachmentIds"] is null) o["attachmentIds"] = new JsonArray();
        return o;
    }

    /// <summary>Sends the reply; returns the outbox item's id.</summary>
    public static async Task<string?> SendAsync(PosternApiClient api, string messageId, string text, int undoSeconds, CancellationToken ct = default)
    {
        var prefill = await api.SendJsonAsync(HttpMethod.Post, "/api/v1/compose/prefill", new JsonObject { ["mode"] = "reply", ["messageId"] = messageId }, ct) as JsonObject
            ?? throw new PosternApiException(null, "invalid_response", "no prefill");
        var draft = await api.SendJsonAsync(HttpMethod.Post, "/api/v1/drafts", Input(prefill, text), ct) as JsonObject
            ?? throw new PosternApiException(null, "invalid_response", "no draft");
        var id = (string?)draft["id"] ?? throw new PosternApiException(null, "invalid_response", "no draft id");
        var item = await api.SendJsonAsync(HttpMethod.Post, "/api/v1/drafts/" + Uri.EscapeDataString(id) + "/send", new JsonObject { ["undoSeconds"] = Math.Clamp(undoSeconds, 0, 60) }, ct);
        return (string?)item?["id"];
    }
}
