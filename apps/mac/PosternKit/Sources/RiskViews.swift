import SwiftUI

// The fake-mail marks and banner, the same on Mac, iPad and iPhone. Their words come from the
// app's string catalog.

public extension RiskLevel {
    /// Red for dangerous, orange for suspicious; the orange darker on light backgrounds, so
    /// small text stays readable.
    func color(_ scheme: ColorScheme) -> Color {
        switch self {
        case .dangerous: .red
        case .suspicious: scheme == .dark ? .orange : Color(red: 0.73, green: 0.35, blue: 0)
        }
    }
}

/// The mark in a list row: symbol and word, the symbol alone where the word doesn't fit.
/// Never colour alone: the two levels also differ in shape.
public struct RiskMark: View {
    let level: RiskLevel
    var showsWord: Bool
    @Environment(\.colorScheme) private var scheme
    @Environment(\.backgroundProminence) private var prominence

    public init(level: RiskLevel, showsWord: Bool = true) {
        self.level = level
        self.showsWord = showsWord
    }

    public var body: some View {
        Group {
            if showsWord {
                ViewThatFits(in: .horizontal) {
                    HStack(spacing: 3) {
                        Image(systemName: level.symbol)
                        Text(level.word).lineLimit(1).fixedSize()
                    }
                    Image(systemName: level.symbol)
                }
            } else {
                Image(systemName: level.symbol)
            }
        }
        .font(.caption.weight(.semibold))
        .foregroundStyle(prominence == .increased ? Color.white : level.color(scheme))
        .help(level.word)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(level.word)
    }
}

public enum AddressStyle {
    /// The address with the part that says who owns it bold and in full contrast, the rest muted.
    /// Without `senderDomain` (older Hubs) it is plain.
    public static func text(_ email: String, senderDomain: String?) -> AttributedString {
        guard let e = AddressEmphasis(email: email, senderDomain: senderDomain) else { return AttributedString(email) }
        var prefix = AttributedString(e.prefix)
        prefix.foregroundColor = .secondary
        var domain = AttributedString(e.domain)
        domain.foregroundColor = .primary
        domain.inlinePresentationIntent = .stronglyEmphasized
        return prefix + domain
    }
}

/// The warning above the body of a message with a risk.
public struct RiskBanner: View {
    let level: RiskLevel
    let email: String
    let senderDomain: String?
    let reasons: [String]
    /// nil where the message already is in Spam.
    let moveToSpam: (() -> Void)?
    let markSafe: () -> Void
    @Environment(\.colorScheme) private var scheme

    public init(level: RiskLevel, email: String, senderDomain: String?, reasons: [String],
                moveToSpam: (() -> Void)?, markSafe: @escaping () -> Void) {
        self.level = level
        self.email = email
        self.senderDomain = senderDomain
        self.reasons = reasons
        self.moveToSpam = moveToSpam
        self.markSafe = markSafe
    }

    public var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .firstTextBaseline, spacing: 7) {
                Image(systemName: level.symbol)
                    .foregroundStyle(level.color(scheme))
                    .accessibilityLabel(level.word)
                Text(level.bannerTitle).fontWeight(.semibold)
            }
            .font(.headline)
            .fixedSize(horizontal: false, vertical: true)
            VStack(alignment: .leading, spacing: 2) {
                Text("Really sent from:").font(.subheadline).foregroundStyle(.secondary)
                // Wraps rather than truncates: the end of the address is what matters.
                Text(AddressStyle.text(email, senderDomain: senderDomain))
                    .font(.body)
                    .textSelection(.enabled)
                    .fixedSize(horizontal: false, vertical: true)
                    .accessibilityIdentifier("risk.address")
            }
            if !reasons.isEmpty {
                VStack(alignment: .leading, spacing: 4) {
                    ForEach(Array(reasons.enumerated()), id: \.offset) { _, reason in
                        HStack(alignment: .firstTextBaseline, spacing: 6) {
                            Text(verbatim: "•").accessibilityHidden(true)
                            Text(reason).fixedSize(horizontal: false, vertical: true)
                        }
                    }
                }
                .font(.callout)
            }
            if level == .dangerous {
                Text("Pictures are not loaded, and links ask before they open.")
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            ViewThatFits(in: .horizontal) {
                HStack(spacing: 8) { buttons }
                VStack(alignment: .leading, spacing: 8) { buttons }
            }
            .padding(.top, 2)
        }
        .padding(12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(level.color(scheme).opacity(scheme == .dark ? 0.14 : 0.08), in: RoundedRectangle(cornerRadius: 10))
        .overlay(RoundedRectangle(cornerRadius: 10).strokeBorder(level.color(scheme).opacity(0.45)))
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("riskBanner")
    }

    @ViewBuilder
    private var buttons: some View {
        if let moveToSpam {
            if level == .dangerous {
                Button("Move to Spam", systemImage: "xmark.bin", action: moveToSpam)
                    .buttonStyle(.borderedProminent)
                    .tint(.red)
                    .accessibilityIdentifier("risk.spam")
            } else {
                Button("Move to Spam", systemImage: "xmark.bin", action: moveToSpam)
                    .buttonStyle(.bordered)
                    .accessibilityIdentifier("risk.spam")
            }
        }
        Button("This is safe", systemImage: "checkmark", action: markSafe)
            .buttonStyle(.bordered)
            .accessibilityIdentifier("risk.safe")
    }
}
