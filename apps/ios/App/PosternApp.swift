import PosternKit
import SwiftUI

@main
struct PosternApp: App {
    @UIApplicationDelegateAdaptor(AppDelegate.self) private var delegate
    @State private var session = Shared.session
    @State private var toasts = Toasts()
    /// A mailto: link that arrived before the mail was on screen.
    @State private var pendingMailto: MailtoLink?
    @Environment(\.scenePhase) private var scenePhase

    var body: some Scene {
        WindowGroup {
            RootView(pendingMailto: $pendingMailto)
                .environment(session)
                .modifier(ToastOverlay())
                .environment(toasts)
                .onOpenURL { url in
                    if url.scheme?.lowercased() == "mailto", let link = MailtoLink.parse(url.absoluteString) {
                        pendingMailto = link
                    }
                }
                .task { await session.start() }
                .onChange(of: scenePhase) { _, phase in
                    // Back in front: bring in what arrived meanwhile.
                    guard phase == .active else { return }
                    Task {
                        await session.reviveEngine()
                        await session.store?.pull()
                    }
                }
        }
    }
}

/// One session for the window and for the app delegate, which can be woken without a window.
@MainActor
enum Shared {
    static let session = {
        let s = AppSession(deviceName: DeviceName.current)
        s.allowsHubFallback = true
        return s
    }()
}

struct RootView: View {
    @Binding var pendingMailto: MailtoLink?
    @Environment(AppSession.self) private var session

    var body: some View {
        switch session.phase {
        case .signedOut:
            WelcomeView()
                .onAppear { PushCenter.shared.forget() }
        case .starting(let hub):
            VStack(spacing: 16) {
                ProgressView().controlSize(.large)
                Text("Connecting to \(URL(string: hub)?.host() ?? hub)…")
                    .foregroundStyle(.secondary)
            }
        case .failed(_, let message):
            ContentUnavailableView {
                Label("Postern couldn’t start", systemImage: "exclamationmark.triangle")
            } description: {
                Text(message)
            } actions: {
                Button("Try Again") { Task { await session.retry() } }
                    .buttonStyle(.borderedProminent)
                Button("Sign Out", role: .destructive) { Task { await session.signOut() } }
            }
        case .ready:
            if let store = session.store {
                MailRoot(store: store, engineOrigin: session.engineEndpoint?.url.absoluteString, pendingMailto: $pendingMailto)
                    .id(ObjectIdentifier(store))
            }
        }
    }
}
