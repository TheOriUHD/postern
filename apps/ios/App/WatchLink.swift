import Foundation
import PosternKit
import WatchConnectivity

/// WatchConnectivity on the phone. It is started at launch, because a watch can wake the app in
/// the background. The message formats are in apps/watch (PosternWatchKit/WatchLink.swift).
/// The system calls the delegate on a queue of its own, so nothing here is on the main actor.
final class WatchLink: NSObject, WCSessionDelegate, Sendable {
    static let shared = WatchLink()

    private static let version = 1
    private static let maxRelayBytes = 60_000
    /// The Hub relayed requests may go to; the same key as the app this one replaces.
    private static let hubKey = "app.postern.watchLink.relayOrigin"

    /// A WatchConnectivity message: property-list values only, never changed once made.
    struct Message: @unchecked Sendable {
        let value: [String: Any]
        init(_ kind: String, _ fields: [String: Any] = [:]) {
            var value = fields
            value["kind"] = kind
            value["v"] = WatchLink.version
            self.value = value
        }
    }

    private struct Reply: @unchecked Sendable {
        let send: ([String: Any]) -> Void
    }

    enum Delivery { case delivered, queued, unavailable }

    private let relaySession: URLSession = {
        let config = URLSessionConfiguration.ephemeral
        config.timeoutIntervalForRequest = 20
        config.httpCookieStorage = nil
        config.urlCache = nil
        return URLSession(configuration: config)
    }()

    func activate() {
        guard WCSession.isSupported() else { return }
        WCSession.default.delegate = self
        WCSession.default.activate()
    }

    var paired: Bool { WCSession.isSupported() && WCSession.default.activationState == .activated && WCSession.default.isPaired }
    var appInstalled: Bool { paired && WCSession.default.isWatchAppInstalled }

    var hub: String? {
        get { UserDefaults.standard.string(forKey: Self.hubKey) }
        set { UserDefaults.standard.set(newValue, forKey: Self.hubKey) }
    }

    /// Delivered now when the watch app is running, else kept by the system until it does.
    func send(_ message: Message) async -> Delivery {
        guard appInstalled else { return .unavailable }
        guard WCSession.default.isReachable else {
            WCSession.default.transferUserInfo(message.value)
            return .queued
        }
        return await withCheckedContinuation { done in
            WCSession.default.sendMessage(message.value, replyHandler: { _ in
                done.resume(returning: .delivered)
            }, errorHandler: { _ in
                WCSession.default.transferUserInfo(message.value)
                done.resume(returning: .queued)
            })
        }
    }

    /// What the watch finds when it next starts.
    func keep(_ message: Message) {
        guard appInstalled else { return }
        try? WCSession.default.updateApplicationContext(message.value)
    }

    // MARK: From the watch

    private func changed() {
        Task { @MainActor in WatchConnection.shared.refresh() }
    }

    func session(_ session: WCSession, activationDidCompleteWith activationState: WCSessionActivationState, error: Error?) { changed() }
    func sessionWatchStateDidChange(_ session: WCSession) { changed() }
    func sessionDidBecomeInactive(_ session: WCSession) {}
    // Another watch was chosen: talk to that one from now on.
    func sessionDidDeactivate(_ session: WCSession) { session.activate() }

    func session(_ session: WCSession, didReceiveMessage message: [String: Any]) { handle(message, reply: nil) }

    func session(_ session: WCSession, didReceiveMessage message: [String: Any], replyHandler: @escaping ([String: Any]) -> Void) {
        handle(message, reply: Reply(send: replyHandler))
    }

    func session(_ session: WCSession, didReceiveUserInfo userInfo: [String: Any] = [:]) { handle(userInfo, reply: nil) }

    private func handle(_ message: [String: Any], reply: Reply?) {
        if let v = message["v"] as? Int, v > Self.version {
            reply?.send(["error": String(localized: "Update Postern on your iPhone.")])
            return
        }
        switch message["kind"] as? String {
        case "setup.request":
            Task { @MainActor in WatchConnection.shared.asked = true }
            reply?.send(["ok": true])
        case "relay":
            if let reply { relay(message, reply: reply) }
        default:
            reply?.send(["error": String(localized: "Unknown request")])
        }
    }

    /// One request the watch could not send itself. It carries the watch's own token; the phone
    /// only passes it on, and only to the API of its own Hub.
    private func relay(_ message: [String: Any], reply: Reply) {
        guard let hub = hub.flatMap(URL.init(string:)) else {
            return reply.send(["error": String(localized: "Postern on your iPhone isn't signed in.")])
        }
        guard let url = (message["url"] as? String).flatMap(URL.init(string:)), WatchRelay.allows(url, hub: hub) else {
            return reply.send(["error": String(localized: "That address isn't your Hub.")])
        }
        let method = (message["method"] as? String ?? "GET").uppercased()
        guard ["GET", "POST", "PUT", "PATCH", "DELETE"].contains(method) else {
            return reply.send(["error": String(localized: "Unsupported request")])
        }
        var request = URLRequest(url: url)
        request.httpMethod = method
        for (name, value) in message["headers"] as? [String: String] ?? [:] where !["cookie", "host", "content-length"].contains(name.lowercased()) {
            request.setValue(value, forHTTPHeaderField: name)
        }
        request.httpBody = message["body"] as? Data
        relaySession.dataTask(with: request) { data, response, error in
            if let error { return reply.send(["error": error.localizedDescription]) }
            guard let http = response as? HTTPURLResponse else { return reply.send(["error": String(localized: "No answer from your Hub")]) }
            let body = data ?? Data()
            guard body.count <= Self.maxRelayBytes else { return reply.send(["error": String(localized: "Too much to pass on to the watch")]) }
            reply.send(["status": http.statusCode, "body": body])
        }.resume()
    }
}
