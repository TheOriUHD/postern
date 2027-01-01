import PosternKit
import SwiftUI
import UniformTypeIdentifiers

// MARK: - Identities & signatures

/// The addresses mail is sent from, each with a name, reply-to and signature (web IdentitySettings).
struct IdentitiesPane: View {
    @Environment(SettingsStore.self) private var store
    @State private var identities: SettingsLoad<[SettingsIdentity]> = .loading
    @State private var addingTo: ID?
    @State private var newEmail = ""
    @State private var newName = ""
    @State private var action = SettingsAction()
    @State private var deleting: SettingsIdentity?
    @State private var finding: AccountsMailbox?

    var body: some View {
        Form {
            Section {
                if store.hub?.has(MailCapability.signatureLibrary) == true {
                    SettingsExplainer("The addresses you send from, each with its own name. A reply starts from the address the message was sent to.")
                } else {
                    SettingsExplainer("The addresses you send from, each with its own name and signature. A reply starts from the address the message was sent to.")
                }
                SettingsFieldError(message: action.error)
            }
            switch identities {
            case .loading: SettingsPaneLoading()
            case .failed(let m): SettingsLoadFailed(message: m) { await load() }
            case .loaded(let list):
                if store.mailboxes.isEmpty {
                    Section { Text("Add a mailbox first. Its address appears here.").foregroundStyle(.secondary) }
                }
                ForEach(store.mailboxes) { mb in
                    let mine = list.filter { $0.mailboxId == mb.id }.sorted { ($0.isDefault ? 0 : 1, $0.sortOrder) < ($1.isDefault ? 0 : 1, $1.sortOrder) }
                    Section {
                        ForEach(mine) { i in
                            IdentityEditor(identity: i, mailbox: mb, canDelete: mine.count > 1, onChange: { await load() }, onDelete: { deleting = i })
                        }
                        if addingTo == mb.id {
                            HStack {
                                TextField("Address", text: $newEmail, prompt: Text("alias@example.com")).labelsHidden()
                                TextField("Name", text: $newName, prompt: Text("Name (optional)")).labelsHidden()
                                Button("Cancel") { addingTo = nil }
                                Button("Add") { add(mb) }.buttonStyle(.borderedProminent)
                                    .disabled(newEmail.trimmingCharacters(in: .whitespaces).isEmpty || action.busy)
                            }
                        } else {
                            HStack(spacing: 16) {
                                Button { newEmail = ""; newName = ""; addingTo = mb.id } label: { Label("Add an Address", systemImage: "plus") }
                                    .buttonStyle(.borderless)
                                if store.hub?.has(MailCapability.aliasDiscovery) == true {
                                    Button { finding = mb } label: { Label("Find Addresses…", systemImage: "magnifyingglass") }
                                        .buttonStyle(.borderless)
                                        .accessibilityIdentifier("identities.findAddresses")
                                }
                            }
                        }
                    } header: {
                        HStack(spacing: 6) {
                            SettingsColorDot(hex: mb.color)
                            Text(mb.email)
                        }
                    }
                }
            }
        }
        .formStyle(.grouped)
        .task { await load() }
        .sheet(item: $finding) { mb in FindAddressesSheet(mailbox: mb) { await load() } }
        .confirmationDialog("Delete \(deleting?.email ?? "")?", isPresented: Binding(get: { deleting != nil }, set: { if !$0 { deleting = nil } }), presenting: deleting) { i in
            Button("Delete Address", role: .destructive) {
                action.run(fallback: String(localized: "The address wasn't deleted. Try again.")) {
                    try await store.api.deleteIdentity(i.id)
                    await load()
                }
            }
        } message: { _ in
            Text(store.hub?.has(MailCapability.signatureLibrary) == true
                 ? String(localized: "You can no longer send from this address. Your signatures stay, and so does mail you already sent.")
                 : String(localized: "You can no longer send from this address, and its signature is deleted. Mail you already sent stays."))
        }
    }

    private func load() async {
        do { identities = .loaded(try await store.api.identities()) } catch { identities = .failed(SettingsErrorText.describe(error)) }
    }

    private func add(_ mb: AccountsMailbox) {
        let e = newEmail.trimmingCharacters(in: .whitespaces)
        guard SettingsEmail.isValid(e) else {
            action.error = String(localized: "Enter a full email address, for example name@example.com.")
            return
        }
        action.run(fallback: String(localized: "The address wasn't added. Try again.")) {
            _ = try await store.api.createIdentity(mailboxId: mb.id, email: e, name: newName.trimmingCharacters(in: .whitespaces))
            addingTo = nil
            await load()
        }
    }
}

private struct IdentityEditor: View {
    var identity: SettingsIdentity
    var mailbox: AccountsMailbox
    var canDelete: Bool
    var onChange: () async -> Void
    var onDelete: () -> Void
    @Environment(SettingsStore.self) private var store
    @State private var action = SettingsAction()

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 6) {
                Text(identity.email).font(.headline)
                if identity.isDefault { SettingsChip(text: String(localized: "Default"), tint: .brand) }
                Spacer()
                if !identity.isDefault {
                    Button("Make Default") {
                        action.run { _ = try await store.api.updateIdentity(identity.id, isDefault: true); await onChange() }
                    }
                    .controlSize(.small)
                }
                if canDelete {
                    Button(role: .destructive, action: onDelete) { Image(systemName: "trash") }
                        .buttonStyle(.borderless)
                        .help("Delete this address")
                }
            }
            SettingsSavedField(title: "Name", value: identity.name, prompt: String(localized: "Your name")) { v in
                _ = try await store.api.updateIdentity(identity.id, name: v)
                await onChange()
            }
            SettingsSavedField(title: "Reply-to", value: identity.replyTo ?? "", prompt: String(localized: "Optional. Replies go to this address instead."),
                       validate: { v in v.isEmpty || SettingsEmail.isValid(v) ? nil : String(localized: "Enter a full email address, or leave it empty.") }) { v in
                _ = try await store.api.updateIdentity(identity.id, replyTo: v)
                await onChange()
            }
            if delegates {
                Picker("Send", selection: Binding(get: { identity.delegation ?? "sendAs" }, set: { v in
                    action.run(fallback: String(localized: "That wasn't saved. Try again.")) {
                        _ = try await store.api.setIdentityDelegation(identity.id, v)
                        await onChange()
                    }
                })) {
                    Text("Send as").tag("sendAs")
                    Text("Send on behalf of").tag("onBehalf")
                }
                .pickerStyle(.segmented)
                .fixedSize()
                .help("Send as: the mail shows only this address. On behalf of: it shows that you sent it for this address.")
            }
            if store.hub?.has(MailCapability.signatureLibrary) == true {
                AddressSignaturePickers(identity: identity, onChange: onChange)
            } else {
                SignaturesEditor(identity: identity, onChange: onChange)
            }
        }
        .padding(.vertical, 6)
    }

    /// Someone else's address (a shared mailbox, or a Microsoft address that isn't the
    /// mailbox's own): sent as it, or on its behalf.
    private var delegates: Bool {
        guard store.hub?.has(MailCapability.sharedMailboxes) == true else { return identity.delegation != nil }
        return mailbox.sharedVia != nil || (mailbox.provider == "microsoft" && identity.email.caseInsensitiveCompare(mailbox.email) != .orderedSame)
            || identity.delegation != nil
    }
}

/// An address's signatures (Mail's Signatures pane): a list to add, rename and remove, the
/// editor for the one picked, which one goes under new mail and which under replies and
/// forwards, and whether it goes above or below the quoted text.
private struct SignaturesEditor: View {
    var identity: SettingsIdentity
    var onChange: () async -> Void
    @Environment(SettingsStore.self) private var store
    @State private var set = SignatureSet(signatures: [], newId: "", replyId: "", placement: .above)
    @State private var picked: String?
    @State private var editor: SignatureEditorModel?
    @State private var action = SettingsAction()
    @State private var savedNote = false
    @State private var dirty = false

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text("Signatures").font(.callout).foregroundStyle(.secondary)
            HStack(alignment: .top, spacing: 10) {
                VStack(spacing: 0) {
                    List(selection: Binding(get: { picked }, set: { pick($0) })) {
                        ForEach(set.signatures) { sig in
                            Text(sig.name.isEmpty ? String(localized: "Signature") : sig.name)
                                .lineLimit(1)
                                .tag(sig.id)
                        }
                    }
                    .listStyle(.bordered)
                    .frame(width: 150, height: 150)
                    HStack(spacing: 0) {
                        Button { add() } label: { Image(systemName: "plus").frame(width: 22, height: 18) }
                            .help("Add a signature")
                            .disabled(set.signatures.count >= 20)
                        Button { removePicked() } label: { Image(systemName: "minus").frame(width: 22, height: 18) }
                            .help("Delete this signature")
                            .disabled(picked == nil)
                        Spacer()
                    }
                    .buttonStyle(.borderless)
                    .padding(.top, 2)
                }
                VStack(alignment: .leading, spacing: 6) {
                    if let id = picked, let i = set.signatures.firstIndex(where: { $0.id == id }), let editor {
                        TextField("Name", text: Binding(get: { set.signatures[i].name }, set: { set.signatures[i].name = $0; dirty = true }),
                                  prompt: Text("Signature name"))
                            .labelsHidden()
                        SignatureEditorView(model: editor, minHeight: 110)
                        if let e = editor.error { SettingsFieldError(message: e) }
                    } else {
                        Text("No signatures yet. Add one with +.")
                            .foregroundStyle(.secondary)
                            .frame(maxWidth: .infinity, minHeight: 150)
                    }
                }
            }
            Picker("For new messages", selection: Binding(get: { set.newId }, set: { set.newId = $0; dirty = true })) {
                Text("None").tag("")
                ForEach(set.signatures) { s in Text(s.name).tag(s.id) }
            }
            Picker("For replies and forwards", selection: Binding(get: { set.replyId }, set: { set.replyId = $0; dirty = true })) {
                Text("None").tag("")
                ForEach(set.signatures) { s in Text(s.name).tag(s.id) }
            }
            Picker("In replies, put the signature", selection: Binding(get: { set.placement }, set: { set.placement = $0; dirty = true })) {
                Text("Above the quoted text").tag(SignaturePlacement.above)
                Text("Below the quoted text").tag(SignaturePlacement.below)
            }
            HStack {
                SettingsFieldError(message: action.error)
                if savedNote { Label("Signatures saved", systemImage: "checkmark.circle.fill").font(.callout).foregroundStyle(.green) }
                Spacer()
                Button("Revert") { reset(identity.signatureSet) }.disabled(!dirty)
                Button("Save Signatures") { save() }
                    .disabled(!dirty || action.busy || editor?.uploading == true)
            }
        }
        .onAppear { reset(identity.signatureSet) }
        .onChange(of: editor?.html) { _, html in
            guard let html, let id = picked, let i = set.signatures.firstIndex(where: { $0.id == id }), set.signatures[i].html != html else { return }
            set.signatures[i].html = html
            dirty = true
            savedNote = false
        }
    }

    private func reset(_ next: SignatureSet) {
        set = next
        dirty = false
        pick(next.signatures.first(where: { $0.id == next.newId })?.id ?? next.signatures.first?.id)
    }

    private func pick(_ id: String?) {
        picked = id
        let html = id.flatMap { id in set.signatures.first { $0.id == id }?.html } ?? ""
        if let editor { editor.load(html) } else if id != nil {
            editor = SignatureEditorModel(html: html, api: store.api, placeholder: String(localized: "Your name, role, phone…"))
        }
    }

    private func add() {
        var n = set.signatures.count + 1
        let names = Set(set.signatures.map(\.name))
        while names.contains(String(localized: "Signature \(n)")) { n += 1 }
        let sig = Signature(id: Signature.newID(), name: String(localized: "Signature \(n)"), html: "")
        set.signatures.append(sig)
        if set.signatures.count == 1 { set.newId = sig.id; set.replyId = sig.id }
        dirty = true
        pick(sig.id)
    }

    private func removePicked() {
        guard let id = picked else { return }
        set.signatures.removeAll { $0.id == id }
        if set.newId == id { set.newId = "" }
        if set.replyId == id { set.replyId = "" }
        dirty = true
        pick(set.signatures.first?.id)
    }

    private func save() {
        savedNote = false
        for i in set.signatures.indices where set.signatures[i].name.trimmingCharacters(in: .whitespaces).isEmpty {
            set.signatures[i].name = String(localized: "Signature \(i + 1)")
        }
        action.run(fallback: String(localized: "The signatures weren't saved. Try again.")) {
            let next = try await store.api.updateSignatures(identity.id, set)
            let keep = picked
            set = next.signatureSet
            dirty = false
            pick(next.signatureSet.signatures.contains { $0.id == keep } ? keep : next.signatureSet.signatures.first?.id)
            savedNote = true
            await onChange()
        }
    }
}

// MARK: - Spaces

/// Groups of mailboxes with their own Inbox (web SpaceSettings).
struct SpacesPane: View {
    @Environment(SettingsStore.self) private var store
    @State private var spaces: SettingsLoad<[Space]> = .loading
    @State private var editing: SpaceDraft?
    @State private var deleting: Space?
    @State private var action = SettingsAction()

    struct SpaceDraft: Identifiable {
        var id: ID?
        var name: String
        var color: String
        var mailboxIds: Set<ID>
        var key: String { id ?? "new" }
    }

    var body: some View {
        Form {
            Section {
                SettingsExplainer("Group mailboxes, like Work and Life. Each space has its own Inbox and counts; switch between them in the sidebar.")
                SettingsFieldError(message: action.error)
            }
            Section {
                switch spaces {
                case .loading: SettingsPaneLoading()
                case .failed(let m): SettingsLoadFailed(message: m) { await load() }
                case .loaded(let list):
                    if list.isEmpty { Text("No spaces yet. All your mailboxes show together.").foregroundStyle(.secondary) }
                    ForEach(list.sorted { $0.sortOrder < $1.sortOrder }) { s in
                        HStack(spacing: 10) {
                            SettingsColorDot(hex: s.color, size: 12)
                            VStack(alignment: .leading) {
                                Text(s.name)
                                Text(s.mailboxIds.compactMap { id in store.mailboxes.first { $0.id == id }?.email }.joined(separator: ", ").ifEmpty(String(localized: "No mailboxes in this space yet")))
                                    .font(.caption).foregroundStyle(.secondary)
                            }
                            Spacer()
                            Button("Edit…") { editing = SpaceDraft(id: s.id, name: s.name, color: s.color, mailboxIds: Set(s.mailboxIds)) }
                            Button(role: .destructive) { deleting = s } label: { Image(systemName: "trash") }
                                .buttonStyle(.borderless).help("Delete this space")
                        }
                    }
                }
            }
        }
        .formStyle(.grouped)
        .settingsPaneBar {
            Button { editing = SpaceDraft(id: nil, name: "", color: SettingsPalette.swatches[(spaces.value?.count ?? 0) % SettingsPalette.swatches.count], mailboxIds: []) } label: {
                Label("New Space…", systemImage: "plus")
            }
            .help("New space")
        }
        .task { await load() }
        .sheet(item: Binding(get: { editing.map { IdentifiedDraft(draft: $0) } }, set: { editing = $0?.draft })) { d in
            SpaceEditor(draft: d.draft) { saved in
                editing = nil
                if saved { Task { await load() } }
            }
        }
        .confirmationDialog("Delete the space “\(deleting?.name ?? "")”?", isPresented: Binding(get: { deleting != nil }, set: { if !$0 { deleting = nil } }), presenting: deleting) { s in
            Button("Delete Space", role: .destructive) {
                action.run(fallback: String(localized: "The space wasn't deleted. Try again.")) {
                    try await store.api.deleteSpace(s.id)
                    await load()
                }
            }
        } message: { _ in
            Text("Only the grouping is deleted. Its mailboxes and their mail stay.")
        }
    }

    struct IdentifiedDraft: Identifiable {
        var draft: SpaceDraft
        var id: String { draft.key }
    }

    private func load() async {
        do { spaces = .loaded(try await store.api.spacesList()) } catch { spaces = .failed(SettingsErrorText.describe(error)) }
    }
}

private struct SpaceEditor: View {
    @State var draft: SpacesPane.SpaceDraft
    var done: (Bool) -> Void
    @Environment(SettingsStore.self) private var store
    @State private var action = SettingsAction()

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Text(draft.id == nil ? "New space" : "Edit space").font(.headline).padding([.horizontal, .top], 20)
            Form {
                TextField("Name", text: $draft.name, prompt: Text("Work"))
                LabeledContent("Color") { SettingsSwatches(selection: $draft.color) }
                Section("Mailboxes") {
                    if store.mailboxes.isEmpty { Text("Add a mailbox first.").foregroundStyle(.secondary) }
                    ForEach(store.mailboxes) { mb in
                        Toggle(isOn: Binding(get: { draft.mailboxIds.contains(mb.id) }, set: { on in
                            if on { draft.mailboxIds.insert(mb.id) } else { draft.mailboxIds.remove(mb.id) }
                        })) {
                            HStack(spacing: 6) { SettingsColorDot(hex: mb.color); Text(mb.email) }
                        }
                    }
                }
                SettingsFieldError(message: action.error)
            }
            .formStyle(.grouped)
            HStack {
                Spacer()
                Button("Cancel", role: .cancel) { done(false) }.keyboardShortcut(.cancelAction)
                Button("Save") {
                    action.run(fallback: String(localized: "The space wasn't saved. Try again.")) {
                        _ = try await store.api.saveSpace(id: draft.id, name: draft.name.trimmingCharacters(in: .whitespaces), color: draft.color,
                                                          mailboxIds: store.mailboxes.map(\.id).filter { draft.mailboxIds.contains($0) })
                        done(true)
                    }
                }
                .keyboardShortcut(.defaultAction)
                .disabled(draft.name.trimmingCharacters(in: .whitespaces).isEmpty || action.busy)
            }
            .padding(20)
        }
        .frame(width: 440, height: 440)
    }
}

// MARK: - Tags

/// One set of tags for all mailboxes (web TagSettings).
struct TagsPane: View {
    @Environment(SettingsStore.self) private var store
    @Environment(AppSession.self) private var session
    @State private var tags: SettingsLoad<[Tag]> = .loading
    @State private var newName = ""
    @State private var deleting: Tag?
    @State private var action = SettingsAction()

    var body: some View {
        Form {
            Section {
                SettingsExplainer("One set of tags for all your mailboxes. They are saved as Gmail labels, Outlook categories or keywords at your mail provider.")
                SettingsFieldError(message: action.error)
            }
            Section {
                switch tags {
                case .loading: SettingsPaneLoading()
                case .failed(let m): SettingsLoadFailed(message: m) { await load() }
                case .loaded(let list):
                    if list.isEmpty { Text("No tags yet. Add one below, or tag a conversation with L.").foregroundStyle(.secondary) }
                    ForEach(list.sorted { ($0.sortOrder, $0.name) < ($1.sortOrder, $1.name) }) { tg in
                        let n = count(tg)
                        HStack(spacing: 10) {
                            Menu {
                                ForEach(SettingsPalette.swatches, id: \.self) { hex in
                                    Button { setColor(tg, hex) } label: {
                                        Label { Text(colorName(hex)) } icon: { Image(nsImage: swatchImage(hex)) }
                                    }
                                }
                            } label: {
                                // Menu labels draw images reliably; a SwiftUI shape may not show.
                                Image(nsImage: swatchImage(tg.color))
                            }
                            .menuStyle(.borderlessButton)
                            .menuIndicator(.hidden)
                            .fixedSize()
                            .help("Tag color")
                            SettingsSavedField(title: "Tag name", value: tg.name, required: true) { v in
                                _ = try await store.api.updateTag(tg.id, name: v)
                                await load()
                            }
                            .labelsHidden()
                            Text(n == 1 ? "1 conversation" : "\(n) conversations").font(.caption).foregroundStyle(.secondary).monospacedDigit()
                            Button(role: .destructive) { deleting = tg } label: { Image(systemName: "trash") }
                                .buttonStyle(.borderless).help("Delete this tag")
                        }
                    }
                }
                HStack {
                    TextField("New tag", text: $newName, prompt: Text("New tag")).labelsHidden().onSubmit(add)
                    Button { add() } label: { Label("Add", systemImage: "plus") }
                        .disabled(newName.trimmingCharacters(in: .whitespaces).isEmpty || action.busy)
                }
            }
        }
        .formStyle(.grouped)
        .task { await load() }
        .confirmationDialog("Delete the tag “\(deleting?.name ?? "")”?", isPresented: Binding(get: { deleting != nil }, set: { if !$0 { deleting = nil } }), presenting: deleting) { tg in
            Button("Delete Tag", role: .destructive) {
                action.run(fallback: String(localized: "The tag wasn't deleted. Try again.")) {
                    try await store.api.deleteTag(tg.id)
                    await load()
                }
            }
        } message: { tg in
            let n = count(tg)
            Text(n == 0 ? "No conversation uses it." : n == 1 ? "It is taken off 1 conversation. The conversation itself stays." : "It is taken off \(n) conversations. The conversations themselves stay.")
        }
    }

    private func count(_ tg: Tag) -> Int { session.store?.counts.tags[tg.id]?.total ?? 0 }

    private func colorName(_ hex: String) -> String {
        let names = ["#e0623f": String(localized: "Orange"), "#d9467a": String(localized: "Pink"), "#8b5cf6": String(localized: "Purple"), "#4b63e6": String(localized: "Indigo"), "#0ea5e9": String(localized: "Sky"),
                     "#169873": String(localized: "Green"), "#65a30d": String(localized: "Lime"), "#c98a06": String(localized: "Amber"), "#64748b": String(localized: "Slate")]
        return names[hex.lowercased()] ?? hex
    }

    private func swatchImage(_ hex: String) -> NSImage {
        let img = NSImage(size: NSSize(width: 12, height: 12), flipped: false) { r in
            (NSColor(Color(hex: hex) ?? .gray)).setFill()
            NSBezierPath(ovalIn: r).fill()
            return true
        }
        return img
    }

    private func load() async {
        do { tags = .loaded(try await store.api.tagsList()) } catch { tags = .failed(SettingsErrorText.describe(error)) }
    }

    private func setColor(_ tg: Tag, _ hex: String) {
        action.run { _ = try await store.api.updateTag(tg.id, color: hex); await load() }
    }

    private func add() {
        let n = newName.trimmingCharacters(in: .whitespaces)
        guard !n.isEmpty else { return }
        action.run(fallback: String(localized: "The tag wasn't added. Try again.")) {
            let count = tags.value?.count ?? 0
            _ = try await store.api.createTag(name: String(n.prefix(60)), color: SettingsPalette.swatches[count % SettingsPalette.swatches.count])
            newName = ""
            await load()
        }
    }
}

// MARK: - Senders

/// VIPs, blocked senders, always-shown images and Screener decisions (web SenderSettings).
struct SendersPane: View {
    @Environment(SettingsStore.self) private var store
    @State private var senders: SettingsLoad<[SettingsSender]> = .loading
    @State private var query = ""
    @State private var filter: SenderFilter = .all
    @State private var keep: Set<ID> = []
    @State private var undo: (message: String, run: () -> Void)?
    @State private var undoTask: Task<Void, Never>?
    @State private var action = SettingsAction()

    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: 10) {
                Picker("Show", selection: $filter) {
                    let c = SenderFilter.counts(senders.value ?? [])
                    Text("All").tag(SenderFilter.all)
                    Text(label("VIP", c[.vip] ?? 0)).tag(SenderFilter.vip)
                    Text(label(String(localized: "Blocked"), c[.blocked] ?? 0)).tag(SenderFilter.blocked)
                    Text(label(String(localized: "Images"), c[.images] ?? 0)).tag(SenderFilter.images)
                    Text(label(String(localized: "Screener"), c[.screened] ?? 0)).tag(SenderFilter.screened)
                }
                .pickerStyle(.segmented)
                .labelsHidden()
                .fixedSize()
                Spacer()
            }
            .padding(.horizontal, 20)
            .padding(.vertical, 10)
            Form {
                Section {
                    SettingsExplainer("People you marked as VIP, blocked, or whose images are always shown, and your Screener decisions. Change or clear them here.")
                    if let u = undo {
                        HStack {
                            Text(u.message).font(.callout)
                            Spacer()
                            Button("Undo") { u.run() }.keyboardShortcut("z", modifiers: .command)
                        }
                    }
                    SettingsFieldError(message: action.error)
                }
                Section {
                    switch senders {
                    case .loading: SettingsPaneLoading()
                    case .failed(let m): SettingsLoadFailed(message: m) { await load() }
                    case .loaded(let all):
                        let rows = SenderFilter.visible(all, query: query, filter: filter, keep: keep)
                        if all.isEmpty && keep.isEmpty {
                            Text("Nobody here yet. Mark a sender as VIP, block one, or always show their images from the menu of a message.").foregroundStyle(.secondary)
                        } else if rows.isEmpty {
                            Text(query.trimmingCharacters(in: .whitespaces).isEmpty ? "No senders in this list." : "No senders match “\(query.trimmingCharacters(in: .whitespaces))”.")
                                .foregroundStyle(.secondary)
                        }
                        ForEach(rows) { s in row(s) }
                    }
                }
            }
            .formStyle(.grouped)
        }
        .settingsPaneBar(search: $query, prompt: "Search senders") { EmptyView() }
        .task { await load() }
    }

    private func label(_ text: String, _ n: Int) -> String { n > 0 ? "\(text) \(n)" : text }

    private func row(_ s: SettingsSender) -> some View {
        let states = [s.vip ? "VIP" : nil, s.blocked ? String(localized: "Blocked") : nil, s.allowImages ? String(localized: "Always show images") : nil,
                      s.screenDecision == true ? String(localized: "Let in") : nil, s.screenDecision == false ? String(localized: "Screened out") : nil].compactMap { $0 }
        return HStack(spacing: 8) {
            VStack(alignment: .leading, spacing: 2) {
                Text(s.email).lineLimit(1).truncationMode(.middle)
                Text(states.isEmpty ? String(localized: "Nothing set") : states.joined(separator: " · ")).font(.caption).foregroundStyle(.secondary)
            }
            Spacer()
            toggle("VIP", "crown", s.vip) { change(s, vip: !s.vip, message: s.vip ? String(localized: "\(s.email) is no longer a VIP") : String(localized: "\(s.email) is now a VIP")) }
            toggle(String(localized: "Blocked"), "nosign", s.blocked, onSymbol: "nosign") {
                change(s, blocked: !s.blocked, message: s.blocked ? String(localized: "Unblocked \(s.email). Their mail comes to your Inbox again.") : String(localized: "Blocked \(s.email). Their mail goes to Spam from now on."))
            }
            toggle(String(localized: "Images"), "photo", s.allowImages) {
                change(s, images: !s.allowImages, message: s.allowImages ? String(localized: "Images from \(s.email) are no longer shown by themselves") : String(localized: "Images from \(s.email) are always shown"))
            }
            if let d = s.screenDecision {
                Button(d ? "Screen Out" : "Let In") {
                    change(s, screening: d ? .blocked : .allowed, message: d ? String(localized: "\(s.email) is screened out") : String(localized: "\(s.email) can reach your Inbox"))
                }
            }
            if s.vip || s.blocked || s.allowImages {
                Button("Clear") {
                    change(s, vip: s.vip ? false : nil, blocked: s.blocked ? false : nil, images: s.allowImages ? false : nil, message: String(localized: "Cleared the settings for \(s.email)"))
                }
                .buttonStyle(.borderless)
            }
        }
        .controlSize(.small)
    }

    private func toggle(_ title: String, _ symbol: String, _ on: Bool, onSymbol: String? = nil, _ act: @escaping () -> Void) -> some View {
        Button(action: act) {
            Label(title, systemImage: on ? (onSymbol ?? "\(symbol).fill") : symbol)
        }
        .tint(on ? .brand : nil)
        .buttonStyle(.bordered)
        .foregroundStyle(on ? Color.brand : .primary)
        .accessibilityAddTraits(on ? .isSelected : [])
    }

    private func change(_ s: SettingsSender, vip: Bool? = nil, blocked: Bool? = nil, images: Bool? = nil, screening: SettingsSender.Screening? = nil, message: String, isUndo: Bool = false) {
        keep.insert(s.id)
        let before = s
        action.run(fallback: String(localized: "That wasn't saved. Try again.")) {
            let next = try await store.api.updateSender(email: s.email, vip: vip, blocked: blocked, allowImages: images, screening: screening)
            if case .loaded(var all) = senders {
                if let i = all.firstIndex(where: { $0.id == next.id || $0.email.lowercased() == next.email.lowercased() }) { all[i] = next } else { all.append(next) }
                senders = .loaded(all)
            }
            undoTask?.cancel()
            if isUndo { undo = nil; return }
            // The Screener can't forget a decision, only take the other one.
            let backScreen: SettingsSender.Screening? = screening == nil ? nil : (before.screenDecision == nil ? (screening == .blocked ? .allowed : nil) : before.screening)
            undo = (message, {
                change(next, vip: vip == nil ? nil : before.vip, blocked: blocked == nil ? nil : before.blocked,
                       images: images == nil ? nil : before.allowImages, screening: backScreen, message: "", isUndo: true)
            })
            undoTask = Task {
                try? await Task.sleep(for: .seconds(6))
                if !Task.isCancelled { undo = nil }
            }
        }
    }

    private func load() async {
        do { senders = .loaded(try await store.api.senders()) } catch { senders = .failed(SettingsErrorText.describe(error)) }
    }
}

// MARK: - Split inbox

/// Inbox tabs (web SplitSettings).
struct SplitInboxPane: View {
    @Environment(SettingsStore.self) private var store
    @State private var splits: SettingsLoad<[SettingsSplit]> = .loading
    @State private var name = ""
    @State private var query = ""
    @State private var deleting: SettingsSplit?
    @State private var action = SettingsAction()

    var body: some View {
        Form {
            Section {
                Toggle(isOn: Binding(get: { store.account.splitInbox }, set: { v in Task { await store.setAccount(.splitInbox, .bool(v)) } })) {
                    Text("Split inbox")
                    Text(store.account.splitInbox ? "On. Your Inbox shows the tabs below." : "Off. Your Inbox is one list.")
                }
            } footer: {
                Text("Shows your Inbox as tabs, so people don't drown in newsletters and notifications.").foregroundStyle(.secondary)
            }
            Section("Tabs") {
                switch splits {
                case .loading: SettingsPaneLoading()
                case .failed(let m): SettingsLoadFailed(message: m) { await load() }
                case .loaded(let list):
                    ForEach(list.sorted { $0.sortOrder < $1.sortOrder }) { s in
                        HStack(spacing: 10) {
                            VStack(alignment: .leading, spacing: 4) {
                                if s.builtin {
                                    Text(Split.builtinName(s.id) ?? s.name)
                                    Text("Sorted automatically").font(.caption).foregroundStyle(.secondary)
                                } else {
                                    SettingsSavedField(title: "Tab name", value: s.name, required: true) { v in
                                        _ = try await store.api.updateSplit(s.id, name: v); await load()
                                    }
                                    .labelsHidden()
                                    SettingsSavedField(title: "What goes into \(s.name)", value: s.query ?? "", required: true, monospaced: true) { v in
                                        _ = try await store.api.updateSplit(s.id, query: v); await load()
                                    }
                                    .labelsHidden()
                                }
                            }
                            Spacer()
                            Toggle("Show the tab \(Split.builtinName(s.id) ?? s.name)", isOn: Binding(get: { s.enabled }, set: { v in
                                action.run { _ = try await store.api.updateSplit(s.id, enabled: v); await load() }
                            }))
                            .toggleStyle(.switch)
                            .labelsHidden()
                            if !s.builtin {
                                Button(role: .destructive) { deleting = s } label: { Image(systemName: "trash") }
                                    .buttonStyle(.borderless).help("Delete this tab")
                            }
                        }
                    }
                }
                SettingsFieldError(message: action.error)
            }
            Section {
                TextField("Tab name", text: $name, prompt: Text("Clients"))
                TextField(text: $query, prompt: Text("from:@client.com")) {
                    Text("Search").font(.body)
                }
                .font(.system(.body, design: .monospaced))
                HStack {
                    Spacer()
                    Button { add() } label: { Label("Add Tab", systemImage: "plus") }
                        .disabled(name.trimmingCharacters(in: .whitespaces).isEmpty || query.trimmingCharacters(in: .whitespaces).isEmpty || action.busy)
                }
            } header: {
                Text("New tab")
            } footer: {
                Text("Mail that matches the search goes into the tab. Use search words like from:, to:, subject: or has:attachment.").foregroundStyle(.secondary)
            }
        }
        .formStyle(.grouped)
        .task { await load() }
        .confirmationDialog("Delete the tab “\(deleting?.name ?? "")”?", isPresented: Binding(get: { deleting != nil }, set: { if !$0 { deleting = nil } }), presenting: deleting) { s in
            Button("Delete Tab", role: .destructive) {
                action.run(fallback: String(localized: "The tab wasn't deleted. Try again.")) { try await store.api.deleteSplit(s.id); await load() }
            }
        } message: { _ in
            Text("Only the tab is deleted. Its mail stays in your Inbox.")
        }
    }

    private func load() async {
        do { splits = .loaded(try await store.api.splits().filter { $0.placement != "sidebar" }) } catch { splits = .failed(SettingsErrorText.describe(error)) }
    }

    private func add() {
        action.run(fallback: String(localized: "The tab wasn't added. Try again.")) {
            _ = try await store.api.createSplit(name: String(name.trimmingCharacters(in: .whitespaces).prefix(40)), query: query.trimmingCharacters(in: .whitespaces))
            name = ""; query = ""
            await load()
        }
    }
}

// MARK: - Templates

/// Text sent often, inserted with ";" and a shortcut while writing (web TemplateSettings).
struct TemplatesPane: View {
    @Environment(SettingsStore.self) private var store
    @State private var templates: SettingsLoad<[SettingsTemplate]> = .loading
    @State private var editing: SettingsTemplate?
    @State private var creating = false
    @State private var deleting: SettingsTemplate?
    @State private var action = SettingsAction()

    var body: some View {
        Form {
            Section {
                SettingsExplainer("Text you send often. Type ; and the template's shortcut while writing to insert it.")
                SettingsFieldError(message: action.error)
            }
            Section {
                switch templates {
                case .loading: SettingsPaneLoading()
                case .failed(let m): SettingsLoadFailed(message: m) { await load() }
                case .loaded(let list):
                    if list.isEmpty { Text("No templates yet.").foregroundStyle(.secondary) }
                    ForEach(list.sorted { ($0.sortOrder, $0.name) < ($1.sortOrder, $1.name) }) { tp in
                        HStack(spacing: 10) {
                            VStack(alignment: .leading, spacing: 2) {
                                HStack(spacing: 6) {
                                    Text(tp.name)
                                    if let sc = tp.shortcut, !sc.isEmpty { SettingsChip(text: ";\(sc)", tint: .secondary) }
                                }
                                Text(RichTextHTML.plainText(tp.html).replacingOccurrences(of: "\n", with: " "))
                                    .font(.caption).foregroundStyle(.secondary).lineLimit(1)
                            }
                            Spacer()
                            Button("Edit…") { editing = tp }
                            Button(role: .destructive) { deleting = tp } label: { Image(systemName: "trash") }
                                .buttonStyle(.borderless).help("Delete this template")
                        }
                    }
                }
            }
        }
        .formStyle(.grouped)
        .settingsPaneBar {
            Button { creating = true } label: { Label("New Template…", systemImage: "plus") }.help("New template")
        }
        .task { await load() }
        .sheet(item: $editing) { tp in TemplateEditor(template: tp) { if $0 { Task { await load() } } } }
        .sheet(isPresented: $creating) { TemplateEditor(template: nil) { if $0 { Task { await load() } } } }
        .confirmationDialog("Delete the template “\(deleting?.name ?? "")”?", isPresented: Binding(get: { deleting != nil }, set: { if !$0 { deleting = nil } }), presenting: deleting) { tp in
            Button("Delete Template", role: .destructive) {
                action.run(fallback: String(localized: "The template wasn't deleted. Try again.")) { try await store.api.deleteTemplate(tp.id); await load() }
            }
        } message: { _ in
            Text("Its text is gone for good. Messages you already wrote with it stay as they are.")
        }
    }

    private func load() async {
        do { templates = .loaded(try await store.api.templates()) } catch { templates = .failed(SettingsErrorText.describe(error)) }
    }
}

private struct TemplateEditor: View {
    var template: SettingsTemplate?
    var done: (Bool) -> Void
    @Environment(SettingsStore.self) private var store
    @Environment(\.dismiss) private var dismiss
    @State private var name = ""
    @State private var shortcut = ""
    @State private var subject = ""
    @State private var body_: SignatureEditorModel?
    @State private var action = SettingsAction()
    /// The template's files (capability "templateAttachments"), uploaded as they are added.
    @State private var files: [Upload] = []
    @State private var uploading = 0
    @State private var addingFiles = false

    private var hasFiles: Bool { store.hub?.has(MailCapability.templateAttachments) == true }

    /// The placeholders, by name: filled in when the template is inserted (TemplateFill).
    private static var placeholders: [(String, String)] {
        [
            (String(localized: "First name"), String(localized: "{first name}")),
            (String(localized: "Last name"), String(localized: "{last name}")),
            (String(localized: "Full name"), String(localized: "{full name}")),
            (String(localized: "Email address"), String(localized: "{email}")),
            (String(localized: "My name"), String(localized: "{my name}")),
            (String(localized: "My first name"), String(localized: "{my first name}")),
            (String(localized: "My email address"), String(localized: "{my email}")),
            (String(localized: "Date"), String(localized: "{date}")),
            (String(localized: "Weekday"), String(localized: "{weekday}")),
            (String(localized: "Time"), String(localized: "{time}")),
            (String(localized: "Cursor position"), "{cursor}"),
        ]
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(template == nil ? "New template" : "Edit template").font(.headline)
            Form {
                TextField("Name", text: $name, prompt: Text("Thanks for applying"))
                TextField("Shortcut", text: $shortcut, prompt: Text(";thanks"))
                    .font(.system(.body, design: .monospaced))
                    .onChange(of: shortcut) { shortcut = shortcut.filter { !$0.isWhitespace } }
                TextField("Subject", text: $subject, prompt: Text("Optional"))
            }
            .formStyle(.columns)
            if let body_ { SignatureEditorView(model: body_, minHeight: 200) } else { Spacer(minLength: 200) }
            HStack(alignment: .firstTextBaseline) {
                Text("Placeholders like {first name} are filled in when you insert the template.")
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                Spacer()
                Menu("Insert Placeholder") {
                    ForEach(Self.placeholders, id: \.1) { p in
                        Button { body_?.insertText(p.1) } label: { Text(verbatim: "\(p.0)  \(p.1)") }
                    }
                }
                .menuStyle(.borderlessButton)
                .fixedSize()
                .accessibilityIdentifier("template.placeholders")
            }
            if hasFiles { filesList }
            SettingsFieldError(message: action.error)
            HStack {
                Spacer()
                Button("Cancel", role: .cancel) { dismiss() }.keyboardShortcut(.cancelAction)
                Button("Save") {
                    action.run(fallback: String(localized: "The template wasn't saved. Try again.")) {
                        let saved = try await store.api.saveTemplate(id: template?.id, name: name.trimmingCharacters(in: .whitespaces),
                                                                     shortcut: shortcut.hasPrefix(";") ? String(shortcut.dropFirst()) : shortcut,
                                                                     subject: subject.trimmingCharacters(in: .whitespaces), html: body_?.html ?? "")
                        if hasFiles, files.map(\.id) != saved.attachments.map(\.id) {
                            _ = try await store.api.setTemplateFiles(saved.id, uploadIds: files.map(\.id))
                        }
                        done(true)
                        dismiss()
                    }
                }
                .keyboardShortcut(.defaultAction)
                .disabled(name.trimmingCharacters(in: .whitespaces).isEmpty || action.busy || uploading > 0)
            }
        }
        .padding(20)
        .frame(width: 560, height: hasFiles ? 590 : 510)
        .onAppear {
            name = template?.name ?? ""
            shortcut = template?.shortcut ?? ""
            subject = template?.subject ?? ""
            if body_ == nil {
                body_ = SignatureEditorModel(html: template?.html ?? "", api: store.api, placeholder: String(localized: "The text of the template"), pictures: false)
            }
            files = template?.attachments ?? []
        }
        .fileImporter(isPresented: $addingFiles, allowedContentTypes: [.item], allowsMultipleSelection: true) { result in
            if case .success(let urls) = result { add(urls) }
        }
    }

    /// Files that come with the template: added to the message each time it is inserted.
    private var filesList: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack {
                Text("Files").font(.callout).foregroundStyle(.secondary)
                if uploading > 0 { ProgressView().controlSize(.mini) }
                Spacer()
                Button("Add Files…") { addingFiles = true }
                    .controlSize(.small)
                    .accessibilityIdentifier("template.addFiles")
            }
            if files.isEmpty {
                Text("No files. Files you add here are attached each time you insert the template.")
                    .font(.caption).foregroundStyle(.secondary)
            }
            ForEach(files) { f in
                HStack(spacing: 6) {
                    Image(systemName: "paperclip").foregroundStyle(.secondary)
                    Text(f.filename).lineLimit(1).truncationMode(.middle)
                    Text(f.size.formatted(.byteCount(style: .file))).foregroundStyle(.secondary)
                    Spacer()
                    Button { files.removeAll { $0.id == f.id } } label: { Image(systemName: "xmark.circle.fill") }
                        .buttonStyle(.borderless)
                        .foregroundStyle(.secondary)
                        .help("Remove")
                        .accessibilityLabel("Remove \(f.filename)")
                }
                .font(.callout)
            }
        }
    }

    private func add(_ urls: [URL]) {
        for url in urls {
            let access = url.startAccessingSecurityScopedResource()
            let data = try? Data(contentsOf: url)
            if access { url.stopAccessingSecurityScopedResource() }
            guard let data else { continue }
            let type = UTType(filenameExtension: url.pathExtension)?.preferredMIMEType
            uploading += 1
            Task {
                defer { uploading -= 1 }
                do {
                    files.append(try await store.api.upload(data: data, filename: url.lastPathComponent, contentType: type))
                } catch {
                    action.error = String(localized: "Couldn't add \(url.lastPathComponent): \(SettingsErrorText.describe(error))")
                }
            }
        }
    }
}
