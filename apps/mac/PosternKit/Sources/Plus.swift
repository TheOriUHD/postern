import Foundation
import Observation

/// Postern+ (the hosted Hub): signing in through the browser and the hosted-mode checks.
/// The same logic as packages/core/src/plus.ts (contract: docs/dev/private/PLUS-CONTRACTS.md,
/// "App sign-in through the browser").
///
/// 1. The app makes a PKCE verifier + S256 challenge, a random `state` and its P-256 device key.
/// 2. It opens `<portal>/app/connect?client=…&device=…&redirect_uri=postern://plus-callback
///    &code_challenge=…&code_challenge_method=S256&public_key=…&state=…&lang=…` in the browser.
/// 3. The portal signs the user in (or up) and hands over to their Hub, which runs its app-login
///    flow and redirects to `postern://plus-callback?hub=<hub>&code=…&state=…[&edge=…]`.
/// 4. The app checks `state` and the Hub address, then redeems `code` + verifier at
///    `<hub>/api/v1/auth/app-token`, exactly like the Hub's own browser sign-in.
public enum PlusSignIn {
    public static let defaultPortal = URL(string: "https://plus.posternmail.app")!
    public static let redirectURI = "postern://plus-callback"
    public static let callbackHost = "plus-callback"
    /// `ASWebAuthenticationSession`'s callback scheme.
    public static let callbackScheme = HubSignIn.callbackScheme
    /// Development override: environment `POSTERN_PLUS_URL`, then this UserDefaults key.
    public static let portalDefaultsKey = "PosternPlusURL"

    /// The `client` this app sends.
    #if os(macOS)
    public static let client = "mac"
    #else
    public static let client = "ios"
    #endif

    // MARK: Portal

    /// The portal this build talks to (environment, then UserDefaults, else the default).
    public static var portal: URL {
        let env = ProcessInfo.processInfo.environment["POSTERN_PLUS_URL"]
        if let env, !env.trimmingCharacters(in: .whitespaces).isEmpty { return portalURL(configured: env) }
        return portalURL(configured: UserDefaults.standard.string(forKey: portalDefaultsKey))
    }

    /// The portal's origin from a configured value ("" or invalid → the default). Only https, or
    /// plain http on this computer (development).
    public static func portalURL(configured: String?) -> URL {
        let raw = (configured ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        guard !raw.isEmpty, let c = URLComponents(string: raw), let scheme = c.scheme?.lowercased(),
              let host = c.host, !host.isEmpty else { return defaultPortal }
        guard scheme == "https" || (scheme == "http" && isLocalHost(host)) else { return defaultPortal }
        return origin(scheme: scheme, host: host, port: c.port) ?? defaultPortal
    }

    /// The portal page that finishes deleting the account in the browser.
    public static func deletePageURL(portal: URL = PlusSignIn.portal) -> URL {
        portal.appending(path: "delete")
    }

    // MARK: Connect URL

    /// "de" when the app shows German, else "en".
    public static var uiLanguage: String {
        let first = Bundle.main.preferredLocalizations.first ?? Locale.preferredLanguages.first ?? "en"
        return first.lowercased().hasPrefix("de") ? "de" : "en"
    }

    /// The portal page that starts an app sign-in. `publicKey`: the device key as the Hub's
    /// app-login takes `device_key` (base64url of the 65-byte uncompressed point).
    public static func connectURL(portal: URL = PlusSignIn.portal, deviceName: String, pkce: HubSignIn.PKCE,
                                  publicKey: String?, lang: String = PlusSignIn.uiLanguage) -> URL {
        var params: [(String, String)] = [
            ("client", client),
            ("device", deviceName),
            ("redirect_uri", redirectURI),
            ("code_challenge", pkce.challenge),
            ("code_challenge_method", "S256"),
        ]
        if let publicKey, !publicKey.isEmpty { params.append(("public_key", publicKey)) }
        params.append(("state", pkce.state))
        params.append(("lang", lang == "de" ? "de" : "en"))
        var c = URLComponents(url: portalURL(configured: portal.absoluteString), resolvingAgainstBaseURL: false)!
        c.path = "/app/connect"
        // Strict encoding (like URLSearchParams): "+", ":" and "/" in values are escaped too.
        c.percentEncodedQuery = params.map { "\($0.0)=\(formEncode($0.1))" }.joined(separator: "&")
        return c.url!
    }

    static func formEncode(_ s: String) -> String {
        s.addingPercentEncoding(withAllowedCharacters: CharacterSet(charactersIn: "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-._~")) ?? s
    }

    /// The locale for dates next to Postern+ text: the app's language, the user's region.
    public static var uiLocale: Locale {
        let lang = uiLanguage
        if Locale.current.language.languageCode?.identifier == lang { return .current }
        if let region = Locale.current.region?.identifier { return Locale(identifier: "\(lang)_\(region)") }
        return Locale(identifier: lang)
    }

    /// "18 Jan 2027" / "18.01.2027": a date in the app's language (medium style).
    public static func formatDate(_ date: Date) -> String {
        date.formatted(Date.FormatStyle(date: .abbreviated, time: .omitted, locale: uiLocale))
    }

    // MARK: Callback

    public enum Callback: Equatable, Sendable {
        case code(hub: URL, code: String, edgeHeaders: [String: String]?)
        case denied
        case stateMismatch
        case badHub
        case invalid(String?)
    }

    /// True for `postern://plus-callback…` (any query).
    public static func isCallback(_ url: URL) -> Bool {
        url.scheme?.lowercased() == "postern" && url.host()?.lowercased() == callbackHost
            && (url.path().isEmpty || url.path() == "/")
    }

    /// Reads `postern://plus-callback?hub=…&code=…&state=…[&edge=…]` (or `error=access_denied`).
    /// The state is checked first, then an error, then the code, then the Hub.
    public static func parseCallback(_ url: URL, expectedState: String, portal: URL = PlusSignIn.portal) -> Callback {
        guard isCallback(url), let c = URLComponents(url: url, resolvingAgainstBaseURL: false) else { return .invalid(nil) }
        let items = c.queryItems ?? []
        func value(_ name: String) -> String? { items.first { $0.name == name }?.value }
        guard !expectedState.isEmpty, value("state") == expectedState else { return .stateMismatch }
        if let error = value("error"), !error.isEmpty {
            return error == "access_denied" ? .denied : .invalid(value("error_description"))
        }
        guard let code = value("code"), !code.isEmpty else { return .invalid(nil) }
        guard let hub = allowedHub(value("hub"), portal: portal) else { return .badHub }
        return .code(hub: hub, code: code, edgeHeaders: HubSignIn.decodeEdgeHeaders(value("edge")))
    }

    /// The Hub address from a callback, normalised to its origin, or nil when it isn't a Postern+
    /// Hub of this portal: `https://<id>.hub.<portal's parent domain>` (portal
    /// plus.posternmail.app → *.hub.posternmail.app). A portal on this computer (development)
    /// accepts Hubs on this computer.
    public static func allowedHub(_ hub: String?, portal: URL) -> URL? {
        guard let hub, !hub.isEmpty, let u = URLComponents(string: hub), let scheme = u.scheme?.lowercased(),
              let rawHost = u.host, !rawHost.isEmpty else { return nil }
        let p = portalURL(configured: portal.absoluteString)
        guard let portalHost = p.host()?.lowercased() else { return nil }
        if u.user != nil || u.password != nil || u.query != nil || u.fragment != nil { return nil }
        if !(u.path.isEmpty || u.path == "/") { return nil }
        let host = rawHost.lowercased()
        if isLocalHost(portalHost) {
            guard isLocalHost(host), scheme == "http" || scheme == "https" else { return nil }
            return origin(scheme: scheme, host: host, port: u.port)
        }
        guard scheme == "https", u.port == nil else { return nil }
        let parent = portalHost.split(separator: ".").dropFirst().joined(separator: ".")
        guard parent.contains(".") else { return nil }
        let suffix = ".hub.\(parent)"
        guard host.hasSuffix(suffix) else { return nil }
        let label = String(host.dropLast(suffix.count))
        guard isHostLabel(label) else { return nil }
        return origin(scheme: "https", host: host, port: nil)
    }

    /// One DNS label: letters, digits and inner hyphens, at most 63 characters.
    static func isHostLabel(_ s: String) -> Bool {
        guard (1...63).contains(s.count), s.first != "-", s.last != "-" else { return false }
        return s.unicodeScalars.allSatisfy { ("a"..."z").contains($0) || ("0"..."9").contains($0) || $0 == "-" }
    }

    /// The same hosts as the TypeScript `isLocalHost` (no `.local`: a Postern+ Hub is never one).
    public static func isLocalHost(_ host: String) -> Bool {
        var h = host.lowercased()
        if h.hasPrefix("["), h.hasSuffix("]") { h = String(h.dropFirst().dropLast()) }
        return h == "localhost" || h == "127.0.0.1" || h == "::1" || h.hasSuffix(".localhost") || h.hasSuffix(".test")
    }

    static func origin(scheme: String, host: String, port: Int?) -> URL? {
        var h = host.lowercased()
        if h.contains(":"), !h.hasPrefix("[") { h = "[\(h)]" }
        return URL(string: "\(scheme)://\(h)\(port.map { ":\($0)" } ?? "")")
    }

    // MARK: Finishing

    /// Why a Postern+ sign-in didn't finish, for the app's own words.
    public enum Failure: Error, Equatable, Sendable {
        case denied
        case stateMismatch
        case badHub
        /// The code was refused (expired or used): start again from the app.
        case expired
        /// Postern+ or the Hub couldn't be reached.
        case offline
        case other(String?)
    }

    /// Checks the browser's answer, redeems the code at the Hub and signs `session` in (and, with
    /// the account key in the answer, unlocked). Throws `Failure`.
    @MainActor
    public static func finish(callback: URL, pkce: HubSignIn.PKCE, portal: URL = PlusSignIn.portal,
                              session: AppSession, finishing: () -> Void = {}) async throws {
        switch parseCallback(callback, expectedState: pkce.state, portal: portal) {
        case .denied: throw Failure.denied
        case .stateMismatch: throw Failure.stateMismatch
        case .badHub: throw Failure.badHub
        case .invalid(let message): throw Failure.other(message)
        case .code(let hub, let code, let edgeHeaders):
            finishing()
            let auth: AuthResult
            do {
                auth = try await HubSignIn.exchange(hub: hub, code: code, verifier: pkce.verifier, edgeHeaders: edgeHeaders)
            } catch let e as APIError {
                throw failure(e)
            }
            let edge = auth.edgeHeaders ?? edgeHeaders
            // Best effort: the Hub's name for the window titles.
            let hubName = try? await APIClient(baseURL: hub, token: nil, edgeHeaders: edge ?? [:]).info().name
            do {
                try await session.signedIn(hub: hub, auth: auth, edgeHeaders: edge, hubName: hubName)
            } catch let e as APIError {
                throw failure(e)
            } catch {
                throw Failure.other(error.localizedDescription)
            }
        }
    }

    static func failure(_ e: APIError) -> Failure {
        switch e {
        case .transport: .offline
        case .server(let status, let code, let message):
            status == 400 || code == "invalid_grant" || code == "invalid_code" ? .expired : .other(message.isEmpty ? nil : message)
        case .gateway, .decoding: .other(e.localizedDescription)
        }
    }
}

// MARK: - Hosted status

/// GET /api/v1/plus: the Postern+ account behind this Hub (Postern+ Hubs only).
public struct PlusStatus: Codable, Sendable, Hashable {
    public enum Plan: String, Codable, Sendable {
        case plus, family
        public init(from decoder: Decoder) throws {
            self = Plan(rawValue: try decoder.singleValueContainer().decode(String.self)) ?? .plus
        }
        /// The product name (never translated).
        public var displayName: String { self == .family ? "Postern+ Family" : "Postern+" }
    }

    public enum Status: String, Codable, Sendable {
        case trial, active, pastDue = "past_due", canceled, readOnly = "read_only"
        public init(from decoder: Decoder) throws {
            self = Status(rawValue: try decoder.singleValueContainer().decode(String.self)) ?? .active
        }
    }

    public enum Role: String, Codable, Sendable {
        case owner, member
        public init(from decoder: Decoder) throws {
            self = Role(rawValue: try decoder.singleValueContainer().decode(String.self)) ?? .member
        }
    }

    public var hosted: Bool
    public var portalUrl: String
    public var plan: Plan
    /// Nothing is sold (free beta): show no plan and no billing status.
    public var free: Bool?
    public var status: Status
    public var trialEndsAt: Date?
    public var periodEndsAt: Date?
    public var role: Role

    public init(hosted: Bool = true, portalUrl: String, plan: Plan, status: Status, trialEndsAt: Date? = nil, periodEndsAt: Date? = nil, role: Role) {
        self.hosted = hosted
        self.portalUrl = portalUrl
        self.plan = plan
        self.status = status
        self.trialEndsAt = trialEndsAt
        self.periodEndsAt = periodEndsAt
        self.role = role
    }

    /// The portal page "Manage account" opens: the Hub's answer when it is a valid portal address,
    /// else this build's portal.
    public var portal: URL {
        guard let u = URL(string: portalUrl), let scheme = u.scheme?.lowercased(), let host = u.host(), !host.isEmpty,
              scheme == "https" || (scheme == "http" && PlusSignIn.isLocalHost(host)) else { return PlusSignIn.portal }
        return u
    }

    /// The portal origin (for `/delete`).
    public var portalOrigin: URL { PlusSignIn.portalURL(configured: portal.absoluteString) }
}

/// POST /api/v1/plus/delete-account → 202.
public struct PlusDeleteResult: Decodable, Sendable, Hashable {
    public var deletesAt: Date
    /// The portal page that shows the deletion (and where it can be finished in the browser).
    public var manageUrl: String
}

/// The Hub wants proof it is still the user (403 `reauth_required`). `password`: a password can
/// confirm; otherwise a 2FA code or the browser.
public struct PlusStepUp: Error, LocalizedError, Sendable, Equatable {
    public var password: Bool
    public var message: String
    public var errorDescription: String? { message }

    public init(password: Bool, message: String) {
        self.password = password
        self.message = message
    }

    /// The step-up request in an answer of the Hub, or nil.
    init?(status: Int, body: Data) {
        struct Answer: Decodable {
            struct Inner: Decodable {
                struct Details: Decodable { var password: Bool? }
                var code: String
                var message: String
                var details: Details?
            }
            var error: Inner
        }
        guard status == 403, let e = try? JSONDecoder().decode(Answer.self, from: body).error, e.code == "reauth_required" else { return nil }
        self.init(password: e.details?.password == true, message: e.message)
    }

    /// The step-up request in `error`, or nil.
    public static func from(_ error: Error) -> PlusStepUp? {
        if let s = error as? PlusStepUp { return s }
        if case .server(_, "reauth_required", let message)? = error as? APIError { return PlusStepUp(password: false, message: message) }
        return nil
    }
}

extension APIClient {
    /// The Postern+ account behind this Hub, or nil on a self-hosted Hub (404) or one too old to
    /// know it (405).
    public func plusStatus() async throws -> PlusStatus? {
        do {
            let s: PlusStatus = try await send("GET", "/api/v1/plus")
            return s.hosted ? s : nil
        } catch let e as APIError where e.status == 404 || e.status == 405 {
            return nil
        }
    }

    /// Deletes the Postern+ account (owner) or this user (family member). Throws `PlusStepUp`
    /// when the Hub wants the password or a 2FA code first.
    public func plusDeleteAccount(password: String? = nil, code: String? = nil) async throws -> PlusDeleteResult {
        struct Body: Encodable { var password: String?; var code: String? }
        let body = try APIJSON.encoder().encode(Body(password: password, code: code))
        let (data, http) = try await performRaw(request("POST", "/api/v1/plus/delete-account", body: body))
        if let step = PlusStepUp(status: http.statusCode, body: data) { throw step }
        try check(data, http)
        do {
            return try APIJSON.decoder().decode(PlusDeleteResult.self, from: data)
        } catch {
            throw APIError.decoding("/api/v1/plus/delete-account: \(error)")
        }
    }
}

// MARK: - Deleting the account

/// Deleting the Postern+ account (owner) or leaving the family plan (member), with the Hub's
/// step-up: `{}` first; on `reauth_required` the password (when it can confirm) or a 2FA code,
/// with the browser (`<portal>/delete`) as the way out. The app shows each step in its own words.
@MainActor
@Observable
public final class PlusAccountDeletion {
    public enum Proof: Equatable, Sendable {
        case password
        /// A 2FA code, or finish in the browser.
        case code
        /// Only the browser can finish it.
        case browserOnly
    }

    public enum Step: Equatable, Sendable {
        case idle
        case working
        case stepUp(Proof)
        case done(deletesAt: Date)
        case failed(String)
    }

    public private(set) var step: Step = .idle
    /// The Hub's words when a password or code was refused (shown under the field).
    public private(set) var stepUpMessage: String?
    public let status: PlusStatus
    private let api: APIClient
    private var askedForCode = false

    public init(status: PlusStatus, api: APIClient) {
        self.status = status
        self.api = api
    }

    public var isMember: Bool { status.role == .member }
    /// `<portal>/delete`, where the deletion can be finished in the browser.
    public var browserURL: URL { PlusSignIn.deletePageURL(portal: status.portalOrigin) }

    /// After the confirmation: asks the Hub with what this session has proved so far.
    public func start() async {
        askedForCode = false
        stepUpMessage = nil
        await send(password: nil, code: nil)
    }

    public func confirm(password: String) async {
        await send(password: password, code: nil)
    }

    public func confirm(code: String) async {
        askedForCode = true
        await send(password: nil, code: code.filter { !$0.isWhitespace })
    }

    /// Cancel, or the browser took over.
    public func reset() {
        step = .idle
        stepUpMessage = nil
        askedForCode = false
    }

    private func send(password: String?, code: String?) async {
        let before = step
        step = .working
        do {
            let r = try await api.plusDeleteAccount(password: password, code: code)
            stepUpMessage = nil
            step = .done(deletesAt: r.deletesAt)
        } catch let s as PlusStepUp {
            // Asked again after a password or code: say why under the field.
            stepUpMessage = (password != nil || code != nil) ? s.message : nil
            if s.password {
                step = .stepUp(.password)
            } else if askedForCode || before == .stepUp(.code) {
                // A second refusal without a password: only the browser is left.
                step = .stepUp(.browserOnly)
            } else {
                step = .stepUp(.code)
            }
        } catch is CancellationError {
            step = before
        } catch {
            step = .failed(error.localizedDescription)
        }
    }
}
