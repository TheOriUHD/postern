import AppKit
import PosternKit
import SwiftUI
import Translation
import UniformTypeIdentifiers

// Reading depth on the Mac: where links really go, signature badges, saving and dragging
// messages as files, translation, and windows for a single message.

// MARK: Links

private struct LinkHoverKey: EnvironmentKey {
    static let defaultValue: @MainActor @Sendable (LinkInfo?) -> Void = { _ in }
}

extension EnvironmentValues {
    /// Mail views report the link under the pointer here (nil: none); the reading pane shows it.
    var linkHover: @MainActor @Sendable (LinkInfo?) -> Void {
        get { self[LinkHoverKey.self] }
        set { self[LinkHoverKey.self] = newValue }
    }
}

@MainActor
enum LinkCheck {
    /// A link whose text shows another domain: say where it really goes before opening it.
    static func confirm(_ link: LinkInfo, in window: NSWindow?, risky: Bool = false) {
        let text = risky ? link.riskMessage : link.mismatchMessage
        let alert = NSAlert()
        alert.alertStyle = .warning
        alert.messageText = text.title
        alert.informativeText = text.body
        alert.addButton(withTitle: text.cancel)
        alert.addButton(withTitle: text.open)
        let open = { MailWebView.Coordinator.openExternally(link.url) }
        if let window {
            alert.beginSheetModal(for: window) { r in if r == .alertSecondButtonReturn { open() } }
        } else if alert.runModal() == .alertSecondButtonReturn {
            open()
        }
    }
}

/// The address of the link under the pointer, at the bottom of the reading pane like Safari's
/// status bar: the registrable domain in bold, so "paypal.com.evil.example" reads as evil.example.
struct LinkStatusOverlay: View {
    let link: LinkInfo?

    var body: some View {
        if let link {
            let parts = link.hostParts
            HStack(spacing: 6) {
                if link.isMismatch {
                    Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(.orange)
                }
                (Text(link.url.scheme.map { "\($0)://" } ?? "").foregroundStyle(.secondary)
                    + Text(parts.prefix).foregroundStyle(.secondary)
                    + Text(parts.domain).bold()
                    + Text(parts.suffix + pathAndQuery(link)).foregroundStyle(.secondary))
                    .lineLimit(1)
                    .truncationMode(.middle)
            }
            .font(.callout)
            .padding(.horizontal, 10)
            .padding(.vertical, 5)
            .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 7))
            .overlay(RoundedRectangle(cornerRadius: 7).strokeBorder(.separator))
            .padding(8)
            .frame(maxWidth: 560, alignment: .leading)
            .allowsHitTesting(false)
            .transition(.opacity)
            .accessibilityElement(children: .combine)
            .accessibilityIdentifier("linkStatus")
        }
    }

    private func pathAndQuery(_ link: LinkInfo) -> String {
        guard let c = URLComponents(url: link.url, resolvingAgainstBaseURL: false) else { return "" }
        var s = c.percentEncodedPath
        if let q = c.percentEncodedQuery, !q.isEmpty { s += "?" + q }
        return s == "/" ? "" : s
    }
}

/// Keeps the hovered link for the overlay; put on a reading pane.
struct LinkHoverHost: ViewModifier {
    @State private var link: LinkInfo?

    func body(content: Content) -> some View {
        content
            .environment(\.linkHover) { l in
                if l != link { withAnimation(.easeOut(duration: 0.12)) { link = l } }
            }
            .overlay(alignment: .bottomLeading) { LinkStatusOverlay(link: link) }
    }
}

// MARK: Signatures

/// "Signed" (green), "Signature invalid" (red)… next to the date; a click shows the details.
struct SignatureBadgeButton: View {
    let signature: MessageSignature
    @State private var shown = false

    private var badge: SignatureBadge { SignatureBadge(signature) }

    var body: some View {
        Button { shown.toggle() } label: {
            Label(badge.title, systemImage: badge.systemImage)
                .font(.caption.weight(.medium))
                .foregroundStyle(Self.color(badge.tone))
                .padding(.horizontal, 6)
                .padding(.vertical, 2)
                .background(Self.color(badge.tone).opacity(0.12), in: Capsule())
        }
        .buttonStyle(.plain)
        .fixedSize()
        .help(badge.explanation)
        .accessibilityIdentifier("signature.badge")
        .popover(isPresented: $shown, arrowEdge: .bottom) {
            VStack(alignment: .leading, spacing: 10) {
                Label(badge.title, systemImage: badge.systemImage)
                    .font(.headline)
                    .foregroundStyle(Self.color(badge.tone))
                Text(badge.explanation)
                    .font(.callout)
                    .fixedSize(horizontal: false, vertical: true)
                Grid(alignment: .leadingFirstTextBaseline, horizontalSpacing: 10, verticalSpacing: 6) {
                    ForEach(badge.rows) { row in
                        GridRow {
                            Text(row.label).foregroundStyle(.secondary).gridColumnAlignment(.trailing)
                            Text(row.value)
                                .font(row.monospaced ? .callout.monospaced() : .callout)
                                .textSelection(.enabled)
                                .fixedSize(horizontal: false, vertical: true)
                        }
                    }
                }
                .font(.callout)
            }
            .padding(16)
            .frame(width: 380, alignment: .leading)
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

/// A message as an .eml file: in a temporary folder for dragging, or saved where the user says.
@MainActor
enum MessageFiles {
    private static let root: URL = {
        let u = FileManager.default.temporaryDirectory.appendingPathComponent("Messages", isDirectory: true)
        try? FileManager.default.createDirectory(at: u, withIntermediateDirectories: true)
        return u
    }()

    /// The message as it arrived, written to a temporary .eml file named after its subject.
    static func emlFile(messageId: ID, subject: String, api: APIClient) async throws -> URL {
        let data = try await api.rawMessage(messageId)
        let dir = root.appendingPathComponent(UUID().uuidString, isDirectory: true)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let url = dir.appendingPathComponent(MessageExport.fileName(subject: subject, ext: "eml"))
        try data.write(to: url, options: .atomic)
        return url
    }

    /// File ▸ Save as .eml…
    static func saveEML(_ message: Message, api: APIClient) {
        let panel = NSSavePanel()
        panel.nameFieldStringValue = MessageExport.fileName(subject: message.subject, ext: "eml")
        panel.allowedContentTypes = [UTType(filenameExtension: "eml") ?? .data]
        panel.canCreateDirectories = true
        guard panel.runModal() == .OK, let dest = panel.url else { return }
        Task {
            do {
                let data = try await api.rawMessage(message.id)
                try data.write(to: dest, options: .atomic)
                ToastCenter.shared.show(String(localized: "Saved \(dest.lastPathComponent)"), actionTitle: String(localized: "Show")) {
                    NSWorkspace.shared.activateFileViewerSelecting([dest])
                }
            } catch {
                ToastCenter.shared.show(String(localized: "Couldn't save: \(error.localizedDescription)"))
            }
        }
    }

    /// A file promise for dragging a message to Finder or another app: fetched on drop.
    static func register(_ provider: NSItemProvider, subject: String, api: APIClient, messageId: @escaping @Sendable () async throws -> ID) {
        let type = UTType(filenameExtension: "eml") ?? .data
        provider.suggestedName = MessageExport.fileName(subject: subject, ext: "eml")
        provider.registerFileRepresentation(forTypeIdentifier: type.identifier, fileOptions: [], visibility: .all) { done in
            Task { @MainActor in
                do {
                    let id = try await messageId()
                    done(try await emlFile(messageId: id, subject: subject, api: api), false, nil)
                } catch {
                    done(nil, false, error)
                }
            }
            return nil
        }
    }

    static func dragProvider(for message: Message, api: APIClient) -> NSItemProvider {
        let provider = NSItemProvider()
        let id = message.id
        register(provider, subject: message.subject, api: api) { id }
        return provider
    }
}

// MARK: Translation

/// "Translate to English" when the message is in another language; the system's translation
/// (on this Mac, nothing is sent to Postern or the Hub) opens over the message.
struct TranslationBanner: View {
    let source: Locale.Language
    let translate: () -> Void
    let dismiss: () -> Void

    var body: some View {
        HStack(spacing: 8) {
            Image(systemName: "translate").foregroundStyle(Color.accentColor)
            Text("This message is in \(MessageExport.languageName(source)).")
                .font(.callout)
                .foregroundStyle(.secondary)
            Spacer(minLength: 8)
            Button("Translate to \(MessageExport.languageName(MessageExport.uiLanguage))", action: translate)
                .controlSize(.small)
                .accessibilityIdentifier("translate.banner")
            Button {
                dismiss()
            } label: {
                Image(systemName: "xmark").font(.system(size: 9, weight: .bold))
            }
            .buttonStyle(.borderless)
            .help("Don’t Translate")
            .accessibilityLabel("Don’t Translate")
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 6)
        .background(Color.accentColor.opacity(0.07), in: RoundedRectangle(cornerRadius: 8))
    }
}

/// The language of each body, worked out once (the recogniser reads up to 4,000 characters).
@MainActor
final class LanguageCache {
    static let shared = LanguageCache()
    private struct Entry { var language: Locale.Language? }
    private var entries: [String: Entry] = [:]

    /// A language other than the app's, or nil.
    func language(of body: MessageBody) -> Locale.Language? {
        let key = "\(body.messageId)|\(body.html?.count ?? 0)|\(body.text?.count ?? 0)"
        if let e = entries[key] { return e.language }
        let lang = MessageExport.shouldOfferTranslation(EmailDocument.readableText(of: body))
        if entries.count > 500 { entries.removeAll() }
        entries[key] = Entry(language: lang)
        return lang
    }
}

// MARK: Message windows

/// What a message window shows: a conversation, or a message attached to another one.
enum MessageWindowTarget: Codable, Hashable {
    case thread(ID)
    case attachment(id: ID, title: String)
}

extension WindowID {
    static let message = "message"
}

@MainActor
enum MessageWindows {
    static func open(_ target: MessageWindowTarget) {
        ComposeRouter.shared.openWindow?(id: WindowID.message, value: target)
    }
}

struct MessageWindowRoot: View {
    let target: MessageWindowTarget?
    @Environment(AppSession.self) private var session
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        Group {
            if let store = session.store, let target {
                switch target {
                case .thread(let id):
                    ThreadWindow(store: store, engineOrigin: session.engineEndpoint?.url.absoluteString, threadId: id)
                case .attachment(let id, let title):
                    AttachedMessageView(attachmentId: id, title: title, api: store.api, engineOrigin: session.engineEndpoint?.url.absoluteString)
                }
            } else {
                ContentUnavailableView("Message Not Available", systemImage: "envelope")
            }
        }
        .frame(minWidth: 520, minHeight: 420)
    }
}

/// One conversation in its own window, with the same actions as in the main window.
private struct ThreadWindow: View {
    @State private var model: WindowModel
    @Environment(\.dismiss) private var dismiss
    let store: MailStore

    init(store: MailStore, engineOrigin: String?, threadId: ID) {
        self.store = store
        let m = WindowModel(store: store, engineOrigin: engineOrigin)
        m.selection = [threadId]
        _model = State(initialValue: m)
    }

    var body: some View {
        @Bindable var model = model
        Group {
            if let d = model.detail {
                ConversationView(detail: d, model: model)
                    .navigationTitle(d.thread?.subject ?? d.messages.last?.subject ?? String(localized: "Message"))
            } else {
                // Archived, trashed or moved from here: the window has done its job.
                Color.clear.onAppear { dismiss() }
            }
        }
        .toolbar {
            ToolbarItemGroup {
                Button { model.archive() } label: { Label("Archive", systemImage: "archivebox") }
                    .disabled(!model.canArchive)
                Button { model.trash() } label: { Label("Move to Trash", systemImage: "trash") }
                Button { model.reply(.reply) } label: { Label("Reply", systemImage: "arrowshape.turn.up.left") }
                Button { model.reply(.forward) } label: { Label("Forward", systemImage: "arrowshape.turn.up.right") }
            }
        }
        .overlay { ToastOverlay() }
        .sheet(item: $model.sourceMessage) { m in SourceView(message: m, api: store.api) }
        .confirmationDialog(model.confirmation.map(MailWindow.confirmTitle) ?? "", isPresented: Binding(get: { model.confirmation != nil }, set: { if !$0 { model.confirmation = nil } }),
                            presenting: model.confirmation) { c in
            MailWindow.confirmActions(c, model: model)
        } message: { c in
            Text(MailWindow.confirmMessage(c))
        }
        .focusedSceneValue(\.windowModel, model)
        .onDisappear { model.close() }
    }
}

/// A message attached to another one (a forwarded .eml), opened as a message.
struct AttachedMessageView: View {
    let attachmentId: ID
    let title: String
    let api: APIClient
    let engineOrigin: String?
    @State private var message: EmbeddedMessage?
    @State private var error: String?
    @State private var height: CGFloat = 0
    @State private var plain = false

    var body: some View {
        Group {
            if let m = message {
                ScrollView {
                    VStack(alignment: .leading, spacing: 12) {
                        header(m)
                        Divider()
                        if m.remoteContent == .blocked {
                            Banner(symbol: "photo.badge.exclamationmark", tint: Color.secondary, text: String(localized: "Pictures from the sender are hidden to protect your privacy."),
                                   action: (String(localized: "Load Pictures"), { Task { await load(remote: true) } }))
                        }
                        let content = EmailDocument.content(for: m.body(id: attachmentId), plainText: plain)
                        MailWebView(html: content.html, appearance: content.appearance, engineOrigin: engineOrigin, height: $height)
                            .frame(height: max(height, 40))
                        if !m.fileAttachments.isEmpty {
                            AttachmentStrip(attachments: m.fileAttachments.map(\.asAttachment), api: api)
                        }
                    }
                    .padding(20)
                }
                .modifier(LinkHoverHost())
            } else if let error {
                ContentUnavailableView("Couldn't Open the Message", systemImage: "exclamationmark.triangle", description: Text(error))
            } else {
                ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .background(Color(nsColor: .textBackgroundColor))
        .navigationTitle(message?.subject ?? title)
        .toolbar {
            ToolbarItem {
                Toggle(isOn: $plain) { Label("Show as Plain Text", systemImage: "doc.plaintext") }
                    .help(plain ? Text("Show Formatted") : Text("Show as Plain Text"))
                    .disabled(message?.text == nil && message?.html == nil)
            }
        }
        .task { await load(remote: nil) }
    }

    private func header(_ m: EmbeddedMessage) -> some View {
        HStack(alignment: .top, spacing: 12) {
            AvatarView(address: m.from, size: 36)
            VStack(alignment: .leading, spacing: 3) {
                HStack(alignment: .firstTextBaseline) {
                    Text(m.from.displayName).font(.system(size: 13.5, weight: .semibold))
                    if m.from.name != nil { Text(m.from.email).font(.callout).foregroundStyle(.secondary).textSelection(.enabled) }
                    Spacer()
                    if let s = m.signature { SignatureBadgeButton(signature: s) }
                    if let d = m.date { Text(MailDate.long(d)).font(.callout).foregroundStyle(.secondary) }
                }
                Text(m.subject.isEmpty ? String(localized: "(No Subject)") : m.subject).font(.headline).textSelection(.enabled)
                if !m.to.isEmpty {
                    Text("to \(m.to.map(\.displayName).joined(separator: ", "))").font(.callout).foregroundStyle(.secondary)
                }
                if !m.cc.isEmpty {
                    Text("cc \(m.cc.map(\.displayName).joined(separator: ", "))").font(.callout).foregroundStyle(.secondary)
                }
            }
        }
    }

    private func load(remote: Bool?) async {
        do {
            message = try await api.embeddedMessage(attachmentId: attachmentId, loadRemote: remote)
        } catch {
            if message == nil { self.error = error.localizedDescription }
        }
    }
}
