using System.Globalization;
using System.Text.RegularExpressions;

namespace Postern.Core.Search;

/// <summary>A date filter choice of the Date chip.</summary>
public enum DateRange { Any, PastWeek, PastMonth, PastYear, Custom }

/// <summary>
/// Editing the operator tokens of a query for the filter chips under the search (Gmail style):
/// a chip writes its operator into the query, replacing a token of the same operator, shows as
/// active while the query has one, and clearing it removes the token. Free text, other operators
/// and negated terms (-from:x) stay as they are.
/// </summary>
public static partial class QueryEdit
{
    /// <summary>The has: values the attachment chip owns (has:invite and has:link are left alone).</summary>
    public static readonly IReadOnlyList<string> AttachmentValues = ["attachment", "pdf", "document", "spreadsheet", "presentation", "image"];

    private sealed record Token(int Start, int Length, bool Negated, string? Op, string Value);

    private static IEnumerable<Token> Tokens(string q)
    {
        foreach (Match m in TokenRe().Matches(q))
        {
            var op = m.Groups[2].Success ? m.Groups[2].Value.ToLowerInvariant() : null;
            var value = m.Groups[3].Success ? m.Groups[3].Value : m.Groups[4].Value;
            yield return new Token(m.Index, m.Length, m.Groups[1].Value == "-", op, value);
        }
    }

    /// <summary>The value of the first positive <paramref name="op"/>: token (quotes removed), or null.</summary>
    public static string? Value(string? q, string op, Func<string, bool>? which = null)
    {
        if (string.IsNullOrEmpty(q)) return null;
        op = op.TrimEnd(':').ToLowerInvariant();
        foreach (var t in Tokens(q))
            if (!t.Negated && t.Op == op && t.Value.Length > 0 && (which is null || which(t.Value.ToLowerInvariant())))
                return t.Value;
        return null;
    }

    public static bool Has(string? q, string op, Func<string, bool>? which = null) => Value(q, op, which) is not null;

    /// <summary>
    /// Writes <c>op:value</c> into the query in place of the positive tokens of that operator
    /// (those <paramref name="which"/> accepts), or removes them when <paramref name="value"/> is
    /// null or empty. A new token goes in where the first old one was, else at the end.
    /// </summary>
    public static string Set(string? q, string op, string? value, Func<string, bool>? which = null)
    {
        q ??= "";
        op = op.TrimEnd(':').ToLowerInvariant();
        var hits = Tokens(q).Where(t => !t.Negated && t.Op == op && (which is null || which(t.Value.ToLowerInvariant()))).ToList();
        var token = string.IsNullOrWhiteSpace(value) ? null : op + ":" + SearchModel.Quote(value.Trim());
        var s = q;
        // From the end, so earlier positions stay right.
        for (var i = hits.Count - 1; i >= 0; i--)
        {
            var h = hits[i];
            s = s[..h.Start] + (i == 0 && token is not null ? token : "") + s[(h.Start + h.Length)..];
        }
        if (hits.Count == 0 && token is not null) s = s.TrimEnd() + (s.Trim().Length > 0 ? " " : "") + token;
        return Tidy(s);
    }

    /// <summary>Removes every positive token of <paramref name="op"/>.</summary>
    public static string Remove(string? q, string op, Func<string, bool>? which = null) => Set(q, op, null, which);

    // ─────────────────────────────────────────── the chips ──

    public static string? From(string? q) => Value(q, "from");
    public static string WithFrom(string? q, string? v) => Set(q, "from", v);
    public static string? To(string? q) => Value(q, "to");
    public static string WithTo(string? q, string? v) => Set(q, "to", v);

    private static bool IsAttachmentValue(string v) => AttachmentValues.Contains(v);

    /// <summary>"attachment", "pdf", "document", … or null.</summary>
    public static string? Attachment(string? q) => Value(q, "has", IsAttachmentValue)?.ToLowerInvariant();
    public static string WithAttachment(string? q, string? kind) => Set(q, "has", kind, IsAttachmentValue);

    private static bool IsReadState(string v) => v is "unread" or "read";
    public static bool Unread(string? q) => string.Equals(Value(q, "is", IsReadState), "unread", StringComparison.OrdinalIgnoreCase);
    public static string WithUnread(string? q, bool on) => Set(q, "is", on ? "unread" : null, IsReadState);

    public static string? Folder(string? q) => Value(q, "in");
    public static string WithFolder(string? q, string? v) => Set(q, "in", v);
    public static string? Mailbox(string? q) => Value(q, "mailbox");
    public static string WithMailbox(string? q, string? v) => Set(q, "mailbox", v);

    public static string? After(string? q) => Value(q, "after");
    public static string? Before(string? q) => Value(q, "before");

    /// <summary>The date filter in the query: a preset when after: is exactly a week, month or year before today.</summary>
    public static DateRange Date(string? q, DateOnly today)
    {
        var after = ParseDate(After(q));
        var before = Before(q);
        var relative = Has(q, "newer_than") || Has(q, "older_than");
        if (after is null && before is null && !relative) return DateRange.Any;
        if (before is null && !relative && after is { } a)
        {
            if (a == today.AddDays(-7)) return DateRange.PastWeek;
            if (a == today.AddMonths(-1)) return DateRange.PastMonth;
            if (a == today.AddYears(-1)) return DateRange.PastYear;
        }
        return DateRange.Custom;
    }

    /// <summary>
    /// Sets the date filter: Any removes after:, before:, newer_than: and older_than:; the presets
    /// write after:&lt;date&gt;; Custom writes after: and/or before: from <paramref name="from"/>
    /// and <paramref name="until"/> (before: is exclusive, so the day after <paramref name="until"/>).
    /// </summary>
    public static string WithDate(string? q, DateRange range, DateOnly today, DateOnly? from = null, DateOnly? until = null)
    {
        var s = Remove(Remove(q, "newer_than"), "older_than");
        string? after = null, before = null;
        switch (range)
        {
            case DateRange.PastWeek: after = Iso(today.AddDays(-7)); break;
            case DateRange.PastMonth: after = Iso(today.AddMonths(-1)); break;
            case DateRange.PastYear: after = Iso(today.AddYears(-1)); break;
            case DateRange.Custom:
                if (from is { } f) after = Iso(f);
                if (until is { } u) before = Iso(u.AddDays(1));
                break;
        }
        return Set(Set(s, "after", after), "before", before);
    }

    /// <summary>The custom range's last day (before: minus one day), for the date pickers.</summary>
    public static DateOnly? Until(string? q) => ParseDate(Before(q)) is { } b ? b.AddDays(-1) : null;

    public static DateOnly? ParseDate(string? v) =>
        DateOnly.TryParseExact(v ?? "", ["yyyy-MM-dd", "yyyy/MM/dd", "yyyy-M-d"], CultureInfo.InvariantCulture, DateTimeStyles.None, out var d) ? d : null;

    private static string Iso(DateOnly d) => d.ToString("yyyy-MM-dd", CultureInfo.InvariantCulture);

    // ─────────────────────────────────── search all mail instead ──

    /// <summary><paramref name="q"/> without its place operators (in:, is:starred, is:snoozed, tag:), for "Search all mail instead".</summary>
    public static string Unscoped(string? q)
    {
        if (string.IsNullOrEmpty(q)) return "";
        var s = q;
        foreach (var t in Tokens(q).Where(IsPlace).Reverse())
            s = s[..t.Start] + s[(t.Start + t.Length)..];
        return Tidy(s);
    }

    /// <summary>True when <paramref name="q"/> is limited to a place that "Search all mail instead" can lift (and something is left to search for).</summary>
    public static bool HasScope(string? q) => !string.IsNullOrWhiteSpace(q) && Unscoped(q) != Tidy(q) && Unscoped(q).Length > 0;

    private static bool IsPlace(Token t) => !t.Negated && (t.Op is "in" or "tag" || (t.Op == "is" && t.Value.ToLowerInvariant() is "starred" or "snoozed"));

    private static string Tidy(string s) => Spaces().Replace(s, " ").Trim();

    [GeneratedRegex("(-?)(?:([a-z_]+):)?(?:\"([^\"]*)\"|(\\S+))", RegexOptions.IgnoreCase)]
    private static partial Regex TokenRe();

    [GeneratedRegex(@"\s+")]
    private static partial Regex Spaces();
}
