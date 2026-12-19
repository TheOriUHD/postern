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
            }
            Divider()
            Button(unread ? "Mark as Read" : "Mark as Unread", systemImage: unread ? "envelope.open" : "envelope.badge") { model.toggleRead(ids) }
            if model.hasListPower {
                FlagMenu(model: model, ids: ids, threads: ts)
            } else {
                Button(flagged ? "Unstar" : "Star", systemImage: flagged ? "star.slash" : "star") { model.toggleFlag(ids) }
            }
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

/// Move To…: folders of the conversations' mailboxes, filterable by typing.
private struct FolderPicker: View {
    let model: WindowModel
    let ids: Set<ID>
    let done: () -> Void
    @State private var filter = ""
    @State private var selected: ID?
    @FocusState private var focused: Bool

    private var folders: [(Folder, Int)] {
        let mailboxes = Set(model.threads(ids).flatMap(\.mailboxIds))
        let excluded: Set<FolderRole> = [.drafts, .sent, .all, .starred, .important]
        return model.store.mailboxes.filter { mailboxes.isEmpty || mailboxes.contains($0.id) }.flatMap { mb in
            model.store.folderTree(mailbox: mb.id).filter { $0.folder.selectable && !excluded.contains($0.folder.role) }
                .map { ($0.folder, $0.depth) }
        }.filter { filter.isEmpty || $0.0.path.localizedCaseInsensitiveContains(filter) }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("Move To").font(.headline)
            TextField("Filter folders", text: $filter)
                .textFieldStyle(.roundedBorder)
                .focused($focused)
                .onSubmit { if let f = folders.first?.0 { pick(f) } }
            List(selection: $selected) {
                ForEach(folders, id: \.0.id) { f, depth in
                    let mb = model.store.mailbox(f.mailboxId)
                    HStack(spacing: 6) {
                        Image(systemName: FolderLabel.symbol(f.role)).foregroundStyle(mb?.swiftColor ?? .secondary)
                        Text(f.name)
                        Spacer()
                        if model.store.mailboxes.count > 1 { Text(mb?.title ?? "").font(.caption).foregroundStyle(.secondary) }
                    }
                    .padding(.leading, CGFloat(depth) * 14)
                    .tag(f.id)
                }
            }
            .listStyle(.bordered)
            .frame(height: 260)
            .contextMenu(forSelectionType: ID.self) { _ in } primaryAction: { s in
                if let id = s.first, let f = model.store.folder(id) { pick(f) }
            }
            HStack {
                Spacer()
                Button("Cancel", role: .cancel, action: done).keyboardShortcut(.cancelAction)
                Button("Move") { if let id = selected, let f = model.store.folder(id) { pick(f) } }
                    .keyboardShortcut(.defaultAction)
                    .disabled(selected == nil)
            }
        }
        .padding(16)
        .frame(width: 380)
        .onAppear { focused = true }
    }

    private func pick(_ f: Folder) {
        model.move(ids, to: f)
        done()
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

/// A coloured dot for menu items (menus show images, not SwiftUI shapes).
enum FlagSwatch {
    @MainActor static func image(_ hex: String, selected: Bool) -> NSImage {
        let size = NSSize(width: 12, height: 12)
        let color = NSColor(Color(hex: hex) ?? .orange)
        let img = NSImage(size: size, flipped: false) { r in
            color.setFill()
            NSBezierPath(ovalIn: r.insetBy(dx: 1, dy: 1)).fill()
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
