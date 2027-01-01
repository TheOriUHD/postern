import PosternKit
import SwiftUI
import UIKit

extension FocusedValues {
    /// The mail in the window in front (the iPad menu bar and the ⌘ overlay act on it).
    @Entry var mailModel: MailModel?
}

/// The web app's shortcut actions ("thread.archive", "go.inbox", …) on iPhone and iPad, the same
/// set the Mac runs (apps/mac KeyShortcuts.swift). Single keys, the command palette and the
/// menu bar all go through here.
@MainActor
enum ShortcutAction {
    /// Actions that need something this app doesn't have (a selection cursor, a sidebar key).
    static let unsupported: Set<String> = ["select.toggle", "select.all", "app.sidebar", "compose.send"]

    static func perform(_ id: String, model: MailModel) {
        let ids = model.current
        let has = !ids.isEmpty
        switch id {
        case "nav.next": model.openNext(1)
        case "nav.prev": model.openNext(-1)
        case "nav.open": if model.openThread == nil { model.openNext(1) }
        case "nav.back": model.openThread = nil
        case "nav.search": model.focusSearch()
        case "thread.archive": if has { model.offersArchive(model.detail?.thread) ? model.archive(ids) : model.moveToInbox(ids) }
        case "thread.trash": if has { model.trash(ids) }
        case "thread.spam": if has { model.spam(ids) }
        case "thread.star": if has { model.toggleFlag(ids) }
        case "thread.snooze": if has { model.picker = .snooze(ids) }
        case "thread.followUp": if has { model.picker = .followUp(ids) }
        case "thread.pin": if has { model.togglePin(ids) }
        case "thread.mute": if has { model.toggleMute(ids) }
        case "thread.move": if has { model.picker = .move(ids) }
        case "thread.tag": if has { model.picker = .tag(ids) }
        case "thread.read": if has { model.setRead(ids, true) }
        case "thread.unread": if has { model.setRead(ids, false) }
        case "app.undo": model.undo()
        case "thread.reply": if let m = model.lastMessage { model.reply(.reply, to: m) }
        case "thread.replyAll": if let m = model.lastMessage { model.reply(.replyAll, to: m) }
        case "thread.forward": if let m = model.lastMessage { model.reply(.forward, to: m) }
        case "compose.new": model.compose()
        case "go.inbox": model.place = .view("inbox")
        case "go.starred": model.place = .view("starred")
        case "go.snoozed": model.place = .view("snoozed")
        case "go.sent": model.place = .view("sent")
        case "go.drafts": model.place = .drafts
        case "go.archive": model.place = .view("archive")
        case "go.all": model.place = .view("all")
        case "go.settings": model.showingSettings = true
        case "app.palette": model.showingPalette = true
        case "app.help": model.showingShortcuts = true
        default: break
        }
    }

    static func symbol(_ id: String) -> String {
        switch id {
        case "nav.next": "chevron.down"
        case "nav.prev": "chevron.up"
        case "nav.back": "list.bullet"
        case "nav.search": "magnifyingglass"
        case "thread.archive": "archivebox"
        case "thread.trash": "trash"
        case "thread.spam": "xmark.bin"
        case "thread.star": "star"
        case "thread.snooze": "clock"
        case "thread.followUp": "bell"
        case "thread.pin": "pin"
        case "thread.mute": "speaker.slash"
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
        default: "arrow.right.circle"
        }
    }
}

/// Single-key shortcuts (j, k, e, #, g i …) from a hardware keyboard, as on the web and the Mac,
/// honouring the account's own keys and "single-key shortcuts off". They are switched off while
/// a sheet is up or the search field has the cursor, and the system gives typed text priority.
@MainActor
final class SingleKeys {
    private var pending: String?
    private var pendingAt = Date.distantPast

    /// Whether single keys may act in this window now.
    static func active(_ model: MailModel) -> Bool {
        model.store.settings.shortcuts != "off" && !model.searchActive && model.composing == nil && model.picker == nil
            && !model.showingSettings && !model.showingPalette && !model.showingShortcuts && model.personCard == nil
            && !model.showingSubscriptions && model.confirmDelete == nil
    }

    struct Key: Hashable {
        let combo: String
        let key: KeyEquivalent
        let modifiers: EventModifiers
        /// Shown in the ⌘ overlay; nil for the second key of a sequence.
        let title: String?

        static func == (a: Key, b: Key) -> Bool { a.combo == b.combo && a.modifiers == b.modifiers }
        func hash(into h: inout Hasher) {
            h.combine(combo)
            h.combine(modifiers.rawValue)
        }
    }

    /// Every key press a binding needs, as a key equivalent.
    static func keys(_ custom: [String: String]) -> [Key] {
        var out: [Key] = []
        var seen = Set<Key>()
        func add(_ combo: String, title: String?) {
            let parts = combo.split(separator: "+").map(String.init)
            guard let last = parts.last, last.count == 1, !parts.contains("mod"), !parts.contains("alt") else { return }
            let ch = Character(last)
            let shift = parts.contains("shift")
            var variants: [EventModifiers] = [shift ? .shift : []]
            // A symbol typed with Shift ("#", "?", "!") may arrive either way.
            if !shift, !(ch.isLetter || ch.isNumber) { variants.append(.shift) }
            for m in variants {
                let k = Key(combo: combo, key: KeyEquivalent(ch), modifiers: m, title: title)
                if seen.insert(k).inserted { out.append(k) }
            }
        }
        for b in SettingsShortcuts.allBindings(custom) where !ShortcutAction.unsupported.contains(b.id) {
            let steps = SettingsShortcuts.steps(b.keys)
            if steps.count == 1 {
                add(steps[0], title: SettingsShortcuts.label(b.id))
            } else if steps.count == 2 {
                add(steps[0], title: nil)
                add(steps[1], title: nil)
            }
        }
        return out
    }

    func press(_ combo: String, model: MailModel) {
        guard Self.active(model), !FirstResponder.isTextInput else { return }
        let bindings = SettingsShortcuts.allBindings(model.store.settings.customShortcuts)
            .filter { !$0.keys.hasPrefix("mod+") && !ShortcutAction.unsupported.contains($0.id) }
        if let first = pending, Date().timeIntervalSince(pendingAt) < 1.2 {
            pending = nil
            if let b = bindings.first(where: { $0.keys == "\(first) \(combo)" }) {
                ShortcutAction.perform(b.id, model: model)
                return
            }
        }
        pending = nil
        if bindings.contains(where: { SettingsShortcuts.steps($0.keys).count == 2 && SettingsShortcuts.steps($0.keys).first == combo }) {
            pending = combo
            pendingAt = Date()
            return
        }
        if let b = bindings.first(where: { $0.keys == combo }) {
            ShortcutAction.perform(b.id, model: model)
        }
    }
}

/// The single keys as invisible buttons with key equivalents: they work without anything
/// focused, and the ⌘ overlay lists them.
struct SingleKeyButtons: View {
    let model: MailModel
    @State private var keys = SingleKeys()

    var body: some View {
        let list = SingleKeys.keys(model.store.settings.customShortcuts)
        ZStack {
            ForEach(list, id: \.self) { k in
                Button {
                    keys.press(k.combo, model: model)
                } label: {
                    if let t = k.title { Text(t) } else { Text(verbatim: "") }
                }
                .keyboardShortcut(k.key, modifiers: k.modifiers)
            }
        }
        .disabled(!SingleKeys.active(model))
        .frame(width: 0, height: 0)
        .opacity(0)
        .allowsHitTesting(false)
        .accessibilityHidden(true)
    }
}

/// Whether the keyboard is typing into a field right now.
@MainActor
enum FirstResponder {
    private static weak var found: UIResponder?

    static var isTextInput: Bool {
        found = nil
        UIApplication.shared.sendAction(#selector(UIResponder.posternReportFirstResponder), to: nil, from: nil, for: nil)
        guard let r = found else { return false }
        return r is UITextInput || r is UISearchBar
    }

    fileprivate static func report(_ r: UIResponder) { found = r }
}

extension UIResponder {
    @objc func posternReportFirstResponder() {
        MainActor.assumeIsolated { FirstResponder.report(self) }
    }
}

/// The menu bar on iPad (and its ⌘ overlay when ⌘ is held): Apple Mail's keys, as on the Mac.
struct MailKeyCommands: Commands {
    @FocusedValue(\.mailModel) private var model
    @Environment(\.openWindow) private var openWindow

    private var open: Bool { model?.openThread != nil }

    var body: some Commands {
        CommandGroup(replacing: .newItem) {
            Button("New Message") { model?.compose() }
                .keyboardShortcut("n", modifiers: .command)
                .disabled(model == nil)
            if UIApplication.shared.supportsMultipleScenes {
                Button("New Message in New Window") { openWindow(value: ComposeWindowValue(kind: .new)) }
                    .keyboardShortcut("n", modifiers: [.shift, .command])
                Button("New Window") { openWindow(id: SceneID.main) }
                    .keyboardShortcut("n", modifiers: [.option, .command])
            }
        }
        CommandGroup(after: .saveItem) {
            Button("Print…") { if let m = model, let d = m.detail { Printing.print(d, model: m) } }
                .keyboardShortcut("p", modifiers: .command)
                .disabled(!open)
        }
        CommandGroup(after: .textEditing) {
            Button("Find in Mail…") { model?.focusSearch() }
                .keyboardShortcut("f", modifiers: [.option, .command])
                .disabled(model == nil)
            Button("Command Palette…") { model?.showingPalette = true }
                .keyboardShortcut("k", modifiers: .command)
                .disabled(model == nil)
            Button("Keyboard Shortcuts") { model?.showingShortcuts = true }
                .keyboardShortcut("/", modifiers: .command)
                .disabled(model == nil)
        }
        CommandMenu("Mailbox") {
            Button("Get New Mail") { if let m = model { Task { await m.refresh() } } }
                .keyboardShortcut("n", modifiers: [.control, .command])
                .disabled(model == nil)
            Divider()
            ForEach(Array(Self.places.enumerated()), id: \.offset) { i, p in
                Button(p.title) { model?.place = p.place }
                    .keyboardShortcut(KeyEquivalent(Character(String(i + 1))), modifiers: .command)
                    .disabled(model == nil)
            }
            Button("Spam") { model?.place = .view("spam") }.disabled(model == nil)
            Button("Trash") { model?.place = .view("trash") }.disabled(model == nil)
            Button("Scheduled") { model?.place = .scheduled }.disabled(model == nil)
        }
        CommandMenu("Message") {
            Button("Reply") { perform("thread.reply") }
                .keyboardShortcut("r", modifiers: .command)
                .disabled(!open)
            Button("Reply All") { perform("thread.replyAll") }
                .keyboardShortcut("r", modifiers: [.shift, .command])
                .disabled(!open)
            Button("Forward") { perform("thread.forward") }
                .keyboardShortcut("f", modifiers: [.shift, .command])
                .disabled(!open)
            if UIApplication.shared.supportsMultipleScenes {
                Button("Reply in New Window") {
                    if let m = model?.lastMessage { openWindow(value: ComposeWindowValue(kind: .reply(mode: .reply, messageId: m.id, threadId: m.threadId))) }
                }
                .keyboardShortcut("r", modifiers: [.option, .command])
                .disabled(!open)
                Button("Open in New Window") { if let id = model?.openThread { openWindow(value: MessageWindowValue(threadId: id)) } }
                    .keyboardShortcut("o", modifiers: [.option, .command])
                    .disabled(!open)
            }
            Divider()
            Button("Archive") { perform("thread.archive") }
                .keyboardShortcut("a", modifiers: [.control, .command])
                .disabled(!open)
            Button("Move to Trash") { perform("thread.trash") }
                .keyboardShortcut(.delete, modifiers: .command)
                .disabled(!open)
            Button("Move to Spam") { perform("thread.spam") }
                .keyboardShortcut("j", modifiers: [.shift, .command])
                .disabled(!open)
            Button("Move To…") { perform("thread.move") }
                .keyboardShortcut("m", modifiers: [.control, .command])
                .disabled(!open)
            Divider()
            Button("Mark as Read or Unread") { if let m = model { m.toggleRead(m.current) } }
                .keyboardShortcut("u", modifiers: [.shift, .command])
                .disabled(!open)
            Button("Star or Unstar") { perform("thread.star") }
                .keyboardShortcut("l", modifiers: [.shift, .command])
                .disabled(!open)
            Button("Mute or Unmute") { perform("thread.mute") }
                .keyboardShortcut("m", modifiers: [.shift, .command])
                .disabled(!open)
            Divider()
            Button("Snooze…") { perform("thread.snooze") }
                .keyboardShortcut("h", modifiers: [.control, .command])
                .disabled(!open)
            Button("Set a Follow-Up…") { perform("thread.followUp") }
                .disabled(!open)
            Button("Tag…") { perform("thread.tag") }
                .keyboardShortcut("l", modifiers: [.control, .command])
                .disabled(!open)
            Divider()
            Button("Next Conversation") { perform("nav.next") }
                .keyboardShortcut(.downArrow, modifiers: [.option, .command])
                .disabled(model == nil)
            Button("Previous Conversation") { perform("nav.prev") }
                .keyboardShortcut(.upArrow, modifiers: [.option, .command])
                .disabled(model == nil)
        }
    }

    private func perform(_ id: String) {
        if let model { ShortcutAction.perform(id, model: model) }
    }

    struct PlaceItem {
        let title: String
        let place: Place
    }

    /// ⌘1 … ⌘8, as on the Mac.
    static let places: [PlaceItem] = [
        PlaceItem(title: String(localized: "Inbox"), place: .view("inbox")),
        PlaceItem(title: String(localized: "Starred"), place: .view("starred")),
        PlaceItem(title: String(localized: "Snoozed"), place: .view("snoozed")),
        PlaceItem(title: String(localized: "Follow-ups"), place: .view("followups")),
        PlaceItem(title: String(localized: "Drafts"), place: .drafts),
        PlaceItem(title: String(localized: "Sent"), place: .view("sent")),
        PlaceItem(title: String(localized: "Archive"), place: .view("archive")),
        PlaceItem(title: String(localized: "All mail"), place: .view("all")),
    ]
}

/// ⌘K: every action, place and tag by name.
struct CommandPalette: View {
    let model: MailModel
    @Environment(\.dismiss) private var dismiss
    @State private var query = ""
    @FocusState private var focused: Bool

    struct Item: Identifiable {
        let id: String
        let title: String
        let group: String
        let symbol: String
        var keys = ""
        let run: @MainActor () -> Void
    }

    private var items: [Item] {
        var out: [Item] = []
        let store = model.store
        let keys = SettingsShortcuts.bindings(store.settings.customShortcuts)
        let skip: Set<String> = ShortcutAction.unsupported.union(["app.palette", "nav.open"])
        let open = model.openThread != nil
        for d in SettingsShortcuts.all where !skip.contains(d.id) {
            if d.id.hasPrefix("thread."), !open { continue }
            out.append(Item(id: d.id, title: d.label, group: SettingsShortcuts.groupTitle(d.group), symbol: ShortcutAction.symbol(d.id), keys: keys[d.id] ?? "") {
                ShortcutAction.perform(d.id, model: model)
            })
        }
        for v in SmartView.all {
            out.append(Item(id: "v:\(v.id)", title: String(localized: "Go to \(v.title)"), group: String(localized: "Mailboxes"), symbol: v.symbol) {
                model.place = .view(v.id)
            })
        }
        for mb in store.mailboxes {
            out.append(Item(id: "mb:\(mb.id)", title: String(localized: "Go to \(mb.title)"), group: String(localized: "Mailboxes"), symbol: "tray") {
                model.place = .mailbox(mb.id)
            })
            for f in store.folderTree(mailbox: mb.id).map(\.folder) where f.selectable && f.role == .custom && !f.hidden {
                out.append(Item(id: "f:\(f.id)", title: String(localized: "Go to \(f.shownPath)"), group: mb.title, symbol: "folder") {
                    model.place = .folder(f.id)
                })
                if open {
                    let ids = model.current
                    out.append(Item(id: "mv:\(f.id)", title: String(localized: "Move to \(f.shownPath)"), group: mb.title, symbol: "folder.badge.plus") {
                        model.move(ids, to: f)
                    })
                }
            }
        }
        for t in store.tags {
            out.append(Item(id: "t:\(t.id)", title: String(localized: "Go to tag \(t.name)"), group: String(localized: "Tags"), symbol: "tag") {
                model.place = .tag(t.id)
            })
            if open {
                let ids = model.current
                out.append(Item(id: "tt:\(t.id)", title: String(localized: "Tag with \(t.name)"), group: String(localized: "Tags"), symbol: "tag.fill") {
                    model.act([.tag(threadIds: model.conversations(ids), tagId: t.id, add: true)], note: String(localized: "Tagged \(t.name)"))
                })
            }
        }
        for s in store.spaces {
            out.append(Item(id: "s:\(s.id)", title: String(localized: "Go to Space \(s.name)"), group: String(localized: "Spaces"), symbol: "circle.grid.2x2") {
                model.place = .space(s.id)
            })
        }
        out.append(Item(id: "check", title: String(localized: "Check for New Mail"), group: String(localized: "App"), symbol: "arrow.clockwise") {
            Task { await model.refresh() }
        })
        if ColumnList.available && model.hasColumns {
            let columns = model.showsColumns
            out.append(Item(id: "app.listLayout", title: columns ? String(localized: "Use Row Layout") : String(localized: "Use Column Layout"),
                            group: String(localized: "App"), symbol: columns ? "list.bullet" : "tablecells") {
                model.setListLayout(columns ? .rows : .columns)
            })
        }
        if open, let d = model.detail {
            out.append(Item(id: "print", title: String(localized: "Print Conversation"), group: String(localized: "Conversation"), symbol: "printer") {
                Printing.print(d, model: model)
            })
        }
        return out
    }

    private var filtered: [Item] {
        let q = query.trimmingCharacters(in: .whitespaces)
        var list = q.isEmpty ? items : items.filter { $0.title.localizedCaseInsensitiveContains(q) || $0.group.localizedCaseInsensitiveContains(q) }
        if !q.isEmpty {
            list.append(Item(id: "search", title: String(localized: "Search mail for “\(q)”"), group: String(localized: "Search"), symbol: "magnifyingglass") {
                model.openThread = nil
                model.searchText = q
                model.submitSearch()
            })
        }
        return list
    }

    var body: some View {
        let list = filtered
        NavigationStack {
            List(list) { item in
                Button {
                    run(item)
                } label: {
                    HStack(spacing: 12) {
                        Image(systemName: item.symbol).frame(width: 22).foregroundStyle(.tint)
                        VStack(alignment: .leading, spacing: 1) {
                            Text(item.title).foregroundStyle(.primary)
                            Text(item.group).font(.caption).foregroundStyle(Ink.quiet)
                        }
                        Spacer()
                        if !item.keys.isEmpty { KeyCaps(keys: item.keys) }
                    }
                }
                .hoverEffect(.highlight)
            }
            .listStyle(.plain)
            .safeAreaInset(edge: .top) {
                HStack(spacing: 8) {
                    Image(systemName: "magnifyingglass").foregroundStyle(.secondary)
                    TextField("Type a command or place", text: $query)
                        .focused($focused)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .submitLabel(.go)
                        .onSubmit { if let first = list.first { run(first) } }
                }
                .padding(12)
                .background(Color(uiColor: .secondarySystemBackground), in: RoundedRectangle(cornerRadius: 12))
                .padding(.horizontal, 16)
                .padding(.vertical, 8)
                .background(.bar)
            }
            .navigationTitle("Command Palette")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Close", systemImage: "xmark") { dismiss() }
                        .keyboardShortcut(.cancelAction)
                }
            }
        }
        .onAppear { focused = true }
    }

    private func run(_ item: Item) {
        dismiss()
        Task { @MainActor in
            // After the sheet is gone: the action may open another one.
            try? await Task.sleep(for: .milliseconds(350))
            item.run()
        }
    }
}

/// "⌘ K", "G then I" as small key caps.
struct KeyCaps: View {
    let keys: String

    var body: some View {
        HStack(spacing: 3) {
            ForEach(Array(SettingsShortcuts.display(keys).enumerated()), id: \.offset) { _, k in
                if k == "then" {
                    Text("then").font(.caption2).foregroundStyle(.secondary)
                } else {
                    Text(k)
                        .font(.system(size: 12, weight: .medium, design: .rounded))
                        .padding(.horizontal, 5)
                        .padding(.vertical, 1)
                        .background(RoundedRectangle(cornerRadius: 4).fill(Color.primary.opacity(0.07)))
                        .overlay(RoundedRectangle(cornerRadius: 4).strokeBorder(Color.primary.opacity(0.12)))
                }
            }
        }
        .accessibilityElement(children: .combine)
    }
}

/// "?" and ⌘/: the keys in effect.
struct ShortcutsHelp: View {
    let model: MailModel
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        let keys = SettingsShortcuts.bindings(model.store.settings.customShortcuts)
        NavigationStack {
            List {
                if model.store.settings.shortcuts == "off" {
                    Text("Single-key shortcuts are off. Turn them on in Postern’s settings on the web or the Mac.")
                        .foregroundStyle(.secondary)
                }
                ForEach(SettingsShortcuts.groups, id: \.self) { g in
                    Section(SettingsShortcuts.groupTitle(g)) {
                        ForEach(SettingsShortcuts.all.filter { $0.group == g && !ShortcutAction.unsupported.contains($0.id) }) { d in
                            HStack {
                                Text(d.label)
                                Spacer()
                                if let k = keys[d.id], !k.isEmpty { KeyCaps(keys: k) } else { Text(verbatim: "—").foregroundStyle(.tertiary) }
                            }
                        }
                    }
                }
                Section {
                    Text("Hold ⌘ to see the keys of the menu bar, as in Apple Mail.")
                        .foregroundStyle(.secondary)
                }
            }
            .navigationTitle("Keyboard Shortcuts")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("Done") { dismiss() }.keyboardShortcut(.defaultAction)
                }
            }
        }
    }
}
