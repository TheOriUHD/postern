import PosternKit
import SwiftUI

/// Who someone is, from a tap on their name or picture: a large picture, name and address,
/// what you have written each other, quick actions, and, for the sender of a message, where
/// that message really came from (mailed by, signed by, encryption, all headers).
struct SenderCard: View {
    let model: MailModel
    let person: Address
    /// The message it was opened from; its origin is shown when `person` sent it.
    let message: Message?

    @Environment(\.dismiss) private var dismiss
    @State private var contact: Contact?
    /// Address-book data, recent conversations and files (Hubs with provider contacts).
    @State private var card: PosternKit.PersonCard?
    @State private var preview: URL?
    @State private var openingFile: ID?
    @State private var loadedContact = false
    @State private var headers: MessageHeaders?
    @State private var headersFailed = false
    @State private var copied = false
    @State private var confirmBlock = false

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
        NavigationStack {
            List {
                Section { header }
                    .listRowBackground(Color.clear)
                    .listRowInsets(EdgeInsets())
                together
                addresses
                details
                recent
                source
                if sentThis, let message { origin(message) }
                if !isMe { manage }
            }
            .listSectionSpacing(.compact)
            // The picture sits right under the close button, not a screen's height below it.
            .contentMargins(.top, 0, for: .scrollContent)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("Done", systemImage: "xmark") { dismiss() }
                }
            }
            .confirmationDialog("Block \(email)?", isPresented: $confirmBlock, titleVisibility: .visible) {
                Button("Block", role: .destructive) { setBlocked(true) }
            } message: {
                Text("Their mail goes to Junk from now on, on every device.")
            }
        }
        .quickLookPreview($preview)
        .task(id: email) {
            if store.can(MailCapability.providerContacts) { card = try? await store.api.personCard(email: email) }
            contact = card?.contact
            if contact == nil { contact = try? await store.api.contact(email: email) }
            loadedContact = true
        }
        .task(id: message?.id) {
            guard sentThis, let id = message?.id else { return }
            do { headers = try await store.api.messageHeaders(id) } catch { headersFailed = true }
        }
    }

    // MARK: Who

    private var header: some View {
        VStack(spacing: 10) {
            Avatar(address: Address(name: name, email: email), size: 96)
                .padding(.bottom, 4)
            HStack(spacing: 6) {
                Text(name).font(.title2.weight(.semibold)).multilineTextAlignment(.center)
                if contact?.vip == true {
                    Image(systemName: "crown.fill").foregroundStyle(.yellow).accessibilityLabel("VIP")
                }
            }
            if name != email {
                Text(email).font(.subheadline).foregroundStyle(.secondary).textSelection(.enabled)
            }
            if let work = workLine {
                Text(work).font(.subheadline).foregroundStyle(.secondary).multilineTextAlignment(.center)
            }
            if contact?.blocked == true {
                Label("Blocked", systemImage: "hand.raised.fill").font(.footnote.weight(.medium)).foregroundStyle(.red)
            }
            actions.padding(.top, 8)
        }
        .frame(maxWidth: .infinity)
        .padding(.bottom, 8)
    }

    private var actions: some View {
        HStack(spacing: 10) {
            action(String(localized: "Message"), "square.and.pencil") {
                let to = Address(name: person.name, email: email)
                dismiss()
                // One sheet at a time: compose opens once the card is down.
                Task {
                    try? await Task.sleep(for: .milliseconds(450))
                    model.composing = ComposeRequest(kind: .mailto(MailtoLink(to: [to])))
                }
            }
            action(String(localized: "All mail"), "tray.full") {
                dismiss()
                model.showMail(from: email)
            }
            action(copied ? String(localized: "Copied") : String(localized: "Copy"), copied ? "checkmark" : "doc.on.doc") {
                UIPasteboard.general.string = email
                copied = true
                Task { try? await Task.sleep(for: .seconds(1.5)); copied = false }
            }
            if !isMe {
                let vip = contact?.vip == true
                action(vip ? "VIP" : String(localized: "Add VIP"), vip ? "crown.fill" : "crown") { setVIP(!vip) }
            }
        }
    }

    private func action(_ title: String, _ symbol: String, _ run: @escaping () -> Void) -> some View {
        Button(action: run) {
            VStack(spacing: 5) {
                Image(systemName: symbol).font(.title3).frame(height: 24)
                Text(title).font(.caption.weight(.medium)).lineLimit(1)
            }
            .frame(maxWidth: .infinity)
            .padding(.vertical, 10)
        }
        .buttonStyle(.plain)
        .foregroundStyle(.tint)
        .background(Color(uiColor: .secondarySystemGroupedBackground), in: RoundedRectangle(cornerRadius: 14))
    }

    // MARK: Together

    @ViewBuilder
    private var together: some View {
        if let c = contact, c.messageCount + c.sentCount > 0 {
            Section {
                LabeledContent("From them", value: c.messageCount.formatted())
                LabeledContent("From you", value: c.sentCount.formatted())
                if let last = c.lastContactedAt {
                    LabeledContent("Last mail", value: last.formatted(.relative(presentation: .named)))
                }
            }
        } else if loadedContact, !isMe {
            Section {
                Text("You haven’t written each other before.").foregroundStyle(.secondary)
            }
        }
    }

    /// "Designer · Acme"
    private var workLine: String? {
        let parts = [contact?.jobTitle, contact?.company].compactMap { $0 }
        return parts.isEmpty ? nil : parts.joined(separator: " · ")
    }

    /// Every other address: tap to write to it, hold to copy.
    @ViewBuilder
    private var addresses: some View {
        let others = (contact?.emails ?? []).filter { $0.caseInsensitiveCompare(email) != .orderedSame }
        if !others.isEmpty {
            Section("Other addresses") {
                ForEach(others, id: \.self) { address in
                    Button { write(to: address) } label: {
                        Label(address, systemImage: "envelope")
                    }
                    .contextMenu {
                        Button("New Message", systemImage: "square.and.pencil") { write(to: address) }
                        Button("Copy Address", systemImage: "doc.on.doc") { UIPasteboard.general.string = address }
                    }
                }
            }
        }
    }

    /// Phones, postal addresses and birthday from the address book.
    @ViewBuilder
    private var details: some View {
        if let c = contact, !c.phones.isEmpty || !c.addresses.isEmpty || c.birthday != nil {
            Section {
                ForEach(c.phones, id: \.self) { p in
                    let digits = p.number.filter { $0.isNumber || $0 == "+" }
                    if let url = URL(string: "tel:\(digits)"), !digits.isEmpty {
                        LabeledContent(p.label ?? String(localized: "Phone")) {
                            Link(p.number, destination: url)
                        }
                    } else {
                        LabeledContent(p.label ?? String(localized: "Phone"), value: p.number)
                    }
                }
                ForEach(c.addresses, id: \.self) { a in
                    VStack(alignment: .leading, spacing: 2) {
                        Text(a.label ?? String(localized: "Address")).font(.footnote).foregroundStyle(.secondary)
                        Text(a.text).textSelection(.enabled)
                    }
                }
                if let b = c.birthday {
                    LabeledContent("Birthday", value: Self.birthday(b))
                }
            }
        }
    }

    /// "1990-04-12" or "--04-12" (no year) in the reader's words.
    static func birthday(_ raw: String) -> String {
        let parts = raw.split(separator: "-", omittingEmptySubsequences: true).compactMap { Int($0) }
        var c = DateComponents()
        if raw.hasPrefix("--"), parts.count == 2 {
            (c.year, c.month, c.day) = (2000, parts[0], parts[1])
            guard let d = Calendar.current.date(from: c) else { return raw }
            return d.formatted(.dateTime.month(.wide).day())
        }
        guard parts.count == 3 else { return raw }
        (c.year, c.month, c.day) = (parts[0], parts[1], parts[2])
        guard let d = Calendar.current.date(from: c) else { return raw }
        return d.formatted(date: .long, time: .omitted)
    }

    /// Recent conversations and files with this person.
    @ViewBuilder
    private var recent: some View {
        if let card, !card.recentThreads.isEmpty {
            Section("Recent conversations") {
                ForEach(card.recentThreads.prefix(5)) { t in
                    Button {
                        dismiss()
                        store.remember([t])
                        model.openThread = t.id
                    } label: {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(t.subject.isEmpty ? String(localized: "(no subject)") : t.subject).lineLimit(1)
                            Text(MailDate.short(t.lastMessageAt)).font(.footnote).foregroundStyle(.secondary)
                        }
                    }
                    .foregroundStyle(.primary)
                }
            }
        }
        if let card, !card.recentFiles.isEmpty {
            Section("Recent files") {
                ForEach(card.recentFiles.prefix(8)) { f in
                    Button { open(f.attachment) } label: {
                        HStack(spacing: 10) {
                            if openingFile == f.attachment.id { ProgressView() } else { Image(systemName: "doc").foregroundStyle(.secondary) }
                            VStack(alignment: .leading, spacing: 2) {
                                Text(f.attachment.filename).lineLimit(1)
                                Text(verbatim: "\(f.attachment.size.formatted(.byteCount(style: .file))) · \(MailDate.short(f.date))")
                                    .font(.footnote).foregroundStyle(.secondary)
                            }
                        }
                    }
                    .foregroundStyle(.primary)
                }
            }
        }
    }

    /// Where the person is known from, and the address book's own page.
    @ViewBuilder
    private var source: some View {
        if let card, !card.sourceTexts.isEmpty || card.contact.webUrl != nil {
            Section {
                ForEach(card.sourceTexts, id: \.self) { Text($0).foregroundStyle(.secondary) }
                if let s = card.contact.webUrl, let url = URL(string: s), url.scheme == "https" {
                    Link(destination: url) {
                        Label(card.contact.sources.contains("microsoft") ? String(localized: "Open in Outlook") : String(localized: "Open in Google Contacts"), systemImage: "arrow.up.forward.app")
                    }
                }
            }
        }
    }

    private func write(to address: String) {
        let to = Address(name: contact?.name ?? person.name, email: address)
        dismiss()
        Task {
            try? await Task.sleep(for: .milliseconds(450))
            model.composing = ComposeRequest(kind: .mailto(MailtoLink(to: [to])))
        }
    }

    private func open(_ a: PosternKit.Attachment) {
        guard openingFile == nil else { return }
        openingFile = a.id
        Task {
            defer { openingFile = nil }
            do {
                preview = try await AttachmentFile.download(a, api: store.api)
            } catch {
                model.toasts.show(String(localized: "Couldn’t open the attachment: \(error.localizedDescription)"))
            }
        }
    }

    // MARK: Where it came from

    @ViewBuilder
    private func origin(_ message: Message) -> some View {
        Section {
            if let h = headers {
                let o = h.origin
                if let d = o.mailedBy { LabeledContent("Mailed by", value: d) }
                if let d = o.signedBy { LabeledContent("Signed by", value: d) }
                if let e = o.encrypted {
                    HStack {
                        Text("Security")
                        Spacer()
                        Label(e ? "Encrypted (TLS)" : "Not encrypted", systemImage: e ? "lock.fill" : "lock.open")
                            .foregroundStyle(e ? AnyShapeStyle(.secondary) : AnyShapeStyle(.orange))
                    }
                    .accessibilityElement(children: .combine)
                    .alignmentGuide(.listRowSeparatorLeading) { _ in 0 }
                }
                if o.spf != nil || o.dkim != nil || o.dmarc != nil {
                    HStack(spacing: 10) {
                        Text("Checks")
                        Spacer()
                        check("SPF", o.spf)
                        check("DKIM", o.dkim)
                        check("DMARC", o.dmarc)
                    }
                }
                if let reply = message.replyTo.first, reply.email.caseInsensitiveCompare(email) != .orderedSame {
                    LabeledContent("Replies go to", value: reply.email)
                }
                if let list = o.listId { LabeledContent("List", value: list) }
                if let mailer = o.mailer { LabeledContent("Sent with", value: mailer) }
                LabeledContent("Date", value: message.date.formatted(date: .abbreviated, time: .standard))
                NavigationLink("All Headers") { HeadersList(lines: h.headers) }
            } else if headersFailed {
                Text("The details of this message aren’t available right now.").foregroundStyle(.secondary)
            } else {
                HStack { Spacer(); ProgressView(); Spacer() }
            }
        } header: {
            Text("This message")
        } footer: {
            if let o = headers?.origin, o.spf != nil || o.dkim != nil || o.dmarc != nil {
                Text("From the receiving mail server’s own checks: whether the sender’s domain allowed this server to send for it, and whether the message carries its valid signature.")
            }
        }
    }

    private func check(_ name: String, _ result: String?) -> some View {
        let r = result ?? "none"
        let pass = r == "pass"
        let fail = ["fail", "softfail", "permerror", "temperror"].contains(r)
        return Label(name, systemImage: pass ? "checkmark.circle.fill" : fail ? "xmark.octagon.fill" : "minus.circle")
            .labelStyle(.titleAndIcon)
            .font(.footnote.weight(.medium))
            .lineLimit(1)
            .fixedSize()
            .foregroundStyle(pass ? AnyShapeStyle(.green) : fail ? AnyShapeStyle(.red) : AnyShapeStyle(.secondary))
            .accessibilityLabel("\(name): \(r)")
    }

    // MARK: Manage

    private var manage: some View {
        Section {
            if contact?.blocked == true {
                Button("Unblock", systemImage: "hand.raised.slash") { setBlocked(false) }
            } else {
                Button(role: .destructive) { confirmBlock = true } label: {
                    Label("Block Sender", systemImage: "hand.raised").foregroundStyle(.red)
                }
            }
        }
    }

    private func setVIP(_ on: Bool) {
        contact?.vip = on
        model.act([.senderVIP(email: email, vip: on)], note: on ? String(localized: "\(name) is a VIP now") : String(localized: "\(name) is no longer a VIP"))
    }

    private func setBlocked(_ on: Bool) {
        contact?.blocked = on
        model.act([.senderBlock(email: email, blocked: on)], note: "\(on ? String(localized: "Blocked") : String(localized: "Unblocked")) \(email)")
    }
}

/// Every header line of a message, as it arrived.
private struct HeadersList: View {
    let lines: [MessageHeaders.Line]

    var body: some View {
        List(lines.indices, id: \.self) { i in
            VStack(alignment: .leading, spacing: 2) {
                Text(lines[i].name).font(.caption.weight(.semibold)).foregroundStyle(.secondary)
                Text(lines[i].value).font(.system(.footnote, design: .monospaced))
            }
            .textSelection(.enabled)
        }
        .navigationTitle("All Headers")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Button("Copy", systemImage: "doc.on.doc") {
                    UIPasteboard.general.string = lines.map { "\($0.name): \($0.value)" }.joined(separator: "\n")
                }
            }
        }
    }
}

/// A person whose card is open, and the message it was opened from.
struct PersonCard: Identifiable {
    let address: Address
    let message: Message?
    var id: String { "\(message?.id ?? "")/\(address.email.lowercased())" }
}
