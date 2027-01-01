import Foundation

// Fake-mail warnings (capability "scamCheck"), the optional AI check ("aiScreening") and the
// column layout of the mail list ("listColumns"): the protocol's types and the rules every
// Apple app shares.

/// protocol `RiskLevel`. Absent = nothing found, which is no promise that a message is genuine.
public enum RiskLevel: String, Sendable, Hashable, Codable, CaseIterable {
    case suspicious, dangerous

    /// The word next to the mark in list rows.
    public var word: String {
        switch self {
        case .dangerous: String(localized: "Possible scam")
        case .suspicious: String(localized: "Suspicious")
        }
    }

    public var bannerTitle: String {
        switch self {
        case .dangerous: String(localized: "This is probably not from who it says it is")
        case .suspicious: String(localized: "Be careful with this message")
        }
    }

    public var symbol: String {
        switch self {
        case .dangerous: "exclamationmark.triangle.fill"
        case .suspicious: "exclamationmark.triangle"
        }
    }
}

/// protocol `AiCheck`: what an AI model thinks of a message.
public struct AiCheck: Decodable, Sendable, Hashable {
    public enum Verdict: String, Sendable, Hashable { case legit, suspicious, dangerous }

    public var verdict: Verdict
    public var score: Int
    public var reason: String
    public var checkedAt: Date

    public init(verdict: Verdict, score: Int, reason: String, checkedAt: Date = Date()) {
        self.verdict = verdict
        self.score = min(100, max(0, score))
        self.reason = reason
        self.checkedAt = checkedAt
    }

    enum CodingKeys: String, CodingKey { case verdict, score, reason, checkedAt }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        // A verdict this build doesn't know is never read as "legit".
        verdict = try c.lenient(.verdict, fallback: Verdict.suspicious)
        score = min(100, max(0, try c.int(.score)))
        reason = try c.string(.reason)
        checkedAt = (try? c.date(.checkedAt)) ?? Date(timeIntervalSince1970: 0)
    }

    /// The line in the warning banner (only for a verdict that isn't "legit").
    public var warningLine: String { String(localized: "AI check: \(score) of 100 – \(reason)") }
    /// The quiet line in the message details for a "legit" verdict. Never a "safe" badge.
    public var quietLine: String { String(localized: "AI check: nothing suspicious (\(score) of 100)") }
}

/// protocol `AiScreening`.
public enum AiScreening: String, Codable, Sendable, Hashable, CaseIterable { case off, rate, spam }

/// protocol `ListLayout`.
public enum ListLayout: String, Codable, Sendable, Hashable, CaseIterable { case rows, columns }

/// protocol `ListColumn`. The unread dot always comes first and isn't listed.
public enum ListColumn: String, Codable, Sendable, Hashable, CaseIterable, Identifiable {
    case flag, attachment, from, subject, tags, date, mailbox, size

    public var id: String { rawValue }

    public static let standard: [ListColumn] = [.flag, .attachment, .from, .subject, .tags, .date, .mailbox]

    /// The column header's words (flag and attachment show a symbol in the header).
    public func title(recipients: Bool = false) -> String {
        switch self {
        case .flag: String(localized: "Flag")
        case .attachment: String(localized: "Attachment")
        case .from: recipients ? String(localized: "column.to", defaultValue: "To") : String(localized: "column.from", defaultValue: "From")
        case .subject: String(localized: "Subject")
        case .tags: String(localized: "Tags")
        case .date: recipients ? String(localized: "Date Sent") : String(localized: "Date Received")
        case .mailbox: String(localized: "Mailbox")
        case .size: String(localized: "Size")
        }
    }

    public var symbol: String? {
        switch self {
        case .flag: "flag"
        case .attachment: "paperclip"
        default: nil
        }
    }

    /// The order a click on the header sorts by; nil for columns that don't sort.
    public var sort: ListSort? {
        switch self {
        case .date: .date
        case .from: .from
        case .subject: .subject
        case .size: .size
        default: nil
        }
    }
}

/// The rules of the column table, shared by the Mac and the iPad.
public enum ColumnLayout {
    /// The narrowest a table gets. Beside the message the list is never made narrower than this, so
    /// a table stays a table; only a window too small for it shows rows.
    public static let tableMinWidth: Double = 380

    public static func usesTable(_ layout: ListLayout, width: Double) -> Bool {
        layout == .columns && width >= tableMinWidth
    }

    /// The setting as usable: unknown names and repeats dropped, Subject always there.
    public static func cleaned(_ names: [String]?) -> [ListColumn] {
        guard let names else { return ListColumn.standard }
        var seen = Set<ListColumn>()
        var out = names.compactMap(ListColumn.init(rawValue:)).filter { seen.insert($0).inserted }
        if out.isEmpty { return ListColumn.standard }
        if !out.contains(.subject) {
            let after = out.firstIndex(of: .from).map { $0 + 1 } ?? 0
            out.insert(.subject, at: after)
        }
        return out
    }

    /// The columns to draw in a list this wide.
    public static func shown(_ columns: [ListColumn], width: Double) -> [ListColumn] {
        columns.filter { width >= leavesBelow($0) }
    }

    /// Under this list width a column leaves the view (not the setting): the subject needs the
    /// room more.
    private static func leavesBelow(_ column: ListColumn) -> Double {
        switch column {
        case .mailbox: 760
        case .size: 700
        case .tags: 640
        case .attachment: 480
        case .flag: 440
        default: 0
        }
    }

    /// Flag and paperclip of a list too narrow for their columns: they stand behind the subject.
    public static func besideSubject(_ columns: [ListColumn], width: Double) -> Set<ListColumn> {
        Set(columns).intersection([.flag, .attachment]).subtracting(shown(columns, width: width))
    }

    /// Switches a column on or off. A column switched on goes after its usual neighbour.
    /// Subject stays.
    public static func toggled(_ column: ListColumn, in columns: [ListColumn]) -> [ListColumn] {
        if columns.contains(column) {
            return column == .subject ? columns : columns.filter { $0 != column }
        }
        let usual = ListColumn.standard + [.size]
        var out = columns
        let before = usual.prefix { $0 != column }.reversed()
        let at = before.compactMap { columns.firstIndex(of: $0) }.first.map { $0 + 1 } ?? 0
        out.insert(column, at: at)
        return out
    }

    /// The setting after the columns on screen were dragged into `order`: columns the narrow
    /// list left out keep their places.
    public static func reordered(_ order: [ListColumn], in columns: [ListColumn]) -> [ListColumn] {
        let moved = Set(order)
        var next = order.filter { columns.contains($0) }[...]
        return columns.map { c in moved.contains(c) ? (next.popFirst() ?? c) : c }
    }

    /// The setting written to the Hub.
    public static func value(_ columns: [ListColumn]) -> JSONValue { .array(columns.map { .string($0.rawValue) }) }
}

/// Where the part of an address that says who owns it begins, for drawing it bold:
/// "service@dhl.paket-status." + "x7kqz2.top".
public struct AddressEmphasis: Sendable, Hashable {
    public var prefix: String
    public var domain: String

    /// `senderDomain` from the Hub; nil when it sent none or it isn't the end of the address.
    public init?(email: String, senderDomain: String?) {
        guard let d = senderDomain?.lowercased(), !d.isEmpty, email.lowercased().hasSuffix(d), email.count >= d.count else { return nil }
        let cut = email.index(email.endIndex, offsetBy: -d.count)
        // Only at a border: "evil-bank.com" doesn't end in "bank.com".
        if cut > email.startIndex {
            let before = email[email.index(before: cut)]
            guard before == "@" || before == "." else { return nil }
        }
        prefix = String(email[..<cut])
        domain = String(email[cut...])
    }
}

/// The provider choice of the AI settings. OpenAI is the OpenAI-compatible provider at
/// OpenAI's own address.
public enum AIProviderChoice: String, Sendable, Hashable, CaseIterable {
    case anthropic, openai, compatible

    public static let openAIBase = "https://api.openai.com"

    public init(provider: String, baseUrl: String?) {
        if provider == "anthropic" { self = .anthropic; return }
        var url = (baseUrl ?? "").trimmingCharacters(in: .whitespaces).lowercased()
        while url.hasSuffix("/") { url.removeLast() }
        self = url == Self.openAIBase || url == Self.openAIBase + "/v1" ? .openai : .compatible
    }

    /// protocol `AiConfig.provider`.
    public var provider: String { self == .anthropic ? "anthropic" : "openai-compatible" }

    /// The address to save: the typed one only for "Other".
    public func baseUrl(typed: String) -> String? {
        switch self {
        case .anthropic: nil
        case .openai: Self.openAIBase
        case .compatible: typed.trimmingCharacters(in: .whitespaces)
        }
    }

    /// The address field's text when this choice is picked: OpenAI's address doesn't carry over.
    public func field(from current: String) -> String {
        self == .compatible && AIProviderChoice(provider: "openai-compatible", baseUrl: current) == .openai ? "" : current
    }
}

extension SettingsAIConfig {
    /// A provider is set up: a key, or an OpenAI-compatible address (local models need none).
    public var ready: Bool { hasKey || (provider == "openai-compatible" && !(baseUrl ?? "").isEmpty) }
}

public extension ThreadSummary {
    /// Who a row of the Sent view names. With `sentTo` (listed(in:) made them the participants)
    /// everyone there, else (older Hubs) everyone in the conversation but you. Your own address
    /// is "me" as a recipient ("an mich"), not as a sender ("ich").
    func recipientNames(own: Set<String>) -> [String] {
        let me = String(localized: "recipient.me", defaultValue: "me")
        if let sentTo, !sentTo.isEmpty, participants == sentTo {
            return sentTo.map { own.contains($0.email.lowercased()) ? me : $0.displayName }
        }
        let others = participants.filter { !own.contains($0.email.lowercased()) }.map(\.displayName)
        return others.isEmpty ? [me] : others
    }
}

extension Message {
    /// The plain "be careful" boxes, for a message without a risk: none once you said it's safe.
    public var plainWarnings: [SecurityWarning] { risk == nil && !markedSafe ? dangerWarnings : [] }

    /// The warnings of the banner of a message with a risk: every one with words, a first-time
    /// sender last and only next to others. The AI's line follows when it isn't "legit".
    public var riskReasons: [String] {
        var out = dangerWarnings.map(\.message).filter { !$0.isEmpty }
        if !out.isEmpty { out += warnings.filter { $0.kind == SecurityWarning.firstTimeSender }.map(\.message).filter { !$0.isEmpty } }
        if let ai = aiCheck, ai.verdict != .legit { out.append(ai.warningLine) }
        return out
    }
}

extension APIClient {
    /// POST /api/v1/ai/check: "Check with AI"; the Hub keeps the answer on the message.
    public func aiCheck(messageId: ID) async throws -> AiCheck {
        try await send("POST", "/api/v1/ai/check", json: ["messageId": messageId])
    }
}

extension LinkInfo {
    /// The confirmation before any link of a message marked dangerous.
    public var riskMessage: (title: String, body: String, open: String, cancel: String) {
        (String(localized: "Check this link"),
         String(localized: "This message is probably fake. The link opens \(host)."),
         String(localized: "Open \(host)"),
         String(localized: "Cancel"))
    }
}
