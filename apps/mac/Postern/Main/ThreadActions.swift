import AppKit
import PosternKit
import SwiftUI

/// Every action on conversations, as menu items: the list's context menu, the toolbar's
/// More menu and the reading pane's menu use this one list.
struct ThreadActionsMenu: View {
    let model: WindowModel
    let ids: Set<ID>

    private var threads: [ThreadSummary] { model.threads(ids) }

    var body: some View {
        if !ids.isEmpty {
            let ts = threads
            let unread = ts.contains { $0.isUnread }
            let flagged = !ts.isEmpty && ts.allSatisfy(\.flagged)
            let pinned = !ts.isEmpty && ts.allSatisfy(\.pinned)
            let muted = !ts.isEmpty && ts.allSatisfy(\.muted)
            let view = model.query.view
            if ids.count == 1, let id = ids.first, view != "drafts" {
                Button("Open in New Window", systemImage: "macwindow.badge.plus") { MessageWindows.open(.thread(id)) }
                Divider()
            }
            if ids.count == 1, let key = ids.first, model.detail?.threadId == model.threadId(key) {
                Button("Reply", systemImage: "arrowshape.turn.up.left") { model.reply(.reply) }
                Button("Reply All", systemImage: "arrowshape.turn.up.left.2") { model.reply(.replyAll) }
                Button("Forward", systemImage: "arrowshape.turn.up.right") { model.reply(.forward) }
                Divider()
            }
            if view == "trash" || view == "spam" || ts.contains(where: { !$0.inInbox }) {
                Button(view == "spam" ? "Not Junk" : "Move to Inbox", systemImage: "tray.and.arrow.down") { model.moveToInbox(ids) }
            }
            if !["archive", "trash", "spam", "sent"].contains(view) {
                Button("Archive", systemImage: "archivebox") { model.archive(ids) }
            }
            if view == "trash" || view == "spam" {
                Button("Delete Forever…", systemImage: "trash.slash") { model.confirmation = .deleteForever(ids) }
            } else {
                Button("Move to Trash", systemImage: "trash") { model.trash(ids) }
            }
            if view != "spam" {
                Button("Move to Junk", systemImage: "xmark.bin") { model.spam(ids) }
                Button("Report Phishing…", systemImage: "exclamationmark.shield") { model.askReportPhishing(ids) }
            }
            Divider()
            Button(unread ? "Mark as Read" : "Mark as Unread", systemImage: unread ? "envelope.open" : "envelope.badge") { model.toggleRead(ids) }
            if model.hasListPower {
                FlagMenu(model: model, ids: ids, threads: ts)
            } else {
                Button(flagged ? "Unstar" : "Star", systemImage: flagged ? "star.slash" : "star") { model.toggleFlag(ids) }
            }
            if model.hasThreadColor { ColorMenu(model: model, ids: ids, threads: ts) }
            Divider()
            Button("Snooze…", systemImage: "clock") { model.picker = .snooze(ids) }
            if ts.contains(where: { $0.snoozedUntil != nil }) {
                Button("Unsnooze", systemImage: "clock.arrow.circlepath") { model.snooze(ids, until: nil) }
            }
            Button(ts.contains { $0.followUpAt != nil } ? "Change Follow-Up…" : "Set a Follow-Up…", systemImage: "arrowshape.turn.up.backward.badge.clock") {
                model.picker = .followUp(ids)
            }
            Button("Move To…", systemImage: "folder") { model.picker = .move(ids) }
            Menu("Tags", systemImage: "tag") {
                ForEach(Array(model.store.tags.enumerated()), id: \.element.id) { i, tag in
                    let has = !ts.isEmpty && ts.allSatisfy { $0.tagIds.contains(tag.id) }
                    // 1–9 toggle the first nine tags: the digit shows as the item's icon.
                    let key = i < 9 && model.store.settings.shortcuts != "off" ? "\(i + 1).square" : nil
                    Button {
                        model.setTag(ids, tag: tag, add: !has)
                    } label: {
                        if has {
                            Label(tag.name, systemImage: "checkmark")
                        } else if let key {
                            Label(tag.name, systemImage: key)
                        } else {
                            Text(tag.name)
                        }
                    }
                    .accessibilityHint(key == nil ? Text("") : Text("Key \(i + 1)"))
                }
                if !model.store.tags.isEmpty { Divider() }
                Button("New Tag…") { model.picker = .tag(ids) }
            }
            Divider()
            Button(pinned ? "Unpin" : "Pin to Top of Inbox", systemImage: pinned ? "pin.slash" : "pin") { model.togglePin(ids) }
            Button(muted ? "Unmute" : "Mute Conversation", systemImage: muted ? "bell" : "bell.slash") { model.toggleMute(ids) }
            if !ts.isEmpty, !ts.contains(where: \.muted) {
                let notifying = ts.allSatisfy(\.notifyReplies)
                Button(notifying ? "Stop Notifying" : "Notify Me About Replies", systemImage: notifying ? "bell.slash" : "bell.badge") { model.toggleNotifyReplies(ids) }
            }
            if ids.count == 1, let id = ids.first, model.canCleanUp(id) {
                Divider()
                Button("Clean Up Conversation…", systemImage: "sparkles") { model.startCleanUp(id) }
            }
        }
    }
}

/// Snooze, Follow-up, Move and Tag pickers, shown as sheets over the window.
struct PickerSheet: View {
    let model: WindowModel
    let kind: PickerKind
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        Group {
            switch kind {
            case .snooze(let ids):
                WhenPicker(title: "Snooze Until", presets: TimePresets.snooze(times: model.store.settings.snoozeTimes), current: current(\.snoozedUntil, ids),
                           onClear: { model.snooze(ids, until: nil); dismiss() }) { d in
                    model.snooze(ids, until: d)
                    dismiss()
                }
            case .followUp(let ids):
                WhenPicker(title: "Remind Me If Nobody Replies", presets: TimePresets.followUp(), current: current(\.followUpAt, ids),
                           onClear: { model.followUp(ids, at: nil); dismiss() }) { d in
                    model.followUp(ids, at: d)
                    dismiss()
                }
            case .move(let ids):
                FolderPicker(model: model, ids: ids) { dismiss() }
            case .tag(let ids):
                TagPicker(model: model, ids: ids) { dismiss() }
            case .flagDue(let ids):
                WhenPicker(title: "Flag Due On", presets: FlagDue.presets(), current: current(\.flagDueAt, ids),
                           onClear: { model.flag(ids, color: nil, due: .clear, note: String(localized: "Due date removed")); dismiss() }) { d in
                    model.flag(ids, color: nil, due: .at(d), note: FlagDue.label(d))
                    dismiss()
                }
            }
        }
        .onExitCommand { dismiss() }
    }

    private func current(_ key: KeyPath<ThreadSummary, Date?>, _ ids: Set<ID>) -> Date? {
        model.threads(ids).compactMap { $0[keyPath: key] }.first
    }
}

/// Move To…: recent folders first, then every mailbox's folders (the conversations' own
/// mailboxes first; moving to another one copies the mail there), filterable by typing, and a
/// new folder made on the spot.
private struct FolderPicker: View {
    let model: WindowModel
    let ids: Set<ID>
    let done: () -> Void
    @State private var filter = ""
    @State private var selected: String?
    @State private var recents = FolderModel.readRecents()
    @State private var busy = false
    @FocusState private var focused: Bool

    private static let newFolder = "#new"

    private struct Row: Identifiable {
        let id: String
        let folder: Folder
        let depth: Int
    }

    private var own: Set<ID> {
        Set(model.threads(ids).flatMap(\.mailboxIds))
    }

    /// The conversations' own mailboxes first.
    private var mailboxes: [Mailbox] {
        let own = own
        return model.store.mailboxes.filter { own.contains($0.id) } + model.store.mailboxes.filter { !own.contains($0.id) }
    }

    private var home: Mailbox? { mailboxes.first }

    private func matches(_ f: Folder) -> Bool { filter.isEmpty || f.path.localizedCaseInsensitiveContains(filter) }

    private var recentRows: [Row] {
        guard filter.isEmpty else { return [] }
        return FolderModel.recentTargets(recents, in: model.store.folders).map { Row(id: "recent:\($0.id)", folder: $0, depth: 0) }
    }

    private func rows(_ mb: Mailbox) -> [Row] {
        model.store.folderTree(mailbox: mb.id).filter { FolderModel.isMoveTarget($0.folder) && matches($0.folder) }
            .map { Row(id: $0.folder.id, folder: $0.folder, depth: filter.isEmpty ? $0.depth : 0) }
    }

    private var name: String { filter.trimmingCharacters(in: .whitespaces) }

    private var offersNewFolder: Bool {
        guard let home else { return false }
        return !model.store.folders.contains { $0.mailboxId == home.id && $0.parentId == nil && $0.name.caseInsensitiveCompare(name) == .orderedSame }
    }

    var body: some View {
        let own = own
        VStack(alignment: .leading, spacing: 10) {
            Text("Move To").font(.headline)
            TextField("Filter folders", text: $filter)
                .textFieldStyle(.roundedBorder)
                .focused($focused)
                .onSubmit {
                    if let f = (recentRows + mailboxes.flatMap(rows)).first?.folder { pick(f) } else if offersNewFolder { create() }
                }
            List(selection: $selected) {
                if !recentRows.isEmpty {
                    Section("Recent") {
                        ForEach(recentRows) { r in row(r, showMailbox: model.store.mailboxes.count > 1) }
                    }
                }
                ForEach(mailboxes) { mb in
                    let list = rows(mb)
                    if !list.isEmpty {
                        Section(own.isEmpty || own.contains(mb.id) ? mb.title : String(localized: "\(mb.title) (copies the mail there)")) {
                            ForEach(list) { r in row(r, showMailbox: false) }
                        }
                    }
                }
                if offersNewFolder {
                    Label {
                        Text(name.isEmpty ? String(localized: "New Folder…") : String(localized: "New Folder “\(name)”"))
                    } icon: {
                        Image(systemName: "folder.badge.plus")
                    }
                    .tag(Self.newFolder)
                }
            }
            .listStyle(.bordered)
            .frame(height: 280)
            .contextMenu(forSelectionType: String.self) { _ in } primaryAction: { s in
                if let id = s.first { pick(id: id) }
            }
            HStack {
                if busy { ProgressView().controlSize(.small) }
                Spacer()
                Button("Cancel", role: .cancel, action: done).keyboardShortcut(.cancelAction)
                Button("Move") { if let selected { pick(id: selected) } }
                    .keyboardShortcut(.defaultAction)
                    .disabled(selected == nil || busy)
            }
        }
        .padding(16)
        .frame(width: 400)
        .onAppear { focused = true }
    }

    private func row(_ r: Row, showMailbox: Bool) -> some View {
        let mb = model.store.mailbox(r.folder.mailboxId)
        return HStack(spacing: 6) {
            Image(systemName: FolderLabel.symbol(r.folder.role))
                .foregroundStyle(r.folder.color.flatMap { Color(hex: $0) } ?? mb?.swiftColor ?? .secondary)
            Text(filter.isEmpty && !r.id.hasPrefix("recent:") ? r.folder.name : r.folder.path)
            Spacer()
            if showMailbox { Text(mb?.title ?? "").font(.caption).foregroundStyle(.secondary) }
        }
        .padding(.leading, CGFloat(r.depth) * 14)
        .tag(r.id)
    }

    private func pick(id: String) {
        if id == Self.newFolder { create(); return }
        let fid = id.hasPrefix("recent:") ? String(id.dropFirst(7)) : id
        if let f = model.store.folder(fid) { pick(f) }
    }

    private func pick(_ f: Folder) {
        model.move(ids, to: f)
        done()
    }

    /// With a name typed: made at the top of the conversations' mailbox, and the mail moves in.
    /// Without: the New Folder sheet asks for one.
    private func create() {
        guard let home, !busy else { return }
        guard !name.isEmpty else {
            let moving = ids
            done()
            Task { @MainActor in
                try? await Task.sleep(for: .milliseconds(350))
                model.folderDialog = .create(mailboxId: home.id, parentId: nil, moving: moving)
            }
            return
        }
        if let problem = FolderModel.nameProblem(name) {
            ToastCenter.shared.show(problem)
            return
        }
        busy = true
        Task {
            defer { busy = false }
            do {
                let f = try await model.createFolder(mailboxId: home.id, name: name, parentId: nil)
                pick(f)
            } catch {
                ToastCenter.shared.show(String(localized: "Couldn't create the folder. \(error.localizedDescription)"))
            }
        }
    }
}

/// Tag…: toggle tags, or create one.
private struct TagPicker: View {
    let model: WindowModel
    let ids: Set<ID>
    let done: () -> Void
    @State private var name = ""
    @FocusState private var focused: Bool

    var body: some View {
        let ts = model.threads(ids)
        let numbered = model.store.settings.shortcuts != "off"
        VStack(alignment: .leading, spacing: 10) {
            Text("Tags").font(.headline)
            TextField("Find or create a tag", text: $name)
                .textFieldStyle(.roundedBorder)
                .focused($focused)
                .onSubmit(create)
            ScrollView {
                VStack(alignment: .leading, spacing: 2) {
                    ForEach(model.store.tags.filter { name.isEmpty || $0.name.localizedCaseInsensitiveContains(name) }) { tag in
                        let number = model.store.tags.firstIndex { $0.id == tag.id }.map { $0 + 1 }
                        let has = !ts.isEmpty && ts.allSatisfy { $0.tagIds.contains(tag.id) }
                        Button {
                            model.setTag(ids, tag: tag, add: !has)
                        } label: {
                            HStack {
                                Image(systemName: has ? "checkmark.square.fill" : "square").foregroundStyle(has ? Color.accentColor : .secondary)
                                Circle().fill(tag.swiftColor).frame(width: 9, height: 9)
                                Text(tag.name)
                                Spacer()
                                if numbered, let number, number <= 9 {
                                    Text(verbatim: "\(number)")
                                        .font(.caption.monospacedDigit())
                                        .foregroundStyle(.secondary)
                                        .padding(.horizontal, 5)
                                        .background(RoundedRectangle(cornerRadius: 4).strokeBorder(.tertiary))
                                        .accessibilityLabel(Text("Key \(number)"))
                                }
                            }
                            .padding(.vertical, 4)
                            .padding(.horizontal, 6)
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(PresetButtonStyle())
                    }
                }
            }
            .frame(height: 200)
            HStack {
                if !name.isEmpty, !model.store.tags.contains(where: { $0.name.caseInsensitiveCompare(name) == .orderedSame }) {
                    Button("Create “\(name)”", action: create)
                }
                Spacer()
                Button("Done", action: done).keyboardShortcut(.defaultAction)
            }
        }
        .padding(16)
        .frame(width: 320)
        .onAppear { focused = true }
    }

    private func create() {
        let n = name.trimmingCharacters(in: .whitespaces)
        guard !n.isEmpty else { return }
        if let existing = model.store.tags.first(where: { $0.name.caseInsensitiveCompare(n) == .orderedSame }) {
            model.setTag(ids, tag: existing, add: true)
        } else {
            Task { await model.createTag(named: n, for: ids) }
        }
        done()
    }
}

/// Flag ▸ the seven colours (Flag keeps the colour), Due Date ▸ Today… / Custom… / No Due Date,
/// and Unflag (Hubs with "listPower"; web flagMenu.tsx).
struct FlagMenu: View {
    let model: WindowModel
    let ids: Set<ID>
    let threads: [ThreadSummary]

    var body: some View {
        let flagged = !threads.isEmpty && threads.allSatisfy(\.flagged)
        let current: Int? = flagged ? Set(threads.map(\.shownFlagColor)).count == 1 ? threads.first?.shownFlagColor : nil : nil
        Menu {
            Button("Flag") { model.flag(ids, color: nil, due: .keep, note: String(localized: "Flagged")) }
            Divider()
            ForEach(0..<FlagColors.count, id: \.self) { c in
                Button {
                    model.flag(ids, color: c, due: .keep, note: String(localized: "Flagged \(FlagColors.name(c))"))
                } label: {
                    Label {
                        Text(FlagColors.name(c))
                    } icon: {
                        Image(nsImage: FlagSwatch.image(FlagColors.hex(c), selected: current == c))
                    }
                }
            }
            Divider()
            Menu("Due Date") {
                ForEach(FlagDue.presets()) { p in
                    Button("\(p.label) – \(p.date.formatted(.dateTime.weekday(.abbreviated).day().month(.abbreviated)))") {
                        model.flag(ids, color: nil, due: .at(p.date), note: FlagDue.label(p.date))
                    }
                }
                Button("Custom…") { model.picker = .flagDue(ids) }
                if threads.contains(where: { $0.flagDueAt != nil }) {
                    Divider()
                    Button("No Due Date") { model.flag(ids, color: nil, due: .clear, note: String(localized: "Due date removed")) }
                }
            }
            if threads.contains(where: \.flagged) {
                Divider()
                Button("Unflag") {
                    model.act([.flag(threadIds: model.threadIds(ids), flagged: false)], label: String(localized: "Unflag"), note: String(localized: "Unflagged"))
                }
            }
        } label: {
            Label("Flag", systemImage: "flag")
        }
    }
}

/// Color ▸ the seven row colours and No Color (Hubs with "threadColor"; independent of the flag).
struct ColorMenu: View {
    let model: WindowModel
    let ids: Set<ID>
    let threads: [ThreadSummary]

    var body: some View {
        let colors = Set(threads.map(\.color))
        let current: Int? = colors.count == 1 ? colors.first ?? nil : nil
        Menu {
            ForEach(0..<FlagColors.count, id: \.self) { c in
                Button {
                    model.color(ids, c)
                } label: {
                    Label {
                        Text(FlagColors.name(c))
                    } icon: {
                        Image(nsImage: FlagSwatch.image(FlagColors.hex(c), selected: current == c, square: true))
                    }
                }
            }
            Divider()
            Button("No Color", systemImage: "square.slash") { model.color(ids, nil) }
                .disabled(threads.allSatisfy { $0.color == nil })
        } label: {
            Label("Color", systemImage: "paintpalette")
        }
    }
}

/// A coloured dot for menu items (menus show images, not SwiftUI shapes).
enum FlagSwatch {
    @MainActor static func image(_ hex: String, selected: Bool, square: Bool = false) -> NSImage {
        let size = NSSize(width: 12, height: 12)
        let color = NSColor(Color(hex: hex) ?? .orange)
        let img = NSImage(size: size, flipped: false) { r in
            color.setFill()
            let outer = r.insetBy(dx: 1, dy: 1)
            (square ? NSBezierPath(roundedRect: outer, xRadius: 2.5, yRadius: 2.5) : NSBezierPath(ovalIn: outer)).fill()
            if selected {
                NSColor.white.setFill()
                NSBezierPath(ovalIn: r.insetBy(dx: 4, dy: 4)).fill()
            }
            return true
        }
        img.isTemplate = false
        return img
    }
}
