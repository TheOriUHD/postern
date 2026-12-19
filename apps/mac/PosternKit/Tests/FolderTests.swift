import Foundation
import Testing
@testable import PosternKit

private func folder(_ id: String, _ path: String, parent: String? = nil, role: String = "custom", mailbox: String = "mbx_1",
                    favorite: Bool = false, hidden: Bool = false, selectable: Bool = true, color: String? = nil, sortOrder: Int = 0) -> Folder {
    let name = path.split(separator: "/").last.map(String.init) ?? path
    var obj: [String: Any] = ["id": id, "mailboxId": mailbox, "name": name, "path": path, "role": role, "selectable": selectable,
                              "unreadCount": 0, "totalCount": 0, "favorite": favorite, "hidden": hidden, "sortOrder": sortOrder]
    if let parent { obj["parentId"] = parent }
    if let color { obj["color"] = color }
    let data = try! JSONSerialization.data(withJSONObject: obj)
    return try! APIJSON.decoder().decode(Folder.self, from: data)
}

private func mailbox(_ id: String, provider: String = "imap", folderDelete: String? = nil) -> Mailbox {
    var obj: [String: Any] = ["id": id, "email": "\(id)@test", "displayName": "", "provider": provider, "providerLabel": "", "color": "#000000",
                              "status": "live", "backfill": ["done": true, "progress": 1], "sortOrder": 0]
    if let folderDelete { obj["folderDelete"] = folderDelete }
    let data = try! JSONSerialization.data(withJSONObject: obj)
    return try! APIJSON.decoder().decode(Mailbox.self, from: data)
}

private func thread(_ id: String, mailboxes: [String]) -> ThreadSummary {
    let json = """
    {"id":"\(id)","subject":"","snippet":"","participants":[],"lastFrom":{"email":"a@b.test"},"messageCount":1,"unreadCount":0,
     "lastMessageAt":"2026-12-01T08:00:00Z","mailboxIds":[\(mailboxes.map { "\"\($0)\"" }.joined(separator: ","))],"folderIds":[],"tagIds":[],"flagged":false,
     "hasAttachments":false,"draftCount":0,"inInbox":true,"pinned":false,"muted":false,"category":"people","isVip":false,"screened":false}
    """
    return try! APIJSON.decoder().decode(ThreadSummary.self, from: Data(json.utf8))
}

@Suite("Folder management")
struct FolderTests {
    let inbox = folder("in", "INBOX", role: "inbox")
    let trash = folder("tr", "Trash", role: "trash")
    let clients = folder("c", "Clients")
    let acme = folder("a", "Clients/Acme", parent: "c")
    let acme2026 = folder("a26", "Clients/Acme/2026", parent: "a")
    let receipts = folder("r", "Receipts", hidden: true)
    var all: [Folder] { [inbox, trash, clients, acme, acme2026, receipts] }

    @Test func decodesColorAndFolderDelete() {
        #expect(folder("x", "X", color: "#e5484d").color == "#e5484d")
        #expect(folder("x", "X", color: "").color == nil)
        #expect(folder("x", "X").color == nil)
        #expect(mailbox("m").folderDelete == .trash)
        #expect(mailbox("m", folderDelete: "keep").folderDelete == .keep)
        #expect(mailbox("m", folderDelete: "later").folderDelete == .trash)
    }

    @Test func subtree() {
        #expect(FolderModel.subtreeIds(all, root: "c") == ["c", "a", "a26"])
        #expect(FolderModel.subtreeIds(all, root: "r") == ["r"])
    }

    @Test func moveDestinationsLeaveOutSelfAndDescendants() {
        let d = FolderModel.moveDestinations(acme, in: all, mailbox: mailbox("mbx_1"))
        #expect(d.topLevel)
        // Not itself, not its child, not its current parent, not system folders but the inbox, not hidden ones.
        #expect(d.parents.map(\.id) == ["in"])
        let shown = FolderModel.moveDestinations(acme, in: all, mailbox: mailbox("mbx_1"), showHidden: true)
        #expect(shown.parents.map(\.id) == ["in", "r"])
        let top = FolderModel.moveDestinations(clients, in: all, mailbox: mailbox("mbx_1"))
        #expect(!top.topLevel)
        #expect(top.parents.map(\.id) == ["in"])
        // Gmail: nothing goes under the inbox.
        let gmail = FolderModel.moveDestinations(receipts, in: all, mailbox: mailbox("mbx_1", provider: "gmail"))
        #expect(gmail.parents.map(\.id) == ["c", "a", "a26"])
    }

    @Test func nesting() {
        let mb = mailbox("mbx_1")
        #expect(FolderModel.canNest(receipts, into: clients, in: all, mailbox: mb))
        #expect(!FolderModel.canNest(clients, into: acme, in: all, mailbox: mb)) // own subfolder
        #expect(!FolderModel.canNest(acme, into: clients, in: all, mailbox: mb)) // already there
        #expect(!FolderModel.canNest(trash, into: clients, in: all, mailbox: mb)) // system folder
        #expect(!FolderModel.canNest(receipts, into: trash, in: all, mailbox: mb))
        #expect(!FolderModel.canNest(receipts, into: folder("o", "Other", mailbox: "mbx_2"), in: all, mailbox: mb))
        #expect(FolderModel.canNest(acme, into: nil, in: all, mailbox: mb))
        #expect(!FolderModel.canNest(clients, into: nil, in: all, mailbox: mb))
    }

    @Test func names() {
        #expect(FolderModel.nameProblem("  ") != nil)
        #expect(FolderModel.nameProblem("a/b") != nil)
        #expect(FolderModel.nameProblem(String(repeating: "x", count: 201)) != nil)
        #expect(FolderModel.nameProblem("Projects") == nil)
        #expect(FolderModel.nameTaken("acme", in: all, mailboxId: "mbx_1", parentId: "c"))
        #expect(!FolderModel.nameTaken("acme", in: all, mailboxId: "mbx_1", parentId: nil))
        #expect(!FolderModel.nameTaken("Acme", in: all, mailboxId: "mbx_1", parentId: "c", except: "a"))
    }

    @Test func deleteQuestion() {
        let q = FolderModel.deleteQuestion(clients, in: all, mailbox: mailbox("mbx_1"))
        #expect(q.subfolders == 2)
        #expect(q.title.contains("Clients"))
        #expect(q.message.contains("2"))
        #expect(q.message.contains("trash"))
        let gmail = FolderModel.deleteQuestion(receipts, in: all, mailbox: mailbox("mbx_1", provider: "gmail", folderDelete: "keep"))
        #expect(gmail.subfolders == 0)
        #expect(gmail.message.contains("All Mail"))
    }

    @Test func recents() {
        #expect(FolderModel.pushRecent(["a", "b", "c", "d", "e"], "c") == ["c", "a", "b", "d", "e"])
        #expect(FolderModel.pushRecent(["a", "b", "c", "d", "e"], "f") == ["f", "a", "b", "c", "d"])
        let defaults = UserDefaults(suiteName: "postern.tests.recents.\(UUID().uuidString)")!
        for id in ["1", "2", "3", "4", "5", "6", "2"] { FolderModel.rememberMoveTarget(id, defaults) }
        #expect(FolderModel.readRecents(defaults) == ["2", "6", "5", "4", "3"])
        // Gone, hidden and not-a-target folders drop out.
        #expect(FolderModel.recentTargets(["r", "zz", "a", "tr", "in"], in: all).map(\.id) == ["a", "tr", "in"])
        #expect(!FolderModel.isMoveTarget(folder("s", "Sent", role: "sent")))
    }

    @Test func sidebarAndFavorites() {
        let rows = FolderModel.sidebarFolders(all, mailbox: "mbx_1", showHidden: false)
        #expect(rows.map(\.folder.id) == ["tr", "c", "a", "a26"])
        #expect(rows.map(\.depth) == [0, 0, 1, 2])
        #expect(FolderModel.sidebarFolders(all, mailbox: "mbx_1", showHidden: true).map(\.folder.id).contains("r"))
        let favs = [folder("f2", "B", mailbox: "mbx_2", favorite: true), folder("f1", "A", favorite: true), folder("f3", "H", favorite: true, hidden: true),
                    folder("f4", "Z", mailbox: "mbx_gone", favorite: true)]
        let mbs = [mailbox("mbx_1"), mailbox("mbx_2")]
        #expect(FolderModel.favorites(favs, mailboxes: mbs, showHidden: false).map(\.id) == ["f1", "f2"])
        #expect(FolderModel.favorites(favs, mailboxes: mbs, showHidden: true).map(\.id) == ["f1", "f3", "f2"])
    }

    @Test func followRenames() {
        let renamed = [folder("c2", "Customers"), folder("a2", "Customers/Acme", parent: "c2")]
        let r = FolderRename(mailboxId: "mbx_1", from: "Clients", to: "Customers")
        #expect(FolderModel.follow(clients, in: renamed, rename: r)?.id == "c2")
        #expect(FolderModel.follow(acme, in: renamed, rename: r)?.id == "a2")
        #expect(FolderModel.follow(acme, in: renamed, rename: nil) == nil)
        // Renamed elsewhere and back: the same path again.
        #expect(FolderModel.follow(clients, in: [folder("c9", "Clients")], rename: nil)?.id == "c9")
        #expect(FolderModel.follow(folder("x", "Clientsfoo"), in: renamed, rename: r) == nil)
    }

    @Test func moveCommands() {
        let local = [thread("t1", mailboxes: ["mbx_1"])]
        #expect(FolderModel.moveCommand(["t1"], to: trash, threads: local) == (.trash(threadIds: ["t1"]), false))
        #expect(FolderModel.moveCommand(["t1"], to: inbox, threads: local) == (.moveToInbox(threadIds: ["t1"]), false))
        #expect(FolderModel.moveCommand(["t1"], to: acme, threads: local) == (.move(threadIds: ["t1"], folderId: "a"), false))
        let otherInbox = folder("in2", "INBOX", role: "inbox", mailbox: "mbx_2")
        // Another mailbox's inbox or trash is a move there, not this mailbox's inbox or trash.
        #expect(FolderModel.moveCommand(["t1"], to: otherInbox, threads: local) == (.move(threadIds: ["t1"], folderId: "in2"), true))
        #expect(FolderModel.moveCommand(["t1"], to: folder("tr2", "Trash", role: "trash", mailbox: "mbx_2"), threads: local).acrossMailboxes)
        // Unknown threads count as in the folder's mailbox.
        #expect(FolderModel.moveCommand(["t9"], to: trash, threads: local) == (.trash(threadIds: ["t9"]), false))
    }

    @Test func crossMailboxMoveLeavesTheList() throws {
        let idx = FolderIndex(all + [folder("in2", "INBOX", role: "inbox", mailbox: "mbx_2")])
        let moved = try #require(Optimistic.apply(.move(threadIds: ["t1"], folderId: "in2"), to: thread("t1", mailboxes: ["mbx_1"]), folders: idx))
        #expect(!moved.inInbox)
        #expect(moved.folderIds == ["tr"])
    }

    @Test func dragText() {
        #expect(SidebarDrag("postern:threads:b,a") == .threads(["a", "b"]))
        #expect(SidebarDrag.threads(["b", "a"]).encoded == "postern:threads:a,b")
        #expect(SidebarDrag("postern:folder:fld_1") == .folder("fld_1"))
        #expect(SidebarDrag(SidebarDrag.folder("x").encoded) == .folder("x"))
        #expect(SidebarDrag("postern:folder:") == nil)
        #expect(SidebarDrag("hello") == nil)
    }

    @Test func updateBodies() throws {
        func json(_ b: [String: JSONValue]) throws -> String {
            let e = JSONEncoder()
            e.outputFormatting = .sortedKeys
            return String(decoding: try e.encode(b), as: UTF8.self)
        }
        #expect(try json(APIClient.updateFolderBody(name: "New", parent: nil)) == #"{"name":"New"}"#)
        #expect(try json(APIClient.updateFolderBody(name: nil, parent: .topLevel)) == #"{"parentId":null}"#)
        #expect(try json(APIClient.updateFolderBody(name: nil, parent: .folder("p"))) == #"{"parentId":"p"}"#)
    }

    @MainActor @Test func storeForgetsAndFollows() {
        let store = MailStore(api: APIClient(baseURL: URL(string: "http://127.0.0.1:1")!, token: nil), listens: false)
        for f in all { store.noteFolder(f) }
        store.noteFolderRename(FolderRename(mailboxId: "mbx_1", from: "Clients", to: "Customers"))
        store.forgetFolders(["c", "a", "a26"])
        #expect(store.folder("a") == nil)
        // The new folders haven't arrived yet: wait.
        #expect(store.whereFolderWent("a").waiting)
        store.noteFolder(folder("a2", "Customers/Acme", parent: "c2"))
        #expect(store.whereFolderWent("a").folder?.id == "a2")
        #expect(store.whereFolderWent("r").folder == nil) // still there
    }
}
