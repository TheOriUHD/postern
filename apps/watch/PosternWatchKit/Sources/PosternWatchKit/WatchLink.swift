import Foundation

/// The messages the watch and the Postern app on the iPhone exchange over WatchConnectivity.
/// Plain property-list dictionaries; every message has `kind` and `v` (format version).
///
/// The iPhone side is apps/mobile/modules/watch-link (Swift, WCSession) and
/// apps/mobile/src/lib/watch.ts (the pairing). Keep the keys below in step with
/// modules/watch-link/ios/WatchLinkModule.swift.
///
///   watch → phone  setup.request         "please set me up" (sendMessage, or transferUserInfo when the phone is away)
///   phone → watch  setup.credentials     Hub address, device token, gateway headers (sendMessage or transferUserInfo)
///   phone → watch  setup.signOut         forget the token (the phone signed the watch out)
///   phone → watch  phone.state           application context: is the phone signed in, which Hub
///   watch → phone  relay                 one HTTP request for the phone to send to the same Hub (sendMessage with reply)
public enum WatchLink {
    public static let version = 1

    public enum Kind: String, Sendable {
        case setupRequest = "setup.request"
        case credentials = "setup.credentials"
        case signOut = "setup.signOut"
        case phoneState = "phone.state"
        case relay
    }

    /// Largest relayed answer: WatchConnectivity messages are limited to about 64 KB.
    public static let maxRelayBytes = 60_000

    public static func kind(of message: [String: Any]) -> Kind? {
        guard let k = message["kind"] as? String else { return nil }
        // A newer phone may send a format this watch does not know: ignore it rather than misread it.
        if let v = message["v"] as? Int, v > version { return nil }
        return Kind(rawValue: k)
    }

    public static func setupRequest(watchName: String) -> [String: Any] {
        ["kind": Kind.setupRequest.rawValue, "v": version, "watchName": watchName]
    }
}

/// What the watch needs to talk to the Hub on its own: kept in the watch's keychain.
public struct WatchCredentials: Codable, Sendable, Equatable {
    public var hubURL: String
    public var token: String
    public var edgeHeaders: [String: String]
    /// The watch's device on the Hub (Settings ▸ Devices), so the phone can sign it out.
    public var deviceId: String
    public var userName: String?
    public var userEmail: String?
    public var hubName: String?
    /// Identifies one hand-over: a repeated delivery of the same one is ignored.
    public var setupId: String

    public init(hubURL: String, token: String, edgeHeaders: [String: String] = [:], deviceId: String, userName: String? = nil,
                userEmail: String? = nil, hubName: String? = nil, setupId: String = UUID().uuidString) {
        self.hubURL = hubURL
        self.token = token
        self.edgeHeaders = edgeHeaders
        self.deviceId = deviceId
        self.userName = userName
        self.userEmail = userEmail
        self.hubName = hubName
        self.setupId = setupId
    }

    /// http(s) address without a trailing slash; nil when it is not one.
    public var baseURL: URL? {
        guard let u = URL(string: hubURL), let scheme = u.scheme?.lowercased(), scheme == "https" || scheme == "http", u.host != nil else { return nil }
        return u
    }

    public init?(message m: [String: Any]) {
        guard WatchLink.kind(of: m) == .credentials,
              let hub = m["hubUrl"] as? String, !hub.isEmpty,
              let token = m["token"] as? String, token.count >= 20,
              let device = m["deviceId"] as? String, !device.isEmpty
        else { return nil }
        self.init(hubURL: hub.hasSuffix("/") ? String(hub.dropLast()) : hub,
                  token: token,
                  edgeHeaders: (m["edgeHeaders"] as? [String: String]) ?? [:],
                  deviceId: device,
                  userName: m["userName"] as? String,
                  userEmail: m["userEmail"] as? String,
                  hubName: m["hubName"] as? String,
                  setupId: (m["setupId"] as? String) ?? UUID().uuidString)
        guard baseURL != nil else { return nil }
    }

    public var message: [String: Any] {
        var m: [String: Any] = [
            "kind": WatchLink.Kind.credentials.rawValue, "v": WatchLink.version, "hubUrl": hubURL, "token": token,
            "edgeHeaders": edgeHeaders, "deviceId": deviceId, "setupId": setupId,
        ]
        if let userName { m["userName"] = userName }
        if let userEmail { m["userEmail"] = userEmail }
        if let hubName { m["hubName"] = hubName }
        return m
    }
}

/// The phone's application context: lets the watch say the right thing while it is not set up.
public struct PhoneState: Sendable, Equatable {
    public var signedIn: Bool
    public var hubName: String?
    /// The phone believes this watch is connected (it handed over a token and did not sign it out).
    public var watchDeviceId: String?

    public init(signedIn: Bool, hubName: String? = nil, watchDeviceId: String? = nil) {
        self.signedIn = signedIn
        self.hubName = hubName
        self.watchDeviceId = watchDeviceId
    }

    public init?(context m: [String: Any]) {
        guard WatchLink.kind(of: m) == .phoneState else { return nil }
        signedIn = (m["signedIn"] as? Bool) ?? false
        hubName = m["hubName"] as? String
        let d = m["watchDeviceId"] as? String
        watchDeviceId = (d?.isEmpty ?? true) ? nil : d
    }
}

/// One HTTP request the phone sends to the Hub for the watch, and its answer.
public enum RelayEnvelope {
    public static func request(_ r: URLRequest) -> [String: Any]? {
        guard let url = r.url?.absoluteString else { return nil }
        var m: [String: Any] = [
            "kind": WatchLink.Kind.relay.rawValue, "v": WatchLink.version, "url": url, "method": r.httpMethod ?? "GET",
            "headers": r.allHTTPHeaderFields ?? [:],
        ]
        if let body = r.httpBody { m["body"] = body }
        return m
    }

    /// The phone's reply: {status, body} or {error}.
    public static func response(_ m: [String: Any]) throws -> HubResponse {
        if let status = m["status"] as? Int {
            return HubResponse(status: status, body: (m["body"] as? Data) ?? Data(), route: .phone)
        }
        throw APIError.transport((m["error"] as? String) ?? String(localized: "The iPhone couldn't pass the request on."))
    }
}
