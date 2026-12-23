import AppKit
import SwiftUI

// The small icon bars over a row in the list and on an open message: every button lights up
// under the pointer and says what it does.

/// A button of an icon bar: a soft highlight under the pointer, a stronger one while pressed.
struct IconBarButtonStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label.modifier(IconBarHighlight(pressed: configuration.isPressed))
    }
}

/// The highlight on its own, for a Menu in the bar (menus take no button style).
struct IconBarHighlight: ViewModifier {
    var pressed = false
    @State private var over = false

    func body(content: Content) -> some View {
        content
            .foregroundStyle(over ? Color.primary : Color.secondary)
            .background(
                RoundedRectangle(cornerRadius: 5, style: .continuous)
                    .fill(Color.primary.opacity(pressed ? 0.2 : over ? 0.12 : 0))
            )
            .animation(.easeOut(duration: 0.12), value: over)
            .onHover { over = $0 }
    }
}

extension View {
    /// The button's name in a small label right under it, soon after the pointer arrives. The
    /// system's own help tags take over a second and don't show at all over a list row.
    func quickTip(_ text: LocalizedStringResource) -> some View { modifier(QuickTip(text: String(localized: text))) }
}

private struct QuickTip: ViewModifier {
    let text: String
    @State private var anchor = TipAnchor()

    func body(content: Content) -> some View {
        content
            .background(TipAnchorView(anchor: anchor))
            .onHover { inside in
                if inside { TipPanel.shared.show(text, at: anchor) } else { TipPanel.shared.hide(anchor) }
            }
            .simultaneousGesture(TapGesture().onEnded { TipPanel.shared.hide(anchor) })
            .onDisappear { TipPanel.shared.hide(anchor) }
    }
}

@MainActor
final class TipAnchor {
    weak var view: NSView?
    nonisolated init() {}
}

private struct TipAnchorView: NSViewRepresentable {
    let anchor: TipAnchor

    func makeNSView(context: Context) -> NSView {
        let v = NSView()
        anchor.view = v
        return v
    }

    func updateNSView(_ view: NSView, context: Context) { anchor.view = view }
}

/// One label for the whole app, in a panel of its own: nothing around the button can clip it,
/// and it never takes a click or the focus.
@MainActor
private final class TipPanel {
    static let shared = TipPanel()
    private var panel: NSPanel?
    private weak var owner: TipAnchor?
    private var pending: Task<Void, Never>?
    private var hiddenAt = Date.distantPast

    func show(_ text: String, at anchor: TipAnchor) {
        pending?.cancel()
        owner = anchor
        // Moving along the bar, the next name comes at once.
        let wait: Duration = panel?.isVisible == true || Date().timeIntervalSince(hiddenAt) < 0.3 ? .zero : .milliseconds(350)
        pending = Task {
            try? await Task.sleep(for: wait)
            guard !Task.isCancelled, owner === anchor, let view = anchor.view, let window = view.window, window.isVisible else { return }
            place(text, under: window.convertToScreen(view.convert(view.bounds, to: nil)), in: window)
        }
    }

    func hide(_ anchor: TipAnchor) {
        guard owner === anchor else { return }
        pending?.cancel()
        owner = nil
        if panel?.isVisible == true { hiddenAt = Date() }
        panel?.orderOut(nil)
    }

    private func place(_ text: String, under rect: NSRect, in window: NSWindow) {
        let host = NSHostingView(rootView: TipLabel(text: text))
        let size = host.fittingSize
        let p = panel ?? {
            let p = NSPanel(contentRect: .zero, styleMask: [.borderless, .nonactivatingPanel], backing: .buffered, defer: true)
            p.isOpaque = false
            p.backgroundColor = .clear
            p.hasShadow = true
            p.level = .popUpMenu
            p.ignoresMouseEvents = true
            p.hidesOnDeactivate = true
            p.animationBehavior = .none
            p.setAccessibilityElement(false)
            panel = p
            return p
        }()
        p.appearance = window.effectiveAppearance
        p.contentView = host
        let screen = window.screen?.visibleFrame ?? rect
        let x = min(max(rect.midX - size.width / 2, screen.minX + 4), screen.maxX - size.width - 4)
        var y = rect.minY - size.height - 5
        if y < screen.minY { y = rect.maxY + 5 }
        p.setFrame(NSRect(x: x, y: y, width: size.width, height: size.height), display: true)
        p.orderFront(nil)
    }
}

private struct TipLabel: View {
    let text: String

    var body: some View {
        Text(text)
            .font(.system(size: 11, weight: .medium))
            .padding(.horizontal, 7)
            .padding(.vertical, 3)
            .background(Color(nsColor: .windowBackgroundColor), in: RoundedRectangle(cornerRadius: 5, style: .continuous))
            .overlay(RoundedRectangle(cornerRadius: 5, style: .continuous).strokeBorder(Color.primary.opacity(0.15), lineWidth: 0.5))
            .fixedSize()
    }
}
