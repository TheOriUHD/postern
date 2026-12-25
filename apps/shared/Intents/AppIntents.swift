import AppIntents
import Foundation
import PosternShared

// Siri, Shortcuts, Spotlight actions and the Action button. Compiled into the iPhone/iPad app and
// the Mac app only (each has its own IntentHost); they run in the app's process.

/// The lists "Open Mailbox" can open.
enum MailListChoice: String, AppEnum {
    case inbox, starred, snoozed, followups, drafts, sent, archive, all

    static let typeDisplayRepresentation: TypeDisplayRepresentation = "List"
    static let caseDisplayRepresentations: [MailListChoice: DisplayRepresentation] = [
        .inbox: "Inbox",
        .starred: "Starred",
        .snoozed: "Snoozed",
        .followups: "Follow-ups",
        .drafts: "Drafts",
        .sent: "Sent",
        .archive: "Archive",
        .all: "All mail",
    ]
}

struct SendEmailIntent: AppIntent {
    static let title: LocalizedStringResource = "Send Email"
    static let description = IntentDescription("Sends an email from Postern. You can still undo it for the time set in Postern.")

    @Parameter(title: LocalizedStringResource("field.to", defaultValue: "To"))
    var to: [String]

    @Parameter(title: "Cc", default: [])
    var cc: [String]

    @Parameter(title: "Subject", default: "")
    var subject: String

    @Parameter(title: "Message", default: "", inputOptions: String.IntentInputOptions(multiline: true))
    var body: String

    @Parameter(title: "From")
    var from: MailboxEntity?

    static var parameterSummary: some ParameterSummary {
        Summary("Send \(\.$body) to \(\.$to)") {
            \.$subject
            \.$cc
            \.$from
        }
    }

    func perform() async throws -> some IntentResult & ProvidesDialog {
        let recipients = to.joined(separator: ", ")
        try await requestConfirmation(result: .result(dialog: "Send “\(subject.isEmpty ? String(localized: "(no subject)") : subject)” to \(recipients)?"))
        let said = try await IntentHost.send(to: to, cc: cc, subject: subject, body: body, from: from?.id)
        return .result(dialog: "\(said)")
    }
}

struct SearchMailIntent: AppIntent {
    static let title: LocalizedStringResource = "Search Mail"
    static let description = IntentDescription("Opens Postern with the results of a search.")
    static let openAppWhenRun = true

    @Parameter(title: "Search for")
    var query: String

    static var parameterSummary: some ParameterSummary {
        Summary("Search mail for \(\.$query)")
    }

    @MainActor
    func perform() async throws -> some IntentResult {
        IntentHost.open(.search(query))
        return .result()
    }
}

struct OpenMailboxIntent: AppIntent {
    static let title: LocalizedStringResource = "Open Mailbox"
    static let description = IntentDescription("Opens a list in Postern, or the Inbox of one mailbox.")
    static let openAppWhenRun = true

    @Parameter(title: "List", default: .inbox)
    var list: MailListChoice

    @Parameter(title: "Mailbox")
    var mailbox: MailboxEntity?

    static var parameterSummary: some ParameterSummary {
        Summary("Open \(\.$list)") {
            \.$mailbox
        }
    }

    @MainActor
    func perform() async throws -> some IntentResult {
        if let mailbox, list == .inbox {
            IntentHost.open(.place("mailbox:\(mailbox.id)"))
        } else {
            IntentHost.open(.place(list.rawValue))
        }
        return .result()
    }
}

struct NewMessageIntent: AppIntent {
    static let title: LocalizedStringResource = "New Message"
    static let description = IntentDescription("Opens a new message in Postern.")
    static let openAppWhenRun = true

    @MainActor
    func perform() async throws -> some IntentResult {
        IntentHost.open(.compose)
        return .result()
    }
}

struct UnreadCountIntent: AppIntent {
    static let title: LocalizedStringResource = "Get Unread Count"
    static let description = IntentDescription("How many conversations in your Inbox are unread.")

    @Parameter(title: "Mailbox")
    var mailbox: MailboxEntity?

    static var parameterSummary: some ParameterSummary {
        Summary("Unread conversations in \(\.$mailbox)")
    }

    @MainActor
    func perform() async throws -> some IntentResult & ReturnsValue<Int> & ProvidesDialog {
        let n = IntentHost.unread(mailbox: mailbox?.id)
        let dialog: IntentDialog = n == 0 ? "No unread conversations." : (n == 1 ? "1 unread conversation." : "\(n) unread conversations.")
        return .result(value: n, dialog: dialog)
    }
}

struct SnoozeConversationIntent: AppIntent {
    static let title: LocalizedStringResource = "Snooze Conversation"
    static let description = IntentDescription("Takes a conversation out of the Inbox until the time you choose.")

    @Parameter(title: "Conversation")
    var conversation: ConversationEntity

    @Parameter(title: "Until")
    var until: Date

    static var parameterSummary: some ParameterSummary {
        Summary("Snooze \(\.$conversation) until \(\.$until)")
    }

    func perform() async throws -> some IntentResult & ProvidesDialog {
        guard until > Date() else {
            throw $until.needsValueError("Choose a time in the future.")
        }
        let action = SharedAction(kind: .snooze, threadId: conversation.id, until: until)
        SharedSnapshotStore.apply(action)
        if await !IntentHost.run([action]) { SharedActionQueue.append(action) }
        return .result(dialog: "Snoozed until \(until.formatted(date: .abbreviated, time: .shortened)).")
    }
}

struct PosternShortcuts: AppShortcutsProvider {
    static var appShortcuts: [AppShortcut] {
        AppShortcut(intent: NewMessageIntent(), phrases: [
            "New message in \(.applicationName)",
            "Write an email with \(.applicationName)",
        ], shortTitle: "New Message", systemImageName: "square.and.pencil")
        AppShortcut(intent: SendEmailIntent(), phrases: [
            "Send an email with \(.applicationName)",
        ], shortTitle: "Send Email", systemImageName: "paperplane")
        AppShortcut(intent: UnreadCountIntent(), phrases: [
            "How many unread emails in \(.applicationName)",
            "Unread mail in \(.applicationName)",
        ], shortTitle: "Unread Count", systemImageName: "envelope.badge")
        AppShortcut(intent: OpenMailboxIntent(), phrases: [
            "Open \(\.$list) in \(.applicationName)",
            "Show my \(.applicationName) \(\.$list)",
        ], shortTitle: "Open Mailbox", systemImageName: "tray")
        AppShortcut(intent: SearchMailIntent(), phrases: [
            "Search \(.applicationName)",
            "Search mail in \(.applicationName)",
        ], shortTitle: "Search Mail", systemImageName: "magnifyingglass")
    }
}
