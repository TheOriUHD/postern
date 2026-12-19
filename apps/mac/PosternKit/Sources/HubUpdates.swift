import Foundation

// The Hub's own updates (protocol HubUpdateStatus, GET /api/v1/admin/updates): its version,
// the newest one on its channel, and how it gets there. What the apps show for it follows the
// web's Settings › Admin › Updates (apps/web/src/features/settings/updateModel.ts) word for word.

public struct HubUpdateStatus: Decodable, Sendable, Hashable {
    public struct Latest: Decodable, Sendable, Hashable {
        public var version: String
        public var date: Date?
        /// A link to the release notes.
        public var notes: String?
    }

    public var current: String
    /// "stable" or "beta".
    public var channel: String
    /// "Update automatically".
    public var auto: Bool
    /// systemd | docker | windows | docker-manual | package | desktop | manual
    public var method: String
    /// The Hub installs updates itself ("Update now").
    public var canInstall: Bool
    /// How to update by hand, when the Hub can't.
    public var howTo: String?
    public var latest: Latest?
    public var available: Bool
    public var checkedAt: Date?
    public var checkError: String?
    /// idle | checking | downloading | waiting | installing | failed
    public var state: String
    public var busy: [String]
    public var error: String?
    public var failedVersion: String?
    public var problem: String?
    public var retryAt: Date?

    enum CodingKeys: String, CodingKey {
        case current, channel, auto, method, canInstall, howTo, latest, available, checkedAt, checkError, state, busy, error, failedVersion, problem, retryAt
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        current = try c.string(.current)
        channel = try c.string(.channel, default: "stable")
        auto = try c.decodeIfPresent(Bool.self, forKey: .auto) ?? false
        method = try c.string(.method, default: "manual")
        canInstall = try c.decodeIfPresent(Bool.self, forKey: .canInstall) ?? false
        howTo = try c.decodeIfPresent(String.self, forKey: .howTo)
        latest = try c.decodeIfPresent(Latest.self, forKey: .latest)
        available = try c.decodeIfPresent(Bool.self, forKey: .available) ?? false
        checkedAt = try c.date(.checkedAt)
        checkError = try c.decodeIfPresent(String.self, forKey: .checkError)
        state = try c.string(.state, default: "idle")
        busy = try c.decodeIfPresent([String].self, forKey: .busy) ?? []
        error = try c.decodeIfPresent(String.self, forKey: .error)
        failedVersion = try c.decodeIfPresent(String.self, forKey: .failedVersion)
        problem = try c.decodeIfPresent(String.self, forKey: .problem)
        retryAt = try c.date(.retryAt)
    }

    /// Something is under way: ask again in a few seconds.
    public var working: Bool { ["checking", "downloading", "waiting", "installing"].contains(state) }
}

/// What the Updates screen shows for a HubUpdateStatus.
public struct HubUpdateView: Sendable, Equatable {
    public enum Tone: Sendable { case ok, warn, error, muted }

    /// One plain sentence: where the Hub stands.
    public var text = ""
    public var tone = Tone.muted
    /// A second line: why it failed, what it waits for.
    public var detail: String?
    /// Offer "Update now".
    public var canUpdateNow = false
    /// The Hub can update itself: offer "Update automatically".
    public var showAuto = false
    /// How to update by hand, when the Hub can't.
    public var howTo: String?
    /// Keep asking the Hub.
    public var poll = false

    /// `future` formats a time ahead ("in 5 minutes").
    public init(_ st: HubUpdateStatus, future: (Date) -> String) {
        let latest = st.latest?.version
        canUpdateNow = st.canInstall && st.available && !st.working
        showAuto = st.canInstall || st.method == "systemd" || st.method == "docker" || st.method == "windows"
        howTo = st.canInstall ? nil : st.howTo
        poll = st.working
        detail = st.problem

        switch st.state {
        case "checking":
            text = String(localized: "Checking for updates…")
            return
        case "downloading":
            text = String(localized: "Downloading version \(latest ?? "")…")
            return
        case "waiting":
            text = String(localized: "Version \(latest ?? "") is ready. It installs as soon as your Hub is quiet.")
            let busy = Self.busyText(st.busy)
            detail = busy.isEmpty ? nil : String(localized: "Waiting while \(busy).")
            return
        case "installing":
            text = String(localized: "Installing version \(latest ?? ""). Your Hub restarts in a moment.")
            return
        default: break
        }

        if let err = st.error, let failed = st.failedVersion, failed == latest, st.available {
            var d = err
            if let at = st.retryAt, st.auto, st.canInstall { d += String(localized: " Trying again \(future(at)).") }
            text = String(localized: "Updating to version \(failed) didn't work.")
            tone = .error
            detail = d
            return
        }
        guard let latest else {
            if let e = st.checkError {
                text = String(localized: "Couldn't check for updates.")
                tone = .warn
                detail = e
            } else {
                text = String(localized: "Not checked yet.")
            }
            return
        }
        if !Self.isRelease(st.current) {
            text = String(localized: "This Hub was built from source. The newest release is \(latest).")
            canUpdateNow = false
            return
        }
        if st.available {
            let how = st.canInstall
                ? (st.auto ? String(localized: "It installs automatically when your Hub is quiet.") : String(localized: "Install it with Update now."))
                : String(localized: "Update your Hub as described below.")
            text = String(localized: "Version \(latest) is available. \(how)")
            return
        }
        text = String(localized: "Up to date.")
        tone = .ok
        if let e = st.checkError { detail = String(localized: "The last check didn't work: \(e)") }
    }

    static func busyText(_ kinds: [String]) -> String {
        let words = ["send": String(localized: "a message is being sent"), "provider write": String(localized: "a change is being saved to a mail provider"), "backup": String(localized: "a backup is being written")]
        let parts = kinds.map { words[$0] ?? $0 }
        guard let last = parts.last else { return "" }
        return ListFormatter.localizedString(byJoining: parts)
    }

    static func isRelease(_ v: String) -> Bool {
        v.range(of: #"^v?\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$"#, options: .regularExpression) != nil
    }
}

extension APIClient {
    public func adminUpdates() async throws -> HubUpdateStatus {
        try await send("GET", "/api/v1/admin/updates")
    }

    /// PATCH {auto?, channel?}
    public func adminSetUpdates(auto: Bool? = nil, channel: String? = nil) async throws -> HubUpdateStatus {
        var body: [String: JSONValue] = [:]
        if let auto { body["auto"] = .bool(auto) }
        if let channel { body["channel"] = .string(channel) }
        return try await send("PATCH", "/api/v1/admin/updates", json: body)
    }

    /// Asks the feed now.
    public func adminCheckUpdates() async throws -> HubUpdateStatus {
        try await send("POST", "/api/v1/admin/updates/check")
    }

    /// "Update now" (409 when the Hub can't).
    public func adminInstallUpdate() async throws -> HubUpdateStatus {
        try await send("POST", "/api/v1/admin/updates/install")
    }
}
