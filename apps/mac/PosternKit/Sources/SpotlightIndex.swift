import CoreSpotlight
import Foundation
import UniformTypeIdentifiers

/// Conversations in Spotlight on this device: subject, sender and preview, opening the
/// conversation in Postern. Kept on the device (never public or synced); off with the setting
/// "Show mail in Spotlight", and gone on sign-out. Trash and Spam stay out.
@MainActor
public final class SpotlightIndex {
    public static let shared = SpotlightIndex()

    /// UserDefaults key; on unless turned off.
    public static let enabledKey = "spotlightIndex"
    public static let domain = "app.postern.mail"

    public static var enabled: Bool {
        get { UserDefaults.standard.object(forKey: enabledKey) as? Bool ?? true }
        set {
            UserDefaults.standard.set(newValue, forKey: enabledKey)
            if !newValue { shared.removeAll() }
        }
    }

    private var store: MailStore?
    private var observer: UUID?
    /// What is in the index now, by thread id: the newest message's date.
    private var indexed: [ID: Date] = [:]
    private var waiting: [ID: ThreadSummary] = [:]
    private var flush: Task<Void, Never>?
    private let index = CSSearchableIndex(name: "Postern")

    public init() {}

    public func attach(_ store: MailStore) {
        guard self.store !== store else { return }
        detach()
        self.store = store
        observer = store.observeThreads { [weak self] event in
            switch event {
            case .upsert(let t): self?.add([t])
            case .delete(let id): self?.remove([id])
            case .invalidate: break
            }
        }
    }

    public func detach() {
        if let observer, let store { store.unobserve(observer) }
        observer = nil
        store = nil
    }

    /// Indexes these conversations (a list that loaded, an Inbox page).
    public func add(_ threads: [ThreadSummary]) {
        guard Self.enabled, store != nil else { return }
        var gone: [ID] = []
        for t in threads {
            if hidden(t) {
                if indexed[t.id] != nil { gone.append(t.id) }
                continue
            }
            if indexed[t.id] == t.lastMessageAt { continue }
            waiting[t.id] = t
        }
        if !gone.isEmpty { remove(gone) }
        guard !waiting.isEmpty, flush == nil else { return }
        flush = Task {
            try? await Task.sleep(for: .seconds(2))
            send()
        }
    }

    public func remove(_ ids: [ID]) {
        guard !ids.isEmpty else { return }
        for id in ids {
            indexed[id] = nil
            waiting[id] = nil
        }
        index.deleteSearchableItems(withIdentifiers: ids) { _ in }
    }

    /// Everything out (the setting turned off, signed out).
    public func removeAll() {
        indexed = [:]
        waiting = [:]
        flush?.cancel()
        flush = nil
        index.deleteSearchableItems(withDomainIdentifiers: [Self.domain]) { _ in }
    }

    /// The conversation a Spotlight result opens.
    public static func threadId(from activity: NSUserActivity) -> ID? {
        guard activity.activityType == CSSearchableItemActionType else { return nil }
        return activity.userInfo?[CSSearchableItemActivityIdentifier] as? String
    }

    private func hidden(_ t: ThreadSummary) -> Bool {
        guard let store else { return true }
        if t.inInbox { return false }
        return t.folderIds.contains { id in
            let role = store.folder(id)?.role
            return role == .trash || role == .spam
        }
    }

    private func send() {
        flush = nil
        guard Self.enabled else { return }
        let batch = Array(waiting.values)
        waiting = [:]
        let items = batch.map(Self.item)
        for t in batch { indexed[t.id] = t.lastMessageAt }
        index.indexSearchableItems(items) { _ in }
    }

    static func item(_ t: ThreadSummary) -> CSSearchableItem {
        let a = CSSearchableItemAttributeSet(contentType: .emailMessage)
        a.title = t.subject.isEmpty ? String(localized: "(no subject)") : t.subject
        a.subject = t.subject
        a.contentDescription = t.snippet
        a.authorNames = [t.lastFrom.displayName]
        a.authorEmailAddresses = t.lastFrom.email.isEmpty ? nil : [t.lastFrom.email]
        a.emailAddresses = t.participants.map(\.email).filter { !$0.isEmpty }
        a.contentModificationDate = t.lastMessageAt
        a.displayName = a.title
        let item = CSSearchableItem(uniqueIdentifier: t.id, domainIdentifier: domain, attributeSet: a)
        // Mail older than a year falls out by itself; it comes back when opened again.
        item.expirationDate = Date().addingTimeInterval(365 * 24 * 3600)
        return item
    }
}
