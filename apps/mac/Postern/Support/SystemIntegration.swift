import AppKit
import Carbon.HIToolbox
import Observation
import os
import PosternKit
import PosternShared
import SwiftUI
import UserNotifications

/// Postern's place in macOS outside its windows: new-mail notifications with Archive, Mark as
/// Read and Reply; the Dock badge; mailto: links; the menu bar extra's data; the quick-compose
/// hot key; sign-in requests from other devices. One per app, started by the app delegate.
///
/// What to announce is decided by the Hub (notify mode, VIPs, quiet hours, the mailbox's own
/// setting, rules, muted and screened conversations: hub/internal/mail/notify.go); this Mac only
/// decides how, as the web and desktop apps do (apps/web/src/lib/notifyRules.ts): a system
/// notification when no Postern window is in front and "Notifications on this Mac" is on, else a
/// notice inside the window.
@MainActor
@Observable
final class SystemIntegration: NSObject {
    static let shared = SystemIntegration()

    /// The newest unread conversations in the Inbox (menu bar extra).
    private(set) var recent: [ThreadSummary] = []
    /// Unread conversations in the Inbox.
    private(set) var inboxUnread = 0

    @ObservationIgnored private var session: AppSession?
    @ObservationIgnored private var hookedStore: ObjectIdentifier?
    @ObservationIgnored private var pendingMailto: [MailtoLink] = []
    @ObservationIgnored private var pendingLinks: [PosternLink] = []
    @ObservationIgnored private var pendingThread: (id: ID?, header: String?)?
    @ObservationIgnored private var shownAt: [String: Date] = [:]
    @ObservationIgnored private var recentTask: Task<Void, Never>?
    @ObservationIgnored private var asked = false
    nonisolated private static let log = Logger(subsystem: "app.postern", category: "system")

    static let mailCategory = "mail"
    static let pairingCategory = "pairing"
    static let conversationActivity = "app.postern.conversation"

    enum Action {
        static let archive = "archive"
        static let read = "read"
        static let reply = "reply"
    }

    // MARK: Start

    func start(session: AppSession) {
        self.session = session
        let center = UNUserNotificationCenter.current()
        center.delegate = self
        center.setNotificationCategories([
            UNNotificationCategory(identifier: Self.mailCategory, actions: [
                UNNotificationAction(identifier: Action.archive, title: String(localized: "Archive"), options: []),
                UNNotificationAction(identifier: Action.read, title: String(localized: "Mark as Read"), options: []),
                UNTextInputNotificationAction(identifier: Action.reply, title: String(localized: "Reply"), options: [],
                                              textInputButtonTitle: String(localized: "Send"), textInputPlaceholder: String(localized: "Reply")),
            ], intentIdentifiers: [], options: []),
            UNNotificationCategory(identifier: Self.pairingCategory, actions: [], intentIdentifiers: [], options: []),
        ])
        NotificationCenter.default.addObserver(forName: SettingsStore.deviceSettingsChanged, object: nil, queue: .main) { note in
            let device = note.object as? SettingsDevice
            MainActor.assumeIsolated {
                if let device { SystemIntegration.shared.session?.store?.noteDeviceSettings(device) }
            }
        }
        NotificationCenter.default.addObserver(forName: UserDefaults.didChangeNotification, object: nil, queue: .main) { _ in
            MainActor.assumeIsolated { SystemIntegration.shared.settingsChanged() }
        }
        QuickComposeHotKey.shared.apply()
        track()
    }

    /// Re-runs `update` whenever the session, its store or the unread count changes.
    private func track() {
        withObservationTracking {
            update()
        } onChange: {
            Task { @MainActor in SystemIntegration.shared.track() }
        }
    }

    private func update() {
        guard let session else { return }
        let store = session.phase == .ready ? session.store : nil
        guard let store else {
            if hookedStore != nil {
                AppleIntegration.detach(signedOut: { if case .signedOut = session.phase { true } else { false } }())
            }
            if case .signedOut = session.phase { AppLock.shared.reset() }
            hookedStore = nil
            inboxUnread = 0
            recent = []
            applyBadge()
            return
        }
        if hookedStore != ObjectIdentifier(store) {
            hookedStore = ObjectIdentifier(store)
            store.onNotification = { [weak self] n in self?.announce(n) }
            store.onPairingRequest = { r in PairingCenter.shared.add(r) }
            store.onPairingOpen = { PairingCenter.shared.keep($0) }
            askForPermission(then: store)
            AppleIntegration.attach(store, session: session)
            flushPending()
        }
        // App Lock is this device's setting on the Hub: turned on here, in Settings, or elsewhere.
        if store.deviceSettingsLoaded, !session.isDemo { AppLock.shared.follow(store.deviceSettings.appLock) }
        applyTheme(store.settings.theme)
        inboxUnread = store.counts.unread(view: "inbox")
        if inboxUnread == 0 { clearReadNotifications() }
        // Reached the Hub and not locked: "Your mail is locked" is over.
        if store.connection == .online, !store.locked { UNUserNotificationCenter.current().removeDeliveredNotifications(withIdentifiers: ["unlock"]) }
        applyBadge()
        refreshRecent()
    }

    private func settingsChanged() {
        applyBadge()
        refreshRecent()
        QuickComposeHotKey.shared.apply()
    }

    /// Asks once per launch, then registers for pushes while Postern is quit (every new store:
    /// a sign-in is a new device on the Hub).
    private func askForPermission(then store: MailStore) {
        #if DEBUG
        // UI tests: the system's permission alert would sit over the window they drive.
        if ProcessInfo.processInfo.environment["POSTERN_DEV_NO_NOTIFICATION_PROMPT"] != nil { return }
        #endif
        let ask = !asked
        asked = true
        Task {
            if ask {
                do {
                    _ = try await UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .sound, .badge])
                } catch {
                    Self.log.info("notification permission: \(error.localizedDescription, privacy: .public)")
                }
            }
            await RemotePush.shared.attach(store)
        }
    }

    /// Nothing unread in the Inbox: new-mail notifications left in Notification Center (pushes
    /// from while Postern was quit, too) are old news. A minute's grace for mail this Mac may not
    /// have yet.
    private func clearReadNotifications() {
        Task {
            let center = UNUserNotificationCenter.current()
            let stale = await center.deliveredNotifications()
                // New mail, and the summary of more of it ("12 more new messages").
                .filter { ($0.request.content.categoryIdentifier == Self.mailCategory || Self.isSummary($0.request.content.userInfo)) && $0.date.timeIntervalSinceNow < -60 }
                .map(\.request.identifier)
            if !stale.isEmpty { center.removeDeliveredNotifications(withIdentifiers: stale) }
        }
    }

    private nonisolated static func isSummary(_ info: [AnyHashable: Any]) -> Bool {
        let count = info["count"] ?? (info["body"] as? [String: Any])?["count"]
        return (count.flatMap { ($0 as? NSNumber)?.intValue ?? Int("\($0)") } ?? 0) > 0
    }

    // MARK: Theme

    /// The account's theme (Settings ▸ Appearance, the palette): light, dark, or the Mac's own.
    private func applyTheme(_ theme: String) {
        #if DEBUG
        if ProcessInfo.processInfo.environment["POSTERN_DEV_APPEARANCE"] != nil { return }
        #endif
        let want: NSAppearance? = switch theme {
        case "dark": NSAppearance(named: .darkAqua)
        case "light": NSAppearance(named: .aqua)
        default: nil
        }
        if NSApp.appearance?.name != want?.name { NSApp.appearance = want }
    }

    // MARK: Dock badge

    /// "dockBadge": "inbox" (unread conversations in the Inbox, the default) or "off".
    static let dockBadgeKey = "dockBadge"

    private func applyBadge() {
        let mode = UserDefaults.standard.string(forKey: Self.dockBadgeKey) ?? "inbox"
        let n = mode == "off" ? 0 : inboxUnread
        let label = n > 0 ? (n > 9999 ? "9999+" : "\(n)") : nil
        if NSApp.dockTile.badgeLabel != label { NSApp.dockTile.badgeLabel = label }
    }

    // MARK: Menu bar extra

    static let menuBarKey = "menuBarExtra"

    /// Reads the newest unread Inbox conversations, once the unread count settles (only while the
    /// menu bar extra is shown).
    private func refreshRecent() {
        guard UserDefaults.standard.bool(forKey: Self.menuBarKey), let store = session?.store, session?.phase == .ready else {
            if !recent.isEmpty { recent = [] }
            return
        }
        recentTask?.cancel()
        recentTask = Task { [weak self] in
            try? await Task.sleep(for: .milliseconds(400))
            guard !Task.isCancelled else { return }
            guard let page = try? await store.api.threads(ThreadQuery(view: "inbox"), limit: 30) else { return }
            self?.recent = Array(page.threads.filter(\.isUnread).prefix(6))
        }
    }

    // MARK: New mail

    /// One notice per mail, never twice within 30 s (a reconnect may announce it again).
    private func announce(_ n: MailNotification) {
        guard let store = session?.store else { return }
        let now = Date()
        if let at = shownAt[n.id], now.timeIntervalSince(at) < 30 { return }
        shownAt[n.id] = now
        shownAt = shownAt.filter { now.timeIntervalSince($0.value) < 120 }

        let device = store.deviceSettings
        let inFront = NSApp.isActive && NSApp.keyWindow?.isVisible == true
        let canOpen = n.threadId != nil || n.messageIdHeader != nil
        if !inFront, device.notifications {
            post(n, store: store, sound: device.sound)
        } else if ["mail", "followup", "snooze"].contains(n.kind) {
            // In front: a banner at the top of the window, as on iPhone. Not for the
            // conversation that is open: it shows the new message by itself.
            if let id = n.threadId, inFront, WindowModel.active?.selection == [id] { return }
            var open: (@MainActor () -> Void)?
            if canOpen {
                open = { [weak self] in self?.open(threadId: n.threadId, messageIdHeader: n.messageIdHeader) }
            }
            MailBanners.shared.show(MailBanners.banner(for: n, store: store, open: open))
        } else {
            // A failed send and other notes: the status note at the bottom.
            ToastCenter.shared.show(n.body.isEmpty ? n.title : "\(n.title) — \(n.body)")
        }
    }

    private func post(_ n: MailNotification, store: MailStore, sound: Bool) {
        let c = UNMutableNotificationContent()
        c.title = n.title
        c.body = n.body
        // Second line: which mailbox it arrived in, when there are several.
        if store.mailboxes.count > 1, let mb = n.mailboxId.flatMap({ store.mailbox($0) }) { c.subtitle = mb.email }
        // The mailbox's own sound (bundled chime/bell/ping), the system's, or none; this Mac's
        // Sound switch silences them all.
        switch sound ? n.soundFile : nil {
        case nil: c.sound = nil
        case "default"?: c.sound = .default
        case let file?: c.sound = UNNotificationSound(named: UNNotificationSoundName(file))
        }
        // Grouped by conversation; each message keeps its own notification.
        if let t = n.threadId { c.threadIdentifier = t }
        // Focus filters ("Mailboxes"): the system matches this against the chosen mailboxes.
        if let mb = n.mailboxId { c.filterCriteria = mb }
        var info: [String: String] = ["kind": n.kind]
        if (n.count ?? 0) > 0 { info["summary"] = "1" }
        if let t = n.threadId { info["threadId"] = t }
        if let m = n.messageId { info["messageId"] = m }
        if let h = n.messageIdHeader { info["messageIdHeader"] = h }
        c.userInfo = info
        if n.kind == "mail", n.threadId != nil || n.messageIdHeader != nil { c.categoryIdentifier = Self.mailCategory }
        // Per message (a newer one never replaces an older one of the same conversation); the
        // Message-ID also matches the relay's push for the same mail. Summaries replace each other.
        let identifier = (n.count ?? 0) > 0 ? NotificationSound.summaryIdentifier : (n.messageIdHeader ?? n.notificationIdentifier)
        let request = UNNotificationRequest(identifier: identifier, content: c, trigger: nil)
        UNUserNotificationCenter.current().add(request) { error in
            if let error { Self.log.error("notification: \(error.localizedDescription, privacy: .public)") }
        }
    }

    /// A sign-in request while Postern is in the background: a notification that brings the
    /// approval window to the front.
    func announcePairing(_ r: DevicesPairingRequest) {
        guard !NSApp.isActive else { return }
        let c = UNMutableNotificationContent()
        c.title = String(localized: "Sign in on \(r.deviceName)?")
        c.body = String(localized: "A device is using a code from “Connect a Device”. Approve it in Postern.")
        c.sound = .default
        c.categoryIdentifier = Self.pairingCategory
        c.userInfo = ["kind": "pairing"]
        UNUserNotificationCenter.current().add(UNNotificationRequest(identifier: "pairing-\(r.claimId)", content: c, trigger: nil))
        NSApp.requestUserAttention(.criticalRequest)
    }

    // MARK: Opening a conversation

    /// Brings Postern to the front with the conversation open (finding this device's own thread
    /// by its Message-ID first).
    func open(threadId: ID?, messageIdHeader: String?) {
        NSApp.activate()
        guard let store = session?.store else {
            pendingThread = (threadId, messageIdHeader)
            return
        }
        Task {
            guard let id = await store.resolveThread(threadId: threadId, messageIdHeader: messageIdHeader) else {
                ToastCenter.shared.show(String(localized: "That message isn't on this Mac yet. Try again in a moment."))
                return
            }
            show(thread: id)
        }
    }

    private func show(thread id: ID) {
        if let model = WindowModel.active, let window = Self.mailWindow() {
            window.makeKeyAndOrderFront(nil)
            model.openThread(id)
        } else {
            pendingThreadId = id
            ComposeRouter.shared.openWindow?(id: WindowID.main)
        }
    }

    /// A conversation waiting for a mail window to open (taken by the first one that appears).
    @ObservationIgnored private var pendingThreadId: ID?

    func takePendingThread() -> ID? {
        defer { pendingThreadId = nil }
        return pendingThreadId
    }

    static func mailWindow() -> NSWindow? {
        NSApp.orderedWindows.first { $0.tabbingIdentifier == "postern.mail" && $0.isVisible }
            ?? NSApp.windows.first { $0.tabbingIdentifier == "postern.mail" }
    }

    /// Shows a mail window (the menu bar extra's "Open Postern").
    func showMailWindow() {
        NSApp.activate()
        if let w = Self.mailWindow() {
            if w.isMiniaturized { w.deminiaturize(nil) }
            w.makeKeyAndOrderFront(nil)
        } else {
            ComposeRouter.shared.openWindow?(id: WindowID.main)
        }
    }

    // MARK: mailto:

    /// A mailto: link from another app or the browser: a new message, as soon as mail is ready.
    func handle(url: URL) {
        if url.scheme?.lowercased() == "mailto", let link = MailtoLink.parse(url.absoluteString) {
            pendingMailto.append(link)
            flushPending()
        } else if let link = PosternLink(url: url) {
            pendingLinks.append(link)
            flushPending()
        }
    }

    private func flushPending() {
        guard session?.phase == .ready, session?.store != nil else { return }
        if ComposeRouter.shared.openWindow == nil {
            // No window has handed over its openWindow action yet: try again once one has.
            Task {
                try? await Task.sleep(for: .milliseconds(500))
                self.flushPending()
            }
            return
        }
        NSApp.activate()
        let links = pendingMailto
        pendingMailto = []
        for l in links { ComposeRouter.shared.open(.init(kind: .mailto(l))) }
        let posternLinks = pendingLinks
        pendingLinks = []
        for l in posternLinks { AppleIntegration.open(l) }
        if let p = pendingThread {
            pendingThread = nil
            open(threadId: p.id, messageIdHeader: p.header)
        }
    }

    // MARK: Notification actions

    fileprivate func handle(action: String, info: [String: String], text: String?) async {
        if info["kind"] == "pairing" {
            NSApp.activate()
            PairingCenter.shared.present()
            return
        }
        if info["kind"] == "unlock" {
            showMailWindow()
            session?.store?.unlockPromptHidden = false
            return
        }
        var header = info["messageIdHeader"]
        // A push from while Postern was quit, still sealed: its Message-ID is inside.
        if header == nil, let sealed = info["sealed"] { header = session?.openSealedPush(sealed)?.messageIdHeader }
        let threadId = info["threadId"]
        // A push from while Postern was quit started it just now: mail is still loading.
        if action != UNNotificationDefaultActionIdentifier { await waitUntilReady() }
        switch action {
        case UNNotificationDefaultActionIdentifier where info["summary"] == "1" || (threadId == nil && header == nil && info["kind"] == "mail"):
            // "12 more new messages": the Inbox.
            showMailWindow()
            WindowModel.active?.go(to: .inbox)
        case UNNotificationDefaultActionIdentifier:
            open(threadId: threadId, messageIdHeader: header)
        case Action.archive, Action.read:
            guard let store = session?.store, let id = await store.resolveThread(threadId: threadId, messageIdHeader: header) else { return }
            let cmd: MailCommand = action == Action.archive ? .archive(threadIds: [id]) : .markRead(threadIds: [id], read: true)
            do {
                try await store.perform([cmd])
            } catch {
                await notifyFailure(String(localized: "Couldn't change the conversation"), error.localizedDescription)
            }
        case Action.reply:
            guard let text, !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return }
            await quickReply(threadId: threadId, header: header, text: text)
        default:
            break
        }
    }

    private func waitUntilReady() async {
        for _ in 0..<120 where !(session?.phase == .ready && session?.store != nil) {
            try? await Task.sleep(for: .milliseconds(250))
        }
    }

    private func quickReply(threadId: ID?, header: String?, text: String) async {
        guard let store = session?.store, let id = await store.resolveThread(threadId: threadId, messageIdHeader: header) else {
            await notifyFailure(String(localized: "Couldn't send your reply"), String(localized: "That message isn't on this Mac yet."))
            return
        }
        // Answer the message the notification was about, else the newest one from someone else.
        let detail = try? await store.api.thread(id)
        let messages = (detail?.messages ?? []).filter { !$0.isDraft }
        let target = messages.last { header != nil && $0.messageIdHeader.trimmingCharacters(in: CharacterSet(charactersIn: "<>")) == header?.trimmingCharacters(in: CharacterSet(charactersIn: "<>")) }
            ?? messages.last
        guard let target else {
            await notifyFailure(String(localized: "Couldn't send your reply"), String(localized: "That message isn't on this Mac yet."))
            return
        }
        let (item, error) = await ComposeModel.quickReply(store: store, messageId: target.id, threadId: id, text: text)
        if item == nil {
            await notifyFailure(String(localized: "Couldn't send your reply"), error ?? String(localized: "It is in your drafts."))
        } else {
            _ = try? await store.perform([.markRead(threadIds: [id], read: true)])
        }
    }

    private func notifyFailure(_ title: String, _ body: String) async {
        if NSApp.isActive {
            ToastCenter.shared.show("\(title): \(body)")
            return
        }
        let c = UNMutableNotificationContent()
        c.title = title
        c.body = body
        try? await UNUserNotificationCenter.current().add(UNNotificationRequest(identifier: UUID().uuidString, content: c, trigger: nil))
    }
}

extension SystemIntegration: UNUserNotificationCenterDelegate {
    nonisolated func userNotificationCenter(_ center: UNUserNotificationCenter, willPresent notification: UNNotification) async -> UNNotificationPresentationOptions {
        // A sealed push (zero-access) while Postern runs: shown with its preview opened instead.
        let request = notification.request
        // This Mac's Sound setting (a push from the relay always asks for the default sound).
        let sound = await MainActor.run { self.session?.store?.deviceSettings.sound ?? true }
        if let c = RemotePush.reveal(request.content) {
            c.sound = sound ? .default : nil
            try? await center.add(UNNotificationRequest(identifier: request.identifier, content: c, trigger: nil))
            return []
        }
        // Only posted while Postern is not in front; a late one still shows.
        return sound ? [.banner, .list, .sound] : [.banner, .list]
    }

    nonisolated func userNotificationCenter(_ center: UNUserNotificationCenter, didReceive response: UNNotificationResponse) async {
        let action = response.actionIdentifier
        let raw = response.notification.request.content.userInfo
        var info: [String: String] = [:]
        for (k, v) in raw { if let k = k as? String, let v = v as? String { info[k] = v } }
        let text = (response as? UNTextInputNotificationResponse)?.userText
        await SystemIntegration.shared.handle(action: action, info: info, text: text)
    }
}

extension WindowModel {
    /// Shows a conversation in this window: in the list when it is there, else from the Inbox.
    func openThread(_ id: ID) {
        if !list.threads.contains(where: { $0.id == id }), sidebar != .inbox || !searchText.isEmpty { go(to: .inbox) }
        selection = [id]
    }
}

// MARK: - Sign-in requests from other devices

/// "Sign in on a new device?" requests, from the engine's WebSocket, shown in their own small
/// window wherever the user is (web PairingApprovals). The Connect a Device sheet closes when one
/// arrives: this prompt replaces it.
@MainActor
@Observable
final class PairingCenter {
    static let shared = PairingCenter()
    static let windowID = "pairing"

    private(set) var queue: [DevicesPairingRequest] = []
    /// Bumped after each decision, so device lists reload.
    private(set) var revision = 0

    func add(_ r: DevicesPairingRequest) {
        queue.removeAll { $0.claimId == r.claimId }
        queue.append(r)
        present()
        SystemIntegration.shared.announcePairing(r)
    }

    func present() {
        guard !queue.isEmpty else { return }
        ComposeRouter.shared.openWindow?(id: Self.windowID)
    }

    /// The request being answered in this window: it still says how that went.
    @ObservationIgnored var answering: ID?

    /// Answered on another device: the question and its notification go away here too.
    func keep(_ open: [ID]) {
        let gone = queue.map(\.claimId).filter { !open.contains($0) && $0 != answering }
        guard !gone.isEmpty else { return }
        UNUserNotificationCenter.current().removeDeliveredNotifications(withIdentifiers: gone.map { "pairing-\($0)" })
        queue.removeAll { gone.contains($0.claimId) }
        revision += 1
    }

    func finish(_ claimId: ID) {
        if answering == claimId { answering = nil }
        queue.removeAll { $0.claimId == claimId }
        revision += 1
    }
}

// MARK: - Quick compose hot key

/// A system-wide shortcut that opens a new message from any app (off by default). Carbon's
/// RegisterEventHotKey works inside the App Sandbox and needs no accessibility permission.
@MainActor
final class QuickComposeHotKey {
    static let shared = QuickComposeHotKey()
    static let enabledKey = "quickComposeEnabled"
    static let comboKey = "quickComposeShortcut"

    struct Combo: Codable, Equatable {
        var keyCode: UInt32
        /// NSEvent.ModifierFlags raw value (command, option, control, shift only).
        var modifiers: UInt
        /// What the key shows ("N").
        var key: String

        static let `default` = Combo(keyCode: UInt32(kVK_ANSI_N), modifiers: NSEvent.ModifierFlags([.control, .option, .command]).rawValue, key: "N")

        var flags: NSEvent.ModifierFlags { NSEvent.ModifierFlags(rawValue: modifiers) }

        var display: String {
            var s = ""
            if flags.contains(.control) { s += "⌃" }
            if flags.contains(.option) { s += "⌥" }
            if flags.contains(.shift) { s += "⇧" }
            if flags.contains(.command) { s += "⌘" }
            return s + key
        }

        var carbonModifiers: UInt32 {
            var m: UInt32 = 0
            if flags.contains(.command) { m |= UInt32(cmdKey) }
            if flags.contains(.option) { m |= UInt32(optionKey) }
            if flags.contains(.control) { m |= UInt32(controlKey) }
            if flags.contains(.shift) { m |= UInt32(shiftKey) }
            return m
        }

        /// A global shortcut needs ⌘, ⌃ or ⌥: plain keys and ⇧ alone would take typing away from other apps.
        var isAcceptable: Bool { !flags.intersection([.command, .control, .option]).isEmpty }
    }

    static var combo: Combo {
        get {
            guard let raw = UserDefaults.standard.string(forKey: comboKey), let c = try? JSONDecoder().decode(Combo.self, from: Data(raw.utf8)) else { return .default }
            return c
        }
        set {
            if let data = try? JSONEncoder().encode(newValue) { UserDefaults.standard.set(String(decoding: data, as: UTF8.self), forKey: comboKey) }
        }
    }

    private var ref: EventHotKeyRef?
    private var handler: EventHandlerRef?
    private var registered: Combo?
    /// Why the shortcut could not be registered (taken by another app), for Settings.
    private(set) var failure: String?

    /// Registers or removes the shortcut to match Settings.
    func apply() {
        let on = UserDefaults.standard.bool(forKey: Self.enabledKey)
        let c = Self.combo
        if on, registered == c, ref != nil { return }
        unregister()
        guard on, c.isAcceptable else { return }
        installHandler()
        let id = EventHotKeyID(signature: OSType(0x5053_544E), id: 1) // "PSTN"
        let status = RegisterEventHotKey(c.keyCode, c.carbonModifiers, id, GetApplicationEventTarget(), 0, &ref)
        if status == noErr {
            registered = c
            failure = nil
        } else {
            ref = nil
            failure = String(localized: "\(c.display) is used by another app. Choose another shortcut.")
        }
    }

    private func unregister() {
        if let ref { UnregisterEventHotKey(ref) }
        ref = nil
        registered = nil
    }

    private func installHandler() {
        guard handler == nil else { return }
        var spec = EventTypeSpec(eventClass: OSType(kEventClassKeyboard), eventKind: UInt32(kEventHotKeyPressed))
        InstallEventHandler(GetApplicationEventTarget(), { _, _, _ in
            DispatchQueue.main.async { MainActor.assumeIsolated { QuickComposeHotKey.fire() } }
            return noErr
        }, 1, &spec, nil, &handler)
    }

    static func fire() {
        NSApp.activate()
        ComposeRouter.shared.open(.new())
    }
}
