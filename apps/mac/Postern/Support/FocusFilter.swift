import AppIntents
import Foundation
import PosternKit

/// The mailboxes a Focus filter can pick from: the app writes them whenever they load, since
/// the system asks for them while Postern may not be running.
enum FocusMailboxes {
    static let key = "focusFilterMailboxes"

    struct Entry: Codable, Hashable { var id: String; var email: String }

    static func remember(_ mailboxes: [Mailbox]) {
        let list = mailboxes.map { Entry(id: $0.id, email: $0.title) }
        guard !list.isEmpty, let data = try? JSONEncoder().encode(list) else { return }
        UserDefaults.standard.set(data, forKey: key)
    }

    static var known: [Entry] {
        guard let data = UserDefaults.standard.data(forKey: key) else { return [] }
        return (try? JSONDecoder().decode([Entry].self, from: data)) ?? []
    }
}

struct FocusMailboxEntity: AppEntity {
    static let typeDisplayRepresentation: TypeDisplayRepresentation = TypeDisplayRepresentation(name: "Mailbox")
    static let defaultQuery = FocusMailboxQuery()

    var id: String
    var email: String

    var displayRepresentation: DisplayRepresentation { DisplayRepresentation(title: "\(email)") }
}

struct FocusMailboxQuery: EntityQuery {
    func entities(for identifiers: [FocusMailboxEntity.ID]) async throws -> [FocusMailboxEntity] {
        let all = FocusMailboxes.known
        return identifiers.map { id in FocusMailboxEntity(id: id, email: all.first { $0.id == id }?.email ?? id) }
    }

    func suggestedEntities() async throws -> [FocusMailboxEntity] {
        FocusMailboxes.known.map { FocusMailboxEntity(id: $0.id, email: $0.email) }
    }
}

/// Focus ▸ Postern: only the chosen mailboxes notify during this Focus. Notifications carry
/// their mailbox as filterCriteria; the system holds back the rest.
struct MailboxFocusFilter: SetFocusFilterIntent {
    static let title: LocalizedStringResource = "Mailboxes"
    static let description: IntentDescription? = IntentDescription("Choose which mailboxes can notify you during this Focus.")

    @Parameter(title: "Mailboxes")
    var mailboxes: [FocusMailboxEntity]?

    var displayRepresentation: DisplayRepresentation {
        let names = (mailboxes ?? []).map(\.email)
        return DisplayRepresentation(title: names.isEmpty ? "All mailboxes" : "\(names.joined(separator: ", "))")
    }

    var appContext: FocusFilterAppContext {
        let ids = (mailboxes ?? []).map(\.id)
        return FocusFilterAppContext(notificationFilterPredicate: ids.isEmpty ? nil : NSPredicate(format: "SELF IN %@", ids))
    }

    func perform() async throws -> some IntentResult {
        UserDefaults.standard.set((mailboxes ?? []).map(\.id), forKey: "focusFilterMailboxIds")
        return .result()
    }
}
