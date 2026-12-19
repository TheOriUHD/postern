import AppKit
import PosternKit
import QuickLook
import SwiftUI
import UniformTypeIdentifiers

/// Downloads attachments once into a temporary folder, so Quick Look, drag-out, Open and
/// Save all work from a real file.
@MainActor
final class AttachmentFiles {
    static let shared = AttachmentFiles()
    private var files: [ID: URL] = [:]
    private var inFlight: [ID: Task<URL, Error>] = [:]

    private let root: URL = {
        let u = FileManager.default.temporaryDirectory.appendingPathComponent("Attachments", isDirectory: true)
        try? FileManager.default.createDirectory(at: u, withIntermediateDirectories: true)
        return u
    }()

    func cached(_ a: Attachment) -> URL? { files[a.id] }

    func file(for a: Attachment, api: APIClient) async throws -> URL {
        if let u = files[a.id], FileManager.default.fileExists(atPath: u.path) { return u }
        if let t = inFlight[a.id] { return try await t.value }
        let dir = root.appendingPathComponent(a.id, isDirectory: true)
        let name = Self.safeName(a.filename)
        let task = Task<URL, Error> {
            let data = try await api.attachmentData(a.id)
            try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
            let url = dir.appendingPathComponent(name)
            try data.write(to: url, options: .atomic)
            // From the internet: Gatekeeper and Office Protected View apply when it is opened,
            // and the flag travels with Save to Downloads, Save As and drag-out copies.
            Quarantine.mark(url)
            return url
        }
        inFlight[a.id] = task
        defer { inFlight[a.id] = nil }
        let url = try await task.value
        files[a.id] = url
        return url
    }

    /// Copies into ~/Downloads under a free name ("report 2.pdf").
    func saveToDownloads(_ a: Attachment, api: APIClient) async throws -> URL {
        let src = try await file(for: a, api: api)
        let downloads = FileManager.default.urls(for: .downloadsDirectory, in: .userDomainMask)[0]
        let dest = Self.freeURL(in: downloads, name: Self.safeName(a.filename))
        try FileManager.default.copyItem(at: src, to: dest)
        return dest
    }

    static func safeName(_ name: String) -> String {
        let cleaned = name.replacingOccurrences(of: "/", with: "-").replacingOccurrences(of: ":", with: "-").trimmingCharacters(in: .whitespacesAndNewlines)
        return cleaned.isEmpty || cleaned.hasPrefix(".") ? "attachment" + cleaned : cleaned
    }

    static func freeURL(in dir: URL, name: String) -> URL {
        var url = dir.appendingPathComponent(name)
        let base = (name as NSString).deletingPathExtension
        let ext = (name as NSString).pathExtension
        var n = 2
        while FileManager.default.fileExists(atPath: url.path) {
            url = dir.appendingPathComponent(ext.isEmpty ? "\(base) \(n)" : "\(base) \(n).\(ext)")
            n += 1
        }
        return url
    }
}

/// The files of one message: a tile each (thumbnail for pictures and PDFs), with Quick
/// Look on click or Space, drag-out to Finder, and a menu for Open, Save and Save All.
struct AttachmentStrip: View {
    let attachments: [Attachment]
    let api: APIClient
    @State private var preview: URL?
    @State private var saving = false

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 6) {
                Image(systemName: "paperclip")
                Text(attachments.count == 1 ? String(localized: "1 attachment") : String(localized: "\(attachments.count) attachments"))
                Text("·")
                Text(ByteCountFormatter.string(fromByteCount: attachments.reduce(0) { $0 + $1.size }, countStyle: .file))
                Spacer()
                if attachments.count > 1 {
                    Button(saving ? "Saving…" : "Save All to Downloads") { saveAll() }
                        .buttonStyle(.link)
                        .disabled(saving)
                }
            }
            .font(.caption)
            .foregroundStyle(.secondary)
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 10) {
                    ForEach(attachments) { a in
                        AttachmentTile(attachment: a, api: api) { url in preview = url }
                    }
                }
                .padding(.vertical, 2)
            }
        }
        .quickLookPreview($preview)
    }

    private func saveAll() {
        saving = true
        Task {
            var last: URL?
            for a in attachments { last = try? await AttachmentFiles.shared.saveToDownloads(a, api: api) }
            saving = false
            if let last {
                ToastCenter.shared.show(String(localized: "Saved \(attachments.count) attachments to Downloads"), actionTitle: String(localized: "Show")) {
                    NSWorkspace.shared.activateFileViewerSelecting([last])
                }
            }
        }
    }
}

private struct AttachmentTile: View {
    let attachment: Attachment
    let api: APIClient
    let quickLook: (URL) -> Void
    @State private var thumb: NSImage?
    @State private var busy = false
    @State private var hover = false

    private var isImage: Bool { attachment.contentType.lowercased().hasPrefix("image/") }
    private var hasThumb: Bool { isImage || attachment.contentType.lowercased() == "application/pdf" }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            ZStack {
                Rectangle().fill(Color.primary.opacity(0.04))
                if let thumb {
                    Image(nsImage: thumb)
                        .resizable()
                        .aspectRatio(contentMode: .fill)
                        .frame(width: 148, height: 92)
                        .clipped()
                } else {
                    Image(nsImage: NSWorkspace.shared.icon(for: UTType(mimeType: attachment.contentType) ?? UTType(filenameExtension: ext) ?? .data))
                        .resizable()
                        .frame(width: 44, height: 44)
                }
                if busy {
                    ProgressView().controlSize(.small)
                }
            }
            .frame(width: 148, height: 92)
            VStack(alignment: .leading, spacing: 1) {
                Text(attachment.filename.isEmpty ? String(localized: "Attachment") : attachment.filename)
                    .font(.caption.weight(.medium))
                    .lineLimit(1)
                    .truncationMode(.middle)
                Text(ByteCountFormatter.string(fromByteCount: attachment.size, countStyle: .file))
                    .font(.caption2)
                    .foregroundStyle(.secondary)
            }
            .padding(.horizontal, 8)
            .padding(.vertical, 6)
            .frame(width: 148, alignment: .leading)
        }
        .background(Color(nsColor: .controlBackgroundColor))
        .clipShape(RoundedRectangle(cornerRadius: 8))
        .overlay(RoundedRectangle(cornerRadius: 8).strokeBorder(hover ? Color.accentColor.opacity(0.6) : Color.primary.opacity(0.12)))
        .shadow(color: .black.opacity(hover ? 0.08 : 0), radius: 4, y: 1)
        .onHover { hover = $0 }
        .contentShape(Rectangle())
        .onTapGesture { run { quickLook($0) } }
        .onDrag { dragProvider() }
        .contextMenu {
            Button("Quick Look", systemImage: "eye") { run { quickLook($0) } }
            Button("Open", systemImage: "arrow.up.forward.app") { run { NSWorkspace.shared.open($0) } }
            Button("Save to Downloads", systemImage: "arrow.down.circle") { saveToDownloads() }
            Button("Save As…", systemImage: "square.and.arrow.down") { saveAs() }
            Divider()
            Button("Copy", systemImage: "doc.on.doc") {
                run { url in
                    NSPasteboard.general.clearContents()
                    NSPasteboard.general.writeObjects([url as NSURL])
                }
            }
        }
        .help("\(attachment.filename) — click for Quick Look, drag to save")
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("\(attachment.filename), \(ByteCountFormatter.string(fromByteCount: attachment.size, countStyle: .file))")
        .accessibilityAddTraits(.isButton)
        .accessibilityHint("Shows it in Quick Look. More actions are in the context menu.")
        .accessibilityIdentifier("attachment.tile")
        .accessibilityAction(named: "Quick Look") { run { quickLook($0) } }
        .accessibilityAction(named: "Save to Downloads") { saveToDownloads() }
        .task(id: attachment.id) { await loadThumb() }
    }

    private var ext: String { (attachment.filename as NSString).pathExtension }

    private func loadThumb() async {
        guard hasThumb, thumb == nil else { return }
        if let data = try? await api.attachmentData(attachment.id, thumbnail: 320), let img = NSImage(data: data) { thumb = img }
    }

    private func run(_ then: @escaping (URL) -> Void) {
        busy = true
        Task {
            defer { busy = false }
            do { then(try await AttachmentFiles.shared.file(for: attachment, api: api)) } catch {
                ToastCenter.shared.show(String(localized: "Couldn't download \(attachment.filename): \(error.localizedDescription)"))
            }
        }
    }

    private func saveToDownloads() {
        busy = true
        Task {
            defer { busy = false }
            do {
                let url = try await AttachmentFiles.shared.saveToDownloads(attachment, api: api)
                ToastCenter.shared.show(String(localized: "Saved to Downloads"), actionTitle: String(localized: "Show")) {
                    NSWorkspace.shared.activateFileViewerSelecting([url])
                }
            } catch {
                ToastCenter.shared.show(String(localized: "Couldn't save: \(error.localizedDescription)"))
            }
        }
    }

    private func saveAs() {
        let panel = NSSavePanel()
        panel.nameFieldStringValue = AttachmentFiles.safeName(attachment.filename)
        guard panel.runModal() == .OK, let dest = panel.url else { return }
        run { src in
            try? FileManager.default.removeItem(at: dest)
            do { try FileManager.default.copyItem(at: src, to: dest) } catch {
                ToastCenter.shared.show(String(localized: "Couldn't save: \(error.localizedDescription)"))
            }
        }
    }

    /// A file promise: Finder asks for the file when dropped, and we download it then.
    private func dragProvider() -> NSItemProvider {
        let provider = NSItemProvider()
        provider.suggestedName = AttachmentFiles.safeName(attachment.filename)
        let type = UTType(mimeType: attachment.contentType) ?? UTType(filenameExtension: ext) ?? .data
        let a = attachment
        let api = api
        provider.registerFileRepresentation(forTypeIdentifier: type.identifier, fileOptions: [], visibility: .all) { done in
            Task { @MainActor in
                do { done(try await AttachmentFiles.shared.file(for: a, api: api), false, nil) } catch { done(nil, false, error) }
            }
            return nil
        }
        return provider
    }
}

/// Prints a conversation: the subject, then each message's header and text.
@MainActor
enum Printing {
    static func printConversation(_ detail: ThreadDetailStore, model: WindowModel) {
        var html = "<html><head><meta charset='utf-8'><style>body{font:12px -apple-system,Helvetica,sans-serif;color:#000}h1{font-size:18px}"
            + ".m{border-top:1px solid #ccc;padding:10px 0}.h{color:#555;margin-bottom:8px}</style></head><body>"
        html += "<h1>\(RichTextHTML.escapeText(detail.thread?.subject ?? ""))</h1>"
        for m in detail.messages where !m.isDraft {
            html += "<div class='m'><div class='h'><b>\(RichTextHTML.escapeText(m.from.displayName))</b> &lt;\(RichTextHTML.escapeText(m.from.email))&gt;<br>"
            html += "\(RichTextHTML.escapeText(m.date.formatted(date: .complete, time: .shortened)))<br>"
            html += "\(RichTextHTML.escapeText(String(localized: "To:"))) \(RichTextHTML.escapeText(m.to.map(\.displayName).joined(separator: ", ")))</div>"
            if case .loaded(let b) = detail.bodies[m.id] {
                if let h = b.html { html += "<div style='white-space:pre-wrap'>\(textOnly(h))</div>" } else if let t = b.text { html += "<pre style='white-space:pre-wrap;font:inherit'>\(RichTextHTML.escapeText(t))</pre>" }
            } else {
                html += "<p>\(RichTextHTML.escapeText(m.snippet))</p>"
            }
            html += "</div>"
        }
        html += "</body></html>"
        guard let data = html.data(using: .utf8),
              let attr = NSAttributedString(html: data, options: [.characterEncoding: String.Encoding.utf8.rawValue], documentAttributes: nil) else { return }
        let info = NSPrintInfo.shared.copy() as! NSPrintInfo
        info.horizontalPagination = .fit
        info.isVerticallyCentered = false
        let width = info.paperSize.width - info.leftMargin - info.rightMargin
        let tv = NSTextView(frame: NSRect(x: 0, y: 0, width: width, height: 100))
        tv.textStorage?.setAttributedString(attr)
        tv.sizeToFit()
        let op = NSPrintOperation(view: tv, printInfo: info)
        op.jobTitle = detail.thread?.subject ?? String(localized: "Mail")
        op.showsPrintPanel = true
        if let w = NSApp.keyWindow { op.runModal(for: w, delegate: nil, didRun: nil, contextInfo: nil) } else { op.run() }
    }

    /// Mail HTML reduced to its text (entities kept), so printing never loads anything remote.
    static func textOnly(_ html: String) -> String {
        var s = html
        for block in ["head", "style", "script", "title"] {
            s = s.replacingOccurrences(of: "<\(block)[^>]*>[\\s\\S]*?</\(block)\\s*>", with: "", options: [.regularExpression, .caseInsensitive])
        }
        s = s.replacingOccurrences(of: "\\s+", with: " ", options: .regularExpression)
        s = s.replacingOccurrences(of: "<(br|/p|/div|/tr|/li|/h[1-6]|/blockquote)[^>]*>", with: "\n", options: [.regularExpression, .caseInsensitive])
        s = s.replacingOccurrences(of: "<[^>]*>", with: "", options: .regularExpression)
        s = s.replacingOccurrences(of: "\n[ \t]+", with: "\n", options: .regularExpression)
        s = s.replacingOccurrences(of: "\n{3,}", with: "\n\n", options: .regularExpression)
        return s.trimmingCharacters(in: .whitespacesAndNewlines)
    }
}
