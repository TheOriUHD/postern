import CryptoKit
import Foundation
import Security

/// The Hub's browser sign-in for native apps (protocol "Mobile sign in through the browser",
/// hub/internal/platform/applogin.go):
///
/// 1. The app opens `{hub}/app-login?redirect_uri=postern://auth&state=S&code_challenge=C
///    &code_challenge_method=S256&client=desktop&device_name=N` in a browser session.
/// 2. The Hub's page signs the user in, asks for consent and redirects to
///    `postern://auth?code=…&state=…[&edge=…]`.
/// 3. The app exchanges code + verifier at `POST {hub}/api/v1/auth/app-token` for a device token.
public enum HubSignIn {
    public static let callbackScheme = "postern"
    public static let redirectURI = "postern://auth"

    public struct PKCE: Sendable, Hashable {
        public var verifier: String
        public var challenge: String
        public var state: String

        public static func make() -> PKCE {
            let verifier = base64url(random(32))
            return PKCE(verifier: verifier, challenge: challenge(for: verifier), state: base64url(random(16)))
        }

        public static func challenge(for verifier: String) -> String {
            base64url(Data(SHA256.hash(data: Data(verifier.utf8))))
        }
    }

    public enum Redirect: Equatable, Sendable {
        case code(String, edgeHeaders: [String: String]?)
        case denied
        case stateMismatch
        case invalid(String?)
    }

    /// Normalises what the user typed: "mail.example.com" → "https://mail.example.com".
    /// Plain http is accepted only for this computer and `.local`/`.test` names (development).
    public static func normalizeHubAddress(_ input: String) -> URL? {
        var s = input.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !s.isEmpty else { return nil }
        if !s.contains("://") {
            let host = s.split(separator: "/").first.map(String.init) ?? s
            s = (isLocalHost(host) ? "http://" : "https://") + s
        }
        guard var c = URLComponents(string: s), let scheme = c.scheme?.lowercased(), let host = c.host, !host.isEmpty else { return nil }
        guard scheme == "https" || (scheme == "http" && isLocalHost(host)) else { return nil }
        c.scheme = scheme
        c.host = host.lowercased()
        c.query = nil
        c.fragment = nil
        c.user = nil
        c.password = nil
        while c.path.hasSuffix("/") { c.path.removeLast() }
        return c.url
    }

    static func isLocalHost(_ hostPort: String) -> Bool {
        var host = hostPort.lowercased()
        if host.hasPrefix("[") { host = String(host.dropFirst().prefix { $0 != "]" }) }
        else if let i = host.firstIndex(of: ":") { host = String(host[..<i]) }
        return host == "localhost" || host == "127.0.0.1" || host == "::1" || host.hasSuffix(".localhost") || host.hasSuffix(".test") || host.hasSuffix(".local")
    }

    /// `deviceKey`: this device's public key; the page seals the account key to it (zero-access).
    public static func loginURL(hub: URL, pkce: PKCE, deviceName: String, deviceKey: DeviceKey? = nil) -> URL {
        var c = URLComponents(url: hub, resolvingAgainstBaseURL: false)!
        c.path = (c.path.hasSuffix("/") ? String(c.path.dropLast()) : c.path) + "/app-login"
        c.queryItems = [
            .init(name: "redirect_uri", value: redirectURI),
            .init(name: "state", value: pkce.state),
            .init(name: "code_challenge", value: pkce.challenge),
            .init(name: "code_challenge_method", value: "S256"),
            .init(name: "client", value: APIClient.clientKind),
            .init(name: "device_name", value: deviceName),
        ]
        if let deviceKey { c.queryItems?.append(.init(name: "device_key", value: deviceKey.publicKeyBase64URL)) }
        return c.url!
    }

    /// Parses `postern://auth?code=…&state=…[&edge=…]` (or the legacy `mailclient://auth`).
    public static func parseRedirect(_ url: URL, expectedState: String) -> Redirect {
        guard let scheme = url.scheme?.lowercased(), scheme == "postern" || scheme == "mailclient", url.host()?.lowercased() == "auth",
              let items = URLComponents(url: url, resolvingAgainstBaseURL: false)?.queryItems else {
            return .invalid(nil)
        }
        func value(_ name: String) -> String? { items.first { $0.name == name }?.value }
        guard value("state") == expectedState else { return .stateMismatch }
        if let err = value("error") {
            return err == "access_denied" ? .denied : .invalid(value("error_description") ?? err)
        }
        guard let code = value("code"), !code.isEmpty else { return .invalid(nil) }
        return .code(code, edgeHeaders: decodeEdgeHeaders(value("edge")))
    }

    /// The `edge` parameter: base64url(JSON {header: value}); invalid values are ignored.
    public static func decodeEdgeHeaders(_ raw: String?) -> [String: String]? {
        guard let raw, !raw.isEmpty, let data = base64urlDecode(raw),
              let h = try? JSONDecoder().decode([String: String].self, from: data), !h.isEmpty, h.count <= 4 else { return nil }
        let token = CharacterSet(charactersIn: "!#$%&'*+-.^_`|~0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ")
        for (k, v) in h {
            if k.isEmpty || k.unicodeScalars.contains(where: { !token.contains($0) }) { return nil }
            if v.isEmpty || v.count > 4096 || v.unicodeScalars.contains(where: { $0.value < 0x20 || $0.value == 0x7f }) { return nil }
        }
        return h
    }

    /// Exchanges the code for a device token.
    public static func exchange(hub: URL, code: String, verifier: String, edgeHeaders: [String: String]?) async throws -> AuthResult {
        struct Body: Encodable { var code: String; var codeVerifier: String }
        let api = APIClient(baseURL: hub, token: nil, edgeHeaders: edgeHeaders ?? [:])
        let auth: AuthResult = try await api.send("POST", "/api/v1/auth/app-token", json: Body(code: code, codeVerifier: verifier))
        guard let token = auth.token, !token.isEmpty else {
            throw APIError.decoding("the Hub answered without a token for \(EngineHost.thisDevice); update the Hub")
        }
        return auth
    }

    // MARK: helpers

    static func random(_ n: Int) -> Data {
        var bytes = [UInt8](repeating: 0, count: n)
        let status = SecRandomCopyBytes(kSecRandomDefault, n, &bytes)
        precondition(status == errSecSuccess, "SecRandomCopyBytes failed")
        return Data(bytes)
    }

    static func base64url(_ d: Data) -> String {
        d.base64EncodedString().replacingOccurrences(of: "+", with: "-").replacingOccurrences(of: "/", with: "_").replacingOccurrences(of: "=", with: "")
    }

    static func base64urlDecode(_ s: String) -> Data? {
        var b = s.replacingOccurrences(of: "-", with: "+").replacingOccurrences(of: "_", with: "/")
        while b.count % 4 != 0 { b += "=" }
        return Data(base64Encoded: b)
    }
}
