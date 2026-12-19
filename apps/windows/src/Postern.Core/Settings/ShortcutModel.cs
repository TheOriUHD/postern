using Postern.Core.Localization;

namespace Postern.Core.Settings;

/// <summary>A keyboard shortcut action (web: lib/shortcuts.ts SHORTCUTS).</summary>
/// <remarks>
/// <paramref name="Keys"/> and <paramref name="Alt"/> are the Gmail-style set ("default"); <paramref name="Outlook"/> and
/// <paramref name="OutlookAlt"/> the Outlook set ("" or null: no key there).
/// </remarks>
public sealed record ShortcutDef(string Id, string Label, string Group, string Keys, bool Global = false, string[]? Alt = null, bool Rebindable = true,
    string? Outlook = null, string[]? OutlookAlt = null)
{
    /// <summary>The default keys in a set ("default" / "off": the Gmail-style keys; "outlook").</summary>
    public string KeysIn(string set) => set == "outlook" ? Outlook ?? "" : Keys;

    public string[] AltIn(string set) => (set == "outlook" ? OutlookAlt : Alt) ?? [];
}

/// <summary>The outcome of one key press while recording: cancel, wait for a second key, or done.</summary>
public sealed record RecordResult(string Kind, string? First = null, string? Keys = null);

/// <summary>
/// The keyboard shortcut registry and its rules, a port of apps/web/src/lib/shortcuts.ts: default keys,
/// the user's own keys (AccountSettings.customShortcuts, actionId → combo), conflicts, two-key
/// sequences ("g i") and how combos are shown on Windows ("Ctrl+K"). Two default sets: the Gmail-style
/// single keys ("default") and Outlook's (setting <c>shortcuts</c> "outlook": Ctrl+R, Delete, Insert…, no
/// single letters but E); the user's own keys apply on top of either.
/// </summary>
public static class ShortcutModel
{
    public static readonly string[] Groups = ["Navigation", "Conversation", "Compose", "Go to", "App"];

    public static readonly IReadOnlyList<ShortcutDef> All =
    [
        new("nav.next", Loc.Get("Shortcut_NavNext"), "Navigation", "j", Outlook: "arrowdown"),
        new("nav.prev", Loc.Get("Shortcut_NavPrev"), "Navigation", "k", Outlook: "arrowup"),
        new("nav.open", Loc.Get("Shortcut_NavOpen"), "Navigation", "o"),
        new("nav.back", Loc.Get("Shortcut_NavBack"), "Navigation", "u"),
        new("nav.search", Loc.Get("Shortcut_NavSearch"), "Navigation", "/", Outlook: "mod+e", OutlookAlt: ["f3"]),
        new("select.toggle", Loc.Get("Shortcut_SelectToggle"), "Navigation", "x"),
        new("select.all", Loc.Get("Shortcut_SelectAll"), "Navigation", "mod+a", Outlook: "mod+a"),
        new("thread.archive", Loc.Get("Shortcut_Archive"), "Conversation", "e", Outlook: "e", OutlookAlt: ["backspace"]),
        new("thread.trash", Loc.Get("Shortcut_Trash"), "Conversation", "#", Outlook: "delete"),
        new("thread.delete", Loc.Get("Shortcut_DeleteForever"), "Conversation", "", Outlook: "shift+delete"),
        new("thread.spam", Loc.Get("Shortcut_Spam"), "Conversation", "!"),
        new("thread.star", Loc.Get("Shortcut_Star"), "Conversation", "s", Outlook: "insert"),
        new("thread.snooze", Loc.Get("Shortcut_Snooze"), "Conversation", "h"),
        new("thread.followUp", Loc.Get("Shortcut_FollowUp"), "Conversation", "shift+h"),
        new("thread.pin", Loc.Get("Shortcut_Pin"), "Conversation", "p"),
        new("thread.mute", Loc.Get("Shortcut_Mute"), "Conversation", "m"),
        new("thread.move", Loc.Get("Shortcut_Move"), "Conversation", "v", Outlook: "mod+shift+v"),
        new("thread.tag", Loc.Get("Shortcut_Tag"), "Conversation", "l"),
        new("thread.read", Loc.Get("Shortcut_MarkRead"), "Conversation", "shift+i", Outlook: "mod+q"),
        new("thread.unread", Loc.Get("Shortcut_MarkUnread"), "Conversation", "shift+u", Outlook: "mod+u"),
        new("app.undo", Loc.Get("Shortcut_Undo"), "Conversation", "z", Alt: ["mod+z"], Outlook: "mod+z"),
        new("thread.reply", Loc.Get("Shortcut_Reply"), "Compose", "r", Outlook: "mod+r"),
        new("thread.replyAll", Loc.Get("Shortcut_ReplyAll"), "Compose", "a", Outlook: "mod+shift+r"),
        new("thread.forward", Loc.Get("Shortcut_Forward"), "Compose", "f", Outlook: "mod+f"),
        new("compose.new", Loc.Get("Shortcut_New"), "Compose", "c", Outlook: "mod+n"),
        new("compose.send", Loc.Get("Shortcut_Send"), "Compose", "mod+enter", Global: true, Rebindable: false, Outlook: "mod+enter"),
        new("go.inbox", Loc.Get("Shortcut_GoInbox"), "Go to", "g i", Outlook: "mod+shift+i"),
        new("go.starred", Loc.Get("Shortcut_GoStarred"), "Go to", "g s"),
        new("go.snoozed", Loc.Get("Shortcut_GoSnoozed"), "Go to", "g z"),
        new("go.sent", Loc.Get("Shortcut_GoSent"), "Go to", "g t"),
        new("go.drafts", Loc.Get("Shortcut_GoDrafts"), "Go to", "g d"),
        new("go.archive", Loc.Get("Shortcut_GoArchive"), "Go to", "g e"),
        new("go.all", Loc.Get("Shortcut_GoAll"), "Go to", "g a"),
        new("go.settings", Loc.Get("Shortcut_GoSettings"), "Go to", "g ,"),
        new("app.palette", Loc.Get("Shortcut_Palette"), "App", "mod+k", Global: true, Outlook: "mod+k"),
        new("app.help", Loc.Get("Shortcut_Help"), "App", "?", Outlook: "f1"),
        new("app.sidebar", Loc.Get("Shortcut_Sidebar"), "App", "mod+.", Alt: ["mod+\\"], Outlook: "mod+.", OutlookAlt: ["mod+\\"]),
    ];

    /// <summary>The setting <c>shortcuts</c> as a set: "outlook", else the Gmail-style keys ("default"; "off" turns their single keys off).</summary>
    public static string SetOf(string? setting) => setting == "outlook" ? "outlook" : "default";

    /// <summary>Tags 1–9: the digit keys toggle the tags in sidebar order (in both sets, not when shortcuts are off).</summary>
    public static int? TagDigit(string combo) => combo is { Length: 1 } && combo[0] is >= '1' and <= '9' ? combo[0] - '0' : null;

    /// <summary>Keys that always do the same thing and can't be changed.</summary>
    public static readonly IReadOnlyList<(string Id, string Label, string Group, string Keys)> Fixed =
    [
        ("fixed.enter", Loc.Get("Shortcut_FixedEnter"), "Navigation", "enter"),
        ("fixed.esc", Loc.Get("Shortcut_FixedEsc"), "Navigation", "esc"),
    ];

    public static string[] Steps(string keys) => keys.Split(' ', StringSplitOptions.RemoveEmptyEntries);

    /// <summary>Each action's keys: the user's own (also "" = removed) or the default.</summary>
    public static Dictionary<string, string> Resolve(IReadOnlyDictionary<string, string>? custom, string set = "default")
    {
        var m = new Dictionary<string, string>();
        foreach (var s in All) m[s.Id] = custom is not null && custom.TryGetValue(s.Id, out var k) ? k : s.KeysIn(set);
        return m;
    }

    /// <summary>Every active binding, extra default keys included.</summary>
    public static List<(string Id, string Keys)> ResolveAll(IReadOnlyDictionary<string, string>? custom, string set = "default")
    {
        var o = new List<(string, string)>();
        foreach (var s in All)
        {
            if (custom is not null && custom.TryGetValue(s.Id, out var own))
            {
                if (own.Length > 0) o.Add((s.Id, own));
                continue;
            }
            if (s.KeysIn(set).Length > 0) o.Add((s.Id, s.KeysIn(set)));
            foreach (var a in s.AltIn(set)) o.Add((s.Id, a));
        }
        return o;
    }

    /// <summary>Two bindings can't both work when they are equal or one is the first step of the other.</summary>
    public static bool Collide(string a, string b)
    {
        if (a.Length == 0 || b.Length == 0) return false;
        if (a == b) return true;
        var sa = Steps(a);
        var sb = Steps(b);
        return sa[0] == sb[0] && (sa.Length == 1 || sb.Length == 1);
    }

    /// <summary>The action (or fixed key) that already uses `keys`, other than `id`; null when free.</summary>
    public static string? FindConflict(string id, string keys, IReadOnlyDictionary<string, string>? custom, string set = "default")
    {
        if (keys.Length == 0) return null;
        foreach (var f in Fixed) if (Collide(f.Keys, keys)) return f.Id;
        foreach (var (other, bound) in ResolveAll(custom, set)) if (other != id && Collide(bound, keys)) return other;
        return null;
    }

    /// <summary>A group id ("Navigation", "Conversation", "Compose", "Go to", "App") as shown to people.</summary>
    public static string GroupLabel(string group) => group switch
    {
        "Navigation" => Loc.Get("ShortcutGroup_Navigation"),
        "Conversation" => Loc.Get("ShortcutGroup_Conversation"),
        "Compose" => Loc.Get("ShortcutGroup_Compose"),
        "Go to" => Loc.Get("ShortcutGroup_GoTo"),
        "App" => Loc.Get("ShortcutGroup_App"),
        _ => group,
    };

    public static string Label(string id) =>
        All.FirstOrDefault(s => s.Id == id)?.Label ?? Fixed.FirstOrDefault(f => f.Id == id).Label ?? id;

    /// <summary>
    /// One key press as a combo ("shift+i", "mod+k", "#"), like the web's eventCombo on Windows: key is
    /// the typed character or the key's name ("enter", "esc", "arrowup", "f5"). A character reached only
    /// with Shift or AltGr is its own key: the modifier used to type it is not part of the combo.
    /// </summary>
    public static string Combo(string key, bool ctrl, bool alt, bool shift, bool altGr = false)
    {
        var k = key == " " ? "space" : key.ToLowerInvariant();
        if (k == "escape") k = "esc";
        var isLetter = k.Length == 1 && k[0] is >= 'a' and <= 'z';
        var isChar = k.Length == 1;
        var typedChar = isChar && !(isLetter || char.IsAsciiDigit(k[0]));
        var parts = new List<string>();
        if (ctrl && !(altGr && typedChar)) parts.Add("mod");
        if (alt && !typedChar && !altGr) parts.Add("alt");
        if (shift && (isLetter || !isChar)) parts.Add("shift");
        parts.Add(k);
        return string.Join('+', parts);
    }

    /// <summary>
    /// The recorder, one key at a time: a plain key may start a two-key sequence (the caller finishes
    /// with the first key alone when no second follows); combos with Ctrl or Alt are complete at once; Esc cancels.
    /// </summary>
    public static RecordResult Record(string? first, string combo)
    {
        if (combo == "esc") return new("cancel");
        if (first is not null) return new("done", Keys: first + " " + combo);
        if (combo.StartsWith("mod+", StringComparison.Ordinal) || combo.StartsWith("alt+", StringComparison.Ordinal) || combo.Contains("+mod+", StringComparison.Ordinal) || combo.Contains("+alt+", StringComparison.Ordinal) || combo == "enter")
            return new("done", Keys: combo);
        return new("wait", First: combo);
    }

    private static readonly Dictionary<string, string> KeyLabels = new()
    {
        ["mod"] = Loc.Get("Key_Ctrl"), ["shift"] = Loc.Get("Key_Shift"), ["alt"] = Loc.Get("Key_Alt"), ["enter"] = Loc.Get("Key_Enter"), ["esc"] = Loc.Get("Key_Esc"),
        ["arrowup"] = "↑", ["arrowdown"] = "↓", ["arrowleft"] = "←", ["arrowright"] = "→",
        ["backspace"] = Loc.Get("Key_Backspace"), ["delete"] = Loc.Get("Key_Del"), ["space"] = Loc.Get("Key_Space"), ["insert"] = Loc.Get("Key_Ins"),
    };

    /// <summary>Display tokens for a combo: "mod+k" → [["Ctrl","K"]]; "g i" → [["G"],["I"]].</summary>
    public static List<List<string>> Format(string keys) =>
        [.. Steps(keys).Select(step =>
        {
            var parts = step == "+" ? ["+"] : step.EndsWith("++", StringComparison.Ordinal) ? [.. step[..^2].Split('+'), "+"] : step.Split('+');
            return parts.Select(k => KeyLabels.TryGetValue(k, out var l) ? l : k.Length == 1 ? k.ToUpperInvariant() : char.ToUpperInvariant(k[0]) + k[1..]).ToList();
        })];

    /// <summary>"Ctrl+K", "G then I".</summary>
    public static string Display(string keys) => string.Join(" " + Loc.Get("Shortcut_Then") + " ", Format(keys).Select(s => string.Join('+', s)));
}
