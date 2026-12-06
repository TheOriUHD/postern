import PosternKit
import SwiftUI

/// The main window's content for each sign-in phase.
struct MailWindowRoot: View {
    @Environment(AppSession.self) private var session
    @Environment(\.openWindow) private var openWindow
    @Environment(\.dismissWindow) private var dismissWindow

    var body: some View {
        Group {
            switch session.phase {
            case .ready:
                if let store = session.store {
                    MailWindow(store: store, engineOrigin: session.engineEndpoint?.url.absoluteString)
                        .id(ObjectIdentifier(store))
                }
            case .starting(let hub):
                VStack(spacing: 12) {
                    ProgressView()
                    Text("Opening your mail…")
                        .font(.headline)
                    Text(URL(string: hub)?.host() ?? hub)
                        .foregroundStyle(.secondary)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            case .failed(let hub, let message):
                ContentUnavailableView {
                    Label("Couldn't Open Your Mail", systemImage: "exclamationmark.triangle")
                } description: {
                    Text(message)
                    Text(URL(string: hub)?.host() ?? hub)
                } actions: {
                    Button("Try Again") { Task { await session.retry() } }
                        .keyboardShortcut(.defaultAction)
                    Button("Sign Out…") { Task { await session.signOut() } }
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            case .signedOut:
                Color.clear
            }
        }
        .frame(minWidth: 900, minHeight: 520)
        .onChange(of: session.phase, initial: true) { _, phase in
            if case .signedOut = phase {
                openWindow(id: WindowID.welcome)
                dismissWindow(id: WindowID.main)
            }
        }
    }
}

/// Sidebar, conversation list and reading pane.
struct MailWindow: View {
    let store: MailStore
    let engineOrigin: String?
    @State private var model: WindowModel
    @State private var columns = NavigationSplitViewVisibility.all
    @FocusState private var searchFocused: Bool

    init(store: MailStore, engineOrigin: String?) {
        self.store = store
        self.engineOrigin = engineOrigin
        _model = State(initialValue: WindowModel(store: store))
    }

    var body: some View {
        @Bindable var model = model
        NavigationSplitView(columnVisibility: $columns) {
            SidebarView(model: model)
        } content: {
            ThreadListView(model: model)
        } detail: {
            detail
        }
        .navigationSplitViewStyle(.balanced)
        .searchable(text: $model.searchText, placement: .toolbar, prompt: Text("Search"))
        .searchFocused($searchFocused)
        .onSubmit(of: .search) { model.submitSearch() }
        .onChange(of: model.searchFocused) { _, want in
            if want {
                searchFocused = true
                model.searchFocused = false
            }
        }
        .toolbar { MailToolbar(model: model) }
        .focusedSceneValue(\.windowModel, model)
        .alert("Couldn't Change This Conversation", isPresented: Binding(get: { model.actionError != nil }, set: { if !$0 { model.actionError = nil } })) {
            Button("OK", role: .cancel) {}
        } message: {
            Text(model.actionError ?? "")
        }
        .onDisappear { model.close() }
    }

    @ViewBuilder
    private var detail: some View {
        if let d = model.detail {
            ConversationView(detail: d, store: store, engineOrigin: engineOrigin)
                .id(d.threadId)
        } else if model.selection.count > 1 {
            ContentUnavailableView("\(model.selection.count) Conversations Selected", systemImage: "square.stack")
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .background(Color(nsColor: .textBackgroundColor))
        } else {
            ContentUnavailableView("No Conversation Selected", systemImage: "envelope")
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .background(Color(nsColor: .textBackgroundColor))
        }
    }
}

/// Actions that work today; Reply and the rest arrive with compose (plan step 4).
struct MailToolbar: ToolbarContent {
    let model: WindowModel

    var body: some ToolbarContent {
        ToolbarItemGroup(placement: .primaryAction) {
            Button {
                model.archive()
            } label: {
                Label("Archive", systemImage: "archivebox")
            }
            .help("Archive (⌃⌘A)")
            .disabled(!model.canArchive)

            Button {
                model.trash()
            } label: {
                Label("Move to Trash", systemImage: "trash")
            }
            .help("Move to Trash (⌫)")
            .disabled(!model.canTrash)

            Button {
                model.toggleRead()
            } label: {
                Label(model.selectionHasUnread ? "Mark as Read" : "Mark as Unread",
                      systemImage: model.selectionHasUnread ? "envelope.open" : "envelope.badge")
            }
            .help(model.selectionHasUnread ? "Mark as Read (⇧⌘U)" : "Mark as Unread (⇧⌘U)")
            .disabled(!model.hasSelection)

            Button {
                model.toggleFlag()
            } label: {
                Label(model.selectionAllFlagged ? "Unflag" : "Flag", systemImage: model.selectionAllFlagged ? "flag.slash" : "flag")
            }
            .help("Flag (⇧⌘L)")
            .disabled(!model.hasSelection)
        }
    }
}

extension FocusedValues {
    @Entry var windowModel: WindowModel?
}

enum WindowID {
    static let main = "main"
    static let welcome = "welcome"
}
