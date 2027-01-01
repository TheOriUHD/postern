import Observation
import PosternKit
import SwiftUI
import UIKit
import UserNotifications

/// Where a notification points. Thread ids differ between the Hub and this device's own copy of
/// the mail, so the Message-ID header comes first.
struct MailTarget: Equatable, Sendable {
    var threadId: ID?
    var messageIdHeader: String?

    init?(threadId: ID?, messageIdHeader: String?) {
        guard threadId?.isEmpty == false || messageIdHeader?.isEmpty == false else { return nil }
        self.threadId = threadId
        self.messageIdHeader = messageIdHeader
    }

    init?(userInfo: [AnyHashable: Any]) {
        let body = userInfo["body"] as? [String: Any]
        func value(_ key: String) -> String? { userInfo[key] as? String ?? body?[key] as? String }
        var header = value("messageIdHeader")
        // Zero-access: a preview the notification service extension couldn't open holds the Message-ID.
        if header == nil, let sealed = userInfo["sealed"] as? String {
            header = ZeroAccessKeys(for: .standard).openPush(sealed)?.messageIdHeader
        }
        self.init(threadId: value("threadId"), messageIdHeader: header)
    }

    /// This device's thread for it. Mail announced a second ago may take a moment to arrive.
    @MainActor
    func resolve(in store: MailStore, onDevice: Bool) async -> ID? {
        if let header = messageIdHeader {
            for delay in onDevice ? [0, 800, 1500, 2500, 4000] : [0] {
                try? await Task.sleep(for: .milliseconds(delay))
                if let id = try? await store.api.lookupThread(messageIdHeader: header) { return id }
            }
        }
        return onDevice ? nil : threadId
    }
}

/// Notification permission, this device's registration with the Hub, and what was tapped.
@MainActor
@Observable
final class PushCenter {
    static let shared = PushCenter()
    static let category = "mail"

    /// A tapped notification (or a link) waiting for the mail to be on screen.
    var target: MailTarget?
    /// A tapped summary ("12 more new messages"): show the Inbox.
    var openInbox = false
    private(set) var status: UNAuthorizationStatus = .notDetermined

    @ObservationIgnored private var token: String?
    @ObservationIgnored private var sent: (store: ObjectIdentifier, token: String)?
    @ObservationIgnored private weak var store: MailStore?

    var granted: Bool { [.authorized, .provisional, .ephemeral].contains(status) }

    /// iOS allows notifications but not the number on the app icon.
    private(set) var badgesOff = false

    func refreshStatus() async {
        let settings = await UNUserNotificationCenter.current().notificationSettings()
        status = settings.authorizationStatus
        badgesOff = settings.badgeSetting == .disabled
    }

    /// Registers this device when notifications are allowed; asks first only with `prompt`.
    func enable(_ store: MailStore, prompt: Bool) async {
        self.store = store
        await refreshStatus()
        if status == .notDetermined, prompt {
            _ = try? await UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .badge, .sound])
            await refreshStatus()
        }
        guard granted else { return }
        UIApplication.shared.registerForRemoteNotifications()
        await send()
    }

    func disable(_ store: MailStore) async {
        sent = nil
        try? await store.api.unregisterPush()
    }

    func received(token data: Data) {
        token = data.map { String(format: "%02x", $0) }.joined()
        Task { await send() }
    }

    private func send() async {
        guard let store, let token else { return }
        let id = ObjectIdentifier(store)
        if let sent, sent.store == id, sent.token == token { return }
        sent = (id, token)
        // A Hub without push, or one that is away: tried again next time.
        do { try await store.api.registerPush(token: token) } catch { sent = nil }
    }

    /// Signed out: nothing of that account stays on screen.
    func forget() {
        sent = nil
        store = nil
        target = nil
        let center = UNUserNotificationCenter.current()
        center.removeAllDeliveredNotifications()
        center.setBadgeCount(0)
    }

    /// Notifications for mail that is read or gone from the Inbox leave Notification Center.
    func dismissStale(_ store: MailStore, onDevice: Bool) async {
        guard store.loaded, store.connection == .online else { return }
        let center = UNUserNotificationCenter.current()
        // Reached the Hub, so it isn't locked (any more).
        if !store.locked { center.removeDeliveredNotifications(withIdentifiers: ["unlock"]) }
        let all = await center.deliveredNotifications()
        let delivered = all.compactMap { n -> (String, MailTarget, Date)? in
            guard let t = MailTarget(userInfo: n.request.content.userInfo) else { return nil }
            return (n.request.identifier, t, n.date)
        }
        let nothingUnread = store.counts.unread(view: "inbox") == 0
        var stale: [String] = []
        // "12 more new messages" names no conversation: old news once everything is read.
        if nothingUnread {
            stale += all.filter { AppDelegate.isSummary($0.request.content.userInfo) && $0.date.timeIntervalSinceNow < -60 }.map(\.request.identifier)
        }
        for (identifier, target, date) in delivered {
            if nothingUnread {
                // Too new to judge by the count: this device may not have the mail yet.
                if date.timeIntervalSinceNow < -60 { stale.append(identifier) }
                continue
            }
            // A device with its own copy has its own thread ids: found by Message-ID.
            var thread = onDevice ? nil : target.threadId
            if onDevice, let header = target.messageIdHeader { thread = try? await store.api.lookupThread(messageIdHeader: header) }
            guard let thread, let t = try? await store.api.thread(thread).thread else { continue }
            if !t.isUnread || !t.inInbox { stale.append(identifier) }
        }
        if !stale.isEmpty { center.removeDeliveredNotifications(withIdentifiers: stale) }
    }
}

/// Woken by a push while not in front. iOS gives about 30 seconds, and doesn't promise to
/// wake the app at all (not after it was swiped away).
extension PushCenter {
    private func catchUp(_ session: AppSession) async -> MailStore? {
        guard session.saved != nil, !session.isDemo else { return nil }
        if session.store == nil { await session.start() } else { await session.reviveEngine() }
        guard let store = session.store else { return nil }
        store.reconnectIfNeeded()
        await store.pull()
        await SendActivities.reconcile(store.outbox)
        return store
    }

    /// New mail: fetched now, so opening Postern shows it at once.
    func fetch(_ target: MailTarget?, _ session: AppSession) async -> Bool {
        guard let store = await catchUp(session) else { return false }
        await SystemBridge.refreshWidgets(store)
        guard let target, let thread = await target.resolve(in: store, onDevice: session.onDevice),
              let detail = try? await store.api.thread(thread) else { return true }
        for message in detail.messages.filter({ !$0.seen }).suffix(3) {
            _ = try? await store.api.body(messageId: message.id)
        }
        return true
    }

    /// The unread number changed: notifications for mail read elsewhere go away. This device
    /// may take a few seconds to learn of it, so it looks more than once.
    func clearRead(_ session: AppSession) async -> Bool {
        let center = UNUserNotificationCenter.current()
        guard let store = await catchUp(session) else { return false }
        for wait in [0, 4, 6, 8] {
            try? await Task.sleep(for: .seconds(wait))
            await store.pull()
            await store.refreshCounts()
            await dismissStale(store, onDevice: session.onDevice)
            if await center.deliveredNotifications().isEmpty { break }
        }
        await SystemBridge.refreshWidgets(store)
        return true
    }
}

final class AppDelegate: NSObject, UIApplicationDelegate, @preconcurrency UNUserNotificationCenterDelegate {
    func application(_ application: UIApplication, didFinishLaunchingWithOptions launchOptions: [UIApplication.LaunchOptionsKey: Any]? = nil) -> Bool {
        WatchLink.shared.activate()
        // Follows the app and its windows from the start, also when only a second window comes back.
        _ = AppLock.shared
        let center = UNUserNotificationCenter.current()
        center.delegate = self
        // The actions change mail without opening the app, so they ask for Face ID, Touch ID or
        // the passcode first, like App Lock would: a locked phone in someone else's hand can't
        // archive or read-mark anything.
        // Reply too: it sends without opening the app, the way the Mac's inline reply does.
        center.setNotificationCategories([
            UNNotificationCategory(identifier: PushCenter.category, actions: [
                UNNotificationAction(identifier: "archive", title: String(localized: "Archive"), options: [.authenticationRequired]),
                UNNotificationAction(identifier: "markRead", title: String(localized: "Mark as Read"), options: [.authenticationRequired]),
                UNTextInputNotificationAction(identifier: "reply", title: String(localized: "Reply"), options: [.authenticationRequired],
                                              textInputButtonTitle: String(localized: "Send"), textInputPlaceholder: String(localized: "Reply")),
            ], intentIdentifiers: []),
        ])
        return true
    }

    func application(_ application: UIApplication, didRegisterForRemoteNotificationsWithDeviceToken deviceToken: Data) {
        PushCenter.shared.received(token: deviceToken)
    }

    /// Zero-access: a Hub that restarted keeps the mail locked and wakes its devices. With the
    /// account key the engine unlocks it now; without, the user is asked to open Postern.
    func application(_ application: UIApplication, didReceiveRemoteNotification userInfo: [AnyHashable: Any]) async -> UIBackgroundFetchResult {
        let session = Shared.session
        await SendActivities.sweep()
        switch userInfo["type"] as? String {
        case "mail":
            // In front, the list brings new mail in by itself.
            guard application.applicationState != .active else { return .noData }
            let target = MailTarget(userInfo: userInfo)
            return await PushCenter.shared.fetch(target, session) ? .newData : .noData
        case "badge":
            guard application.applicationState != .active else { return .noData }
            return await PushCenter.shared.clearRead(session) ? .newData : .noData
        case "wake":
            break
        default:
            return .noData
        }
        guard session.saved != nil, !session.isDemo else { return .noData }
        if await session.wakeToUnlock() { return .newData }
        let c = UNMutableNotificationContent()
        c.title = String(localized: "Your mail is locked")
        c.body = String(localized: "Open Postern to unlock your mail.")
        try? await UNUserNotificationCenter.current().add(UNNotificationRequest(identifier: "unlock", content: c, trigger: nil))
        return .noData
    }

    // The completion-handler forms, answered on the main thread: UIKit takes a new snapshot of
    // the app there and aborts when the async forms return from elsewhere.

    // While the app is open the list shows new mail by itself.
    func userNotificationCenter(_ center: UNUserNotificationCenter, willPresent notification: UNNotification,
                                withCompletionHandler done: @escaping (UNNotificationPresentationOptions) -> Void) {
        done([])
    }

    func userNotificationCenter(_ center: UNUserNotificationCenter, didReceive response: UNNotificationResponse,
                                withCompletionHandler done: @escaping () -> Void) {
        let action = response.actionIdentifier
        let id = response.notification.request.identifier
        let info = response.notification.request.content.userInfo
        let text = (response as? UNTextInputNotificationResponse)?.userText
        guard let target = MailTarget(userInfo: info) else {
            // A summary of more new mail ("12 more new messages"): the Inbox.
            if action == UNNotificationDefaultActionIdentifier, Self.isSummary(info) { PushCenter.shared.openInbox = true }
            return done()
        }
        Task {
            await handle(action, target, notification: id, text: text)
            done()
        }
    }

    static func isSummary(_ info: [AnyHashable: Any]) -> Bool {
        let body = info["body"] as? [String: Any]
        let count = (info["count"] ?? body?["count"]).flatMap { ($0 as? NSNumber)?.intValue ?? Int("\($0)") } ?? 0
        return count > 0
    }

    private func handle(_ action: String, _ target: MailTarget, notification: String, text: String?) async {
        if action == UNNotificationDefaultActionIdentifier {
            PushCenter.shared.target = target
            return
        }
        guard ["archive", "markRead", "reply"].contains(action) else { return }
        // Done without opening the app.
        let session = Shared.session
        await session.start()
        guard let store = session.store, let id = await target.resolve(in: store, onDevice: session.onDevice) else {
            if action == "reply" { await notifyFailure(String(localized: "That message isn’t on this device yet.")) }
            return
        }
        if action == "reply" {
            guard let text, !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return }
            await quickReply(store: store, threadId: id, header: target.messageIdHeader, text: text, owner: session)
        } else {
            _ = try? await store.run([action == "archive" ? .archive(threadIds: [id]) : .markRead(threadIds: [id], read: true)])
        }
        UNUserNotificationCenter.current().removeDeliveredNotifications(withIdentifiers: [notification])
    }

    /// Answers the message the notification was about (else the newest one) with plain text,
    /// as a normal reply: quote, signature and the account's undo-send delay included.
    private func quickReply(store: MailStore, threadId: ID, header: String?, text: String, owner session: AppSession) async {
        let detail = try? await store.api.thread(threadId)
        let messages = (detail?.messages ?? []).filter { !$0.isDraft }
        func bare(_ h: String?) -> String? { h?.trimmingCharacters(in: CharacterSet(charactersIn: "<> ")) }
        guard let target = messages.last(where: { header != nil && bare($0.messageIdHeader) == bare(header) }) ?? messages.last else {
            await notifyFailure(String(localized: "That message isn’t on this device yet."))
            return
        }
        let m = ComposeModel(store: store, request: ComposeRequest(kind: .reply(mode: .reply, messageId: target.id, threadId: threadId)), owner: session.draftOwner(store))
        await m.load()
        if case .unopened(let e) = m.phase {
            await notifyFailure(e)
            return
        }
        m.editor.setHTML(MailtoLink.textToHTML(text))
        // Nil with `.done`: the Hub had it already.
        if await m.send() == nil, m.phase != .done {
            if case .failed(let e) = m.phase { await notifyFailure(e) } else { await notifyFailure(String(localized: "It is in your drafts.")) }
        } else {
            _ = try? await store.run([.markRead(threadIds: [threadId], read: true)])
        }
    }

    private func notifyFailure(_ body: String) async {
        let c = UNMutableNotificationContent()
        c.title = String(localized: "Couldn’t send your reply")
        c.body = body
        try? await UNUserNotificationCenter.current().add(UNNotificationRequest(identifier: UUID().uuidString, content: c, trigger: nil))
    }
}
