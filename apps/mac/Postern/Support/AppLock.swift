import AppKit
import LocalAuthentication
import Observation
import PosternKit
import Quartz
import SwiftUI

/// App Lock (this device's `appLock` setting, as on iPhone and iPad): Touch ID or the Mac's
/// password before Postern shows mail. Every Postern window shows the lock instead of its
/// content while locked; the menu bar extra hides its subjects.
///
/// It locks when Postern has been in the background longer than the chosen time
/// (`appLockAfter`, seconds, this Mac only), at once when the screen locks or the Mac sleeps,
/// and with Postern ▸ Lock Postern.
@MainActor
@Observable
final class AppLock {
    static let shared = AppLock()

    static let enabledKey = "appLock"
    static let afterKey = "appLockAfter"
    /// The choices for "Lock after", in seconds (0: as soon as you switch away).
    static let afterChoices: [Int] = [0, 60, 300, 900, 3600]
    static let defaultAfter = 60

    private(set) var enabled = UserDefaults.standard.bool(forKey: AppLock.enabledKey)
    private(set) var locked: Bool
    private(set) var problem: String?
    /// Touch ID, or the password only (no sensor, or a closed lid without a Magic Keyboard).
    private(set) var biometry: LABiometryType = .none

    @ObservationIgnored private var leftAt: Date?
    @ObservationIgnored private var authenticating = false
    @ObservationIgnored private var asking: LAContext?
    @ObservationIgnored private var started = false
    @ObservationIgnored private var keyMonitor: Any?
    /// Sheets and panels hidden while locked, to show again after.
    @ObservationIgnored private var hidden: [NSWindow] = []

    private init() {
        locked = UserDefaults.standard.bool(forKey: AppLock.enabledKey)
        refreshBiometry()
    }

    private func setLocked(_ on: Bool) {
        guard on != locked || (on && keyMonitor == nil) else { return }
        locked = on
        if on {
            // Sheets (message source, pickers) and Quick Look sit outside the covered content.
            for w in NSApp.windows where w.isVisible && w.alphaValue > 0 && (w.sheetParent != nil || w is QLPreviewPanel) {
                w.alphaValue = 0
                w.ignoresMouseEvents = true
                hidden.append(w)
            }
            // Nothing typed reaches the hidden windows; Return unlocks. ⌘Q, ⌘H, ⌘M, ⌘W and ⌘`
            // still work.
            keyMonitor = keyMonitor ?? NSEvent.addLocalMonitorForEvents(matching: .keyDown) { e in
                let flags = e.modifierFlags.intersection(.deviceIndependentFlagsMask)
                if flags.contains(.command), ["q", "h", "m", "w", "`"].contains(e.charactersIgnoringModifiers?.lowercased() ?? "") { return e }
                let unlockKey = e.keyCode == 36 || e.keyCode == 76
                let swallow = MainActor.assumeIsolated {
                    guard AppLock.shared.enabled, AppLock.shared.locked else { return false }
                    if unlockKey { AppLock.shared.unlock() }
                    return true
                }
                return swallow ? nil : e
            }
        } else {
            for w in hidden {
                w.alphaValue = 1
                w.ignoresMouseEvents = false
            }
            hidden = []
            if let keyMonitor { NSEvent.removeMonitor(keyMonitor) }
            keyMonitor = nil
        }
    }

    static var after: Int {
        get { UserDefaults.standard.object(forKey: afterKey) as? Int ?? defaultAfter }
        set { UserDefaults.standard.set(newValue, forKey: afterKey) }
    }

    /// Watches the app and the Mac (called once by the app delegate).
    func start() {
        guard !started else { return }
        started = true
        let nc = NotificationCenter.default
        nc.addObserver(forName: NSApplication.didResignActiveNotification, object: nil, queue: .main) { _ in
            MainActor.assumeIsolated { AppLock.shared.wentAway() }
        }
        nc.addObserver(forName: NSApplication.didBecomeActiveNotification, object: nil, queue: .main) { _ in
            MainActor.assumeIsolated { AppLock.shared.cameBack() }
        }
        let ws = NSWorkspace.shared.notificationCenter
        for name in [NSWorkspace.screensDidSleepNotification, NSWorkspace.willSleepNotification, NSWorkspace.sessionDidResignActiveNotification] {
            ws.addObserver(forName: name, object: nil, queue: .main) { _ in
                MainActor.assumeIsolated { AppLock.shared.lockNow() }
            }
        }
        DistributedNotificationCenter.default().addObserver(forName: .init("com.apple.screenIsLocked"), object: nil, queue: .main) { _ in
            MainActor.assumeIsolated { AppLock.shared.lockNow() }
        }
        if locked {
            setLocked(true)
            if NSApp.isActive { unlock() }
        }
    }

    /// The device setting arrived or changed (also from another device, or Settings).
    func follow(_ on: Bool) {
        guard on != enabled else { return }
        set(on)
        if !on {
            setLocked(false)
            asking?.invalidate()
        }
    }

    private func set(_ on: Bool) {
        enabled = on
        UserDefaults.standard.set(on, forKey: Self.enabledKey)
    }

    private func wentAway() {
        guard enabled, !authenticating else { return }
        leftAt = leftAt ?? Date()
        if Self.after == 0 { setLocked(true) }
    }

    private func cameBack() {
        guard enabled else { return }
        // Back from Touch ID's own dialog is not coming back: a cancelled prompt stays cancelled.
        guard let leftAt else { return }
        if Date().timeIntervalSince(leftAt) >= TimeInterval(Self.after) { setLocked(true) }
        self.leftAt = nil
        if locked { unlock() }
    }

    /// Postern ▸ Lock Postern, the screen locking, the Mac going to sleep.
    func lockNow() {
        guard enabled else { return }
        setLocked(true)
        problem = nil
    }

    /// Signed out: nothing left to protect.
    func reset() {
        set(false)
        setLocked(false)
        leftAt = nil
        asking?.invalidate()
    }

    func refreshBiometry() {
        let c = LAContext()
        var error: NSError?
        _ = c.canEvaluatePolicy(.deviceOwnerAuthentication, error: &error)
        biometry = c.biometryType
    }

    func unlock() {
        guard locked, !authenticating else { return }
        let context = LAContext()
        var error: NSError?
        guard context.canEvaluatePolicy(.deviceOwnerAuthentication, error: &error) else {
            // No way to prove who is there (no password can't happen on a Mac): open up rather
            // than lock the user out of their own mail.
            setLocked(false)
            return
        }
        authenticating = true
        asking = context
        problem = nil
        Task {
            defer {
                authenticating = false
                asking = nil
            }
            do {
                if try await context.evaluatePolicy(.deviceOwnerAuthentication, localizedReason: String(localized: "unlock Postern")) {
                    setLocked(false)
                    leftAt = nil
                }
            } catch let e as LAError where [.userCancel, .systemCancel, .appCancel].contains(e.code) {
            } catch {
                problem = String(localized: "That didn’t work. Try again.")
            }
        }
    }

    /// Turning the lock on or off asks who is there first.
    func change(to on: Bool) async -> Bool {
        let context = LAContext()
        var error: NSError?
        guard context.canEvaluatePolicy(.deviceOwnerAuthentication, error: &error) else { return false }
        authenticating = true
        defer { authenticating = false }
        let reason = on ? String(localized: "turn on App Lock") : String(localized: "turn off App Lock")
        let ok = (try? await context.evaluatePolicy(.deviceOwnerAuthentication, localizedReason: reason)) ?? false
        if ok {
            set(on)
            setLocked(false)
        }
        return ok
    }

    static func afterTitle(_ seconds: Int) -> String {
        switch seconds {
        case 0: String(localized: "Immediately")
        case 60: String(localized: "After 1 minute")
        case 300: String(localized: "After 5 minutes")
        case 900: String(localized: "After 15 minutes")
        default: String(localized: "After 1 hour")
        }
    }
}

/// Shows the lock instead of a window's content while Postern is locked. The content stays
/// alive underneath (a draft being written keeps its text) but is hidden, unreachable by
/// VoiceOver, and takes no clicks or keys.
struct AppLockCover: ViewModifier {
    @State private var lock = AppLock.shared

    func body(content: Content) -> some View {
        let shut = lock.enabled && lock.locked
        content
            .opacity(shut ? 0 : 1)
            .disabled(shut)
            .accessibilityHidden(shut)
            .overlay {
                if shut { AppLockView(lock: lock) }
            }
    }
}

extension View {
    func appLockCover() -> some View { modifier(AppLockCover()) }
}

private struct AppLockView: View {
    let lock: AppLock

    var body: some View {
        VStack(spacing: 14) {
            Image(nsImage: NSApp.applicationIconImage)
                .resizable()
                .frame(width: 84, height: 84)
                .accessibilityHidden(true)
            Text("Postern is locked").font(.title2.bold())
            if let problem = lock.problem {
                Text(problem).foregroundStyle(.red)
            }
            Button {
                lock.unlock()
            } label: {
                Label(lock.biometry == .touchID ? String(localized: "Unlock with Touch ID") : String(localized: "Unlock"),
                      systemImage: lock.biometry == .touchID ? "touchid" : "lock.open")
            }
            .buttonStyle(.borderedProminent)
            .controlSize(.large)
            .keyboardShortcut(.defaultAction)
            .accessibilityIdentifier("appLock.unlock")
        }
        .padding(30)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(.background)
        .accessibilityElement(children: .contain)
        .accessibilityAddTraits(.isModal)
    }
}
