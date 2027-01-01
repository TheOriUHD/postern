import AppKit
import PosternKit
import QuickLook
import SwiftUI
import UniformTypeIdentifiers
import WebKit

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

/// Markup on an attachment, with the Mac's own Markup tools (the same as in Quick Look and
/// Mail): draw, write, sign or crop a copy, then send the result on.
@MainActor
final class AttachmentMarkup: NSObject, NSSharingServiceDelegate {
    static let shared = AttachmentMarkup()
    private static let serviceName = NSSharingService.Name("com.apple.MarkupUI.Markup")

    private var pending: (copy: URL, done: (URL) -> Void)?
    private var service: NSSharingService?

    /// Pictures and PDFs, on a Mac that has Markup.
    static func canMarkUp(_ a: Attachment) -> Bool {
        let type = UTType(mimeType: a.contentType) ?? UTType(filenameExtension: (a.filename as NSString).pathExtension)
        guard let type, type.conforms(to: .image) || type.conforms(to: .pdf) else { return false }
        return NSSharingService(named: serviceName) != nil
    }

    /// Opens Markup on a copy of `source` (the downloaded original stays as it arrived) and
    /// hands back the edited file when the user clicks Done.
    func start(_ source: URL, done: @escaping (URL) -> Void) {
        guard let s = NSSharingService(named: Self.serviceName) else { return }
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("Markup/\(UUID().uuidString)", isDirectory: true)
        let copy = dir.appendingPathComponent(source.lastPathComponent)
        do {
            try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
            try FileManager.default.copyItem(at: source, to: copy)
        } catch {
            ToastCenter.shared.show(String(localized: "Couldn't open Markup: \(error.localizedDescription)"))
            return
        }
        s.delegate = self
        service = s
        pending = (copy, done)
        s.perform(withItems: [copy])
    }

    func sharingService(_ sharingService: NSSharingService, sourceWindowForShareItems items: [Any],
                        sharingContentScope: UnsafeMutablePointer<NSSharingService.SharingContentScope>) -> NSWindow? {
        NSApp.keyWindow ?? NSApp.mainWindow
    }

    func sharingService(_ sharingService: NSSharingService, didShareItems items: [Any]) {
        guard let p = pending else { return }
        pending = nil
        service = nil
        Task {
            let url = await Self.edited(items, copy: p.copy)
            p.done(url)
        }
    }

    func sharingService(_ sharingService: NSSharingService, didFailToShareItems items: [Any], error: any Error) {
        // Cancel in Markup ends here too: nothing to do.
        pending = nil
        service = nil
    }

    /// Markup answers with the edited file, its data, or a picture; or it edited the copy in place.
    private static func edited(_ items: [Any], copy: URL) async -> URL {
        for item in items {
            if let url = item as? URL, url.isFileURL { return url }
            if let image = item as? NSImage, let png = image.pngData() {
                if (try? png.write(to: copy.deletingPathExtension().appendingPathExtension("png"))) != nil {
                    return copy.deletingPathExtension().appendingPathExtension("png")
                }
            }
            guard let ext = item as? NSExtensionItem else { continue }
            for provider in ext.attachments ?? [] {
                let types = [UTType(filenameExtension: copy.pathExtension), .pdf, .png, .jpeg, .image].compactMap { $0 }
                guard let type = types.first(where: { provider.hasItemConformingToTypeIdentifier($0.identifier) }) else { continue }
                if let data = await load(provider, type: type) {
                    let out = type.conforms(to: UTType(filenameExtension: copy.pathExtension) ?? .data)
                        ? copy : copy.deletingPathExtension().appendingPathExtension(type.preferredFilenameExtension ?? "png")
                    if (try? data.write(to: out, options: .atomic)) != nil { return out }
                }
            }
        }
        return copy
    }

    private static func load(_ provider: NSItemProvider, type: UTType) async -> Data? {
        await withCheckedContinuation { c in
            _ = provider.loadDataRepresentation(for: type) { data, _ in c.resume(returning: data) }
        }
    }

    /// After Markup: reply with the file, start a new message with it, or keep it in Downloads.
    static func offer(_ url: URL, reply: (() -> Void)?, newMessage: () -> Void) {
        let alert = NSAlert()
        alert.messageText = String(localized: "Send the marked-up file?")
        alert.informativeText = url.lastPathComponent
        if reply != nil { alert.addButton(withTitle: String(localized: "Reply with It")) }
        alert.addButton(withTitle: String(localized: "New Message"))
        alert.addButton(withTitle: String(localized: "Save to Downloads"))
        alert.addButton(withTitle: String(localized: "Cancel"))
        var choice = alert.runModal().rawValue - NSApplication.ModalResponse.alertFirstButtonReturn.rawValue
        if reply == nil { choice += 1 }
        switch choice {
        case 0: reply?()
        case 1: newMessage()
        case 2:
            let downloads = FileManager.default.urls(for: .downloadsDirectory, in: .userDomainMask)[0]
            let dest = AttachmentFiles.freeURL(in: downloads, name: url.lastPathComponent)
            do {
                try FileManager.default.copyItem(at: url, to: dest)
                ToastCenter.shared.show(String(localized: "Saved to Downloads"), actionTitle: String(localized: "Show")) {
                    NSWorkspace.shared.activateFileViewerSelecting([dest])
                }
            } catch {
                ToastCenter.shared.show(String(localized: "Couldn't save: \(error.localizedDescription)"))
            }
        default: break
        }
    }
}

private extension NSImage {
    func pngData() -> Data? {
        guard let tiff = tiffRepresentation, let rep = NSBitmapImageRep(data: tiff) else { return nil }
        return rep.representation(using: .png, properties: [:])
    }
}

/// The files of one message: a tile each (thumbnail for pictures and PDFs), with Quick
/// Look on click or Space, drag-out to Finder, and a menu for Open, Save and Save All.
struct AttachmentStrip: View {
    let attachments: [Attachment]
    let api: APIClient
    /// After Markup: a reply to this message with the edited file (nil: no reply possible).
    var replyWith: ((URL) -> Void)?
    /// After Markup: a new message with the edited file.
    var newMessageWith: ((URL) -> Void)?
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
                        AttachmentTile(attachment: a, api: api, quickLook: { url in preview = url }, markedUp: newMessageWith.map { newMessage in
                            { url in AttachmentMarkup.offer(url, reply: replyWith.map { r in { r(url) } }, newMessage: { newMessage(url) }) }
                        })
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
    /// Markup is offered when there is somewhere to send the result.
    var markedUp: ((URL) -> Void)?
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
                        // A document shows its top, a picture its middle.
                        .frame(width: 148, height: 92, alignment: isImage ? .center : .top)
                        // Paper: PDFs (and some pictures) draw only the ink, black on nothing.
                        .background(.white)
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
        .contrastEdge(cornerRadius: 8)
        .shadow(color: .black.opacity(hover ? 0.08 : 0), radius: 4, y: 1)
        .onHover { hover = $0 }
        .contentShape(Rectangle())
        .onTapGesture {
            if attachment.message { openAsMessage() } else { run { quickLook($0) } }
        }
        .onDrag { dragProvider() }
        .contextMenu {
            if attachment.message {
                Button("Open as Message", systemImage: "envelope.open") { openAsMessage() }
            }
            Button("Quick Look", systemImage: "eye") { run { quickLook($0) } }
            if let markedUp, AttachmentMarkup.canMarkUp(attachment) {
                Button("Markup…", systemImage: "pencil.tip.crop.circle") {
                    run { AttachmentMarkup.shared.start($0, done: markedUp) }
                }
            }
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
        .help(attachment.message ? Text("\(attachment.filename) — click to open the message, drag to save") : Text("\(attachment.filename) — click for Quick Look, drag to save"))
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("\(attachment.filename), \(ByteCountFormatter.string(fromByteCount: attachment.size, countStyle: .file))")
        .accessibilityAddTraits(.isButton)
        .accessibilityHint("Shows it in Quick Look. More actions are in the context menu.")
        .accessibilityIdentifier("attachment.tile")
        .accessibilityAction(named: "Quick Look") { run { quickLook($0) } }
        .accessibilityAction(named: "Save to Downloads") { saveToDownloads() }
        .accessibilityAction(named: "Markup") {
            if let markedUp, AttachmentMarkup.canMarkUp(attachment) { run { AttachmentMarkup.shared.start($0, done: markedUp) } }
        }
        .task(id: attachment.id) { await loadThumb() }
    }

    private var ext: String { (attachment.filename as NSString).pathExtension }

    /// A forwarded message (.eml): opens in a message window, like any other message.
    private func openAsMessage() {
        MessageWindows.open(.attachment(id: attachment.id, title: attachment.filename))
    }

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

/// Prints messages, or saves them as a PDF: each with its headers over its full body (pictures
/// included; bodies not opened yet are fetched first), laid out by WebKit like the reading pane.
@MainActor
enum Printing {
    /// The web view being printed, kept until its print panel closes.
    private static var printing: PrintJob?

    enum Output {
        case printPanel
        case pdf(URL)
    }

    /// File ▸ Print…: the whole conversation.
    static func printConversation(_ detail: ThreadDetailStore, model: WindowModel) {
        run(detail.messages.filter { !$0.isDraft }, detail: detail, model: model, output: .printPanel)
    }

    /// One message ("Print…" in its menu).
    static func printMessage(_ message: Message, detail: ThreadDetailStore, model: WindowModel) {
        run([message], detail: detail, model: model, output: .printPanel)
    }

    /// "Save as PDF…": asks where, then writes the PDF without the print panel.
    static func savePDF(_ messages: [Message], detail: ThreadDetailStore, model: WindowModel) {
        guard let first = messages.first else { return }
        let panel = NSSavePanel()
        let subject = messages.count == 1 ? first.subject : (detail.thread?.subject ?? first.subject)
        panel.nameFieldStringValue = MessageExport.fileName(subject: subject, ext: "pdf")
        panel.allowedContentTypes = [.pdf]
        panel.canCreateDirectories = true
        guard panel.runModal() == .OK, let url = panel.url else { return }
        run(messages, detail: detail, model: model, output: .pdf(url))
    }

    private static func run(_ messages: [Message], detail: ThreadDetailStore, model: WindowModel, output: Output) {
        guard printing == nil, !messages.isEmpty else { return }
        let window = NSApp.keyWindow
        Task { @MainActor in
            for m in messages {
                if case .loaded = detail.bodies[m.id] { continue }
                await detail.loadBody(m.id)
            }
            let parts = messages.map { m -> MessageExport.PrintPart in
                let plain = detail.isPlainText(m.id)
                if case .loaded(let b) = detail.shownBody(m.id) ?? detail.bodies[m.id] {
                    return .init(message: m, body: b, plainText: plain)
                }
                return .init(subject: m.subject, from: m.from, to: m.to, cc: m.cc, date: m.date, html: EmailDocument.textAsHTML(m.snippet),
                             attachments: m.visibleAttachments.map(\.filename))
            }
            let title = messages.count == 1 ? messages[0].subject : (detail.thread?.subject ?? String(localized: "Mail"))
            let doc = MessageExport.printDocument(parts, imageOrigin: model.engineOrigin)
            let job = PrintJob(title: title, window: window, output: output) { printing = nil }
            printing = job
            job.start(doc)
        }
    }

    @MainActor
    private final class PrintJob: NSObject, WKNavigationDelegate {
        let web: WKWebView
        let title: String
        weak var window: NSWindow?
        let output: Output
        let done: () -> Void

        init(title: String, window: NSWindow?, output: Output, done: @escaping () -> Void) {
            let config = WKWebViewConfiguration()
            config.websiteDataStore = .nonPersistent()
            config.defaultWebpagePreferences.allowsContentJavaScript = false
            let info = NSPrintInfo.shared
            let width = info.paperSize.width - info.leftMargin - info.rightMargin
            web = WKWebView(frame: NSRect(x: 0, y: 0, width: max(width, 400), height: 800), configuration: config)
            // Paper is white: a mail's dark-mode styles must not reach it.
            web.appearance = NSAppearance(named: .aqua)
            self.title = title
            self.window = window
            self.output = output
            self.done = done
            super.init()
            web.navigationDelegate = self
        }

        func start(_ html: String) { web.loadHTMLString(html, baseURL: nil) }

        func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction) async -> WKNavigationActionPolicy {
            action.request.url?.absoluteString == "about:blank" ? .allow : .cancel
        }

        // The load event waits for the pictures, so they are on the page that prints.
        func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
            let info = NSPrintInfo.shared.copy() as! NSPrintInfo
            info.horizontalPagination = .fit
            info.verticalPagination = .automatic
            info.isVerticallyCentered = false
            if case .pdf(let url) = output {
                info.jobDisposition = .save
                info.dictionary()[NSPrintInfo.AttributeKey.jobSavingURL] = url
            }
            let op = webView.printOperation(with: info)
            op.jobTitle = title
            op.showsPrintPanel = { if case .printPanel = output { true } else { false } }()
            op.showsProgressPanel = true
            // An off-screen web view prints blank pages without a frame of its own.
            op.view?.frame = webView.bounds
            if case .pdf(let url) = output {
                let ok = op.run()
                done()
                if ok {
                    ToastCenter.shared.show(String(localized: "Saved \(url.lastPathComponent)"), actionTitle: String(localized: "Show")) {
                        NSWorkspace.shared.activateFileViewerSelecting([url])
                    }
                } else {
                    ToastCenter.shared.show(String(localized: "Couldn't save the PDF."))
                }
                return
            }
            if let w = window ?? NSApp.keyWindow {
                op.runModal(for: w, delegate: self, didRun: #selector(printed(_:success:contextInfo:)), contextInfo: nil)
            } else {
                op.run()
                done()
            }
        }

        func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: Error) { done() }
        func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) { done() }

        @objc func printed(_ op: NSPrintOperation, success: Bool, contextInfo: UnsafeMutableRawPointer?) { done() }
    }
}
