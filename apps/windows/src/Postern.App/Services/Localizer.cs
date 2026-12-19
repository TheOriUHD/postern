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
/// WinUI resource loader. The language is the account's (synced) unless this computer overrides it
/// (kept in desktop.json with the account's last known value), applied once, before the first
/// window; changing it needs a restart. "System" follows Windows and falls back to English for
/// languages Postern has no text for.
/// </summary>
public static class Localizer
{
    private static ResourceLoader? _loader;

    /// <summary>
    /// The language to use now: this computer's choice (desktop.json) unless it is "Same as your
    /// account", else the account's language as last synced. "system", "en" or "de".
    /// </summary>
    public static string Chosen => AppLanguage.Supported(AppLanguage.Effective(DesktopSettings.Language, DesktopSettings.AccountLanguage));

    /// <summary>The language this run started in ("system", "en" or "de").</summary>
    public static string Started { get; private set; } = "system";

    /// <summary>The language changed since start: it shows after Postern restarts.</summary>
    public static bool NeedsRestart => Chosen != Started;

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
        Started = chosen;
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
        // Dates and numbers follow the language the text is in, in the Windows region's style when
        // it speaks that language: English on a UK Windows keeps 31/12/2026 and 14:30; English on a
        // French Windows gets en-GB, not French dates next to English words (and not US dates).
        var lang = Active.StartsWith("de", StringComparison.Ordinal) ? "de" : "en";
        var system = CultureInfo.CurrentCulture;
        if (!string.Equals(system.TwoLetterISOLanguageName, lang, StringComparison.OrdinalIgnoreCase))
        {
            var culture = CultureInfo.GetCultureInfo(AppLanguage.FormatCulture(lang, system.Name));
            CultureInfo.DefaultThreadCurrentCulture = culture;
            CultureInfo.CurrentCulture = culture;
        }
        if (chosen != "system")
        {
            // The UI culture is the chosen language's (resources); formats stay as set above.
            var culture = CultureInfo.GetCultureInfo(Active);
            CultureInfo.DefaultThreadCurrentUICulture = culture;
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
        AppLanguage.FollowAccount => Loc.Get("Language_SameAsAccount"),
        AppLanguage.System => Loc.Get("Language_System"),
        // A tag set on another device (the web app takes any BCP 47 tag): its own name.
        _ => TagName(choice),
    };

    private static string TagName(string tag)
    {
        try
        {
            return CultureInfo.GetCultureInfo(tag).NativeName;
        }
        catch (CultureNotFoundException)
        {
            return tag;
        }
    }
}
