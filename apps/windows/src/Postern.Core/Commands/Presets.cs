using Postern.Core.Localization;

namespace Postern.Core.Commands;

/// <summary>A named moment offered in a time menu (snooze, follow-up, send later).</summary>
public sealed record TimePreset(string Id, string Label, DateTime Local);

/// <summary>Time presets, ported from packages/core/src/util/snooze.ts and the web pickers. All in local time.</summary>
public static class Presets
{
    public const int DefaultHour = 8;

    private static DateTime At(DateTime d, int hour, int minute = 0) => new(d.Year, d.Month, d.Day, hour, minute, 0, d.Kind);

    /// <summary>
    /// Snooze presets relative to <paramref name="now"/>, at the person's snooze times (Settings →
    /// Reading → Snooze times; defaults 08:00, 18:00, Saturday 09:00); ones in the past or redundant
    /// are left out. Later today: +3 h on the hour. This evening: today at the evening time, until an
    /// hour before it. Tomorrow and In a month: the morning time. This weekend: the next weekend day
    /// (two to six days ahead, not on a weekend) at its time. Next week: Monday at the morning time.
    /// </summary>
    public static List<TimePreset> Snooze(DateTime now, Settings.SnoozeTimes? times = null)
    {
        times ??= Settings.SnoozeTimes.Default;
        var (mh, mm) = Settings.SnoozeTimes.Parse(times.Morning);
        var (eh, em) = Settings.SnoozeTimes.Parse(times.Evening);
        var (wh, wm) = Settings.SnoozeTimes.Parse(times.WeekendTime);
        var o = new List<TimePreset>();
        var hour = now.Hour;
        var dow = (int)now.DayOfWeek; // 0 Sun … 6 Sat
        if (hour < 18)
        {
            var later = now.AddHours(3);
            later = new DateTime(later.Year, later.Month, later.Day, later.Hour, 0, 0, later.Kind);
            if (later.Hour >= hour + 2 && later.Day == now.Day) o.Add(new("laterToday", Loc.Get("Preset_LaterToday"), later));
        }
        var evening = At(now, eh, em);
        if (now < evening.AddHours(-1) && o.All(p => p.Local != evening)) o.Add(new("thisEvening", Loc.Get("Preset_ThisEvening"), evening));
        o.Add(new("tomorrow", Loc.Get("Preset_Tomorrow"), At(now.AddDays(1), mh, mm)));
        var toWeekend = ((int)times.WeekendDay - dow + 7) % 7;
        if (now.DayOfWeek is not (DayOfWeek.Saturday or DayOfWeek.Sunday) && toWeekend is >= 2 and <= 6)
            o.Add(new("thisWeekend", Loc.Get("Preset_ThisWeekend"), At(now.AddDays(toWeekend), wh, wm)));
        var toMonday = (8 - dow) % 7;
        if (toMonday == 0) toMonday = 7;
        if (toMonday < 2) toMonday += 7;
        o.Add(new("nextWeek", Loc.Get("Preset_NextWeek"), At(now.AddDays(toMonday), mh, mm)));
        o.Add(new("nextMonth", Loc.Get("Preset_InAMonth"), At(now.AddMonths(1), mh, mm)));
        return o;
    }

    /// <summary>Follow-up presets (web FollowUpPicker): all at 08:00.</summary>
    public static List<TimePreset> FollowUp(DateTime now) =>
    [
        new("tomorrow", Loc.Get("Preset_Tomorrow"), At(now.AddDays(1), DefaultHour)),
        new("3days", Loc.Get("Preset_In3Days"), At(now.AddDays(3), DefaultHour)),
        new("week", Loc.Get("Preset_InAWeek"), At(now.AddDays(7), DefaultHour)),
        new("2weeks", Loc.Get("Preset_In2Weeks"), At(now.AddDays(14), DefaultHour)),
    ];

    /// <summary>Send-later presets (web compose SendLater).</summary>
    public static List<TimePreset> SendLater(DateTime now)
    {
        var o = new List<TimePreset>();
        if (now.Hour < 16) o.Add(new("evening", Loc.Get("Preset_ThisEvening"), At(now, 18)));
        o.Add(new("tomorrowMorning", Loc.Get("Preset_TomorrowMorning"), At(now.AddDays(1), 8)));
        o.Add(new("tomorrowAfternoon", Loc.Get("Preset_TomorrowAfternoon"), At(now.AddDays(1), 13)));
        var toMonday = ((8 - (int)now.DayOfWeek) % 7) is 0 ? 7 : (8 - (int)now.DayOfWeek) % 7;
        o.Add(new("monday", Loc.Get("Preset_MondayMorning"), At(now.AddDays(toMonday), 8)));
        return o;
    }

    /// <summary>
    /// The time next to a preset in a menu: <see cref="Describe"/> without the day when the label
    /// already says it ("Later today" 15:00, "Tomorrow" 08:00, "Next week" Mon 08:00).
    /// </summary>
    public static string Hint(TimePreset p, DateTime now, System.Globalization.CultureInfo? culture = null)
    {
        culture ??= Loc.Culture;
        var sameDay = p.Local.Date == now.Date;
        var nextDay = p.Local.Date == now.Date.AddDays(1);
        // The label already names the day ("Later today", "Tomorrow morning"): show only the time.
        if ((sameDay && p.Id is "laterToday" or "thisEvening" or "evening") || (nextDay && p.Id is "tomorrow" or "tomorrowMorning" or "tomorrowAfternoon"))
            return p.Local.ToString("t", culture);
        return Describe(p.Local, now, culture);
    }

    /// <summary>"Tue 08:00", "Tomorrow 08:00", "Dec 24, 09:00": how a chosen time is said in menus and notes.</summary>
    public static string Describe(DateTime when, DateTime now, System.Globalization.CultureInfo? culture = null)
    {
        culture ??= Loc.Culture;
        var time = when.ToString("t", culture);
        if (when.Date == now.Date) return Loc.Format("Date_TodayTime", time);
        if (when.Date == now.Date.AddDays(1)) return Loc.Format("Date_TomorrowTime", time);
        if (when < now.AddDays(7)) return when.ToString("ddd", culture) + " " + time;
        return when.ToString(Loc.Get(when.Year == now.Year ? "Date_MonthDay" : "Date_MonthDayYear"), culture) + ", " + time;
    }
}
