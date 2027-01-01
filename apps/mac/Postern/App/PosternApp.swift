import AppKit
import PosternKit
import SwiftUI

@main
struct PosternApp: App {
    @NSApplicationDelegateAdaptor(AppDelegate.self) private var appDelegate
    @State private var session: AppSession
    @AppStorage(SystemIntegration.menuBarKey) private var menuBarShown = false

    init() {
        #if DEBUG
        DevSession.adoptFromEnvironment()
        #endif
        _ = AppLanguage.shared  // the language this run started in, and AppleLanguages kept current
        let s = AppSession(deviceName: DeviceName.current)
        _session = State(initialValue: s)
        AppDelegate.session = s
        #if DEBUG
        DevDemo.start(s)
        #endif
    }

    private var opensMailWindow: Bool {
        #if DEBUG
        if DevDemo.requested { return true }
        #endif
        return session.hasSavedSession
    }

    var body: some Scene {
        WindowGroup("Postern", id: WindowID.main, for: SidebarItem.self) { $item in
            MailWindowRoot(initial: item)
                .environment(session)
                .appLockCover()
        }
        .defaultSize(width: 1320, height: 820)
        .defaultLaunchBehavior(opensMailWindow ? .presented : .suppressed)
        .commands {
            SidebarCommands()
            ToolbarCommands()
            TextEditingCommands()
            MailCommands()
            #if POSTERN_UPDATER
            UpdateCommands(updater: AppUpdates.shared)
            #endif
        }

        WindowGroup("New Message", id: WindowID.compose, for: ComposeRequest.self) { $request in
            ComposeWindowRoot(request: request)
                .closesOnSignOut()
                .environment(session)
                .appLockCover()
        }
        .defaultSize(width: 760, height: 660)
        .restorationBehavior(.disabled)
        .commands { ComposeCommands() }

        // A conversation (double-click, Open in New Window) or an attached message on its own.
        WindowGroup("Message", id: WindowID.message, for: MessageWindowTarget.self) { $target in
            MessageWindowRoot(target: target)
                .closesOnSignOut()
                .environment(session)
        }
        .defaultSize(width: 820, height: 760)
        .restorationBehavior(.disabled)

        Window("Welcome to Postern", id: WindowID.welcome) {
            WelcomeView()
                .environment(session)
        }
        .windowResizability(.contentSize)
        .windowStyle(.hiddenTitleBar)
        .defaultLaunchBehavior(opensMailWindow ? .suppressed : .presented)
        .restorationBehavior(.disabled)
        .defaultPosition(.center)

        Settings {
            SettingsView()
                .closesOnSignOut()
                .environment(session)
                .appLockCover()
        }

        WindowGroup("Rule", id: SettingsWindowID.rule, for: RuleWindowTarget.self) { $target in
            RuleEditorWindow(target: target ?? RuleWindowTarget())
                .closesOnSignOut()
                .environment(session)
                .appLockCover()
        }
        .defaultSize(width: 980, height: 720)
        .restorationBehavior(.disabled)

        // A device asks to sign in with a "Connect a Device" code: shown over everything.
        Window("Sign-In Request", id: PairingCenter.windowID) {
            PairingApprovalWindow()
                .closesOnSignOut()
                .environment(session)
                .appLockCover()
        }
        .windowResizability(.contentSize)
        .windowStyle(.hiddenTitleBar)
        .windowLevel(.floating)
        .defaultPosition(.center)
        .restorationBehavior(.disabled)
        .defaultLaunchBehavior(.suppressed)

        #if POSTERN_UPDATER
        // Postern ▸ Check for Updates… (Developer ID build only).
        Window("Software Update", id: AppUpdates.windowID) {
            UpdateWindow(updater: AppUpdates.shared)
        }
        .windowResizability(.contentSize)
        .restorationBehavior(.disabled)
        .defaultLaunchBehavior(.suppressed)
        .defaultPosition(.center)
        #endif

        // Optional (Settings ▸ This Mac): unread count, newest mail, New Message.
        // SwiftUI's menu bar controller writes isInserted back on every scene update, even when
        // nothing changed; each write posts a defaults change that rebuilds the scenes again
        // (a busy loop that froze launch). Only real changes reach the stored setting.
        MenuBarExtra(isInserted: Binding(get: { menuBarShown },
                                         set: { if $0 != menuBarShown { menuBarShown = $0 } })) {
            MenuBarMenu()
                .environment(session)
        } label: {
            MenuBarLabel()
        }
        .menuBarExtraStyle(.menu)
    }
}

@MainActor
final class AppDelegate: NSObject, NSApplicationDelegate {
    static var session: AppSession?
    private let services = ServicesProvider()

    func applicationDidBecomeActive(_ notification: Notification) {
        AppleIntegration.becameActive()
    }

    func applicationDidFinishLaunching(_ notification: Notification) {
        NSApp.servicesProvider = services
        NSUpdateDynamicServices()
        if let s = Self.session {
            RemotePush.shared.session = s
            SystemIntegration.shared.start(session: s)
            #if DEBUG
            let demo = DevDemo.requested
            #else
            let demo = false
            #endif
            AppLock.shared.start()
            if s.hasSavedSession && !demo { Task { await s.resume() } }
        }
        #if DEBUG
        SettingsDevLaunch.openIfAsked()
        #endif
        #if POSTERN_UPDATER
        AppUpdates.shared.start()
        #endif
    }

    /// Unsent text is asked about first; then drafts deleted a moment ago, whose Undo is still
    /// up, are deleted before the app goes.
    func applicationShouldTerminate(_ sender: NSApplication) -> NSApplication.TerminateReply {
        guard ComposeModel.mayQuit() else { return .terminateCancel }
        guard let store = Self.session?.store, store.hasDraftDeletions else { return .terminateNow }
        var replied = false
        let reply = {
            guard !replied else { return }
            replied = true
            NSApp.reply(toApplicationShouldTerminate: true)
        }
        Task {
            await store.flushDraftDeletions()
            reply()
        }
        // A Hub that doesn't answer keeps the draft; quitting doesn't hang on it.
        Task {
            try? await Task.sleep(for: .seconds(3))
            reply()
        }
        return .terminateLater
    }

    func applicationWillTerminate(_ notification: Notification) {
        Self.session?.shutdown()
        #if POSTERN_UPDATER
        // An update that waits is swapped in once this process has ended.
        AppUpdates.shared.installOnQuit()
        #endif
    }

    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { false }

    func application(_ application: NSApplication, didRegisterForRemoteNotificationsWithDeviceToken deviceToken: Data) {
        RemotePush.shared.received(token: deviceToken)
    }

    func application(_ application: NSApplication, didFailToRegisterForRemoteNotificationsWithError error: any Error) {
        RemotePush.shared.failed(error)
    }

    func application(_ application: NSApplication, didReceiveRemoteNotification userInfo: [String: Any]) {
        RemotePush.shared.received(push: userInfo)
    }

    /// mailto: links (Postern as the default mail app). Implementing this keeps SwiftUI from
    /// opening a new viewer window for the URL.
    func application(_ application: NSApplication, open urls: [URL]) {
        // A Postern+ sign-in answer belongs to the browser session that asked for it; a stray one is stale.
        for url in urls where !PlusSignIn.isCallback(url) { SystemIntegration.shared.handle(url: url) }
    }

    /// Clicking the Dock icon with every window closed opens a mail window, as in Mail.
    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows flag: Bool) -> Bool {
        if !flag, Self.session?.hasSavedSession == true {
            SystemIntegration.shared.showMailWindow()
            return false
        }
        return true
    }

    /// Handoff (a conversation or a draft open on the iPhone, iPad or another Mac) and Spotlight results.
    func application(_ application: NSApplication, continue userActivity: NSUserActivity,
                     restorationHandler: @escaping ([any NSUserActivityRestoring]) -> Void) -> Bool {
        AppleIntegration.continue(userActivity, session: Self.session)
    }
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

/// Development only: POSTERN_DEV_DEMO=<path to a DemoHub snapshot, e.g. apps/ios/Resources/demo.json>
/// opens the app on the built-in demo data instead of a Hub (no sign-in, nothing leaves the Mac).
@MainActor
enum DevDemo {
    static var requested: Bool { ProcessInfo.processInfo.environment["POSTERN_DEV_DEMO"] != nil }

    static func start(_ session: AppSession) {
        guard let path = ProcessInfo.processInfo.environment["POSTERN_DEV_DEMO"],
              let data = FileManager.default.contents(atPath: path), let demo = DemoHub(snapshot: data) else { return }
        Task { await session.startDemo(demo) }
    }
}
#endif

/// Every window but the welcome window belongs to the signed-in account: signing out closes it.
private struct CloseOnSignOut: ViewModifier {
    @Environment(AppSession.self) private var session
    @Environment(\.dismiss) private var dismiss
    @Environment(\.openWindow) private var openWindow

    func body(content: Content) -> some View {
        content.onChange(of: session.phase) { _, phase in
            guard case .signedOut = phase else { return }
            // Settings or a message may be the only window left, so make sure there is a way back in.
            openWindow(id: WindowID.welcome)
            dismiss()
        }
    }
}

extension View {
    fileprivate func closesOnSignOut() -> some View { modifier(CloseOnSignOut()) }
}
