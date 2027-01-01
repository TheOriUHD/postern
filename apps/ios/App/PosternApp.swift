import CoreSpotlight
import PosternKit
import PosternShared
import SwiftUI

@main
struct PosternApp: App {
    @UIApplicationDelegateAdaptor(AppDelegate.self) private var delegate
    @State private var session = Shared.session
    @State private var toasts = Toasts()
    /// A mailto: link that arrived before the mail was on screen.
    @State private var pendingMailto: MailtoLink?
    /// A scanned or tapped pairing link, while signed out.
    @State private var pendingPairing: PairingLink?
    @Environment(\.scenePhase) private var scenePhase

    init() {
        _ = AppLanguage.shared  // the language this run started in, and AppleLanguages kept current
    }

    var body: some Scene {
        WindowGroup(id: SceneID.main) {
            RootView(pendingMailto: $pendingMailto, pendingPairing: $pendingPairing)
                .environment(session)
                .modifier(ToastOverlay())
                .environment(toasts)
                .onOpenURL { url in
                    // The Postern+ sign-in's answer belongs to the browser sheet that asked for it
                    // (ASWebAuthenticationSession takes it); one that arrives here on its own is stale.
                    if PlusSignIn.isCallback(url) { return }
                    // Widgets, controls, Spotlight, the share extension.
                    if LinkRouter.shared.open(url) { return }
                    if url.scheme?.lowercased() == "mailto", let link = MailtoLink.parse(url.absoluteString) {
                        pendingMailto = link
                    } else if let link = PairingLink(url) {
                        if case .signedOut = session.phase { pendingPairing = link }
                        else if !session.isDemo { toasts.show(String(localized: "Sign out first to connect to another Hub.")) }
                        else { session.leaveDemo(); pendingPairing = link }
                    }
                }
                // "Open on iPhone" from the watch, Handoff from the Mac or another iPhone or iPad
                // (a conversation or a draft), and Spotlight results.
                .onContinueUserActivity(PosternActivity.conversation) { continueActivity($0) }
                .onContinueUserActivity(PosternActivity.draft) { continueActivity($0) }
                .onContinueUserActivity(CSSearchableItemActionType) { continueActivity($0) }
                .task {
                    AppLock.shared.show()
                    AppLock.shared.unlock()
                    #if DEBUG
                    if await DevShots.startDemo(session) { return }
                    #endif
                    await SessionStarter.start(session)
                }
                .onChange(of: scenePhase) { _, phase in
                    if phase == .background {
                        SystemBridge.wentToBackground()
                        // Drafts waiting out their Undo are deleted before iOS stops the app.
                        if let store = session.store, store.hasDraftDeletions {
                            let task = UIApplication.shared.beginBackgroundTask()
                            Task {
                                await store.flushDraftDeletions()
                                UIApplication.shared.endBackgroundTask(task)
                            }
                        }
                    }
                    // Back in front: bring in what arrived meanwhile.
                    guard phase == .active else { return }
                    SystemBridge.becameActive()
                    Task {
                        await session.reviveEngine()
                        session.store?.reconnectIfNeeded()
                        await session.store?.pull()
                    }
                }
        }
        .commands { MailKeyCommands() }
        .commands { QuickStepCommands() }

        // iPad: a conversation in its own window.
        WindowGroup(for: MessageWindowValue.self) { $value in
            if let value {
                WindowFrame { MessageWindow(value: value) }
            }
        }
        .handlesExternalEvents(matching: [])

        // iPad: a message being written in its own window.
        WindowGroup(for: ComposeWindowValue.self) { $value in
            if let value {
                WindowFrame { ComposeWindow(value: value) }
            }
        }
        .handlesExternalEvents(matching: [])
    }

    private func continueActivity(_ activity: NSUserActivity) {
        LinkRouter.shared.continue(activity, hubURL: session.saved?.hubURL, toasts: toasts)
    }
}

/// What every extra window has: the session, its own notices, App Lock's cover.
private struct WindowFrame<Content: View>: View {
    @ViewBuilder let content: () -> Content
    @State private var toasts = Toasts()

    var body: some View {
        content()
            .environment(Shared.session)
            .modifier(ToastOverlay())
            .environment(toasts)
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

/// "Try the demo": made-up mail from inside the app.
@MainActor
enum Demo {
    static func start(_ session: AppSession) async {
        guard let url = Bundle.main.url(forResource: "demo", withExtension: "json"), let data = try? Data(contentsOf: url),
              let demo = DemoHub(snapshot: data) else { return }
        UserDefaults.standard.set(true, forKey: "inDemo")
        await session.startDemo(demo)
    }
}

struct RootView: View {
    @Binding var pendingMailto: MailtoLink?
    @Binding var pendingPairing: PairingLink?
    @Environment(AppSession.self) private var session

    var body: some View {
        screen
            // The notification extension asks the Hub for company icons with this.
            .onChange(of: session.saved, initial: true) { _, saved in NotificationHubAccess.store(saved) }
    }

    @ViewBuilder private var screen: some View {
        switch session.phase {
        case .signedOut where UserDefaults.standard.bool(forKey: "inDemo") && !session.hasSavedSession:
            // The demo is starting again: no flash of the welcome screen first.
            Color.clear
        case .signedOut:
            WelcomeView(pairing: $pendingPairing)
                .onAppear {
                    SystemBridge.detach(signedOut: true)
                    PushCenter.shared.forget()
                    FocusMailboxes.forget()
                    WatchConnection.shared.signedOut()
                    AppLock.shared.reset()
                }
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
                    .task(id: ObjectIdentifier(store)) { SystemBridge.attach(store, session: session) }
            }
        }
    }
}
