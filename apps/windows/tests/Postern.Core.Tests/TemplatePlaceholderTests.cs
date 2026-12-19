using System.Globalization;
using System.Text.Json.Nodes;
using Postern.Core.Compose;
using Postern.Core.Models;

namespace Postern.Core.Tests;

/// <summary>
/// Every case of the shared vectors (packages/protocol/testdata/template-placeholders.json, copied
/// to Fixtures because only apps/windows reaches the Windows build machine).
/// </summary>
public class TemplatePlaceholderTests
{
    private static JsonObject Vectors => (JsonObject)JsonNode.Parse(Fixture.Text("template-placeholders.json"))!;

    public static IEnumerable<TheoryDataRow<int>> Cases() =>
        Enumerable.Range(0, ((JsonArray)Vectors["cases"]!).Count).Select(i => new TheoryDataRow<int>(i));

    [Theory]
    [MemberData(nameof(Cases))]
    public void SharedVector(int index)
    {
        var v = Vectors;
        var now = DateTime.ParseExact((string)v["now"]!, "yyyy-MM-ddTHH:mm:ss", CultureInfo.InvariantCulture);
        var c = (JsonObject)((JsonArray)v["cases"]!)[index]!;
        Address? to = c["to"] is JsonObject t ? new Address { Name = (string?)t["name"], Email = (string?)t["email"] ?? "" } : null;
        Address? me = c["identity"] is JsonObject i ? new Address { Name = (string?)i["name"], Email = (string?)i["email"] ?? "" } : null;
        var ctx = new PlaceholderContext(to, me, now, (string)c["lang"]!);
        Assert.Equal((string)c["out"]!, TemplatePlaceholders.Fill((string)c["in"]!, ctx, (bool)c["html"]!));
    }

    [Fact]
    public void FixtureMatchesTheProtocolPackage()
    {
        // In the repository (not on the Windows build machine, which only gets apps/windows) the copy must be current.
        var d = new DirectoryInfo(Strings.Root);
        var original = Path.Combine(d.Parent?.Parent?.FullName ?? "", "packages", "protocol", "testdata", "template-placeholders.json");
        if (!File.Exists(original)) return;
        Assert.Equal(JsonNode.Parse(File.ReadAllText(original))!.ToJsonString(), JsonNode.Parse(Fixture.Text("template-placeholders.json"))!.ToJsonString());
    }

    [Fact]
    public void CursorBecomesTheMarkerOnce()
    {
        var ctx = new PlaceholderContext(null, null, new DateTime(2026, 12, 19, 14, 5, 0), "en");
        Assert.Equal("a|b", TemplatePlaceholders.Fill("a{cursor}b{Cursor}", ctx, html: false, cursorMarker: "|"));
    }

    [Fact]
    public void MenuTokensWorkInBothLanguages()
    {
        foreach (var name in TemplatePlaceholders.MenuOrder)
        {
            Assert.Equal(name, TemplatePlaceholders.NameOf(Strings.English["Placeholder_" + name + "_Token"].Trim('{', '}')));
            Assert.Equal(name, TemplatePlaceholders.NameOf(Strings.German["Placeholder_" + name + "_Token"].Trim('{', '}')));
            Assert.True(Strings.German.ContainsKey("Placeholder_" + name));
        }
        Assert.Equal(("First name", "{first name}"), TemplatePlaceholders.MenuItem("firstName"));
    }

    [Fact]
    public void EveryMenuPlaceholderIsKnown()
    {
        foreach (var name in TemplatePlaceholders.MenuOrder)
            Assert.Equal(name, TemplatePlaceholders.NameOf(TemplatePlaceholders.Keys[name][0]));
        Assert.Equal("firstName", TemplatePlaceholders.NameOf("Vorname"));
    }
}
