using System.Text;
using System.Text.RegularExpressions;
using Postern.Core.Compose;

namespace Postern.Core.Tests;

/// <summary>
/// The shared round-trip fixtures (tests/compose-html, docs/dev/COMPOSE-HTML.md §8): every
/// NAME.in.html read with <see cref="ComposeHtml.Normalize(string?)"/> (what every save, send and
/// paste goes through) gives NAME.out.html, and NAME.out.html stays as it is. None is skipped.
/// </summary>
public partial class ComposeHtmlRoundTripTests
{
    private static string FixtureDir()
    {
        var d = new DirectoryInfo(AppContext.BaseDirectory);
        while (d is not null && !Directory.Exists(Path.Combine(d.FullName, "tests", "compose-html"))) d = d.Parent;
        return d is null
            ? throw new InvalidOperationException("tests/compose-html not found above " + AppContext.BaseDirectory)
            : Path.Combine(d.FullName, "tests", "compose-html");
    }

    public static TheoryData<string> Names()
    {
        var data = new TheoryData<string>();
        foreach (var f in Directory.EnumerateFiles(FixtureDir(), "*.in.html").Order(StringComparer.Ordinal))
            data.Add(Path.GetFileName(f)[..^".in.html".Length]);
        return data;
    }

    [Fact]
    public void ThereAreFixtures()
    {
        var names = Names();
        Assert.True(names.Count >= 11, "expected the shared fixtures in tests/compose-html");
        foreach (var n in names) Assert.True(File.Exists(Path.Combine(FixtureDir(), n + ".out.html")), n + ".out.html is missing");
    }

    [Theory]
    [MemberData(nameof(Names))]
    public void ReadsInAsOut(string name)
    {
        var input = File.ReadAllText(Path.Combine(FixtureDir(), name + ".in.html"));
        var expected = File.ReadAllText(Path.Combine(FixtureDir(), name + ".out.html"));
        Assert.Equal(Canonical(expected), Canonical(ComposeHtml.Normalize(input)));
    }

    [Theory]
    [MemberData(nameof(Names))]
    public void OutIsIdempotent(string name)
    {
        var expected = File.ReadAllText(Path.Combine(FixtureDir(), name + ".out.html"));
        Assert.Equal(Canonical(expected), Canonical(ComposeHtml.Normalize(expected)));
        // And exactly: what Windows writes needs no canonicalizing to stay put.
        var once = ComposeHtml.Normalize(expected);
        Assert.Equal(once, ComposeHtml.Normalize(once));
    }

    // ── canonicalizing (§8): only for comparing

    [GeneratedRegex(@"(<pre\b[^>]*>[\s\S]*?</pre>)", RegexOptions.IgnoreCase)] private static partial Regex Pre();
    [GeneratedRegex(@">\s*\n\s*<")] private static partial Regex BreakBetweenTags();
    [GeneratedRegex(@"<([a-zA-Z][a-zA-Z0-9]*)((?:\s+[^\s=>/]+(?:\s*=\s*(?:""[^""]*""|'[^']*'|[^\s>]+))?)*)\s*(/?)>")] private static partial Regex Tag();
    [GeneratedRegex(@"([^\s=>/]+)(?:\s*=\s*(?:""([^""]*)""|'([^']*)'|([^\s>]+)))?")] private static partial Regex Attr();

    internal static string Canonical(string html)
    {
        var s = string.Concat(Pre().Split(html).Select((part, i) => i % 2 == 1 ? part : BreakBetweenTags().Replace(part, "><")));
        s = Tag().Replace(s, m =>
        {
            var name = m.Groups[1].Value.ToLowerInvariant();
            name = name switch { "strong" => "b", "em" => "i", _ => name };
            var attrs = Attr().Matches(m.Groups[2].Value)
                .Select(a => (Name: a.Groups[1].Value.ToLowerInvariant(), Value: a.Groups[2].Success ? a.Groups[2].Value : a.Groups[3].Success ? a.Groups[3].Value : a.Groups[4].Value))
                .Select(a => a.Name == "style" ? (a.Name, Value: Style(a.Value)) : a)
                .OrderBy(a => a.Name, StringComparer.Ordinal);
            var sb = new StringBuilder("<").Append(name);
            foreach (var (n, v) in attrs) sb.Append(' ').Append(n).Append("=\"").Append(v).Append('"');
            return sb.Append('>').ToString();
        });
        s = Regex.Replace(s, @"</strong>", "</b>").Replace("</em>", "</i>", StringComparison.Ordinal);
        s = s.Replace("<p></p>", "<p><br></p>", StringComparison.Ordinal).Replace("\u00A0", "&nbsp;", StringComparison.Ordinal);
        s = Regex.Replace(s, @"(>[^<]*)", m => m.Value.Replace("&quot;", "\"", StringComparison.Ordinal));
        return s.Trim();
    }

    private static string Style(string style)
    {
        var decls = style.Split(';').Select(d => d.Trim()).Where(d => d.Length > 0).Select(d =>
        {
            var c = d.IndexOf(':', StringComparison.Ordinal);
            if (c < 0) return d;
            return d[..c].Trim().ToLowerInvariant() + ":" + Regex.Replace(d[(c + 1)..].Trim(), @",\s+", ",");
        });
        return string.Join(";", decls);
    }
}
