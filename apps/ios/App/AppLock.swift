import LocalAuthentication
import Observation
import PosternKit
import SwiftUI
import UIKit

/// App Lock (this device's `appLock` setting): Face ID, Touch ID or the passcode. The lock and
/// the privacy cover live in windows of their own, one in every scene (iPad windows too), above
/// everything, sheets and alerts included.
@MainActor
@Observable
final class AppLock {
    static let shared = AppLock()
    static let afterKey = "appLockAfter"
    /// The choices for "Lock", in seconds (0: as soon as you leave the app).
    static let afterChoices: [Int] = [0, 60, 300, 900, 3600]
    static let defaultAfter = 60
    /// How long the app may be away before it locks again (this device only).
    private static var grace: TimeInterval {
        TimeInterval(UserDefaults.standard.object(forKey: afterKey) as? Int ?? defaultAfter)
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

    private(set) var enabled = UserDefaults.standard.bool(forKey: "appLock")
    private(set) var locked: Bool
    private(set) var covered = false
    private(set) var problem: String?

    @ObservationIgnored private var covers: [ObjectIdentifier: UIWindow] = [:]
    @ObservationIgnored private var leftAt: Date?
    @ObservationIgnored private var authenticating = false
    /// The unlock prompt on screen, if any.
    @ObservationIgnored private var asking: LAContext?

    private init() {
        locked = UserDefaults.standard.bool(forKey: "appLock")
        let center = NotificationCenter.default
        // The app as a whole, not one window's scene: the main window may be closed.
        let phases: [(Notification.Name, ScenePhase)] = [
            (UIApplication.willResignActiveNotification, .inactive),
            (UIApplication.didEnterBackgroundNotification, .background),
            (UIApplication.didBecomeActiveNotification, .active),
        ]
        for (name, phase) in phases {
            center.addObserver(forName: name, object: nil, queue: .main) { _ in
                MainActor.assumeIsolated { AppLock.shared.phase(phase) }
            }
        }
        // Windows opened or closed while locked get their cover, or take it with them.
        for name in [UIScene.willConnectNotification, UIScene.didDisconnectNotification, UIScene.didActivateNotification] {
            center.addObserver(forName: name, object: nil, queue: .main) { _ in
                MainActor.assumeIsolated { AppLock.shared.show() }
            }
        }
    }

    /// The device setting arrived or changed (also from another device).
    func follow(_ on: Bool, toasts: Toasts? = nil) {
        guard on != enabled else { return }
        set(on)
        locked = on
        if !on { asking?.invalidate() }
        show()
        if on { unlock() }
    }

    private func set(_ on: Bool) {
        enabled = on
        UserDefaults.standard.set(on, forKey: "appLock")
    }

    private func phase(_ phase: ScenePhase) {
        guard enabled else { return }
        switch phase {
        case .background:
            leftAt = leftAt ?? Date()
            covered = true
        case .inactive:
            // The app switcher takes its picture now. Face ID's own prompt is not leaving.
            if !authenticating { covered = true }
        case .active:
            covered = false
            let returned = leftAt != nil
            if let leftAt, Date().timeIntervalSince(leftAt) >= Self.grace { locked = true }
            leftAt = nil
            if locked, returned || problem == nil { show(); unlock() }
        @unknown default:
            break
        }
        show()
    }

    /// Signed out: nothing left to protect.
    func reset() {
        set(false)
        locked = false
        covered = false
        asking?.invalidate()
        show()
    }

    func unlock() {
        guard locked, !authenticating, UIApplication.shared.applicationState != .background else { return }
        let context = LAContext()
        var error: NSError?
        guard context.canEvaluatePolicy(.deviceOwnerAuthentication, error: &error) else {
            if (error as? LAError)?.code == .passcodeNotSet {
                // It could never open again, and it protects nothing.
                reset()
            }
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
                if try await context.evaluatePolicy(.deviceOwnerAuthentication, localizedReason: String(localized: "Unlock Postern")) {
                    locked = false
                    covered = false
                    show()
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
        let ok = (try? await context.evaluatePolicy(.deviceOwnerAuthentication, localizedReason: on ? String(localized: "Turn on App Lock") : String(localized: "Turn off App Lock"))) ?? false
        if ok {
            set(on)
            locked = false
        }
        return ok
    }

    func show() {
        let wanted = enabled && (locked || covered)
        let scenes = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.filter { $0.session.role == .windowApplication }
        let open = Set(scenes.map(ObjectIdentifier.init))
        for (id, cover) in covers where !open.contains(id) {
            cover.isHidden = true
            covers[id] = nil
        }
        for scene in scenes {
            let id = ObjectIdentifier(scene)
            if wanted, covers[id] == nil {
                let w = UIWindow(windowScene: scene)
                w.windowLevel = .alert + 1
                w.rootViewController = UIHostingController(rootView: LockView(lock: self))
                covers[id] = w
            }
            // The keyboard would otherwise stay up over the lock.
            if wanted {
                for w in scene.windows where w !== covers[id] { w.endEditing(true) }
            }
            covers[id]?.isHidden = !wanted
        }
    }
}

private struct LockView: View {
    let lock: AppLock

    var body: some View {
        VStack(spacing: 16) {
            Image("Logo")
                .resizable()
                .frame(width: 84, height: 84)
                .clipShape(RoundedRectangle(cornerRadius: 20, style: .continuous))
                .accessibilityLabel("Postern")
            if lock.locked {
                Text("Postern is locked").font(.title2.bold())
                if let problem = lock.problem { Text(problem).foregroundStyle(.red) }
                Button("Unlock") { lock.unlock() }
                    .buttonStyle(.borderedProminent)
                    .controlSize(.large)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(Color(uiColor: .systemGroupedBackground))
        .accessibilityAddTraits(.isModal)
    }
}
