#if POSTERN_UPDATER
import CryptoKit
import Foundation

// The direct-download build's update feed (docs/dev/UPDATES.md): the manifest, version
// comparison and the Ed25519 signature check. Compiled only with POSTERN_UPDATER (Debug and
// the Direct configuration), never into the App Store build.

/// Where updates come from and the key they must be signed with.
public enum UpdateFeed {
    /// The feed's base URL. `POSTERN_UPDATE_FEED` overrides it (a local folder served over HTTP
    /// in tests); whatever the feed, only packages signed with `publicKey` are installed.
    public static let defaultBase = URL(string: "https://postern-updates.theoriginuhd.de")!

    /// The raw 32-byte Ed25519 public key, base64 (also `deploy/updates/update-signing.pub`).
    public static let publicKey = "B1UalMWyB2gDdPELJLKxRioCWRKE8eopiGxyT+VNVpM="

    /// The manifest target this app installs, and the disk image offered when it can't.
    public static let zipTarget = "macos-universal-zip"
    public static let dmgTarget = "macos-universal-dmg"

    public static func base(environment: [String: String] = ProcessInfo.processInfo.environment) -> URL {
        if let raw = environment["POSTERN_UPDATE_FEED"]?.trimmingCharacters(in: .whitespaces), !raw.isEmpty,
           let url = URL(string: raw.hasSuffix("/") ? String(raw.dropLast()) : raw),
           let scheme = url.scheme?.lowercased(), scheme == "https" || scheme == "http" {
            return url
        }
        return defaultBase
    }

    public static func manifestURL(base: URL, channel: UpdateChannel) -> URL {
        base.appendingPathComponent(channel.rawValue).appendingPathComponent("latest.json")
    }
}

public enum UpdateChannel: String, CaseIterable, Sendable, Codable {
    case stable, beta
}

/// `<channel>/latest.json`. Unknown targets and fields are ignored.
public struct UpdateManifest: Decodable, Sendable, Equatable {
    public var schema: Int
    public var version: String
    public var date: String?
    public var notes: String?
    public var files: [String: UpdateFile]

    public struct UpdateFile: Decodable, Sendable, Equatable {
        /// Relative to the channel folder, for example `0.9.0/Postern-0.9.0-mac.zip`.
        public var file: String?
        public var size: Int64?
        public var sha512: String?
        public var sig: String?

        public init(file: String?, size: Int64?, sha512: String?, sig: String?) {
            self.file = file
            self.size = size
            self.sha512 = sha512
            self.sig = sig
        }

        /// The file name without its folder: what the signature covers.
        public var name: String? { file.map { ($0 as NSString).lastPathComponent } }
    }

    enum CodingKeys: String, CodingKey { case schema, version, date, notes, files }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        schema = try c.decode(Int.self, forKey: .schema)
        version = try c.decode(String.self, forKey: .version)
        date = try? c.decodeIfPresent(String.self, forKey: .date)
        notes = try? c.decodeIfPresent(String.self, forKey: .notes)
        // A target this app doesn't understand (an image reference, a new kind) is skipped, not fatal.
        let raw = try c.decodeIfPresent([String: LenientFile].self, forKey: .files) ?? [:]
        files = raw.compactMapValues(\.value)
    }

    public init(schema: Int = 1, version: String, date: String? = nil, notes: String? = nil, files: [String: UpdateFile]) {
        self.schema = schema
        self.version = version
        self.date = date
        self.notes = notes
        self.files = files
    }

    public static func parse(_ data: Data) throws -> UpdateManifest {
        try JSONDecoder().decode(UpdateManifest.self, from: data)
    }

    /// The schema this app reads; a newer one is a breaking change it can't follow.
    public static let supportedSchema = 1

    private struct LenientFile: Decodable {
        var value: UpdateFile?
        init(from decoder: any Decoder) throws {
            value = try? UpdateFile.Shape(from: decoder).file
        }
    }
}

extension UpdateManifest.UpdateFile {
    fileprivate struct Shape: Decodable {
        var file: UpdateManifest.UpdateFile
        enum K: String, CodingKey { case file, size, sha512, sig }
        init(from decoder: any Decoder) throws {
            let c = try decoder.container(keyedBy: K.self)
            let size: Int64? = (try? c.decodeIfPresent(Int64.self, forKey: .size)) ?? (try? c.decodeIfPresent(Double.self, forKey: .size)).flatMap { $0.map(Int64.init) }
            file = .init(file: try? c.decodeIfPresent(String.self, forKey: .file), size: size,
                         sha512: try? c.decodeIfPresent(String.self, forKey: .sha512),
                         sig: try? c.decodeIfPresent(String.self, forKey: .sig))
        }
    }
}

/// A semantic version (semver.org §11 precedence). Build metadata (`+…`) is ignored.
public struct SemVer: Comparable, Sendable, CustomStringConvertible {
    public var major: Int, minor: Int, patch: Int
    public var prerelease: [String]

    public init?(_ text: String) {
        var s = text.trimmingCharacters(in: .whitespaces)
        if s.hasPrefix("v") { s.removeFirst() }
        if let plus = s.firstIndex(of: "+") { s = String(s[..<plus]) }
        var pre: [String] = []
        if let dash = s.firstIndex(of: "-") {
            pre = s[s.index(after: dash)...].split(separator: ".", omittingEmptySubsequences: false).map(String.init)
            if pre.contains(where: { $0.isEmpty || !$0.allSatisfy { $0.isASCII && ($0.isLetter || $0.isNumber || $0 == "-") } }) { return nil }
            s = String(s[..<dash])
        }
        let core = s.split(separator: ".", omittingEmptySubsequences: false)
        guard core.count == 3, let a = Int(core[0]), let b = Int(core[1]), let c = Int(core[2]), a >= 0, b >= 0, c >= 0 else { return nil }
        major = a; minor = b; patch = c; prerelease = pre
    }

    public var isPrerelease: Bool { !prerelease.isEmpty }

    public var description: String {
        "\(major).\(minor).\(patch)" + (prerelease.isEmpty ? "" : "-" + prerelease.joined(separator: "."))
    }

    public static func < (l: SemVer, r: SemVer) -> Bool {
        if l.major != r.major { return l.major < r.major }
        if l.minor != r.minor { return l.minor < r.minor }
        if l.patch != r.patch { return l.patch < r.patch }
        // A release is newer than any of its prereleases.
        if l.prerelease.isEmpty || r.prerelease.isEmpty { return !l.prerelease.isEmpty && r.prerelease.isEmpty }
        for (a, b) in zip(l.prerelease, r.prerelease) where a != b {
            switch (Int(a), Int(b)) {
            case let (x?, y?): return x < y
            case (.some, nil): return true // numeric identifiers sort before alphanumeric ones
            case (nil, .some): return false
            case (nil, nil): return a < b
            }
        }
        return l.prerelease.count < r.prerelease.count
    }

    public static func == (l: SemVer, r: SemVer) -> Bool {
        l.major == r.major && l.minor == r.minor && l.patch == r.patch && l.prerelease == r.prerelease
    }
}

/// The Ed25519 signature over a package's name and sha512.
public enum UpdateSignature {
    /// `postern-update:v1\n<file name, no folder>\n<sha512, base64>` as UTF-8.
    public static func message(file: String, sha512: String) -> Data {
        Data("postern-update:v1\n\(file)\n\(sha512)".utf8)
    }

    /// Whether `signature` (base64) is `publicKey`'s (raw 32 bytes, base64) over that name and hash. Never throws.
    public static func isValid(publicKey: String = UpdateFeed.publicKey, file: String, sha512: String, signature: String?) -> Bool {
        guard let signature, !signature.isEmpty, !file.isEmpty, !sha512.isEmpty,
              let raw = Data(base64Encoded: publicKey), raw.count == 32,
              let key = try? Curve25519.Signing.PublicKey(rawRepresentation: raw),
              let sig = Data(base64Encoded: signature.trimmingCharacters(in: .whitespacesAndNewlines)), sig.count == 64
        else { return false }
        return key.isValidSignature(sig, for: message(file: file, sha512: sha512))
    }
}

/// What a manifest offers this copy, or why nothing.
public enum UpdateOffer: Equatable, Sendable {
    /// Nothing newer on this channel.
    case upToDate
    /// A newer version, with the package for `target`, already checked against the signature.
    case available(version: String, file: UpdateManifest.UpdateFile, url: URL)
    /// A newer version that can't be taken: no package for this Mac, outside the feed, or not signed.
    case refused(version: String, reason: String)
}

public enum UpdatePolicy {
    /// Decides on `manifest` for an app at `current` on `channel`: newer (semver), not a prerelease
    /// on stable, the target present, its path inside the channel folder, and its signature valid.
    /// Nothing is downloaded before this says `.available`.
    public static func offer(_ manifest: UpdateManifest, current: String, channel: UpdateChannel, target: String,
                             base: URL, publicKey: String = UpdateFeed.publicKey) -> UpdateOffer {
        guard manifest.schema <= UpdateManifest.supportedSchema, let new = SemVer(manifest.version) else { return .upToDate }
        guard isNewer(manifest.version, than: current, channel: channel) else { return .upToDate }
        let v = new.description
        guard let entry = manifest.files[target], let path = entry.file, let name = entry.name,
              let sha = entry.sha512, entry.size ?? 0 > 0 else {
            return .refused(version: v, reason: String(localized: "Postern \(v) has no download for this Mac."))
        }
        guard let url = fileURL(path, base: base, channel: channel) else {
            return .refused(version: v, reason: String(localized: "Postern \(v) points outside the update server."))
        }
        guard UpdateSignature.isValid(publicKey: publicKey, file: name, sha512: sha, signature: entry.sig) else {
            return .refused(version: v, reason: String(localized: "Postern \(v) isn't signed with Postern's key, so it wasn't downloaded."))
        }
        return .available(version: v, file: entry, url: url)
    }

    /// `candidate` is newer than `current`, and a prerelease only on the beta channel.
    public static func isNewer(_ candidate: String, than current: String, channel: UpdateChannel) -> Bool {
        guard let c = SemVer(candidate) else { return false }
        if c.isPrerelease && channel != .beta { return false }
        guard let mine = SemVer(current) else { return true }
        return c > mine
    }

    /// Whether a version belongs to `channel` (a prerelease only to beta).
    public static func belongs(_ version: String, to channel: UpdateChannel) -> Bool {
        channel == .beta || SemVer(version).map { !$0.isPrerelease } ?? false
    }

    /// `<base>/<channel>/<path>` for a relative path that stays inside the channel folder.
    public static func fileURL(_ path: String, base: URL, channel: UpdateChannel) -> URL? {
        guard !path.isEmpty, !path.hasPrefix("/"), !path.contains("\\"), !path.contains(":"), !path.contains("?"), !path.contains("#") else { return nil }
        let parts = path.split(separator: "/", omittingEmptySubsequences: false)
        guard !parts.contains(where: { $0.isEmpty || $0 == "." || $0 == ".." || $0.contains("%") }) else { return nil }
        var url = base.appendingPathComponent(channel.rawValue)
        for p in parts { url.appendPathComponent(String(p)) }
        return url
    }
}

/// SHA-512 of a file, base64, read in pieces.
public func sha512Base64(of file: URL) throws -> String {
    let handle = try FileHandle(forReadingFrom: file)
    defer { try? handle.close() }
    var hash = SHA512()
    while let chunk = try handle.read(upToCount: 1 << 20), !chunk.isEmpty { hash.update(data: chunk) }
    return Data(hash.finalize()).base64EncodedString()
}
#endif
