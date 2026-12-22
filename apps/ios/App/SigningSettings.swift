import PosternKit
import SwiftUI
import UniformTypeIdentifiers

/// Settings ▸ Digital Signatures: add a certificate file once, and mail from its address is
/// signed on every device (docs/dev/SMIME.md).
struct SigningSettings: View {
    @State private var model: SmimeSettingsModel
    @State private var choosing = false
    @State private var picked: PickedCertificate?
    @State private var removing: SmimeCertificate?

    init(api: APIClient) { _model = State(initialValue: SmimeSettingsModel(api: api)) }

    var body: some View {
        Form {
            switch model.phase {
            case .loading:
                ProgressView().frame(maxWidth: .infinity)
            case .failed(let m):
                Section {
                    Text(m)
                    Button("Try Again") { Task { await model.load() } }
                }
            case .loaded:
                if let error = model.changeError {
                    Section { Text(error).foregroundStyle(.red) }
                }
                ForEach(model.certificates) { c in section(c) }
                Section {
                    Button("Add Certificate…", systemImage: "plus") { choosing = true }
                        .accessibilityIdentifier("signing.add")
                } footer: {
                    Text("Add your certificate file once, and your mail from that address is signed on all your devices, so people can see it really came from you.")
                    + Text(verbatim: "\n\n")
                    + Text("A .p12 or .pfx file from your certificate provider, and its password.")
                }
            }
        }
        .navigationTitle("Digital Signatures")
        .navigationBarTitleDisplayMode(.inline)
        .task { await model.load() }
        .fileImporter(isPresented: $choosing, allowedContentTypes: [.pkcs12]) { result in
            guard case .success(let url) = result else { return }
            model.addError = nil
            if let data = SmimeSettingsModel.read(url) {
                picked = PickedCertificate(name: url.lastPathComponent, data: data)
            } else {
                model.changeError = String(localized: "That file couldn't be read.")
            }
        }
        .sheet(item: $picked) { file in
            CertificatePasswordSheet(model: model, file: file)
        }
    }

    private func section(_ c: SmimeCertificate) -> some View {
        Section {
            LabeledContent("Name", value: c.name)
            LabeledContent("Issued by", value: c.issuer)
            if let until = c.notAfter {
                LabeledContent("Valid until", value: until.formatted(date: .abbreviated, time: .omitted))
            }
            if let warning = c.expiryWarning() {
                Label(warning, systemImage: "exclamationmark.triangle.fill")
                    .foregroundStyle(c.expired ? .red : .orange)
            }
            Toggle("Sign my messages", isOn: Binding(get: { c.signByDefault }, set: { on in Task { await model.setSignByDefault(c, on) } }))
                .disabled(c.expired)
            Button("Remove Certificate", role: .destructive) { removing = c }
                .confirmationDialog("Remove this certificate?", isPresented: Binding(get: { removing?.id == c.id }, set: { if !$0 { removing = nil } }), titleVisibility: .visible) {
                    Button("Remove Certificate", role: .destructive) { Task { await model.remove(c) } }
                } message: {
                    Text("Mail from \(c.emails.joined(separator: ", ")) won't be signed any more, on any device.")
                }
        } header: {
            Text(c.emails.joined(separator: ", ")).textCase(nil)
        }
    }
}

private struct PickedCertificate: Identifiable {
    let id = UUID()
    var name: String
    var data: Data
}

private struct CertificatePasswordSheet: View {
    let model: SmimeSettingsModel
    let file: PickedCertificate
    @Environment(\.dismiss) private var dismiss
    @State private var password = ""
    @FocusState private var focused: Bool

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    SecureField("Password", text: $password)
                        .focused($focused)
                        .submitLabel(.done)
                        .onSubmit(add)
                } header: {
                    Text(file.name).textCase(nil)
                } footer: {
                    if let error = model.addError { Text(error).foregroundStyle(.red) }
                }
            }
            .navigationTitle("Certificate Password")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel", systemImage: "xmark") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    if model.busy {
                        ProgressView()
                    } else {
                        Button("Add", systemImage: "checkmark", action: add)
                    }
                }
            }
        }
        .presentationDetents([.medium])
        .onAppear { focused = true }
    }

    private func add() {
        guard !model.busy else { return }
        Task { if await model.add(file: file.data, password: password) { dismiss() } }
    }
}
