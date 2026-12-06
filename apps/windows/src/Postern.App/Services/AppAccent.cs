using System.Globalization;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Media;
using Windows.UI;

namespace Postern.App.Services;

/// <summary>
/// The account's accent colour (Settings → Appearance) as the app's accent: the SystemAccentColor
/// family in the app's resources (for what is created later) and every accent brush that already
/// exists (selection, accent buttons, links), recoloured in place so open windows follow at once.
/// The brushes are found by colour: each one that shows one of the current accent shades gets the
/// same shade of the new colour.
/// </summary>
public static class AppAccent
{
    public const string Default = "#2f5fe8";
    private static readonly string[] Keys = ["SystemAccentColor", "SystemAccentColorLight1", "SystemAccentColorLight2", "SystemAccentColorLight3", "SystemAccentColorDark1", "SystemAccentColorDark2", "SystemAccentColorDark3"];
    private static Color[]? _current;

    public static Color Current { get; private set; } = Parse(Default)!.Value;

    public static event Action? Changed;

    public static Color? Parse(string? hex)
    {
        var h = (hex ?? "").Trim().TrimStart('#');
        if (h.Length == 3) h = string.Concat(h.Select(c => $"{c}{c}"));
        if (h.Length != 6 || !uint.TryParse(h, NumberStyles.HexNumber, CultureInfo.InvariantCulture, out var v)) return null;
        return Color.FromArgb(255, (byte)(v >> 16), (byte)(v >> 8), (byte)v);
    }

    private static Color Mix(Color a, Color b, double t) => Color.FromArgb(255,
        (byte)Math.Round(a.R + (b.R - a.R) * t), (byte)Math.Round(a.G + (b.G - a.G) * t), (byte)Math.Round(a.B + (b.B - a.B) * t));

    /// <summary>The seven shades WinUI uses: the colour, three lighter, three darker.</summary>
    public static Color[] Shades(Color c)
    {
        var white = Color.FromArgb(255, 255, 255, 255);
        var black = Color.FromArgb(255, 0, 0, 0);
        return [c, Mix(c, white, 0.15), Mix(c, white, 0.33), Mix(c, white, 0.52), Mix(c, black, 0.13), Mix(c, black, 0.30), Mix(c, black, 0.46)];
    }

    /// <summary>Applies an accent ("#3b6cf6"); null or unreadable means the default. Call on the UI thread.</summary>
    public static void Apply(string? hex)
    {
        var color = Parse(hex) ?? Parse(Default)!.Value;
        var res = Application.Current.Resources;
        _current ??= Keys.Select(k => res.TryGetValue(k, out var v) && v is Color c ? c : Color.FromArgb(0, 0, 0, 0)).ToArray();
        var next = Shades(color);
        if (_current.SequenceEqual(next)) return;
        var map = new Dictionary<uint, Color>();
        for (var i = 0; i < Keys.Length; i++) map.TryAdd(Rgb(_current[i]), next[i]);

        for (var i = 0; i < Keys.Length; i++) res[Keys[i]] = next[i];
        if (res.TryGetValue("PosternAccentBrush", out var pb) && pb is SolidColorBrush posternBrush) posternBrush.Color = color;
        var changed = 0;
        Recolor(res, map, ref changed, 0);
        _current = next;
        Current = color;
        Log.Info($"accent: {hex ?? Default} ({changed} brushes)");
        Changed?.Invoke();
    }

    private static uint Rgb(Color c) => (uint)(c.R << 16 | c.G << 8 | c.B);

    private static void Recolor(ResourceDictionary d, Dictionary<uint, Color> map, ref int changed, int depth)
    {
        if (depth > 6) return;
        try
        {
            foreach (var kv in d)
            {
                if (kv.Value is SolidColorBrush b && map.TryGetValue(Rgb(b.Color), out var to))
                {
                    b.Color = Color.FromArgb(b.Color.A, to.R, to.G, to.B);
                    changed++;
                }
            }
            foreach (var theme in d.ThemeDictionaries.Values.OfType<ResourceDictionary>()) Recolor(theme, map, ref changed, depth + 1);
            foreach (var m in d.MergedDictionaries) Recolor(m, map, ref changed, depth + 1);
        }
        catch (Exception e)
        {
            Log.Info("accent: " + e.Message);
        }
    }
}
