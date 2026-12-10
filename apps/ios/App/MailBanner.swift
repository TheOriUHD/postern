import PosternKit
import SwiftUI

/// New mail while the app is open: a card at the top, like the system's own banners, with
/// who wrote, the subject and the first line. Tap it to read the mail, swipe it up to put it
/// away. It never sits where the status notes ("Sent", "Archived · Undo") appear, and it has
/// nothing to undo.
@MainActor
@Observable
final class MailBanners {
    struct Banner: Identifiable, Equatable {
        let id = UUID()
        let sender: Address?
        /// The sender's name, or the reminder's own title.
        let title: String
        let subject: String
        let preview: String
        /// Which mailbox, when there are several.
        let mailbox: String?
        let symbol: String?
        let open: (@MainActor () -> Void)?

        static func == (a: Banner, b: Banner) -> Bool { a.id == b.id }
    }

    private(set) var current: Banner?
    @ObservationIgnored private var timer: Task<Void, Never>?

    func show(_ banner: Banner) {
        current = banner
        AccessibilityNotification.Announcement([banner.title, banner.subject].filter { !$0.isEmpty }.joined(separator: ": ")).post()
        hide(after: 6)
    }

    /// Held under a finger, it stays; let go, it leaves a little later.
    func hold(_ holding: Bool) {
        if holding { timer?.cancel() } else { hide(after: 3) }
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
}

struct MailBannerOverlay: ViewModifier {
    let banners: MailBanners
    @State private var drag: CGFloat = 0

    func body(content: Content) -> some View {
        content.overlay(alignment: .top) {
            if let b = banners.current {
                card(b)
                    .offset(y: min(drag, 0) + max(drag, 0) / 6)
                    .gesture(
                        DragGesture(minimumDistance: 4)
                            .onChanged { v in
                                if drag == 0 { banners.hold(true) }
                                drag = v.translation.height
                            }
                            .onEnded { v in
                                if v.translation.height < -24 || v.predictedEndTranslation.height < -60 {
                                    banners.dismiss()
                                } else {
                                    banners.hold(false)
                                }
                                withAnimation(.snappy) { drag = 0 }
                            }
                    )
                    .transition(.move(edge: .top).combined(with: .opacity))
                    .id(b.id)
            }
        }
        .animation(.snappy(duration: 0.3), value: banners.current)
    }

    private func card(_ b: MailBanners.Banner) -> some View {
        Button {
            banners.dismiss()
            b.open?()
        } label: {
            HStack(alignment: .top, spacing: 12) {
                if let sender = b.sender {
                    Avatar(address: sender, size: 38)
                } else {
                    Image(systemName: b.symbol ?? "envelope.fill")
                        .font(.body.weight(.semibold))
                        .foregroundStyle(.tint)
                        .frame(width: 38, height: 38)
                        .background(.tint.opacity(0.15), in: Circle())
                }
                VStack(alignment: .leading, spacing: 2) {
                    HStack(alignment: .firstTextBaseline, spacing: 6) {
                        Text(b.title).font(.subheadline.weight(.semibold)).lineLimit(1)
                        Spacer(minLength: 4)
                        if let m = b.mailbox {
                            Text(m).font(.caption).foregroundStyle(.secondary).lineLimit(1)
                        }
                    }
                    if !b.subject.isEmpty {
                        Text(b.subject).font(.subheadline).lineLimit(1)
                    }
                    if !b.preview.isEmpty {
                        Text(b.preview).font(.footnote).foregroundStyle(.secondary).lineLimit(1)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 12)
            .contentShape(RoundedRectangle(cornerRadius: 26))
        }
        .buttonStyle(.plain)
        // Dense like the system's banners: the bar's own buttons must not show through it.
        .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 26))
        .overlay(RoundedRectangle(cornerRadius: 26).strokeBorder(.separator.opacity(0.5), lineWidth: 0.5))
        .shadow(color: .black.opacity(0.12), radius: 16, y: 6)
        .frame(maxWidth: 500)
        .padding(.horizontal, 10)
        // Level with the top of the bar's buttons, so none of them peeks out above it.
        .padding(.top, -6)
        .accessibilityElement(children: .combine)
        .accessibilityHint(b.open == nil ? "" : "Opens the message")
        .accessibilityAction(named: "Dismiss") { banners.dismiss() }
    }
}
