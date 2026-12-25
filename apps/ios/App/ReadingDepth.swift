import PosternKit
import SwiftUI
import UIKit
import UniformTypeIdentifiers

// Reading depth on iPhone and iPad: where links really go, signature badges, messages as files
// (.eml, PDF) to share, drag out or save, translation, and attached messages.

// MARK: Links

/// The address of the link under the pointer (iPad with a trackpad or mouse), at the bottom of
/// the message like Safari's status bar: the registrable domain in bold, so
/// "paypal.com.evil.example" reads as evil.example.
struct LinkStatusBar: View {
    let link: LinkInfo?

    var body: some View {
        if let link {
            let parts = link.hostParts
            HStack(spacing: 6) {
                if link.isMismatch { Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(.orange) }
                (Text(link.url.scheme.map { "\($0)://" } ?? "").foregroundStyle(.secondary)
                    + Text(parts.prefix).foregroundStyle(.secondary)
                    + Text(parts.domain).bold()
                    + Text(parts.suffix + Self.pathAndQuery(link)).foregroundStyle(.secondary))
                    .lineLimit(1)
                    .truncationMode(.middle)
            }
            .font(.footnote)
            .padding(.horizontal, 10)
            .padding(.vertical, 6)
            .glassEffect(.regular, in: .rect(cornerRadius: 10))
            .padding(6)
            .allowsHitTesting(false)
            .transition(.opacity)
            .accessibilityElement(children: .combine)
        }
    }

    static func pathAndQuery(_ link: LinkInfo) -> String {
        guard let c = URLComponents(url: link.url, resolvingAgainstBaseURL: false) else { return "" }
        var s = c.percentEncodedPath
        if let q = c.percentEncodedQuery, !q.isEmpty { s += "?" + q }
        return s == "/" ? "" : s
    }
}

/// What a long press on a link shows instead of the page: the real host, nothing is loaded.
final class LinkPreviewController: UIViewController {
    private let link: LinkInfo

    init(link: LinkInfo) {
        self.link = link
        super.init(nibName: nil, bundle: nil)
    }

    @available(*, unavailable) required init?(coder: NSCoder) { fatalError() }

    override func viewDidLoad() {
        super.viewDidLoad()
        view.backgroundColor = .secondarySystemBackground
        let parts = link.hostParts
        let host = NSMutableAttributedString(string: parts.prefix, attributes: [.foregroundColor: UIColor.secondaryLabel])
        host.append(NSAttributedString(string: parts.domain, attributes: [.font: UIFont.preferredFont(forTextStyle: .headline), .foregroundColor: UIColor.label]))
        host.append(NSAttributedString(string: parts.suffix, attributes: [.foregroundColor: UIColor.secondaryLabel]))
        let hostLabel = UILabel()
        hostLabel.attributedText = host
        hostLabel.font = .preferredFont(forTextStyle: .body)
        hostLabel.numberOfLines = 2
        hostLabel.lineBreakMode = .byTruncatingMiddle
        let path = UILabel()
        path.text = LinkStatusBar.pathAndQuery(link)
        path.font = .preferredFont(forTextStyle: .footnote)
        path.textColor = .secondaryLabel
        path.numberOfLines = 2
        path.lineBreakMode = .byTruncatingMiddle
        let stack = UIStackView(arrangedSubviews: [hostLabel, path])
        if let shown = link.shown {
            let warn = UILabel()
            warn.text = String(localized: "The link text shows \(shown)")
            warn.font = .preferredFont(forTextStyle: .footnote)
            warn.textColor = .systemOrange
            warn.numberOfLines = 2
            stack.insertArrangedSubview(warn, at: 0)
        }
        stack.axis = .vertical
        stack.spacing = 4
        stack.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(stack)
        NSLayoutConstraint.activate([
            stack.leadingAnchor.constraint(equalTo: view.leadingAnchor, constant: 16),
            stack.trailingAnchor.constraint(equalTo: view.trailingAnchor, constant: -16),
            stack.centerYAnchor.constraint(equalTo: view.centerYAnchor),
        ])
        preferredContentSize = CGSize(width: 320, height: link.isMismatch ? 110 : 84)
    }
}

extension View {
    /// "Check this link": where a link whose text shows another domain really goes.
    func linkMismatchAlert(_ link: Binding<LinkInfo?>, risky: Bool = false, open: @escaping (URL) -> Void) -> some View {
        // A message marked dangerous says so instead of naming the link's text.
        let message: (LinkInfo) -> (title: String, body: String, open: String, cancel: String) = { risky ? $0.riskMessage : $0.mismatchMessage }
        let text = link.wrappedValue.map(message)
        return alert(text?.title ?? "", isPresented: Binding(get: { link.wrappedValue != nil }, set: { if !$0 { link.wrappedValue = nil } }), presenting: link.wrappedValue) { l in
            Button(message(l).open) { open(l.url) }
            Button("Cancel", role: .cancel) {}
        } message: { l in
            Text(message(l).body)
        }
    }
}

// MARK: Signatures

/// "Signed" (green), "Signature invalid" (red)… above the message; a tap shows the details.
struct SignatureBadgeButton: View {
    let signature: MessageSignature
    @State private var shown = false

    private var badge: SignatureBadge { SignatureBadge(signature) }

    var body: some View {
        Button { shown = true } label: {
            Label(badge.title, systemImage: badge.systemImage)
                .font(.subheadline.weight(.medium))
                .foregroundStyle(Self.color(badge.tone))
                .padding(.horizontal, 10)
                .padding(.vertical, 5)
                .background(Self.color(badge.tone).opacity(0.12), in: Capsule())
        }
        .buttonStyle(.plain)
        .hoverEffect(.highlight)
        .accessibilityHint(Text("Shows who signed this message"))
        .sheet(isPresented: $shown) {
            NavigationStack {
                Form {
                    Section {
                        Label(badge.title, systemImage: badge.systemImage)
                            .font(.headline)
                            .foregroundStyle(Self.color(badge.tone))
                        Text(badge.explanation)
                    }
                    Section {
                        ForEach(badge.rows) { row in
                            LabeledContent {
                                Text(row.value)
                                    .font(row.monospaced ? .callout.monospaced() : .callout)
                                    .textSelection(.enabled)
                                    .multilineTextAlignment(.trailing)
                            } label: {
                                Text(row.label)
                            }
                        }
                    }
                }
                .navigationTitle("Signature")
                .navigationBarTitleDisplayMode(.inline)
                .toolbar { ToolbarItem(placement: .confirmationAction) { Button("Done") { shown = false } } }
            }
            .presentationDetents([.medium, .large])
        }
    }

    static func color(_ tone: SignatureBadge.Tone) -> Color {
        switch tone {
        case .good: .green
        case .bad: .red
        case .warning: .orange
        case .neutral: .secondary
        }
    }
}

// MARK: Messages as files

/// A message as an .eml file: in a temporary folder for sharing, dragging and saving.
@MainActor
enum MessageFiles {
    private static let root: URL = {
        let u = FileManager.default.temporaryDirectory.appendingPathComponent("Messages", isDirectory: true)
        try? FileManager.default.createDirectory(at: u, withIntermediateDirectories: true)
        return u
    }()

    static func folder() throws -> URL {
        let dir = root.appendingPathComponent(UUID().uuidString, isDirectory: true)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        return dir
    }

    /// The message as it arrived, written to a temporary .eml file named after its subject.
    static func emlFile(messageId: ID, subject: String, api: APIClient) async throws -> URL {
        let data = try await api.rawMessage(messageId)
        let url = try folder().appendingPathComponent(MessageExport.fileName(subject: subject, ext: "eml"))
        try data.write(to: url, options: .atomic)
        return url
    }

    /// A file promise for dragging a message out (iPad): fetched on drop.
    static func dragProvider(for message: Message, api: APIClient) -> NSItemProvider {
        let provider = NSItemProvider()
        let id = message.id
        let subject = message.subject
        let type = UTType(filenameExtension: "eml") ?? .data
        provider.suggestedName = MessageExport.fileName(subject: subject, ext: "eml")
        provider.registerFileRepresentation(forTypeIdentifier: type.identifier, fileOptions: [], visibility: .all) { done in
            let box = DoneBox(done)
            Task { @MainActor in
                do {
                    box.done(try await emlFile(messageId: id, subject: subject, api: api), false, nil)
                } catch {
                    box.done(nil, false, error)
                }
            }
            return nil
        }
        return provider
    }

    private struct DoneBox: @unchecked Sendable {
        let done: (URL?, Bool, Error?) -> Void
        init(_ done: @escaping (URL?, Bool, Error?) -> Void) { self.done = done }
    }
}

/// Files being shared through the system share sheet.
struct ShareItems: Identifiable {
    let id = UUID()
    let urls: [URL]
}

struct ActivityView: UIViewControllerRepresentable {
    let items: [URL]

    func makeUIViewController(context: Context) -> UIActivityViewController {
        UIActivityViewController(activityItems: items, applicationActivities: nil)
    }

    func updateUIViewController(_ controller: UIActivityViewController, context: Context) {}
}

/// A file made on this device, for `.fileExporter` (Save to Files).
struct FileToExport: FileDocument {
    static let readableContentTypes: [UTType] = [.data]
    static let writableContentTypes: [UTType] = [.data, .zip]
    let url: URL?
    let data: Data?

    init(url: URL) {
        self.url = url
        data = nil
    }

    init(configuration: ReadConfiguration) throws {
        url = nil
        data = configuration.file.regularFileContents
    }

    func fileWrapper(configuration: WriteConfiguration) throws -> FileWrapper {
        if let url { return try FileWrapper(url: url) }
        return FileWrapper(regularFileWithContents: data ?? Data())
    }
}

// MARK: Translation

/// "Translate to English" when the message is in another language; the system's translation
/// (on this device, nothing is sent to Postern or the Hub) opens over the message.
struct TranslationBanner: View {
    let source: Locale.Language
    let translate: () -> Void
    let dismiss: () -> Void

    var body: some View {
        HStack(spacing: 10) {
            Image(systemName: "translate").foregroundStyle(.tint)
            VStack(alignment: .leading, spacing: 4) {
                Text("This message is in \(MessageExport.languageName(source)).")
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                Button("Translate to \(MessageExport.languageName(MessageExport.uiLanguage))", action: translate)
                    .font(.subheadline.weight(.semibold))
            }
            Spacer(minLength: 4)
            Button(action: dismiss) {
                Image(systemName: "xmark").font(.footnote.weight(.bold)).frame(width: 32, height: 32).contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .foregroundStyle(.secondary)
            .accessibilityLabel("Don’t Translate")
        }
        .padding(10)
        .background(Color.accentColor.opacity(0.08), in: RoundedRectangle(cornerRadius: 12))
    }
}

/// The language of each body, worked out once (the recogniser reads up to 4,000 characters).
@MainActor
final class LanguageCache {
    static let shared = LanguageCache()
    private var entries: [String: Locale.Language?] = [:]

    /// A language other than the app's, or nil.
    func language(of body: MessageBody) -> Locale.Language? {
        let key = "\(body.messageId)|\(body.html?.count ?? 0)|\(body.text?.count ?? 0)"
        if let e = entries[key] { return e }
        let lang = MessageExport.shouldOfferTranslation(EmailDocument.readableText(of: body))
        if entries.count > 500 { entries.removeAll() }
        entries[key] = .some(lang)
        return lang
    }
}

// MARK: Attached messages

/// A message attached to another one (a forwarded .eml), opened as a message in a sheet.
struct AttachedMessageView: View {
    let attachment: PosternKit.Attachment
    let api: APIClient
    let engineOrigin: String?
    var stripLinks = true
    @State private var message: EmbeddedMessage?
    @State private var error: String?
    @State private var height: CGFloat = 40
    @State private var plain = false
    @State private var preview: URL?
    @State private var opening: ID?
    @State private var check: LinkInfo?
    @State private var hovered: LinkInfo?
    @State private var nested: PosternKit.Attachment?
    @Environment(\.dismiss) private var dismiss
    @Environment(\.openURL) private var openURL

    var body: some View {
        NavigationStack {
            Group {
                if let m = message {
                    ScrollView {
                        VStack(alignment: .leading, spacing: 12) {
                            header(m)
                            Divider()
                            if m.remoteContent == .blocked {
                                HStack {
                                    Label("Pictures aren’t loaded", systemImage: "photo").foregroundStyle(.secondary)
                                    Spacer()
                                    Button("Load") { Task { await load(remote: true) } }
                                }
                                .font(.subheadline)
                            }
                            let content = EmailDocument.content(for: m.body(id: attachment.id), plainText: plain)
                            MailWebView(html: content.html, appearance: content.appearance, engineOrigin: engineOrigin, stripLinks: stripLinks,
                                        height: $height, hover: { hovered = $0 }, check: { check = $0 })
                                .frame(height: max(height, 40))
                                .overlay(alignment: .bottomLeading) { LinkStatusBar(link: hovered) }
                            files(m)
                        }
                        .padding(16)
                    }
                } else if let error {
                    ContentUnavailableView("Couldn’t open the message", systemImage: "exclamationmark.triangle", description: Text(error))
                } else {
                    ProgressView()
                }
            }
            .navigationTitle(message?.subject ?? attachment.filename)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Done") { dismiss() } }
                ToolbarItem(placement: .primaryAction) {
                    Toggle(isOn: $plain) { Label("Show as Plain Text", systemImage: "doc.plaintext") }
                        .disabled(message?.text == nil && message?.html == nil)
                }
            }
            .quickLookPreview($preview)
            .linkMismatchAlert($check) { openURL(stripLinks ? LinkCleaner.clean($0) : $0) }
            .sheet(item: $nested) { a in
                AttachedMessageView(attachment: a, api: api, engineOrigin: engineOrigin, stripLinks: stripLinks)
            }
        }
        .task { await load(remote: nil) }
    }

    private func header(_ m: EmbeddedMessage) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(m.subject.isEmpty ? String(localized: "(no subject)") : m.subject).font(.title3.bold()).textSelection(.enabled)
            HStack(alignment: .firstTextBaseline) {
                Text(m.from.displayName).fontWeight(.semibold)
                if m.from.name != nil { Text(m.from.email).font(.subheadline).foregroundStyle(.secondary).textSelection(.enabled) }
            }
            if let d = m.date { Text(MailDate.long(d)).font(.subheadline).foregroundStyle(.secondary) }
            if !m.to.isEmpty { Text("to \(m.to.map(\.displayName).joined(separator: ", "))").font(.subheadline).foregroundStyle(.secondary) }
            if !m.cc.isEmpty { Text("cc \(m.cc.map(\.displayName).joined(separator: ", "))").font(.subheadline).foregroundStyle(.secondary) }
            if let s = m.signature { SignatureBadgeButton(signature: s).padding(.top, 4) }
        }
    }

    @ViewBuilder
    private func files(_ m: EmbeddedMessage) -> some View {
        let list = m.fileAttachments.map(\.asAttachment)
        if !list.isEmpty {
            Flow(spacing: 8) {
                ForEach(list) { a in
                    Button { open(a) } label: {
                        HStack(spacing: 10) {
                            if opening == a.id { ProgressView() } else { Image(systemName: a.message ? "envelope" : "doc").font(.title3) }
                            VStack(alignment: .leading) {
                                Text(a.filename).font(.subheadline.weight(.medium)).foregroundStyle(.primary).lineLimit(1)
                                Text(a.size.formatted(.byteCount(style: .file))).font(.caption).foregroundStyle(.secondary)
                            }
                        }
                        .padding(12)
                        .background(Color(uiColor: .secondarySystemBackground), in: RoundedRectangle(cornerRadius: 14))
                    }
                    .buttonStyle(.plain)
                    .hoverEffect(.lift)
                }
            }
        }
    }

    private func open(_ a: PosternKit.Attachment) {
        if a.message {
            nested = a
            return
        }
        guard opening == nil else { return }
        opening = a.id
        Task {
            defer { opening = nil }
            do { preview = try await AttachmentFile.download(a, api: api) } catch { self.error = error.localizedDescription }
        }
    }

    private func load(remote: Bool?) async {
        do {
            message = try await api.embeddedMessage(attachmentId: attachment.id, loadRemote: remote)
        } catch {
            if message == nil { self.error = error.localizedDescription }
        }
    }
}

/// An attachment downloaded to a temporary file (for Quick Look and sharing).
enum AttachmentFile {
    static func download(_ a: PosternKit.Attachment, api: APIClient) async throws -> URL {
        let data = try await api.attachmentData(a.id)
        let folder = FileManager.default.temporaryDirectory.appendingPathComponent("attachments/\(a.id)", isDirectory: true)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        // The name comes from the mail: keep only its last part.
        let name = (a.filename as NSString).lastPathComponent
        let url = folder.appendingPathComponent(name.isEmpty || name == ".." || name == "." ? "attachment" : name)
        try data.write(to: url)
        return url
    }
}
