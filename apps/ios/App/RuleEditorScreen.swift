import PosternKit
import SwiftUI

/// The rule editor on iPhone and iPad: name, mailboxes, when it runs (Quick Step options),
/// conditions and steps of the common kinds, mode and "skip the rules below". Kinds this
/// editor doesn't edit (headers, times of day, newer ones) are shown and kept as they are.
struct RuleEditorScreen: View {
    let model: SettingsModel
    let rule: Rule?
    var quickStep = false

    @State private var d = RuleDraft()
    /// What the editor opened with: anything else is an edit that Cancel or a swipe would lose.
    @State private var opened = RuleDraft()
    @State private var confirmDiscard = false
    @State private var started = false
    @State private var tried = false
    @State private var serverErrors: RuleDraft.FieldErrors = [:]
    @State private var saving = false
    @State private var problem: String?
    @Environment(\.dismiss) private var dismiss

    private var store: MailStore { model.store }
    private var errors: RuleDraft.FieldErrors { (tried ? d.problems : [:]).merging(serverErrors) { $1 } }

    /// Condition kinds edited here; the rest are shown read-only.
    static let editable: [RuleConditionKind] = [.address, .text, .hasAttachments, .size, .isReply, .isAutomated, .age, .dateRange]
    /// Step kinds offered here.
    static let stepTypes: [RuleThenType] = [.archive, .move, .copy, .delete, .markRead, .markUnread, .flag, .unflag, .color, .addTag, .notify, .forward, .reply, .redirect]

    var body: some View {
        Form {
            Section {
                TextField("Name", text: bind(\.name), prompt: Text("For example: Receipts, tag and archive"))
                fieldError("name")
                Picker("Mode", selection: Binding(get: { d.mode }, set: { m in edit { $0.mode = m; $0.modeTouched = true } })) {
                    Text("Live").tag(RuleMode.live)
                    Text("Test").tag(RuleMode.test)
                }
                .pickerStyle(.segmented)
                NavigationLink {
                    mailboxPicker
                } label: {
                    LabeledContent("In mailboxes", value: d.mailboxIds.isEmpty ? String(localized: "All") : d.mailboxIds.compactMap { id in model.mailboxes.first { $0.id == id }?.email }.joined(separator: ", "))
                }
            } footer: {
                Text(d.mode == .live ? "Steps run when the rule runs." : "Nothing is changed or sent. Each step is written to the activity log as simulated.")
            }
            whenSection
            Section {
                ForEach(Array(d.conditions.enumerated()), id: \.element.key) { i, item in
                    conditionRow(item, path: "conditions") { v in edit { $0.conditions[i].value = v } }
                }
                .onDelete { idx in edit { $0.conditions.remove(atOffsets: idx) } }
                Menu("Add a Condition", systemImage: "plus") {
                    ForEach(Self.editable, id: \.self) { k in
                        Button(RuleWords.kind(k)) { edit { $0.conditions.append(RuleKeyed(RuleCondition.make(k))) } }
                    }
                }
                .disabled(d.conditions.count >= RuleDraft.maxConditions)
                fieldError("conditions")
                if d.conditions.count > 1 {
                    Picker("Match", selection: bind(\.match)) {
                        Text("all of these match").tag(RuleMatch.all)
                        Text("any of these matches").tag(RuleMatch.any)
                    }
                }
                if !d.query.isEmpty {
                    LabeledContent("Search", value: d.query)
                }
            } header: {
                Text("If")
            } footer: {
                if d.trigger == .manual && d.conditions.isEmpty { Text("No conditions: a Quick Step runs on whatever you pick.") }
            }
            if !d.exceptions.isEmpty {
                Section("Except when") {
                    ForEach(Array(d.exceptions.enumerated()), id: \.element.key) { i, item in
                        conditionRow(item, path: "exceptions") { v in edit { $0.exceptions[i].value = v } }
                    }
                    .onDelete { idx in edit { $0.exceptions.remove(atOffsets: idx) } }
                }
            }
            Section {
                ForEach(Array(d.then.enumerated()), id: \.element.key) { i, item in
                    stepRow(item) { v in edit { $0.then[i].value = v } }
                }
                .onDelete { idx in edit { $0.then.remove(atOffsets: idx) } }
                .onMove { from, to in edit { $0.then.move(fromOffsets: from, toOffset: to) } }
                if !d.unknownSteps.isEmpty {
                    Text("\(d.unknownSteps.count) more steps this app doesn’t edit are kept as they are.").font(.footnote).foregroundStyle(.secondary)
                }
                Menu("Add a Step", systemImage: "plus") {
                    ForEach(Self.stepTypes.filter { d.cannotAdd($0) == nil && ($0 != .color || store.has("threadColor")) }, id: \.self) { t in
                        Button(t.label) {
                            let tags = store.tags
                            edit { $0.add(RuleThen.make(t, tagId: tags.count == 1 ? tags[0].id : nil)) }
                        }
                    }
                }
                fieldError("then")
                Toggle("Skip the rules below this one", isOn: bind(\.stopProcessing))
            } header: {
                Text("Then")
            }
            if let problem { Section { Text(problem).foregroundStyle(.red) } }
        }
        .navigationTitle(rule == nil ? (quickStep ? String(localized: "New Quick Step") : String(localized: "New Rule")) : rule!.name)
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .cancellationAction) {
                Button("Cancel") { if dirty { confirmDiscard = true } else { dismiss() } }
                    .confirmationDialog("Discard your changes?", isPresented: $confirmDiscard, titleVisibility: .visible) {
                        Button("Discard Changes", role: .destructive) { dismiss() }
                        Button("Keep Editing", role: .cancel) {}
                    }
            }
            ToolbarItem(placement: .confirmationAction) {
                if saving { ProgressView() } else { Button("Save") { save() } }
            }
        }
        .onAppear {
            guard !started else { return }
            started = true
            if let rule { d = RuleDraft(rule: rule) } else if quickStep { d = .newQuickStep() }
            opened = d
        }
        .asksBeforeDiscarding(dirty) { dismiss() }
    }

    private var dirty: Bool { started && d != opened }

    // MARK: When

    private var whenSection: some View {
        Section {
            ChoiceRow("Runs", selection: Binding(get: { d.trigger }, set: { t in edit { $0.setTrigger(t) } })) {
                ForEach(RuleTrigger.allCases, id: \.self) { Text(RuleWords.triggerChoice($0)).tag($0) }
            }
            switch d.trigger {
            case .periodic:
                ChoiceRow("Every", selection: bind(\.intervalMinutes)) {
                    ForEach(RuleDraft.intervals, id: \.self) { Text(RuleWords.interval($0)).tag($0) }
                    if !RuleDraft.intervals.contains(d.intervalMinutes) { Text(RuleWords.interval(d.intervalMinutes)).tag(d.intervalMinutes) }
                }
                NavigationLink {
                    folderPicker
                } label: {
                    LabeledContent("In folders", value: d.folderIds.isEmpty ? String(localized: "Inbox")
                                   : d.folderIds.compactMap { id in store.folders.first { $0.id == id }?.name }.joined(separator: ", "))
                }
            case .manual:
                Toggle("Show as a Quick Step", isOn: Binding(get: { d.quickStep != nil }, set: { on in
                    edit { $0.quickStep = on ? QuickStepOptions(toolbar: true, shortcut: nil, icon: .bolt) : nil }
                }))
                if let q = d.quickStep {
                    Toggle("Show in the toolbar", isOn: Binding(get: { q.toolbar }, set: { v in edit { $0.quickStep?.toolbar = v } }))
                    Picker("Icon", selection: Binding(get: { q.icon ?? .bolt }, set: { v in edit { $0.quickStep?.icon = v } })) {
                        ForEach(QuickStepIcon.allCases, id: \.self) { i in Label(i.rawValue, systemImage: i.symbol).labelStyle(.iconOnly).tag(i) }
                    }
                    ChoiceRow("Keyboard shortcut", selection: Binding(get: { q.shortcut ?? 0 }, set: { v in edit { $0.quickStep?.shortcut = v == 0 ? nil : v } })) {
                        Text("None").tag(0)
                        ForEach(1...9, id: \.self) { n in Text("⌃⌘\(n)").tag(n) }
                    }
                }
            default:
                EmptyView()
            }
            fieldError("trigger")
            fieldError("quickStep")
            fieldError("intervalMinutes")
            fieldError("folderIds")
        } header: {
            Text("When")
        } footer: {
            switch d.trigger {
            case .newMail: Text("Each new message is checked as it arrives.")
            case .periodic: Text("Looks at the mail already in these folders each time, like applying the rule by hand. Steps that send mail, call a web address or delete for good don't run.")
            case .manual: Text("Runs only when you start it: from a conversation’s Quick Steps menu, its keyboard shortcut on iPad, or on a whole folder with Run on Folder.")
            case .send: Text("Runs on your own mail after you send it (its copy in Sent). Rules that send, redirect or delete for good don't run here.")
            }
        }
    }

    private var folderPicker: some View {
        List {
            Button { edit { $0.folderIds = [] } } label: {
                HStack { Text("Inbox").foregroundStyle(.primary); Spacer(); if d.folderIds.isEmpty { Image(systemName: "checkmark") } }
            }
            ForEach(store.folders.filter { (d.mailboxIds.isEmpty || d.mailboxIds.contains($0.mailboxId)) && ![.drafts, .all, .starred, .important].contains($0.role) }) { f in
                Button {
                    edit { x in if x.folderIds.contains(f.id) { x.folderIds.removeAll { $0 == f.id } } else { x.folderIds.append(f.id) } }
                } label: {
                    HStack {
                        VStack(alignment: .leading) {
                            Text(f.shownPath).foregroundStyle(.primary)
                            if store.mailboxes.count > 1 { Text(store.mailbox(f.mailboxId)?.email ?? "").font(.caption).foregroundStyle(Ink.quiet) }
                        }
                        Spacer()
                        if d.folderIds.contains(f.id) { Image(systemName: "checkmark") }
                    }
                }
            }
        }
        .navigationTitle("In folders")
    }

    private var mailboxPicker: some View {
        List {
            Button { edit { $0.mailboxIds = [] } } label: {
                HStack { Text("All").foregroundStyle(.primary); Spacer(); if d.mailboxIds.isEmpty { Image(systemName: "checkmark") } }
            }
            ForEach(model.mailboxes) { m in
                Button {
                    edit { x in if x.mailboxIds.contains(m.id) { x.mailboxIds.removeAll { $0 == m.id } } else { x.mailboxIds.append(m.id) } }
                } label: {
                    HStack { Text(m.email).foregroundStyle(.primary); Spacer(); if d.mailboxIds.contains(m.id) { Image(systemName: "checkmark") } }
                }
            }
        }
        .navigationTitle("In mailboxes")
    }

    // MARK: Conditions

    @ViewBuilder
    private func conditionRow(_ item: RuleKeyed<RuleCondition>, path: String, _ set: @escaping (RuleCondition) -> Void) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            switch item.value {
            case let .address(part, op, value):
                HStack {
                    Picker("Which address", selection: Binding(get: { part }, set: { set(.address(part: $0, op: op, value: value)) })) {
                        ForEach(RuleAddressPart.allCases, id: \.self) { Text(RuleWords.part($0)).tag($0) }
                    }
                    .labelsHidden()
                    Picker("How to compare", selection: Binding(get: { op }, set: { set(.address(part: part, op: $0, value: value)) })) {
                        ForEach(RuleAddressOp.allCases, id: \.self) { Text(RuleWords.op($0)).tag($0) }
                    }
                    .labelsHidden()
                }
                TextField("Address to look for", text: Binding(get: { value }, set: { set(.address(part: part, op: op, value: $0)) }), prompt: Text(op == .domain ? "acme.com" : "name or address"))
                    .textInputAutocapitalization(.never).autocorrectionDisabled()
            case let .text(part, op, value):
                HStack {
                    Picker("Which text", selection: Binding(get: { part }, set: { set(.text(part: $0, op: op, value: value)) })) {
                        ForEach(RuleTextPart.allCases, id: \.self) { Text(RuleWords.part($0)).tag($0) }
                    }
                    .labelsHidden()
                    Picker("How to compare", selection: Binding(get: { op }, set: { set(.text(part: part, op: $0, value: value)) })) {
                        ForEach(RuleTextOp.allCases, id: \.self) { Text(RuleWords.op($0)).tag($0) }
                    }
                    .labelsHidden()
                }
                TextField("Text to look for", text: Binding(get: { value }, set: { set(.text(part: part, op: op, value: $0)) }))
            case .hasAttachments(let v):
                yesNo(v, String(localized: "Has attachments"), String(localized: "Has no attachments")) { set(.hasAttachments($0)) }
            case .isReply(let v):
                yesNo(v, String(localized: "Is a reply"), String(localized: "Is not a reply")) { set(.isReply($0)) }
            case .isAutomated(let v):
                yesNo(v, String(localized: "Sent automatically (newsletters, notifications)"), String(localized: "Sent by a person")) { set(.isAutomated($0)) }
            case let .size(op, kb):
                HStack {
                    Picker("Larger or smaller", selection: Binding(get: { op }, set: { set(.size(op: $0, kb: kb)) })) {
                        Text("Larger than").tag(RuleSizeOp.gt)
                        Text("Smaller than").tag(RuleSizeOp.lt)
                    }
                    .labelsHidden()
                    TextField("Size in KB", value: Binding(get: { kb }, set: { set(.size(op: op, kb: $0)) }), format: .number).keyboardType(.numberPad)
                    Text("KB").foregroundStyle(.secondary)
                }
            case let .age(op, count, unit):
                HStack {
                    Picker("Older or newer", selection: Binding(get: { op }, set: { set(.age(op: $0, count: count, unit: unit)) })) {
                        ForEach(RuleAgeOp.allCases, id: \.self) { Text(RuleWords.ageOp($0)).tag($0) }
                    }
                    .labelsHidden()
                    TextField("How many", value: Binding(get: { count }, set: { set(.age(op: op, count: $0, unit: unit)) }), format: .number)
                        .keyboardType(.numberPad).frame(maxWidth: 60)
                    Picker("Unit", selection: Binding(get: { unit }, set: { set(.age(op: op, count: count, unit: $0)) })) {
                        ForEach(RuleAgeUnit.allCases, id: \.self) { Text(RuleWords.ageUnit($0)).tag($0) }
                    }
                    .labelsHidden()
                }
            case let .dateRange(from, to):
                dayRow(String(localized: "From"), from) { set(.dateRange(from: $0, to: to)) }
                dayRow(String(localized: "To"), to) { set(.dateRange(from: from, to: $0)) }
            default:
                Text(RuleWords.text(item.value))
                Text("This app shows this condition but doesn’t edit it. It is kept as it is.").font(.caption).foregroundStyle(.secondary)
            }
            if let e = RuleDraft.error(errors, at: "\(path).\(item.key)") { Text(e).font(.footnote).foregroundStyle(.red) }
        }
    }

    private func yesNo(_ v: Bool, _ yes: String, _ no: String, _ set: @escaping (Bool) -> Void) -> some View {
        Picker(yes, selection: Binding(get: { v }, set: { set($0) })) {
            Text(yes).tag(true)
            Text(no).tag(false)
        }
        .labelsHidden()
    }

    private func dayRow(_ label: String, _ value: String?, _ set: @escaping (String?) -> Void) -> some View {
        HStack {
            Toggle(label, isOn: Binding(get: { value != nil }, set: { set($0 ? RuleDay.string(.now) : nil) }))
            if let value {
                DatePicker(label, selection: Binding(get: { RuleDay.date(value) ?? .now }, set: { set(RuleDay.string($0)) }), displayedComponents: .date)
                    .labelsHidden()
            }
        }
    }

    // MARK: Steps

    @ViewBuilder
    private func stepRow(_ item: RuleKeyed<RuleThen>, _ set: @escaping (RuleThen) -> Void) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack {
                Text(item.value.type.label).fontWeight(.medium)
                if item.value.type.isSending { Text("Sends mail").font(.caption2.weight(.semibold)).foregroundStyle(.tint) }
            }
            switch item.value {
            case .move(let f): folderMenu(f) { set(.move($0)) }
            case .step(.copy(let f)): folderMenu(f) { set(.step(.copy(folderId: $0))) }
            case .addTag(let t):
                Picker("Tag", selection: Binding(get: { t }, set: { set(.addTag($0)) })) {
                    Text("Pick a tag").tag("")
                    ForEach(store.tags) { tag in Text(tag.name).tag(tag.id) }
                }
            case .color(let c):
                colorSwatches(c) { set(.color($0)) }
            case .notify(let n):
                Picker("Notify me", selection: Binding(get: { n }, set: { set(.notify($0)) })) {
                    Text("Always").tag("always")
                    Text("Never").tag("never")
                }
            case .step(.delete(let permanent)):
                Toggle("Delete for good", isOn: Binding(get: { permanent }, set: { set(.step(.delete(permanent: $0))) }))
            case let .step(.forward(to, comment, asAttachment, keep)):
                TextField(String(localized: "field.to", defaultValue: "To"), text: Binding(get: { to.joined(separator: ", ") }, set: { set(.step(.forward(to: Self.addresses($0), comment: comment, asAttachment: asAttachment, keepSentCopy: keep))) }))
                    .keyboardType(.emailAddress).textInputAutocapitalization(.never).autocorrectionDisabled()
            case let .step(.redirect(to, prefix, from)):
                TextField(String(localized: "field.to", defaultValue: "To"), text: Binding(get: { to.joined(separator: ", ") }, set: { set(.step(.redirect(to: Self.addresses($0), subjectPrefix: prefix, from: from))) }))
                    .keyboardType(.emailAddress).textInputAutocapitalization(.never).autocorrectionDisabled()
            case let .step(.reply(text, keep)):
                TextField("Reply", text: Binding(get: { text }, set: { set(.step(.reply(text: $0, keepSentCopy: keep))) }), axis: .vertical)
                    .lineLimit(2...6)
            case let .step(.webhook(url)):
                TextField("Web address", text: Binding(get: { url }, set: { set(.step(.webhook(url: $0))) }), prompt: Text("https://"))
                    .keyboardType(.URL).textInputAutocapitalization(.never).autocorrectionDisabled()
            case let .step(.notifyMessage(message, channels)):
                TextField("Notification text", text: Binding(get: { message ?? "" }, set: { set(.step(.notifyMessage(message: $0, alertChannels: channels))) }))
            default:
                if let h = item.value.type.hint { Text(h).font(.caption).foregroundStyle(.secondary) }
            }
            if d.skippedPeriodically(item.value) {
                Label("Doesn't run periodically: it runs only on new mail and when you run the rule on a selection.", systemImage: "clock.badge.xmark")
                    .font(.caption).foregroundStyle(.orange)
            }
            if let e = RuleDraft.error(errors, at: "then.\(item.key)") { Text(e).font(.footnote).foregroundStyle(.red) }
        }
    }

    /// The seven row colours, the picked one named below.
    private func colorSwatches(_ selected: Int, _ pick: @escaping (Int) -> Void) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            HStack(spacing: 0) {
                ForEach(0..<FlagColors.count, id: \.self) { c in
                    Button { pick(c) } label: {
                        RoundedRectangle(cornerRadius: 7)
                            .fill(Color(hex: FlagColors.hex(c)))
                            .frame(width: 30, height: 30)
                            .overlay {
                                if c == selected {
                                    Image(systemName: "checkmark").font(.footnote.weight(.bold))
                                        .foregroundStyle(c == 2 ? Color.black : Color.white)
                                }
                            }
                            .frame(maxWidth: 44, minHeight: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(FlagColors.name(c))
                    .accessibilityAddTraits(c == selected ? .isSelected : [])
                }
            }
            Text(FlagColors.name(selected)).font(.caption).foregroundStyle(.secondary)
        }
    }

    static func addresses(_ s: String) -> [String] {
        s.split(whereSeparator: { $0 == "," || $0 == ";" || $0 == " " }).map(String.init)
    }

    private func folderMenu(_ value: ID, _ set: @escaping (ID) -> Void) -> some View {
        Picker("Folder", selection: Binding(get: { value }, set: { set($0) })) {
            Text("Pick a folder").tag("")
            ForEach(store.folders.filter { $0.role == .custom || $0.role == .archive }) { f in
                Text(store.mailboxes.count > 1 ? "\(f.shownPath) (\(store.mailbox(f.mailboxId)?.email ?? ""))" : f.shownPath).tag(f.id)
            }
        }
    }

    // MARK: Editing and saving

    @ViewBuilder private func fieldError(_ key: String) -> some View {
        if let e = errors[key] { Text(e).font(.footnote).foregroundStyle(.red) }
    }

    private func bind<V>(_ kp: WritableKeyPath<RuleDraft, V>) -> Binding<V> {
        Binding(get: { d[keyPath: kp] }, set: { v in edit { $0[keyPath: kp] = v } })
    }

    private func edit(_ f: (inout RuleDraft) -> Void) {
        serverErrors = [:]
        problem = nil
        f(&d)
    }

    private func save() {
        tried = true
        guard d.problems.isEmpty else {
            problem = String(localized: "The rule wasn’t saved. Check the marked field.")
            return
        }
        saving = true
        Task {
            defer { saving = false }
            do {
                if let rule { _ = try await store.api.updateRule(rule.id, d.input) } else { _ = try await store.api.createRule(d.input) }
                NotificationCenter.default.post(name: .posternRulesChanged, object: nil)
                dismiss()
            } catch {
                if let fe = RuleDraft.parseFieldError(error) {
                    serverErrors = [d.fieldKey(forPath: fe.path): fe.message]
                    problem = String(localized: "The rule wasn’t saved. Check the marked field.")
                } else {
                    problem = String(localized: "The rule wasn’t saved: \(error.localizedDescription)")
                }
            }
        }
    }
}
