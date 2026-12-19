using System.Globalization;
using System.Text;

namespace Postern.Core.Compose;

/// <summary>
/// The one HTML subset every Postern editor reads and writes (docs/dev/COMPOSE-HTML.md).
/// <see cref="Normalize"/> turns any HTML (pasted, from another editor, an older draft, the
/// compose editor's own contenteditable) into exactly that subset: paragraphs and headings with
/// alignment and indent levels, quotes, nested lists, code blocks, rules, simple tables, and text
/// runs whose marks are nested in one order (a, span, b, i, u, s, code, sub/sup) with one
/// canonical span style (font stack, px size, #rrggbb colour and highlight). Every save, send and
/// paste on Windows goes through it, so Windows writes nothing else.
/// </summary>
public static partial class ComposeHtml
{
    /// <summary>Which picture sources are kept.</summary>
    public enum Pictures
    {
        /// <summary>A draft's own text: cid:, Hub upload links, postern-asset:, web pictures, data:image.</summary>
        Draft,
        /// <summary>Pasted from elsewhere: web pictures and data:image only (cid: of another message means nothing here).</summary>
        Paste,
    }

    public static string Normalize(string? html) => Normalize(html, Pictures.Draft);

    public static string Normalize(string? html, Pictures pictures)
    {
        if (string.IsNullOrWhiteSpace(html)) return "";
        var root = HtmlTree.Parse(html);
        var reader = new BlockReader(pictures);
        reader.VisitChildren(root, Ctx.Root);
        reader.Flush();
        var o = new StringBuilder(html.Length);
        foreach (var b in reader.Blocks) b.Write(o);
        return o.ToString();
    }

    /// <summary>
    /// The text of compose HTML as plain text (§7, switching to plain text): a line per paragraph
    /// and line break, "> " before quoted lines, "• " and "1. " before list items (nested ones
    /// indented), code blocks as they are. Formatting, pictures and link addresses go.
    /// </summary>
    public static string ToPlainText(string? html)
    {
        if (string.IsNullOrWhiteSpace(html)) return "";
        var reader = new BlockReader(Pictures.Draft);
        reader.VisitChildren(HtmlTree.Parse(html), Ctx.Root);
        reader.Flush();
        var lines = new List<string>();
        foreach (var b in reader.Blocks) b.Lines(lines);
        return string.Join("\n", lines).TrimEnd();
    }

    /// <summary>Plain text back to compose HTML (§7, switching back): each line a paragraph, spaces kept.</summary>
    public static string FromPlainText(string? text)
    {
        if (string.IsNullOrEmpty(text)) return "";
        var o = new StringBuilder(text.Length + 32);
        foreach (var raw in text.Replace("\r\n", "\n", StringComparison.Ordinal).Replace('\r', '\n').Split('\n'))
        {
            var line = raw.Replace("\t", "\u00A0\u00A0\u00A0\u00A0", StringComparison.Ordinal);
            o.Append("<p>");
            if (line.Length == 0) o.Append("<br>");
            else
            {
                // Spaces in a row, at the start or at the end show only as written with &nbsp;.
                var chars = line.ToCharArray();
                for (var k = 0; k < chars.Length; k++)
                {
                    if (chars[k] != ' ') continue;
                    var prevSpace = k == 0 || chars[k - 1] is ' ' or '\u00A0';
                    if (prevSpace || k == chars.Length - 1) chars[k] = '\u00A0';
                }
                Escape(o, new string(chars));
            }
            o.Append("</p>");
        }
        return o.ToString();
    }

    /// <summary>Whether switching to plain text loses anything: marks, links, pictures, lists, quotes, headings, alignment…</summary>
    public static bool HasFormatting(string? html)
    {
        var n = Normalize(html);
        var bare = n.Replace("<p>", "", StringComparison.Ordinal).Replace("</p>", "", StringComparison.Ordinal).Replace("<br>", "", StringComparison.Ordinal);
        return bare.Contains('<', StringComparison.Ordinal);
    }

    // ────────────────────────────────────────────── elements ──

    private static readonly HashSet<string> Dropped =
    [
        "script", "style", "head", "title", "iframe", "frame", "frameset", "object", "embed", "applet", "template", "noscript", "svg",
        "math", "xml", "form", "button", "select", "textarea", "input", "canvas", "audio", "video", "meta", "link", "base", "map", "area",
        "noembed", "noframes", "plaintext", "xmp", "colgroup", "col", "caption", "datalist", "dialog", "picture-source", "source", "track",
        "param", "wbr",
    ];

    internal static bool IsDropped(string name) => Dropped.Contains(name);

    /// <summary>Elements read like a &lt;div&gt;: a block of their own.</summary>
    private static readonly HashSet<string> DivLike =
    [
        "div", "address", "article", "aside", "section", "header", "footer", "main", "nav", "figure", "figcaption", "center", "dl", "dt",
        "dd", "details", "summary", "fieldset", "legend", "hgroup", "menu", "dir", "body", "html", "li", "thead", "tbody", "tfoot", "tr",
        "td", "th",
    ];

    private static bool IsBlockish(string n) =>
        n is "p" or "h1" or "h2" or "h3" or "h4" or "h5" or "h6" or "blockquote" or "ul" or "ol" or "pre" or "listing" or "hr" or "table"
        || (DivLike.Contains(n) && n is not ("body" or "html"));

    // ──────────────────────────────────────────── the context ──

    /// <summary>What an element passes to its content: text marks, and alignment/indent for paragraphs.</summary>
    private sealed record Ctx(string? Href, string? Family, int? Size, string? Color, string? Bg, bool B, bool I, bool U, bool S, bool Code,
        string? Script, bool Pre, string? Align, int Indent)
    {
        public static readonly Ctx Root = new(null, null, null, null, null, false, false, false, false, false, null, false, null, 0);

        public Marks Marks => new(Href, SpanStyle(Family, Size, Color, Bg), B, I, U && Href is null, S, Code, Script);
    }

    /// <summary>The marks of a run of text, one per nesting level (COMPOSE-HTML.md §2).</summary>
    private readonly record struct Marks(string? Href, string? Span, bool B, bool I, bool U, bool S, bool Code, string? Script)
    {
        public const int Levels = 8;

        /// <summary>The wrapper at a nesting level: null when there is none.</summary>
        public string? Key(int level) => level switch
        {
            0 => Href,
            1 => Span,
            2 => B ? "b" : null,
            3 => I ? "i" : null,
            4 => U ? "u" : null,
            5 => S ? "s" : null,
            6 => Code ? "code" : null,
            _ => Script,
        };
    }

    private static string? SpanStyle(string? family, int? size, string? color, string? bg)
    {
        if (family is null && size is null && color is null && bg is null) return null;
        var parts = new List<string>(4);
        if (family is not null) parts.Add("font-family:" + family);
        if (size is { } px) parts.Add("font-size:" + px.ToString(CultureInfo.InvariantCulture) + "px");
        if (color is not null) parts.Add("color:" + color);
        if (bg is not null) parts.Add("background-color:" + bg);
        return string.Join(";", parts);
    }

    /// <summary>The marks an element adds (b, a, font, mark …, and its inline style).</summary>
    private static Ctx Inline(Ctx ctx, HtmlNode el, Pictures pictures, bool block = false)
    {
        var c = ctx;
        switch (el.Name)
        {
            case "b" or "strong": c = c with { B = true }; break;
            case "i" or "em": c = c with { I = true }; break;
            case "u" or "ins": c = c with { U = true }; break;
            case "s" or "strike" or "del": c = c with { S = true }; break;
            case "code" or "tt" or "kbd" or "samp": c = c with { Code = true }; break;
            case "sub": c = c with { Script = "sub" }; break;
            case "sup": c = c with { Script = "sup" }; break;
            case "mark": c = c with { Bg = "#ffff00" }; break;
            case "a":
                if (el.Attr("href") is { } href && IsSafeLink(href)) c = c with { Href = href.Trim() };
                break;
            case "font":
                if (el.Attr("face") is { Length: > 0 } face) c = c with { Family = Family(face, c.Family) };
                if (el.Attr("color") is { } fc && Colors.Parse(fc) is { } fcol) c = c with { Color = TextColor(fcol) };
                if (el.Attr("size") is { } fs) c = c with { Size = FontTagSize(fs, c.Size) };
                break;
        }
        var style = Styles(el);
        if (style.Count == 0) return c;
        foreach (var (prop, value) in style)
        {
            var v = value.ToLowerInvariant();
            switch (prop)
            {
                case "font-weight":
                    if (v is "bold" or "bolder") c = c with { B = true };
                    else if (v is "normal" or "lighter") c = c with { B = false };
                    else if (int.TryParse(v, NumberStyles.Integer, CultureInfo.InvariantCulture, out var w)) c = c with { B = w >= 600 };
                    break;
                case "font-style":
                    if (v is "italic" or "oblique" || v.StartsWith("oblique", StringComparison.Ordinal)) c = c with { I = true };
                    else if (v == "normal") c = c with { I = false };
                    break;
                case "text-decoration" or "text-decoration-line":
                    if (v.Contains("underline", StringComparison.Ordinal)) c = c with { U = true };
                    if (v.Contains("line-through", StringComparison.Ordinal)) c = c with { S = true };
                    if (v.StartsWith("none", StringComparison.Ordinal)) c = c with { U = false, S = false };
                    break;
                case "vertical-align":
                    if (v == "sub") c = c with { Script = "sub" };
                    else if (v is "super" or "sup") c = c with { Script = "sup" };
                    else if (v == "baseline") c = c with { Script = null };
                    break;
                case "font-family":
                    c = c with { Family = Family(value, c.Family) };
                    break;
                case "font-size":
                    c = c with { Size = FontSize(v, c.Size) };
                    break;
                case "color":
                    if (Colors.Parse(v) is { } col) c = c with { Color = TextColor(col) };
                    break;
                case "background-color" or "background" when !block:
                    if (Colors.Parse(prop == "background" ? FirstColorWord(v) : v) is { } bg) c = c with { Bg = bg };
                    break;
            }
        }
        return c;
    }

    private static string FirstColorWord(string v)
    {
        // background: yellow / background: #ff0 none repeat … : the colour is one of the words.
        foreach (var w in SplitTop(v, ' '))
            if (Colors.Parse(w) is not null) return w;
        return "";
    }

    /// <summary>The default text colour (and the editor's own text colour, light and dark) is never written.</summary>
    private static string? TextColor(string hex) => hex is "#000000" or "#1b1b1b" or "#f0f0f0" ? null : hex;

    /// <summary>A font-family value: a stack of §4, kept as written when unknown, or none for the editor's own font.</summary>
    private static string? Family(string value, string? inherited)
    {
        var v = value.Trim();
        if (v.Length == 0) return inherited;
        var first = ComposeFonts.FirstFamily(v).ToLowerInvariant();
        if (first is "inherit" or "initial" or "unset" or "revert") return inherited;
        // The editor's (and other apps') system font: the default, never written.
        if (first is "segoe ui variable text" or "segoe ui" or "system-ui" or "-apple-system" or "blinkmacsystemfont" or "postern-default") return null;
        return ComposeFonts.ByStack(v)?.Stack ?? ComposeFonts.Canonical(v);
    }

    private static int? FontTagSize(string size, int? inherited) => size.Trim() switch
    {
        "1" => 10,
        "2" => 12,
        "3" => null,
        "4" => 18,
        "5" => 24,
        "6" => 32,
        "7" => 48,
        _ => inherited,
    };

    /// <summary>A font-size in integer px (pt × 4/3); keywords as the browser shows them; "medium" is normal.</summary>
    private static int? FontSize(string v, int? inherited)
    {
        switch (v)
        {
            case "x-small" or "xx-small": return 10;
            case "small": return 12;
            case "medium": return null;
            case "large": return 18;
            case "x-large": return 24;
            case "xx-large": return 32;
            case "xxx-large" or "-webkit-xxx-large": return 48;
        }
        if (Length(v) is { } px && px > 0) return (int)Math.Round(px, MidpointRounding.AwayFromZero);
        return inherited;
    }

    /// <summary>A CSS length in px (px, pt, em/rem at 16px, cm, mm, in, pc); null for others.</summary>
    private static double? Length(string v)
    {
        v = v.Trim().ToLowerInvariant();
        string[] units = ["px", "pt", "rem", "em", "cm", "mm", "in", "pc"];
        foreach (var u in units)
        {
            if (!v.EndsWith(u, StringComparison.Ordinal)) continue;
            if (!double.TryParse(v[..^u.Length], NumberStyles.Float, CultureInfo.InvariantCulture, out var n)) return null;
            return u switch
            {
                "px" => n,
                "pt" => n * 4 / 3,
                "em" or "rem" => n * 16,
                "cm" => n * 96 / 2.54,
                "mm" => n * 96 / 25.4,
                "in" => n * 96,
                _ => n * 16, // pc
            };
        }
        if (v == "0") return 0;
        return null;
    }

    /// <summary>text-align of a block (style, then the align attribute): center, right, justify, or left.</summary>
    private static string? Align(HtmlNode el, Dictionary<string, string> style)
    {
        var a = style.TryGetValue("text-align", out var s) ? s : el.Attr("align");
        if (el.Name == "center") a ??= "center";
        return a?.Trim().ToLowerInvariant() switch
        {
            "center" or "-webkit-center" or "middle" => "center",
            "right" or "end" or "-webkit-right" => "right",
            "justify" => "justify",
            "left" or "start" or "-webkit-left" => "left",
            _ => null,
        };
    }

    /// <summary>Indent levels of a block: margin-left and padding-left, 40px a level.</summary>
    private static int IndentLevels(Dictionary<string, string> style)
    {
        double px = 0;
        if (style.TryGetValue("margin-left", out var ml) && Length(ml) is { } a) px += a;
        else if (style.TryGetValue("margin", out var m) && LeftOf(m) is { } b) px += b;
        if (style.TryGetValue("padding-left", out var pl) && Length(pl) is { } c) px += c;
        else if (style.TryGetValue("padding", out var p) && LeftOf(p) is { } d) px += d;
        if (px <= 0) return 0;
        return (int)Math.Round(px / 40, MidpointRounding.AwayFromZero);
    }

    /// <summary>The left value of a margin/padding shorthand.</summary>
    private static double? LeftOf(string shorthand)
    {
        var parts = SplitTop(shorthand.Trim(), ' ').Where(x => x.Length > 0).ToArray();
        var left = parts.Length switch
        {
            1 => parts[0],
            2 => parts[1],
            3 => parts[1],
            4 => parts[3],
            _ => null,
        };
        return left is null ? null : Length(left);
    }

    /// <summary>Gmail's and Chrome's indent: a blockquote with no border (not a quote).</summary>
    private static bool IsIndentQuote(HtmlNode el, Dictionary<string, string> style)
    {
        if (el.Attr("type") is { } t && t.Equals("cite", StringComparison.OrdinalIgnoreCase)) return false;
        static bool None(string v) => v.Trim().ToLowerInvariant() is var x && (x == "none" || x == "0" || x == "0px" || x.Contains("none", StringComparison.Ordinal));
        return (style.TryGetValue("border", out var b) && None(b)) || (style.TryGetValue("border-left", out var bl) && None(bl))
            || (style.TryGetValue("border-style", out var bs) && None(bs));
    }

    /// <summary>The style attribute's declarations, property names lowercase, in order (a later one wins).</summary>
    private static Dictionary<string, string> Styles(HtmlNode el)
    {
        var d = new Dictionary<string, string>();
        if (el.Attr("style") is not { Length: > 0 } s) return d;
        foreach (var decl in SplitTop(s, ';'))
        {
            var colon = decl.IndexOf(':', StringComparison.Ordinal);
            if (colon <= 0) continue;
            var prop = decl[..colon].Trim().ToLowerInvariant();
            var value = decl[(colon + 1)..].Trim();
            if (value.EndsWith("!important", StringComparison.OrdinalIgnoreCase)) value = value[..^10].Trim();
            if (prop.Length > 0 && value.Length > 0) d[prop] = value;
        }
        return d;
    }

    /// <summary>Splits on <paramref name="sep"/> outside quotes and parentheses.</summary>
    private static List<string> SplitTop(string s, char sep)
    {
        var list = new List<string>();
        var depth = 0;
        var quote = '\0';
        var start = 0;
        for (var i = 0; i < s.Length; i++)
        {
            var ch = s[i];
            if (quote != '\0') { if (ch == quote) quote = '\0'; }
            else if (ch is '"' or '\'') quote = ch;
            else if (ch == '(') depth++;
            else if (ch == ')') depth = Math.Max(0, depth - 1);
            else if (ch == sep && depth == 0)
            {
                list.Add(s[start..i]);
                start = i + 1;
            }
        }
        list.Add(s[start..]);
        return list;
    }

    // ───────────────────────────────────────────── links, pictures ──

    /// <summary>Links a message may carry: web, mail and phone addresses.</summary>
    public static bool IsSafeLink(string href)
    {
        var v = href.Trim();
        return v.StartsWith("http://", StringComparison.OrdinalIgnoreCase) || v.StartsWith("https://", StringComparison.OrdinalIgnoreCase)
            || v.StartsWith("mailto:", StringComparison.OrdinalIgnoreCase) || v.StartsWith("tel:", StringComparison.OrdinalIgnoreCase);
    }

    /// <summary>Picture sources of §3 (data:image except SVG; cid:, Hub uploads and assets only in a draft's own text).</summary>
    public static bool IsSafeImage(string src, Pictures pictures = Pictures.Draft)
    {
        var v = src.Trim();
        if (v.StartsWith("https://", StringComparison.OrdinalIgnoreCase) || v.StartsWith("http://", StringComparison.OrdinalIgnoreCase)) return true;
        if (v.StartsWith("data:image/", StringComparison.OrdinalIgnoreCase)) return !v.StartsWith("data:image/svg", StringComparison.OrdinalIgnoreCase);
        // A signature picture (an upload of the Hub, /api/v1/uploads/upl_…) may be pasted into a signature.
        if (pictures == Pictures.Paste) return SignaturePictures.IsUploadSrc(v);
        return v.StartsWith("cid:", StringComparison.OrdinalIgnoreCase) || v.StartsWith("/api/v1/uploads/", StringComparison.Ordinal)
            || v.StartsWith("postern-asset:", StringComparison.OrdinalIgnoreCase);
    }

    private static int? Pixels(string? v)
    {
        if (v is null) return null;
        var t = v.Trim();
        if (t.EndsWith("px", StringComparison.OrdinalIgnoreCase)) t = t[..^2].Trim();
        return int.TryParse(t, NumberStyles.None, CultureInfo.InvariantCulture, out var n) && n > 0 && n < 100000 ? n : null;
    }

    private static Img? Picture(HtmlNode el, Ctx ctx, Pictures pictures)
    {
        if (el.Attr("src") is not { } src || !IsSafeImage(src, pictures)) return null;
        var style = Styles(el);
        var width = Pixels(el.Attr("width")) ?? (style.TryGetValue("width", out var sw) ? Pixels(sw) : null);
        var height = width is null ? null : Pixels(el.Attr("height")) ?? (style.TryGetValue("height", out var sh) ? Pixels(sh) : null);
        return new Img(src.Trim(), el.Attr("alt"), width, height, ctx.Href);
    }

    // ───────────────────────────────────────────── text runs ──

    private abstract record Run;
    private sealed record TextRun(StringBuilder Text, Marks Marks) : Run;
    private sealed record Br : Run;
    private sealed record Img(string Src, string? Alt, int? Width, int? Height, string? Href) : Run;

    private static readonly Br TheBr = new();

    /// <summary>Text of one paragraph, list item or cell: whitespace collapsed the way a browser shows it.</summary>
    private sealed class Runs
    {
        public readonly List<Run> Items = [];
        private bool _lastSpace = true;

        public bool HasContent => Items.Count > 0;

        public void AddText(string text, Ctx ctx)
        {
            if (ctx.Pre)
            {
                var lines = text.Replace("\r\n", "\n", StringComparison.Ordinal).Split('\n');
                for (var k = 0; k < lines.Length; k++)
                {
                    if (k > 0) AddBr();
                    Append(lines[k], ctx.Marks);
                    if (lines[k].Length > 0) _lastSpace = false;
                }
                return;
            }
            var sb = new StringBuilder(text.Length);
            foreach (var ch in text)
            {
                if (ch is ' ' or '\t' or '\n' or '\r' or '\f')
                {
                    if (_lastSpace) continue;
                    sb.Append(' ');
                    _lastSpace = true;
                }
                else
                {
                    sb.Append(ch);
                    _lastSpace = false;
                }
            }
            Append(sb.ToString(), ctx.Marks);
        }

        private void Append(string s, Marks marks)
        {
            if (s.Length == 0) return;
            if (Items.Count > 0 && Items[^1] is TextRun t && t.Marks == marks) t.Text.Append(s);
            else Items.Add(new TextRun(new StringBuilder(s), marks));
        }

        public void AddBr()
        {
            TrimEnd();
            Items.Add(TheBr);
            _lastSpace = true;
        }

        public void AddImg(Img img)
        {
            Items.Add(img);
            _lastSpace = false;
        }

        private void TrimEnd()
        {
            if (Items.Count == 0 || Items[^1] is not TextRun t || t.Text.Length == 0 || t.Text[^1] != ' ') return;
            t.Text.Length--;
            if (t.Text.Length == 0) Items.RemoveAt(Items.Count - 1);
        }

        /// <summary>Done: no trailing space, and a last &lt;br&gt; after content (which shows nothing) dropped.</summary>
        public List<Run> Finish()
        {
            TrimEnd();
            if (Items.Count >= 2 && Items[^1] is Br && Items[^2] is not Br) Items.RemoveAt(Items.Count - 1);
            return Items;
        }
    }

    private static void WriteRuns(StringBuilder o, List<Run> items, int from, int to, int level)
    {
        if (level >= Marks.Levels)
        {
            for (var k = from; k < to; k++)
            {
                switch (items[k])
                {
                    case TextRun t: Escape(o, t.Text.ToString()); break;
                    case Br: o.Append("<br>"); break;
                    case Img img:
                        o.Append("<img src=\"").Append(Attr(img.Src)).Append('"');
                        if (img.Alt is not null) o.Append(" alt=\"").Append(Attr(img.Alt)).Append('"');
                        if (img.Width is { } w)
                        {
                            o.Append(" width=\"").Append(w.ToString(CultureInfo.InvariantCulture)).Append('"');
                            if (img.Height is { } h) o.Append(" height=\"").Append(h.ToString(CultureInfo.InvariantCulture)).Append('"');
                        }
                        o.Append('>');
                        break;
                }
            }
            return;
        }
        var i = from;
        while (i < to)
        {
            var key = Key(items[i], level);
            var j = i + 1;
            while (j < to && Key(items[j], level) == key) j++;
            if (key is null) WriteRuns(o, items, i, j, level + 1);
            else
            {
                var (open, close) = level switch
                {
                    0 => ("<a href=\"" + Attr(key) + "\">", "</a>"),
                    1 => ("<span style=\"" + Attr(key) + "\">", "</span>"),
                    _ => ("<" + key + ">", "</" + key + ">"),
                };
                o.Append(open);
                WriteRuns(o, items, i, j, level + 1);
                o.Append(close);
            }
            i = j;
        }
    }

    private static string? Key(Run r, int level) => r switch
    {
        TextRun t => t.Marks.Key(level),
        Img img when level == 0 => img.Href,
        _ => null,
    };

    private static void Escape(StringBuilder o, string text)
    {
        foreach (var ch in text)
        {
            switch (ch)
            {
                case '&': o.Append("&amp;"); break;
                case '<': o.Append("&lt;"); break;
                case '>': o.Append("&gt;"); break;
                case '\u00A0': o.Append("&nbsp;"); break;
                default: o.Append(ch); break;
            }
        }
    }

    private static string Attr(string v) =>
        v.Replace("&", "&amp;", StringComparison.Ordinal).Replace("\"", "&quot;", StringComparison.Ordinal)
            .Replace("<", "&lt;", StringComparison.Ordinal).Replace(">", "&gt;", StringComparison.Ordinal);

    // ──────────────────────────────────────────────── blocks ──

    private abstract record Block
    {
        public abstract void Write(StringBuilder o);

        /// <summary>The block as plain text lines (§7).</summary>
        public abstract void Lines(List<string> into);
    }

    /// <summary>Runs as plain text lines: text only (no pictures, no link addresses).</summary>
    private static List<string> TextLines(List<Run> runs)
    {
        var lines = new List<string>();
        var sb = new StringBuilder();
        // A last <br> shows no line of its own.
        var count = runs.Count > 0 && runs[^1] is Br ? runs.Count - 1 : runs.Count;
        foreach (var r in runs.Take(count))
        {
            if (r is TextRun t) sb.Append(t.Text.ToString().Replace('\u00A0', ' '));
            else if (r is Br)
            {
                lines.Add(sb.ToString());
                sb.Clear();
            }
        }
        lines.Add(sb.ToString());
        return lines;
    }

    private sealed record Para(string Tag, string? Align, int Indent, List<Run> Runs) : Block
    {
        public override void Write(StringBuilder o)
        {
            o.Append('<').Append(Tag);
            var align = Align is "left" ? null : Align;
            var indent = Math.Clamp(Indent, 0, 8);
            if (align is not null || indent > 0)
            {
                o.Append(" style=\"");
                if (align is not null) o.Append("text-align:").Append(align);
                if (align is not null && indent > 0) o.Append(';');
                if (indent > 0) o.Append("margin-left:").Append((indent * 40).ToString(CultureInfo.InvariantCulture)).Append("px");
                o.Append('"');
            }
            o.Append('>');
            if (Runs.Count == 0) o.Append("<br>");
            else WriteRuns(o, Runs, 0, Runs.Count, 0);
            o.Append("</").Append(Tag).Append('>');
        }

        public override void Lines(List<string> into) => into.AddRange(TextLines(Runs));
    }

    private sealed record Quote(bool Cite, List<Block> Blocks) : Block
    {
        public override void Write(StringBuilder o)
        {
            o.Append(Cite ? "<blockquote type=\"cite\">" : "<blockquote>");
            foreach (var b in Blocks) b.Write(o);
            o.Append("</blockquote>");
        }

        public override void Lines(List<string> into)
        {
            var inner = new List<string>();
            foreach (var b in Blocks) b.Lines(inner);
            into.AddRange(inner.Select(l => l.Length == 0 ? ">" : "> " + l));
        }
    }

    private sealed record Item(List<Run> Runs, List<ListBlock> Lists);

    private sealed record ListBlock(bool Ordered, int? Start, List<Item> Items) : Block
    {
        public override void Write(StringBuilder o)
        {
            var tag = Ordered ? "ol" : "ul";
            o.Append('<').Append(tag);
            if (Ordered && Start is { } s && s != 1) o.Append(" start=\"").Append(s.ToString(CultureInfo.InvariantCulture)).Append('"');
            o.Append('>');
            foreach (var it in Items)
            {
                o.Append("<li>");
                if (it.Runs.Count > 0) WriteRuns(o, it.Runs, 0, it.Runs.Count, 0);
                else if (it.Lists.Count == 0) o.Append("<br>");
                foreach (var l in it.Lists) l.Write(o);
                o.Append("</li>");
            }
            o.Append("</").Append(tag).Append('>');
        }

        public override void Lines(List<string> into) => Lines(into, "");

        private void Lines(List<string> into, string indent)
        {
            var n = Start ?? 1;
            foreach (var it in Items)
            {
                var bullet = Ordered ? n++.ToString(CultureInfo.InvariantCulture) + ". " : "• ";
                var text = TextLines(it.Runs);
                for (var k = 0; k < text.Count; k++)
                    if (k == 0 || text[k].Length > 0) into.Add(indent + (k == 0 ? bullet : new string(' ', bullet.Length)) + text[k]);
                foreach (var l in it.Lists) l.Lines(into, indent + "    ");
            }
        }
    }

    private sealed record PreBlock(string Text) : Block
    {
        public override void Write(StringBuilder o)
        {
            o.Append("<pre>");
            // A first newline right after <pre> is dropped by every reader: write one more.
            if (Text.StartsWith('\n')) o.Append('\n');
            Escape(o, Text);
            o.Append("</pre>");
        }

        public override void Lines(List<string> into) => into.AddRange(Text.TrimEnd('\n').Split('\n'));
    }

    private sealed record Rule : Block
    {
        public override void Write(StringBuilder o) => o.Append("<hr>");

        public override void Lines(List<string> into) => into.Add("----------");
    }

    private sealed record Cell(bool Head, int Colspan, int Rowspan, string? Align, List<Run> Runs);

    private sealed record Table(List<List<Cell>> Rows) : Block
    {
        public override void Write(StringBuilder o)
        {
            o.Append("<table><tbody>");
            foreach (var row in Rows)
            {
                o.Append("<tr>");
                foreach (var c in row)
                {
                    var tag = c.Head ? "th" : "td";
                    o.Append('<').Append(tag);
                    if (c.Colspan > 1) o.Append(" colspan=\"").Append(c.Colspan.ToString(CultureInfo.InvariantCulture)).Append('"');
                    if (c.Rowspan > 1) o.Append(" rowspan=\"").Append(c.Rowspan.ToString(CultureInfo.InvariantCulture)).Append('"');
                    if (c.Align is "center" or "right" or "justify") o.Append(" style=\"text-align:").Append(c.Align).Append('"');
                    o.Append('>');
                    WriteRuns(o, c.Runs, 0, c.Runs.Count, 0);
                    o.Append("</").Append(tag).Append('>');
                }
                o.Append("</tr>");
            }
            o.Append("</tbody></table>");
        }

        public override void Lines(List<string> into)
        {
            foreach (var row in Rows) into.Add(string.Join("\t", row.Select(c => string.Join(" ", TextLines(c.Runs).Where(l => l.Length > 0)))));
        }
    }

    // ──────────────────────────────────────────────── readers ──

    /// <summary>Reads blocks: paragraphs (also the implicit ones around loose text), headings, quotes, lists, code blocks, rules, tables.</summary>
    private sealed class BlockReader(Pictures pictures)
    {
        public readonly List<Block> Blocks = [];
        private Runs? _cur;
        private string _curTag = "p";
        private string? _curAlign;
        private int _curIndent;
        private bool _forced;

        private void Start(string tag, Ctx ctx, bool forced)
        {
            _cur = new Runs();
            _curTag = tag;
            _curAlign = ctx.Align;
            _curIndent = ctx.Indent;
            _forced = forced;
        }

        private Runs Cur(Ctx ctx)
        {
            if (_cur is null) Start("p", ctx, false);
            return _cur!;
        }

        public void Flush()
        {
            if (_cur is null) return;
            var runs = _cur.Finish();
            if (runs.Count > 0 || _forced) Blocks.Add(new Para(_curTag, _curAlign, _curIndent, runs));
            _cur = null;
        }

        public void VisitChildren(HtmlNode node, Ctx ctx)
        {
            foreach (var c in node.Children) Visit(c, ctx);
        }

        private void Visit(HtmlNode node, Ctx ctx)
        {
            if (node.IsText)
            {
                if (_cur is null && IsBlank(node.Text)) return;
                Cur(ctx).AddText(node.Text, ctx);
                return;
            }
            var name = node.Name!;
            if (IsDropped(name)) return;
            switch (name)
            {
                case "br":
                    Cur(ctx).AddBr();
                    return;
                case "img":
                    if (Picture(node, ctx, pictures) is { } img) Cur(ctx).AddImg(img);
                    return;
                case "p" or "h1" or "h2" or "h3" or "h4" or "h5" or "h6":
                    {
                        Flush();
                        var c = BlockCtx(ctx, node);
                        Start(name switch { "p" => "p", "h1" => "h1", "h2" => "h2", _ => "h3" }, c, true);
                        VisitChildren(node, c);
                        Flush();
                        return;
                    }
                case "blockquote":
                    {
                        Flush();
                        var style = Styles(node);
                        if (IsIndentQuote(node, style))
                        {
                            VisitChildren(node, ctx with { Indent = ctx.Indent + 1 });
                            Flush();
                            return;
                        }
                        var inner = new BlockReader(pictures);
                        inner.VisitChildren(node, Inline(ctx, node, pictures, block: true) with { Indent = 0 });
                        inner.Flush();
                        if (inner.Blocks.Count > 0)
                            Blocks.Add(new Quote(node.Attr("type") is { } t && t.Equals("cite", StringComparison.OrdinalIgnoreCase), inner.Blocks));
                        return;
                    }
                case "ul" or "ol":
                    {
                        Flush();
                        var list = ReadList(node, Inline(ctx, node, pictures, block: true) with { Align = null, Indent = 0 }, pictures);
                        if (list.Items.Count > 0) Blocks.Add(list);
                        return;
                    }
                case "pre" or "listing":
                    {
                        Flush();
                        var sb = new StringBuilder();
                        HtmlTree.TextOf(node, sb);
                        var text = sb.ToString().Replace("\r\n", "\n", StringComparison.Ordinal);
                        if (text.Length > 0) Blocks.Add(new PreBlock(text));
                        return;
                    }
                case "hr":
                    Flush();
                    Blocks.Add(new Rule());
                    return;
                case "table":
                    {
                        Flush();
                        var t = ReadTable(node, Inline(ctx, node, pictures, block: true) with { Align = null, Indent = 0 }, pictures);
                        if (t.Rows.Count > 0) Blocks.Add(t);
                        return;
                    }
            }
            if (DivLike.Contains(name))
            {
                if (name is "body" or "html")
                {
                    VisitChildren(node, ctx);
                    return;
                }
                Flush();
                var c = BlockCtx(ctx, node);
                VisitChildren(node, c);
                Flush();
                return;
            }
            // Inline (b, span, a, font …, unknown and Office-namespaced elements): marks for the content.
            VisitChildren(node, Inline(ctx, node, pictures));
        }

        private Ctx BlockCtx(Ctx ctx, HtmlNode el)
        {
            var style = Styles(el);
            var c = Inline(ctx, el, pictures, block: true);
            return c with { Align = Align(el, style) ?? ctx.Align, Indent = ctx.Indent + IndentLevels(style) };
        }
    }

    private static bool IsBlank(string s)
    {
        foreach (var ch in s)
            if (ch is not (' ' or '\t' or '\n' or '\r' or '\f')) return false;
        return true;
    }

    /// <summary>
    /// Reads the content of a list item or table cell as one run of text: paragraphs and other
    /// blocks become lines (&lt;br&gt;). In a list item, nested lists are kept as lists.
    /// </summary>
    private sealed class FlatReader(Pictures pictures, bool lists)
    {
        public readonly Runs Runs = new();
        public readonly List<ListBlock> Lists = [];
        private bool _pending;

        private void Line()
        {
            if (Runs.HasContent) _pending = true;
        }

        private void BeforeContent()
        {
            if (!_pending) return;
            _pending = false;
            Runs.AddBr();
        }

        public void VisitChildren(HtmlNode node, Ctx ctx)
        {
            foreach (var c in node.Children) Visit(c, ctx);
        }

        private void Visit(HtmlNode node, Ctx ctx)
        {
            if (node.IsText)
            {
                if (IsBlank(node.Text) && (_pending || !ctx.Pre)) { if (Runs.HasContent && !_pending) Runs.AddText(node.Text, ctx); return; }
                BeforeContent();
                Runs.AddText(node.Text, ctx);
                return;
            }
            var name = node.Name!;
            if (IsDropped(name)) return;
            switch (name)
            {
                case "br":
                    BeforeContent();
                    Runs.AddBr();
                    return;
                case "img":
                    if (Picture(node, ctx, pictures) is { } img)
                    {
                        BeforeContent();
                        Runs.AddImg(img);
                    }
                    return;
                case "hr":
                    Line();
                    return;
                case "ul" or "ol" when lists:
                    Lists.Add(ReadList(node, ctx, pictures));
                    Line();
                    return;
                case "pre" or "listing":
                    Line();
                    VisitChildren(node, ctx with { Pre = true });
                    Line();
                    return;
            }
            if (IsBlockish(name))
            {
                Line();
                VisitChildren(node, Inline(ctx, node, pictures, block: true));
                Line();
                return;
            }
            VisitChildren(node, Inline(ctx, node, pictures));
        }
    }

    private static ListBlock ReadList(HtmlNode list, Ctx ctx, Pictures pictures)
    {
        var ordered = list.Name == "ol";
        int? start = ordered && list.Attr("start") is { } s && int.TryParse(s.Trim(), NumberStyles.AllowLeadingSign, CultureInfo.InvariantCulture, out var n) ? n : null;
        var items = new List<Item>();
        AddItems(list, ctx, pictures, items);
        return new ListBlock(ordered, start, items);
    }

    private static void AddItems(HtmlNode parent, Ctx ctx, Pictures pictures, List<Item> items)
    {
        FlatReader? loose = null;
        void EndLoose()
        {
            if (loose is null) return;
            var runs = loose.Runs.Finish();
            if (runs.Count > 0 || loose.Lists.Count > 0) items.Add(new Item(runs, loose.Lists));
            loose = null;
        }
        foreach (var c in parent.Children)
        {
            if (c.IsText)
            {
                if (IsBlank(c.Text)) continue;
                loose ??= new FlatReader(pictures, true);
                loose.Runs.AddText(c.Text, ctx);
                continue;
            }
            var name = c.Name!;
            if (IsDropped(name)) continue;
            if (name == "li")
            {
                EndLoose();
                var fr = new FlatReader(pictures, true);
                fr.VisitChildren(c, Inline(ctx, c, pictures, block: true));
                items.Add(new Item(fr.Runs.Finish(), fr.Lists));
                continue;
            }
            if (name is "ul" or "ol")
            {
                // A list right inside a list (what Chrome writes when indenting): it belongs to the item before.
                EndLoose();
                if (items.Count == 0) items.Add(new Item([], []));
                items[^1].Lists.Add(ReadList(c, ctx, pictures));
                continue;
            }
            if (HasDescendant(c, "li"))
            {
                EndLoose();
                AddItems(c, Inline(ctx, c, pictures, block: true), pictures, items);
                continue;
            }
            loose ??= new FlatReader(pictures, true);
            var single = new HtmlNode { Name = "span" };
            single.Children.Add(c);
            loose.VisitChildren(single, ctx);
        }
        EndLoose();
    }

    private static bool HasDescendant(HtmlNode node, string name)
    {
        foreach (var c in node.Children)
            if (!c.IsText && (c.Name == name || HasDescendant(c, name))) return true;
        return false;
    }

    private static Table ReadTable(HtmlNode table, Ctx ctx, Pictures pictures)
    {
        var rows = new List<List<Cell>>();
        var foot = new List<List<Cell>>();
        void Rows(HtmlNode node, List<List<Cell>> into)
        {
            foreach (var c in node.Children)
            {
                if (c.IsText || IsDropped(c.Name!) || c.Name == "table") continue;
                if (c.Name == "tr")
                {
                    var cells = new List<Cell>();
                    foreach (var cell in c.Children)
                    {
                        if (cell.IsText || cell.Name is not ("td" or "th")) continue;
                        var style = Styles(cell);
                        var fr = new FlatReader(pictures, false);
                        fr.VisitChildren(cell, Inline(ctx, cell, pictures, block: true));
                        var align = Align(cell, style);
                        cells.Add(new Cell(cell.Name == "th", Span(cell.Attr("colspan")), Span(cell.Attr("rowspan")), align, fr.Runs.Finish()));
                    }
                    if (cells.Count > 0) into.Add(cells);
                }
                else Rows(c, c.Name == "tfoot" ? foot : into);
            }
        }
        Rows(table, rows);
        rows.AddRange(foot);
        return new Table(rows);
    }

    private static int Span(string? v) => v is not null && int.TryParse(v.Trim(), NumberStyles.None, CultureInfo.InvariantCulture, out var n) && n > 1 && n < 1000 ? n : 1;
}
