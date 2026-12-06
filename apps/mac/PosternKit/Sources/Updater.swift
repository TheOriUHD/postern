#if POSTERN_UPDATER
import AppKit
import Foundation
import Observation
import Security
import os

/// The direct-download build's self-updater (docs/dev/UPDATES.md, modeled on Atelier's
/// `apps/desktop/src/updater.ts` and `bundle-swap.ts`):
///
/// 1. At start and every 30 minutes (unless "Check for updates automatically" is off) it reads
///    `<feed>/<channel>/latest.json`.
/// 2. A newer version's `macos-universal-zip` entry must carry a valid Ed25519 signature before
///    anything is downloaded; after the download its size and sha512 must match.
/// 3. The zip is unpacked into the app's caches; the new bundle must be the same app (bundle id),
///    the same version the manifest names, and signed by the same team as the running app.
/// 4. When Postern quits, or at once on "Restart to Update", a small detached shell script waits
///    for this process to end, moves the old bundle aside, moves the new one in and (on Restart)
///    opens it. A copy that can't replace itself (run from the disk image, translocated, not
///    writable, sandboxed) offers the disk image instead.
@MainActor
@Observable
public final class Updater {
    public enum State: Equatable, Sendable {
        /// Nothing newer (or not checked yet).
        case idle
        case checking
        /// A newer version this copy can't install by itself: the disk image is offered.
        case available(version: String)
        case downloading(version: String, fraction: Double?)
        /// Unpacked and checked: installs when Postern quits, or now on Restart.
        case ready(version: String)
        /// The disk image is in the Downloads folder.
        case saved(version: String, file: URL)
        case failed(String)
    }

    public static let automaticKey = "updates.automatic"
    public static let channelKey = "updates.channel"
    public static let interval: Duration = .seconds(30 * 60)

    public private(set) var state: State = .idle
    public private(set) var checkedAt: Date?
    /// The release notes link of the newest version seen.
    public private(set) var notes: URL?
    /// The running app's version (semver, `PosternVersion` in Info.plist).
    public let currentVersion: String
    /// Why this copy can't replace itself, or nil when it can.
    public let manualReason: String?

    public var automatic: Bool {
        didSet { defaults.set(automatic, forKey: Self.automaticKey) }
    }

    public var channel: UpdateChannel {
        didSet {
            guard channel != oldValue else { return }
            defaults.set(channel.rawValue, forKey: Self.channelKey)
            dropForeign()
            Task { await check(userInitiated: false, force: true) }
        }
    }

    public var isBusy: Bool {
        switch state {
        case .checking, .downloading: true
        default: false
        }
    }

    public var readyVersion: String? { ready?.version }

    private static let log = Logger(subsystem: "app.postern", category: "updates")
    private let defaults: UserDefaults
    private let base: URL
    private let bundle: URL
    private let staging: URL
    private let environment: [String: String]
    private var ready: (version: String, app: URL)?
    private var swapping = false
    private var loop: Task<Void, Never>?
    /// The manifest of the last check, for the disk image.
    private var manifest: UpdateManifest?

    public init(bundle: Bundle = .main, defaults: UserDefaults = .standard,
                environment: [String: String] = ProcessInfo.processInfo.environment) {
        self.defaults = defaults
        self.environment = environment
        self.bundle = bundle.bundleURL
        self.base = UpdateFeed.base(environment: environment)
        let version = (bundle.object(forInfoDictionaryKey: "PosternVersion") as? String).flatMap { SemVer($0)?.description }
            ?? (bundle.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String) ?? "0.0.0"
        currentVersion = version
        let caches = FileManager.default.urls(for: .cachesDirectory, in: .userDomainMask)[0]
        staging = caches.appendingPathComponent(bundle.bundleIdentifier ?? "app.postern", isDirectory: true)
            .appendingPathComponent("Updates", isDirectory: true)
        automatic = defaults.object(forKey: Self.automaticKey) as? Bool ?? true
        // A beta build stays on beta unless the person chose otherwise.
        channel = (defaults.string(forKey: Self.channelKey).flatMap(UpdateChannel.init(rawValue:)))
            ?? (SemVer(version)?.isPrerelease == true ? .beta : .stable)
        manualReason = Self.reasonItCannotReplaceItself(bundle: bundle.bundleURL, environment: environment)
        // Leftovers of an earlier run (an update that was installed, or one that never was).
        try? FileManager.default.removeItem(at: staging)
    }

    // MARK: Checking

    /// Starts the checks at launch and every 30 minutes; they do nothing while automatic checks are off.
    public func start() {
        guard loop == nil else { return }
        loop = Task { [weak self] in
            while !Task.isCancelled {
                if let self, self.automatic, self.automaticChecksAllowed {
                    await self.check(userInitiated: false)
                }
                try? await Task.sleep(for: Self.interval)
            }
        }
    }

    /// Debug builds check by themselves only against a test feed (POSTERN_UPDATE_FEED).
    private var automaticChecksAllowed: Bool {
        #if DEBUG
        environment["POSTERN_UPDATE_FEED"] != nil
        #else
        true
        #endif
    }

    /// Asks the feed. `userInitiated` shows failures that an automatic check keeps quiet.
    public func check(userInitiated: Bool = true, force: Bool = false) async {
        guard !swapping else { return }
        if isBusy && !force { return }
        if case .downloading = state { return }
        if ready == nil { set(.checking) }
        let manifest: UpdateManifest?
        do {
            manifest = try await Self.fetchManifest(UpdateFeed.manifestURL(base: base, channel: channel))
        } catch {
            Self.log.error("update check failed: \(error.localizedDescription, privacy: .public)")
            note("check failed: \(error.localizedDescription)")
            if ready != nil { return }
            set(userInitiated ? .failed(String(localized: "Couldn't reach the update server: \(error.localizedDescription)")) : .idle)
            return
        }
        checkedAt = .now
        self.manifest = manifest
        guard let manifest else {
            // Nothing published on this channel yet.
            if ready == nil { set(.idle) }
            return
        }
        notes = manifest.notes.flatMap(URL.init(string:))
        let target = manualReason == nil ? UpdateFeed.zipTarget : UpdateFeed.dmgTarget
        let offer = UpdatePolicy.offer(manifest, current: currentVersion, channel: channel, target: target, base: base)
        note("check: \(manifest.version) on \(channel.rawValue) → \(offer)")
        switch offer {
        case .upToDate:
            if ready == nil { set(.idle) }
        case .refused(_, let reason):
            Self.log.error("update refused: \(reason, privacy: .public)")
            if ready == nil { set(.failed(reason)) }
        case .available(let version, let file, let url):
            // Only a version newer than the one that waits replaces it.
            if let ready, let r = SemVer(ready.version), let v = SemVer(version), v <= r { return }
            if manualReason != nil {
                if case .saved(let saved, _) = state, saved == version { return }
                set(.available(version: version))
            } else {
                await stage(version: version, file: file, url: url)
            }
        }
    }

    // MARK: Downloading and staging

    private func stage(version: String, file: UpdateManifest.UpdateFile, url: URL) async {
        guard let name = file.name, let sha = file.sha512, let size = file.size else { return }
        set(.downloading(version: version, fraction: 0))
        let folder = staging.appendingPathComponent(version, isDirectory: true)
        let zip = staging.appendingPathComponent(name)
        do {
            try FileManager.default.createDirectory(at: staging, withIntermediateDirectories: true)
            try await Self.download(url, to: zip, expectedSize: size) { [weak self] f in
                Task { @MainActor in
                    if case .downloading(let v, _) = self?.state, v == version { self?.set(.downloading(version: version, fraction: f), quiet: true) }
                }
            }
            let expectedTeam = try Self.runningTeamID()
            let identifier = Bundle.main.bundleIdentifier ?? ""
            let app = try await Task.detached(priority: .utility) {
                try Self.verifyPackage(zip, sha512: sha, size: size)
                let app = try Self.unpack(zip, into: folder)
                try Self.verifyBundle(app, team: expectedTeam, identifier: identifier, version: version)
                return app
            }.value
            try? FileManager.default.removeItem(at: zip)
            if swapping { return }
            // The channel changed while it downloaded.
            guard UpdatePolicy.belongs(version, to: channel) else {
                try? FileManager.default.removeItem(at: folder)
                set(ready.map { .ready(version: $0.version) } ?? .idle)
                return
            }
            if let old = ready, old.version != version {
                try? FileManager.default.removeItem(at: old.app.deletingLastPathComponent())
            }
            ready = (version, app)
            set(.ready(version: version))
            #if POSTERN_UPDATE_TEST_HOOKS
            if environment["POSTERN_UPDATE_TEST_RESTART"] == "1" { restartToUpdate() }
            #endif
        } catch {
            try? FileManager.default.removeItem(at: zip)
            try? FileManager.default.removeItem(at: folder)
            Self.log.error("update \(version, privacy: .public) failed: \(error.localizedDescription, privacy: .public)")
            note("download of \(version) failed: \(error.localizedDescription)")
            if let ready { set(.ready(version: ready.version)) } else {
                set(.failed(String(localized: "Couldn't install Postern \(version): \(error.localizedDescription)")))
            }
        }
    }

    /// A copy that can't replace itself: saves the disk image to Downloads (signature checked
    /// first, size and sha512 after) and shows it in Finder through `reveal`.
    public func downloadDiskImage(reveal: @escaping @MainActor (URL) -> Void) async {
        guard case .available(let version) = state, let manifest else { return }
        guard case .available(_, let file, let url) = UpdatePolicy.offer(manifest, current: currentVersion, channel: channel,
                                                                         target: UpdateFeed.dmgTarget, base: base),
              let name = file.name, let sha = file.sha512, let size = file.size else {
            set(.failed(String(localized: "Postern \(version) has no disk image to download.")))
            return
        }
        let downloads = FileManager.default.urls(for: .downloadsDirectory, in: .userDomainMask)[0]
        let target = downloads.appendingPathComponent(name)
        let partial = downloads.appendingPathComponent(name + ".download")
        set(.downloading(version: version, fraction: 0))
        do {
            try await Self.download(url, to: partial, expectedSize: size) { [weak self] f in
                Task { @MainActor in self?.set(.downloading(version: version, fraction: f), quiet: true) }
            }
            try await Task.detached(priority: .utility) { try Self.verifyPackage(partial, sha512: sha, size: size) }.value
            try? FileManager.default.removeItem(at: target)
            try FileManager.default.moveItem(at: partial, to: target)
            set(.saved(version: version, file: target))
            reveal(target)
        } catch {
            try? FileManager.default.removeItem(at: partial)
            set(.failed(String(localized: "Couldn't download Postern \(version): \(error.localizedDescription)")))
        }
    }

    // MARK: Installing

    /// Quits Postern and installs the update that waits; the new version opens by itself.
    public func restartToUpdate(terminate: @MainActor () -> Void = { NSApp.terminate(nil) }) {
        guard handOver(relaunch: true) else { return }
        terminate()
    }

    /// Postern is quitting with an update ready: the next start runs the new version.
    public func installOnQuit() {
        _ = handOver(relaunch: false)
    }

    /// Checks the staged bundle once more and starts the swap helper. False when nothing was handed over.
    private func handOver(relaunch: Bool) -> Bool {
        guard let ready, !swapping, manualReason == nil else { return false }
        do {
            let team = try Self.runningTeamID()
            try Self.verifyBundle(ready.app, team: team, identifier: Bundle.main.bundleIdentifier ?? "", version: ready.version)
            try Self.startSwap(pid: ProcessInfo.processInfo.processIdentifier, old: bundle, new: ready.app, relaunch: relaunch)
            swapping = true
            note("handed over \(ready.version) (relaunch: \(relaunch))")
            return true
        } catch {
            Self.log.error("install failed: \(error.localizedDescription, privacy: .public)")
            note("install failed: \(error.localizedDescription)")
            self.ready = nil
            try? FileManager.default.removeItem(at: ready.app.deletingLastPathComponent())
            set(.failed(String(localized: "Couldn't install Postern \(ready.version): \(error.localizedDescription)")))
            return false
        }
    }

    /// After a switch to stable, a beta that waits is let go.
    private func dropForeign() {
        if let r = ready, !UpdatePolicy.belongs(r.version, to: channel), !swapping {
            try? FileManager.default.removeItem(at: r.app.deletingLastPathComponent())
            ready = nil
        }
        switch state {
        case .available(let v), .ready(let v), .saved(let v, _):
            if !UpdatePolicy.belongs(v, to: channel) { set(ready.map { .ready(version: $0.version) } ?? .idle) }
        default: break
        }
    }

    private func set(_ next: State, quiet: Bool = false) {
        guard state != next else { return }
        state = next
        if !quiet { note("state: \(next)") }
    }

    /// Test builds write each step to POSTERN_UPDATE_LOG.
    private func note(_ line: String) {
        #if DEBUG || POSTERN_UPDATE_TEST_HOOKS
        guard let path = environment["POSTERN_UPDATE_LOG"] else { return }
        let text = "\(ISO8601DateFormatter().string(from: .now)) [\(currentVersion)] \(line)\n"
        if let h = FileHandle(forWritingAtPath: path) {
            h.seekToEndOfFile()
            h.write(Data(text.utf8))
            try? h.close()
        } else {
            try? text.write(toFile: path, atomically: true, encoding: .utf8)
        }
        #endif
    }
}

// MARK: - The parts that touch the network, the disk and code signatures

public enum UpdateError: LocalizedError, Equatable {
    case http(Int)
    case wrongSize(expected: Int64, actual: Int64)
    case damaged
    case noApp
    case otherApp
    case wrongVersion(String)
    case signature(String)
    case cannotSwap(String)

    public var errorDescription: String? {
        switch self {
        case .http(let code): String(localized: "the server answered \(code)")
        case .wrongSize: String(localized: "the download has the wrong size")
        case .damaged: String(localized: "the download doesn't match its checksum")
        case .noApp: String(localized: "the update has no app in it")
        case .otherApp: String(localized: "the update is another app")
        case .wrongVersion(let v): String(localized: "the update contains version \(v)")
        case .signature(let why): String(localized: "the update's code signature isn't Postern's (\(why))")
        case .cannotSwap(let why): why
        }
    }
}

extension Updater {
    nonisolated static func fetchManifest(_ url: URL) async throws -> UpdateManifest? {
        var request = URLRequest(url: url, cachePolicy: .reloadIgnoringLocalAndRemoteCacheData, timeoutInterval: 30)
        request.setValue("application/json", forHTTPHeaderField: "Accept")
        let (data, response) = try await session.data(for: request)
        let status = (response as? HTTPURLResponse)?.statusCode ?? 0
        if status == 404 { return nil }
        guard status == 200 else { throw UpdateError.http(status) }
        return try UpdateManifest.parse(data)
    }

    nonisolated static let session: URLSession = {
        let config = URLSessionConfiguration.ephemeral
        config.requestCachePolicy = .reloadIgnoringLocalAndRemoteCacheData
        config.timeoutIntervalForRequest = 60
        config.httpAdditionalHeaders = ["User-Agent": "Postern-Mac-Updater"]
        return URLSession(configuration: config)
    }()

    /// Downloads `url` to `destination`, reporting progress (0…1).
    nonisolated static func download(_ url: URL, to destination: URL, expectedSize: Int64,
                                     progress: @escaping @Sendable (Double?) -> Void) async throws {
        let delegate = DownloadProgress(expected: expectedSize, report: progress)
        let (temp, response) = try await session.download(for: URLRequest(url: url, timeoutInterval: 60), delegate: delegate)
        let status = (response as? HTTPURLResponse)?.statusCode ?? 0
        defer { try? FileManager.default.removeItem(at: temp) }
        guard status == 200 else { throw UpdateError.http(status) }
        try? FileManager.default.removeItem(at: destination)
        try FileManager.default.moveItem(at: temp, to: destination)
    }

    /// Size and sha512 as the (signed) manifest states them.
    public nonisolated static func verifyPackage(_ file: URL, sha512: String, size: Int64) throws {
        let actual = (try FileManager.default.attributesOfItem(atPath: file.path)[.size] as? NSNumber)?.int64Value ?? -1
        guard actual == size else { throw UpdateError.wrongSize(expected: size, actual: actual) }
        guard try sha512Base64(of: file) == sha512 else { throw UpdateError.damaged }
    }

    /// Unpacks the zip into `folder` (emptied first) and returns the app bundle in it.
    nonisolated static func unpack(_ zip: URL, into folder: URL) throws -> URL {
        let fm = FileManager.default
        try? fm.removeItem(at: folder)
        try fm.createDirectory(at: folder, withIntermediateDirectories: true)
        try run("/usr/bin/ditto", ["-x", "-k", zip.path, folder.path])
        let apps = try fm.contentsOfDirectory(at: folder, includingPropertiesForKeys: nil).filter { $0.pathExtension == "app" }
        guard apps.count == 1, let app = apps.first else { throw UpdateError.noApp }
        return app
    }

    /// The new bundle is this app (bundle id), the version the manifest named, and validly signed
    /// (nested code included) by the same team as the running app.
    public nonisolated static func verifyBundle(_ app: URL, team: String, identifier: String, version: String) throws {
        guard let info = Bundle(url: app)?.infoDictionary, let id = info["CFBundleIdentifier"] as? String else { throw UpdateError.noApp }
        guard id == identifier, !identifier.isEmpty else { throw UpdateError.otherApp }
        let theirs = (info["PosternVersion"] as? String) ?? (info["CFBundleShortVersionString"] as? String) ?? ""
        guard let a = SemVer(theirs), let b = SemVer(version), a == b else { throw UpdateError.wrongVersion(theirs) }
        try verifyCodeSignature(app, team: team, identifier: identifier)
    }

    public nonisolated static func verifyCodeSignature(_ app: URL, team: String, identifier: String) throws {
        guard team.range(of: "^[A-Z0-9]{10}$", options: .regularExpression) != nil else { throw UpdateError.signature("no team") }
        var code: SecStaticCode?
        guard SecStaticCodeCreateWithPath(app as CFURL, [], &code) == errSecSuccess, let code else { throw UpdateError.signature("unreadable") }
        var requirement: SecRequirement?
        let text = "anchor apple generic and identifier \"\(identifier)\" and certificate leaf[subject.OU] = \"\(team)\""
        guard SecRequirementCreateWithString(text as CFString, [], &requirement) == errSecSuccess, let requirement else {
            throw UpdateError.signature("requirement")
        }
        let flags = SecCSFlags(rawValue: kSecCSCheckAllArchitectures | kSecCSStrictValidate | kSecCSCheckNestedCode)
        var error: Unmanaged<CFError>?
        let status = SecStaticCodeCheckValidityWithErrors(code, flags, requirement, &error)
        guard status == errSecSuccess else {
            let why = error?.takeRetainedValue().localizedDescription ?? (SecCopyErrorMessageString(status, nil) as String? ?? "\(status)")
            throw UpdateError.signature(why)
        }
        guard teamID(of: code) == team else { throw UpdateError.signature("another team") }
    }

    /// The running app's Team ID; an unsigned or ad-hoc copy has none and can't check updates.
    public nonisolated static func runningTeamID() throws -> String {
        var me: SecCode?
        var stat: SecStaticCode?
        guard SecCodeCopySelf([], &me) == errSecSuccess, let me,
              SecCodeCopyStaticCode(me, [], &stat) == errSecSuccess, let stat, let team = teamID(of: stat) else {
            throw UpdateError.signature(String(localized: "this copy of Postern isn't signed"))
        }
        return team
    }

    nonisolated static func teamID(of code: SecStaticCode) -> String? {
        var info: CFDictionary?
        guard SecCodeCopySigningInformation(code, SecCSFlags(rawValue: kSecCSSigningInformation), &info) == errSecSuccess,
              let dict = info as? [String: Any] else { return nil }
        return dict[kSecCodeInfoTeamIdentifier as String] as? String
    }

    /// Why the running copy can't replace its own bundle, or nil.
    public nonisolated static func reasonItCannotReplaceItself(bundle: URL, environment: [String: String],
                                                              writable: (String) -> Bool = { FileManager.default.isWritableFile(atPath: $0) }) -> String? {
        if environment["APP_SANDBOX_CONTAINER_ID"] != nil { return String(localized: "This copy of Postern runs in the App Sandbox and can't replace itself.") }
        let path = bundle.standardizedFileURL.path
        guard path.hasSuffix(".app") else { return String(localized: "This copy of Postern isn't an app bundle.") }
        if path.contains("/AppTranslocation/") { return String(localized: "Move Postern to the Applications folder to let it update itself.") }
        if (try? bundle.resourceValues(forKeys: [.volumeIsReadOnlyKey]).volumeIsReadOnly) == true {
            return String(localized: "Postern is running from the disk image. Drag it to the Applications folder to let it update itself.")
        }
        if !writable(path) || !writable((path as NSString).deletingLastPathComponent) {
            return String(localized: "Postern can't replace itself where it's installed.")
        }
        return nil
    }

    /// The helper: waits for `pid` to end, moves `old` aside, `new` in (putting `old` back if
    /// that fails), drops the quarantine flag and, with relaunch 1, opens the app again.
    public nonisolated static let swapScript = """
    while kill -0 "$1" 2>/dev/null; do sleep 0.3; done
    old="$2"; new="$3"; backup="$old.previous"
    rm -rf "$backup"
    if mv "$old" "$backup" && mv "$new" "$old"; then
      xattr -dr com.apple.quarantine "$old" 2>/dev/null
      rm -rf "$backup"
    else
      if [ -d "$backup" ] && [ ! -d "$old" ]; then mv "$backup" "$old"; fi
    fi
    if [ "$4" = "1" ]; then open "$old"; fi
    rm -rf "$(dirname "$new")"
    exit 0
    """

    nonisolated static func startSwap(pid: Int32, old: URL, new: URL, relaunch: Bool) throws {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: "/bin/sh")
        p.arguments = ["-c", swapScript, "postern-update", String(pid), old.path, new.path, relaunch ? "1" : "0"]
        p.standardInput = FileHandle.nullDevice
        p.standardOutput = FileHandle.nullDevice
        p.standardError = FileHandle.nullDevice
        do { try p.run() } catch { throw UpdateError.cannotSwap(error.localizedDescription) }
    }

    nonisolated static func run(_ tool: String, _ args: [String]) throws {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: tool)
        p.arguments = args
        p.standardOutput = FileHandle.nullDevice
        p.standardError = FileHandle.nullDevice
        try p.run()
        p.waitUntilExit()
        guard p.terminationStatus == 0 else { throw UpdateError.cannotSwap("\((tool as NSString).lastPathComponent) failed (\(p.terminationStatus))") }
    }
}

/// Reports a download's progress from its task.
private final class DownloadProgress: NSObject, URLSessionTaskDelegate, @unchecked Sendable {
    private let expected: Int64
    private let report: @Sendable (Double?) -> Void
    private var observation: NSKeyValueObservation?
    private var shown = -1

    init(expected: Int64, report: @escaping @Sendable (Double?) -> Void) {
        self.expected = expected
        self.report = report
    }

    func urlSession(_ session: URLSession, didCreateTask task: URLSessionTask) {
        observation = task.progress.observe(\.completedUnitCount) { [weak self] progress, _ in
            guard let self else { return }
            let total = progress.totalUnitCount > 0 ? progress.totalUnitCount : self.expected
            guard total > 0 else { return self.report(nil) }
            let percent = Int(Double(progress.completedUnitCount) / Double(total) * 100)
            if percent != self.shown {
                self.shown = percent
                self.report(min(1, Double(percent) / 100))
            }
        }
    }
}

#endif
