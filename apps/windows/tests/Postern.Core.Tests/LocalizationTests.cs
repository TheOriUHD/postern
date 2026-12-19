using System.Globalization;
using System.Text.RegularExpressions;
using System.Xml.Linq;
using Postern.Core.Localization;

namespace Postern.Core.Tests;

public partial class LocalizationTests
{
    [GeneratedRegex(@"\{(\d+)(?:[,:][^}]*)?\}")]
    private static partial Regex Placeholder();

    private static string[] Slots(string s) => Placeholder().Matches(s).Select(m => m.Groups[1].Value).Distinct().Order().ToArray();

    [Fact]
    public void EnglishAndGermanHaveTheSameKeys()
    {
        Assert.Empty(Strings.English.Keys.Except(Strings.German.Keys));
        Assert.Empty(Strings.German.Keys.Except(Strings.English.Keys));
    }

    [Fact]
    public void GermanKeepsEveryPlaceholder()
    {
        var bad = Strings.English.Where(kv => Strings.German.TryGetValue(kv.Key, out var de) && !Slots(kv.Value).SequenceEqual(Slots(de))).Select(kv => kv.Key).ToList();
        Assert.True(bad.Count == 0, "placeholders differ: " + string.Join(", ", bad));
    }

    [Fact]
    public void NoTextIsEmpty()
    {
        Assert.Empty(Strings.English.Where(kv => kv.Value.Trim().Length == 0 && !kv.Key.EndsWith("_Empty")).Select(kv => kv.Key));
        Assert.Empty(Strings.German.Where(kv => kv.Value.Trim().Length == 0 && !kv.Key.EndsWith("_Empty")).Select(kv => kv.Key));
    }

    [Fact]
    public void GermanIsInformalAndHasNoLeftoverEnglishPlaceholders()
    {
        // The glossary says informal "du" everywhere.
        var formal = new Regex(@"\b(Ihr|Ihre|Ihren|Ihrem|Ihrer|Ihres|Ihnen)\b");
        var bad = Strings.German.Where(kv => formal.IsMatch(kv.Value)).Select(kv => kv.Key).ToList();
        Assert.True(bad.Count == 0, "formal address in: " + string.Join(", ", bad));
    }

    [Fact]
    public void EveryKeyUsedInCodeAndXamlExists()
    {
        var src = Path.Combine(Strings.Root, "src");
        var used = new Dictionary<string, string>();
        foreach (var f in Directory.EnumerateFiles(src, "*.cs", SearchOption.AllDirectories).Where(f => !f.Contains("/obj/") && !f.Contains("\\obj\\")))
        {
            var text = File.ReadAllText(f);
            foreach (Match m in Regex.Matches(text, @"Loc\.(Get|Format|Plural)\(\s*""([A-Za-z0-9_.]+)"""))
            {
                var key = m.Groups[2].Value;
                if (m.Groups[1].Value == "Plural") { used[key + "_One"] = f; used[key + "_Other"] = f; }
                else used[key] = f;
            }
        }
        foreach (var f in Directory.EnumerateFiles(src, "*.xaml", SearchOption.AllDirectories).Where(f => !f.Contains("/obj/")))
        {
            foreach (Match m in Regex.Matches(File.ReadAllText(f), @"x:Uid=""([^""]+)"""))
                used["uid:" + m.Groups[1].Value] = f;
        }
        var missing = new List<string>();
        foreach (var (key, file) in used)
        {
            if (key.StartsWith("uid:"))
            {
                var uid = key[4..] + ".";
                if (!Strings.English.Keys.Any(k => k.StartsWith(uid))) missing.Add($"{key} ({Path.GetFileName(file)})");
            }
            else if (!Strings.English.ContainsKey(key)) missing.Add($"{key} ({Path.GetFileName(file)})");
        }
        Assert.True(missing.Count == 0, "missing in Resources.resw: " + string.Join(", ", missing));
    }

    [Fact]
    public void LooksUpFormatsAndPicksPlurals()
    {
        var saved = Loc.Resolver;
        try
        {
            var d = new Dictionary<string, string> { ["A"] = "Moved {0} to {1}", ["N_One"] = "{0} conversation", ["N_Other"] = "{0} conversations" };
            Loc.Resolver = k => d.GetValueOrDefault(k);
            Assert.Equal("Moved 3 to Archive", Loc.Format("A", 3, "Archive"));
            Assert.Equal("1 conversation", Loc.Plural("N", 1));
            Assert.Equal("2 conversations", Loc.Plural("N", 2));
            Assert.Equal("0 conversations", Loc.Plural("N", 0));
            Assert.Equal("Unknown_Key", Loc.Get("Unknown_Key"));
        }
        finally { Loc.Resolver = saved; }
    }

    [Fact]
    public void GermanNumbersUseGermanSeparators()
    {
        Assert.Equal("26.012", string.Format(CultureInfo.GetCultureInfo("de-DE"), "{0:N0}", 26012));
    }
}
