import Foundation
import Observation

// S/MIME signing certificates (docs/dev/SMIME.md). A person adds a .p12/.pfx file once, on any
// device; the Hub keeps it and every message from that address is signed. The apps only list,
// add, switch and remove; the Hub and the engine do the signing.

public struct SmimeCertificate: Decodable, Sendable, Hashable, Identifiable {
    public var id: ID
    public var emails: [String]
    public var name: String
    public var issuer: String
    public var notAfter: Date?
    public var expired: Bool
    public var signByDefault: Bool

    enum CodingKeys: String, CodingKey { case id, emails, name, issuer, notAfter, expired, signByDefault }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(ID.self, forKey: .id)
        emails = try c.list(.emails)
        name = try c.string(.name)
        issuer = try c.string(.issuer)
        notAfter = try c.date(.notAfter)
        expired = try c.bool(.expired)
        signByDefault = try c.bool(.signByDefault)
    }

    public func covers(_ email: String) -> Bool {
        emails.contains { $0.caseInsensitiveCompare(email) == .orderedSame }
    }

    /// Whether a message from this address is signed when nobody chose.
    public var signsByDefault: Bool { signByDefault && !expired }

    /// A sentence about an expired certificate or one that expires within 30 days; nil otherwise.
    public func expiryWarning(now: Date = Date()) -> String? {
        if expired || (notAfter.map { $0 <= now } ?? false) {
            return String(localized: "This certificate has expired. Add the new one to keep signing.")
        }
        guard let notAfter, notAfter < now.addingTimeInterval(30 * 86400) else { return nil }
        return String(localized: "Expires on \(notAfter.formatted(date: .abbreviated, time: .omitted)). Add the new one soon.")
    }
}

extension APIClient {
    public func smimeCertificates() async throws -> [SmimeCertificate] {
        try await list("/api/v1/smime", key: "certificates")
    }

    private struct SmimeAnswer: Decodable { var certificate: SmimeCertificate }

    /// Adds a .p12/.pfx file. The password opens it once and is not kept.
    public func addSmimeCertificate(file: Data, password: String) async throws -> SmimeCertificate {
        let body = ["data": file.base64EncodedString(), "password": password]
        return try await send("POST", "/api/v1/smime", json: body, as: SmimeAnswer.self).certificate
    }

    public func setSmimeSignByDefault(_ id: ID, _ on: Bool) async throws -> SmimeCertificate {
        try await send("PATCH", "/api/v1/smime/\(Self.escape(id))", json: ["signByDefault": on], as: SmimeAnswer.self).certificate
    }

    public func removeSmimeCertificate(_ id: ID) async throws {
        _ = try await perform(request("DELETE", "/api/v1/smime/\(Self.escape(id))"))
    }
}

/// The last list each signed-in client saw, so the composer still offers its toggle while the
/// Hub is away (the engine signs from its own copy then).
@MainActor
public enum SmimeCache {
    private static var lists: [ObjectIdentifier: [SmimeCertificate]] = [:]

    public static func known(_ api: APIClient) -> [SmimeCertificate] { lists[ObjectIdentifier(api)] ?? [] }

    static func note(_ list: [SmimeCertificate], _ api: APIClient) { lists[ObjectIdentifier(api)] = list }

    /// Asks again; keeps the last answer when that fails.
    public static func refresh(_ api: APIClient) async -> [SmimeCertificate] {
        if let list = try? await api.smimeCertificates() { note(list, api) }
        return known(api)
    }
}

/// The "Digital Signatures" settings screen (Mac and iPhone).
@MainActor
@Observable
public final class SmimeSettingsModel {
    public enum Phase: Equatable { case loading, loaded, failed(String) }

    public private(set) var phase = Phase.loading
    public private(set) var certificates: [SmimeCertificate] = []
    public private(set) var busy = false
    /// Why adding failed, in the Hub's own words.
    public var addError: String?
    /// Why switching or removing failed.
    public var changeError: String?
    public let api: APIClient

    public init(api: APIClient) { self.api = api }

    public func load() async {
        do {
            certificates = try await api.smimeCertificates()
            SmimeCache.note(certificates, api)
            phase = .loaded
        } catch is CancellationError {
        } catch {
            phase = .failed(SettingsErrorText.describe(error))
        }
    }

    /// Reads a chosen file (security-scoped when it comes from the file picker).
    public static func read(_ url: URL) -> Data? {
        let access = url.startAccessingSecurityScopedResource()
        defer { if access { url.stopAccessingSecurityScopedResource() } }
        return try? Data(contentsOf: url)
    }

    /// True when the certificate was added.
    public func add(file: Data, password: String) async -> Bool {
        busy = true
        defer { busy = false }
        addError = nil
        do {
            _ = try await api.addSmimeCertificate(file: file, password: password)
            await load()
            return true
        } catch let APIError.server(status, _, message) where status == 400 && !message.isEmpty {
            addError = message
        } catch {
            addError = SettingsErrorText.describe(error)
        }
        return false
    }

    public func setSignByDefault(_ certificate: SmimeCertificate, _ on: Bool) async {
        guard let i = certificates.firstIndex(where: { $0.id == certificate.id }) else { return }
        changeError = nil
        certificates[i].signByDefault = on
        do {
            _ = try await api.setSmimeSignByDefault(certificate.id, on)
            SmimeCache.note(certificates, api)
        } catch {
            changeError = SettingsErrorText.describe(error)
            await load()
        }
    }

    public func remove(_ certificate: SmimeCertificate) async {
        changeError = nil
        do {
            try await api.removeSmimeCertificate(certificate.id)
        } catch {
            changeError = SettingsErrorText.describe(error)
        }
        await load()
    }
}
