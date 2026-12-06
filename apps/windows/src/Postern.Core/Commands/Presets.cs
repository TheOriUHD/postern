namespace Postern.Core.Commands;

/// <summary>A named moment offered in a time menu (snooze, follow-up, send later).</summary>
public sealed record TimePreset(string Id, string Label, DateTime Local);

/// <summary>Time presets, ported from packages/core/src/util/snooze.ts and the web pickers. All in local time.</summary>
public static class Presets
{
    public const int DefaultHour = 8;

    private static DateTime At(DateTime d, int hour, int minute = 0) => new(d.Year, d.Month, d.Day, hour, minute, 0, d.Kind);

    /// <summary>Snooze presets relative to <paramref name="now"/>; ones in the past or redundant are left out.</summary>
    public static List<TimePreset> Snooze(DateTime now)
    {
        var o = new List<TimePreset>();
        var hour = now.Hour;
        var dow = (int)now.DayOfWeek; // 0 Sun … 6 Sat
        if (hour < 18)
        {
            var later = now.AddHours(3);
            later = new DateTime(later.Year, later.Month, later.Day, later.Hour, 0, 0, later.Kind);
            if (later.Hour >= hour + 2 && later.Day == now.Day) o.Add(new("laterToday", "Later today", later));
        }
        if (hour < 17) o.Add(new("thisEvening", "This evening", At(now, 18)));
        o.Add(new("tomorrow", "Tomorrow", At(now.AddDays(1), DefaultHour)));
        if (dow is >= 1 and <= 4) o.Add(new("thisWeekend", "This weekend", At(now.AddDays(6 - dow), 9)));
        var toMonday = (8 - dow) % 7;
        if (toMonday == 0) toMonday = 7;
        if (toMonday < 2) toMonday += 7;
        o.Add(new("nextWeek", "Next week", At(now.AddDays(toMonday), DefaultHour)));
        o.Add(new("nextMonth", "In a month", At(now.AddMonths(1), DefaultHour)));
        return o;
    }

    /// <summary>Follow-up presets (web FollowUpPicker): all at 08:00.</summary>
    public static List<TimePreset> FollowUp(DateTime now) =>
    [
        new("tomorrow", "Tomorrow", At(now.AddDays(1), DefaultHour)),
        new("3days", "In 3 days", At(now.AddDays(3), DefaultHour)),
        new("week", "In a week", At(now.AddDays(7), DefaultHour)),
        new("2weeks", "In 2 weeks", At(now.AddDays(14), DefaultHour)),
    ];

    /// <summary>Send-later presets (web compose SendLater).</summary>
    public static List<TimePreset> SendLater(DateTime now)
    {
        var o = new List<TimePreset>();
        if (now.Hour < 16) o.Add(new("evening", "This evening", At(now, 18)));
        o.Add(new("tomorrowMorning", "Tomorrow morning", At(now.AddDays(1), 8)));
        o.Add(new("tomorrowAfternoon", "Tomorrow afternoon", At(now.AddDays(1), 13)));
        var toMonday = ((8 - (int)now.DayOfWeek) % 7) is 0 ? 7 : (8 - (int)now.DayOfWeek) % 7;
        o.Add(new("monday", "Monday morning", At(now.AddDays(toMonday), 8)));
        return o;
    }

    /// <summary>
    /// The time next to a preset in a menu: <see cref="Describe"/> without the day when the label
    /// already says it ("Later today" 15:00, "Tomorrow" 08:00, "Next week" Mon 08:00).
    /// </summary>
    public static string Hint(TimePreset p, DateTime now, System.Globalization.CultureInfo? culture = null)
    {
        var d = Describe(p.Local, now, culture);
        foreach (var day in new[] { "today ", "tomorrow ", "Today ", "Tomorrow " })
            if (d.StartsWith(day, StringComparison.Ordinal) && p.Label.Contains(day.Trim(), StringComparison.OrdinalIgnoreCase)) return d[day.Length..];
        if (d.StartsWith("today ", StringComparison.OrdinalIgnoreCase) && p.Id is "thisEvening" or "evening") return d[6..];
        return d;
    }

    /// <summary>"Tue 08:00", "Tomorrow 08:00", "Dec 24, 09:00": how a chosen time is said in menus and notes.</summary>
    public static string Describe(DateTime when, DateTime now, System.Globalization.CultureInfo? culture = null)
    {
        culture ??= System.Globalization.CultureInfo.CurrentCulture;
        var time = when.ToString("t", culture);
        if (when.Date == now.Date) return "today " + time;
        if (when.Date == now.Date.AddDays(1)) return "tomorrow " + time;
        if (when < now.AddDays(7)) return when.ToString("ddd", culture) + " " + time;
        return when.ToString(when.Year == now.Year ? "MMM d" : "MMM d, yyyy", culture) + ", " + time;
    }
}
