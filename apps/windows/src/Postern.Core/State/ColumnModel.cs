using System.Text.Json.Nodes;

namespace Postern.Core.State;

/// <summary>Where one column sits in the table.</summary>
public readonly record struct ColumnSlot(string Id, double X, double Width);

/// <summary>
/// The column layout of the mail list (capability "listColumns"): which columns show, in what order
/// and how wide. Order and visibility sync (settings.account.listColumns); widths stay on this device.
/// The unread dot always comes first and is not a column of the setting; subject takes the leftover.
/// </summary>
public static class ColumnModel
{
    public const string Capability = "listColumns";
    public const string Dot = "dot", Flag = "flag", Attachment = "attachment", From = "from", Subject = "subject",
        Tags = "tags", Date = "date", Mailbox = "mailbox", Size = "size";

    public static readonly IReadOnlyList<string> All = [Flag, Attachment, From, Subject, Tags, Date, Mailbox, Size];
    public static readonly IReadOnlyList<string> Default = [Flag, Attachment, From, Subject, Tags, Date, Mailbox];

    /// <summary>The narrowest a table gets; under this list width the list shows rows.</summary>
    public const double RowsBelow = 380;

    /// <summary>Under this list width a column is left out: the subject needs the room more.</summary>
    private static double LeavesBelow(string id) => id switch { Mailbox => 760, Size => 700, Tags => 640, Attachment => 480, Flag => 440, _ => 0 };
    public const double DotWidth = 20, SubjectMin = 140;

    /// <summary>Columns nobody has resized give way until the subject has this much (web SUBJECT_COMFORT;
    /// a little more here, as the sender column is wider).</summary>
    public const double SubjectComfort = 220;

    /// <summary>Known ids, each once, subject always among them (the default when nothing is usable).</summary>
    public static IReadOnlyList<string> Normalize(IEnumerable<string>? ids)
    {
        var list = (ids ?? []).Where(All.Contains).Distinct().ToList();
        if (list.Count == 0) return Default;
        if (!list.Contains(Subject))
        {
            var at = list.IndexOf(From);
            list.Insert(at < 0 ? list.Count : at + 1, Subject);
        }
        return list;
    }

    /// <summary>Switches a column on or off (subject stays). A column switched on goes where the default order has it.</summary>
    public static IReadOnlyList<string> Toggle(IReadOnlyList<string> order, string id)
    {
        var list = Normalize(order).ToList();
        if (id == Subject || !All.Contains(id)) return list;
        if (list.Remove(id)) return list;
        var rank = All.ToList().IndexOf(id);
        var after = list.FindLastIndex(x => All.ToList().IndexOf(x) < rank);
        list.Insert(after + 1, id);
        return list;
    }

    /// <summary>Moves a column in front of <paramref name="before"/> (null: to the end).</summary>
    public static IReadOnlyList<string> Move(IReadOnlyList<string> order, string id, string? before)
    {
        var list = Normalize(order).ToList();
        if (id == before || !list.Remove(id)) return Normalize(order);
        var at = before is null ? -1 : list.IndexOf(before);
        list.Insert(at < 0 ? list.Count : at, id);
        return list;
    }

    /// <summary>The columns on screen at this list width (the setting itself is not changed).</summary>
    public static IReadOnlyList<string> Shown(IReadOnlyList<string> order, double listWidth) =>
        order.Where(c => listWidth >= LeavesBelow(c)).ToList();

    /// <summary>Flag and paperclip of a list too narrow for their columns: they stand behind the subject.</summary>
    public static IReadOnlySet<string> BesideSubject(IReadOnlyList<string> order, double listWidth) =>
        order.Where(c => c is Flag or Attachment && listWidth < LeavesBelow(c)).ToHashSet();

    public static double DefaultWidth(string id) => id switch
    {
        Flag or Attachment => 30,
        From => 180,
        Tags => 110,
        Date => 90,
        Mailbox => 150,
        Size => 76,
        _ => 240,
    };

    public static double MinWidth(string id) => id switch
    {
        Flag or Attachment => 26,
        Subject => SubjectMin,
        Date => 64,
        Size => 56,
        _ => 72,
    };

    public const double MaxWidth = 600;

    public static double Clamp(string id, double width) => Math.Clamp(width, MinWidth(id), MaxWidth);

    /// <summary>
    /// Positions for the unread dot and the shown columns. Subject takes what is left. Columns at their
    /// default width give way so it keeps a comfortable width; when it would be less than its minimum,
    /// every other column gives way down to its own.
    /// </summary>
    public static IReadOnlyList<ColumnSlot> Layout(IReadOnlyList<string> shown, IReadOnlyDictionary<string, double>? widths, double total)
    {
        var w = shown.ToDictionary(id => id, id => id == Subject ? SubjectMin
            : Clamp(id, widths is not null && widths.TryGetValue(id, out var v) ? v : DefaultWidth(id)));
        void GiveWay(double over, List<string> ids)
        {
            var slack = ids.Sum(id => w[id] - MinWidth(id));
            if (over <= 0 || slack <= 0) return;
            var take = Math.Min(1, over / slack);
            foreach (var id in ids) w[id] -= (w[id] - MinWidth(id)) * take;
        }
        var others = shown.Where(id => id != Subject).ToList();
        if (w.ContainsKey(Subject))
            GiveWay(w.Values.Sum() - SubjectMin + SubjectComfort + DotWidth - total, others.Where(id => widths?.ContainsKey(id) != true).ToList());
        GiveWay(w.Values.Sum() + DotWidth - total, others);
        if (w.ContainsKey(Subject)) w[Subject] = Math.Max(0, total - DotWidth - w.Where(x => x.Key != Subject).Sum(x => x.Value));
        var slots = new List<ColumnSlot> { new(Dot, 0, DotWidth) };
        var x = DotWidth;
        foreach (var id in shown)
        {
            slots.Add(new ColumnSlot(id, x, w[id]));
            x += w[id];
        }
        return slots;
    }

    /// <summary>
    /// Which column a drag on the boundary after <paramref name="index"/> resizes, and in which
    /// direction: left of subject the column before the boundary, else the one after it.
    /// Null for a boundary that can't move (the table's right edge after subject).
    /// </summary>
    public static (string Id, int Sign)? ResizeTarget(IReadOnlyList<string> shown, int index)
    {
        var subject = shown.ToList().IndexOf(Subject);
        if (index < 0 || index >= shown.Count) return null;
        if (subject < 0 || index < subject) return (shown[index], 1);
        return index + 1 < shown.Count ? (shown[index + 1], -1) : null;
    }

    // ── widths on this device ──

    public static Dictionary<string, double> ParseWidths(string? json)
    {
        var map = new Dictionary<string, double>();
        try
        {
            if (string.IsNullOrWhiteSpace(json) || JsonNode.Parse(json) is not JsonObject o) return map;
            foreach (var (id, n) in o)
                if (All.Contains(id) && id != Subject && n is JsonValue v && v.TryGetValue<double>(out var width) && double.IsFinite(width))
                    map[id] = Clamp(id, width);
        }
        catch (System.Text.Json.JsonException)
        {
        }
        return map;
    }

    public static string WriteWidths(IReadOnlyDictionary<string, double> widths) =>
        new JsonObject(widths.OrderBy(x => x.Key, StringComparer.Ordinal).Select(x => KeyValuePair.Create(x.Key, (JsonNode?)Math.Round(x.Value)))).ToJsonString();
}
