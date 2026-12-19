using System.Net;
using System.Text;

namespace Postern.Core.Compose;

/// <summary>A node of <see cref="HtmlTree"/>: an element (Name set) or a text node (decoded Text).</summary>
internal sealed class HtmlNode
{
    public string? Name;
    public string Text = "";
    public readonly List<KeyValuePair<string, string>> Attrs = [];
    public readonly List<HtmlNode> Children = [];
    public HtmlNode? Parent;

    public bool IsText => Name is null;

    public string? Attr(string name)
    {
        foreach (var a in Attrs)
            if (a.Key == name) return a.Value;
        return null;
    }
}

/// <summary>
/// A small, forgiving HTML parser for the composer's normalizer (<see cref="ComposeHtml"/>): HTML
/// from browsers, Word, Outlook, Gmail and other mail apps, often not well-formed. It follows the
/// parts of the HTML parsing rules that change structure in practice: void elements, raw text
/// (script/style), a paragraph closed by a block, list items, table cells and rows closing their
/// siblings, a leading newline after &lt;pre&gt;, end tags without a start tag ignored.
/// </summary>
internal static class HtmlTree
{
    private static readonly HashSet<string> Void = ["area", "base", "br", "col", "embed", "hr", "img", "input", "link", "meta", "param", "source", "track", "wbr", "basefont", "bgsound", "keygen"];
    /// <summary>Their content is text up to the end tag; all of them are dropped by the normalizer.</summary>
    private static readonly HashSet<string> RawText = ["script", "style", "textarea", "title", "xmp", "noembed", "noframes", "iframe", "noscript", "plaintext"];
    /// <summary>Start tags that close an open &lt;p&gt;.</summary>
    private static readonly HashSet<string> ClosesP =
    [
        "address", "article", "aside", "blockquote", "center", "details", "dialog", "dir", "div", "dl", "fieldset", "figcaption", "figure",
        "footer", "form", "h1", "h2", "h3", "h4", "h5", "h6", "header", "hgroup", "hr", "main", "menu", "nav", "ol", "p", "pre", "section",
        "summary", "table", "ul", "listing",
    ];
    private static readonly HashSet<string> Headings = ["h1", "h2", "h3", "h4", "h5", "h6"];

    public static HtmlNode Parse(string html)
    {
        var root = new HtmlNode { Name = "#root" };
        var stack = new List<HtmlNode> { root };
        HtmlNode Current() => stack[^1];
        var n = html.Length;
        var i = 0;
        while (i < n)
        {
            var lt = html.IndexOf('<', i);
            if (lt < 0)
            {
                AddText(Current(), html[i..]);
                break;
            }
            if (lt > i) AddText(Current(), html[i..lt]);
            if (lt + 1 >= n)
            {
                AddText(Current(), "<");
                break;
            }
            var c = html[lt + 1];
            if (string.CompareOrdinal(html, lt, "<!--", 0, 4) == 0)
            {
                var close = html.IndexOf("-->", lt + 4, StringComparison.Ordinal);
                i = close < 0 ? n : close + 3;
                continue;
            }
            if (c is '!' or '?')
            {
                // Doctype, CDATA, Office's <![if !supportLists]>: markers only.
                i = TagEnd(html, lt);
                continue;
            }
            if (c == '/')
            {
                var end = TagEnd(html, lt);
                if (lt + 2 < n && char.IsAsciiLetter(html[lt + 2])) EndTag(stack, ReadName(html, lt + 2, out _));
                i = end;
                continue;
            }
            if (!char.IsAsciiLetter(c))
            {
                AddText(Current(), "<");
                i = lt + 1;
                continue;
            }
            var tagEnd = TagEnd(html, lt);
            var name = ReadName(html, lt + 1, out var nameEnd);
            var selfClosing = tagEnd >= 2 && html[tagEnd - 2] == '/' && html[tagEnd - 1] == '>';
            var attrEnd = Math.Max(nameEnd, tagEnd - (selfClosing ? 2 : 1));
            var el = new HtmlNode { Name = name };
            ReadAttributes(html, nameEnd, attrEnd, el.Attrs);
            i = tagEnd;
            if (RawText.Contains(name))
            {
                // Content up to </name> is not markup; these elements are dropped whole.
                if (!selfClosing)
                {
                    var close = IndexOfEndTag(html, name, i);
                    i = close < 0 ? n : TagEnd(html, close);
                }
                Append(Current(), el);
                continue;
            }
            StartTag(stack, el);
            if (Void.Contains(name) || selfClosing) stack.RemoveAt(stack.Count - 1);
            else if (name is "pre" or "listing")
            {
                // A newline right after <pre> is not part of its text.
                if (i < n && html[i] == '\n') i++;
                else if (i + 1 < n && html[i] == '\r' && html[i + 1] == '\n') i += 2;
            }
        }
        return root;
    }

    private static int IndexOfEndTag(string html, string name, int from)
    {
        var k = from;
        while (true)
        {
            var at = html.IndexOf("</", k, StringComparison.Ordinal);
            if (at < 0) return -1;
            if (at + 2 + name.Length <= html.Length && string.Compare(html, at + 2, name, 0, name.Length, StringComparison.OrdinalIgnoreCase) == 0)
            {
                var after = at + 2 + name.Length;
                if (after >= html.Length || !char.IsAsciiLetterOrDigit(html[after])) return at;
            }
            k = at + 2;
        }
    }

    private static string ReadName(string html, int from, out int end)
    {
        var k = from;
        while (k < html.Length && !char.IsWhiteSpace(html[k]) && html[k] is not ('/' or '>')) k++;
        end = k;
        return html[from..k].ToLowerInvariant();
    }

    /// <summary>The index after the tag's closing '&gt;' (quotes in attributes respected).</summary>
    internal static int TagEnd(string html, int from)
    {
        var quote = '\0';
        for (var k = from + 1; k < html.Length; k++)
        {
            var ch = html[k];
            if (quote != '\0')
            {
                if (ch == quote) quote = '\0';
            }
            else if (ch is '"' or '\'' && k > 0 && html[k - 1] is '=' or ' ' or '\t' or '\n') quote = ch;
            else if (ch == '>') return k + 1;
        }
        // An unclosed quote: the tag ends at the next '>'.
        var gt = html.IndexOf('>', from + 1);
        return gt < 0 ? html.Length : gt + 1;
    }

    private static void ReadAttributes(string html, int from, int to, List<KeyValuePair<string, string>> into)
    {
        var k = from;
        while (k < to)
        {
            while (k < to && (char.IsWhiteSpace(html[k]) || html[k] == '/')) k++;
            if (k >= to) break;
            var ns = k;
            while (k < to && !char.IsWhiteSpace(html[k]) && html[k] is not ('=' or '/' or '>')) k++;
            var name = html[ns..k].ToLowerInvariant();
            while (k < to && char.IsWhiteSpace(html[k])) k++;
            var value = "";
            if (k < to && html[k] == '=')
            {
                k++;
                while (k < to && char.IsWhiteSpace(html[k])) k++;
                if (k < to && html[k] is '"' or '\'')
                {
                    var q = html[k];
                    var close = html.IndexOf(q, k + 1);
                    if (close < 0 || close > to) close = to;
                    value = html[(k + 1)..close];
                    k = Math.Min(to, close + 1);
                }
                else
                {
                    var vs = k;
                    while (k < to && !char.IsWhiteSpace(html[k])) k++;
                    value = html[vs..k];
                }
            }
            if (name.Length == 0) { k++; continue; }
            if (into.Any(a => a.Key == name)) continue;
            into.Add(new(name, WebUtility.HtmlDecode(value)));
        }
    }

    private static void AddText(HtmlNode parent, string raw)
    {
        if (raw.Length == 0) return;
        var text = WebUtility.HtmlDecode(raw);
        if (parent.Children.Count > 0 && parent.Children[^1].IsText) parent.Children[^1].Text += text;
        else Append(parent, new HtmlNode { Text = text });
    }

    private static void Append(HtmlNode parent, HtmlNode child)
    {
        child.Parent = parent;
        parent.Children.Add(child);
    }

    /// <summary>Index of the nearest open element named <paramref name="name"/>, not looking past <paramref name="boundary"/> elements.</summary>
    private static int Open(List<HtmlNode> stack, Func<string, bool> name, HashSet<string> boundary)
    {
        for (var k = stack.Count - 1; k > 0; k--)
        {
            var nm = stack[k].Name!;
            if (name(nm)) return k;
            if (boundary.Contains(nm)) return -1;
        }
        return -1;
    }

    private static readonly HashSet<string> ButtonScope = ["table", "td", "th", "caption", "button", "object", "marquee", "applet", "template", "html"];
    private static readonly HashSet<string> ListScope = ["ul", "ol", "table", "td", "th", "caption", "template", "html"];
    private static readonly HashSet<string> TableScope = ["table", "template", "html"];

    private static void StartTag(List<HtmlNode> stack, HtmlNode el)
    {
        var name = el.Name!;
        if (ClosesP.Contains(name) || name is "li")
        {
            var p = Open(stack, n => n == "p", ButtonScope);
            if (p > 0) stack.RemoveRange(p, stack.Count - p);
        }
        if (Headings.Contains(name) && Headings.Contains(stack[^1].Name!)) stack.RemoveAt(stack.Count - 1);
        switch (name)
        {
            case "li":
                {
                    var li = Open(stack, n => n == "li", ListScope);
                    if (li > 0) stack.RemoveRange(li, stack.Count - li);
                    break;
                }
            case "dt" or "dd":
                {
                    var d = Open(stack, n => n is "dt" or "dd", ListScope);
                    if (d > 0) stack.RemoveRange(d, stack.Count - d);
                    break;
                }
            case "td" or "th":
                {
                    var cell = Open(stack, n => n is "td" or "th", ["tr", "table", "template", "html"]);
                    if (cell > 0) stack.RemoveRange(cell, stack.Count - cell);
                    break;
                }
            case "tr":
                {
                    var row = Open(stack, n => n == "tr", ["table", "thead", "tbody", "tfoot", "template", "html"]);
                    if (row > 0) stack.RemoveRange(row, stack.Count - row);
                    break;
                }
            case "thead" or "tbody" or "tfoot":
                {
                    var sec = Open(stack, n => n is "thead" or "tbody" or "tfoot", TableScope);
                    if (sec > 0) stack.RemoveRange(sec, stack.Count - sec);
                    break;
                }
            case "a":
                {
                    var a = Open(stack, n => n == "a", ButtonScope);
                    if (a > 0) stack.RemoveRange(a, stack.Count - a);
                    break;
                }
        }
        Append(stack[^1], el);
        stack.Add(el);
    }

    private static void EndTag(List<HtmlNode> stack, string name)
    {
        if (name == "br")
        {
            Append(stack[^1], new HtmlNode { Name = "br" });
            return;
        }
        var at = Headings.Contains(name)
            ? Open(stack, n => Headings.Contains(n), [])
            : Open(stack, n => n == name, name is "td" or "th" or "tr" or "tbody" or "thead" or "tfoot" or "table" ? TableScope : []);
        if (at > 0) stack.RemoveRange(at, stack.Count - at);
    }

    /// <summary>The text of a subtree, &lt;br&gt; as a newline (for &lt;pre&gt;).</summary>
    public static void TextOf(HtmlNode node, StringBuilder into)
    {
        foreach (var c in node.Children)
        {
            if (c.IsText) into.Append(c.Text);
            else if (c.Name == "br") into.Append('\n');
            else if (!ComposeHtml.IsDropped(c.Name!)) TextOf(c, into);
        }
    }
}
