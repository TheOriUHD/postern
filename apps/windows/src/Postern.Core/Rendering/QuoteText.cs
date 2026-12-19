using System.Text.RegularExpressions;

namespace Postern.Core.Rendering;

/// <summary>
/// The quoted history at the end of a plain-text message (contract 2D §1). The Hub sends
/// <c>quoteLine</c>; when it didn't (an older Hub), the app finds the trailing run of "&gt;" lines,
/// with the "On … wrote:" / "Am … schrieb …:" line above it, or an Outlook "Original Message"
/// block. A quote that would be the whole message is never folded.
/// </summary>
public static partial class QuoteText
{
    /// <summary>The 0-based line where the trailing quoted history starts, or null.</summary>
    public static int? Detect(string? text)
    {
        if (string.IsNullOrEmpty(text)) return null;
        var lines = text.Split('\n');
        // Outlook and friends: everything from the separator on is the earlier message.
        for (var i = 0; i < lines.Length; i++)
            if (OriginalMessage().IsMatch(lines[i].Trim()) || (OutlookFrom().IsMatch(lines[i].Trim()) && i + 1 < lines.Length && OutlookSent().IsMatch(lines[i + 1].Trim())))
                return Visible(lines, i) ? i : null;
        var end = lines.Length - 1;
        while (end >= 0 && lines[end].Trim().Length == 0) end--;
        if (end < 0 || !IsQuoted(lines[end])) return null;
        var start = end;
        while (start > 0 && (IsQuoted(lines[start - 1]) || lines[start - 1].Trim().Length == 0)) start--;
        while (start < end && lines[start].Trim().Length == 0) start++;
        // The attribution line above ("On Mon, Sam wrote:"), which some clients wrap onto two lines.
        var above = start - 1;
        while (above >= 0 && lines[above].Trim().Length == 0) above--;
        if (above >= 0 && Attribution().IsMatch(lines[above].Trim()))
        {
            start = above;
            if (above > 0 && !lines[above].TrimStart().StartsWith("On ", StringComparison.Ordinal) && !lines[above].TrimStart().StartsWith("Am ", StringComparison.Ordinal)
                && AttributionStart().IsMatch(lines[above - 1].Trim()))
                start = above - 1;
        }
        return Visible(lines, start) ? start : null;
    }

    /// <summary>
    /// The text before the quote and the quote itself, from the Hub's <paramref name="quoteLine"/>
    /// (or <see cref="Detect"/> when null). Quoted is null when there is nothing to fold.
    /// </summary>
    public static (string Visible, string? Quoted) Split(string text, int? quoteLine)
    {
        var lines = text.Split('\n');
        var q = quoteLine ?? Detect(text);
        if (q is not { } at || at <= 0 || at >= lines.Length || !Visible(lines, at)) return (text, null);
        return (string.Join('\n', lines[..at]).TrimEnd('\r', '\n', ' '), string.Join('\n', lines[at..]));
    }

    private static bool Visible(string[] lines, int before)
    {
        for (var i = 0; i < before; i++)
            if (lines[i].Trim().Length > 0) return true;
        return false;
    }

    private static bool IsQuoted(string line) => line.TrimStart().StartsWith('>');

    [GeneratedRegex("""^-{2,}\s*(Original Message|Ursprüngliche Nachricht|Originalnachricht|Forwarded message|Weitergeleitete Nachricht)\s*-{2,}$""", RegexOptions.IgnoreCase)]
    private static partial Regex OriginalMessage();

    [GeneratedRegex("""^(From|Von):\s+\S""")]
    private static partial Regex OutlookFrom();

    [GeneratedRegex("""^(Sent|Gesendet|Date|Datum):\s+\S""")]
    private static partial Regex OutlookSent();

    [GeneratedRegex("""(wrote|schrieb|a écrit|escribió|scrisse|schreef)[^:]{0,80}:$|^(On|Am)\s.{4,200}:$""", RegexOptions.IgnoreCase)]
    private static partial Regex Attribution();

    [GeneratedRegex("""^(On|Am)\s""")]
    private static partial Regex AttributionStart();
}
