import Observation
import PosternKit
import SwiftUI

/// A place in the Mailboxes column.
enum Place: Hashable {
    case view(String)
    case space(ID)
    case mailbox(ID)
    case folder(ID)
    case tag(ID)
    case drafts
    case scheduled
}

/// The built-in lists, in the order every Postern app shows them.
struct SmartView: Identifiable {
    let id: String
    let title: String
    let symbol: String

    static let all: [SmartView] = [
        .init(id: "inbox", title: String(localized: "Inbox"), symbol: "tray"),
        .init(id: "starred", title: String(localized: "Starred"), symbol: "star"),
        .init(id: "snoozed", title: String(localized: "Snoozed"), symbol: "clock"),
        .init(id: "followups", title: String(localized: "Follow-ups"), symbol: "bell.badge"),
        .init(id: "screener", title: String(localized: "Screener"), symbol: "person.crop.circle.badge.questionmark"),
        .init(id: "sent", title: String(localized: "Sent"), symbol: "paperplane"),
        .init(id: "all", title: String(localized: "All mail"), symbol: "tray.full"),
        .init(id: "archive", title: String(localized: "Archive"), symbol: "archivebox"),
        .init(id: "spam", title: String(localized: "Spam"), symbol: "xmark.bin"),
        .init(id: "trash", title: String(localized: "Trash"), symbol: "trash"),
    ]

    static func named(_ id: String) -> SmartView? { all.first { $0.id == id } }
}

enum PickerKind: Identifiable {
    case snooze(Set<ID>)
    case followUp(Set<ID>)
    case move(Set<ID>)
    case tag(Set<ID>)

    var id: String {
        switch self {
        case .snooze: "snooze"
        case .followUp: "followUp"
        case .move: "move"
        case .tag: "tag"
        }
    }
}

/// Where the user is, the list on screen, the open conversation and every action on mail
/// (applied at once, with Undo).
@MainActor
@Observable
final class MailModel {
    let store: MailStore
    let engineOrigin: String?
    @ObservationIgnored let toasts: Toasts

    /// Counts every pick in Mailboxes, the current one included.
    private(set) var picks = 0
    func pickAgain() { picks += 1 }
    var place: Place? = .view("inbox") {
        didSet {
            picks += 1
            guard let place, place != oldValue else { return }
            shown = place
            split = nil; mailboxFilter = nil; searchText = ""; search = nil
            rebuild()
        }
    }
    /// What the middle column holds. A phone clears `place` on the way back to Mailboxes,
    /// and unfolding then has to find the same list again.
    private(set) var shown = Place.view("inbox")
    var split: String? { didSet { if split != oldValue { rebuild() } } }
    /// The mailbox chips above the unified inbox.
    var mailboxFilter: ID? { didSet { if mailboxFilter != oldValue { rebuild() } } }
    var searchText = "" { didSet { if searchText.isEmpty, search != nil { search = nil; rebuild() } } }
    /// What the list shows the results of.
    private(set) var search: String?

    private(set) var list: ThreadListStore
    var openThread: ID? { didSet { if openThread != oldValue { openChanged() } } }
    private(set) var detail: ThreadDetailStore?
    var picker: PickerKind?
    var composing: ComposeRequest?
    /// Whose card is open, and from which message. Held here, not in the conversation:
    /// the conversation rebuilds as a message loads, which would close the card again.
    var personCard: PersonCard?
    var showingSettings = false
    var confirmDelete: Set<ID>?
    /// Counts finished actions on mail, so a list can leave selection mode after one.
    private(set) var finished = 0

    @ObservationIgnored private var markReadTask: Task<Void, Never>?

    init(store: MailStore, engineOrigin: String?, toasts: Toasts) {
        self.store = store
        self.engineOrigin = engineOrigin
        self.toasts = toasts
        list = ThreadListStore(store: store, query: ThreadQuery(view: "inbox"))
    }

    func start() {
        let l = list
        Task { await l.load() }
    }

    // MARK: Query

    var query: ThreadQuery {
        var q: ThreadQuery
        switch shown {
        case .view(let v): q = ThreadQuery(view: v)
        case .space(let id): q = ThreadQuery(view: "inbox", space: id)
        case .mailbox(let id): q = ThreadQuery(view: "inbox", mailbox: id)
        case .folder(let id): q = ThreadQuery(view: "folder:\(id)")
        case .tag(let id): q = ThreadQuery(view: "tag:\(id)")
        case .drafts, .scheduled: q = ThreadQuery(view: "inbox")
        }
        if let search { return ThreadQuery(view: "search", space: q.space, mailbox: q.mailbox, search: search) }
        if q.view == "inbox" {
            if let mailboxFilter { q.mailbox = mailboxFilter }
            if store.settings.splitInbox { q.split = split }
        }
        return q
    }

    var isSearching: Bool { search != nil }

    func submitSearch() {
        let s = searchText.trimmingCharacters(in: .whitespaces)
        search = s.isEmpty ? nil : s
        if let search { SearchSuggestionList.remember(search) }
        rebuild()
    }

    private func rebuild() {
        let q = query
        guard q != list.query else { return }
        list.close()
        list = ThreadListStore(store: store, query: q)
        let l = list
        Task { await l.load() }
    }

    func refresh() async {
        try? await store.api.checkMail()
        await store.pull()
        await list.refresh()
    }

    var title: String {
        switch shown {
        case .view(let v): SmartView.named(v)?.title ?? v
        case .space(let id): store.space(id)?.name ?? String(localized: "Space")
        case .mailbox(let id): store.mailbox(id)?.title ?? String(localized: "Inbox")
        case .folder(let id): store.folder(id)?.name ?? String(localized: "Folder")
        case .tag(let id): store.tag(id)?.name ?? String(localized: "Tag")
        case .drafts: String(localized: "Drafts")
        case .scheduled: String(localized: "Scheduled")
        }
    }

    var view: String { query.view }

    // MARK: Open conversation

    private func openChanged() {
        markReadTask?.cancel()
        detail?.close()
        detail = nil
        guard let id = openThread else { return }
        let summary = list.threads.first { $0.id == id } ?? store.cachedThread(id)
        let d = ThreadDetailStore(store: store, threadId: id, summary: summary)
        detail = d
        Task {
            await d.load()
            scheduleMarkRead(d.thread)
        }
    }

    private func scheduleMarkRead(_ t: ThreadSummary?) {
        guard let t, t.isUnread, openThread == t.id else { return }
        let delay: Duration
        switch store.settings.markReadOnOpen {
        case .never: return
        case .immediately: delay = .milliseconds(150)
        case .delay: delay = .seconds(2)
        }
        markReadTask = Task {
            try? await Task.sleep(for: delay)
            guard !Task.isCancelled, openThread == t.id else { return }
            act([.markRead(threadIds: [t.id], read: true)])
        }
    }

    func thread(_ id: ID) -> ThreadSummary? {
        list.threads.first { $0.id == id } ?? (detail?.threadId == id ? detail?.thread : nil) ?? store.cachedThread(id)
    }

    // MARK: Actions

    /// Applies commands at once and sends them. With a `note`, a toast offers Undo.
    func act(_ commands: [MailCommand], note: String? = nil) {
        let inverse = note == nil ? nil : store.inverse(for: commands)
        let ids = list.threads.map(\.id)
        let openIndex = openThread.flatMap { ids.firstIndex(of: $0) }
        withAnimation(.snappy(duration: 0.25)) { store.applyOptimistic(commands) }

        // The open conversation left the list: go on as the account's setting says.
        if let open = openThread, let openIndex, !list.threads.contains(where: { $0.id == open }) {
            if list.threads.isEmpty || store.settings.afterArchive == .list {
                openThread = nil
            } else {
                let i = store.settings.afterArchive == .previous ? max(0, openIndex - 1) : min(openIndex, list.threads.count - 1)
                openThread = list.threads[i].id
            }
        }

        Task {
            do {
                try await store.run(commands)
            } catch {
                toasts.show(String(localized: "Couldn’t change the conversation: \(error.localizedDescription)"))
                await list.refresh()
            }
        }
        guard let note else { return }
        finished += 1
        if let inverse, !inverse.isEmpty {
            toasts.show(note) { [weak self] in self?.act(inverse) }
        } else {
            toasts.show(note)
        }
    }

    private func note(_ ids: Set<ID>, _ one: String, _ many: (Int) -> String) -> String {
        ids.count == 1 ? one : many(ids.count)
    }

    func archive(_ ids: Set<ID>) {
        act([.archive(threadIds: Array(ids))], note: note(ids, String(localized: "Archived"), { String(localized: "Archived \($0) conversations") }))
    }

    func moveToInbox(_ ids: Set<ID>) {
        act([view == "spam" ? .spam(threadIds: Array(ids), spam: false) : .moveToInbox(threadIds: Array(ids))], note: String(localized: "Moved to Inbox"))
    }

    func trash(_ ids: Set<ID>) {
        if view == "trash" || view == "spam" {
            confirmDelete = ids
            return
        }
        act([.trash(threadIds: Array(ids))], note: note(ids, String(localized: "Moved to Trash"), { String(localized: "Trashed \($0) conversations") }))
    }

    func deleteForever(_ ids: Set<ID>) {
        act([.delete(threadIds: Array(ids))])
        toasts.show(String(localized: "Deleted forever"))
    }

    func spam(_ ids: Set<ID>) {
        let notSpam = view == "spam"
        act([.spam(threadIds: Array(ids), spam: !notSpam)], note: notSpam ? String(localized: "Moved to Inbox") : String(localized: "Moved to Spam"))
    }

    func setRead(_ ids: Set<ID>, _ read: Bool) {
        markReadTask?.cancel()
        act([.markRead(threadIds: Array(ids), read: read)], note: read ? String(localized: "Marked as read") : String(localized: "Marked as unread"))
    }

    func toggleRead(_ ids: Set<ID>) {
        setRead(ids, ids.compactMap(thread).contains(where: \.isUnread))
    }

    func toggleFlag(_ ids: Set<ID>) {
        let flag = !ids.compactMap(thread).allSatisfy(\.flagged)
        act([.flag(threadIds: Array(ids), flagged: flag)], note: flag ? String(localized: "Starred") : String(localized: "Unstarred"))
    }

    func togglePin(_ ids: Set<ID>) {
        let pin = !ids.compactMap(thread).allSatisfy(\.pinned)
        act([.pin(threadIds: Array(ids), pinned: pin)], note: pin ? String(localized: "Pinned") : String(localized: "Unpinned"))
    }

    func toggleMute(_ ids: Set<ID>) {
        let mute = !ids.compactMap(thread).allSatisfy(\.muted)
        if mute {
            act([.mute(threadIds: Array(ids), muted: true), .archive(threadIds: Array(ids))], note: String(localized: "Muted. New replies skip your Inbox."))
        } else {
            act([.mute(threadIds: Array(ids), muted: false)], note: String(localized: "Unmuted"))
        }
    }

    func snooze(_ ids: Set<ID>, until: Date?) {
        act([.snooze(threadIds: Array(ids), until: until)], note: until.map { String(localized: "Snoozed until \(MailDate.long($0))") } ?? String(localized: "Back in your Inbox"))
    }

    func followUp(_ ids: Set<ID>, at: Date?) {
        act([.followUp(threadIds: Array(ids), at: at)], note: at.map { String(localized: "Follow-up set for \(MailDate.long($0))") } ?? String(localized: "Follow-up removed"))
    }

    func move(_ ids: Set<ID>, to folder: Folder) {
        let list = Array(ids)
        let cmd: MailCommand = switch folder.role {
        case .inbox: .moveToInbox(threadIds: list)
        case .archive: .archive(threadIds: list)
        case .trash: .trash(threadIds: list)
        case .spam: .spam(threadIds: list, spam: true)
        default: .move(threadIds: list, folderId: folder.id)
        }
        act([cmd], note: String(localized: "Moved to \(folder.name)"))
    }

    func perform(_ action: String, on t: ThreadSummary) {
        switch action {
        case "archive": t.inInbox ? archive([t.id]) : moveToInbox([t.id])
        case "trash": trash([t.id])
        case "read": toggleRead([t.id])
        case "flag": toggleFlag([t.id])
        case "snooze": picker = .snooze([t.id])
        default: break
        }
    }

    // MARK: Compose

    func compose() {
        // A new message from the mailbox on screen, when one is.
        var identity: ID?
        if case .mailbox(let id) = shown { identity = store.identities.first { $0.mailboxId == id }?.id }
        composing = .new(identityId: identity)
    }

    func reply(_ mode: ReplyMode, to message: Message) {
        composing = ComposeRequest(kind: .reply(mode: mode, messageId: message.id, threadId: message.threadId))
    }

    /// Everything from one person: a search, back in the list.
    func showMail(from email: String) {
        openThread = nil
        searchText = "from:\(email)"
        submitSearch()
    }

    func open(draft: ID) {
        composing = ComposeRequest(kind: .draft(id: draft))
    }
}
