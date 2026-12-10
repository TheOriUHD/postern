import Foundation
import Observation
import os

/// The app's sign-in state: no Hub yet, starting the engine for a saved sign-in, or running.
@MainActor
@Observable
public final class AppSession {
    public enum Phase: Equatable {
        case signedOut(notice: String?)
        case starting(hub: String)
        case ready
        case failed(hub: String, message: String)
    }

    public private(set) var phase: Phase
    public private(set) var store: MailStore?
    public private(set) var saved: StoredSession?
    public private(set) var engineEndpoint: EngineEndpoint?
    /// Looking around without a Hub.
    public private(set) var isDemo = false

    /// False while mail comes straight from the Hub because the engine couldn't start.
    public private(set) var onDevice = true

    /// iPhone and iPad keep working through the Hub when the engine can't start.
    @ObservationIgnored public var allowsHubFallback = false
    @ObservationIgnored private var reviving = false
    @ObservationIgnored private var signingOut = false
    @ObservationIgnored private var starting: Task<Void, Never>?

    @ObservationIgnored private let keychain: SessionKeychain
    @ObservationIgnored private let deviceName: String
    private static let log = Logger(subsystem: "app.postern", category: "session")

    /// The first start fetches the mail sign-ins and the bootstrap from the Hub; later starts
    /// work from the engine's own copy (the engine waits at most a few seconds for the Hub).
    public static let firstStartTimeout: Duration = .seconds(45)
    public static let startTimeout: Duration = .seconds(30)

    public init(keychain: SessionKeychain = .standard, deviceName: String) {
        self.keychain = keychain
        self.deviceName = deviceName
        var s = keychain.load()
        #if os(iOS)
        if s == nil {
            s = LegacyMobile.takeSession(into: keychain)
            if s != nil { LegacyMobile.takePreferences() }
        }
        #endif
        saved = s
        phase = s.map { .starting(hub: $0.hubURL) } ?? .signedOut(notice: nil)
    }

    /// True when a sign-in is saved (the app then opens the mail window, not the welcome window).
    public var hasSavedSession: Bool { saved != nil }

    /// `resume()` once, however many ask: the window, and a notification button that woke the app.
    public func start() async {
        if store != nil { return }
        if let starting { return await starting.value }
        let t = Task { await resume() }
        starting = t
        await t.value
        starting = nil
    }

    /// Starts the engine for the saved sign-in.
    public func resume() async {
        guard let s = saved else {
            phase = .signedOut(notice: nil)
            return
        }
        #if os(iOS)
        LegacyMobile.moveEngineData(for: s.hubURL)
        #endif
        await connect(s, firstStart: !FileManager.default.fileExists(atPath: EngineHost.dataDir(for: s.hubURL).path))
    }

    /// Saves a fresh sign-in from the Hub and starts the engine with it.
    public func signedIn(hub: URL, auth: AuthResult, edgeHeaders: [String: String]?, hubName: String?) async throws {
        guard let token = auth.token else { throw APIError.decoding("no token") }
        let s = StoredSession(hubURL: hub.absoluteString, token: token, edgeHeaders: edgeHeaders, hubName: hubName, userEmail: auth.user.email)
        // A new sign-in starts with a new engine database.
        await EngineHost.wipe()
        try keychain.save(s)
        saved = s
        // Its own task: the screen that asked (the QR pairing, the welcome page) goes away as soon
        // as the phase changes, and its cancellation must not stop the first start half way.
        await Task { await self.connect(s, firstStart: true) }.value
    }

    public func startDemo(_ demo: DemoHub) async {
        let store = MailStore(api: demo.client(), listens: false)
        do {
            try await store.load()
        } catch {
            Self.log.error("demo failed: \(error.localizedDescription, privacy: .public)")
            return
        }
        isDemo = true
        onDevice = false
        engineEndpoint = nil
        self.store = store
        phase = .ready
    }

    public func leaveDemo() {
        isDemo = false
        onDevice = true
        store?.stop()
        store = nil
        phase = .signedOut(notice: nil)
    }

    public func retry() async {
        await resume()
    }

    private func connect(_ s: StoredSession, firstStart: Bool) async {
        phase = .starting(hub: s.hubURL)
        store?.stop()
        store = nil
        let config = engineConfig(s)
        do {
            let endpoint = try await Self.withTimeout(firstStart ? Self.firstStartTimeout : Self.startTimeout) {
                try await EngineHost.start(config)
            }
            Self.log.info("engine running at \(endpoint.url.absoluteString, privacy: .public)")
            engineEndpoint = endpoint
            try await open(APIClient(baseURL: endpoint.url, token: endpoint.token))
            onDevice = true
        } catch EngineError.signedOut {
            await forget(notice: "Your Hub signed \(EngineHost.thisDevice) out. Sign in again to continue.")
        } catch let e as APIError where e.isUnauthorized {
            await handleRevoked()
        } catch {
            Self.log.error("engine start failed: \(error.localizedDescription, privacy: .public)")
            if allowsHubFallback, let hub = URL(string: s.hubURL) {
                do {
                    try await open(APIClient(baseURL: hub, token: s.token, edgeHeaders: s.edgeHeaders ?? [:]))
                    engineEndpoint = nil
                    onDevice = false
                    return
                } catch let e as APIError where e.isUnauthorized {
                    await forget(notice: "Your Hub signed \(EngineHost.thisDevice) out. Sign in again to continue.")
                    return
                } catch {}
            }
            phase = .failed(hub: s.hubURL, message: error.localizedDescription)
        }
    }

    private func engineConfig(_ s: StoredSession, listen: String? = nil) -> EngineConfig {
        EngineConfig(hubUrl: s.hubURL, hubToken: s.token, dataDir: EngineHost.dataDir(for: s.hubURL).path,
                     deviceName: deviceName, logLevel: nil, edgeHeaders: s.edgeHeaders, listen: listen)
    }

    private func open(_ api: APIClient) async throws {
        let store = MailStore(api: api)
        store.onSessionRevoked = { [weak self] in
            Task { await self?.handleRevoked() }
        }
        try await store.load()
        self.store = store
        phase = .ready
    }

    /// Back from the background. iOS can take the engine's listening socket away while the app is
    /// suspended, with the engine still reporting that it runs: start it again on the same address,
    /// so everything holding that address carries on.
    public func reviveEngine() async {
        guard case .ready = phase, onDevice, !reviving, let s = saved, let endpoint = engineEndpoint else { return }
        reviving = true
        defer { reviving = false }
        let probe = APIClient(baseURL: endpoint.url, token: endpoint.token)
        if (try? await Self.withTimeout(.milliseconds(1500)) { try await probe.info() }) != nil { return }
        Self.log.info("engine stopped answering; restarting it")
        await EngineHost.stop()
        let listen = endpoint.url.host().flatMap { host in endpoint.url.port.map { "\(host):\($0)" } }
        let config = engineConfig(s, listen: listen)
        if let again = try? await Self.withTimeout(Self.startTimeout, { try await EngineHost.start(config) }), again == endpoint {
            return
        }
        // The port is taken: a new address, and everything is set up again.
        await EngineHost.stop()
        await connect(s, firstStart: false)
    }

    /// The engine or the Hub says this device is no longer signed in.
    private func handleRevoked() async {
        // The user is signing out: the Hub refusing this device is expected, not news.
        if signingOut { return }
        let status = EngineHost.status()
        if !onDevice || status.signedOut || !status.running {
            await forget(notice: "Your Hub signed \(EngineHost.thisDevice) out. Sign in again to continue.")
        } else if let s = saved {
            // A 401 can also mean the engine restarted with a new local token: start again.
            await connect(s, firstStart: false)
        }
    }

    /// Signs this Mac out: revokes the device at the Hub (best effort), stops the engine and
    /// deletes its data and the saved sign-in.
    public func signOut() async {
        if isDemo { return leaveDemo() }
        signingOut = true
        defer { signingOut = false }
        if let s = saved, let hub = URL(string: s.hubURL) {
            let api = APIClient(baseURL: hub, token: s.token, edgeHeaders: s.edgeHeaders ?? [:])
            _ = try? await Self.withTimeout(.seconds(5)) { try await api.logout() }
        }
        await forget(notice: nil)
    }

    private func forget(notice: String?) async {
        store?.stop()
        store = nil
        engineEndpoint = nil
        await EngineHost.wipe()
        keychain.delete()
        saved = nil
        phase = .signedOut(notice: notice)
    }

    /// Stops the engine when the app quits.
    public func shutdown() {
        store?.stop()
        EngineHost.stopNow()
    }

    struct Timeout: Error, LocalizedError {
        var errorDescription: String? { "The mail engine took too long to start." }
    }

    /// Waits for `work` at most `limit`. Unlike a task group this does not wait for work that
    /// cannot be cancelled (a blocking engine start): it is left to finish on its own. A later
    /// start with the same configuration then returns the running engine (Start is idempotent).
    static func withTimeout<T: Sendable>(_ limit: Duration, _ work: @escaping @Sendable () async throws -> T) async throws -> T {
        try await withCheckedThrowingContinuation { (cont: CheckedContinuation<T, Error>) in
            let done = OSAllocatedUnfairLock(initialState: false)
            let claim: @Sendable () -> Bool = { done.withLock { d in defer { d = true }; return !d } }
            let job = Task {
                do {
                    let v = try await work()
                    if claim() { cont.resume(returning: v) }
                } catch {
                    if claim() { cont.resume(throwing: error) }
                }
            }
            Task {
                try? await Task.sleep(for: limit)
                if claim() {
                    job.cancel()
                    cont.resume(throwing: Timeout())
                }
            }
        }
    }
}
