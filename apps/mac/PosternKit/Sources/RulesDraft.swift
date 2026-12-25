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
    case archive, move, copy, trash, spam, delete, capture, markRead, markUnread, flag, unflag, color, addTag, category, notify, notifyMessage, redirect, forward, reply, webhook

    /// The older actions ("legacy"): stored in `actions`, not `steps`.
    public var isLegacy: Bool {
        switch self {
        case .archive, .markRead, .flag, .color, .trash, .spam, .addTag, .move, .category, .notify: true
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

    /// Doesn't run on mail that's already there: skipped when a periodic rule (or Run on folder)
    /// runs (the Hub's notRun list). `permanent` delete is checked separately.
    public var skippedOnExistingMail: Bool { [.redirect, .forward, .reply, .webhook, .notifyMessage, .capture, .category, .notify].contains(self) }

    /// Hub-only steps: devices never run them while the Hub is away.
    public var isHubOnly: Bool { [.redirect, .forward, .reply, .capture, .webhook, .notifyMessage].contains(self) }

    /// Kinds that can appear more than once (tags: one row per tag).
    public var isRepeatable: Bool { [.addTag, .copy, .forward, .webhook].contains(self) }

    public var label: String {
        switch self {
        case .archive: String(localized: "Archive")
        case .move: String(localized: "Move to folder")
        case .copy: String(localized: "Copy to folder")
        case .trash: String(localized: "Move to Trash")
        case .spam: String(localized: "Move to Spam")
        case .delete: String(localized: "Delete")
        case .capture: String(localized: "Capture")
        case .markRead: String(localized: "Mark as read")
        case .markUnread: String(localized: "Mark as unread")
        case .flag: String(localized: "Star")
        case .unflag: String(localized: "Remove star")
        case .color: String(localized: "rule.action.color", defaultValue: "Color")
        case .addTag: String(localized: "Tag")
        case .category: String(localized: "Inbox tab")
        case .notify: String(localized: "Notify me")
        case .notifyMessage: String(localized: "Send a notification")
        case .redirect: String(localized: "Redirect")
        case .forward: String(localized: "Forward")
        case .reply: String(localized: "Reply automatically")
        case .webhook: String(localized: "Call a web address")
        }
    }

    public var hint: String? {
        switch self {
        case .archive: String(localized: "Skip the Inbox.")
        case .capture: String(localized: "Keep a copy on your Hub and take it out of the mailbox.")
        case .delete: String(localized: "Move to Trash, or delete for good.")
        case .redirect: String(localized: "Send it on unchanged, then take it out of the mailbox.")
        case .forward: String(localized: "Send a copy to someone else.")
        case .reply: String(localized: "Answer the sender with a fixed text.")
        case .webhook: String(localized: "Tell another service that mail arrived.")
        case .notifyMessage: String(localized: "A notification with your own text.")
        case .notify: String(localized: "Always or never notify for this mail.")
        case .category: String(localized: "Put it in an Inbox tab.")
        case .color: String(localized: "Tint its row in the mail list.")
        default: nil
        }
    }

    /// The "Add a step" menu, grouped as on the web.
    public static let menuGroups: [(label: String, types: [RuleThenType])] = [
        (String(localized: "Move or remove"), [.archive, .move, .copy, .spam, .delete, .capture]),
        (String(localized: "Mark"), [.markRead, .markUnread, .flag, .unflag, .color, .addTag, .category]),
        (String(localized: "Tell me or another service"), [.notify, .notifyMessage, .webhook]),
        (String(localized: "Send mail"), [.redirect, .forward, .reply]),
    ]

    public static let defaultRedirectPrefix = "[REDIR]"
}

public enum RuleThen: Sendable, Hashable {
    case archive, markRead, flag, trash, spam
    case addTag(ID)
    case move(ID)
    case category(InboxCategory)
    case notify(String) // "always" | "never"
    case color(Int) // FlagColors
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
        case .color: .color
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
        case .color: .color(4)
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
    /// When it runs. `triggerKnown` false: an older Hub that doesn't send `trigger` (left out on save).
    public var trigger: RuleTrigger
    public var triggerKnown: Bool
    /// periodic: minutes between runs.
    public var intervalMinutes: Int
    /// periodic: folders to look in (empty: each mailbox's Inbox).
    public var folderIds: [ID]
    /// manual: shown as a Quick Step (nil: not shown, only "Run on folder").
    public var quickStep: QuickStepOptions?
    /// The saved rule had Quick Step options (so clearing them sends null).
    var hadQuickStep: Bool

    /// The intervals offered for periodic rules, in minutes.
    public static let intervals = [15, 30, 60, 120, 360, 720, 1440, 10080]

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
        trigger = .newMail
        triggerKnown = true
        intervalMinutes = 60
        folderIds = []
        quickStep = nil
        hadQuickStep = false
    }

    /// A new Quick Step: a manual rule with no condition, shown in the toolbar.
    public static func newQuickStep() -> RuleDraft {
        var d = RuleDraft()
        d.setTrigger(.manual)
        return d
    }

    /// Switches when the rule runs. Manual rules need no condition and start as Quick Steps in the
    /// toolbar; they start live (the user runs them by hand).
    public mutating func setTrigger(_ t: RuleTrigger) {
        guard t != trigger || !triggerKnown else { return }
        let was = trigger
        trigger = t
        triggerKnown = true
        if t == .manual {
            if quickStep == nil { quickStep = QuickStepOptions(toolbar: true, shortcut: nil, icon: .bolt) }
            if conditions.count == 1, query.isEmpty, case .address(_, _, let v) = conditions[0].value, v.isEmpty { conditions = [] }
            if !modeTouched { mode = .live }
        } else {
            quickStep = nil
            if was == .manual, conditions.isEmpty, query.isEmpty { conditions = [RuleKeyed(.make(.address))] }
        }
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
        if let c = a.color { items.append(.color(c)) }
        trigger = rule.trigger
        triggerKnown = true
        intervalMinutes = rule.intervalMinutes ?? 60
        folderIds = rule.folderIds
        quickStep = rule.trigger == .manual ? rule.quickStep : nil
        hadQuickStep = rule.quickStep != nil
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
            case .color(let c): a.color = c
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
        case let .redirect(to, prefix, from):
            return .redirect(to: list(to), subjectPrefix: prefix, from: from == .original ? .original : nil)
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
        case let .dateRange(from, to): .dateRange(from: from?.isEmpty == true ? nil : from, to: to?.isEmpty == true ? nil : to)
        default: c
        }
    }

    /// What is sent to the Hub when the rule is saved.
    public var input: RuleInput {
        RuleInput(id: nil, name: name.trimmingCharacters(in: .whitespaces), enabled: enabled, query: query.trimmingCharacters(in: .whitespaces),
                  mailboxIds: mailboxIds, conditions: conditions.map { Self.clean($0.value) }, exceptions: exceptions.map { Self.clean($0.value) },
                  match: match, mode: mode, actions: actions, steps: steps, stopProcessing: stopProcessing,
                  trigger: triggerKnown ? trigger : nil,
                  intervalMinutes: trigger == .periodic ? intervalMinutes : nil,
                  folderIds: trigger == .periodic ? folderIds : nil,
                  quickStep: trigger == .manual ? quickStep : nil,
                  clearQuickStep: trigger == .manual && quickStep == nil && hadQuickStep)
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
            if name.trimmingCharacters(in: .whitespaces).isEmpty { out["\(p).name"] = String(localized: "Enter a header name.") }
            if op != .exists, op != .notExists {
                let v = (value ?? "").trimmingCharacters(in: .whitespaces)
                if v.isEmpty { out["\(p).value"] = String(localized: "Enter something to look for.") }
                else if op == .regex, !regexOK(value ?? "") { out["\(p).value"] = String(localized: "This pattern isn't valid.") }
            }
        case let .size(_, kb):
            if !(1...1_000_000).contains(kb) { out["\(p).kb"] = String(localized: "Enter a size between 1 and 1,000,000 KB.") }
        case let .age(_, count, _):
            if !(1...1000).contains(count) { out["\(p).count"] = String(localized: "Enter a number between 1 and 1,000.") }
        case let .dateRange(from, to):
            if (from ?? "").isEmpty, (to ?? "").isEmpty { out["\(p).from"] = String(localized: "Pick a start or an end date.") }
            else if let f = from, let t = to, !f.isEmpty, !t.isEmpty, t < f { out["\(p).to"] = String(localized: "The end is before the start.") }
        case let .receivedTime(days, from, to):
            if days.isEmpty { out["\(p).days"] = String(localized: "Pick at least one day.") }
            if (try? timePattern.wholeMatch(in: from)) == nil { out["\(p).from"] = String(localized: "Enter a time.") }
            if (try? timePattern.wholeMatch(in: to)) == nil { out["\(p).to"] = String(localized: "Enter a time.") }
        default:
            break
        }
    }

    static func textProblem(_ value: String, regex: Bool, at key: String, into out: inout FieldErrors) {
        if value.trimmingCharacters(in: .whitespaces).isEmpty { out[key] = String(localized: "Enter something to look for.") }
        else if value.count > 500 { out[key] = String(localized: "Use at most 500 characters.") }
        else if regex, !regexOK(value) { out[key] = String(localized: "This pattern isn't valid.") }
    }

    static func actionProblems(_ item: RuleKeyed<RuleThen>, into out: inout FieldErrors) {
        let p = "then.\(item.key)"
        switch item.value {
        case .step(.redirect(let to, _, _)), .step(.forward(let to, _, _, _)):
            let list = to.map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty }
            if list.isEmpty { out["\(p).to"] = String(localized: "Add at least one address.") }
            else if list.count > 5 { out["\(p).to"] = String(localized: "Use at most 5 addresses.") }
            else if let bad = list.first(where: { !SettingsEmail.isValid($0) }) { out["\(p).to"] = String(localized: "“\(bad)” isn't an email address.") }
        case .step(.reply(let text, _)):
            let t = text.trimmingCharacters(in: .whitespacesAndNewlines)
            if t.isEmpty { out["\(p).text"] = String(localized: "Write the reply.") }
            else if text.count > 10_000 { out["\(p).text"] = String(localized: "Use at most 10,000 characters.") }
        case .step(.webhook(let url)):
            if (try? /^https?:\/\/\S+$/.ignoresCase().wholeMatch(in: url.trimmingCharacters(in: .whitespaces))) == nil {
                out["\(p).url"] = String(localized: "Enter a web address that starts with https://")
            }
        case .step(.copy(let folder)), .move(let folder):
            if folder.isEmpty { out["\(p).folderId"] = String(localized: "Pick a folder.") }
        case .addTag(let tag):
            if tag.isEmpty { out["\(p).tagId"] = String(localized: "Pick a tag.") }
        default:
            break
        }
    }

    /// Everything that keeps the rule from being saved, before asking the Hub.
    public var problems: FieldErrors {
        var out: FieldErrors = [:]
        if name.trimmingCharacters(in: .whitespaces).isEmpty { out["name"] = String(localized: "Give the rule a name.") }
        if trigger != .manual, query.trimmingCharacters(in: .whitespaces).isEmpty, conditions.isEmpty { out["conditions"] = String(localized: "Add a condition, or a search under Advanced.") }
        if trigger == .newMail || trigger == .send, let older = conditions.first(where: { if case .age(.older, _, _) = $0.value { true } else { false } }) {
            out["conditions.\(older.key).op"] = String(localized: "“Older than” never matches mail as it arrives. Run the rule every so often, or only when you run it.")
        }
        if conditions.count > Self.maxConditions { out["conditions"] = String(localized: "Use at most 20 conditions.") }
        if exceptions.count > Self.maxConditions { out["exceptions"] = String(localized: "Use at most 20 exceptions.") }
        for c in conditions { Self.conditionProblems("conditions", c, into: &out) }
        for c in exceptions { Self.conditionProblems("exceptions", c, into: &out) }
        if then.isEmpty { out["then"] = String(localized: "Add at least one step.") }
        else if steps.count > Self.maxSteps { out["then"] = String(localized: "Use at most 10 of the newer steps.") }
        for i in then { Self.actionProblems(i, into: &out) }
        let terminals = then.filter { $0.value.type.isTerminal }
        let counted = terminals.filter { !$0.value.type.isLegacy }.count + (terminals.contains { $0.value.type.isLegacy } ? 1 : 0)
        if counted > 1 {
            out["then"] = String(localized: "Only one step can take the message out of its folder. Keep one of: \(terminals.map(\.value.type.label).joined(separator: ", ")).")
        }
        let types = then.map(\.value.type)
        if types.contains(.markRead), types.contains(.markUnread) { out["then"] = String(localized: "“Mark as read” and “Mark as unread” can't be used together.") }
        if types.contains(.flag), types.contains(.unflag) { out["then"] = String(localized: "“Star” and “Remove star” can't be used together.") }
        return out
    }

    /// Steps that don't run when the rule runs every so often (shown with a note).
    public func skippedPeriodically(_ item: RuleThen) -> Bool {
        guard trigger == .periodic else { return false }
        if case .step(.delete(true)) = item { return true }
        return item.type.skippedOnExistingMail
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
        return (String(m.1), SettingsErrorText.readable(String(m.2)) ?? String(localized: "Check this field."))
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
        case "name", "query", "mailboxIds", "match", "mode", "trigger", "intervalMinutes", "folderIds", "quickStep": return head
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
        case .address: String(localized: "Address")
        case .text: String(localized: "Text")
        case .header: String(localized: "Header")
        case .hasAttachments: String(localized: "Attachments")
        case .size: String(localized: "Size")
        case .receivedTime: String(localized: "Time received")
        case .isReply: String(localized: "Is a reply")
        case .isAutomated: String(localized: "Sent automatically")
        case .age: String(localized: "Age")
        case .dateRange: String(localized: "Date received")
        }
    }

    /// The small label next to a rule in the list.
    public static func trigger(_ t: RuleTrigger) -> String {
        switch t {
        case .newMail: String(localized: "When mail arrives")
        case .periodic: String(localized: "Every so often")
        case .manual: String(localized: "Quick Step")
        case .send: String(localized: "After I send mail")
        }
    }

    /// The "When" choices in the editor.
    public static func triggerChoice(_ t: RuleTrigger) -> String {
        switch t {
        case .newMail: String(localized: "When mail arrives")
        case .periodic: String(localized: "Every so often")
        case .manual: String(localized: "Only when I run it (Quick Step)")
        case .send: String(localized: "After I send mail")
        }
    }

    /// "15 min", "1 h", "1 day", "1 week".
    public static func interval(_ minutes: Int) -> String {
        switch minutes {
        case 10080: String(localized: "1 week")
        case 1440: String(localized: "1 day")
        case let m where m >= 60 && m % 60 == 0: String(localized: "\(m / 60) h")
        default: String(localized: "\(minutes) min")
        }
    }

    /// The trigger label with its interval ("Every 2 h").
    public static func triggerLabel(_ r: Rule) -> String {
        r.trigger == .periodic ? String(localized: "Every \(interval(r.intervalMinutes ?? 60))") : trigger(r.trigger)
    }

    public static func ageOp(_ o: RuleAgeOp) -> String {
        switch o {
        case .older: String(localized: "older than")
        case .newer: String(localized: "newer than")
        }
    }

    public static func ageUnit(_ u: RuleAgeUnit) -> String {
        switch u {
        case .hours: String(localized: "hours")
        case .days: String(localized: "days")
        case .weeks: String(localized: "weeks")
        case .months: String(localized: "months")
        }
    }

    /// A step the Hub didn't run ("delete.permanent", "forward", "category" …) in words.
    public static func notRunName(_ name: String) -> String {
        switch name {
        case "delete.permanent": String(localized: "Delete for good")
        case "category": String(localized: "Inbox tab")
        case "notify": String(localized: "Notify me")
        default: RuleThenType(rawValue: name)?.label ?? name
        }
    }

    /// What a rule did, in the app's language. The Hub writes these in plain English; anything
    /// not recognised (or already translated) is shown as it came.
    public static func activitySummary(_ summary: String, tagName: (ID) -> String? = { _ in nil }) -> String {
        func after(_ prefix: String) -> String? { summary.hasPrefix(prefix) ? String(summary.dropFirst(prefix.count)) : nil }
        switch summary {
        case "Archive": return RuleThenType.archive.label
        case "Mark as read": return RuleThenType.markRead.label
        case "Mark as unread": return RuleThenType.markUnread.label
        case "Flag": return RuleThenType.flag.label
        case "Clear flag": return RuleThenType.unflag.label
        case "Move to Trash": return RuleThenType.trash.label
        case "Move to Spam": return RuleThenType.spam.label
        case "Move to folder": return RuleThenType.move.label
        case "Copy to folder": return RuleThenType.copy.label
        case "Delete permanently": return String(localized: "Delete for good")
        case "Don't notify": return String(localized: "Don't notify")
        case "Always notify": return String(localized: "Always notify")
        case "Send automatic reply": return RuleThenType.reply.label
        case "Send notification": return RuleThenType.notifyMessage.label
        case "Capture (keep on the Hub)": return String(localized: "Capture (keep on the Hub)")
        default: break
        }
        if let name = after("Color "), let c = ["red", "orange", "yellow", "green", "blue", "purple", "gray"].firstIndex(of: name) {
            return String(localized: "Color: \(FlagColors.name(c))")
        }
        if let id = after("Add tag ") { return String(localized: "Tag: \(tagName(id) ?? id)") }
        if let c = after("Set category ") { return String(localized: "Inbox tab: \(categoryName(c))") }
        if let rest = after("Redirect to ") {
            if rest.hasSuffix(" from the original sender") {
                return String(localized: "Redirect to \(String(rest.dropLast(25))) from the original sender")
            }
            return String(localized: "Redirect to \(rest)")
        }
        if let to = after("Forward as attachment to ") { return String(localized: "Forward as attachment to \(to)") }
        if let to = after("Forward to ") { return String(localized: "Forward to \(to)") }
        if let host = after("Call webhook ") { return String(localized: "Call web address \(host)") }
        return summary
    }

    /// The reason next to an activity entry, in the app's language where it is one of the Hub's usual ones.
    public static func activityDetail(_ detail: String) -> String {
        func after(_ prefix: String) -> String? { detail.hasPrefix(prefix) ? String(detail.dropFirst(prefix.count)) : nil }
        switch detail {
        case "Already in Trash": return String(localized: "Already in Trash")
        case "Another rule already set the color": return String(localized: "Another rule already set the color")
        case "Applies only when mail arrives": return String(localized: "Applies only when mail arrives")
        default: break
        }
        if after("Queued (") != nil { return String(localized: "Queued") }
        if let rest = after("Already replied to "), rest.hasSuffix(" in the last 24 hours") {
            return String(localized: "Already replied to \(String(rest.dropLast(21))) in the last 24 hours")
        }
        if let error = after("Could not queue the reply: ") { return String(localized: "Couldn't queue the reply: \(error)") }
        if let error = after("Could not queue the action: ") { return String(localized: "Couldn't queue the action: \(error)") }
        if let error = after("The message body could not be loaded: ") { return String(localized: "The message text couldn't be loaded: \(error)") }
        if let rest = after("Loop guard: "), let to = rest.components(separatedBy: " is an address of the mailbox").first, to != rest {
            return String(localized: "Stopped to avoid a loop: \(to) belongs to the mailbox this message is in")
        }
        return detail
    }

    private static func categoryName(_ raw: String) -> String {
        switch raw {
        case "people": String(localized: "People")
        case "notifications": String(localized: "Notifications")
        case "newsletters": String(localized: "Newsletters")
        default: raw
        }
    }

    /// "Ran on 3 conversations" (+ "simulated", + "didn't run: Forward").
    public static func runResult(_ r: RuleRunResult) -> String {
        var s = r.matched == 1 ? String(localized: "Ran on 1 conversation") : String(localized: "Ran on \(r.matched) conversations")
        if r.simulated == true { s += String(localized: " (simulated, the rule is in Test mode)") }
        if let n = r.notRun, !n.isEmpty { s += ". " + String(localized: "Didn't run: \(n.map(notRunName).joined(separator: ", "))") }
        return s
    }

    public static func part(_ p: RuleAddressPart) -> String {
        switch p {
        case .from: String(localized: "From")
        case .to: String(localized: "field.to", defaultValue: "To")
        case .cc: "Cc"
        case .replyTo: String(localized: "Reply-To")
        case .anyRecipient: String(localized: "To or Cc")
        }
    }

    public static func op(_ o: RuleAddressOp) -> String {
        switch o {
        case .contains: String(localized: "rule.op.contains", defaultValue: "contains")
        case .notContains: String(localized: "doesn't contain")
        case .equals: String(localized: "rule.op.is", defaultValue: "is")
        case .domain: String(localized: "is at domain")
        case .regex: String(localized: "matches pattern")
        }
    }

    public static func part(_ p: RuleTextPart) -> String {
        switch p {
        case .subject: String(localized: "Subject")
        case .body: String(localized: "Message text")
        case .attachmentName: String(localized: "Attachment name")
        }
    }

    public static func op(_ o: RuleTextOp) -> String {
        switch o {
        case .contains: String(localized: "rule.op.contains", defaultValue: "contains")
        case .notContains: String(localized: "doesn't contain")
        case .equals: String(localized: "rule.op.is", defaultValue: "is")
        case .startsWith: String(localized: "starts with")
        case .endsWith: String(localized: "ends with")
        case .regex: String(localized: "matches pattern")
        }
    }

    public static func op(_ o: RuleHeaderOp) -> String {
        switch o {
        case .exists: String(localized: "is present")
        case .notExists: String(localized: "is missing")
        case .contains: String(localized: "rule.op.contains", defaultValue: "contains")
        case .equals: String(localized: "rule.op.is", defaultValue: "is")
        case .regex: String(localized: "matches pattern")
        }
    }

    public static var weekdays: [String] { Calendar.current.shortWeekdaySymbols }
    public static let headerSuggestions = ["List-Id", "List-Unsubscribe", "Auto-Submitted", "Precedence", "X-Spam-Flag", "X-Mailer", "Authentication-Results"]

    /// One condition as a short phrase: "From is at domain “acme.com”".
    public static func text(_ c: RuleCondition) -> String {
        func q(_ v: String) -> String { "“\(v)”" }
        switch c {
        case let .address(part, op, value): return "\(Self.part(part)) \(Self.op(op)) \(q(value))"
        case let .text(part, op, value): return "\(Self.part(part)) \(Self.op(op)) \(q(value))"
        case let .header(name, op, value):
            return op == .exists || op == .notExists ? "\(name) \(Self.op(op))" : "\(name) \(Self.op(op)) \(q(value ?? ""))"
        case .hasAttachments(let v): return v ? String(localized: "Has attachments") : String(localized: "Has no attachments")
        case let .size(op, kb): return op == .gt ? String(localized: "Larger than \(kb) KB") : String(localized: "Smaller than \(kb) KB")
        case let .receivedTime(days, from, to):
            let d = days.count == 7 ? String(localized: "any day") : days.compactMap { weekdays.indices.contains($0) ? weekdays[$0] : nil }.joined(separator: ", ")
            return String(localized: "Received \(d), \(from) to \(to)")
        case .isReply(let v): return v ? String(localized: "Is a reply") : String(localized: "Is not a reply")
        case .isAutomated(let v): return v ? String(localized: "Sent automatically") : String(localized: "Not sent automatically")
        case let .age(op, count, unit):
            return op == .older ? String(localized: "Older than \(count) \(ageUnit(unit))") : String(localized: "Newer than \(count) \(ageUnit(unit))")
        case let .dateRange(from, to):
            let f = RuleDay.date(from).map { $0.formatted(date: .abbreviated, time: .omitted) }
            let t = RuleDay.date(to).map { $0.formatted(date: .abbreviated, time: .omitted) }
            switch (f, t) {
            case let (f?, t?): return String(localized: "Received \(f) to \(t)")
            case let (f?, nil): return String(localized: "Received on or after \(f)")
            case let (nil, t?): return String(localized: "Received on or before \(t)")
            default: return String(localized: "Date received")
            }
        case .unknown: return String(localized: "A condition this app doesn't know yet")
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
        if !q.isEmpty { parts.append(conditions.isEmpty ? q : String(localized: "search \(q)")) }
        var s = parts.joined(separator: " and ")
        if !exceptions.isEmpty { s += String(localized: ", except ") + exceptions.map(inPhrase).joined(separator: " or ") }
        return s
    }

    public static func matchText(_ r: Rule) -> String {
        matchText(query: r.query, conditions: r.conditions, exceptions: r.exceptions, match: r.match)
    }

    /// Why an undo didn't work, in words. `final`: it never will, so Undo goes away.
    public static func undoFailure(_ e: Error) -> (text: String, final: Bool) {
        if case .server(let status, let code, let message)? = e as? APIError {
            switch status {
            case 409: return (String(localized: "This can't be undone any more. The message was probably moved or deleted since."), true)
            case 502: return (String(localized: "Your mail provider refused the change, so nothing was undone. Try again in a few minutes."), false)
            case 404: return (String(localized: "This entry isn't in the activity log any more."), true)
            case 501: return (String(localized: "Your Hub can't undo this yet."), true)
            default:
                if code == "not_implemented" { return (String(localized: "Your Hub can't undo this yet."), true) }
                if status < 500, !message.isEmpty { return (message, false) }
            }
        }
        return (String(localized: "That wasn't undone. Try again."), false)
    }

    /// The Hub has this part in its protocol but not built yet (501 not_implemented).
    public static func isNotImplemented(_ e: Error) -> Bool {
        guard case .server(let status, let code, _)? = e as? APIError else { return false }
        return status == 501 || code == "not_implemented"
    }
}
