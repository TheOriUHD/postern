import PosternKit
import PosternShared
import QuickLook
import SwiftUI
import Translation
import UniformTypeIdentifiers

struct ConversationView: View {
    let model: MailModel
    let detail: ThreadDetailStore
    @State private var preview: URL?
    @State private var opening: ID?
    /// Whether the last sender is blocked; looked up when the conversation opens.
    @State private var blocked = false
    @State private var blocking: Address?
    @State private var unsubscribing: Address?
    @State private var showFolded = false
    @State private var summarizing = false
    /// A message attached to a message (a forwarded .eml), open in a sheet.
    @State private var embedded: PosternKit.Attachment?
    @Environment(AppSession.self) private var session
    /// Clean up: how many messages would go to Trash (0 = nothing to clean up).
    @State private var cleanUp: Int?
    /// Wide (iPad, the opened iPhone Duo): the mail actions sit in the top bar. Narrow: along the bottom.
    @Environment(\.horizontalSizeClass) private var width
    @AppStorage(ReadingBar.key) private var bar = ReadingBar.replyApart
    @AppStorage(ReadingHeader.key) private var stays = ReadingHeader.scrolls
    /// The room for one button when all five share the bar.
    @State private var barButton: CGFloat = 66
    /// The long subject shown whole.
    @State private var fullSubject: String?

    private var store: MailStore { model.store }
    private var thread: ThreadSummary? { detail.thread }
    /// The row the conversation was opened from: one message with conversations off.
    private var ids: Set<ID> { model.actionRows(of: detail.threadId) }
    /// That row, for what the flag button shows.
    private var row: ThreadSummary? { ids.first.flatMap(model.thread) ?? thread }
    /// Reaction mails show as chips on the message they answer, not as cards of their own.
    private var messages: [Message] { detail.messages.withoutReactionMails }

    var body: some View {
        ScrollViewReader { proxy in
        ScrollView {
            LazyVStack(alignment: .leading, spacing: 0, pinnedViews: stays == .everything ? .sectionHeaders : []) {
                if stays == .scrolls { header }
                if let thread, thread.screened {
                    ScreenerBanner(model: model, sender: thread.lastFrom)
                }
                if stays == .scrolls || thread?.screened == true { Divider() }
                ForEach(ThreadDetailStore.items(messages, foldRead: !showFolded && store.settings.conversationView, isExpanded: detail.isExpanded)) { item in
                    switch item {
                    case .message(let message):
                        MessageView(model: model, detail: detail, message: message, opening: opening, open: { open($0) },
                                    person: { model.personCard = PersonCard(address: $0, message: message) })
                            .id(message.id)
                    case .folded(let ms):
                        Button {
                            withAnimation(.snappy) { showFolded = true }
                        } label: {
                            Text("\(ms.count) earlier messages")
                                .font(.callout.weight(.medium))
                                .frame(maxWidth: .infinity)
                                .padding(.vertical, 12)
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .foregroundStyle(Color.accentColor)
                        Divider()
                    }
                }
                if let last = messages.last(where: { !$0.isDraft }) {
                    replyRow(last)
                }
            }
            // The full width of the pane, also on a wide iPad.
            .frame(maxWidth: .infinity)
        }
        .safeAreaInset(edge: .top, spacing: 0) {
            if stays != .scrolls {
                VStack(spacing: 0) {
                    header.frame(maxWidth: .infinity, alignment: .leading)
                    Divider()
                }
                .background(Color(uiColor: .systemBackground))
            }
        }
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { barButton = min(80, max(44, ($0 - 72) / 5)) }
        // Opened from a message row (conversations off): that message, open and in view.
        .task(id: FocusKey(message: model.focusMessage, loaded: detail.messages.count)) {
            guard let m = model.focusMessage, detail.messages.contains(where: { $0.id == m }) else { return }
            if !detail.isExpanded(m) { detail.toggle(m) }
            try? await Task.sleep(for: .milliseconds(150))
            guard !Task.isCancelled else { return }
            withAnimation(.snappy) { proxy.scrollTo(m, anchor: .top) }
        }
        }
        .overlay {
            if detail.messages.isEmpty {
                if let error = detail.error {
                    ContentUnavailableView("Couldn’t open this conversation", systemImage: "exclamationmark.triangle", description: Text(error))
                } else {
                    ProgressView()
                }
            }
        }
        .navigationBarTitleDisplayMode(.inline)
        .toolbar { toolbar }
        .quickLookPreview($preview)
        .task(id: thread?.lastFrom.email) {
            guard let email = thread?.lastFrom.email, let senders = try? await store.api.senders() else { return }
            blocked = senders.contains { $0.blocked && $0.email.caseInsensitiveCompare(email) == .orderedSame }
        }
        .task(id: thread?.lastFrom.email) {
            if let email = thread?.lastFrom.email { await store.loadVIP(email) }
        }
        .alert("Block \(blocking?.email ?? "")?", isPresented: Binding(get: { blocking != nil }, set: { if !$0 { blocking = nil } }), presenting: blocking) { sender in
            Button("Block Sender", role: .destructive) { setBlocked(sender, true) }
            Button("Cancel", role: .cancel) {}
        } message: { _ in
            Text("New mail from this address will go straight to Spam. You can unblock it from any of its conversations.")
        }
        .alert("Unsubscribe from \(unsubscribing?.displayName ?? "")?", isPresented: Binding(get: { unsubscribing != nil }, set: { if !$0 { unsubscribing = nil } }), presenting: unsubscribing) { sender in
            // Archiving only for mail in the Inbox: in Trash or the archive it stays where it is.
            if thread?.inInbox == true {
                Button("Unsubscribe and Archive") {
                    model.unsubscribe(threadId: detail.threadId, sender: sender.displayName, archive: true)
                }
            }
            Button(thread?.inInbox == true ? "Unsubscribe Only" : "Unsubscribe") {
                model.unsubscribe(threadId: detail.threadId, sender: sender.displayName, archive: false)
            }
            Button("Cancel", role: .cancel) {}
        } message: { _ in
            Text("The sender is asked to stop sending you these emails. Postern sends the request itself, by web or by email.")
        }
        .alert("Nothing to clean up", isPresented: Binding(get: { cleanUp == 0 }, set: { if !$0 { cleanUp = nil } })) {
            Button("OK", role: .cancel) {}
        } message: {
            Text("Nothing to clean up — every message has text that isn’t quoted later.")
        }
        .alert("Clean Up Conversation", isPresented: Binding(get: { (cleanUp ?? 0) > 0 }, set: { if !$0 { cleanUp = nil } })) {
            Button("Move to Trash", role: .destructive) { runCleanUp() }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text("Move \(cleanUp ?? 0) messages to Trash? Their text is quoted in later messages.")
        }
        .onChange(of: detail.messages.isEmpty && !detail.isLoading) { _, gone in
            if gone, detail.error == nil { model.openThread = nil }
        }
        // Handoff: the Mac or another iPhone or iPad opens the same conversation. Thread ids are
        // per device, so the newest message's Message-ID finds it there.
        .userActivity(PosternActivity.conversation, isActive: handoffHeader != nil) { activity in
            activity.title = thread?.subject
            activity.isEligibleForHandoff = true
            activity.isEligibleForSearch = false
            activity.isEligibleForPublicIndexing = false
            activity.userInfo = ["messageIdHeader": handoffHeader ?? "", "hubUrl": session.saved?.hubURL ?? ""]
            activity.requiredUserInfoKeys = ["messageIdHeader"]
        }
        .onChange(of: thread?.lastMessageAt, initial: true) {
            if let thread, !session.isDemo { SpotlightIndex.shared.add([thread]) }
        }
        .sheet(isPresented: $summarizing) { SummaryView(detail: detail) }
        .sheet(item: $embedded) { a in
            AttachedMessageView(attachment: a, api: store.api, engineOrigin: model.engineOrigin, stripLinks: store.settings.stripLinkTracking)
        }
    }

    private var handoffHeader: String? {
        guard !session.isDemo else { return nil }
        let h = detail.messages.last(where: { !$0.isDraft })?.messageIdHeader
        return h?.isEmpty == false ? h : nil
    }

    private var header: some View {
        VStack(alignment: .leading, spacing: 12) {
            let subject = thread?.subject.isEmpty == false ? thread!.subject : String(localized: "(no subject)")
            Text(subject)
                .font(.title2.bold())
                // Very long ones are cut, more so where the subject stays above the message; a tap shows all.
                .lineLimit(fullSubject == subject ? nil : stays == .scrolls ? 3 : 2)
                .textSelection(.enabled)
                .onTapGesture { fullSubject = fullSubject == subject ? nil : subject }
            if let thread {
                Flow(spacing: 8) {
                    ForEach(thread.mailboxIds, id: \.self) { id in
                        if let m = store.mailbox(id) { Chip(text: m.email, color: Color(hex: m.color)) }
                    }
                    ForEach(thread.tagIds, id: \.self) { id in
                        if let t = store.tag(id) { Chip(text: t.name, color: Color(hex: t.color)) }
                    }
                    if let d = thread.snoozedUntil { Chip(text: String(localized: "Snoozed until \(MailDate.long(d))"), color: .purple, symbol: "clock") }
                    if let d = thread.followUpAt { Chip(text: String(localized: "Follow up \(MailDate.long(d))"), color: .orange, symbol: "bell") }
                }
            }
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 12)
    }

    private func replyRow(_ message: Message) -> some View {
        // On one line, a size smaller where the words are longer (German); on two only when even that is too wide.
        ViewThatFits(in: .horizontal) {
            HStack(spacing: Gap.l) { replyButtons(message) }
            HStack(spacing: Gap.m) { replyButtons(message) }.font(.subheadline)
            Flow(spacing: Gap.l) { replyButtons(message) }
        }
        .lineLimit(1)
        .padding(Gap.l)
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    @ViewBuilder
    private func replyButtons(_ message: Message) -> some View {
        Button("Reply", systemImage: "arrowshape.turn.up.left") { model.reply(.reply, to: message) }
        if message.to.count + message.cc.count > 1 {
            Button("Reply all", systemImage: "arrowshape.turn.up.left.2") { model.reply(.replyAll, to: message) }
        }
        Button("Forward", systemImage: "arrowshape.turn.up.right") { model.reply(.forward, to: message) }
        if message.listUnsubscribe != nil {
            Button("Unsubscribe", systemImage: "envelope.badge.shield.half.filled") { unsubscribing = message.from }
        }
    }

    @ToolbarContentBuilder
    private var toolbar: some ToolbarContent {
        if width == .regular {
            // Spread along the bottom of a wide column, each button ends up alone in a corner of it.
            ToolbarItemGroup(placement: .primaryAction) {
                archiveButton
                trashButton
                moveButton
                snoozeButton
            }
            ToolbarSpacer(.fixed, placement: .primaryAction)
            ToolbarItem(placement: .primaryAction) { replyButton }
            ToolbarSpacer(.fixed, placement: .primaryAction)
        }
        ToolbarItemGroup(placement: .primaryAction) {
            if let c = row?.flagColor, row?.flagged == true {
                // A coloured flag (Hubs that keep colours): its colour, and a tap takes it off.
                Button("Unflag", systemImage: "flag.fill") { model.toggleFlag(ids) }
                    .tint(Color(hex: FlagColors.hex(c)))
            } else {
                Button(row?.flagged == true ? "Unstar" : "Star", systemImage: row?.flagged == true ? "star.fill" : "star") {
                    model.toggleFlag(ids)
                }
            }
            if !QuickStepCenter.shared.quickSteps.isEmpty {
                Menu("Quick Steps", systemImage: "bolt") {
                    QuickStepsMenu(ids: [detail.threadId], toasts: model.toasts)
                }
            }
            Menu("More", systemImage: "ellipsis") {
                ThreadMenu(model: model, ids: ids)
                if !QuickStepCenter.shared.quickSteps.isEmpty {
                    Section("Quick Steps") { QuickStepsMenu(ids: [detail.threadId], toasts: model.toasts) }
                }
                if let thread, !thread.lastFrom.email.isEmpty, store.identities.allSatisfy({ $0.email.caseInsensitiveCompare(thread.lastFrom.email) != .orderedSame }) {
                    let sender = thread.lastFrom
                    // The sender's own flag: the conversation's isVip only says one of its people is a VIP.
                    let vip = store.isVIP(sender.email) ?? (thread.isVip && thread.participants.count == 1)
                    Section {
                        Button(vip ? "Remove from VIPs" : "Add to VIPs", systemImage: vip ? "crown.fill" : "crown") {
                            model.act([.senderVIP(email: sender.email, vip: !vip)],
                                      note: vip ? String(localized: "\(sender.displayName) is no longer a VIP") : String(localized: "\(sender.displayName) is a VIP now"))
                        }
                        if blocked {
                            Button("Unblock \(sender.displayName)", systemImage: "hand.raised.slash") { setBlocked(sender, false) }
                        } else {
                            Button("Block \(sender.displayName)", systemImage: "hand.raised", role: .destructive) { blocking = sender }
                        }
                    }
                }
                if messages.count > 1 {
                    Button("Expand All", systemImage: "arrow.up.and.down") { detail.expandAll() }
                }
                Section {
                    if MailSummary.isAvailable {
                        Button("Summarize", systemImage: "apple.intelligence") { summarizing = true }
                    }
                    Button("Print Conversation…", systemImage: "printer.filled.and.paper") { Printing.print(detail, model: model) }
                }
                if store.can(MailCapability.threadCleanup), messages.filter({ !$0.isDraft }).count >= 3 {
                    Button("Clean Up Conversation", systemImage: "sparkles") { checkCleanUp() }
                }
            }
        }
        if width != .regular {
            switch bar {
            case .replyApart:
                ToolbarItemGroup(placement: .bottomBar) {
                    archiveButton
                    trashButton
                    moveButton
                    snoozeButton
                }
                ToolbarSpacer(.flexible, placement: .bottomBar)
                ToolbarItem(placement: .bottomBar) { replyButton }
            case .oneBar:
                // One item, so the five spread evenly over the width.
                ToolbarItem(placement: .bottomBar) {
                    HStack(spacing: 0) {
                        Group {
                            archiveButton
                            trashButton
                            moveButton
                            snoozeButton
                            replyButton
                        }
                        .labelStyle(.iconOnly)
                        .frame(width: barButton, height: 44)
                    }
                }
            case .separate:
                ToolbarItemGroup(placement: .bottomBar) {
                    archiveButton
                    Spacer()
                    trashButton
                    Spacer()
                    moveButton
                    Spacer()
                    snoozeButton
                    Spacer()
                    replyButton
                }
            }
        }
    }

    /// Archive where it means something; in Spam, Trash, Archive and Sent the way back, in its place.
    @ViewBuilder
    private var archiveButton: some View {
        if model.offersArchive(thread) {
            Button("Archive", systemImage: "archivebox") { model.archive(ids) }
        } else if model.view == "spam" {
            Button("Not Spam", systemImage: "tray.and.arrow.down") { model.spam(ids) }
        } else {
            Button("Move to Inbox", systemImage: "tray.and.arrow.down") { model.moveToInbox(ids) }
        }
    }

    private var trashButton: some View {
        Button("Trash", systemImage: "trash") { model.trash(ids) }
    }

    private var moveButton: some View {
        Button("Move", systemImage: "folder") { model.picker = .move(ids) }
    }

    private var snoozeButton: some View {
        Button("Snooze", systemImage: "clock") { model.picker = .snooze(ids) }
    }

    private var replyButton: some View {
        Button("Reply", systemImage: "arrowshape.turn.up.left") {
            if let last = messages.last(where: { !$0.isDraft }) {
                model.reply(store.settings.defaultReply == .replyAll ? .replyAll : .reply, to: last)
            }
        }
    }

    /// Asks the Hub first which messages are only quoted later; nothing moves yet.
    private func checkCleanUp() {
        Task {
            do {
                cleanUp = try await store.api.cleanUpThread(detail.threadId, dryRun: true).count
            } catch {
                model.toasts.show(String(localized: "Couldn’t clean up: \(error.localizedDescription)"))
            }
        }
    }

    private func runCleanUp() {
        cleanUp = nil
        Task {
            do {
                let moved = try await store.api.cleanUpThread(detail.threadId, dryRun: false)
                model.toasts.show(moved.count == 1 ? String(localized: "Moved 1 message to Trash") : String(localized: "Moved \(moved.count) messages to Trash"))
                await detail.load()
            } catch {
                model.toasts.show(String(localized: "Couldn’t clean up: \(error.localizedDescription)"))
            }
        }
    }

    private func setBlocked(_ sender: Address, _ value: Bool) {
        blocked = value
        model.act([.senderBlock(email: sender.email, blocked: value)], note: "\(value ? String(localized: "Blocked") : String(localized: "Unblocked")) \(sender.email)")
    }

    /// Downloads an attachment and shows it in Quick Look.
    private func open(_ a: PosternKit.Attachment) {
        if a.message {
            embedded = a
            return
        }
        guard opening == nil else { return }
        opening = a.id
        Task {
            defer { opening = nil }
            do {
                preview = try await AttachmentFile.download(a, api: store.api)
            } catch {
                model.toasts.show(String(localized: "Couldn’t open the attachment: \(error.localizedDescription)"))
            }
        }
    }
}

private struct FocusKey: Hashable {
    var message: ID?
    var loaded: Int
}

private struct MessageView: View {
    let model: MailModel
    let detail: ThreadDetailStore
    let message: Message
    let opening: ID?
    let open: (PosternKit.Attachment) -> Void
    /// Opens someone's card.
    let person: (Address) -> Void
    @State private var showDetails = false
    @State private var translating = false
    @State private var translationDismissed = false
    @State private var sharing: ShareItems?
    @State private var zip: FileToExport?
    @State private var zipName = ""
    @State private var savingAll = false

    private var expanded: Bool { detail.isExpanded(message.id) }

    private var fromMe: Bool {
        model.store.identities.contains { $0.email.caseInsensitiveCompare(message.from.email) == .orderedSame }
    }

    /// Not for list mail, drafts or your own messages.
    private var canReact: Bool { model.store.can(MailCapability.reactions) && message.canReact && !fromMe }

    /// The sender asked for a read receipt and it isn't answered yet (never answered on its own).
    private var askingReceipt: Bool {
        guard model.store.can(MailCapability.readReceipts), model.store.settings.readReceipts != "never",
              !model.answeredReceipts.contains(message.id),
              case .loaded(let body) = detail.bodies[message.id] else { return false }
        return body.readReceipt?.isPending == true
    }

    var body: some View {
        // A section, so that its header can stay while the message scrolls under it.
        Section {
            VStack(alignment: .leading, spacing: Gap.m) {
                if expanded && !message.isDraft { content }
            }
            .padding(.horizontal, MessageLines.edge)
            .padding(.bottom, expanded && !message.isDraft ? Gap.m : 0)
            .translationPresentation(isPresented: $translating, text: translationText)
            .task(id: model.store.settings.aiEnabled) { await model.store.refreshAIProvider() }
            .sheet(item: $sharing) { items in
                ActivityView(items: items.urls).presentationDetents([.medium, .large])
            }
            .fileExporter(isPresented: Binding(get: { zip != nil }, set: { if !$0 { zip = nil } }), document: zip, contentType: .zip, defaultFilename: zipName) { result in
                if case .failure(let e) = result { model.toasts.show(String(localized: "Couldn’t save: \(e.localizedDescription)")) }
            }
            Divider()
        } header: {
            top
        }
    }

    /// Who, when, and what was noted about the message.
    private var top: some View {
        VStack(alignment: .leading, spacing: Gap.m) {
            // The picture and the rest are two buttons side by side: stacked, the one
            // underneath kept taking the first tap.
            HStack(alignment: .top, spacing: MessageLines.gap) {
                Button { person(message.from) } label: { Avatar(address: message.from, size: MessageLines.picture, brand: message.isDraft ? nil : message.brand) }
                    .buttonStyle(.plain)
                    .disabled(message.isDraft)
                    .accessibilityLabel("About \(message.from.displayName)")
                    .accessibilityValue(Avatar.verifiedLabel(message.from, brand: message.brand) ?? "")
                    .help(Avatar.verifiedLabel(message.from, brand: message.brand) ?? "")
                HStack(alignment: .nameLine, spacing: 0) {
                    Button {
                        if message.isDraft { model.open(draft: message.id) } else { detail.toggle(message.id) }
                    } label: {
                        head
                    }
                    .buttonStyle(.plain)
                    .contextMenu { if !message.isDraft { menu } }
                    // iPad: drag the message out as an .eml file (Files, Mail, another window).
                    .onDrag { MessageFiles.dragProvider(for: message, api: model.store.api) }
                    if !message.isDraft {
                        Menu {
                            menu
                        } label: {
                            // The symbol ends on the page's right edge; the area to tap is larger.
                            Image(systemName: "ellipsis.circle")
                                .font(.title3)
                                .foregroundStyle(.tint)
                                .padding(.leading, Gap.m)
                                .frame(minWidth: 36, minHeight: 44, alignment: .trailing)
                                .contentShape(Rectangle())
                        }
                        .hoverEffect(.highlight)
                        // As tall as the name's line, so it doesn't push the header down.
                        .padding(.vertical, -Gap.m)
                        .accessibilityLabel(Text("Actions for this message"))
                    }
                }
            }

            if expanded && !message.isDraft {
                Button { showDetails.toggle() } label: {
                    NoteLine(symbol: showDetails ? "chevron.up" : "chevron.down", ink: .accentColor) { Text("Details") }
                }
                .buttonStyle(.plain)
                if showDetails { details.padding(.leading, MessageLines.text) }
                if case .loaded(let body) = detail.shownBody(message.id) {
                    MessageNotes(detail: detail, message: message, content: body, alwaysLoad: alwaysLoad)
                }
            }
        }
        .padding(.horizontal, MessageLines.edge)
        .padding(.vertical, Gap.m)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Color(uiColor: .systemBackground))
    }

    private func alwaysLoad() {
        let email = message.from.email
        model.act([.senderAllowImages(email: email, allow: true)], note: String(localized: "Pictures from \(message.from.displayName) will load from now on"))
        detail.loadRemoteImages(message.id)
    }

    @ViewBuilder
    private var content: some View {
        if let risk = message.risk {
            RiskBanner(level: risk, email: message.from.email, senderDomain: message.senderDomain, reasons: message.riskReasons,
                       moveToSpam: model.view == "spam" ? nil : { model.spam([message.threadId]) },
                       markSafe: { model.markSafe(message.threadId) })
        }
        if model.checkingAI.contains(message.id) {
            HStack(spacing: 8) {
                ProgressView()
                Text("Checking with AI…").font(.subheadline).foregroundStyle(.secondary)
            }
        }
        let warnings = message.plainWarnings
        if !warnings.isEmpty {
            VStack(alignment: .leading, spacing: 8) {
                ForEach(warnings, id: \.self) { w in
                    Label(Self.text(w), systemImage: "exclamationmark.shield")
                        .font(.subheadline)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
                if model.view != "spam" {
                    Button("Report Phishing", systemImage: "exclamationmark.shield") { model.askReportPhishing([message.threadId]) }
                        .font(.subheadline.weight(.semibold))
                        .buttonStyle(.bordered)
                        .tint(.red)
                }
            }
            .padding(Gap.m)
            .background(.orange.opacity(0.15), in: RoundedRectangle(cornerRadius: Radius.card))
        }
        if let invite = message.invite {
            InviteCard(model: model, message: message, invite: invite).id(message.id)
        }
        if askingReceipt {
            ReadReceiptBanner(model: model, message: message)
        }
        MessageBodyView(detail: detail, message: message, engineOrigin: model.engineOrigin, stripLinks: model.store.settings.stripLinkTracking,
                        translating: $translating, translationDismissed: $translationDismissed)
        attachments
        ReactionBar(model: model, message: message, canReact: canReact)
    }

    /// The message's text without quoted history, for the translation.
    private var translationText: String {
        if case .loaded(let b) = detail.shownBody(message.id) ?? detail.bodies[message.id] { return EmailDocument.readableText(of: b) }
        return message.snippet
    }

    /// A language other than the app's: "Translate…" is offered in the menu.
    private var foreignLanguage: Locale.Language? {
        guard case .loaded(let b) = detail.bodies[message.id] else { return nil }
        return LanguageCache.shared.language(of: b)
    }

    private var menu: some View {
        MessageMenu(model: model, detail: detail, message: message,
                    translate: foreignLanguage == nil ? nil : { translating = true },
                    share: { kind in share(kind) })
    }

    private func share(_ kind: MessageMenu.ShareKind) {
        Task {
            do {
                switch kind {
                case .eml:
                    sharing = ShareItems(urls: [try await MessageFiles.emlFile(messageId: message.id, subject: message.subject, api: model.store.api)])
                case .pdf:
                    guard let url = await Printing.pdf(detail, model: model, only: message.id) else { throw CocoaError(.fileWriteUnknown) }
                    sharing = ShareItems(urls: [url])
                }
            } catch {
                model.toasts.show(String(localized: "Couldn’t share: \(error.localizedDescription)"))
            }
        }
    }

    private func saveAll() {
        guard !savingAll else { return }
        savingAll = true
        Task {
            defer { savingAll = false }
            do {
                let data = try await model.store.api.attachmentsZip(messageId: message.id)
                let name = MessageExport.fileName(subject: message.subject, ext: "zip")
                let url = try MessageFiles.folder().appendingPathComponent(name)
                try data.write(to: url, options: .atomic)
                zipName = (name as NSString).deletingPathExtension
                zip = FileToExport(url: url)
            } catch {
                model.toasts.show(String(localized: "Couldn’t save the attachments: \(error.localizedDescription)"))
            }
        }
    }

    /// The Hub's own words; a warning without them (a kind this build doesn't know) still shows.
    private static func text(_ w: SecurityWarning) -> String {
        if !w.message.isEmpty { return w.message }
        switch w.kind {
        case SecurityWarning.impersonation: return String(localized: "This sender uses the name of one of your contacts, from an address they never used.")
        case SecurityWarning.replyToMismatch: return String(localized: "Replies go to a different address than the sender’s.")
        default: return String(localized: "Be careful with this message.")
        }
    }

    private var head: some View {
        HStack(alignment: .top, spacing: 0) {
            VStack(alignment: .leading, spacing: Gap.xxs) {
                HStack(alignment: .firstTextBaseline, spacing: Gap.s) {
                    Text(message.isDraft ? String(localized: "Draft") : message.from.displayName)
                        .fontWeight(message.seen ? .semibold : .bold)
                        .foregroundStyle(message.isDraft ? AnyShapeStyle(.red) : AnyShapeStyle(.primary))
                        .lineLimit(1)
                    Spacer(minLength: 0)
                    if !message.visibleAttachments.isEmpty { Image(systemName: "paperclip").font(.footnote).foregroundStyle(.secondary) }
                    Text(MailDate.short(message.date)).font(.footnote).foregroundStyle(.secondary).lineLimit(1).fixedSize()
                }
                .alignmentGuide(.nameLine) { $0[VerticalAlignment.center] }
                // A sender you haven't seen before: the address without a tap, under the name.
                if expanded, !message.isDraft, message.from.name != nil, message.senderDomain != nil,
                   message.risk != nil || message.warnings.contains(where: { $0.kind == SecurityWarning.firstTimeSender }) {
                    Text(AddressStyle.text(message.from.email, senderDomain: message.senderDomain))
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                        .truncationMode(.middle)
                }
                Text(expanded ? String(localized: "to \((message.to + message.cc).map(\.displayName).joined(separator: ", "))") : message.snippet)
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
            }
        }
        .contentShape(Rectangle())
    }

    private var details: some View {
        VStack(alignment: .leading, spacing: 4) {
            line(String(localized: "From"), [message.from])
            line(String(localized: "field.to", defaultValue: "To"), message.to)
            line("Cc", message.cc)
            line(String(localized: "Bcc"), message.bcc)
            Text(MailDate.long(message.date))
            // An AI check that found nothing: one quiet line, never a "safe" badge.
            if let ai = message.aiCheck, ai.verdict == .legit { Text(ai.quietLine).accessibilityIdentifier("aiCheck.quiet") }
        }
        .font(.footnote)
        .foregroundStyle(.secondary)
        .textSelection(.enabled)
    }

    /// One line of addresses; each opens its person's card.
    @ViewBuilder
    private func line(_ label: String, _ addresses: [Address]) -> some View {
        if !addresses.isEmpty {
            HStack(alignment: .firstTextBaseline, spacing: 4) {
                Text("\(label):")
                Flow(spacing: 4) {
                    ForEach(addresses, id: \.self) { a in
                        Button { person(a) } label: {
                            if a == message.from, message.senderDomain != nil {
                                // The part that says who owns the address stands out.
                                Text(a.name.map { AttributedString($0 + " <") + AddressStyle.text(a.email, senderDomain: message.senderDomain) + AttributedString(">") }
                                    ?? AddressStyle.text(a.email, senderDomain: message.senderDomain))
                            } else {
                                Text(a.name.map { "\($0) <\(a.email)>" } ?? a.email).foregroundStyle(.tint)
                            }
                        }
                        .buttonStyle(.plain)
                    }
                }
            }
        }
    }

    @ViewBuilder
    private var attachments: some View {
        let files = message.visibleAttachments
        if !files.isEmpty {
            if files.count > 1 {
                HStack {
                    Text("\(files.count) attachments · \(files.reduce(0) { $0 + $1.size }.formatted(.byteCount(style: .file)))")
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                    Spacer()
                    Button(savingAll ? "Saving…" : "Save All", systemImage: "square.and.arrow.down") { saveAll() }
                        .font(.subheadline)
                        .disabled(savingAll)
                }
            }
            Flow(spacing: 8) {
                ForEach(files) { a in
                    Button {
                        open(a)
                    } label: {
                        HStack(spacing: 12) {
                            if opening == a.id { ProgressView() } else { Image(systemName: a.message ? "envelope" : "doc").font(.title3) }
                            VStack(alignment: .leading) {
                                Text(a.filename).font(.subheadline.weight(.medium)).foregroundStyle(.primary).lineLimit(1)
                                Text(a.size.formatted(.byteCount(style: .file))).font(.caption).foregroundStyle(.secondary)
                            }
                        }
                        .padding(12)
                        .background(Color(uiColor: .secondarySystemBackground), in: RoundedRectangle(cornerRadius: 12))
                    }
                    .buttonStyle(.plain)
                    .hoverEffect(.lift)
                    // Dragged out (to Files, another app or window): downloaded when dropped.
                    .onDrag { AttachmentDrag.provider(a, store: model.store) }
                }
            }
        }
    }
}

/// What can be done with one message of a conversation (its ••• button and long press).
private struct MessageMenu: View {
    let model: MailModel
    let detail: ThreadDetailStore
    let message: Message
    var translate: (() -> Void)?
    let share: (ShareKind) -> Void
    @Environment(\.openWindow) private var openWindow

    enum ShareKind { case eml, pdf }

    var body: some View {
        Section {
            Button("Reply", systemImage: "arrowshape.turn.up.left") { model.reply(.reply, to: message) }
            if message.to.count + message.cc.count > 1 {
                Button("Reply All", systemImage: "arrowshape.turn.up.left.2") { model.reply(.replyAll, to: message) }
            }
            Button("Forward", systemImage: "arrowshape.turn.up.right") { model.reply(.forward, to: message) }
            if Windows.available {
                Button("Reply in New Window", systemImage: "macwindow.badge.plus") {
                    openWindow(value: ComposeWindowValue(kind: .reply(mode: .reply, messageId: message.id, threadId: message.threadId)))
                }
            }
        }
        Section {
            Button(message.seen ? "Mark as Unread" : "Mark as Read", systemImage: "envelope.badge") {
                model.act([.messageMarkRead(messageIds: [message.id], read: !message.seen)],
                          note: message.seen ? String(localized: "Marked as unread") : String(localized: "Marked as read"))
            }
            Button(message.flagged ? "Unstar" : "Star", systemImage: "star") {
                model.act([.messageFlag(messageIds: [message.id], flagged: !message.flagged)],
                          note: message.flagged ? String(localized: "Unstarred") : String(localized: "Starred"))
            }
            Button("Copy Text", systemImage: "doc.on.doc") { copyText() }
            if model.store.canCheckWithAI, !message.isDraft, !model.isOwn(message.from.email) {
                Button("Check with AI", systemImage: "sparkle.magnifyingglass") { model.checkWithAI(message, in: detail) }
                    .disabled(model.checkingAI.contains(message.id))
            }
        }
        Section {
            if detail.isPlainText(message.id) {
                Button("Show Formatted", systemImage: "doc.richtext") { detail.setPlainText(message.id, false) }
            } else {
                Button("Show as Plain Text", systemImage: "doc.plaintext") { detail.setPlainText(message.id, true) }
            }
            if let translate {
                Button("Translate…", systemImage: "translate", action: translate)
            }
        }
        Section {
            Button("Print…", systemImage: "printer") { Printing.print(detail, model: model, only: message.id) }
            if detail.messages.filter({ !$0.isDraft }).count > 1 {
                Button("Print Conversation…", systemImage: "printer.filled.and.paper") { Printing.print(detail, model: model) }
            }
            Menu("Share", systemImage: "square.and.arrow.up") {
                Button("Share as .eml", systemImage: "envelope") { share(.eml) }
                Button("Share as PDF", systemImage: "doc.richtext") { share(.pdf) }
            }
        }
        if detail.messages.filter({ !$0.isDraft }).count > 1 {
            Section {
                Button("Delete Message", systemImage: "trash", role: .destructive) {
                    model.act([.messageTrash(messageIds: [message.id])], note: String(localized: "Message moved to Trash"))
                }
            }
        }
    }

    private func copyText() {
        Task {
            if case .loaded = detail.bodies[message.id] {} else { await detail.loadBody(message.id) }
            var text = message.snippet
            if case .loaded(let b) = detail.bodies[message.id] {
                if let t = b.text, !t.isEmpty { text = t } else if let h = b.html { text = ComposeModel.plainText(h) }
            }
            UIPasteboard.general.string = text
            model.toasts.show(String(localized: "Copied"))
        }
    }
}
