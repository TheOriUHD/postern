using System.Xml.Linq;
using System.Runtime.CompilerServices;
using Postern.Core.Localization;

namespace Postern.Core.Tests;

/// <summary>
/// The app's text (src/Postern.App/Strings/&lt;language&gt;/Resources.resw) read straight from the
/// repository, so Core code that uses <see cref="Loc"/> returns its English text in tests, and the
/// German file can be checked against the English one.
/// </summary>
internal static class Strings
{
    public static string Root { get; } = FindRoot();

    private static string FindRoot()
    {
        var d = new DirectoryInfo(AppContext.BaseDirectory);
        while (d is not null && !File.Exists(Path.Combine(d.FullName, "src", "Postern.App", "Strings", "en-US", "Resources.resw"))) d = d.Parent;
        return d?.FullName ?? throw new InvalidOperationException("apps/windows not found above " + AppContext.BaseDirectory);
    }

    public static Dictionary<string, string> Read(string folder)
    {
        var path = Path.Combine(Root, "src", "Postern.App", "Strings", folder, "Resources.resw");
        return XDocument.Load(path).Root!.Elements("data")
            .ToDictionary(e => (string)e.Attribute("name")!, e => (string?)e.Element("value") ?? "");
    }

    public static readonly Dictionary<string, string> English = Read("en-US");
    public static readonly Dictionary<string, string> German = Read("de-DE");

    /// <summary>Every test run looks text up in English, like the app does on an English Windows.</summary>
    [ModuleInitializer]
    internal static void UseEnglish()
    {
        Loc.Resolver = k => English.GetValueOrDefault(k);
        Loc.Culture = System.Globalization.CultureInfo.GetCultureInfo("en-US");
    }
}
