import SwiftUI

/// Places the app can navigate to besides a conversation.
enum AppPlace: Hashable {
    case search
    /// A conversation known only by its id (from a notification): it loads its own summary.
    case thread(ID)
}

struct RootView: View {
    private let model = AppModel.shared
    @State private var path = NavigationPath()

    var body: some View {
        Group {
            switch model.phase {
            case .starting:
                ProgressView()
            case .setup:
                SetupView()
            case .ready:
                NavigationStack(path: $path) {
                    InboxView()
                        .navigationDestination(for: ThreadSummary.self) { t in
                            ConversationView(threadId: t.id, summary: t)
                        }
                        .navigationDestination(for: AppPlace.self) { place in
                            switch place {
                            case .search: SearchView()
                            case .thread(let id): ConversationView(threadId: id, summary: model.inbox.thread(id))
                            }
                        }
                }
                .onOpenURL { url in open(url) }
                .task(id: model.inbox.threads.count) { openDevScreen() }
                .task(id: model.openRequest) { openRequested() }
            }
        }
        .overlay(alignment: .bottom) { ToastView() }
        .onChange(of: model.phase) { _, phase in
            if phase != .ready { path = NavigationPath() }
        }
    }

    @State private var devScreenOpened = false

    /// DEBUG: the screen POSTERN_DEV_SCREEN asks for, once the Inbox is there.
    private func openDevScreen() {
        guard !devScreenOpened, let screen = DevScreen.current, model.hasLoaded else { return }
        if case .search = screen {
            devScreenOpened = true
            path.append(AppPlace.search)
            return
        }
        guard let row = screen.row, model.inbox.threads.indices.contains(row) else { return }
        devScreenOpened = true
        path.append(model.inbox.threads[row])
    }

    /// The conversation a tapped notification asked for replaces whatever was open.
    private func openRequested() {
        guard let request = model.openRequest else { return }
        model.openRequest = nil
        var next = NavigationPath()
        if let id = request.threadId { next.append(AppPlace.thread(id)) }
        path = next
    }

    /// posternwatch://thread/<id> from the complication: open that conversation.
    private func open(_ url: URL) {
        guard url.scheme == "posternwatch" else { return }
        path = NavigationPath()
        if url.host == "thread", let id = url.pathComponents.dropFirst().first, let t = model.inbox.thread(id) {
            path.append(t)
        }
    }
}

/// The confirmation after an action, at the bottom of the screen, with Undo when there is one.
struct ToastView: View {
    private let model = AppModel.shared

    var body: some View {
        ZStack {
            if let toast = model.toast {
                HStack(spacing: 6) {
                    if let symbol = toast.symbol {
                        Image(systemName: symbol)
                            .font(.footnote)
                            .foregroundStyle(toast.isError ? .orange : .accentColor)
                    }
                    Text(toast.text)
                        .font(.footnote)
                        .lineLimit(2)
                        .minimumScaleFactor(0.85)
                    if let undo = toast.undo {
                        Button(String(localized: "Undo")) {
                            model.toast = nil
                            undo()
                        }
                        .font(.footnote.weight(.semibold))
                        .buttonStyle(.plain)
                        .foregroundStyle(Color.accentColor)
                        .padding(.leading, 2)
                    }
                }
                .padding(.horizontal, 12)
                .padding(.vertical, 8)
                .background(.thinMaterial, in: Capsule())
                .padding(.horizontal, 6)
                .padding(.bottom, 2)
                .transition(.move(edge: .bottom).combined(with: .opacity))
                .task(id: toast.id) {
                    try? await Task.sleep(for: .seconds(toast.duration))
                    // Cancelled means this copy left the screen, not that the toast ran out.
                    if !Task.isCancelled, model.toast?.id == toast.id { model.toast = nil }
                }
                .accessibilityElement(children: .combine)
            }
        }
        .animation(.snappy(duration: 0.25), value: model.toast)
    }
}
