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
            split = nil; mailboxFilter = nil; searchText = ""; search = nil; searchAllMail = false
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
    /// New folder, rename or move a folder (FolderManagement.swift).
    var folderDialog: FolderDialog?
    /// The folder whose Delete Folder question is showing.
    var folderToDelete: Folder?
    var composing: ComposeRequest?
    /// Whose card is open, and from which message. Held here, not in the conversation:
    /// the conversation rebuilds as a message loads, which would close the card again.
    var personCard: PersonCard?
    var showingSettings = false
    /// Every mailing list and newsletter (Mailboxes ▸ Subscriptions).
    var showingSubscriptions = false
    var confirmDelete: Set<ID>?
    /// "Report phishing" waiting for its confirmation.
    var confirmPhishing: PhishingReport?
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
        case .view(let v): q = ThreadQuery(view: v)
        case .space(let id): q = ThreadQuery(view: "inbox", space: id)
        case .mailbox(let id): q = ThreadQuery(view: "inbox", mailbox: id)
        case .folder(let id): q = ThreadQuery(view: "folder:\(id)")
        case .tag(let id): q = ThreadQuery(view: "tag:\(id)")
        case .drafts, .scheduled: q = ThreadQuery(view: "inbox")
        }
        if let search {
            // Searching from a list searches that list (as on the web and the Mac), unless
            // "All Mail" is picked above the results.
            if searchAllMail { return ThreadQuery(view: "search", search: search) }
            return ThreadQuery(view: "search", space: q.space, mailbox: q.mailbox ?? (q.view == "inbox" ? mailboxFilter : nil),
                               search: SearchScope.scoped(search, scope: searchScope(q.view)))
        }
        if q.view == "inbox" {
            if let mailboxFilter { q.mailbox = mailboxFilter }
            if store.settings.splitInbox { q.split = split }
        }
        return q
    }

    var isSearching: Bool { search != nil }

    /// Search everywhere instead of in the list on screen.
    var searchAllMail = false { didSet { if search != nil, searchAllMail != oldValue { rebuild() } } }

    private func searchScope(_ view: String) -> String {
        SearchScope.scope(view: view, folderPath: { self.store.folder($0)?.path }, tagName: { self.store.tag($0)?.name })
    }

    /// The list a search is limited to, named for the scope bar (nil: it searches everything).
    var searchPlace: String? {
        switch shown {
        case .space, .mailbox: return title
        case .view(let v): return searchScope(v).isEmpty ? (v == "inbox" && mailboxFilter != nil ? title : nil) : title
        case .folder(let id): return searchScope("folder:\(id)").isEmpty ? nil : title
        case .tag(let id): return searchScope("tag:\(id)").isEmpty ? nil : title
        default: return nil
        }
    }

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
        guard engineOrigin != nil else {
            try? await store.api.checkMail()
            await store.pull()
            await list.refresh()
            return
        }
        let current = list
        do {
            let finished = try await current.checkForNewMail()
            if !finished, list === current { toasts.show(String(localized: "Still checking for mail…")) }
        } catch is CancellationError {
        } catch {
            guard list === current else { return }
            toasts.show("Couldn’t check for mail. Try again.")
            await store.pull()
            await current.refresh()
        }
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
    /// Archive is offered where it means something: not for mail already archived, sent, in
    /// Trash or in Spam (there "Move to Inbox" brings it back), as on the Mac and the web.
    var canArchiveHere: Bool { !["archive", "trash", "spam", "sent"].contains(view) }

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
        act(commands, note: String(localized: "Marked all as read"))
    }

    func act(_ commands: [MailCommand], note: String? = nil) {
        let inverse = note == nil && !(undoManager?.isUndoing ?? false) && !(undoManager?.isRedoing ?? false) ? nil : store.inverse(for: commands)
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

    /// j / k: the next or previous conversation in the list.
    func openNext(_ step: Int) {
        let ids = list.threads.map(\.id)
        guard !ids.isEmpty else { return }
        guard let open = openThread, let i = ids.firstIndex(of: open) else {
            openThread = step > 0 ? ids.first : ids.last
            return
        }
        let j = min(max(i + step, 0), ids.count - 1)
        openThread = ids[j]
        if j >= ids.count - 5 { Task { await list.loadMore() } }
    }

    /// The conversations an action from the keyboard applies to: the open one.
    var current: Set<ID> { openThread.map { [$0] } ?? [] }

    /// The newest message in the open conversation that isn't a draft (Reply from the keyboard).
    var lastMessage: Message? { detail?.messages.last(where: { !$0.isDraft }) }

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
        act([.reportPhishing(threadIds: Array(ids))], note: String(localized: "Reported as phishing"))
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
        guard !ids.isEmpty else { return }
        FolderModel.rememberMoveTarget(folder.id)
        let (cmd, across) = FolderModel.moveCommand(Array(ids).sorted(), to: folder, threads: ids.compactMap(thread))
        if across {
            // Another mailbox: the Hub copies the mail there and puts the originals in the trash. No undo for that.
            act([cmd])
            let mailbox = store.mailbox(folder.mailboxId)?.title ?? ""
            toasts.show(String(localized: "Moving to \(folder.name) in \(mailbox). The originals go to the trash."))
            finished += 1
        } else {
            act([cmd], note: String(localized: "Moved to \(folder.name)"))
        }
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
