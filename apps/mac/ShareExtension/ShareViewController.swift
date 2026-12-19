import AppKit
import PosternShared

/// "Postern" in the Share menu: text, links, pictures and files open a new message in Postern.
/// The extension can't reach the Hub itself: it keeps what was shared in the App Group and asks
/// Postern to open it (postern://compose?share=…).
final class ShareViewController: NSViewController {
    private let label = NSTextField(labelWithString: String(localized: "Adding to Postern…"))

    override func loadView() {
        let spinner = NSProgressIndicator()
        spinner.style = .spinning
        spinner.controlSize = .small
        spinner.startAnimation(nil)
        let stack = NSStackView(views: [spinner, label])
        stack.orientation = .horizontal
        stack.spacing = 8
        stack.edgeInsets = NSEdgeInsets(top: 20, left: 24, bottom: 20, right: 24)
        view = stack
    }

    override func viewDidLoad() {
        super.viewDidLoad()
        let items = (extensionContext?.inputItems as? [NSExtensionItem]) ?? []
        Task { @MainActor in
            let shared = await SharedItems.load(items)
            guard !shared.text.isEmpty || !shared.files.isEmpty, let share = shared.save() else {
                label.stringValue = String(localized: "Postern couldn’t keep this. Open Postern once and try again.")
                try? await Task.sleep(for: .seconds(2))
                extensionContext?.cancelRequest(withError: CocoaError(.userCancelled))
                return
            }
            NSWorkspace.shared.open(PosternLink.share(id: share.id).url)
            extensionContext?.completeRequest(returningItems: nil)
        }
    }
}
