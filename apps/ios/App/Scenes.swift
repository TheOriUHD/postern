import PosternKit
import PosternShared
import SwiftUI
import UIKit

/// The app's windows on iPad (Stage Manager, Split View) and on the Mac with iPad apps: the
/// mail, plus a conversation or a message being written in a window of its own.
enum SceneID {
    static let main = "main"
}

/// A conversation in its own window.
struct MessageWindowValue: Codable, Hashable {
    var threadId: ID
}

/// A message being written in its own window.
struct ComposeWindowValue: Codable, Hashable {
    enum Kind: Codable, Hashable {
        case new
        case reply(mode: ReplyMode, messageId: ID, threadId: ID)
        case draft(id: ID)
        case mailto(MailtoLink)
        /// Shared from another app (PendingShares).
        case share(id: String)
    }

    var kind: Kind
    /// Each "new message" window is its own, also after the app is restored.
    var token = UUID()

    init(kind: Kind) { self.kind = kind }

    var request: ComposeRequest {
        switch kind {
        case .new: .new()
        case .reply(let mode, let m, let t): ComposeRequest(kind: .reply(mode: mode, messageId: m, threadId: t))
        case .draft(let id): ComposeRequest(kind: .draft(id: id))
        case .mailto(let link): ComposeRequest(kind: .mailto(link))
        case .share(let id): ComposeRequest.shared(id)
        }
    }
}

extension ComposeRequest {
    /// A new message with what another app shared (text, links, files).
    static func shared(_ id: String) -> ComposeRequest {
        guard let (share, files) = PendingShares.load(id) else { return .new() }
        var r = ComposeRequest(kind: .mailto(MailtoLink(subject: share.subject, body: share.text)))
        r.files = files
        r.shareId = id
        return r
    }
}

/// Starts the saved sign-in or the demo once, whichever window comes first.
@MainActor
enum SessionStarter {
    private static var task: Task<Void, Never>?

    static func start(_ session: AppSession) async {
        if session.store != nil { return }
        if let task { return await task.value }
        let t = Task {
            if UserDefaults.standard.bool(forKey: "inDemo"), !session.hasSavedSession {
                await Demo.start(session)
            } else {
                await session.start()
            }
        }
        task = t
        await t.value
        task = nil
    }
}

/// What a window other than the mail needs before it can show anything: a running session.
private struct WindowSession<Content: View>: View {
    @Environment(AppSession.self) private var session
    @ViewBuilder let content: (MailStore) -> Content

    var body: some View {
        Group {
            if let store = session.store, case .ready = session.phase {
                content(store)
            } else if case .signedOut = session.phase {
                ContentUnavailableView("Not signed in", systemImage: "person.crop.circle.badge.questionmark",
                                       description: Text("Open Postern’s main window to sign in."))
            } else {
                ProgressView()
            }
        }
        .task { await SessionStarter.start(session) }
    }
}

/// A conversation in a window of its own.
struct MessageWindow: View {
    let value: MessageWindowValue

    var body: some View {
        WindowSession { store in
            MessageWindowContent(store: store, threadId: value.threadId)
        }
    }
}

private struct MessageWindowContent: View {
    let store: MailStore
    let threadId: ID
    @State private var model: MailModel?
    @Environment(Toasts.self) private var toasts
    @Environment(\.undoManager) private var undoManager

    var body: some View {
        Group {
            if let model {
                NavigationStack {
                    if let detail = model.detail {
                        ConversationView(model: model, detail: detail)
                            .id(detail.threadId)
                    } else {
                        ContentUnavailableView("Conversation closed", systemImage: "envelope.open")
                    }
                }
                .modifier(MailSheets(model: model))
                .focusedSceneValue(\.mailModel, model)
                .background { SingleKeyButtons(model: model) }
                .onChange(of: undoManager) { model.undoManager = undoManager }
                .tint(Color(hex: store.settings.accent))
            } else {
                Color.clear
            }
        }
        .onAppear {
            guard model == nil else { return }
            let m = MailModel(store: store, engineOrigin: Shared.session.engineEndpoint?.url.absoluteString, toasts: toasts)
            m.undoManager = undoManager
            m.ownWindow = true
            m.openThread = threadId
            model = m
        }
    }
}

/// The sheets a mail window shows over its content: writing, pickers, a person's card,
/// the palette and the keyboard help.
struct MailSheets: ViewModifier {
    @Bindable var model: MailModel
    @Environment(AppSession.self) private var session

    func body(content: Content) -> some View {
        content
            .sheet(item: $model.composing, onDismiss: model.composeClosed) { request in
                ComposeSheet(mail: model, request: request, owner: session.draftOwner(model.store))
                    .modifier(ToastOverlay())
            }
            .sheet(item: $model.personCard) { p in
                SenderCard(model: model, person: p.address, message: p.message)
                    .presentationDetents([.medium, .large])
                    .presentationDragIndicator(.visible)
                    .modifier(ToastOverlay())
            }
            .sheet(item: $model.picker) { picker in
                PickerSheet(model: model, picker: picker)
                    .modifier(ToastOverlay())
            }
            .sheet(isPresented: $model.showingPalette) {
                CommandPalette(model: model)
                    .presentationDetents([.large])
            }
            .sheet(isPresented: $model.showingShortcuts) {
                ShortcutsHelp(model: model)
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

/// A message being written, in a window of its own. The composer is the same sheet as in the
/// mail window; closing it closes the window.
struct ComposeWindow: View {
    let value: ComposeWindowValue
    @Environment(\.dismissWindow) private var dismissWindow

    var body: some View {
        WindowSession { store in
            ComposeWindowContent(store: store, value: value) { Windows.close(dismissWindow) }
        }
    }
}

private struct ComposeWindowContent: View {
    let store: MailStore
    let value: ComposeWindowValue
    let close: () -> Void
    @State private var model: MailModel?
    @State private var request: ComposeRequest?
    @Environment(AppSession.self) private var session
    @Environment(Toasts.self) private var toasts

    var body: some View {
        Color(uiColor: .systemBackground)
            .ignoresSafeArea()
            // The composer is written as a sheet: shown full size here, without the slide.
            .fullScreenCover(item: $request, onDismiss: close) { r in
                if let model {
                    ComposeSheet(mail: model, request: r, owner: session.draftOwner(store))
                        .modifier(ToastOverlay())
                }
            }
            .transaction { $0.disablesAnimations = true }
            .onAppear {
                guard model == nil else { return }
                model = MailModel(store: store, engineOrigin: nil, toasts: toasts)
                request = value.request
            }
    }
}

/// Opening the windows above, where the device has more than one.
@MainActor
enum Windows {
    static var available: Bool { UIApplication.shared.supportsMultipleScenes && UIDevice.current.userInterfaceIdiom != .phone }

    /// Closing a window that fills the screen: the mail comes back to the front rather than
    /// the Home Screen. (Side by side, the other window is already there.)
    static func close(_ dismiss: DismissWindowAction) {
        let scenes = UIApplication.shared.connectedScenes
        let inFront = scenes.filter { $0.activationState == .foregroundActive || $0.activationState == .foregroundInactive }
        if inFront.count <= 1 {
            let others = UIApplication.shared.openSessions.filter { s in
                s.role == .windowApplication && !inFront.contains { $0.session == s }
            }
            if let other = others.first {
                UIApplication.shared.activateSceneSession(for: UISceneSessionActivationRequest(session: other), errorHandler: nil)
            }
        }
        dismiss()
    }
}
