import Foundation
import Observation
import PosternShared
#if canImport(WidgetKit)
import WidgetKit
#endif

/// Keeps the App Group's picture of the Inbox current for the widgets, controls and intents
/// (PosternShared `SharedSnapshot`), and sends the actions widgets queued while the app was away.
/// One per app; the app attaches the running store.
@MainActor
public final class SharedSnapshotWriter {
    public static let shared = SharedSnapshotWriter()

    /// How many of the newest Inbox conversations widgets get.
    public static let threadLimit = 12

    /// True while App Lock is on: widgets then get counts only.
    public var contentHidden: () -> Bool = { false }

    private var store: MailStore?
    private var inbox: ThreadListStore?
    private var demo = false
    private var pending: Task<Void, Never>?
    private var last: SharedSnapshot?
    private var observing = false

    public init() {}

    /// Starts following this store (the app's signed-in or demo session).
    public func attach(_ store: MailStore, demo: Bool) {
        guard self.store !== store else { return }
        inbox?.close()
        self.store = store
        self.demo = demo
        let list = ThreadListStore(store: store, query: ThreadQuery(view: "inbox"))
        inbox = list
        Task {
            await list.load()
            await drainActions()
            track()
        }
        listenForActions()
    }

    /// New mail arrived while the app was in the background: the widgets get it before iOS
    /// pauses the app again, without waiting for `schedule`.
    public func refresh(_ store: MailStore) async {
        attach(store, demo: false)
        guard let inbox else { return }
        if inbox.loaded { await inbox.refresh() } else { await inbox.load() }
        writeNow()
    }

    /// Stops following; `signedOut` also removes everything the widgets had.
    public func detach(signedOut: Bool) {
        inbox?.close()
        inbox = nil
        store = nil
        pending?.cancel()
        last = nil
        if signedOut {
            SharedSnapshotStore.clear()
            _ = SharedActionQueue.takeAll()
            reloadWidgets()
        }
    }

    /// Writes now (App Lock switched, the app goes to the background).
    public func writeNow() {
        pending?.cancel()
        write()
    }

    /// The Inbox conversations the writer follows (Spotlight indexes them too).
    public var inboxThreads: [ThreadSummary] { inbox?.threads ?? [] }

    // MARK: Snapshot

    public static func snapshot(store: MailStore, threads: [ThreadSummary], demo: Bool, hidden: Bool, now: Date = Date()) -> SharedSnapshot {
        let names = MailboxNames.short(store.mailboxes)
        let mailboxes = store.mailboxes.map {
            SharedMailbox(id: $0.id, title: names[$0.id] ?? $0.title, email: $0.email, color: $0.color, unread: store.counts.mailboxes[$0.id] ?? 0)
        }
        let list: [SharedThread] = hidden ? [] : threads.prefix(threadLimit).map { t in
            SharedThread(id: t.id, subject: t.subject, senderName: t.lastFrom.displayName, senderEmail: t.lastFrom.email, snippet: t.snippet,
                         date: t.lastMessageAt, unread: t.isUnread, vip: t.isVip, flagged: t.flagged, mailboxIds: t.mailboxIds)
        }
        return SharedSnapshot(updatedAt: now, signedIn: true, demo: demo, contentHidden: hidden,
                              inboxUnread: store.counts.unread(view: "inbox"), mailboxes: mailboxes, inbox: list)
    }

    private func track() {
        guard let store, let inbox else { return }
        withObservationTracking {
            _ = store.counts
            _ = store.mailboxes
            _ = inbox.threads
        } onChange: {
            Task { @MainActor in
                let w = SharedSnapshotWriter.shared
                w.schedule()
                w.track()
            }
        }
        schedule()
    }

    private func schedule() {
        pending?.cancel()
        pending = Task {
            try? await Task.sleep(for: .seconds(1))
            guard !Task.isCancelled else { return }
            write()
        }
    }

    private func write() {
        guard let store, let inbox, inbox.loaded else { return }
        let s = Self.snapshot(store: store, threads: inbox.threads, demo: demo, hidden: contentHidden())
        // Only a real change reloads the widgets (their budget is limited).
        var a = s, b = last
        a.updatedAt = .distantPast
        b?.updatedAt = .distantPast
        guard a != b else { return }
        last = s
        SharedSnapshotStore.write(s)
        reloadWidgets()
    }

    public func reloadWidgets() {
        #if canImport(WidgetKit)
        WidgetCenter.shared.reloadAllTimelines()
        #endif
    }

    // MARK: Actions from widgets

    /// The commands for queued widget actions.
    public static func commands(for actions: [SharedAction]) -> [MailCommand] {
        actions.map { a in
            switch a.kind {
            case .archive: .archive(threadIds: [a.threadId])
            case .trash: .trash(threadIds: [a.threadId])
            case .markRead: .markRead(threadIds: [a.threadId], read: true)
            case .markUnread: .markRead(threadIds: [a.threadId], read: false)
            case .flag: .flag(threadIds: [a.threadId], flagged: true)
            case .unflag: .flag(threadIds: [a.threadId], flagged: false)
            case .snooze: .snooze(threadIds: [a.threadId], until: a.until)
            }
        }
    }

    /// Sends what widgets queued; what fails stays queued for the next try.
    public func drainActions() async {
        guard let store else { return }
        let actions = SharedActionQueue.takeAll()
        guard !actions.isEmpty else { return }
        store.applyOptimistic(Self.commands(for: actions))
        do {
            try await store.run(Self.commands(for: actions))
        } catch {
            for a in actions { SharedActionQueue.append(a, notify: false) }
        }
    }

    private func listenForActions() {
        guard !observing else { return }
        observing = true
        CFNotificationCenterAddObserver(CFNotificationCenterGetDarwinNotifyCenter(), nil, { _, _, _, _, _ in
            Task { @MainActor in await SharedSnapshotWriter.shared.drainActions() }
        }, SharedActionQueue.notificationName as CFString, nil, .deliverImmediately)
    }
}
