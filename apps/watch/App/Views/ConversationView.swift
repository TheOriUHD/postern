import SwiftUI

/// A conversation: the newest message as text, earlier ones folded, actions at the bottom.
struct ConversationView: View {
    @State private var conversation: ConversationModel
    @State private var expanded: Set<ID> = []
    @State private var showActions = false
    @State private var showReply = false
    @State private var showSnooze = false
    @Environment(\.dismiss) private var dismiss
    private let model = AppModel.shared

    init(threadId: ID, summary: ThreadSummary?) {
        _conversation = State(initialValue: ConversationModel(threadId: threadId, summary: summary))
    }

    private var thread: ThreadSummary? { conversation.current }

    var body: some View {
        ScrollViewReader { proxy in
        ScrollView {
            VStack(alignment: .leading, spacing: 10) {
                if let thread {
                    Text(MailFormat.subject(thread.subject))
                        .font(.headline)
                        .fixedSize(horizontal: false, vertical: true)
                        .accessibilityAddTraits(.isHeader)
                }
                if conversation.failed {
                    failure
                } else if !conversation.loaded {
                    if let thread { snippetPreview(thread) }
                    ProgressView().frame(maxWidth: .infinity)
                } else {
                    if !conversation.older.isEmpty { olderMessages }
                    if let newest = conversation.newest {
                        MessageView(message: newest, content: conversation.bodies[newest.id], loading: conversation.loadingBodies.contains(newest.id), me: model.me)
                    }
                    if let thread { actionButtons(thread).id("end") }
                }
            }
            .padding(.horizontal, 2)
            .padding(.bottom, 4)
        }
        .onChange(of: conversation.bodies.count) {
            if DevScreen.scrollToEnd { withAnimation { proxy.scrollTo("end", anchor: .bottom) } }
        }
        }
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            if thread != nil {
                ToolbarItem(placement: .topBarTrailing) {
                    Button {
                        showActions = true
                    } label: {
                        Image(systemName: "ellipsis")
                            .accessibilityLabel(String(localized: "More Actions"))
                    }
                }
            }
        }
        .sheet(isPresented: $showActions) {
            if let thread {
                ThreadActionsView(thread: thread, canReply: conversation.newest != nil, onReply: { showReply = true }, onDone: { removed in
                    if removed { dismiss() }
                })
            }
        }
        .sheet(isPresented: $showSnooze) {
            if let thread {
                NavigationStack { SnoozeView(thread: thread, onDone: { showSnooze = false; dismiss() }) }
            }
        }
        .sheet(isPresented: $showReply) {
            if let newest = conversation.newest {
                ReplyView(message: newest)
            }
        }
        .task {
            ConversationModel.openThreadId = conversation.threadId
            if let t = thread { model.opened(t) }
            await conversation.load()
            if let t = conversation.thread, conversation.current?.isUnread ?? t.isUnread { model.opened(t) }
            switch DevScreen.current {
            case .actions: showActions = true
            case .reply: showReply = true
            case .snooze: showSnooze = true
            default: break
            }
        }
        .onDisappear {
            if ConversationModel.openThreadId == conversation.threadId { ConversationModel.openThreadId = nil }
        }
        .userActivity(Handoff.conversationType, isActive: conversation.newest != nil) { activity in
            Handoff.configure(activity, thread: thread, newest: conversation.newest)
        }
    }

    /// At the end of the message, where reading stops: Reply, then Archive and Trash.
    private func actionButtons(_ t: ThreadSummary) -> some View {
        VStack(spacing: 6) {
            Button {
                showReply = true
            } label: {
                Label(String(localized: "Reply"), systemImage: "arrowshape.turn.up.left.fill")
                    .frame(maxWidth: .infinity)
            }
            .tint(.accentColor)
            .disabled(conversation.newest == nil)
            HStack(spacing: 6) {
                Button {
                    act(.archive, t)
                } label: {
                    Image(systemName: ThreadAction.archive.symbol(for: t))
                        .frame(maxWidth: .infinity)
                        .accessibilityLabel(ThreadAction.archive.title(for: t))
                }
                .tint(.indigo)
                Button(role: .destructive) {
                    act(.trash, t)
                } label: {
                    Image(systemName: ThreadAction.trash.symbol(for: t))
                        .frame(maxWidth: .infinity)
                        .accessibilityLabel(ThreadAction.trash.title(for: t))
                }
                .tint(.red)
                Button {
                    model.perform(.toggleStar, on: t)
                } label: {
                    Image(systemName: ThreadAction.toggleStar.symbol(for: t))
                        .frame(maxWidth: .infinity)
                        .accessibilityLabel(ThreadAction.toggleStar.title(for: t))
                }
                .tint(.yellow)
            }
        }
        .buttonStyle(.bordered)
        .padding(.top, 6)
    }

    private func act(_ action: ThreadAction, _ t: ThreadSummary) {
        model.perform(action, on: t)
        if action == .archive || action == .trash { dismiss() }
    }

    private func snippetPreview(_ t: ThreadSummary) -> some View {
        Text(PlainText.oneLine(t.snippet))
            .font(.body)
            .foregroundStyle(.secondary)
    }

    private var failure: some View {
        VStack(spacing: 8) {
            Label(model.connection == .offline ? String(localized: "Can't reach your Hub.") : String(localized: "This conversation couldn't be loaded."), systemImage: "exclamationmark.triangle")
                .font(.footnote)
                .foregroundStyle(.secondary)
            Button(String(localized: "Try Again")) { Task { await conversation.load() } }
        }
        .frame(maxWidth: .infinity)
    }

    @ViewBuilder
    private var olderMessages: some View {
        ForEach(conversation.older) { m in
            if expanded.contains(m.id) {
                MessageView(message: m, content: conversation.bodies[m.id], loading: conversation.loadingBodies.contains(m.id), me: model.me, compactHeader: true)
                    .onTapGesture { expanded.remove(m.id) }
                Divider()
            } else {
                Button {
                    expanded.insert(m.id)
                    Task { await conversation.loadBody(m.id) }
                } label: {
                    CollapsedMessageRow(message: m)
                }
                .buttonStyle(.plain)
            }
        }
    }
}

/// An earlier message, folded: sender, date and one line.
struct CollapsedMessageRow: View {
    let message: Message

    var body: some View {
        VStack(alignment: .leading, spacing: 1) {
            HStack(alignment: .firstTextBaseline) {
                Text(MailFormat.sender(message.from))
                    .font(.footnote.weight(.semibold))
                    .lineLimit(1)
                Spacer(minLength: 2)
                Text(MailFormat.rowDate(message.date))
                    .font(.caption2)
                    .foregroundStyle(.secondary)
            }
            let snippet = PlainText.oneLine(message.snippet)
            if !snippet.isEmpty {
                Text(snippet)
                    .font(.footnote)
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
            }
        }
        .padding(.horizontal, 8)
        .padding(.vertical, 6)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Color.white.opacity(0.08), in: RoundedRectangle(cornerRadius: 10, style: .continuous))
        .accessibilityElement(children: .combine)
        .accessibilityHint(String(localized: "Shows this message"))
    }
}

/// One message: who, to whom, when, and its text.
struct MessageView: View {
    let message: Message
    let content: PlainBody?
    let loading: Bool
    let me: Set<String>
    var compactHeader = false

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            VStack(alignment: .leading, spacing: 1) {
                HStack(alignment: .firstTextBaseline) {
                    Text(MailFormat.sender(message.from))
                        .font(compactHeader ? .footnote.weight(.semibold) : .subheadline.weight(.semibold))
                        .lineLimit(1)
                    Spacer(minLength: 2)
                    Text(MailFormat.rowDate(message.date))
                        .font(.caption2)
                        .foregroundStyle(.secondary)
                }
                if !compactHeader, let to = recipients {
                    Text(to)
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                }
            }
            .accessibilityElement(children: .combine)

            if let b = content {
                Text(b.text)
                    .font(.body)
                    .fixedSize(horizontal: false, vertical: true)
                if b.imageCount > 0 || b.truncated || !message.fileAttachments.isEmpty {
                    PhoneHint(images: b.imageCount, truncated: b.truncated, attachments: message.fileAttachments)
                }
            } else if loading {
                Text(PlainText.oneLine(message.snippet))
                    .font(.body)
                    .foregroundStyle(.secondary)
                ProgressView().frame(maxWidth: .infinity)
            } else {
                Text(PlainText.oneLine(message.snippet))
                    .font(.body)
            }
        }
    }

    /// "to me, Grace".
    private var recipients: String? {
        let names = (message.to + message.cc).map { $0.shortName(me: me, meLabel: String(localized: "recipient.me", defaultValue: "me")) }
        guard !names.isEmpty else { return nil }
        let shown = names.prefix(3).joined(separator: ", ")
        let more = names.count > 3 ? " +\(names.count - 3)" : ""
        return String(localized: "to \(shown)\(more)")
    }
}

/// What the watch leaves to the phone: pictures, files, the rest of a long text.
struct PhoneHint: View {
    let images: Int
    let truncated: Bool
    let attachments: [Attachment]

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            if truncated {
                Label(String(localized: "Continued on iPhone"), systemImage: "text.append")
            }
            if images > 0 {
                Label(images == 1 ? String(localized: "1 picture") : String(localized: "\(images) pictures"), systemImage: "photo")
            }
            ForEach(attachments.prefix(3)) { a in
                Label(a.filename.isEmpty ? String(localized: "Attachment") : a.filename, systemImage: "paperclip")
                    .lineLimit(1)
            }
            if attachments.count > 3 {
                Label(attachments.count == 4 ? String(localized: "1 more file") : String(localized: "\(attachments.count - 3) more files"), systemImage: "paperclip")
            }
            HStack(spacing: 4) {
                Image(systemName: "iphone")
                Text(String(localized: "Open on iPhone"))
            }
            .foregroundStyle(.secondary)
        }
        .font(.footnote)
        .padding(8)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Color.white.opacity(0.08), in: RoundedRectangle(cornerRadius: 10, style: .continuous))
        .accessibilityElement(children: .combine)
    }
}
