using System.Text.Json;
using System.Text.Json.Nodes;
using Postern.Core.Localization;

namespace Postern.Core.Settings;

/// <summary>
/// How a finished "thread.unsubscribe" went (its command data, method oneclick | url | mailto_sent).
/// The engine tries one-click, then the sender's https page, then the unsubscribe email.
/// </summary>
public sealed record UnsubscribeOutcome(string Kind, string? To = null, Uri? Page = null)
{
    public const string Done = "done", Emailed = "emailed", OpenPage = "page";

    public static UnsubscribeOutcome From(JsonElement? data)
    {
        if (data is not { ValueKind: JsonValueKind.Object } d) return new(Done);
        string? S(string k) => d.TryGetProperty(k, out var v) && v.ValueKind == JsonValueKind.String ? v.GetString() : null;
        switch (S("method"))
        {
            case "mailto_sent":
                return new(Emailed, To: S("to") is { Length: > 0 } to ? to : null);
            case "url":
                // https only: a page the engine hands over opens in the browser.
                if (Uri.TryCreate(S("url"), UriKind.Absolute, out var u) && u.Scheme == Uri.UriSchemeHttps) return new(OpenPage, Page: u);
                return new(Done);
            default:
                return new(Done);
        }
    }

    /// <summary>What the app says afterwards; <paramref name="archived"/> when the conversation was archived too.</summary>
    public string Text(bool archived) => Kind switch
    {
        Emailed when To is not null => Loc.Format(archived ? "Unsub_EmailedToArchived" : "Unsub_EmailedTo", To),
        Emailed => Loc.Get(archived ? "Unsub_EmailedArchived" : "Unsub_Emailed"),
        OpenPage => Loc.Get("MailAct_UnsubscribePageOpen"),
        _ => Loc.Get(archived ? "Unsub_DoneArchived" : "MailAct_Unsubscribed"),
    };
}

/// <summary>
/// Settings → Subscriptions (web: Subscriptions.tsx, GET /api/v1/subscriptions): every mailing list
/// and newsletter, its mail in the last 30 days, last mail and mailboxes.
/// </summary>
public static class SubscriptionModel
{
    public static readonly string[] Filters = ["all", "active", "unsubscribed"];

    public static string Name(JsonObject s)
    {
        var n = RuleModel.Str(s, "name").Trim();
        if (n.Length > 0) return n;
        var e = RuleModel.Str(s, "email");
        return e.Length > 0 ? e : RuleModel.Str(s, "listId");
    }

    public static bool CanUnsubscribe(JsonObject s) => RuleModel.Str(s, "unsubscribe").Length > 0 && RuleModel.Str(s, "threadId").Length > 0;
    public static bool Unsubscribed(JsonObject s) => RuleModel.Str(s, "unsubscribedAt").Length > 0;
    public static bool Blocked(JsonObject s) => RuleModel.Bool(s, "blocked", false);
    public static List<string> InboxThreads(JsonObject s) => RuleModel.StrList(s["inboxThreadIds"]);
    public static int RecentCount(JsonObject s) => s["recentCount"] is JsonValue v && v.TryGetValue<int>(out var n) ? n : 0;

    /// <summary>Every word of the query appears in the name, address or list id.</summary>
    public static bool Matches(JsonObject s, string query)
    {
        var hay = $"{RuleModel.Str(s, "name")} {RuleModel.Str(s, "email")} {RuleModel.Str(s, "listId")}".ToLowerInvariant();
        return query.ToLowerInvariant().Split(' ', StringSplitOptions.RemoveEmptyEntries).All(hay.Contains);
    }

    /// <summary>The rows to show in the Hub's order (the busiest first).</summary>
    public static List<JsonObject> Visible(IEnumerable<JsonObject> all, string query = "", string filter = "all") =>
        [.. all.Where(s => Matches(s, query) && filter switch
        {
            "active" => !Unsubscribed(s),
            "unsubscribed" => Unsubscribed(s),
            _ => true,
        })];

    /// <summary>What a bulk action touches: lists that can be unsubscribed, conversations still in the Inbox, senders not blocked yet.</summary>
    public sealed record Plan(List<JsonObject> Unsubscribe, List<string> Archive, List<string> Block);

    public static Plan PlanFor(IEnumerable<JsonObject> picked)
    {
        var list = picked.ToList();
        return new(
            [.. list.Where(CanUnsubscribe)],
            [.. list.SelectMany(InboxThreads).Distinct(StringComparer.Ordinal)],
            [.. list.Where(s => !Blocked(s)).Select(s => RuleModel.Str(s, "email")).Where(e => e.Length > 0).Distinct(StringComparer.OrdinalIgnoreCase)]);
    }

    /// <summary>"1 mail in 30 days" · "last Tuesday" · the mailboxes it reached.</summary>
    public static string Details(JsonObject s, IReadOnlyDictionary<string, string> mailboxEmails, DateTimeOffset? now = null)
    {
        var n = RecentCount(s);
        var parts = new List<string> { n == 1 ? Loc.Get("Subs_OneRecent") : Loc.Format("Subs_ManyRecent", SettingsText.Count(n)) };
        if (SettingsText.Date(s["lastDate"]) is { } last)
            parts.Add(Loc.Format("Subs_Last", SettingsText.InSentence(SettingsText.ListDate(last, now))));
        var boxes = RuleModel.StrList(s["mailboxIds"]).Select(id => mailboxEmails.GetValueOrDefault(id)).Where(e => !string.IsNullOrEmpty(e));
        var b = string.Join(", ", boxes);
        if (b.Length > 0) parts.Add(b);
        return string.Join(" · ", parts);
    }
}
