import Foundation

/// The rule editor's model, a port of the web's ruleModel.ts so both editors accept, refuse and
/// send the same rules.
///
/// The editor shows one list under "Then": the older actions (archive, tag, move…) and the newer
/// steps (redirect, capture, webhook…) side by side. On the wire they stay apart: older actions go
/// into `actions`, steps into `steps` in the order shown. Rows carry a local key so a row keeps its
/// error while rows are added or removed around it.

// MARK: - "Then" items

public enum RuleThenType: String, CaseIterable, Sendable, Hashable {
    case archive, move, copy, trash, spam, delete, capture, markRead, markUnread, flag, unflag, addTag, category, notify, notifyMessage, redirect, forward, reply, webhook

    /// The older actions ("legacy"): stored in `actions`, not `steps`.
    public var isLegacy: Bool {
        switch self {
        case .archive, .markRead, .flag, .trash, .spam, .addTag, .move, .category, .notify: true
        default: false
        }
    }

    /// Takes the message out of its folder (the Hub counts the older ones together as one).
    public var isTerminal: Bool {
        switch self {
        case .archive, .trash, .spam, .move, .redirect, .capture, .delete: true
        default: false
        }
    }

    public var isSending: Bool { self == .redirect || self == .forward || self == .reply }

    /// Hub-only steps: devices never run them while the Hub is away.
    public var isHubOnly: Bool { [.redirect, .forward, .reply, .capture, .webhook, .notifyMessage].contains(self) }

    /// Kinds that can appear more than once (tags: one row per tag).
    public var isRepeatable: Bool { [.addTag, .copy, .forward, .webhook].contains(self) }

    public var label: String {
        switch self {
        case .archive: "Archive"
        case .move: "Move to folder"
        case .copy: "Copy to folder"
        case .trash: "Move to Trash"
        case .spam: "Move to Spam"
        case .delete: "Delete"
        case .capture: "Capture"
        case .markRead: "Mark as read"
        case .markUnread: "Mark as unread"
        case .flag: "Star"
        case .unflag: "Remove star"
        case .addTag: "Tag"
        case .category: "Inbox tab"
        case .notify: "Notify me"
        case .notifyMessage: "Send a notification"
        case .redirect: "Redirect"
        case .forward: "Forward"
        case .reply: "Reply automatically"
        case .webhook: "Call a web address"
        }
    }

    public var hint: String? {
        switch self {
        case .archive: "Skip the Inbox."
        case .capture: "Keep a copy on your Hub and take it out of the mailbox."
        case .delete: "Move to Trash, or delete for good."
        case .redirect: "Send it on unchanged, then take it out of the mailbox."
        case .forward: "Send a copy to someone else."
        case .reply: "Answer the sender with a fixed text."
        case .webhook: "Tell another service that mail arrived."
        case .notifyMessage: "A notification with your own text."
        case .notify: "Always or never notify for this mail."
        case .category: "Put it in an Inbox tab."
        default: nil
        }
    }

    /// The "Add a step" menu, grouped as on the web.
    public static let menuGroups: [(label: String, types: [RuleThenType])] = [
        ("Move or remove", [.archive, .move, .copy, .spam, .delete, .capture]),
        ("Mark", [.markRead, .markUnread, .flag, .unflag, .addTag, .category]),
        ("Tell me or another service", [.notify, .notifyMessage, .webhook]),
        ("Send mail", [.redirect, .forward, .reply]),
    ]

    public static let defaultRedirectPrefix = "[REDIR]"
}

public enum RuleThen: Sendable, Hashable {
    case archive, markRead, flag, trash, spam
    case addTag(ID)
    case move(ID)
    case category(InboxCategory)
    case notify(String) // "always" | "never"
    case step(RuleStep)

    public var type: RuleThenType {
        switch self {
        case .archive: .archive
        case .markRead: .markRead
        case .flag: .flag
        case .trash: .trash
        case .spam: .spam
        case .addTag: .addTag
        case .move: .move
        case .category: .category
        case .notify: .notify
        case .step(let s):
            switch s {
            case .redirect: .redirect
            case .forward: .forward
            case .reply: .reply
            case .capture: .capture
            case .copy: .copy
            case .delete: .delete
            case .markUnread: .markUnread
            case .unflag: .unflag
            case .webhook: .webhook
            case .notifyMessage: .notifyMessage
            case .unknown: .webhook // never shown: unknown steps are kept aside
            }
        }
    }

    /// A new item of this type with the web editor's defaults.
    public static func make(_ type: RuleThenType, tagId: ID? = nil, folderId: ID? = nil) -> RuleThen {
        switch type {
        case .archive: .archive
        case .markRead: .markRead
        case .flag: .flag
        case .trash: .trash
        case .spam: .spam
        case .addTag: .addTag(tagId ?? "")
        case .move: .move(folderId ?? "")
        case .category: .category(.notifications)
        case .notify: .notify("always")
        case .redirect: .step(.redirect(to: [""], subjectPrefix: RuleThenType.defaultRedirectPrefix))
        case .forward: .step(.forward(to: [""], comment: nil, asAttachment: nil, keepSentCopy: nil))
        case .reply: .step(.reply(text: "", keepSentCopy: nil))
        case .capture: .step(.capture)
        case .copy: .step(.copy(folderId: folderId ?? ""))
        case .delete: .step(.delete(permanent: false))
        case .markUnread: .step(.markUnread)
        case .unflag: .step(.unflag)
        case .webhook: .step(.webhook(url: ""))
        case .notifyMessage: .step(.notifyMessage(message: nil, alertChannels: nil))
        }
    }
}

public struct RuleKeyed<Value: Sendable & Hashable>: Sendable, Hashable, Identifiable {
    public let key: String
    public var value: Value
    public var id: String { key }

    public init(_ value: Value, key: String = UUID().uuidString) {
        self.key = key
        self.value = value
    }
}

// MARK: - The draft

public struct RuleDraft: Sendable, Hashable {
    public var name: String
    public var enabled: Bool
    public var query: String
    public var mailboxIds: [ID]
    public var conditions: [RuleKeyed<RuleCondition>]
    public var exceptions: [RuleKeyed<RuleCondition>]
    public var match: RuleMatch
    public var mode: RuleMode
    /// Live or Test was picked by hand: adding a sending step no longer changes it.
    public var modeTouched: Bool
    public var then: [RuleKeyed<RuleThen>]
    public var stopProcessing: Bool
    /// Steps this build doesn't know, kept so saving doesn't drop them.
    public var unknownSteps: [RuleStep]

    public static let maxConditions = 20
    public static let maxSteps = 10

    /// A new rule: one empty "From contains" condition, live, nothing to do yet.
    public init() {
        name = ""
        enabled = true
        query = ""
        mailboxIds = []
        conditions = [RuleKeyed(.make(.address))]
        exceptions = []
        match = .all
        mode = .live
        modeTouched = false
        then = []
        stopProcessing = false
        unknownSteps = []
    }

    public init(rule: Rule) {
        name = rule.name
        enabled = rule.enabled
        query = rule.query
        mailboxIds = rule.mailboxIds
        conditions = rule.conditions.map { RuleKeyed($0) }
        exceptions = rule.exceptions.map { RuleKeyed($0) }
        match = rule.match
        mode = rule.mode
        modeTouched = true
        stopProcessing = rule.stopProcessing
        var items: [RuleThen] = []
        let a = rule.actions
        if a.archive == true { items.append(.archive) }
        if let f = a.moveToFolderId { items.append(.move(f)) }
        if a.trash == true { items.append(.trash) }
        if a.spam == true { items.append(.spam) }
        if a.markRead == true { items.append(.markRead) }
        if a.flag == true { items.append(.flag) }
        for t in a.addTagIds ?? [] { items.append(.addTag(t)) }
        if let c = a.category { items.append(.category(c)) }
        if let n = a.notify { items.append(.notify(n)) }
        unknownSteps = rule.steps.filter { if case .unknown = $0 { true } else { false } }
        items += rule.steps.filter { if case .unknown = $0 { false } else { true } }.map { .step($0) }
        then = items.map { RuleKeyed($0) }
    }

    // MARK: Encoding

    public var actions: RuleActions {
        var a = RuleActions()
        for item in then {
            switch item.value {
            case .archive: a.archive = true
            case .markRead: a.markRead = true
            case .flag: a.flag = true
            case .trash: a.trash = true
            case .spam: a.spam = true
            case .addTag(let t) where !t.isEmpty:
                var tags = a.addTagIds ?? []
                if !tags.contains(t) { tags.append(t) }
                a.addTagIds = tags
            case .move(let f) where !f.isEmpty: a.moveToFolderId = f
            case .category(let c): a.category = c
            case .notify(let n): a.notify = n
            default: break
            }
        }
        return a
    }

    public var steps: [RuleStep] {
        then.compactMap { item -> RuleStep? in
            if case .step(let s) = item.value { return Self.clean(s) }
            return nil
        } + unknownSteps
    }

    /// Trims what was typed; leaves out optional fields that are empty.
    static func clean(_ s: RuleStep) -> RuleStep {
        func list(_ to: [String]) -> [String] { to.map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty } }
        switch s {
        case let .redirect(to, prefix):
            return .redirect(to: list(to), subjectPrefix: prefix)
        case let .forward(to, comment, asAttachment, keepSentCopy):
            let c = comment?.trimmingCharacters(in: .whitespacesAndNewlines)
            return .forward(to: list(to), comment: c?.isEmpty == false ? c : nil, asAttachment: asAttachment == true ? true : nil, keepSentCopy: keepSentCopy == false ? false : nil)
        case let .reply(text, keepSentCopy):
            return .reply(text: text.trimmingCharacters(in: .whitespacesAndNewlines), keepSentCopy: keepSentCopy == false ? false : nil)
        case let .webhook(url):
            return .webhook(url: url.trimmingCharacters(in: .whitespaces))
        case let .notifyMessage(message, alertChannels):
            let m = message?.trimmingCharacters(in: .whitespacesAndNewlines)
            return .notifyMessage(message: m?.isEmpty == false ? m : nil, alertChannels: alertChannels == true ? true : nil)
        default:
            return s
        }
    }

    static func clean(_ c: RuleCondition) -> RuleCondition {
        switch c {
        case let .address(part, op, value): .address(part: part, op: op, value: value.trimmingCharacters(in: .whitespaces))
        case let .text(part, op, value): .text(part: part, op: op, value: value.trimmingCharacters(in: .whitespaces))
        case let .header(name, op, value):
            op == .exists || op == .notExists
                ? .header(name: name.trimmingCharacters(in: .whitespaces), op: op, value: nil)
                : .header(name: name.trimmingCharacters(in: .whitespaces), op: op, value: (value ?? "").trimmingCharacters(in: .whitespaces))
        case let .receivedTime(days, from, to): .receivedTime(days: days.sorted(), from: from, to: to)
        default: c
        }
    }

    /// What is sent to the Hub when the rule is saved.
    public var input: RuleInput {
        RuleInput(id: nil, name: name.trimmingCharacters(in: .whitespaces), enabled: enabled, query: query.trimmingCharacters(in: .whitespaces),
                  mailboxIds: mailboxIds, conditions: conditions.map { Self.clean($0.value) }, exceptions: exceptions.map { Self.clean($0.value) },
                  match: match, mode: mode, actions: actions, steps: steps, stopProcessing: stopProcessing)
    }

    /// What "Test against recent mail" sends. Steps that aren't filled in yet are left out, so the test still runs.
    public var testRequest: RuleTestRequest {
        let bad = Set(problems.keys.compactMap { k -> String? in
            guard k.hasPrefix("then.") else { return nil }
            return String(k.dropFirst(5).split(separator: ".").first ?? "")
        })
        var d = self
        d.then = then.filter { !bad.contains($0.key) }
        return d.input.testRequest
    }

    // MARK: Editing

    public enum CannotAdd: Sendable { case already, terminal, conflict }

    /// Why a step can't be added now, or nil when it can.
    public func cannotAdd(_ type: RuleThenType) -> CannotAdd? {
        let types = then.map(\.value.type)
        if !type.isRepeatable, types.contains(type) { return .already }
        if type.isTerminal, then.contains(where: { $0.value.type.isTerminal }) { return .terminal }
        if (type == .markRead && types.contains(.markUnread)) || (type == .markUnread && types.contains(.markRead)) { return .conflict }
        if (type == .flag && types.contains(.unflag)) || (type == .unflag && types.contains(.flag)) { return .conflict }
        return nil
    }

    /// Adds a step. The first step that sends mail switches the rule to Test unless Live or Test
    /// was picked by hand (the Hub does the same).
    public mutating func add(_ item: RuleThen) {
        let firstSend = item.type.isSending && !hasSendingStep
        then.append(RuleKeyed(item))
        if firstSend && !modeTouched { mode = .test }
    }

    public var hasSendingStep: Bool { then.contains { $0.value.type.isSending } }

    /// The step that takes the message out of its folder, if there is one.
    public var terminalItem: RuleKeyed<RuleThen>? { then.first { $0.value.type.isTerminal } }

    // MARK: Problems, by field

    /// Field keys: "name", "query", "conditions", "then", "conditions.<key>.value",
    /// "exceptions.<key>.name", "then.<key>.to", … (`<key>` is the row's local key).
    public typealias FieldErrors = [String: String]

    static func regexOK(_ v: String) -> Bool { (try? NSRegularExpression(pattern: v, options: [.caseInsensitive])) != nil }
    nonisolated(unsafe) static let timePattern = /^\d\d:\d\d$/

    static func conditionProblems(_ list: String, _ item: RuleKeyed<RuleCondition>, into out: inout FieldErrors) {
        let p = "\(list).\(item.key)"
        switch item.value {
        case let .address(_, op, value):
            textProblem(value, regex: op == .regex, at: "\(p).value", into: &out)
        case let .text(_, op, value):
            textProblem(value, regex: op == .regex, at: "\(p).value", into: &out)
        case let .header(name, op, value):
            if name.trimmingCharacters(in: .whitespaces).isEmpty { out["\(p).name"] = "Enter a header name." }
            if op != .exists, op != .notExists {
                let v = (value ?? "").trimmingCharacters(in: .whitespaces)
                if v.isEmpty { out["\(p).value"] = "Enter something to look for." }
                else if op == .regex, !regexOK(value ?? "") { out["\(p).value"] = "This pattern isn't valid." }
            }
        case let .size(_, kb):
            if !(1...1_000_000).contains(kb) { out["\(p).kb"] = "Enter a size between 1 and 1,000,000 KB." }
        case let .receivedTime(days, from, to):
            if days.isEmpty { out["\(p).days"] = "Pick at least one day." }
            if (try? timePattern.wholeMatch(in: from)) == nil { out["\(p).from"] = "Enter a time." }
            if (try? timePattern.wholeMatch(in: to)) == nil { out["\(p).to"] = "Enter a time." }
        default:
            break
        }
    }

    static func textProblem(_ value: String, regex: Bool, at key: String, into out: inout FieldErrors) {
        if value.trimmingCharacters(in: .whitespaces).isEmpty { out[key] = "Enter something to look for." }
        else if value.count > 500 { out[key] = "Use at most 500 characters." }
        else if regex, !regexOK(value) { out[key] = "This pattern isn't valid." }
    }

    static func actionProblems(_ item: RuleKeyed<RuleThen>, into out: inout FieldErrors) {
        let p = "then.\(item.key)"
        switch item.value {
        case .step(.redirect(let to, _)), .step(.forward(let to, _, _, _)):
            let list = to.map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty }
            if list.isEmpty { out["\(p).to"] = "Add at least one address." }
            else if list.count > 5 { out["\(p).to"] = "Use at most 5 addresses." }
            else if let bad = list.first(where: { !SettingsEmail.isValid($0) }) { out["\(p).to"] = "“\(bad)” isn't an email address." }
        case .step(.reply(let text, _)):
            let t = text.trimmingCharacters(in: .whitespacesAndNewlines)
            if t.isEmpty { out["\(p).text"] = "Write the reply." }
            else if text.count > 10_000 { out["\(p).text"] = "Use at most 10,000 characters." }
        case .step(.webhook(let url)):
            if (try? /^https?:\/\/\S+$/.ignoresCase().wholeMatch(in: url.trimmingCharacters(in: .whitespaces))) == nil {
                out["\(p).url"] = "Enter a web address that starts with https://"
            }
        case .step(.copy(let folder)), .move(let folder):
            if folder.isEmpty { out["\(p).folderId"] = "Pick a folder." }
        case .addTag(let tag):
            if tag.isEmpty { out["\(p).tagId"] = "Pick a tag." }
        default:
            break
        }
    }

    /// Everything that keeps the rule from being saved, before asking the Hub.
    public var problems: FieldErrors {
        var out: FieldErrors = [:]
        if name.trimmingCharacters(in: .whitespaces).isEmpty { out["name"] = "Give the rule a name." }
        if query.trimmingCharacters(in: .whitespaces).isEmpty, conditions.isEmpty { out["conditions"] = "Add a condition, or a search under Advanced." }
        if conditions.count > Self.maxConditions { out["conditions"] = "Use at most 20 conditions." }
        if exceptions.count > Self.maxConditions { out["exceptions"] = "Use at most 20 exceptions." }
        for c in conditions { Self.conditionProblems("conditions", c, into: &out) }
        for c in exceptions { Self.conditionProblems("exceptions", c, into: &out) }
        if then.isEmpty { out["then"] = "Add at least one step." }
        else if steps.count > Self.maxSteps { out["then"] = "Use at most 10 of the newer steps." }
        for i in then { Self.actionProblems(i, into: &out) }
        let terminals = then.filter { $0.value.type.isTerminal }
        let counted = terminals.filter { !$0.value.type.isLegacy }.count + (terminals.contains { $0.value.type.isLegacy } ? 1 : 0)
        if counted > 1 {
            out["then"] = "Only one step can take the message out of its folder. Keep one of: \(terminals.map(\.value.type.label).joined(separator: ", "))."
        }
        let types = then.map(\.value.type)
        if types.contains(.markRead), types.contains(.markUnread) { out["then"] = "“Mark as read” and “Mark as unread” can't be used together." }
        if types.contains(.flag), types.contains(.unflag) { out["then"] = "“Star” and “Remove star” can't be used together." }
        return out
    }

    /// The conditions are complete: enough to try the rule on recent mail.
    public var testable: Bool {
        if query.trimmingCharacters(in: .whitespaces).isEmpty, conditions.isEmpty { return false }
        return !problems.keys.contains { $0.hasPrefix("conditions.") || $0.hasPrefix("exceptions.") }
    }

    // MARK: Errors from the Hub

    /// A Hub validation error: "conditions.0.value: must not be empty" → its path and message.
    public static func parseFieldError(_ e: Error) -> (path: String, message: String)? {
        guard case .server(let status, _, let message)? = e as? APIError, status == 400 else { return nil }
        let text = message.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let m = try? /^([a-zA-Z]+(?:\.[a-zA-Z0-9_]+)*):\s*(.+)$/.dotMatchesNewlines().wholeMatch(in: text) else { return nil }
        return (String(m.1), SettingsErrorText.readable(String(m.2)) ?? "Check this field.")
    }

    /// The on-screen field for a Hub path. Steps are numbered among steps only (older actions are
    /// not counted); unknown or out-of-range paths fall back to the section.
    public func fieldKey(forPath path: String) -> String {
        let parts = path.split(separator: ".").map(String.init)
        guard let head = parts.first else { return "form" }
        let idx = parts.count > 1 ? Int(parts[1]) : nil
        let tail = parts.count > 2 ? "." + parts[2...].joined(separator: ".") : ""
        switch head {
        case "conditions", "exceptions":
            let list = head == "conditions" ? conditions : exceptions
            if let idx, list.indices.contains(idx) { return "\(head).\(list[idx].key)\(tail)" }
            return head
        case "steps":
            let stepItems = then.filter { !$0.value.type.isLegacy }
            if let idx, stepItems.indices.contains(idx) { return "then.\(stepItems[idx].key)\(tail)" }
            return "then"
        case "actions": return "then"
        case "name", "query", "mailboxIds", "match", "mode": return head
        default: return "form"
        }
    }

    /// First error for a row or field: the exact key, then anything under it.
    public static func error(_ errors: FieldErrors, at key: String) -> String? {
        if let e = errors[key] { return e }
        return errors.keys.sorted().first { $0.hasPrefix("\(key).") }.flatMap { errors[$0] }
    }
}

// MARK: - Words

public enum RuleWords {
    public static func kind(_ k: RuleConditionKind) -> String {
        switch k {
        case .address: "Address"
        case .text: "Text"
        case .header: "Header"
        case .hasAttachments: "Attachments"
        case .size: "Size"
        case .receivedTime: "Time received"
        case .isReply: "Is a reply"
        case .isAutomated: "Sent automatically"
        }
    }

    public static func part(_ p: RuleAddressPart) -> String {
        switch p {
        case .from: "From"
        case .to: "To"
        case .cc: "Cc"
        case .replyTo: "Reply-To"
        case .anyRecipient: "To or Cc"
        }
    }

    public static func op(_ o: RuleAddressOp) -> String {
        switch o {
        case .contains: "contains"
        case .notContains: "doesn't contain"
        case .equals: "is"
        case .domain: "is at domain"
        case .regex: "matches pattern"
        }
    }

    public static func part(_ p: RuleTextPart) -> String {
        switch p {
        case .subject: "Subject"
        case .body: "Message text"
        case .attachmentName: "Attachment name"
        }
    }

    public static func op(_ o: RuleTextOp) -> String {
        switch o {
        case .contains: "contains"
        case .notContains: "doesn't contain"
        case .equals: "is"
        case .startsWith: "starts with"
        case .endsWith: "ends with"
        case .regex: "matches pattern"
        }
    }

    public static func op(_ o: RuleHeaderOp) -> String {
        switch o {
        case .exists: "is present"
        case .notExists: "is missing"
        case .contains: "contains"
        case .equals: "is"
        case .regex: "matches pattern"
        }
    }

    public static let weekdays = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"]
    public static let headerSuggestions = ["List-Id", "List-Unsubscribe", "Auto-Submitted", "Precedence", "X-Spam-Flag", "X-Mailer", "Authentication-Results"]

    /// One condition as a short phrase: "From is at domain “acme.com”".
    public static func text(_ c: RuleCondition) -> String {
        func q(_ v: String) -> String { "“\(v)”" }
        switch c {
        case let .address(part, op, value): return "\(Self.part(part)) \(Self.op(op)) \(q(value))"
        case let .text(part, op, value): return "\(Self.part(part)) \(Self.op(op)) \(q(value))"
        case let .header(name, op, value):
            return op == .exists || op == .notExists ? "\(name) \(Self.op(op))" : "\(name) \(Self.op(op)) \(q(value ?? ""))"
        case .hasAttachments(let v): return v ? "Has attachments" : "Has no attachments"
        case let .size(op, kb): return op == .gt ? "Larger than \(kb) KB" : "Smaller than \(kb) KB"
        case let .receivedTime(days, from, to):
            let d = days.count == 7 ? "any day" : days.compactMap { weekdays.indices.contains($0) ? weekdays[$0] : nil }.joined(separator: ", ")
            return "Received \(d), \(from) to \(to)"
        case .isReply(let v): return v ? "Is a reply" : "Is not a reply"
        case .isAutomated(let v): return v ? "Sent automatically" : "Not sent automatically"
        case .unknown: return "A condition this app doesn't know yet"
        }
    }

    /// A condition after the first in a sentence ("and has no attachments"); header names keep their case.
    static func inPhrase(_ c: RuleCondition) -> String {
        let s = text(c)
        if case .header = c { return s }
        return s.prefix(1).lowercased() + s.dropFirst()
    }

    /// The line under a rule in the list: what it matches.
    public static func matchText(query: String, conditions: [RuleCondition], exceptions: [RuleCondition], match: RuleMatch) -> String {
        var parts: [String] = []
        if !conditions.isEmpty {
            parts.append(conditions.enumerated().map { i, c in i == 0 ? text(c) : inPhrase(c) }.joined(separator: match == .any ? " or " : " and "))
        }
        let q = query.trimmingCharacters(in: .whitespaces)
        if !q.isEmpty { parts.append(conditions.isEmpty ? q : "search \(q)") }
        var s = parts.joined(separator: " and ")
        if !exceptions.isEmpty { s += ", except " + exceptions.map(inPhrase).joined(separator: " or ") }
        return s
    }

    public static func matchText(_ r: Rule) -> String {
        matchText(query: r.query, conditions: r.conditions, exceptions: r.exceptions, match: r.match)
    }

    /// Why an undo didn't work, in words. `final`: it never will, so Undo goes away.
    public static func undoFailure(_ e: Error) -> (text: String, final: Bool) {
        if case .server(let status, let code, let message)? = e as? APIError {
            switch status {
            case 409: return ("This can't be undone any more. The message was probably moved or deleted since.", true)
            case 502: return ("Your mail provider refused the change, so nothing was undone. Try again in a few minutes.", false)
            case 404: return ("This entry isn't in the activity log any more.", true)
            case 501: return ("Your Hub can't undo this yet.", true)
            default:
                if code == "not_implemented" { return ("Your Hub can't undo this yet.", true) }
                if status < 500, !message.isEmpty { return (message, false) }
            }
        }
        return ("That wasn't undone. Try again.", false)
    }

    /// The Hub has this part in its protocol but not built yet (501 not_implemented).
    public static func isNotImplemented(_ e: Error) -> Bool {
        guard case .server(let status, let code, _)? = e as? APIError else { return false }
        return status == 501 || code == "not_implemented"
    }
}
