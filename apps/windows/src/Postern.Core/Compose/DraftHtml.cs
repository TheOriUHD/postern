using System.Text.RegularExpressions;

namespace Postern.Core.Compose;

/// <summary>
/// The parts of a draft's HTML: the user's text, the signature block, the quoted original.
/// <paramref name="SignatureBelow"/>: the signature goes after the quote (bottom-posting).
/// </summary>
public sealed record DraftParts(string Body, string? Signature, string Quote, bool SignatureRemoved = false, bool SignatureBelow = false);

/// <summary>
/// Draft HTML layout [text][signature][quote] (or [text][quote][signature] when the identity puts
/// the signature below the quote in replies), ported from apps/web/src/features/compose/draftHtml.ts
/// so every client writes the same HTML: the editor holds only the text; the signature and the
/// quoted original are kept aside, so switching the sender swaps the signature and the quote is
/// sent exactly as it arrived. Markers are the Hub's (hub/internal/mail/compose/prefill.go).
/// </summary>
public static partial class DraftHtml
{
    public const string EmptyBody = "<p></p>";
    public const string SigOpen = "<div class=\"mc-signature\" data-mc-signature=\"1\" data-signature=\"1\">";
    public const string SigRemoved = "<span data-mc-signature=\"none\"></span>";
    public const string QuoteOpen = "<div data-quote=\"1\">";

    private static readonly HashSet<string> Void = ["area", "base", "br", "col", "embed", "hr", "img", "input", "link", "meta", "param", "source", "track", "wbr"];
    private static readonly HashSet<string> RawText = ["script", "style", "textarea", "title"];

    private record struct TopNode(int Start, int End, string? Tag, string Open);

    private static int TagEnd(string html, int from)
    {
        var quote = '\0';
        for (var i = from + 1; i < html.Length; i++)
        {
            var ch = html[i];
            if (quote != '\0') { if (ch == quote) quote = '\0'; }
            else if (ch is '"' or '\'') quote = ch;
            else if (ch == '>') return i + 1;
        }
        return html.Length;
    }

    private static bool StartsTag(string html, int i) => i < html.Length && (char.IsAsciiLetter(html[i]) || html[i] is '!' or '/' or '?');

    [GeneratedRegex(@"^<([a-zA-Z][^\s/>]*)")] private static partial Regex TagName();
    [GeneratedRegex(@"/>$")] private static partial Regex SelfClosing();

    /// <summary>Top-level nodes in order. <paramref name="visit"/> returns false to stop, true (on a peek) to skip the element.</summary>
    private static void EachTopNode(string html, Func<TopNode, bool?> visit)
    {
        var i = 0;
        var n = html.Length;
        while (i < n)
        {
            if (html[i] != '<' || !StartsTag(html, i + 1))
            {
                var j = html.IndexOf('<', i + 1);
                while (j >= 0 && !StartsTag(html, j + 1)) j = html.IndexOf('<', j + 1);
                var end = j < 0 ? n : j;
                if (visit(new TopNode(i, end, null, "")) == false) return;
                i = end;
                continue;
            }
            if (string.CompareOrdinal(html, i, "<!--", 0, 4) == 0)
            {
                var close = html.IndexOf("-->", i + 4, StringComparison.Ordinal);
                var end = close < 0 ? n : close + 3;
                if (visit(new TopNode(i, end, null, "")) == false) return;
                i = end;
                continue;
            }
            if (html[i + 1] is '/' or '!' or '?')
            {
                i = TagEnd(html, i);
                continue;
            }
            var start = i;
            var openEnd = TagEnd(html, i);
            var open = html[i..openEnd];
            var tag = TagName().Match(open) is { Success: true } m ? m.Groups[1].Value.ToLowerInvariant() : "";
            var peek = visit(new TopNode(start, -1, tag, open));
            if (peek == false) return;
            var endAt = openEnd;
            if (!Void.Contains(tag) && !SelfClosing().IsMatch(open))
            {
                var depth = 1;
                var k = openEnd;
                var raw = RawText.Contains(tag) ? tag : "";
                var lower = html.ToLowerInvariant();
                while (k < n && depth > 0)
                {
                    if (raw.Length > 0)
                    {
                        var close = lower.IndexOf("</" + raw, k, StringComparison.Ordinal);
                        if (close < 0) { k = n; break; }
                        k = TagEnd(html, close);
                        depth--;
                        raw = "";
                        continue;
                    }
                    var lt = html.IndexOf('<', k);
                    if (lt < 0) { k = n; break; }
                    if (string.CompareOrdinal(html, lt, "<!--", 0, 4) == 0)
                    {
                        var close = html.IndexOf("-->", lt + 4, StringComparison.Ordinal);
                        k = close < 0 ? n : close + 3;
                        continue;
                    }
                    var next = lt + 1 < n ? html[lt + 1] : '\0';
                    if (next == '/')
                    {
                        depth--;
                        k = TagEnd(html, lt);
                        continue;
                    }
                    if (!char.IsAsciiLetter(next)) { k = lt + 1; continue; }
                    var e = TagEnd(html, lt);
                    var inner = html[lt..e];
                    var name = TagName().Match(inner) is { Success: true } mm ? mm.Groups[1].Value.ToLowerInvariant() : "";
                    k = e;
                    if (Void.Contains(name) || SelfClosing().IsMatch(inner)) continue;
                    depth++;
                    if (RawText.Contains(name)) raw = name;
                }
                endAt = k;
            }
            i = endAt;
            if (peek == true) continue;
            if (visit(new TopNode(start, endAt, tag, open)) == false) return;
        }
    }

    [GeneratedRegex(@"\sdata-(?:mc-)?signature(?=[\s=>/])", RegexOptions.IgnoreCase)] private static partial Regex SignatureAttr();
    [GeneratedRegex(@"\sdata-(?:quote|mc-tail)(?=[\s=>/])", RegexOptions.IgnoreCase)] private static partial Regex QuoteAttr();
    [GeneratedRegex(@"\sclass\s*=\s*([""'])(?:(?!\1).)*\b(?:mc-quote|mc-forward|gmail_quote)\b", RegexOptions.IgnoreCase)] private static partial Regex QuoteClass();
    [GeneratedRegex(@"wrote:|\bschrieb\b.*:\s*$|forwarded message|weitergeleitete nachricht", RegexOptions.IgnoreCase)] private static partial Regex Attribution();
    [GeneratedRegex("data-(?:mc-)?signature|data-quote|data-mc-tail|mc-quote|mc-forward|gmail_quote|<blockquote", RegexOptions.IgnoreCase)] private static partial Regex AnyMarker();
    [GeneratedRegex(@"^<p>\s*<br\s*/?>\s*</p>$", RegexOptions.IgnoreCase)] private static partial Regex EmptyParagraph();
    [GeneratedRegex("<[^>]*>")] private static partial Regex Tags();

    private static bool IsSignatureTag(string open) => SignatureAttr().IsMatch(open);
    public static bool IsQuoteTag(string open) => QuoteAttr().IsMatch(open) || QuoteClass().IsMatch(open);

    private static string InnerOf(string outer)
    {
        var openEnd = TagEnd(outer, 0);
        var close = outer.LastIndexOf("</", StringComparison.Ordinal);
        return close >= openEnd ? outer[openEnd..close] : "";
    }

    private static string CleanBody(string html)
    {
        var body = html.Trim();
        if (body.Length == 0 || body == EmptyBody || EmptyParagraph().IsMatch(body)) return EmptyBody;
        return body;
    }

    /// <param name="reply">The draft answers or forwards a message: only then is a bare "… wrote:" line plus blockquote the quote.</param>
    public static DraftParts Split(string? html, bool reply = false)
    {
        if (string.IsNullOrWhiteSpace(html)) return new DraftParts(EmptyBody, null, "");
        if (!AnyMarker().IsMatch(html)) return new DraftParts(CleanBody(html), null, "");

        var bodyEnd = html.Length;
        string? signature = null;
        var signatureRemoved = false;
        var sigEnd = -1;
        var quoteStart = -1;
        var belowStart = -1;
        var belowEnd = -1;
        TopNode? prev = null;
        var attributed = -1;

        EachTopNode(html, node =>
        {
            if (node.Tag is null)
            {
                if (node.End >= 0 && html[node.Start..node.End].Trim().Length > 0) prev = node;
                return null;
            }
            if (node.End < 0)
            {
                if (quoteStart < 0 && IsQuoteTag(node.Open))
                {
                    quoteStart = node.Start;
                    // A signature before the quote: done. Else one may follow the quote.
                    return sigEnd >= 0 ? false : true;
                }
                return null;
            }
            if (quoteStart >= 0)
            {
                // After the quote: a signature block here is a bottom-posted one.
                if (IsSignatureTag(node.Open))
                {
                    var inner = InnerOf(html[node.Start..node.End]).Trim();
                    if (inner.Length > 0) signature = inner;
                    else signatureRemoved = true;
                    belowStart = node.Start;
                    belowEnd = node.End;
                    return false;
                }
                return null;
            }
            if (sigEnd < 0 && IsSignatureTag(node.Open))
            {
                var inner = InnerOf(html[node.Start..node.End]).Trim();
                if (inner.Length > 0) signature = inner;
                else signatureRemoved = true;
                bodyEnd = node.Start;
                sigEnd = node.End;
                return null;
            }
            if (reply && sigEnd < 0 && attributed < 0 && node.Tag == "blockquote")
            {
                if (prev is { } before && before.End >= 0 && Attribution().IsMatch(Tags().Replace(html[before.Start..before.End], " "))) attributed = before.Start;
            }
            prev = node;
            return null;
        });

        var quote = "";
        if (belowStart >= 0)
        {
            quote = html[quoteStart..belowStart].Trim();
            // Anything after the signature stays with the quote.
            var tail = html[belowEnd..].Trim();
            if (tail.Length > 0) quote += tail;
            return new DraftParts(CleanBody(html[..quoteStart]), signature, quote, signatureRemoved, SignatureBelow: true);
        }
        if (quoteStart >= 0)
        {
            quote = html[quoteStart..].Trim();
            if (sigEnd < 0) bodyEnd = quoteStart;
            else
            {
                var between = html[sigEnd..quoteStart].Trim();
                if (between.Length > 0) quote = between + quote;
            }
        }
        else if (sigEnd >= 0)
        {
            var rest = html[sigEnd..].Trim();
            if (rest.Length > 0) quote = QuoteOpen + rest + "</div>";
        }
        else if (attributed >= 0)
        {
            bodyEnd = attributed;
            quote = QuoteOpen + html[attributed..].Trim() + "</div>";
        }
        return new DraftParts(CleanBody(html[..bodyEnd]), signature, quote, signatureRemoved);
    }

    public static string Join(DraftParts p)
    {
        var sig = p.SignatureRemoved ? SigRemoved : p.Signature is { Length: > 0 } s ? SigOpen + s + "</div>" : "";
        // Below the quote only when there is one; without a quote both orders are the same.
        return p.SignatureBelow && p.Quote.Length > 0 ? p.Body + p.Quote + sig : p.Body + sig + p.Quote;
    }

    [GeneratedRegex(@"(<img[^>]*?\ssrc="")([^""]+)("")")] private static partial Regex ImgSrc();

    /// <summary>Replace display URLs of inline images with cid: references (and back).</summary>
    public static string MapImageSources(string html, IReadOnlyDictionary<string, string> map)
    {
        if (map.Count == 0) return html;
        return ImgSrc().Replace(html, m =>
        {
            var src = m.Groups[2].Value;
            return map.TryGetValue(src, out var to) || map.TryGetValue(src.Replace("&amp;", "&", StringComparison.Ordinal), out to)
                ? m.Groups[1].Value + to + m.Groups[3].Value
                : m.Value;
        });
    }

    [GeneratedRegex(@"<(script|style)[^>]*>[\s\S]*?</\1>", RegexOptions.IgnoreCase)] private static partial Regex ScriptStyle();
    [GeneratedRegex(@"<br\s*/?>", RegexOptions.IgnoreCase)] private static partial Regex Br();
    [GeneratedRegex(@"</(p|div|li|h[1-6]|blockquote|tr)>", RegexOptions.IgnoreCase)] private static partial Regex BlockEnd();
    [GeneratedRegex(@"<li[^>]*>", RegexOptions.IgnoreCase)] private static partial Regex LiOpen();
    [GeneratedRegex(@"\n{3,}")] private static partial Regex ManyNewlines();

    /// <summary>Plain text of HTML (web htmlToText): line breaks for blocks, bullets for list items.</summary>
    public static string ToText(string html)
    {
        var s = ScriptStyle().Replace(html, "");
        s = Br().Replace(s, "\n");
        s = BlockEnd().Replace(s, "\n");
        s = LiOpen().Replace(s, "• ");
        s = Tags().Replace(s, "");
        s = s.Replace("&nbsp;", " ", StringComparison.Ordinal).Replace("&lt;", "<", StringComparison.Ordinal).Replace("&gt;", ">", StringComparison.Ordinal)
            .Replace("&quot;", "\"", StringComparison.Ordinal).Replace("&#39;", "'", StringComparison.Ordinal).Replace("&amp;", "&", StringComparison.Ordinal);
        return ManyNewlines().Replace(s, "\n\n").Trim();
    }

    /// <summary>Plain text to paragraphs (web textToHtml).</summary>
    public static string FromText(string text)
    {
        static string Esc(string s) => s.Replace("&", "&amp;", StringComparison.Ordinal).Replace("<", "&lt;", StringComparison.Ordinal).Replace(">", "&gt;", StringComparison.Ordinal);
        return string.Concat(Regex.Split(text.Replace("\r\n", "\n", StringComparison.Ordinal), @"\n{2,}").Select(p => "<p>" + Esc(p).Replace("\n", "<br>", StringComparison.Ordinal) + "</p>"));
    }
}
