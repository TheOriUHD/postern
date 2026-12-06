import AppKit
import PosternKit
import SwiftUI

@main
struct PosternApp: App {
    @NSApplicationDelegateAdaptor(AppDelegate.self) private var appDelegate
    @State private var session: AppSession

    init() {
        #if DEBUG
        DevSession.adoptFromEnvironment()
        #endif
        let s = AppSession(deviceName: DeviceName.current)
        _session = State(initialValue: s)
        AppDelegate.session = s
    }

    var body: some Scene {
        Window("Postern", id: WindowID.main) {
            MailWindowRoot()
                .environment(session)
        }
        .defaultSize(width: 1320, height: 820)
        .defaultLaunchBehavior(session.hasSavedSession ? .presented : .suppressed)
        .commands {
            SidebarCommands()
            ToolbarCommands()
            MailCommands()
            CommandGroup(replacing: .newItem) {}
        }

        Window("Welcome to Postern", id: WindowID.welcome) {
            WelcomeView()
                .environment(session)
        }
        .windowResizability(.contentSize)
        .windowStyle(.hiddenTitleBar)
        .defaultLaunchBehavior(session.hasSavedSession ? .suppressed : .presented)
        .restorationBehavior(.disabled)
        .defaultPosition(.center)

        Settings {
            SettingsView()
                .environment(session)
        }
    }
}

@MainActor
final class AppDelegate: NSObject, NSApplicationDelegate {
    static var session: AppSession?

    func applicationDidFinishLaunching(_ notification: Notification) {
        if let s = Self.session, s.hasSavedSession {
            Task { await s.resume() }
        }
    }

    func applicationWillTerminate(_ notification: Notification) {
        Self.session?.shutdown()
    }

    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { false }
}

#if DEBUG
/// Development only: a device token for a local development Hub, handed over in the
/// environment (POSTERN_DEV_HUB_URL, POSTERN_DEV_HUB_TOKEN), is saved as the sign-in. This lets
/// scripts test the app against `hub/cmd/devmail` without the browser sign-in. Debug builds only.
enum DevSession {
    static func adoptFromEnvironment() {
        let env = ProcessInfo.processInfo.environment
        guard let raw = env["POSTERN_DEV_HUB_URL"], let token = env["POSTERN_DEV_HUB_TOKEN"], !token.isEmpty,
              let hub = HubSignIn.normalizeHubAddress(raw) else { return }
        let s = StoredSession(hubURL: hub.absoluteString, token: token, hubName: "Development Hub")
        try? SessionKeychain.standard.save(s)
    }
}
#endif
