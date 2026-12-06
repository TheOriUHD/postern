import Foundation
import WatchConnectivity

/// The watch's side of WatchConnectivity (formats: PosternWatchKit/WatchLink.swift):
/// receives the hand-over from the phone, asks the phone for one, and relays a Hub request
/// through the phone when the watch can't reach the Hub itself.
final class PhoneLink: NSObject, WCSessionDelegate, @unchecked Sendable {
    static let shared = PhoneLink()

    private var session: WCSession? { WCSession.isSupported() ? WCSession.default : nil }

    func activate() {
        guard let session else { return }
        session.delegate = self
        session.activate()
    }

    /// The Postern app on the iPhone can be messaged right now (it is woken if needed).
    var isReachable: Bool {
        guard let session, session.activationState == .activated else { return false }
        return session.isReachable
    }

    /// Asks the phone to set this watch up. Delivered now when the phone is reachable, otherwise
    /// queued until it is. Returns whether the phone got it right away.
    @discardableResult
    func requestSetup() async -> Bool {
        guard let session, session.activationState == .activated else { return false }
        let message = WatchLink.setupRequest(watchName: String(localized: "Apple Watch"))
        if session.isReachable {
            let delivered: Bool = await withCheckedContinuation { cont in
                session.sendMessage(message, replyHandler: { _ in cont.resume(returning: true) }, errorHandler: { _ in cont.resume(returning: false) })
            }
            if delivered { return true }
        }
        session.transferUserInfo(message)
        return false
    }

    /// Sends one Hub request through the phone (`RelayEnvelope`).
    func relay(_ request: URLRequest) async throws -> HubResponse {
        guard let session, session.activationState == .activated, session.isReachable else {
            throw APIError.transport("iPhone not reachable")
        }
        guard let message = RelayEnvelope.request(request) else { throw APIError.transport("bad request") }
        return try await withCheckedThrowingContinuation { cont in
            session.sendMessage(message, replyHandler: { reply in
                do { cont.resume(returning: try RelayEnvelope.response(reply)) } catch { cont.resume(throwing: error) }
            }, errorHandler: { error in
                cont.resume(throwing: APIError.transport(error.localizedDescription))
            })
        }
    }

    // MARK: WCSessionDelegate

    func session(_ session: WCSession, activationDidCompleteWith state: WCSessionActivationState, error: Error?) {
        let context = PhoneState(context: session.receivedApplicationContext)
        let reachable = session.isReachable
        Task { @MainActor in
            if let context { AppModel.shared.phoneStateChanged(context) }
            AppModel.shared.phoneReachabilityChanged(reachable)
        }
    }

    func sessionReachabilityDidChange(_ session: WCSession) {
        let reachable = session.isReachable
        Task { @MainActor in AppModel.shared.phoneReachabilityChanged(reachable) }
    }

    func session(_ session: WCSession, didReceiveMessage message: [String: Any]) {
        handle(message)
    }

    func session(_ session: WCSession, didReceiveMessage message: [String: Any], replyHandler: @escaping ([String: Any]) -> Void) {
        handle(message)
        replyHandler(["ok": true])
    }

    func session(_ session: WCSession, didReceiveUserInfo userInfo: [String: Any] = [:]) {
        handle(userInfo)
    }

    func session(_ session: WCSession, didReceiveApplicationContext applicationContext: [String: Any]) {
        handle(applicationContext)
    }

    private func handle(_ message: [String: Any]) {
        switch WatchLink.kind(of: message) {
        case .credentials:
            guard let c = WatchCredentials(message: message) else { return }
            Task { @MainActor in AppModel.shared.install(c) }
        case .signOut:
            let device = message["deviceId"] as? String
            Task { @MainActor in AppModel.shared.signedOutByPhone(deviceId: device) }
        case .phoneState:
            guard let s = PhoneState(context: message) else { return }
            Task { @MainActor in AppModel.shared.phoneStateChanged(s) }
        case .setupRequest, .relay, nil:
            break
        }
    }
}

/// The watch's own connection first; when it gets no answer at all, the phone's.
struct WatchTransport: HubTransport {
    let direct = URLSessionTransport(timeout: 15)

    func send(_ request: URLRequest) async throws -> HubResponse {
        if DevScreen.offline { throw APIError.transport("offline (POSTERN_DEV_OFFLINE)") }
        do {
            return try await direct.send(request)
        } catch let e as APIError where e.isUnreachable {
            guard PhoneLink.shared.isReachable else { throw e }
            do {
                return try await PhoneLink.shared.relay(request)
            } catch {
                throw e
            }
        }
    }
}
