import AppKit
import PosternKit
import QuickLook
import SwiftUI
import UniformTypeIdentifiers

/// Sidebar ▸ Attachments: every file across the mailboxes, newest first, filtered by kind,
/// sender and file name. Quick Look with Space or a double-click; Open, Save, Forward and
/// Show Message from the context menu. Files go through AttachmentFiles, so they are
/// quarantined like any other attachment.
struct AttachmentsBrowser: View {
    let model: WindowModel
    @State private var files: AttachmentListStore
    @State private var selected: ID?
    @State private var preview: URL?
    @State private var busy: Set<ID> = []

    init(model: WindowModel) {
        self.model = model
        _files = State(initialValue: AttachmentListStore(api: model.store.api))
    }

    private var api: APIClient { model.store.api }

    var body: some View {
        @Bindable var files = files
        VStack(spacing: 0) {
            filterBar(files: $files.filter)
            content
        }
        .quickLookPreview($preview)
        .navigationTitle("Attachments")
        .navigationSubtitle("")
        .task(id: files.filter) {
            // Typing in the fields waits for a pause.
            if files.loaded { try? await Task.sleep(for: .milliseconds(250)) }
            guard !Task.isCancelled else { return }
            await files.load()
        }
    }

    private func filterBar(files filter: Binding<AttachmentFilter>) -> some View {
        HStack(spacing: 8) {
            Picker("Kind", selection: filter.kind) {
                ForEach(AttachmentKind.filters) { k in Text(Self.title(k)).tag(k) }
            }
            .labelsHidden()
            .fixedSize()
            TextField("File name", text: filter.q)
                .textFieldStyle(.roundedBorder)
            TextField("From", text: filter.from)
                .textFieldStyle(.roundedBorder)
                .frame(maxWidth: 140)
        }
        .controlSize(.small)
        .padding(.horizontal, 12)
        .padding(.vertical, 6)
        .background(.bar)
        .overlay(alignment: .bottom) { Divider() }
    }

    static func title(_ k: AttachmentKind) -> String {
        switch k {
        case .all: String(localized: "All Kinds")
        case .image: String(localized: "Images")
        case .pdf: String(localized: "PDFs")
        case .document: String(localized: "Documents")
        case .spreadsheet: String(localized: "Spreadsheets")
        case .presentation: String(localized: "Presentations")
        case .archive: String(localized: "Archives")
        case .audio: String(localized: "Audio")
        case .video: String(localized: "Video")
        case .other: String(localized: "Other")
        }
    }

    @ViewBuilder
    private var content: some View {
        if !files.loaded {
            ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
        } else if let error = files.error, files.items.isEmpty {
            ContentUnavailableView {
                Label("Couldn't Load Attachments", systemImage: "exclamationmark.triangle")
            } description: {
                Text(error)
            } actions: {
                Button("Try Again") { Task { await files.load() } }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        } else if files.items.isEmpty {
            ContentUnavailableView("No Attachments", systemImage: "paperclip",
                                   description: Text("Files sent to you show up here once their mail is on the Hub."))
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        } else {
            List(selection: $selected) {
                ForEach(files.items) { item in
                    AttachmentListRow(item: item, api: api, mailbox: model.store.mailboxes.count > 1 ? model.store.mailbox(item.mailboxId) : nil,
                                      busy: busy.contains(item.id))
                        .tag(item.id)
                        .onAppear { if item.id == files.items.last?.id { Task { await files.loadMore() } } }
                }
                if files.isLoadingMore {
                    HStack { Spacer(); ProgressView().controlSize(.small); Spacer() }.listRowSeparator(.hidden)
                }
            }
            .listStyle(.inset)
            .contextMenu(forSelectionType: ID.self) { ids in
                if let id = ids.first, let item = files.items.first(where: { $0.id == id }) { menu(item) }
            } primaryAction: { ids in
                if let id = ids.first, let item = files.items.first(where: { $0.id == id }) { quickLook(item) }
            }
            .onKeyPress(.space) {
                guard let id = selected, let item = files.items.first(where: { $0.id == id }) else { return .ignored }
                if preview != nil { preview = nil } else { quickLook(item) }
                return .handled
            }
        }
    }

    @ViewBuilder
    private func menu(_ item: AttachmentListItem) -> some View {
        Button("Quick Look", systemImage: "eye") { quickLook(item) }
        Button("Open", systemImage: "arrow.up.forward.app") { withFile(item) { NSWorkspace.shared.open($0) } }
        Divider()
        Button("Save to Downloads", systemImage: "arrow.down.circle") { saveToDownloads(item) }
        Button("Save As…", systemImage: "square.and.arrow.down") { saveAs(item) }
        Divider()
        Button("Forward", systemImage: "arrowshape.turn.up.right") { forward(item) }
        Button("Show Message", systemImage: "envelope") { model.selection = [item.threadId] }
    }

    // MARK: Actions

    private func quickLook(_ item: AttachmentListItem) { withFile(item) { preview = $0 } }

    private func withFile(_ item: AttachmentListItem, _ then: @escaping (URL) -> Void) {
        busy.insert(item.id)
        Task {
            defer { busy.remove(item.id) }
            do { then(try await AttachmentFiles.shared.file(for: item.attachment, api: api)) } catch {
                ToastCenter.shared.show(String(localized: "Couldn't download \(item.filename): \(error.localizedDescription)"))
            }
        }
    }

    private func saveToDownloads(_ item: AttachmentListItem) {
        busy.insert(item.id)
        Task {
            defer { busy.remove(item.id) }
            do {
                let url = try await AttachmentFiles.shared.saveToDownloads(item.attachment, api: api)
                ToastCenter.shared.show(String(localized: "Saved to Downloads"), actionTitle: String(localized: "Show")) {
                    NSWorkspace.shared.activateFileViewerSelecting([url])
                }
            } catch {
                ToastCenter.shared.show(String(localized: "Couldn't save: \(error.localizedDescription)"))
            }
        }
    }

    private func saveAs(_ item: AttachmentListItem) {
        let panel = NSSavePanel()
        panel.nameFieldStringValue = AttachmentFiles.safeName(item.filename)
        guard panel.runModal() == .OK, let dest = panel.url else { return }
        // The copy keeps the quarantine flag of the downloaded file.
        withFile(item) { src in
            try? FileManager.default.removeItem(at: dest)
            do { try FileManager.default.copyItem(at: src, to: dest) } catch {
                ToastCenter.shared.show(String(localized: "Couldn't save: \(error.localizedDescription)"))
            }
        }
    }

    /// A new message with the file attached and "Fwd: <filename>" as its subject.
    private func forward(_ item: AttachmentListItem) {
        busy.insert(item.id)
        Task {
            defer { busy.remove(item.id) }
            do {
                let draft = try await api.draftForwarding(item.attachment)
                await model.store.refreshDrafts()
                model.compose(.init(kind: .draft(id: draft.id)))
            } catch {
                ToastCenter.shared.show(String(localized: "Couldn't forward \(item.filename): \(error.localizedDescription)"))
            }
        }
    }
}

/// One file: thumbnail or icon, name, size, sender, date and the message's subject.
private struct AttachmentListRow: View {
    let item: AttachmentListItem
    let api: APIClient
    let mailbox: Mailbox?
    let busy: Bool
    @State private var thumb: NSImage?

    var body: some View {
        HStack(spacing: 10) {
            ZStack {
                RoundedRectangle(cornerRadius: 6).fill(Color.primary.opacity(0.04))
                if let thumb {
                    Image(nsImage: thumb).resizable().aspectRatio(contentMode: .fill).frame(width: 44, height: 44).background(.white).clipShape(RoundedRectangle(cornerRadius: 6))
                } else {
                    Image(nsImage: NSWorkspace.shared.icon(for: UTType(mimeType: item.contentType) ?? UTType(filenameExtension: (item.filename as NSString).pathExtension) ?? .data))
                        .resizable()
                        .frame(width: 32, height: 32)
                }
                if busy { ProgressView().controlSize(.small) }
            }
            .frame(width: 44, height: 44)
            VStack(alignment: .leading, spacing: 2) {
                HStack {
                    Text(item.filename.isEmpty ? String(localized: "Attachment") : item.filename)
                        .fontWeight(.medium)
                        .lineLimit(1)
                        .truncationMode(.middle)
                    Spacer(minLength: 6)
                    Text(item.date, format: .dateTime.day().month(.abbreviated).year())
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
                HStack(spacing: 4) {
                    if let mailbox { Circle().fill(Color(hex: mailbox.color) ?? .gray).frame(width: 6, height: 6) }
                    Text("\(ByteCountFormatter.string(fromByteCount: item.size, countStyle: .file)) · \(item.from.displayName)")
                        .lineLimit(1)
                }
                .font(.caption)
                .foregroundStyle(.secondary)
                Text(item.subject.isEmpty ? String(localized: "(No Subject)") : item.subject)
                    .font(.caption)
                    .foregroundStyle(.tertiary)
                    .lineLimit(1)
            }
        }
        .padding(.vertical, 3)
        .accessibilityElement(children: .combine)
        .task(id: item.id) {
            guard item.kind == .image, thumb == nil else { return }
            if let data = try? await api.attachmentData(item.id, thumbnail: 256), let img = NSImage(data: data) { thumb = img }
        }
    }
}
