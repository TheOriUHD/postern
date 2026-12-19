import PosternKit
import SwiftUI

/// Sidebar ▸ Saved Searches: splits placed in the sidebar (smart folders), each with its unread
/// count; a right-click renames, edits, moves it into the Inbox as a tab, or deletes it.
struct SavedSearchesSection: View {
    let model: WindowModel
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
    }

    private var store: MailStore { model.store }

    var body: some View {
        let saved = store.savedSearches
        if store.hub?.has("savedSearches") == true, !saved.isEmpty {
            Section("Saved Searches") {
                ForEach(saved) { s in
                    Label(s.name, systemImage: "magnifyingglass.circle")
                        .badge(store.counts.splits[s.id]?.unread ?? 0)
                        .tag(SidebarItem.saved(s.id))
                        .help(s.query ?? "")
                        .accessibilityIdentifier("sidebar.saved.\(s.name)")
                        .contextMenu { menu(s) }
                }
            }
            .alert(title, isPresented: Binding(get: { editing != nil }, set: { if !$0 { editing = nil } }), presenting: editing) { e in
                TextField(e.isQuery ? "Search" : "Name", text: $text)
                Button("Save") { save(e) }
                Button("Cancel", role: .cancel) {}
            } message: { e in
                if e.isQuery { Text("Written like a search: from:, subject:, has:pdf, is:unread, -word, OR.") }
            }
            .confirmationDialog("Delete the saved search “\(deleting?.name ?? "")”?", isPresented: Binding(get: { deleting != nil }, set: { if !$0 { deleting = nil } }),
                                presenting: deleting) { s in
                Button("Delete", role: .destructive) { Task { await model.deleteSavedSearch(s.id) } }
            } message: { _ in
                Text("Only the search goes. The mail it finds stays where it is.")
            }
        }
    }

    private var title: String {
        switch editing {
        case .query: String(localized: "Edit Search")
        default: String(localized: "Rename Saved Search")
        }
    }

    @ViewBuilder
    private func menu(_ s: Split) -> some View {
        Button("Open in New Tab") { model.openInNewTab(.saved(s.id)) }
        Divider()
        Button("Rename…") {
            text = s.name
            editing = .rename(s)
        }
        Button("Edit Search…") {
            text = s.query ?? ""
            editing = .query(s)
        }
        Button("Show in Inbox as a Tab") { Task { await model.updateSavedSearch(s.id, placement: "inbox") } }
        Divider()
        Button("Delete…", role: .destructive) { deleting = s }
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

private extension SavedSearchesSection.Editing {
    var isQuery: Bool { if case .query = self { true } else { false } }
}

/// Sidebar ▸ Attachments: every file across the mailboxes (capability "attachmentList").
struct AttachmentsSidebarEntry: View {
    let model: WindowModel

    var body: some View {
        if model.store.hub?.has("attachmentList") == true {
            Label("Attachments", systemImage: "paperclip")
                .tag(SidebarItem.attachments)
                .accessibilityIdentifier("sidebar.attachments")
        }
    }
}
