import PosternKit
import SwiftUI
import UIKit

/// The message text. UIKit's own view: continuing a bulleted list has to move the cursor in the
/// same keystroke, which `TextEditor` doesn't do reliably.
@MainActor
final class BodyEditor {
    fileprivate weak var view: UITextView?

    func toggleBullet() {
        guard let view else { return }
        let caret = String(view.text.utf16.prefix(view.selectedRange.location))?.count ?? view.text.count
        show(PlainBullets.toggle(view.text, at: caret))
        view.becomeFirstResponder()
    }

    /// New text with the caret at a character offset (a template's {cursor}).
    func place(_ text: String, caret: Int) {
        guard view != nil else { return }
        show((text, caret))
        view?.becomeFirstResponder()
    }

    fileprivate func show(_ edit: (text: String, caret: Int)) {
        guard let view else { return }
        view.text = edit.text
        view.selectedRange = NSRange(location: edit.text.prefix(edit.caret).utf16.count, length: 0)
        view.delegate?.textViewDidChange?(view)
    }
}

struct BodyInput: UIViewRepresentable {
    @Binding var text: String
    let editor: BodyEditor
    let wantsFocus: Bool
    let editing: (_ began: Bool) -> Void

    @MainActor final class Coordinator: NSObject, UITextViewDelegate {
        var parent: BodyInput
        init(_ parent: BodyInput) { self.parent = parent }

        func textViewDidChange(_ view: UITextView) {
            parent.text = view.text
            view.invalidateIntrinsicContentSize()
        }

        func textView(_ view: UITextView, shouldChangeTextIn range: NSRange, replacementText replacement: String) -> Bool {
            guard replacement == "\n", range.length == 0 else { return true }
            let next = (view.text as NSString).replacingCharacters(in: range, with: replacement)
            guard let edit = PlainBullets.afterReturn(previous: view.text, next: next) else { return true }
            parent.editor.show(edit)
            return false
        }

        func textViewDidBeginEditing(_ view: UITextView) { parent.editing(true) }
        func textViewDidEndEditing(_ view: UITextView) { parent.editing(false) }
    }

    func makeCoordinator() -> Coordinator { Coordinator(self) }

    func makeUIView(context: Context) -> UITextView {
        let view = UITextView()
        view.delegate = context.coordinator
        view.font = .preferredFont(forTextStyle: .body)
        view.adjustsFontForContentSizeCategory = true
        view.backgroundColor = .clear
        view.isScrollEnabled = false
        view.textContainerInset = UIEdgeInsets(top: 8, left: 0, bottom: 8, right: 0)
        view.textContainer.lineFragmentPadding = 0
        view.accessibilityLabel = String(localized: "Message")
        view.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
        editor.view = view
        return view
    }

    func updateUIView(_ view: UITextView, context: Context) {
        context.coordinator.parent = self
        editor.view = view
        if view.text != text, view.markedTextRange == nil { view.text = text }
        view.isUserInteractionEnabled = context.environment.isEnabled
        if wantsFocus, !view.isFirstResponder {
            let coordinator = context.coordinator
            Task { @MainActor in
                if coordinator.parent.wantsFocus { view.becomeFirstResponder() }
            }
        }
    }

    func sizeThatFits(_ proposal: ProposedViewSize, uiView: UITextView, context: Context) -> CGSize? {
        let width = proposal.width ?? 320
        let height = uiView.sizeThatFits(CGSize(width: width, height: .greatestFiniteMagnitude)).height
        return CGSize(width: width, height: max(height, 180))
    }
}
