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
                if sentThis, let message { origin(message) }
                if !isMe { manage }
            }
            .padding(18)
        }
        .frame(width: 360)
        .frame(maxHeight: 620)
        .fixedSize(horizontal: false, vertical: true)
        .task(id: email) {
            contact = try? await store.api.contact(email: email)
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

    @ViewBuilder
    private var addresses: some View {
        let others = (contact?.emails ?? []).filter { $0.caseInsensitiveCompare(email) != .orderedSame }
        if !others.isEmpty {
            section("Other addresses") {
                ForEach(others, id: \.self) { Text($0).textSelection(.enabled) }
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
