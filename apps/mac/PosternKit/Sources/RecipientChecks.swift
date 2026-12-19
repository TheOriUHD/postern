import Foundation

/// Compose recipient warnings (protocol AccountSettings.warnExternalRecipients and
/// confirmBeforeSend), the same rules as web (packages/core util/recipientChecks.ts) and
/// Windows (Postern.Core): external recipients, reply-all to many, Bcc hints.
public struct RecipientChecks: Sendable, Hashable {
    /// Reply all to at least this many recipients shows "You're replying to N people".
    public static let replyAllThreshold = 10
    /// More visible (To + Cc) recipients outside the organisation than this suggests Bcc.
    public static let bccThreshold = 15

    public struct Input: Sendable {
        public var to: [Address]
        public var cc: [Address]
        public var bcc: [Address]
        /// The sending identity's address.
        public var from: String
        /// The composer was opened with Reply all.
        public var isReplyAll: Bool
        /// The To and Cc of the message being replied to (nil when not a reply).
        public var originalVisible: [Address]?
        /// Every address of the user (all identities and mailboxes).
        public var ownAddresses: [String]
        /// AccountSettings.warnExternalRecipients.
        public var warnExternal: Bool

        public init(to: [Address], cc: [Address] = [], bcc: [Address] = [], from: String, isReplyAll: Bool = false,
                    originalVisible: [Address]? = nil, ownAddresses: [String] = [], warnExternal: Bool = true) {
            self.to = to
            self.cc = cc
            self.bcc = bcc
            self.from = from
            self.isReplyAll = isReplyAll
            self.originalVisible = originalVisible
            self.ownAddresses = ownAddresses
            self.warnExternal = warnExternal
        }
    }

    /// The sending identity's organisation (registrable domain), nil for public mail services.
    public var organisation: String?
    /// Lower-cased addresses of the recipients outside the organisation (empty when the
    /// warning is off or the identity uses a public mail service).
    public var external: Set<String>
    public var toCount: Int
    public var ccCount: Int
    public var bccCount: Int
    /// Set for Reply all to replyAllThreshold or more recipients.
    public var replyAllCount: Int?
    /// Reply all to a message the user got as Bcc (none of their addresses in its To/Cc).
    public var wasBcc: Bool
    /// Many visible recipients from outside the organisation: suggest Bcc.
    public var suggestBcc: Bool

    public var total: Int { toCount + ccCount + bccCount }
    public var externalCount: Int { external.count }

    public func isExternal(_ email: String) -> Bool { external.contains(Self.key(email)) }

    static func key(_ email: String) -> String { email.trimmingCharacters(in: .whitespaces).lowercased() }

    public init(_ input: Input) {
        let own = Set(input.ownAddresses.map(Self.key) + [Self.key(input.from)])
        let isFree = SenderDomain.isFreemail(input.from)
        let org = isFree ? nil : SenderDomain.registrable(of: input.from)
        organisation = org
        func outside(_ a: Address) -> Bool {
            guard let org else { return false }
            return SenderDomain.registrable(of: a.email) != org && !own.contains(Self.key(a.email))
        }
        var seen = Set<String>()
        func unique(_ list: [Address]) -> [Address] {
            list.filter { !$0.email.isEmpty && seen.insert(Self.key($0.email)).inserted }
        }
        let to = unique(input.to), cc = unique(input.cc), bcc = unique(input.bcc)
        toCount = to.count
        ccCount = cc.count
        bccCount = bcc.count
        let all = to + cc + bcc
        external = input.warnExternal ? Set(all.filter(outside).map { Self.key($0.email) }) : []
        let total = all.count
        replyAllCount = input.isReplyAll && total >= Self.replyAllThreshold ? total : nil
        if input.isReplyAll, let original = input.originalVisible, !original.isEmpty {
            wasBcc = !original.contains { own.contains(Self.key($0.email)) }
        } else {
            wasBcc = false
        }
        // Without an organisation (public mail service), everyone counts as outside it.
        let visibleOutside = (to + cc).filter { org == nil ? !own.contains(Self.key($0.email)) : outside($0) }
        suggestBcc = visibleOutside.count > Self.bccThreshold
    }

    // MARK: Text (both apps' string catalogs carry these)

    /// "2 recipients are outside example.com", nil when there are none.
    public var externalLine: String? {
        guard externalCount > 0, let organisation else { return nil }
        return String(localized: "\(externalCount) recipients are outside \(organisation)")
    }

    public var replyAllLine: String? {
        replyAllCount.map { String(localized: "You’re replying to \($0) people") }
    }

    public static var bccLine: String { String(localized: "You were Bcc’d on this message. Replying to all lets everyone know you got it.") }
    public static var suggestBccLine: String { String(localized: "Consider Bcc so recipients don’t see each other’s addresses") }

    /// Every hint for the line above the recipient fields, most important first.
    public var hints: [String] {
        var out: [String] = []
        if let externalLine { out.append(externalLine) }
        if let replyAllLine { out.append(replyAllLine) }
        if wasBcc { out.append(Self.bccLine) }
        if suggestBcc { out.append(Self.suggestBccLine) }
        return out
    }

    /// The "Send this message?" summary: "To 3 · Cc 2 · Bcc 1" and the external count.
    public var confirmSummary: String {
        var parts: [String] = []
        if toCount > 0 { parts.append(String(localized: "To \(toCount)")) }
        if ccCount > 0 { parts.append(String(localized: "Cc \(ccCount)")) }
        if bccCount > 0 { parts.append(String(localized: "Bcc \(bccCount)")) }
        var lines = [parts.joined(separator: " · ")]
        if externalCount > 0, let organisation { lines.append(String(localized: "\(externalCount) outside \(organisation)")) }
        if let replyAllLine { lines.append(replyAllLine) }
        if wasBcc { lines.append(Self.bccLine) }
        return lines.filter { !$0.isEmpty }.joined(separator: "\n")
    }
}

/// The privacy line under a message: "Blocked 3 trackers: Mailchimp, HubSpot · 2 links cleaned".
public enum TrackerText {
    /// nil when nothing was blocked or cleaned.
    public static func line(blocked: Int, names: [String], linksCleaned: Int = 0) -> String? {
        var parts: [String] = []
        if blocked > 0 {
            let shown = names.filter { !$0.isEmpty }
            if shown.isEmpty {
                parts.append(String(localized: "Blocked \(blocked) trackers"))
            } else {
                parts.append(String(localized: "Blocked \(blocked) trackers: \(shown.joined(separator: ", "))"))
            }
        }
        if linksCleaned > 0 { parts.append(String(localized: "\(linksCleaned) links cleaned")) }
        return parts.isEmpty ? nil : parts.joined(separator: " · ")
    }
}
