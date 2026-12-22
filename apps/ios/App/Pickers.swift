import PosternKit
import SwiftUI

/// Snooze, follow-up, move and tags, as half-height sheets.
struct PickerSheet: View {
    let model: MailModel
    let picker: PickerKind
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            Group {
                switch picker {
                case .snooze(let ids):
                    TimeList(title: String(localized: "Snooze"), presets: TimePresets.snooze(times: model.store.settings.snoozeTimes),
                             remove: ids.compactMap(model.thread).contains { $0.snoozedUntil != nil } ? String(localized: "Unsnooze") : nil) { date in
                        model.snooze(ids, until: date)
                        dismiss()
                    }
                case .followUp(let ids):
                    TimeList(title: String(localized: "Follow Up"), presets: TimePresets.followUp(),
                             remove: ids.compactMap(model.thread).contains { $0.followUpAt != nil } ? String(localized: "Remove Follow-up") : nil) { date in
                        model.followUp(ids, at: date)
                        dismiss()
                    }
                case .flagDue(let ids):
                    TimeList(title: String(localized: "Due Date"), presets: FlagDue.presets(),
                             remove: ids.compactMap(model.thread).contains { $0.flagDueAt != nil } ? String(localized: "No Due Date") : nil) { date in
                        model.setDue(ids, date.map { .at($0) } ?? .clear)
                        dismiss()
                    }
                case .move(let ids):
                    MoveList(model: model, ids: ids)
                case .tag(let ids):
                    TagList(model: model, ids: ids)
                }
            }
            .pickerBar { dismiss() }
        }
        .presentationDetents([.medium, .large])
    }
}

extension View {
    /// The small title and close button every picker sheet has.
    func pickerBar(close: @escaping () -> Void) -> some View {
        navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Close", systemImage: "xmark", action: close)
                }
            }
    }
}

/// Ready-made times and a date picker. `pick(nil)` removes the time.
struct TimeList: View {
    let title: String
    let presets: [TimePresets.Preset]
    var remove: String?
    /// Send later: "Archive after sending" for replies and forwards.
    var archive: Binding<Bool>?
    let pick: (Date?) -> Void
    @State private var custom = Date.now.addingTimeInterval(86_400)

    var body: some View {
        List {
            if let archive {
                Section {
                    Toggle("Archive after sending", isOn: archive)
                }
            }
            Section {
                ForEach(presets) { p in
                    Button {
                        pick(p.date)
                    } label: {
                        LabeledContent(p.label, value: MailDate.long(p.date))
                    }
                    .foregroundStyle(.primary)
                }
            }
            Section {
                DatePicker("Pick a time", selection: $custom, in: Date.now...)
                Button("Set") { pick(custom) }
            }
            if let remove {
                Button(remove, role: .destructive) { pick(nil) }
            }
        }
        .navigationTitle(title)
    }
}

/// Send later: choose a time, then one button that says what will happen and when.
struct SendLaterList: View {
    let current: Date?
    /// The message can go: the button schedules it. Without a recipient it only keeps the time.
    let ready: Bool
    /// "Archive after sending" for replies and forwards.
    let archive: Binding<Bool>?
    /// nil removes the time.
    let pick: (Date?) -> Void
    private let presets = TimePresets.sendLater()
    @State private var chosen: Date?
    @State private var custom = Date.now.addingTimeInterval(86_400)

    private var time: Date {
        chosen ?? current ?? presets.first { $0.id == "tomorrowMorning" }?.date ?? presets.first?.date ?? custom
    }

    var body: some View {
        List {
            Section {
                ForEach(presets) { p in
                    Button { chosen = p.date } label: {
                        HStack {
                            VStack(alignment: .leading, spacing: 1) {
                                Text(p.label)
                                Text(MailDate.long(p.date)).font(.footnote).foregroundStyle(.secondary)
                            }
                            Spacer()
                            Image(systemName: "checkmark").fontWeight(.semibold).foregroundStyle(.tint)
                                .opacity(time == p.date ? 1 : 0)
                        }
                        .contentShape(.rect)
                    }
                    .foregroundStyle(.primary)
                    .accessibilityAddTraits(time == p.date ? .isSelected : [])
                }
                DatePicker("Pick a time", selection: $custom, in: Date.now...)
                    .onChange(of: custom) { chosen = custom }
            }
            if let archive {
                Section { Toggle("Archive after sending", isOn: archive) }
            }
            if current != nil {
                Button("Remove Schedule", role: .destructive) { pick(nil) }
            }
        }
        .navigationTitle("Send Later")
        .safeAreaInset(edge: .bottom) {
            Button { pick(time) } label: {
                VStack(spacing: 2) {
                    Text(ready ? "Schedule Send" : "Use This Time").font(.headline)
                    Text(MailDate.long(time)).font(.subheadline)
                }
                .frame(maxWidth: .infinity)
            }
            .buttonStyle(.borderedProminent)
            .controlSize(.large)
            .padding()
        }
        .onAppear { if let current { custom = current } }
    }
}

/// Recent folders first, then every mailbox's folders (the conversations' own first; moving to
/// another mailbox copies the mail there), searchable, and a new folder made on the spot.
private struct MoveList: View {
    let model: MailModel
    let ids: Set<ID>
    @Environment(\.dismiss) private var dismiss
    @State private var search = ""
    @State private var recents = FolderModel.readRecents()
    @State private var naming = false
    @State private var newName = ""
    @State private var busy = false

    private var own: Set<ID> { Set(ids.compactMap(model.thread).flatMap(\.mailboxIds)) }

    private var mailboxes: [Mailbox] {
        let own = own
        return model.store.mailboxes.filter { own.contains($0.id) } + model.store.mailboxes.filter { !own.contains($0.id) }
    }

    private var name: String { search.trimmingCharacters(in: .whitespaces) }

    var body: some View {
        let own = own
        let home = mailboxes.first
        let recent = name.isEmpty ? FolderModel.recentTargets(recents, in: model.store.folders) : []
        List {
            if !recent.isEmpty {
                Section("Recent") {
                    ForEach(recent) { f in item(f, depth: 0, path: true, mailbox: model.store.mailboxes.count > 1) }
                }
            }
            ForEach(mailboxes) { mailbox in
                let entries = model.store.folderTree(mailbox: mailbox.id)
                    .filter { FolderModel.isMoveTarget($0.folder) && (name.isEmpty || $0.folder.path.localizedCaseInsensitiveContains(name)) }
                if !entries.isEmpty {
                    Section(own.isEmpty || own.contains(mailbox.id) ? mailbox.email : String(localized: "\(mailbox.email) (copies the mail there)")) {
                        ForEach(entries, id: \.folder.id) { entry in
                            item(entry.folder, depth: name.isEmpty ? entry.depth : 0, path: !name.isEmpty, mailbox: false)
                        }
                    }
                }
            }
            if let home, !model.store.folders.contains(where: { $0.mailboxId == home.id && $0.parentId == nil && $0.name.caseInsensitiveCompare(name) == .orderedSame }) {
                Section {
                    Button {
                        if name.isEmpty { newName = ""; naming = true } else { create(name, in: home) }
                    } label: {
                        Label(name.isEmpty ? String(localized: "New Folder…") : String(localized: "New Folder “\(name)”"), systemImage: "folder.badge.plus")
                    }
                    .disabled(busy)
                } footer: {
                    if model.store.mailboxes.count > 1 { Text("In \(home.email)") }
                }
            }
        }
        .searchable(text: $search, placement: .navigationBarDrawer(displayMode: .always), prompt: "Find or create a folder")
        .navigationTitle("Move")
        .alert("New Folder", isPresented: $naming) {
            TextField("Name", text: $newName)
            Button("Create") { if let home { create(newName, in: home) } }
            Button("Cancel", role: .cancel) {}
        } message: {
            if let home { Text("At the top level of \(home.email).") }
        }
    }

    private func item(_ f: Folder, depth: Int, path: Bool, mailbox: Bool) -> some View {
        Button {
            model.move(ids, to: f)
            dismiss()
        } label: {
            Label {
                VStack(alignment: .leading, spacing: 1) {
                    Text(path ? f.path : f.name)
                    if mailbox, let mb = model.store.mailbox(f.mailboxId) { Text(mb.email).font(.footnote).foregroundStyle(.secondary) }
                }
            } icon: {
                Image(systemName: FolderSymbol.of(f.role)).foregroundStyle(f.color.map { Color(hex: $0) } ?? .accentColor)
            }
            .padding(.leading, CGFloat(depth) * 14)
        }
        .foregroundStyle(.primary)
    }

    private func create(_ raw: String, in mailbox: Mailbox) {
        let n = raw.trimmingCharacters(in: .whitespaces)
        if let problem = FolderModel.nameProblem(n) {
            model.toasts.show(problem)
            return
        }
        busy = true
        Task {
            defer { busy = false }
            do {
                let f = try await model.store.createFolder(mailboxId: mailbox.id, name: n)
                model.move(ids, to: f)
                dismiss()
            } catch {
                model.toasts.show(String(localized: "Couldn't create the folder. \(error.localizedDescription)"))
            }
        }
    }
}

private struct TagList: View {
    let model: MailModel
    let ids: Set<ID>
    @State private var name = ""

    var body: some View {
        List {
            ForEach(model.store.tags) { tag in
                let has = !ids.isEmpty && ids.compactMap(model.thread).allSatisfy { $0.tagIds.contains(tag.id) }
                Button {
                    model.tag(ids, tag.id, add: !has)
                } label: {
                    HStack {
                        Circle().fill(Color(hex: tag.color)).frame(width: 10, height: 10)
                        Text(tag.name)
                        Spacer()
                        if has { Image(systemName: "checkmark") }
                    }
                }
                .foregroundStyle(.primary)
            }
            TextField("New tag", text: $name)
                .submitLabel(.done)
                .onSubmit(create)
        }
        .navigationTitle("Tags")
    }

    private func create() {
        let n = name.trimmingCharacters(in: .whitespaces)
        guard !n.isEmpty else { return }
        name = ""
        Task {
            do {
                let tag = try await model.store.api.createTag(name: n, color: "#3b6cf6")
                model.store.addTag(tag)
                model.tag(ids, tag.id, add: true)
            } catch {
                model.toasts.show(String(localized: "Couldn’t create the tag: \(error.localizedDescription)"))
            }
        }
    }
}
