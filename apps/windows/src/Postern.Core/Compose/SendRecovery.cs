using System.Text.Json.Nodes;

namespace Postern.Core.Compose;

/// <summary>
/// The answer to a send can get lost on the way back. The Hub then has the message in its outbox
/// while the composer still shows it, and a save must never make a second draft of it without the
/// person knowing (hub/internal/mail/compose/drafts.go, "already_sending").
/// </summary>
public static class SendRecovery
{
    /// <summary>The API error code for saving a draft that is in the outbox (409).</summary>
    public const string Code = "already_sending";

    /// <summary>The draft's place in the outbox (the answer of GET /outbox), if it has one.</summary>
    public static JsonObject? Item(JsonNode? outbox, string draftId) =>
        (outbox?["items"] as JsonArray)?.OfType<JsonObject>().FirstOrDefault(i => (string?)i["draftId"] == draftId && (string?)i["status"] != "canceled");

    private static bool Later(JsonObject item) => (string?)item["status"] == "scheduled" && (bool?)item["isUndoWindow"] != true;

    /// <summary>The outbox has exactly what is on screen: the text key said as the composer closes.</summary>
    public static string NoticeKey(JsonObject item) =>
        (string?)item["status"] == "sent" ? "Compose_AlreadySent" : Later(item) ? "Compose_ScheduledToSend" : "Compose_BeingSent";

    /// <summary>The text changed after it was handed over: the text key of why it is a new message now.</summary>
    public static string EarlierKey(JsonObject item) =>
        (string?)item["status"] == "sent" ? "Compose_EarlierSent" : Later(item) ? "Compose_EarlierScheduled" : "Compose_EarlierSending";
}
