import PosternKit
import SwiftUI

/// The Apple Watch app talks to the Hub itself, with a sign-in of its own that the phone asks the
/// Hub for and hands over. It lives in the watch's keychain; the phone keeps only the watch's
/// device id, to sign it out again.
@MainActor
@Observable
final class WatchConnection {
    static let shared = WatchConnection()

    private(set) var paired = false
    private(set) var appInstalled = false
    private(set) var deviceId = UserDefaults.standard.string(forKey: "watchDeviceId")
    private(set) var busy = false
    private(set) var disconnecting = false
    /// The watch's "Connect" button was pressed.
    var asked = false
    @ObservationIgnored private var saved: StoredSession?

    /// Why the watch can't be connected now; nil when it can.
    var problem: String? {
        if !paired { return String(localized: "No Apple Watch is paired with this iPhone.") }
        if !appInstalled { return String(localized: "Install Postern on your Apple Watch first: open the Watch app on this iPhone, then Available Apps.") }
        return nil
    }

    func refresh() {
        paired = WatchLink.shared.paired
        appInstalled = WatchLink.shared.appInstalled
        publish()
    }

    /// The phone is signed in: the watch's relayed requests may go to this Hub.
    func signedIn(_ session: StoredSession) {
        saved = session
        WatchLink.shared.hub = session.hubURL
        refresh()
    }

    /// The Hub removes the watch's sign-in with the phone's; the watch is told to forget it too.
    func signedOut() {
        saved = nil
        asked = false
        WatchLink.shared.hub = nil
        if let old = deviceId {
            remember(nil)
            Task { _ = await WatchLink.shared.send(.init("setup.signOut", ["deviceId": old])) }
        }
        publish()
    }

    private func publish() {
        var state: [String: Any] = ["signedIn": saved != nil]
        if let name = saved?.hubName { state["hubName"] = name }
        if saved != nil, let deviceId { state["watchDeviceId"] = deviceId }
        // Before the first look at the saved sign-in nothing is known, so nothing is said.
        if saved != nil || WatchLink.shared.hub == nil { WatchLink.shared.keep(.init("phone.state", state)) }
    }

    private func remember(_ id: String?) {
        deviceId = id
        UserDefaults.standard.set(id, forKey: "watchDeviceId")
    }

    private func api(_ s: StoredSession) -> APIClient? {
        URL(string: s.hubURL).map { APIClient(baseURL: $0, token: s.token, edgeHeaders: s.edgeHeaders ?? [:]) }
    }

    /// Signs the watch in and hands the sign-in over. Returns what to tell the user.
    func connect() async -> String {
        guard !busy, let s = saved, let api = api(s) else { return String(localized: "The watch couldn’t be connected.") }
        if let problem { return problem }
        busy = true
        defer { busy = false }
        if let old = deviceId { try? await api.revokeDevice(old) }
        let auth: AuthResult
        do {
            auth = try await api.createWatchSignIn()
        } catch let e as APIError {
            if case .server = e { return String(localized: "Your Hub didn’t allow a sign-in for the watch.") }
            return String(localized: "Your Hub can’t be reached right now.")
        } catch {
            return String(localized: "Your Hub can’t be reached right now.")
        }
        guard let token = auth.token else { return String(localized: "Your Hub didn’t allow a sign-in for the watch.") }
        // The state names the new device before the token goes out: the watch drops an older
        // sign-in when it sees another device named there, never the new one.
        remember(auth.device.id)
        publish()
        var fields: [String: Any] = ["hubUrl": s.hubURL, "token": token, "deviceId": auth.device.id, "setupId": UUID().uuidString,
                                     "userName": auth.user.name, "userEmail": auth.user.email]
        if let headers = auth.edgeHeaders ?? s.edgeHeaders { fields["edgeHeaders"] = headers }
        if let name = s.hubName { fields["hubName"] = name }
        switch await WatchLink.shared.send(.init("setup.credentials", fields)) {
        case .delivered:
            return String(localized: "Your Apple Watch is connected")
        case .queued:
            return String(localized: "Your Apple Watch connects the next time Postern opens on it")
        case .unavailable:
            try? await api.revokeDevice(auth.device.id)
            remember(nil)
            publish()
            return String(localized: "The watch couldn’t be reached. Open Postern on your Apple Watch and try again.")
        }
    }

    func disconnect() async {
        guard let old = deviceId else { return }
        busy = true
        disconnecting = true
        defer {
            busy = false
            disconnecting = false
        }
        if let s = saved, let api = api(s) { try? await api.revokeDevice(old) }
        _ = await WatchLink.shared.send(.init("setup.signOut", ["deviceId": old]))
        remember(nil)
        publish()
    }
}

/// Settings, Apple Watch.
struct WatchSettings: View {
    let toasts: Toasts
    private var watch: WatchConnection { .shared }
    @State private var confirming = false

    var body: some View {
        Form {
            Section {
                LabeledContent("Status", value: watch.deviceId == nil ? String(localized: "Not connected") : String(localized: "Connected"))
                if watch.problem == nil {
                    Button(watch.busy && !watch.disconnecting ? "Connecting…" : watch.deviceId == nil ? "Connect Apple Watch" : "Connect Again") {
                        Task { toasts.show(await watch.connect()) }
                    }
                    .disabled(watch.busy)
                }
                if watch.deviceId != nil {
                    Button(watch.disconnecting ? "Disconnecting…" : "Disconnect", role: .destructive) { confirming = true }
                        .disabled(watch.busy)
                }
            } footer: {
                Text(watch.problem ?? String(localized: "Your Inbox on your wrist: read, reply with dictation or a quick reply, archive and snooze. The watch gets its own sign-in to your Hub, listed in Devices, and uses your iPhone when it can’t reach the Hub itself."))
            }
        }
        .navigationTitle("Apple Watch")
        .navigationBarTitleDisplayMode(.inline)
        .onAppear { watch.refresh() }
        .alert("Disconnect your Apple Watch?", isPresented: $confirming) {
            Button("Disconnect", role: .destructive) {
                Task {
                    await watch.disconnect()
                    toasts.show(String(localized: "Your Apple Watch is disconnected"))
                }
            }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text("Postern on the watch is signed out and its mail removed from it. Connect it again any time.")
        }
    }
}
