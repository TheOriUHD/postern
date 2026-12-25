import PosternKit
import QuickLook
import SwiftUI
import UIKit

/// Mailboxes ▸ Attachments: every file across the mailboxes, newest first, filtered by kind,
/// sender and file name. Tap for Quick Look; Share, Save to Files, Forward and Show Message
/// from the menu.
struct AttachmentsView: View {
    let model: MailModel
    /// A phone moves to the conversation by itself.
    let showConversation: () -> Void
    @State private var files: AttachmentListStore
    @State private var preview: URL?
    @State private var busy: Set<ID> = []
    @State private var sharing: SharedFile?
    @State private var exporting: SharedFile?

    struct SharedFile: Identifiable {
        let url: URL
        var id: URL { url }
    }

    init(model: MailModel, showConversation: @escaping () -> Void) {
        self.model = model
        self.showConversation = showConversation
        _files = State(initialValue: AttachmentListStore(api: model.store.api))
    }

    private var api: APIClient { model.store.api }

    var body: some View {
        @Bindable var files = files
        List {
            Section {
                Picker("Kind", selection: $files.filter.kind) {
                    ForEach(AttachmentKind.filters) { k in Text(Self.title(k)).tag(k) }
                }
                .pickerStyle(.menu)
                TextField("From", text: $files.filter.from, prompt: Text("Sender’s name or address"))
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
            }
            Section {
                ForEach(files.items) { item in
                    Button { open(item) } label: {
                        AttachmentRow(item: item, api: api, busy: busy.contains(item.id))
                    }
                    .foregroundStyle(.primary)
                    .contextMenu { menu(item) }
                    .swipeActions(edge: .trailing) {
                        Button("Share", systemImage: "square.and.arrow.up") { share(item) }.tint(.accentColor)
                    }
                    .onAppear { if item.id == files.items.last?.id { Task { await files.loadMore() } } }
                }
                if files.isLoadingMore { ProgressView().frame(maxWidth: .infinity).listRowSeparator(.hidden) }
            }
        }
        .listStyle(.insetGrouped)
        .overlay { emptyState }
        .navigationTitle("Attachments")
        .searchable(text: $files.filter.q, prompt: "File name")
        .refreshable { await files.load() }
        .quickLookPreview($preview)
        .sheet(item: $sharing) { f in ActivitySheet(items: [f.url]).presentationDetents([.medium, .large]) }
        .sheet(item: $exporting) { f in ExportPicker(url: f.url) }
        .task(id: files.filter) {
            // Typing waits for a pause.
            if files.loaded { try? await Task.sleep(for: .milliseconds(300)) }
            guard !Task.isCancelled else { return }
            await files.load()
        }
    }

    @ViewBuilder
    private var emptyState: some View {
        if !files.loaded {
            ProgressView()
        } else if let error = files.error, files.items.isEmpty {
            ContentUnavailableView {
                Label("Couldn’t load attachments", systemImage: "exclamationmark.triangle")
            } description: {
                Text(error)
            } actions: {
                Button("Try Again") { Task { await files.load() } }
            }
        } else if files.items.isEmpty {
            ContentUnavailableView("No attachments", systemImage: "paperclip",
                                   description: Text("Files sent to you show up here once their mail is on the Hub."))
        }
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
    private func menu(_ item: AttachmentListItem) -> some View {
        Button("Quick Look", systemImage: "eye") { open(item) }
        Button("Share", systemImage: "square.and.arrow.up") { share(item) }
        Button("Save to Files", systemImage: "folder") { withFile(item) { exporting = SharedFile(url: $0) } }
        Button("Forward", systemImage: "arrowshape.turn.up.right") { forward(item) }
        Button("Show Message", systemImage: "envelope") {
            model.openThread = item.threadId
            showConversation()
        }
    }

    // MARK: Actions

    private func open(_ item: AttachmentListItem) { withFile(item) { preview = $0 } }
    private func share(_ item: AttachmentListItem) { withFile(item) { sharing = SharedFile(url: $0) } }

    /// Downloads the file once into the same temporary folder the conversation uses.
    private func withFile(_ item: AttachmentListItem, _ then: @escaping (URL) -> Void) {
        guard !busy.contains(item.id) else { return }
        busy.insert(item.id)
        Task {
            defer { busy.remove(item.id) }
            do {
                let folder = FileManager.default.temporaryDirectory.appendingPathComponent("attachments/\(item.id)", isDirectory: true)
                // The name comes from the mail: keep only its last part.
                let name = (item.filename as NSString).lastPathComponent
                let url = folder.appendingPathComponent(name.isEmpty || name == ".." || name == "." ? "attachment" : name)
                if !FileManager.default.fileExists(atPath: url.path) {
                    let data = try await api.attachmentData(item.id)
                    try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
                    try data.write(to: url)
                }
                then(url)
            } catch {
                model.toasts.show(String(localized: "Couldn’t open the attachment: \(error.localizedDescription)"))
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
                model.open(draft: draft.id)
            } catch {
                model.toasts.show(String(localized: "Couldn’t forward \(item.filename): \(error.localizedDescription)"))
            }
        }
    }
}

/// One file: picture or icon, name, size, sender, date and the message's subject.
private struct AttachmentRow: View {
    let item: AttachmentListItem
    let api: APIClient
    let busy: Bool
    @State private var thumb: UIImage?

    var body: some View {
        HStack(spacing: 12) {
            ZStack {
                RoundedRectangle(cornerRadius: 8).fill(Color(uiColor: .tertiarySystemFill))
                if let thumb {
                    Image(uiImage: thumb).resizable().aspectRatio(contentMode: .fill).frame(width: 48, height: 48).background(.white).clipShape(RoundedRectangle(cornerRadius: 8))
                } else {
                    Image(systemName: symbol).font(.title3).foregroundStyle(.secondary)
                }
                if busy { ProgressView() }
            }
            .frame(width: 48, height: 48)
            VStack(alignment: .leading, spacing: 2) {
                HStack {
                    Text(item.filename.isEmpty ? String(localized: "Attachment") : item.filename)
                        .font(.subheadline.weight(.semibold))
                        .lineLimit(1)
                        .truncationMode(.middle)
                    Spacer(minLength: 4)
                    Text(MailDate.short(item.date)).font(.footnote).foregroundStyle(.secondary)
                }
                Text("\(ByteCountFormatter.string(fromByteCount: item.size, countStyle: .file)) · \(item.from.displayName)")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
                Text(item.subject.isEmpty ? String(localized: "(no subject)") : item.subject)
                    .font(.footnote)
                    .foregroundStyle(.tertiary)
                    .lineLimit(1)
            }
        }
        .accessibilityElement(children: .combine)
        .task(id: item.id) {
            guard item.kind == .image, thumb == nil else { return }
            if let data = try? await api.attachmentData(item.id, thumbnail: 256), let img = UIImage(data: data) { thumb = img }
        }
    }

    private var symbol: String {
        switch item.kind {
        case .image: "photo"
        case .pdf: "doc.richtext"
        case .document: "doc.text"
        case .spreadsheet: "tablecells"
        case .presentation: "rectangle.on.rectangle"
        case .archive: "doc.zipper"
        case .audio: "waveform"
        case .video: "film"
        case .all, .other: "doc"
        }
    }
}

/// The share sheet for a downloaded file.
private struct ActivitySheet: UIViewControllerRepresentable {
    let items: [Any]
    func makeUIViewController(context: Context) -> UIActivityViewController { UIActivityViewController(activityItems: items, applicationActivities: nil) }
    func updateUIViewController(_ vc: UIActivityViewController, context: Context) {}
}

/// Files' "Save" picker: a copy goes where the user chooses.
private struct ExportPicker: UIViewControllerRepresentable {
    let url: URL
    func makeUIViewController(context: Context) -> UIDocumentPickerViewController { UIDocumentPickerViewController(forExporting: [url], asCopy: true) }
    func updateUIViewController(_ vc: UIDocumentPickerViewController, context: Context) {}
}
