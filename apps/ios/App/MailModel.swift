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
    /// A saved search (split placed in the sidebar): view "saved:<id>".
    case saved(ID)
    /// Every attachment across the mailboxes.
    case attachments
}

/// Where a search looks: the list on screen, or all mail.
enum SearchScope: Hashable {
    case here, all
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
        .init(id: "archive", title: String(localized: "view.archive", defaultValue: "Archive"), symbol: "archivebox"),
        .init(id: "spam", title: String(localized: "Spam"), symbol: "xmark.bin"),
        .init(id: "trash", title: String(localized: "view.trash", defaultValue: "Trash"), symbol: "trash"),
    ]

    static func named(_ id: String) -> SmartView? { all.first { $0.id == id } }
}

struct PhishingReport: Identifiable {
    let ids: Set<ID>
    /// Reported as well (Microsoft, or a report address is set), not only moved to Spam.
    let reported: Bool
    var id: String { ids.sorted().joined(separator: ",") }

    var message: String {
        reported ? String(localized: "Report this message as phishing? It moves to Spam and is reported.")
            : String(localized: "Report this message as phishing? It moves to Spam.")
    }
}

enum PickerKind: Identifiable {
    case snooze(Set<ID>)
    case followUp(Set<ID>)
    case move(Set<ID>)
    case tag(Set<ID>)
    /// Flag ▸ Due Date ▸ Custom…
    case flagDue(Set<ID>)

    var id: String {
        switch self {
        case .snooze: "snooze"
        case .followUp: "followUp"
        case .move: "move"
        case .tag: "tag"
        case .flagDue: "flagDue"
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
            split = nil; mailboxFilter = nil; searchText = ""; search = nil; searchScope = .here
            rebuild()
        }
    }
    /// What the middle column holds. A phone clears `place` on the way back to Mailboxes,
    /// and unfolding then has to find the same list again.
    private(set) var shown = Place.view("inbox")
    var split: String? { didSet { if split != oldValue { rebuild() } } }
    /// The account menu over a smart view (Inbox, Starred, …): one mailbox, nil = all accounts.
    var mailboxFilter: ID? { didSet { if mailboxFilter != oldValue { rebuild() } } }
    var showsAccountMenu: Bool {
        guard store.mailboxes.count > 1, !isSearching else { return false }
        if case .view = shown { return true }
        return false
    }
    var searchText = "" { didSet { if searchText.isEmpty, search != nil { search = nil; rebuild() } } }
    /// What the list shows the results of.
    private(set) var search: String?
    /// This list or all mail (bug O6: a search from Sent, a folder or a tag used to cover all mail).
    var searchScope = SearchScope.here { didSet { if searchScope != oldValue, search != nil { rebuild() } } }
    /// Top results and "Search on server" for the search on screen.
    private(set) var searchExtras: SearchExtras?

    /// Quick filters (Unread, Flagged…), all of which must hold. Kept while moving between
    /// places, as in Apple Mail; not synced.
    var filters: Set<QuickFilter> = [] { didSet { if filters != oldValue { rebuild() } } }

    private(set) var list: ThreadListStore
    /// The row picked in the list: a conversation, or one message when conversations are off.
    var selectedRow: ID? { didSet { if selectedRow != oldValue { rowPicked() } } }
    /// The open conversation.
    var openThread: ID? { didSet { if openThread != oldValue { openChanged() } } }
    /// The message a message row opened its conversation at (conversations off).
    private(set) var focusMessage: ID?
    private(set) var detail: ThreadDetailStore?
    var picker: PickerKind?
    /// New folder, rename or move a folder (FolderManagement.swift).
    var folderDialog: FolderDialog?
    /// The folder whose Delete Folder question is showing.
    var folderToDelete: Folder?
    var composing: ComposeRequest?
    /// A request that waits for the message on screen to be closed by hand.
    var heldCompose: ComposeRequest?
    /// Whose card is open, and from which message. Held here, not in the conversation:
    /// the conversation rebuilds as a message loads, which would close the card again.
    var personCard: PersonCard?
    /// Messages "Check with AI" is asking about right now.
    private(set) var checkingAI: Set<ID> = []
    var showingSettings = false
    /// Every mailing list and newsletter (Mailboxes ▸ Subscriptions).
    var showingSubscriptions = false
    var confirmDelete: Set<ID>?
    /// "Report phishing" waiting for its confirmation.
    var confirmPhishing: PhishingReport?
    /// "trash" or "spam" while Empty Trash / Empty Spam asks to be sure.
    var confirmEmpty: String?
    /// "No reply yet": conversations where your message is still unanswered (Inbox only).
    var nudges: [Nudge] = []
    /// Read-receipt requests answered in this session (the banner goes away at once).
    var answeredReceipts: Set<ID> = []
    /// Counts finished actions on mail, so a list can leave selection mode after one.
    private(set) var finished = 0
    /// ⌘K and "?" on a hardware keyboard (KeyCommands.swift).
    var showingPalette = false
    var showingShortcuts = false
    /// Asks the list to put the cursor in its search field (⌘F, "/").
    private(set) var searchRequests = 0
    /// The search field has the cursor: single-key shortcuts stay off.
    var searchActive = false
    func focusSearch() { searchRequests += 1 }
    /// The window's undo manager: shake, three-finger swipe and ⌘Z take mail actions back.
    @ObservationIgnored weak var undoManager: UndoManager?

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
        case .view(let v): q = ThreadQuery(view: v, mailbox: mailboxFilter)
        case .space(let id): q = ThreadQuery(view: "inbox", space: id)
        case .mailbox(let id): q = ThreadQuery(view: "inbox", mailbox: id)
        case .folder(let id): q = ThreadQuery(view: "folder:\(id)")
        case .tag(let id): q = ThreadQuery(view: "tag:\(id)")
        case .saved(let id): q = ThreadQuery(view: "saved:\(id)")
        case .drafts, .scheduled, .attachments: q = ThreadQuery(view: "inbox")
        }
        if let search {
            if searchScope == .all { return ThreadQuery(view: "search", search: search) }
            let mailbox = q.mailbox
            return ThreadQuery(view: "search", space: q.space, mailbox: mailbox, search: scoped(search, view: q.view))
        }
        if q.view == "inbox" {
            if store.settings.splitInbox { q.split = split }
        }
        // Order, quick filters and message rows: only Hubs with "listPower" know them.
        let s = store.settings
        return q.withListPower(sort: s.sortBy, order: s.sortOrder, filters: filters, conversations: s.conversationView, hasCapability: listPower)
    }

    /// The Hub sorts, filters and lists single messages (protocol capability "listPower").
    var listPower: Bool { store.has("listPower") }
    /// Conversations can have a row colour ("threadColor").
    var hasThreadColor: Bool { store.has("threadColor") }

    /// Rows are messages, not conversations (conversations off).
    var messageRows: Bool { list.isMessageList }

    var isSearching: Bool { search != nil }

    /// The list's own operator in front of the search ("in:sent", "tag:Clients"), like the Mac and the web.
    private func scoped(_ s: String, view: String) -> String {
        SearchQuery.scoped(s, view: view,
                           folderPath: view.hasPrefix("folder:") ? store.folder(String(view.dropFirst(7)))?.path : nil,
                           tagName: view.hasPrefix("tag:") ? store.tag(String(view.dropFirst(4)))?.name : nil,
                           savedQuery: view.hasPrefix("saved:") ? savedSearch(String(view.dropFirst(6)))?.query : nil)
    }

    /// Whether "This list" and "All mail" differ here.
    var searchHasScope: Bool {
        switch shown {
        case .view(let v): !["inbox", "all"].contains(v)
        case .space, .mailbox, .folder, .tag, .saved: true
        case .drafts, .scheduled, .attachments: false
        }
    }

    /// The query a search runs with (scope included): what "Save Search" keeps.
    var effectiveSearch: String? { query.view == "search" ? query.search : nil }

    func savedSearch(_ id: ID) -> Split? { store.splits.first { $0.id == id } }

    func submitSearch() {
        let s = searchText.trimmingCharacters(in: .whitespaces)
        search = s.isEmpty ? nil : s
        if let search { RecentSearches.remember(search) }
        rebuild()
    }

    /// Reads the list again when what it shows changed (a setting such as the order, the Hub's
    /// capabilities arriving).
    func syncList() { rebuild() }
    /// A filter chip changed the query: search again with it at once.
    func applySearch(_ q: String) {
        searchText = q.trimmingCharacters(in: .whitespaces)
        submitSearch()
    }

    private func rebuild() {
        let q = query
        guard q != list.query else { return }
        list.close()
        list = ThreadListStore(store: store, query: q, replacing: list)
        let l = list
        Task { await l.load() }
        searchExtras?.close()
        searchExtras = q.view == "search" ? SearchExtras(store: store, query: q) : nil
        if let x = searchExtras { Task { await x.loadTop() } }
    }

    // MARK: Saved searches

    func saveSearch(named name: String) async {
        guard let q = effectiveSearch, !q.isEmpty else { return }
        do {
            let s = try await store.api.createSavedSearch(name: name, query: q)
            store.noteSplit(s)
            toasts.show(String(localized: "Saved “\(name)” to Mailboxes"))
        } catch {
            toasts.show(String(localized: "Couldn't save the search: \(error.localizedDescription)"))
        }
    }

    func updateSavedSearch(_ id: ID, name: String? = nil, query: String? = nil, placement: String? = nil) async {
        do {
            let s = try await store.api.updateSavedSearch(id, name: name, query: query, placement: placement)
            store.noteSplit(s)
            if placement == "inbox" {
                if shown == .saved(id) { place = .view("inbox") }
                toasts.show(String(localized: "“\(s.name)” is now a tab in your Inbox"))
            } else if query != nil, shown == .saved(id) {
                await list.refresh()
            }
        } catch {
            toasts.show(String(localized: "Couldn't change the saved search: \(error.localizedDescription)"))
        }
    }

    func deleteSavedSearch(_ id: ID) async {
        do {
            try await store.api.deleteSplit(id)
            store.forgetSplit(id)
            if shown == .saved(id) { place = .view("inbox") }
        } catch {
            toasts.show(String(localized: "Couldn't delete the saved search: \(error.localizedDescription)"))
        }
    }

    func refresh() async {
        guard engineOrigin != nil else {
            try? await store.api.checkMail()
            await store.pull()
            await list.refresh()
            await loadNudges()
            return
        }
        let current = list
        do {
            let finished = try await current.checkForNewMail()
            if !finished, list === current { toasts.show(String(localized: "Still checking for mail…")) }
        } catch is CancellationError {
        } catch {
            guard list === current else { return }
            toasts.show(String(localized: "Couldn’t check for mail. Try again."))
            await store.pull()
            await current.refresh()
        }
        await loadNudges()
    }

    var title: String {
        switch shown {
        case .view(let v): SmartView.named(v)?.title ?? v
        case .space(let id): store.space(id)?.name ?? String(localized: "Space")
        case .mailbox(let id): store.mailbox(id)?.title ?? String(localized: "Inbox")
        case .folder(let id): store.folder(id)?.name ?? String(localized: "Folder")
        case .tag(let id): store.tag(id)?.name ?? String(localized: "Tag")
        case .saved(let id): savedSearch(id)?.name ?? String(localized: "Saved Search")
        case .drafts: String(localized: "Drafts")
        case .scheduled: String(localized: "Scheduled")
        case .attachments: String(localized: "Attachments")
        }
    }

    var view: String { query.view }
    /// Archive is offered where it means something: not for mail already archived, sent, in
    /// Trash or in Spam (there "Move to Inbox" brings it back), as on the Mac and the web.
    var canArchiveHere: Bool { !["archive", "trash", "spam", "sent"].contains(view) }
    /// The same for an open conversation. A window of its own has no list to go by: its mail says.
    func offersArchive(_ t: ThreadSummary?) -> Bool { ownWindow ? t?.inInbox != false : canArchiveHere }
    /// The model of a conversation's own window (iPad).
    @ObservationIgnored var ownWindow = false

    // MARK: Open conversation

    /// A row was picked: open its conversation, at its message in a message list.
    private func rowPicked() {
        guard let key = selectedRow else {
            focusMessage = nil
            openThread = nil
            return
        }
        let row = list.row(key)
        let before = focusMessage
        // In Sent, a conversation opens at the user's own message.
        focusMessage = row?.messageId ?? (list.query.view == "sent" ? row?.sentMessageId : nil)
        let thread = row?.id ?? key
        if openThread != thread {
            openThread = thread
        } else if focusMessage != before {
            markReadTask?.cancel()
            scheduleMarkRead(detail?.thread)
        }
    }

    /// The conversation was opened from elsewhere (a notification, after archiving): the list
    /// selects its row.
    private func syncSelection() {
        let current = selectedRow.map { list.row($0)?.id ?? $0 }
        guard current != openThread else { return }
        focusMessage = nil
        selectedRow = openThread.map { id in list.threads.first { $0.id == id }?.rowKey ?? id }
    }

    private func openChanged() {
        markReadTask?.cancel()
        detail?.close()
        detail = nil
        syncSelection()
        guard let id = openThread else { return }
        let summary = store.cachedThread(id) ?? list.threads.first { $0.id == id }
        let d = ThreadDetailStore(store: store, threadId: id, summary: summary)
        if list.query.view == "sent", !messageRows, let m = focusMessage {
            d.focusReplacesNewest = true
            d.focusMessageId = m
        }
        detail = d
        Task {
            await d.load()
            scheduleMarkRead(d.thread)
        }
    }

    private func scheduleMarkRead(_ t: ThreadSummary?) {
        // A message row marks only its own message.
        if messageRows, let m = focusMessage {
            guard let delay = markReadDelay, let row = list.row(m), row.isUnread, openThread == row.id else { return }
            markReadTask = Task {
                try? await Task.sleep(for: delay)
                guard !Task.isCancelled, focusMessage == m else { return }
                act([.messageMarkRead(messageIds: [m], read: true)])
            }
            return
        }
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

    private var markReadDelay: Duration? {
        switch store.settings.markReadOnOpen {
        case .never: nil
        case .immediately: .milliseconds(150)
        case .delay: .seconds(2)
        }
    }

    /// A row of the list by its key (a message in message lists), else the conversation.
    func thread(_ id: ID) -> ThreadSummary? {
        list.row(id) ?? list.threads.first { $0.id == id } ?? (detail?.threadId == id || id == focusMessage ? detail?.thread : nil) ?? store.cachedThread(id)
    }

    /// What the open conversation's own buttons and keys act on: the row it was opened from. With
    /// conversations off that is one message; else the conversation.
    func actionRows(of thread: ID) -> Set<ID> {
        if messageRows {
            if let m = focusMessage, list.row(m)?.id ?? detail?.threadId == thread { return [m] }
            if let key = selectedRow, let row = list.row(key), row.id == thread { return [key] }
        }
        return [thread]
    }

    /// The message behind a row key of a message list (also one that has just left the list).
    private func message(_ key: ID) -> ID? {
        list.row(key)?.messageId ?? (messageRows && key == focusMessage ? key : nil)
    }

    /// Row keys split into the messages of message rows and conversations (every other key).
    private func split(_ keys: Set<ID>) -> (messages: [ID], threads: [ID]) {
        var messages: [ID] = [], threads: [ID] = []
        for k in keys {
            if let m = message(k) { messages.append(m) } else { threads.append(k) }
        }
        return (messages, threads)
    }

    /// The conversations of these rows, for what acts on a whole conversation (pin, snooze,
    /// tags, mute, follow-up, coloured flags).
    func conversations(_ keys: Set<ID>) -> [ID] {
        var seen = Set<ID>()
        return keys.map { list.row($0)?.id ?? ($0 == focusMessage ? openThread ?? $0 : $0) }.filter { seen.insert($0).inserted }
    }

    // MARK: Actions

    /// Applies commands at once and sends them. With a `note`, a toast offers Undo.
    // MARK: Unsubscribe and Subscriptions

    /// Asks the list to stop and says honestly how: one-click, an email the engine sent, or the
    /// sender's page (opened here, to finish there).
    func unsubscribe(threadId: ID, sender: String, archive: Bool) {
        Task {
            do {
                let r = try await store.run([.unsubscribe(threadId: threadId)])
                let outcome = UnsubscribeOutcome(data: r.results.first?.data)
                if case .openPage(let url) = outcome { await UIApplication.shared.open(url) }
                if archive { act([.archive(threadIds: [threadId])]) }
                toasts.show(Self.unsubscribeText(outcome, archived: archive))
            } catch {
                toasts.show(String(localized: "Couldn’t unsubscribe: \(error.localizedDescription)"))
            }
        }
    }

    static func unsubscribeText(_ outcome: UnsubscribeOutcome, archived: Bool) -> String {
        switch outcome {
        case .done:
            archived ? String(localized: "Unsubscribed and archived") : String(localized: "Unsubscribed. You shouldn’t get more mail from this list.")
        case .emailed(let to?):
            archived ? String(localized: "Unsubscribe email sent to \(to). Archived.") : String(localized: "Unsubscribe email sent to \(to). You shouldn’t get more mail from this list.")
        case .emailed(nil):
            archived ? String(localized: "Unsubscribe email sent. Archived.") : String(localized: "Unsubscribe email sent. You shouldn’t get more mail from this list.")
        case .openPage:
            String(localized: "The sender’s unsubscribe page is open in Safari. Finish there.")
        }
    }

    /// Archives everything from these lists that is still in the Inbox (with Undo).
    func archiveAll(from subs: [Subscription]) {
        let ids = SubscriptionPlan(subs, .archive).archive
        guard !ids.isEmpty else {
            toasts.show(String(localized: "Nothing from here is in your Inbox."))
            return
        }
        act([.archive(threadIds: ids)], note: ids.count == 1 ? String(localized: "Archived") : String(localized: "Archived \(ids.count) conversations"))
    }

    /// Blocks the senders of these lists: their mail goes to Junk from now on (with Undo).
    func block(_ subs: [Subscription]) {
        let emails = SubscriptionPlan(subs, .block).block
        guard !emails.isEmpty else { return }
        act(emails.map { .senderBlock(email: $0, blocked: true) },
            note: emails.count == 1 ? String(localized: "Blocked \(emails[0]). Their mail goes to Junk from now on.")
                : String(localized: "Blocked \(emails.count) senders. Their mail goes to Junk from now on."))
    }

    /// Unsubscribes from each list that offers a way, one after another; returns the ids of
    /// the lists unsubscribed now.
    func unsubscribe(_ subs: [Subscription], andArchive: Bool) async -> Set<String> {
        let targets = SubscriptionPlan(subs, .unsubscribe).unsubscribe
        var done = Set<String>()
        var failed: [String] = []
        var failedIds = Set<String>()
        var last: UnsubscribeOutcome?
        for s in targets {
            guard let thread = s.threadId else { continue }
            do {
                let r = try await store.run([.unsubscribe(threadId: thread)])
                let outcome = UnsubscribeOutcome(data: r.results.first?.data)
                if case .openPage(let url) = outcome { await UIApplication.shared.open(url) } else { done.insert(s.id) }
                last = outcome
            } catch {
                failed.append("\(s.displayName): \(error.localizedDescription)")
                failedIds.insert(s.id)
            }
        }
        // Archived only once the unsubscribe worked: a failure leaves its mail where it is.
        if andArchive {
            let keep = subs.filter { !failedIds.contains($0.id) }
            if !keep.isEmpty { archiveAll(from: keep) }
        }
        if !failed.isEmpty {
            toasts.show(String(localized: "Couldn’t unsubscribe: \(failed.joined(separator: " · "))"))
        } else if let last, !andArchive {
            toasts.show(targets.count == 1 ? Self.unsubscribeText(last, archived: false) : String(localized: "Unsubscribed from \(targets.count) lists."))
        }
        return done
    }

    /// "Mark All as Read" for the list on screen (nil where it isn't offered).
    var markAllReadCommands: [MailCommand]? {
        switch shown {
        case .drafts, .scheduled: return nil
        default: break
        }
        let q = query
        return MarkAllRead.commands(for: q, viewCommand: store.hub?.has("viewMarkAllRead") ?? false,
                                    inboxFolders: store.folders.filter { $0.role == .inbox },
                                    spaceMailboxIds: q.space.flatMap { store.space($0)?.mailboxIds })
    }

    /// Reads every unread conversation of the list, not only the rows loaded so far.
    func markAllRead() {
        guard let commands = markAllReadCommands else { return }
        let shown = list.threads.filter(\.isUnread).map(\.id)
        if !shown.isEmpty { store.applyOptimistic([.markRead(threadIds: shown, read: true)]) }
        act(commands, onResult: { [weak self] result in self?.offerUnread(result) })
    }

    /// The Undo of "mark all as read": exactly what was read, unread again.
    private func offerUnread(_ result: CommandBatchResult) {
        let unread = MailCommand.unreadAgain(result)
        var undo: (@MainActor () -> Void)?
        if !unread.isEmpty {
            undo = { [weak self] in
                self?.act(unread)
                self?.list.refreshSoon()
            }
        }
        toasts.show(String(localized: "Marked all as read"), undo: undo, seconds: 15)
    }

    func act(_ commands: [MailCommand], note: String? = nil, onResult: (@MainActor (CommandBatchResult) -> Void)? = nil) {
        let commandIds = APIClient.commandIds(commands.count)
        let inverse = note == nil && !(undoManager?.isUndoing ?? false) && !(undoManager?.isRedoing ?? false) ? nil : store.inverse(for: commands, ids: commandIds)
        let keys = list.threads.map(\.rowKey)
        let openIndex = selectedRow.flatMap { keys.firstIndex(of: $0) }
        Motion.animate(.snappy(duration: 0.25)) {
            store.applyOptimistic(commands)
            applyToRows(commands)
        }

        // The open row left the list: go on as the account's setting says.
        if let open = selectedRow, let openIndex, !list.threads.contains(where: { $0.rowKey == open }) {
            if list.threads.isEmpty || store.settings.afterArchive == .list {
                selectedRow = nil
            } else {
                let i = store.settings.afterArchive == .previous ? max(0, openIndex - 1) : min(openIndex, list.threads.count - 1)
                selectedRow = list.threads[i].rowKey
            }
        }

        let from = store.discardedRole(ofView: list.query.view)
        let messageList = list.isMessageList
        let l = list
        Task {
            do {
                let result = try await store.run(commands, ids: commandIds, view: from)
                onResult?(result)
                // A message list can't follow every change itself: it is read again.
                if messageList { l.refreshSoon() }
            } catch {
                toasts.show(String(localized: "Couldn’t change the conversation: \(error.localizedDescription)"))
                await l.refresh()
            }
        }
        // Undone or redone from the undo manager: the opposite goes on the other stack.
        if let inverse, !inverse.isEmpty, let um = undoManager, um.isUndoing || um.isRedoing {
            let name = um.isUndoing ? um.undoActionName : um.redoActionName
            registerUndo(inverse, name: name)
            return
        }
        guard let note else { return }
        finished += 1
        if let inverse, !inverse.isEmpty {
            registerUndo(inverse, name: note)
            toasts.show(note) { [weak self] in self?.undoLast(inverse, name: note) }
        } else {
            toasts.show(note)
        }
    }

    private func registerUndo(_ inverse: [MailCommand], name: String) {
        guard let um = undoManager else { return }
        um.registerUndo(withTarget: self) { m in
            MainActor.assumeIsolated { m.act(inverse) }
        }
        um.setActionName(name)
    }

    /// The toast's Undo: through the undo manager when the action is still on top of it, so
    /// shake and ⌘Z don't take it back a second time.
    private func undoLast(_ inverse: [MailCommand], name: String) {
        if let um = undoManager, um.canUndo, um.undoActionName == name {
            um.undo()
        } else {
            act(inverse)
        }
    }

    /// ⌘Z, "z", shake: the last mail action back.
    func undo() {
        guard let um = undoManager, um.canUndo else {
            toasts.show(String(localized: "Nothing to undo"))
            return
        }
        let name = um.undoActionName
        um.undo()
        toasts.show(name.isEmpty ? String(localized: "Undone") : String(localized: "Undone: \(name)"))
    }

    // MARK: Keyboard navigation

    /// j / k: the next or previous row of the list (a message with conversations off).
    func openNext(_ step: Int) {
        let keys = list.threads.map(\.rowKey)
        guard !keys.isEmpty else { return }
        guard openThread != nil, let key = selectedRow, let i = keys.firstIndex(of: key) else {
            selectedRow = step > 0 ? keys.first : keys.last
            return
        }
        let j = min(max(i + step, 0), keys.count - 1)
        selectedRow = keys[j]
        if j >= keys.count - 5 { Task { await list.loadMore() } }
    }

    /// The rows an action from the keyboard applies to: the open one.
    var current: Set<ID> { openThread.map { actionRows(of: $0) } ?? [] }

    /// The newest message in the open conversation that isn't a draft (Reply from the keyboard).
    var lastMessage: Message? { detail?.messages.last(where: { !$0.isDraft }) }

    private func note(_ ids: Set<ID>, _ one: String, _ many: (Int) -> String) -> String {
        ids.count == 1 ? one : many(ids.count)
    }

    private func nonEmpty(_ c: MailCommand?) -> [MailCommand] { c.map { [$0] } ?? [] }

    /// Message rows change at once (the Hub's answer and a fresh read follow): they leave a
    /// list they no longer belong in, or show their new state.
    private func applyToRows(_ commands: [MailCommand]) {
        guard list.isMessageList else { return }
        let v = view
        let keeps = v == "all" || v == "search" || v == "starred" || v.hasPrefix("tag:")
        for c in commands {
            switch c {
            case .messageMarkRead(let m, let read):
                list.update(Set(m)) { $0.unreadCount = read ? 0 : 1 }
            case .messageFlag(let m, let flagged):
                if !flagged && v == "starred" { list.remove(Set(m)) }
                list.update(Set(m)) {
                    $0.flagged = flagged
                    if !flagged { $0.flagColor = nil; $0.flagDueAt = nil }
                }
            case .messageTrash(let m), .messageSpam(let m, true):
                if v != "all" && v != "search" { list.remove(Set(m)) }
            case .messageArchive(let m), .messageMove(let m, _):
                if !keeps { list.remove(Set(m)) }
            case .messageMoveToInbox(let m), .messageSpam(let m, false):
                if v != "inbox" && !keeps { list.remove(Set(m)) }
            case .color(let t, let color):
                list.update(Set(t)) { $0.color = color }
            case .markSafe(let t, let safe):
                let keys = list.threads.filter { t.contains($0.id) }.map(\.rowKey)
                if safe { list.update(Set(keys)) { $0.risk = nil } } else { list.refreshSoon() }
            case .flagWith(let t, let color, let due):
                list.update(Set(t)) {
                    $0.flagged = true
                    if let color { $0.flagColor = color }
                    switch due {
                    case .keep: break
                    case .clear: $0.flagDueAt = nil
                    case .at(let d): $0.flagDueAt = d
                    }
                }
            default: break
            }
        }
    }

    func archive(_ ids: Set<ID>) {
        let (m, t) = split(ids)
        act(nonEmpty(m.isEmpty ? nil : .messageArchive(messageIds: m)) + nonEmpty(t.isEmpty ? nil : .archive(threadIds: t)),
            note: m.isEmpty ? note(ids, String(localized: "Archived"), { String(localized: "Archived \($0) conversations") })
                : note(ids, String(localized: "Archived"), { String(localized: "Archived \($0) messages") }))
    }

    func moveToInbox(_ ids: Set<ID>) {
        let (m, t) = split(ids)
        let spam = view == "spam"
        var cmds: [MailCommand] = []
        if !m.isEmpty { cmds.append(spam ? .messageSpam(messageIds: m, spam: false) : .messageMoveToInbox(messageIds: m)) }
        if !t.isEmpty { cmds.append(spam ? .spam(threadIds: t, spam: false) : .moveToInbox(threadIds: t)) }
        act(cmds, note: String(localized: "Moved to Inbox"))
    }

    func trash(_ ids: Set<ID>) {
        if view == "trash" || view == "spam" {
            confirmDelete = ids
            return
        }
        let (m, t) = split(ids)
        act(nonEmpty(m.isEmpty ? nil : .messageTrash(messageIds: m)) + nonEmpty(t.isEmpty ? nil : .trash(threadIds: t)),
            note: m.isEmpty ? note(ids, String(localized: "Moved to Trash"), { String(localized: "Trashed \($0) conversations") })
                : note(ids, String(localized: "Moved to Trash"), { String(localized: "Moved \($0) messages to Trash") }))
    }

    func deleteForever(_ ids: Set<ID>) {
        act([.delete(threadIds: conversations(ids))])
        toasts.show(String(localized: "Deleted forever"))
    }

    /// Everything in Trash or Spam (of the mailbox on screen), for good. Not undoable.
    func empty(_ v: String) {
        let l = list
        let mailbox = query.mailbox
        selectedRow = nil
        Task {
            do {
                let r = try await store.run([.viewEmpty(view: v, mailbox: mailbox)])
                let n = r.results.first?.data?["count"]?.intValue
                if let n {
                    toasts.show(n == 1 ? String(localized: "Deleted 1 conversation forever") : String(localized: "Deleted \(n) conversations forever"))
                } else {
                    toasts.show(v == "spam" ? String(localized: "Spam emptied") : String(localized: "Trash emptied"))
                }
                await l.refresh()
                await store.pull()
            } catch {
                toasts.show(v == "spam" ? String(localized: "Couldn’t empty Spam. \(error.localizedDescription)")
                    : String(localized: "Couldn’t empty the Trash. \(error.localizedDescription)"))
            }
        }
    }

    func spam(_ ids: Set<ID>) {
        let notSpam = view == "spam"
        let (m, t) = split(ids)
        act(nonEmpty(m.isEmpty ? nil : .messageSpam(messageIds: m, spam: !notSpam)) + nonEmpty(t.isEmpty ? nil : .spam(threadIds: t, spam: !notSpam)),
            note: notSpam ? String(localized: "Moved to Inbox") : String(localized: "Moved to Spam"))
    }

    /// Dropped on Spam: the rows go there, whatever list is on screen.
    func markSpam(_ keys: Set<ID>) {
        let (m, t) = split(keys)
        act(nonEmpty(m.isEmpty ? nil : .messageSpam(messageIds: m, spam: true)) + nonEmpty(t.isEmpty ? nil : .spam(threadIds: t, spam: true)),
            note: String(localized: "Moved to Spam"))
    }

    /// Dropped on Starred.
    func star(_ keys: Set<ID>) {
        let (m, t) = split(keys)
        act(nonEmpty(m.isEmpty ? nil : .messageFlag(messageIds: m, flagged: true)) + nonEmpty(t.isEmpty ? nil : .flag(threadIds: t, flagged: true)),
            note: String(localized: "Starred"))
    }

    /// Asks first: the message moves to Spam and, for Microsoft mailboxes or with a report
    /// address set, is reported too.
    func askReportPhishing(_ ids: Set<ID>) {
        let microsoft = ids.compactMap(thread).contains { t in t.mailboxIds.contains { store.mailbox($0)?.provider == "microsoft" } }
        Task {
            let address = (try? await store.api.settingsDocument())?.account.phishingReportAddress ?? ""
            confirmPhishing = PhishingReport(ids: ids, reported: microsoft || !address.trimmingCharacters(in: .whitespaces).isEmpty)
        }
    }

    /// Like Spam afterwards: it leaves the list, and Undo brings it back from Spam.
    func reportPhishing(_ ids: Set<ID>) {
        act([.reportPhishing(threadIds: conversations(ids))], note: String(localized: "Reported as phishing"))
    }

    func toggleNotifyReplies(_ ids: Set<ID>) {
        let threads = ids.compactMap(thread).filter { !$0.muted }
        guard !threads.isEmpty else { return }
        let on = !threads.allSatisfy(\.notifyReplies)
        act([.notifyReplies(threadIds: threads.map(\.id), notifyReplies: on)],
            note: on ? String(localized: "You’ll be notified about replies") : String(localized: "No more notifications for replies"))
    }

    func setRead(_ ids: Set<ID>, _ read: Bool) {
        markReadTask?.cancel()
        let (m, t) = split(ids)
        act(nonEmpty(m.isEmpty ? nil : .messageMarkRead(messageIds: m, read: read)) + nonEmpty(t.isEmpty ? nil : .markRead(threadIds: t, read: read)),
            note: read ? String(localized: "Marked as read") : String(localized: "Marked as unread"))
    }

    func toggleRead(_ ids: Set<ID>) {
        setRead(ids, ids.compactMap(thread).contains(where: \.isUnread))
    }

    func toggleFlag(_ ids: Set<ID>) {
        let flag = !ids.compactMap(thread).allSatisfy(\.flagged)
        let (m, t) = split(ids)
        if !m.isEmpty {
            act([.messageFlag(messageIds: m, flagged: flag)] + nonEmpty(t.isEmpty ? nil : .flag(threadIds: t, flagged: flag)),
                note: flag ? note(ids, String(localized: "Flagged"), { String(localized: "Flagged \($0) messages") })
                    : note(ids, String(localized: "Unflagged"), { String(localized: "Unflagged \($0) messages") }))
            return
        }
        act([.flag(threadIds: t, flagged: flag)], note: flag ? String(localized: "Starred") : String(localized: "Unstarred"))
    }

    /// A coloured flag on the conversations (their colour changes, the due date stays).
    func flag(_ ids: Set<ID>, color: Int) {
        act([.flagWith(threadIds: conversations(ids), color: color, due: .keep)], note: String(localized: "Flagged \(FlagColors.name(color))"))
    }

    /// The row colour in the mail list; nil takes it off.
    func color(_ ids: Set<ID>, _ color: Int?) {
        act([.color(threadIds: conversations(ids), color: color)],
            note: color.map { String(localized: "Colored \(FlagColors.name($0))") } ?? String(localized: "Color removed"))
    }

    /// Flags the conversations with a due date, or takes the due date away (the flag stays).
    func setDue(_ ids: Set<ID>, _ due: MailCommand.Due) {
        let note: String = switch due {
        case .at(let d): String(localized: "Due \(MailDate.long(d))")
        default: String(localized: "Due date removed")
        }
        act([.flagWith(threadIds: conversations(ids), color: nil, due: due)], note: note)
    }

    func togglePin(_ ids: Set<ID>) {
        let pin = !ids.compactMap(thread).allSatisfy(\.pinned)
        act([.pin(threadIds: conversations(ids), pinned: pin)], note: pin ? String(localized: "Pinned") : String(localized: "Unpinned"))
    }

    func toggleMute(_ ids: Set<ID>) {
        let mute = !ids.compactMap(thread).allSatisfy(\.muted)
        let threads = conversations(ids)
        if mute {
            act([.mute(threadIds: threads, muted: true), .archive(threadIds: threads)], note: String(localized: "Muted. New replies skip your Inbox."))
        } else {
            act([.mute(threadIds: threads, muted: false)], note: String(localized: "Unmuted"))
        }
    }

    func snooze(_ ids: Set<ID>, until: Date?) {
        act([.snooze(threadIds: conversations(ids), until: until)], note: until.map { String(localized: "Snoozed until \(MailDate.long($0))") } ?? String(localized: "Back in your Inbox"))
    }

    func followUp(_ ids: Set<ID>, at: Date?) {
        act([.followUp(threadIds: conversations(ids), at: at)], note: at.map { String(localized: "Follow-up set for \(MailDate.long($0))") } ?? String(localized: "Follow-up removed"))
    }

    func tag(_ ids: Set<ID>, _ tagId: ID, add: Bool) {
        act([.tag(threadIds: conversations(ids), tagId: tagId, add: add)])
    }

    func move(_ ids: Set<ID>, to folder: Folder) {
        guard !ids.isEmpty else { return }
        FolderModel.rememberMoveTarget(folder.id)
        let (m, t) = split(ids)
        var cmds: [MailCommand] = []
        if !m.isEmpty {
            let c: MailCommand = switch folder.role {
            case .inbox: .messageMoveToInbox(messageIds: m)
            case .archive: .messageArchive(messageIds: m)
            case .trash: .messageTrash(messageIds: m)
            case .spam: .messageSpam(messageIds: m, spam: true)
            default: .messageMove(messageIds: m, folderId: folder.id)
            }
            cmds.append(c)
        }
        if !t.isEmpty {
            let (c, across) = FolderModel.moveCommand(t.sorted(), to: folder, threads: t.compactMap(thread))
            cmds.append(c)
            if across && m.isEmpty {
                // Another mailbox: the Hub copies the mail there and puts the originals in the trash. No undo for that.
                act(cmds)
                let mailbox = store.mailbox(folder.mailboxId)?.title ?? ""
                toasts.show(String(localized: "Moving to \(folder.title) in \(mailbox). The originals go to the trash."))
                finished += 1
                return
            }
        }
        act(cmds, note: String(localized: "Moved to \(folder.title)"))
    }

    /// Dropped on a mailbox row: that mailbox's inbox (not the conversations' own inbox).
    func moveToInbox(_ ids: Set<ID>, of mailbox: Mailbox) {
        guard !ids.isEmpty else { return }
        let elsewhere = ids.compactMap(thread).contains { !$0.mailboxIds.contains(mailbox.id) }
        if elsewhere, let inbox = store.folders.first(where: { $0.mailboxId == mailbox.id && $0.role == .inbox }) {
            move(ids, to: inbox)
        } else {
            moveToInbox(ids)
        }
    }

    /// A swipe on a row (`t.rowKey`).
    func perform(_ action: String, on t: ThreadSummary) {
        let key = t.rowKey
        switch action {
        case "archive": t.inInbox ? archive([key]) : moveToInbox([key])
        case "trash": trash([key])
        case "read": toggleRead([key])
        case "flag": toggleFlag([key])
        case "snooze": picker = .snooze([key])
        default: break
        }
    }

    // MARK: List order and quick filters

    /// Sorts every list (a synced setting). A new sort starts in its natural order.
    func sort(by: ListSort, order: ListOrder? = nil) {
        let s = store.settings
        let o = order ?? (by == s.sortBy ? s.sortOrder : by.naturalOrder)
        guard by != s.sortBy || o != s.sortOrder else { return }
        Task {
            do {
                try await store.updateAccount(SettingsPatch(account: ["sortBy": .string(by.rawValue), "sortOrder": .string(o.rawValue)])) {
                    $0.sortBy = by
                    $0.sortOrder = o
                }
            } catch {
                toasts.show(String(localized: "That couldn’t be saved: \(error.localizedDescription)"))
            }
        }
    }

    // MARK: Columns

    var hasColumns: Bool { store.has("listColumns") }
    /// The column layout is chosen and this device can show it.
    var showsColumns: Bool { ColumnList.available && hasColumns && store.settings.listLayout == .columns }

    func setListLayout(_ layout: ListLayout) {
        saveSetting(["listLayout": .string(layout.rawValue)]) { $0.listLayout = layout }
    }

    /// Where an open message goes in the column layout: beside the list, below it, or in its place.
    func setReadingPane(_ pane: String) {
        saveSetting(["readingPane": .string(pane)]) { $0.readingPane = pane }
    }

    func setColumns(_ columns: [ListColumn]) {
        saveSetting(["listColumns": ColumnLayout.value(columns)]) { $0.listColumns = columns }
    }

    private func saveSetting(_ patch: [String: JSONValue], _ apply: @escaping (inout AccountSettings) -> Void) {
        Task {
            do {
                try await store.updateAccount(SettingsPatch(account: patch), apply: apply)
            } catch {
                toasts.show(String(localized: "That couldn’t be saved: \(error.localizedDescription)"))
            }
        }
    }

    // MARK: Fake-mail warnings

    /// "This is safe": takes the warning off (Undo puts it back).
    func markSafe(_ threadId: ID) {
        act([.markSafe(threadIds: [threadId], safe: true)], note: String(localized: "Marked as safe"))
    }

    func isOwn(_ email: String) -> Bool {
        store.mailboxes.contains { $0.email.caseInsensitiveCompare(email) == .orderedSame }
            || store.identities.contains { $0.email.caseInsensitiveCompare(email) == .orderedSame }
    }

    func checkWithAI(_ message: Message, in detail: ThreadDetailStore) {
        guard !checkingAI.contains(message.id) else { return }
        checkingAI.insert(message.id)
        Task {
            defer { checkingAI.remove(message.id) }
            do {
                let check = try await store.api.aiCheck(messageId: message.id)
                detail.setAiCheck(check, of: message.id)
                await detail.load()
                await list.refresh()
                if check.verdict == .legit { toasts.show(check.quietLine) }
            } catch {
                toasts.show(String(localized: "Couldn't check with AI: \(error.localizedDescription)"))
            }
        }
    }

    func toggle(_ f: QuickFilter) {
        if filters.contains(f) { filters.remove(f) } else { filters.insert(f) }
    }

    // MARK: Compose

    /// Shows a message to write (nil: closes the editor for something else). A message being
    /// written is saved first; when it can't be, it stays and the new one waits.
    func present(_ request: ComposeRequest?) {
        guard let current = composing, let writing = ComposeModel.showing(current.id) else {
            composing = request
            return
        }
        Task {
            guard let closed = await writing.makeWay() else {
                heldCompose = request
                if request != nil { toasts.show(String(localized: "Close this message first; the new one opens then.")) }
                return
            }
            if case .saved = closed { toasts.show(String(localized: "Saved to Drafts")) }
            composing = request
        }
    }

    /// The editor closed: what waited for it opens.
    func composeClosed() {
        guard let held = heldCompose else { return }
        heldCompose = nil
        composing = held
    }

    func compose() {
        // A new message from the mailbox on screen, when one is.
        var identity: ID?
        if case .mailbox(let id) = shown { identity = store.identities.first { $0.mailboxId == id }?.id }
        present(.new(identityId: identity))
    }

    func reply(_ mode: ReplyMode, to message: Message) {
        composing = ComposeRequest(kind: .reply(mode: mode, messageId: message.id, threadId: message.threadId))
    }

    /// Everything from one person: a search, back in the list.
    func showMail(from email: String) {
        openThread = nil
        searchScope = .all
        searchText = "from:\(email)"
        submitSearch()
    }

    func open(draft: ID) {
        present(ComposeRequest(kind: .draft(id: draft)))
    }
}
