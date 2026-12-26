import AppKit
import PosternKit
import SwiftUI

/// The menu bar for the focused mail window: File, Edit (undo), View, Mailbox and Message,
/// with Apple Mail's key equivalents.
struct MailCommands: Commands {
    @FocusedValue(\.windowModel) private var model
    @FocusedValue(\.composeModel) private var compose
    @AppStorage("listDensity") private var density: ListDensity = .standard
    @AppStorage("darkenDesignedMail") private var darkenDesigned = false
    @AppStorage(TextZoom.defaultsKey) private var zoom = 1.0
    @Environment(\.openWindow) private var openWindow

    private var has: Bool { model?.hasSelection ?? false }
    /// The newest message of the open conversation (what Save as .eml and plain text act on).
    private var newest: Message? { model?.detail?.messages.last { !$0.isDraft } }
    private var newestIsPlain: Bool { newest.map { model?.detail?.isPlainText($0.id) ?? false } ?? false }
    private var open: Bool { model?.detail != nil }

    var body: some Commands {
        CommandGroup(replacing: .newItem) {
            Button("New Message") { newMessage() }
                .keyboardShortcut("n", modifiers: .command)
            Button("New Viewer Window") { openWindow(id: WindowID.main, value: model?.sidebar ?? SidebarItem.inbox) }
                .keyboardShortcut("n", modifiers: [.option, .command])
            // With Outlook's keys ⌘T marks as read (Outlook for Mac).
            Button("Open in New Tab") { model?.openInNewTab(model?.sidebar ?? .inbox) }
                .keyboardShortcut(model?.store.settings.shortcuts == "outlook" ? nil : KeyboardShortcut("t", modifiers: .command))
                .disabled(model == nil)
        }
        CommandGroup(after: .saveItem) {
            Divider()
            Button("Print…") { if let m = model, let d = m.detail { Printing.printConversation(d, model: m) } }
                .keyboardShortcut("p", modifiers: .command)
                .disabled(!open || compose != nil)
            Button("Save as PDF…") {
                if let m = model, let d = m.detail { Printing.savePDF(d.messages.filter { !$0.isDraft }, detail: d, model: m) }
            }
            .keyboardShortcut("p", modifiers: [.option, .command])
            .disabled(!open || compose != nil)
            Button("Save as .eml…") {
                if let m = model, let msg = newest { MessageFiles.saveEML(msg, api: m.store.api) }
            }
            .disabled(newest == nil || compose != nil)
        }

        CommandGroup(after: .appSettings) {
            Button("Lock Postern") { AppLock.shared.lockNow() }
                .keyboardShortcut("l", modifiers: [.control, .command])
                .disabled(!AppLock.shared.enabled || AppLock.shared.locked)
        }

        CommandGroup(replacing: .undoRedo) {
            Button(undoTitle) { undo() }
                .keyboardShortcut("z", modifiers: .command)
            Button(redoTitle) { redo() }
                .keyboardShortcut("z", modifiers: [.shift, .command])
        }

        CommandGroup(after: .textEditing) {
            Divider()
            Button("Find in Mail…") { model?.searchFocused = true }
                .keyboardShortcut("f", modifiers: [.option, .command])
                .disabled(model == nil)
            Button("Command Palette…") { model?.paletteShown = true }
                .keyboardShortcut(compose == nil ? KeyboardShortcut("k", modifiers: .command) : nil)
                .disabled(model == nil)
        }

        CommandGroup(after: .sidebar) {
            Picker("List Density", selection: densityBinding) {
                ForEach(ListDensity.allCases, id: \.self) { d in Text(d.title).tag(d) }
            }
            Toggle("Show Sender Pictures", isOn: Binding(get: { model?.store.settings.showAvatars ?? true }, set: { v in
                model?.updateSettings(SettingsPatch(account: ["showAvatars": .bool(v)])) { $0.showAvatars = v }
            }))
            .disabled(model == nil)
            Toggle("Use Column Layout", isOn: Binding(get: { model?.showsColumns ?? false }, set: { model?.setListLayout($0 ? .columns : .rows) }))
                .disabled(!(model?.hasColumns ?? false))
            ReadingPanePicker(model: model)
                .disabled(model == nil)
            // Always listed (disabled without a mail window or on an older Hub), like Mail's View menu.
            let listOn = model.map { $0.hasListPower && !$0.isLocalList } ?? false
            Menu("Sort By") {
                if let m = model { SortMenuItems(model: m) }
            }
            .disabled(!listOn)
            Menu("Filter") {
                if let m = model {
                    ForEach(QuickFilter.allCases) { f in
                        Toggle(f.label, isOn: Binding(get: { m.filters.contains(f) }, set: { _ in m.toggleFilter(f) }))
                    }
                    Divider()
                    Button("Clear the Filter") { m.filters = [] }.disabled(m.filters.isEmpty)
                }
            }
            .disabled(!listOn)
            Toggle("Show Designed Mail in Dark", isOn: $darkenDesigned)
            Divider()
            Button("Make Text Bigger") { zoom = TextZoom.larger(than: zoom); TextZoom.store(zoom) }
                .keyboardShortcut("+", modifiers: .command)
                .disabled(zoom >= TextZoom.steps.last!)
            Button("Make Text Smaller") { zoom = TextZoom.smaller(than: zoom); TextZoom.store(zoom) }
                .keyboardShortcut("-", modifiers: .command)
                .disabled(zoom <= TextZoom.steps.first!)
            Button("Actual Size") { zoom = 1; TextZoom.store(1) }
                .keyboardShortcut("0", modifiers: .command)
                .disabled(abs(zoom - 1) < 0.001)
            Button(newestIsPlain ? String(localized: "Show Formatted") : String(localized: "Show as Plain Text")) {
                if let d = model?.detail, let m = newest { d.setPlainText(m.id, !d.isPlainText(m.id)) }
            }
            .disabled(newest == nil)
            Divider()
            Button("Show All Messages") { model?.detail?.expandAll() }
                .keyboardShortcut("e", modifiers: [.option, .command])
                .disabled(!open)
            Button("Message Source") {
                if let m = model?.detail?.messages.last(where: { !$0.isDraft }) { model?.sourceMessage = m }
            }
            .keyboardShortcut("u", modifiers: [.option, .command])
            .disabled(!open)
            Button("Keyboard Shortcuts") { model?.helpShown = true }
                .keyboardShortcut("/", modifiers: .command)
                .disabled(model == nil)
            Divider()
        }

        CommandMenu("Mailbox") {
            Button("Get New Mail") { Task { await model?.refresh() } }
                .keyboardShortcut("n", modifiers: [.shift, .command])
                .disabled(model == nil)
            Button("Subscriptions…") { model?.subscriptionsShown = true }
                .disabled(model == nil)
            Button("Mark All as Read") { model?.markAllRead() }
                .keyboardShortcut("c", modifiers: [.option, .shift, .command])
                .disabled(model?.markAllReadCommands == nil)
            Divider()
            ForEach(Array(Self.places.enumerated()), id: \.offset) { i, place in
                Button(place.title) { model?.go(to: place.item) }
                    .keyboardShortcut(KeyEquivalent(Character(String(i + 1))), modifiers: .command)
                    .disabled(model == nil)
            }
            Button("Junk") { model?.go(to: .view("spam")) }.disabled(model == nil)
            Button("Trash") { model?.go(to: .view("trash")) }.disabled(model == nil)
            Button("Scheduled") { model?.go(to: .outbox) }.disabled(model == nil)
            Divider()
            Button(model?.query.view == "spam" ? "Empty Junk…" : "Empty Trash…") { model?.askToEmpty() }
                .disabled(!(model?.canEmpty ?? false))
            Divider()
            Button("New Tag…") { if let m = model { m.picker = .tag(m.selection) } }
                .disabled(!has)
        }

        CommandMenu("Message") {
            Button("Reply") { model?.reply(.reply) }
                .keyboardShortcut("r", modifiers: .command)
                .disabled(!open)
            Button("Reply All") { model?.reply(.replyAll) }
                .keyboardShortcut("r", modifiers: [.shift, .command])
                .disabled(!open)
            Button("Forward") { model?.reply(.forward) }
                .keyboardShortcut("f", modifiers: [.shift, .command])
                .disabled(!open)
            Button("Reply in New Window") { model?.reply(.reply, inWindow: true) }
                .keyboardShortcut("r", modifiers: [.option, .command])
                .disabled(!open)
            Divider()
            Button("Archive") { model?.archive() }
                .keyboardShortcut("a", modifiers: [.control, .command])
                .disabled(!(model?.canArchive ?? false))
            Button(model?.inTrashOrSpam == true ? "Delete Forever…" : "Move to Trash") {
                guard let m = model else { return }
                if m.inTrashOrSpam { m.confirmation = .deleteForever(m.selection) } else { m.trash() }
            }
            .keyboardShortcut(.delete, modifiers: .command)
            .disabled(!has)
            Button("Move to Junk") { model?.spam() }
                .keyboardShortcut("j", modifiers: [.shift, .command])
                .disabled(!has)
            Button("Report Phishing…") { model?.askReportPhishing() }
                .disabled(!has || (model?.inTrashOrSpam ?? false))
            Button("Move to Inbox") { model?.moveToInbox() }
                .keyboardShortcut("i", modifiers: [.control, .command])
                .disabled(!(model?.canMoveToInbox ?? false))
            Button("Move To…") { if let m = model { m.picker = .move(m.selection) } }
                .keyboardShortcut("m", modifiers: [.control, .command])
                .disabled(!has)
            Divider()
            Button(model?.selectionHasUnread ?? true ? "Mark as Read" : "Mark as Unread") { model?.toggleRead() }
                .keyboardShortcut("u", modifiers: [.shift, .command])
                .disabled(!has)
            Button(model?.selectionAllFlagged ?? false ? "Unstar" : "Star") { model?.toggleFlag() }
                .keyboardShortcut("l", modifiers: [.shift, .command])
                .disabled(!has)
            Button(model?.selectionAllPinned ?? false ? "Unpin" : "Pin to Top") { model?.togglePin() }
                .disabled(!has)
            Button(model?.selectionAllMuted ?? false ? "Unmute" : "Mute Conversation") { model?.toggleMute() }
                .keyboardShortcut("m", modifiers: [.shift, .command])
                .disabled(!has)
            Button(model?.selectionAllNotifyReplies ?? false ? "Stop Notifying" : "Notify Me About Replies") { model?.toggleNotifyReplies() }
                .disabled(!(model?.canNotifyReplies ?? false))
            Divider()
            Button("Snooze…") { if let m = model { m.picker = .snooze(m.selection) } }
                .keyboardShortcut("h", modifiers: [.control, .command])
                .disabled(!has)
            Button("Set a Follow-Up…") { if let m = model { m.picker = .followUp(m.selection) } }
                .disabled(!has)
            Button("Tag…") { if let m = model { m.picker = .tag(m.selection) } }
                .keyboardShortcut("l", modifiers: [.control, .command])
                .disabled(!has)
            Menu("Quick Steps") {
                QuickStepsMenuItems(model: model, shortcuts: true)
            }
            Divider()
            Button("Select All Conversations") { model?.selectAll() }
                .disabled(model == nil || compose != nil)
            Button("Next Conversation") { model?.selectNext(1) }
                .keyboardShortcut(.downArrow, modifiers: [.option, .command])
                .disabled(model == nil)
            Button("Previous Conversation") { model?.selectNext(-1) }
                .keyboardShortcut(.upArrow, modifiers: [.option, .command])
                .disabled(model == nil)
        }
    }

    /// View ▸ List Density: Compact is the account's Density (every app follows it); Standard
    /// and Comfortable are its "Comfortable", the roomier one a choice of this Mac.
    private var densityBinding: Binding<ListDensity> {
        Binding(
            get: { .effective(account: model?.store.settings.density ?? "comfortable", local: density) },
            set: { d in
                if d != .compact { density = d }
                let account = d == .compact ? "compact" : "comfortable"
                guard let store = model?.store, store.settings.density != account else { return }
                Task { _ = try? await store.api.updateSettings(.account(.density, .string(account))) }
            })
    }

    private func newMessage() {
        if let m = model { m.compose(.new()) } else { ComposeRouter.shared.open(.new()) }
    }

    /// Edit ▸ Undo: the text being edited first, then the last mail action.
    private var undoManager: UndoManager? { NSApp.keyWindow?.firstResponder?.undoManager ?? model?.undoManager }
    private var undoTitle: String { undoManager?.undoMenuItemTitle ?? String(localized: "Undo") }
    private var redoTitle: String { undoManager?.redoMenuItemTitle ?? String(localized: "Redo") }

    private func undo() {
        if let u = undoManager, u.canUndo { u.undo() } else { model?.undo() }
    }

    private func redo() {
        if let u = undoManager, u.canRedo { u.redo() }
    }

    struct Place {
        let title: String
        let item: SidebarItem
    }

    /// ⌘1 … ⌘8.
    static let places: [Place] = [
        Place(title: String(localized: "Inbox"), item: .inbox),
        Place(title: String(localized: "Starred"), item: .view("starred")),
        Place(title: String(localized: "Snoozed"), item: .view("snoozed")),
        Place(title: String(localized: "Follow-Ups"), item: .view("followups")),
        Place(title: String(localized: "Drafts"), item: .drafts),
        Place(title: String(localized: "Sent"), item: .view("sent")),
        Place(title: String(localized: "Archive"), item: .view("archive")),
        Place(title: String(localized: "All Mail"), item: .view("all")),
    ]
}

/// Compose window menus: Send, Attach, and the Format menu's lists, quotes and links.
struct ComposeCommands: Commands {
    @FocusedValue(\.composeModel) private var compose

    var body: some Commands {
        CommandGroup(after: .saveItem) {
            Button("Save Draft") { if let c = compose { Task { _ = await c.save(force: true) } } }
                .keyboardShortcut("s", modifiers: .command)
                .disabled(compose == nil)
        }
        CommandGroup(before: .textEditing) {
            Button("Send") { compose?.menuAction = .send }
                .keyboardShortcut("d", modifiers: [.shift, .command])
                .disabled(compose == nil)
            Button("Send and Archive") { compose?.menuAction = .sendAndArchive }
                .keyboardShortcut(.return, modifiers: [.shift, .command])
                .disabled(compose?.canSendAndArchive != true)
            Button("Send Later…") { compose?.menuAction = .sendLater }
                .disabled(compose == nil)
            Button("Attach Files…") { compose?.menuAction = .attach }
                .keyboardShortcut("a", modifiers: [.shift, .command])
                .disabled(compose == nil)
            Divider()
        }
        CommandMenu("Format") {
            Group {
            Menu("Style") {
                ForEach(RichTextStyle.allCases, id: \.self) { st in
                    Button(st.title) { compose?.editor.setStyle(st) }
                }
            }
            Menu("Text Colour") {
                Button("Default Colour") { compose?.editor.setColor(nil) }
                ForEach(RichTextController.palette, id: \.hex) { c in
                    Button(c.name) { compose?.editor.setColor(c.hex) }
                }
            }
            Divider()
            Button("Bold") { compose?.editor.toggleBold() }
                .keyboardShortcut("b", modifiers: .command)
            Button("Italic") { compose?.editor.toggleItalic() }
                .keyboardShortcut("i", modifiers: .command)
            Button("Underline") { compose?.editor.toggleUnderline() }
                .keyboardShortcut("u", modifiers: .command)
            Button("Strikethrough") { compose?.editor.toggleStrike() }
                .keyboardShortcut("x", modifiers: [.shift, .command])
            Divider()
            Button("Bulleted List") { compose?.editor.toggleList(.bullet) }
                .keyboardShortcut("7", modifiers: [.shift, .command])
            Button("Numbered List") { compose?.editor.toggleList(.numbered) }
                .keyboardShortcut("8", modifiers: [.shift, .command])
            Divider()
            Button("Increase Quote Level") { compose?.editor.changeQuoteLevel(1) }
                .keyboardShortcut("'", modifiers: .command)
            Button("Decrease Quote Level") { compose?.editor.changeQuoteLevel(-1) }
                .keyboardShortcut("'", modifiers: [.option, .command])
            Divider()
            Button("Add Link…") { compose?.menuAction = .link }
                .keyboardShortcut("k", modifiers: .command)
            Button("Remove Formatting") { compose?.editor.clearFormatting() }
            Divider()
            Menu("Insert Template") {
                ForEach(compose?.store.templates ?? []) { t in
                    Button(t.name) { compose?.insertTemplate(t) }
                }
            }
            .disabled(compose?.store.templates.isEmpty ?? true)
            }
            .disabled(compose == nil)
        }
    }
}
