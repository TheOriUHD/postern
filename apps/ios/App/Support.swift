import Observation
import PosternKit
import SwiftUI
import UIKit

// Small pieces shared by every screen. The look follows the other Postern apps: system
// backgrounds and type, the account's accent colour, tinted initials and soft chips.

enum DeviceName {
    @MainActor static var current: String { String(localized: "Postern on \(UIDevice.current.name)") }
}

extension Color {
    /// "#3b6cf6" (the colours the Hub stores for accents, mailboxes, tags and Spaces).
    init(hex: String) {
        var s = hex.trimmingCharacters(in: .whitespaces)
        if s.hasPrefix("#") { s.removeFirst() }
        let v = UInt32(s, radix: 16) ?? 0x3B6CF6
        self.init(.sRGB, red: Double((v >> 16) & 0xFF) / 255, green: Double((v >> 8) & 0xFF) / 255, blue: Double(v & 0xFF) / 255)
    }

    /// A colour that differs between light and dark.
    init(light: UIColor, dark: UIColor) {
        self.init(uiColor: UIColor { $0.userInterfaceStyle == .dark ? dark : light })
    }

    static let star = Color(light: UIColor(red: 0.96, green: 0.70, blue: 0, alpha: 1), dark: UIColor(red: 1, green: 0.84, blue: 0.04, alpha: 1))
}

enum MailDate {
    /// The account's clock: "system", "12h" or "24h".
    @MainActor static var timeFormat = "system"

    @MainActor static var locale: Locale {
        guard timeFormat != "system" else { return .autoupdatingCurrent }
        var parts = Locale.Components(locale: .autoupdatingCurrent)
        parts.hourCycle = timeFormat == "12h" ? .oneToTwelve : .zeroToTwentyThree
        return Locale(components: parts)
    }

    @MainActor static func time(_ date: Date) -> String {
        date.formatted(Date.FormatStyle(date: .omitted, time: .shortened).locale(locale))
    }

    /// List dates: time today, "Yesterday", weekday this week, "Dec 3" this year, else numeric.
    @MainActor static func short(_ date: Date, now: Date = .now) -> String {
        let cal = Calendar.current
        if cal.isDateInToday(date) { return time(date) }
        if cal.isDateInYesterday(date) { return String(localized: "Yesterday") }
        if let days = cal.dateComponents([.day], from: cal.startOfDay(for: date), to: cal.startOfDay(for: now)).day, days >= 0, days < 7 {
            return date.formatted(.dateTime.weekday(.wide))
        }
        if cal.component(.year, from: date) == cal.component(.year, from: now) {
            return date.formatted(.dateTime.month(.abbreviated).day())
        }
        return date.formatted(date: .numeric, time: .omitted)
    }

    @MainActor static func long(_ date: Date) -> String {
        date.formatted(.dateTime.weekday(.abbreviated).day().month(.abbreviated).hour().minute().locale(locale))
    }
}

/// Initials on a tint that is stable per address.
struct Avatar: View {
    let address: Address
    var size: CGFloat = 40
    /// The sender's BIMI logo: it wins over photos and site icons, with a check mark when verified.
    var brand: BrandLogo?
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let pictures = SenderPictures.shared
        let logo = brand.flatMap { pictures.brand($0.logo) }
        let photo = logo == nil ? pictures.photo(address.email) : nil
        let site = photo == nil && logo == nil ? pictures.site(address.email) : nil
        Group {
            if let logo {
                Image(uiImage: logo)
                    .resizable()
                    .scaledToFill()
                    .frame(width: size, height: size)
                    .background(.white)
            } else if let photo {
                Image(uiImage: photo).resizable().scaledToFill()
            } else if let icon = site.flatMap({ pictures.icons[$0] }) {
                Image(uiImage: icon)
                    .resizable()
                    .scaledToFit()
                    .padding(size * 0.2)
                    .frame(width: size, height: size)
                    .background(.white)
                    .overlay { Circle().strokeBorder(Color(uiColor: .separator), lineWidth: 0.5) }
            } else {
                initialsCircle
            }
        }
        .frame(width: size, height: size)
        .clipShape(Circle())
        .overlay(alignment: .bottomTrailing) {
            if logo != nil, brand?.verified == true {
                Image(systemName: "checkmark.seal.fill")
                    .font(.system(size: size * 0.34))
                    .symbolRenderingMode(.palette)
                    .foregroundStyle(.white, .blue)
                    .offset(x: size * 0.06, y: size * 0.06)
            }
        }
        .accessibilityHidden(true)
        .task(id: site) { if let site { await pictures.loadIcon(site) } }
        .task(id: brand?.logo) { if let logo = brand?.logo { await pictures.loadBrand(logo) } }
    }

    /// "Verified sender: example.com" when a verified brand logo stands for the sender.
    static func verifiedLabel(_ address: Address, brand: BrandLogo?) -> String? {
        guard brand?.verified == true, SenderPictures.shared.brand(brand!.logo) != nil else { return nil }
        let domain = address.email.split(separator: "@").last.map(String.init) ?? address.email
        return String(localized: "Verified sender: \(domain)")
    }

    private var initialsCircle: some View {
        let hue = Self.hue(address.email)
        return Text(Self.initials(address))
            .font(.system(size: size * 0.36, weight: .semibold))
            .foregroundStyle(Self.hsl(hue, scheme == .dark ? 0.70 : 0.55, scheme == .dark ? 0.86 : 0.32))
            .frame(width: size, height: size)
            .background(Self.hsl(hue, scheme == .dark ? 0.45 : 0.60, scheme == .dark ? 0.32 : 0.88))
    }

    static func initials(_ a: Address) -> String {
        let name = a.name?.trimmingCharacters(in: .whitespaces) ?? ""
        let words = (name.isEmpty ? a.email : name)
            .split(whereSeparator: { " ._-@".contains($0) })
            .filter { $0.first?.isLetter == true }
        guard let first = words.first else { return "?" }
        if words.count == 1 || name.isEmpty { return String(first.prefix(2)).uppercased() }
        return (String(first.prefix(1)) + String(words[words.count - 1].prefix(1))).uppercased()
    }

    static func hue(_ email: String) -> Double {
        var h: UInt32 = 2_166_136_261
        for b in email.lowercased().utf8 { h = (h ^ UInt32(b)) &* 16_777_619 }
        return Double(h % 360) / 360
    }

    static func hsl(_ h: Double, _ s: Double, _ l: Double) -> Color {
        let b = l + s * min(l, 1 - l)
        return Color(hue: h, saturation: b == 0 ? 0 : 2 * (1 - l / b), brightness: b)
    }
}

/// A soft, tinted label: tags, mailbox names, follow-up and snooze times.
struct Chip: View {
    let text: String
    var color: Color = .secondary
    var symbol: String?

    var body: some View {
        HStack(spacing: 4) {
            if let symbol { Image(systemName: symbol).imageScale(.small) }
            Text(text).lineLimit(1)
        }
        .font(.footnote.weight(.medium))
        .foregroundStyle(color.mix(with: .primary, by: 0.35))
        .padding(.horizontal, 10)
        .padding(.vertical, 4)
        .background(color.opacity(0.15), in: Capsule())
    }
}

/// The row of filter capsules above a list (split inbox, mailboxes, Spaces).
struct FilterChip: View {
    let title: String
    var color: Color?
    let selected: Bool
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Text(title)
                .font(.subheadline.weight(selected ? .semibold : .regular))
                .lineLimit(1)
                .foregroundStyle(selected ? AnyShapeStyle(.white) : AnyShapeStyle(color.map { $0.mix(with: .primary, by: 0.35) } ?? .primary))
                .padding(.horizontal, 14)
                .padding(.vertical, 8)
                .background(selected ? AnyShapeStyle(color ?? .accentColor) : AnyShapeStyle(color?.opacity(0.15) ?? Color(uiColor: .tertiarySystemFill)), in: Capsule())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(selected ? .isSelected : [])
    }
}

/// The bar at the bottom that says what just happened and offers to take it back.
@MainActor
@Observable
final class Toasts {
    struct Toast: Identifiable {
        let id = UUID()
        let text: String
        var action = String(localized: "Undo")
        let undo: (@MainActor () -> Void)?
    }

    private(set) var current: Toast?
    @ObservationIgnored private var timer: Task<Void, Never>?

    func show(_ text: String, action: String, seconds: Double = 5, _ run: @escaping @MainActor () -> Void) {
        show(text, undo: run, seconds: seconds)
        current?.action = action
    }

    func show(_ text: String, undo: (@MainActor () -> Void)? = nil, seconds: Double = 5) {
        timer?.cancel()
        current = Toast(text: text, undo: undo)
        AccessibilityNotification.Announcement(text).post()
        timer = Task {
            try? await Task.sleep(for: .seconds(seconds))
            if !Task.isCancelled { current = nil }
        }
    }

    func dismiss() {
        timer?.cancel()
        current = nil
    }
}

struct ToastOverlay: ViewModifier {
    @Environment(Toasts.self) private var toasts

    func body(content: Content) -> some View {
        content.overlay(alignment: .bottom) {
            if let t = toasts.current {
                HStack(spacing: 14) {
                    Text(t.text).font(.subheadline).lineLimit(2)
                    if let undo = t.undo {
                        Button(t.action) {
                            toasts.dismiss()
                            undo()
                        }
                        .font(.subheadline.weight(.semibold))
                    }
                }
                .padding(.horizontal, 18)
                .padding(.vertical, 12)
                .glassEffect(.regular, in: Capsule())
                .padding(.horizontal, 16)
                .padding(.bottom, 64)
                .transition(.slide(from: .bottom))
                .id(t.id)
            }
        }
        .animation(Motion.animation(.snappy(duration: 0.25)), value: toasts.current?.id)
    }
}

/// Lays its children out left to right, wrapping.
struct Flow: Layout {
    var spacing: CGFloat = 8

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
            // A folded-away field (1 pt) never starts a line of its own.
            if x > 0, size.width > 1, x + size.width > width {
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
