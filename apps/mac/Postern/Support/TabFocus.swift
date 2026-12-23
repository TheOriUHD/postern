import AppKit
import Observation
import SwiftUI

/// Whether the user is moving through the window with Tab. Only then do focused things light up
/// (the blue boxes, the blue sidebar row): a click, a letter or an arrow key never starts it.
@MainActor
@Observable
final class TabFocus {
    static let shared = TabFocus()
    private(set) var active = false
    @ObservationIgnored private var monitor: Any?

    private func start() {
        guard monitor == nil else { return }
        monitor = NSEvent.addLocalMonitorForEvents(matching: [.keyDown, .leftMouseDown, .rightMouseDown]) { event in
            MainActor.assumeIsolated { TabFocus.shared.note(event) }
            return event
        }
    }

    private func note(_ event: NSEvent) {
        var on = active
        if event.type == .keyDown {
            // ⌃Tab and ⌘ keys are commands. Arrows, Return and Space work on what Tab reached.
            let command = !event.modifierFlags.isDisjoint(with: [.command, .control, .option])
            switch event.keyCode {
            case 48: if !command { on = true }
            case 36, 49, 76, 123, 124, 125, 126: break
            default: on = false
            }
        } else {
            on = false
        }
        if on != active { active = on }
        guard !on, let window = event.window, window.attachedSheet == nil else { return }
        // Once the click or key has done its work (after any drag it started).
        RunLoop.main.perform(inModes: [.default]) {
            MainActor.assumeIsolated { TabFocus.shared.settle(window) }
        }
    }

    /// Windows whose sidebar hands the keyboard back to the mail list.
    @ObservationIgnored private let mailWindows = NSHashTable<NSWindow>.weakObjects()

    func watch(_ window: NSWindow) {
        start()
        mailWindows.add(window)
    }

    /// The sidebar took the keyboard without Tab: the mail list gets it, so its keys keep working
    /// and the sidebar shows no blue row.
    private func settle(_ window: NSWindow) {
        guard !active, mailWindows.contains(window), let table = window.firstResponder as? NSTableView, table.effectiveStyle == .sourceList else { return }
        window.makeFirstResponder(window.contentView.flatMap(Self.mailList))
    }

    /// The first list in the window that is not the sidebar.
    private static func mailList(in view: NSView) -> NSTableView? {
        if view.isHidden { return nil }
        if let t = view as? NSTableView { return t.effectiveStyle == .sourceList ? nil : t }
        for v in view.subviews { if let t = mailList(in: v) { return t } }
        return nil
    }
}

extension View {
    /// No focus boxes in this window unless the user got there with Tab.
    func focusOnlyByTab() -> some View { modifier(FocusOnlyByTab()) }
}

private struct FocusOnlyByTab: ViewModifier {
    func body(content: Content) -> some View { content.focusEffectDisabled(!TabFocus.shared.active) }
}
