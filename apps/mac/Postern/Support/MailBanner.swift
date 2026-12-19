import PosternKit
import SwiftUI

/// New mail while a Postern window is in front: a card at the top right, where macOS shows its
/// own banners, with who wrote, the subject and the first line (as on iPhone). Click it to read
/// the mail; it stays while the pointer is on it. It never sits where the status notes ("Sent",
/// "Archived · Undo") appear, and it has nothing to undo.
@MainActor
@Observable
final class MailBanners {
    static let shared = MailBanners()

    struct Banner: Identifiable, Equatable {
        let id = UUID()
        let sender: Address?
        /// The sender's name, or the reminder's own title.
        let title: String
        let subject: String
        let preview: String
        /// Which mailbox, when there are several.
        let mailbox: String?
        let symbol: String
        let open: (@MainActor () -> Void)?

        static func == (a: Banner, b: Banner) -> Bool { a.id == b.id }
    }

    private(set) var current: Banner?
    @ObservationIgnored private var timer: Task<Void, Never>?

    func show(_ banner: Banner) {
        current = banner
        NSAccessibility.post(element: NSApp as Any, notification: .announcementRequested, userInfo: [
            .announcement: [banner.title, banner.subject].filter { !$0.isEmpty }.joined(separator: ": "),
            .priority: NSAccessibilityPriorityLevel.medium.rawValue,
        ])
        hide(after: 6)
    }

    /// Under the pointer, it stays; once the pointer leaves, it goes a little later.
    func hold(_ holding: Bool) {
        if holding { timer?.cancel() } else if current != nil { hide(after: 3) }
    }

    func dismiss() {
        timer?.cancel()
        current = nil
    }

    private func hide(after seconds: Double) {
        timer?.cancel()
        timer = Task {
            try? await Task.sleep(for: .seconds(seconds))
            if !Task.isCancelled { current = nil }
        }
    }

    /// The banner for a notification from the Hub.
    static func banner(for n: MailNotification, store: MailStore, open: (@MainActor () -> Void)?) -> Banner {
        let lines = n.body.split(separator: "\n", maxSplits: 1).map { $0.trimmingCharacters(in: .whitespaces) }
        let mail = n.kind == "mail"
        var mailbox: String?
        if store.mailboxes.count > 1, let id = n.mailboxId { mailbox = MailboxNames.short(store.mailboxes)[id] }
        let fallback = mail ? String(localized: "New mail") : String(localized: "Reminder")
        return Banner(
            sender: mail ? (n.from ?? Address(name: n.title, email: "")) : nil,
            title: n.title.isEmpty ? fallback : n.title,
            subject: lines.first ?? "",
            preview: lines.count > 1 ? lines[1] : "",
            mailbox: mailbox,
            symbol: n.kind == "snooze" ? "clock.fill" : "bell.fill",
            open: open)
    }
}

/// The banner in a mail window, only in the one in front.
struct MailBannerOverlay: View {
    @State private var banners = MailBanners.shared
    @State private var hovering = false
    @Environment(\.controlActiveState) private var active

    var body: some View {
        VStack {
            if let b = banners.current, active == .key {
                card(b)
                    .transition(.slide(from: .trailing))
                    .id(b.id)
            }
            Spacer()
        }
        .frame(maxWidth: .infinity, alignment: .trailing)
        .animation(Motion.animation(.spring(duration: 0.35, bounce: 0.12)), value: banners.current)
        .allowsHitTesting(banners.current != nil)
    }

    private func card(_ b: MailBanners.Banner) -> some View {
        Button {
            banners.dismiss()
            b.open?()
        } label: {
            HStack(alignment: .top, spacing: 10) {
                if let sender = b.sender {
                    AvatarView(address: sender, size: 34)
                } else {
                    Image(systemName: b.symbol)
                        .font(.system(size: 14, weight: .semibold))
                        .foregroundStyle(.tint)
                        .frame(width: 34, height: 34)
                        .background(.tint.opacity(0.15), in: Circle())
                }
                VStack(alignment: .leading, spacing: 1) {
                    HStack(alignment: .firstTextBaseline, spacing: 6) {
                        Text(b.title).font(.system(size: 13, weight: .semibold)).lineLimit(1)
                        Spacer(minLength: 4)
                        if let m = b.mailbox {
                            Text(m).font(.system(size: 11)).foregroundStyle(.secondary).lineLimit(1)
                        }
                    }
                    if !b.subject.isEmpty {
                        Text(b.subject).font(.system(size: 13)).lineLimit(1)
                    }
                    if !b.preview.isEmpty {
                        Text(b.preview).font(.system(size: 12)).foregroundStyle(.secondary).lineLimit(1)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 10)
            .contentShape(RoundedRectangle(cornerRadius: 16))
        }
        .buttonStyle(.plain)
        .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 16))
        .overlay(RoundedRectangle(cornerRadius: 16).strokeBorder(.separator.opacity(0.6), lineWidth: 0.5))
        .contrastEdge(cornerRadius: 16)
        .shadow(color: .black.opacity(0.16), radius: 14, y: 5)
        // The close button sits on the corner while the pointer is on the card, as on macOS's own.
        .overlay(alignment: .topLeading) {
            if hovering {
                Button { banners.dismiss() } label: {
                    Image(systemName: "xmark")
                        .font(.system(size: 8, weight: .bold))
                        .foregroundStyle(.secondary)
                        .frame(width: 18, height: 18)
                        .background(.regularMaterial, in: Circle())
                        .overlay(Circle().strokeBorder(.separator.opacity(0.6), lineWidth: 0.5))
                }
                .buttonStyle(.plain)
                .offset(x: -6, y: -6)
                .accessibilityLabel("Dismiss")
            }
        }
        .onHover { h in
            hovering = h
            banners.hold(h)
        }
        .frame(width: 340)
        .padding(.top, 10)
        .padding(.trailing, 12)
        .accessibilityElement(children: .combine)
        .accessibilityHint(b.open == nil ? "" : String(localized: "Opens the message"))
        .accessibilityAction(named: "Dismiss") { banners.dismiss() }
        .accessibilityIdentifier("mailBanner")
    }
}
