using System.Text.Json.Nodes;

namespace Postern.Core.Settings;

/// <summary>
/// The times the snooze menu offers (protocol SnoozeTimes): "Tomorrow", "Next week" and "In a month"
/// use <see cref="Morning"/>, "This evening" uses <see cref="Evening"/>, "This weekend" is
/// <see cref="Weekend"/> ("sat" | "sun") at <see cref="WeekendTime"/>. Times are "HH:MM".
/// </summary>
public sealed record SnoozeTimes(string Morning = "08:00", string Evening = "18:00", string Weekend = "sat", string WeekendTime = "09:00")
{
    public static readonly SnoozeTimes Default = new();

    /// <summary>From the settings' JSON; every part that is missing or unreadable keeps its default.</summary>
    public static SnoozeTimes From(JsonNode? node)
    {
        if (node is not JsonObject o) return Default;
        static string Time(JsonObject o, string key, string fallback) => SettingsValidation.IsTime(RuleModel.Str(o, key)) ? RuleModel.Str(o, key) : fallback;
        var weekend = RuleModel.Str(o, "weekend");
        return new(Time(o, "morning", Default.Morning), Time(o, "evening", Default.Evening), weekend is "sat" or "sun" ? weekend : Default.Weekend, Time(o, "weekendTime", Default.WeekendTime));
    }

    public JsonObject ToJson() => new() { ["morning"] = Morning, ["evening"] = Evening, ["weekend"] = Weekend, ["weekendTime"] = WeekendTime };

    /// <summary>Hour and minute of an "HH:MM" time (08:00 when unreadable).</summary>
    public static (int Hour, int Minute) Parse(string time) =>
        SettingsValidation.IsTime(time) ? (int.Parse(time[..2]), int.Parse(time[3..])) : (8, 0);

    public DayOfWeek WeekendDay => Weekend == "sun" ? DayOfWeek.Sunday : DayOfWeek.Saturday;
}

/// <summary>
/// The list and triage settings of AccountSettings (batch "list power features"), read leniently:
/// an older Hub doesn't send the new keys, and any value it doesn't know falls back to the default
/// (packages/protocol DEFAULT_ACCOUNT_SETTINGS).
/// </summary>
public sealed record ListSettings
{
    public static readonly string[] Sorts = ["date", "from", "subject", "size"];
    public static readonly string[] SwipeActions = ["archive", "trash", "read", "flag", "snooze", "none"];

    /// <summary>"date" | "from" | "subject" | "size".</summary>
    public string SortBy { get; init; } = "date";
    /// <summary>"desc" | "asc".</summary>
    public string SortOrder { get; init; } = "desc";
    public bool DateGroups { get; init; } = true;
    /// <summary>0–3 lines of preview under the subject.</summary>
    public int PreviewLines { get; init; } = 2;
    public bool ShowAvatars { get; init; } = true;
    public string SwipeLeft { get; init; } = "archive";
    public string SwipeRight { get; init; } = "read";
    /// <summary>A SwipeAction or "same" (the short swipe's action).</summary>
    public string SwipeLeftLong { get; init; } = "same";
    public string SwipeRightLong { get; init; } = "same";
    /// <summary>"default" (the Gmail-style set) | "outlook" | "off".</summary>
    public string Shortcuts { get; init; } = "default";
    /// <summary>Group messages into conversations; false = one row per message.</summary>
    public bool ConversationView { get; init; } = true;
    /// <summary>"comfortable" | "compact".</summary>
    public string Density { get; init; } = "comfortable";
    public SnoozeTimes SnoozeTimes { get; init; } = SnoozeTimes.Default;
    /// <summary>"rows" | "columns" ("listColumns").</summary>
    public string ListLayout { get; init; } = "rows";
    /// <summary>The table's columns, in the order shown (always with "subject").</summary>
    public IReadOnlyList<string> Columns { get; init; } = State.ColumnModel.Default;

    public bool Compact => Density == "compact";

    /// <summary>Preview lines as shown: compact rows show at most one.</summary>
    public int ShownPreviewLines => Compact ? Math.Min(1, PreviewLines) : PreviewLines;

    /// <summary>The list is ordered by date, newest first (the Hub's default order).</summary>
    public bool DefaultOrder => SortBy == "date" && SortOrder == "desc";

    /// <summary>The action of a long (full) swipe: its own, or the short swipe's when "same".</summary>
    public string LongLeft => SwipeLeftLong == "same" ? SwipeLeft : SwipeLeftLong;
    public string LongRight => SwipeRightLong == "same" ? SwipeRight : SwipeRightLong;

    public static ListSettings From(JsonObject? a)
    {
        a ??= [];
        string Pick(string key, string fallback, params string[] allowed) => RuleModel.Str(a, key) is var v && allowed.Contains(v) ? v : fallback;
        var lines = a["previewLines"] is JsonValue pv && pv.TryGetValue<int>(out var n) && n is >= 0 and <= 3 ? n
            : a["previewLines"] is JsonValue pd && pd.TryGetValue<double>(out var d) && d is >= 0 and <= 3 && d == Math.Floor(d) ? (int)d : 2;
        string[] longs = [.. SwipeActions, "same"];
        return new()
        {
            SortBy = Pick("sortBy", "date", Sorts),
            SortOrder = Pick("sortOrder", "desc", "desc", "asc"),
            DateGroups = RuleModel.Bool(a, "dateGroups", true),
            PreviewLines = lines,
            ShowAvatars = RuleModel.Bool(a, "showAvatars", true),
            SwipeLeft = Pick("swipeLeft", "archive", SwipeActions),
            SwipeRight = Pick("swipeRight", "read", SwipeActions),
            SwipeLeftLong = Pick("swipeLeftLong", "same", longs),
            SwipeRightLong = Pick("swipeRightLong", "same", longs),
            Shortcuts = Pick("shortcuts", "default", "default", "outlook", "off"),
            ConversationView = RuleModel.Bool(a, "conversationView", true),
            Density = Pick("density", "comfortable", "comfortable", "compact"),
            SnoozeTimes = SnoozeTimes.From(a["snoozeTimes"]),
            ListLayout = Pick("listLayout", "rows", "rows", "columns"),
            Columns = State.ColumnModel.Normalize(a["listColumns"] is JsonArray cols
                ? cols.Select(c => c is JsonValue v && v.TryGetValue<string>(out var id) ? id : "").ToList() : null),
        };
    }
}
