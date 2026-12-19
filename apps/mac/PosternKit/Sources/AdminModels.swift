import Foundation

// Hub administration (protocol "Admin"): status, people, invites, the Google and Microsoft
// app registrations, and the health of every mailbox on the Hub. Admins only.

public struct AdminStatus: Decodable, Sendable, Hashable {
    public struct Relay: Decodable, Sendable, Hashable { public var configured: Bool; public var ok: Bool }

    public var version: String
    public var uptimeSeconds: Int
    public var dataDir: String
    public var dbSizeBytes: Int64
    public var blobSizeBytes: Int64
    public var freeDiskBytes: Int64
    public var users: Int
    public var publicUrl: String?
    public var tls: Bool
    public var relay: Relay
    public var lastBackupAt: Date?
    public var warnings: [String]

    enum CodingKeys: String, CodingKey { case version, uptimeSeconds, dataDir, dbSizeBytes, blobSizeBytes, freeDiskBytes, users, publicUrl, tls, relay, lastBackupAt, warnings }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        version = try c.string(.version)
        uptimeSeconds = try c.int(.uptimeSeconds)
        dataDir = try c.string(.dataDir)
        dbSizeBytes = try c.decodeIfPresent(Int64.self, forKey: .dbSizeBytes) ?? 0
        blobSizeBytes = try c.decodeIfPresent(Int64.self, forKey: .blobSizeBytes) ?? 0
        freeDiskBytes = try c.decodeIfPresent(Int64.self, forKey: .freeDiskBytes) ?? 0
        users = try c.int(.users)
        publicUrl = try c.decodeIfPresent(String.self, forKey: .publicUrl)
        tls = try c.bool(.tls)
        relay = try c.decodeIfPresent(Relay.self, forKey: .relay) ?? Relay(configured: false, ok: false)
        lastBackupAt = try c.date(.lastBackupAt)
        warnings = try c.list(.warnings)
    }

    /// "3 days, 4 hours" / "5 hours" (web uptime()).
    public var uptimeText: String {
        let d = uptimeSeconds / 86400
        let h = (uptimeSeconds % 86400) / 3600
        func days(_ v: Int) -> String { String(localized: "\(v) days") }
        func hours(_ v: Int) -> String { String(localized: "\(v) hours") }
        return d > 0 ? "\(days(d)), \(hours(h))" : h > 0 ? hours(h) : String(localized: "Less than an hour")
    }
}

public struct AdminUser: Decodable, Sendable, Hashable, Identifiable {
    public var id: ID
    public var email: String
    public var name: String
    public var role: String
    public var totpEnabled: Bool
    public var passkeyCount: Int
    public var createdAt: Date?
    public var disabled: Bool
    public var mailboxCount: Int
    public var lastSeenAt: Date?
    /// The user has an encryption password (docs/dev/ZERO-ACCESS.md): a reset needs "start over".
    public var zeroAccess: Bool

    public var isAdmin: Bool { role == "admin" }

    enum CodingKeys: String, CodingKey { case id, email, name, role, totpEnabled, passkeyCount, createdAt, disabled, mailboxCount, lastSeenAt, zeroAccess }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(ID.self, forKey: .id)
        email = try c.string(.email)
        name = try c.string(.name)
        role = try c.string(.role, default: "member")
        totpEnabled = try c.bool(.totpEnabled)
        passkeyCount = try c.int(.passkeyCount)
        createdAt = try c.date(.createdAt)
        disabled = try c.bool(.disabled)
        mailboxCount = try c.int(.mailboxCount)
        lastSeenAt = try c.date(.lastSeenAt)
        zeroAccess = try c.bool(.zeroAccess)
    }
}

public struct AdminInvite: Decodable, Sendable, Hashable, Identifiable {
    public var id: ID
    public var code: String
    public var url: String
    public var email: String?
    public var role: String
    public var expiresAt: Date?
    public var createdAt: Date?
    public var usedAt: Date?

    enum CodingKeys: String, CodingKey { case id, code, url, email, role, expiresAt, createdAt, usedAt }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(ID.self, forKey: .id)
        code = try c.string(.code)
        url = try c.string(.url)
        email = try c.decodeIfPresent(String.self, forKey: .email).flatMap { $0.isEmpty ? nil : $0 }
        role = try c.string(.role, default: "member")
        expiresAt = try c.date(.expiresAt)
        createdAt = try c.date(.createdAt)
        usedAt = try c.date(.usedAt)
    }
}

public struct AdminProviderApps: Decodable, Sendable, Hashable {
    public struct Google: Decodable, Sendable, Hashable { public var clientId: String; public var hasSecret: Bool; public var redirectUri: String; public var source: String }
    public struct Microsoft: Decodable, Sendable, Hashable { public var clientId: String; public var tenant: String; public var source: String }

    public var google: Google
    public var microsoft: Microsoft
}

public struct AdminSyncHealth: Decodable, Sendable, Hashable, Identifiable {
    public var mailbox: AccountsMailbox
    public var ownerEmail: String
    public var messageCount: Int
    public var lastError: String?
    public var lastErrorAt: Date?
    public var lagSeconds: Int?

    public var id: ID { mailbox.id }

    enum CodingKeys: String, CodingKey { case mailbox, ownerEmail, messageCount, lastError, lastErrorAt, lagSeconds }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        mailbox = try c.decode(AccountsMailbox.self, forKey: .mailbox)
        ownerEmail = try c.string(.ownerEmail)
        messageCount = try c.int(.messageCount)
        lastError = try c.decodeIfPresent(String.self, forKey: .lastError).flatMap { $0.isEmpty ? nil : $0 }
        lastErrorAt = try c.date(.lastErrorAt)
        lagSeconds = try c.decodeIfPresent(Int.self, forKey: .lagSeconds)
    }
}
