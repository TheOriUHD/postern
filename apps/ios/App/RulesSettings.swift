import PosternKit
import SwiftUI
import UniformTypeIdentifiers

// Settings → Rules on iPhone and iPad: the rules (name, when they run, on/off, matches), an
// editor for the common kinds (others are shown and kept as they are), Run on Folder, the
// mailboxes' own server filters, and importing rules from other mail apps.

/// Asks the provider for an extra permission on a Google / Outlook mailbox ("calendar",
/// "mailSettings") the same way signing in again does: the Hub's sign-in page in the browser.
@MainActor enum MailboxGrant {
    static func open(_ api: APIClient, mailboxId: ID, provider: String, email: String, grants: [String], openURL: OpenURLAction) async throws {
        let r = try await api.mailboxGrant(mailboxId, provider: provider, email: email, grants: grants)
        guard let url = URL(string: r.authUrl), url.scheme == "https" || url.scheme == "http" else {
            throw RulesProblem(String(localized: "The Hub sent an address that can’t be opened."))
        }
        openURL(url)
    }
}

struct RulesProblem: LocalizedError {
    let text: String
    init(_ text: String) { self.text = text }
    var errorDescription: String? { text }
}

// MARK: - List

struct RulesSettingsList: View {
    let model: SettingsModel
    @State private var rules: [Rule]?
    @State private var problem: String?
    @State private var running: Rule?
    @State private var editing: RuleEditTarget?
    @Environment(Toasts.self) private var toasts

    struct RuleEditTarget: Identifiable {
        let id = UUID()
        var rule: Rule?
        var quickStep = false
    }

    var body: some View {
        List {
            Section {
                if let rules {
                    if rules.isEmpty { Text("No rules yet. A rule can tag, archive or move mail as it arrives.").foregroundStyle(.secondary) }
                    ForEach(rules) { r in row(r) }
                        .onDelete { idx in delete(idx.map { rules[$0] }) }
                } else if let problem {
                    Text(problem).foregroundStyle(.secondary)
                    Button("Try Again") { Task { await load() } }
                } else {
                    ProgressView()
                }
            } footer: {
                Text("Rules run on your Hub, from top to bottom, even when all your devices are off.")
            }
            ServerFiltersSection(model: model)
            Section {
                NavigationLink { RuleImportScreen(model: model) } label: { Label("Switching to Postern", systemImage: "square.and.arrow.down") }
            } footer: {
                Text("Bring your filters from Gmail, Thunderbird or a Sieve script.")
            }
        }
        .navigationTitle("Rules")
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Menu("Add", systemImage: "plus") {
                    Button("New Rule", systemImage: "line.3.horizontal.decrease.circle") { editing = RuleEditTarget() }
                    Button("New Quick Step", systemImage: "bolt") { editing = RuleEditTarget(quickStep: true) }
                }
            }
        }
        .task { await load() }
        .refreshable { await load() }
        .sheet(item: $running) { r in
            NavigationStack { RunOnFolderScreen(store: model.store, rule: r) { toasts.show($0) } }
        }
        .sheet(item: $editing, onDismiss: { Task { await load() } }) { t in
            NavigationStack { RuleEditorScreen(model: model, rule: t.rule, quickStep: t.quickStep) }
        }
    }

    private func row(_ r: Rule) -> some View {
        HStack(spacing: 12) {
            Button { editing = RuleEditTarget(rule: r) } label: {
                VStack(alignment: .leading, spacing: 3) {
                    HStack(spacing: 6) {
                        if r.trigger == .manual { Image(systemName: QuickSteps.symbol(r)).foregroundStyle(.orange) }
                        Text(r.name).fontWeight(.medium).foregroundStyle(.primary)
                    }
                    HStack(spacing: 6) {
                        Text(RuleWords.triggerLabel(r))
                            .font(.caption2.weight(.semibold))
                            .padding(.horizontal, 6).padding(.vertical, 1)
                            .background(Color.secondary.opacity(0.15), in: Capsule())
                        if r.mode == .test {
                            Text("Test").font(.caption2.weight(.semibold)).foregroundStyle(.tint)
                                .padding(.horizontal, 6).padding(.vertical, 1)
                                .background(Color.accentColor.opacity(0.15), in: Capsule())
                        }
                        if r.matchCount > 0 {
                            Text(r.matchCount == 1 ? String(localized: "1 match") : String(localized: "\(r.matchCount) matches"))
                                .font(.caption).foregroundStyle(.secondary)
                        }
                    }
                    let what = RuleWords.matchText(r)
                    if !what.isEmpty { Text(what).font(.caption).foregroundStyle(.secondary).lineLimit(2) }
                }
                .opacity(r.enabled ? 1 : 0.55)
                .frame(maxWidth: .infinity, alignment: .leading)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            Toggle("Use the rule \(r.name)", isOn: Binding(get: { r.enabled }, set: { setEnabled(r, $0) }))
                .labelsHidden()
        }
        .swipeActions(edge: .leading) {
            Button("Run on Folder…", systemImage: "play") { running = r }.tint(.orange)
        }
        .contextMenu {
            Button("Edit", systemImage: "pencil") { editing = RuleEditTarget(rule: r) }
            Button("Run on Folder…", systemImage: "play") { running = r }
            Button("Delete", systemImage: "trash", role: .destructive) { delete([r]) }
        }
    }

    private func setEnabled(_ r: Rule, _ on: Bool) {
        guard var list = rules, let i = list.firstIndex(where: { $0.id == r.id }) else { return }
        list[i].enabled = on
        rules = list
        Task {
            do { _ = try await model.store.api.patchRule(r.id, enabled: on) } catch {
                await load()
                toasts.show(String(localized: "That couldn’t be saved: \(error.localizedDescription)"))
            }
        }
    }

    private func delete(_ list: [Rule]) {
        rules?.removeAll { r in list.contains { $0.id == r.id } }
        Task {
            for r in list {
                do { try await model.store.api.deleteRule(r.id) } catch {
                    toasts.show(String(localized: "The rule wasn’t deleted: \(error.localizedDescription)"))
                }
            }
            await load()
            NotificationCenter.default.post(name: .posternRulesChanged, object: nil)
        }
    }

    private func load() async {
        do {
            rules = try await model.store.api.rules()
            problem = nil
        } catch {
            if rules == nil { problem = error.localizedDescription }
        }
    }
}

// MARK: - Run on folder

struct RunOnFolderScreen: View {
    let store: MailStore
    let rule: Rule
    let onDone: (String) -> Void
    @State private var folderId: ID = ""
    @State private var subfolders = false
    @State private var busy = false
    @State private var problem: String?
    @Environment(\.dismiss) private var dismiss

    private var folders: [Folder] {
        store.folders.filter { (rule.mailboxIds.isEmpty || rule.mailboxIds.contains($0.mailboxId)) && ![.drafts, .all, .starred, .important].contains($0.role) }
            .sorted { $0.path.localizedStandardCompare($1.path) == .orderedAscending }
    }

    var body: some View {
        Form {
            Section {
                Picker("Folder", selection: $folderId) {
                    Text("Pick a folder").tag("")
                    ForEach(folders) { f in
                        Text(store.mailboxes.count > 1 ? "\(f.shownPath) (\(store.mailbox(f.mailboxId)?.email ?? ""))" : f.shownPath).tag(f.id)
                    }
                }
                Toggle("Include subfolders", isOn: $subfolders)
            } footer: {
                Text("The rule checks the mail already in the folder (the newest 10,000 messages) and does its steps where it matches. Steps that send mail, call a web address or delete for good don’t run.")
            }
            if rule.mode == .test {
                Section { Label("The rule is in Test: nothing is changed, the activity log shows what it would do.", systemImage: "flask") }
            }
            if let problem { Section { Text(problem).foregroundStyle(.red) } }
        }
        .navigationTitle(String(localized: "Run “\(rule.name)”"))
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } }
            ToolbarItem(placement: .confirmationAction) {
                if busy { ProgressView() } else {
                    Button("Run") { run() }.disabled(folderId.isEmpty)
                }
            }
        }
    }

    private func run() {
        busy = true
        problem = nil
        Task {
            defer { busy = false }
            do {
                let r = try await store.api.runRule(rule.id, .folder(folderId, includeSubfolders: subfolders))
                onDone(RuleWords.runResult(r))
                dismiss()
            } catch {
                problem = String(localized: "The rule didn’t run: \(error.localizedDescription)")
            }
        }
    }
}

// MARK: - Server filters

struct ServerFiltersSection: View {
    let model: SettingsModel
    @State private var lists: [ID: ServerFilterList] = [:]
    @Environment(\.openURL) private var openURL
    @Environment(Toasts.self) private var toasts

    var body: some View {
        let shown = model.mailboxes.filter { lists[$0.id]?.isShown == true }
        Group {
            if !shown.isEmpty {
                Section {
                    ForEach(shown) { m in
                        if let l = lists[m.id] {
                            DisclosureGroup {
                                ForEach(l.filters) { f in
                                    VStack(alignment: .leading, spacing: 2) {
                                        Label(f.name.isEmpty ? String(localized: "Unnamed filter") : f.name,
                                              systemImage: f.enabled ? "checkmark.circle.fill" : "circle")
                                        if !f.summary.isEmpty { Text(f.summary).font(.caption).foregroundStyle(.secondary) }
                                    }
                                    .opacity(f.enabled ? 1 : 0.6)
                                }
                                if let url = l.manageUrl.flatMap(URL.init(string:)) {
                                    Link(String(localized: "Manage at \(l.providerName)"), destination: url)
                                }
                            } label: {
                                VStack(alignment: .leading, spacing: 2) {
                                    Text(m.email)
                                    if l.needsPermission {
                                        Button("Allow Postern to Read Them") { grant(m) }.font(.caption)
                                    } else if let e = l.error {
                                        Text(e).font(.caption).foregroundStyle(Ink.quiet)
                                    } else {
                                        Text(l.filters.count == 1 ? String(localized: "This mailbox also has 1 server filter (\(l.providerName))")
                                             : String(localized: "This mailbox also has \(l.filters.count) server filters (\(l.providerName))"))
                                            .font(.caption).foregroundStyle(Ink.quiet)
                                    }
                                }
                            }
                        }
                    }
                } header: {
                    Text("Server filters")
                } footer: {
                    Text("Your mail provider runs these before Postern sees the mail. Change them at the provider.")
                }
            }
        }
        .task(id: model.mailboxes.map(\.id)) {
            for m in model.mailboxes {
                if let l = try? await model.store.api.serverFilters(mailboxId: m.id) { lists[m.id] = l }
            }
        }
    }

    private func grant(_ m: AccountsMailbox) {
        Task {
            do { try await MailboxGrant.open(model.store.api, mailboxId: m.id, provider: m.provider, email: m.email, grants: ["mailSettings"], openURL: openURL) } catch {
                toasts.show(error.localizedDescription)
            }
        }
    }
}

// MARK: - Import

struct RuleImportScreen: View {
    let model: SettingsModel
    @State private var file: (name: String, content: String)?
    @State private var mailboxId: ID = ""
    @State private var picking = false
    @State private var preview: RuleImportResult?
    @State private var done: RuleImportResult?
    @State private var signatures = true
    @State private var busy = false
    @State private var problem: String?

    var body: some View {
        Form {
            Section {
                Text("Bring your filters from Gmail, Thunderbird or a Sieve script, and your Thunderbird signatures. Imported rules start in Test mode, so you can check what they would do first.")
                    .foregroundStyle(.secondary)
            }
            Section("Where to find the file") {
                LabeledContent("Gmail", value: String(localized: "Settings → Filters and Blocked Addresses → Export"))
                LabeledContent("Thunderbird", value: String(localized: "Your profile folder → ImapMail/<server>/msgFilterRules.dat, and prefs.js for signatures"))
                LabeledContent("Sieve", value: String(localized: "Your provider's filter page → Download or Export (.sieve, .siv, .txt)"))
            }
            Section {
                Button(file?.name ?? String(localized: "Choose File…"), systemImage: "doc") { picking = true }
                ChoiceRow("For mailbox", selection: $mailboxId) {
                    Text("Pick a mailbox").tag("")
                    ForEach(model.mailboxes) { m in Text(m.email).tag(m.id) }
                }
                Button("Preview") { run(dryRun: true) }.disabled(file == nil || busy)
            }
            if let problem { Section { Text(problem).foregroundStyle(.red) } }
            if let p = preview {
                Section(p.rules.count == 1 ? String(localized: "1 rule") : String(localized: "\(p.rules.count) rules")) {
                    if p.rules.isEmpty { Text("No rules in this file.").foregroundStyle(.secondary) }
                    ForEach(Array(p.rules.enumerated()), id: \.offset) { _, r in
                        VStack(alignment: .leading, spacing: 2) {
                            Text(r.name)
                            if !r.summary.isEmpty { Text(r.summary).font(.caption).foregroundStyle(.secondary) }
                        }
                    }
                }
                if !p.skipped.isEmpty {
                    Section("Not imported") {
                        ForEach(Array(p.skipped.enumerated()), id: \.offset) { _, s in
                            VStack(alignment: .leading) { Text(s.name); Text(s.reason).font(.caption).foregroundStyle(.secondary) }
                        }
                    }
                }
                if !p.warnings.isEmpty {
                    Section("Good to know") {
                        ForEach(Array(p.warnings.enumerated()), id: \.offset) { _, w in
                            VStack(alignment: .leading) { Text(w.name); Text(w.message).font(.caption).foregroundStyle(.secondary) }
                        }
                    }
                }
                if !p.signatures.isEmpty {
                    Section {
                        ForEach(p.signatures, id: \.email) { Text($0.email) }
                        Toggle(p.signatures.count == 1 ? String(localized: "Also set 1 signature") : String(localized: "Also set \(p.signatures.count) signatures"), isOn: $signatures)
                    } header: { Text("Signatures") } footer: { Text("Only addresses that don't have a signature yet get one.") }
                }
                if !p.rules.isEmpty || !p.signatures.isEmpty {
                    Section {
                        Button(p.rules.count == 1 ? String(localized: "Import 1 Rule") : String(localized: "Import \(p.rules.count) Rules")) { run(dryRun: false) }
                            .disabled(busy)
                    }
                }
            }
            if let d = done {
                Section {
                    Label(d.created == 1 ? String(localized: "Imported 1 rule.") : String(localized: "Imported \(d.created) rules."), systemImage: "checkmark.circle.fill")
                        .foregroundStyle(.green)
                    Text("Imported rules start in Test mode. Check Rule Activity, then switch them to Live.").foregroundStyle(.secondary)
                }
            }
        }
        .navigationTitle("Switching to Postern")
        .fileImporter(isPresented: $picking, allowedContentTypes: [.xml, .plainText, .data, .item]) { result in pick(result) }
        .onAppear { if mailboxId.isEmpty, model.mailboxes.count == 1 { mailboxId = model.mailboxes[0].id } }
    }

    private func pick(_ result: Result<URL, Error>) {
        problem = nil
        preview = nil
        done = nil
        do {
            let url = try result.get()
            let scoped = url.startAccessingSecurityScopedResource()
            defer { if scoped { url.stopAccessingSecurityScopedResource() } }
            let data = try Data(contentsOf: url)
            if data.count > RuleImportRequest.maxBytes { problem = String(localized: "The file is too big: 2 MB at most"); return }
            guard let text = String(data: data, encoding: .utf8) ?? String(data: data, encoding: .isoLatin1) else {
                problem = String(localized: "This file can't be read as text.")
                return
            }
            file = (url.lastPathComponent, text)
        } catch {
            problem = error.localizedDescription
        }
    }

    private func run(dryRun: Bool) {
        guard let file else { return }
        busy = true
        problem = nil
        Task {
            defer { busy = false }
            do {
                let r = try await model.store.api.importRules(RuleImportRequest(content: file.content, filename: file.name, mailboxId: mailboxId.isEmpty ? nil : mailboxId,
                                                                                 dryRun: dryRun, signatures: !dryRun && signatures))
                if dryRun { preview = r } else {
                    done = r
                    preview = nil
                    NotificationCenter.default.post(name: .posternRulesChanged, object: nil)
                }
            } catch {
                problem = error.localizedDescription
            }
        }
    }
}
