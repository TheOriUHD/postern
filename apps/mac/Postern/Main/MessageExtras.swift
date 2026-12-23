import AppKit
import PosternKit
import SwiftUI

/// "{sender} asked for a read receipt." with Send Receipt / Don't Send. Never answered by itself;
/// gone once answered.
struct ReadReceiptBanner: View {
    let message: Message
    let api: APIClient
    @State private var answered = false
    @State private var busy = false

    var body: some View {
        if !answered {
            HStack(spacing: 8) {
                Image(systemName: "checkmark.seal").foregroundStyle(.secondary)
                Text("\(message.from.displayName) asked for a read receipt.")
                    .font(.callout)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                Spacer(minLength: 8)
                Button("Don't Send") { answer(false) }
                    .accessibilityIdentifier("readReceipt.decline")
                Button("Send Receipt") { answer(true) }
                    .accessibilityIdentifier("readReceipt.send")
            }
            .controlSize(.small)
            .disabled(busy)
            .padding(.horizontal, 10)
            .padding(.vertical, 7)
            .background(Color.primary.opacity(0.04), in: RoundedRectangle(cornerRadius: 8))
            .accessibilityElement(children: .contain)
            .accessibilityIdentifier("readReceiptBanner")
        }
    }

    private func answer(_ send: Bool) {
        busy = true
        Task {
            defer { busy = false }
            do {
                _ = try await api.answerReadReceipt(messageId: message.id, send: send)
                withAnimation(.snappy(duration: 0.2)) { answered = true }
                if send { ToastCenter.shared.show(String(localized: "Read receipt sent")) }
            } catch {
                ToastCenter.shared.show(String(localized: "Couldn't answer the read receipt: \(error.localizedDescription)"))
            }
        }
    }
}

/// The reactions on a message ("👍 2"): who reacted in the tooltip; a click adds yours.
struct ReactionChips: View {
    let message: Message
    let model: WindowModel

    var body: some View {
        FlowLayout(spacing: 6) {
            ForEach(message.reactions, id: \.emoji) { r in
                let canAdd = !r.mine && model.canReact(to: message)
                Button {
                    if canAdd { model.react(r.emoji, to: message) }
                } label: {
                    HStack(spacing: 4) {
                        Text(r.emoji)
                        if r.count > 1 { Text(r.count.formatted()).monospacedDigit() }
                    }
                    .font(.callout)
                    .padding(.horizontal, 8)
                    .padding(.vertical, 2)
                    .background((r.mine ? Color.accentColor.opacity(0.16) : Color.primary.opacity(0.06)), in: Capsule())
                    .overlay(Capsule().strokeBorder(r.mine ? Color.accentColor.opacity(0.5) : .clear))
                }
                .buttonStyle(.plain)
                .help(r.whoText)
                .accessibilityLabel(Text("\(r.emoji), \(r.whoText)"))
                .accessibilityHint(canAdd ? Text("Adds your reaction") : Text(""))
            }
        }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("reactions")
    }
}

/// The smiley in the message's hover bar: 👍 ❤️ 😂 😮 😢 🎉.
struct ReactButton: View {
    let message: Message
    let model: WindowModel
    @Binding var shown: Bool

    var body: some View {
        Button { shown = true } label: {
            Image(systemName: "face.smiling").frame(width: 26, height: 22).contentShape(Rectangle())
        }
        .buttonStyle(IconBarButtonStyle())
        .quickTip("React")
        .accessibilityLabel("React")
        .accessibilityIdentifier("message.hover.react")
        .popover(isPresented: $shown, arrowEdge: .bottom) {
            HStack(spacing: 2) {
                ForEach(MessageReaction.palette, id: \.self) { e in
                    Button {
                        shown = false
                        model.react(e, to: message)
                    } label: {
                        Text(e).font(.system(size: 20)).frame(width: 34, height: 32)
                    }
                    .buttonStyle(ReactionPaletteStyle())
                    .accessibilityLabel(Text(e))
                }
            }
            .padding(6)
        }
    }
}

private struct ReactionPaletteStyle: ButtonStyle {
    @State private var hover = false

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .background(RoundedRectangle(cornerRadius: 7).fill(configuration.isPressed ? Color.accentColor.opacity(0.25) : hover ? Color.primary.opacity(0.08) : .clear))
            .scaleEffect(configuration.isPressed ? 0.92 : 1)
            .onHover { hover = $0 }
    }
}
