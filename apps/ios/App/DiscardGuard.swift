import SwiftUI
import UIKit

extension EnvironmentValues {
    /// Closes the Settings sheet from a page pushed inside it.
    @Entry var closeSheet: DismissAction?
}

extension View {
    /// A page with edits not saved yet, in a sheet: swiping the sheet down asks before they are
    /// thrown away. `discard` closes the sheet.
    func asksBeforeDiscarding(_ dirty: Bool, discard: @escaping () -> Void) -> some View {
        modifier(DiscardGuard(dirty: dirty, discard: discard))
    }
}

private struct DiscardGuard: ViewModifier {
    let dirty: Bool
    let discard: () -> Void
    @State private var asking = false

    func body(content: Content) -> some View {
        content
            .background(SheetSwipe(dirty: dirty) { asking = true })
            .alert("Discard your changes?", isPresented: $asking) {
                Button("Discard Changes", role: .destructive, action: discard)
                Button("Keep Editing", role: .cancel) {}
            }
    }
}

/// SwiftUI can block a sheet's swipe but not say that it was tried: this stands in front of the
/// sheet's own delegate while there is something to lose.
private struct SheetSwipe: UIViewControllerRepresentable {
    let dirty: Bool
    let tried: () -> Void

    func makeUIViewController(context: Context) -> Probe { Probe() }

    func updateUIViewController(_ probe: Probe, context: Context) {
        probe.dirty = dirty
        probe.tried = tried
        probe.apply()
    }

    static func dismantleUIViewController(_ probe: Probe, coordinator: ()) {
        probe.dirty = false
        probe.apply()
    }

    final class Probe: UIViewController, UIAdaptivePresentationControllerDelegate {
        var dirty = false
        var tried: () -> Void = {}
        private weak var sheet: UIPresentationController?
        private weak var original: (any UIAdaptivePresentationControllerDelegate)?

        override func viewDidAppear(_ animated: Bool) {
            super.viewDidAppear(animated)
            apply()
        }

        func apply() {
            guard dirty else {
                if let sheet, sheet.delegate === self { sheet.delegate = original }
                return
            }
            var top: UIViewController = self
            while let parent = top.parent { top = parent }
            guard top.presentingViewController != nil, let pc = top.presentationController else { return }
            sheet = pc
            if pc.delegate !== self {
                original = pc.delegate
                pc.delegate = self
            }
        }

        // Everything else stays with SwiftUI's own delegate.
        override func responds(to selector: Selector!) -> Bool {
            super.responds(to: selector) || (original?.responds(to: selector) ?? false)
        }

        override func forwardingTarget(for selector: Selector!) -> Any? { original }

        func presentationControllerShouldDismiss(_ presentationController: UIPresentationController) -> Bool { false }

        func presentationControllerDidAttemptToDismiss(_ presentationController: UIPresentationController) { tried() }
    }
}
