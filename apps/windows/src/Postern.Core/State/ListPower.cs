using System.Globalization;
using Postern.Core.Api;
using Postern.Core.Localization;
using Postern.Core.Models;
using Postern.Core.Settings;

namespace Postern.Core.State;

/// <summary>A date header between list rows: its key (for comparing) and what it says.</summary>
public readonly record struct DateBucket(string Key, string Label);

/// <summary>
/// "Today / Yesterday / This Week / Last Week / Earlier This Month / November / 2024" headers in
/// lists sorted by date (batch 2G contract): bucketed on <c>sortKey ?? lastMessageAt</c>, in local time.
/// </summary>
public static class DateGroups
{
    /// <summary>The first day of the week in the culture (Monday in Germany, Sunday in the US).</summary>
    public static DayOfWeek FirstDay(CultureInfo? culture = null) => (culture ?? Loc.Culture).DateTimeFormat.FirstDayOfWeek;

    /// <summary>The bucket of a moment, seen from <paramref name="now"/> (both local).</summary>
    public static DateBucket Bucket(DateTime when, DateTime now, DayOfWeek firstDay, CultureInfo? culture = null)
    {
        culture ??= Loc.Culture;
        var today = now.Date;
        var day = when.Date;
        if (day >= today) return new("today", Loc.Get("ListGroup_Today"));
        if (day == today.AddDays(-1)) return new("yesterday", Loc.Get("ListGroup_Yesterday"));
        var weekStart = today.AddDays(-(((int)today.DayOfWeek - (int)firstDay + 7) % 7));
        if (day >= weekStart) return new("thisWeek", Loc.Get("ListGroup_ThisWeek"));
        if (day >= weekStart.AddDays(-7)) return new("lastWeek", Loc.Get("ListGroup_LastWeek"));
        var monthStart = new DateTime(today.Year, today.Month, 1);
        if (day >= monthStart) return new("thisMonth", Loc.Get("ListGroup_ThisMonth"));
        if (day.Year == today.Year)
            return new($"month:{day:yyyy-MM}", culture.TextInfo.ToTitleCase(day.ToString("MMMM", culture)));
        return new($"year:{day.Year}", day.Year.ToString(CultureInfo.InvariantCulture));
    }

    public static DateBucket Bucket(DateTimeOffset when, DateTime now, DayOfWeek firstDay, CultureInfo? culture = null) =>
        Bucket(when.ToLocalTime().DateTime, now, firstDay, culture);

    /// <summary>The moment a row is grouped by.</summary>
    public static DateTimeOffset KeyOf(ThreadSummary t) => t.SortKey ?? t.LastMessageAt;

    /// <summary>
    /// Where date headers go among rows already in list order: before the first row and wherever
    /// the bucket changes (ascending lists get the same buckets in reverse order). Returned as
    /// (row index, bucket): the header goes right before that row.
    /// </summary>
    public static List<(int Row, DateBucket Bucket)> Headers(IReadOnlyList<DateTimeOffset> rows, DateTime now, DayOfWeek firstDay, CultureInfo? culture = null)
    {
        var o = new List<(int, DateBucket)>();
        string? last = null;
        for (var i = 0; i < rows.Count; i++)
        {
            var b = Bucket(rows[i], now, firstDay, culture);
            if (b.Key == last) continue;
            last = b.Key;
            o.Add((i, b));
        }
        return o;
    }
}

/// <summary>Quick filters of a list (protocol QuickFilter): per window, not synced; several at once all hold.</summary>
public static class QuickFilters
{
    public static readonly string[] All = ["unread", "flagged", "attachments", "tome", "vip"];

    public static string Label(string id) => Loc.Get(id switch
    {
        "unread" => "ListFilter_Unread",
        "flagged" => "ListFilter_Flagged",
        "attachments" => "ListFilter_Attachments",
        "tome" => "ListFilter_ToMe",
        _ => "ListFilter_Vip",
    });

    /// <summary>The filter parameter: known ids in the fixed order, comma separated; null for none.</summary>
    public static string? Param(IEnumerable<string> on)
    {
        var set = on.ToHashSet(StringComparer.Ordinal);
        var list = All.Where(set.Contains).ToList();
        return list.Count == 0 ? null : string.Join(",", list);
    }

    /// <summary>"Filtered by: Unread, Flagged".</summary>
    public static string Caption(IEnumerable<string> on)
    {
        var set = on.ToHashSet(StringComparer.Ordinal);
        return Loc.Format("ListFilter_FilteredBy", string.Join(", ", All.Where(set.Contains).Select(Label)));
    }
}

/// <summary>Apple Mail's flag colours (protocol FLAG_COLORS), by number 0–6.</summary>
public static class FlagColors
{
    public static readonly string[] Hex = ["#ff3b30", "#ff9500", "#ffcc00", "#34c759", "#007aff", "#af52de", "#8e8e93"];

    private static readonly string[] Keys = ["Flag_Red", "Flag_Orange", "Flag_Yellow", "Flag_Green", "Flag_Blue", "Flag_Purple", "Flag_Gray"];

    public static string Name(int color) => Loc.Get(Keys[Clamp(color)]);

    public static string HexOf(int? color) => Hex[Clamp(color ?? 0)];

    /// <summary>The Hub capability for row colours.</summary>
    public const string RowCapability = "threadColor";

    /// <summary>
    /// How strong the row tint is (0–1 opacity of the colour): stronger under the pointer and most
    /// when selected, so all three can be told apart; a little more on a dark background.
    /// </summary>
    public static double RowTint(bool dark, bool hover, bool selected) =>
        (dark ? 0.26 : 0.20) + (selected ? 0.20 : 0) + (hover ? 0.09 : 0);

    public static int Clamp(int color) => color is >= 0 and <= 6 ? color : 0;
}

/// <summary>Flag due dates (Outlook's Today / Tomorrow / This week / Next week), at 17:00 local.</summary>
public static class FlagDue
{
    public const int Hour = 17;

    private static DateTime At(DateTime d) => new(d.Year, d.Month, d.Day, Hour, 0, 0, d.Kind);

    /// <summary>The due-date presets relative to <paramref name="now"/>; ones already past are left out.</summary>
    public static List<Commands.TimePreset> Presets(DateTime now)
    {
        var o = new List<Commands.TimePreset>();
        void Add(string id, string key, DateTime when)
        {
            if (when > now && o.All(p => p.Local != when)) o.Add(new(id, Loc.Get(key), when));
        }
        Add("today", "FlagDue_Today", At(now));
        Add("tomorrow", "FlagDue_Tomorrow", At(now.AddDays(1)));
        var toFriday = ((int)DayOfWeek.Friday - (int)now.DayOfWeek + 7) % 7;
        // On a weekend, "this week" has ended: no entry.
        if (now.DayOfWeek is not (DayOfWeek.Saturday or DayOfWeek.Sunday)) Add("thisWeek", "FlagDue_ThisWeek", At(now.AddDays(toFriday)));
        Add("nextWeek", "FlagDue_NextWeek", At(now.AddDays(toFriday + 7)));
        return o;
    }

    /// <summary>"Due Tue", "Due today", "Due Dec 24" for a row.</summary>
    public static string Label(DateTimeOffset due, DateTime now, CultureInfo? culture = null)
    {
        culture ??= Loc.Culture;
        var d = due.ToLocalTime().DateTime;
        string when;
        if (d.Date == now.Date) when = Loc.Get("FlagDue_TodayShort");
        else if (d.Date == now.Date.AddDays(1)) when = Loc.Get("FlagDue_TomorrowShort");
        else if (d.Date > now.Date && d.Date < now.Date.AddDays(7)) when = d.ToString("ddd", culture);
        else when = d.ToString(Loc.Get(d.Year == now.Year ? "Date_MonthDay" : "Date_MonthDayYear"), culture);
        return Loc.Format("FlagDue_Row", when);
    }

    public static bool Overdue(DateTimeOffset due, DateTimeOffset now) => due < now;
}

/// <summary>List order, quick filters and message lists put together for GET /threads (capability "listPower").</summary>
public static class ListPower
{
    public const string Capability = "listPower";

    /// <summary>
    /// The query with the list's order, filters and unit. Nothing is added unless the Hub has
    /// "listPower": an older Hub would ignore (or refuse) the parameters.
    /// </summary>
    public static ThreadListQuery Apply(ThreadListQuery q, ListSettings s, IEnumerable<string> filters, bool hasCapability)
    {
        if (!hasCapability) return q with { Sort = null, Order = null, Filter = null, Unit = null };
        return q with
        {
            Sort = s.SortBy == "date" ? null : s.SortBy,
            Order = s.SortOrder == "desc" ? null : s.SortOrder,
            Filter = QuickFilters.Param(filters),
            Unit = s.ConversationView ? null : "message",
        };
    }

    /// <summary>Date headers make sense only in lists ordered by date.</summary>
    public static bool ShowDateGroups(ListSettings s, bool hasCapability) => s.DateGroups && (!hasCapability || s.SortBy == "date");

    /// <summary>
    /// The order rows are kept in when one is put back into a loaded list (an undo): negative when
    /// <paramref name="a"/> comes first. Date: by sortKey; sender and subject: A→Z, case-insensitive;
    /// size: smallest first; "desc" reverses. Ties by id, like the Hub.
    /// </summary>
    public static int Compare(ThreadSummary a, ThreadSummary b, string sortBy, string order, CultureInfo? culture = null)
    {
        culture ??= Loc.Culture;
        var c = sortBy switch
        {
            "from" => string.Compare(SenderKey(a), SenderKey(b), culture, CompareOptions.IgnoreCase),
            "subject" => string.Compare(a.Subject, b.Subject, culture, CompareOptions.IgnoreCase),
            "size" => (a.Size ?? 0).CompareTo(b.Size ?? 0),
            _ => DateGroups.KeyOf(a).CompareTo(DateGroups.KeyOf(b)),
        };
        if (c == 0) c = string.CompareOrdinal(a.RowKey, b.RowKey);
        return order == "asc" ? c : -c;
    }

    private static string SenderKey(ThreadSummary t) => string.IsNullOrWhiteSpace(t.LastFrom.Name) ? t.LastFrom.Email : t.LastFrom.Name!;

    /// <summary>The menu text of a sort choice and order: "Newest first", "A to Z", "Largest first".</summary>
    public static string OrderLabel(string sortBy, string order) => Loc.Get((sortBy, order) switch
    {
        ("date", "asc") => "ListSort_OldestFirst",
        ("date", _) => "ListSort_NewestFirst",
        ("size", "asc") => "ListSort_SmallestFirst",
        ("size", _) => "ListSort_LargestFirst",
        (_, "asc") => "ListSort_AToZ",
        _ => "ListSort_ZToA",
    });

    /// <summary>The natural first order of a sort: newest and largest first, names A→Z.</summary>
    public static string NaturalOrder(string sortBy) => sortBy is "from" or "subject" ? "asc" : "desc";

    public static string SortLabel(string sortBy) => Loc.Get(sortBy switch
    {
        "from" => "ListSort_Sender",
        "subject" => "ListSort_Subject",
        "size" => "ListSort_Size",
        _ => "ListSort_Date",
    });
}
