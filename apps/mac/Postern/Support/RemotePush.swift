import AppKit
import os
import PosternKit
import UserNotifications

/// New mail while Postern is quit: this Mac's APNs token goes to the Hub, which pushes through the
/// relay only while the app is not running (while it runs, the engine's connection announces new
/// mail and SystemIntegration posts the notification itself). The App Store build has the push
/// entitlement; other builds fail to register, quietly.
@MainActor
final class RemotePush {
    static let shared = RemotePush()
    nonisolated private static let log = Logger(subsystem: "app.postern", category: "push")

    private var token: String?
    private var sent: (store: ObjectIdentifier, token: String)?
    private weak var store: MailStore?

    /// The session, for this Mac's device key and account key (zero-access).
    weak var session: AppSession?

    /// Registers once notifications are allowed (asked for by SystemIntegration).
    func attach(_ store: MailStore) async {
        self.store = store
        let status = await UNUserNotificationCenter.current().notificationSettings().authorizationStatus
        guard [.authorized, .provisional].contains(status) else { return }
        NSApp.registerForRemoteNotifications()
        await revealSealed()
        await send()
    }

    // MARK: Sealed pushes and wake-ups (zero-access, docs/dev/ZERO-ACCESS.md)

    /// A push that reached the running app: a wake-up from a locked Hub, or new mail.
    func received(push info: [AnyHashable: Any]) {
        guard (info["type"] as? String) == "wake" else { return }
        Task { await wake() }
    }

    /// A locked Hub asks its devices to unlock it. With the account key the engine does it by
    /// itself; without, the user is asked to.
    private func wake() async {
        guard let session else { return }
        if await session.wakeToUnlock() { return }
        session.store?.noteLocked()
        guard !NSApp.isActive else { return }
        let c = UNMutableNotificationContent()
        c.title = String(localized: "Your mail is locked")
        c.body = String(localized: "Open Postern to unlock your mail.")
        c.userInfo = ["kind": "unlock"]
        try? await UNUserNotificationCenter.current().add(UNNotificationRequest(identifier: "unlock", content: c, trigger: nil))
    }

    /// New mail that came while Postern was quit shows "New mail": the preview is sealed to this Mac
    /// and only Postern can open it. Now that it runs, each such notification gets its real preview.
    func revealSealed() async {
        let center = UNUserNotificationCenter.current()
        for n in await center.deliveredNotifications() {
            guard let c = Self.reveal(n.request.content) else { continue }
            // The same identifier replaces the notification in place.
            try? await center.add(UNNotificationRequest(identifier: n.request.identifier, content: c, trigger: nil))
        }
    }

    /// The notification with its sealed preview opened; nil when it has none or it can't be opened.
    /// The keys of the session the app keeps (AppSession uses the standard keychain).
    nonisolated static let keys = ZeroAccessKeys(for: .standard)

    nonisolated static func reveal(_ content: UNNotificationContent) -> UNMutableNotificationContent? {
        guard let sealed = content.userInfo["sealed"] as? String, let opened = keys.openPush(sealed),
              let c = content.mutableCopy() as? UNMutableNotificationContent else { return nil }
        if let t = opened.title, !t.isEmpty { c.title = t }
        c.subtitle = opened.subtitle ?? ""
        c.body = opened.body ?? ""
        var info = content.userInfo
        info["sealed"] = nil
        if let h = opened.messageIdHeader { info["messageIdHeader"] = h }
        if let e = opened.senderEmail { info["senderEmail"] = e }
        c.userInfo = info
        c.sound = nil // it sounded when it came
        return c
    }

    func received(token data: Data) {
        token = data.map { String(format: "%02x", $0) }.joined()
        Task { await send() }
    }

    func failed(_ error: any Error) {
        Self.log.info("no push on this build: \(error.localizedDescription, privacy: .public)")
    }

    private func send() async {
        guard let store, let token else { return }
        let id = ObjectIdentifier(store)
        if let sent, sent.store == id, sent.token == token { return }
        sent = (id, token)
        // A Hub without the relay, or one that is away: tried again on the next start.
        do { try await store.api.registerPush(token: token) } catch {
            sent = nil
            Self.log.info("push registration: \(error.localizedDescription, privacy: .public)")
        }
    }
}
