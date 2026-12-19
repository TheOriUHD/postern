import PosternShared
import SwiftUI
import UIKit

/// "Postern" in the share sheet: text, links, pictures and files become a new message. The
/// extension can't reach the Hub itself, so it keeps them in the App Group and Postern opens
/// the new message with them the next time it comes to the front.
final class ShareViewController: UIViewController {
    override func viewDidLoad() {
        super.viewDidLoad()
        let items = (extensionContext?.inputItems as? [NSExtensionItem]) ?? []
        let host = UIHostingController(rootView: ShareView(items: items) { [weak self] in
            self?.extensionContext?.completeRequest(returningItems: nil)
        } cancel: { [weak self] in
            self?.extensionContext?.cancelRequest(withError: CocoaError(.userCancelled))
        })
        addChild(host)
        host.view.frame = view.bounds
        host.view.autoresizingMask = [.flexibleWidth, .flexibleHeight]
        view.addSubview(host.view)
        host.didMove(toParent: self)
    }
}

private struct ShareView: View {
    let items: [NSExtensionItem]
    let done: () -> Void
    let cancel: () -> Void

    @State private var loaded: SharedItems?
    @State private var subject = ""
    @State private var saved = false
    @State private var failed = false

    var body: some View {
        NavigationStack {
            Form {
                if let loaded {
                    if saved {
                        Section {
                            Label("Ready in Postern", systemImage: "checkmark.circle.fill")
                                .font(.headline)
                                .foregroundStyle(.green)
                            Text("Open Postern: the new message is waiting there with what you shared.")
                        }
                    } else {
                        Section("Subject") {
                            TextField("Subject", text: $subject)
                        }
                        if !loaded.text.isEmpty {
                            Section("Text") {
                                Text(loaded.text.joined(separator: "\n\n")).lineLimit(6).foregroundStyle(.secondary)
                            }
                        }
                        if !loaded.files.isEmpty {
                            Section("Attachments") {
                                ForEach(Array(loaded.files.enumerated()), id: \.offset) { _, f in
                                    LabeledContent(f.name, value: Int64(f.data.count).formatted(.byteCount(style: .file)))
                                }
                            }
                        }
                        if failed {
                            Text("Postern couldn’t keep this. Open Postern once and try again.").foregroundStyle(.red)
                        }
                    }
                } else {
                    ProgressView().frame(maxWidth: .infinity)
                }
            }
            .navigationTitle("New Message")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                if saved {
                    ToolbarItem(placement: .confirmationAction) { Button("Done", action: done) }
                } else {
                    ToolbarItem(placement: .cancellationAction) { Button("Cancel", action: cancel) }
                    ToolbarItem(placement: .confirmationAction) {
                        Button("Add to Postern") { save() }
                            .disabled(loaded == nil || (loaded?.text.isEmpty == true && loaded?.files.isEmpty == true))
                    }
                }
            }
        }
        .task {
            let l = await SharedItems.load(items)
            subject = l.subject
            loaded = l
        }
    }

    private func save() {
        guard var l = loaded else { return }
        l.subject = subject
        if l.save() != nil {
            saved = true
        } else {
            failed = true
        }
    }
}
