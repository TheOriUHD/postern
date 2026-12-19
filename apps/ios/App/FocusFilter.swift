import AppIntents
import Foundation
import PosternKit

/// The mailboxes this iPhone knows, kept for the Focus filter (which runs without the app's
/// session): ids and addresses only.
enum FocusMailboxes {
    static let key = "focus.mailboxes"

    struct Entry: Codable, Hashable {
        var id: String
        var title: String
    }

    static func remember(_ mailboxes: [Mailbox]) {
        let list = mailboxes.map { Entry(id: $0.id, title: $0.title) }
        guard list != known else { return }
        UserDefaults.standard.set(try? JSONEncoder().encode(list), forKey: key)
    }

    static var known: [Entry] {
        guard let data = UserDefaults.standard.data(forKey: key) else { return [] }
        return (try? JSONDecoder().decode([Entry].self, from: data)) ?? []
    }

    static func forget() { UserDefaults.standard.removeObject(forKey: key) }
}

struct FocusMailboxEntity: AppEntity {
    static let typeDisplayRepresentation = TypeDisplayRepresentation(name: "Mailbox")
    static let defaultQuery = FocusMailboxQuery()

    let id: String
    let title: String

    var displayRepresentation: DisplayRepresentation { DisplayRepresentation(title: "\(title)") }
}

struct FocusMailboxQuery: EntityQuery {
    func entities(for identifiers: [String]) async throws -> [FocusMailboxEntity] {
        let known = FocusMailboxes.known
        return identifiers.map { id in FocusMailboxEntity(id: id, title: known.first { $0.id == id }?.title ?? id) }
    }

    func suggestedEntities() async throws -> [FocusMailboxEntity] {
        FocusMailboxes.known.map { FocusMailboxEntity(id: $0.id, title: $0.title) }
    }
}

/// Focus ▸ Postern: which mailboxes may notify during this Focus. Every mail notification
/// carries its mailbox (the notification service extension sets `filterCriteria`).
struct MailboxFocusFilter: SetFocusFilterIntent {
    static let title: LocalizedStringResource = "Mailboxes"
    static let description: IntentDescription? = IntentDescription("Only mail from these mailboxes notifies you during this Focus.")

    @Parameter(title: "Mailboxes")
    var mailboxes: [FocusMailboxEntity]?

    var displayRepresentation: DisplayRepresentation {
        let names = (mailboxes ?? []).map(\.title)
        return DisplayRepresentation(title: "Mailboxes", subtitle: names.isEmpty ? "All mailboxes" : "\(names.joined(separator: ", "))")
    }

    var appContext: FocusFilterAppContext {
        let ids = (mailboxes ?? []).map(\.id)
        // No choice: every mailbox notifies.
        guard !ids.isEmpty else { return FocusFilterAppContext(notificationFilterPredicate: nil) }
        return FocusFilterAppContext(notificationFilterPredicate: NSPredicate(format: "SELF IN %@", ids))
    }

    func perform() async throws -> some IntentResult { .result() }
}
