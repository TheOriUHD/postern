import AppKit
import PosternKit
import SwiftUI
import UniformTypeIdentifiers

// Rules depth on the Mac: Run on Folder, a mailbox's own server filters, importing rules from
// other mail apps ("Switching to Postern"), and out-of-office per mailbox.

/// Asks the provider for an extra permission on a Google / Outlook mailbox ("calendar",
/// "mailSettings") the way reconnecting does: the Hub's sign-in page opens in the browser.
@MainActor enum MailboxGrant {
    static func open(_ api: APIClient, mailboxId: ID, provider: String, email: String, grants: [String]) async throws {
        let r = try await api.mailboxGrant(mailboxId, provider: provider, email: email, grants: grants)
        guard let url = URL(string: r.authUrl), url.scheme == "https" || url.scheme == "http" else {
            throw SettingsMessage(String(localized: "The Hub sent an address that can't be opened."))
        }
        NSWorkspace.shared.open(url)
    }
}

// MARK: - Run on folder

struct RunOnFolderSheet: View {
    var rule: Rule
    var onDone: (String) -> Void

    @Environment(SettingsStore.self) private var store
    @Environment(AppSession.self) private var session
    @Environment(\.dismiss) private var dismiss
    @State private var folderId: ID = ""
    @State private var subfolders = false
    @State private var action = SettingsAction()

    private var folders: [(Folder, String)] {
        let all = session.store?.folders ?? []
        return all.filter { rule.mailboxIds.isEmpty || rule.mailboxIds.contains($0.mailboxId) }
            .filter { ![.drafts, .all, .starred, .important].contains($0.role) }
            .map { f in
                let mb = store.mailboxes.first { $0.id == f.mailboxId }?.email ?? ""
                return (f, store.mailboxes.count > 1 ? "\(f.shownPath) (\(mb))" : f.shownPath)
            }
            .sorted { $0.1.localizedStandardCompare($1.1) == .orderedAscending }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text("Run “\(rule.name)” on a folder").font(.headline)
            Text("The rule checks the mail already in the folder (the newest 10,000 messages) and does its steps where it matches. Steps that send mail, call a web address or delete for good don't run.")
                .foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
            Picker("Folder", selection: $folderId) {
                Text("Pick a folder").tag("")
                ForEach(folders, id: \.0.id) { f, label in Text(label).tag(f.id) }
            }
            Toggle("Include subfolders", isOn: $subfolders)
            if rule.mode == .test {
                Label("The rule is in Test: nothing is changed, the activity log shows what it would do.", systemImage: "flask").font(.callout).foregroundStyle(.secondary)
            }
            SettingsFieldError(message: action.error)
            HStack {
                Spacer()
                Button("Cancel", role: .cancel) { dismiss() }.keyboardShortcut(.cancelAction)
                Button("Run") {
                    action.run(fallback: String(localized: "The rule didn't run. Try again.")) {
                        let r = try await store.api.runRule(rule.id, .folder(folderId, includeSubfolders: subfolders))
                        onDone(RuleWords.runResult(r))
                        dismiss()
                    }
                }
                .keyboardShortcut(.defaultAction)
                .disabled(folderId.isEmpty || action.busy)
            }
        }
        .padding(20)
        .frame(width: 460)
    }
}

// MARK: - Server filters

/// "This mailbox also has N server filters (Gmail)" per mailbox, read-only.
struct ServerFiltersSection: View {
    @Environment(SettingsStore.self) private var store
    @State private var lists: [ID: ServerFilterList] = [:]
    @State private var open: Set<ID> = []
    @State private var action = SettingsAction()

    var body: some View {
        let shown = store.mailboxes.filter { lists[$0.id]?.isShown == true }
        Group {
            if !shown.isEmpty {
                Section {
                    ForEach(shown) { m in
                        if let l = lists[m.id] { row(m, l) }
                    }
                    SettingsFieldError(message: action.error)
                } header: {
                    Text("Server filters")
                } footer: {
                    Text("Your mail provider runs these before Postern sees the mail. Change them at the provider.").foregroundStyle(.secondary)
                }
            }
        }
        .task(id: store.mailboxes.map(\.id)) { await load() }
    }

    @ViewBuilder private func row(_ m: AccountsMailbox, _ l: ServerFilterList) -> some View {
        DisclosureGroup(isExpanded: Binding(get: { open.contains(m.id) }, set: { if $0 { open.insert(m.id) } else { open.remove(m.id) } })) {
            ForEach(l.filters) { f in
                HStack(alignment: .firstTextBaseline) {
                    Image(systemName: f.enabled ? "checkmark.circle.fill" : "circle").foregroundStyle(f.enabled ? Color.green : .secondary)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(f.name.isEmpty ? String(localized: "Unnamed filter") : f.name)
                        if !f.summary.isEmpty { Text(f.summary).font(.caption).foregroundStyle(.secondary) }
                    }
                }
                .opacity(f.enabled ? 1 : 0.6)
            }
            if let url = l.manageUrl.flatMap(URL.init(string:)) {
                Link(String(localized: "Manage at \(l.providerName)"), destination: url)
            }
        } label: {
            VStack(alignment: .leading, spacing: 2) {
                Text(m.email).fontWeight(.medium)
                if l.needsPermission {
                    HStack {
                        Text("Postern needs your permission to read them.").font(.caption).foregroundStyle(.secondary)
                        Button("Allow Postern to Read Them") {
                            action.run { try await MailboxGrant.open(store.api, mailboxId: m.id, provider: m.provider, email: m.email, grants: ["mailSettings"]) }
                        }
                        .buttonStyle(.link).font(.caption)
                    }
                } else if let e = l.error {
                    Text(e).font(.caption).foregroundStyle(.secondary)
                } else {
                    Text(l.filters.count == 1 ? String(localized: "This mailbox also has 1 server filter (\(l.providerName))")
                         : String(localized: "This mailbox also has \(l.filters.count) server filters (\(l.providerName))"))
                        .font(.caption).foregroundStyle(.secondary)
                }
            }
        }
    }

    private func load() async {
        for m in store.mailboxes {
            if let l = try? await store.api.serverFilters(mailboxId: m.id) { lists[m.id] = l }
        }
    }
}

// MARK: - Import ("Switching to Postern")

struct RuleImportPane: View {
    @Environment(SettingsStore.self) private var store
    @Environment(\.settingsNavigate) private var navigate
    @State private var file: (name: String, content: String)?
    @State private var mailboxId: ID = ""
    @State private var preview: RuleImportResult?
    @State private var signatures = true
    @State private var done: RuleImportResult?
    @State private var action = SettingsAction()

    var body: some View {
        Form {
            Section {
                SettingsExplainer("Bring your filters from Gmail, Thunderbird or a Sieve script, and your Thunderbird signatures. Imported rules start in Test mode, so you can check what they would do first.")
            }
            Section("Where to find the file") {
                LabeledContent("Gmail") { Text("Settings → Filters and Blocked Addresses → Export").foregroundStyle(.secondary) }
                LabeledContent("Thunderbird") { Text("Your profile folder → ImapMail/<server>/msgFilterRules.dat, and prefs.js for signatures").foregroundStyle(.secondary) }
                LabeledContent("Sieve") { Text("Your provider's filter page → Download or Export (.sieve, .siv, .txt)").foregroundStyle(.secondary) }
            }
            Section {
                LabeledContent("File") {
                    HStack {
                        Text(file?.name ?? String(localized: "None chosen")).foregroundStyle(file == nil ? .secondary : .primary)
                        Button("Choose File…", action: choose)
                    }
                }
                Picker("For mailbox", selection: $mailboxId) {
                    Text("Pick a mailbox").tag("")
                    ForEach(store.mailboxes) { m in Text(m.email).tag(m.id) }
                }
                SettingsFieldError(message: action.error)
                HStack {
                    Spacer()
                    Button("Preview") { run(dryRun: true) }.disabled(file == nil || action.busy)
                }
            }
            if let p = preview { previewSections(p) }
            if let d = done {
                Section {
                    Label(d.created == 1 ? String(localized: "Imported 1 rule.") : String(localized: "Imported \(d.created) rules."), systemImage: "checkmark.circle.fill")
                        .foregroundStyle(.green)
                    Text("Imported rules start in Test mode. Check Rule Activity, then switch them to Live.").foregroundStyle(.secondary)
                    Button("Open Rules") { navigate(.rules) }.buttonStyle(.link)
                }
            }
        }
        .formStyle(.grouped)
        .onAppear { if mailboxId.isEmpty, store.mailboxes.count == 1 { mailboxId = store.mailboxes[0].id } }
    }

    @ViewBuilder private func previewSections(_ p: RuleImportResult) -> some View {
        Section(p.rules.count == 1 ? String(localized: "1 rule") : String(localized: "\(p.rules.count) rules")) {
            if p.rules.isEmpty { Text("No rules in this file.").foregroundStyle(.secondary) }
            ForEach(Array(p.rules.enumerated()), id: \.offset) { _, r in
                VStack(alignment: .leading, spacing: 2) {
                    Text(r.name).fontWeight(.medium)
                    if !r.summary.isEmpty { Text(r.summary).font(.caption).foregroundStyle(.secondary) }
                }
            }
        }
        if !p.skipped.isEmpty {
            Section("Not imported") {
                ForEach(Array(p.skipped.enumerated()), id: \.offset) { _, s in
                    LabeledContent(s.name) { Text(s.reason).foregroundStyle(.secondary) }
                }
            }
        }
        if !p.warnings.isEmpty {
            Section("Good to know") {
                ForEach(Array(p.warnings.enumerated()), id: \.offset) { _, w in
                    LabeledContent(w.name) { Text(w.message).foregroundStyle(.secondary) }
                }
            }
        }
        if !p.signatures.isEmpty {
            Section("Signatures") {
                ForEach(p.signatures, id: \.email) { s in Text(s.email) }
                Toggle(p.signatures.count == 1 ? String(localized: "Also set 1 signature") : String(localized: "Also set \(p.signatures.count) signatures"), isOn: $signatures)
                Text("Only addresses that don't have a signature yet get one.").font(.caption).foregroundStyle(.secondary)
            }
        }
        if !p.rules.isEmpty || !p.signatures.isEmpty {
            Section {
                HStack {
                    Spacer()
                    Button(p.rules.count == 1 ? String(localized: "Import 1 Rule") : String(localized: "Import \(p.rules.count) Rules")) { run(dryRun: false) }
                        .buttonStyle(.borderedProminent)
                        .disabled(action.busy)
                }
            }
        }
    }

    private func choose() {
        let panel = NSOpenPanel()
        panel.allowsMultipleSelection = false
        panel.canChooseDirectories = false
        panel.allowedContentTypes = [.xml, .plainText, .data] + [UTType(filenameExtension: "sieve"), UTType(filenameExtension: "dat"), UTType(filenameExtension: "js")].compactMap { $0 }
        panel.message = String(localized: "Choose mailFilters.xml, a Sieve script, msgFilterRules.dat or prefs.js")
        guard panel.runModal() == .OK, let url = panel.url else { return }
        action.error = nil
        preview = nil
        done = nil
        do {
            let data = try Data(contentsOf: url)
            if data.count > RuleImportRequest.maxBytes { action.error = String(localized: "The file is too big: 2 MB at most"); return }
            guard let text = String(data: data, encoding: .utf8) ?? String(data: data, encoding: .isoLatin1) else {
                action.error = String(localized: "This file can't be read as text.")
                return
            }
            file = (url.lastPathComponent, text)
        } catch {
            action.error = SettingsErrorText.describe(error)
        }
    }

    private func run(dryRun: Bool) {
        guard let file else { return }
        action.run(fallback: String(localized: "The file wasn't imported. Try again.")) {
            let r = try await store.api.importRules(RuleImportRequest(content: file.content, filename: file.name, mailboxId: mailboxId.isEmpty ? nil : mailboxId,
                                                                       dryRun: dryRun, signatures: !dryRun && signatures))
            if dryRun { preview = r; done = nil } else { done = r; preview = nil; store.rulesChanged() }
        }
    }
}

// MARK: - Out of office

/// Settings → Out of Office: each mailbox's automatic reply.
struct OutOfOfficePane: View {
    @Environment(SettingsStore.self) private var store
    @State private var picked: ID?

    var body: some View {
        Form {
            Section {
                SettingsExplainer("An automatic reply while you're away. It runs at your mail provider where it can, so it answers even when Postern is closed.")
            }
            Section("Mailboxes") {
                Picker("Mailbox", selection: Binding(get: { picked ?? store.mailboxes.first?.id ?? "" }, set: { picked = $0 })) {
                    ForEach(store.mailboxes) { m in Text(m.email).tag(m.id) }
                }
            }
            if let id = picked ?? store.mailboxes.first?.id, let m = store.mailboxes.first(where: { $0.id == id }) {
                OutOfOfficeEditor(mailbox: m).id(m.id)
            }
        }
        .formStyle(.grouped)
    }
}

struct OutOfOfficeEditor: View {
    var mailbox: AccountsMailbox

    @Environment(SettingsStore.self) private var store
    @State private var loaded: SettingsLoad<OutOfOffice> = .loading
    @State private var input = OutOfOfficeInput(enabled: false)
    @State private var useStart = false
    @State private var useEnd = false
    @State private var action = SettingsAction()
    @State private var saved = false

    var body: some View {
        switch loaded {
        case .loading: Section { SettingsPaneLoading() }.task { await load() }
        case .failed(let m): Section { SettingsLoadFailed(message: m) { await load() } }
        case .loaded(let o):
            Section {
                if o.needsPermission {
                    Label("Postern needs your permission to change this mailbox's settings at \(mailbox.providerLabel).", systemImage: "lock")
                    Button("Allow Postern to Change Mailbox Settings") {
                        action.run { try await MailboxGrant.open(store.api, mailboxId: mailbox.id, provider: mailbox.provider, email: mailbox.email, grants: ["mailSettings"]) }
                    }
                }
                if let e = o.error { Label(e, systemImage: "info.circle").foregroundStyle(.secondary) }
                Toggle("Automatic reply", isOn: $input.enabled)
                Toggle("Start at", isOn: $useStart)
                if useStart {
                    DatePicker("Start", selection: Binding(get: { input.start ?? .now }, set: { input.start = $0 })).labelsHidden()
                }
                Toggle("End at", isOn: $useEnd)
                if useEnd {
                    DatePicker("End", selection: Binding(get: { input.end ?? .now.addingTimeInterval(7 * 86_400) }, set: { input.end = $0 })).labelsHidden()
                }
                if o.hasSubject { TextField("Subject", text: $input.subject, prompt: Text("Out of office")) }
                LabeledContent("Message") {
                    TextEditor(text: $input.message).frame(minHeight: 90).font(.body)
                }
                if o.hasExternalMessage {
                    LabeledContent("Message for people outside my organisation") {
                        TextEditor(text: Binding(get: { input.externalMessage ?? "" }, set: { input.externalMessage = $0 })).frame(minHeight: 70).font(.body)
                    }
                }
                if let label = o.contactsOnlyLabel {
                    Toggle(label, isOn: Binding(get: { input.contactsOnly ?? false }, set: { input.contactsOnly = $0 }))
                }
                SettingsFieldError(message: action.error)
                HStack {
                    if saved { Label("Saved", systemImage: "checkmark.circle.fill").foregroundStyle(.green) }
                    Spacer()
                    Button("Save") { save() }.buttonStyle(.borderedProminent).disabled(action.busy)
                }
            } header: {
                HStack {
                    Text(mailbox.email)
                    if o.active { SettingsChip(text: String(localized: "On"), tint: .green) }
                }
            } footer: {
                Text(o.runsAt).foregroundStyle(.secondary)
            }
        }
    }

    private func apply(_ o: OutOfOffice) {
        input = o.input
        useStart = o.start != nil
        useEnd = o.end != nil
    }

    private func load() async {
        do {
            let o = try await store.api.outOfOffice(mailboxId: mailbox.id)
            apply(o)
            loaded = .loaded(o)
        } catch {
            loaded = .failed(SettingsErrorText.describe(error))
        }
    }

    private func save() {
        var body = input
        if !useStart { body.start = nil } else if body.start == nil { body.start = .now }
        if !useEnd { body.end = nil } else if body.end == nil { body.end = .now.addingTimeInterval(7 * 86_400) }
        if let p = body.problem { action.error = p; return }
        saved = false
        action.run(fallback: String(localized: "The automatic reply wasn't saved. Try again.")) {
            let o = try await store.api.updateOutOfOffice(mailboxId: mailbox.id, body)
            apply(o)
            loaded = .loaded(o)
            saved = !o.needsPermission
            NotificationCenter.default.post(name: .posternOutOfOfficeChanged, object: nil)
        }
    }
}

extension Notification.Name {
    /// Out-of-office changed in Settings: the mail window's banner looks again.
    static let posternOutOfOfficeChanged = Notification.Name("PosternOutOfOfficeChanged")
}
