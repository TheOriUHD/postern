import CryptoKit
import Foundation
import os
#if canImport(Engine)
import Engine
#endif

/// Where the in-app engine listens and the random local token it accepts.
public struct EngineEndpoint: Sendable, Hashable {
    public var url: URL
    public var token: String
}

public enum EngineError: Error, LocalizedError, Sendable, Equatable {
    /// The Hub rejected this device's token; the engine wiped its data.
    case signedOut
    case startFailed(String)
    case badAnswer(String)
    case notLinked

    public var errorDescription: String? {
        switch self {
        case .signedOut: String(localized: "Your Hub signed \(EngineHost.thisDevice) out.")
        case .startFailed(let m): String(localized: "The mail engine couldn't start: \(m)")
        case .badAnswer(let m): String(localized: "The mail engine gave an unexpected answer (\(m)).")
        case .notLinked: String(localized: "This build doesn't include the mail engine.")
        }
    }
}

/// Engine.Status() as JSON.
public struct EngineRunState: Decodable, Sendable, Hashable {
    public var running: Bool
    public var url: String?
    public var signedOut: Bool
    public var hubOnline: Bool
    public var pendingChanges: Int
    /// Zero-access: the Hub keeps the account locked and the engine has no key that opens it yet.
    public var locked: Bool
    public var error: String?

    enum CodingKeys: String, CodingKey { case running, url, signedOut, hubOnline, pendingChanges, locked, error }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        running = try c.bool(.running)
        url = try c.decodeIfPresent(String.self, forKey: .url)
        signedOut = try c.bool(.signedOut)
        hubOnline = try c.bool(.hubOnline)
        pendingChanges = try c.int(.pendingChanges)
        locked = (try? c.decodeIfPresent(Bool.self, forKey: .locked)) ?? false
        error = try c.decodeIfPresent(String.self, forKey: .error)
    }

    public init(running: Bool, error: String?) {
        self.running = running
        self.url = nil
        self.signedOut = false
        self.hubOnline = false
        self.pendingChanges = 0
        self.locked = false
        self.error = error
    }
}

/// The configuration Engine.Start takes (hub/engine/engine.go startConfig).
public struct EngineConfig: Encodable, Sendable {
    public var hubUrl: String
    public var hubToken: String
    public var dataDir: String
    public var deviceName: String
    public var logLevel: String?
    public var edgeHeaders: [String: String]?
    /// "127.0.0.1:port" to come back on the address it had; nil picks a free one.
    public var listen: String?
    /// Zero-access: the account key K (base64), so the engine unlocks the Hub by itself.
    public var accountKey: String?

    public init(hubUrl: String, hubToken: String, dataDir: String, deviceName: String, logLevel: String? = nil, edgeHeaders: [String: String]? = nil,
                listen: String? = nil, accountKey: String? = nil) {
        self.hubUrl = hubUrl
        self.hubToken = hubToken
        self.dataDir = dataDir
        self.deviceName = deviceName
        self.logLevel = logLevel
        self.edgeHeaders = edgeHeaders
        self.listen = listen
        self.accountKey = accountKey
    }
}

/// Runs the Go mail engine (gomobile package `postern/hub/engine`, docs/dev/DIRECT-MODE.md §9)
/// inside the app process. The engine is a process-wide singleton; the Go calls block until
/// the local server is ready, so they run on a private serial queue, never the main thread.
public enum EngineHost {
    private static let queue = DispatchQueue(label: "app.postern.engine", qos: .userInitiated)
    static let log = Logger(subsystem: "app.postern", category: "engine")

    public static var isLinked: Bool {
        #if canImport(Engine)
        true
        #else
        false
        #endif
    }

    /// `~/Library/Containers/app.postern/Data/Library/Application Support/Postern/engine`
    /// inside the sandbox: one directory per Hub below it.
    public static var dataRoot: URL {
        let base = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
        return base.appendingPathComponent("Postern", isDirectory: true).appendingPathComponent("engine", isDirectory: true)
    }

    /// Short stable name for a Hub's data directory (as on the phone: sha256 of the lowercased URL).
    public static func hubKey(_ hubURL: String) -> String {
        let digest = SHA256.hash(data: Data(hubURL.lowercased().utf8))
        return digest.map { String(format: "%02x", $0) }.joined().prefix(20).description
    }

    /// How the sign-in messages name the device the app runs on.
    public static var thisDevice: String {
        #if os(macOS)
        String(localized: "this Mac", comment: "Fills 'Your Hub signed %@ out.' (accusative in German: diesen Mac)")
        #else
        String(localized: "this device", comment: "Fills 'Your Hub signed %@ out.' (accusative in German: dieses Gerät)")
        #endif
    }

    public static func dataDir(for hubURL: String) -> URL {
        dataRoot.appendingPathComponent(hubKey(hubURL), isDirectory: true)
    }

    /// Starts the engine (idempotent for the same configuration) and returns its endpoint.
    public static func start(_ config: EngineConfig) async throws -> EngineEndpoint {
        #if canImport(Engine)
        try FileManager.default.createDirectory(atPath: config.dataDir, withIntermediateDirectories: true)
        var url = URL(fileURLWithPath: config.dataDir, isDirectory: true)
        var values = URLResourceValues()
        values.isExcludedFromBackup = true
        try? url.setResourceValues(values)
        let json = String(decoding: try JSONEncoder().encode(config), as: UTF8.self)
        ignoreBrokenPipes()
        let raw: String = try await withCheckedThrowingContinuation { cont in
            queue.async {
                var err: NSError?
                let result = EngineStart(json, &err)
                if let err {
                    let message = err.localizedDescription
                    cont.resume(throwing: message == "signedOut" ? EngineError.signedOut : EngineError.startFailed(message))
                } else {
                    cont.resume(returning: result)
                }
            }
        }
        return try parseEndpoint(raw)
        #else
        throw EngineError.notLinked
        #endif
    }

    /// A write to a closed connection must not raise a signal: one that reaches the main thread while
    /// it waits for the window system hangs the app for good (iOS 27, macOS 27). The engine asks for
    /// the same (hub/engine/engine.go); this holds should anything have set it back.
    public static func ignoreBrokenPipes() { signal(SIGPIPE, SIG_IGN) }

    /// {"url": "http://127.0.0.1:PORT", "token": "…"}; the URL must be plain http on loopback.
    public static func parseEndpoint(_ raw: String) throws -> EngineEndpoint {
        struct Answer: Decodable { var url: String?; var token: String? }
        guard let a = try? JSONDecoder().decode(Answer.self, from: Data(raw.utf8)) else {
            // Not the text itself: a half-written answer can contain the local token.
            throw EngineError.badAnswer("\(raw.utf8.count) bytes, not JSON")
        }
        guard let s = a.url, let url = URL(string: s.hasSuffix("/") ? String(s.dropLast()) : s),
              url.scheme == "http", let host = url.host(), ["127.0.0.1", "localhost", "::1"].contains(host) else {
            throw EngineError.badAnswer("no loopback url")
        }
        guard let token = a.token, !token.isEmpty else { throw EngineError.badAnswer("no token") }
        return EngineEndpoint(url: url, token: token)
    }

    public static func stop() async {
        #if canImport(Engine)
        await withCheckedContinuation { (cont: CheckedContinuation<Void, Never>) in
            queue.async {
                EngineStop()
                cont.resume()
            }
        }
        #endif
    }

    /// Stops the engine synchronously (app termination).
    public static func stopNow() {
        #if canImport(Engine)
        queue.sync { EngineStop() }
        #endif
    }

    public static func status() -> EngineRunState {
        #if canImport(Engine)
        let raw = Engine.EngineStatus()
        return (try? JSONDecoder().decode(EngineRunState.self, from: Data(raw.utf8))) ?? EngineRunState(running: false, error: "unreadable status")
        #else
        return EngineRunState(running: false, error: "engine not linked")
        #endif
    }

    /// Gives the running engine the account key (nil forgets it); it unlocks a locked Hub with it.
    @discardableResult
    public static func setAccountKey(_ key: Data?) async -> Bool {
        #if canImport(Engine)
        let b64 = key?.base64EncodedString() ?? ""
        return await withCheckedContinuation { (cont: CheckedContinuation<Bool, Never>) in
            // Not the start queue: a start that waits for the Hub mustn't hold the key back.
            DispatchQueue.global(qos: .userInitiated).async { cont.resume(returning: EngineSetAccountKey(b64)) }
        }
        #else
        return false
        #endif
    }

    /// Stops the engine and deletes every engine data directory (sign-out).
    public static func wipe() async {
        await stop()
        let root = dataRoot.standardizedFileURL
        do {
            if FileManager.default.fileExists(atPath: root.path) {
                try FileManager.default.removeItem(at: root)
            }
        } catch {
            log.error("couldn't delete engine data: \(error.localizedDescription, privacy: .public)")
        }
    }
}
