using System.Globalization;
using System.Text;
using Postern.Core.Localization;

namespace Postern.Core.Desktop;

/// <summary>How a new-mail notification is shown (web: lib/notifyRules.ts notifyChannel).</summary>
public enum NotifyChannel
{
    /// <summary>A Windows notification (toast), with sound unless Sound is off.</summary>
    System,
    /// <summary>A short notice inside the window, which the user is looking at.</summary>
    InApp,
    /// <summary>Nobody is looking and notifications are off on this computer.</summary>
    None,
}

/// <summary>
/// What the Windows app does with notifications, launches and the title bar, kept free of WinUI so
/// it can be tested. Which mail notifies at all (notify mode, per-mailbox setting, quiet hours, VIPs,
/// rules) is decided by the Hub before it sends the "notification" event; the app only picks where
/// to show it.
/// </summary>
public static class DesktopRules
{
    /// <summary>
    /// Desktop rule of the web app: a system notification whenever the window is not the one in
    /// front (on screen behind another app counts as away) and notifications are on for this
    /// computer; otherwise a notice inside the window when it can be seen.
    /// </summary>
    /// <param name="focused">The main window is the foreground window.</param>
    /// <param name="visible">The main window is on screen (not minimized, not hidden in the tray).</param>
    /// <param name="enabled">Device setting "notifications".</param>
    public static NotifyChannel Channel(bool focused, bool visible, bool enabled)
    {
        if (!focused && enabled) return NotifyChannel.System;
        return visible ? NotifyChannel.InApp : NotifyChannel.None;
    }

    /// <summary>Window title "(3) Inbox · Postern": inbox unread, then where the user is (web: windowTitle).</summary>
    public static string WindowTitle(int unread, string? place)
    {
        var n = unread > 0 ? $"({(unread > 999 ? "999+" : unread.ToString(CultureInfo.CurrentCulture))}) " : "";
        return string.IsNullOrEmpty(place) ? n + "Postern" : $"{n}{place} · Postern";
    }

    /// <summary>The text on the taskbar badge: nothing for 0, "99+" above 99.</summary>
    public static string BadgeText(int unread) => unread <= 0 ? "" : unread > 99 ? "99+" : unread.ToString(CultureInfo.InvariantCulture);

    /// <summary>The tray icon's tooltip.</summary>
    public static string TrayTooltip(int unread) => unread > 0
        ? Loc.Format("Tray_Unread", unread.ToString(Loc.Culture))
        : "Postern";

    // ─────────────────────────────────────────── launches ──

    /// <summary>What a start of Postern asks for (command line of this or a redirected second launch).</summary>
    /// <param name="Mailto">A mailto: link to write to.</param>
    /// <param name="Compose">--compose (jump list "New message", tray menu).</param>
    /// <param name="Inbox">--inbox (jump list "Inbox").</param>
    /// <param name="Background">--background: started with Windows; stay in the tray.</param>
    /// <param name="PlusCallback">postern://plus-callback?…: the browser finishing a Postern+ sign-in.</param>
    /// <param name="ThreadId">--thread ID (jump list "Recent"): open that conversation.</param>
    public sealed record LaunchRequest(string? Mailto, bool Compose, bool Inbox, bool Background, string? PlusCallback = null, string? ThreadId = null)
    {
        public bool IsEmpty => Mailto is null && !Compose && !Inbox && !Background && PlusCallback is null && ThreadId is null;
    }

    /// <summary>Reads the switches Postern itself puts on command lines; everything else is ignored.</summary>
    public static LaunchRequest ParseLaunch(IEnumerable<string> args)
    {
        string? mailto = null, plus = null, thread = null;
        bool compose = false, inbox = false, background = false;
        var list = args.ToList();
        for (var i = 0; i < list.Count; i++)
        {
            var a = list[i].Trim().Trim('"');
            if (a.Equals("--thread", StringComparison.OrdinalIgnoreCase))
            {
                var id = i + 1 < list.Count ? list[i + 1].Trim().Trim('"') : null;
                if (IsThreadId(id))
                {
                    thread ??= id;
                    i++;
                }
                continue;
            }
            if (a.StartsWith("mailto:", StringComparison.OrdinalIgnoreCase)) mailto ??= a;
            else if (Auth.PlusSignIn.IsCallback(a)) plus ??= a;
            else if (a.Equals("--compose", StringComparison.OrdinalIgnoreCase)) compose = true;
            else if (a.Equals("--inbox", StringComparison.OrdinalIgnoreCase)) inbox = true;
            else if (a.Equals("--background", StringComparison.OrdinalIgnoreCase)) background = true;
        }
        return new LaunchRequest(mailto, compose, inbox, background, plus, thread);
    }

    /// <summary>A conversation id as the Hub makes them (letters, digits, - and _), never an option or a path.</summary>
    public static bool IsThreadId(string? id) =>
        id is { Length: > 0 and <= 128 } && id[0] != '-' && id.All(c => char.IsAsciiLetterOrDigit(c) || c is '-' or '_');

    /// <summary>Splits a Windows command line (CommandLineToArgvW rules for quotes and backslashes).</summary>
    public static List<string> SplitCommandLine(string? line)
    {
        var args = new List<string>();
        if (string.IsNullOrEmpty(line)) return args;
        var cur = new StringBuilder();
        var inQuotes = false;
        var has = false;
        for (var i = 0; i < line.Length; i++)
        {
            var c = line[i];
            if (c == '\\')
            {
                var n = 0;
                while (i < line.Length && line[i] == '\\') { n++; i++; }
                if (i < line.Length && line[i] == '"')
                {
                    cur.Append('\\', n / 2);
                    if (n % 2 == 1) cur.Append('"');
                    else inQuotes = !inQuotes;
                    has = true;
                }
                else
                {
                    cur.Append('\\', n);
                    i--;
                    has = true;
                }
                continue;
            }
            if (c == '"')
            {
                inQuotes = !inQuotes;
                has = true;
                continue;
            }
            if (char.IsWhiteSpace(c) && !inQuotes)
            {
                if (has) args.Add(cur.ToString());
                cur.Clear();
                has = false;
                continue;
            }
            cur.Append(c);
            has = true;
        }
        if (has) args.Add(cur.ToString());
        return args;
    }

    /// <summary>The command Windows runs for a mailto: link or at sign-in: the exe quoted, then the argument.</summary>
    public static string Command(string exe, string argument) => $"\"{exe}\" {argument}";

    /// <summary>
    /// The single-instance key: "main", or one per data folder for Debug test runs that keep their
    /// own data (POSTERN_APP_DATA), so test runs in parallel data folders don't hand over to each other.
    /// </summary>
    public static string InstanceKey(string? devDataFolder)
    {
        if (string.IsNullOrEmpty(devDataFolder)) return "main";
        var full = devDataFolder.Trim().TrimEnd('\\', '/').ToLowerInvariant();
        var hash = System.Security.Cryptography.SHA256.HashData(Encoding.UTF8.GetBytes(full));
        return "main-" + Convert.ToHexString(hash, 0, 6).ToLowerInvariant();
    }
}
