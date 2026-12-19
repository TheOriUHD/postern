import PosternKit
import SwiftUI

/// Mailboxes ▸ Saved Searches: splits placed in the sidebar (smart folders) with their unread
/// counts. Long-press to rename, edit the search, show it in the Inbox as a tab, or delete it.
struct SavedSearchesSection: View {
    let model: MailModel
    @State private var editing: Editing?
    @State private var text = ""
    @State private var deleting: Split?

    enum Editing: Identifiable {
        case rename(Split), query(Split)
        var id: String {
            switch self {
            case .rename(let s): "rename.\(s.id)"
            case .query(let s): "query.\(s.id)"
            }
        }
        var isQuery: Bool { if case .query = self { true } else { false } }
    }

    private var store: MailStore { model.store }

    var body: some View {
        let saved = store.savedSearches
        if store.hub?.has("savedSearches") == true, !saved.isEmpty {
            Section("Saved Searches") {
                ForEach(saved) { s in
                    MailboxRowLink(model: model, place: .saved(s.id), count: store.counts.splits[s.id]?.unread ?? 0) {
                        Label(s.name, systemImage: "magnifyingglass.circle")
                    }
                    .contextMenu { menu(s) }
                }
            }
            .alert(editing?.isQuery == true ? "Edit Search" : "Rename Saved Search",
                   isPresented: Binding(get: { editing != nil }, set: { if !$0 { editing = nil } }), presenting: editing) { e in
                TextField(e.isQuery ? "Search" : "Name", text: $text)
                    .textInputAutocapitalization(e.isQuery ? .never : .sentences)
                    .autocorrectionDisabled(e.isQuery)
                Button("Save") { save(e) }
                Button("Cancel", role: .cancel) {}
            } message: { e in
                if e.isQuery { Text("Written like a search: from:, subject:, has:pdf, is:unread, -word, OR.") }
            }
            .confirmationDialog("Delete the saved search “\(deleting?.name ?? "")”?", isPresented: Binding(get: { deleting != nil }, set: { if !$0 { deleting = nil } }),
                                titleVisibility: .visible, presenting: deleting) { s in
                Button("Delete", role: .destructive) { Task { await model.deleteSavedSearch(s.id) } }
            } message: { _ in
                Text("Only the search goes. The mail it finds stays where it is.")
            }
        }
    }

    @ViewBuilder
    private func menu(_ s: Split) -> some View {
        Button("Rename…", systemImage: "pencil") {
            text = s.name
            editing = .rename(s)
        }
        Button("Edit Search…", systemImage: "magnifyingglass") {
            text = s.query ?? ""
            editing = .query(s)
        }
        Button("Show in Inbox as a Tab", systemImage: "tray") { Task { await model.updateSavedSearch(s.id, placement: "inbox") } }
        Button("Delete…", systemImage: "trash", role: .destructive) { deleting = s }
    }

    private func save(_ e: Editing) {
        let v = text.trimmingCharacters(in: .whitespaces)
        guard !v.isEmpty else { return }
        switch e {
        case .rename(let s): Task { await model.updateSavedSearch(s.id, name: v) }
        case .query(let s): Task { await model.updateSavedSearch(s.id, query: v) }
        }
    }
}

/// Mailboxes ▸ Attachments: every file across the mailboxes (capability "attachmentList").
struct AttachmentsMailboxRow: View {
    let model: MailModel

    var body: some View {
        if model.store.hub?.has("attachmentList") == true {
            MailboxRowLink(model: model, place: .attachments, count: 0) {
                Label("Attachments", systemImage: "paperclip")
            }
        }
    }
}

/// A row of the Mailboxes list: label, count, chevron (like MailboxesView's own rows).
struct MailboxRowLink<L: View>: View {
    let model: MailModel
    let place: Place
    let count: Int
    @ViewBuilder let label: () -> L

    var body: some View {
        NavigationLink(value: place) {
            HStack {
                label()
                Spacer(minLength: 8)
                if count > 0 { Text(count, format: .number).monospacedDigit().foregroundStyle(.secondary).fixedSize() }
            }
            .contentShape(Rectangle())
        }
    }
}
