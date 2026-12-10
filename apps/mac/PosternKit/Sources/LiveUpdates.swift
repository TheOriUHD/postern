import Foundation
import os

/// The engine's WebSocket (GET /api/v1/ws): authenticates with `{type:"auth", token}`, then
/// delivers "hello", "changes" hints and status messages. Reconnects with backoff until
/// stopped. Sends a ping every 30 s, as the protocol asks.
public final class LiveUpdates: Sendable {
    public enum Event: Sendable, Equatable {
        case connected
        case disconnected
        case message(ServerMessage)
    }

    private let url: URL
    private let token: String
    private let edgeHeaders: [String: String]
    private let handler: @Sendable (Event) async -> Void
    private let task = OSAllocatedUnfairLock<Task<Void, Never>?>(initialState: nil)
    private static let log = Logger(subsystem: "app.postern", category: "live")

    public init(baseURL: URL, token: String, edgeHeaders: [String: String] = [:], handler: @escaping @Sendable (Event) async -> Void) {
        var c = URLComponents(url: baseURL, resolvingAgainstBaseURL: false)!
        c.scheme = c.scheme == "https" ? "wss" : "ws"
        c.path = "/api/v1/ws"
        self.url = c.url!
        self.token = token
        self.edgeHeaders = edgeHeaders
        self.handler = handler
    }

    public func start() {
        task.withLock { t in
            t?.cancel()
            t = Task { [url, token, edgeHeaders, handler] in await Self.run(url: url, token: token, edgeHeaders: edgeHeaders, handler: handler) }
        }
    }

    /// Tries again at once instead of waiting out the backoff (back in front, the engine revived).
    /// Starting over while a connection is up would drop it, so the caller checks it is down.
    public func reconnectNow() {
        start()
    }

    public func stop() {
        task.withLock { t in
            t?.cancel()
            t = nil
        }
    }

    deinit { stop() }

    private static func run(url: URL, token: String, edgeHeaders: [String: String], handler: @escaping @Sendable (Event) async -> Void) async {
        let config = URLSessionConfiguration.ephemeral
        config.httpCookieStorage = nil
        let session = URLSession(configuration: config)
        defer { session.invalidateAndCancel() }
        var attempt = 0
        while !Task.isCancelled {
            var req = URLRequest(url: url)
            req.setValue(APIClient.clientKind, forHTTPHeaderField: "X-MC-Client")
            for (k, v) in edgeHeaders { req.setValue(v, forHTTPHeaderField: k) }
            let ws = session.webSocketTask(with: req)
            ws.resume()
            var gotHello = false
            do {
                let auth = try JSONSerialization.data(withJSONObject: ["type": "auth", "token": token])
                try await ws.send(.string(String(decoding: auth, as: UTF8.self)))
                let pinger = Task {
                    while !Task.isCancelled {
                        try? await Task.sleep(for: .seconds(30))
                        if Task.isCancelled { break }
                        try? await ws.send(.string(#"{"type":"ping"}"#))
                    }
                }
                defer { pinger.cancel() }
                while !Task.isCancelled {
                    let frame = try await ws.receive()
                    let data: Data
                    switch frame {
                    case .string(let s): data = Data(s.utf8)
                    case .data(let d): data = d
                    @unknown default: continue
                    }
                    guard let msg = ServerMessage.parse(data) else { continue }
                    if case .hello = msg {
                        gotHello = true
                        attempt = 0
                        await handler(.connected)
                    }
                    await handler(.message(msg))
                    if case .error(let code, _) = msg, code == "unauthorized" { break }
                }
            } catch {
                if !Task.isCancelled { log.info("websocket closed: \(error.localizedDescription, privacy: .public)") }
            }
            ws.cancel(with: .goingAway, reason: nil)
            if gotHello { await handler(.disconnected) }
            if Task.isCancelled { break }
            attempt += 1
            let delay = min(30.0, 0.5 * pow(2.0, Double(min(attempt, 6))))
            try? await Task.sleep(for: .seconds(delay))
        }
    }
}
