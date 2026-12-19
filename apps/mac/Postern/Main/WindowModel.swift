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
        .init(id: "archive", title: String(localized: "Archive"), symbol: "archivebox", counts: false),
        .init(id: "all", title: String(localized: "All Mail"), symbol: "tray.full", counts: false),
        .init(id: "spam", title: String(localized: "Junk"), symbol: "xmark.bin", counts: false),
        .init(id: "trash", title: String(localized: "Trash"), symbol: "trash", counts: false),
    ]

    static func named(_ id: String) -> SmartView? { all.first { $0.id == id } }
}

/// Pickers that open from an action (Snooze…, Move…, Tag…, Follow-up…).
enum PickerKind: Identifiable, Equatable {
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

    var ids: Set<ID> {
        switch self {
        case .snooze(let s), .followUp(let s), .move(let s), .tag(let s): s
        }
    }
}

/// Questions before an action that cannot be undone.
enum PendingConfirmation: Identifiable {
    case deleteForever(Set<ID>)
    case unsubscribe(ThreadSummary, Message)
    case block(String)

    var id: String {
        switch self {
        case .deleteForever: "delete"
        case .unsubscribe: "unsubscribe"
        case .block: "block"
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

    private(set) var list: ThreadListStore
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
    /// The reply being written under the open conversation.
    private(set) var inlineReply: ComposeModel?

    @ObservationIgnored weak var undoManager: UndoManager?
    @ObservationIgnored private var markReadTask: Task<Void, Never>?
    @ObservationIgnored private var suggestTask: Task<Void, Never>?

    init(store: MailStore, engineOrigin: String?, restore: SidebarItem? = nil) {
        self.store = store
        self.engineOrigin = engineOrigin
        let start = restore ?? .inbox
        sidebar = start
        list = ThreadListStore(store: store, query: ThreadQuery(view: "inbox"))
        let q = query
        if q != list.query { list = ThreadListStore(store: store, query: q) }
    }

    @ObservationIgnored private var started = false

    /// Loads the list. Called once the window appears (SwiftUI may build models it then drops).
    func start() {
        guard !started else { return }
        started = true
        let l = list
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
        detail?.close()
        markReadTask?.cancel()
    }

    // MARK: Query

    var query: ThreadQuery {
        var q: ThreadQuery
        switch sidebar ?? .inbox {
        case .view(let v): q = ThreadQuery(view: v)
        case .space(let id): q = ThreadQuery(view: "inbox", space: id)
        case .mailbox(let id): q = ThreadQuery(view: "inbox", mailbox: id)
        case .folder(let id): q = ThreadQuery(view: "folder:\(id)")
        case .tag(let id): q = ThreadQuery(view: "tag:\(id)")
        case .saved(let id): q = ThreadQuery(view: "saved:\(id)")
        case .drafts, .outbox, .attachments: q = ThreadQuery(view: "inbox")
        }
        if let s = activeSearch, !s.isEmpty {
            return ThreadQuery(view: "search", space: searchAllMail ? nil : q.space, mailbox: searchAllMail ? nil : q.mailbox, search: searchAllMail ? s : scoped(s))
        }
        if q.view == "inbox", store.settings.splitInbox { q.split = split }
        return q
    }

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

    private func rebuildList() {
        let q = query
        guard q != list.query else { return }
        list.close()
        list = ThreadListStore(store: store, query: q)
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
        list.threads.filter { selection.contains($0.id) }
    }

    private func selectionChanged() {
        markReadTask?.cancel()
        guard selection.count == 1, let id = selection.first else {
            closeDetail()
            return
        }
        if detail?.threadId == id { return }
        closeDetail()
        let summary = list.threads.first { $0.id == id }
        let d = ThreadDetailStore(store: store, threadId: id, summary: summary)
        detail = d
        Task { await d.load() }
        scheduleMarkRead(summary)
    }

    private func closeDetail() {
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
        let delay: Duration
        switch store.settings.markReadOnOpen {
        case .never: return
        case .immediately: delay = .milliseconds(150)
        case .delay: delay = .seconds(2)
        }
        markReadTask = Task { [weak self] in
            try? await Task.sleep(for: delay)
            guard !Task.isCancelled, let self, self.selection == [t.id] else { return }
            self.act([.markRead(threadIds: [t.id], read: true)], label: nil, undoable: false)
        }
    }

    func selectNext(_ delta: Int) {
        let ids = list.threads.map(\.id)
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
        selection = Set(list.threads.map(\.id))
    }

    /// Rows the list has on screen (rows report themselves as they appear and go), for Select Visible.
    @ObservationIgnored var visibleThreadIds = Set<ID>()
    /// Select All is loading the rest of the list first.
    var selectingAll = false

    /// The first n conversations, loading more pages when fewer are loaded.
    func selectFirst(_ n: Int) {
        Task {
            await list.loadPages(until: { self.list.threads.count >= n }, maxPages: 20)
            selection = Set(list.threads.prefix(n).map(\.id))
        }
    }

    /// The conversations on screen now.
    func selectVisible() {
        selection = Set(list.threads.map(\.id).filter { visibleThreadIds.contains($0) })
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
    private func threads(_ ids: Set<ID>) -> [ThreadSummary] {
        ids.compactMap { id in list.threads.first { $0.id == id } ?? (detail?.threadId == id ? detail?.thread : nil) ?? store.cachedThread(id) }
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
        act(commands, label: String(localized: "Marked all as read"), undoable: false)
    }

    func act(_ commands: [MailCommand], label: String?, undoable: Bool = true, note: String? = nil, onDone: (@MainActor () -> Void)? = nil) {
        let before = selection
        let ids = list.threads.map(\.id)
        let firstIndex = ids.firstIndex { before.contains($0) } ?? 0
        let inverse = undoable ? store.inverse(for: commands) : nil
        withAnimation(.snappy(duration: 0.25)) {
            store.applyOptimistic(commands)
        }
        // The open conversation left the list: go on as the setting says. A bulk action on
        // several conversations opens none of the rest (as on the web).
        if !before.isEmpty, !list.threads.contains(where: { before.contains($0.id) }), !isLocalList {
            let remaining = list.threads
            if remaining.isEmpty || before.count > 1 || store.settings.afterArchive == .list {
                selection = []
            } else {
                let i = store.settings.afterArchive == .previous ? max(0, firstIndex - 1) : min(firstIndex, remaining.count - 1)
                selection = [remaining[i].id]
            }
        }
        Task {
            do {
                try await store.run(commands)
            } catch {
                ToastCenter.shared.show(String(localized: "Couldn't change the conversation: \(error.localizedDescription)"))
                await list.refresh()
                return
            }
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
        withAnimation(.snappy(duration: 0.25)) { store.applyOptimistic(inverse) }
        Task {
            do { try await store.run(inverse) } catch {
                ToastCenter.shared.show(String(localized: "Couldn't undo: \(error.localizedDescription)"))
            }
            // Reopen what was open, once it is back in the list.
            try? await Task.sleep(for: .milliseconds(400))
            if reselect.count == 1, list.threads.contains(where: { reselect.contains($0.id) }) { selection = reselect }
        }
        ToastCenter.shared.show(String(localized: "Undone: \(label)"))
    }

    /// Undo for something that is not a command (send, discard): Edit ▸ Undo and Z.
    func registerExternalUndo(_ label: String, _ undo: @escaping @MainActor () async -> Void) {
        guard let um = undoManager else { return }
        um.registerUndo(withTarget: self) { _ in
            MainActor.assumeIsolated { Task { await undo() } }
        }
        um.setActionName(label)
    }

    func undo() {
        if let um = undoManager, um.canUndo { um.undo() } else { ToastCenter.shared.show(String(localized: "Nothing to undo")) }
    }

    private func count(_ ids: Set<ID>) -> Int { ids.count }

    private func plural(_ n: Int, _ one: String, _ many: String) -> String { n == 1 ? one : many }

    func archive(_ ids: Set<ID>? = nil) {
        let t = targets(ids)
        guard !t.isEmpty else { return }
        act([.archive(threadIds: Array(t))], label: String(localized: "Archive"),
            note: t.count == 1 ? String(localized: "Archived") : String(localized: "Archived \(t.count) conversations"))
    }

    func moveToInbox(_ ids: Set<ID>? = nil) {
        let t = targets(ids)
        guard !t.isEmpty else { return }
        let cmd: MailCommand = view == "spam" ? .spam(threadIds: Array(t), spam: false) : .moveToInbox(threadIds: Array(t))
        act([cmd], label: String(localized: "Move to Inbox"), note: String(localized: "Moved to Inbox"))
    }

    func trash(_ ids: Set<ID>? = nil) {
        let t = targets(ids)
        guard !t.isEmpty else { return }
        if inTrashOrSpam {
            confirmation = .deleteForever(t)
            return
        }
        act([.trash(threadIds: Array(t))], label: String(localized: "Move to Trash"),
            note: t.count == 1 ? String(localized: "Moved to Trash") : String(localized: "Moved \(t.count) conversations to Trash"))
    }

    func deleteForever(_ ids: Set<ID>) {
        act([.delete(threadIds: Array(ids))], label: nil, undoable: false)
        ToastCenter.shared.show(ids.count == 1 ? String(localized: "Deleted forever") : String(localized: "Deleted \(ids.count) conversations forever"))
    }

    func spam(_ ids: Set<ID>? = nil) {
        let t = targets(ids)
        guard !t.isEmpty else { return }
        let notSpam = view == "spam"
        act([.spam(threadIds: Array(t), spam: !notSpam)], label: notSpam ? String(localized: "Not Junk") : String(localized: "Move to Junk"),
            note: notSpam ? String(localized: "Moved to Inbox") : String(localized: "Moved to Junk"))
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
        act([.markRead(threadIds: Array(ids), read: read)], label: label,
            note: read ? String(localized: "Marked as read") : String(localized: "Marked as unread"))
        // Marking the open conversation unread closes it, so it stays unread.
        if !read, let d = detail, ids.contains(d.threadId) { selection = [] }
    }

    func toggleFlag(_ ids: Set<ID>? = nil) {
        let ts = threads(targets(ids))
        guard !ts.isEmpty else { return }
        let flag = !ts.allSatisfy(\.flagged)
        act([.flag(threadIds: ts.map(\.id), flagged: flag)], label: flag ? String(localized: "Star") : String(localized: "Unstar"),
            note: flag ? String(localized: "Starred") : String(localized: "Unstarred"))
    }

    func togglePin(_ ids: Set<ID>? = nil) {
        let ts = threads(targets(ids))
        guard !ts.isEmpty else { return }
        let pin = !ts.allSatisfy(\.pinned)
        act([.pin(threadIds: ts.map(\.id), pinned: pin)], label: pin ? String(localized: "Pin") : String(localized: "Unpin"),
            note: pin ? String(localized: "Pinned to the top of your Inbox") : String(localized: "Unpinned"))
    }

    func toggleMute(_ ids: Set<ID>? = nil) {
        let ts = threads(targets(ids))
        guard !ts.isEmpty else { return }
        let mute = !ts.allSatisfy(\.muted)
        if mute {
            act([.mute(threadIds: ts.map(\.id), muted: true), .archive(threadIds: ts.map(\.id))], label: String(localized: "Mute"),
                note: String(localized: "Muted. New replies skip your Inbox."))
        } else {
            act([.mute(threadIds: ts.map(\.id), muted: false)], label: String(localized: "Unmute"), note: String(localized: "Unmuted"))
        }
    }

    func snooze(_ ids: Set<ID>, until: Date?) {
        guard !ids.isEmpty else { return }
        if let until {
            act([.snooze(threadIds: Array(ids), until: until)], label: String(localized: "Snooze"),
                note: String(localized: "Snoozed until \(until.formatted(.dateTime.weekday(.abbreviated).day().month(.abbreviated).hour().minute()))"))
        } else {
            act([.snooze(threadIds: Array(ids), until: nil)], label: String(localized: "Unsnooze"), note: String(localized: "Back in your Inbox"))
        }
    }

    func followUp(_ ids: Set<ID>, at: Date?) {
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

    func move(_ ids: Set<ID>, to folder: Folder) {
        guard !ids.isEmpty else { return }
        FolderModel.rememberMoveTarget(folder.id)
        let known = ids.compactMap { id in list.threads.first { $0.id == id } ?? store.cachedThread(id) }
        let (cmd, across) = FolderModel.moveCommand(Array(ids).sorted(), to: folder, threads: known)
        if across {
            // Another mailbox: the Hub copies the mail there and puts the originals in the trash. No undo for that.
            act([cmd], label: nil, undoable: false)
            let mailbox = store.mailbox(folder.mailboxId)?.title ?? ""
            ToastCenter.shared.show(String(localized: "Moving to \(folder.name) in \(mailbox). The originals go to the trash."))
        } else {
            act([cmd], label: String(localized: "Move"), note: String(localized: "Moved to \(folder.name)"))
        }
    }

    /// Dropped on a mailbox row: that mailbox's inbox (not the conversations' own inbox).
    func moveToInbox(_ ids: Set<ID>, of mailbox: Mailbox) {
        guard !ids.isEmpty else { return }
        let known = ids.compactMap { id in list.threads.first { $0.id == id } ?? store.cachedThread(id) }
        let elsewhere = known.contains { !$0.mailboxIds.contains(mailbox.id) }
        if elsewhere, let inbox = store.folders.first(where: { $0.mailboxId == mailbox.id && $0.role == .inbox }) {
            move(ids, to: inbox)
        } else {
            moveToInbox(ids)
        }
    }

    func setTag(_ ids: Set<ID>, tag: Tag, add: Bool) {
        guard !ids.isEmpty else { return }
        act([.tag(threadIds: Array(ids), tagId: tag.id, add: add)], label: add ? String(localized: "Tag") : String(localized: "Remove Tag"),
            note: add ? String(localized: "Tagged “\(tag.name)”") : String(localized: "Removed “\(tag.name)”"))
    }

    func toggleTag(_ ids: Set<ID>, tag: Tag) {
        let ts = threads(ids)
        setTag(ids, tag: tag, add: !ts.allSatisfy { $0.tagIds.contains(tag.id) })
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

    func unsubscribe(_ t: ThreadSummary) {
        Task {
            do {
                let r = try await store.run([.unsubscribe(threadId: t.id)])
                let outcome = UnsubscribeOutcome(data: r.results.first?.data)
                if case .openPage(let url) = outcome { NSWorkspace.shared.open(url) }
                archive([t.id])
                ToastCenter.shared.show(Self.unsubscribeText(outcome, archived: true))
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
        compose(.init(kind: .draft(id: r.draftId)))
    }

    func go(to item: SidebarItem) {
        searchText = ""
        activeSearch = nil
        sidebar = item
    }
}
