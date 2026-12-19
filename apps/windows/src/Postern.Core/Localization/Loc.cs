using System.Globalization;

namespace Postern.Core.Localization;

/// <summary>
/// Looks up user-visible text by key. The app installs <see cref="Resolver"/> (WinUI resources,
/// Strings/&lt;language&gt;/Resources.resw); tests install one that reads the .resw files directly.
/// A key with no text returns the key itself, so a missing string is visible and never crashes.
/// Text with values uses <c>{0}</c>, <c>{1}</c> placeholders, never concatenated fragments.
/// Plurals use two keys, <c>Key_One</c> and <c>Key_Other</c> (English and German have one and
/// other forms), picked by <see cref="Plural"/>.
/// </summary>
public static class Loc
{
    /// <summary>Returns the text for a key in the current language, or null when there is none.</summary>
    public static Func<string, string?>? Resolver { get => Scoped.Value ?? _resolver; set => _resolver = value; }

    private static Func<string, string?>? _resolver;
    private static readonly AsyncLocal<Func<string, string?>?> Scoped = new();

    /// <summary>
    /// Uses <paramref name="resolver"/> only for the code running from here on in this flow (a test
    /// that looks text up in German must not turn other tests running at the same time German).
    /// </summary>
    public static IDisposable Override(Func<string, string?> resolver)
    {
        var before = Scoped.Value;
        Scoped.Value = resolver;
        return new Restore(() => Scoped.Value = before);
    }

    private sealed class Restore(Action undo) : IDisposable
    {
        public void Dispose() => undo();
    }

    /// <summary>The culture for numbers and dates inside text; follows the chosen language.</summary>
    public static CultureInfo Culture { get; set; } = CultureInfo.CurrentUICulture;

    public static string Get(string key)
    {
        try
        {
            var s = Resolver?.Invoke(key);
            if (!string.IsNullOrEmpty(s)) return s;
        }
        catch (Exception e) when (e is InvalidOperationException or System.Runtime.InteropServices.COMException or ArgumentException)
        {
            // A missing resource must not take the window down.
        }
        return key;
    }

    /// <summary>Text with placeholders filled in: Format("Mail_Moved", count, folder).</summary>
    public static string Format(string key, params object?[] args) =>
        string.Format(Culture, Get(key), args);

    /// <summary>
    /// The singular form (<c>key_One</c>) for 1, the plural form (<c>key_Other</c>) otherwise;
    /// <c>{0}</c> is the count, formatted for the language. Extra arguments follow as {1}, {2}…
    /// </summary>
    public static string Plural(string key, long count, params object?[] more)
    {
        var args = new object?[more.Length + 1];
        args[0] = count;
        more.CopyTo(args, 1);
        return string.Format(Culture, Get(count == 1 ? key + "_One" : key + "_Other"), args);
    }
}
