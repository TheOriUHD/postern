import PosternKit
import SwiftUI
import UniformTypeIdentifiers

extension EnvironmentValues {
    /// Switches the Settings window to another pane (links like "Open the sending queue").
    @Entry var settingsNavigate: (SettingsPane) -> Void = { _ in }
}

/// "Your Hub doesn't have this yet" for parts an older Hub answers 501 to.
private struct SettingsNotAvailable: View {
    var what: String
    var body: some View {
        ContentUnavailableView("Not available on this Hub yet", systemImage: "clock.badge.questionmark",
                               description: Text("Your Hub doesn't have \(what) yet. It comes with a Hub update. Everything else works as usual."))
    }
}

@MainActor private func mailboxEmail(_ store: SettingsStore, _ id: ID) -> String {
    store.mailboxes.first { $0.id == id }?.email ?? String(localized: "a removed mailbox")
}

private func emlName(_ subject: String, _ id: ID) -> String {
    let base = subject.replacingOccurrences(of: #"[\\/:*?"<>|\n\r\t]+"#, with: " ", options: .regularExpression)
        .trimmingCharacters(in: .whitespaces)
    return "\(String(base.prefix(80)).ifEmpty(id)).eml"
}

private let emlType = UTType(filenameExtension: "eml") ?? .data

// MARK: - Rules list

/// The rules, top to bottom; alerts that need you; limits and storage (web RuleSettings).
struct RulesPane: View {
    @Environment(SettingsStore.self) private var store
    @Environment(\.openWindow) private var openWindow
    @Environment(\.settingsNavigate) private var navigate
    @State private var rules: SettingsLoad<[Rule]> = .loading
    @State private var alerts: [RulesAlert] = []
    @State private var deleting: Rule?
    @State private var action = SettingsAction()
    @State private var settings: SettingsLoad<RuleSettings> = .loading
    @State private var limits: RuleSettings?
    @State private var limitsAction = SettingsAction()
    @State private var limitsSaved = false
    @State private var running: Rule?
    @State private var runNote: String?

    var body: some View {
        Form {
            Section {
                SettingsExplainer("Sort new mail automatically, in all your mailboxes. Rules run on your Hub, from top to bottom.")
                SettingsFieldError(message: action.error)
                if let runNote {
                    HStack {
                        Label(runNote, systemImage: "checkmark.circle.fill").foregroundStyle(.green)
                        Spacer()
                        Button("Open Rule Activity") { navigate(.ruleActivity) }.buttonStyle(.link)
                    }
                }
            }
            let open = alerts.filter { $0.dismissedAt == nil }
            if !open.isEmpty {
                Section("Needs your attention") {
                    ForEach(open) { a in
                        HStack(alignment: .firstTextBaseline) {
                            Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(.orange)
                            VStack(alignment: .leading, spacing: 2) {
                                Text(a.message)
                                HStack(spacing: 8) {
                                    Text(SettingsDate.relative(a.createdAt)).foregroundStyle(.secondary)
                                    if a.kind == "queue_needs_attention" || a.outboundId != nil {
                                        Button("Open the Sending Queue") { navigate(.queue) }.buttonStyle(.link)
                                    }
                                    if a.kind == "mailbox_needs_signin" {
                                        Button("Open Mailboxes") { navigate(.mailboxes) }.buttonStyle(.link)
                                    }
                                }
                                .font(.caption)
                            }
                            Spacer()
                            Button("Dismiss") { dismissAlert(a) }
                        }
                    }
                }
            }
            Section("Rules") {
                switch rules {
                case .loading: SettingsPaneLoading()
                case .failed(let m): SettingsLoadFailed(message: m) { await load() }
                case .loaded(let list):
                    if list.isEmpty { Text("No rules yet. A rule can tag, archive or move mail as it arrives.").foregroundStyle(.secondary) }
                    ForEach(Array(list.enumerated()), id: \.element.id) { i, r in
                        row(r, i, list)
                    }
                }
            }
            ServerFiltersSection()
            Section {
                Button("Switching to Postern: Import Rules…") { navigate(.importRules) }.buttonStyle(.link)
            } footer: {
                Text("Bring your filters from Gmail, Thunderbird or a Sieve script.").foregroundStyle(.secondary)
            }
            limitsSection
        }
        .formStyle(.grouped)
        .settingsPaneBar {
            Menu {
                Button("New Rule…") { openWindow(id: SettingsWindowID.rule, value: RuleWindowTarget(ruleId: nil)) }
                Button("New Quick Step…") { openWindow(id: SettingsWindowID.rule, value: RuleWindowTarget(ruleId: nil, quickStep: true)) }
                Divider()
                Button("Import Rules…") { navigate(.importRules) }
            } label: { Label("New Rule…", systemImage: "plus") } primaryAction: {
                openWindow(id: SettingsWindowID.rule, value: RuleWindowTarget(ruleId: nil))
            }
            .fixedSize()
            .help("New rule")
        }
        .sheet(item: $running) { r in RunOnFolderSheet(rule: r) { runNote = $0 } }
        .task(id: store.rulesRevision) { await load() }
        .confirmationDialog("Delete the rule “\(deleting?.name ?? "")”?", isPresented: Binding(get: { deleting != nil }, set: { if !$0 { deleting = nil } }), presenting: deleting) { r in
            Button("Delete Rule", role: .destructive) {
                action.run(fallback: String(localized: "The rule wasn't deleted. Try again.")) {
                    try await store.api.deleteRule(r.id)
                    await load()
                }
            }
        } message: { _ in
            Text("New mail is no longer sorted by it. Mail it already sorted stays where it is.")
        }
    }

    private func row(_ r: Rule, _ i: Int, _ list: [Rule]) -> some View {
        HStack(spacing: 10) {
            Toggle("Use the rule \(r.name)", isOn: Binding(get: { r.enabled }, set: { v in
                setLocal(r.id) { $0.enabled = v }
                action.run(fallback: String(localized: "That wasn't saved. Try again.")) {
                    do { _ = try await store.api.patchRule(r.id, enabled: v) } catch { setLocal(r.id) { $0.enabled = !v }; throw error }
                }
            }))
            .toggleStyle(.switch)
            .labelsHidden()
            .controlSize(.small)
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 6) {
                    Text(r.name).fontWeight(.medium)
                    if r.trigger != .newMail {
                        SettingsChip(text: RuleWords.triggerLabel(r), tint: r.trigger == .manual ? .orange : .secondary)
                    }
                    if r.mode == .test { SettingsChip(text: String(localized: "Test"), tint: .brand) }
                }
                Text(subtitle(r)).font(.caption).foregroundStyle(.secondary).lineLimit(2)
            }
            .opacity(r.enabled ? 1 : 0.55)
            Spacer()
            ControlGroup {
                Button { move(i, -1, list) } label: { Image(systemName: "arrow.up") }.disabled(i == 0).help("Move up")
                Button { move(i, 1, list) } label: { Image(systemName: "arrow.down") }.disabled(i == list.count - 1).help("Move down")
            }
            .controlGroupStyle(.navigation)
            .fixedSize()
            Button("Edit…") { openWindow(id: SettingsWindowID.rule, value: RuleWindowTarget(ruleId: r.id)) }
            Menu {
                Button("Run on Folder…") { running = r }
            } label: { Image(systemName: "ellipsis.circle") }
                .menuStyle(.borderlessButton).menuIndicator(.hidden).fixedSize()
                .help("More")
            Button(role: .destructive) { deleting = r } label: { Image(systemName: "trash") }
                .buttonStyle(.borderless).help("Delete this rule")
        }
        .contentShape(Rectangle())
        .onTapGesture(count: 2) { openWindow(id: SettingsWindowID.rule, value: RuleWindowTarget(ruleId: r.id)) }
    }

    private func subtitle(_ r: Rule) -> String {
        var s = RuleWords.matchText(r)
        if r.matchCount > 0 { s += (s.isEmpty ? "" : " · ") + (r.matchCount == 1 ? String(localized: "1 match") : "\(r.matchCount) matches") }
        if let at = r.lastMatchedAt { s += String(localized: " · last \(SettingsDate.relative(at))") }
        return s
    }

    @ViewBuilder private var limitsSection: some View {
        switch settings {
        case .loading:
            Section("Limits and storage") { SettingsPaneLoading() }
        case .failed(let m):
            Section("Limits and storage") { SettingsFieldError(message: m) }
        case .loaded(let saved):
            let s = limits ?? saved
            Section {
                numberRow(String(localized: "Per rule, each day"), nil, s.limits.perRulePerDay, String(localized: "messages")) { v in edit(saved) { $0.limits.perRulePerDay = v } }
                numberRow(String(localized: "Per mailbox, each day"), nil, s.limits.perMailboxPerDay, String(localized: "messages")) { v in edit(saved) { $0.limits.perMailboxPerDay = v } }
                numberRow(String(localized: "Pause sending after"), String(localized: "More than this many in one minute pauses a mailbox's rule mail."), s.limits.breakerPerMinute, String(localized: "a minute")) { v in edit(saved) { $0.limits.breakerPerMinute = v } }
                numberRow(String(localized: "Pause for"), nil, s.limits.breakerPauseMinutes, String(localized: "minutes")) { v in edit(saved) { $0.limits.breakerPauseMinutes = v } }
                numberRow(String(localized: "Keep removed mail for"), String(localized: "Copies of redirected mail and mail deleted for good. Captured mail stays until you delete it."), s.custodyRetentionDays, String(localized: "days")) { v in edit(saved) { $0.custodyRetentionDays = v } }
                numberRow(String(localized: "Keep the activity log for"), nil, s.activityRetentionDays, String(localized: "days")) { v in edit(saved) { $0.activityRetentionDays = v } }
                Picker("Time zone for “Time received”", selection: Binding(get: { s.timeZone }, set: { z in edit(saved) { $0.timeZone = z } })) {
                    Text("Your time zone (from your apps)").tag("")
                    let zones = TimeZone.knownTimeZoneIdentifiers.sorted()
                    ForEach(zones.contains(s.timeZone) || s.timeZone.isEmpty ? zones : [s.timeZone] + zones, id: \.self) { z in
                        Text(z.replacingOccurrences(of: "_", with: " ")).tag(z)
                    }
                }
                if limits != nil || limitsSaved || limitsAction.error != nil {
                    HStack {
                        if let l = limits, !l.isValid {
                            Text("Use whole numbers of 1 or more.").foregroundStyle(.red).font(.callout)
                        } else if let e = limitsAction.error {
                            Text(e).foregroundStyle(.red).font(.callout)
                        } else if limitsSaved && limits == nil {
                            Label("Saved", systemImage: "checkmark.circle.fill").foregroundStyle(.green).font(.callout)
                        }
                        Spacer()
                        if limits != nil {
                            Button("Cancel") { limits = nil; limitsAction.error = nil }
                            Button("Save") { saveLimits() }.buttonStyle(.borderedProminent).disabled(limitsAction.busy || !(limits?.isValid ?? false))
                        }
                    }
                }
            } header: {
                Text("Limits and storage")
            } footer: {
                Text("Rules that send mail stop at these limits. The mail waits in the sending queue, and you get an alert.").foregroundStyle(.secondary)
            }
        }
    }

    private func numberRow(_ label: String, _ hint: String?, _ value: Int, _ unit: String, _ set: @escaping @Sendable @MainActor (Int) -> Void) -> some View {
        LabeledContent {
            HStack(spacing: 6) {
                TextField(label, value: Binding(get: { value }, set: set), format: .number.grouping(.never))
                    .labelsHidden()
                    .multilineTextAlignment(.trailing)
                    .frame(width: 70)
                Text(unit).foregroundStyle(.secondary).frame(width: 70, alignment: .leading)
            }
        } label: {
            Text(label)
            if let hint { Text(hint) }
        }
    }

    private func edit(_ saved: RuleSettings, _ f: (inout RuleSettings) -> Void) {
        var next = limits ?? saved
        f(&next)
        limits = next == saved ? nil : next
        limitsSaved = false
    }

    private func saveLimits() {
        guard let l = limits, l.isValid else { return }
        limitsAction.run(fallback: String(localized: "That wasn't saved. Try again.")) {
            do {
                settings = .loaded(try await store.api.updateRuleSettings(l))
                limits = nil
                limitsSaved = true
            } catch {
                if let fe = RuleDraft.parseFieldError(error) { throw SettingsMessage(fe.message) }
                throw error
            }
        }
    }

    private func setLocal(_ id: ID, _ f: (inout Rule) -> Void) {
        guard case .loaded(var list) = rules, let i = list.firstIndex(where: { $0.id == id }) else { return }
        f(&list[i])
        rules = .loaded(list)
    }

    private func move(_ i: Int, _ by: Int, _ list: [Rule]) {
        let j = i + by
        guard list.indices.contains(j) else { return }
        let a = list[i], b = list[j]
        var next = list
        next.swapAt(i, j)
        let (orderA, orderB) = a.sortOrder == b.sortOrder ? (b.sortOrder + by, a.sortOrder) : (b.sortOrder, a.sortOrder)
        next[j].sortOrder = orderA
        next[i].sortOrder = orderB
        rules = .loaded(next)
        action.run(fallback: String(localized: "The order wasn't changed. Try again.")) {
            do {
                _ = try await store.api.patchRule(a.id, sortOrder: orderA)
                _ = try await store.api.patchRule(b.id, sortOrder: orderB)
            } catch {
                await load()
                throw error
            }
        }
    }

    private func dismissAlert(_ a: RulesAlert) {
        alerts = alerts.map { var x = $0; if x.id == a.id { x.dismissedAt = .now }; return x }
        action.run {
            do { try await store.api.dismissAlert(a.id) } catch { await load(); throw error }
        }
    }

    private func load() async {
        do { rules = .loaded(try await store.api.rules().sorted { $0.sortOrder < $1.sortOrder }) } catch { rules = .failed(SettingsErrorText.describe(error)) }
        alerts = (try? await store.api.alerts()) ?? []
        if limits == nil {
            do { settings = .loaded(try await store.api.ruleSettings()) } catch { settings = .failed(SettingsErrorText.describe(error)) }
        }
    }
}

/// An error that is already a sentence for the person.
struct SettingsMessage: LocalizedError {
    var text: String
    init(_ text: String) { self.text = text }
    var errorDescription: String? { text }
}

// MARK: - Activity

/// What rules did to new mail, newest first, with Undo (web RuleActivitySettings). Also the
/// Activity tab of a rule's window (`ruleId` set).
struct RuleActivityPane: View {
    var ruleId: ID?
    @Environment(AppSession.self) private var session
    @Environment(SettingsStore.self) private var store
    @State private var items: SettingsLoad<[RuleActivity]> = .loading
    @State private var next: String?
    @State private var loadingMore = false
    @State private var rules: [Rule] = []
    @State private var pickedRule: ID = ""
    @State private var outcomes: Set<RuleActivityOutcome> = []
    @State private var note: String?
    @State private var undoing: ID?
    @State private var notBuilt = false

    private var filterKey: String { "\(pickedRule)|\(outcomes.map(\.rawValue).sorted().joined(separator: ","))" }

    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: 10) {
                if ruleId == nil {
                    Picker("Rule", selection: $pickedRule) {
                        Text("All rules").tag("")
                        ForEach(rules) { r in Text(r.name).tag(r.id) }
                    }
                    .labelsHidden()
                    .fixedSize()
                }
                ForEach(RuleActivityOutcome.allCases, id: \.self) { o in
                    Toggle(o.label, isOn: Binding(get: { outcomes.contains(o) }, set: { on in if on { outcomes.insert(o) } else { outcomes.remove(o) } }))
                        .toggleStyle(.button)
                        .controlSize(.small)
                }
                Spacer()
                if let note { Text(note).font(.callout).foregroundStyle(.secondary).lineLimit(1) }
            }
            .padding(.horizontal, 20)
            .padding(.vertical, 10)
            Divider()
            content
        }
        .task { if ruleId == nil { rules = ((try? await store.api.rules()) ?? []).sorted { $0.sortOrder < $1.sortOrder } } }
        .task(id: filterKey) { await load() }
    }

    @ViewBuilder private var content: some View {
        if notBuilt {
            SettingsNotAvailable(what: String(localized: "the activity log"))
        } else {
            switch items {
            case .loading: SettingsPaneLoading().frame(maxHeight: .infinity)
            case .failed(let m): SettingsLoadFailed(message: m) { await load() }
            case .loaded(let list):
                if list.isEmpty {
                    ContentUnavailableView(outcomes.isEmpty && pickedRule.isEmpty ? "Nothing yet" : "Nothing matches these filters",
                                           systemImage: "clock.arrow.circlepath",
                                           description: Text(outcomes.isEmpty && pickedRule.isEmpty ? "When a rule acts on new mail, it shows up here. Rules in Test show what they would have done." : ""))
                                           .frame(maxHeight: .infinity)
                } else {
                    List {
                        ForEach(list) { a in activityRow(a) }
                        if next != nil {
                            HStack { Spacer(); Button(loadingMore ? "Loading…" : "Show Older") { Task { await more() } }.disabled(loadingMore); Spacer() }
                        }
                    }
                    .listStyle(.inset(alternatesRowBackgrounds: true))
                }
            }
        }
    }

    private func activityRow(_ a: RuleActivity) -> some View {
        HStack(alignment: .top, spacing: 10) {
            Image(systemName: icon(a.outcome)).foregroundStyle(tone(a.outcome)).frame(width: 18)
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 6) {
                    Text(RuleWords.activitySummary(a.summary) { id in session.store?.tag(id)?.name }).fontWeight(.medium).strikethrough(a.undoneAt != nil)
                    SettingsChip(text: a.outcome.label, tint: tone(a.outcome))
                    if a.mode == .test && a.outcome != .simulated { SettingsChip(text: String(localized: "Test")) }
                }
                Text("\(a.subject.isEmpty ? String(localized: "(no subject)") : a.subject) · from \(a.from) · \(a.ruleName)")
                    .font(.caption).foregroundStyle(.secondary).lineLimit(1)
                if let d = a.detail, !d.isEmpty { Text(RuleWords.activityDetail(d)).font(.caption).foregroundStyle(a.outcome == .failed ? .red : .secondary) }
                if let u = a.undoneAt { Text("Undone \(SettingsDate.relative(u))").font(.caption).foregroundStyle(.secondary) }
            }
            Spacer()
            VStack(alignment: .trailing, spacing: 4) {
                Text(a.createdAt.map { MailDate.short($0) } ?? "").font(.caption).foregroundStyle(.secondary).monospacedDigit()
                    .help(SettingsDate.short(a.createdAt))
                if a.undoable && a.undoneAt == nil {
                    Button { undo(a) } label: { Label("Undo", systemImage: "arrow.uturn.backward") }
                        .controlSize(.small)
                        .disabled(undoing == a.id)
                }
            }
        }
        .padding(.vertical, 3)
    }

    private func icon(_ o: RuleActivityOutcome) -> String {
        switch o {
        case .done: "checkmark.circle.fill"
        case .simulated: "flask.fill"
        case .skipped: "forward.circle"
        case .failed: "xmark.octagon.fill"
        }
    }

    private func tone(_ o: RuleActivityOutcome) -> Color {
        switch o {
        case .done: .green
        case .simulated: .brand
        case .skipped: .secondary
        case .failed: .red
        }
    }

    private func load() async {
        notBuilt = false
        do {
            let page = try await store.api.ruleActivity(ruleId: ruleId ?? (pickedRule.isEmpty ? nil : pickedRule), outcomes: Array(outcomes))
            items = .loaded(page.items)
            next = page.nextCursor
        } catch {
            if RuleWords.isNotImplemented(error) { notBuilt = true } else { items = .failed(SettingsErrorText.describe(error)) }
        }
    }

    private func more() async {
        guard let cursor = next, case .loaded(let list) = items else { return }
        loadingMore = true
        defer { loadingMore = false }
        do {
            let page = try await store.api.ruleActivity(ruleId: ruleId ?? (pickedRule.isEmpty ? nil : pickedRule), outcomes: Array(outcomes), cursor: cursor)
            items = .loaded(list + page.items.filter { n in !list.contains { $0.id == n.id } })
            next = page.nextCursor
        } catch {
            note = String(localized: "Couldn't load more. \(SettingsErrorText.describe(error))")
        }
    }

    private func undo(_ a: RuleActivity) {
        undoing = a.id
        Task {
            defer { undoing = nil }
            do {
                let n = try await store.api.undoRuleActivity(a.id)
                replace(n)
                note = String(localized: "Undone: \(RuleWords.activitySummary(a.summary))")
            } catch {
                let f = RuleWords.undoFailure(error)
                if f.final { var x = a; x.undoable = false; replace(x) }
                note = f.text
            }
        }
    }

    private func replace(_ a: RuleActivity) {
        guard case .loaded(var list) = items, let i = list.firstIndex(where: { $0.id == a.id }) else { return }
        list[i] = a
        items = .loaded(list)
    }
}

// MARK: - Captured mail

/// Mail rules took out of a mailbox and kept on the Hub (web CapturedSettings).
struct CapturedMailPane: View {
    @Environment(SettingsStore.self) private var store
    @State private var kind: RuleCustodyKind?
    @State private var items: SettingsLoad<[RuleCustodyItem]> = .loading
    @State private var next: String?
    @State private var open: RuleCustodyItem?
    @State private var notBuilt = false
    @State private var loadingMore = false

    var body: some View {
        VStack(spacing: 0) {
            if !notBuilt {
                HStack {
                    Picker("Show", selection: $kind) {
                        Text("All").tag(RuleCustodyKind?.none)
                        Text("Captured").tag(RuleCustodyKind?.some(.capture))
                        Text("Redirected").tag(RuleCustodyKind?.some(.redirectSource))
                        Text("Deleted for good").tag(RuleCustodyKind?.some(.deleted))
                    }
                    .pickerStyle(.segmented)
                    .labelsHidden()
                    .fixedSize()
                    Spacer()
                }
                .padding(.horizontal, 20).padding(.vertical, 10)
                Divider()
            }
            if notBuilt {
                SettingsNotAvailable(what: String(localized: "captured mail"))
            } else {
                switch items {
                case .loading: SettingsPaneLoading().frame(maxHeight: .infinity)
                case .failed(let m): SettingsLoadFailed(message: m) { await load() }
                case .loaded(let list):
                    if list.isEmpty {
                        ContentUnavailableView(kind == nil ? "Nothing here" : "Nothing of this kind", systemImage: "archivebox",
                                               description: Text(kind == nil ? "A rule with “Capture” keeps mail here instead of in the mailbox. Mail your rules took out of a mailbox is kept on your Hub: read it, download it, or put it back." : ""))
                                               .frame(maxHeight: .infinity)
                    } else {
                        List {
                            ForEach(list) { c in
                                Button { open = c } label: { row(c) }.buttonStyle(.plain)
                            }
                            if next != nil {
                                HStack { Spacer(); Button(loadingMore ? "Loading…" : "Show Older") { Task { await more() } }.disabled(loadingMore); Spacer() }
                            }
                        }
                        .listStyle(.inset(alternatesRowBackgrounds: true))
                    }
                }
            }
        }
        .task(id: kind) { await load() }
        .sheet(item: $open) { c in
            CapturedReader(item: c, onRestored: { replace($0) }, onDeleted: { id in
                if case .loaded(let l) = items { items = .loaded(l.filter { $0.id != id }) }
            })
        }
    }

    private func row(_ c: RuleCustodyItem) -> some View {
        HStack(alignment: .top) {
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 6) {
                    Text(c.subject.isEmpty ? String(localized: "(no subject)") : c.subject).fontWeight(.medium).lineLimit(1)
                    if c.kind != .capture { SettingsChip(text: c.kind.label) }
                    if c.restoredAt != nil { SettingsChip(text: String(localized: "Put back"), tint: .green) }
                }
                Text("\(c.from.name?.isEmpty == false ? c.from.name! : c.from.email) · \(mailboxEmail(store, c.mailboxId))\(c.ruleName.map { " · \($0)" } ?? "")")
                    .font(.caption).foregroundStyle(.secondary).lineLimit(1)
                Text(c.expiresAt.map { String(localized: "Kept until \(SettingsDate.short($0))") } ?? String(localized: "Kept until you delete it")).font(.caption).foregroundStyle(.tertiary)
            }
            Spacer()
            Text(c.createdAt.map { MailDate.short($0) } ?? "").font(.caption).foregroundStyle(.secondary)
        }
        .padding(.vertical, 3)
        .contentShape(Rectangle())
    }

    private func replace(_ c: RuleCustodyItem) {
        guard case .loaded(var list) = items, let i = list.firstIndex(where: { $0.id == c.id }) else { return }
        list[i] = c
        items = .loaded(list)
    }

    private func load() async {
        notBuilt = false
        do {
            let page = try await store.api.capturedMail(kind: kind)
            items = .loaded(page.items)
            next = page.nextCursor
        } catch {
            if RuleWords.isNotImplemented(error) { notBuilt = true } else { items = .failed(SettingsErrorText.describe(error)) }
        }
    }

    private func more() async {
        guard let cursor = next, case .loaded(let list) = items else { return }
        loadingMore = true
        defer { loadingMore = false }
        if let page = try? await store.api.capturedMail(kind: kind, cursor: cursor) {
            items = .loaded(list + page.items)
            next = page.nextCursor
        }
    }
}

private struct CapturedReader: View {
    var item: RuleCustodyItem
    var onRestored: (RuleCustodyItem) -> Void
    var onDeleted: (ID) -> Void
    @Environment(SettingsStore.self) private var store
    @Environment(\.dismiss) private var dismiss
    @State private var detail: SettingsLoad<RuleCustodyDetail> = .loading
    @State private var action = SettingsAction()
    @State private var confirmDelete = false

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(item.subject.isEmpty ? String(localized: "(no subject)") : item.subject).font(.title3.weight(.semibold))
            Text("\(item.kind.label) by \(item.ruleName ?? String(localized: "a rule"))").foregroundStyle(.secondary)
            switch detail {
            case .loading: SettingsPaneLoading()
            case .failed(let m): SettingsErrorBanner(message: m)
            case .loaded(let d):
                Grid(alignment: .leadingFirstTextBaseline, horizontalSpacing: 10, verticalSpacing: 4) {
                    GridRow { Text("From").foregroundStyle(.secondary); Text(addr(d.item.from)) }
                    if !d.to.isEmpty { GridRow { Text(String(localized: "field.to", defaultValue: "To")).foregroundStyle(.secondary); Text(d.to.map(addr).joined(separator: ", ")) } }
                    if !d.cc.isEmpty { GridRow { Text("Cc").foregroundStyle(.secondary); Text(d.cc.map(addr).joined(separator: ", ")) } }
                    if let r = d.item.receivedAt { GridRow { Text("Received").foregroundStyle(.secondary); Text(SettingsDate.short(r)) } }
                    GridRow { Text("Mailbox").foregroundStyle(.secondary); Text(mailboxEmail(store, d.item.mailboxId)) }
                }
                .font(.callout)
                .textSelection(.enabled)
                if !d.attachments.isEmpty {
                    HStack { ForEach(d.attachments, id: \.self) { a in Label(a.filename, systemImage: "paperclip").font(.caption) } }
                }
                ScrollView {
                    Text(d.text.isEmpty ? String(localized: "This message has no plain text. Download the .eml file to see all of it.") : d.text)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .textSelection(.enabled)
                        .padding(10)
                }
                .background(.quaternary.opacity(0.3), in: RoundedRectangle(cornerRadius: 8))
            }
            SettingsFieldError(message: action.error)
            HStack {
                Button("Delete…", role: .destructive) { confirmDelete = true }
                Spacer()
                Button { downloadEML() } label: { Label("Download .eml", systemImage: "arrow.down.doc") }
                Button(item.restoredAt != nil ? "Already Put Back" : "Restore to Mailbox") {
                    action.run(fallback: String(localized: "It wasn't put back.")) {
                        let r = try await store.api.restoreCaptured(item.id)
                        onRestored(r)
                        dismiss()
                    }
                }
                .buttonStyle(.borderedProminent)
                .disabled(item.restoredAt != nil || action.busy)
                Button("Close") { dismiss() }.keyboardShortcut(.cancelAction)
            }
        }
        .padding(20)
        .frame(width: 600, height: 520)
        .task {
            do { detail = .loaded(try await store.api.capturedDetail(item.id)) } catch { detail = .failed(SettingsErrorText.describe(error)) }
        }
        .confirmationDialog("Delete this message for good?", isPresented: $confirmDelete) {
            Button("Delete", role: .destructive) {
                action.run {
                    try await store.api.deleteCaptured(item.id)
                    onDeleted(item.id)
                    dismiss()
                }
            }
        } message: {
            Text("Your Hub's copy is removed. This can't be undone.")
        }
    }

    private func addr(_ a: Address) -> String { a.name?.isEmpty == false ? "\(a.name!) <\(a.email)>" : a.email }

    private func downloadEML() {
        action.run(fallback: String(localized: "The download didn't work.")) {
            let data = try await store.api.capturedEML(item.id)
            try SettingsFiles.save(data, suggestedName: emlName(item.subject, item.id), type: emlType)
        }
    }
}

// MARK: - Sending queue

/// Mail rules send, where each message is, and what to do when it can't go (web QueueSettings).
struct SendingQueuePane: View {
    @Environment(SettingsStore.self) private var store
    @Environment(\.settingsNavigate) private var navigate
    enum Filter: String, Hashable { case attention, open, all }
    @State private var filter: Filter = .all
    @State private var picked = false
    @State private var items: SettingsLoad<[RuleOutboundItem]> = .loading
    @State private var next: String?
    @State private var attention = 0
    @State private var notBuilt = false
    @State private var changing: RuleOutboundItem?
    @State private var restoring: RuleOutboundItem?
    @State private var action = SettingsAction()
    @State private var note: String?

    var body: some View {
        VStack(spacing: 0) {
            if !notBuilt {
                HStack {
                    Picker("Show", selection: Binding(get: { filter }, set: { filter = $0; picked = true })) {
                        Text(attention > 0 ? "Needs You \(attention)" : "Needs You").tag(Filter.attention)
                        Text("Not Sent Yet").tag(Filter.open)
                        Text("All").tag(Filter.all)
                    }
                    .pickerStyle(.segmented)
                    .labelsHidden()
                    .fixedSize()
                    Spacer()
                    if let note { Text(note).font(.callout).foregroundStyle(.secondary) }
                    if let e = action.error { Text(e).font(.callout).foregroundStyle(.red) }
                }
                .padding(.horizontal, 20).padding(.vertical, 10)
                Divider()
            }
            if notBuilt {
                SettingsNotAvailable(what: String(localized: "the sending queue"))
            } else {
                switch items {
                case .loading: SettingsPaneLoading().frame(maxHeight: .infinity)
                case .failed(let m): SettingsLoadFailed(message: m) { await load() }
                case .loaded(let list):
                    if list.isEmpty {
                        ContentUnavailableView(filter == .attention ? "Nothing needs you" : filter == .open ? "Everything was sent" : "Nothing yet",
                                               systemImage: "paperplane",
                                               description: Text(filter == .attention ? "Rule mail is on its way." : filter == .open ? "" : "When a rule redirects, forwards or replies, the message shows up here. Nothing here is lost: a message that can't be sent waits for you."))
                                               .frame(maxHeight: .infinity)
                    } else {
                        List {
                            ForEach(list) { o in row(o) }
                            if next != nil {
                                HStack { Spacer(); Button("Show Older") { Task { await more() } }; Spacer() }
                            }
                        }
                        .listStyle(.inset(alternatesRowBackgrounds: true))
                    }
                }
            }
        }
        .task(id: filter) { await load() }
        .sheet(item: $changing) { o in RecipientsSheet(item: o) { replace($0); note = String(localized: "Recipient changed. It is sent again shortly.") } }
        .confirmationDialog(restoring?.kind == "copy" ? "Cancel this copy?" : "Restore to mailbox?", isPresented: Binding(get: { restoring != nil }, set: { if !$0 { restoring = nil } }), presenting: restoring) { o in
            Button(o.kind == "copy" ? "Cancel Copy" : "Restore") {
                action.run {
                    replace(try await store.api.restoreQueueItem(o.id))
                    note = o.kind == "copy" ? String(localized: "Cancelled.") : String(localized: "Put back in \(mailboxEmail(store, o.mailboxId)).")
                }
            }
        } message: { o in
            Text(o.kind == "copy" ? "The message is not copied. It stays where it is."
                 : o.isSending ? "The message goes back into \(mailboxEmail(store, o.mailboxId)) and is not sent." : "The message goes back into \(mailboxEmail(store, o.mailboxId)).")
        }
    }

    private func row(_ o: RuleOutboundItem) -> some View {
        let stageIdx = RuleOutboundStage.shown.firstIndex(of: o.stage) ?? -1
        return VStack(alignment: .leading, spacing: 5) {
            HStack(spacing: 6) {
                Text(o.subject.isEmpty ? String(localized: "(no subject)") : o.subject).fontWeight(.medium).lineLimit(1)
                SettingsChip(text: o.status.label, tint: o.status == .needsAttention ? .red : o.status == .sent ? .green : o.status == .paused || o.status == .waiting ? .brand : .secondary)
                Spacer()
                Text(o.createdAt.map { MailDate.short($0) } ?? "").font(.caption).foregroundStyle(.secondary)
            }
            Text("\(o.kindLabel)\(o.to.isEmpty ? "" : String(localized: " to \(o.to.joined(separator: ", "))")) · \(mailboxEmail(store, o.mailboxId))\(o.ruleName.map { " · \($0)" } ?? "")")
                .font(.caption).foregroundStyle(.secondary)
            HStack(spacing: 4) {
                ForEach(Array(RuleOutboundStage.shown.enumerated()), id: \.offset) { i, s in
                    HStack(spacing: 3) {
                        Image(systemName: i < stageIdx ? "checkmark.circle.fill" : i == stageIdx ? "circle.inset.filled" : "circle")
                            .foregroundStyle(i <= stageIdx ? Color.brand : .secondary)
                        Text(s.label).foregroundStyle(i == stageIdx ? .primary : .secondary)
                    }
                    if i < RuleOutboundStage.shown.count - 1 { Image(systemName: "chevron.right").foregroundStyle(.tertiary).font(.caption2) }
                }
            }
            .font(.caption)
            .accessibilityElement(children: .ignore)
            .accessibilityLabel("Progress: \(o.stage.label)")
            if o.isOpen, o.errorClass != nil || o.error != nil {
                // For an unconfirmed send the Hub's sentence says the same as ours.
                Text([o.errorLabel, o.error != o.errorLabel && o.errorClass != "unconfirmed" ? o.error : nil].compactMap { $0 }.joined(separator: " "))
                    .font(.caption).foregroundStyle(o.status == .needsAttention ? .red : .secondary)
            }
            if o.isOpen, o.errorClass == "auth" {
                Button("Sign in to \(mailboxEmail(store, o.mailboxId)) again") { navigate(.mailboxes) }.buttonStyle(.link).font(.caption)
            }
            if let b = o.bounce { Text("Bounced \(SettingsDate.relative(b.at)): \(b.reason)").font(.caption).foregroundStyle(.red) }
            Text((o.attempts == 1 ? String(localized: "1 try") : "\(o.attempts) tries") + (o.nextAttemptAt != nil && o.isOpen && o.status != .needsAttention ? String(localized: " · next try \(SettingsDate.relative(o.nextAttemptAt))") : ""))
                .font(.caption).foregroundStyle(.tertiary)
            HStack {
                if o.isOpen {
                    Button { retry(o) } label: { Label("Retry", systemImage: "arrow.clockwise") }.disabled(o.status == .sending || action.busy)
                    if o.canChangeRecipients { Button("Change Recipient…") { changing = o }.disabled(o.status == .sending) }
                    Button(o.kind == "copy" ? "Cancel Copy…" : "Restore to Mailbox…") { restoring = o }.disabled(o.status == .sending)
                }
                Button { download(o) } label: { Label("Download .eml", systemImage: "arrow.down.doc") }.buttonStyle(.borderless)
            }
            .controlSize(.small)
        }
        .padding(.vertical, 4)
    }

    private func retry(_ o: RuleOutboundItem) {
        action.run(fallback: String(localized: "It wasn't retried.")) {
            replace(try await store.api.retryQueueItem(o.id))
            note = String(localized: "Trying again shortly.")
        }
    }

    private func download(_ o: RuleOutboundItem) {
        action.run(fallback: String(localized: "The download didn't work.")) {
            let data = try await store.api.queueEML(o.id)
            try SettingsFiles.save(data, suggestedName: emlName(o.subject, o.id), type: emlType)
        }
    }

    private func replace(_ o: RuleOutboundItem) {
        guard case .loaded(var list) = items, let i = list.firstIndex(where: { $0.id == o.id }) else { return }
        list[i] = o
        items = .loaded(list)
    }

    private var statuses: [RuleOutboundStatus] {
        switch filter {
        case .attention: [.needsAttention]
        case .open: [.waiting, .sending, .paused, .needsAttention]
        case .all: []
        }
    }

    private func load() async {
        notBuilt = false
        do {
            let page = try await store.api.ruleQueue(status: statuses)
            attention = page.attention ?? attention
            // Start on "Needs you" when something does, as the web does.
            if !picked, filter == .all, attention > 0 { picked = true; filter = .attention; return }
            items = .loaded(page.items)
            next = page.nextCursor
        } catch {
            if RuleWords.isNotImplemented(error) { notBuilt = true } else { items = .failed(SettingsErrorText.describe(error)) }
        }
    }

    private func more() async {
        guard let cursor = next, case .loaded(let list) = items else { return }
        if let page = try? await store.api.ruleQueue(status: statuses, cursor: cursor) {
            items = .loaded(list + page.items)
            next = page.nextCursor
        }
    }
}

private struct RecipientsSheet: View {
    var item: RuleOutboundItem
    var onSaved: (RuleOutboundItem) -> Void
    @Environment(SettingsStore.self) private var store
    @Environment(\.dismiss) private var dismiss
    @State private var text = ""
    @State private var error: String?
    @State private var busy = false

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("Change recipient").font(.headline)
            Text("The message is sent to the new address. The rule itself stays as it is.").foregroundStyle(.secondary)
            TextField("Send to", text: $text).onSubmit(submit).onChange(of: text) { error = nil }
            if let error { SettingsFieldError(message: error) } else { Text("Separate several addresses with commas.").font(.caption).foregroundStyle(.secondary) }
            HStack {
                Spacer()
                Button("Cancel", role: .cancel) { dismiss() }.keyboardShortcut(.cancelAction)
                Button("Send to This Address", action: submit).keyboardShortcut(.defaultAction).disabled(busy)
            }
        }
        .padding(20)
        .frame(width: 420)
        .onAppear { text = item.to.joined(separator: ", ") }
    }

    private func submit() {
        let to = text.split(whereSeparator: { $0 == "," || $0 == ";" || $0.isWhitespace }).map(String.init)
        if to.isEmpty { error = String(localized: "Add at least one address."); return }
        if let bad = to.first(where: { !SettingsEmail.isValid($0) }) { error = String(localized: "“\(bad)” isn't an email address."); return }
        busy = true
        Task {
            defer { busy = false }
            do {
                onSaved(try await store.api.changeQueueRecipients(item.id, to: to))
                dismiss()
            } catch {
                self.error = RuleDraft.parseFieldError(error)?.message ?? SettingsErrorText.describe(error)
            }
        }
    }
}
