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
    @AppStorage(ReadingHeader.key) private var stays = ReadingHeader.scrolls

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
            } else if detail.messages.isEmpty && detail.thread == nil {
                ConversationSkeleton()
            } else {
                ScrollViewReader { proxy in
                    ScrollView {
                        Group {
                            if stays == .everything {
                                // Each message's header stays until the next one pushes it away.
                                LazyVStack(alignment: .leading, spacing: 0, pinnedViews: .sectionHeaders) { parts }
                            } else {
                                VStack(alignment: .leading, spacing: 0) { parts }
                            }
                        }
                        .padding(.bottom, 28)
                    }
                    .safeAreaInset(edge: .top, spacing: 0) {
                        if stays != .scrolls {
                            VStack(spacing: 0) {
                                header.frame(maxWidth: .infinity, alignment: .leading)
                                Divider()
                            }
                            .background(Color(nsColor: .textBackgroundColor))
                        }
                    }
                    .accessibilityIdentifier("conversation")
                    .modifier(LinkHoverHost())
                    .onChange(of: model.inlineReply?.id) { _, id in
                        if id != nil { Motion.animate { proxy.scrollTo("reply", anchor: .bottom) } }
                    }
                    // Opened from a message row (conversations off) or from Sent: that message,
                    // not the top. Again once the messages are in.
                    .task(id: "\(detail.focusMessageId ?? "")|\(detail.messages.isEmpty)") {
                        guard let id = detail.focusMessageId, !detail.messages.isEmpty else { return }
                        try? await Task.sleep(for: .milliseconds(150))
                        guard !Task.isCancelled else { return }
                        withAnimation { proxy.scrollTo(id, anchor: .top) }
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

    /// The subject shown whole (the user asked); any other one is cut after three lines.
    @State private var fullSubject: String?

    @ViewBuilder
    private var parts: some View {
        if stays == .scrolls { header }
        if detail.thread?.screened == true, let sender = detail.messages.last(where: { !$0.isDraft })?.from {
            ScreenerBanner(email: sender.email, name: sender.displayName, model: model)
                .padding(.horizontal, 20)
                .padding(.vertical, stays == .scrolls ? 0 : Gap.m)
                .padding(.bottom, stays == .scrolls ? Gap.m : 0)
        }
        // The selected row already has the subject. Keep it in place while opening the
        // conversation instead of flashing a full-page skeleton.
        if detail.messages.isEmpty {
            ProgressView().controlSize(.small).padding(.horizontal, 20).padding(.vertical, Gap.m)
        } else {
            messages
            replyArea
                .id("reply")
        }
    }

    // MARK: Header

    private var header: some View {
        VStack(alignment: .leading, spacing: 10) {
            // A very long subject must not push the message away: three lines, all of it on a click.
            Text(subject)
                .font(.system(size: 20, weight: .semibold))
                .textSelection(.enabled)
                // What stays above the message must leave it its room.
                .lineLimit(fullSubject == subject ? nil : stays == .scrolls ? 3 : 2)
                .fixedSize(horizontal: false, vertical: true)
                .help(subject)
                .onTapGesture { fullSubject = fullSubject == subject ? nil : subject }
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
                        .disabled(!detail.messages.contains { !$0.isDraft })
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
                        .help("Unsubscribe from this mailing list")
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
        let shown = detail.messages.filter { !$0.isDraft && !$0.isReaction }
        return ThreadDetailStore.items(shown, foldRead: !showFolded && store.settings.conversationView, isExpanded: detail.isExpanded)
    }

    /// The line under the subject that stays is enough above the first one.
    private var firstShown: ID? {
        if case .message(let m)? = items.first { return m.id }
        return nil
    }

    private var messages: some View {
        ForEach(items) { item in
            switch item {
            case .message(let m):
                if stays == .scrolls || m.id != firstShown { Divider().padding(.horizontal, 20) }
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
    /// The reactions are open: the bar stays while the pointer is on them.
    @State private var reacting = false
    @State private var darkened: Bool?
    @AppStorage("darkenDesignedMail") private var darkenByDefault = false
    @AppStorage(ReadingHeader.key) private var stays = ReadingHeader.scrolls
    @Environment(\.colorScheme) private var scheme
    /// The system translation over this message.
    @State private var translating = false
    @State private var translationDismissed = false

    private static let inset: CGFloat = 20

    private var expanded: Bool { detail.isExpanded(message.id) }
    private var store: MailStore { model.store }

    var body: some View {
        Group {
            if stays == .everything {
                Section {
                    content
                } header: {
                    VStack(alignment: .leading, spacing: 0) {
                        headerRow
                        if expanded, let line = trackersLine { trackers(line).padding(.leading, Self.inset + 36 + Gap.m).padding(.trailing, Self.inset).padding(.bottom, Gap.m) }
                    }
                    .background(Color(nsColor: .textBackgroundColor))
                }
            } else {
                VStack(alignment: .leading, spacing: 0) {
                    headerRow
                    content
                }
            }
        }
        .onHover { hovering = $0 }
        .contextMenu { MessageMenu(message: message, detail: detail, model: model, translate: translate) }
        .translationPresentation(isPresented: $translating, text: translationText)
        .task(id: message.from.email) { await model.store.loadVIP(message.from.email) }
        .task(id: store.settings.aiEnabled) { await store.refreshAIProvider() }
    }

    @ViewBuilder
    private var content: some View {
        if expanded {
            VStack(alignment: .leading, spacing: 10) {
                if let risk = message.risk {
                    RiskBanner(level: risk, email: message.from.email, senderDomain: message.senderDomain, reasons: message.riskReasons,
                               moveToSpam: model.query.view == "spam" ? nil : { model.spam([message.threadId]) },
                               markSafe: { model.markSafe(message.threadId) })
                }
                if model.checkingAI.contains(message.id) {
                    HStack(spacing: 8) {
                        ProgressView().controlSize(.small)
                        Text("Checking with AI…").font(.callout).foregroundStyle(.secondary)
                    }
                }
                ForEach(Array(message.plainWarnings.enumerated()), id: \.offset) { i, w in
                    // A kind this build doesn't know still warns, with a general text when
                    // the Hub sent none. The first banner offers the report.
                    Banner(symbol: "exclamationmark.shield.fill", tint: .red,
                           text: w.message.isEmpty ? String(localized: "This message may not be what it seems. Be careful with links and attachments.") : w.message,
                           action: i == 0 && !message.isDraft && model.query.view != "spam"
                               ? (String(localized: "Report Phishing…"), { model.askReportPhishing([message.threadId]) }) : nil)
                }
                if let invite = message.invite {
                    InviteCardView(message: message, invite: invite, model: model).id(message.id)
                }
                if case .loaded(let b) = detail.bodies[message.id], let rr = b.readReceipt, rr.isPending,
                   store.settings.readReceipts != "never", store.hub?.has(MailCapability.readReceipts) == true {
                    ReadReceiptBanner(message: message, api: store.api)
                }
                bodyView
                if !message.visibleAttachments.isEmpty {
                    AttachmentStrip(attachments: message.visibleAttachments, api: store.api,
                                    replyWith: { url in model.compose(ComposeRequest(kind: .reply(mode: .reply, messageId: message.id, threadId: detail.threadId), files: [url])) },
                                    newMessageWith: { url in model.compose(.new(files: [url])) })
                }
                if !message.reactions.isEmpty {
                    ReactionChips(message: message, model: model)
                }
            }
            // The full width, not indented under the name: designed mail needs the room.
            .padding(.horizontal, Self.inset)
            .padding(.bottom, 16)
        }
    }

    private var trackersLine: String? {
        guard !plain, case .loaded(let b) = detail.shownBody(message.id) else { return nil }
        return TrackerText.line(blocked: b.trackersBlocked, names: b.trackers, linksCleaned: b.linksCleaned)
    }

    private func trackers(_ line: String) -> some View {
        Label(line, systemImage: "shield.lefthalf.filled")
            .font(.caption)
            .foregroundStyle(.secondary)
            .fixedSize(horizontal: false, vertical: true)
            .accessibilityIdentifier("trackersLine")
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
                    if expanded, message.from.name != nil { senderAddress }
                    if !message.seen { Circle().fill(Color.accentColor).frame(width: 7, height: 7) }
                    Spacer(minLength: 8)
                    if message.flagged { Image(systemName: "star.fill").foregroundStyle(.orange).font(.caption) }
                    if !message.visibleAttachments.isEmpty { Image(systemName: "paperclip").foregroundStyle(.secondary).font(.caption) }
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
                    // The buttons have their place under the date at all times and only fade in:
                    // nothing moves when the pointer comes and goes.
                    HStack(alignment: .top, spacing: 12) {
                        VStack(alignment: .leading, spacing: 1) {
                            recipients
                            quietAiLine
                        }
                        .frame(maxWidth: .infinity, alignment: .leading)
                        hoverActions
                            .opacity(hovering || reacting ? 1 : 0)
                            .allowsHitTesting(hovering || reacting)
                            .animation(.easeOut(duration: 0.12), value: hovering || reacting)
                    }
                } else {
                    Text(message.snippet.isEmpty ? " " : message.snippet)
                        .font(.callout)
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                }
            }
        }
        .padding(.horizontal, Self.inset)
        .padding(.vertical, Gap.m)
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
        Text(AddressStyle.text(message.from.email, senderDomain: message.senderDomain))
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
            if model.canReact(to: message) {
                ReactButton(message: message, model: model, shown: $reacting)
            }
            if isDesigned && scheme == .dark {
                iconButton(isDarkened ? "sun.max" : "moon", isDarkened ? "Show Original Colors" : "Show in Dark") { darkened = !isDarkened }
            }
            Menu {
                MessageMenu(message: message, detail: detail, model: model, translate: translate)
            } label: {
                Image(systemName: "ellipsis").frame(width: 26, height: 22).contentShape(Rectangle())
            }
            .menuStyle(.button)
            .buttonStyle(.plain)
            .menuIndicator(.hidden)
            .fixedSize()
            .modifier(IconBarHighlight())
            .quickTip("More")
            .accessibilityLabel("More")
            .accessibilityIdentifier("message.hover.more")
        }
        .padding(2)
        .background(Color(nsColor: .controlBackgroundColor), in: RoundedRectangle(cornerRadius: 7, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: 7, style: .continuous).strokeBorder(Color.primary.opacity(0.12), lineWidth: 0.5))
        .fixedSize()
    }

    private func iconButton(_ symbol: String, _ label: LocalizedStringResource, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Image(systemName: symbol).frame(width: 26, height: 22).contentShape(Rectangle())
        }
        .buttonStyle(IconBarButtonStyle())
        .quickTip(label)
        .accessibilityLabel(Text(label))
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

    /// An AI check that found nothing: one quiet line, never a "safe" badge.
    @ViewBuilder
    private var quietAiLine: some View {
        if let ai = message.aiCheck, ai.verdict == .legit {
            Text(ai.quietLine)
                .font(.caption)
                .foregroundStyle(.secondary)
                .help(ai.reason)
                .accessibilityIdentifier("aiCheck.quiet")
        }
    }

    @ViewBuilder
    private func recipientLine(_ label: LocalizedStringKey, _ people: [Address], me: Set<String>) -> some View {
        if !people.isEmpty {
            Flow(spacing: 0) {
                Text(label).faintText().padding(.trailing, 4)
                ForEach(Array(people.enumerated()), id: \.offset) { i, a in
                    PersonButton(address: a, message: message, model: model) {
                        Text(me.contains(a.email.lowercased()) ? String(localized: "recipient.me", defaultValue: "me") : a.displayName)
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
            } else if b.remoteContent == .blocked, message.risk != .dangerous {
                RemoteImagesBanner(message: message, model: model, detail: detail)
            }
            if let source = foreignLanguage {
                TranslationBanner(source: source, translate: translate) { translationDismissed = true }
            }
            if let notice = b.encryptedNotice {
                Label(notice, systemImage: "lock")
                    .font(.callout)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                    .accessibilityIdentifier("encryptedNotice")
            }
            if b.html != nil || b.text != nil {
                let content = EmailDocument.content(for: b, plainText: plain)
                webBody(content.html, appearance: content.appearance)
            } else if b.encrypted == nil {
                Text("This message has no text.")
                    .foregroundStyle(.secondary)
            }
            if stays != .everything, let line = trackersLine { trackers(line) }
        case .failed(let error):
            Banner(symbol: "exclamationmark.triangle.fill", tint: .orange, text: error,
                   action: plain ? (String(localized: "Show Formatted"), { detail.setPlainText(message.id, false) })
                       : (String(localized: "Try Again"), { _ = Task { await detail.loadBody(message.id) } }))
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
        let height = bodyHeight > 0 ? max(bodyHeight, 20) : 40
        let reserveSpace = bodyHeight == 0 && !waited && detail.messages.last(where: { !$0.isDraft && !$0.isReaction })?.id == message.id
        return MailWebView(html: html, appearance: look, engineOrigin: model.engineOrigin, height: $bodyHeight,
                           confirmLinks: message.risk == .dangerous)
            .frame(height: height)
            // Keep Reply below the last message while it loads. Leave WebKit's own viewport
            // small so mail sized relative to the page doesn't measure as a full screen.
            .containerRelativeFrame(.vertical, alignment: .top) { viewport, _ in reserveSpace ? viewport : height }
            // Nothing is drawn until the text is there, or an empty box flashes first.
            .opacity(bodyHeight > 0 || waited ? 1 : 0)
            .task {
                try? await Task.sleep(for: .seconds(3))
                waited = true
            }
            .overlay {
                if look != .themed && (bodyHeight > 0 || waited) {
                    VStack {
                        Rectangle().frame(height: 1)
                        Spacer(minLength: 0)
                        Rectangle().frame(height: 1)
                    }
                    .foregroundStyle(Color.primary.opacity(scheme == .dark ? 0.15 : 0.08))
                    .allowsHitTesting(false)
                }
            }
            // Designed mail brings its own page and margins: it runs from edge to edge.
            .padding(.horizontal, look == .themed ? 0 : -Self.inset)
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
        if model.canReact(to: message) {
            Menu("React", systemImage: "face.smiling") {
                ForEach(MessageReaction.palette, id: \.self) { e in
                    Button(e) { model.react(e, to: message) }
                }
            }
        }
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
        if model.store.canCheckWithAI, !message.isDraft, !model.isOwn(message.from.email) {
            Button("Check with AI", systemImage: "sparkle.magnifyingglass") { model.checkWithAI(message, in: detail) }
                .disabled(model.checkingAI.contains(message.id))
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
