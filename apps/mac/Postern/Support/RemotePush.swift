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

    /// Registers once notifications are allowed (asked for by SystemIntegration).
    func attach(_ store: MailStore) async {
        self.store = store
        let status = await UNUserNotificationCenter.current().notificationSettings().authorizationStatus
        guard [.authorized, .provisional].contains(status) else { return }
        NSApp.registerForRemoteNotifications()
        await send()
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
