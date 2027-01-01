using System.Text.RegularExpressions;

namespace Postern.Core.Rendering;

/// <summary>
/// Links in plain text. The same rule as the web app (core util/textLinks.ts) and the Mac and iOS
/// apps (PosternKit TextLinks): web addresses (with or without "https://" when they start with
/// "www.") and e-mail addresses; punctuation that ends the sentence is not part of the address,
/// and a closing bracket only is when the address opened it.
/// </summary>
public static partial class TextLinks
{
    /// <summary>A stretch of text; <see cref="Href"/> is set when it is a link.</summary>
    public sealed record Piece(string Text, string? Href = null);

    [GeneratedRegex("""(?:https?://|www\.)[^\s<>"。、，；：！？（）「」『』【】]+|[\p{L}\p{N}._%+-]+@[\p{L}\p{N}-]+(?:\.[\p{L}\p{N}-]+)*\.\p{L}{2,}""", RegexOptions.IgnoreCase)]
    private static partial Regex Candidate();

    private static string TrimEnd(string s)
    {
        var end = s.Length;
        while (end > 0)
        {
            var c = s[end - 1];
            if (".,;:!?'’”»*_~|".Contains(c)) { end--; continue; }
            var open = c switch { ')' => '(', ']' => '[', '}' => '{', _ => '\0' };
            if (open != '\0' && s.AsSpan(0, end).Count(c) > s.AsSpan(0, end).Count(open)) { end--; continue; }
            break;
        }
        return s[..end];
    }

    public static List<Piece> Split(string text)
    {
        var pieces = new List<Piece>();
        var at = 0;
        foreach (Match m in Candidate().Matches(text))
        {
            if (m.Index < at) continue;
            var found = m.Value;
            string href;
            var www = found.StartsWith("www.", StringComparison.OrdinalIgnoreCase);
            var scheme = found.StartsWith("http://", StringComparison.OrdinalIgnoreCase) ? 7
                : found.StartsWith("https://", StringComparison.OrdinalIgnoreCase) ? 8 : www ? 4 : 0;
            if (scheme > 0)
            {
                // "awww.example" is not an address.
                if (www && m.Index > 0 && (char.IsLetterOrDigit(text[m.Index - 1]) || "@./-".Contains(text[m.Index - 1]))) continue;
                found = TrimEnd(found);
                if (found.Length <= scheme) continue;
                href = www ? "https://" + found : found;
            }
            else href = "mailto:" + found;
            if (m.Index > at) pieces.Add(new(text[at..m.Index]));
            pieces.Add(new(found, href));
            at = m.Index + found.Length;
        }
        if (at < text.Length) pieces.Add(new(text[at..]));
        return pieces;
    }
}
