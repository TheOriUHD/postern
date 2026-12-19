using System.Globalization;
using Microsoft.Windows.ApplicationModel.Resources;

namespace Postern.App.Services;

/// <summary>
/// Strings from the app's .resw files (Strings/&lt;language&gt;/&lt;map&gt;.resw, compiled into the app's
/// PRI by the build). MRT Core picks the language from the Windows display languages; English
/// (en-US) is the fallback. <see cref="Plus"/> reads the Postern+ strings (Strings/*/Plus.resw).
/// </summary>
public static class L10n
{
    private static readonly object Gate = new();
    private static ResourceManager? _manager;
    private static ResourceContext? _context;
    private static bool _unavailable;

    /// <summary>A Postern+ string (map "Plus"); the key itself if the resources can't be read.</summary>
    public static string Plus(string key) => Get("Plus", key);

    /// <summary>A Postern+ string with its {0} filled in.</summary>
    public static string Plus(string key, string arg) => string.Format(Culture, Plus(key), arg);

    /// <summary>A string of a resource map (the .resw file's name without extension).</summary>
    public static string Get(string map, string key)
    {
        lock (Gate)
        {
            if (!_unavailable)
            {
                try
                {
                    _manager ??= new ResourceManager();
                    _context ??= _manager.CreateResourceContext();
                    var candidate = _manager.MainResourceMap.TryGetValue(map + "/" + key, _context);
                    if (candidate is not null) return candidate.ValueAsString;
                    Log.Info($"strings: {map}/{key} is missing");
                }
                catch (Exception e)
                {
                    _unavailable = true;
                    Log.Info("strings: the app's resources can't be read: " + e.Message);
                }
            }
        }
        return key;
    }

    /// <summary>"en" or "de": the language the strings came in (the Postern+ portal gets the same).</summary>
    public static string Lang => Plus("Lang") == "de" ? "de" : "en";

    /// <summary>The culture for dates and numbers next to these strings: the user's own when it is in the same language.</summary>
    public static CultureInfo Culture =>
        string.Equals(CultureInfo.CurrentCulture.TwoLetterISOLanguageName, Lang, StringComparison.OrdinalIgnoreCase)
            ? CultureInfo.CurrentCulture
            : CultureInfo.GetCultureInfo(Lang == "de" ? "de-DE" : "en-US");
}
