import Observation
import PosternKit
import SwiftUI

/// A place in the sidebar.
enum SidebarItem: Hashable {
    case view(String)
    case space(ID)
    case mailbox(ID)
    case folder(ID)
    case tag(ID)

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

/// State of one mail window: where the user is, the list, the selection and the open conversation.
@MainActor
@Observable
final class WindowModel {
    let store: MailStore

    var sidebar: SidebarItem? = .inbox {
        didSet { if sidebar != oldValue { split = nil; rebuildList() } }
    }
    /// Split inbox section (InboxCategory raw value), nil = everything.
    var split: String? {
        didSet { if split != oldValue { rebuildList() } }
    }
    /// The search field's text; the list searches once it is submitted.
    var searchText = "" {
        didSet { if searchText.isEmpty, activeSearch != nil { activeSearch = nil } }
    }
    private(set) var activeSearch: String? {
        didSet { if activeSearch != oldValue { rebuildList() } }
    }
    var searchFocused = false

    private(set) var list: ThreadListStore
    var selection: Set<ID> = [] {
        didSet { if selection != oldValue { selectionChanged() } }
    }
    private(set) var detail: ThreadDetailStore?
    /// The last action's error, shown as an alert.
    var actionError: String?

    @ObservationIgnored private var markReadTask: Task<Void, Never>?

    init(store: MailStore) {
        self.store = store
        list = ThreadListStore(store: store, query: ThreadQuery(view: "inbox"))
        let l = list
        Task {
            await l.load()
            #if DEBUG
            // Development only: POSTERN_DEV_OPEN=<n> opens the n-th conversation of the inbox,
            // POSTERN_DEV_SIDEBAR=<view> starts in another list (screenshots without clicking).
            let env = ProcessInfo.processInfo.environment
            if let v = env["POSTERN_DEV_SIDEBAR"] {
                sidebar = .view(v)
                await list.load()
            }
            if let n = env["POSTERN_DEV_OPEN"].flatMap(Int.init), list.threads.indices.contains(n) {
                selection = [list.threads[n].id]
            }
            #endif
        }
    }

    func close() {
        list.close()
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
        }
        if let s = activeSearch, !s.isEmpty {
            // Search stays inside the chosen Space or mailbox; everything else searches all mail.
            return ThreadQuery(view: "search", space: q.space, mailbox: q.mailbox, search: s)
        }
        if q.view == "inbox", store.settings.splitInbox { q.split = split }
        return q
    }

    var showsSplitPicker: Bool { activeSearch == nil && query.view == "inbox" && store.settings.splitInbox }

    func submitSearch() {
        let s = searchText.trimmingCharacters(in: .whitespaces)
        activeSearch = s.isEmpty ? nil : s
    }

    private func rebuildList() {
        let q = query
        guard q != list.query else { return }
        list.close()
        list = ThreadListStore(store: store, query: q)
        selection = []
        let l = list
        Task { await l.load() }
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
        }
    }

    var subtitle: String {
        let n: Int
        switch sidebar ?? .inbox {
        case .view(let v): n = store.counts.unread(view: v)
        case .mailbox(let id): n = store.counts.mailboxes[id] ?? 0
        case .folder(let id): n = store.folder(id)?.unreadCount ?? 0
        case .tag(let id): n = store.counts.tags[id]?.unread ?? 0
        case .space: n = 0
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
            detail?.close()
            detail = nil
            return
        }
        if detail?.threadId == id { return }
        detail?.close()
        let summary = list.threads.first { $0.id == id }
        let d = ThreadDetailStore(store: store, threadId: id, summary: summary)
        detail = d
        Task { await d.load() }
        scheduleMarkRead(summary)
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
            await self.perform(.markRead(threadIds: [t.id], read: true))
        }
    }

    // MARK: Actions (Message menu, toolbar, context menu)

    var hasSelection: Bool { !selection.isEmpty }
    var canArchiveView: Bool { !["archive", "trash", "spam", "sent"].contains(query.view) }
    var canArchive: Bool { hasSelection && canArchiveView }
    var canTrash: Bool { hasSelection && query.view != "trash" }
    /// True when the selection holds unread mail (the read toggle then marks read).
    var selectionHasUnread: Bool { selectedThreads.contains { $0.isUnread } }
    var selectionAllFlagged: Bool { let s = selectedThreads; return !s.isEmpty && s.allSatisfy(\.flagged) }

    func archive(_ ids: Set<ID>? = nil) {
        let targets = ids ?? selection
        guard !targets.isEmpty else { return }
        removeAndAdvance(targets)
        Task { await perform(.archive(threadIds: Array(targets))) }
    }

    func trash(_ ids: Set<ID>? = nil) {
        let targets = ids ?? selection
        guard !targets.isEmpty else { return }
        removeAndAdvance(targets)
        Task { await perform(.trash(threadIds: Array(targets))) }
    }

    func toggleRead(_ ids: Set<ID>? = nil) {
        let targets = ids ?? selection
        let threads = list.threads.filter { targets.contains($0.id) }
        guard !threads.isEmpty else { return }
        let read = threads.contains { $0.isUnread }
        markReadTask?.cancel()
        list.update(targets) { $0.unreadCount = read ? 0 : max(1, $0.unreadCount) }
        if let d = detail, targets.contains(d.threadId) { d.update { $0.unreadCount = read ? 0 : max(1, $0.unreadCount) } }
        Task { await perform(.markRead(threadIds: Array(targets), read: read)) }
    }

    func toggleFlag(_ ids: Set<ID>? = nil) {
        let targets = ids ?? selection
        let threads = list.threads.filter { targets.contains($0.id) }
        guard !threads.isEmpty else { return }
        let flag = !threads.allSatisfy(\.flagged)
        list.update(targets) { $0.flagged = flag }
        if let d = detail, targets.contains(d.threadId) { d.update { $0.flagged = flag } }
        Task { await perform(.flag(threadIds: Array(targets), flagged: flag)) }
    }

    private func perform(_ command: MailCommand) async {
        do {
            try await store.run([command])
        } catch {
            actionError = error.localizedDescription
            await list.refresh()
        }
    }

    /// Takes threads out of the list and selects the next one, as Mail does after Archive.
    private func removeAndAdvance(_ ids: Set<ID>) {
        let threads = list.threads
        let firstIndex = threads.firstIndex { ids.contains($0.id) } ?? 0
        let remaining = threads.filter { !ids.contains($0.id) }
        list.remove(ids)
        if remaining.isEmpty {
            selection = []
        } else {
            selection = [remaining[min(firstIndex, remaining.count - 1)].id]
        }
    }

    func go(to item: SidebarItem) {
        searchText = ""
        activeSearch = nil
        sidebar = item
    }
}
