import PosternKit
import SwiftUI

/// Which rule a rule editor window shows (nil = a new rule).
struct RuleWindowTarget: Codable, Hashable {
    var ruleId: ID?
    var nonce = UUID()
    /// A new rule that starts as a Quick Step ("New Quick Step…").
    var quickStep: Bool?
}

enum SettingsWindowID {
    static let rule = "rule-editor"
}

/// A rule in its own window (web RuleEditor): name, mode, mailboxes, conditions, exceptions,
/// an advanced search, the steps, a live test against recent mail and the rule's activity.
struct RuleEditorWindow: View {
    var target: RuleWindowTarget

    var body: some View {
        WithSettingsStore { _ in RuleEditorLoader(ruleId: target.ruleId, quickStep: target.quickStep == true) }
    }
}

private struct RuleEditorLoader: View {
    var ruleId: ID?
    var quickStep = false
    @Environment(SettingsStore.self) private var store
    @State private var state: SettingsLoad<(Rule?, RuleSettings?)> = .loading

    var body: some View {
        Group {
            switch state {
            case .loading: SettingsPaneLoading().frame(minWidth: 900, minHeight: 640)
            case .failed(let m): SettingsLoadFailed(message: m) { await load() }.frame(minWidth: 600, minHeight: 400)
            case .loaded(let (rule, settings)): RuleEditorView(rule: rule, settings: settings, quickStep: quickStep)
            }
        }
        .task { await load() }
    }

    private func load() async {
        do {
            async let settings = try? store.api.ruleSettings()
            var rule: Rule?
            if let ruleId {
                rule = try await store.api.rules().first { $0.id == ruleId }
                if rule == nil { state = .failed(String(localized: "This rule was deleted.")); return }
            }
            state = .loaded((rule, await settings))
        } catch {
            state = .failed(SettingsErrorText.describe(error))
        }
    }
}

struct RuleEditorView: View {
    var rule: Rule?
    var settings: RuleSettings?
    var quickStep = false

    @Environment(SettingsStore.self) private var store
    @Environment(AppSession.self) private var session
    @Environment(\.dismiss) private var dismiss

    @State private var d = RuleDraft()
    @State private var tried = false
    @State private var serverErrors: RuleDraft.FieldErrors = [:]
    @State private var testErrors: RuleDraft.FieldErrors = [:]
    @State private var advanced = false
    @State private var saving = false
    @State private var saveError: String?
    @State private var savedNote: String?
    @State private var tab = Tab.edit
    @State private var started = false

    enum Tab: String { case edit, activity }

    private var errors: RuleDraft.FieldErrors {
        (tried ? d.problems : [:]).merging(testErrors) { $1 }.merging(serverErrors) { $1 }
    }

    var body: some View {
        Group {
            if tab == .edit {
                HSplitView {
                    form.frame(minWidth: 560, idealWidth: 620)
                    RuleTestPanel(draft: d, onFieldErrors: { testErrors = $0 })
                        .frame(minWidth: 280, idealWidth: 320, maxWidth: 420)
                }
            } else if let rule {
                RuleActivityPane(ruleId: rule.id)
            }
        }
        .frame(minWidth: 880, minHeight: 620)
        .navigationTitle(rule.map { String(localized: "Rule: \($0.name)") } ?? String(localized: "New Rule"))
        .toolbar {
            if rule != nil {
                ToolbarItem(placement: .principal) {
                    Picker("Show", selection: $tab) {
                        Text("Rule").tag(Tab.edit)
                        Text("Activity").tag(Tab.activity)
                    }
                    .pickerStyle(.segmented)
                    .fixedSize()
                }
            }
        }
        .onAppear {
            guard !started else { return }
            started = true
            if let rule { d = RuleDraft(rule: rule); advanced = !rule.query.trimmingCharacters(in: .whitespaces).isEmpty } else if quickStep { d = .newQuickStep() }
        }
    }

    // MARK: The form

    private var form: some View {
        VStack(spacing: 0) {
            Form {
                Section {
                    TextField("Name", text: bind(\.name), prompt: Text("For example: Receipts, tag and archive"))
                    SettingsFieldError(message: errors["name"])
                    Picker("Mode", selection: Binding(get: { d.mode }, set: { m in update { $0.mode = m; $0.modeTouched = true } })) {
                        Text("Live").tag(RuleMode.live)
                        Text("Test").tag(RuleMode.test)
                    }
                    .pickerStyle(.segmented)
                    Text(d.mode == .live ? (d.trigger == .newMail ? "Steps run on new mail." : "Steps run when the rule runs.") : "Nothing is changed or sent. Each step is written to the activity log as simulated.")
                        .font(.callout).foregroundStyle(.secondary)
                    if d.hasSendingStep && d.mode == .test {
                        callout(String(localized: "This rule sends mail, so it starts in Test. Check the activity log for a few days, then switch it to Live."), warn: false)
                    }
                    if d.hasSendingStep && d.mode == .live {
                        callout(String(localized: "This rule sends mail as soon as you save it."), warn: true)
                    }
                    LabeledContent("In mailboxes") {
                        mailboxChips
                    }
                } footer: {
                    Text("Rules run on your Hub, even when all your devices are off.").foregroundStyle(.secondary)
                }

                RuleTriggerSection(d: $d, errors: errors, folders: periodicFolders, onEdit: { serverErrors = [:]; saveError = nil })

                Section {
                    conditionList(\.conditions, path: "conditions", rowLabel: String(localized: "Condition"), addLabel: String(localized: "Add a Condition"))
                    SettingsFieldError(message: errors["conditions"])
                    if d.trigger == .manual && d.conditions.isEmpty && d.query.trimmingCharacters(in: .whitespaces).isEmpty {
                        Text("No conditions: a Quick Step runs on whatever you pick.").font(.caption).foregroundStyle(.secondary)
                    }
                } header: {
                    HStack {
                        Text("If")
                        Spacer()
                        if d.conditions.count > 1 {
                            Picker("Which conditions must match", selection: bind(\.match)) {
                                Text("all of these match").tag(RuleMatch.all)
                                Text("any of these matches").tag(RuleMatch.any)
                            }
                            .labelsHidden()
                            .fixedSize()
                        }
                    }
                }

                Section {
                    conditionList(\.exceptions, path: "exceptions", rowLabel: String(localized: "Exception"), addLabel: String(localized: "Add an Exception"))
                    SettingsFieldError(message: errors["exceptions"])
                } header: {
                    HStack {
                        Text("Except when")
                        Spacer()
                        if !d.exceptions.isEmpty { Text("any of these matches").foregroundStyle(.secondary) }
                    }
                }

                Section(isExpanded: $advanced) {
                    TextField("Search", text: bind(\.query), prompt: Text("from:@acme.com OR subject:invoice"))
                        .font(.system(.body, design: .monospaced))
                    Text("Written like a search: from:, to:, subject:, has:attachment, list:, -word, OR. When set, mail must match the search and the conditions above.")
                        .font(.caption).foregroundStyle(.secondary)
                    SettingsFieldError(message: errors["query"])
                } header: {
                    Text("Advanced: match with a search")
                }

                Section {
                    ForEach(Array(d.then.enumerated()), id: \.element.key) { i, item in
                        RuleStepRow(item: item, index: i, count: d.then.count, errors: errors,
                                    retentionDays: settings?.custodyRetentionDays ?? 30,
                                    skippedPeriodically: d.skippedPeriodically(item.value),
                                    onChange: { v in update { $0.then[i].value = v } },
                                    onRemove: { update { $0.then.remove(at: i) } },
                                    onMove: { by in update { $0.then.swapAt(i, i + by) } })
                    }
                    addStepMenu
                    if let t = d.terminalItem {
                        Text("“\(t.value.type.label)” takes the message out of its folder, so it runs last. A rule can do that only once.")
                            .font(.caption).foregroundStyle(.secondary)
                    }
                    SettingsFieldError(message: errors["then"])
                    Toggle("Skip the rules below this one", isOn: bind(\.stopProcessing))
                    if d.stopProcessing && d.mode == .test {
                        Text("While the rule is in Test, the rules below still run.").font(.caption).foregroundStyle(.secondary)
                    }
                } header: {
                    Text("Then")
                }
                if let e = errors["form"] { Section { SettingsFieldError(message: e) } }
            }
            .formStyle(.grouped)

            Divider()
            HStack {
                if let saveError {
                    Label(saveError, systemImage: "exclamationmark.triangle.fill").foregroundStyle(.red).font(.callout).lineLimit(2)
                } else if let savedNote {
                    Label(savedNote, systemImage: "checkmark.circle.fill").foregroundStyle(.green).font(.callout).lineLimit(3)
                }
                Spacer()
                if saving { ProgressView().controlSize(.small) }
                Button("Cancel") { dismiss() }.keyboardShortcut(.cancelAction).disabled(saving)
                if d.trigger == .newMail {
                    Button("Save and Apply to Mail I Already Have") { Task { await save(apply: true) } }.disabled(saving)
                }
                Button("Save") { Task { await save(apply: false) } }.keyboardShortcut("s", modifiers: .command).buttonStyle(.borderedProminent).disabled(saving)
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 10)
            .background(.bar)
        }
    }

    private func callout(_ text: String, warn: Bool) -> some View {
        Label(text, systemImage: warn ? "exclamationmark.triangle.fill" : "info.circle.fill")
            .font(.callout)
            .foregroundStyle(warn ? Color.orange : Color.brand)
            .padding(8)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background((warn ? Color.orange : Color.brand).opacity(0.08), in: RoundedRectangle(cornerRadius: 6))
    }

    /// Folders a periodic rule can look in (the rule's mailboxes, or all).
    private var periodicFolders: [(Folder, String)] {
        let all = session.store?.folders ?? []
        return all.filter { d.mailboxIds.isEmpty || d.mailboxIds.contains($0.mailboxId) }
            .filter { ![.drafts, .all, .starred, .important].contains($0.role) }
            .map { f in
                let mb = store.mailboxes.first { $0.id == f.mailboxId }?.email ?? ""
                return (f, store.mailboxes.count > 1 ? "\(f.shownPath) (\(mb))" : f.shownPath)
            }
            .sorted { $0.1.localizedStandardCompare($1.1) == .orderedAscending }
    }

    private var mailboxChips: some View {
        let mbs = store.mailboxes
        return SettingsFlowLayout(spacing: 6) {
            chip(String(localized: "All"), on: d.mailboxIds.isEmpty, color: nil) { update { $0.mailboxIds = [] } }
            ForEach(mbs) { m in
                chip(m.email, on: d.mailboxIds.contains(m.id), color: m.color) {
                    update { x in
                        if x.mailboxIds.contains(m.id) { x.mailboxIds.removeAll { $0 == m.id } } else { x.mailboxIds.append(m.id) }
                    }
                }
            }
        }
    }

    private func chip(_ text: String, on: Bool, color: String?, _ act: @escaping () -> Void) -> some View {
        Button(action: act) {
            HStack(spacing: 5) {
                if let color { SettingsColorDot(hex: color, size: 8) }
                Text(text).lineLimit(1)
            }
            .font(.callout)
            .padding(.horizontal, 9)
            .padding(.vertical, 4)
            .foregroundStyle(on ? Color.white : Color.primary)
            .background(on ? AnyShapeStyle(Color.brand) : AnyShapeStyle(.quaternary.opacity(0.6)), in: Capsule())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(on ? .isSelected : [])
    }

    @ViewBuilder
    private func conditionList(_ kp: WritableKeyPath<RuleDraft, [RuleKeyed<RuleCondition>]>, path: String, rowLabel: String, addLabel: String) -> some View {
        ForEach(Array(d[keyPath: kp].enumerated()), id: \.element.key) { i, item in
            RuleConditionRow(item: item, path: path, label: rowLabel, errors: errors,
                             onChange: { c in update { $0[keyPath: kp][i].value = c } },
                             onRemove: { update { $0[keyPath: kp].remove(at: i) } })
        }
        Button {
            update { $0[keyPath: kp].append(RuleKeyed(RuleCondition.make(.address))) }
        } label: { Label(addLabel, systemImage: "plus") }
            .buttonStyle(.borderless)
            .disabled(d[keyPath: kp].count >= RuleDraft.maxConditions)
    }

    private var addStepMenu: some View {
        Menu {
            ForEach(Array(RuleThenType.menuGroups.enumerated()), id: \.offset) { _, g in
                let types = g.types.filter { d.cannotAdd($0) != .already && ($0 != .color || session.store?.has("threadColor") == true) }
                if !types.isEmpty {
                    Section(g.label) {
                        ForEach(types, id: \.self) { ty in
                            let why = d.cannotAdd(ty)
                            Button {
                                let tags = session.store?.tags ?? []
                                update { $0.add(RuleThen.make(ty, tagId: tags.count == 1 ? tags[0].id : nil)) }
                            } label: {
                                Text(ty.label + (why == .terminal ? String(localized: "  (only one)") : why == .conflict ? String(localized: "  (conflicts)") : ""))
                            }
                            .disabled(why != nil)
                        }
                    }
                }
            }
        } label: {
            Label("Add a Step", systemImage: "plus")
        }
        .menuStyle(.borderlessButton)
        .fixedSize()
        .disabled(d.then.count >= 20)
    }

    // MARK: Editing

    private func bind<V>(_ kp: WritableKeyPath<RuleDraft, V>) -> Binding<V> {
        Binding(get: { d[keyPath: kp] }, set: { v in update { $0[keyPath: kp] = v } })
    }

    private func update(_ f: (inout RuleDraft) -> Void) {
        serverErrors = [:]
        saveError = nil
        f(&d)
    }

    private func save(apply: Bool) async {
        guard !saving else { return }
        tried = true
        if !d.problems.isEmpty {
            saveError = String(localized: "The rule wasn't saved. Check the marked field.")
            return
        }
        saving = true
        saveError = nil
        defer { saving = false }
        do {
            let saved: Rule
            if let rule { saved = try await store.api.updateRule(rule.id, d.input) } else { saved = try await store.api.createRule(d.input) }
            store.rulesChanged()
            if apply {
                let res = try await store.api.applyRule(saved.id)
                let n = res.matched
                if res.nothingToApply == true {
                    savedNote = String(localized: "Rule saved. Its actions run only on new mail, so mail you already have wasn't changed.")
                } else if res.simulated == true {
                    savedNote = n == 1 ? String(localized: "Rule saved. It's in Test, so nothing was changed: 1 conversation you already have matches.")
                        : String(localized: "Rule saved. It's in Test, so nothing was changed: \(n) conversations you already have match.")
                } else {
                    savedNote = n == 1 ? String(localized: "Rule saved and applied to 1 conversation you already have.") : String(localized: "Rule saved and applied to \(n) conversations you already have.")
                    if !(res.notRun ?? []).isEmpty { savedNote = (savedNote ?? "") + " " + String(localized: "Some of its actions run only on new mail.") }
                }
                try? await Task.sleep(for: .seconds(2.5))
            }
            dismiss()
        } catch {
            if let fe = RuleDraft.parseFieldError(error) {
                serverErrors = [d.fieldKey(forPath: fe.path): fe.message]
                saveError = String(localized: "The rule wasn't saved. Check the marked field.")
            } else {
                saveError = String(localized: "The rule wasn't saved. \(SettingsErrorText.describe(error))")
            }
        }
    }
}

// MARK: - Rows

private struct RuleConditionRow: View {
    var item: RuleKeyed<RuleCondition>
    var path: String
    var label: String
    var errors: RuleDraft.FieldErrors
    var onChange: (RuleCondition) -> Void
    var onRemove: () -> Void

    private var p: String { "\(path).\(item.key)" }

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 6) {
                Picker(label, selection: Binding(get: { item.value.kind ?? .address }, set: { onChange(RuleCondition.make($0)) })) {
                    ForEach(RuleConditionKind.allCases, id: \.self) { k in Text(RuleWords.kind(k)).tag(k) }
                }
                .labelsHidden()
                .fixedSize()
                controls
                Spacer(minLength: 0)
                Button(action: onRemove) { Image(systemName: "minus.circle.fill").foregroundStyle(.secondary) }
                    .buttonStyle(.borderless)
                    .help("Remove this condition")
            }
            if let e = RuleDraft.error(errors, at: p) {
                SettingsFieldError(message: e)
            } else if slow {
                Text("This needs the message text, so the rule may run a little later.").font(.caption).foregroundStyle(.secondary)
            } else if case let .receivedTime(_, from, to) = item.value, to < from {
                Text("Runs over midnight.").font(.caption).foregroundStyle(.secondary)
            }
        }
    }

    private var slow: Bool {
        switch item.value {
        case let .text(part, _, _): return part != .subject
        case let .header(name, _, _):
            let n = name.trimmingCharacters(in: .whitespaces).lowercased().ifEmpty("list-")
            return !["list-", "auto-submitted", "precedence", "x-auto-response-suppress", "authentication-results", "from", "to", "cc", "reply-to", "subject", "message-id"].contains { n.hasPrefix($0) }
        default: return false
        }
    }

    @ViewBuilder private var controls: some View {
        switch item.value {
        case let .address(part, op, value):
            Picker("Which address", selection: Binding(get: { part }, set: { onChange(.address(part: $0, op: op, value: value)) })) {
                ForEach(RuleAddressPart.allCases, id: \.self) { Text(RuleWords.part($0)).tag($0) }
            }
            .labelsHidden().fixedSize()
            Picker("How to compare", selection: Binding(get: { op }, set: { onChange(.address(part: part, op: $0, value: value)) })) {
                ForEach(RuleAddressOp.allCases, id: \.self) { Text(RuleWords.op($0)).tag($0) }
            }
            .labelsHidden().fixedSize()
            TextField("Address to look for", text: Binding(get: { value }, set: { onChange(.address(part: part, op: op, value: $0)) }),
                      prompt: Text(op == .domain ? "acme.com" : op == .regex ? "^billing@" : "name or address"))
                .labelsHidden()
                .font(op == .regex ? .system(.body, design: .monospaced) : .body)
        case let .text(part, op, value):
            Picker("Which text", selection: Binding(get: { part }, set: { onChange(.text(part: $0, op: op, value: value)) })) {
                ForEach(RuleTextPart.allCases, id: \.self) { Text(RuleWords.part($0)).tag($0) }
            }
            .labelsHidden().fixedSize()
            Picker("How to compare", selection: Binding(get: { op }, set: { onChange(.text(part: part, op: $0, value: value)) })) {
                ForEach(RuleTextOp.allCases, id: \.self) { Text(RuleWords.op($0)).tag($0) }
            }
            .labelsHidden().fixedSize()
            TextField("Text to look for", text: Binding(get: { value }, set: { onChange(.text(part: part, op: op, value: $0)) }),
                      prompt: Text(op == .regex ? "invoice|receipt" : "text"))
                .labelsHidden()
                .font(op == .regex ? .system(.body, design: .monospaced) : .body)
        case let .header(name, op, value):
            TextField("Header name", text: Binding(get: { name }, set: { onChange(.header(name: $0, op: op, value: value)) }), prompt: Text("List-Id"))
                .labelsHidden()
                .font(.system(.body, design: .monospaced))
                .frame(width: 130)
                .overlay(alignment: .trailing) {
                    Menu {
                        ForEach(RuleWords.headerSuggestions, id: \.self) { h in Button(h) { onChange(.header(name: h, op: op, value: value)) } }
                    } label: { Image(systemName: "chevron.down") }
                        .menuStyle(.borderlessButton).menuIndicator(.hidden).fixedSize().padding(.trailing, 4)
                        .help("Common headers")
                }
            Picker("How to compare", selection: Binding(get: { op }, set: { o in
                onChange(.header(name: name, op: o, value: o == .exists || o == .notExists ? nil : (value ?? "")))
            })) {
                ForEach(RuleHeaderOp.allCases, id: \.self) { Text(RuleWords.op($0)).tag($0) }
            }
            .labelsHidden().fixedSize()
            if op != .exists && op != .notExists {
                TextField("Header value to look for", text: Binding(get: { value ?? "" }, set: { onChange(.header(name: name, op: op, value: $0)) }))
                    .labelsHidden()
                    .font(op == .regex ? .system(.body, design: .monospaced) : .body)
            }
        case .hasAttachments(let v):
            yesNo(v, String(localized: "Has attachments"), String(localized: "Has no attachments")) { .hasAttachments($0) }
        case .isReply(let v):
            yesNo(v, String(localized: "Is a reply"), String(localized: "Is not a reply")) { .isReply($0) }
        case .isAutomated(let v):
            yesNo(v, String(localized: "Sent automatically (newsletters, notifications)"), String(localized: "Sent by a person")) { .isAutomated($0) }
        case let .size(op, kb):
            Picker("Larger or smaller", selection: Binding(get: { op }, set: { onChange(.size(op: $0, kb: kb)) })) {
                Text("Larger than").tag(RuleSizeOp.gt)
                Text("Smaller than").tag(RuleSizeOp.lt)
            }
            .labelsHidden().fixedSize()
            TextField("Size in KB", value: Binding(get: { kb }, set: { onChange(.size(op: op, kb: $0)) }), format: .number)
                .labelsHidden().frame(width: 70)
            Text("KB").foregroundStyle(.secondary)
        case let .receivedTime(days, from, to):
            HStack(spacing: 3) {
                ForEach(0..<7, id: \.self) { i in
                    let on = days.contains(i)
                    Button(String(RuleWords.weekdays[i].prefix(2))) {
                        onChange(.receivedTime(days: on ? days.filter { $0 != i } : (days + [i]).sorted(), from: from, to: to))
                    }
                    .buttonStyle(.bordered)
                    .controlSize(.small)
                    .fixedSize()
                    .accessibilityLabel(RuleWords.weekdays[i])
                    .help(RuleWords.weekdays[i])
                    .tint(on ? .brand : nil)
                    .foregroundStyle(on ? Color.brand : .secondary)
                }
            }
            Text("from").foregroundStyle(.secondary)
            SettingsTimeField(value: from) { onChange(.receivedTime(days: days, from: $0, to: to)) }
            Text("to").foregroundStyle(.secondary)
            SettingsTimeField(value: to) { onChange(.receivedTime(days: days, from: from, to: $0)) }
        case let .age(op, count, unit):
            Picker("Older or newer", selection: Binding(get: { op }, set: { onChange(.age(op: $0, count: count, unit: unit)) })) {
                ForEach(RuleAgeOp.allCases, id: \.self) { Text(RuleWords.ageOp($0)).tag($0) }
            }
            .labelsHidden().fixedSize()
            TextField("How many", value: Binding(get: { count }, set: { onChange(.age(op: op, count: $0, unit: unit)) }), format: .number)
                .labelsHidden().frame(width: 60)
            Picker("Unit", selection: Binding(get: { unit }, set: { onChange(.age(op: op, count: count, unit: $0)) })) {
                ForEach(RuleAgeUnit.allCases, id: \.self) { Text(RuleWords.ageUnit($0)).tag($0) }
            }
            .labelsHidden().fixedSize()
        case let .dateRange(from, to):
            dayField(String(localized: "From"), from) { onChange(.dateRange(from: $0, to: to)) }
            dayField(String(localized: "To"), to) { onChange(.dateRange(from: from, to: $0)) }
        case .unknown:
            Text("A condition this app doesn't know yet. It is kept as it is.").foregroundStyle(.secondary)
        }
    }

    /// An optional day: a checkbox and a date picker.
    private func dayField(_ label: String, _ value: String?, _ set: @escaping (String?) -> Void) -> some View {
        HStack(spacing: 4) {
            Toggle(label, isOn: Binding(get: { value != nil }, set: { set($0 ? RuleDay.string(.now) : nil) }))
                .toggleStyle(.checkbox)
            if let value {
                DatePicker(label, selection: Binding(get: { RuleDay.date(value) ?? .now }, set: { set(RuleDay.string($0)) }), displayedComponents: .date)
                    .labelsHidden()
                    .datePickerStyle(.field)
                    .fixedSize()
            }
        }
    }

    private func yesNo(_ v: Bool, _ yes: String, _ no: String, _ make: @escaping (Bool) -> RuleCondition) -> some View {
        Picker("", selection: Binding(get: { v }, set: { onChange(make($0)) })) {
            Text(yes).tag(true)
            Text(no).tag(false)
        }
        .labelsHidden()
        .fixedSize()
    }
}

/// "HH:mm" with a time picker.
struct SettingsTimeField: View {
    var value: String
    var onChange: (String) -> Void

    var body: some View {
        DatePicker("", selection: Binding(get: { Self.date(value) }, set: { onChange(Self.text($0)) }), displayedComponents: .hourAndMinute)
            .labelsHidden()
            .datePickerStyle(.field)
            .fixedSize()
    }

    static func date(_ s: String) -> Date {
        let p = s.split(separator: ":").compactMap { Int($0) }
        var c = Calendar.current.dateComponents([.year, .month, .day], from: .now)
        c.hour = p.first ?? 0
        c.minute = p.count > 1 ? p[1] : 0
        return Calendar.current.date(from: c) ?? .now
    }

    static func text(_ d: Date) -> String {
        let c = Calendar.current.dateComponents([.hour, .minute], from: d)
        return String(format: "%02d:%02d", c.hour ?? 0, c.minute ?? 0)
    }
}

/// The seven row colours to pick from.
private struct RuleColorSwatches: View {
    let selected: Int
    let pick: (Int) -> Void

    var body: some View {
        HStack(spacing: 6) {
            ForEach(0..<FlagColors.count, id: \.self) { c in
                Button { pick(c) } label: {
                    RoundedRectangle(cornerRadius: 4)
                        .fill(Color(hex: FlagColors.hex(c)) ?? .gray)
                        .frame(width: 18, height: 18)
                        .overlay {
                            if c == selected {
                                Image(systemName: "checkmark").font(.system(size: 10, weight: .bold))
                                    .foregroundStyle(c == 2 ? Color.black : Color.white)
                            }
                        }
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .help(Text(FlagColors.name(c)))
                .accessibilityLabel(Text(FlagColors.name(c)))
                .accessibilityAddTraits(c == selected ? .isSelected : [])
            }
        }
    }
}

private struct RuleStepRow: View {
    var item: RuleKeyed<RuleThen>
    var index: Int
    var count: Int
    var errors: RuleDraft.FieldErrors
    var retentionDays: Int
    var skippedPeriodically = false
    var onChange: (RuleThen) -> Void
    var onRemove: () -> Void
    var onMove: (Int) -> Void

    @Environment(AppSession.self) private var session
    @Environment(SettingsStore.self) private var store

    private var p: String { "then.\(item.key)" }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 8) {
                Text("\(index + 1).").foregroundStyle(.tertiary).monospacedDigit()
                Text(item.value.type.label).fontWeight(.medium)
                if item.value.type.isSending { SettingsChip(text: String(localized: "Sends mail"), tint: .brand) }
                controls
                if !hasControls, let h = item.value.type.hint { Text(h).font(.callout).foregroundStyle(.secondary) }
                Spacer(minLength: 0)
                ControlGroup {
                    Button { onMove(-1) } label: { Image(systemName: "arrow.up") }.disabled(index == 0).help("Move up")
                    Button { onMove(1) } label: { Image(systemName: "arrow.down") }.disabled(index == count - 1).help("Move down")
                }
                .controlGroupStyle(.navigation)
                .fixedSize()
                Button(action: onRemove) { Image(systemName: "minus.circle.fill").foregroundStyle(.secondary) }
                    .buttonStyle(.borderless)
                    .help("Remove \(item.value.type.label)")
            }
            extra
            if skippedPeriodically {
                Label("Doesn't run periodically: it runs only on new mail and when you run the rule on a selection.", systemImage: "clock.badge.xmark")
                    .font(.caption).foregroundStyle(.orange)
            }
            SettingsFieldError(message: RuleDraft.error(errors, at: p))
        }
        .padding(.vertical, 2)
    }

    private var hasControls: Bool {
        switch item.value {
        case .move, .addTag, .category, .notify, .color, .step(.copy), .step(.redirect), .step(.forward), .step(.webhook), .step(.notifyMessage), .step(.delete), .step(.reply): true
        default: false
        }
    }

    private var folders: [(Folder, String)] {
        let all = session.store?.folders ?? []
        return all.filter { $0.role == .custom || $0.role == .archive }.map { f in
            let mb = store.mailboxes.first { $0.id == f.mailboxId }?.email.split(separator: "@").first.map(String.init) ?? ""
            return (f, "\(mb) / \(f.shownPath)")
        }
        .sorted { $0.1.localizedStandardCompare($1.1) == .orderedAscending }
    }

    private func folderPicker(_ value: ID, _ make: @escaping (ID) -> RuleThen) -> some View {
        Picker("Folder", selection: Binding(get: { value }, set: { onChange(make($0)) })) {
            Text("Pick a folder").tag("")
            ForEach(folders, id: \.0.id) { f, label in Text(label).tag(f.id) }
        }
        .labelsHidden()
        .frame(maxWidth: 260)
    }

    @ViewBuilder private var controls: some View {
        switch item.value {
        case .move(let f): folderPicker(f) { .move($0) }
        case .step(.copy(let f)): folderPicker(f) { .step(.copy(folderId: $0)) }
        case .addTag(let t):
            Picker("Tag", selection: Binding(get: { t }, set: { onChange(.addTag($0)) })) {
                Text("Pick a tag").tag("")
                ForEach(session.store?.tags ?? []) { tg in Text(tg.name).tag(tg.id) }
            }
            .labelsHidden().frame(maxWidth: 220)
        case .category(let c):
            Picker("Inbox tab", selection: Binding(get: { c }, set: { onChange(.category($0)) })) {
                Text("People").tag(InboxCategory.people)
                Text("Notifications").tag(InboxCategory.notifications)
                Text("Newsletters").tag(InboxCategory.newsletters)
            }
            .labelsHidden().fixedSize()
        case .color(let c):
            RuleColorSwatches(selected: c) { onChange(.color($0)) }
            Text(FlagColors.name(c)).foregroundStyle(.secondary)
        case .notify(let n):
            Picker("Notify me", selection: Binding(get: { n }, set: { onChange(.notify($0)) })) {
                Text("Always").tag("always")
                Text("Never").tag("never")
            }
            .labelsHidden().fixedSize()
        case let .step(.redirect(to, prefix, from)):
            SettingsAddressList(value: to) { onChange(.step(.redirect(to: $0, subjectPrefix: prefix, from: from))) }
        case let .step(.forward(to, comment, att, keep)):
            SettingsAddressList(value: to) { onChange(.step(.forward(to: $0, comment: comment, asAttachment: att, keepSentCopy: keep))) }
        case .step(.webhook(let url)):
            TextField("Web address", text: Binding(get: { url }, set: { onChange(.step(.webhook(url: $0))) }), prompt: Text("https://example.com/hook"))
                .labelsHidden().font(.system(.body, design: .monospaced))
        case let .step(.notifyMessage(message, channels)):
            TextField("Notification text", text: Binding(get: { message ?? "" }, set: { onChange(.step(.notifyMessage(message: $0, alertChannels: channels))) }),
                      prompt: Text("Same as for new mail"))
                .labelsHidden()
        default: EmptyView()
        }
    }

    @ViewBuilder private var extra: some View {
        switch item.value {
        case .step(.delete(let permanent)):
            Toggle(isOn: Binding(get: { permanent }, set: { onChange(.step(.delete(permanent: $0))) })) {
                Text("Delete for good instead of moving to Trash")
                if permanent {
                    Text(retentionDays == 1 ? "Your Hub keeps a copy for 1 day, so you can still get it back." : "Your Hub keeps a copy for \(retentionDays) days, so you can still get it back.")
                }
            }
            .toggleStyle(.checkbox)
        case let .step(.redirect(to, prefix, from)):
            HStack {
                Text("Send it from").foregroundStyle(.secondary)
                Picker("Send it from", selection: Binding(get: { from ?? .mailbox }, set: { onChange(.step(.redirect(to: to, subjectPrefix: prefix, from: $0 == .original ? .original : nil))) })) {
                    Text("Your address").tag(RuleRedirectFrom.mailbox)
                    Text("The original sender").tag(RuleRedirectFrom.original)
                }
                .labelsHidden().pickerStyle(.segmented).fixedSize()
            }
            .font(.callout)
            (from == .original
                ? Text("Arrives as if the sender wrote to them directly. Gmail and Outlook send it from your address anyway, and some mail servers put it in spam.")
                : Text("Arrives as a mail from you. Replies come back to you."))
                .font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            HStack {
                Text("Put before the subject").foregroundStyle(.secondary)
                TextField("Put before the subject", text: Binding(get: { prefix ?? "" }, set: { onChange(.step(.redirect(to: to, subjectPrefix: $0, from: from))) }), prompt: Text("Nothing"))
                    .labelsHidden().frame(width: 140)
            }
            .font(.callout)
        case let .step(.forward(to, comment, att, keep)):
            TextField("Note above the forwarded message", text: Binding(get: { comment ?? "" }, set: { onChange(.step(.forward(to: to, comment: $0, asAttachment: att, keepSentCopy: keep))) }),
                      prompt: Text("Note above the forwarded message (optional)"), axis: .vertical)
                .lineLimit(2...4)
                .labelsHidden()
            Toggle("Forward as an attachment", isOn: Binding(get: { att == true }, set: { onChange(.step(.forward(to: to, comment: comment, asAttachment: $0, keepSentCopy: keep))) }))
                .toggleStyle(.checkbox)
            Toggle("Keep a copy in Sent", isOn: Binding(get: { keep != false }, set: { onChange(.step(.forward(to: to, comment: comment, asAttachment: att, keepSentCopy: $0))) }))
                .toggleStyle(.checkbox)
        case let .step(.reply(text, keep)):
            TextField("Reply text", text: Binding(get: { text }, set: { onChange(.step(.reply(text: $0, keepSentCopy: keep))) }),
                      prompt: Text("Thanks for your message. I'm away until Monday."), axis: .vertical)
                .lineLimit(3...8)
                .labelsHidden()
            Text("Sent at most once a day to each sender, and never to newsletters or no-reply addresses.").font(.caption).foregroundStyle(.secondary)
            Toggle("Keep a copy in Sent", isOn: Binding(get: { keep != false }, set: { onChange(.step(.reply(text: text, keepSentCopy: $0))) }))
                .toggleStyle(.checkbox)
        case .step(.webhook):
            Text("Gets the rule name, mailbox, sender and subject. Never the message text.").font(.caption).foregroundStyle(.secondary)
        case let .step(.notifyMessage(message, channels)):
            Toggle("Also send it to your alert channels", isOn: Binding(get: { channels == true }, set: { onChange(.step(.notifyMessage(message: message, alertChannels: $0))) }))
                .toggleStyle(.checkbox)
        default: EmptyView()
        }
    }
}

/// Addresses typed as one line, separated by commas.
private struct SettingsAddressList: View {
    var value: [String]
    var onChange: ([String]) -> Void
    @State private var text = ""

    var body: some View {
        TextField("Addresses", text: $text, prompt: Text("name@example.com, other@example.com"))
            .labelsHidden()
            .onAppear { text = value.filter { !$0.isEmpty }.joined(separator: ", ") }
            .onChange(of: text) {
                onChange(text.split(whereSeparator: { $0 == "," || $0 == ";" || $0.isWhitespace }).map(String.init))
            }
    }
}

// MARK: - Test panel

/// Tries the rule on recent mail as it's edited (debounced), nothing is changed.
private struct RuleTestPanel: View {
    @Environment(AppSession.self) private var session
    var draft: RuleDraft
    var onFieldErrors: (RuleDraft.FieldErrors) -> Void
    @Environment(SettingsStore.self) private var store
    @State private var result: RuleTestResult?
    @State private var busy = false
    @State private var error: String?
    @State private var showAll = false

    private var request: RuleTestRequest? { draft.testable ? draft.testRequest : nil }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 10) {
                HStack {
                    Label("Test against recent mail", systemImage: "flask").font(.headline)
                    Spacer()
                    if busy { ProgressView().controlSize(.small) }
                }
                if let error {
                    Text(error).foregroundStyle(.red)
                } else if request == nil {
                    Text("Add a condition to see which of your recent messages it catches. Nothing is changed.").foregroundStyle(.secondary)
                } else if let r = result {
                    results(r)
                } else {
                    Text("Checking your recent mail…").foregroundStyle(.secondary)
                }
            }
            .padding(16)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .background(Color(nsColor: .underPageBackgroundColor).opacity(0.5))
        .task(id: request) { await run() }
    }

    @ViewBuilder private func results(_ r: RuleTestResult) -> some View {
        let matched = r.messages.filter(\.matched)
        let undecided = r.messages.filter(\.undecided)
        if r.messages.isEmpty {
            Text("\(r.count)").font(.system(size: 36, weight: .semibold, design: .rounded)).monospacedDigit()
            Text(r.count == 1 ? "1 conversation matches." : "\(r.count) conversations match.").foregroundStyle(.secondary)
        } else {
            Text("\(matched.count)").font(.system(size: 36, weight: .semibold, design: .rounded)).monospacedDigit()
            Text("of your last \(r.scanned) messages match. Nothing was changed.").foregroundStyle(.secondary)
            if !undecided.isEmpty {
                Text(undecided.count == 1 ? "1 message needs its text to decide, which didn't load in time." : "\(undecided.count) messages need their text to decide, which didn't load in time.")
                    .font(.caption).foregroundStyle(.secondary)
            }
            let shown = showAll ? r.messages : matched
            ForEach(shown) { m in
                VStack(alignment: .leading, spacing: 2) {
                    HStack {
                        Text(m.from.name?.isEmpty == false ? m.from.name! : m.from.email).fontWeight(.medium).lineLimit(1)
                        Spacer()
                        if let d = m.date { Text(MailDate.short(d)).font(.caption).foregroundStyle(.secondary) }
                    }
                    Text(m.subject.isEmpty ? String(localized: "(no subject)") : m.subject).font(.callout).lineLimit(1)
                    if m.matched {
                        ForEach(Array(m.actions.enumerated()), id: \.offset) { _, a in
                            Text(verbatim: "→ " + RuleWords.activitySummary(a.summary) { id in session.store?.tag(id)?.name }
                                 + (a.outcome == "skipped" ? " · " + (a.detail.map(RuleWords.activityDetail) ?? String(localized: "skipped")) : ""))
                                .font(.caption)
                                .foregroundStyle(a.outcome == "skipped" ? .secondary : Color.brand)
                        }
                    } else {
                        Text(m.undecided ? "Can't tell yet" : "No match").font(.caption).foregroundStyle(.secondary)
                    }
                }
                .opacity(m.matched ? 1 : 0.6)
                .padding(8)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(.background.opacity(0.7), in: RoundedRectangle(cornerRadius: 6))
            }
            Button(showAll ? "Show Only Matches" : "Show All \(r.messages.count) Messages") { showAll.toggle() }
                .buttonStyle(.link)
        }
    }

    private func run() async {
        guard let req = request else {
            result = nil; error = nil; busy = false
            return
        }
        busy = true
        do {
            try await Task.sleep(for: .milliseconds(450))
        } catch { return }
        do {
            let r = try await store.api.testRule(req)
            guard !Task.isCancelled else { return }
            result = r
            error = nil
            onFieldErrors([:])
        } catch {
            guard !Task.isCancelled, !(error is CancellationError) else { return }
            if let fe = RuleDraft.parseFieldError(error) {
                onFieldErrors([draft.fieldKey(forPath: fe.path): fe.message])
                self.error = String(localized: "Fix the marked field to see what the rule catches.")
            } else {
                self.error = SettingsErrorText.describe(error, fallback: String(localized: "The test didn't run. Try again."))
            }
        }
        busy = false
    }
}

// MARK: - Flow layout

/// Wraps its children onto new lines (mailbox chips).
struct SettingsFlowLayout: Layout {
    var spacing: CGFloat = 6

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let width = proposal.width ?? 400
        var x: CGFloat = 0, y: CGFloat = 0, row: CGFloat = 0, widest: CGFloat = 0
        for s in subviews {
            let size = s.sizeThatFits(.unspecified)
            if x > 0 && x + size.width > width { x = 0; y += row + spacing; row = 0 }
            x += size.width + spacing
            widest = max(widest, x - spacing)
            row = max(row, size.height)
        }
        return CGSize(width: min(widest, width), height: y + row)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        var x = bounds.minX, y = bounds.minY, row: CGFloat = 0
        for s in subviews {
            let size = s.sizeThatFits(.unspecified)
            if x > bounds.minX && x + size.width > bounds.maxX { x = bounds.minX; y += row + spacing; row = 0 }
            s.place(at: CGPoint(x: x, y: y), proposal: ProposedViewSize(size))
            x += size.width + spacing
            row = max(row, size.height)
        }
    }
}
