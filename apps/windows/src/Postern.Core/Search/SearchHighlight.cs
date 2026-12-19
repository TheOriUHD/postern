using System.Text.RegularExpressions;

namespace Postern.Core.Search;

/// <summary>A piece of a row's text: marked when it matches a search word.</summary>
public sealed record TextPart(string Text, bool Hit);

/// <summary>
/// Which words of a search are marked in the result rows (web features/mail/searchModel.ts
/// <c>searchTerms</c> and <c>highlightParts</c>).
/// </summary>
public static partial class SearchModel
{
    private static readonly HashSet<string> ValueOperators = ["subject", "body"];

    /// <summary>
    /// The words of a query worth marking in a result row's subject and snippet: free words, quoted
    /// phrases and the values of subject: and body:. Negated terms, OR / AND, and every other
    /// operator (from:, has:attachment, before:2026-01-01…) are left out. Lower-cased, longest
    /// first, without duplicates.
    /// </summary>
    public static List<string> SearchTerms(string? q)
    {
        if (string.IsNullOrEmpty(q)) return [];
        var seen = new HashSet<string>(StringComparer.Ordinal);
        var list = new List<string>();
        foreach (Match m in TermToken().Matches(q))
        {
            var negated = m.Groups[1].Value == "-";
            var op = m.Groups[2].Success ? m.Groups[2].Value.ToLowerInvariant() : null;
            var value = (m.Groups[3].Success ? m.Groups[3].Value : m.Groups[4].Value).Trim();
            if (negated || value.Length == 0) continue;
            if (op is not null && !ValueOperators.Contains(op)) continue;
            if (op is null && AndOr().IsMatch(value)) continue;
            value = Parens().Replace(value, "");
            if (value.StartsWith('@')) value = value[1..];
            if (value.Length < 2) continue;
            var lower = value.ToLowerInvariant();
            if (seen.Add(lower)) list.Add(lower);
        }
        // Stable, like the web's sort: equal lengths keep their order in the query.
        return [.. list.OrderByDescending(t => t.Length)];
    }

    /// <summary>Splits <paramref name="text"/> into plain and matching parts (case-insensitive). One part when nothing matches.</summary>
    public static List<TextPart> HighlightParts(string text, IReadOnlyList<string> terms)
    {
        if (string.IsNullOrEmpty(text) || terms.Count == 0) return [new TextPart(text ?? "", false)];
        var lower = text.ToLowerInvariant();
        var parts = new List<TextPart>();
        var pos = 0;
        while (pos < text.Length)
        {
            int at = -1, len = 0;
            foreach (var term in terms)
            {
                if (term.Length == 0) continue;
                var i = lower.IndexOf(term, pos, StringComparison.Ordinal);
                // Earliest match wins; at the same place the longer term (they are sorted longest first).
                if (i >= 0 && (at < 0 || i < at))
                {
                    at = i;
                    len = term.Length;
                }
            }
            if (at < 0) break;
            if (at > pos) parts.Add(new TextPart(text[pos..at], false));
            parts.Add(new TextPart(text.Substring(at, len), true));
            pos = at + len;
        }
        if (pos < text.Length) parts.Add(new TextPart(text[pos..], false));
        return parts.Count > 0 ? parts : [new TextPart(text, false)];
    }

    /// <summary>The marked ranges of <paramref name="text"/> as (start, length), for a text highlighter.</summary>
    public static List<(int Start, int Length)> HighlightRanges(string text, IReadOnlyList<string> terms)
    {
        var ranges = new List<(int, int)>();
        var at = 0;
        foreach (var p in HighlightParts(text, terms))
        {
            if (p.Hit) ranges.Add((at, p.Text.Length));
            at += p.Text.Length;
        }
        return ranges;
    }

    [GeneratedRegex("(-?)(?:([a-z_]+):)?(?:\"([^\"]*)\"|(\\S+))", RegexOptions.IgnoreCase)]
    private static partial Regex TermToken();

    [GeneratedRegex("^(or|and)$", RegexOptions.IgnoreCase)]
    private static partial Regex AndOr();

    [GeneratedRegex(@"^[()]+|[()]+$")]
    private static partial Regex Parens();
}
