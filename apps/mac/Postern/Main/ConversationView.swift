import PosternKit
import SwiftUI
import UniformTypeIdentifiers

/// The reading pane: the conversation's subject, then each message, oldest first.
/// Read history is folded to one line; unread and newest messages are open.
struct ConversationView: View {
    let detail: ThreadDetailStore
    let store: MailStore
    let engineOrigin: String?

    var body: some View {
        Group {
            if let error = detail.error, detail.messages.isEmpty {
                ContentUnavailableView {
                    Label("Couldn't Open This Conversation", systemImage: "exclamationmark.triangle")
                } description: {
                    Text(error)
                } actions: {
                    Button("Try Again") { Task { await detail.load() } }
                }
            } else if detail.messages.isEmpty {
                ProgressView()
                    .controlSize(.small)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                ScrollView {
                    VStack(alignment: .leading, spacing: 0) {
                        header
                        ForEach(detail.messages) { m in
                            Divider().padding(.horizontal, 20)
                            MessageView(message: m, detail: detail, store: store, engineOrigin: engineOrigin)
                                .id(m.id)
                        }
                    }
                    .padding(.bottom, 24)
                }
            }
        }
        .background(Color(nsColor: .textBackgroundColor))
    }

    private var header: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(subject)
                .font(.title2.weight(.semibold))
                .textSelection(.enabled)
                .fixedSize(horizontal: false, vertical: true)
            HStack(spacing: 6) {
                ForEach(mailboxes) { mb in
                    Chip(text: mb.title, color: mb.swiftColor, symbol: "tray.fill")
                }
                ForEach(tags) { tag in
                    Chip(text: tag.name, color: tag.swiftColor, symbol: "tag.fill")
                }
                if let n = detail.thread?.messageCount, n > 1 {
                    Text("\(n) messages")
                        .font(.callout)
                        .foregroundStyle(.secondary)
                }
            }
        }
        .padding(.horizontal, 20)
        .padding(.top, 18)
        .padding(.bottom, 14)
    }

    private var subject: String {
        let s = detail.thread?.subject ?? detail.messages.last?.subject ?? ""
        return s.isEmpty ? String(localized: "(No Subject)") : s
    }

    private var mailboxes: [Mailbox] {
        (detail.thread?.mailboxIds ?? []).compactMap { store.mailbox($0) }
    }

    private var tags: [PosternKit.Tag] {
        (detail.thread?.tagIds ?? []).compactMap { store.tag($0) }
    }
}

struct Chip: View {
    let text: String
    let color: Color
    let symbol: String

    var body: some View {
        HStack(spacing: 4) {
            Image(systemName: symbol)
                .font(.system(size: 9))
                .foregroundStyle(color)
            Text(text)
                .lineLimit(1)
        }
        .font(.caption)
        .padding(.horizontal, 7)
        .padding(.vertical, 3)
        .background(color.opacity(0.12), in: Capsule())
    }
}

/// One message: folded to a line, or open with its header, warnings and body.
struct MessageView: View {
    let message: Message
    let detail: ThreadDetailStore
    let store: MailStore
    let engineOrigin: String?
    @State private var bodyHeight: CGFloat = 40
    @State private var hovering = false

    private var expanded: Bool { detail.isExpanded(message.id) }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            headerRow
                .contentShape(Rectangle())
                .onTapGesture { detail.toggle(message.id) }
                .onHover { hovering = $0 }
                .accessibilityAddTraits(.isButton)
                .accessibilityHint(expanded ? "Folds this message" : "Shows this message")
            if expanded {
                VStack(alignment: .leading, spacing: 10) {
                    ForEach(message.warnings, id: \.self) { w in
                        Banner(symbol: "exclamationmark.shield.fill", tint: .orange, text: w.message)
                    }
                    bodyView
                    if !message.fileAttachments.isEmpty {
                        AttachmentStrip(attachments: message.fileAttachments)
                    }
                }
                .padding(.leading, 20 + 36 + 10)
                .padding(.trailing, 20)
                .padding(.bottom, 16)
            }
        }
    }

    private var headerRow: some View {
        HStack(alignment: .top, spacing: 10) {
            AvatarView(address: message.from, size: 36)
            VStack(alignment: .leading, spacing: 2) {
                HStack(alignment: .firstTextBaseline) {
                    Text(message.from.displayName)
                        .font(.headline)
                        .lineLimit(1)
                    if expanded, message.from.name != nil {
                        Text(message.from.email)
                            .font(.callout)
                            .foregroundStyle(.secondary)
                            .lineLimit(1)
                            .truncationMode(.middle)
                    }
                    Spacer(minLength: 8)
                    if message.flagged {
                        Image(systemName: "flag.fill").foregroundStyle(.orange).font(.caption)
                    }
                    if !message.fileAttachments.isEmpty {
                        Image(systemName: "paperclip").foregroundStyle(.secondary).font(.caption)
                    }
                    Text(expanded ? MailDate.long(message.date) : MailDate.short(message.date))
                        .font(.callout)
                        .foregroundStyle(.secondary)
                        .fixedSize()
                        .help(message.date.formatted(date: .complete, time: .standard))
                }
                if expanded {
                    recipients
                } else {
                    Text(message.snippet.isEmpty ? " " : message.snippet)
                        .font(.callout)
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                }
            }
        }
        .padding(.horizontal, 20)
        .padding(.vertical, 12)
        .background(hovering && !expanded ? Color.primary.opacity(0.03) : .clear)
    }

    @ViewBuilder
    private var recipients: some View {
        let to = message.to.map(\.displayName).joined(separator: ", ")
        let cc = message.cc.map(\.displayName).joined(separator: ", ")
        VStack(alignment: .leading, spacing: 1) {
            if !to.isEmpty {
                (Text("To: ").foregroundStyle(.tertiary) + Text(to))
                    .lineLimit(2)
            }
            if !cc.isEmpty {
                (Text("Cc: ").foregroundStyle(.tertiary) + Text(cc))
                    .lineLimit(2)
            }
        }
        .font(.callout)
        .foregroundStyle(.secondary)
        .textSelection(.enabled)
    }

    @ViewBuilder
    private var bodyView: some View {
        switch detail.bodies[message.id] {
        case .loaded(let b):
            if b.remoteContent == .blocked {
                Banner(symbol: "photo.badge.exclamationmark", tint: .secondary,
                       text: String(localized: "Remote images are hidden to protect your privacy."),
                       action: (String(localized: "Load Images"), { detail.loadRemoteImages(message.id) }))
            }
            if let html = b.html {
                webBody(html)
            } else if let text = b.text {
                webBody(EmailDocument.textAsHTML(text), appearance: .themed)
            } else {
                Text("This message has no text.")
                    .foregroundStyle(.secondary)
            }
        case .failed(let error):
            Banner(symbol: "exclamationmark.triangle.fill", tint: .orange, text: error,
                   action: (String(localized: "Try Again"), { Task { await detail.loadBody(message.id) } }))
        case .loading, nil:
            ProgressView()
                .controlSize(.small)
                .frame(maxWidth: .infinity, minHeight: 60)
        }
    }

    private func webBody(_ html: String, appearance: EmailDocument.Appearance? = nil) -> some View {
        let look = appearance ?? EmailDocument.appearance(of: html)
        return MailWebView(html: html, appearance: look, engineOrigin: engineOrigin, height: $bodyHeight)
            .frame(height: max(bodyHeight, 20))
            .overlay {
                if look == .sheet {
                    RoundedRectangle(cornerRadius: 8).strokeBorder(Color.primary.opacity(0.08))
                }
            }
    }
}

struct AvatarView: View {
    let address: Address
    let size: CGFloat

    var body: some View {
        Circle()
            .fill(Avatar.color(address.email).gradient)
            .overlay {
                Text(Avatar.initials(address))
                    .font(.system(size: size * 0.4, weight: .medium, design: .rounded))
                    .foregroundStyle(.white)
            }
            .frame(width: size, height: size)
            .accessibilityHidden(true)
    }
}

struct Banner: View {
    let symbol: String
    let tint: Color
    let text: String
    var action: (String, () -> Void)?

    var body: some View {
        HStack(spacing: 8) {
            Image(systemName: symbol).foregroundStyle(tint)
            Text(text)
                .font(.callout)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            Spacer(minLength: 8)
            if let action {
                Button(action.0, action: action.1)
                    .controlSize(.small)
            }
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 7)
        .background(Color.primary.opacity(0.04), in: RoundedRectangle(cornerRadius: 7))
    }
}

/// The message's files (name, kind and size). Opening them comes with Quick Look in step 4.
struct AttachmentStrip: View {
    let attachments: [Attachment]

    var body: some View {
        FlowLayout(spacing: 6) {
            ForEach(attachments) { a in
                HStack(spacing: 6) {
                    Image(nsImage: NSWorkspace.shared.icon(for: .init(mimeType: a.contentType) ?? .data))
                        .resizable()
                        .frame(width: 20, height: 20)
                    VStack(alignment: .leading, spacing: 0) {
                        Text(a.filename.isEmpty ? String(localized: "Attachment") : a.filename)
                            .lineLimit(1)
                            .truncationMode(.middle)
                        Text(a.size.formatted(.byteCount(style: .file)))
                            .foregroundStyle(.secondary)
                    }
                    .font(.caption)
                }
                .padding(.horizontal, 8)
                .padding(.vertical, 5)
                .frame(maxWidth: 240, alignment: .leading)
                .background(Color.primary.opacity(0.05), in: RoundedRectangle(cornerRadius: 7))
                .help(a.filename)
            }
        }
    }
}

/// Wraps its children onto as many lines as needed.
struct FlowLayout: Layout {
    var spacing: CGFloat = 6

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let width = proposal.width ?? .infinity
        var x: CGFloat = 0, y: CGFloat = 0, rowH: CGFloat = 0, maxX: CGFloat = 0
        for s in subviews {
            let size = s.sizeThatFits(.unspecified)
            if x > 0, x + size.width > width {
                x = 0
                y += rowH + spacing
                rowH = 0
            }
            x += size.width + spacing
            rowH = max(rowH, size.height)
            maxX = max(maxX, x - spacing)
        }
        return CGSize(width: maxX, height: y + rowH)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        var x = bounds.minX, y = bounds.minY, rowH: CGFloat = 0
        for s in subviews {
            let size = s.sizeThatFits(.unspecified)
            if x > bounds.minX, x + size.width > bounds.maxX {
                x = bounds.minX
                y += rowH + spacing
                rowH = 0
            }
            s.place(at: CGPoint(x: x, y: y), proposal: .unspecified)
            x += size.width + spacing
            rowH = max(rowH, size.height)
        }
    }
}
