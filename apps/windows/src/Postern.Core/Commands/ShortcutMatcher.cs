using Postern.Core.Settings;

namespace Postern.Core.Commands;

/// <summary>
/// Turns key presses (combos as <see cref="ShortcutModel.Combo"/> writes them) into shortcut
/// actions, like apps/web/src/lib/shortcuts.ts: the user's bindings (customShortcuts) over the
/// defaults, two-key sequences ("g i") within 900 ms, single keys off when the setting
/// <c>shortcuts</c> is "off" (Ctrl/Alt combinations keep working). Keys like Delete, Insert or
/// Backspace (the Outlook set) count as single keys.
/// </summary>
public sealed class ShortcutMatcher
{
    public static readonly TimeSpan SequenceWindow = TimeSpan.FromMilliseconds(900);

    private List<(string Id, string Keys)> _bindings = ShortcutModel.ResolveAll(null);
    private string? _pending;
    private DateTimeOffset _pendingAt;

    public bool SingleKeysOff { get; set; }

    /// <summary>"default" (Gmail-style) or "outlook" (<see cref="ShortcutModel.SetOf"/>).</summary>
    public string Set { get; private set; } = "default";

    public void SetBindings(IReadOnlyDictionary<string, string>? custom, string set = "default")
    {
        Set = ShortcutModel.SetOf(set);
        _bindings = ShortcutModel.ResolveAll(custom, Set);
    }

    /// <summary>The action bound to exactly this combo (no sequences), or null.</summary>
    public string? Lookup(string combo) => _bindings.FirstOrDefault(b => b.Keys == combo).Id;

    /// <summary>The keys bound to an action ("" when none), for menus and tooltips.</summary>
    public string KeysFor(string id) => _bindings.FirstOrDefault(b => b.Id == id).Keys ?? "";

    /// <summary>
    /// One key press. Returns the action id, "" when the press started a sequence (swallow it), or
    /// null when it is not a shortcut. <paramref name="typing"/>: focus is in a text field (only
    /// global shortcuts work then).
    /// </summary>
    public string? Feed(string combo, DateTimeOffset now, bool typing = false)
    {
        var plain = !combo.StartsWith("mod+", StringComparison.Ordinal) && !combo.StartsWith("alt+", StringComparison.Ordinal);
        if (_pending is not null && now - _pendingAt <= SequenceWindow && !typing)
        {
            var seq = _pending + " " + combo;
            _pending = null;
            var hit = _bindings.FirstOrDefault(b => b.Keys == seq);
            if (hit.Id is not null) return hit.Id;
        }
        _pending = null;
        foreach (var (id, keys) in _bindings)
        {
            if (keys != combo) continue;
            var def = ShortcutModel.All.FirstOrDefault(s => s.Id == id);
            if (typing && def?.Global != true) continue;
            if (SingleKeysOff && plain && def?.Global != true) continue;
            return id;
        }
        if (typing || (SingleKeysOff && plain)) return null;
        if (_bindings.Any(b => b.Keys.StartsWith(combo + " ", StringComparison.Ordinal)))
        {
            _pending = combo;
            _pendingAt = now;
            return "";
        }
        return null;
    }
}
