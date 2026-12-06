using Microsoft.UI.Xaml;

namespace Postern.App.Services;

/// <summary>
/// The app's light/dark choice (Settings → Appearance, or --theme in Debug), applied to every
/// window. Default follows Windows. High contrast always wins (WinUI switches resources itself).
/// </summary>
public static class AppTheme
{
    private static readonly List<WeakReference<Window>> Windows = [];

    public static ElementTheme Requested { get; private set; } = ElementTheme.Default;

    /// <summary>Set when the choice changes; every registered window follows.</summary>
    public static void Set(ElementTheme theme, bool remember = true)
    {
        Requested = theme;
        if (remember) Desktop.DesktopSettings.Theme = theme switch { ElementTheme.Light => "light", ElementTheme.Dark => "dark", _ => "system" };
        foreach (var w in Windows.ToList())
        {
            if (w.TryGetTarget(out var win)) ApplyTo(win);
            else Windows.Remove(w);
        }
        Changed?.Invoke();
    }

    public static event Action? Changed;

    /// <summary>Call once per window after its content is set.</summary>
    public static void Register(Window w)
    {
        Windows.Add(new WeakReference<Window>(w));
        ApplyTo(w);
    }

    private static void ApplyTo(Window w)
    {
        if (w.Content is FrameworkElement root) root.RequestedTheme = Requested;
    }

    /// <summary>
    /// For the App constructor: the theme the whole app starts in (--theme in Debug, else the last
    /// choice). Windows give each window's root the choice too, but brushes looked up from code,
    /// collapsed parts and some templates resolve against the app's theme, which can only be set
    /// before the first window: without this a dark choice on a light Windows mixes the two.
    /// A change while running applies to the windows at once and to the app at the next start.
    /// </summary>
    public static ApplicationTheme? Startup(string[] args)
    {
        var choice = Desktop.DesktopSettings.Theme;
#if DEBUG
        var i = Array.IndexOf(args, "--theme");
        if (i >= 0 && i + 1 < args.Length) choice = args[i + 1];
#endif
        return choice switch { "light" => ApplicationTheme.Light, "dark" => ApplicationTheme.Dark, _ => null };
    }

    /// <summary>"system" | "light" | "dark" (the Hub setting's values) to ElementTheme.</summary>
    public static ElementTheme Parse(string? value) => value switch
    {
        "light" => ElementTheme.Light,
        "dark" => ElementTheme.Dark,
        _ => ElementTheme.Default,
    };
}
