using System.Globalization;
using Postern.Core.Localization;
using Postern.Core.Models;

namespace Postern.Core.Display;

/// <summary>The words of the invite card: how an event repeats, its conflicts, and the note after an answer.</summary>
public static class InviteText
{
    private static readonly string[] IcalDays = ["SU", "MO", "TU", "WE", "TH", "FR", "SA"];

    /// <summary>
    /// A short summary of an RRULE: "Every week", "Every 2 weeks on Monday, Thursday", "Every month".
    /// Rules it can't put in words come back as plain "Repeats".
    /// </summary>
    public static string RepeatSummary(string? rrule)
    {
        if (string.IsNullOrWhiteSpace(rrule)) return Loc.Get("Invite_Repeats");
        var parts = rrule.Trim().TrimStart().Replace("RRULE:", "", StringComparison.OrdinalIgnoreCase)
            .Split(';', StringSplitOptions.RemoveEmptyEntries | StringSplitOptions.TrimEntries)
            .Select(p => p.Split('=', 2))
            .Where(p => p.Length == 2)
            .GroupBy(p => p[0].ToUpperInvariant())
            .ToDictionary(g => g.Key, g => g.First()[1]);
        var interval = parts.TryGetValue("INTERVAL", out var iv) && int.TryParse(iv, NumberStyles.Integer, CultureInfo.InvariantCulture, out var n) && n > 0 ? n : 1;
        var freq = parts.GetValueOrDefault("FREQ", "").ToUpperInvariant();
        var key = freq switch
        {
            "DAILY" => "Invite_EveryDay",
            "WEEKLY" => "Invite_EveryWeek",
            "MONTHLY" => "Invite_EveryMonth",
            "YEARLY" => "Invite_EveryYear",
            _ => null,
        };
        if (key is null) return Loc.Get("Invite_Repeats");
        var s = Loc.Plural(key, interval);
        if (freq == "WEEKLY" && parts.TryGetValue("BYDAY", out var byday))
        {
            var names = byday.Split(',', StringSplitOptions.RemoveEmptyEntries | StringSplitOptions.TrimEntries)
                .Select(d => Array.IndexOf(IcalDays, d.Length >= 2 ? d[^2..].ToUpperInvariant() : d))
                .Where(i => i >= 0)
                .Distinct()
                .Select(i => Loc.Culture.DateTimeFormat.DayNames[i])
                .ToList();
            if (names.Count > 0) s = Loc.Format("Invite_RepeatsOn", s, string.Join(", ", names));
        }
        return s;
    }

    /// <summary>"Team sync 10:00–11:00" in local time ("all day" for an all-day event).</summary>
    public static string EventText(CalendarBusy e, TimeZoneInfo? zone = null)
    {
        zone ??= TimeZoneInfo.Local;
        var name = string.IsNullOrWhiteSpace(e.Summary) ? Loc.Get("Invite_Busy") : e.Summary!.Trim();
        if (e.AllDay) return Loc.Format("Invite_EventAllDay", name);
        var s = TimeZoneInfo.ConvertTime(e.Start, zone);
        var t = TimeZoneInfo.ConvertTime(e.End, zone);
        return Loc.Format("Invite_EventTime", name, s.ToString("t", Loc.Culture), t.ToString("t", Loc.Culture));
    }

    /// <summary>"Conflicts with: Team sync 10:00–11:00", "No conflicts", or null when there's nothing to say.</summary>
    public static string? ConflictLine(InviteConflicts c, TimeZoneInfo? zone = null)
    {
        if (c.Calendar != "connected" || c.Error is not null) return null;
        if (c.Conflicts.Count == 0) return Loc.Get("Invite_NoConflicts");
        return Loc.Format("Invite_ConflictsWith", string.Join(", ", c.Conflicts.Take(3).Select(e => EventText(e, zone))))
            + (c.Conflicts.Count > 3 ? " " + Loc.Format("Invite_AndMore", c.Conflicts.Count - 3) : "");
    }

    /// <summary>The note after an answer: "Answered: Going · Updated your calendar".</summary>
    public static string AnsweredText(string response, InviteActionResult? r)
    {
        var word = response switch
        {
            "accepted" => Loc.Get("MailInvite_Going"),
            "tentative" => Loc.Get("MailInvite_Maybe"),
            _ => Loc.Get("MailInvite_CantGo"),
        };
        return WithCalendar(Loc.Format("Invite_Answered", word), r);
    }

    public static string ProposedText(InviteActionResult? r) => WithCalendar(Loc.Get("Invite_Proposed"), r);

    public static string RemovedText(InviteActionResult? r) => r?.Calendar switch
    {
        "updated" => Loc.Get("Invite_Removed"),
        "not_found" => Loc.Get("Invite_RemoveNotFound"),
        "not_connected" => Loc.Get("Invite_RemoveNotConnected"),
        "failed" => Loc.Format("Invite_CalendarFailed", r.CalendarError ?? ""),
        _ => Loc.Get("Invite_RemoveUnsupported"),
    };

    private static string WithCalendar(string s, InviteActionResult? r) => r?.Calendar switch
    {
        "updated" => s + " · " + Loc.Get("Invite_CalendarUpdated"),
        "failed" => s + " · " + Loc.Format("Invite_CalendarFailed", r.CalendarError ?? ""),
        _ => s,
    };
}
