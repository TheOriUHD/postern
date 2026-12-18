import Foundation

/// "Connect a device": a one-time code from a signed-in device or the Hub's web app, which that
/// device then approves.
public struct PairingLink: Equatable, Hashable, Sendable, Identifiable {
    public var hub: URL
    public var code: String
    public var edgeHeaders: [String: String]?

    public var id: String { hub.absoluteString + code }

    public init(hub: URL, code: String, edgeHeaders: [String: String]? = nil) {
        self.hub = hub
        self.code = code
        self.edgeHeaders = edgeHeaders
    }

    /// `postern://pair?hub=…&code=…[&edge=…]`, as the QR code holds it.
    public init?(_ url: URL) {
        guard ["postern", "mailclient"].contains(url.scheme?.lowercased() ?? ""), url.host()?.lowercased() == "pair",
              let items = URLComponents(url: url, resolvingAgainstBaseURL: false)?.queryItems else { return nil }
        func value(_ name: String) -> String? { items.first { $0.name == name }?.value }
        guard let address = value("hub"), let hub = Self.hub(address),
              let code = value("code")?.trimmingCharacters(in: .whitespaces), !code.isEmpty else { return nil }
        self.init(hub: hub, code: code, edgeHeaders: HubSignIn.decodeEdgeHeaders(value("edge")))
    }

    /// A typed or scanned Hub address. Unencrypted HTTP only on the user's own network.
    public static func hub(_ input: String) -> URL? {
        let s = input.trimmingCharacters(in: .whitespacesAndNewlines)
        if let url = HubSignIn.normalizeHubAddress(s) { return url }
        let bare = s.contains("://") ? s : "http://" + s
        guard var c = URLComponents(string: bare), c.scheme?.lowercased() == "http", let host = c.host?.lowercased(), isPrivate(host) else { return nil }
        c.scheme = "http"
        c.host = host
        c.query = nil
        c.fragment = nil
        while c.path.hasSuffix("/") { c.path.removeLast() }
        return c.url
    }

    static func isPrivate(_ host: String) -> Bool {
        let parts = host.split(separator: ".").compactMap { Int($0) }
        if parts.count == 4, host.split(separator: ".").count == 4 {
            let (a, b) = (parts[0], parts[1])
            return a == 10 || a == 127 || (a == 172 && (16...31).contains(b)) || (a == 192 && b == 168) || (a == 169 && b == 254) || (a == 100 && (64...127).contains(b))
        }
        return host.hasSuffix(".lan") || host.hasSuffix(".home.arpa") || host.hasSuffix(".internal") || !host.contains(".")
    }
}

public struct PairingClaim: Decodable, Sendable, Hashable {
    public var claimId: ID
    public var pollToken: String
    public var expiresAt: Date?
}

public struct PairingStatus: Decodable, Sendable {
    /// pending, approved, denied or expired.
    public var status: String
    public var auth: AuthResult?
    /// Zero-access: the account key, sealed by the approving device to the key this device claimed with.
    public var sealedAccountKey: String?
}

extension APIClient {
    /// `publicKey`: this device's key (base64), so the approving device can seal the account key to it.
    public func claimPairing(code: String, deviceName: String, publicKey: String? = nil) async throws -> PairingClaim {
        var body = ["code": code, "client": APIClient.clientKind, "deviceName": deviceName]
        if let publicKey { body["publicKey"] = publicKey }
        return try await send("POST", "/api/v1/pairing/claim", json: body)
    }

    public func pairingStatus(_ claim: PairingClaim) async throws -> PairingStatus {
        try await send("GET", "/api/v1/pairing/claims/\(Self.escape(claim.claimId))", query: [.init(name: "pollToken", value: claim.pollToken)])
    }
}
