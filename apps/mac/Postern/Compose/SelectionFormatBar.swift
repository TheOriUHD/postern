import AppKit
import PosternKit
import SwiftUI

/// The small bar floating over a text selection: Bold, Italic, Underline, Strikethrough, Quote
/// and Link. A borderless panel that never takes the keyboard, so the selection stays.
@MainActor
final class SelectionFormatBar {
    private weak var editor: RichTextController?
    private var panel: NSPanel?
    private var observers: [NSObjectProtocol] = []

    init(editor: RichTextController) {
        self.editor = editor
    }

    func update(_ textView: NSTextView) {
        let range = textView.selectedRange()
        guard let editor, range.length > 0, let window = textView.window, window.firstResponder === textView,
              // A picture or table alone has its own controls.
              !(range.length == 1 && (textView.string as NSString).character(at: range.location) == 0xFFFC) else { return hide() }
        // The first line of the selection, on screen.
        let line = textView.firstRect(forCharacterRange: range, actualRange: nil)
        let visible = window.convertToScreen(textView.convert(textView.visibleRect, to: nil))
        guard line.height > 0, visible.intersects(line.insetBy(dx: -1, dy: -1)) else { return hide() }
        let panel = self.panel ?? makePanel(editor)
        let size = panel.contentView?.fittingSize ?? NSSize(width: 200, height: 34)
        var origin = NSPoint(x: line.midX - size.width / 2, y: line.maxY + 4)
        // Stay inside the text area: never past the window's edges, and below the line when
        // there's no room above it (so the bar doesn't cover the format bar).
        origin.x = max(visible.minX + 4, min(origin.x, visible.maxX - size.width - 4))
        if origin.y + size.height > visible.maxY { origin.y = line.minY - size.height - 4 }
        if let screen = window.screen?.visibleFrame {
            origin.x = min(max(origin.x, screen.minX + 4), screen.maxX - size.width - 4)
        }
        panel.setFrame(NSRect(origin: origin, size: size), display: true)
        if panel.parent !== window {
            window.addChildWindow(panel, ordered: .above)
            observe(textView, window)
        }
    }

    func hide() {
        observers.forEach(NotificationCenter.default.removeObserver)
        observers = []
        guard let panel else { return }
        panel.parent?.removeChildWindow(panel)
        panel.orderOut(nil)
    }

    /// Scrolling, resizing or leaving the window dismisses the bar.
    private func observe(_ textView: NSTextView, _ window: NSWindow) {
        let center = NotificationCenter.default
        let hide: @Sendable (Notification) -> Void = { [weak self] _ in MainActor.assumeIsolated { self?.hide() } }
        var view: NSView? = textView
        while let v = view {
            if let clip = v as? NSClipView {
                clip.postsBoundsChangedNotifications = true
                observers.append(center.addObserver(forName: NSView.boundsDidChangeNotification, object: clip, queue: .main, using: hide))
            }
            view = v.superview
        }
        for name in [NSWindow.didResizeNotification, NSWindow.didResignKeyNotification, NSWindow.willCloseNotification] {
            observers.append(center.addObserver(forName: name, object: window, queue: .main, using: hide))
        }
    }

    private func makePanel(_ editor: RichTextController) -> NSPanel {
        let panel = BarPanel(contentRect: .zero, styleMask: [.borderless, .nonactivatingPanel], backing: .buffered, defer: true)
        panel.isOpaque = false
        panel.backgroundColor = .clear
        panel.hasShadow = true
        panel.isReleasedWhenClosed = false
        panel.contentView = FirstClickHostingView(rootView: SelectionBarView(editor: editor))
        self.panel = panel
        return panel
    }

    private final class BarPanel: NSPanel {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
    }

    private final class FirstClickHostingView<Content: View>: NSHostingView<Content> {
        override func acceptsFirstMouse(for event: NSEvent?) -> Bool { true }
    }
}

private struct SelectionBarView: View {
    let editor: RichTextController

    var body: some View {
        let row = HStack(spacing: 2) {
            button("bold", "Bold (⌘B)", "selection.bold", on: editor.isBold) { editor.toggleBold() }
            button("italic", "Italic (⌘I)", "selection.italic", on: editor.isItalic) { editor.toggleItalic() }
            button("underline", "Underline (⌘U)", "selection.underline", on: editor.isUnderline) { editor.toggleUnderline() }
            button("strikethrough", "Strikethrough (⇧⌘X)", "selection.strike", on: editor.isStrike) { editor.toggleStrike() }
            button("text.quote", "Quote (⌘\u{2019})", "selection.quote", on: editor.quoteLevel > 0) {
                editor.toggleQuote()
                editor.updateSelectionBar()
            }
            button("link", "Add Link (⌘K)", "selection.link", on: editor.selectedLink != nil) {
                editor.hideSelectionBar()
                editor.onLink?()
            }
        }
        .padding(4)
        Group {
            if #available(macOS 26, *) {
                row.glassEffect(.regular, in: .capsule)
            } else {
                row.background(.regularMaterial, in: Capsule())
            }
        }
        .fixedSize()
    }

    private func button(_ symbol: String, _ help: LocalizedStringKey, _ id: String, on: Bool, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Image(systemName: symbol)
                .frame(width: 28, height: 24)
                .foregroundStyle(on ? Color.white : Color.primary)
                .background(on ? Color.accentColor : Color.clear, in: Capsule())
                .contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .help(help)
        .accessibilityLabel(Text(help))
        .accessibilityAddTraits(on ? .isSelected : [])
        .accessibilityIdentifier(id)
    }
}
