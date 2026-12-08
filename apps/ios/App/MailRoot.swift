import PosternKit
import SwiftUI

/// Mailboxes, the list and the conversation: three columns on iPad and the open Duo, one
/// after the other on a phone.
struct MailRoot: View {
    @Binding var pendingMailto: MailtoLink?
    @State private var model: MailModel?
    @Environment(Toasts.self) private var toasts
    private let store: MailStore
    private let engineOrigin: String?

    init(store: MailStore, engineOrigin: String?, pendingMailto: Binding<MailtoLink?>) {
        self.store = store
        self.engineOrigin = engineOrigin
        _pendingMailto = pendingMailto
    }

    var body: some View {
        Group {
            if let model {
                MailColumns(model: model)
            } else {
                Color.clear
            }
        }
        .onAppear {
            guard model == nil else { return }
            let m = MailModel(store: store, engineOrigin: engineOrigin, toasts: toasts)
            m.start()
            model = m
            takeMailto()
        }
        .onChange(of: pendingMailto) { takeMailto() }
        .tint(Color(hex: store.settings.accent))
    }

    private func takeMailto() {
        guard let link = pendingMailto, let model else { return }
        pendingMailto = nil
        model.composing = ComposeRequest(kind: .mailto(link))
    }
}

private struct MailColumns: View {
    @Bindable var model: MailModel
    // A phone starts in the Inbox, with Mailboxes one step back.
    @State private var compactColumn = NavigationSplitViewColumn.content

    var body: some View {
        NavigationSplitView(preferredCompactColumn: $compactColumn) {
            MailboxesView(model: model)
        } content: {
            switch model.place ?? .view("inbox") {
            case .drafts: DraftsView(model: model)
            case .scheduled: ScheduledView(model: model)
            default: ThreadListView(model: model)
            }
        } detail: {
            if let detail = model.detail {
                ConversationView(model: model, detail: detail)
                    .id(detail.threadId)
            } else {
                ContentUnavailableView("No conversation open", systemImage: "envelope.open", description: Text("Pick one from the list."))
            }
        }
        .sheet(item: $model.composing) { request in
            ComposeSheet(mail: model, request: request)
        }
        .sheet(item: $model.picker) { picker in
            PickerSheet(model: model, picker: picker)
        }
        .sheet(isPresented: $model.showingSettings) {
            SettingsView(model: model)
        }
        .confirmationDialog("Delete forever?", isPresented: Binding(get: { model.confirmDelete != nil }, set: { if !$0 { model.confirmDelete = nil } }), titleVisibility: .visible) {
            Button("Delete Forever", role: .destructive) {
                if let ids = model.confirmDelete { model.deleteForever(ids) }
            }
        } message: {
            Text("This can’t be undone.")
        }
    }
}
