import AppKit
import PosternKit
import SwiftUI
import UniformTypeIdentifiers

/// Settings ▸ Import and Export: bring old mail in from .mbox and .eml files (Apple Mail,
/// Thunderbird, Google Takeout), and save a folder as one .mbox file.
struct ImportExportPane: View {
    @Environment(AppSession.self) private var session
    @State private var importMailbox: ID?
    @State private var importFolder: ID?
    @State private var exportMailbox: ID?
    @State private var exportFolder: ID?
    @State private var progress: ImportUploader.Progress?
    @State private var result: String?
    @State private var error: String?
    @State private var importTask: Task<Void, Never>?
    @State private var exporting = false
    @State private var exportResult: URL?
    @State private var exportError: String?

    private var store: MailStore? { session.store }
    private var mailboxes: [Mailbox] { store?.mailboxes ?? [] }

    private func folders(_ mailbox: ID?) -> [Folder] {
        guard let mailbox else { return [] }
        return (store?.folders ?? []).filter { $0.mailboxId == mailbox && $0.selectable }
            .sorted { ($0.role == .inbox ? 0 : 1, $0.path.localizedLowercase) < ($1.role == .inbox ? 0 : 1, $1.path.localizedLowercase) }
    }

    var body: some View {
        Form {
            Section {
                SettingsExplainer("Bring in mail you kept elsewhere, or take a copy of a folder with you. Imported messages are stored in the folder you pick, in the mailbox itself, so they show up on every device.")
            }
            Section("Import") {
                picker("Mailbox", mailbox: $importMailbox, folder: $importFolder)
                HStack {
                    if let p = progress, p.phase != .done {
                        ProgressView(value: p.fraction) {
                            Text(p.phase == .uploading ? String(localized: "Uploading…") : String(localized: "Importing…"))
                        } currentValueLabel: {
                            if p.phase == .importing, let total = p.total {
                                Text("\((p.imported + p.failed).formatted()) of \(total.formatted()) messages")
                            } else {
                                Text("\(ByteCountFormatter.string(fromByteCount: p.bytesSent, countStyle: .file)) of \(ByteCountFormatter.string(fromByteCount: p.bytesTotal, countStyle: .file))")
                            }
                        }
                        Button("Stop") { importTask?.cancel() }
                    } else {
                        Text("Pick .mbox or .eml files. You can choose several at once.")
                            .foregroundStyle(.secondary)
                        Spacer()
                        Button("Choose Files…") { chooseFiles() }
                            .disabled(importFolder == nil)
                            .accessibilityIdentifier("import.choose")
                    }
                }
                Text("From Apple Mail, use Mailbox > Export Mailbox and pick the folder it saves.")
                    .font(.footnote).foregroundStyle(.secondary)
                Text(ImportUploader.outlookHint).font(.footnote).foregroundStyle(.secondary)
                if let result { Label(result, systemImage: "checkmark.circle.fill").foregroundStyle(.green) }
                SettingsFieldError(message: error)
            }
            Section("Export") {
                picker("Mailbox", mailbox: $exportMailbox, folder: $exportFolder)
                HStack {
                    Text("Saves every message of the folder in one .mbox file, which Apple Mail, Thunderbird and other apps can import.")
                        .foregroundStyle(.secondary)
                    Spacer()
                    if exporting { ProgressView().controlSize(.small) }
                    Button("Export…") { export() }
                        .disabled(exportFolder == nil || exporting)
                        .accessibilityIdentifier("export.save")
                }
                if let exportResult {
                    HStack {
                        Label("Saved \(exportResult.lastPathComponent)", systemImage: "checkmark.circle.fill").foregroundStyle(.green)
                        Button("Show in Finder") { NSWorkspace.shared.activateFileViewerSelecting([exportResult]) }
                            .buttonStyle(.link)
                    }
                }
                SettingsFieldError(message: exportError)
            }
        }
        .formStyle(.grouped)
        .onAppear {
            if importMailbox == nil { importMailbox = mailboxes.first?.id; importFolder = folders(importMailbox).first?.id }
            if exportMailbox == nil { exportMailbox = mailboxes.first?.id; exportFolder = folders(exportMailbox).first?.id }
        }
        .onDisappear { importTask?.cancel() }
    }

    @ViewBuilder
    private func picker(_ title: LocalizedStringKey, mailbox: Binding<ID?>, folder: Binding<ID?>) -> some View {
        Picker(title, selection: mailbox) {
            ForEach(mailboxes) { mb in Text(mb.email).tag(Optional(mb.id)) }
        }
        .onChange(of: mailbox.wrappedValue) { _, m in folder.wrappedValue = folders(m).first?.id }
        Picker("Folder", selection: folder) {
            ForEach(folders(mailbox.wrappedValue)) { f in Text(f.shownPath).tag(Optional(f.id)) }
        }
        .disabled(folders(mailbox.wrappedValue).isEmpty)
    }

    private func chooseFiles() {
        let panel = NSOpenPanel()
        panel.allowsMultipleSelection = true
        // Folders too, and any file: Apple Mail exports a folder ending in .mbox, and the files
        // in it and Thunderbird's have no extension. ImportSources says what isn't mail.
        panel.canChooseDirectories = true
        panel.message = String(localized: "Choose .mbox or .eml files, or a folder Apple Mail exported.")
        guard panel.runModal() == .OK, !panel.urls.isEmpty, let folder = importFolder, let api = store?.api else { return }
        let files = panel.urls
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
        guard let folder = exportFolder, let api = store?.api, let f = store?.folders.first(where: { $0.id == folder }) else { return }
        let panel = NSSavePanel()
        panel.nameFieldStringValue = MessageExport.fileName(subject: f.name, ext: "mbox")
        panel.allowedContentTypes = [UTType(filenameExtension: "mbox") ?? .data]
        panel.canCreateDirectories = true
        guard panel.runModal() == .OK, let dest = panel.url else { return }
        exporting = true
        exportResult = nil
        exportError = nil
        Task {
            defer { exporting = false }
            do {
                let url = try await api.folderExportURL(folderId: folder)
                try await api.download(url, to: dest)
                exportResult = dest
            } catch let e as APIError where e.isNotFound {
                exportError = String(localized: "Your Hub doesn’t export folders yet. Update it to the latest version.")
            } catch {
                exportError = error.localizedDescription
            }
        }
    }
}
