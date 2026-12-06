import PosternKit
import SwiftUI

/// Menu bar commands for the focused mail window. Only actions that work are listed.
struct MailCommands: Commands {
    @FocusedValue(\.windowModel) private var model

    var body: some Commands {
        CommandGroup(after: .textEditing) {
            Divider()
            Button("Search Mail") { model?.searchFocused = true }
                .keyboardShortcut("f", modifiers: [.option, .command])
                .disabled(model == nil)
        }

        CommandMenu("Mailbox") {
            ForEach(Array(Self.shortcuts.enumerated()), id: \.offset) { i, id in
                if let v = SmartView.named(id) {
                    Button("Go to \(v.title)") { model?.go(to: .view(id)) }
                        .keyboardShortcut(KeyEquivalent(Character(String(i + 1))), modifiers: .command)
                        .disabled(model == nil)
                }
            }
        }

        CommandMenu("Message") {
            Button("Archive") { model?.archive() }
                .keyboardShortcut("a", modifiers: [.control, .command])
                .disabled(!(model?.canArchive ?? false))
            Button("Move to Trash") { model?.trash() }
                .keyboardShortcut(.delete, modifiers: .command)
                .disabled(!(model?.canTrash ?? false))
            Divider()
            Button(model?.selectionHasUnread ?? true ? "Mark as Read" : "Mark as Unread") { model?.toggleRead() }
                .keyboardShortcut("u", modifiers: [.shift, .command])
                .disabled(!(model?.hasSelection ?? false))
            Button(model?.selectionAllFlagged ?? false ? "Unflag" : "Flag") { model?.toggleFlag() }
                .keyboardShortcut("l", modifiers: [.shift, .command])
                .disabled(!(model?.hasSelection ?? false))
        }
    }

    /// ⌘1 … ⌘6.
    static let shortcuts = ["inbox", "starred", "snoozed", "sent", "archive", "all"]
}
