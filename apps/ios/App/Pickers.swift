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
    let pick: (Date?) -> Void
    @State private var custom = Date.now.addingTimeInterval(86_400)

    var body: some View {
        List {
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

private struct MoveList: View {
    let model: MailModel
    let ids: Set<ID>
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        List {
            // A conversation moves within its own mailbox.
            ForEach(model.store.mailboxes.filter { m in ids.compactMap(model.thread).contains { $0.mailboxIds.contains(m.id) } }) { mailbox in
                Section(mailbox.email) {
                    ForEach(model.store.folderTree(mailbox: mailbox.id), id: \.folder.id) { entry in
                        let f = entry.folder
                        if f.selectable && !f.hidden && ![.drafts, .sent, .all, .starred, .important].contains(f.role) {
                            Button {
                                model.move(ids, to: f)
                                dismiss()
                            } label: {
                                Label(f.name, systemImage: symbol(f.role))
                                    .padding(.leading, CGFloat(entry.depth) * 14)
                            }
                            .foregroundStyle(.primary)
                        }
                    }
                }
            }
        }
        .navigationTitle("Move")
    }

    private func symbol(_ role: FolderRole) -> String {
        switch role {
        case .inbox: "tray"
        case .archive: "archivebox"
        case .trash: "trash"
        case .spam: "xmark.bin"
        default: "folder"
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
