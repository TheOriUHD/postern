import PosternKit
import SwiftUI
import UserNotifications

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

    private var store: MailStore { model.store }
    private var push: PushCenter { .shared }
    private var unread: Int { store.counts.unread(view: "inbox") }

    func body(content: Content) -> some View {
        content
            // Only what the Hub said: the built-in default must never open the lock.
            .onChange(of: store.deviceSettingsLoaded ? store.deviceSettings.appLock : nil, initial: true) { _, on in
                if let on, !session.isDemo { AppLock.shared.follow(on) }
            }
            .task {
                guard !session.isDemo else { return }
                store.onNotification = { announce($0) }
                store.onPairingRequest = { request = $0 }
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
                Text("“\(r.deviceName)” wants to sign in to your account\(r.code.map { " with code \($0)" } ?? ""). Approve only if that is you.")
            }
            .alert("Enter your password", isPresented: Binding(get: { needsPassword != nil }, set: { if !$0 { needsPassword = nil } }), presenting: needsPassword) { r in
                SecureField("Password", text: $password)
                Button("Approve") { answer(r, password: password) }
                Button("Cancel", role: .cancel) { password = "" }
            } message: { r in
                Text("Your Hub asks for your password before it lets “\(r.deviceName)” in.")
            }
            .onChange(of: push.target, initial: true) { open() }
            .onChange(of: unread, initial: true) {
                UNUserNotificationCenter.current().setBadgeCount(unread)
                Task { await push.dismissStale(store, onDevice: session.onDevice) }
            }
            // The registration needs the Hub: again once it is back.
            .onChange(of: store.hubOnline) {
                if store.hubOnline, store.deviceSettings.notifications { Task { await push.enable(store, prompt: false) } }
            }
            .onChange(of: scenePhase) {
                guard scenePhase == .active else { return }
                Task {
                    await push.refreshStatus()
                    await push.dismissStale(store, onDevice: session.onDevice)
                }
            }
    }

    private func answer(_ r: DevicesPairingRequest, password given: String?) {
        password = ""
        if let expires = r.expiresAt, expires < Date() {
            model.toasts.show("That request has expired.")
            return
        }
        Task {
            do {
                try await store.api.approvePairing(r.claimId, password: given)
                model.toasts.show("\(r.deviceName) can sign in now")
            } catch APIError.server(_, "reauth_required", _) {
                needsPassword = r
            } catch {
                model.toasts.show("Couldn’t approve it: \(error.localizedDescription)")
            }
        }
    }

    private func open() {
        guard let target = push.target else { return }
        push.target = nil
        Task {
            if let id = await target.resolve(in: store, onDevice: session.onDevice) {
                model.composing = nil
                model.showingSettings = false
                model.openThread = id
                showConversation()
            } else {
                model.toasts.show("That message isn’t on this device yet.")
            }
        }
    }

    private func announce(_ n: MailNotification) {
        guard scenePhase == .active else { return }
        switch n.kind {
        case "sendFailed":
            model.toasts.show(n.title.isEmpty ? "A message couldn’t be sent." : n.title, action: "View") {
                model.place = .scheduled
            }
        case "mail", "followup", "snooze":
            let text = n.kind == "mail" ? "New mail from \(n.title)" : n.title
            if let target = MailTarget(threadId: n.threadId, messageIdHeader: n.messageIdHeader) {
                model.toasts.show(text, action: "Open") { push.target = target }
            } else {
                model.toasts.show(text)
            }
        default:
            break
        }
    }
}
