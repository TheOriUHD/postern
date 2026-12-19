using System.Globalization;
using Microsoft.UI.Xaml;
using Microsoft.Windows.ApplicationModel.Resources;
using Microsoft.Windows.Globalization;
using Postern.App.Services.Desktop;
using Postern.Core.Localization;

namespace Postern.App.Services;

/// <summary>
/// The app's language. Text lives in Strings/en-US/Resources.resw and Strings/de-DE/Resources.resw;
/// XAML uses x:Uid, code uses <see cref="Loc"/> (Postern.Core) which this class connects to the
/// WinUI resource loader. The choice (System / English / Deutsch) is kept in desktop.json and is
/// applied once, before the first window; changing it needs a restart. "System" follows Windows
/// and falls back to English for languages Postern has no text for.
/// </summary>
public static class Localizer
{
    /// <summary>The language codes the setting offers, in the order of the picker.</summary>
    public static readonly string[] Choices = ["system", "en", "de"];

    private static ResourceLoader? _loader;

    /// <summary>"system", "en" or "de".</summary>
    public static string Chosen => Normalize(DesktopSettings.Language);

    public static string Normalize(string? v) => v is "en" or "de" ? v : "system";

    /// <summary>The BCP-47 tag in use ("en-US" or "de-DE"), after the system fallback.</summary>
    public static string Active { get; private set; } = "en-US";

    /// <summary>Call first thing in App startup, before any text is looked up or any window exists.</summary>
    public static void Initialize()
    {
        var chosen = Chosen;
#if DEBUG
        // --lang en|de (Debug): this run only, not saved. UI tests pass --lang en so they find the
        // English text on a German Windows.
        var args = Environment.GetCommandLineArgs();
        var li = Array.IndexOf(args, "--lang");
        if (li >= 0 && li + 1 < args.Length && args[li + 1] is "en" or "de") chosen = args[li + 1];
#endif
        try
        {
            ApplicationLanguages.PrimaryLanguageOverride = chosen switch { "en" => "en-US", "de" => "de-DE", _ => "" };
        }
        catch (Exception e) when (e is InvalidOperationException or System.Runtime.InteropServices.COMException)
        {
            Log.Info("language override: " + e.Message);
        }
        Active = chosen switch
        {
            "en" => "en-US",
            "de" => "de-DE",
            _ => CultureInfo.CurrentUICulture.TwoLetterISOLanguageName == "de" ? "de-DE" : "en-US",
        };
        if (chosen != "system")
        {
            // Dates and numbers follow the chosen language, not the Windows region.
            var culture = CultureInfo.GetCultureInfo(Active);
            CultureInfo.DefaultThreadCurrentCulture = culture;
            CultureInfo.DefaultThreadCurrentUICulture = culture;
            CultureInfo.CurrentCulture = culture;
            CultureInfo.CurrentUICulture = culture;
        }
        Loc.Culture = CultureInfo.CurrentCulture;
        Loc.Resolver = Lookup;
    }

    private static string? Lookup(string key)
    {
        _loader ??= new ResourceLoader();
        // Resource names written "Group.Property" are read as "Group/Property"; code keys use "_".
        var s = _loader.GetString(key);
        return string.IsNullOrEmpty(s) ? null : s;
    }

    /// <summary>"en" or "de": the language of the text in use (the Postern+ portal is opened in it).</summary>
    public static string PlusLang => Active.StartsWith("de", StringComparison.OrdinalIgnoreCase) ? "de" : "en";

    /// <summary>The culture for dates written into text: the language in use (with "System", the Windows region when it speaks that language).</summary>
    public static CultureInfo Culture =>
        string.Equals(CultureInfo.CurrentCulture.TwoLetterISOLanguageName, PlusLang, StringComparison.OrdinalIgnoreCase)
            ? CultureInfo.CurrentCulture
            : CultureInfo.GetCultureInfo(Active);

    /// <summary>The picker label of a choice, in the language in use ("Deutsch" is always "Deutsch").</summary>
    public static string Label(string choice) => choice switch
    {
        "en" => "English",
        "de" => "Deutsch",
        _ => Loc.Get("Language_System"),
    };
}
