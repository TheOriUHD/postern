import Foundation
import os

// Devices signed in to the account, pairing a new one by code or QR code, and approving it.

/// protocol `Device`, all fields.
public struct DevicesDevice: Codable, Sendable, Hashable, Identifiable {
    public var id: ID
    public var name: String
    public var client: String // web | desktop | ios | android
    public var platform: String
    public var createdAt: Date?
    public var lastSeenAt: Date?
    public var lastIp: String?
    public var current: Bool
    public var pushEnabled: Bool

    enum CodingKeys: String, CodingKey { case id, name, client, platform, createdAt, lastSeenAt, lastIp, current, pushEnabled }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(ID.self, forKey: .id)
        name = try c.string(.name)
        client = try c.string(.client, default: "web")
        platform = try c.string(.platform)
        createdAt = try c.date(.createdAt)
        lastSeenAt = try c.date(.lastSeenAt)
        lastIp = try c.decodeIfPresent(String.self, forKey: .lastIp).flatMap { $0.isEmpty ? nil : $0 }
        current = try c.bool(.current)
        pushEnabled = try c.bool(.pushEnabled)
    }

    /// A platform worth showing ("Unknown" means the session was created without an app).
    public var shownPlatform: String? {
        let p = platform.trimmingCharacters(in: .whitespaces)
        return p.isEmpty || p.lowercased() == "unknown" ? nil : p
    }

    /// This device first, then the most recently seen.
    public static func sorted(_ list: [DevicesDevice], current: ID?) -> [DevicesDevice] {
        list.sorted { a, b in
            let ac = a.id == current, bc = b.id == current
            if ac != bc { return ac }
            return (a.lastSeenAt ?? .distantPast) > (b.lastSeenAt ?? .distantPast)
        }
    }
}

/// POST /api/v1/pairing → PairingCode
public struct DevicesPairingCode: Decodable, Sendable, Hashable {
    public var code: String // "K7QF-2M9X"
    public var expiresAt: Date
    public var url: String
    public var qr: String

    enum CodingKeys: String, CodingKey { case code, expiresAt, url, qr }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        code = try c.string(.code)
        expiresAt = try c.date(.expiresAt) ?? Date().addingTimeInterval(300)
        url = try c.string(.url)
        qr = try c.string(.qr)
    }
}

/// The WebSocket's `pairing.request`: a new device claimed a code and waits for approval here.
public struct DevicesPairingRequest: Decodable, Sendable, Hashable, Identifiable {
    public var claimId: ID
    public var deviceName: String
    public var client: String
    public var expiresAt: Date?
    public var code: String?
    /// The new device's P-256 key (base64): a device holding the account key seals it to this.
    public var publicKey: String?

    public var id: ID { claimId }

    enum CodingKeys: String, CodingKey { case type, claimId, deviceName, client, expiresAt, code, publicKey }

    public init(claimId: ID, deviceName: String, client: String, expiresAt: Date?, code: String?, publicKey: String? = nil) {
        self.claimId = claimId
        self.deviceName = deviceName
        self.client = client
        self.expiresAt = expiresAt
        self.code = code
        self.publicKey = publicKey
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        claimId = try c.decode(ID.self, forKey: .claimId)
        deviceName = try c.string(.deviceName)
        client = try c.string(.client, default: "web")
        expiresAt = try c.date(.expiresAt)
        code = try c.decodeIfPresent(String.self, forKey: .code)
        publicKey = try? c.decodeIfPresent(String.self, forKey: .publicKey)
    }

    /// Parses one WebSocket text frame; nil for any other message.
    public static func parse(_ text: String) -> DevicesPairingRequest? {
        struct Head: Decodable { var type: String }
        let data = Data(text.utf8)
        guard let head = try? JSONDecoder().decode(Head.self, from: data), head.type == "pairing.request" else { return nil }
        return try? APIJSON.decoder().decode(DevicesPairingRequest.self, from: data)
    }
}

/// Listens on the engine's WebSocket for `pairing.request` while the pairing sheet is open.
/// A second connection next to the mail window's: it only reads, and stops with the sheet.
public final class DevicesPairingListener: Sendable {
    private let url: URL
    private let token: String
    private let task = OSAllocatedUnfairLock<Task<Void, Never>?>(initialState: nil)

    public init(baseURL: URL, token: String) {
        var c = URLComponents(url: baseURL, resolvingAgainstBaseURL: false)!
        c.scheme = c.scheme == "https" ? "wss" : "ws"
        c.path = "/api/v1/ws"
        url = c.url!
        self.token = token
    }

    public func start(_ onRequest: @escaping @Sendable (DevicesPairingRequest) async -> Void) {
        task.withLock { t in
            t?.cancel()
            t = Task { [url, token] in
                let config = URLSessionConfiguration.ephemeral
                config.httpCookieStorage = nil
                let session = URLSession(configuration: config)
                defer { session.invalidateAndCancel() }
                while !Task.isCancelled {
                    var req = URLRequest(url: url)
                    req.setValue(APIClient.clientKind, forHTTPHeaderField: "X-MC-Client")
                    let ws = session.webSocketTask(with: req)
                    ws.resume()
                    do {
                        let auth = try JSONSerialization.data(withJSONObject: ["type": "auth", "token": token])
                        try await ws.send(.string(String(decoding: auth, as: UTF8.self)))
                        // The engine closes a connection that is silent for 2 minutes.
                        let pinger = Task {
                            while !Task.isCancelled {
                                try? await Task.sleep(for: .seconds(30))
                                try? await ws.send(.string(#"{"type":"ping"}"#))
                            }
                        }
                        defer { pinger.cancel() }
                        while !Task.isCancelled {
                            let msg = try await ws.receive()
                            if case .string(let s) = msg, let r = DevicesPairingRequest.parse(s) { await onRequest(r) }
                        }
                    } catch {}
                    ws.cancel(with: .goingAway, reason: nil)
                    try? await Task.sleep(for: .seconds(2))
                }
            }
        }
    }

    public func stop() {
        task.withLock { t in
            t?.cancel()
            t = nil
        }
    }

    deinit { stop() }
}
