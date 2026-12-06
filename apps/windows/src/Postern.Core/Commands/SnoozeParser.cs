using System.Text.RegularExpressions;

namespace Postern.Core.Commands;

/// <summary>
/// Natural-language times for snooze, follow-up and send later ("tomorrow 9am", "friday at 5pm",
/// "next monday", "in 3 days", "in 2 hours", "dec 24 3pm", "2026-12-24", "today 18:00", "9:30am"),
/// ported from packages/core/src/util/snooze.ts (<c>parseSnooze</c> with its built-in parser
/// <c>parseBasic</c>; the web loads chrono-node for rarer forms, which has no port here). All in
/// local time.
/// </summary>
public static class SnoozeParser
{
    private static readonly string[] Weekdays = ["sun", "mon", "tue", "wed", "thu", "fri", "sat"];
    private static readonly string[] Months = ["jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec"];
    private static readonly Dictionary<string, int> NumberWords = new()
    {
        ["a"] = 1, ["an"] = 1, ["one"] = 1, ["two"] = 2, ["three"] = 3, ["four"] = 4, ["five"] = 5, ["six"] = 6, ["seven"] = 7, ["eight"] = 8, ["nine"] = 9, ["ten"] = 10,
    };

    private static readonly Regex Relative = new(@"^(?:in|after)\s+(\d+|[a-z]+)\s*(min|mins|minute|minutes|h|hr|hrs|hour|hours|d|day|days|w|wk|week|weeks|month|months)$", RegexOptions.CultureInvariant);
    private static readonly Regex Time = new(@"(?:\bat\s+)?\b(\d{1,2})(?::(\d{2}))?\s*(am|pm)\b|(?:\bat\s+)?\b(\d{1,2}):(\d{2})\b|\b(noon|midnight)\b", RegexOptions.CultureInvariant);
    private static readonly Regex Fillers = new(@"\b(on|at|this|the)\b", RegexOptions.CultureInvariant);
    private static readonly Regex Space = new(@"\s+", RegexOptions.CultureInvariant);
    private static readonly Regex Weekday = new(@"^(next\s+)?(sun|mon|tue|wed|thu|fri|sat)[a-z]*$", RegexOptions.CultureInvariant);
    private static readonly Regex MonthDay = new(@"^(jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]*\s+(\d{1,2})(?:st|nd|rd|th)?(?:\s+(\d{4}))?$", RegexOptions.CultureInvariant);
    private static readonly Regex DayMonth = new(@"^(\d{1,2})(?:st|nd|rd|th)?\s+(jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]*(?:\s+(\d{4}))?$", RegexOptions.CultureInvariant);
    private static readonly Regex Iso = new(@"^(\d{4})-(\d{1,2})-(\d{1,2})$", RegexOptions.CultureInvariant);
    private static readonly Regex RelativeUnit = new(@"\b(in|after)\s+\d+\s*(min|minute|minutes|hour|hours|hr|hrs|h)\b", RegexOptions.IgnoreCase | RegexOptions.CultureInvariant);

    private static DateTime At(DateTime d, int hour, int minute = 0) => new(d.Year, d.Month, d.Day, hour, minute, 0, d.Kind);

    /// <summary>JS <c>new Date(y, m, d, h, min)</c> for a month in range: null when the day does not exist in it (Feb 30).</summary>
    private static DateTime? Make(int year, int month0, int day, int hour, int minute)
    {
        if (year < 1 || year > 9999 || month0 is < 0 or > 11 || day < 1 || day > DateTime.DaysInMonth(year, month0 + 1)) return null;
        return new DateTime(year, month0 + 1, day, hour, minute, 0);
    }

    /// <summary>JS <c>setMonth(getMonth() + n)</c>: a day the target month lacks runs over into the next one.</summary>
    private static DateTime AddMonthsLikeJs(DateTime d, int n) =>
        new DateTime(d.Year, d.Month, 1, d.Hour, d.Minute, d.Second, d.Kind).AddMonths(n).AddDays(d.Day - 1).AddTicks(d.Ticks % TimeSpan.TicksPerSecond);

    private sealed record Parsed(DateTime Date, bool Hour);

    private static Parsed? ParseBasic(string text, DateTime now)
    {
        var s = Space.Replace(text.ToLowerInvariant().Replace(',', ' ').Replace('.', ' '), " ").Trim();

        var rel = Relative.Match(s);
        if (rel.Success)
        {
            var word = rel.Groups[1].Value;
            var n = word.All(char.IsAsciiDigit) ? (int.TryParse(word, out var v) ? v : 0) : NumberWords.GetValueOrDefault(word);
            if (n == 0) return null;
            var unit = rel.Groups[2].Value;
            if (unit.StartsWith("min", StringComparison.Ordinal)) return new(now.AddMinutes(n), true);
            if (unit.StartsWith('h')) return new(now.AddHours(n), true);
            if (unit.StartsWith("month", StringComparison.Ordinal)) return new(AddMonthsLikeJs(now, n), false);
            return new(now.AddDays(n * (unit.StartsWith('w') ? 7 : 1)), false);
        }

        int? hour = null;
        var minute = 0;
        var time = Time.Match(s);
        if (time.Success)
        {
            if (time.Groups[6].Success) hour = time.Groups[6].Value == "noon" ? 12 : 0;
            else if (time.Groups[3].Success)
            {
                hour = int.Parse(time.Groups[1].Value) % 12 + (time.Groups[3].Value == "pm" ? 12 : 0);
                minute = time.Groups[2].Success ? int.Parse(time.Groups[2].Value) : 0;
            }
            else
            {
                hour = int.Parse(time.Groups[4].Value);
                minute = int.Parse(time.Groups[5].Value);
            }
            if (hour > 23 || minute > 59) return null;
            s = (s[..time.Index] + " " + s[(time.Index + time.Length)..]).Trim();
        }
        s = Space.Replace(Fillers.Replace(s, " "), " ").Trim();

        DateTime? date = null;
        Match m;
        if (s == "")
        {
            if (hour is not { } h) return null;
            date = now;
            if (At(now, h, minute) <= now) date = now.AddDays(1);
        }
        else if (s == "today") date = now;
        else if (s == "tonight")
        {
            date = now;
            hour ??= 20;
        }
        else if (s is "tomorrow" or "tmrw" or "tmr") date = now.AddDays(1);
        else if (s == "next week") date = now.AddDays(7);
        else if (s == "next month") date = AddMonthsLikeJs(now, 1);
        else if ((m = Weekday.Match(s)).Success)
        {
            var dow = Array.IndexOf(Weekdays, m.Groups[2].Value);
            if (m.Groups[1].Success)
            {
                // "next friday": that weekday in the week after this one.
                var b = now.AddDays(7);
                date = b.AddDays(dow - (int)b.DayOfWeek);
            }
            else
            {
                var ahead = (dow - (int)now.DayOfWeek + 7) % 7;
                date = now.AddDays(ahead == 0 ? 7 : ahead);
            }
        }
        else if ((m = MonthDay.Match(s)).Success || (m = DayMonth.Match(s)).Success)
        {
            var monthFirst = !int.TryParse(m.Groups[1].Value, out _);
            var month = Array.IndexOf(Months, monthFirst ? m.Groups[1].Value : m.Groups[2].Value);
            var day = int.Parse(monthFirst ? m.Groups[2].Value : m.Groups[1].Value);
            var explicitYear = m.Groups[3].Success;
            var year = explicitYear ? int.Parse(m.Groups[3].Value) : now.Year;
            date = Make(year, month, day, now.Hour, now.Minute);
            if (date is null) return null;
            if (!explicitYear && At(date.Value, 23, 59) < now) date = Make(year + 1, month, day, now.Hour, now.Minute) ?? new DateTime(year + 1, 3, 1, now.Hour, now.Minute, 0);
        }
        else if ((m = Iso.Match(s)).Success)
        {
            date = Make(int.Parse(m.Groups[1].Value), int.Parse(m.Groups[2].Value) - 1, int.Parse(m.Groups[3].Value), now.Hour, now.Minute);
            if (date is null) return null;
        }
        if (date is not { } d) return null;
        if (hour is { } hh) d = new DateTime(d.Year, d.Month, d.Day, hh, minute, 0, d.Kind);
        return new(d, hour is not null);
    }

    /// <summary>
    /// Parses a typed time. Day-only expressions mean 08:00 (<see cref="Presets.DefaultHour"/>).
    /// null for text it doesn't understand and for times that are not in the future.
    /// </summary>
    public static DateTime? Parse(string? text, DateTime now)
    {
        var input = (text ?? "").Trim();
        if (input.Length == 0) return null;
        if (ParseBasic(input, now) is not { } parsed) return null;
        var date = parsed.Date;
        var relativeUnit = RelativeUnit.IsMatch(input);
        if (!parsed.Hour && !relativeUnit)
        {
            date = new DateTime(date.Year, date.Month, date.Day, Presets.DefaultHour, 0, 0, date.Kind);
            // "today" with no time and 08:00 already passed: tomorrow morning.
            if (date <= now) date = date.AddDays(1);
        }
        // No seconds: the parser never reads them.
        date = new DateTime(date.Year, date.Month, date.Day, date.Hour, date.Minute, 0, date.Kind);
        return date <= now ? null : date;
    }
}
