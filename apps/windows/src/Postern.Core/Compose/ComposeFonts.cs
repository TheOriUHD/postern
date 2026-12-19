namespace Postern.Core.Compose;

/// <summary>A font of the compose font menu (docs/dev/COMPOSE-HTML.md §4): its key (what an identity stores), English and German menu name, and the font-family written.</summary>
public sealed record ComposeFont(string Key, string NameEn, string NameDe, string Stack)
{
    /// <summary>The first family of <see cref="Stack"/>, without quotes ("Times New Roman").</summary>
    public string FirstFamily => ComposeFonts.FirstFamily(Stack);
}

/// <summary>A size of the compose size menu: Small 12px, Normal (no font-size), Large 18px, Huge 24px.</summary>
public sealed record ComposeFontSize(int Px, string NameEn, string NameDe);

/// <summary>The fonts and sizes every editor offers, in menu order (COMPOSE-HTML.md §4).</summary>
public static class ComposeFonts
{
    public static readonly IReadOnlyList<ComposeFont> All =
    [
        new("sans", "Sans Serif", "Serifenlos", "Arial, Helvetica, sans-serif"),
        new("serif", "Serif", "Serif", "Georgia, 'Times New Roman', serif"),
        new("mono", "Fixed Width", "Feste Breite", "'Courier New', Courier, monospace"),
        new("arial", "Arial", "Arial", "Arial, sans-serif"),
        new("calibri", "Calibri", "Calibri", "Calibri, Carlito, sans-serif"),
        new("georgia", "Georgia", "Georgia", "Georgia, serif"),
        new("helvetica", "Helvetica", "Helvetica", "Helvetica, Arial, sans-serif"),
        new("times", "Times New Roman", "Times New Roman", "'Times New Roman', Times, serif"),
        new("trebuchet", "Trebuchet MS", "Trebuchet MS", "'Trebuchet MS', sans-serif"),
        new("verdana", "Verdana", "Verdana", "Verdana, Geneva, sans-serif"),
    ];

    /// <summary>Normal is 0: no font-size is written.</summary>
    public static readonly IReadOnlyList<ComposeFontSize> Sizes =
    [
        new(12, "Small", "Klein"),
        new(0, "Normal", "Normal"),
        new(18, "Large", "Groß"),
        new(24, "Huge", "Riesig"),
    ];

    public static ComposeFont? ByKey(string? key) => string.IsNullOrEmpty(key) ? null : All.FirstOrDefault(f => f.Key == key);

    /// <summary>A size an identity may store (12, 18, 24; 0 = normal).</summary>
    public static bool IsKnownSize(int px) => Sizes.Any(s => s.Px == px);

    /// <summary>The font whose stack this font-family value is (exactly, or by its first family).</summary>
    public static ComposeFont? ByStack(string? family)
    {
        if (string.IsNullOrWhiteSpace(family)) return null;
        var canon = Canonical(family);
        if (All.FirstOrDefault(f => Canonical(f.Stack) == canon) is { } exact) return exact;
        var first = FirstFamily(family);
        // "Arial" and "Georgia" start two stacks each (sans/arial, serif/georgia): the named font wins.
        return All.FirstOrDefault(f => string.Equals(f.NameEn, first, StringComparison.OrdinalIgnoreCase) && string.Equals(f.FirstFamily, first, StringComparison.OrdinalIgnoreCase))
            ?? All.FirstOrDefault(f => string.Equals(f.FirstFamily, first, StringComparison.OrdinalIgnoreCase));
    }

    /// <summary>The first family of a font-family value, without quotes.</summary>
    public static string FirstFamily(string family)
    {
        var first = family.Split(',')[0].Trim();
        return first.Trim('"', '\'').Trim();
    }

    /// <summary>A font-family value as written: families separated by ", ", quotes single.</summary>
    public static string Canonical(string family) =>
        string.Join(", ", family.Split(',').Select(p => p.Trim().Replace('"', '\'')).Where(p => p.Length > 0));
}
