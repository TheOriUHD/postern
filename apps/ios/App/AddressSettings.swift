import PosternKit
import SwiftUI

/// The addresses you send from and their signatures (Mac AccountPanes, web Settings → Addresses).
@MainActor
@Observable
final class AddressSettingsModel {
    let store: MailStore
    /// The demo has no Hub to save to: changes stay on screen.
    let demo: Bool
    private(set) var identities: [SettingsIdentity] = []
    private(set) var loaded = false
    private(set) var loadError: String?

    init(store: MailStore, demo: Bool) {
        self.store = store
        self.demo = demo
    }

    func load() async {
        do {
            if demo {
                // The demo Hub only knows the addresses mail is sent from.
                let data = try JSONEncoder().encode(store.identities)
                identities = try JSONDecoder().decode([SettingsIdentity].self, from: data)
            } else {
                identities = try await store.api.identities()
            }
            identities.sort { $0.sortOrder < $1.sortOrder }
            loadError = nil
        } catch {
            loadError = String(localized: "Couldn’t load your addresses: \(error.localizedDescription)")
        }
        loaded = true
    }

    /// Saves what changed on one address; gives back the address as the Hub now has it.
    func save(_ original: SettingsIdentity, name: String, replyTo: String, set: SignatureSet) async throws -> SettingsIdentity {
        var next = original
        if demo {
            next.name = name
            next.replyTo = replyTo.isEmpty ? nil : replyTo
            next.signatureSet = set
        } else {
            let nameChanged = name != original.name
            let replyChanged = replyTo != (original.replyTo ?? "")
            if nameChanged || replyChanged {
                next = try await store.api.updateIdentity(original.id, name: nameChanged ? name : nil, replyTo: replyChanged ? replyTo : nil)
            }
            if set != original.signatureSet {
                next = try await store.api.updateSignatures(original.id, set)
            }
            await store.pull()
        }
        if let i = identities.firstIndex(where: { $0.id == next.id }) { identities[i] = next }
        return next
    }
}

struct AddressSettingsList: View {
    @State private var model: AddressSettingsModel

    init(store: MailStore, demo: Bool) {
        _model = State(initialValue: AddressSettingsModel(store: store, demo: demo))
    }

    var body: some View {
        List {
            if let error = model.loadError {
                Section {
                    Label(error, systemImage: "exclamationmark.triangle.fill").foregroundStyle(.red)
                    Button("Try Again") { Task { await model.load() } }
                }
            }
            Section {
                ForEach(model.identities) { i in
                    NavigationLink {
                        IdentitySettingsPage(model: model, identity: i)
                    } label: {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(i.name.isEmpty ? i.email : i.name)
                            if !i.name.isEmpty {
                                Text(i.email).font(.footnote).foregroundStyle(Ink.quiet)
                            }
                            if !model.store.has(MailCapability.signatureLibrary) {
                                Text(summary(i)).font(.footnote).foregroundStyle(Ink.quiet)
                            }
                        }
                    }
                }
            } footer: {
                if !model.identities.isEmpty {
                    if model.store.has(MailCapability.signatureLibrary) {
                        Text("The addresses you send from, each with its own name.")
                    } else {
                        Text("The addresses you send from, each with its own name and signatures.")
                    }
                }
            }
        }
        .overlay {
            if !model.loaded {
                ProgressView()
            } else if model.identities.isEmpty && model.loadError == nil {
                ContentUnavailableView("No Addresses", systemImage: "at", description: Text("Add a mailbox to send mail from its address."))
            }
        }
        .navigationTitle(model.store.has(MailCapability.signatureLibrary) ? Text("Addresses") : Text("Addresses & Signatures"))
        .task { if !model.loaded { await model.load() } }
        #if DEBUG
        .navigationDestination(isPresented: Binding(get: { DevShots.signaturesTarget == "address" && !model.identities.isEmpty }, set: { _ in })) {
            if let first = model.identities.first { IdentitySettingsPage(model: model, identity: first) }
        }
        #endif
        .refreshable { await model.load() }
    }

    private func summary(_ i: SettingsIdentity) -> String {
        switch i.signatureSet.signatures.count {
        case 0: String(localized: "No signature")
        case 1: String(localized: "1 signature")
        default: String(localized: "\(i.signatureSet.signatures.count) signatures")
        }
    }
}

/// One address: its name, reply-to and signatures; saved with Save.
private struct IdentitySettingsPage: View {
    let model: AddressSettingsModel
    @State private var original: SettingsIdentity
    @State private var name: String
    @State private var replyTo: String
    @State private var set: SignatureSet
    @State private var saving = false
    @State private var error: String?
    @State private var editing: String?
    @State private var confirmDiscard = false
    @Environment(\.dismiss) private var dismiss
    @Environment(\.closeSheet) private var closeSheet

    init(model: AddressSettingsModel, identity: SettingsIdentity) {
        self.model = model
        _original = State(initialValue: identity)
        _name = State(initialValue: identity.name)
        _replyTo = State(initialValue: identity.replyTo ?? "")
        _set = State(initialValue: identity.signatureSet)
    }

    private var cleanedReplyTo: String { replyTo.trimmingCharacters(in: .whitespacesAndNewlines) }
    private var cleanedName: String { name.trimmingCharacters(in: .whitespacesAndNewlines) }

    /// The signatures as they will be saved: every one has a name.
    private var cleanedSet: SignatureSet {
        var s = set
        for i in s.signatures.indices where s.signatures[i].name.trimmingCharacters(in: .whitespaces).isEmpty {
            s.signatures[i].name = String(localized: "Signature")
        }
        return s
    }

    private var dirty: Bool {
        cleanedName != original.name || cleanedReplyTo != (original.replyTo ?? "") || set != original.signatureSet
    }

    var body: some View {
        Form {
            if let error {
                Section {
                    Label(error, systemImage: "exclamationmark.triangle.fill")
                        .foregroundStyle(.red)
                }
            }
            Section {
                LabeledContent("Address", value: original.email)
                LabeledContent("Name") {
                    TextField("Name", text: $name, prompt: Text("Your name"))
                        .textContentType(.name)
                        .multilineTextAlignment(.trailing)
                }
                LabeledContent("Reply-to") {
                    TextField("Reply-to", text: $replyTo, prompt: Text("Optional"))
                        .keyboardType(.emailAddress)
                        .textContentType(.emailAddress)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .multilineTextAlignment(.trailing)
                }
            } footer: {
                Text("Replies go to the reply-to address when there is one.")
            }
            if model.store.has(MailCapability.signatureLibrary) {
                AddressSignatureSection(model: model, identity: original) { next in
                    original.signatureSet = next.signatureSet
                    original.signatureHtml = next.signatureHtml
                    set = next.signatureSet
                }
            } else {
            Section {
                ForEach(set.signatures) { s in
                    NavigationLink {
                        editor(s.id)
                    } label: {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(s.name.isEmpty ? String(localized: "Signature") : s.name)
                            let preview = s.preview
                            Text(preview.isEmpty ? String(localized: "Empty") : preview)
                                .font(.footnote)
                                .foregroundStyle(Ink.quiet)
                                .lineLimit(2)
                        }
                    }
                }
                .onDelete { offsets in
                    let gone = offsets.map { set.signatures[$0].id }
                    set.signatures.remove(atOffsets: offsets)
                    if gone.contains(set.newId) { set.newId = "" }
                    if gone.contains(set.replyId) { set.replyId = "" }
                }
                Button("Add Signature", systemImage: "plus") { addSignature() }
            } header: {
                Text("Signatures")
            } footer: {
                Text("Swipe left on a signature to delete it.")
            }
            Section {
                signaturePicker(String(localized: "New messages"), $set.newId)
                signaturePicker(String(localized: "Replies and forwards"), $set.replyId)
            } header: {
                Text("Use")
            }
            Section {
                ChoiceRow("In replies, put the signature", selection: $set.placement) {
                    Text("Above the quoted text").tag(SignaturePlacement.above)
                    Text("Below the quoted text").tag(SignaturePlacement.below)
                }
                .pickerStyle(.inline)
                .labelsHidden()
            } header: {
                Text("In replies, put the signature")
            }
            }
            if model.demo {
                Section {
                } footer: {
                    Text("In the demo, changes aren’t kept.")
                }
            }
        }
        .navigationTitle(original.email)
        .navigationBarTitleDisplayMode(.inline)
        .navigationBarBackButtonHidden(dirty)
        .asksBeforeDiscarding(dirty) { closeSheet?() }
        .navigationDestination(item: $editing) { id in editor(id) }
        .disabled(saving)
        .toolbar {
            if dirty {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { confirmDiscard = true }
                        .confirmationDialog("Discard your changes?", isPresented: $confirmDiscard, titleVisibility: .visible) {
                            Button("Discard Changes", role: .destructive) { dismiss() }
                            Button("Keep Editing", role: .cancel) {}
                        }
                }
            }
            ToolbarItem(placement: .confirmationAction) {
                if saving {
                    ProgressView()
                } else {
                    Button("Save") { Task { await save() } }
                        .disabled(!dirty)
                }
            }
        }
    }

    private func signaturePicker(_ title: String, _ selection: Binding<String>) -> some View {
        ChoiceRow(LocalizedStringKey(title), selection: selection) {
            Text("None").tag("")
            ForEach(set.signatures) { s in
                Text(s.name.isEmpty ? String(localized: "Signature") : s.name).tag(s.id)
            }
        }
    }

    private func editor(_ id: String) -> some View {
        SignatureEditorScreen(name: Binding(get: { signature(id).name }, set: { v in update(id) { $0.name = v } }),
                              html: Binding(get: { signature(id).html }, set: { v in update(id) { $0.html = v } }),
                              api: model.store.api, paper: true)
            .navigationTitle(signature(id).name.isEmpty ? String(localized: "Signature") : signature(id).name)
            .navigationBarTitleDisplayMode(.inline)
    }

    private func signature(_ id: String) -> Signature {
        set.signatures.first { $0.id == id } ?? Signature(id: id, name: "", html: "")
    }

    private func update(_ id: String, _ change: (inout Signature) -> Void) {
        guard let i = set.signatures.firstIndex(where: { $0.id == id }) else { return }
        change(&set.signatures[i])
    }

    private func addSignature() {
        let n = set.signatures.count + 1
        let s = Signature(name: n == 1 ? String(localized: "Signature") : String(localized: "Signature \(n)"), html: "")
        set.signatures.append(s)
        // The first signature is the one for everything until you choose otherwise.
        if set.signatures.count == 1 {
            set.newId = s.id
            set.replyId = s.id
        }
        editing = s.id
    }

    private func save() async {
        if !cleanedReplyTo.isEmpty && !Recipients.isAddress(cleanedReplyTo) {
            error = String(localized: "\(cleanedReplyTo) doesn’t look like an email address.")
            return
        }
        saving = true
        defer { saving = false }
        do {
            let next = try await model.save(original, name: cleanedName, replyTo: cleanedReplyTo, set: cleanedSet)
            original = next
            name = next.name
            replyTo = next.replyTo ?? ""
            set = next.signatureSet
            error = nil
        } catch {
            self.error = String(localized: "That couldn’t be saved: \(error.localizedDescription)")
        }
    }
}
