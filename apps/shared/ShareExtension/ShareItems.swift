import Foundation
import PosternShared
import UniformTypeIdentifiers

/// What another app shared: text and links for the message, files to attach. Used by the share
/// extensions on iPhone, iPad and the Mac.
struct SharedItems: Sendable {
    var subject = ""
    var text: [String] = []
    var files: [(name: String, data: Data)] = []

    /// Files over this size are left out (the Hub has its own limit too).
    static let maxFileSize = 50 * 1024 * 1024

    static func load(_ items: [NSExtensionItem]) async -> SharedItems {
        var out = SharedItems()
        for item in items {
            if out.subject.isEmpty, let title = item.attributedContentText?.string ?? item.attributedTitle?.string {
                let line = title.split(separator: "\n").first.map(String.init) ?? ""
                if line.count <= 120 { out.subject = line }
            }
            for p in item.attachments ?? [] {
                await out.take(p)
            }
        }
        return out
    }

    private mutating func take(_ p: NSItemProvider) async {
        // A web page: its link goes into the text.
        if p.hasItemConformingToTypeIdentifier(UTType.url.identifier), !p.hasItemConformingToTypeIdentifier(UTType.fileURL.identifier) {
            if let url = try? await p.loadItem(forTypeIdentifier: UTType.url.identifier) as? URL {
                text.append(url.absoluteString)
                return
            }
        }
        // Plain text without a file behind it.
        if p.hasItemConformingToTypeIdentifier(UTType.plainText.identifier), !p.hasItemConformingToTypeIdentifier(UTType.fileURL.identifier),
           p.registeredContentTypes.allSatisfy({ $0.conforms(to: .text) }) {
            if let s = try? await p.loadItem(forTypeIdentifier: UTType.plainText.identifier) as? String {
                text.append(s)
                return
            }
        }
        guard let type = p.registeredContentTypes.first(where: { $0.conforms(to: .data) || $0.conforms(to: .fileURL) }) else { return }
        if let file = await Self.file(p, type) { files.append(file) }
    }

    private static func file(_ p: NSItemProvider, _ type: UTType) async -> (name: String, data: Data)? {
        let suggested = p.suggestedName
        return await withCheckedContinuation { done in
            _ = p.loadFileRepresentation(for: type, openInPlace: false) { url, _, _ in
                guard let url, let size = try? url.resourceValues(forKeys: [.fileSizeKey]).fileSize, size <= maxFileSize,
                      let data = try? Data(contentsOf: url) else {
                    done.resume(returning: nil)
                    return
                }
                var name = url.lastPathComponent
                if let suggested, !suggested.isEmpty, (name as NSString).pathExtension.isEmpty {
                    name = suggested + (type.preferredFilenameExtension.map { ".\($0)" } ?? "")
                }
                done.resume(returning: (name, data))
            }
        }
    }

    /// Saves it for the app; nil without an App Group.
    func save() -> PendingShare? {
        PendingShares.save(subject: subject, text: text.joined(separator: "\n\n"), files: files)
    }
}
