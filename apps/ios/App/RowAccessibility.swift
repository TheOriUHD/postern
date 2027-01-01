import PosternKit
import SwiftUI

/// VoiceOver's actions rotor on a conversation row: what a swipe or the context menu does,
/// without either.
struct ThreadRowActions: ViewModifier {
    let model: MailModel
    let thread: ThreadSummary

    func body(content: Content) -> some View {
        let ids: Set<ID> = [thread.rowKey]
        content
            .accessibilityAction(named: model.canArchiveHere ? Text("Archive") : Text("Move to Inbox")) {
                model.canArchiveHere ? model.archive(ids) : model.moveToInbox(ids)
            }
            .accessibilityAction(named: Text("Trash")) { model.trash(ids) }
            .accessibilityAction(named: thread.isUnread ? Text("Mark as Read") : Text("Mark as Unread")) { model.toggleRead(ids) }
            .accessibilityAction(named: thread.flagged ? Text("Unstar") : Text("Star")) { model.toggleFlag(ids) }
            .accessibilityAction(named: Text("Snooze…")) { model.picker = .snooze(ids) }
            .accessibilityAction(named: Text("Move…")) { model.picker = .move(ids) }
            .accessibilityAction(named: thread.pinned ? Text("Unpin") : Text("Pin")) { model.togglePin(ids) }
    }
}
