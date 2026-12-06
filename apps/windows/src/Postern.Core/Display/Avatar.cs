using System.Text.RegularExpressions;
using Postern.Core.Models;

namespace Postern.Core.Display;

/// <summary>An RGB colour (0–255 each).</summary>
public readonly record struct Rgb(byte R, byte G, byte B);

/// <summary>
/// Avatars from initials with a colour from the address (web components/ui.tsx <c>Avatar</c>,
/// packages/core util/address.ts <c>initials</c> and <c>hueFor</c>, styles/base.css <c>.avatar</c>).
/// </summary>
public static partial class Avatar
{
    /// <summary>Two-letter initials: first and last word of the name, the start of a one-word name, else the address's first letter.</summary>
    public static string Initials(Address? a)
    {
        if (a is null) return "?";
        var name = a.Name?.Trim();
        if (!string.IsNullOrEmpty(name))
        {
            var parts = NotNameChars().Replace(name, "").Split((char[]?)null, StringSplitOptions.RemoveEmptyEntries);
            if (parts.Length >= 2) return (parts[0][..1] + parts[^1][..1]).ToUpperInvariant();
            if (parts.Length == 1) return parts[0][..Math.Min(2, parts[0].Length)].ToUpperInvariant();
        }
        return a.Email.Length > 0 ? a.Email[..1].ToUpperInvariant() : "?";
    }

    /// <summary>A stable hue (0–359) for a string, for avatar colours (the same as the web's).</summary>
    public static int HueFor(string s)
    {
        uint h = 0;
        foreach (var c in s) h = unchecked(h * 31 + c);
        return (int)(h % 360);
    }

    /// <summary>The avatar's fill and letters for an address: hsl(hue 55% 88%) on hsl(hue 45% 30%), dark hsl(hue 30% 24%) and hsl(hue 60% 82%).</summary>
    public static (Rgb Background, Rgb Foreground) Colors(Address? a, bool dark)
    {
        var hue = HueFor(a?.Email ?? "?");
        return dark ? (Hsl(hue, 0.30, 0.24), Hsl(hue, 0.60, 0.82)) : (Hsl(hue, 0.55, 0.88), Hsl(hue, 0.45, 0.30));
    }

    /// <summary>CSS hsl() to RGB.</summary>
    public static Rgb Hsl(double hue, double s, double l)
    {
        double F(int n)
        {
            var k = (n + hue / 30) % 12;
            var a = s * Math.Min(l, 1 - l);
            return l - a * Math.Max(-1, Math.Min(Math.Min(k - 3, 9 - k), 1));
        }
        static byte B(double v) => (byte)Math.Round(Math.Clamp(v, 0, 1) * 255, MidpointRounding.AwayFromZero);
        return new Rgb(B(F(0)), B(F(8)), B(F(4)));
    }

    // Letters, digits, white space, apostrophes and hyphens stay (web: /[^\p{L}\p{N}\s'-]/gu).
    [GeneratedRegex(@"[^\p{L}\p{N}\s'-]")]
    private static partial Regex NotNameChars();
}
