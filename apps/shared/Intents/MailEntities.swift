import AppIntents
import Foundation
import PosternShared
import WidgetKit

// Compiled into the apps and the widget extensions (iOS and Mac). What the system knows about
// Postern's mail comes from the App Group snapshot the app writes: the extensions never talk to
// the Hub themselves.

/// A mailbox (an email account added to Postern).
struct MailboxEntity: AppEntity, Identifiable {
    static let typeDisplayRepresentation: TypeDisplayRepresentation = "Mailbox"
    static let defaultQuery = MailboxQuery()

    var id: String
    var title: String
    var email: String

    var displayRepresentation: DisplayRepresentation {
        DisplayRepresentation(title: "\(title)", subtitle: email == title ? nil : "\(email)")
    }

    init(_ m: SharedMailbox) {
        id = m.id
        title = m.title
        email = m.email
    }
}

struct MailboxQuery: EntityQuery {
    func entities(for identifiers: [String]) async throws -> [MailboxEntity] {
        let all = SharedSnapshotStore.read().mailboxes
        return identifiers.compactMap { id in all.first { $0.id == id }.map(MailboxEntity.init) }
    }

    func suggestedEntities() async throws -> [MailboxEntity] {
        SharedSnapshotStore.read().mailboxes.map(MailboxEntity.init)
    }
}

/// A conversation in the Inbox.
struct ConversationEntity: AppEntity, Identifiable {
    static let typeDisplayRepresentation: TypeDisplayRepresentation = "Conversation"
    static let defaultQuery = ConversationQuery()

    var id: String
    @Property(title: "Subject") var subject: String
    @Property(title: "Sender") var sender: String
    @Property(title: "Date") var date: Date
    @Property(title: "Unread") var unread: Bool

    var displayRepresentation: DisplayRepresentation {
        DisplayRepresentation(title: "\(subject.isEmpty ? String(localized: "(no subject)") : subject)", subtitle: "\(sender)")
    }

    init(_ t: SharedThread) {
        id = t.id
        subject = t.subject
        sender = t.senderName
        date = t.date
        unread = t.unread
    }
}

struct ConversationQuery: EntityStringQuery {
    func entities(for identifiers: [String]) async throws -> [ConversationEntity] {
        let all = SharedSnapshotStore.read().inbox
        return identifiers.compactMap { id in all.first { $0.id == id }.map(ConversationEntity.init) }
    }

    func entities(matching string: String) async throws -> [ConversationEntity] {
        SharedSnapshotStore.read().inbox
            .filter { $0.subject.localizedCaseInsensitiveContains(string) || $0.senderName.localizedCaseInsensitiveContains(string) }
            .map(ConversationEntity.init)
    }

    func suggestedEntities() async throws -> [ConversationEntity] {
        SharedSnapshotStore.read().inbox.map(ConversationEntity.init)
    }
}

/// The widgets' setting: one mailbox, or all of them.
struct MailboxWidgetConfiguration: WidgetConfigurationIntent {
    static let title: LocalizedStringResource = "Mailbox"
    static let description = IntentDescription("Choose a mailbox, or leave it empty for all of them.")

    @Parameter(title: "Mailbox")
    var mailbox: MailboxEntity?

    init() {}

    init(mailbox: MailboxEntity?) {
        self.mailbox = mailbox
    }
}
