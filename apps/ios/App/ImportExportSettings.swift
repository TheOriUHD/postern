import PosternKit
import SwiftUI
import UniformTypeIdentifiers

/// Settings → Import and Export: bring old mail in from .mbox and .eml files (Apple Mail,
/// Thunderbird, Google Takeout), and save a folder as one .mbox file.
struct ImportExportSettings: View {
    let model: SettingsModel
    @State private var importMailbox: ID?
    @State private var importFolder: ID?
    @State private var exportMailbox: ID?
    @State private var exportFolder: ID?
    @State private var choosing = false
    @State private var progress: ImportUploader.Progress?
    @State private var result: String?
    @State private var error: String?
    @State private var importTask: Task<Void, Never>?
    @State private var exporting = false
    @State private var exported: FileToExport?
    @State private var exportName = ""
    @State private var exportResult: String?
    @State private var exportError: String?

    private static let mbox = UTType(filenameExtension: "mbox") ?? .data
    private static let eml = UTType(filenameExtension: "eml") ?? .data

    private var store: MailStore { model.store }

    private func folders(_ mailbox: ID?) -> [Folder] {
        guard let mailbox else { return [] }
        return store.folders.filter { $0.mailboxId == mailbox && $0.selectable }
            .sorted { ($0.role == .inbox ? 0 : 1, $0.path.localizedLowercase) < ($1.role == .inbox ? 0 : 1, $1.path.localizedLowercase) }
    }

    var body: some View {
        Form {
            Section {
                picker("Mailbox", mailbox: $importMailbox, folder: $importFolder)
                if let p = progress, p.phase != .done {
                    VStack(alignment: .leading, spacing: 6) {
                        ProgressView(value: p.fraction) {
                            Text(p.phase == .uploading ? String(localized: "Uploading…") : String(localized: "Importing…"))
                        } currentValueLabel: {
                            if p.phase == .importing, let total = p.total {
                                Text("\((p.imported + p.failed).formatted()) of \(total.formatted()) messages")
                            } else {
                                Text("\(ByteCountFormatter.string(fromByteCount: p.bytesSent, countStyle: .file)) of \(ByteCountFormatter.string(fromByteCount: p.bytesTotal, countStyle: .file))")
                            }
                        }
                        Button("Stop", role: .destructive) { importTask?.cancel() }
                    }
                } else {
                    Button("Choose Files…", systemImage: "doc.badge.plus") { choosing = true }
                        .disabled(importFolder == nil)
                }
                if let result { Label(result, systemImage: "checkmark.circle.fill").foregroundStyle(.green) }
                if let error { Text(error).foregroundStyle(.red).font(.footnote) }
            } header: {
                Text("Import")
            } footer: {
                VStack(alignment: .leading, spacing: 8) {
                    Text("Bring in mail you kept elsewhere. Pick .mbox or .eml files, several at once if you like. Imported messages are stored in the folder you pick, in the mailbox itself, so they show up on every device.")
                    Text("From Apple Mail, use Mailbox > Export Mailbox and pick the folder it saves.")
                    Text(ImportUploader.outlookHint)
                }
            }
            Section {
                picker("Mailbox", mailbox: $exportMailbox, folder: $exportFolder)
                Button {
                    export()
                } label: {
                    HStack {
                        Label("Export…", systemImage: "square.and.arrow.up")
                        if exporting { Spacer(); ProgressView() }
                    }
                }
                .disabled(exportFolder == nil || exporting)
                if let exportResult { Label(exportResult, systemImage: "checkmark.circle.fill").foregroundStyle(.green) }
                if let exportError { Text(exportError).foregroundStyle(.red).font(.footnote) }
            } header: {
                Text("Export")
            } footer: {
                Text("Saves every message of the folder in one .mbox file, which Apple Mail, Thunderbird and other apps can import.")
            }
        }
        .navigationTitle("Import and Export")
        .navigationBarTitleDisplayMode(.inline)
        .fileImporter(isPresented: $choosing, allowedContentTypes: [Self.mbox, Self.eml, .folder, .data], allowsMultipleSelection: true) { r in
            if case .success(let urls) = r, !urls.isEmpty { startImport(urls) }
        }
        .fileExporter(isPresented: Binding(get: { exported != nil }, set: { if !$0 { exported = nil } }), document: exported, contentType: Self.mbox, defaultFilename: exportName) { r in
            switch r {
            case .success(let url): exportResult = String(localized: "Saved \(url.lastPathComponent)")
            case .failure(let e): exportError = e.localizedDescription
            }
        }
        .onAppear {
            if importMailbox == nil { importMailbox = store.mailboxes.first?.id; importFolder = folders(importMailbox).first?.id }
            if exportMailbox == nil { exportMailbox = store.mailboxes.first?.id; exportFolder = folders(exportMailbox).first?.id }
        }
        .onDisappear { importTask?.cancel() }
    }

    @ViewBuilder
    private func picker(_ title: LocalizedStringKey, mailbox: Binding<ID?>, folder: Binding<ID?>) -> some View {
        Picker(title, selection: mailbox) {
            ForEach(store.mailboxes) { mb in Text(mb.email).tag(Optional(mb.id)) }
        }
        .onChange(of: mailbox.wrappedValue) { _, m in folder.wrappedValue = folders(m).first?.id }
        Picker("Folder", selection: folder) {
            ForEach(folders(mailbox.wrappedValue)) { f in Text(f.shownPath).tag(Optional(f.id)) }
        }
        .disabled(folders(mailbox.wrappedValue).isEmpty)
    }

    private func startImport(_ files: [URL]) {
        guard let folder = importFolder else { return }
        let api = store.api
        result = nil
        error = nil
        importTask = Task {
            let scoped = files.map { $0.startAccessingSecurityScopedResource() }
            defer { for (u, ok) in zip(files, scoped) where ok { u.stopAccessingSecurityScopedResource() } }
            do {
                let r = try await ImportUploader(api: api).run(files: files, folderId: folder) { p in
                    Task { @MainActor in progress = p }
                }
                progress = nil
                if let e = r.error, r.imported == 0 {
                    error = e
                } else {
                    result = r.failed > 0
                        ? String(localized: "Imported \(r.imported) messages (\(r.failed) failed)")
                        : String(localized: "Imported \(r.imported) messages")
                }
            } catch is CancellationError {
                progress = nil
                result = String(localized: "Import stopped.")
            } catch let e as APIError where e.isNotFound {
                progress = nil
                error = String(localized: "Your Hub doesn’t import mail yet. Update it to the latest version.")
            } catch {
                progress = nil
                self.error = error.localizedDescription
            }
        }
    }

    private func export() {
        guard let folder = exportFolder, let f = store.folders.first(where: { $0.id == folder }) else { return }
        let api = store.api
        exporting = true
        exportResult = nil
        exportError = nil
        Task {
            defer { exporting = false }
            do {
                let url = try await api.folderExportURL(folderId: folder)
                let name = MessageExport.fileName(subject: f.name, ext: "mbox")
                let dest = try MessageFiles.folder().appendingPathComponent(name)
                try await api.download(url, to: dest)
                exportName = (name as NSString).deletingPathExtension
                exported = FileToExport(url: dest)
            } catch let e as APIError where e.isNotFound {
                exportError = String(localized: "Your Hub doesn’t export folders yet. Update it to the latest version.")
            } catch {
                exportError = error.localizedDescription
            }
        }
    }
}
