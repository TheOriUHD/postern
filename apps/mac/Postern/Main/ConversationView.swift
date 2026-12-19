import AppKit
import PosternKit
import SwiftUI
import UniformTypeIdentifiers

/// The reading pane: subject and state, then each message, oldest first. Read history is
/// folded; unread and newest messages are open. Replies are written under the conversation.
struct ConversationView: View {
    let detail: ThreadDetailStore
    let model: WindowModel
    @State private var showFolded = false
    @State private var summarizing = false

    private var store: MailStore { model.store }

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
                ConversationSkeleton()
            } else {
                ScrollViewReader { proxy in
                    ScrollView {
                        VStack(alignment: .leading, spacing: 0) {
                            header
                            if detail.thread?.screened == true, let sender = detail.messages.last(where: { !$0.isDraft })?.from {
                                ScreenerBanner(email: sender.email, name: sender.displayName, model: model)
                                    .padding(.horizontal, 20)
                                    .padding(.bottom, 12)
                            }
                            messages
                            replyArea
                                .id("reply")
                        }
                        .padding(.bottom, 28)
                    }
                    .accessibilityIdentifier("conversation")
                    .modifier(LinkHoverHost())
                    .onChange(of: model.inlineReply?.id) { _, id in
                        if id != nil { Motion.animate { proxy.scrollTo("reply", anchor: .bottom) } }
                    }
                    // Opened from a message row (conversations off): that message, not the top.
                    .onChange(of: detail.focusMessageId, initial: true) { _, id in
                        guard let id else { return }
                        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) { withAnimation { proxy.scrollTo(id, anchor: .top) } }
                    }
                }
            }
        }
        .background(Color(nsColor: .textBackgroundColor))
        // A changed "Pictures in messages" applies to what is already open.
        .onChange(of: store.settings.remoteImages) { _, _ in detail.reloadBodiesForPictureSetting() }
        .task(id: store.settings.stripLinkTracking) { MailWebView.cleanLinks = store.settings.stripLinkTracking }
        // Handoff: the conversation can be continued on another Mac signed in to the same Hub.
        // Thread ids are per device, so the newest message's Message-ID identifies it.
        .userActivity(SystemIntegration.conversationActivity, isActive: handoffHeader != nil) { activity in
            activity.title = subject
            activity.isEligibleForHandoff = true
            activity.isEligibleForSearch = false
            activity.isEligibleForPublicIndexing = false
            activity.userInfo = ["messageIdHeader": handoffHeader ?? "", "hubUrl": AppDelegate.session?.saved?.hubURL ?? ""]
            activity.requiredUserInfoKeys = ["messageIdHeader"]
        }
    }

    // MARK: Header

    private var header: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text(subject)
                .font(.system(size: 20, weight: .semibold))
                .textSelection(.enabled)
                .fixedSize(horizontal: false, vertical: true)
            FlowLayout(spacing: 6) {
                ForEach(mailboxes) { mb in
                    MailChip(text: mb.title, color: mb.swiftColor, symbol: "tray.fill")
                }
                ForEach(tags) { tag in
                    MailChip(text: tag.name, color: tag.swiftColor, symbol: "tag.fill") {
                        model.setTag([detail.threadId], tag: tag, add: false)
                    }
                }
                if let t = detail.thread {
                    if let s = t.snoozedUntil, s > Date() {
                        MailChip(text: String(localized: "Snoozed until \(MailDate.long(s))"), color: .purple, symbol: "clock.fill",
                                 removeLabel: "Unsnooze") { model.snooze([t.id], until: nil) }
                    }
                    if let f = t.followUpAt {
                        MailChip(text: String(localized: "Follow-up \(MailDate.long(f))"), color: .purple, symbol: "arrowshape.turn.up.backward.badge.clock",
                                 removeLabel: "Remove Follow-Up") { model.followUp([t.id], at: nil) }
                    }
                    if MailSummary.isAvailable {
                        Button {
                            summarizing = true
                        } label: {
                            MailChip(text: String(localized: "Summarize"), color: .accentColor, symbol: "apple.intelligence")
                        }
                        .buttonStyle(.plain)
                        .help("A few lines about this conversation, written on this Mac by Apple Intelligence")
                        .popover(isPresented: $summarizing, arrowEdge: .bottom) { SummaryPopover(detail: detail) }
                    }
                    if t.muted { MailChip(text: String(localized: "Muted"), color: .secondary, symbol: "bell.slash.fill") }
                    if t.pinned { MailChip(text: String(localized: "Pinned"), color: .orange, symbol: "pin.fill") }
                    if let m = detail.messages.last(where: { $0.listUnsubscribe != nil }) {
                        Button {
                            model.confirmation = .unsubscribe(t, m)
                        } label: {
                            MailChip(text: String(localized: "Unsubscribe"), color: .accentColor, symbol: "envelope.badge.shield.half.filled")
                        }
                        .buttonStyle(.plain)
                        .help("Unsubscribe from this mailing list and archive the conversation")
                        .accessibilityIdentifier("unsubscribe")
                    }
                }
            }
        }
        .padding(.horizontal, 20)
        .padding(.top, 18)
        .padding(.bottom, 12)
    }

    private var handoffHeader: String? {
        detail.messages.last { !$0.isDraft && !$0.messageIdHeader.isEmpty }?.messageIdHeader
    }

    private var subject: String {
        let s = detail.thread?.subject ?? detail.messages.last?.subject ?? ""
        return s.isEmpty ? String(localized: "(No Subject)") : s
    }

    private var mailboxes: [Mailbox] {
        store.mailboxes.count > 1 ? (detail.thread?.mailboxIds ?? []).compactMap { store.mailbox($0) } : []
    }

    private var tags: [PosternKit.Tag] {
        (detail.thread?.tagIds ?? []).compactMap { store.tag($0) }
    }

    // MARK: Messages

    /// Runs of three or more folded messages become one "N earlier messages" line.
    private var items: [ThreadDetailStore.Item] {
        let shown = detail.messages.filter { !$0.isDraft }
        return ThreadDetailStore.items(shown, foldRead: !showFolded && store.settings.conversationView, isExpanded: detail.isExpanded)
    }

    private var messages: some View {
        ForEach(items) { item in
            switch item {
            case .message(let m):
                Divider().padding(.horizontal, 20)
                MessageView(message: m, detail: detail, model: model)
                    .id(m.id)
            case .folded(let ms):
                Divider().padding(.horizontal, 20)
                Button {
                    Motion.animate(.snappy) { showFolded = true }
                } label: {
                    HStack {
                        Spacer()
                        Text("\(ms.count) earlier messages")
                            .font(.callout.weight(.medium))
                            .foregroundStyle(Color.accentColor)
                        Spacer()
                    }
                    .padding(.vertical, 8)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }
        }
    }

    // MARK: Reply

    @ViewBuilder
    private var replyArea: some View {
        if let r = model.inlineReply {
            VStack(spacing: 0) {
                ComposeView(model: r, style: .inline, close: { model.endInlineReply() }, popOut: { model.popOutInlineReply() })
            }
            .background(RoundedRectangle(cornerRadius: 12).fill(Color(nsColor: .controlBackgroundColor)))
            .overlay(RoundedRectangle(cornerRadius: 12).strokeBorder(.separator))
            .shadow(color: .black.opacity(0.06), radius: 6, y: 2)
            .padding(.horizontal, 20)
            .padding(.top, 14)
            .transition(.slide(from: .bottom))
        } else {
            VStack(alignment: .leading, spacing: 10) {
                if let d = store.drafts.first(where: { $0.threadId == detail.threadId }) {
                    Button {
                        model.compose(.init(kind: .draft(id: d.id)))
                    } label: {
                        Label("Continue Your Draft…", systemImage: "pencil")
                    }
                    .buttonStyle(.link)
                }
                HStack(spacing: 8) {
                    let primary: ReplyMode = store.settings.defaultReply == .replyAll ? .replyAll : .reply
                    Button { model.reply(primary) } label: {
                        Label(primary == .reply ? String(localized: "Reply") : String(localized: "Reply All"), systemImage: primary == .reply ? "arrowshape.turn.up.left" : "arrowshape.turn.up.left.2")
                    }
                    Button { model.reply(primary == .reply ? .replyAll : .reply) } label: {
                        Label(primary == .reply ? String(localized: "Reply All") : String(localized: "Reply"), systemImage: primary == .reply ? "arrowshape.turn.up.left.2" : "arrowshape.turn.up.left")
                    }
                    Button { model.reply(.forward) } label: { Label("Forward", systemImage: "arrowshape.turn.up.right") }
                }
                .controlSize(.large)
            }
            .padding(.horizontal, 20)
            .padding(.top, 16)
        }
    }
}

/// A rounded label with a colour and symbol; with `remove`, an × appears on hover.
struct MailChip: View {
    let text: String
    let color: Color
    let symbol: String
    var removeLabel: LocalizedStringKey = "Remove"
    var remove: (() -> Void)?
    @State private var hover = false

    var body: some View {
        HStack(spacing: 4) {
            Image(systemName: symbol)
                .font(.system(size: 9))
                .foregroundStyle(color)
            Text(text)
                .lineLimit(1)
            if let remove, hover {
                Button(action: remove) {
                    Image(systemName: "xmark").font(.system(size: 8, weight: .bold))
                }
                .buttonStyle(.plain)
                .foregroundStyle(.secondary)
                .help(removeLabel)
                .accessibilityLabel(removeLabel)
            }
        }
        .font(.caption)
        .padding(.horizontal, 8)
        .padding(.vertical, 3)
        .background(color.opacity(0.13), in: Capsule())
        .onHover { hover = $0 }
    }
}

/// First-time sender held by the Screener: let them in or screen them out.
private struct ScreenerBanner: View {
    let email: String
    let name: String
    let model: WindowModel

    var body: some View {
        HStack(spacing: 12) {
            Image(systemName: "person.crop.circle.badge.questionmark")
                .font(.title2)
                .foregroundStyle(Color.accentColor)
            VStack(alignment: .leading, spacing: 2) {
                Text("First mail from \(name)").font(.headline)
                Text("Let \(email) reach your Inbox from now on?").font(.callout).foregroundStyle(.secondary)
            }
            Spacer()
            Button("Screen Out") { model.screen(email, allow: false) }
                .accessibilityIdentifier("screener.out")
            Button("Allow") { model.screen(email, allow: true) }
                .buttonStyle(.borderedProminent)
                .accessibilityIdentifier("screener.allow")
        }
        .padding(12)
        .background(Color.accentColor.opacity(0.08), in: RoundedRectangle(cornerRadius: 10))
        .contrastEdge(cornerRadius: 10)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("screenerBanner")
    }
}

/// One message: folded to a line, or open with its header, warnings, body and files.
struct MessageView: View {
    let message: Message
    let detail: ThreadDetailStore
    let model: WindowModel
    /// 0 until the web view has said how tall the message is.
    @State private var bodyHeight: CGFloat = 0
    @State private var waited = false
    @State private var hovering = false
    @State private var darkened: Bool?
    @AppStorage("darkenDesignedMail") private var darkenByDefault = false
    @Environment(\.colorScheme) private var scheme
    /// The system translation over this message.
    @State private var translating = false
    @State private var translationDismissed = false

    private var expanded: Bool { detail.isExpanded(message.id) }
    private var store: MailStore { model.store }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            headerRow
            if expanded {
                VStack(alignment: .leading, spacing: 10) {
                    ForEach(Array(message.dangerWarnings.enumerated()), id: \.offset) { i, w in
                        // A kind this build doesn't know still warns, with a general text when
                        // the Hub sent none. The first banner offers the report.
                        Banner(symbol: "exclamationmark.shield.fill", tint: .red,
                               text: w.message.isEmpty ? String(localized: "This message may not be what it seems. Be careful with links and attachments.") : w.message,
                               action: i == 0 && !message.isDraft && model.query.view != "spam"
                                   ? (String(localized: "Report Phishing…"), { model.askReportPhishing([message.threadId]) }) : nil)
                    }
                    if let invite = message.invite {
                        InviteCard(invite: invite) { model.respond(message, $0) }
                    }
                    bodyView
                    if !message.fileAttachments.isEmpty {
                        AttachmentStrip(attachments: message.fileAttachments, api: store.api,
                                        replyWith: { url in model.compose(ComposeRequest(kind: .reply(mode: .reply, messageId: message.id, threadId: detail.threadId), files: [url])) },
                                        newMessageWith: { url in model.compose(.new(files: [url])) })
                    }
                }
                .padding(.leading, 20 + 36 + 12)
                .padding(.trailing, 20)
                .padding(.bottom, 16)
            }
        }
        .onHover { hovering = $0 }
        .contextMenu { MessageMenu(message: message, detail: detail, model: model, translate: translate) }
        .translationPresentation(isPresented: $translating, text: translationText)
        .task(id: message.from.email) { await model.store.loadVIP(message.from.email) }
    }

    private var headerRow: some View {
        HStack(alignment: .top, spacing: 12) {
            PersonButton(address: message.from, message: message, model: model) {
                SenderAvatar(message: message, api: store.api, size: 36)
            }
            .disabled(message.isDraft)
            // Drag the message out (to Finder, another app) as an .eml file.
            .onDrag { MessageFiles.dragProvider(for: message, api: store.api) }
            VStack(alignment: .leading, spacing: 2) {
                HStack(alignment: .firstTextBaseline, spacing: 6) {
                    // Open, the name opens the card too; folded, a click anywhere unfolds.
                    if expanded && !message.isDraft {
                        PersonButton(address: message.from, message: message, model: model) {
                            senderName
                        }
                        .layoutPriority(1)
                    } else {
                        senderName.layoutPriority(1)
                    }
                    if expanded, message.from.name != nil {
                        // In a narrow pane the hover buttons leave a few letters of the address;
                        // it steps aside for them instead.
                        ViewThatFits(in: .horizontal) {
                            senderAddress.fixedSize()
                            if hovering { Color.clear.frame(width: 0, height: 0) } else { senderAddress }
                        }
                    }
                    if !message.seen { Circle().fill(Color.accentColor).frame(width: 7, height: 7) }
                    Spacer(minLength: 8)
                    if expanded && hovering {
                        hoverActions
                    } else {
                        if message.flagged { Image(systemName: "star.fill").foregroundStyle(.orange).font(.caption) }
                        if !message.fileAttachments.isEmpty { Image(systemName: "paperclip").foregroundStyle(.secondary).font(.caption) }
                    }
                    if expanded, let sig = signature {
                        SignatureBadgeButton(signature: sig)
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
        .contentShape(Rectangle())
        .onTapGesture { Motion.animate(.snappy(duration: 0.2)) { detail.toggle(message.id) } }
        .onDrag { MessageFiles.dragProvider(for: message, api: store.api) }
        .background(hovering && !expanded ? Color.primary.opacity(0.035) : .clear)
        // "contain", not "combine": the hover bar's buttons stay reachable on their own. VoiceOver
        // also gets them as actions, since the bar only shows under the pointer.
        .accessibilityElement(children: .contain)
        .accessibilityLabel(Text("\(message.from.displayName), \(MailDate.long(message.date))\(message.seen ? "" : String(localized: ", unread"))"))
        .accessibilityIdentifier("message.header")
        .accessibilityAction { Motion.animate(.snappy(duration: 0.2)) { detail.toggle(message.id) } }
        .accessibilityAction(named: "Reply") { model.reply(.reply, to: message) }
        .accessibilityAction(named: "Reply All") { model.reply(.replyAll, to: message) }
        .accessibilityAction(named: "Forward") { model.reply(.forward, to: message) }
        .accessibilityHint(expanded ? "Folds this message" : "Shows this message")
    }

    private var senderName: some View {
        Text(message.from.displayName)
            .font(.system(size: 13.5, weight: message.seen ? .semibold : .bold))
            .lineLimit(1)
    }

    private var senderAddress: some View {
        Text(message.from.email)
            .font(.callout)
            .foregroundStyle(.secondary)
            .lineLimit(1)
            .truncationMode(.middle)
            .textSelection(.enabled)
    }

    /// Reply, Reply All, Forward and More, shown while the pointer is over an open message.
    private var hoverActions: some View {
        HStack(spacing: 2) {
            iconButton("arrowshape.turn.up.left", "Reply") { model.reply(.reply, to: message) }
            iconButton("arrowshape.turn.up.left.2", "Reply All") { model.reply(.replyAll, to: message) }
            iconButton("arrowshape.turn.up.right", "Forward") { model.reply(.forward, to: message) }
            if isDesigned && scheme == .dark {
                iconButton(isDarkened ? "sun.max" : "moon", isDarkened ? "Show Original Colors" : "Show in Dark") { darkened = !isDarkened }
            }
            Menu {
                MessageMenu(message: message, detail: detail, model: model, translate: translate)
            } label: {
                Image(systemName: "ellipsis.circle")
            }
            .menuStyle(.borderlessButton)
            .menuIndicator(.hidden)
            .fixedSize()
            .help("More")
            .accessibilityLabel("More")
            .accessibilityIdentifier("message.hover.more")
        }
        .padding(.horizontal, 4)
        .background(.regularMaterial, in: Capsule())
        .transition(.opacity)
    }

    private func iconButton(_ symbol: String, _ label: LocalizedStringKey, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Image(systemName: symbol).frame(width: 24, height: 20)
        }
        .buttonStyle(.borderless)
        .help(label)
        .accessibilityLabel(label)
        .accessibilityIdentifier("message.hover." + symbol)
    }

    @ViewBuilder
    /// To and Cc, each name opening its person's card.
    private var recipients: some View {
        let me = Set(store.mailboxes.map { $0.email.lowercased() })
        return VStack(alignment: .leading, spacing: 1) {
            recipientLine("to", message.to, me: me)
            recipientLine("cc", message.cc, me: me)
        }
        .font(.callout)
        .foregroundStyle(.secondary)
    }

    @ViewBuilder
    private func recipientLine(_ label: LocalizedStringKey, _ people: [Address], me: Set<String>) -> some View {
        if !people.isEmpty {
            Flow(spacing: 0) {
                Text(label).faintText().padding(.trailing, 4)
                ForEach(Array(people.enumerated()), id: \.offset) { i, a in
                    PersonButton(address: a, message: message, model: model) {
                        Text(me.contains(a.email.lowercased()) ? String(localized: "me") : a.displayName)
                            .underline(false)
                    }
                    if i < people.count - 1 { Text(", ") }
                }
            }
        }
    }

    private var isDesigned: Bool {
        if case .loaded(let b) = detail.bodies[message.id], let html = b.html { return EmailDocument.appearance(of: html) == .sheet }
        return false
    }

    private var isDarkened: Bool { darkened ?? darkenByDefault }

    private var signature: MessageSignature? {
        if case .loaded(let b) = detail.bodies[message.id] { return b.signature }
        return nil
    }

    private var plain: Bool { detail.isPlainText(message.id) }

    /// The message's text without quoted history, for the translation.
    private var translationText: String {
        if case .loaded(let b) = detail.shownBody(message.id) ?? detail.bodies[message.id] { return EmailDocument.readableText(of: b) }
        return message.snippet
    }

    private func translate() { translating = true }

    /// A language other than the app's: offer the translation (computed once per body).
    private var foreignLanguage: Locale.Language? {
        guard !translationDismissed, case .loaded(let b) = detail.bodies[message.id] else { return nil }
        return LanguageCache.shared.language(of: b)
    }

    @ViewBuilder
    private var bodyView: some View {
        switch detail.shownBody(message.id) {
        case .loaded(let b):
            if plain {
                HStack(spacing: 8) {
                    Image(systemName: "doc.plaintext").foregroundStyle(.secondary)
                    Text("Shown as plain text").font(.callout).foregroundStyle(.secondary)
                    Spacer(minLength: 8)
                    Button("Show Formatted") { detail.setPlainText(message.id, false) }
                        .controlSize(.small)
                        .accessibilityIdentifier("plainText.formatted")
                }
                .padding(.horizontal, 10)
                .padding(.vertical, 6)
                .background(Color.primary.opacity(0.04), in: RoundedRectangle(cornerRadius: 8))
            } else if b.remoteContent == .blocked {
                RemoteImagesBanner(message: message, model: model, detail: detail)
            }
            if let source = foreignLanguage {
                TranslationBanner(source: source, translate: translate) { translationDismissed = true }
            }
            if b.html != nil || b.text != nil {
                let content = EmailDocument.content(for: b, plainText: plain)
                webBody(content.html, appearance: content.appearance)
            } else {
                Text("This message has no text.")
                    .foregroundStyle(.secondary)
            }
            if !plain, let line = TrackerText.line(blocked: b.trackersBlocked, names: b.trackers, linksCleaned: b.linksCleaned) {
                Label(line, systemImage: "shield.lefthalf.filled")
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                    .accessibilityIdentifier("trackersLine")
            }
        case .failed(let error):
            Banner(symbol: "exclamationmark.triangle.fill", tint: .orange, text: error,
                   action: plain ? (String(localized: "Show Formatted"), { detail.setPlainText(message.id, false) })
                       : (String(localized: "Try Again"), { Task { await detail.loadBody(message.id) } }))
        case .loading, nil:
            if message.bodyState == .unavailable {
                Text("This message's text isn't available on this device.").foregroundStyle(.secondary)
            } else {
                VStack(alignment: .leading, spacing: 8) {
                    ForEach(0..<4, id: \.self) { i in
                        RoundedRectangle(cornerRadius: 3).fill(Color.secondary.opacity(0.12))
                            .frame(maxWidth: i == 3 ? 220 : .infinity).frame(height: 10)
                    }
                }
                .padding(.vertical, 6)
                .accessibilityLabel("Loading message")
            }
        }
    }

    private func webBody(_ html: String, appearance: EmailDocument.Appearance? = nil) -> some View {
        var look = appearance ?? EmailDocument.appearance(of: html)
        if look == .sheet, scheme == .dark, isDarkened { look = .sheetDarkened }
        return MailWebView(html: html, appearance: look, engineOrigin: model.engineOrigin, height: $bodyHeight)
            .frame(height: bodyHeight > 0 ? max(bodyHeight, 20) : 40)
            // Nothing is drawn until the text is there, or an empty box flashes first.
            .opacity(bodyHeight > 0 || waited ? 1 : 0)
            .task {
                try? await Task.sleep(for: .seconds(3))
                waited = true
            }
            .overlay {
                if look != .themed && (bodyHeight > 0 || waited) {
                    RoundedRectangle(cornerRadius: 10).strokeBorder(Color.primary.opacity(scheme == .dark ? 0.15 : 0.08))
                }
            }
            .shadow(color: look != .themed && scheme == .light && bodyHeight > 0 ? .black.opacity(0.05) : .clear, radius: 4, y: 1)
    }
}

/// Pictures from the sender are blocked: load once, or always for this sender or domain.
private struct RemoteImagesBanner: View {
    let message: Message
    let model: WindowModel
    let detail: ThreadDetailStore

    var body: some View {
        HStack(spacing: 8) {
            Image(systemName: "photo.badge.exclamationmark").foregroundStyle(.secondary)
            Text("Pictures from the sender are hidden to protect your privacy.")
                .font(.callout)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            Spacer(minLength: 8)
            Menu {
                Button("Always Load from \(message.from.email)") { model.allowImages(message.from.email, message: message) }
                if let domain = siteDomain {
                    Button("Always Load from \(domain)") { model.allowImages("@\(domain)", message: message) }
                }
            } label: {
                Text("Load Pictures")
            } primaryAction: {
                detail.loadRemoteImages(message.id)
            }
            .menuStyle(.borderedButton)
            .controlSize(.small)
            .fixedSize()
            .accessibilityIdentifier("remoteImages.load")
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 7)
        .background(Color.primary.opacity(0.04), in: RoundedRectangle(cornerRadius: 8))
        .contrastEdge(cornerRadius: 8)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("remoteImagesBanner")
    }

    /// The sender's site ("news.amazon.de" → "amazon.de"), never a public mail service where
    /// "everyone" would be allowed. The same rule as web and Windows (SenderDomain).
    private var siteDomain: String? { SenderDomain.site(of: message.from.email) }
}

/// The per-message menu (hover ••• and right-click).
struct MessageMenu: View {
    let message: Message
    let detail: ThreadDetailStore
    let model: WindowModel
    var translate: (() -> Void)?

    var body: some View {
        let sender = message.from.email
        Button("Reply", systemImage: "arrowshape.turn.up.left") { model.reply(.reply, to: message) }
        Button(String(localized: "Reply All"), systemImage: "arrowshape.turn.up.left.2") { model.reply(.replyAll, to: message) }
        Button("Forward", systemImage: "arrowshape.turn.up.right") { model.reply(.forward, to: message) }
        Divider()
        Button("Mark as Unread from Here", systemImage: "envelope.badge") { model.markUnreadFromHere(message) }
        Button("Copy Sender Address", systemImage: "doc.on.doc") {
            NSPasteboard.general.clearContents()
            NSPasteboard.general.setString(sender, forType: .string)
        }
        // The sender's own flag: the conversation's isVip only says one of its people is a VIP.
        if model.store.isVIP(sender) ?? (detail.thread.map { $0.isVip && $0.participants.count == 1 } ?? false) {
            Button("Remove \(sender) from VIPs", systemImage: "crown") { model.setVIP(sender, false) }
        } else {
            Button("Mark \(sender) as VIP", systemImage: "crown") { model.setVIP(sender, true) }
        }
        Divider()
        Button("Open in New Window", systemImage: "macwindow.badge.plus") { MessageWindows.open(.thread(message.threadId)) }
        if detail.isPlainText(message.id) {
            Button("Show Formatted", systemImage: "doc.richtext") { detail.setPlainText(message.id, false) }
        } else {
            Button("Show as Plain Text", systemImage: "doc.plaintext") { detail.setPlainText(message.id, true) }
        }
        if let translate {
            Button("Translate…", systemImage: "translate", action: translate)
        }
        Button("View Source", systemImage: "chevron.left.forwardslash.chevron.right") { model.sourceMessage = message }
        Divider()
        Button("Print…", systemImage: "printer") { Printing.printMessage(message, detail: detail, model: model) }
        Button("Print Conversation…", systemImage: "printer.filled.and.paper") { Printing.printConversation(detail, model: model) }
        Button("Save as PDF…", systemImage: "doc.richtext") { Printing.savePDF([message], detail: detail, model: model) }
        Button("Save as .eml…", systemImage: "envelope.arrow.triangle.branch") { MessageFiles.saveEML(message, api: model.store.api) }
        Divider()
        Button("Move This Message to Trash", systemImage: "trash") { model.trashMessage(message) }
        Button("Block \(sender)…", systemImage: "hand.raised") { model.confirmation = .block(sender) }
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
                .foregroundStyle(tint == .red ? .primary : .secondary)
                .fixedSize(horizontal: false, vertical: true)
            Spacer(minLength: 8)
            if let action {
                Button(action.0, action: action.1)
                    .controlSize(.small)
            }
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 7)
        .background((tint == .red ? Color.red.opacity(0.08) : Color.primary.opacity(0.04)), in: RoundedRectangle(cornerRadius: 8))
        .contrastEdge(cornerRadius: 8)
    }
}

/// A calendar invitation in the message: when, where, who, and Going / Maybe / Can't Go.
private struct InviteCard: View {
    let invite: CalendarInvite
    let respond: (String) -> Void

    var body: some View {
        HStack(alignment: .top, spacing: 14) {
            VStack(spacing: 0) {
                Text(invite.start.formatted(.dateTime.month(.abbreviated)).uppercased())
                    .font(.system(size: 10, weight: .bold))
                    .foregroundStyle(.white)
                    .frame(maxWidth: .infinity)
                    .padding(.vertical, 2)
                    .background(Color.red)
                Text(invite.start.formatted(.dateTime.day()))
                    .font(.system(size: 22, weight: .semibold))
                    .frame(maxWidth: .infinity)
                    .padding(.vertical, 2)
            }
            .frame(width: 48)
            .background(Color(nsColor: .controlBackgroundColor))
            .clipShape(RoundedRectangle(cornerRadius: 7))
            .overlay(RoundedRectangle(cornerRadius: 7).strokeBorder(.separator))
            VStack(alignment: .leading, spacing: 4) {
                HStack {
                    Text(invite.summary.isEmpty ? String(localized: "Invitation") : invite.summary).font(.headline)
                    if invite.isCanceled {
                        Text("Canceled").font(.caption.weight(.semibold)).foregroundStyle(.red)
                            .padding(.horizontal, 6).background(Capsule().fill(Color.red.opacity(0.12)))
                    }
                }
                Text(timeText).font(.callout).foregroundStyle(.secondary)
                if let loc = invite.location { Label(loc, systemImage: "mappin.and.ellipse").font(.callout).foregroundStyle(.secondary) }
                if let org = invite.organizer { Text("Organizer: \(org.displayName)").font(.caption).foregroundStyle(.secondary) }
                if !invite.attendees.isEmpty {
                    let going = invite.attendees.filter { $0.status == "accepted" }.count
                    Text("\(invite.attendees.count) invited · \(going) going").font(.caption).foregroundStyle(.secondary)
                }
                if invite.canRespond && !invite.isCanceled {
                    HStack(spacing: 6) {
                        rsvp("Going", "accepted")
                        rsvp("Maybe", "tentative")
                        rsvp("Can't Go", "declined")
                    }
                    .padding(.top, 4)
                }
            }
            Spacer()
        }
        .padding(12)
        .background(Color.primary.opacity(0.04), in: RoundedRectangle(cornerRadius: 10))
        .contrastEdge(cornerRadius: 10)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("invite")
    }

    private func rsvp(_ label: LocalizedStringKey, _ value: String) -> some View {
        Button { respond(value) } label: {
            HStack(spacing: 4) {
                if invite.myStatus == value { Image(systemName: "checkmark") }
                Text(label)
            }
        }
        .buttonStyle(.bordered)
        .tint(invite.myStatus == value ? .accentColor : nil)
        .controlSize(.small)
        .accessibilityAddTraits(invite.myStatus == value ? .isSelected : [])
        .accessibilityIdentifier("invite." + value)
    }

    private var timeText: String {
        if invite.allDay { return invite.start.formatted(date: .complete, time: .omitted) }
        let start = invite.start.formatted(date: .abbreviated, time: .shortened)
        guard let end = invite.end else { return start }
        let sameDay = Calendar.current.isDate(invite.start, inSameDayAs: end)
        return "\(start) – \(sameDay ? end.formatted(date: .omitted, time: .shortened) : end.formatted(date: .abbreviated, time: .shortened))"
    }
}

/// Placeholder while a conversation opens.
private struct ConversationSkeleton: View {
    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            RoundedRectangle(cornerRadius: 4).fill(Color.secondary.opacity(0.15)).frame(width: 320, height: 18)
            HStack(spacing: 12) {
                Circle().fill(Color.secondary.opacity(0.15)).frame(width: 36, height: 36)
                VStack(alignment: .leading, spacing: 6) {
                    RoundedRectangle(cornerRadius: 3).fill(Color.secondary.opacity(0.15)).frame(width: 160, height: 11)
                    RoundedRectangle(cornerRadius: 3).fill(Color.secondary.opacity(0.1)).frame(width: 220, height: 9)
                }
            }
            ForEach(0..<5, id: \.self) { i in
                RoundedRectangle(cornerRadius: 3).fill(Color.secondary.opacity(0.1)).frame(maxWidth: i == 4 ? 240 : .infinity).frame(height: 10)
            }
            Spacer()
        }
        .padding(24)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .accessibilityLabel("Loading conversation")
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
