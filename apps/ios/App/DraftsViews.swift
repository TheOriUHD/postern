import PosternKit
import SwiftUI

struct DraftsView: View {
    let model: MailModel

    var body: some View {
        List {
            ForEach(model.store.drafts) { d in
                Button {
                    model.open(draft: d.id)
                } label: {
                    VStack(alignment: .leading, spacing: 2) {
                        Text(d.to.isEmpty ? String(localized: "No recipient") : d.to.map(\.displayName).joined(separator: ", ")).fontWeight(.medium).lineLimit(1)
                        Text(d.subject.isEmpty ? String(localized: "(no subject)") : d.subject).font(.subheadline).foregroundStyle(.secondary).lineLimit(1)
                    }
                }
                .foregroundStyle(.primary)
                .swipeActions {
                    Button("Delete", systemImage: "trash", role: .destructive) { delete(d.id) }
                        // The app tint would otherwise paint it blue.
                        .tint(.red)
                }
            }
        }
        .listStyle(.plain)
        .overlay {
            if model.store.drafts.isEmpty { ContentUnavailableView("No drafts", systemImage: "doc.text") }
        }
        .navigationTitle("Drafts")
        .refreshable { await model.store.refreshDrafts() }
        .task { await model.store.refreshDrafts() }
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Button("New Message", systemImage: "square.and.pencil") { model.compose() }
            }
        }
    }

    private func delete(_ id: ID) {
        Task {
            do {
                try await model.store.api.deleteDraft(id)
                model.store.forgetDraft(id)
            } catch {
                model.toasts.show(String(localized: "Couldn’t delete the draft: \(error.localizedDescription)"))
            }
        }
    }
}

struct ScheduledView: View {
    let model: MailModel
    @State private var chosen: ID?

    var body: some View {
        List {
            ForEach(model.store.pendingOutbox) { item in
                // A tap asks first: editing takes the message out of the queue.
                Button {
                    chosen = item.id
                } label: {
                    VStack(alignment: .leading, spacing: 4) {
                        Text(item.to.map(\.displayName).joined(separator: ", ")).fontWeight(.medium).lineLimit(1)
                        Text(item.subject.isEmpty ? String(localized: "(no subject)") : item.subject).font(.subheadline).lineLimit(1)
                        Text(item.status == .failed ? item.error ?? String(localized: "Couldn’t be sent") : String(localized: "Sends \(MailDate.long(item.sendAt))"))
                            .font(.footnote)
                            .foregroundStyle(item.status == .failed ? AnyShapeStyle(.red) : AnyShapeStyle(.secondary))
                    }
                }
                .foregroundStyle(.primary)
                .confirmationDialog("Scheduled message", isPresented: Binding(get: { chosen == item.id }, set: { if !$0 { chosen = nil } }), titleVisibility: .hidden) {
                    Button("Edit") { cancel(item.id) }
                    Button("Send Now") { sendNow(item.id) }
                }
                .swipeActions {
                    Button("Edit", systemImage: "pencil") { cancel(item.id) }
                    Button("Send Now", systemImage: "paperplane") { sendNow(item.id) }.tint(.green)
                }
            }
        }
        .listStyle(.plain)
        .overlay {
            if model.store.pendingOutbox.isEmpty { ContentUnavailableView("Nothing scheduled", systemImage: "clock.arrow.circlepath") }
        }
        .navigationTitle("Scheduled")
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Button("New Message", systemImage: "square.and.pencil") { model.compose() }
            }
        }
        .refreshable { await model.store.refreshOutbox() }
        .task { await model.store.refreshOutbox() }
    }

    /// Takes a message out of the queue and opens it again.
    private func cancel(_ id: ID) {
        Task {
            do {
                let draft = try await model.store.api.cancelOutbox(id)
                await SendActivities.end(id, phase: .canceled)
                model.store.noteDraft(draft)
                await model.store.refreshOutbox()
                model.open(draft: draft.id)
            } catch {
                model.toasts.show(String(localized: "Couldn’t stop it: \(error.localizedDescription)"))
            }
        }
    }

    private func sendNow(_ id: ID) {
        Task {
            do {
                model.store.noteOutbox(try await model.store.api.sendNow(id))
                await model.store.refreshOutbox()
            } catch {
                model.toasts.show(String(localized: "Couldn’t send it: \(error.localizedDescription)"))
            }
        }
    }
}
