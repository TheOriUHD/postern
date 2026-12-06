import Foundation
import WatchConnectivity

/// The iPhone's side of WatchConnectivity for the Postern watch app. Message formats:
/// apps/watch/PosternWatchKit/Sources/PosternWatchKit/WatchLink.swift (keep the keys in step).
///
/// The session is activated by `WatchLinkAppDelegate` at launch, before any JS runs, so a watch
/// that wakes the phone (relay, setup request) always finds a delegate.
///
///   watch → phone  setup.request       → JS event `onSetupRequest` (kept until JS takes it)
///   watch → phone  relay               → one HTTP request to the signed-in Hub, answered natively
///   phone → watch  setup.credentials   ← `sendCredentials` (JS made the watch's own device sign-in)
///   phone → watch  setup.signOut       ← `sendSignOut`
///   phone → watch  phone.state         ← `updatePhoneState` (application context)
final class WatchLinkHub: NSObject, WCSessionDelegate {
  static let shared = WatchLinkHub()

  static let version = 1
  static let maxRelayBytes = 60_000
  private static let relayOriginKey = "app.postern.watchLink.relayOrigin"

  /// Called on the main queue when a watch asks to be set up; nil while JS isn't listening.
  var onSetupRequest: (([String: Any]) -> Void)? {
    didSet {
      if let handler = onSetupRequest, let pending = pendingSetupRequest {
        pendingSetupRequest = nil
        handler(pending)
      }
    }
  }
  private var pendingSetupRequest: [String: Any]?

  private lazy var relaySession: URLSession = {
    let config = URLSessionConfiguration.ephemeral
    config.timeoutIntervalForRequest = 20
    config.httpCookieStorage = nil
    config.urlCache = nil
    return URLSession(configuration: config)
  }()

  private var session: WCSession? { WCSession.isSupported() ? WCSession.default : nil }

  func activate() {
    guard let session, session.delegate == nil || session.delegate === self else { return }
    session.delegate = self
    if session.activationState != .activated { session.activate() }
  }

  // MARK: State

  func status() -> [String: Any] {
    guard let session else {
      return ["supported": false, "paired": false, "appInstalled": false, "reachable": false, "activated": false]
    }
    let activated = session.activationState == .activated
    return [
      "supported": true,
      "activated": activated,
      "paired": activated && session.isPaired,
      "appInstalled": activated && session.isWatchAppInstalled,
      "reachable": activated && session.isReachable,
    ]
  }

  /// The Hub address relayed requests may go to (the phone's own Hub); nil turns the relay off.
  var relayOrigin: String? {
    get { UserDefaults.standard.string(forKey: Self.relayOriginKey) }
    set {
      if let v = newValue, !v.isEmpty { UserDefaults.standard.set(v, forKey: Self.relayOriginKey) }
      else { UserDefaults.standard.removeObject(forKey: Self.relayOriginKey) }
    }
  }

  // MARK: Phone → watch

  /// Delivered now when the watch app is reachable, else queued by the system until it runs.
  /// Returns "delivered", "queued" or "unavailable".
  func send(_ message: [String: Any], completion: @escaping (String) -> Void) {
    guard let session, session.activationState == .activated, session.isPaired, session.isWatchAppInstalled else {
      completion("unavailable")
      return
    }
    if session.isReachable {
      session.sendMessage(message, replyHandler: { _ in
        DispatchQueue.main.async { completion("delivered") }
      }, errorHandler: { _ in
        session.transferUserInfo(message)
        DispatchQueue.main.async { completion("queued") }
      })
    } else {
      session.transferUserInfo(message)
      completion("queued")
    }
  }

  func updateContext(_ context: [String: Any]) throws {
    guard let session, session.activationState == .activated, session.isPaired, session.isWatchAppInstalled else { return }
    try session.updateApplicationContext(context)
  }

  // MARK: WCSessionDelegate

  func session(_ session: WCSession, activationDidCompleteWith activationState: WCSessionActivationState, error: Error?) {}
  func sessionDidBecomeInactive(_ session: WCSession) {}
  func sessionDidDeactivate(_ session: WCSession) {
    // The user switched to another watch: talk to that one from now on.
    session.activate()
  }

  func session(_ session: WCSession, didReceiveMessage message: [String: Any]) {
    handle(message, reply: nil)
  }

  func session(_ session: WCSession, didReceiveMessage message: [String: Any], replyHandler: @escaping ([String: Any]) -> Void) {
    handle(message, reply: replyHandler)
  }

  func session(_ session: WCSession, didReceiveUserInfo userInfo: [String: Any] = [:]) {
    handle(userInfo, reply: nil)
  }

  private func handle(_ message: [String: Any], reply: (([String: Any]) -> Void)?) {
    let kind = message["kind"] as? String
    if let v = message["v"] as? Int, v > Self.version {
      reply?(["error": "Update Postern on your iPhone."])
      return
    }
    switch kind {
    case "setup.request":
      let request: [String: Any] = ["watchName": (message["watchName"] as? String) ?? "Apple Watch"]
      DispatchQueue.main.async {
        if let handler = self.onSetupRequest { handler(request) } else { self.pendingSetupRequest = request }
      }
      reply?(["ok": true])
    case "relay":
      guard let reply else { return }
      relay(message, reply: reply)
    default:
      reply?(["error": "Unknown request"])
    }
  }

  // MARK: Relay

  /// One request the watch could not send itself. It carries the watch's own token; the phone only
  /// passes it on, and only to the Hub the phone is signed in to, and only to its API.
  private func relay(_ m: [String: Any], reply: @escaping ([String: Any]) -> Void) {
    guard let origin = relayOrigin, let originURL = URL(string: origin) else {
      reply(["error": "Postern on your iPhone isn't signed in."])
      return
    }
    guard let raw = m["url"] as? String, let url = URL(string: raw), Self.allowed(url, origin: originURL) else {
      reply(["error": "That address isn't your Hub."])
      return
    }
    let method = ((m["method"] as? String) ?? "GET").uppercased()
    guard ["GET", "POST", "PUT", "PATCH", "DELETE"].contains(method) else {
      reply(["error": "Unsupported request"])
      return
    }
    var request = URLRequest(url: url)
    request.httpMethod = method
    for (name, value) in (m["headers"] as? [String: String]) ?? [:] where !["cookie", "host", "content-length"].contains(name.lowercased()) {
      request.setValue(value, forHTTPHeaderField: name)
    }
    request.httpBody = m["body"] as? Data
    relaySession.dataTask(with: request) { data, response, error in
      if let error {
        reply(["error": error.localizedDescription])
        return
      }
      guard let http = response as? HTTPURLResponse else {
        reply(["error": "No answer from your Hub"])
        return
      }
      let body = data ?? Data()
      if body.count > Self.maxRelayBytes {
        reply(["error": "Too much to pass on to the watch"])
        return
      }
      reply(["status": http.statusCode, "body": body])
    }.resume()
  }

  /// Same scheme, host and port as the phone's Hub, and a path under its /api/v1/.
  static func allowed(_ url: URL, origin: URL) -> Bool {
    guard url.scheme?.lowercased() == origin.scheme?.lowercased(),
          url.host?.lowercased() == origin.host?.lowercased(),
          (url.port ?? defaultPort(url)) == (origin.port ?? defaultPort(origin)),
          url.user == nil, url.password == nil
    else { return false }
    let base = origin.path.hasSuffix("/") ? String(origin.path.dropLast()) : origin.path
    let path = url.path
    return path.hasPrefix(base + "/api/v1/") && !path.contains("/../") && !path.hasSuffix("/..")
  }

  private static func defaultPort(_ u: URL) -> Int { u.scheme?.lowercased() == "https" ? 443 : 80 }
}
