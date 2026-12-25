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
        /// Keys in the Outlook set as on a Mac (first = the one shown); empty: no key there.
        public var outlook: [String] = []
        /// Only in the Outlook set (Shift+Delete deletes forever).
        public var outlookOnly = false

        /// The keys this action has in a set before the user's own: the shown one first.
        public func keys(in set: KeySet) -> [String] {
            if set == .outlook { return outlook }
            if outlookOnly { return [] }
            return ([keys] + alt).filter { !$0.isEmpty }
        }
    }

    /// The key sets: Gmail's ("default"), Outlook's, or none of the single keys ("off").
    public enum KeySet: String, Sendable, Hashable, CaseIterable {
        case gmail = "default", outlook, off

        public init(setting: String) { self = KeySet(rawValue: setting) ?? .gmail }

        public var label: String {
            switch self {
            case .gmail: String(localized: "Gmail")
            case .outlook: String(localized: "Outlook")
            case .off: String(localized: "Off")
            }
        }
    }

    public static let groups = ["Navigation", "Conversation", "Compose", "Go to", "App"]

    /// The group's name for display (the ids above are what the definitions use).
    public static func groupTitle(_ group: String) -> String {
        switch group {
        case "Navigation": String(localized: "Navigation")
        case "Conversation": String(localized: "Conversation")
        case "Compose": String(localized: "Compose")
        case "Go to": String(localized: "Go to")
        default: String(localized: "App")
        }
    }

    public static let all: [Def] = [
        Def(id: "nav.next", label: String(localized: "Next conversation"), group: "Navigation", keys: "j", outlook: ["arrowdown"]),
        Def(id: "nav.prev", label: String(localized: "Previous conversation"), group: "Navigation", keys: "k", outlook: ["arrowup"]),
        Def(id: "nav.open", label: String(localized: "Open conversation"), group: "Navigation", keys: "o"),
        Def(id: "nav.back", label: String(localized: "Back to list"), group: "Navigation", keys: "u"),
        Def(id: "nav.search", label: String(localized: "Search"), group: "Navigation", keys: "/", outlook: ["mod+e", "f3"]),
        Def(id: "select.toggle", label: String(localized: "Select conversation"), group: "Navigation", keys: "x"),
        Def(id: "select.all", label: String(localized: "Select all"), group: "Navigation", keys: "mod+a", outlook: ["mod+a"]),
        // A Mac's ⌫ deletes in Outlook for Mac; only E archives there.
        Def(id: "thread.archive", label: String(localized: "Archive"), group: "Conversation", keys: "e", outlook: ["e"]),
        Def(id: "thread.trash", label: String(localized: "Move to Trash"), group: "Conversation", keys: "#", outlook: ["backspace", "delete"]),
        Def(id: "thread.deleteForever", label: String(localized: "Delete forever (Trash and Spam)"), group: "Conversation", keys: "",
            outlook: ["shift+backspace", "shift+delete"], outlookOnly: true),
        Def(id: "thread.spam", label: String(localized: "Report spam"), group: "Conversation", keys: "!"),
        Def(id: "thread.star", label: String(localized: "Star or unstar"), group: "Conversation", keys: "s", outlook: ["mod+shift+l"]),
        Def(id: "thread.snooze", label: String(localized: "Snooze"), group: "Conversation", keys: "h"),
        Def(id: "thread.followUp", label: String(localized: "Set a follow-up"), group: "Conversation", keys: "shift+h"),
        Def(id: "thread.pin", label: String(localized: "Pin or unpin"), group: "Conversation", keys: "p"),
        Def(id: "thread.mute", label: String(localized: "Mute"), group: "Conversation", keys: "m"),
        Def(id: "thread.move", label: String(localized: "Move to folder"), group: "Conversation", keys: "v", outlook: ["mod+shift+v"]),
        Def(id: "thread.tag", label: String(localized: "Tag"), group: "Conversation", keys: "l"),
        Def(id: "thread.read", label: String(localized: "Mark as read"), group: "Conversation", keys: "shift+i", outlook: ["mod+t"]),
        Def(id: "thread.unread", label: String(localized: "Mark as unread"), group: "Conversation", keys: "shift+u", outlook: ["mod+u"]),
        Def(id: "app.undo", label: String(localized: "Undo the last action"), group: "Conversation", keys: "z", alt: ["mod+z"], outlook: ["mod+z"]),
        Def(id: "thread.reply", label: String(localized: "Reply"), group: "Compose", keys: "r", outlook: ["mod+r"]),
        Def(id: "thread.replyAll", label: String(localized: "Reply all"), group: "Compose", keys: "a", outlook: ["mod+shift+r"]),
        // ⌘F stays Find on a Mac.
        Def(id: "thread.forward", label: String(localized: "Forward"), group: "Compose", keys: "f", outlook: ["mod+shift+f"]),
        Def(id: "compose.new", label: String(localized: "New message"), group: "Compose", keys: "c", outlook: ["mod+n"]),
        Def(id: "compose.send", label: String(localized: "Send"), group: "Compose", keys: "mod+enter", rebindable: false, outlook: ["mod+enter"]),
        Def(id: "go.inbox", label: String(localized: "Go to Inbox"), group: "Go to", keys: "g i", outlook: ["mod+shift+i"]),
        Def(id: "go.starred", label: String(localized: "Go to Starred"), group: "Go to", keys: "g s"),
        Def(id: "go.snoozed", label: String(localized: "Go to Snoozed"), group: "Go to", keys: "g z"),
        Def(id: "go.sent", label: String(localized: "Go to Sent"), group: "Go to", keys: "g t"),
        Def(id: "go.drafts", label: String(localized: "Go to Drafts"), group: "Go to", keys: "g d"),
        Def(id: "go.archive", label: String(localized: "Go to Archive"), group: "Go to", keys: "g e"),
        Def(id: "go.all", label: String(localized: "Go to All mail"), group: "Go to", keys: "g a"),
        Def(id: "go.settings", label: String(localized: "Open settings"), group: "Go to", keys: "g ,"),
        Def(id: "app.palette", label: String(localized: "Command palette"), group: "App", keys: "mod+k", outlook: ["mod+k"]),
        Def(id: "app.help", label: String(localized: "Keyboard shortcuts"), group: "App", keys: "?", outlook: ["f1"]),
        Def(id: "app.sidebar", label: String(localized: "Show or hide the sidebar"), group: "App", keys: "mod+.", alt: ["mod+\\"], outlook: ["mod+."]),
    ]

    /// Keys that always do the same thing and can't be changed.
    public static let fixed: [Def] = [
        Def(id: "fixed.enter", label: String(localized: "Open the highlighted conversation"), group: "Navigation", keys: "enter", rebindable: false),
        Def(id: "fixed.esc", label: String(localized: "Clear the selection, then close the conversation"), group: "Navigation", keys: "esc", rebindable: false),
        // 1 to 9: shown as one row; every digit is taken (see `conflict`).
        Def(id: "fixed.tags", label: String(localized: "Add or remove the 1st to 9th tag"), group: "Conversation", keys: "1", rebindable: false),
    ]

    /// The tag a digit key toggles: 1 → the first tag (index 0) … 9; nil for anything else.
    public static func tagIndex(_ combo: String) -> Int? {
        guard combo.count == 1, let n = Int(combo), (1...9).contains(n) else { return nil }
        return n - 1
    }

    public static func steps(_ keys: String) -> [String] { keys.split(whereSeparator: \.isWhitespace).map(String.init) }

    /// The actions a set has (Delete forever only in Outlook's).
    public static func defs(in set: KeySet) -> [Def] { all.filter { !$0.outlookOnly || set == .outlook } }

    /// The keys in effect for each action ("" = removed or none in this set). The user's own
    /// keys apply on top of either set.
    public static func bindings(_ custom: [String: String], set: KeySet = .gmail) -> [String: String] {
        Dictionary(uniqueKeysWithValues: defs(in: set).map { ($0.id, custom[$0.id] ?? $0.keys(in: set).first ?? "") })
    }

    /// Every active binding, extra default keys included.
    public static func allBindings(_ custom: [String: String], set: KeySet = .gmail) -> [(id: String, keys: String)] {
        var out: [(String, String)] = []
        for s in defs(in: set) {
            if let own = custom[s.id] {
                if !own.isEmpty { out.append((s.id, own)) }
                continue
            }
            for k in s.keys(in: set) { out.append((s.id, k)) }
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
    public static func conflict(for id: String, keys: String, custom: [String: String], set: KeySet = .gmail) -> String? {
        guard !keys.isEmpty else { return nil }
        for f in fixed where f.id != "fixed.tags" && collide(f.keys, keys) { return f.id }
        if set != .off, let first = steps(keys).first, tagIndex(first) != nil { return "fixed.tags" }
        for b in allBindings(custom, set: set) where b.id != id && collide(b.keys, keys) { return b.id }
        return nil
    }

    public static func label(_ id: String) -> String {
        (all + fixed).first { $0.id == id }?.label ?? id
    }

    /// Display tokens: "mod+k" → ["⌘", "K"]; "g i" → ["G", "then", "I"].
    public static func display(_ keys: String) -> [String] {
        let names = ["mod": "⌘", "shift": "⇧", "alt": "⌥", "enter": "↩", "esc": String(localized: "Esc"), "arrowup": "↑", "arrowdown": "↓",
                     "arrowleft": "←", "arrowright": "→", "backspace": "⌫", "delete": "⌦", "space": String(localized: "Space"),
                     "f1": "F1", "f3": "F3"]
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
