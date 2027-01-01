import AppKit
import PosternKit
import SwiftUI

/// The web app's shortcut actions ("thread.archive", "go.inbox", …), run against a window.
/// Single keys, the command palette and the menus all go through here.
@MainActor
enum ShortcutAction {
    static func perform(_ id: String, model: WindowModel) {
        let sel = model.selection
        switch id {
        case "nav.next": model.selectNext(1)
        case "nav.prev": model.selectNext(-1)
        case "nav.open":
            if let c = model.markingCursor { model.selection = [c] } else if sel.isEmpty { model.selectNext(1) }
        case "nav.back": model.selection = []
        case "nav.search": model.searchFocused = true
        case "select.all": model.selectAll()
        case "select.toggle": model.toggleMark()
        case "thread.archive": if model.canArchive { model.archive(animated: false) }
        case "thread.trash": if model.hasSelection { model.trash() }
        case "thread.deleteForever":
            guard model.hasSelection else { break }
            if model.inTrashOrSpam {
                model.confirmation = .deleteForever(sel)
            } else {
                ToastCenter.shared.show(String(localized: "Deleting forever works in Trash and Junk. Elsewhere, move to Trash first."))
            }
        case "thread.spam": if model.hasSelection { model.spam() }
        case "thread.star": if model.hasSelection { model.toggleFlag() }
        case "thread.snooze": if model.hasSelection { model.picker = .snooze(sel) }
        case "thread.followUp": if model.hasSelection { model.picker = .followUp(sel) }
        case "thread.pin": if model.hasSelection { model.togglePin() }
        case "thread.mute": if model.hasSelection { model.toggleMute() }
        case "thread.move": if model.hasSelection { model.picker = .move(sel) }
        case "thread.tag": if model.hasSelection { model.picker = .tag(sel) }
        case "thread.read": if model.hasSelection { model.setRead(sel, read: true) }
        case "thread.unread": if model.hasSelection { model.setRead(sel, read: false) }
        case "app.undo": model.undo()
        case "thread.reply": model.reply(.reply)
        case "thread.replyAll": model.reply(.replyAll)
        case "thread.forward": model.reply(.forward)
        case "compose.new": model.compose(.new())
        case "go.inbox": model.go(to: .inbox)
        case "go.starred": model.go(to: .view("starred"))
        case "go.snoozed": model.go(to: .view("snoozed"))
        case "go.sent": model.go(to: .view("sent"))
        case "go.drafts": model.go(to: .drafts)
        case "go.archive": model.go(to: .view("archive"))
        case "go.all": model.go(to: .view("all"))
        case "go.settings": NSApp.sendAction(Selector(("showSettingsWindow:")), to: nil, from: nil)
        case "app.palette": model.paletteShown = true
        case "app.help": model.helpShown = true
        case "app.sidebar": NSApp.sendAction(#selector(NSSplitViewController.toggleSidebar(_:)), to: nil, from: nil)
        default: break
        }
    }
}

/// Keyboard shortcuts for one mail window, as the web app has them: Gmail's single keys (j, k, e,
/// #, g i …) or Outlook's (⌘ keys, Delete, F1, F3), the account's custom keys on top, or only ⌘
/// keys when shortcuts are off. 1–9 toggle the first nine tags (not when off). Keys go to text
/// fields as usual: nothing fires while you type.
@MainActor
final class KeyShortcutMonitor {
    private var monitor: Any?
    private weak var window: NSWindow?
    private weak var model: WindowModel?
    private var pending: String?
    private var pendingAt = Date.distantPast

    func attach(window: NSWindow, model: WindowModel) {
        self.window = window
        self.model = model
        TabFocus.shared.watch(window)
        guard monitor == nil else { return }
        monitor = NSEvent.addLocalMonitorForEvents(matching: .keyDown) { [weak self] event in
            MainActor.assumeIsolated { self?.handle(event) ?? false } ? nil : event
        }
    }

    func detach() {
        if let monitor { NSEvent.removeMonitor(monitor) }
        monitor = nil
    }

    private func handle(_ event: NSEvent) -> Bool {
        guard let window, let model, event.window === window, window.attachedSheet == nil else { return false }
        if AppLock.shared.enabled && AppLock.shared.locked { return false }
        if let fr = window.firstResponder, fr is NSText || fr is NSTextView || fr is NSTextField { return false }
        let flags = event.modifierFlags.intersection(.deviceIndependentFlagsMask)
        if flags.contains(.control) { return false }
        let named: String? = switch event.keyCode {
        case 36, 76: "enter"
        case 53: "esc"
        case 51: "backspace"
        case 117: "delete"
        case 123: "arrowleft"
        case 124: "arrowright"
        case 125: "arrowdown"
        case 126: "arrowup"
        case 122: "f1"
        case 99: "f3"
        default: nil
        }
        let chars = event.charactersIgnoringModifiers ?? ""
        guard named != nil || !chars.isEmpty else { return false }
        let combo = SettingsShortcuts.combo(characters: chars, command: flags.contains(.command), option: flags.contains(.option),
                                            shift: flags.contains(.shift), named: named)

        // Esc: close the reply, then clear the selection.
        if combo == "esc" {
            if model.inlineReply != nil { return false }
            if !model.selection.isEmpty { model.selection = []; return true }
            return false
        }
        // ← and → would hand the keyboard to the sidebar or the message: only after Tab.
        if combo == "arrowleft" || combo == "arrowright", !TabFocus.shared.active,
           let table = window.firstResponder as? NSTableView, table.effectiveStyle != .sourceList { return true }
        // Arrows and Return belong to the list.
        if combo == "enter" || named?.hasPrefix("arrow") == true { return false }

        let set = SettingsShortcuts.KeySet(setting: model.store.settings.shortcuts)
        let custom = model.store.settings.customShortcuts
        // 1–9: the n-th tag on or off.
        if set != .off, let i = SettingsShortcuts.tagIndex(combo) {
            guard model.hasSelection else { return false }
            model.toggleTag(number: i)
            return true
        }
        let bindings = set == .off
            ? SettingsShortcuts.allBindings(custom).filter { $0.keys.hasPrefix("mod+") }
            : SettingsShortcuts.allBindings(custom, set: set)
        // ⌘ combos stay with the menu bar (⌘Z, ⌘A, ⌘R …), except the palette, the user's own keys
        // and Outlook's that the menus don't have (⌘T read, ⌘U unread, ⇧⌘V move, ⌘E search, ⇧⌘I Inbox).
        if combo.hasPrefix("mod+") {
            guard let b = bindings.first(where: { b in
                b.keys == combo && (b.id == "app.palette" || custom[b.id] == combo || (set == .outlook && Self.outlookOwn.contains(b.id)))
            }) else { return false }
            ShortcutAction.perform(b.id, model: model)
            return true
        }
        // Delete, F1, F3: only when a binding uses them (else Delete stays with the list).
        if named != nil {
            guard let b = bindings.first(where: { $0.keys == combo }) else { return false }
            ShortcutAction.perform(b.id, model: model)
            return true
        }

        if let first = pending, Date().timeIntervalSince(pendingAt) < 1.2 {
            pending = nil
            if let b = bindings.first(where: { $0.keys == "\(first) \(combo)" }) {
                ShortcutAction.perform(b.id, model: model)
                return true
            }
        }
        pending = nil
        if bindings.contains(where: { SettingsShortcuts.steps($0.keys).count == 2 && SettingsShortcuts.steps($0.keys).first == combo }) {
            pending = combo
            pendingAt = Date()
            return true
        }
        if let b = bindings.first(where: { $0.keys == combo }) {
            ShortcutAction.perform(b.id, model: model)
            return true
        }
        return false
    }

    /// Outlook's ⌘ keys with no menu item that has them.
    private static let outlookOwn: Set<String> = ["thread.read", "thread.unread", "thread.move", "nav.search", "go.inbox"]
}

/// ⌘K: every action, place and setting by name.
struct CommandPalette: View {
    let model: WindowModel
    @Environment(\.dismiss) private var dismiss
    @State private var query = ""
    @State private var highlighted = 0
    @FocusState private var focused: Bool
    #if DEBUG
    /// Development only (DevScript "palette <query>"): the palette opens with this typed.
    static var devQuery: String?

    init(model: WindowModel) {
        self.model = model
        _query = State(initialValue: Self.devQuery ?? "")
        Self.devQuery = nil
    }
    #endif

    struct Item: Identifiable {
        let id: String
        let title: String
        let group: String
        let symbol: String
        var keys: String = ""
        let run: @MainActor () -> Void
    }

    private var items: [Item] {
        var out: [Item] = []
        let store = model.store
        let custom = store.settings.customShortcuts
        let set = SettingsShortcuts.KeySet(setting: store.settings.shortcuts)
        let keys = SettingsShortcuts.bindings(custom, set: set)
        let skip: Set<String> = ["app.palette", "nav.open", "select.toggle", "compose.send"]
        let hasThread = model.hasSelection
        for d in SettingsShortcuts.defs(in: set) where !skip.contains(d.id) {
            if d.id.hasPrefix("thread."), !hasThread, !["thread.reply", "thread.replyAll", "thread.forward"].contains(d.id) { continue }
            if ["thread.reply", "thread.replyAll", "thread.forward"].contains(d.id), model.detail == nil { continue }
            out.append(Item(id: d.id, title: d.label, group: SettingsShortcuts.groupTitle(d.group), symbol: symbol(d.id), keys: keys[d.id] ?? "") {
                ShortcutAction.perform(d.id, model: model)
            })
        }
        if model.markAllReadCommands != nil {
            out.append(Item(id: "list.markAllRead", title: String(localized: "Mark All as Read"), group: String(localized: "Conversation"), symbol: "envelope.open", keys: "⌥⇧⌘C") {
                model.markAllRead()
            })
        }
        for mb in store.mailboxes {
            out.append(Item(id: "mb:\(mb.id)", title: String(localized: "Go to \(mb.title)"), group: String(localized: "Mailboxes"), symbol: "tray") {
                model.go(to: .mailbox(mb.id))
            })
            for f in store.folderTree(mailbox: mb.id).map(\.folder) where f.selectable && f.role != .inbox {
                out.append(Item(id: "f:\(f.id)", title: String(localized: "Go to \(f.shownPath)"), group: mb.title, symbol: FolderLabel.symbol(f.role)) {
                    model.go(to: .folder(f.id))
                })
            }
        }
        for t in store.tags {
            out.append(Item(id: "t:\(t.id)", title: String(localized: "Go to tag \(t.name)"), group: String(localized: "Tags"), symbol: "tag") { model.go(to: .tag(t.id)) })
            if hasThread {
                let ids = model.selection
                out.append(Item(id: "tt:\(t.id)", title: String(localized: "Tag with \(t.name)"), group: String(localized: "Tags"), symbol: "tag.fill") {
                    model.setTag(ids, tag: t, add: true)
                })
            }
        }
        if hasThread {
            for r in QuickStepCenter.shared.quickSteps {
                out.append(Item(id: "qs:\(r.id)", title: String(localized: "Quick Step: \(r.name)"), group: String(localized: "Quick Steps"), symbol: QuickSteps.symbol(r),
                                keys: r.quickStep?.shortcut.map { "⌃⌘\($0)" } ?? "") {
                    QuickStepCenter.shared.run(r, model: model)
                })
            }
        }
        for s in store.spaces {
            out.append(Item(id: "s:\(s.id)", title: String(localized: "Go to Space \(s.name)"), group: String(localized: "Spaces"), symbol: "circle.grid.2x2") { model.go(to: .space(s.id)) })
        }
        out += moreItems(hasThread: hasThread)
        out.append(Item(id: "check", title: String(localized: "Check for New Mail"), group: String(localized: "App"), symbol: "arrow.clockwise") { Task { await model.refresh() } })
        return out
    }

    /// The rest of the web palette (apps/web/src/features/palette/commands.ts): the other
    /// lists, writing from each address, every settings screen, theme and density.
    private func moreItems(hasThread: Bool) -> [Item] {
        let store = model.store
        let go = String(localized: "Go to")
        let app = String(localized: "App")
        var out: [Item] = []
        if hasThread {
            out.append(Item(id: "select.none", title: String(localized: "Clear Selection"), group: String(localized: "Navigation"), symbol: "circle.slash") { model.selection = [] })
        }
        let places: [(String, String, String, SidebarItem)] = [
            ("go.followups", String(localized: "Go to Follow-Ups"), "arrowshape.turn.up.backward.badge.clock", .view("followups")),
            ("go.screener", String(localized: "Go to Screener"), "person.crop.circle.badge.questionmark", .view("screener")),
            ("go.scheduled", String(localized: "Go to Scheduled"), "paperplane.circle", .outbox),
            ("go.spam", String(localized: "Go to Junk"), "xmark.bin", .view("spam")),
            ("go.trash", String(localized: "Go to Trash"), "trash", .view("trash")),
        ]
        for (id, title, symbol, item) in places {
            out.append(Item(id: id, title: title, group: go, symbol: symbol) { model.go(to: item) })
        }
        out.append(Item(id: "app.subscriptions", title: String(localized: "Subscriptions…"), group: go, symbol: "newspaper") { model.subscriptionsShown = true })
        if store.identities.count > 1 {
            for i in store.identities {
                out.append(Item(id: "compose.from.\(i.id)", title: String(localized: "New Message from \(i.email)"), group: String(localized: "Compose"), symbol: "square.and.pencil") {
                    model.compose(.new(identityId: i.id))
                })
            }
        }
        let admin = store.user?.role == "admin"
        for p in SettingsPane.allCases where p.group != .hub || admin {
            out.append(Item(id: "settings.\(p.rawValue)", title: String(localized: "Settings: \(p.title)"), group: app, symbol: "gearshape") { SettingsPane.open(p) })
        }
        out.append(Item(id: "app.addMailbox", title: String(localized: "Add a Mailbox…"), group: app, symbol: "plus.circle") { SettingsPane.open(.mailboxes) })
        out.append(Item(id: "app.pair", title: String(localized: "Connect a Device…"), group: app, symbol: "qrcode") { SettingsPane.open(.devices) })
        out.append(Item(id: "app.thisMac", title: String(localized: "Options for This Mac…"), group: app, symbol: "desktopcomputer") { SettingsPane.open(.thisMac) })
        let themes: [(String, String, String)] = [
            ("dark", String(localized: "Theme: Dark"), "moon"),
            ("light", String(localized: "Theme: Light"), "sun.max"),
            ("system", String(localized: "Theme: Match System"), "circle.lefthalf.filled"),
        ]
        for (value, title, symbol) in themes where store.settings.theme != value {
            out.append(Item(id: "app.theme.\(value)", title: title, group: app, symbol: symbol) { setTheme(value) })
        }
        let density = ListDensity(rawValue: UserDefaults.standard.string(forKey: "listDensity") ?? "") ?? .standard
        for d in ListDensity.allCases where d != density {
            let title = switch d {
            case .compact: String(localized: "List Density: Compact")
            case .standard: String(localized: "List Density: Standard")
            case .comfortable: String(localized: "List Density: Comfortable")
            }
            out.append(Item(id: "app.density.\(d.rawValue)", title: title, group: app, symbol: "list.bullet") { UserDefaults.standard.set(d.rawValue, forKey: "listDensity") })
        }
        if model.hasColumns {
            let columns = model.showsColumns
            out.append(Item(id: "app.listLayout", title: columns ? String(localized: "Use Row Layout") : String(localized: "Use Column Layout"),
                            group: app, symbol: columns ? "list.bullet" : "tablecells") { model.setListLayout(columns ? .rows : .columns) })
        }
        if AppLock.shared.enabled {
            out.append(Item(id: "app.lock", title: String(localized: "Lock Postern"), group: app, symbol: "lock") { AppLock.shared.lockNow() })
        }
        out.append(Item(id: "app.signOut", title: String(localized: "Sign Out…"), group: app, symbol: "rectangle.portrait.and.arrow.right") { SettingsPane.open(.thisMac) })
        return out
    }

    private func setTheme(_ value: String) {
        let api = model.store.api
        Task {
            do {
                _ = try await api.updateSettings(.account(.theme, .string(value)))
            } catch {
                ToastCenter.shared.show(String(localized: "That setting wasn't saved: \(error.localizedDescription)"))
            }
        }
    }

    private var filtered: [Item] {
        let q = query.trimmingCharacters(in: .whitespaces)
        var list = q.isEmpty ? items : items.filter { $0.title.localizedCaseInsensitiveContains(q) || $0.group.localizedCaseInsensitiveContains(q) }
        if !q.isEmpty {
            list.append(Item(id: "search", title: String(localized: "Search mail for “\(q)”"), group: String(localized: "Search"), symbol: "magnifyingglass") {
                model.searchText = q
                model.submitSearch()
            })
        }
        return list
    }

    var body: some View {
        let list = filtered
        VStack(spacing: 0) {
            HStack(spacing: 8) {
                Image(systemName: "magnifyingglass").foregroundStyle(.secondary)
                TextField("Type a command or place", text: $query)
                    .textFieldStyle(.plain)
                    .font(.system(size: 16))
                    .focused($focused)
                    .onSubmit { run(list) }
                    .onKeyPress(.downArrow) { highlighted = min(highlighted + 1, max(list.count - 1, 0)); return .handled }
                    .onKeyPress(.upArrow) { highlighted = max(highlighted - 1, 0); return .handled }
            }
            .padding(14)
            Divider()
            ScrollViewReader { proxy in
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 0) {
                        ForEach(Array(list.enumerated()), id: \.element.id) { i, item in
                            HStack(spacing: 10) {
                                Image(systemName: item.symbol).frame(width: 18).foregroundStyle(i == highlighted ? .white : .secondary)
                                Text(item.title)
                                Spacer()
                                Text(item.group).font(.caption).foregroundStyle(i == highlighted ? .white.opacity(0.8) : .secondary)
                                if !item.keys.isEmpty {
                                    KeyCaps(keys: item.keys, inverted: i == highlighted)
                                }
                            }
                            .padding(.horizontal, 12)
                            .padding(.vertical, 6)
                            .foregroundStyle(i == highlighted ? .white : .primary)
                            .background(i == highlighted ? Color.accentColor : .clear, in: RoundedRectangle(cornerRadius: 6))
                            .contentShape(Rectangle())
                            .onTapGesture {
                                highlighted = i
                                run(list)
                            }
                            .id(i)
                        }
                    }
                    .padding(6)
                }
                .onChange(of: highlighted) { _, i in proxy.scrollTo(i) }
            }
            .frame(height: 340)
        }
        .frame(width: 560)
        .onAppear { focused = true }
        .onChange(of: query) { highlighted = 0 }
        .onExitCommand { dismiss() }
    }

    private func run(_ list: [Item]) {
        guard list.indices.contains(highlighted) else { return }
        let item = list[highlighted]
        dismiss()
        DispatchQueue.main.async { item.run() }
    }

    private func symbol(_ id: String) -> String {
        switch id {
        case "nav.next": "chevron.down"
        case "nav.prev": "chevron.up"
        case "nav.back": "list.bullet"
        case "nav.search": "magnifyingglass"
        case "select.all": "checkmark.circle"
        case "thread.archive": "archivebox"
        case "thread.trash": "trash"
        case "thread.spam": "xmark.bin"
        case "thread.star": "star"
        case "thread.snooze": "clock"
        case "thread.followUp": "arrowshape.turn.up.backward.badge.clock"
        case "thread.pin": "pin"
        case "thread.mute": "bell.slash"
        case "thread.move": "folder"
        case "thread.tag": "tag"
        case "thread.read": "envelope.open"
        case "thread.unread": "envelope.badge"
        case "app.undo": "arrow.uturn.backward"
        case "thread.reply": "arrowshape.turn.up.left"
        case "thread.replyAll": "arrowshape.turn.up.left.2"
        case "thread.forward": "arrowshape.turn.up.right"
        case "compose.new": "square.and.pencil"
        case "go.settings": "gearshape"
        case "app.help": "keyboard"
        case "app.sidebar": "sidebar.left"
        default: "arrow.right.circle"
        }
    }
}

/// "⌘ K", "G then I" as small key caps.
struct KeyCaps: View {
    let keys: String
    var inverted = false

    var body: some View {
        HStack(spacing: 3) {
            ForEach(Array(SettingsShortcuts.display(keys).enumerated()), id: \.offset) { _, k in
                if k == "then" {
                    Text("then").font(.caption2).foregroundStyle(inverted ? .white.opacity(0.8) : .secondary)
                } else {
                    Text(k)
                        .font(.system(size: 11, weight: .medium, design: .rounded))
                        .padding(.horizontal, 5)
                        .padding(.vertical, 1)
                        .background(RoundedRectangle(cornerRadius: 4).fill(inverted ? Color.white.opacity(0.2) : Color.primary.opacity(0.07)))
                        .overlay(RoundedRectangle(cornerRadius: 4).strokeBorder(inverted ? Color.white.opacity(0.3) : Color.primary.opacity(0.12)))
                        .contrastEdge(cornerRadius: 4)
                }
            }
        }
    }
}

/// "?": the keyboard shortcuts in effect.
struct ShortcutsHelp: View {
    let model: WindowModel
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        let set = SettingsShortcuts.KeySet(setting: model.store.settings.shortcuts)
        let keys = SettingsShortcuts.bindings(model.store.settings.customShortcuts, set: set)
        VStack(alignment: .leading, spacing: 12) {
            HStack {
                Text("Keyboard Shortcuts").font(.title2.weight(.semibold))
                Spacer()
                switch set {
                case .off: Text("Single-key shortcuts are off").font(.callout).foregroundStyle(.secondary)
                case .outlook: Text("Outlook's keys").font(.callout).foregroundStyle(.secondary)
                case .gmail: EmptyView()
                }
            }
            ScrollView {
                LazyVGrid(columns: [GridItem(.flexible(), alignment: .topLeading), GridItem(.flexible(), alignment: .topLeading)], spacing: 18) {
                    ForEach(SettingsShortcuts.groups, id: \.self) { g in
                        VStack(alignment: .leading, spacing: 5) {
                            Text(SettingsShortcuts.groupTitle(g)).font(.headline)
                            ForEach(SettingsShortcuts.defs(in: set).filter { $0.group == g }) { d in
                                HStack {
                                    Text(d.label).font(.callout)
                                    Spacer()
                                    if let k = keys[d.id], !k.isEmpty { KeyCaps(keys: k) } else { Text("—").foregroundStyle(.tertiary) }
                                }
                            }
                            if set != .off, let tags = SettingsShortcuts.fixed.first(where: { $0.id == "fixed.tags" && $0.group == g }) {
                                HStack {
                                    Text(tags.label).font(.callout)
                                    Spacer()
                                    KeyCaps(keys: "1")
                                    Text(verbatim: "–").foregroundStyle(.secondary)
                                    KeyCaps(keys: "9")
                                }
                            }
                        }
                    }
                }
            }
            HStack {
                Spacer()
                Button("Done") { dismiss() }.keyboardShortcut(.defaultAction)
            }
        }
        .padding(20)
        .frame(width: 640, height: 520)
    }
}
