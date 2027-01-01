import PosternKit
import SwiftUI
import UserNotifications

extension AppSession {
    /// Whose unsent text this is; nil keeps none (the demo).
    func draftOwner(_ store: MailStore) -> String? {
        guard !isDemo, let hub = saved?.hubURL, let user = store.user?.id else { return nil }
        return DraftSafe.owner(hub: hub, userId: user)
    }
}

/// What a signed-in session does besides showing mail: notifications, the app icon's badge,
/// news while the app is open, and other devices asking to connect.
struct SessionBridges: ViewModifier {
    let model: MailModel
    /// A phone has to move to the conversation by itself when one is opened from outside.
    let showConversation: () -> Void

    @Environment(AppSession.self) private var session
    @Environment(\.scenePhase) private var scenePhase
    @AppStorage("pushAsked") private var pushAsked = false
    @State private var askingForPush = false
    /// Another device waiting to be let in.
    @State private var request: DevicesPairingRequest?
    @State private var needsPassword: DevicesPairingRequest?
    @State private var password = ""
    @State private var banners = MailBanners()

    private var store: MailStore { model.store }
    private var push: PushCenter { .shared }
    private var watch: WatchConnection { .shared }
    @State private var connectingWatch = false
    private var unread: Int { store.counts.unread(view: "inbox") }

    func body(content: Content) -> some View {
        second(first(content))
            // Cancelled or moved on another device while this one is open.
            .onChange(of: store.outbox) { old, new in
                Task { await SendActivities.reconcile(store.outbox) }
                // A send that failed and is tried again says so, once per reason.
                for item in new where item.error != old.first(where: { $0.id == item.id })?.error {
                    if let why = SendRecovery.notSentYet(item) { model.toasts.show(why, seconds: 8) }
                }
            }
            .onChange(of: store.locked) { Task { await push.dismissStale(store, onDevice: session.onDevice) } }
            .onChange(of: store.hubOnline) {
                if store.hubOnline, store.deviceSettings.notifications { Task { await push.enable(store, prompt: false) } }
            }
            .onChange(of: scenePhase) { scenePhaseChanged() }
            // A cold start has no change of phase to react to.
            .task { await SendActivities.sweep() }
    }

    private func scenePhaseChanged() {
        // Also on the way out: the icon shows what the app last knew.
        if store.loaded { UNUserNotificationCenter.current().setBadgeCount(unread) }
        guard scenePhase == .active else { return }
        Task { await SendActivities.sweep() }
        Task {
            await push.refreshStatus()
            await push.dismissStale(store, onDevice: session.onDevice)
            await store.refreshOutbox()
            await SendActivities.reconcile(store.outbox)
            // A photo may have changed in Contacts meanwhile.
            if !session.isDemo { await SenderPictures.shared.loadContacts() }
        }
    }

    private func second(_ content: some View) -> some View {
        content
            // Text left unsent when the app was closed or the Hub was away.
            .task(id: store.user?.id) { await recoverDrafts() }
            .onChange(of: store.hubOnline) { if store.hubOnline { Task { await recoverDrafts() } } }
            .task(id: push.target) {
                if let target = push.target { await open(target) }
            }
            // A late arrival must not interrupt navigation or a draft.
            .onChange(of: model.openThread) { push.target = nil }
            .onChange(of: model.picks) { push.target = nil }
            .onChange(of: model.composing?.id) { push.target = nil }
            .onChange(of: model.showingSettings) { push.target = nil }
            // Focus ▸ Postern lists these mailboxes.
            .onChange(of: store.mailboxes, initial: true) { if !session.isDemo, !store.mailboxes.isEmpty { FocusMailboxes.remember(store.mailboxes) } }
            .onChange(of: push.openInbox, initial: true) {
                guard push.openInbox else { return }
                push.openInbox = false
                showInbox()
            }
            .onChange(of: unread, initial: true) {
                UNUserNotificationCenter.current().setBadgeCount(unread)
                Task { await push.dismissStale(store, onDevice: session.onDevice) }
            }
    }

    private func first(_ content: Content) -> some View {
        content
            .modifier(MailBannerOverlay(banners: banners))
            // Only what the Hub said: the built-in default must never open the lock.
            .onChange(of: store.deviceSettingsLoaded ? store.deviceSettings.appLock : nil, initial: true) { _, on in
                if let on, !session.isDemo { AppLock.shared.follow(on) }
            }
            // Sound on or off, also when changed on another device: the notification extension reads it.
            .onChange(of: store.deviceSettingsLoaded ? store.deviceSettings.sound : nil, initial: true) { _, on in
                if let on, !session.isDemo { NotificationSound.store(on) }
            }
            .task {
                guard !session.isDemo else { return }
                store.onNotification = { announce($0) }
                store.onPairingRequest = { request = $0 }
                // Answered on another device: the question goes away here too.
                store.onPairingOpen = { open in
                    if let r = request, !open.contains(r.claimId) { request = nil }
                    if let r = needsPassword, !open.contains(r.claimId) { needsPassword = nil }
                }
                await push.refreshStatus()
                if store.deviceSettings.notifications { await push.enable(store, prompt: false) }
                // A calm moment: the mail is on screen.
                try? await Task.sleep(for: .seconds(3))
                if !Task.isCancelled, !pushAsked, store.deviceSettings.notifications, push.status == .notDetermined, !store.mailboxes.isEmpty {
                    askingForPush = true
                }
            }
            .alert("Get notified about new mail?", isPresented: $askingForPush) {
                Button("Turn On") {
                    pushAsked = true
                    Task { await push.enable(store, prompt: true) }
                }
                Button("Not Now", role: .cancel) { pushAsked = true }
            } message: {
                Text("Postern can tell you when new mail arrives. You choose which mail in Settings, under Notifications.")
            }
            .alert("Connect a new device?", isPresented: Binding(get: { request != nil }, set: { if !$0 { request = nil } }), presenting: request) { r in
                Button("Approve") { answer(r, password: nil) }
                Button("Don’t Allow", role: .cancel) {
                    Task { try? await store.api.denyPairing(r.claimId) }
                }
            } message: { r in
                Text("“\(r.deviceName)” wants to sign in to your account\(r.code.map { String(localized: " with code \($0)") } ?? ""). Approve only if that is you.")
            }
            .alert("Enter your password", isPresented: Binding(get: { needsPassword != nil }, set: { if !$0 { needsPassword = nil } }), presenting: needsPassword) { r in
                SecureField("Password", text: $password)
                Button("Approve") { answer(r, password: password) }
                Button("Cancel", role: .cancel) { password = "" }
            } message: { r in
                Text("Your Hub asks for your password before it lets “\(r.deviceName)” in.")
            }
            // Nobody answered in time: there is nothing left to approve.
            .task(id: request?.claimId) {
                guard let r = request, let expires = r.expiresAt else { return }
                try? await Task.sleep(for: .seconds(max(0, expires.timeIntervalSinceNow)))
                if !Task.isCancelled, request?.claimId == r.claimId { request = nil }
            }
            // Sender pictures: contact photos if allowed, company icons outside the demo.
            .task {
                SenderPictures.shared.siteIcons = !session.isDemo
                SenderPictures.shared.api = store.api
                if !session.isDemo { await SenderPictures.shared.loadContacts() }
            }
            // The contacts question, once, well after the one about notifications.
            .task(id: pushAsked) {
                guard !session.isDemo else { return }
                try? await Task.sleep(for: .seconds(8))
                guard !Task.isCancelled, !askingForPush, pushAsked || push.status != .notDetermined,
                      !store.mailboxes.isEmpty, scenePhase == .active, !AppLock.shared.locked else { return }
                await SenderPictures.shared.askForContacts()
            }
            .task {
                if !session.isDemo, let saved = session.saved { watch.signedIn(saved) }
            }
            // The watch asked to be connected: the question waits until the app is open and unlocked.
            .onChange(of: watch.asked && scenePhase == .active && !AppLock.shared.locked, initial: true) { _, ask in
                guard ask, !session.isDemo else { return }
                watch.asked = false
                connectingWatch = true
            }
            // Zero-access: the Hub keeps the mail locked and this device has no key to open it.
            .sheet(isPresented: Binding(get: { store.locked && !store.unlockPromptHidden && !session.isDemo },
                                        set: { if !$0 { store.unlockPromptHidden = true } })) {
                UnlockSheet(store: store)
            }
            .alert("Connect your Apple Watch?", isPresented: $connectingWatch) {
                Button("Connect") { Task { model.toasts.show(await watch.connect()) } }
                Button("Not Now", role: .cancel) {}
            } message: {
                Text("Postern on your Apple Watch gets its own sign-in to your Hub. You can remove it any time in Settings, under Devices.")
            }
    }

    private func recoverDrafts() async {
        guard let owner = session.draftOwner(store), let userId = store.user?.id, !store.identities.isEmpty else { return }
        let safe = DraftSafe.standard
        if !UserDefaults.standard.bool(forKey: "legacyDraftsRead") {
            for found in LegacyDrafts.read(LegacyDrafts.database, userId: userId, owner: owner, signature: { (store.identity($0) ?? store.defaultIdentity)?.signatureHtml }) {
                safe.write(found.copy, key: found.key)
            }
            UserDefaults.standard.set(true, forKey: "legacyDraftsRead")
        }
        let left = safe.all(owner: owner).filter { !ComposeModel.open.contains($0.key) }
        let saved = await store.recover(left, from: safe)
        guard let last = saved.last else { return }
        model.toasts.show(saved.count == 1 ? String(localized: "Unsent message saved to Drafts") : String(localized: "\(saved.count) unsent messages saved to Drafts"),
                          action: String(localized: "Open")) { model.open(draft: last) }
    }

    private func answer(_ r: DevicesPairingRequest, password given: String?) {
        password = ""
        if let expires = r.expiresAt, expires < Date() {
            model.toasts.show(String(localized: "That request has expired."))
            return
        }
        Task {
            do {
                // The account key goes along, sealed to the new device: it opens the mail without the password.
                try await store.api.approvePairing(r.claimId, password: given, sealedAccountKey: session.sealedAccountKey(for: r))
                model.toasts.show(String(localized: "\(r.deviceName) can sign in now"))
            } catch APIError.server(_, "reauth_required", _) {
                needsPassword = r
            } catch APIError.server(_, "conflict", _) {
                model.toasts.show(String(localized: "Already answered on another device"))
            } catch {
                model.toasts.show(String(localized: "Couldn’t approve it: \(error.localizedDescription)"))
            }
        }
    }

    private func open(_ target: MailTarget) async {
        var progress: UUID?
        defer {
            if let progress, model.toasts.current?.id == progress { model.toasts.dismiss() }
        }
        // Hub thread IDs are only valid when reading directly from the Hub.
        let id = await store.resolveThread(threadId: session.onDevice ? nil : target.threadId,
                                           messageIdHeader: target.messageIdHeader,
                                           wait: session.onDevice ? .seconds(30) : .zero) {
            guard !Task.isCancelled, push.target == target, model.toasts.current == nil else { return }
            model.toasts.show(String(localized: "Syncing message…"), action: String(localized: "Cancel"), seconds: 30) {
                if push.target == target { push.target = nil }
            }
            progress = model.toasts.current?.id
        }
        guard !Task.isCancelled, push.target == target else { return }
        push.target = nil
        if let id {
            model.present(nil)
            model.showingSettings = false
            model.openThread = id
            showConversation()
        } else {
            model.toasts.show(String(localized: "That message isn’t on this device yet."), action: String(localized: "Retry")) { push.target = target }
        }
    }

    /// A summary notification ("12 more new messages") opens the Inbox.
    private func showInbox() {
        model.present(nil)
        model.showingSettings = false
        model.openThread = nil
        model.place = .view("inbox")
    }

    private func announce(_ n: MailNotification) {
        // The app's state now, not `scenePhase`: this runs in the copy of the view the
        // handler was set up with, whose phase is the one at launch (inactive while a
        // system prompt or App Lock was up), and it would drop every notice after that.
        guard UIApplication.shared.applicationState == .active else { return }
        switch n.kind {
        case "sendFailed":
            model.toasts.show(n.title.isEmpty ? String(localized: "A message couldn’t be sent.") : n.title, action: String(localized: "View")) {
                model.place = .scheduled
            }
        case "mail", "followup", "snooze":
            // Already reading it: the conversation shows the new message by itself.
            if let id = n.threadId, model.openThread == id { return }
            banners.show(banner(for: n))
        default:
            break
        }
    }

    private func banner(for n: MailNotification) -> MailBanners.Banner {
        let lines: [String] = n.body.split(separator: "\n", maxSplits: 1).map { $0.trimmingCharacters(in: .whitespaces) }
        let mail = n.kind == "mail"
        var mailbox: String?
        if store.mailboxes.count > 1, let id = n.mailboxId { mailbox = MailboxNames.short(store.mailboxes)[id] }
        var open: (@MainActor () -> Void)?
        if let target = MailTarget(threadId: n.threadId, messageIdHeader: n.messageIdHeader) {
            open = { push.target = target }
        } else if (n.count ?? 0) > 0 {
            open = { push.openInbox = true }
        }
        let fallback = mail ? String(localized: "New mail") : String(localized: "Reminder")
        return MailBanners.Banner(
            sender: mail ? (n.from ?? Address(name: n.title, email: "")) : nil,
            title: n.title.isEmpty ? fallback : n.title,
            subject: lines.first ?? "",
            preview: lines.count > 1 ? lines[1] : "",
            mailbox: mailbox,
            symbol: n.kind == "snooze" ? "clock.fill" : "bell.fill",
            open: open)
    }
}
