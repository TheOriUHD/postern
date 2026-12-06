import Foundation
import Observation

/// One open conversation: its messages and the text of the ones the user reads.
@MainActor @Observable
final class ConversationModel {
    /// The conversation on screen (read-on-open checks it is still open after its delay).
    static var openThreadId: ID?

    let threadId: ID
    private(set) var thread: ThreadSummary?
    /// Oldest first, drafts left out.
    private(set) var messages: [Message] = []
    private(set) var bodies: [ID: PlainBody] = [:]
    private(set) var loadingBodies: Set<ID> = []
    private(set) var failed = false
    private(set) var loaded = false

    init(threadId: ID, summary: ThreadSummary?) {
        self.threadId = threadId
        self.thread = summary
    }

    var newest: Message? { messages.last }
    var older: [Message] { Array(messages.dropLast()) }

    func load() async {
        guard let api = AppModel.shared.api else { return }
        failed = false
        do {
            let (detail, _) = try await api.thread(threadId)
            thread = detail.thread
            messages = detail.messages.filter { !$0.isDraft }
            if messages.isEmpty { messages = detail.messages }
            if let b = detail.newestBody, b.messageId == messages.last?.id {
                bodies[b.messageId] = plain(b)
            }
            loaded = true
            if let newest = messages.last, bodies[newest.id] == nil { await loadBody(newest.id) }
        } catch {
            failed = !loaded
        }
    }

    func loadBody(_ id: ID) async {
        guard bodies[id] == nil, !loadingBodies.contains(id), let api = AppModel.shared.api else { return }
        loadingBodies.insert(id)
        defer { loadingBodies.remove(id) }
        do {
            let (b, _) = try await api.body(messageId: id)
            bodies[id] = plain(b)
        } catch {
            // The snippet stays on screen; the next open tries again.
        }
    }

    private func plain(_ b: MessageBody) -> PlainBody {
        PlainText.droppingLeadingSubject(PlainText.body(html: b.html, text: b.text), subject: thread?.subject ?? "")
    }

    /// The thread as the list knows it now (actions change it there first).
    var current: ThreadSummary? { AppModel.shared.inbox.thread(threadId) ?? thread }
}
