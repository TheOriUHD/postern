using Postern.Core.Localization;

namespace Postern.Core.Desktop;

/// <summary>
/// App Lock on Windows (iOS AppLock.swift, Mac AppLock.swift): with the device setting "appLock"
/// on, Postern hides its windows behind Windows Hello once it has been away (not the foreground
/// app) for the chosen time, when Windows locks or sleeps, and at start.
/// </summary>
public static class AppLockRules
{
    /// <summary>The "Lock" choices in seconds, as on the Mac and iPhone (0 = as soon as Postern is left).</summary>
    public static readonly IReadOnlyList<int> AfterChoices = [0, 60, 300, 900, 3600];

    /// <summary>The default: after a minute away (the iPhone's old fixed grace).</summary>
    public const int DefaultAfter = 60;

    /// <summary>A stored value, or the default when it isn't one of the choices.</summary>
    public static int NormalizeAfter(int? seconds) => seconds is { } s && AfterChoices.Contains(s) ? s : DefaultAfter;

    /// <summary>Whether Postern locks now: on, not locked yet, and away at least <paramref name="after"/> seconds.</summary>
    public static bool ShouldLock(bool enabled, bool locked, DateTimeOffset? awaySince, DateTimeOffset now, int after)
    {
        if (!enabled || locked || awaySince is not { } since) return false;
        return now - since >= TimeSpan.FromSeconds(Math.Max(0, after));
    }

    /// <summary>The label of a choice ("Immediately", "After 1 minute", …).</summary>
    public static string Label(int seconds) => seconds switch
    {
        0 => Loc.Get("AppLock_Immediately"),
        < 3600 => Loc.Plural("AppLock_AfterMinutes", seconds / 60),
        _ => Loc.Plural("AppLock_AfterHours", seconds / 3600),
    };
}

/// <summary>
/// The global "New message" shortcut (Mac QuickComposeHotKey, Linux quick compose): off by
/// default; a few fixed combinations to pick from, none of which types a character (Ctrl+Alt is
/// AltGr on many layouts, so every choice has the Windows key or Shift with it).
/// </summary>
public static class GlobalHotkey
{
    public const uint ModAlt = 0x1, ModControl = 0x2, ModShift = 0x4, ModWin = 0x8, ModNoRepeat = 0x4000;

    /// <summary>The choices: stored value, modifiers, virtual key.</summary>
    public static readonly IReadOnlyList<(string Value, uint Modifiers, uint Key)> Choices =
    [
        ("win+alt+n", ModWin | ModAlt, 'N'),
        ("ctrl+shift+alt+n", ModControl | ModShift | ModAlt, 'N'),
        ("ctrl+shift+alt+m", ModControl | ModShift | ModAlt, 'M'),
        ("win+shift+m", ModWin | ModShift, 'M'),
    ];

    public static string Default => Choices[0].Value;

    /// <summary>The stored choice, or the default for anything else.</summary>
    public static (string Value, uint Modifiers, uint Key) Parse(string? value) =>
        Choices.FirstOrDefault(c => string.Equals(c.Value, value?.Trim(), StringComparison.OrdinalIgnoreCase)) is { Value: not null } hit ? hit : Choices[0];

    /// <summary>How Windows writes it: "Win+Alt+N", "Ctrl+Shift+Alt+N".</summary>
    public static string Display(string? value)
    {
        var (_, mods, key) = Parse(value);
        var parts = new List<string>();
        if ((mods & ModWin) != 0) parts.Add("Win");
        if ((mods & ModControl) != 0) parts.Add(Loc.Get("Key_Ctrl"));
        if ((mods & ModShift) != 0) parts.Add(Loc.Get("Key_Shift"));
        if ((mods & ModAlt) != 0) parts.Add("Alt");
        parts.Add(((char)key).ToString());
        return string.Join("+", parts);
    }
}

/// <summary>The jump list's "Recent" conversations, newest first, kept on this computer.</summary>
public static class RecentThreads
{
    public const int Max = 6;

    public sealed record Entry(string Id, string Title);

    /// <summary>The list with <paramref name="id"/> moved (or added) to the top; long titles are cut.</summary>
    public static IReadOnlyList<Entry> Add(IReadOnlyList<Entry> list, string id, string? title)
    {
        if (!DesktopRules.IsThreadId(id)) return list;
        var t = string.IsNullOrWhiteSpace(title) ? Loc.Get("Mail_NoSubject") : title.Trim().ReplaceLineEndings(" ");
        if (t.Length > 60) t = t[..59].TrimEnd() + "…";
        return new[] { new Entry(id, t) }.Concat(list.Where(e => e.Id != id)).Take(Max).ToList();
    }
}

/// <summary>
/// Attachments shown with Windows' own preview handlers (the ones Explorer's preview pane uses:
/// Word, Excel, PowerPoint, text, Outlook items …). Pictures and PDFs keep Postern's own viewer;
/// web pages, scripts and programs are never previewed this way.
/// </summary>
public static class ShellPreviewRules
{
    private static readonly HashSet<string> Never = new(StringComparer.OrdinalIgnoreCase)
    {
        ".exe", ".com", ".bat", ".cmd", ".ps1", ".psm1", ".vbs", ".vbe", ".js", ".jse", ".wsf", ".wsh", ".hta", ".msi", ".msp",
        ".scr", ".pif", ".lnk", ".url", ".reg", ".cpl", ".dll", ".jar", ".appx", ".msix", ".application", ".library-ms", ".search-ms",
        ".htm", ".html", ".xhtml", ".mht", ".mhtml", ".svg", ".xml", ".xsl", ".chm", ".settingcontent-ms", ".iso", ".img", ".vhd", ".vhdx",
    };

    private static readonly HashSet<string> Own = new(StringComparer.OrdinalIgnoreCase)
    {
        ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".pdf",
    };

    /// <summary>The extension to look a preview handler up for, or null when this file isn't for one.</summary>
    public static string? Extension(string? fileName)
    {
        if (string.IsNullOrWhiteSpace(fileName)) return null;
        var ext = Path.GetExtension(fileName.Trim().TrimEnd('.', ' '));
        if (string.IsNullOrEmpty(ext) || ext.Length > 16 || Never.Contains(ext) || Own.Contains(ext)) return null;
        return ext.All(c => char.IsAsciiLetterOrDigit(c) || c == '.') ? ext.ToLowerInvariant() : null;
    }
}
