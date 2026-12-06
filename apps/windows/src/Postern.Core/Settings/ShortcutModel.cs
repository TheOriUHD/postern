namespace Postern.Core.Settings;

/// <summary>A keyboard shortcut action (web: lib/shortcuts.ts SHORTCUTS).</summary>
public sealed record ShortcutDef(string Id, string Label, string Group, string Keys, bool Global = false, string[]? Alt = null, bool Rebindable = true);

/// <summary>The outcome of one key press while recording: cancel, wait for a second key, or done.</summary>
public sealed record RecordResult(string Kind, string? First = null, string? Keys = null);

/// <summary>
/// The keyboard shortcut registry and its rules, a port of apps/web/src/lib/shortcuts.ts: default keys,
/// the user's own keys (AccountSettings.customShortcuts, actionId → combo), conflicts, two-key
/// sequences ("g i") and how combos are shown on Windows ("Ctrl+K").
/// </summary>
public static class ShortcutModel
{
    public static readonly string[] Groups = ["Navigation", "Conversation", "Compose", "Go to", "App"];

    public static readonly IReadOnlyList<ShortcutDef> All =
    [
        new("nav.next", "Next conversation", "Navigation", "j"),
        new("nav.prev", "Previous conversation", "Navigation", "k"),
        new("nav.open", "Open conversation", "Navigation", "o"),
        new("nav.back", "Back to list", "Navigation", "u"),
        new("nav.search", "Search", "Navigation", "/"),
        new("select.toggle", "Select conversation", "Navigation", "x"),
        new("select.all", "Select all", "Navigation", "mod+a"),
        new("thread.archive", "Archive", "Conversation", "e"),
        new("thread.trash", "Move to Trash", "Conversation", "#"),
        new("thread.spam", "Report spam", "Conversation", "!"),
        new("thread.star", "Star or unstar", "Conversation", "s"),
        new("thread.snooze", "Snooze", "Conversation", "h"),
        new("thread.followUp", "Set a follow-up", "Conversation", "shift+h"),
        new("thread.pin", "Pin or unpin", "Conversation", "p"),
        new("thread.mute", "Mute", "Conversation", "m"),
        new("thread.move", "Move to folder", "Conversation", "v"),
        new("thread.tag", "Tag", "Conversation", "l"),
        new("thread.read", "Mark as read", "Conversation", "shift+i"),
        new("thread.unread", "Mark as unread", "Conversation", "shift+u"),
        new("app.undo", "Undo the last action", "Conversation", "z", Alt: ["mod+z"]),
        new("thread.reply", "Reply", "Compose", "r"),
        new("thread.replyAll", "Reply all", "Compose", "a"),
        new("thread.forward", "Forward", "Compose", "f"),
        new("compose.new", "New message", "Compose", "c"),
        new("compose.send", "Send", "Compose", "mod+enter", Global: true, Rebindable: false),
        new("go.inbox", "Go to Inbox", "Go to", "g i"),
        new("go.starred", "Go to Starred", "Go to", "g s"),
        new("go.snoozed", "Go to Snoozed", "Go to", "g z"),
        new("go.sent", "Go to Sent", "Go to", "g t"),
        new("go.drafts", "Go to Drafts", "Go to", "g d"),
        new("go.archive", "Go to Archive", "Go to", "g e"),
        new("go.all", "Go to All mail", "Go to", "g a"),
        new("go.settings", "Open settings", "Go to", "g ,"),
        new("app.palette", "Command palette", "App", "mod+k", Global: true),
        new("app.help", "Keyboard shortcuts", "App", "?"),
        new("app.sidebar", "Show or hide the sidebar", "App", "mod+.", Alt: ["mod+\\"]),
    ];

    /// <summary>Keys that always do the same thing and can't be changed.</summary>
    public static readonly IReadOnlyList<(string Id, string Label, string Group, string Keys)> Fixed =
    [
        ("fixed.enter", "Open the highlighted conversation", "Navigation", "enter"),
        ("fixed.esc", "Clear the selection, then close the conversation", "Navigation", "esc"),
    ];

    public static string[] Steps(string keys) => keys.Split(' ', StringSplitOptions.RemoveEmptyEntries);

    /// <summary>Each action's keys: the user's own (also "" = removed) or the default.</summary>
    public static Dictionary<string, string> Resolve(IReadOnlyDictionary<string, string>? custom)
    {
        var m = new Dictionary<string, string>();
        foreach (var s in All) m[s.Id] = custom is not null && custom.TryGetValue(s.Id, out var k) ? k : s.Keys;
        return m;
    }

    /// <summary>Every active binding, extra default keys included.</summary>
    public static List<(string Id, string Keys)> ResolveAll(IReadOnlyDictionary<string, string>? custom)
    {
        var o = new List<(string, string)>();
        foreach (var s in All)
        {
            if (custom is not null && custom.TryGetValue(s.Id, out var own))
            {
                if (own.Length > 0) o.Add((s.Id, own));
                continue;
            }
            o.Add((s.Id, s.Keys));
            foreach (var a in s.Alt ?? []) o.Add((s.Id, a));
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
    public static string? FindConflict(string id, string keys, IReadOnlyDictionary<string, string>? custom)
    {
        if (keys.Length == 0) return null;
        foreach (var f in Fixed) if (Collide(f.Keys, keys)) return f.Id;
        foreach (var (other, bound) in ResolveAll(custom)) if (other != id && Collide(bound, keys)) return other;
        return null;
    }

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
        ["mod"] = "Ctrl", ["shift"] = "Shift", ["alt"] = "Alt", ["enter"] = "Enter", ["esc"] = "Esc",
        ["arrowup"] = "↑", ["arrowdown"] = "↓", ["arrowleft"] = "←", ["arrowright"] = "→",
        ["backspace"] = "Backspace", ["delete"] = "Del", ["space"] = "Space",
    };

    /// <summary>Display tokens for a combo: "mod+k" → [["Ctrl","K"]]; "g i" → [["G"],["I"]].</summary>
    public static List<List<string>> Format(string keys) =>
        [.. Steps(keys).Select(step =>
        {
            var parts = step == "+" ? ["+"] : step.EndsWith("++", StringComparison.Ordinal) ? [.. step[..^2].Split('+'), "+"] : step.Split('+');
            return parts.Select(k => KeyLabels.TryGetValue(k, out var l) ? l : k.Length == 1 ? k.ToUpperInvariant() : char.ToUpperInvariant(k[0]) + k[1..]).ToList();
        })];

    /// <summary>"Ctrl+K", "G then I".</summary>
    public static string Display(string keys) => string.Join(" then ", Format(keys).Select(s => string.Join('+', s)));
}
