import Foundation

public enum APIError: Error, LocalizedError, Sendable, Equatable {
    /// The server answered with an error body (protocol ApiErrorBody).
    case server(status: Int, code: String, message: String)
    /// Not an HTTP answer at all (offline, refused, timed out) — on every route that was tried.
    case transport(String)
    /// An answer this build could not read.
    case decoding(String)
    /// An access gateway (Cloudflare Access) sent its sign-in page instead of the Hub's answer.
    case gateway

    public var errorDescription: String? {
        switch self {
        case .server(423, "locked", _): String(localized: "Open Postern on your iPhone to unlock your mail.")
        case let .server(status, code, message): Self.words(status: status, code: code, message: message)
        case .transport: String(localized: "Can't reach your Hub.")
        case .decoding: String(localized: "Your Hub sent an answer this watch can't read.")
        case .gateway: String(localized: "An access gateway in front of your Hub turned the watch away.")
        }
    }

    private static func words(status: Int, code: String, message: String) -> String {
        if !message.isEmpty { return message }
        if code.hasPrefix("http_"), status >= 500 { return String(localized: "Your Hub isn't answering. Try again in a moment.") }
        return String(localized: "Something went wrong. Try again.")
    }

    public var status: Int? {
        if case .server(let s, _, _) = self { return s }
        return nil
    }

    /// Zero-access: the Hub keeps the mail locked until one of the user's devices unlocks it. The
    /// watch never holds the key: the iPhone (or another device) has to.
    public var isLocked: Bool {
        if case .server(423, "locked", _) = self { return true }
        return false
    }

    /// The session is gone (revoked on another device, expired): the watch must be set up again.
    public var isUnauthorized: Bool { status == 401 }

    /// No answer from the Hub at all.
    public var isUnreachable: Bool {
        if case .transport = self { return true }
        return false
    }
}

/// How a request reached the Hub.
public enum Route: String, Sendable, Equatable {
    /// The watch's own network connection (Wi-Fi, cellular, or the phone's Bluetooth link).
    case direct
    /// Relayed by the Postern app on the paired iPhone (WatchConnectivity).
    case phone
}

/// An answer from the Hub and the way it came.
public struct HubResponse: Sendable {
    public var status: Int
    public var body: Data
    public var route: Route

    public init(status: Int, body: Data, route: Route) {
        self.status = status
        self.body = body
        self.route = route
    }
}

/// Sends a prepared request to the Hub. The watch app uses a transport that tries its own
/// connection first and falls back to the phone; tests use a fake.
public protocol HubTransport: Sendable {
    func send(_ request: URLRequest) async throws -> HubResponse
}

/// The watch's own connection. Ephemeral: no cookies, no cache, never follows a redirect (the API
/// never redirects; following one could hand the token to another host).
public final class URLSessionTransport: HubTransport {
    let session: URLSession

    public init(timeout: TimeInterval = 20) {
        let config = URLSessionConfiguration.ephemeral
        config.timeoutIntervalForRequest = timeout
        config.timeoutIntervalForResource = timeout * 2
        config.httpCookieStorage = nil
        config.httpShouldSetCookies = false
        config.urlCache = nil
        config.requestCachePolicy = .reloadIgnoringLocalCacheData
        config.waitsForConnectivity = false
        session = URLSession(configuration: config, delegate: NoRedirects(), delegateQueue: nil)
    }

    public func send(_ request: URLRequest) async throws -> HubResponse {
        let data: Data
        let response: URLResponse
        do {
            (data, response) = try await session.data(for: request)
        } catch let e as URLError where e.code == .cancelled {
            throw CancellationError()
        } catch {
            throw APIError.transport(error.localizedDescription)
        }
        guard let http = response as? HTTPURLResponse else { throw APIError.transport(String(localized: "No HTTP answer")) }
        return HubResponse(status: http.statusCode, body: data, route: .direct)
    }
}

final class NoRedirects: NSObject, URLSessionTaskDelegate, Sendable {
    func urlSession(_ session: URLSession, task: URLSessionTask, willPerformHTTPRedirection response: HTTPURLResponse, newRequest request: URLRequest) async -> URLRequest? {
        nil
    }
}

/// Typed client for the parts of the Hub API (packages/protocol) the watch uses. Every request
/// carries the bearer token, the CSRF header and the access-gateway headers.
public final class APIClient: Sendable {
    /// The watch's client kind (protocol ClientKind "watchos"), sent as the X-MC-Client header. Its
    /// session is a companion of the iPhone (POST /devices/current/companions); against an older Hub
    /// the phone pairs it as an "ios" device instead, and the header's value doesn't matter there.
    public static let clientKind = "watchos"

    public let baseURL: URL
    public let token: String
    let edgeHeaders: [String: String]
    let transport: any HubTransport

    public init(baseURL: URL, token: String, edgeHeaders: [String: String] = [:], transport: any HubTransport) {
        self.baseURL = baseURL
        self.token = token
        self.edgeHeaders = edgeHeaders
        self.transport = transport
    }

    // MARK: Requests

    public func url(_ path: String, query: [URLQueryItem] = []) -> URL {
        var c = URLComponents(url: baseURL, resolvingAgainstBaseURL: false)!
        let base = c.percentEncodedPath.hasSuffix("/") ? String(c.percentEncodedPath.dropLast()) : c.percentEncodedPath
        // `path` is already escaped (ids go through `escape`): keep its escapes as they are.
        c.percentEncodedPath = base + path
        let q = query.filter { $0.value != nil }
        c.queryItems = q.isEmpty ? nil : q
        return c.url!
    }

    public func request(_ method: String, _ path: String, query: [URLQueryItem] = [], body: Data? = nil) -> URLRequest {
        var r = URLRequest(url: url(path, query: query))
        r.httpMethod = method
        r.setValue(APIClient.clientKind, forHTTPHeaderField: "X-MC-Client")
        r.setValue("application/json", forHTTPHeaderField: "Accept")
        r.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        for (k, v) in edgeHeaders { r.setValue(v, forHTTPHeaderField: k) }
        if let body {
            r.httpBody = body
            r.setValue("application/json", forHTTPHeaderField: "Content-Type")
        }
        return r
    }

    /// The last route a request took, for the connection indicator.
    public func send<T: Decodable>(_ method: String, _ path: String, query: [URLQueryItem] = [], json: (any Encodable)? = nil, as: T.Type = T.self) async throws -> (T, Route) {
        let body = try json.map { try APIJSON.encoder().encode($0) }
        let res = try await perform(request(method, path, query: query, body: body))
        do {
            return (try APIJSON.decoder().decode(T.self, from: res.body), res.route)
        } catch {
            throw APIError.decoding("\(path): \(error)")
        }
    }

    func perform(_ req: URLRequest) async throws -> HubResponse {
        let res = try await transport.send(req)
        if (300...399).contains(res.status) { throw APIError.gateway }
        guard (200...299).contains(res.status) else {
            if let e = try? JSONDecoder().decode(APIErrorBody.self, from: res.body) {
                // Without `userText` (an older Hub, an internal error) a provider or internal message
                // can carry a server's or Go's own words: the watch says it itself.
                let own = e.error.userText != true && (e.error.code == "provider_error" || e.error.code == "internal")
                throw APIError.server(status: res.status, code: e.error.code, message: own ? "" : e.error.message)
            }
            // A gateway's HTML page in place of the API's JSON.
            if res.status == 403, String(decoding: res.body.prefix(512), as: UTF8.self).lowercased().contains("<html") { throw APIError.gateway }
            throw APIError.server(status: res.status, code: "http_\(res.status)", message: "")
        }
        return res
    }

    static func escape(_ s: String) -> String {
        s.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed.subtracting(CharacterSet(charactersIn: "/"))) ?? s
    }

    // MARK: Endpoints

    /// GET /auth/session: who this watch is signed in as (401 once revoked).
    public func session() async throws -> (SessionInfo, Route) {
        try await send("GET", "/api/v1/auth/session")
    }

    public func settings() async throws -> (Settings, Route) {
        try await send("GET", "/api/v1/settings")
    }

    public func mailboxes() async throws -> ([Mailbox], Route) {
        struct R: Decodable { var mailboxes: [Mailbox]? }
        let (r, route) = try await send("GET", "/api/v1/mailboxes", as: R.self)
        return (r.mailboxes ?? [], route)
    }

    public func counts() async throws -> (Counts, Route) {
        try await send("GET", "/api/v1/counts")
    }

    /// One page of a list. `view`: inbox, starred, search (with `search`), …
    public func threads(view: String, search: String? = nil, cursor: String? = nil, limit: Int = 25) async throws -> (ThreadPage, Route) {
        var q = [URLQueryItem(name: "view", value: view), URLQueryItem(name: "limit", value: String(limit))]
        if let search, view == "search" { q.append(.init(name: "q", value: search)) }
        if let cursor { q.append(.init(name: "cursor", value: cursor)) }
        return try await send("GET", "/api/v1/threads", query: q)
    }

    public func thread(_ id: ID) async throws -> (ThreadDetail, Route) {
        try await send("GET", "/api/v1/threads/\(Self.escape(id))")
    }

    /// The body with remote images blocked: the watch shows text only.
    public func body(messageId: ID) async throws -> (MessageBody, Route) {
        try await send("GET", "/api/v1/messages/\(Self.escape(messageId))/body", query: [.init(name: "remote", value: "block")])
    }

    /// POST /commands. Throws the first failed command's error.
    @discardableResult
    public func run(_ commands: [MailCommand], ids: [String]? = nil) async throws -> Route {
        struct Batch: Encodable { var commands: [[String: JSONValue]] }
        let batch = Batch(commands: commands.enumerated().map { i, c in c.json(id: ids?[safe: i] ?? UUID().uuidString.lowercased()) })
        let (result, route) = try await send("POST", "/api/v1/commands", json: batch, as: CommandBatchResult.self)
        if let failed = result.results.first(where: { !$0.ok }) {
            throw APIError.server(status: 200, code: failed.error?.code ?? "internal", message: failed.error?.message ?? String(localized: "The change couldn't be made."))
        }
        return route
    }

    public func templates() async throws -> ([MailTemplate], Route) {
        struct R: Decodable { var templates: [MailTemplate]? }
        let (r, route) = try await send("GET", "/api/v1/templates", as: R.self)
        return ((r.templates ?? []).sorted { $0.sortOrder < $1.sortOrder }, route)
    }

    /// Recipients, subject, quoted original and the identity Smart From picks for a reply.
    public func prefill(mode: ReplyMode, messageId: ID) async throws -> (DraftInput, Route) {
        struct Body: Encodable { var mode: String; var messageId: String }
        return try await send("POST", "/api/v1/compose/prefill", json: Body(mode: mode.rawValue, messageId: messageId))
    }

    public func createDraft(_ input: DraftInput) async throws -> (Draft, Route) {
        try await send("POST", "/api/v1/drafts", json: input)
    }

    /// Queues a saved draft; the Hub sends it after the account's undo window.
    public func sendDraft(_ id: ID, _ request: SendRequest = SendRequest()) async throws -> (OutboxItem, Route) {
        try await send("POST", "/api/v1/drafts/\(Self.escape(id))/send", json: request)
    }

    /// Calls a queued message back (undo send); it returns to the drafts.
    public func cancelOutbox(_ id: ID) async throws {
        _ = try await perform(request("POST", "/api/v1/outbox/\(Self.escape(id))/cancel"))
    }

    /// Deletes a draft (after an undone send, so nothing lingers in Drafts).
    public func deleteDraft(_ id: ID) async throws {
        _ = try await perform(request("DELETE", "/api/v1/drafts/\(Self.escape(id))"))
    }

    /// Revokes this watch's session.
    public func logout() async throws {
        _ = try await perform(request("POST", "/api/v1/auth/logout"))
    }
}

extension Array {
    subscript(safe i: Int) -> Element? { indices.contains(i) ? self[i] : nil }
}
