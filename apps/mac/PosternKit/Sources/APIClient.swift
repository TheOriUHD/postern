import Foundation

public enum APIError: Error, LocalizedError, Sendable, Equatable {
    /// The server answered with an error body (protocol ApiErrorBody).
    case server(status: Int, code: String, message: String)
    /// Not an HTTP answer at all (offline, refused, timed out).
    case transport(String)
    /// An answer this build could not read.
    case decoding(String)
    /// An access gateway (Cloudflare Access) sent its sign-in page instead of the Hub's answer.
    case gateway

    public var errorDescription: String? {
        switch self {
        case let .server(status, code, message): Self.words(status: status, code: code, message: message)
        // The system's and the decoder's own words stay in the case, for the log.
        case .transport: String(localized: "Can't connect right now. Check your connection and try again.")
        case .decoding: String(localized: "Your Hub sent an answer Postern can't read. Update Postern and your Hub, then try again.")
        case .gateway: String(localized: "An access gateway in front of the Hub turned this request away.")
        }
    }

    /// The server's own sentence (it writes in the user's language) when it is one; a plain
    /// sentence of ours in place of a status code, a protocol error or nothing.
    private static func words(status: Int, code: String, message: String) -> String {
        if let m = SettingsErrorText.plain(message) { return m }
        switch code {
        case "unauthorized": return String(localized: "You've been signed out. Sign in again to continue.")
        case "rate_limited": return String(localized: "Too many tries. Wait a minute, then try again.")
        case "too_large": return String(localized: "That's too large to send. Try something smaller.")
        default: break
        }
        if status == 429 { return String(localized: "Too many tries. Wait a minute, then try again.") }
        if code.hasPrefix("http_"), status >= 500 { return String(localized: "Your Hub isn't answering. Try again in a moment.") }
        if status >= 500 || code == "internal" { return String(localized: "Something went wrong on your Hub. Try again in a moment.") }
        return String(localized: "Something went wrong. Try again.")
    }

    public var status: Int? {
        if case .server(let s, _, _) = self { return s }
        return nil
    }

    public var isUnauthorized: Bool { status == 401 }

    /// Worth asking again: no answer, or the Hub or what stands before it is busy or restarting.
    public var isPassing: Bool {
        if case .transport = self { return true }
        guard let status else { return false }
        return status == 429 || (status >= 500 && status != 501)
    }
}

/// Typed client for the Hub API as served by the in-app engine (or a Hub).
///
/// Every request carries `X-MC-Client` (the CSRF header the protocol requires on every
/// non-GET) and, when known, `Authorization: Bearer`.
public final class APIClient: Sendable {
    #if os(macOS)
    public static let clientKind = "desktop"
    #else
    public static let clientKind = "ios"
    #endif

    /// The system's preferred languages as an Accept-Language header ("de-DE, en-US;q=0.9").
    static let acceptLanguage: String = {
        let langs = Locale.preferredLanguages.prefix(5)
        guard !langs.isEmpty else { return "en" }
        return langs.enumerated().map { i, l in i == 0 ? l : "\(l);q=0.\(9 - i)" }.joined(separator: ", ")
    }()

    public let baseURL: URL
    public let token: String?
    let edgeHeaders: [String: String]
    let session: URLSession

    public init(baseURL: URL, token: String?, edgeHeaders: [String: String] = [:], session: URLSession? = nil) {
        self.baseURL = baseURL
        self.token = token
        self.edgeHeaders = edgeHeaders
        if let session {
            self.session = session
        } else {
            let config = URLSessionConfiguration.ephemeral
            config.timeoutIntervalForRequest = 30
            config.httpCookieStorage = nil
            config.httpShouldSetCookies = false
            config.urlCache = nil
            config.requestCachePolicy = .reloadIgnoringLocalCacheData
            self.session = URLSession(configuration: config, delegate: NoRedirects(), delegateQueue: nil)
        }
    }

    // MARK: Requests

    public func url(_ path: String, query: [URLQueryItem] = []) -> URL {
        var c = URLComponents(url: baseURL, resolvingAgainstBaseURL: false)!
        let base = c.path.hasSuffix("/") ? String(c.path.dropLast()) : c.path
        c.path = base + path
        let q = query.filter { $0.value != nil }
        c.queryItems = q.isEmpty ? nil : q
        return c.url!
    }

    func request(_ method: String, _ path: String, query: [URLQueryItem] = [], body: Data? = nil) -> URLRequest {
        var r = URLRequest(url: url(path, query: query))
        r.httpMethod = method
        r.setValue(APIClient.clientKind, forHTTPHeaderField: "X-MC-Client")
        r.setValue("application/json", forHTTPHeaderField: "Accept")
        // The Hub writes its own text (notifications, reply and forward headers) in this
        // language and its dates in this time zone.
        r.setValue(APIClient.acceptLanguage, forHTTPHeaderField: "Accept-Language")
        r.setValue(TimeZone.current.identifier, forHTTPHeaderField: "X-MC-Time-Zone")
        if let token { r.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization") }
        for (k, v) in edgeHeaders { r.setValue(v, forHTTPHeaderField: k) }
        if let body {
            r.httpBody = body
            r.setValue("application/json", forHTTPHeaderField: "Content-Type")
        }
        return r
    }

    public func send<T: Decodable>(_ method: String, _ path: String, query: [URLQueryItem] = [], json: (any Encodable)? = nil, as: T.Type = T.self) async throws -> T {
        let body = try json.map { try APIJSON.encoder().encode($0) }
        let data = try await perform(request(method, path, query: query, body: body))
        do {
            return try APIJSON.decoder().decode(T.self, from: data)
        } catch {
            throw APIError.decoding("\(path): \(error)")
        }
    }

    /// For calls without a body in the answer (204).
    public func sendNoContent(_ method: String, _ path: String, json: (any Encodable)? = nil) async throws {
        let body = try json.map { try APIJSON.encoder().encode($0) }
        _ = try await perform(request(method, path, body: body))
    }

    func perform(_ req: URLRequest) async throws -> Data {
        let (data, http) = try await performRaw(req)
        try check(data, http)
        return data
    }

    /// The answer, whatever its status (callers that read an error's details themselves).
    func performRaw(_ req: URLRequest) async throws -> (Data, HTTPURLResponse) {
        let data: Data
        let response: URLResponse
        do {
            (data, response) = try await session.data(for: req)
        } catch let e as URLError where e.code == .cancelled {
            throw CancellationError()
        } catch {
            throw APIError.transport(error.localizedDescription)
        }
        guard let http = response as? HTTPURLResponse else { throw APIError.transport(String(localized: "No HTTP answer")) }
        if (300...399).contains(http.statusCode) {
            // The API never redirects; a redirect is a gateway's sign-in page.
            throw APIError.gateway
        }
        return (data, http)
    }

    /// Throws the error an answer that isn't a success carries.
    func check(_ data: Data, _ http: HTTPURLResponse) throws {
        guard (200...299).contains(http.statusCode) else {
            if let e = try? JSONDecoder().decode(APIErrorBody.self, from: data) {
                if http.statusCode == 423, e.error.code == "locked" {
                    NotificationCenter.default.post(name: .posternAccountLocked, object: self)
                }
                let words = SettingsErrorText.shown(code: e.error.code, message: e.error.message, userText: e.error.userText == true)
                throw APIError.server(status: http.statusCode, code: e.error.code, message: words ?? "")
            }
            throw APIError.server(status: http.statusCode, code: "http_\(http.statusCode)", message: "")
        }
    }

    // MARK: Endpoints

    public func info() async throws -> HubInfo {
        try await send("GET", "/api/v1/info")
    }

    public func bootstrap() async throws -> Bootstrap {
        try await send("GET", "/api/v1/sync/bootstrap")
    }

    public func changes(after cursor: Int64, limit: Int = 1000) async throws -> ChangesPage {
        try await send("GET", "/api/v1/sync/changes", query: [.init(name: "cursor", value: String(cursor)), .init(name: "limit", value: String(limit))])
    }

    public func counts() async throws -> Counts {
        try await send("GET", "/api/v1/counts")
    }

    public func threads(_ q: ThreadQuery, cursor: String? = nil, limit: Int = 50) async throws -> ThreadPage {
        var items = q.queryItems
        items.append(.init(name: "limit", value: String(limit)))
        if let cursor { items.append(.init(name: "cursor", value: cursor)) }
        return try await send("GET", "/api/v1/threads", query: items)
    }

    public func thread(_ id: ID) async throws -> ThreadDetail {
        try await send("GET", "/api/v1/threads/\(Self.escape(id))")
    }

    /// `remote`: nil = the user's setting and the sender's allow list; true = load remote images now.
    public func body(messageId: ID, loadRemote: Bool? = nil) async throws -> MessageBody {
        var q: [URLQueryItem] = []
        if let loadRemote { q.append(.init(name: "remote", value: loadRemote ? "load" : "block")) }
        return try await send("GET", "/api/v1/messages/\(Self.escape(messageId))/body", query: q)
    }

    @discardableResult
    public func run(_ commands: [MailCommand], ids: [String]? = nil, view: String? = nil) async throws -> CommandBatchResult {
        struct Batch: Encodable { var commands: [[String: JSONValue]] }
        let ids = ids ?? Self.commandIds(commands.count)
        let batch = Batch(commands: zip(commands, ids).map { command, id in
            var o = command.json(id: id)
            // Moving out of the Trash or Spam list moves what is there.
            if let view, command.type == "thread.moveToInbox" || command.type == "thread.move" { o["view"] = .string(view) }
            return o
        })
        let result: CommandBatchResult = try await send("POST", "/api/v1/commands", json: batch)
        if let failed = result.results.first(where: { !$0.ok }) {
            throw APIError.server(status: 200, code: failed.error?.code ?? "internal", message: failed.error?.message ?? String(localized: "The change couldn't be made."))
        }
        return result
    }

    /// Ids for a batch, for a caller that wants to take a command back later.
    public static func commandIds(_ count: Int) -> [String] {
        (0..<count).map { _ in UUID().uuidString.lowercased() }
    }

    /// Revokes this device's session (POST /api/v1/auth/logout → 204).
    public func logout() async throws {
        try await sendNoContent("POST", "/api/v1/auth/logout")
    }

    static func escape(_ s: String) -> String {
        s.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed.subtracting(CharacterSet(charactersIn: "/"))) ?? s
    }
}

/// The API never redirects; following one could send the bearer token to another host.
final class NoRedirects: NSObject, URLSessionTaskDelegate, Sendable {
    func urlSession(_ session: URLSession, task: URLSessionTask, willPerformHTTPRedirection response: HTTPURLResponse, newRequest request: URLRequest) async -> URLRequest? {
        nil
    }
}

/// What a thread list shows (GET /api/v1/threads parameters).
public struct ThreadQuery: Hashable, Sendable {
    /// ViewId: inbox, starred, snoozed, sent, archive, all, spam, trash, followups, screener,
    /// search, folder:<id>, tag:<id>.
    public var view: String
    public var space: ID?
    public var mailbox: ID?
    public var split: String?
    public var search: String?
    /// Capability "listPower" only (see `withListPower`): the order (nil = date, newest first),
    /// quick filters and message rows. Every distinct combination is a different list.
    public var sort: ListSort?
    public var order: ListOrder?
    public var filters: Set<QuickFilter> = []
    /// One row per message (conversations off).
    public var messageRows = false

    public init(view: String, space: ID? = nil, mailbox: ID? = nil, split: String? = nil, search: String? = nil) {
        self.view = view
        self.space = space
        self.mailbox = mailbox
        self.split = split
        self.search = search
    }

    /// The query with the list's order, quick filters and unit from the settings. Nothing is
    /// added unless the Hub has "listPower" (an older Hub would ignore or refuse it). Snoozed
    /// and Follow-ups always list conversations.
    public func withListPower(sort: ListSort, order: ListOrder, filters: Set<QuickFilter>, conversations: Bool, hasCapability: Bool) -> ThreadQuery {
        var q = self
        guard hasCapability else {
            q.sort = nil
            q.order = nil
            q.filters = []
            q.messageRows = false
            return q
        }
        q.sort = sort == .date ? nil : sort
        q.order = order == .desc ? nil : order
        q.filters = filters
        q.messageRows = !conversations && view != "snoozed" && view != "followups"
        return q
    }

    /// The sort in effect (date when none was asked for).
    public var effectiveSort: ListSort { sort ?? .date }
    public var effectiveOrder: ListOrder { order ?? .desc }
    /// Date, newest first: the order rows arriving from the change feed can be placed in.
    public var isDefaultOrder: Bool { effectiveSort == .date && effectiveOrder == .desc }

    var queryItems: [URLQueryItem] {
        var q = [URLQueryItem(name: "view", value: view)]
        if let space { q.append(.init(name: "space", value: space)) }
        if let mailbox { q.append(.init(name: "mailbox", value: mailbox)) }
        if let split, view == "inbox" { q.append(.init(name: "split", value: split)) }
        if let search, view == "search" { q.append(.init(name: "q", value: search)) }
        if let sort, sort != .date { q.append(.init(name: "sort", value: sort.rawValue)) }
        if let order, order != .desc { q.append(.init(name: "order", value: order.rawValue)) }
        if let f = QuickFilter.param(filters) { q.append(.init(name: "filter", value: f)) }
        if messageRows { q.append(.init(name: "unit", value: "message")) }
        return q
    }

    /// Would a thread with this summary appear in this list? Used to drop a thread from the
    /// list at once after an action; the server's answer remains the authority. Views that
    /// depend on folder roles are only judged when `folders` is given.
    public func mayContain(_ t: ThreadSummary, folders: FolderIndex? = nil) -> Bool {
        if let mailbox, !mailbox.split(separator: ",").contains(where: { t.mailboxIds.contains(String($0)) }) { return false }
        let snoozed = t.snoozedUntil.map { $0 > Date() } == true
        func inRole(_ r: FolderRole) -> Bool? { folders.map { $0.isIn(t, r) } }
        switch view {
        case "inbox":
            if !t.inInbox || snoozed || t.screened { return false }
            if let split, let c = InboxCategory(rawValue: split), t.category != c { return false }
            return true
        case "starred": return t.flagged
        case "snoozed": return snoozed
        case "followups": return t.followUpAt != nil
        case "screener": return t.screened && t.inInbox
        case "trash": return inRole(.trash) ?? true
        case "spam": return inRole(.spam) ?? true
        case "archive": return !t.inInbox && !(inRole(.trash) ?? false) && !(inRole(.spam) ?? false)
        case "all": return !(inRole(.trash) ?? false) && !(inRole(.spam) ?? false)
        case let v where v.hasPrefix("folder:"): return t.folderIds.contains(String(v.dropFirst(7)))
        case let v where v.hasPrefix("tag:"): return t.tagIds.contains(String(v.dropFirst(4)))
        default: return true
        }
    }
}
