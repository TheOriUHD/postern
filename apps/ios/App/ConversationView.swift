import PosternKit
import QuickLook
import SwiftUI

struct ConversationView: View {
    let model: MailModel
    let detail: ThreadDetailStore
    @State private var preview: URL?
    @State private var opening: ID?
    /// Whether the last sender is blocked; looked up when the conversation opens.
    @State private var blocked = false
    @State private var blocking: Address?
    @State private var unsubscribing: Address?
    /// Clean up: how many messages would go to Trash (0 = nothing to clean up).
    @State private var cleanUp: Int?

    private var store: MailStore { model.store }
    private var thread: ThreadSummary? { detail.thread }
    private var ids: Set<ID> { [detail.threadId] }
    /// Reaction mails show as chips on the message they answer, not as cards of their own.
    private var messages: [Message] { detail.messages.withoutReactionMails }

    var body: some View {
        ScrollView {
            LazyVStack(alignment: .leading, spacing: 0) {
                header
                if let thread, thread.screened {
                    ScreenerBanner(model: model, sender: thread.lastFrom)
                }
                Divider()
                ForEach(messages) { message in
                    MessageView(model: model, detail: detail, message: message, opening: opening, open: { open($0) },
                                person: { model.personCard = PersonCard(address: $0, message: message) })
                    Divider()
                }
                if let last = messages.last(where: { !$0.isDraft }) {
                    replyRow(last)
                }
            }
            // Mail stays readable on a wide screen.
            .frame(maxWidth: 780)
            .frame(maxWidth: .infinity)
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
            Button("Unsubscribe and Archive", role: .destructive) {
                model.unsubscribe(threadId: detail.threadId, sender: sender.displayName, archive: true)
            }
            Button("Unsubscribe") {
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
    }

    private var header: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text(thread?.subject.isEmpty == false ? thread!.subject : String(localized: "(no subject)"))
                .font(.title2.bold())
                .textSelection(.enabled)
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
        Flow(spacing: 20) {
            Button("Reply", systemImage: "arrowshape.turn.up.left") { model.reply(.reply, to: message) }
            if message.to.count + message.cc.count > 1 {
                Button("Reply all", systemImage: "arrowshape.turn.up.left.2") { model.reply(.replyAll, to: message) }
            }
            Button("Forward", systemImage: "arrowshape.turn.up.right") { model.reply(.forward, to: message) }
            if message.listUnsubscribe != nil {
                Button("Unsubscribe", systemImage: "envelope.badge.shield.half.filled") { unsubscribing = message.from }
            }
        }
        .padding(16)
    }

    @ToolbarContentBuilder
    private var toolbar: some ToolbarContent {
        ToolbarItemGroup(placement: .primaryAction) {
            Button(thread?.flagged == true ? "Unstar" : "Star", systemImage: thread?.flagged == true ? "star.fill" : "star") {
                model.toggleFlag(ids)
            }
            Menu("More", systemImage: "ellipsis") {
                ThreadMenu(model: model, ids: ids)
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
                if store.can(MailCapability.threadCleanup), messages.filter({ !$0.isDraft }).count >= 3 {
                    Button("Clean Up Conversation", systemImage: "sparkles") { checkCleanUp() }
                }
            }
        }
        ToolbarItemGroup(placement: .bottomBar) {
            Button("Archive", systemImage: "archivebox") { model.archive(ids) }
            Spacer()
            Button("Trash", systemImage: "trash") { model.trash(ids) }
            Spacer()
            Button("Move", systemImage: "folder") { model.picker = .move(ids) }
            Spacer()
            Button("Snooze", systemImage: "clock") { model.picker = .snooze(ids) }
            Spacer()
            Button("Reply", systemImage: "arrowshape.turn.up.left") {
                if let last = messages.last(where: { !$0.isDraft }) {
                    model.reply(store.settings.defaultReply == .replyAll ? .replyAll : .reply, to: last)
                }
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
        guard opening == nil else { return }
        opening = a.id
        Task {
            defer { opening = nil }
            do {
                let data = try await store.api.attachmentData(a.id)
                let folder = FileManager.default.temporaryDirectory.appendingPathComponent("attachments/\(a.id)", isDirectory: true)
                try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
                // The name comes from the mail: keep only its last part.
                let name = (a.filename as NSString).lastPathComponent
                let url = folder.appendingPathComponent(name.isEmpty || name == ".." || name == "." ? "attachment" : name)
                try data.write(to: url)
                preview = url
            } catch {
                model.toasts.show(String(localized: "Couldn’t open the attachment: \(error.localizedDescription)"))
            }
        }
    }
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
        VStack(alignment: .leading, spacing: 12) {
            // The picture and the rest are two buttons side by side: stacked, the one
            // underneath kept taking the first tap.
            HStack(alignment: .top, spacing: 12) {
                Button { person(message.from) } label: { Avatar(address: message.from) }
                    .buttonStyle(.plain)
                    .disabled(message.isDraft)
                    .accessibilityLabel("About \(message.from.displayName)")
                Button {
                    if message.isDraft { model.open(draft: message.id) } else { detail.toggle(message.id) }
                } label: {
                    head
                }
                .buttonStyle(.plain)
            }

            if expanded && !message.isDraft {
                Button {
                    showDetails.toggle()
                } label: {
                    Label("Details", systemImage: showDetails ? "chevron.up" : "chevron.down")
                        .labelStyle(.titleAndIcon)
                        .font(.subheadline)
                }
                if showDetails { details }
                ForEach(message.dangerWarnings, id: \.self) { w in
                    Label(w.message, systemImage: "exclamationmark.shield")
                        .font(.subheadline)
                        .padding(10)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(.orange.opacity(0.15), in: RoundedRectangle(cornerRadius: 12))
                }
                if let invite = message.invite {
                    InviteCard(model: model, message: message, invite: invite)
                }
                if askingReceipt {
                    ReadReceiptBanner(model: model, message: message)
                }
                MessageBodyView(detail: detail, message: message, engineOrigin: model.engineOrigin) {
                    let email = message.from.email
                    model.act([.senderAllowImages(email: email, allow: true)], note: String(localized: "Pictures from \(message.from.displayName) will load from now on"))
                    detail.loadRemoteImages(message.id)
                }
                attachments
                ReactionBar(model: model, message: message, canReact: canReact)
            }
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 12)
    }

    private var head: some View {
        HStack(alignment: .top, spacing: 12) {
            VStack(alignment: .leading, spacing: 2) {
                HStack {
                    Text(message.isDraft ? String(localized: "Draft") : message.from.displayName)
                        .fontWeight(message.seen ? .semibold : .bold)
                        .foregroundStyle(message.isDraft ? AnyShapeStyle(.red) : AnyShapeStyle(.primary))
                        .lineLimit(1)
                    Spacer()
                    if !message.attachments.isEmpty { Image(systemName: "paperclip").font(.footnote).foregroundStyle(.secondary) }
                    Text(MailDate.short(message.date)).font(.footnote).foregroundStyle(.secondary)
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
            line("To", message.to)
            line("Cc", message.cc)
            line(String(localized: "Bcc"), message.bcc)
            Text(MailDate.long(message.date))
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
                        Button(a.name.map { "\($0) <\(a.email)>" } ?? a.email) { person(a) }
                            .buttonStyle(.plain)
                            .foregroundStyle(.tint)
                    }
                }
            }
        }
    }

    @ViewBuilder
    private var attachments: some View {
        let files = message.attachments.filter { !$0.inline }
        if !files.isEmpty {
            Flow(spacing: 8) {
                ForEach(files) { a in
                    Button {
                        open(a)
                    } label: {
                        HStack(spacing: 10) {
                            if opening == a.id { ProgressView() } else { Image(systemName: "doc").font(.title3) }
                            VStack(alignment: .leading) {
                                Text(a.filename).font(.subheadline.weight(.medium)).foregroundStyle(.primary).lineLimit(1)
                                Text(a.size.formatted(.byteCount(style: .file))).font(.caption).foregroundStyle(.secondary)
                            }
                        }
                        .padding(12)
                        .background(Color(uiColor: .secondarySystemBackground), in: RoundedRectangle(cornerRadius: 14))
                    }
                    .buttonStyle(.plain)
                }
            }
        }
    }
}
