import Foundation

/// The keyboard shortcut registry the account's `customShortcuts` refer to (the web's
/// lib/shortcuts.ts): default keys, user overrides, two-key sequences ("g i") and conflicts.
/// Combos are written the web's way: "e", "shift+i", "mod+k", "g i".
public enum SettingsShortcuts {
    public struct Def: Sendable, Hashable, Identifiable {
        public var id: String
        public var label: String
        public var group: String
        public var keys: String
        public var alt: [String] = []
        public var rebindable = true
    }

    public static let groups = ["Navigation", "Conversation", "Compose", "Go to", "App"]

    public static let all: [Def] = [
        Def(id: "nav.next", label: "Next conversation", group: "Navigation", keys: "j"),
        Def(id: "nav.prev", label: "Previous conversation", group: "Navigation", keys: "k"),
        Def(id: "nav.open", label: "Open conversation", group: "Navigation", keys: "o"),
        Def(id: "nav.back", label: "Back to list", group: "Navigation", keys: "u"),
        Def(id: "nav.search", label: "Search", group: "Navigation", keys: "/"),
        Def(id: "select.toggle", label: "Select conversation", group: "Navigation", keys: "x"),
        Def(id: "select.all", label: "Select all", group: "Navigation", keys: "mod+a"),
        Def(id: "thread.archive", label: "Archive", group: "Conversation", keys: "e"),
        Def(id: "thread.trash", label: "Move to Trash", group: "Conversation", keys: "#"),
        Def(id: "thread.spam", label: "Report spam", group: "Conversation", keys: "!"),
        Def(id: "thread.star", label: "Star or unstar", group: "Conversation", keys: "s"),
        Def(id: "thread.snooze", label: "Snooze", group: "Conversation", keys: "h"),
        Def(id: "thread.followUp", label: "Set a follow-up", group: "Conversation", keys: "shift+h"),
        Def(id: "thread.pin", label: "Pin or unpin", group: "Conversation", keys: "p"),
        Def(id: "thread.mute", label: "Mute", group: "Conversation", keys: "m"),
        Def(id: "thread.move", label: "Move to folder", group: "Conversation", keys: "v"),
        Def(id: "thread.tag", label: "Tag", group: "Conversation", keys: "l"),
        Def(id: "thread.read", label: "Mark as read", group: "Conversation", keys: "shift+i"),
        Def(id: "thread.unread", label: "Mark as unread", group: "Conversation", keys: "shift+u"),
        Def(id: "app.undo", label: "Undo the last action", group: "Conversation", keys: "z", alt: ["mod+z"]),
        Def(id: "thread.reply", label: "Reply", group: "Compose", keys: "r"),
        Def(id: "thread.replyAll", label: "Reply all", group: "Compose", keys: "a"),
        Def(id: "thread.forward", label: "Forward", group: "Compose", keys: "f"),
        Def(id: "compose.new", label: "New message", group: "Compose", keys: "c"),
        Def(id: "compose.send", label: "Send", group: "Compose", keys: "mod+enter", rebindable: false),
        Def(id: "go.inbox", label: "Go to Inbox", group: "Go to", keys: "g i"),
        Def(id: "go.starred", label: "Go to Starred", group: "Go to", keys: "g s"),
        Def(id: "go.snoozed", label: "Go to Snoozed", group: "Go to", keys: "g z"),
        Def(id: "go.sent", label: "Go to Sent", group: "Go to", keys: "g t"),
        Def(id: "go.drafts", label: "Go to Drafts", group: "Go to", keys: "g d"),
        Def(id: "go.archive", label: "Go to Archive", group: "Go to", keys: "g e"),
        Def(id: "go.all", label: "Go to All mail", group: "Go to", keys: "g a"),
        Def(id: "go.settings", label: "Open settings", group: "Go to", keys: "g ,"),
        Def(id: "app.palette", label: "Command palette", group: "App", keys: "mod+k"),
        Def(id: "app.help", label: "Keyboard shortcuts", group: "App", keys: "?"),
        Def(id: "app.sidebar", label: "Show or hide the sidebar", group: "App", keys: "mod+.", alt: ["mod+\\"]),
    ]

    /// Keys that always do the same thing and can't be changed.
    public static let fixed: [Def] = [
        Def(id: "fixed.enter", label: "Open the highlighted conversation", group: "Navigation", keys: "enter", rebindable: false),
        Def(id: "fixed.esc", label: "Clear the selection, then close the conversation", group: "Navigation", keys: "esc", rebindable: false),
    ]

    public static func steps(_ keys: String) -> [String] { keys.split(whereSeparator: \.isWhitespace).map(String.init) }

    /// The keys in effect for each action ("" = removed).
    public static func bindings(_ custom: [String: String]) -> [String: String] {
        Dictionary(uniqueKeysWithValues: all.map { ($0.id, custom[$0.id] ?? $0.keys) })
    }

    /// Every active binding, extra default keys included.
    public static func allBindings(_ custom: [String: String]) -> [(id: String, keys: String)] {
        var out: [(String, String)] = []
        for s in all {
            if let own = custom[s.id] {
                if !own.isEmpty { out.append((s.id, own)) }
                continue
            }
            out.append((s.id, s.keys))
            for a in s.alt { out.append((s.id, a)) }
        }
        return out.map { (id: $0.0, keys: $0.1) }
    }

    /// Two bindings can't both work when they are equal or one is the first step of the other.
    public static func collide(_ a: String, _ b: String) -> Bool {
        guard !a.isEmpty, !b.isEmpty else { return false }
        if a == b { return true }
        let sa = steps(a), sb = steps(b)
        return sa.first == sb.first && (sa.count == 1 || sb.count == 1)
    }

    /// The action that already uses `keys`, other than `id` (or a fixed key's id); nil when free.
    public static func conflict(for id: String, keys: String, custom: [String: String]) -> String? {
        guard !keys.isEmpty else { return nil }
        for f in fixed where collide(f.keys, keys) { return f.id }
        for b in allBindings(custom) where b.id != id && collide(b.keys, keys) { return b.id }
        return nil
    }

    public static func label(_ id: String) -> String {
        (all + fixed).first { $0.id == id }?.label ?? id
    }

    /// Display tokens: "mod+k" → ["⌘", "K"]; "g i" → ["G", "then", "I"].
    public static func display(_ keys: String) -> [String] {
        let names = ["mod": "⌘", "shift": "⇧", "alt": "⌥", "enter": "↩", "esc": "Esc", "arrowup": "↑", "arrowdown": "↓",
                     "arrowleft": "←", "arrowright": "→", "backspace": "⌫", "delete": "⌦", "space": "Space"]
        var out: [String] = []
        for (i, step) in steps(keys).enumerated() {
            if i > 0 { out.append("then") }
            out.append(step.split(separator: "+").map { names[String($0)] ?? $0.uppercased() }.joined())
        }
        return out
    }

    /// One recorded key press: what the recorder does next.
    public enum RecordStep: Equatable, Sendable { case cancel, wait(String), done(String) }

    /// Any plain key may start a two-key sequence; combos with ⌘/⌥ (and Return) are complete at once; Esc cancels.
    public static func record(first: String?, combo: String) -> RecordStep {
        if combo == "esc" { return .cancel }
        if let first { return .done("\(first) \(combo)") }
        if combo.hasPrefix("mod+") || combo.hasPrefix("alt+") || combo.contains("+mod+") || combo.contains("+alt+") || combo == "enter" { return .done(combo) }
        return .wait(combo)
    }

    /// A key press as a combo, the web's eventCombo rules: a character reached through Shift or
    /// Option ("#", "?") is its own key; Shift is recorded only for letters and named keys.
    public static func combo(characters: String, command: Bool, option: Bool, shift: Bool, named: String? = nil) -> String {
        var key = (named ?? characters).lowercased()
        if key == " " { key = "space" }
        let isLetter = key.count == 1 && key.first!.isLetter && key.first!.isASCII
        let isChar = key.count == 1
        let typedChar = isChar && !(key.first!.isASCII && (key.first!.isLetter || key.first!.isNumber))
        var parts: [String] = []
        if command { parts.append("mod") }
        if option && !typedChar { parts.append("alt") }
        if shift && (isLetter || !isChar) { parts.append("shift") }
        parts.append(key)
        return parts.joined(separator: "+")
    }
}
