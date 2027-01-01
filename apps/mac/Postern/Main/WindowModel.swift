import AppKit
import Observation
import PosternKit
import SwiftUI

/// A place in the sidebar.
enum SidebarItem: Hashable, Codable {
    case view(String)
    case space(ID)
    case mailbox(ID)
    case folder(ID)
    case tag(ID)
    case drafts
    case outbox
    /// A saved search (split with placement "sidebar"): view "saved:<id>".
    case saved(ID)
    /// Every attachment across the mailboxes (not a conversation list).
    case attachments

    static let inbox = SidebarItem.view("inbox")
}

/// The built-in lists, in sidebar order.
struct SmartView: Identifiable {
    let id: String
    let title: String
    let symbol: String
    /// Show the unread count (protocol: inbox, starred, snoozed, followups, screener).
    let counts: Bool

    static let all: [SmartView] = [
        .init(id: "inbox", title: String(localized: "Inbox"), symbol: "tray", counts: true),
        .init(id: "starred", title: String(localized: "Starred"), symbol: "star", counts: true),
        .init(id: "snoozed", title: String(localized: "Snoozed"), symbol: "clock", counts: true),
        .init(id: "followups", title: String(localized: "Follow-Ups"), symbol: "arrowshape.turn.up.backward.badge.clock", counts: true),
        .init(id: "screener", title: String(localized: "Screener"), symbol: "person.crop.circle.badge.questionmark", counts: true),
        .init(id: "sent", title: String(localized: "Sent"), symbol: "paperplane", counts: false),
        .init(id: "archive", title: String(localized: "view.archive", defaultValue: "Archive"), symbol: "archivebox", counts: false),
        .init(id: "all", title: String(localized: "All Mail"), symbol: "tray.full", counts: false),
        .init(id: "spam", title: String(localized: "Junk"), symbol: "xmark.bin", counts: false),
        .init(id: "trash", title: String(localized: "view.trash", defaultValue: "Trash"), symbol: "trash", counts: false),
    ]

    static func named(_ id: String) -> SmartView? { all.first { $0.id == id } }
}

/// Pickers that open from an action (Snooze…, Move…, Tag…, Follow-up…).
enum PickerKind: Identifiable, Equatable {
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

    var ids: Set<ID> {
        switch self {
        case .snooze(let s), .followUp(let s), .move(let s), .tag(let s), .flagDue(let s): s
        }
    }
}

/// Questions before an action that cannot be undone.
enum PendingConfirmation: Identifiable {
    case deleteForever(Set<ID>)
    case unsubscribe(ThreadSummary, Message)
    case block(String)
    /// Report phishing: `reported` = the mail is also reported (Microsoft, or a report address).
    case reportPhishing(Set<ID>, reported: Bool)
    /// Empty Trash / Empty Junk: the view and how many conversations are in it (nil: more than loaded).
    case empty(view: String, count: Int?)
    /// Conversation clean up: move this many messages of the thread to Trash.
    case cleanUp(ID, Int)

    var id: String {
        switch self {
        case .deleteForever: "delete"
        case .unsubscribe: "unsubscribe"
        case .block: "block"
        case .reportPhishing: "phishing"
        case .empty: "empty"
        case .cleanUp: "cleanUp"
        }
    }
}

/// State of one mail window: where the user is, the list, the selection and the open
/// conversation, and every action on conversations (optimistic, undoable).
@MainActor
@Observable
final class WindowModel {
    /// The mail window in front: compose windows register "Undo Send" with it.
    static weak var active: WindowModel?

    let store: MailStore
    let engineOrigin: String?

    var sidebar: SidebarItem? = .inbox {
        didSet { if sidebar != oldValue { split = nil; rebuildList() } }
    }
    /// Split inbox section (split id), nil = everything.
    var split: String? {
        didSet { if split != oldValue { rebuildList() } }
    }
    /// One connected mailbox the smart views (Inbox, Starred, …) are narrowed to; nil = all accounts.
    var accountFilter: ID? {
        didSet { if accountFilter != oldValue { rebuildList() } }
    }
    /// The account menu over the list: smart views only, and only with more than one mailbox.
    var showsAccountMenu: Bool {
        guard store.mailboxes.count > 1, !isLocalList else { return false }
        if case .view = sidebar ?? .inbox { return true }
        return false
    }
    var searchText = "" {
        didSet {
            if searchText.isEmpty, activeSearch != nil { activeSearch = nil }
            scheduleSuggestions()
        }
    }
    private(set) var activeSearch: String? {
        didSet {
            if activeSearch != oldValue { rebuildList() }
            if let activeSearch { RecentSearches.remember(activeSearch); recentSearches = RecentSearches.list() }
        }
    }
    /// The last searches on this Mac, offered while the search field is empty.
    private(set) var recentSearches = RecentSearches.list()
    /// Top results and "Search on server" for the search on screen.
    private(set) var searchExtras: SearchExtras?
    /// Search stays in the current list ("This Mailbox") or covers all mail.
    var searchAllMail = false {
        didSet { if activeSearch != nil, searchAllMail != oldValue { rebuildList() } }
    }
    private(set) var suggestions: [SearchSuggestion] = []
    var searchFocused = false

    /// Quick filters (Unread, Flagged…): this window's own, kept while moving between places.
    var filters: Set<QuickFilter> = [] {
        didSet { if filters != oldValue { rebuildList() } }
    }

    private(set) var list: ThreadListStore
    /// Row keys: conversation ids, or message ids in message lists (conversations off).
    var selection: Set<ID> = [] {
        didSet {
            if !markChange {
                // A click, ⌘A or Esc ends marking with X; one row picked is where J / K go on from.
                if selection.count <= 1 { marking = false }
                if selection.count == 1 { cursor = selection.first }
            }
            if selection != oldValue { selectionChanged() }
        }
    }
    /// X marks conversations for a bulk action, as the web's checkboxes do: while marking, J / K
    /// move this cursor row and leave the marked ones alone.
    private(set) var cursor: ID?
    private(set) var marking = false
    @ObservationIgnored private var markChange = false
    /// The row drawn as the cursor (only while marking with X).
    var markingCursor: ID? { marking ? cursor : nil }
    private(set) var detail: ThreadDetailStore?
    var picker: PickerKind?
    /// New folder, rename or move a folder (FolderManagement.swift).
    var folderDialog: FolderDialog?
    /// The folder whose Delete Folder… question is showing.
    var folderToDelete: Folder?
    var confirmation: PendingConfirmation?
    var paletteShown = false
    var helpShown = false
    /// Mailbox ▸ Subscriptions: every mailing list and newsletter.
    var subscriptionsShown = false
    var sourceMessage: Message?
    /// Messages "Check with AI" is asking about right now.
    private(set) var checkingAI: Set<ID> = []
    /// The reply being written under the open conversation.
    private(set) var inlineReply: ComposeModel?
    /// "No reply yet" at the top of the Inbox.
    let nudges: NudgeStore

    @ObservationIgnored weak var undoManager: UndoManager?
    @ObservationIgnored private var detailTask: Task<Void, Never>?
    @ObservationIgnored private var markReadTask: Task<Void, Never>?
    @ObservationIgnored private var suggestTask: Task<Void, Never>?

    init(store: MailStore, engineOrigin: String?, restore: SidebarItem? = nil) {
        self.store = store
        self.engineOrigin = engineOrigin
        let start = restore ?? .inbox
        sidebar = start
        list = ThreadListStore(store: store, query: ThreadQuery(view: "inbox"))
        nudges = NudgeStore(store: store)
        let q = query
        if q != list.query { list = ThreadListStore(store: store, query: q) }
    }

    @ObservationIgnored private var started = false

    /// Loads the list. Called once the window appears (SwiftUI may build models it then drops).
    func start() {
        guard !started else { return }
        started = true
        QuickStepCenter.shared.attach(store.api)
        let l = list
        nudges.start()
        Task {
            await l.load()
            #if DEBUG
            let env = ProcessInfo.processInfo.environment
            if let v = env["POSTERN_DEV_SIDEBAR"] {
                sidebar = v == "drafts" ? .drafts : v == "outbox" ? .outbox : .view(v)
                await list.load()
            }
            if let n = env["POSTERN_DEV_OPEN"].flatMap(Int.init), list.threads.indices.contains(n) {
                selection = [list.threads[n].id]
            }
            if let script = env["POSTERN_DEV_SCRIPT"], !DevScript.started {
                DevScript.started = true
                await DevScript.run(script, model: self)
            }
            #endif
        }
    }

    func close() {
        list.close()
        searchExtras?.close()
        nudges.close()
        detailTask?.cancel()
        detail?.close()
        markReadTask?.cancel()
        if let r = inlineReply {
            inlineReply = nil
            Task { await r.closeAndKeep() }
        }
    }

    // MARK: Query

    var query: ThreadQuery {
        var q: ThreadQuery
        switch sidebar ?? .inbox {
        case .view(let v): q = ThreadQuery(view: v, mailbox: accountFilter.flatMap { store.mailbox($0) }?.id)
        case .space(let id): q = ThreadQuery(view: "inbox", space: id)
        case .mailbox(let id): q = ThreadQuery(view: "inbox", mailbox: id)
        case .folder(let id): q = ThreadQuery(view: "folder:\(id)")
        case .tag(let id): q = ThreadQuery(view: "tag:\(id)")
        case .saved(let id): q = ThreadQuery(view: "saved:\(id)")
        case .drafts, .outbox, .attachments: q = ThreadQuery(view: "inbox")
        }
        if let s = activeSearch, !s.isEmpty {
            q = ThreadQuery(view: "search", space: searchAllMail ? nil : q.space, mailbox: searchAllMail ? nil : q.mailbox, search: searchAllMail ? s : scoped(s))
        } else if q.view == "inbox", store.settings.splitInbox {
            q.split = split
        }
        let s = store.settings
        return q.withListPower(sort: s.sortBy, order: s.sortOrder, filters: filters, conversations: s.conversationView, hasCapability: hasListPower)
    }

    /// The Hub sorts, filters and lists single messages ("listPower").
    var hasListPower: Bool { store.has("listPower") }
    /// Conversations can have a row colour ("threadColor").
    var hasThreadColor: Bool { store.has("threadColor") }

    /// The Hub keeps the column layout ("listColumns").
    var hasColumns: Bool { store.has("listColumns") }
    var showsColumns: Bool { hasColumns && store.settings.listLayout == .columns }

    func setListLayout(_ layout: ListLayout) {
        guard layout != store.settings.listLayout else { return }
        updateSettings(SettingsPatch(account: ["listLayout": .string(layout.rawValue)])) { $0.listLayout = layout }
    }

    /// The table's columns and their order.
    func setColumns(_ columns: [ListColumn]) {
        updateSettings(SettingsPatch(account: ["listColumns": ColumnLayout.value(columns)])) { $0.listColumns = columns }
    }

    /// Where the open conversation goes: beside the list, under it, or in its place.
    var readingPane: String { store.settings.readingPane }

    func setReadingPane(_ pane: String) {
        guard pane != readingPane else { return }
        updateSettings(SettingsPatch(account: ["readingPane": .string(pane)])) { $0.readingPane = pane }
    }

    /// The list shows one row per message (conversations off).
    var messageMode: Bool { list.isMessageList }

    /// Date headers in this list.
    var showsDateGroups: Bool { DateGroups.shown(enabled: store.settings.dateGroups, sort: list.query.effectiveSort) }

    /// Search inside the current list, the way the web app scopes it (searchModel.ts).
    private func scoped(_ s: String) -> String {
        switch sidebar ?? .inbox {
        case .view(let v): return SearchQuery.scoped(s, view: v)
        case .folder(let id): return SearchQuery.scoped(s, view: "folder:\(id)", folderPath: store.folder(id)?.path)
        case .tag(let id): return SearchQuery.scoped(s, view: "tag:\(id)", tagName: store.tag(id)?.name)
        case .saved(let id): return SearchQuery.scoped(s, view: "saved:\(id)", savedQuery: savedSearch(id)?.query)
        default: return s
        }
    }

    /// The query a search runs with (scope included): what "Save Search" keeps.
    var effectiveSearch: String? { query.view == "search" ? query.search : nil }

    func savedSearch(_ id: ID) -> Split? { store.splits.first { $0.id == id } }

    var isLocalList: Bool { sidebar == .drafts || sidebar == .outbox || sidebar == .attachments }

    var showsSplitPicker: Bool { activeSearch == nil && query.view == "inbox" && store.settings.splitInbox && !isLocalList }

    func submitSearch() {
        let s = searchText.trimmingCharacters(in: .whitespaces)
        activeSearch = s.isEmpty ? nil : s
        // A request still on its way would open the list again over the results.
        suggestTask?.cancel()
        suggestions = []
    }

    func clearSearch() {
        searchText = ""
        activeSearch = nil
    }

    /// A filter chip changed the query: search again with it at once.
    func applySearch(_ q: String) {
        searchText = q.trimmingCharacters(in: .whitespaces)
        submitSearch()
    }

    func clearRecentSearches() {
        RecentSearches.clear()
        recentSearches = []
    }

    /// The operators new in this version, offered as their name is typed (the Hub suggests the rest).
    static let localOperators: [(insert: String, label: String)] = [
        ("body:", String(localized: "body: — only the message text")),
        ("has:pdf", String(localized: "has:pdf — PDF attached")),
        ("has:document", String(localized: "has:document — document attached")),
        ("has:spreadsheet", String(localized: "has:spreadsheet — spreadsheet attached")),
        ("has:presentation", String(localized: "has:presentation — presentation attached")),
        ("has:image", String(localized: "has:image — picture attached")),
    ]

    private func scheduleSuggestions() {
        suggestTask?.cancel()
        let q = searchText.trimmingCharacters(in: .whitespaces)
        guard q.count >= 1, q != activeSearch else { suggestions = []; return }
        let last = (searchText.split(separator: " ", omittingEmptySubsequences: false).last.map(String.init) ?? "").lowercased()
        let local = last.count >= 2 ? Self.localOperators.filter { $0.insert.hasPrefix(last) && $0.insert != last }
            .map { SearchSuggestion(kind: "operator", label: $0.label, insert: $0.insert) } : []
        suggestTask = Task { [weak self] in
            try? await Task.sleep(for: .milliseconds(140))
            guard let self, !Task.isCancelled else { return }
            let s = (try? await self.store.api.searchSuggestions(q)) ?? []
            let merged = local + s.filter { hub in !local.contains { $0.insert == hub.insert } }
            if !Task.isCancelled { self.suggestions = Array(merged.prefix(8)) }
        }
    }

    // MARK: Saved searches

    /// Saves the search on screen as a saved search in the sidebar.
    func saveSearch(named name: String) async {
        guard let q = effectiveSearch, !q.isEmpty else { return }
        do {
            let s = try await store.api.createSavedSearch(name: name, query: q)
            store.noteSplit(s)
            ToastCenter.shared.show(String(localized: "Saved “\(name)” to the sidebar"))
        } catch {
            ToastCenter.shared.show(String(localized: "Couldn't save the search: \(error.localizedDescription)"))
        }
    }

    func updateSavedSearch(_ id: ID, name: String? = nil, query: String? = nil, placement: String? = nil) async {
        do {
            let s = try await store.api.updateSavedSearch(id, name: name, query: query, placement: placement)
            store.noteSplit(s)
            if placement == "inbox" {
                if sidebar == .saved(id) { go(to: .inbox) }
                ToastCenter.shared.show(String(localized: "“\(s.name)” is now a tab in your Inbox"))
            } else if query != nil, sidebar == .saved(id) {
                await list.refresh()
            }
        } catch {
            ToastCenter.shared.show(String(localized: "Couldn't change the saved search: \(error.localizedDescription)"))
        }
    }

    func deleteSavedSearch(_ id: ID) async {
        do {
            try await store.api.deleteSplit(id)
            store.forgetSplit(id)
            if sidebar == .saved(id) { go(to: .inbox) }
        } catch {
            ToastCenter.shared.show(String(localized: "Couldn't delete the saved search: \(error.localizedDescription)"))
        }
    }

    /// Builds the list again when what it shows changed (a setting from another device, the sort).
    func syncList() { rebuildList() }

    private func rebuildList() {
        let q = query
        guard q != list.query else { return }
        list.close()
        list = ThreadListStore(store: store, query: q, replacing: isLocalList ? nil : list)
        selection = []
        let l = list
        if !isLocalList { Task { await l.load() } }
        searchExtras?.close()
        searchExtras = q.view == "search" ? SearchExtras(store: store, query: q) : nil
        if let x = searchExtras { Task { await x.loadTop() } }
        if sidebar == .drafts { Task { await store.refreshDrafts() } }
        if sidebar == .outbox { Task { await store.refreshOutbox() } }
    }

    func refresh() async {
        try? await store.api.checkMail()
        await store.pull()
        await list.refresh()
        await nudges.load()
    }

    // MARK: Titles

    var title: String {
        if let s = activeSearch { return String(localized: "Search: \(s)") }
        switch sidebar ?? .inbox {
        case .view(let v): return SmartView.named(v)?.title ?? v
        case .space(let id): return store.space(id)?.name ?? String(localized: "Space")
        case .mailbox(let id): return store.mailbox(id)?.title ?? String(localized: "Inbox")
        case .folder(let id): return store.folder(id)?.name ?? String(localized: "Folder")
        case .tag(let id): return store.tag(id)?.name ?? String(localized: "Tag")
        case .saved(let id): return savedSearch(id)?.name ?? String(localized: "Saved Search")
        case .drafts: return String(localized: "Drafts")
        case .outbox: return String(localized: "Scheduled")
        case .attachments: return String(localized: "Attachments")
        }
    }

    var subtitle: String {
        if activeSearch != nil { return "" }
        let n: Int
        switch sidebar ?? .inbox {
        case .view(let v): n = store.counts.unread(view: v)
        case .mailbox(let id): n = store.counts.mailboxes[id] ?? 0
        case .folder(let id): n = store.folder(id)?.unreadCount ?? 0
        case .tag(let id): n = store.counts.tags[id]?.unread ?? 0
        case .space(let id): n = store.spaceUnread[id] ?? 0
        case .saved(let id): n = store.counts.splits[id]?.unread ?? 0
        case .attachments: return ""
        case .drafts: return store.drafts.isEmpty ? "" : store.drafts.count == 1 ? String(localized: "1 draft") : String(localized: "\(store.drafts.count) drafts")
        case .outbox: return ""
        }
        return n > 0 ? String(localized: "\(n) unread") : ""
    }

    // MARK: Selection

    var selectedThreads: [ThreadSummary] {
        list.threads.filter { selection.contains($0.rowKey) }
    }

    /// The conversation a row key belongs to (a message row's conversation, else the key itself).
    func threadId(_ key: ID) -> ID { list.row(key)?.id ?? key }

    /// The conversations behind row keys, each once.
    func threadIds(_ keys: Set<ID>) -> [ID] {
        var seen = Set<ID>()
        return keys.map(threadId).filter { seen.insert($0).inserted }
    }

    /// The messages behind row keys in a message list (empty in conversation lists).
    func messageIds(_ keys: Set<ID>) -> [ID] {
        keys.compactMap { list.row($0)?.messageId }
    }

    private func selectionChanged() {
        markReadTask?.cancel()
        guard selection.count == 1, let key = selection.first else {
            closeDetail()
            return
        }
        let row = list.row(key)
        let id = row?.id ?? key
        // In Sent, a conversation opens at the user's own message.
        let sent = list.query.view == "sent" && row?.isMessageRow == false ? row?.sentMessageId : nil
        if detail?.threadId == id {
            detail?.focusMessageId = row?.messageId ?? sent
            if let row, row.isMessageRow { scheduleMarkRead(row) }
            return
        }
        closeDetail()
        // A message row's counts are its own: the conversation's summary comes with loading it.
        let summary = row?.isMessageRow == true ? store.cachedThread(id) : row
        let d = ThreadDetailStore(store: store, threadId: id, summary: summary)
        d.focusReplacesNewest = sent != nil
        d.focusMessageId = row?.messageId ?? sent
        detail = d
        detailTask = Task { await d.load() }
        scheduleMarkRead(row ?? summary)
    }

    private func closeDetail() {
        detailTask?.cancel()
        detailTask = nil
        detail?.close()
        detail = nil
        if let r = inlineReply {
            inlineReply = nil
            Task { await r.closeAndKeep() }
        }
    }

    /// Opening a conversation marks it read, as the account's "mark read on open" setting says.
    private func scheduleMarkRead(_ t: ThreadSummary?) {
        guard let t, t.isUnread else { return }
        let key = t.rowKey
        let delay: Duration
        switch store.settings.markReadOnOpen {
        case .never: return
        case .immediately: delay = .milliseconds(150)
        case .delay: delay = .seconds(2)
        }
        markReadTask = Task { [weak self] in
            try? await Task.sleep(for: delay)
            guard !Task.isCancelled, let self, self.selection == [key] else { return }
            if let m = t.messageId {
                self.act([.messageMarkRead(messageIds: [m], read: true)], label: nil, undoable: false)
            } else {
                self.act([.markRead(threadIds: [t.id], read: true)], label: nil, undoable: false)
            }
        }
    }

    func selectNext(_ delta: Int) {
        let ids = list.threads.map(\.rowKey)
        guard !ids.isEmpty else { return }
        if marking {
            let current = cursor.flatMap { ids.firstIndex(of: $0) }
            let next = current.map { max(0, min(ids.count - 1, $0 + delta)) } ?? (delta > 0 ? 0 : ids.count - 1)
            cursor = ids[next]
            if next >= ids.count - 3 { Task { await list.loadMore() } }
            return
        }
        let current = selection.count == 1 ? ids.firstIndex(of: selection.first!) : nil
        let next = current.map { max(0, min(ids.count - 1, $0 + delta)) } ?? (delta > 0 ? 0 : ids.count - 1)
        selection = [ids[next]]
        if next >= ids.count - 3 { Task { await list.loadMore() } }
    }

    /// X: marks or unmarks the cursor row (the open one at first) and keeps the others marked.
    func toggleMark() {
        guard !isLocalList else { return }
        let ids = list.threads.map(\.id)
        guard let row = cursor.flatMap({ ids.contains($0) ? $0 : nil }) ?? ids.first else { return }
        markChange = true
        defer { markChange = false }
        if !marking {
            marking = true
            cursor = row
            if selection.count > 1 { selection.insert(row) } else { selection = [row] }
            return
        }
        cursor = row
        if selection.contains(row) { selection.remove(row) } else { selection.insert(row) }
    }

    func selectAll() {
        selection = Set(list.threads.map(\.rowKey))
    }

    /// Rows the list has on screen (rows report themselves as they appear and go), for Select Visible.
    @ObservationIgnored var visibleThreadIds = Set<ID>()
    /// Select All is loading the rest of the list first.
    var selectingAll = false

    /// The first n conversations, loading more pages when fewer are loaded.
    func selectFirst(_ n: Int) {
        Task {
            await list.loadPages(until: { self.list.threads.count >= n }, maxPages: 20)
            selection = Set(list.threads.prefix(n).map(\.rowKey))
        }
    }

    /// The conversations on screen now.
    func selectVisible() {
        selection = Set(list.threads.map(\.rowKey).filter { visibleThreadIds.contains($0) })
    }

    /// Every conversation in this place: loads the rest of the list first (up to 100 pages).
    func selectEverything() {
        guard !selectingAll else { return }
        selectingAll = true
        Task {
            await list.loadPages(maxPages: 100)
            selectingAll = false
            selectAll()
        }
    }

    // MARK: Actions

    /// Targets: the given ids, else the selection.
    private func targets(_ ids: Set<ID>?) -> Set<ID> { ids ?? selection }
    /// The rows (or conversations) behind keys.
    func threads(_ ids: Set<ID>) -> [ThreadSummary] {
        ids.compactMap { id in list.row(id) ?? (detail?.threadId == id ? detail?.thread : nil) ?? store.cachedThread(id) }
    }

    var hasSelection: Bool { !selection.isEmpty && !isLocalList }
    private var view: String { query.view }
    var inTrashOrSpam: Bool { view == "trash" || view == "spam" }
    var canArchive: Bool { hasSelection && !["archive", "trash", "spam", "sent"].contains(view) }
    var canMoveToInbox: Bool { hasSelection && selectedThreads.contains { !$0.inInbox } }
    var canTrash: Bool { hasSelection && view != "trash" }
    var selectionHasUnread: Bool { selectedThreads.contains { $0.isUnread } }
    var selectionAllFlagged: Bool { let s = selectedThreads; return !s.isEmpty && s.allSatisfy(\.flagged) }
    var selectionAllPinned: Bool { let s = selectedThreads; return !s.isEmpty && s.allSatisfy(\.pinned) }
    var selectionAllMuted: Bool { let s = selectedThreads; return !s.isEmpty && s.allSatisfy(\.muted) }
    var selectionAllNotifyReplies: Bool { let s = selectedThreads; return !s.isEmpty && s.allSatisfy(\.notifyReplies) }
    /// "Notify me about replies" is not offered for muted conversations (muting wins).
    var canNotifyReplies: Bool { let s = selectedThreads; return hasSelection && !s.isEmpty && !s.contains(where: \.muted) }

    /// Applies commands at once (lists animate), sends them, offers Undo in the toast and in
    /// Edit ▸ Undo. Moves to the next conversation when the open one leaves the list.
    /// "Mark all as read" for the list on screen (nil where it isn't offered).
    var markAllReadCommands: [MailCommand]? {
        guard activeSearch == nil, !isLocalList else { return nil }
        let q = query
        return MarkAllRead.commands(for: q, viewCommand: store.hub?.has("viewMarkAllRead") ?? false,
                                    inboxFolders: store.folders.filter { $0.role == .inbox },
                                    spaceMailboxIds: q.space.flatMap { store.space($0)?.mailboxIds })
    }

    /// Reads every unread conversation of the list, or of one folder (a sidebar row's menu),
    /// not only the rows loaded so far.
    func markAllRead(folder: ID? = nil) {
        guard let commands = folder.map({ [MailCommand.folderMarkAllRead(folderId: $0)] }) ?? markAllReadCommands else { return }
        let shown = list.threads.filter { $0.isUnread && (folder == nil || $0.folderIds.contains(folder!)) }.map(\.id)
        if !shown.isEmpty { store.applyOptimistic([.markRead(threadIds: shown, read: true)]) }
        act(commands, label: nil, undoable: false, onResult: { [weak self] result in
            let unread = MailCommand.unreadAgain(result)
            ToastCenter.shared.show(String(localized: "Marked all as read"), stays: .seconds(15), undo: unread.isEmpty ? nil : { @MainActor [weak self] in
                self?.act(unread, label: nil, undoable: false)
                self?.list.refreshSoon()
            })
        })
    }

    func act(_ commands: [MailCommand], label: String?, undoable: Bool = true, note: String? = nil, animated: Bool = true, onDone: (@MainActor () -> Void)? = nil, onResult: (@MainActor (CommandBatchResult) -> Void)? = nil) {
        let before = selection
        let ids = list.threads.map(\.rowKey)
        let firstIndex = ids.firstIndex { before.contains($0) } ?? 0
        let commandIds = APIClient.commandIds(commands.count)
        let inverse = undoable ? store.inverse(for: commands, ids: commandIds) : nil
        let from = store.discardedRole(ofView: view)
        // A keyboard archive must also skip the list's implicit animation on changed row keys.
        var transaction = Transaction(animation: animated ? Motion.movement(.snappy(duration: 0.25)) : nil)
        transaction.disablesAnimations = !animated
        withTransaction(transaction) {
            store.applyOptimistic(commands)
            applyToMessageRows(commands)
        }
        // The open conversation left the list: go on as the setting says. A bulk action on
        // several conversations opens none of the rest (as on the web).
        if !before.isEmpty, !list.threads.contains(where: { before.contains($0.rowKey) }), !isLocalList {
            let remaining = list.threads
            if remaining.isEmpty || before.count > 1 || store.settings.afterArchive == .list {
                selection = []
            } else {
                let i = store.settings.afterArchive == .previous ? max(0, firstIndex - 1) : min(firstIndex, remaining.count - 1)
                selection = [remaining[i].rowKey]
            }
        }
        let refetch = commands.contains { !$0.isThreadCommand } && messageMode
        Task {
            do {
                let result = try await store.run(commands, ids: commandIds, view: from)
                onResult?(result)
            } catch {
                ToastCenter.shared.show(String(localized: "Couldn't change the conversation: \(error.localizedDescription)"))
                await list.refresh()
                return
            }
            if refetch { list.refreshSoon() }
            onDone?()
        }
        guard let label else { return }
        if let inverse, !inverse.isEmpty {
            registerUndo(label: label, inverse: inverse, redo: commands, reselect: before)
            ToastCenter.shared.show(note ?? label) { [weak self] in
                guard let self else { return }
                if let um = self.undoManager, um.canUndo { um.undo() } else { self.runUndo(inverse, label: label, reselect: before) }
            }
        } else {
            ToastCenter.shared.show(note ?? label)
        }
    }

    /// Message commands change message rows here at once (the store only knows conversations);
    /// the list is read again once the Hub has them.
    private func applyToMessageRows(_ commands: [MailCommand]) {
        guard messageMode else { return }
        let v = view
        for c in commands {
            switch c {
            case .messageMarkRead(let ids, let read): list.update(Set(ids)) { $0.unreadCount = read ? 0 : 1 }
            case .messageFlag(let ids, let flagged):
                list.update(Set(ids)) {
                    $0.flagged = flagged
                    if !flagged { $0.flagColor = nil; $0.flagDueAt = nil }
                }
            case .color(let ids, let color): list.update(Set(ids)) { $0.color = color }
            case .markSafe(let ids, let safe):
                let keys = list.threads.filter { ids.contains($0.id) }.map(\.rowKey)
                if safe { list.update(Set(keys)) { $0.risk = nil } } else { list.refreshSoon() }
            case .messageTrash(let ids): if v != "trash" { list.remove(Set(ids)) }
            case .messageArchive(let ids): if v == "inbox" { list.remove(Set(ids)) }
            case .messageMove(let ids, _): if v != "all" && v != "search" { list.remove(Set(ids)) }
            case .messageSpam(let ids, let spam): if spam != (v == "spam") { list.remove(Set(ids)) }
            case .messageMoveToInbox(let ids): if ["archive", "trash", "spam"].contains(v) || v.hasPrefix("folder:") { list.remove(Set(ids)) }
            default: break
            }
        }
    }

    private func registerUndo(label: String, inverse: [MailCommand], redo: [MailCommand], reselect: Set<ID>) {
        guard let um = undoManager else { return }
        um.registerUndo(withTarget: self) { m in
            MainActor.assumeIsolated {
                m.runUndo(inverse, label: label, reselect: reselect)
                // Redo: the original commands again.
                um.registerUndo(withTarget: m) { m2 in
                    MainActor.assumeIsolated { m2.act(redo, label: label) }
                }
                um.setActionName(label)
            }
        }
        um.setActionName(label)
    }

    private func runUndo(_ inverse: [MailCommand], label: String, reselect: Set<ID>) {
        Motion.animate(.snappy(duration: 0.25)) { store.applyOptimistic(inverse) }
        Task {
            do { try await store.run(inverse) } catch {
                ToastCenter.shared.show(String(localized: "Couldn't undo: \(error.localizedDescription)"))
            }
            if messageMode { await list.refresh() }
            // Reopen what was open, once it is back in the list.
            try? await Task.sleep(for: .milliseconds(400))
            if reselect.count == 1, list.threads.contains(where: { reselect.contains($0.rowKey) }) { selection = reselect }
        }
        ToastCenter.shared.show(String(localized: "Undone: \(label)"))
    }

    /// Undo for something that is not a command (send, discard): Edit ▸ Undo and Z.
    func registerExternalUndo(_ label: String, _ undo: @escaping @MainActor () async -> Void) {
        guard let um = undoManager else { return }
        um.registerUndo(withTarget: self) { _ in
            MainActor.assumeIsolated { _ = Task { await undo() } }
        }
        um.setActionName(label)
    }

    func undo() {
        if let um = undoManager, um.canUndo { um.undo() } else { ToastCenter.shared.show(String(localized: "Nothing to undo")) }
    }

    private func count(_ ids: Set<ID>) -> Int { ids.count }

    private func plural(_ n: Int, _ one: String, _ many: String) -> String { n == 1 ? one : many }

    /// Message rows of these keys (conversations off), or nil when the keys are conversations.
    private func messageTargets(_ keys: Set<ID>) -> [ID]? {
        guard messageMode else { return nil }
        let m = messageIds(keys)
        return m.isEmpty ? nil : m
    }

    func archive(_ ids: Set<ID>? = nil, animated: Bool = true) {
        let t = targets(ids)
        guard !t.isEmpty else { return }
        if let m = messageTargets(t) {
            act([.messageArchive(messageIds: m)], label: String(localized: "Archive"),
                note: m.count == 1 ? String(localized: "Archived") : String(localized: "Archived \(m.count) messages"), animated: animated)
            return
        }
        act([.archive(threadIds: threadIds(t))], label: String(localized: "Archive"),
            note: t.count == 1 ? String(localized: "Archived") : String(localized: "Archived \(t.count) conversations"), animated: animated)
    }

    func moveToInbox(_ ids: Set<ID>? = nil) {
        let t = targets(ids)
        guard !t.isEmpty else { return }
        if let m = messageTargets(t) {
            let cmd: MailCommand = view == "spam" ? .messageSpam(messageIds: m, spam: false) : .messageMoveToInbox(messageIds: m)
            act([cmd], label: String(localized: "Move to Inbox"), note: String(localized: "Moved to Inbox"))
            return
        }
        let cmd: MailCommand = view == "spam" ? .spam(threadIds: threadIds(t), spam: false) : .moveToInbox(threadIds: threadIds(t))
        act([cmd], label: String(localized: "Move to Inbox"), note: String(localized: "Moved to Inbox"))
    }

    func trash(_ ids: Set<ID>? = nil) {
        let t = targets(ids)
        guard !t.isEmpty else { return }
        if inTrashOrSpam {
            confirmation = .deleteForever(t)
            return
        }
        if let m = messageTargets(t) {
            act([.messageTrash(messageIds: m)], label: String(localized: "Move to Trash"), undoable: false,
                note: m.count == 1 ? String(localized: "Moved to Trash") : String(localized: "Moved \(m.count) messages to Trash"))
            return
        }
        act([.trash(threadIds: threadIds(t))], label: String(localized: "Move to Trash"),
            note: t.count == 1 ? String(localized: "Moved to Trash") : String(localized: "Moved \(t.count) conversations to Trash"))
    }

    /// Deletes for good (Trash and Junk only). In message lists the conversations of the rows go.
    func deleteForever(_ ids: Set<ID>) {
        let t = threadIds(ids)
        act([.delete(threadIds: t)], label: nil, undoable: false)
        ToastCenter.shared.show(t.count == 1 ? String(localized: "Deleted forever") : String(localized: "Deleted \(t.count) conversations forever"))
    }

    func spam(_ ids: Set<ID>? = nil) {
        let t = targets(ids)
        guard !t.isEmpty else { return }
        let notSpam = view == "spam"
        let label = notSpam ? String(localized: "Not Junk") : String(localized: "Move to Junk")
        let note = notSpam ? String(localized: "Moved to Inbox") : String(localized: "Moved to Junk")
        if let m = messageTargets(t) {
            act([.messageSpam(messageIds: m, spam: !notSpam)], label: label, note: note)
            return
        }
        act([.spam(threadIds: threadIds(t), spam: !notSpam)], label: label, note: note)
    }

    func toggleRead(_ ids: Set<ID>? = nil) {
        let t = targets(ids)
        let ts = threads(t)
        guard !ts.isEmpty else { return }
        setRead(t, read: ts.contains { $0.isUnread })
    }

    func setRead(_ ids: Set<ID>, read: Bool) {
        markReadTask?.cancel()
        let label = read ? String(localized: "Mark as Read") : String(localized: "Mark as Unread")
        let note = read ? String(localized: "Marked as read") : String(localized: "Marked as unread")
        if let m = messageTargets(ids) {
            act([.messageMarkRead(messageIds: m, read: read)], label: label, note: note)
        } else {
            act([.markRead(threadIds: threadIds(ids), read: read)], label: label, note: note)
        }
        // Marking the open conversation unread closes it, so it stays unread.
        if !read, let d = detail, ids.contains(where: { threadId($0) == d.threadId }) { selection = [] }
    }

    func toggleFlag(_ ids: Set<ID>? = nil) {
        let t = targets(ids)
        let ts = threads(t)
        guard !ts.isEmpty else { return }
        let flag = !ts.allSatisfy(\.flagged)
        let label = flag ? String(localized: "Star") : String(localized: "Unstar")
        let note = flag ? String(localized: "Starred") : String(localized: "Unstarred")
        if let m = messageTargets(t) {
            act([.messageFlag(messageIds: m, flagged: flag)], label: label, note: note)
            return
        }
        act([.flag(threadIds: threadIds(t), flagged: flag)], label: label, note: note)
    }

    /// Flags with a colour (nil: keep it) and/or a due date (Hubs with "listPower"). Flags belong
    /// to the whole conversation, in message lists too.
    func flag(_ ids: Set<ID>? = nil, color: Int?, due: MailCommand.Due, note: String) {
        let t = threadIds(targets(ids))
        guard !t.isEmpty else { return }
        act([.flagWith(threadIds: t, color: color, due: due)], label: String(localized: "Flag"), note: note)
        if messageMode { list.update(Set(t)) { $0.flagColor = color ?? $0.flagColor } }
    }

    /// The row colour in the mail list (Hubs with "threadColor"); nil takes it off.
    func color(_ ids: Set<ID>? = nil, _ color: Int?) {
        let t = threadIds(targets(ids))
        guard !t.isEmpty else { return }
        act([.color(threadIds: t, color: color)], label: String(localized: "Color"),
            note: color.map { String(localized: "Colored \(FlagColors.name($0))") } ?? String(localized: "Color removed"))
    }

    /// "This is safe": takes the warning off (Undo puts it back).
    func markSafe(_ threadId: ID) {
        act([.markSafe(threadIds: [threadId], safe: true)], label: String(localized: "This is safe"), note: String(localized: "Marked as safe"))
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
                if check.verdict == .legit { ToastCenter.shared.show(check.quietLine) }
            } catch {
                ToastCenter.shared.show(String(localized: "Couldn't check with AI: \(error.localizedDescription)"))
            }
        }
    }

    func togglePin(_ ids: Set<ID>? = nil) {
        let ts = threads(targets(ids))
        guard !ts.isEmpty else { return }
        let pin = !ts.allSatisfy(\.pinned)
        act([.pin(threadIds: threadIds(targets(ids)), pinned: pin)], label: pin ? String(localized: "Pin") : String(localized: "Unpin"),
            note: pin ? String(localized: "Pinned to the top of your Inbox") : String(localized: "Unpinned"))
    }

    func toggleMute(_ ids: Set<ID>? = nil) {
        let ts = threads(targets(ids))
        guard !ts.isEmpty else { return }
        let mute = !ts.allSatisfy(\.muted)
        let t = threadIds(targets(ids))
        if mute {
            act([.mute(threadIds: t, muted: true), .archive(threadIds: t)], label: String(localized: "Mute"),
                note: String(localized: "Muted. New replies skip your Inbox."))
        } else {
            act([.mute(threadIds: t, muted: false)], label: String(localized: "Unmute"), note: String(localized: "Unmuted"))
        }
    }

    func toggleNotifyReplies(_ ids: Set<ID>? = nil) {
        let ts = threads(targets(ids)).filter { !$0.muted }
        guard !ts.isEmpty else { return }
        let on = !ts.allSatisfy(\.notifyReplies)
        act([.notifyReplies(threadIds: ts.map(\.id), notifyReplies: on)],
            label: on ? String(localized: "Notify Me About Replies") : String(localized: "Stop Notifying"),
            note: on ? String(localized: "You’ll be notified about replies") : String(localized: "No more notifications for replies"))
    }

    /// Folder notifications switched here, until the change feed brings the folder back.
    private var folderNotify: [ID: Bool] = [:]

    func folderNotifies(_ f: Folder) -> Bool {
        let current = store.folders.first { $0.id == f.id }?.notify ?? f.notify
        return folderNotify[f.id] ?? current
    }

    /// PATCH /folders/{id} {notify}: new mail that lands in this folder notifies like inbox mail.
    func setFolderNotify(_ f: Folder, _ on: Bool) {
        folderNotify[f.id] = on
        Task {
            do {
                let saved = try await store.api.updateFolder(f.id, notify: on)
                folderNotify[f.id] = saved.notify
                ToastCenter.shared.show(on ? String(localized: "New mail in \(f.title) notifies you") : String(localized: "No notifications for \(f.title)"))
            } catch {
                folderNotify[f.id] = nil
                ToastCenter.shared.show(String(localized: "Couldn't change the folder: \(error.localizedDescription)"))
            }
        }
    }

    /// Asks first: it moves to Junk, and (Microsoft, or with a report address) reports it.
    func askReportPhishing(_ ids: Set<ID>? = nil) {
        let t = targets(ids)
        guard !t.isEmpty else { return }
        let boxes = Set(threads(t).flatMap(\.mailboxIds))
        let microsoft = store.mailboxes.contains { boxes.contains($0.id) && $0.provider == "microsoft" }
        Task {
            var address = ""
            if !microsoft, let doc = try? await store.api.settingsDocument() { address = doc.account.phishingReportAddress }
            confirmation = .reportPhishing(t, reported: microsoft || !address.trimmingCharacters(in: .whitespaces).isEmpty)
        }
    }

    func reportPhishing(_ ids: Set<ID>) {
        guard !ids.isEmpty else { return }
        act([.reportPhishing(threadIds: threadIds(ids))], label: String(localized: "Report Phishing"), note: String(localized: "Reported as phishing"))
    }

    func snooze(_ keys: Set<ID>, until: Date?) {
        let ids = threadIds(keys)
        guard !ids.isEmpty else { return }
        if let until {
            act([.snooze(threadIds: Array(ids), until: until)], label: String(localized: "Snooze"),
                note: String(localized: "Snoozed until \(until.formatted(.dateTime.weekday(.abbreviated).day().month(.abbreviated).hour().minute()))"))
        } else {
            act([.snooze(threadIds: Array(ids), until: nil)], label: String(localized: "Unsnooze"), note: String(localized: "Back in your Inbox"))
        }
    }

    func followUp(_ keys: Set<ID>, at: Date?) {
        let ids = threadIds(keys)
        guard !ids.isEmpty else { return }
        if let at {
            act([.followUp(threadIds: Array(ids), at: at)], label: String(localized: "Follow-Up"),
                note: String(localized: "Follow-up set for \(at.formatted(.dateTime.weekday(.abbreviated).day().month(.abbreviated).hour().minute())). You'll be reminded if nobody replies."))
        } else {
            act([.followUp(threadIds: Array(ids), at: nil)], label: String(localized: "Remove Follow-Up"), note: String(localized: "Follow-up removed"))
        }
    }

    /// The mailboxes the conversations belong to.
    func mailboxes(of ids: Set<ID>) -> Set<ID> {
        Set(threads(ids).flatMap(\.mailboxIds))
    }

    func move(_ keys: Set<ID>, to folder: Folder) {
        guard !keys.isEmpty else { return }
        FolderModel.rememberMoveTarget(folder.id)
        if let m = messageTargets(keys) {
            let cmd: MailCommand
            switch folder.role {
            case .inbox: cmd = .messageMoveToInbox(messageIds: m)
            case .archive: cmd = .messageArchive(messageIds: m)
            case .trash: cmd = .messageTrash(messageIds: m)
            case .spam: cmd = .messageSpam(messageIds: m, spam: true)
            default: cmd = .messageMove(messageIds: m, folderId: folder.id)
            }
            act([cmd], label: String(localized: "Move"), undoable: false, note: String(localized: "Moved to \(folder.title)"))
            return
        }
        let ids = threadIds(keys)
        let (cmd, across) = FolderModel.moveCommand(Array(ids).sorted(), to: folder, threads: threads(Set(ids)))
        if across {
            // Another mailbox: the Hub copies the mail there and puts the originals in the trash. No undo for that.
            act([cmd], label: nil, undoable: false)
            let mailbox = store.mailbox(folder.mailboxId)?.title ?? ""
            ToastCenter.shared.show(String(localized: "Moving to \(folder.title) in \(mailbox). The originals go to the trash."))
        } else {
            act([cmd], label: String(localized: "Move"), note: String(localized: "Moved to \(folder.title)"))
        }
    }

    /// Dropped on a mailbox row: that mailbox's inbox (not the conversations' own inbox).
    func moveToInbox(_ ids: Set<ID>, of mailbox: Mailbox) {
        guard !ids.isEmpty else { return }
        let elsewhere = threads(ids).contains { !$0.mailboxIds.contains(mailbox.id) }
        if elsewhere, let inbox = store.folders.first(where: { $0.mailboxId == mailbox.id && $0.role == .inbox }) {
            move(ids, to: inbox)
        } else {
            moveToInbox(ids)
        }
    }

    func setTag(_ keys: Set<ID>, tag: Tag, add: Bool) {
        let ids = threadIds(keys)
        guard !ids.isEmpty else { return }
        act([.tag(threadIds: Array(ids), tagId: tag.id, add: add)], label: add ? String(localized: "Tag") : String(localized: "Remove Tag"),
            note: add ? String(localized: "Tagged “\(tag.name)”") : String(localized: "Removed “\(tag.name)”"))
    }

    func toggleTag(_ ids: Set<ID>, tag: Tag) {
        let ts = threads(ids)
        setTag(ids, tag: tag, add: !ts.allSatisfy { $0.tagIds.contains(tag.id) })
    }

    /// 1–9: the n-th tag (in the sidebar's order) on or off for the selection.
    func toggleTag(number index: Int) {
        guard hasSelection else { return }
        guard store.tags.indices.contains(index) else {
            ToastCenter.shared.show(String(localized: "No tag \(index + 1) yet. Tags are numbered in the sidebar's order."))
            return
        }
        toggleTag(selection, tag: store.tags[index])
    }

    // MARK: List order, filters, Empty Trash

    /// Sorts the list (a synced setting): choosing another sort starts in its natural order.
    func setSort(_ sort: ListSort, order: ListOrder? = nil) {
        let s = store.settings
        let o = order ?? (sort == s.sortBy ? s.sortOrder : sort.naturalOrder)
        guard sort != s.sortBy || o != s.sortOrder else { return }
        updateSettings(SettingsPatch(account: ["sortBy": .string(sort.rawValue), "sortOrder": .string(o.rawValue)])) {
            $0.sortBy = sort
            $0.sortOrder = o
        }
    }

    /// A synced list setting changed from this window (date groups, preview lines, pictures).
    func updateSettings(_ patch: SettingsPatch, _ apply: @escaping (inout AccountSettings) -> Void) {
        Task {
            do {
                try await store.updateAccount(patch, apply: apply)
            } catch {
                ToastCenter.shared.show(String(localized: "That change wasn't saved. Try again."))
            }
            syncList()
        }
        syncList()
    }

    func toggleFilter(_ f: QuickFilter) {
        if filters.contains(f) { filters.remove(f) } else { filters.insert(f) }
    }

    /// Trash or Junk with something in it: Empty Trash / Empty Junk.
    var canEmpty: Bool { hasListPower && inTrashOrSpam && activeSearch == nil && !list.threads.isEmpty }

    func askToEmpty() {
        guard canEmpty else { return }
        confirmation = .empty(view: view, count: list.hasMore ? nil : Set(list.threads.map(\.id)).count)
    }

    /// Deletes everything in Trash or Junk (of this mailbox or Space) for good.
    func empty(_ v: String) {
        var mailbox = query.mailbox
        if mailbox == nil, let space = query.space { mailbox = store.space(space)?.mailboxIds.joined(separator: ",") }
        let trash = v == "trash"
        selection = []
        withAnimation(.snappy(duration: 0.25)) { list.remove(Set(list.threads.map(\.id))) }
        Task {
            do {
                let r = try await store.run([.viewEmpty(view: v, mailbox: mailbox)])
                let n = r.results.first?.data?["count"]?.intValue
                if let n {
                    ToastCenter.shared.show(n == 1 ? String(localized: "Deleted 1 conversation forever") : String(localized: "Deleted \(n) conversations forever"))
                } else {
                    ToastCenter.shared.show(trash ? String(localized: "Trash emptied") : String(localized: "Junk emptied"))
                }
            } catch {
                ToastCenter.shared.show(trash ? String(localized: "Couldn't empty the Trash: \(error.localizedDescription)")
                                              : String(localized: "Couldn't empty Junk: \(error.localizedDescription)"))
            }
            await list.refresh()
        }
    }

    func createTag(named name: String, for ids: Set<ID>) async {
        let palette = ["#e5484d", "#f76b15", "#ffc53d", "#30a46c", "#12a594", "#0090ff", "#3e63dd", "#8e4ec6", "#d6409f", "#8d8d86"]
        do {
            let t = try await store.api.createTag(name: name, color: palette[store.tags.count % palette.count])
            store.addTag(t)
            setTag(ids, tag: t, add: true)
        } catch {
            ToastCenter.shared.show(String(localized: "Couldn't create the tag: \(error.localizedDescription)"))
        }
    }

    // MARK: Message and sender actions

    func markUnreadFromHere(_ m: Message) {
        guard let d = detail else { return }
        let ids = d.messages.drop { $0.id != m.id }.filter { !$0.isDraft }.map(\.id)
        act([.messageMarkRead(messageIds: ids, read: false)], label: String(localized: "Mark as Unread"), note: String(localized: "Marked as unread"))
        selection = []
    }

    func trashMessage(_ m: Message) {
        guard let d = detail else { return }
        let only = d.messages.filter { !$0.isDraft }.count <= 1
        if only {
            trash([d.threadId])
        } else {
            act([.messageTrash(messageIds: [m.id])], label: nil, undoable: false)
            ToastCenter.shared.show(String(localized: "Message moved to Trash"))
            Task { await d.load() }
        }
    }

    func setVIP(_ email: String, _ vip: Bool) {
        act([.senderVIP(email: email, vip: vip)], label: vip ? String(localized: "Mark as VIP") : String(localized: "Remove VIP"),
            note: vip ? String(localized: "\(email) is a VIP") : String(localized: "\(email) is no longer a VIP"))
    }

    func block(_ email: String) {
        act([.senderBlock(email: email, blocked: true)], label: String(localized: "Block Sender"),
            note: String(localized: "Blocked \(email). Their mail goes to Junk from now on."))
    }

    func allowImages(_ key: String, message: Message) {
        act([.senderAllowImages(email: key, allow: true)], label: String(localized: "Always Load Images"),
            note: key.hasPrefix("@") ? String(localized: "Pictures from \(key.dropFirst()) will load") : String(localized: "Pictures from \(key) will load")) { [weak self] in
            // Other messages from the same sender or domain in this conversation load theirs too.
            self?.detail?.reloadBodiesForPictureSetting(from: key)
        }
        detail?.loadRemoteImages(message.id)
    }

    func screen(_ email: String, allow: Bool) {
        if allow {
            act([.senderScreen(email: email, decision: "allow")], label: nil, undoable: false)
            ToastCenter.shared.show(String(localized: "\(email) can now reach your Inbox"))
        } else {
            act([.senderScreen(email: email, decision: "block")], label: String(localized: "Screen Out"),
                note: String(localized: "Screened out \(email)"))
        }
    }

    func unsubscribe(_ t: ThreadSummary, archive archives: Bool) {
        Task {
            do {
                let r = try await store.run([.unsubscribe(threadId: t.id)])
                let outcome = UnsubscribeOutcome(data: r.results.first?.data)
                if case .openPage(let url) = outcome { NSWorkspace.shared.open(url) }
                if archives { archive([t.id]) }
                ToastCenter.shared.show(Self.unsubscribeText(outcome, archived: archives))
            } catch {
                ToastCenter.shared.show(String(localized: "Couldn't unsubscribe: \(error.localizedDescription)"))
            }
        }
    }

    /// What an unsubscribe did, honestly: only a web page leaves something to do.
    static func unsubscribeText(_ outcome: UnsubscribeOutcome, archived: Bool) -> String {
        switch outcome {
        case .done:
            archived ? String(localized: "Unsubscribed and archived") : String(localized: "Unsubscribed. You shouldn't get more mail from this list.")
        case .emailed(let to?):
            archived ? String(localized: "Unsubscribe email sent to \(to). Archived.") : String(localized: "Unsubscribe email sent to \(to). You shouldn't get more mail from this list.")
        case .emailed(nil):
            archived ? String(localized: "Unsubscribe email sent. Archived.") : String(localized: "Unsubscribe email sent. You shouldn't get more mail from this list.")
        case .openPage:
            String(localized: "The sender's unsubscribe page is open in your browser. Finish there.")
        }
    }

    // MARK: Subscriptions

    /// Archives everything from these lists that is still in the Inbox (undoable).
    func archiveAll(from subs: [Subscription]) {
        let ids = SubscriptionPlan(subs, .archive).archive
        guard !ids.isEmpty else {
            ToastCenter.shared.show(String(localized: "Nothing from here is in your Inbox."))
            return
        }
        act([.archive(threadIds: ids)], label: String(localized: "Archive"),
            note: ids.count == 1 ? String(localized: "Archived") : String(localized: "Archived \(ids.count) conversations"))
    }

    /// Blocks the senders of these lists: their mail goes to Junk from now on (undoable).
    func block(_ subs: [Subscription]) {
        let emails = SubscriptionPlan(subs, .block).block
        guard !emails.isEmpty else { return }
        act(emails.map { .senderBlock(email: $0, blocked: true) }, label: String(localized: "Block Sender"),
            note: emails.count == 1 ? String(localized: "Blocked \(emails[0]). Their mail goes to Junk from now on.")
                : String(localized: "Blocked \(emails.count) senders. Their mail goes to Junk from now on."))
    }

    /// Unsubscribes from each list that offers a way, one after another, and says how it went.
    /// Returns the ids of the lists that are unsubscribed now.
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
                if case .openPage(let url) = outcome { NSWorkspace.shared.open(url) } else { done.insert(s.id) }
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
            ToastCenter.shared.show(String(localized: "Couldn't unsubscribe: \(failed.joined(separator: " · "))"))
        } else if let last, !andArchive {
            ToastCenter.shared.show(targets.count == 1 ? Self.unsubscribeText(last, archived: false) : String(localized: "Unsubscribed from \(targets.count) lists."))
        }
        return done
    }

    func respond(_ m: Message, _ response: String) {
        Task {
            do {
                try await store.run([.inviteRespond(messageId: m.id, response: response)])
                let text = switch response {
                case "accepted": String(localized: "You're going")
                case "tentative": String(localized: "You replied Maybe")
                default: String(localized: "You declined")
                }
                ToastCenter.shared.show(text)
                await detail?.load()
            } catch {
                ToastCenter.shared.show(String(localized: "Couldn't send your answer: \(error.localizedDescription)"))
            }
        }
    }

    // MARK: Compose

    func compose(_ request: ComposeRequest) {
        ComposeRouter.shared.open(request)
    }

    /// Reply to the newest message (or `message`) of the open conversation, under it.
    func reply(_ mode: ReplyMode, to message: Message? = nil, inWindow: Bool = false) {
        guard let d = detail else { return }
        guard let m = message ?? d.messages.last(where: { !$0.isDraft }) else { return }
        let req = ComposeRequest(kind: .reply(mode: mode, messageId: m.id, threadId: d.threadId))
        if inWindow || mode == .forward {
            compose(req)
            return
        }
        if let r = inlineReply { Task { await r.closeAndKeep() } }
        let r = ComposeModel(store: store, request: req)
        inlineReply = r
        Task {
            await r.load()
            r.editor.focus()
        }
    }

    func endInlineReply() {
        inlineReply = nil
    }

    func popOutInlineReply() {
        guard let r = inlineReply else { return }
        inlineReply = nil
        if r.isSafeOnHub {
            r.handOver()
            compose(.init(kind: .draft(id: r.draftId)))
        } else {
            // Not saved, or files still uploading: the same composer moves into the window.
            ComposeModel.parked[r.copyKey] = r
            compose(.init(kind: .resume(key: r.copyKey)))
        }
    }

    func go(to item: SidebarItem) {
        searchText = ""
        activeSearch = nil
        sidebar = item
    }
}
