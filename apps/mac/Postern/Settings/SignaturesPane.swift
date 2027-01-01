import PosternKit
import SwiftUI

// MARK: - Signatures

/// The signature library (web SignatureSettings): each signature once, with a small true
/// picture of it, its name and the addresses that use it.
struct SignaturesPane: View {
    @Environment(SettingsStore.self) private var store
    @State private var data: SettingsLoad<SignatureData> = .loading
    @State private var editing: SignatureDraft?
    @State private var renaming: LibrarySignature?
    @State private var newName = ""
    @State private var deleting: LibrarySignature?
    /// The one just deleted, with who used it, for Undo.
    @State private var deleted: (signature: LibrarySignature, users: [SignatureAddress])?
    @State private var action = SettingsAction()

    var body: some View {
        Form {
            if store.hub?.has(MailCapability.signatureLibrary) != true {
                Section {
                    Text("Update your Hub to keep one list of signatures. Until then, each address has its own under Identities.")
                        .foregroundStyle(.secondary)
                }
            } else {
                Section {
                    SettingsExplainer("Write a signature once and choose which of your addresses use it.")
                    SettingsFieldError(message: action.error)
                    if let deleted {
                        HStack {
                            Text("The signature “\(deleted.signature.name)” was deleted.")
                            Spacer()
                            Button("Undo") { restore() }
                        }
                    }
                }
                switch data {
                case .loading: SettingsPaneLoading()
                case .failed(let m): SettingsLoadFailed(message: m) { await load() }
                case .loaded(let d): list(d)
                }
            }
        }
        .formStyle(.grouped)
        .task { await load() }
        .sheet(item: $editing) { draft in
            SignatureSheet(draft: draft, data: data.value ?? SignatureData()) { await load() }
        }
        .alert("Rename Signature", isPresented: Binding(get: { renaming != nil }, set: { if !$0 { renaming = nil } }), presenting: renaming) { sg in
            TextField("Name", text: $newName)
            Button("Rename") {
                let name = newName.trimmingCharacters(in: .whitespaces)
                guard !name.isEmpty else { return }
                action.run(fallback: String(localized: "The signature wasn’t saved. Try again.")) {
                    _ = try await store.api.updateSignature(sg.id, name: name)
                    await load()
                }
            }
            Button("Cancel", role: .cancel) {}
        }
        .confirmationDialog("Delete the signature “\(deleting?.name ?? "")”?", isPresented: Binding(get: { deleting != nil }, set: { if !$0 { deleting = nil } }), presenting: deleting) { sg in
            Button("Delete Signature", role: .destructive) { delete(sg) }
        } message: { sg in
            Text(SignatureLibraryRules.deleteMessage(sg.id, in: data.value?.addresses ?? []))
        }
    }

    @ViewBuilder private func list(_ d: SignatureData) -> some View {
        if d.library.isEmpty {
            Section {
                ContentUnavailableView {
                    Label("No Signatures Yet", systemImage: "signature")
                } description: {
                    Text("Create your first one and choose which addresses use it.")
                } actions: {
                    newMenu(d, label: Text("Create a Signature")).fixedSize()
                }
                .frame(maxWidth: .infinity)
            }
        } else {
            Section {
                ForEach(d.library) { sg in row(sg, d) }
                HStack {
                    Spacer()
                    Button("Draw…", systemImage: "signature") { editing = SignatureDraft(start: .handwritten, data: d, userName: store.user?.name ?? "", drawFirst: true) }
                    newMenu(d, label: Text("New Signature")).fixedSize()
                }
            }
        }
    }

    private func newMenu(_ d: SignatureData, label: Text) -> some View {
        Menu {
            ForEach(SignatureStart.allCases) { start in
                Button(start.label) { editing = SignatureDraft(start: start, data: d, userName: store.user?.name ?? "") }
            }
        } label: {
            label
        }
        .accessibilityIdentifier("signatures.new")
    }

    private func row(_ sg: LibrarySignature, _ d: SignatureData) -> some View {
        HStack(spacing: 12) {
            Button { editing = SignatureDraft(sg, data: d) } label: {
                SignatureThumbnail(html: sg.html, api: store.api)
                    .frame(width: 190, height: 64)
            }
            .buttonStyle(.plain)
            .accessibilityLabel(Text("Edit \(sg.name)"))
            VStack(alignment: .leading, spacing: 2) {
                Text(sg.name).fontWeight(.medium)
                Text(SignatureLibraryRules.usedByText(sg.id, in: d.addresses))
                    .font(.callout)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            Spacer(minLength: 8)
            Button("Edit") { editing = SignatureDraft(sg, data: d) }
            Menu {
                Button("Rename…") { newName = sg.name; renaming = sg }
                Button("Duplicate") { duplicate(sg, d) }
                Divider()
                Button("Delete…", role: .destructive) { deleting = sg }
            } label: {
                Image(systemName: "ellipsis")
            }
            .menuIndicator(.hidden)
            .fixedSize()
            .help("More")
        }
    }

    private func load() async {
        do { data = .loaded(try await SignatureData.load(store.api)) } catch { data = .failed(SettingsErrorText.describe(error)) }
    }

    private func duplicate(_ sg: LibrarySignature, _ d: SignatureData) {
        action.run(fallback: String(localized: "The signature wasn’t saved. Try again.")) {
            _ = try await store.api.createSignature(name: SignatureLibraryRules.freeName(String(localized: "\(sg.name) copy"), in: d.library), html: sg.html)
            await load()
        }
    }

    private func delete(_ sg: LibrarySignature) {
        let users = SignatureLibraryRules.users(of: sg.id, in: data.value?.addresses ?? [])
        action.run(fallback: String(localized: "The signature wasn’t deleted. Try again.")) {
            try await store.api.deleteSignature(sg.id)
            deleted = (sg, users)
            await load()
        }
    }

    private func restore() {
        guard let last = deleted else { return }
        action.run(fallback: String(localized: "The signature wasn’t restored. Try again.")) {
            try await store.api.restoreSignature(last.signature, users: last.users)
            deleted = nil
            await load()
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

/// What the editor sheet starts with.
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

    init(start: SignatureStart, data: SignatureData, userName: String, drawFirst: Bool = false, assign: (ID, SignatureUse)? = nil) {
        name = SignatureLibraryRules.freeName(start.name, in: data.library)
        html = start.html(userName: userName)
        self.drawFirst = drawFirst || start == .handwritten
        for a in data.addresses { uses[a.id] = SignatureUses(new: assign?.0 == a.id && assign?.1 == .new, reply: assign?.0 == a.id && assign?.1 == .reply) }
    }
}

/// A small, true picture of a signature on white paper.
struct SignatureThumbnail: View {
    let html: String
    let api: APIClient
    @State private var holder = Holder()

    var body: some View {
        Host(webView: holder.controller(html: html, api: api).webView)
            .allowsHitTesting(false)
            .background(.white)
            .clipShape(RoundedRectangle(cornerRadius: 8))
            .overlay(RoundedRectangle(cornerRadius: 8).strokeBorder(.separator))
            .overlay {
                if SignatureHTML.isEmpty(html) { Text("Empty").font(.caption).foregroundStyle(Color(white: 0.45)) }
            }
            .onChange(of: html) { holder.controller(html: html, api: api).load(html) }
    }

    private struct Host: NSViewRepresentable {
        let webView: NSView
        func makeNSView(context: Context) -> NSView { webView }
        func updateNSView(_ nsView: NSView, context: Context) {}
    }

    @MainActor
    final class Holder {
        private var made: SignatureEditorController?

        func controller(html: String, api: APIClient) -> SignatureEditorController {
            if let made { return made }
            let c = SignatureEditorController(html: html, pictures: false, editable: false, fontSize: 11, paper: true, thumbnail: true,
                                              loadPicture: { id in try await api.uploadData(id) })
            made = c
            return c
        }
    }
}

/// One signature: its name, its text (with pictures and handwriting) and which addresses use it.
struct SignatureSheet: View {
    let draft: SignatureDraft
    let data: SignatureData
    var saved: () async -> Void
    @Environment(SettingsStore.self) private var store
    @Environment(\.dismiss) private var dismiss
    @State private var name = ""
    @State private var editor: SignatureEditorModel?
    @State private var uses: [ID: SignatureUses] = [:]
    @State private var action = SettingsAction()
    @State private var newID = SettingsID.new("sig")

    private var changed: Bool {
        draft.existing == nil || name != draft.name || uses != draft.uses || editor?.edited == true
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(draft.existing == nil ? "New Signature" : "Edit Signature").font(.headline)
            if uses.values.filter(\.any).count > 1 {
                Text("Changes apply everywhere this signature is used.")
                    .font(.callout)
                    .foregroundStyle(.secondary)
            }
            TextField("Name", text: $name, prompt: Text("Signature name")).labelsHidden()
            if let editor {
                SignatureEditorView(model: editor, minHeight: 150)
                    .frame(height: 200)
                if let e = editor.error { SettingsFieldError(message: e) }
            }
            if !data.addresses.isEmpty {
                HStack {
                    Text("Used by").fontWeight(.semibold)
                    Spacer()
                    Button("Use for All Addresses") {
                        for a in data.addresses { uses[a.id] = SignatureUses(new: true, reply: true) }
                    }
                    .buttonStyle(.link)
                    .disabled(data.addresses.allSatisfy { uses[$0.id] == SignatureUses(new: true, reply: true) })
                }
                ScrollView {
                    Grid(alignment: .leading, horizontalSpacing: 16, verticalSpacing: 8) {
                        ForEach(data.addresses) { a in
                            GridRow {
                                Text(a.email).lineLimit(1).truncationMode(.middle).frame(maxWidth: .infinity, alignment: .leading)
                                Toggle("New mail", isOn: binding(a.id, \.new))
                                Toggle("Replies and forwards", isOn: binding(a.id, \.reply))
                            }
                        }
                    }
                }
                .frame(maxHeight: min(CGFloat(data.addresses.count) * 26, 156))
            }
            SettingsFieldError(message: action.error)
            HStack {
                Spacer()
                Button("Cancel", role: .cancel) { dismiss() }.keyboardShortcut(.cancelAction)
                Button("Save") { save() }
                    .keyboardShortcut(.defaultAction)
                    .disabled(!changed || action.busy || editor?.uploading == true)
            }
        }
        .padding(16)
        .frame(width: 580)
        .onAppear {
            guard editor == nil else { return }
            name = draft.name
            uses = draft.uses
            let model = SignatureEditorModel(html: draft.html, api: store.api, placeholder: String(localized: "Write your signature"), paper: true)
            editor = model
            if draft.drawFirst {
                model.drawingGoesFirst = true
                // Once the sheet is up.
                Task { try? await Task.sleep(for: .milliseconds(500)); model.drawing = true }
            }
        }
    }

    private func binding(_ id: ID, _ key: WritableKeyPath<SignatureUses, Bool>) -> Binding<Bool> {
        Binding(get: { uses[id]?[keyPath: key] ?? false }, set: { v in
            var u = uses[id] ?? SignatureUses()
            u[keyPath: key] = v
            uses[id] = u
        })
    }

    private func save() {
        guard let editor else { return }
        let trimmed = name.trimmingCharacters(in: .whitespaces)
        action.run(fallback: String(localized: "The signature wasn’t saved. Try again.")) {
            try await store.api.saveSignature(draft.existing, newID: newID, name: trimmed.isEmpty ? String(localized: "Signature") : trimmed,
                                              html: editor.html, uses: uses, addresses: data.addresses)
            await saved()
            dismiss()
        }
    }
}

/// On an address: two pickers over the library ("None", "New Signature…") and the placement.
struct AddressSignaturePickers: View {
    var identity: SettingsIdentity
    var onChange: () async -> Void
    @Environment(SettingsStore.self) private var store
    @State private var data = SignatureData()
    @State private var editing: SignatureDraft?
    @State private var action = SettingsAction()

    private static let new = " new"

    var body: some View {
        Group {
            picker("Signature for new mail", .new)
            picker("For replies and forwards", .reply)
            Picker("In replies, put the signature", selection: Binding(get: { identity.signatureSet.placement }, set: { v in
                assign { _ = try await store.api.assignSignature(identity.id, placement: v) }
            })) {
                Text("Above the quoted text").tag(SignaturePlacement.above)
                Text("Below the quoted text").tag(SignaturePlacement.below)
            }
            SettingsFieldError(message: action.error)
        }
        .task(id: identity) { await load() }
        .sheet(item: $editing) { draft in
            SignatureSheet(draft: draft, data: data) {
                await load()
                await onChange()
            }
        }
    }

    private func picker(_ title: LocalizedStringKey, _ use: SignatureUse) -> some View {
        let current = SignatureAddress(identity).assigned(use)
        return Picker(title, selection: Binding(get: { data.library.contains { $0.id == current } ? current : "" }, set: { id in
            if id == Self.new {
                editing = SignatureDraft(start: .closing, data: data, userName: store.user?.name ?? "", assign: (identity.id, use))
            } else {
                assign { _ = try await store.api.assignSignature(identity.id, new: use == .new ? id : nil, reply: use == .reply ? id : nil) }
            }
        })) {
            Text("None").tag("")
            ForEach(data.library) { s in Text(s.name).tag(s.id) }
            Divider()
            Text("New Signature…").tag(Self.new)
        }
    }

    private func assign(_ work: @escaping @MainActor () async throws -> Void) {
        action.run(fallback: String(localized: "That wasn’t saved. Try again.")) {
            try await work()
            await onChange()
        }
    }

    private func load() async {
        if let next = try? await SignatureData.load(store.api) { data = next }
    }
}
