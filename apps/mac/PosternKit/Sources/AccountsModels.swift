import Foundation

// The account (profile, password, two-step verification, passkeys, security log) and the
// mailboxes with everything the Mailboxes settings show and the add-mailbox flow needs.

// MARK: - Account

/// protocol `User`, all fields.
public struct AccountsUser: Codable, Sendable, Hashable, Identifiable {
    public var id: ID
    public var email: String
    public var name: String
    public var role: String // "admin" | "member"
    public var totpEnabled: Bool
    public var passkeyCount: Int
    public var createdAt: Date?

    public var isAdmin: Bool { role == "admin" }

    enum CodingKeys: String, CodingKey { case id, email, name, role, totpEnabled, passkeyCount, createdAt }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(ID.self, forKey: .id)
        email = try c.string(.email)
        name = try c.string(.name)
        role = try c.string(.role, default: "member")
        totpEnabled = try c.bool(.totpEnabled)
        passkeyCount = try c.int(.passkeyCount)
        createdAt = try c.date(.createdAt)
    }
}

/// GET /api/v1/auth/session → {user, device}
public struct AccountsSession: Decodable, Sendable {
    public var user: AccountsUser
    public var device: DevicesDevice
}

public struct AccountsPasskey: Codable, Sendable, Hashable, Identifiable {
    public var id: ID
    public var name: String
    public var createdAt: Date?
    public var lastUsedAt: Date?

    enum CodingKeys: String, CodingKey { case id, name, createdAt, lastUsedAt }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(ID.self, forKey: .id)
        name = try c.string(.name)
        createdAt = try c.date(.createdAt)
        lastUsedAt = try c.date(.lastUsedAt)
    }
}

public struct AccountsSecurityEvent: Codable, Sendable, Hashable, Identifiable {
    public var id: ID
    public var kind: String
    public var at: Date?
    public var deviceName: String?
    public var ip: String?
    public var detail: String?

    enum CodingKeys: String, CodingKey { case id, kind, at, deviceName, ip, detail }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(ID.self, forKey: .id)
        kind = try c.string(.kind)
        at = try c.date(.at)
        deviceName = try c.decodeIfPresent(String.self, forKey: .deviceName)
        ip = try c.decodeIfPresent(String.self, forKey: .ip)
        detail = try c.decodeIfPresent(String.self, forKey: .detail)
    }

    /// The web's EVENT_LABEL, word for word.
    public var label: String {
        switch kind {
        case "login": String(localized: "Signed in")
        case "login_failed": String(localized: "Failed sign-in attempt")
        case "logout": String(localized: "Signed out")
        case "device_paired": String(localized: "Device connected")
        case "device_revoked": String(localized: "Device signed out")
        case "password_changed": String(localized: "Password changed")
        case "totp_enabled": String(localized: "Two-step verification turned on")
        case "totp_disabled": String(localized: "Two-step verification turned off")
        case "passkey_added": String(localized: "Passkey added")
        case "passkey_removed": String(localized: "Passkey removed")
        case "mailbox_added": String(localized: "Mailbox added")
        case "mailbox_removed": String(localized: "Mailbox removed")
        case "export": String(localized: "Settings exported")
        case "vault_access": String(localized: "Mailbox sign-ins sent to one of your devices")
        case "encryption_enabled": String(localized: "Encryption password turned on")
        case "encryption_disabled": String(localized: "Encryption password turned off")
        case "password_recovered": String(localized: "New password set with the recovery key")
        case "recovery_failed": String(localized: "Failed attempt with a recovery key")
        default: String(localized: "Account activity")
        }
    }

    public var isWarning: Bool { kind == "login_failed" }

    /// "Settings Dev Mac · 127.0.0.1 · app sign-in"
    public var meta: String { [deviceName, ip, detail].compactMap { $0?.isEmpty == false ? $0 : nil }.joined(separator: " · ") }
}

public struct AccountsTotpSetup: Codable, Sendable, Hashable {
    public var secret: String
    public var otpauthUrl: String

    /// "JBSW Y3DP EHPK 3PXP" for reading out.
    public var groupedSecret: String {
        stride(from: 0, to: secret.count, by: 4).map { i -> String in
            let s = secret.index(secret.startIndex, offsetBy: i)
            let e = secret.index(s, offsetBy: min(4, secret.count - i))
            return String(secret[s..<e])
        }.joined(separator: " ")
    }
}

public struct AccountsRecoveryCodes: Codable, Sendable, Hashable {
    public var recoveryCodes: [String]
}

// MARK: - Mailboxes

public struct AccountsServerConfig: Codable, Sendable, Hashable {
    public enum Security: String, Codable, Sendable, CaseIterable { case tls, starttls, none }

    public var host: String
    public var port: Int
    public var security: Security
    public var insecureSkipVerify: Bool?

    public init(host: String, port: Int, security: Security, insecureSkipVerify: Bool? = nil) {
        self.host = host
        self.port = port
        self.security = security
        self.insecureSkipVerify = insecureSkipVerify
    }

    enum CodingKeys: String, CodingKey { case host, port, security, insecureSkipVerify }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        host = try c.string(.host)
        port = try c.int(.port)
        security = try c.lenient(.security, fallback: .tls)
        insecureSkipVerify = try c.decodeIfPresent(Bool.self, forKey: .insecureSkipVerify)
    }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(host, forKey: .host)
        try c.encode(port, forKey: .port)
        try c.encode(security, forKey: .security)
        if let insecureSkipVerify { try c.encode(insecureSkipVerify, forKey: .insecureSkipVerify) }
    }

    public var isComplete: Bool { !host.trimmingCharacters(in: .whitespaces).isEmpty && (1...65535).contains(port) }
}

/// protocol `Mailbox`, every field (the mail window's `Mailbox` keeps only what it shows).
public struct AccountsMailbox: Decodable, Sendable, Hashable, Identifiable {
    public enum Notify: String, Codable, Sendable, CaseIterable { case `default`, all, vip, people, none }
    /// protocol MAILBOX_SOUNDS: chime/bell/ping ship in every app as `<name>.wav`.
    public enum Sound: String, Codable, Sendable, CaseIterable {
        case `default`, chime, bell, ping, none
        /// The bundled file name ("chime.wav"); nil for the platform's default and for silence.
        public var fileName: String? {
            switch self {
            case .chime, .bell, .ping: "\(rawValue).wav"
            case .default, .none: nil
            }
        }
    }

    public var id: ID
    public var email: String
    public var displayName: String
    public var provider: String // imap | gmail | microsoft | jmap
    public var providerLabel: String
    public var color: String
    public var status: MailboxStatus
    public var statusMessage: String?
    public var lastSyncAt: Date?
    public var checkPending: Bool
    public var backfillDone: Bool
    public var backfillProgress: Double
    public var notify: Notify
    public var sound: Sound
    public var sortOrder: Int
    public var createdAt: Date?
    public var imap: AccountsServerConfig?
    public var smtp: AccountsServerConfig?
    public var username: String?
    /// Google / Outlook: "connected" (Postern may use the provider calendar), "available" ("Connect
    /// calendar" can ask for it), nil (not possible for this mailbox).
    public var calendar: String?
    /// The same for the provider's mailbox settings (out-of-office, server filters).
    public var mailSettings: String?
    /// More access (contacts, cloud files, shared mailboxes): what is available and what the sign-in allows.
    public var extras: MailboxExtras
    /// Address-book state when "contacts" is granted.
    public var contacts: MailboxContactsState?
    /// A Microsoft shared or delegated mailbox: the mailbox whose sign-in opens it.
    public var sharedVia: ID?

    enum CodingKeys: String, CodingKey {
        case id, email, displayName, provider, providerLabel, color, status, statusMessage, lastSyncAt, checkPending, backfill, notify, sound, sortOrder, createdAt, imap, smtp, username, calendar, mailSettings
        case extras = "grants", contacts, sharedVia
    }
    enum BackfillKeys: String, CodingKey { case done, progress }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(ID.self, forKey: .id)
        email = try c.string(.email)
        displayName = try c.string(.displayName)
        provider = try c.string(.provider, default: "imap")
        providerLabel = try c.string(.providerLabel)
        color = try c.string(.color, default: "#3b6cf6")
        status = try c.lenient(.status, fallback: .unknown)
        statusMessage = try c.decodeIfPresent(String.self, forKey: .statusMessage).flatMap { $0.isEmpty ? nil : $0 }
        lastSyncAt = try c.date(.lastSyncAt)
        checkPending = try c.decodeIfPresent(Bool.self, forKey: .checkPending) ?? false
        if let b = try? c.nestedContainer(keyedBy: BackfillKeys.self, forKey: .backfill) {
            backfillDone = try b.decodeIfPresent(Bool.self, forKey: .done) ?? false
            backfillProgress = try b.decodeIfPresent(Double.self, forKey: .progress) ?? 0
        } else {
            backfillDone = false
            backfillProgress = 0
        }
        notify = try c.lenient(.notify, fallback: .default)
        sound = (try? c.lenient(.sound, fallback: Sound.default)) ?? .default
        sortOrder = try c.int(.sortOrder)
        createdAt = try c.date(.createdAt)
        imap = try c.decodeIfPresent(AccountsServerConfig.self, forKey: .imap)
        smtp = try c.decodeIfPresent(AccountsServerConfig.self, forKey: .smtp)
        username = try c.decodeIfPresent(String.self, forKey: .username)
        calendar = try c.decodeIfPresent(String.self, forKey: .calendar)
        mailSettings = try c.decodeIfPresent(String.self, forKey: .mailSettings)
        extras = (try? c.decodeIfPresent(MailboxExtras.self, forKey: .extras)) ?? nil ?? MailboxExtras()
        contacts = try? c.decodeIfPresent(MailboxContactsState.self, forKey: .contacts)
        sharedVia = try c.decodeIfPresent(String.self, forKey: .sharedVia).flatMap { $0.isEmpty ? nil : $0 }
    }

    public var isOAuth: Bool { provider == "gmail" || provider == "microsoft" }

    /// Mailbox sync state in words (web mailboxStatusText). Server messages never become the
    /// status itself; they go behind "Technical details".
    public var statusText: AccountsMailboxStatusText { AccountsMailboxStatusText(status: status, message: statusMessage, progress: backfillProgress) }
}

public struct AccountsMailboxStatusText: Sendable, Hashable {
    public enum Tone: Sendable { case ok, warn, error, muted }

    public var text: String
    public var tone: Tone
    public var details: String?

    public init(status: MailboxStatus, message: String?, progress: Double) {
        switch status {
        case .live: (text, tone, details) = (String(localized: "Up to date"), .ok, nil)
        case .backfilling: (text, tone, details) = (String(localized: "Downloading mail, \(Int((progress * 100).rounded()))% done"), .muted, nil)
        case .connecting: (text, tone, details) = (String(localized: "Connecting…"), .muted, nil)
        case .degraded: (text, tone, details) = (String(localized: "Having trouble getting new mail. Trying again automatically."), .warn, message)
        case .authError: (text, tone, details) = (String(localized: "The sign-in no longer works. Reconnect to keep getting mail."), .error, message)
        case .paused: (text, tone, details) = (String(localized: "Paused. No new mail is fetched."), .muted, nil)
        case .unknown: (text, tone, details) = (String(localized: "Checking…"), .muted, nil)
        }
    }

    /// "under a minute", "5 minutes", "3 hours", "2 days" (web formatLag).
    public static func lag(_ seconds: Int) -> String {
        if seconds < 60 { return String(localized: "under a minute") }
        if seconds < 3600 { return String(localized: "\(Int((Double(seconds) / 60).rounded())) minutes") }
        if seconds < 86400 { return String(localized: "\(Int((Double(seconds) / 3600).rounded())) hours") }
        return String(localized: "\(Int((Double(seconds) / 86400).rounded())) days")
    }
}

public enum AccountsAuthMethod: String, Codable, Sendable { case oauth, oauthDevice = "oauth_device", password, token, unknown }

/// POST /api/v1/mailboxes/discover → DiscoverResult
public struct AccountsDiscoverResult: Decodable, Sendable, Hashable {
    public var email: String
    public var provider: String
    public var providerLabel: String
    public var authMethods: [AccountsAuthMethod]
    public var imap: AccountsServerConfig?
    public var smtp: AccountsServerConfig?
    public var jmapSessionUrl: String?
    public var appPasswordUrl: String?
    public var usernameHint: String?
    public var help: String?

    enum CodingKeys: String, CodingKey { case email, provider, providerLabel, authMethods, imap, smtp, jmapSessionUrl, appPasswordUrl, usernameHint, help }

    public init(email: String, provider: String, providerLabel: String, authMethods: [AccountsAuthMethod], imap: AccountsServerConfig? = nil, smtp: AccountsServerConfig? = nil, help: String? = nil) {
        self.email = email
        self.provider = provider
        self.providerLabel = providerLabel
        self.authMethods = authMethods
        self.imap = imap
        self.smtp = smtp
        self.help = help
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        email = try c.string(.email)
        provider = try c.string(.provider, default: "imap")
        providerLabel = try c.string(.providerLabel)
        let raw: [String] = try c.list(.authMethods)
        authMethods = raw.map { AccountsAuthMethod(rawValue: $0) ?? .unknown }.filter { $0 != .unknown }
        imap = try c.decodeIfPresent(AccountsServerConfig.self, forKey: .imap)
        smtp = try c.decodeIfPresent(AccountsServerConfig.self, forKey: .smtp)
        jmapSessionUrl = try c.decodeIfPresent(String.self, forKey: .jmapSessionUrl)
        appPasswordUrl = try c.decodeIfPresent(String.self, forKey: .appPasswordUrl)
        usernameHint = try c.decodeIfPresent(String.self, forKey: .usernameHint)
        help = try c.decodeIfPresent(String.self, forKey: .help)
    }

    /// The web's methodLabel.
    public func label(for m: AccountsAuthMethod) -> String {
        if provider == "microsoft" {
            if m == .oauth { return String(localized: "Sign in with Microsoft") }
            if m == .oauthDevice, authMethods.contains(.oauth) { return String(localized: "Sign in with Microsoft using a code") }
        }
        switch m {
        case .oauth: return String(localized: "Sign in with Google")
        case .oauthDevice: return String(localized: "Sign in with Microsoft")
        case .password: return String(localized: "Use a password")
        case .token: return String(localized: "Use an API token")
        case .unknown: return ""
        }
    }
}

public struct AccountsOAuthStart: Decodable, Sendable { public var authUrl: String }

public struct AccountsDeviceFlowStart: Decodable, Sendable, Hashable {
    public var flowId: ID
    public var userCode: String
    public var verificationUri: String
    public var expiresAt: Date?
    public var interval: Int

    enum CodingKeys: String, CodingKey { case flowId, userCode, verificationUri, expiresAt, interval }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        flowId = try c.decode(ID.self, forKey: .flowId)
        userCode = try c.string(.userCode)
        verificationUri = try c.string(.verificationUri)
        expiresAt = try c.date(.expiresAt)
        interval = try c.decodeIfPresent(Int.self, forKey: .interval) ?? 5
    }
}

public struct AccountsDeviceFlowStatus: Decodable, Sendable {
    public var status: String // pending | complete | expired | error
    public var mailbox: AccountsMailbox?
    public var message: String?
}

/// POST /api/v1/mailboxes → AddMailboxRequest (password and JMAP kinds; the OAuth kind is
/// only for device engines replaying an offline Microsoft sign-in).
public enum AccountsAddMailbox: Encodable, Sendable {
    case password(email: String, displayName: String?, username: String?, password: String, imap: AccountsServerConfig, smtp: AccountsServerConfig)
    case jmap(email: String, displayName: String?, sessionUrl: String, token: String)

    enum CodingKeys: String, CodingKey { case kind, email, displayName, username, password, imap, smtp, sessionUrl, token }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        switch self {
        case let .password(email, displayName, username, password, imap, smtp):
            try c.encode("password", forKey: .kind)
            try c.encode(email, forKey: .email)
            if let displayName, !displayName.isEmpty { try c.encode(displayName, forKey: .displayName) }
            if let username, !username.isEmpty { try c.encode(username, forKey: .username) }
            try c.encode(password, forKey: .password)
            try c.encode(imap, forKey: .imap)
            try c.encode(smtp, forKey: .smtp)
        case let .jmap(email, displayName, sessionUrl, token):
            try c.encode("jmap", forKey: .kind)
            try c.encode(email, forKey: .email)
            if let displayName, !displayName.isEmpty { try c.encode(displayName, forKey: .displayName) }
            try c.encode(sessionUrl, forKey: .sessionUrl)
            try c.encode(token, forKey: .token)
        }
    }
}

/// Where a new mailbox lives, picked before the address is typed (web PROVIDERS).
public enum AccountsProviderPick: String, CaseIterable, Sendable, Identifiable {
    case google, microsoft, icloud, other

    public var id: String { rawValue }
    public var name: String {
        switch self {
        case .google: "Google"
        case .microsoft: "Microsoft"
        case .icloud: "iCloud"
        case .other: String(localized: "Other")
        }
    }
    public var examples: String {
        switch self {
        case .google: String(localized: "Gmail, Google Workspace")
        case .microsoft: String(localized: "Outlook, Microsoft 365")
        case .icloud: String(localized: "iCloud Mail, me.com")
        case .other: String(localized: "Fastmail, Yahoo, any IMAP")
        }
    }
    public var field: String {
        switch self {
        case .google: String(localized: "Your Google address")
        case .microsoft: String(localized: "Your Microsoft address")
        case .icloud: String(localized: "Your iCloud address")
        case .other: String(localized: "Email address")
        }
    }
    public var placeholder: String {
        switch self {
        case .google: "you@gmail.com"
        case .microsoft: "you@outlook.com"
        case .icloud: "you@icloud.com"
        case .other: "you@example.com"
        }
    }
    /// Sign-in methods to go straight to, in order, when the provider offers them.
    public var prefer: [AccountsAuthMethod] {
        switch self {
        case .google: [.oauth]
        case .microsoft: [.oauth, .oauthDevice]
        default: []
        }
    }
}
