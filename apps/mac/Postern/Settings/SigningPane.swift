import PosternKit
import SwiftUI
import UniformTypeIdentifiers

/// Settings ▸ Digital Signatures: add a certificate file once, and mail from its address is
/// signed on every device (docs/dev/SMIME.md).
struct SigningPane: View {
    @Environment(SettingsStore.self) private var store
    @State private var model: SmimeSettingsModel?

    var body: some View {
        Group {
            if let model { SigningForm(model: model) } else { SettingsPaneLoading() }
        }
        .task {
            let m = SmimeSettingsModel(api: store.api)
            model = m
            await m.load()
        }
    }
}

private struct PickedCertificate: Identifiable {
    let id = UUID()
    var name: String
    var data: Data
}

private struct SigningForm: View {
    @Bindable var model: SmimeSettingsModel
    @State private var choosing = false
    @State private var picked: PickedCertificate?
    @State private var removing: SmimeCertificate?

    var body: some View {
        Form {
            Section {
                SettingsExplainer("Add your certificate file once, and your mail from that address is signed on all your devices, so people can see it really came from you.")
                SettingsFieldError(message: model.changeError)
            }
            switch model.phase {
            case .loading: SettingsPaneLoading()
            case .failed(let m): SettingsLoadFailed(message: m) { await model.load() }
            case .loaded:
                ForEach(model.certificates) { c in section(c) }
                Section {
                    Button("Add Certificate…") { choosing = true }
                        .accessibilityIdentifier("signing.add")
                } footer: {
                    Text("A .p12 or .pfx file from your certificate provider, and its password.")
                }
            }
        }
        .formStyle(.grouped)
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
        .confirmationDialog("Remove this certificate?", isPresented: Binding(get: { removing != nil }, set: { if !$0 { removing = nil } }), presenting: removing) { c in
            Button("Remove Certificate", role: .destructive) { Task { await model.remove(c) } }
        } message: { c in
            Text("Mail from \(c.emails.joined(separator: ", ")) won't be signed any more, on any device.")
        }
    }

    private func section(_ c: SmimeCertificate) -> some View {
        Section(c.emails.joined(separator: ", ")) {
            LabeledContent("Name", value: c.name)
            LabeledContent("Issued by", value: c.issuer)
            if let until = c.notAfter {
                LabeledContent("Valid until", value: until.formatted(date: .long, time: .omitted))
            }
            if let warning = c.expiryWarning() {
                Label(warning, systemImage: "exclamationmark.triangle.fill")
                    .foregroundStyle(c.expired ? .red : .orange)
            }
            Toggle("Sign my messages", isOn: Binding(get: { c.signByDefault }, set: { on in Task { await model.setSignByDefault(c, on) } }))
                .disabled(c.expired)
            Button("Remove…", role: .destructive) { removing = c }
        }
    }
}

private struct CertificatePasswordSheet: View {
    let model: SmimeSettingsModel
    let file: PickedCertificate
    @Environment(\.dismiss) private var dismiss
    @State private var password = ""

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("Certificate Password").font(.headline)
            Text(file.name).foregroundStyle(.secondary)
            SecureField("Password", text: $password)
                .textFieldStyle(.roundedBorder)
                .onSubmit(add)
            SettingsFieldError(message: model.addError)
            HStack {
                if model.busy { ProgressView().controlSize(.small) }
                Spacer()
                Button("Cancel", role: .cancel) { dismiss() }
                    .keyboardShortcut(.cancelAction)
                Button("Add", action: add)
                    .keyboardShortcut(.defaultAction)
                    .disabled(model.busy)
            }
        }
        .padding(20)
        .frame(width: 380)
    }

    private func add() {
        guard !model.busy else { return }
        Task { if await model.add(file: file.data, password: password) { dismiss() } }
    }
}
