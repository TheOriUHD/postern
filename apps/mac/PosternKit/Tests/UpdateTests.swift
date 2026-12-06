#if POSTERN_UPDATER
import CryptoKit
import Foundation
import Testing
@testable import PosternKit

/// The direct build's updater (docs/dev/UPDATES.md): manifest, versions, signatures.
///
/// The vector below was signed with the real release key (~/.postern-release/update-signing.key,
/// which never enters the repository) over
/// "postern-update:v1\nPostern-0.9.0-mac.zip\n<sha512 of the bytes 'postern test package'>".
struct UpdateTests {
    static let packageBytes = Data("postern test package".utf8)
    static let sha = "zRCdiQy0hJZDXVcCYXCjUrsdBhaSpm2ZKAlkYbv0LsdQ2lAz6rFrDvtuVJa8UQH1aKG88ALrBnVYiZ7GMS3dew=="
    static let sig = "BdyOQ2ivzGQ1v0KrUJe5AVX74lNOgsKQEs1pklzcvz/or5cW7BdkkebRjTWp8I9eovFGN9t2736Am4ekR6H4Dw=="
    static let base = URL(string: "https://postern-updates.theoriginuhd.de")!

    static func manifest(version: String = "0.9.0", sha: String = sha, sig: String? = sig,
                         file: String = "0.9.0/Postern-0.9.0-mac.zip") -> UpdateManifest {
        UpdateManifest(version: version, files: [UpdateFeed.zipTarget: .init(file: file, size: 20, sha512: sha, sig: sig)])
    }

    // MARK: Manifest

    @Test func parsesTheContractExample() throws {
        let json = """
        {
          "schema": 1, "version": "0.9.0", "date": "2026-12-08T10:00:00Z",
          "notes": "https://postern.theoriginuhd.de/changelog/#0.9.0",
          "files": {
            "macos-universal-zip": { "file": "0.9.0/Postern-0.9.0-mac.zip", "size": 1234, "sha512": "abc", "sig": "def" },
            "macos-universal-dmg": { "file": "0.9.0/Postern-0.9.0.dmg", "size": 99.0, "sha512": "x", "sig": "y" },
            "linux-x64-deb": { "file": "…" },
            "hub-image": { "image": "ghcr.io/theoriuhd/postern-hub", "tag": "0.9.0" },
            "future-thing": 42
          },
          "somethingNew": true
        }
        """
        let m = try UpdateManifest.parse(Data(json.utf8))
        #expect(m.schema == 1)
        #expect(m.version == "0.9.0")
        #expect(m.notes == "https://postern.theoriginuhd.de/changelog/#0.9.0")
        let zip = try #require(m.files[UpdateFeed.zipTarget])
        #expect(zip == .init(file: "0.9.0/Postern-0.9.0-mac.zip", size: 1234, sha512: "abc", sig: "def"))
        #expect(zip.name == "Postern-0.9.0-mac.zip")
        #expect(m.files[UpdateFeed.dmgTarget]?.size == 99)
        // Targets of other kinds are skipped, not fatal.
        #expect(m.files["future-thing"] == nil)
        #expect(m.files["hub-image"]?.file == nil)
    }

    @Test func rejectsAManifestWithoutVersion() {
        #expect(throws: (any Error).self) { try UpdateManifest.parse(Data(#"{"schema":1,"files":{}}"#.utf8)) }
        #expect(throws: (any Error).self) { try UpdateManifest.parse(Data("<html>".utf8)) }
    }

    @Test func aNewerSchemaIsNotFollowed() {
        var m = Self.manifest(version: "9.0.0")
        m.schema = 2
        #expect(UpdatePolicy.offer(m, current: "0.8.0", channel: .stable, target: UpdateFeed.zipTarget, base: Self.base) == .upToDate)
    }

    // MARK: Versions

    @Test(arguments: [
        ("0.9.1", "0.9.0", true),
        ("0.10.0", "0.9.9", true),
        ("1.0.0", "0.99.99", true),
        ("0.9.0", "0.9.0", false),
        ("0.8.9", "0.9.0", false),
        ("0.9.0", "0.9.0-beta.3", true),       // a release is newer than its prereleases
        ("0.9.0-beta.2", "0.9.0-beta.10", false), // numeric identifiers compare as numbers
        ("0.9.0-beta.10", "0.9.0-beta.2", true),
        ("0.9.0-rc.1", "0.9.0-beta.9", true),   // alphanumeric identifiers compare as text
        ("0.9.0-beta", "0.9.0-alpha.1", true),
        ("0.9.0-alpha.1", "0.9.0-alpha", true), // more identifiers sort later
        ("0.9.0-1", "0.9.0-alpha", false),      // numeric sorts before alphanumeric
        ("v0.9.1", "0.9.0", true),
        ("0.9.0+build.7", "0.9.0", false),      // build metadata is ignored
    ])
    func semverOrder(_ a: String, _ b: String, _ newer: Bool) throws {
        let x = try #require(SemVer(a)), y = try #require(SemVer(b))
        #expect((x > y) == newer)
    }

    @Test(arguments: ["", "1", "1.2", "1.2.3.4", "a.b.c", "1.2.-3", "1.2.3-", "1.2.3-beta..1", "1.2.3-bé"])
    func invalidVersions(_ text: String) {
        #expect(SemVer(text) == nil)
    }

    @Test func prereleasesOnlyOnBeta() {
        #expect(UpdatePolicy.isNewer("0.9.1-beta.1", than: "0.9.0", channel: .beta))
        #expect(!UpdatePolicy.isNewer("0.9.1-beta.1", than: "0.9.0", channel: .stable))
        #expect(UpdatePolicy.isNewer("0.9.1", than: "0.9.1-beta.3", channel: .stable))
        #expect(UpdatePolicy.isNewer("0.9.1", than: "0.9.0", channel: .beta))
        #expect(!UpdatePolicy.isNewer("garbage", than: "0.9.0", channel: .beta))
        #expect(UpdatePolicy.belongs("0.9.0", to: .stable))
        #expect(!UpdatePolicy.belongs("0.9.1-beta.1", to: .stable))
        #expect(UpdatePolicy.belongs("0.9.1-beta.1", to: .beta))

        let beta = Self.manifest(version: "0.9.1-beta.1", sig: nil, file: "0.9.1-beta.1/Postern-0.9.1-beta.1-mac.zip")
        #expect(UpdatePolicy.offer(beta, current: "0.9.0", channel: .stable, target: UpdateFeed.zipTarget, base: Self.base) == .upToDate)
        // On beta it is offered, and then refused here because this test manifest isn't signed.
        if case .refused = UpdatePolicy.offer(beta, current: "0.9.0", channel: .beta, target: UpdateFeed.zipTarget, base: Self.base) {} else {
            Issue.record("expected the unsigned beta to be refused")
        }
    }

    // MARK: Signatures

    @Test func goodSignature() {
        #expect(UpdateSignature.isValid(file: "Postern-0.9.0-mac.zip", sha512: Self.sha, signature: Self.sig))
        let m = Self.manifest()
        let offer = UpdatePolicy.offer(m, current: "0.8.0", channel: .stable, target: UpdateFeed.zipTarget, base: Self.base)
        #expect(offer == .available(version: "0.9.0", file: m.files[UpdateFeed.zipTarget]!,
                                    url: URL(string: "https://postern-updates.theoriginuhd.de/stable/0.9.0/Postern-0.9.0-mac.zip")!))
        // The sha in the vector is the real hash of the package bytes.
        #expect(Data(SHA512.hash(data: Self.packageBytes)).base64EncodedString() == Self.sha)
    }

    @Test func wrongKey() {
        let other = Curve25519.Signing.PrivateKey()
        let forged = try! other.signature(for: UpdateSignature.message(file: "Postern-0.9.0-mac.zip", sha512: Self.sha)).base64EncodedString()
        // It is a valid signature, only by another key…
        #expect(UpdateSignature.isValid(publicKey: other.publicKey.rawRepresentation.base64EncodedString(),
                                        file: "Postern-0.9.0-mac.zip", sha512: Self.sha, signature: forged))
        // …which the built-in key refuses.
        #expect(!UpdateSignature.isValid(file: "Postern-0.9.0-mac.zip", sha512: Self.sha, signature: forged))
        // And the real signature doesn't verify with another key either.
        #expect(!UpdateSignature.isValid(publicKey: other.publicKey.rawRepresentation.base64EncodedString(),
                                         file: "Postern-0.9.0-mac.zip", sha512: Self.sha, signature: Self.sig))
        let offer = UpdatePolicy.offer(Self.manifest(sig: forged), current: "0.8.0", channel: .stable, target: UpdateFeed.zipTarget, base: Self.base)
        #expect(offer == .refused(version: "0.9.0", reason: String(localized: "Postern 0.9.0 isn't signed with Postern's key, so it wasn't downloaded.")))
    }

    @Test func tamperedSha() {
        var tampered = Data(base64Encoded: Self.sha)!
        tampered[0] ^= 0x01
        let sha = tampered.base64EncodedString()
        #expect(!UpdateSignature.isValid(file: "Postern-0.9.0-mac.zip", sha512: sha, signature: Self.sig))
        if case .refused = UpdatePolicy.offer(Self.manifest(sha: sha), current: "0.8.0", channel: .stable, target: UpdateFeed.zipTarget, base: Self.base) {} else {
            Issue.record("a manifest whose sha512 was changed must be refused")
        }
    }

    @Test func tamperedNameOrMessage() {
        // The signature covers the file name: the same package under another name is refused.
        #expect(!UpdateSignature.isValid(file: "Postern-0.9.1-mac.zip", sha512: Self.sha, signature: Self.sig))
        let m = Self.manifest(version: "0.9.1", file: "0.9.1/Postern-0.9.1-mac.zip")
        if case .refused = UpdatePolicy.offer(m, current: "0.9.0", channel: .stable, target: UpdateFeed.zipTarget, base: Self.base) {} else {
            Issue.record("a renamed package must be refused")
        }
        var bad = Data(base64Encoded: Self.sig)!
        bad[10] ^= 0x80
        #expect(!UpdateSignature.isValid(file: "Postern-0.9.0-mac.zip", sha512: Self.sha, signature: bad.base64EncodedString()))
    }

    @Test func missingSignature() {
        #expect(!UpdateSignature.isValid(file: "Postern-0.9.0-mac.zip", sha512: Self.sha, signature: nil))
        #expect(!UpdateSignature.isValid(file: "Postern-0.9.0-mac.zip", sha512: Self.sha, signature: ""))
        #expect(!UpdateSignature.isValid(file: "Postern-0.9.0-mac.zip", sha512: Self.sha, signature: "not base64!"))
        #expect(!UpdateSignature.isValid(file: "Postern-0.9.0-mac.zip", sha512: Self.sha, signature: "AAAA"))
        #expect(!UpdateSignature.isValid(publicKey: "short", file: "Postern-0.9.0-mac.zip", sha512: Self.sha, signature: Self.sig))
        let offer = UpdatePolicy.offer(Self.manifest(sig: nil), current: "0.8.0", channel: .stable, target: UpdateFeed.zipTarget, base: Self.base)
        #expect(offer == .refused(version: "0.9.0", reason: String(localized: "Postern 0.9.0 isn't signed with Postern's key, so it wasn't downloaded.")))
    }

    // MARK: Offer details

    @Test func noPackageForThisMac() {
        let m = UpdateManifest(version: "0.9.0", files: ["windows-x64-setup": .init(file: "0.9.0/x.exe", size: 1, sha512: "a", sig: "b")])
        if case .refused = UpdatePolicy.offer(m, current: "0.8.0", channel: .stable, target: UpdateFeed.zipTarget, base: Self.base) {} else {
            Issue.record("a release without a Mac package must not be offered as installable")
        }
        #expect(UpdatePolicy.offer(Self.manifest(), current: "0.9.0", channel: .stable, target: UpdateFeed.zipTarget, base: Self.base) == .upToDate)
        #expect(UpdatePolicy.offer(Self.manifest(), current: "1.0.0", channel: .stable, target: UpdateFeed.zipTarget, base: Self.base) == .upToDate)
    }

    @Test(arguments: ["../evil/Postern-0.9.0-mac.zip", "/0.9.0/Postern-0.9.0-mac.zip", "https://evil.test/Postern-0.9.0-mac.zip",
                      "0.9.0//Postern-0.9.0-mac.zip", "0.9.0/%2e%2e/Postern-0.9.0-mac.zip", "0.9.0/./Postern-0.9.0-mac.zip",
                      "0.9.0\\Postern-0.9.0-mac.zip", "0.9.0/Postern-0.9.0-mac.zip?x=1"])
    func pathsStayInTheFeed(_ path: String) {
        #expect(UpdatePolicy.fileURL(path, base: Self.base, channel: .stable) == nil)
        if case .refused = UpdatePolicy.offer(Self.manifest(file: path), current: "0.8.0", channel: .stable, target: UpdateFeed.zipTarget, base: Self.base) {} else {
            Issue.record("\(path) must be refused")
        }
    }

    @Test func feedBaseFromEnvironment() {
        #expect(UpdateFeed.base(environment: [:]) == UpdateFeed.defaultBase)
        #expect(UpdateFeed.base(environment: ["POSTERN_UPDATE_FEED": "http://127.0.0.1:8765/"]).absoluteString == "http://127.0.0.1:8765")
        #expect(UpdateFeed.base(environment: ["POSTERN_UPDATE_FEED": "file:///tmp"]) == UpdateFeed.defaultBase)
        #expect(UpdateFeed.manifestURL(base: UpdateFeed.defaultBase, channel: .beta).absoluteString
                == "https://postern-updates.theoriginuhd.de/beta/latest.json")
    }

    // MARK: Package and bundle checks

    @Test func packageSizeAndHash() throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: dir) }
        let file = dir.appendingPathComponent("Postern-0.9.0-mac.zip")
        try Self.packageBytes.write(to: file)
        try Updater.verifyPackage(file, sha512: Self.sha, size: Int64(Self.packageBytes.count))
        #expect(throws: UpdateError.wrongSize(expected: 21, actual: 20)) { try Updater.verifyPackage(file, sha512: Self.sha, size: 21) }
        try Data("postern test packagE".utf8).write(to: file)
        #expect(throws: UpdateError.damaged) { try Updater.verifyPackage(file, sha512: Self.sha, size: 20) }
    }

    @Test func unsignedBundleIsRefused() throws {
        let app = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString).appendingPathComponent("Postern.app")
        let contents = app.appendingPathComponent("Contents")
        try FileManager.default.createDirectory(at: contents.appendingPathComponent("MacOS"), withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: app.deletingLastPathComponent()) }
        let info: [String: Any] = ["CFBundleIdentifier": "app.postern", "CFBundleExecutable": "Postern",
                                   "CFBundleShortVersionString": "0.9.0", "PosternVersion": "0.9.1-beta.1", "CFBundlePackageType": "APPL"]
        try PropertyListSerialization.data(fromPropertyList: info, format: .xml, options: 0).write(to: contents.appendingPathComponent("Info.plist"))
        try Data("#!/bin/sh\n".utf8).write(to: contents.appendingPathComponent("MacOS/Postern"))
        #expect(throws: UpdateError.otherApp) { try Updater.verifyBundle(app, team: "WG7XM5NA8P", identifier: "app.postern.other", version: "0.9.1-beta.1") }
        #expect(throws: UpdateError.wrongVersion("0.9.1-beta.1")) { try Updater.verifyBundle(app, team: "WG7XM5NA8P", identifier: "app.postern", version: "0.9.2") }
        #expect(throws: UpdateError.self) { try Updater.verifyBundle(app, team: "WG7XM5NA8P", identifier: "app.postern", version: "0.9.1-beta.1") }
    }

    @Test func whereItCanReplaceItself() {
        let ok: (String) -> Bool = { _ in true }
        #expect(Updater.reasonItCannotReplaceItself(bundle: URL(fileURLWithPath: "/Applications/Postern.app"), environment: [:], writable: ok) == nil)
        #expect(Updater.reasonItCannotReplaceItself(bundle: URL(fileURLWithPath: "/Applications/Postern.app"), environment: ["APP_SANDBOX_CONTAINER_ID": "x"], writable: ok) != nil)
        #expect(Updater.reasonItCannotReplaceItself(bundle: URL(fileURLWithPath: "/private/var/folders/x/AppTranslocation/ABC/d/Postern.app"), environment: [:], writable: ok) != nil)
        #expect(Updater.reasonItCannotReplaceItself(bundle: URL(fileURLWithPath: "/Applications/Postern.app"), environment: [:], writable: { _ in false }) != nil)
        #expect(Updater.reasonItCannotReplaceItself(bundle: URL(fileURLWithPath: "/usr/local/bin/postern"), environment: [:], writable: ok) != nil)
    }
}
#endif
