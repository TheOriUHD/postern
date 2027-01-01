import PosternKit
import SwiftUI

/// Settings ▸ Signatures: each signature once, with a small true picture of it, its name and the
/// addresses that use it.
struct SignatureLibraryList: View {
    let store: MailStore
    @State private var data: SignatureData?
    @State private var loadError: String?
    @State private var error: String?
    @State private var editing: SignatureDraft?
    @State private var renaming: LibrarySignature?
    @State private var newName = ""
    @State private var deleting: LibrarySignature?
    /// The one just deleted, with who used it, for Undo.
    @State private var deleted: (signature: LibrarySignature, users: [SignatureAddress])?

    var body: some View {
        List {
            if let loadError {
                Section {
                    Label(loadError, systemImage: "exclamationmark.triangle.fill").foregroundStyle(.red)
                    Button("Try Again") { Task { await load() } }
                }
            }
            if let error {
                Section { Label(error, systemImage: "exclamationmark.triangle.fill").foregroundStyle(.red) }
            }
            if let deleted {
                Section {
                    Text("The signature “\(deleted.signature.name)” was deleted.")
                    Button("Undo", systemImage: "arrow.uturn.backward") { restore() }
                }
            }
            if let data, !data.library.isEmpty {
                Section {
                    ForEach(data.library) { sg in row(sg, data) }
                } footer: {
                    Text("Write a signature once and choose which of your addresses use it.")
                }
            }
        }
        .overlay {
            if data == nil && loadError == nil {
                ProgressView()
            } else if data?.library.isEmpty == true && deleted == nil {
                ContentUnavailableView {
                    Label("No Signatures Yet", systemImage: "signature")
                } description: {
                    Text("Create your first one and choose which addresses use it.")
                } actions: {
                    newMenu { Text("Create a Signature") }
                        .buttonStyle(.borderedProminent)
                }
            }
        }
        .navigationTitle("Signatures")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                newMenu { Label("New Signature", systemImage: "plus") }
                    .disabled(data == nil)
            }
        }
        .task {
            await load()
            #if DEBUG
            guard let data, DevShots.opensSignatures else { return }
            switch DevShots.signaturesTarget {
            case "edit": editing = data.library.first.map { SignatureDraft($0, data: data) }
            case "new": editing = SignatureDraft(start: .company, data: data, userName: store.user?.name ?? "")
            case "hand": editing = SignatureDraft(start: .handwritten, data: data, userName: store.user?.name ?? "")
            default: break
            }
            #endif
        }
        .refreshable { await load() }
        .sheet(item: $editing) { draft in
            SignatureLibraryEditor(store: store, draft: draft, data: data ?? SignatureData()) { await load() }
        }
        .alert("Rename Signature", isPresented: Binding(get: { renaming != nil }, set: { if !$0 { renaming = nil } }), presenting: renaming) { sg in
            TextField("Name", text: $newName)
            Button("Rename") {
                let name = newName.trimmingCharacters(in: .whitespaces)
                guard !name.isEmpty else { return }
                run(String(localized: "The signature wasn’t saved. Try again.")) { _ = try await store.api.updateSignature(sg.id, name: name) }
            }
            Button("Cancel", role: .cancel) {}
        }
    }

    private func newMenu<L: View>(@ViewBuilder label: () -> L) -> some View {
        Menu {
            ForEach(SignatureStart.allCases) { start in
                Button(start.label) {
                    editing = SignatureDraft(start: start, data: data ?? SignatureData(), userName: store.user?.name ?? "")
                }
            }
        } label: {
            label()
        }
        .accessibilityIdentifier("signatures.new")
    }

    private func row(_ sg: LibrarySignature, _ d: SignatureData) -> some View {
        Button { editing = SignatureDraft(sg, data: d) } label: {
            VStack(alignment: .leading, spacing: 8) {
                SignatureThumbnail(html: sg.html, api: store.api)
                    .frame(height: 72)
                    .frame(maxWidth: 360)
                VStack(alignment: .leading, spacing: 2) {
                    Text(sg.name).foregroundStyle(Color.primary)
                    Text(SignatureLibraryRules.usedByText(sg.id, in: d.addresses))
                        .font(.footnote)
                        .foregroundStyle(Ink.quiet)
                }
            }
            .contentShape(Rectangle())
        }
        .accessibilityLabel("\(sg.name), \(SignatureLibraryRules.usedByText(sg.id, in: d.addresses))")
        .swipeActions(edge: .trailing, allowsFullSwipe: false) {
            Button("Delete", systemImage: "trash") { deleting = sg }.tint(.red)
            Button("Duplicate", systemImage: "plus.square.on.square") { duplicate(sg, d) }
        }
        .contextMenu {
            Button("Edit", systemImage: "pencil") { editing = SignatureDraft(sg, data: d) }
            Button("Rename…", systemImage: "character.cursor.ibeam") {
                newName = sg.name
                renaming = sg
            }
            Button("Duplicate", systemImage: "plus.square.on.square") { duplicate(sg, d) }
            Button("Delete…", systemImage: "trash", role: .destructive) { deleting = sg }
        }
        .confirmationDialog("Delete the signature “\(sg.name)”?", isPresented: Binding(get: { deleting?.id == sg.id }, set: { if !$0 { deleting = nil } }), titleVisibility: .visible) {
            Button("Delete Signature", role: .destructive) { delete(sg) }
        } message: {
            Text(SignatureLibraryRules.deleteMessage(sg.id, in: d.addresses))
        }
    }

    private func load() async {
        do {
            data = try await SignatureData.load(store.api)
            loadError = nil
        } catch {
            loadError = String(localized: "Couldn’t load your signatures: \(error.localizedDescription)")
        }
    }

    private func run(_ failed: String, _ work: @escaping @MainActor () async throws -> Void) {
        Task {
            do {
                try await work()
                error = nil
            } catch {
                self.error = "\(failed) \(error.localizedDescription)"
            }
            await load()
            await store.pull()
        }
    }

    private func duplicate(_ sg: LibrarySignature, _ d: SignatureData) {
        run(String(localized: "The signature wasn’t saved. Try again.")) {
            _ = try await store.api.createSignature(name: SignatureLibraryRules.freeName(String(localized: "\(sg.name) copy"), in: d.library), html: sg.html)
        }
    }

    private func delete(_ sg: LibrarySignature) {
        let users = SignatureLibraryRules.users(of: sg.id, in: data?.addresses ?? [])
        run(String(localized: "The signature wasn’t deleted. Try again.")) {
            try await store.api.deleteSignature(sg.id)
            deleted = (sg, users)
        }
    }

    private func restore() {
        guard let last = deleted else { return }
        run(String(localized: "The signature wasn’t restored. Try again.")) {
            try await store.api.restoreSignature(last.signature, users: last.users)
            deleted = nil
        }
    }
}

/// The library and the addresses, loaded together.
struct SignatureData: Sendable {
    var library: [LibrarySignature] = []
    var addresses: [SignatureAddress] = []

    static func load(_ api: APIClient) async throws -> SignatureData {
        async let library = api.signatureLibrary()
        async let identities = api.identities()
        return try await SignatureData(library: library.sorted { $0.sortOrder < $1.sortOrder },
                                       addresses: identities.sorted { $0.sortOrder < $1.sortOrder }.map(SignatureAddress.init))
    }
}

/// What the editor starts with.
struct SignatureDraft: Identifiable {
    let id = UUID()
    /// nil: a new one.
    var existing: String?
    var name: String
    var html: String
    var uses: [ID: SignatureUses] = [:]
    var drawFirst = false

    init(_ sg: LibrarySignature, data: SignatureData) {
        existing = sg.id
        name = sg.name
        html = sg.html
        uses = Dictionary(uniqueKeysWithValues: data.addresses.map { ($0.id, $0.uses(sg.id)) })
    }

    init(start: SignatureStart, data: SignatureData, userName: String, assign: (ID, SignatureUse)? = nil) {
        name = SignatureLibraryRules.freeName(start.name, in: data.library)
        html = start.html(userName: userName)
        drawFirst = start == .handwritten
        for a in data.addresses { uses[a.id] = SignatureUses(new: assign?.0 == a.id && assign?.1 == .new, reply: assign?.0 == a.id && assign?.1 == .reply) }
    }
}

/// A small, true picture of a signature on white paper.
struct SignatureThumbnail: View {
    let html: String
    let api: APIClient
    @State private var controller: SignatureEditorController?

    var body: some View {
        ZStack {
            Color.white
            if let controller { SignatureWebView(controller: controller).allowsHitTesting(false) }
            if SignatureHTML.isEmpty(html) { Text("Empty").font(.caption).foregroundStyle(Color(white: 0.45)) }
        }
        .clipShape(RoundedRectangle(cornerRadius: 8))
        .overlay(RoundedRectangle(cornerRadius: 8).strokeBorder(Color(uiColor: .separator)))
        .accessibilityHidden(true)
        .onAppear {
            guard controller == nil else { return }
            let api = api
            let c = SignatureEditorController(html: html, pictures: false, editable: false, fontSize: 12, paper: true, thumbnail: true,
                                              loadPicture: { id in try await api.uploadData(id) })
            c.webView.isUserInteractionEnabled = false
            c.webView.scrollView.isScrollEnabled = false
            controller = c
        }
        .onChange(of: html) { _, next in controller?.load(next) }
    }
}

/// One signature: its name, its text (with pictures and handwriting) and which addresses use it.
struct SignatureLibraryEditor: View {
    let store: MailStore
    let draft: SignatureDraft
    let data: SignatureData
    var saved: () async -> Void

    @Environment(\.dismiss) private var dismiss
    @State private var name: String
    @State private var html: String
    @State private var uses: [ID: SignatureUses]
    @State private var newID = SettingsID.new("sig")
    @State private var saving = false
    @State private var error: String?
    @State private var confirmDiscard = false

    init(store: MailStore, draft: SignatureDraft, data: SignatureData, saved: @escaping () async -> Void) {
        self.store = store
        self.draft = draft
        self.data = data
        self.saved = saved
        _name = State(initialValue: draft.name)
        _html = State(initialValue: draft.html)
        _uses = State(initialValue: draft.uses)
    }

    private var dirty: Bool { name != draft.name || html != draft.html || uses != draft.uses }
    private var shared: Bool { uses.values.filter(\.any).count > 1 }

    var body: some View {
        NavigationStack {
            GeometryReader { geo in
                VStack(spacing: 0) {
                    SignatureEditorScreen(name: $name, html: $html, api: store.api, paper: true, drawFirst: draft.drawFirst)
                        .frame(height: data.addresses.isEmpty ? geo.size.height : min(max(geo.size.height * 0.45, 240), 360))
                    if !data.addresses.isEmpty {
                        Divider()
                        usedBy
                    }
                }
            }
            // "Edit Signature" doesn't fit beside two buttons in German.
            .navigationTitle(draft.existing == nil ? Text("New Signature") : Text("Signature"))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { if dirty { confirmDiscard = true } else { dismiss() } }
                        .confirmationDialog("Discard your changes?", isPresented: $confirmDiscard, titleVisibility: .visible) {
                            Button("Discard Changes", role: .destructive) { dismiss() }
                        }
                }
                ToolbarItem(placement: .confirmationAction) {
                    if saving {
                        ProgressView()
                    } else {
                        Button("Save") { save() }
                            .disabled(draft.existing != nil && !dirty)
                    }
                }
            }
        }
        .asksBeforeDiscarding(dirty) { dismiss() }
    }

    private var usedBy: some View {
        List {
            if let error {
                Section { Label(error, systemImage: "exclamationmark.triangle.fill").foregroundStyle(.red) }
            }
            Section {
                Button("Use for All Addresses") {
                    for a in data.addresses { uses[a.id] = SignatureUses(new: true, reply: true) }
                }
                .disabled(data.addresses.allSatisfy { uses[$0.id] == SignatureUses(new: true, reply: true) })
            } header: {
                Text("Used by")
            } footer: {
                if shared { Text("Changes apply everywhere this signature is used.") }
            }
            ForEach(data.addresses) { a in
                Section {
                    Toggle("New mail", isOn: binding(a.id, \.new))
                    Toggle("Replies and forwards", isOn: binding(a.id, \.reply))
                } header: {
                    Text(a.email).textCase(nil)
                }
            }
        }
        .listSectionSpacing(.compact)
    }

    private func binding(_ id: ID, _ key: WritableKeyPath<SignatureUses, Bool>) -> Binding<Bool> {
        Binding(get: { uses[id]?[keyPath: key] ?? false }, set: { v in
            var u = uses[id] ?? SignatureUses()
            u[keyPath: key] = v
            uses[id] = u
        })
    }

    private func save() {
        saving = true
        let trimmed = name.trimmingCharacters(in: .whitespaces)
        Task {
            defer { saving = false }
            do {
                try await store.api.saveSignature(draft.existing, newID: newID, name: trimmed.isEmpty ? String(localized: "Signature") : trimmed,
                                                  html: html, uses: uses, addresses: data.addresses)
                await saved()
                await store.pull()
                dismiss()
            } catch {
                self.error = String(localized: "That couldn’t be saved: \(error.localizedDescription)")
            }
        }
    }
}

/// On an address's page: two pickers over the library ("None", "New Signature…") and where the
/// signature goes in replies. Choices apply at once.
struct AddressSignatureSection: View {
    let model: AddressSettingsModel
    let identity: SettingsIdentity
    var changed: (SettingsIdentity) -> Void
    @State private var data = SignatureData()
    @State private var editing: SignatureDraft?
    @State private var error: String?

    private static let new = " new"
    private var store: MailStore { model.store }

    var body: some View {
        Section {
            picker("New messages", .new)
            picker("Replies and forwards", .reply)
            ChoiceRow("In replies, put the signature", selection: Binding(get: { identity.signatureSet.placement }, set: { v in
                assign { try await store.api.assignSignature(identity.id, placement: v) }
            })) {
                Text("Above the quoted text").tag(SignaturePlacement.above)
                Text("Below the quoted text").tag(SignaturePlacement.below)
            }
        } header: {
            Text("Signature")
        } footer: {
            if let error { Text(error).foregroundStyle(.red) }
        }
        .task { await load() }
        .sheet(item: $editing) { draft in
            SignatureLibraryEditor(store: store, draft: draft, data: data) {
                await load()
                if let next = try? await store.api.identities().first(where: { $0.id == identity.id }) { changed(next) }
            }
        }
    }

    private func picker(_ title: LocalizedStringKey, _ use: SignatureUse) -> some View {
        let current = SignatureAddress(identity).assigned(use)
        return ChoiceRow(title, selection: Binding(get: { data.library.contains { $0.id == current } ? current : "" }, set: { id in
            if id == Self.new {
                editing = SignatureDraft(start: .closing, data: data, userName: store.user?.name ?? "", assign: (identity.id, use))
            } else {
                assign { try await store.api.assignSignature(identity.id, new: use == .new ? id : nil, reply: use == .reply ? id : nil) }
            }
        })) {
            Text("None").tag("")
            ForEach(data.library) { s in Text(s.name).tag(s.id) }
            Divider()
            Text("New Signature…").tag(Self.new)
        }
    }

    private func assign(_ work: @escaping @MainActor () async throws -> SettingsIdentity) {
        Task {
            do {
                changed(try await work())
                error = nil
                await store.pull()
            } catch {
                self.error = String(localized: "That couldn’t be saved: \(error.localizedDescription)")
            }
        }
    }

    private func load() async {
        if let next = try? await SignatureData.load(store.api) { data = next }
    }
}
