import AppKit
import PosternKit
import SwiftUI

/// A name or picture that opens its person's card in a popover.
struct PersonButton<Label: View>: View {
    let address: Address
    /// The message it sits on; the card shows where that message came from when `address` sent it.
    let message: Message?
    let model: WindowModel
    @ViewBuilder let label: () -> Label
    @State private var shown = false

    var body: some View {
        Button { shown = true } label: { label() }
            .buttonStyle(.plain)
            .help(address.email)
            .accessibilityLabel(Text("About \(address.displayName)"))
            .popover(isPresented: $shown, arrowEdge: .bottom) {
                PersonCard(model: model, person: address, message: message) { shown = false }
            }
    }
}

/// Who someone is: a large picture, name and address, what you have written each other, quick
/// actions, and, for the sender of a message, where that message really came from.
struct PersonCard: View {
    let model: WindowModel
    let person: Address
    let message: Message?
    let close: () -> Void

    @State private var contact: Contact?
    /// From GET /contacts/lookup: recent conversations and files with this person.
    @State private var card: PosternKit.PersonCard?
    @State private var loadedContact = false
    @State private var headers: MessageHeaders?
    @State private var headersFailed = false
    @State private var copied = false
    @State private var confirmBlock = false
    @State private var showAllHeaders = false

    private var store: MailStore { model.store }
    private var email: String { person.email }
    private var isMe: Bool { store.identities.contains { $0.email.caseInsensitiveCompare(email) == .orderedSame } }
    private var sentThis: Bool { message.map { $0.from.email.caseInsensitiveCompare(email) == .orderedSame } ?? false }
    private var name: String {
        if let n = person.name?.trimmingCharacters(in: .whitespaces), !n.isEmpty { return n }
        if let n = contact?.name, !n.isEmpty { return n }
        return email
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                header
                actions
                together
                addresses
                details
                recent
                if sentThis, let message { origin(message) }
                if !isMe { manage }
            }
            .padding(18)
        }
        .frame(width: 360)
        .frame(maxHeight: 620)
        .fixedSize(horizontal: false, vertical: true)
        .task(id: email) {
            // The person card (address book and mail together); older Hubs: the contacts search.
            if let c = try? await store.api.personCard(email: email) {
                card = c
                contact = c.contact
            } else {
                contact = try? await store.api.contact(email: email)
            }
            loadedContact = true
        }
        .task(id: message?.id) {
            guard sentThis, let id = message?.id else { return }
            do { headers = try await store.api.messageHeaders(id) } catch { headersFailed = true }
        }
        .confirmationDialog("Block \(email)?", isPresented: $confirmBlock) {
            Button("Block", role: .destructive) { setBlocked(true) }
        } message: {
            Text("Their mail goes to Junk from now on, on every device.")
        }
    }

    // MARK: Who

    private var header: some View {
        VStack(spacing: 6) {
            AvatarView(address: Address(name: name, email: email), size: 72)
                .padding(.bottom, 4)
            HStack(spacing: 5) {
                Text(name).font(.title3.weight(.semibold)).multilineTextAlignment(.center)
                if contact?.vip == true {
                    Image(systemName: "crown.fill").foregroundStyle(.yellow).help("VIP").accessibilityLabel("VIP")
                }
            }
            if let work = workLine {
                Text(work).font(.callout).multilineTextAlignment(.center)
            }
            if name != email {
                Text(email).font(.callout).foregroundStyle(.secondary).textSelection(.enabled)
            }
            if contact?.blocked == true {
                Label("Blocked", systemImage: "hand.raised.fill").font(.callout.weight(.medium)).foregroundStyle(.red)
            }
        }
        .frame(maxWidth: .infinity)
    }

    private var actions: some View {
        HStack(spacing: 8) {
            tile("Message", "square.and.pencil") {
                close()
                model.compose(ComposeRequest(kind: .mailto(MailtoLink(to: [Address(name: person.name, email: email)]))))
            }
            tile("All Mail", "tray.full") {
                close()
                model.searchText = "from:\(email)"
                model.submitSearch()
            }
            tile(copied ? "Copied" : "Copy", copied ? "checkmark" : "doc.on.doc") {
                NSPasteboard.general.clearContents()
                NSPasteboard.general.setString(email, forType: .string)
                copied = true
                Task { try? await Task.sleep(for: .seconds(1.5)); copied = false }
            }
            if !isMe {
                let vip = contact?.vip == true
                tile(vip ? "VIP" : "Add VIP", vip ? "crown.fill" : "crown") { setVIP(!vip) }
            }
        }
    }

    private func tile(_ title: LocalizedStringKey, _ symbol: String, _ run: @escaping () -> Void) -> some View {
        Button(action: run) {
            VStack(spacing: 4) {
                Image(systemName: symbol).font(.system(size: 15)).frame(height: 18)
                Text(title).font(.caption.weight(.medium)).lineLimit(1)
            }
            .frame(maxWidth: .infinity)
            .padding(.vertical, 8)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .foregroundStyle(.tint)
        .background(.quaternary.opacity(0.6), in: RoundedRectangle(cornerRadius: 9))
    }

    // MARK: Together

    @ViewBuilder
    private var together: some View {
        if let c = contact, c.messageCount + c.sentCount > 0 {
            section {
                row("From them", c.messageCount.formatted())
                row("From you", c.sentCount.formatted())
                if let last = c.lastContactedAt {
                    row("Last mail", last.formatted(.relative(presentation: .named)))
                }
            }
        } else if loadedContact, !isMe {
            Text("You haven’t written each other before.").font(.callout).foregroundStyle(.secondary)
                .frame(maxWidth: .infinity)
        }
    }

    /// "Designer at Example Inc."
    private var workLine: String? {
        switch (contact?.jobTitle, contact?.company) {
        case let (t?, c?): String(localized: "\(t) at \(c)")
        case let (t?, nil): t
        case let (nil, c?): c
        default: nil
        }
    }

    /// Every other address: a click writes to it, the menu copies it.
    @ViewBuilder
    private var addresses: some View {
        let others = (contact?.emails ?? []).filter { $0.caseInsensitiveCompare(email) != .orderedSame }
        if !others.isEmpty {
            section("Other addresses") {
                ForEach(others, id: \.self) { e in
                    GridRow {
                        Button(e) {
                            close()
                            model.compose(ComposeRequest(kind: .mailto(MailtoLink(to: [Address(name: person.name, email: e)]))))
                        }
                        .buttonStyle(.link)
                        .help("New Message to \(e)")
                        .contextMenu {
                            Button("New Message") {
                                close()
                                model.compose(ComposeRequest(kind: .mailto(MailtoLink(to: [Address(name: person.name, email: e)]))))
                            }
                            Button("Copy Address") {
                                NSPasteboard.general.clearContents()
                                NSPasteboard.general.setString(e, forType: .string)
                            }
                        }
                        .gridCellColumns(2)
                    }
                }
            }
        }
    }

    /// Phones, postal addresses, birthday and where the person is known from (provider address books).
    @ViewBuilder
    private var details: some View {
        if let c = contact, !c.phones.isEmpty || !c.addresses.isEmpty || c.birthday != nil {
            section("Details") {
                ForEach(Array(c.phones.enumerated()), id: \.offset) { _, p in
                    GridRow {
                        Text(p.label ?? String(localized: "Phone")).foregroundStyle(.secondary).gridColumnAlignment(.trailing)
                        if let url = URL(string: "tel:" + p.number.filter { !$0.isWhitespace }) {
                            Link(p.number, destination: url).textSelection(.enabled)
                        } else {
                            Text(p.number).textSelection(.enabled)
                        }
                    }
                }
                ForEach(Array(c.addresses.enumerated()), id: \.offset) { _, a in
                    GridRow(alignment: .firstTextBaseline) {
                        Text(a.label ?? String(localized: "Address")).foregroundStyle(.secondary)
                        Text(a.text).textSelection(.enabled).fixedSize(horizontal: false, vertical: true)
                    }
                }
                if let b = c.birthday {
                    row("Birthday", Self.birthdayText(b))
                }
            }
        }
        if let card, !card.sourceTexts.isEmpty || contact?.webUrl != nil {
            VStack(alignment: .leading, spacing: 4) {
                ForEach(card.sourceTexts, id: \.self) { t in
                    Label(t, systemImage: "person.crop.rectangle.stack").font(.caption).foregroundStyle(.secondary)
                }
                if let w = contact?.webUrl, let url = URL(string: w), ["http", "https"].contains(url.scheme?.lowercased() ?? "") {
                    Link(url.host?.contains("google") == true ? String(localized: "Open in Google Contacts") : String(localized: "Open in Outlook"), destination: url)
                        .font(.caption)
                }
            }
        }
    }

    /// "1990-05-17" → "17 May 1990"; "--05-17" (no year) → "17 May".
    static func birthdayText(_ s: String) -> String {
        let f = DateFormatter()
        f.locale = Locale(identifier: "en_US_POSIX")
        f.timeZone = TimeZone(identifier: "UTC")
        if s.hasPrefix("--") {
            f.dateFormat = "--MM-dd"
            guard let d = f.date(from: s) else { return s }
            return d.formatted(.dateTime.day().month(.wide).locale(.current))
        }
        f.dateFormat = "yyyy-MM-dd"
        guard let d = f.date(from: String(s.prefix(10))) else { return s }
        return d.formatted(.dateTime.day().month(.wide).year())
    }

    /// Recent conversations (open) and files (open) with this person.
    @ViewBuilder
    private var recent: some View {
        if let card, !card.recentThreads.isEmpty {
            section("Recent conversations") {
                ForEach(card.recentThreads.prefix(5)) { t in
                    GridRow {
                        Button {
                            close()
                            model.openThread(t.id)
                        } label: {
                            HStack {
                                Text(t.subject.isEmpty ? String(localized: "(No Subject)") : t.subject).lineLimit(1)
                                Spacer(minLength: 6)
                                Text(MailDate.short(t.lastMessageAt)).foregroundStyle(.secondary).fixedSize()
                            }
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .gridCellColumns(2)
                    }
                }
            }
        }
        if let card, !card.recentFiles.isEmpty {
            section("Recent files") {
                ForEach(card.recentFiles.prefix(5)) { f in
                    GridRow {
                        Button {
                            openFile(f.attachment)
                        } label: {
                            HStack(spacing: 6) {
                                Image(systemName: f.fromMe ? "arrow.up.doc" : "doc").foregroundStyle(.secondary)
                                Text(f.attachment.filename).lineLimit(1).truncationMode(.middle)
                                Spacer(minLength: 6)
                                Text(MailDate.short(f.date)).foregroundStyle(.secondary).fixedSize()
                            }
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .help(f.fromMe ? String(localized: "You sent \(f.attachment.filename)") : f.attachment.filename)
                        .contextMenu {
                            Button("Open") { openFile(f.attachment) }
                            Button("Save to Downloads") {
                                Task {
                                    do {
                                        let u = try await AttachmentFiles.shared.saveToDownloads(f.attachment, api: store.api)
                                        NSWorkspace.shared.activateFileViewerSelecting([u])
                                    } catch {
                                        ToastCenter.shared.show(String(localized: "Couldn't download \(f.attachment.filename): \(error.localizedDescription)"))
                                    }
                                }
                            }
                            Button("Show Conversation") {
                                close()
                                model.openThread(f.threadId)
                            }
                        }
                        .gridCellColumns(2)
                    }
                }
            }
        }
    }

    private func openFile(_ a: Attachment) {
        Task {
            do {
                NSWorkspace.shared.open(try await AttachmentFiles.shared.file(for: a, api: store.api))
            } catch {
                ToastCenter.shared.show(String(localized: "Couldn't download \(a.filename): \(error.localizedDescription)"))
            }
        }
    }

    // MARK: Where it came from

    @ViewBuilder
    private func origin(_ message: Message) -> some View {
        section("This message") {
            if let h = headers {
                let o = h.origin
                if let d = o.mailedBy { row("Mailed by", d) }
                if let d = o.signedBy { row("Signed by", d) }
                if let e = o.encrypted {
                    GridRow {
                        Text("Security").foregroundStyle(.secondary).gridColumnAlignment(.trailing)
                        Label(e ? "Encrypted (TLS)" : "Not encrypted", systemImage: e ? "lock.fill" : "lock.open")
                            .foregroundStyle(e ? AnyShapeStyle(.primary) : AnyShapeStyle(.orange))
                    }
                }
                if o.spf != nil || o.dkim != nil || o.dmarc != nil {
                    GridRow {
                        Text("Checks").foregroundStyle(.secondary)
                        HStack(spacing: 10) {
                            check("SPF", o.spf)
                            check("DKIM", o.dkim)
                            check("DMARC", o.dmarc)
                        }
                    }
                }
                if let reply = message.replyTo.first, reply.email.caseInsensitiveCompare(email) != .orderedSame {
                    row("Replies go to", reply.email)
                }
                if let list = o.listId { row("List", list) }
                if let mailer = o.mailer { row("Sent with", mailer) }
                row("Date", message.date.formatted(date: .abbreviated, time: .standard))
            } else if headersFailed {
                Text("The details of this message aren’t available right now.").foregroundStyle(.secondary)
            } else {
                ProgressView().controlSize(.small).frame(maxWidth: .infinity)
            }
        }
        if let h = headers {
            DisclosureGroup("All Headers", isExpanded: $showAllHeaders) {
                VStack(alignment: .trailing, spacing: 6) {
                    ScrollView {
                        Text(h.headers.map { "\($0.name): \($0.value)" }.joined(separator: "\n"))
                            .font(.system(.caption, design: .monospaced))
                            .textSelection(.enabled)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .padding(8)
                    }
                    .frame(height: 200)
                    .background(.quaternary.opacity(0.4), in: RoundedRectangle(cornerRadius: 8))
                    Button("Copy All Headers") {
                        NSPasteboard.general.clearContents()
                        NSPasteboard.general.setString(h.headers.map { "\($0.name): \($0.value)" }.joined(separator: "\n"), forType: .string)
                    }
                    .controlSize(.small)
                }
                .padding(.top, 6)
            }
            .font(.callout)
            if h.origin.spf != nil || h.origin.dkim != nil || h.origin.dmarc != nil {
                Text("From the receiving mail server’s own checks: whether the sender’s domain allowed this server to send for it, and whether the message carries its valid signature.")
                    .font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
    }

    private func check(_ name: String, _ result: String?) -> some View {
        let r = result ?? "none"
        let pass = r == "pass"
        let fail = ["fail", "softfail", "permerror", "temperror"].contains(r)
        return Label(name, systemImage: pass ? "checkmark.circle.fill" : fail ? "xmark.octagon.fill" : "minus.circle")
            .font(.callout.weight(.medium))
            .foregroundStyle(pass ? AnyShapeStyle(.green) : fail ? AnyShapeStyle(.red) : AnyShapeStyle(.secondary))
            .fixedSize()
            .help("\(name): \(r)")
            .accessibilityLabel("\(name): \(r)")
    }

    // MARK: Manage

    @ViewBuilder
    private var manage: some View {
        Divider()
        if contact?.blocked == true {
            Button("Unblock Sender", systemImage: "hand.raised.slash") { setBlocked(false) }
                .buttonStyle(.borderless)
        } else {
            Button("Block Sender…", systemImage: "hand.raised") { confirmBlock = true }
                .buttonStyle(.borderless)
                .foregroundStyle(.red)
        }
    }

    private func setVIP(_ on: Bool) {
        contact?.vip = on
        model.setVIP(email, on)
    }

    private func setBlocked(_ on: Bool) {
        contact?.blocked = on
        if on {
            model.block(email)
        } else {
            model.act([.senderBlock(email: email, blocked: false)], label: String(localized: "Unblock Sender"),
                      note: String(localized: "Unblocked \(email)"))
        }
    }

    // MARK: Pieces

    private func section<Content: View>(_ title: LocalizedStringKey? = nil, @ViewBuilder _ content: () -> Content) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            if let title {
                Text(title).font(.caption.weight(.semibold)).foregroundStyle(.secondary).textCase(.uppercase)
            }
            Grid(alignment: .leading, horizontalSpacing: 12, verticalSpacing: 6) { content() }
                .font(.callout)
                .padding(10)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(.quaternary.opacity(0.4), in: RoundedRectangle(cornerRadius: 9))
        }
    }

    private func row(_ label: LocalizedStringKey, _ value: String) -> some View {
        GridRow {
            Text(label).foregroundStyle(.secondary).gridColumnAlignment(.trailing)
            Text(value).textSelection(.enabled).lineLimit(2).truncationMode(.middle)
        }
    }
}

/// Lays its children out left to right, wrapping.
struct Flow: Layout {
    var spacing: CGFloat = 4

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        place(in: proposal.width ?? .infinity, subviews: subviews).size
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        for (view, origin) in zip(subviews, place(in: bounds.width, subviews: subviews).origins) {
            view.place(at: CGPoint(x: bounds.minX + origin.x, y: bounds.minY + origin.y), proposal: ProposedViewSize(width: bounds.width, height: nil))
        }
    }

    private func place(in width: CGFloat, subviews: Subviews) -> (size: CGSize, origins: [CGPoint]) {
        var origins: [CGPoint] = []
        var x: CGFloat = 0, y: CGFloat = 0, line: CGFloat = 0, widest: CGFloat = 0
        for view in subviews {
            let size = view.sizeThatFits(ProposedViewSize(width: width, height: nil))
            if x > 0, x + size.width > width {
                x = 0
                y += line + spacing
                line = 0
            }
            origins.append(CGPoint(x: x, y: y))
            x += size.width + spacing
            line = max(line, size.height)
            widest = max(widest, x - spacing)
        }
        return (CGSize(width: widest, height: y + line), origins)
    }
}
