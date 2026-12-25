import Foundation

// Settings, identities, splits, templates, senders and the Hub's own description, as the
// protocol (packages/protocol/src/index.ts) defines them. Decoded leniently: a key the Hub
// leaves out takes the protocol's default (DEFAULT_ACCOUNT_SETTINGS / DEFAULT_DEVICE_SETTINGS).

// MARK: - Account settings (synced to every device)

/// Every field of protocol `AccountSettings`. The mail window keeps its own smaller copy
/// (`AccountSettings` in Models.swift); this one is for the Settings window, which edits all of it.
public struct SettingsAccount: Codable, Sendable, Hashable {
    public enum Theme: String, Codable, Sendable, CaseIterable { case system, light, dark }
    public enum Density: String, Codable, Sendable, CaseIterable { case comfortable, compact }
    public enum ReadingPane: String, Codable, Sendable, CaseIterable { case right, bottom, off }
    public enum MarkRead: String, Codable, Sendable, CaseIterable { case immediately, delay, never }
    public enum RemoteImages: String, Codable, Sendable, CaseIterable { case block, known, allow }
    public enum Swipe: String, Codable, Sendable, CaseIterable { case archive, trash, read, flag, snooze, none }
    /// Long (full) swipes: a swipe action or "same" (the short swipe's).
    public enum LongSwipeAction: String, Codable, Sendable, CaseIterable { case same, archive, trash, read, flag, snooze, none }
    /// "default" = Gmail's keys, "outlook" = Outlook's, "off" = no single-key shortcuts.
    public enum ShortcutMode: String, Codable, Sendable, CaseIterable { case `default`, outlook, off }
    public enum NotifyMode: String, Codable, Sendable, CaseIterable { case all, vip, people, none }
    public enum DefaultReply: String, Codable, Sendable, CaseIterable { case reply, replyAll }
    public enum SendShortcut: String, Codable, Sendable, CaseIterable { case modEnter = "mod+enter", enter }
    public enum AfterArchive: String, Codable, Sendable, CaseIterable { case next, previous, list }
    public enum TimeFormat: String, Codable, Sendable, CaseIterable { case system, twelve = "12h", twentyFour = "24h" }
    public enum HubMailCopy: String, Codable, Sendable, CaseIterable { case auto, always }

    public struct QuietHours: Codable, Sendable, Hashable {
        public var enabled: Bool
        public var start: String // "22:00"
        public var end: String

        public init(enabled: Bool, start: String, end: String) {
            self.enabled = enabled
            self.start = start
            self.end = end
        }
    }

    public var theme: Theme
    public var accent: String
    public var density: Density
    public var readingPane: ReadingPane
    public var conversationView: Bool
    public var markReadOnOpen: MarkRead
    public var undoSendSeconds: Int
    public var remoteImages: RemoteImages
    public var splitInbox: Bool
    public var screener: Bool
    public var swipeLeft: Swipe
    public var swipeRight: Swipe
    public var shortcuts: ShortcutMode
    public var customShortcuts: [String: String]
    public var notifyMode: NotifyMode
    public var quietHours: QuietHours
    public var notifyPreviewOnMobile: Bool
    public var defaultReply: DefaultReply
    public var sendShortcut: SendShortcut
    public var afterArchive: AfterArchive
    public var language: String
    public var timeFormat: TimeFormat
    public var aiEnabled: Bool
    public var hubMailCopy: HubMailCopy
    /// IANA time zone the user is in ("" = not known yet: the Hub's). The apps set it to the
    /// device's zone when they start; quiet hours and rule times use it.
    public var timeZone: String
    /// Remove tracking parameters (utm_*, fbclid, …) from links in received mail.
    public var stripLinkTracking: Bool = true
    /// Compose: mark recipients outside the sending identity's organisation.
    public var warnExternalRecipients: Bool = false
    /// Compose: ask "Send this message?" before every send.
    public var confirmBeforeSend: Bool = false
    /// "Report phishing" also forwards the message here (outside Microsoft); "" = only spam.
    public var phishingReportAddress: String = ""
    public var swipeLeftLong: LongSwipeAction = .same
    public var swipeRightLong: LongSwipeAction = .same
    public var sortBy: ListSort = .date
    public var sortOrder: ListOrder = .desc
    public var dateGroups: Bool = true
    /// 0–3 lines of preview text in lists.
    public var previewLines: Int = 2
    public var showAvatars: Bool = true
    public var snoozeTimes: SnoozeTimes = .defaults
    public var sendAndArchive: Bool = false
    public var readReceipts: ReadReceipts = .ask
    public var requestReadReceipts: Bool = false
    public var nudges: Bool = true
    public var aiScreening: AiScreening = .off
    public var listLayout: ListLayout = .rows
    public var listColumns: [ListColumn] = ListColumn.standard

    public enum ReadReceipts: String, Codable, Sendable, CaseIterable { case ask, never }

    /// protocol DEFAULT_ACCOUNT_SETTINGS
    public static let defaults = SettingsAccount(
        theme: .system, accent: "#3b6cf6", density: .comfortable, readingPane: .right, conversationView: true,
        markReadOnOpen: .immediately, undoSendSeconds: 10, remoteImages: .known, splitInbox: false, screener: false,
        swipeLeft: .archive, swipeRight: .read, shortcuts: .default, customShortcuts: [:], notifyMode: .all,
        quietHours: QuietHours(enabled: false, start: "22:00", end: "07:00"), notifyPreviewOnMobile: true,
        defaultReply: .reply, sendShortcut: .modEnter, afterArchive: .next, language: "system", timeFormat: .system,
        aiEnabled: false, hubMailCopy: .auto, timeZone: "")

    public init(theme: Theme, accent: String, density: Density, readingPane: ReadingPane, conversationView: Bool,
                markReadOnOpen: MarkRead, undoSendSeconds: Int, remoteImages: RemoteImages, splitInbox: Bool, screener: Bool,
                swipeLeft: Swipe, swipeRight: Swipe, shortcuts: ShortcutMode, customShortcuts: [String: String], notifyMode: NotifyMode,
                quietHours: QuietHours, notifyPreviewOnMobile: Bool, defaultReply: DefaultReply, sendShortcut: SendShortcut,
                afterArchive: AfterArchive, language: String, timeFormat: TimeFormat, aiEnabled: Bool, hubMailCopy: HubMailCopy,
                timeZone: String = "") {
        self.theme = theme
        self.accent = accent
        self.density = density
        self.readingPane = readingPane
        self.conversationView = conversationView
        self.markReadOnOpen = markReadOnOpen
        self.undoSendSeconds = undoSendSeconds
        self.remoteImages = remoteImages
        self.splitInbox = splitInbox
        self.screener = screener
        self.swipeLeft = swipeLeft
        self.swipeRight = swipeRight
        self.shortcuts = shortcuts
        self.customShortcuts = customShortcuts
        self.notifyMode = notifyMode
        self.quietHours = quietHours
        self.notifyPreviewOnMobile = notifyPreviewOnMobile
        self.defaultReply = defaultReply
        self.sendShortcut = sendShortcut
        self.afterArchive = afterArchive
        self.language = language
        self.timeFormat = timeFormat
        self.aiEnabled = aiEnabled
        self.hubMailCopy = hubMailCopy
        self.timeZone = timeZone
    }

    enum CodingKeys: String, CodingKey {
        case theme, accent, density, readingPane, conversationView, markReadOnOpen, undoSendSeconds, remoteImages, splitInbox
        case screener, swipeLeft, swipeRight, shortcuts, customShortcuts, notifyMode, quietHours, notifyPreviewOnMobile
        case defaultReply, sendShortcut, afterArchive, language, timeFormat, aiEnabled, hubMailCopy, timeZone
        case stripLinkTracking, warnExternalRecipients, confirmBeforeSend, phishingReportAddress
        case swipeLeftLong, swipeRightLong, sortBy, sortOrder, dateGroups, previewLines, showAvatars, snoozeTimes
        case sendAndArchive, readReceipts, requestReadReceipts, nudges, aiScreening, listLayout, listColumns
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        let d = SettingsAccount.defaults
        theme = try c.lenient(.theme, fallback: d.theme)
        accent = try c.decodeIfPresent(String.self, forKey: .accent) ?? d.accent
        density = try c.lenient(.density, fallback: d.density)
        readingPane = try c.lenient(.readingPane, fallback: d.readingPane)
        conversationView = try c.decodeIfPresent(Bool.self, forKey: .conversationView) ?? d.conversationView
        markReadOnOpen = try c.lenient(.markReadOnOpen, fallback: d.markReadOnOpen)
        undoSendSeconds = try c.decodeIfPresent(Int.self, forKey: .undoSendSeconds) ?? d.undoSendSeconds
        remoteImages = try c.lenient(.remoteImages, fallback: d.remoteImages)
        splitInbox = try c.decodeIfPresent(Bool.self, forKey: .splitInbox) ?? d.splitInbox
        screener = try c.decodeIfPresent(Bool.self, forKey: .screener) ?? d.screener
        swipeLeft = try c.lenient(.swipeLeft, fallback: d.swipeLeft)
        swipeRight = try c.lenient(.swipeRight, fallback: d.swipeRight)
        shortcuts = try c.lenient(.shortcuts, fallback: d.shortcuts)
        customShortcuts = try c.decodeIfPresent([String: String].self, forKey: .customShortcuts) ?? [:]
        notifyMode = try c.lenient(.notifyMode, fallback: d.notifyMode)
        quietHours = try c.decodeIfPresent(QuietHours.self, forKey: .quietHours) ?? d.quietHours
        notifyPreviewOnMobile = try c.decodeIfPresent(Bool.self, forKey: .notifyPreviewOnMobile) ?? d.notifyPreviewOnMobile
        defaultReply = try c.lenient(.defaultReply, fallback: d.defaultReply)
        sendShortcut = try c.lenient(.sendShortcut, fallback: d.sendShortcut)
        afterArchive = try c.lenient(.afterArchive, fallback: d.afterArchive)
        language = try c.decodeIfPresent(String.self, forKey: .language) ?? d.language
        timeFormat = try c.lenient(.timeFormat, fallback: d.timeFormat)
        aiEnabled = try c.decodeIfPresent(Bool.self, forKey: .aiEnabled) ?? d.aiEnabled
        hubMailCopy = try c.lenient(.hubMailCopy, fallback: d.hubMailCopy)
        timeZone = try c.decodeIfPresent(String.self, forKey: .timeZone) ?? d.timeZone
        stripLinkTracking = (try? c.decodeIfPresent(Bool.self, forKey: .stripLinkTracking)) ?? nil ?? d.stripLinkTracking
        warnExternalRecipients = (try? c.decodeIfPresent(Bool.self, forKey: .warnExternalRecipients)) ?? nil ?? d.warnExternalRecipients
        confirmBeforeSend = (try? c.decodeIfPresent(Bool.self, forKey: .confirmBeforeSend)) ?? nil ?? d.confirmBeforeSend
        phishingReportAddress = (try? c.decodeIfPresent(String.self, forKey: .phishingReportAddress)) ?? nil ?? d.phishingReportAddress
        swipeLeftLong = (try? c.lenient(.swipeLeftLong, fallback: d.swipeLeftLong)) ?? d.swipeLeftLong
        swipeRightLong = (try? c.lenient(.swipeRightLong, fallback: d.swipeRightLong)) ?? d.swipeRightLong
        sortBy = (try? c.lenient(.sortBy, fallback: d.sortBy)) ?? d.sortBy
        sortOrder = (try? c.lenient(.sortOrder, fallback: d.sortOrder)) ?? d.sortOrder
        dateGroups = (try? c.decodeIfPresent(Bool.self, forKey: .dateGroups)) ?? nil ?? d.dateGroups
        previewLines = min(3, max(0, (try? c.decodeIfPresent(Int.self, forKey: .previewLines)) ?? nil ?? d.previewLines))
        showAvatars = (try? c.decodeIfPresent(Bool.self, forKey: .showAvatars)) ?? nil ?? d.showAvatars
        snoozeTimes = (try? c.decodeIfPresent(SnoozeTimes.self, forKey: .snoozeTimes)) ?? nil ?? d.snoozeTimes
        sendAndArchive = try c.decodeIfPresent(Bool.self, forKey: .sendAndArchive) ?? d.sendAndArchive
        readReceipts = try c.lenient(.readReceipts, fallback: d.readReceipts)
        requestReadReceipts = try c.decodeIfPresent(Bool.self, forKey: .requestReadReceipts) ?? d.requestReadReceipts
        nudges = try c.decodeIfPresent(Bool.self, forKey: .nudges) ?? d.nudges
        aiScreening = (try? c.lenient(.aiScreening, fallback: d.aiScreening)) ?? d.aiScreening
        listLayout = (try? c.lenient(.listLayout, fallback: d.listLayout)) ?? d.listLayout
        listColumns = ColumnLayout.cleaned((try? c.decodeIfPresent([String].self, forKey: .listColumns)) ?? nil)
    }
}

/// protocol `DeviceSettings`: kept per device.
public struct SettingsDevice: Codable, Sendable, Hashable {
    public var notifications: Bool
    public var sound: Bool
    public var cacheDays: Int
    public var appLock: Bool
    /// Direct mode: fetch remote images through the Hub's proxy while it is reachable.
    public var imagesThroughHub: Bool = false

    public static let defaults = SettingsDevice(notifications: true, sound: true, cacheDays: 90, appLock: false)

    public init(notifications: Bool, sound: Bool, cacheDays: Int, appLock: Bool, imagesThroughHub: Bool = false) {
        self.notifications = notifications
        self.sound = sound
        self.cacheDays = cacheDays
        self.appLock = appLock
        self.imagesThroughHub = imagesThroughHub
    }

    enum CodingKeys: String, CodingKey { case notifications, sound, cacheDays, appLock, imagesThroughHub }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        let d = SettingsDevice.defaults
        notifications = try c.decodeIfPresent(Bool.self, forKey: .notifications) ?? d.notifications
        sound = try c.decodeIfPresent(Bool.self, forKey: .sound) ?? d.sound
        cacheDays = try c.decodeIfPresent(Int.self, forKey: .cacheDays) ?? d.cacheDays
        appLock = try c.decodeIfPresent(Bool.self, forKey: .appLock) ?? d.appLock
        imagesThroughHub = (try? c.decodeIfPresent(Bool.self, forKey: .imagesThroughHub)) ?? nil ?? d.imagesThroughHub
    }
}

/// GET/PATCH /api/v1/settings → Settings.
public struct SettingsDocument: Codable, Sendable, Hashable {
    public var account: SettingsAccount
    public var device: SettingsDevice

    public static let defaults = SettingsDocument(account: .defaults, device: .defaults)

    public init(account: SettingsAccount, device: SettingsDevice) {
        self.account = account
        self.device = device
    }

    enum CodingKeys: String, CodingKey { case account, device }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        account = try c.decodeIfPresent(SettingsAccount.self, forKey: .account) ?? .defaults
        device = try c.decodeIfPresent(SettingsDevice.self, forKey: .device) ?? .defaults
    }
}

/// PATCH /api/v1/settings body: only the keys that change ("shallow-merges the given keys").
public struct SettingsPatch: Encodable, Sendable, Hashable {
    public var account: [String: JSONValue]
    public var device: [String: JSONValue]

    public init(account: [String: JSONValue] = [:], device: [String: JSONValue] = [:]) {
        self.account = account
        self.device = device
    }

    public static func account(_ key: SettingsAccount.CodingKeysPublic, _ value: JSONValue) -> SettingsPatch {
        SettingsPatch(account: [key.rawValue: value])
    }

    public static func device(_ key: String, _ value: JSONValue) -> SettingsPatch {
        SettingsPatch(device: [key: value])
    }

    enum CodingKeys: String, CodingKey { case account, device }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        if !account.isEmpty { try c.encode(account, forKey: .account) }
        if !device.isEmpty { try c.encode(device, forKey: .device) }
    }

    /// The document with this patch applied locally (optimistic update before the Hub answers).
    public func applied(to doc: SettingsDocument) -> SettingsDocument {
        guard let data = try? JSONEncoder().encode(doc),
              case .object(var root)? = try? JSONDecoder().decode(JSONValue.self, from: data) else { return doc }
        if case .object(var a)? = root["account"] {
            for (k, v) in account { a[k] = v }
            root["account"] = .object(a)
        }
        if case .object(var d)? = root["device"] {
            for (k, v) in device { d[k] = v }
            root["device"] = .object(d)
        }
        guard let out = try? JSONEncoder().encode(JSONValue.object(root)),
              let next = try? JSONDecoder().decode(SettingsDocument.self, from: out) else { return doc }
        return next
    }
}

extension SettingsAccount {
    /// The account keys, for building patches without typing strings.
    public enum CodingKeysPublic: String, Sendable {
        case theme, accent, density, readingPane, conversationView, markReadOnOpen, undoSendSeconds, remoteImages, splitInbox
        case screener, swipeLeft, swipeRight, shortcuts, customShortcuts, notifyMode, quietHours, notifyPreviewOnMobile
        case defaultReply, sendShortcut, afterArchive, language, timeFormat, aiEnabled, hubMailCopy, timeZone
        case stripLinkTracking, warnExternalRecipients, confirmBeforeSend, phishingReportAddress
        case swipeLeftLong, swipeRightLong, sortBy, sortOrder, dateGroups, previewLines, showAvatars, snoozeTimes
        case sendAndArchive, readReceipts, requestReadReceipts, nudges, aiScreening, listLayout, listColumns
    }
}

extension JSONValue {
    public static func of(_ s: String) -> JSONValue { .string(s) }
    public static func of(_ b: Bool) -> JSONValue { .bool(b) }
    public static func of(_ n: Int) -> JSONValue { .number(Double(n)) }
    public static func of<E: RawRepresentable>(_ e: E) -> JSONValue where E.RawValue == String { .string(e.rawValue) }
    public static func of(_ q: SettingsAccount.QuietHours) -> JSONValue {
        .object(["enabled": .bool(q.enabled), "start": .string(q.start), "end": .string(q.end)])
    }
    public static func of(_ m: [String: String]) -> JSONValue { .object(m.mapValues { .string($0) }) }
    public static func of(_ t: SnoozeTimes) -> JSONValue {
        .object(["morning": .string(t.morning), "evening": .string(t.evening), "weekend": .string(t.weekend.rawValue), "weekendTime": .string(t.weekendTime)])
    }
}

// MARK: - The Hub

/// protocol `HubInfo` with the parts the Settings window needs (sign-in methods, registration).
public struct SettingsHubInfo: Decodable, Sendable, Hashable {
    public struct Auth: Decodable, Sendable, Hashable {
        public var password: Bool
        public var passkeys: Bool
        public var oidcName: String?
        public var registration: String // "invite" | "closed"

        enum CodingKeys: String, CodingKey { case password, passkeys, oidc, registration }
        struct OIDC: Decodable { var name: String? }

        public init(password: Bool = true, passkeys: Bool = false, oidcName: String? = nil, registration: String = "invite") {
            self.password = password
            self.passkeys = passkeys
            self.oidcName = oidcName
            self.registration = registration
        }

        public init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            password = try c.decodeIfPresent(Bool.self, forKey: .password) ?? true
            passkeys = try c.bool(.passkeys)
            oidcName = try c.decodeIfPresent(OIDC.self, forKey: .oidc)?.name
            registration = try c.string(.registration, default: "invite")
        }
    }

    public var name: String
    public var version: String
    public var capabilities: [String]
    public var publicUrl: String?
    public var auth: Auth
    public var webPushPublicKey: String?
    public var mode: String?
    public var hubUrl: String?
    public var engineVersion: String?
    public var hubOnline: Bool?

    enum CodingKeys: String, CodingKey { case name, version, capabilities, publicUrl, auth, webPushPublicKey, mode, hubUrl, engineVersion, hubOnline }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = try c.string(.name)
        version = try c.string(.version)
        capabilities = try c.list(.capabilities)
        publicUrl = try c.decodeIfPresent(String.self, forKey: .publicUrl)
        auth = try c.decodeIfPresent(Auth.self, forKey: .auth) ?? Auth()
        webPushPublicKey = try c.decodeIfPresent(String.self, forKey: .webPushPublicKey)
        mode = try c.decodeIfPresent(String.self, forKey: .mode)
        hubUrl = try c.decodeIfPresent(String.self, forKey: .hubUrl)
        engineVersion = try c.decodeIfPresent(String.self, forKey: .engineVersion)
        hubOnline = try c.decodeIfPresent(Bool.self, forKey: .hubOnline)
    }

    public func has(_ capability: String) -> Bool { capabilities.contains(capability) }
}

// MARK: - Identities, splits, templates

public struct SettingsIdentity: Codable, Sendable, Hashable, Identifiable {
    public var id: ID
    public var mailboxId: ID
    public var email: String
    public var name: String
    public var signatureHtml: String
    public var replyTo: String?
    public var isDefault: Bool
    public var sortOrder: Int
    /// All signatures, which one is for new mail and which for replies, and the placement.
    public var signatureSet: SignatureSet

    /// "sendAs" / "onBehalf" (shared mailboxes); nil = an address of your own.
    public var delegation: String?

    /// Default compose font key (ComposeFonts), nil = app default.
    public var composeFont: String?
    /// Default compose size in px, nil = normal.
    public var composeFontSize: Int?

    enum CodingKeys: String, CodingKey {
        case id, mailboxId, email, name, signatureHtml, replyTo, isDefault, sortOrder
        case signatures, signatureNewId, signatureReplyId, signaturePlacement, delegation, composeFont, composeFontSize
    }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(id, forKey: .id)
        try c.encode(mailboxId, forKey: .mailboxId)
        try c.encode(email, forKey: .email)
        try c.encode(name, forKey: .name)
        try c.encode(signatureHtml, forKey: .signatureHtml)
        try c.encodeIfPresent(replyTo, forKey: .replyTo)
        try c.encode(isDefault, forKey: .isDefault)
        try c.encode(sortOrder, forKey: .sortOrder)
        try c.encode(signatureSet.signatures, forKey: .signatures)
        try c.encode(signatureSet.newId, forKey: .signatureNewId)
        try c.encode(signatureSet.replyId, forKey: .signatureReplyId)
        try c.encode(signatureSet.placement, forKey: .signaturePlacement)
        try c.encodeIfPresent(composeFont, forKey: .composeFont)
        try c.encodeIfPresent(composeFontSize, forKey: .composeFontSize)
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(ID.self, forKey: .id)
        mailboxId = try c.string(.mailboxId)
        email = try c.string(.email)
        name = try c.string(.name)
        signatureHtml = try c.string(.signatureHtml)
        replyTo = try c.decodeIfPresent(String.self, forKey: .replyTo).flatMap { $0.isEmpty ? nil : $0 }
        isDefault = try c.bool(.isDefault)
        sortOrder = try c.int(.sortOrder)
        signatureSet = SignatureSet(decoding: try c.decodeIfPresent([Signature].self, forKey: .signatures),
                                    newId: try c.string(.signatureNewId), replyId: try c.string(.signatureReplyId),
                                    placement: try c.string(.signaturePlacement), legacyHTML: signatureHtml)
        delegation = try c.decodeIfPresent(String.self, forKey: .delegation).flatMap { $0.isEmpty ? nil : $0 }
        composeFont = try? c.decodeIfPresent(String.self, forKey: .composeFont).flatMap { $0.isEmpty ? nil : $0 }
        composeFontSize = (try? c.decodeIfPresent(Int.self, forKey: .composeFontSize)).flatMap { $0 > 0 ? $0 : nil }
    }
}

public struct SettingsSplit: Codable, Sendable, Hashable, Identifiable {
    public var id: ID
    public var name: String
    public var builtin: Bool
    public var query: String?
    public var enabled: Bool
    public var sortOrder: Int
    /// "sidebar": a saved search, not an Inbox tab.
    public var placement: String?

    enum CodingKeys: String, CodingKey { case id, name, builtin, query, enabled, sortOrder, placement }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(ID.self, forKey: .id)
        name = try c.string(.name)
        builtin = try c.bool(.builtin)
        query = try c.decodeIfPresent(String.self, forKey: .query)
        enabled = try c.bool(.enabled)
        sortOrder = try c.int(.sortOrder)
        placement = try c.decodeIfPresent(String.self, forKey: .placement)
    }
}

public struct SettingsTemplate: Codable, Sendable, Hashable, Identifiable {
    public var id: ID
    public var name: String
    public var shortcut: String?
    public var subject: String?
    public var html: String
    public var sortOrder: Int
    /// Files that come with the template (capability "templateAttachments").
    public var attachments: [Upload] = []

    enum CodingKeys: String, CodingKey { case id, name, shortcut, subject, html, sortOrder, attachments }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(ID.self, forKey: .id)
        name = try c.string(.name)
        shortcut = try c.decodeIfPresent(String.self, forKey: .shortcut).flatMap { $0.isEmpty ? nil : $0 }
        subject = try c.decodeIfPresent(String.self, forKey: .subject).flatMap { $0.isEmpty ? nil : $0 }
        html = try c.string(.html)
        sortOrder = try c.int(.sortOrder)
        attachments = (try? c.list(.attachments)) ?? []
    }
}

/// protocol `AiConfig` (GET/PUT /api/v1/ai/config).
public struct SettingsAIConfig: Codable, Sendable, Hashable {
    public var provider: String // "anthropic" | "openai-compatible"
    public var model: String
    public var baseUrl: String?
    public var hasKey: Bool

    enum CodingKeys: String, CodingKey { case provider, model, baseUrl, hasKey }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        provider = try c.string(.provider, default: "anthropic")
        model = try c.string(.model)
        baseUrl = try c.decodeIfPresent(String.self, forKey: .baseUrl)
        hasKey = try c.bool(.hasKey)
    }
}

// MARK: - Senders

/// protocol `Sender`: per-sender decisions (VIP, blocked, images, Screener).
public struct SettingsSender: Codable, Sendable, Hashable, Identifiable {
    public enum Screening: String, Codable, Sendable { case allowed, blocked, pending, none }

    public var id: ID
    public var email: String
    public var vip: Bool
    public var blocked: Bool
    public var allowImages: Bool
    public var screening: Screening
    public var updatedAt: Date?

    enum CodingKeys: String, CodingKey { case id, email, vip, blocked, allowImages, screening, updatedAt }

    public init(id: ID, email: String, vip: Bool = false, blocked: Bool = false, allowImages: Bool = false, screening: Screening = .none, updatedAt: Date? = nil) {
        self.id = id
        self.email = email
        self.vip = vip
        self.blocked = blocked
        self.allowImages = allowImages
        self.screening = screening
        self.updatedAt = updatedAt
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(ID.self, forKey: .id)
        email = try c.string(.email)
        vip = try c.bool(.vip)
        blocked = try c.bool(.blocked)
        allowImages = try c.bool(.allowImages)
        screening = try c.lenient(.screening, fallback: .none)
        updatedAt = try c.date(.updatedAt)
    }

    /// The Screener's decision, or nil when there is none (never asked, or still waiting).
    public var screenDecision: Bool? {
        switch screening {
        case .allowed: true
        case .blocked: false
        default: nil
        }
    }

    /// Something is set: the sender belongs on the Senders page.
    public var hasSetting: Bool { vip || blocked || allowImages || screenDecision != nil }
}

public enum SenderFilter: String, CaseIterable, Sendable, Hashable {
    case all, vip, blocked, images, screened

    public func matches(_ s: SettingsSender) -> Bool {
        switch self {
        case .all: true
        case .vip: s.vip
        case .blocked: s.blocked
        case .images: s.allowImages
        case .screened: s.screenDecision != nil
        }
    }

    /// Senders that have something set, filtered, searched (every word must appear in the
    /// address) and sorted by address. `keep`: changed on this visit, stays even once cleared.
    public static func visible(_ all: [SettingsSender], query: String, filter: SenderFilter, keep: Set<ID> = []) -> [SettingsSender] {
        let words = query.lowercased().split(whereSeparator: \.isWhitespace).map(String.init)
        return all.filter { s in
            guard s.hasSetting || keep.contains(s.id), filter.matches(s) else { return false }
            let email = s.email.lowercased()
            return words.allSatisfy { email.contains($0) }
        }
        .sorted { a, b in
            let r = a.email.localizedCaseInsensitiveCompare(b.email)
            return r == .orderedSame ? a.id < b.id : r == .orderedAscending
        }
    }

    public static func counts(_ all: [SettingsSender]) -> [SenderFilter: Int] {
        var n: [SenderFilter: Int] = [.all: 0, .vip: 0, .blocked: 0, .images: 0, .screened: 0]
        for s in all where s.hasSetting {
            n[.all, default: 0] += 1
            if s.vip { n[.vip, default: 0] += 1 }
            if s.blocked { n[.blocked, default: 0] += 1 }
            if s.allowImages { n[.images, default: 0] += 1 }
            if s.screenDecision != nil { n[.screened, default: 0] += 1 }
        }
        return n
    }
}

// MARK: - Colours and ids

public enum SettingsPalette {
    /// The one set of colours for mailboxes, spaces and tags (web `COLOR_SWATCHES`).
    public static let swatches = ["#e0623f", "#d9467a", "#8b5cf6", "#4b63e6", "#0ea5e9", "#169873", "#65a30d", "#c98a06", "#64748b"]
    /// Accent colours that work as button and selection colours in both themes (web `ACCENTS`).
    public static let accents = ["#3b6cf6", "#4b63e6", "#7a5af8", "#d9467a", "#e0623f", "#169873", "#0e7490", "#17181c"]
}

/// Client-generated ids in the Hub's format ("tag_01jc3k…", lowercase ULID), so a repeated
/// create is idempotent (protocol: "client-generated id (offline-first creates)").
public enum SettingsID {
    private static let alphabet = Array("0123456789abcdefghjkmnpqrstvwxyz")

    public static func new(_ prefix: String, now: Date = Date()) -> String {
        var time = UInt64(max(0, now.timeIntervalSince1970 * 1000))
        var t = ""
        for _ in 0..<10 {
            t = String(alphabet[Int(time % 32)]) + t
            time /= 32
        }
        var rng = SystemRandomNumberGenerator()
        let r = (0..<16).map { _ in String(alphabet[Int(rng.next(upperBound: UInt8(32)))]) }.joined()
        return "\(prefix)_\(t)\(r)"
    }
}

/// Email address check used before asking the Hub: the web's `isValidEmail` (packages/core
/// util/address.ts), the same regular expression.
public enum SettingsEmail {
    nonisolated(unsafe) private static let pattern = /^[^\s@<>(),;:"\[\]]+@[^\s@<>(),;:"\[\]]+\.[^\s@<>(),;:"\[\]]+$/

    public static func isValid(_ s: String) -> Bool {
        (try? pattern.wholeMatch(in: s.trimmingCharacters(in: .whitespacesAndNewlines))) != nil
    }

    /// "a@b.c, d@e.f; g@h.i" → ["a@b.c", "d@e.f", "g@h.i"]
    public static func list(_ text: String) -> [String] {
        text.split(whereSeparator: { $0 == "," || $0 == ";" || $0.isWhitespace }).map(String.init)
    }
}
