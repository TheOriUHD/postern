import AppKit
import SwiftUI

/// System Settings ▸ Accessibility ▸ Display: Reduce Motion turns slides and springs into
/// cross-fades (or nothing, for movement alone); Increase Contrast gives faint cards and chips
/// a visible edge and faint text more weight.
@MainActor
enum Motion {
    static var reduced: Bool { NSWorkspace.shared.accessibilityDisplayShouldReduceMotion }

    /// For changes shown by a transition: the animation, or a short fade with Reduce Motion.
    static func animation(_ a: Animation) -> Animation { reduced ? .easeInOut(duration: 0.15) : a }

    /// For movement alone (rows sliding, scrolling, folding open): none with Reduce Motion.
    static func movement(_ a: Animation) -> Animation? { reduced ? nil : a }

    /// `withAnimation`, without the movement when Reduce Motion is on.
    static func animate<R>(_ a: Animation = .default, _ body: () throws -> R) rethrows -> R {
        reduced ? try body() : try withAnimation(a, body)
    }
}

extension AnyTransition {
    /// Slides in from `edge` while fading; only fades with Reduce Motion.
    @MainActor static func slide(from edge: Edge) -> AnyTransition {
        Motion.reduced ? .opacity : .move(edge: edge).combined(with: .opacity)
    }
}

/// With Increase Contrast, an outline for a card or chip drawn only as a faint fill.
private struct ContrastEdge<S: InsettableShape>: ViewModifier {
    let shape: S
    @Environment(\.colorSchemeContrast) private var contrast

    func body(content: Content) -> some View {
        content.overlay {
            if contrast == .increased { shape.strokeBorder(Color.primary.opacity(0.55), lineWidth: 1) }
        }
    }
}

/// Tertiary text, or secondary with Increase Contrast.
private struct FaintText: ViewModifier {
    @Environment(\.colorSchemeContrast) private var contrast

    func body(content: Content) -> some View {
        if contrast == .increased { content.foregroundStyle(.secondary) } else { content.foregroundStyle(.tertiary) }
    }
}

extension View {
    func contrastEdge<S: InsettableShape>(_ shape: S) -> some View { modifier(ContrastEdge(shape: shape)) }
    func contrastEdge(cornerRadius: CGFloat) -> some View { modifier(ContrastEdge(shape: RoundedRectangle(cornerRadius: cornerRadius))) }
    func faintText() -> some View { modifier(FaintText()) }
}
