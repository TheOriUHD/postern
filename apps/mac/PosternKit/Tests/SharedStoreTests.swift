import Foundation
import Testing
@testable import PosternKit
@testable import PosternShared

/// The App Group store the widgets, the share extension and Siri read and write.
@Suite(.serialized)
struct SharedStoreTests {
    private func thread(_ id: String, unread: Bool = true, vip: Bool = false, mailbox: String = "mb1") -> SharedThread {
        SharedThread(id: id, subject: "S \(id)", senderName: "N", senderEmail: "n@example.com", snippet: "", date: Date(),
                     unread: unread, vip: vip, flagged: false, mailboxIds: [mailbox])
    }

    private func snapshot() -> SharedSnapshot {
        SharedSnapshot(signedIn: true, inboxUnread: 2,
                       mailboxes: [SharedMailbox(id: "mb1", title: "Work", email: "w@example.com", color: "#2f5fe8", unread: 1),
                                   SharedMailbox(id: "mb2", title: "Home", email: "h@example.com", color: "#e8442f", unread: 1)],
                       inbox: [thread("t1"), thread("t2", vip: true, mailbox: "mb2"), thread("t3", unread: false)])
    }

    /// Runs `body` with the App Group pointed at a fresh temporary folder.
    private func withContainer(_ body: () throws -> Void) rethrows {
        let dir = FileManager.default.temporaryDirectory.appending(path: "postern-shared-\(UUID().uuidString)")
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        SharedContainer.testOverride = dir
        defer {
            SharedContainer.testOverride = nil
            try? FileManager.default.removeItem(at: dir)
        }
        try body()
    }

    @Test func countsAndFilters() {
        let s = snapshot()
        #expect(s.unread(mailbox: nil) == 2)
        #expect(s.unread(mailbox: "mb2") == 1)
        #expect(s.unread(mailbox: "nope") == 0)
        #expect(s.threads(mailbox: "mb1").map(\.id) == ["t1", "t3"])
        #expect(s.threads(mailbox: nil, vipOnly: true).map(\.id) == ["t2"])
        #expect(s.threads(mailbox: nil, limit: 1).map(\.id) == ["t1"])
    }

    @Test func actionsChangeTheSnapshotAtOnce() {
        var s = snapshot()
        s.apply(SharedAction(kind: .markRead, threadId: "t1"))
        #expect(s.inboxUnread == 1)
        #expect(s.unread(mailbox: "mb1") == 0)
        #expect(s.inbox.first { $0.id == "t1" }?.unread == false)
        // Reading it twice counts once.
        s.apply(SharedAction(kind: .markRead, threadId: "t1"))
        #expect(s.inboxUnread == 1)
        s.apply(SharedAction(kind: .archive, threadId: "t2"))
        #expect(s.inboxUnread == 0)
        #expect(s.unread(mailbox: "mb2") == 0)
        #expect(!s.inbox.contains { $0.id == "t2" })
        s.apply(SharedAction(kind: .markUnread, threadId: "t3"))
        #expect(s.inboxUnread == 1)
        // Unknown conversations change nothing.
        s.apply(SharedAction(kind: .trash, threadId: "gone"))
        #expect(s.inbox.count == 2)
    }

    @Test func snapshotRoundTrip() {
        withContainer {
            #expect(SharedSnapshotStore.read().signedIn == false)
            SharedSnapshotStore.write(snapshot())
            #expect(SharedSnapshotStore.read().inbox.map(\.id) == ["t1", "t2", "t3"])
            SharedSnapshotStore.apply(SharedAction(kind: .archive, threadId: "t1"))
            #expect(SharedSnapshotStore.read().inbox.map(\.id) == ["t2", "t3"])
            SharedSnapshotStore.clear()
            #expect(SharedSnapshotStore.read().signedIn == false)
        }
    }

    @Test func queueKeepsOrderAndDropsOldActions() {
        withContainer {
            SharedActionQueue.append(SharedAction(kind: .archive, threadId: "a"), notify: false)
            var old = SharedAction(kind: .trash, threadId: "b")
            old.createdAt = Date().addingTimeInterval(-SharedActionQueue.maxAge - 60)
            SharedActionQueue.append(old, notify: false)
            SharedActionQueue.append(SharedAction(kind: .snooze, threadId: "c", until: Date()), notify: false)
            #expect(SharedActionQueue.takeAll().map(\.threadId) == ["a", "c"])
            #expect(SharedActionQueue.takeAll().isEmpty)
        }
    }

    @Test @MainActor func widgetActionsBecomeMailCommands() {
        let until = Date(timeIntervalSince1970: 1_000)
        let cmds = SharedSnapshotWriter.commands(for: [
            SharedAction(kind: .archive, threadId: "a"),
            SharedAction(kind: .markUnread, threadId: "b"),
            SharedAction(kind: .snooze, threadId: "c", until: until),
        ])
        #expect(cmds == [.archive(threadIds: ["a"]), .markRead(threadIds: ["b"], read: false), .snooze(threadIds: ["c"], until: until)])
    }

    @Test func sharedFilesGetSafeUniqueNames() {
        #expect(PendingShares.safeName("../../etc/passwd") == "passwd")
        #expect(PendingShares.safeName(".hidden") == "file.hidden")
        #expect(PendingShares.safeName("  ") == "file")
        #expect(PendingShares.safeName("a:b.txt") == "a-b.txt")
        var used = Set<String>()
        #expect(PendingShares.uniqueName("a.txt", used: &used) == "a.txt")
        #expect(PendingShares.uniqueName("a.txt", used: &used) == "a 2.txt")
        #expect(PendingShares.uniqueName("share.json", used: &used) == "share 2.json")
    }

    @Test func sharesRoundTrip() throws {
        try withContainer {
            let share = try #require(PendingShares.save(subject: "Hi", text: "Look", files: [("x.txt", Data("1".utf8)), ("x.txt", Data("2".utf8))]))
            let loaded = try #require(PendingShares.load(share.id))
            #expect(loaded.share.subject == "Hi")
            #expect(loaded.files.map(\.lastPathComponent).sorted() == ["x 2.txt", "x.txt"])
            #expect(PendingShares.all().map(\.id) == [share.id])
            PendingShares.remove(share.id)
            #expect(PendingShares.load(share.id) == nil)
            // Ids are folder names: nothing outside the shares folder.
            #expect(PendingShares.load("../snapshot.json") == nil)
        }
    }

    @Test func linksRoundTrip() {
        let links: [PosternLink] = [.compose, .share(id: "abc"), .thread(id: "t 1"), .search("from:anna & co"), .place("mailbox:mb1")]
        for l in links { #expect(PosternLink(url: l.url) == l) }
        #expect(PosternLink(url: URL(string: "postern://thread")!) == nil)
        #expect(PosternLink(url: URL(string: "https://compose")!) == nil)
    }

    @Test func handoffStaysOnTheSameHub() {
        #expect(PosternActivity.sameHub("https://mail.example.com/", "https://MAIL.example.com"))
        #expect(!PosternActivity.sameHub("https://a.example.com", "https://b.example.com"))
        #expect(PosternActivity.sameHub(nil, "https://b.example.com"))
    }

    @Test func summaryPromptLeavesQuotesOutAndKeepsTheNewest() {
        let long = String(repeating: "x", count: 5_000)
        let parts = (0..<6).map { MailSummary.Part(from: "P\($0)", date: Date(), text: "Body \($0)\n> quoted\nOn Mon, A wrote:\nold") }
            + [MailSummary.Part(from: "Last", date: Date(), text: long)]
        let p = MailSummary.prompt(subject: "Plan", parts: parts)
        #expect(p.hasPrefix("Subject: Plan"))
        #expect(!p.contains("quoted"))
        #expect(!p.contains("old"))
        #expect(p.contains("From: Last"))
        #expect(p.count < 10_000)
    }
}
