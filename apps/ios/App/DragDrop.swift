import PosternKit
import SwiftUI
import UniformTypeIdentifiers

/// Files and pictures dropped on a message being written become attachments. Text dropped on
/// the text itself stays text (the text view takes it first).
struct FileDropTarget: ViewModifier {
    let attach: @MainActor (Data, String, String?) -> Void
    @State private var targeted = false

    func body(content: Content) -> some View {
        content
            .onDrop(of: [.fileURL, .image, .movie, .pdf, .data], isTargeted: $targeted) { providers in
                var took = false
                for p in providers {
                    // Plain text and links belong to the text, not the attachments.
                    guard let type = p.registeredContentTypes.first(where: { !$0.conforms(to: .text) && !$0.conforms(to: .url) && $0.conforms(to: .data) }) else { continue }
                    took = true
                    let suggested = p.suggestedName
                    _ = p.loadFileRepresentation(for: type, openInPlace: false) { url, _, _ in
                        guard let url, let data = try? Data(contentsOf: url) else { return }
                        var name = url.lastPathComponent
                        if let suggested, !suggested.isEmpty, (name as NSString).pathExtension.isEmpty || name.hasPrefix(".") {
                            name = suggested + (type.preferredFilenameExtension.map { ".\($0)" } ?? "")
                        }
                        let mime = UTType(filenameExtension: (name as NSString).pathExtension)?.preferredMIMEType ?? type.preferredMIMEType
                        Task { @MainActor in attach(data, name, mime) }
                    }
                }
                return took
            }
            .overlay {
                if targeted {
                    RoundedRectangle(cornerRadius: 16)
                        .strokeBorder(Color.accentColor, style: StrokeStyle(lineWidth: 3, dash: [8, 6]))
                        .background(Color.accentColor.opacity(0.06), in: RoundedRectangle(cornerRadius: 16))
                        .overlay {
                            Label("Drop to attach", systemImage: "paperclip")
                                .font(.headline)
                                .padding(12)
                                .background(.regularMaterial, in: Capsule())
                        }
                        .padding(8)
                        .allowsHitTesting(false)
                }
            }
    }
}

/// An attachment dragged out of a message (to Files, another app, another window): downloaded
/// when it is dropped.
@MainActor
enum AttachmentDrag {
    static func provider(_ a: PosternKit.Attachment, store: MailStore) -> NSItemProvider {
        let provider = NSItemProvider()
        let name = (a.filename as NSString).lastPathComponent
        provider.suggestedName = (name as NSString).deletingPathExtension.isEmpty ? name : (name as NSString).deletingPathExtension
        let type = UTType(filenameExtension: (name as NSString).pathExtension) ?? UTType(mimeType: a.contentType) ?? .data
        let api = store.api
        let id = a.id
        provider.registerFileRepresentation(for: type, visibility: .all, openInPlace: false) { done in
            download(api: api, id: id, name: name, done: Box(done))
        }
        return provider
    }

    private struct Box<T>: @unchecked Sendable {
        let value: T
        init(_ value: T) { self.value = value }
    }

    nonisolated private static func download(api: APIClient, id: ID, name: String, done: Box<(URL?, Bool, Error?) -> Void>) -> Progress {
        let progress = Progress(totalUnitCount: 1)
        Task.detached {
            do {
                let data = try await api.attachmentData(id)
                let folder = FileManager.default.temporaryDirectory.appendingPathComponent("drag/\(UUID().uuidString)", isDirectory: true)
                try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
                let url = folder.appendingPathComponent(name.isEmpty || name == "." || name == ".." ? "attachment" : name)
                try data.write(to: url)
                progress.completedUnitCount = 1
                done.value(url, false, nil)
            } catch {
                done.value(nil, false, error)
            }
        }
        return progress
    }
}
