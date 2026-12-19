import AppIntents
import Foundation
import PosternShared

// The buttons in widgets and in the send countdown. Compiled into the apps and the widget
// extensions. On iPhone and iPad they are Live Activity intents, so the system runs them in the
// app's own process (started in the background when needed), which sends them to the Hub at once.
// Where that isn't possible they wait in the App Group queue and the app sends them when it
// next runs. The widget shows the change straight away either way.

#if os(iOS)
typealias PosternWidgetIntent = LiveActivityIntent
#else
typealias PosternWidgetIntent = AppIntent
#endif

/// Runs a widget action: in the app when possible, else queued.
private func runShared(_ action: SharedAction) async {
    SharedSnapshotStore.apply(action)
    #if POSTERN_APP
    if await IntentHost.run([action]) { return }
    #endif
    SharedActionQueue.append(action)
}

struct ArchiveConversationIntent: PosternWidgetIntent {
    static let title: LocalizedStringResource = "Archive Conversation"
    static let description = IntentDescription("Archives a conversation in your Inbox.")

    @Parameter(title: "Conversation")
    var conversation: ConversationEntity

    init() {}

    init(_ conversation: ConversationEntity) {
        self.conversation = conversation
    }

    func perform() async throws -> some IntentResult {
        await runShared(SharedAction(kind: .archive, threadId: conversation.id))
        return .result()
    }
}

struct MarkConversationReadIntent: PosternWidgetIntent {
    static let title: LocalizedStringResource = "Mark Conversation as Read"
    static let description = IntentDescription("Marks a conversation in your Inbox as read.")

    @Parameter(title: "Conversation")
    var conversation: ConversationEntity

    init() {}

    init(_ conversation: ConversationEntity) {
        self.conversation = conversation
    }

    func perform() async throws -> some IntentResult {
        await runShared(SharedAction(kind: .markRead, threadId: conversation.id))
        return .result()
    }
}

#if os(iOS)
/// Undo in the send countdown: the message goes back to Drafts.
struct CancelSendIntent: LiveActivityIntent {
    static let title: LocalizedStringResource = "Undo Send"
    static let isDiscoverable = false

    @Parameter(title: "Message")
    var outboxId: String

    init() {}

    init(outboxId: String) {
        self.outboxId = outboxId
    }

    func perform() async throws -> some IntentResult {
        #if POSTERN_APP
        _ = await IntentHost.cancelSend(outboxId: outboxId)
        #endif
        return .result()
    }
}
#endif
