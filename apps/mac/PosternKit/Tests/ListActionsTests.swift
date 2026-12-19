import Foundation
import Testing
@testable import PosternKit

private func message(_ id: String, seen: Bool, draft: Bool = false) throws -> Message {
    try APIJSON.decoder().decode(Message.self, from: Data(#"{"id":"\#(id)","threadId":"t","mailboxId":"mb","folderIds":[],"from":{"email":"a@x.test"},"to":[],"cc":[],"bcc":[],"replyTo":[],"subject":"s","date":"2026-12-04T09:30:00Z","snippet":"","seen":\#(seen),"flagged":false,"answered":false,"isDraft":\#(draft),"tagIds":[],"attachments":[],"size":10,"messageIdHeader":"<\#(id)@b>","references":[],"warnings":[],"bodyState":"available"}"#.utf8))
}

private func inboxFolder(_ id: String, _ mailbox: String) throws -> Folder {
    try JSONDecoder().decode(Folder.self, from: Data(#"{"id":"\#(id)","mailboxId":"\#(mailbox)","name":"Inbox","path":"INBOX","role":"inbox","selectable":true,"unreadCount":0,"totalCount":0,"favorite":false,"hidden":false,"sortOrder":0}"#.utf8))
}

@Suite("Mark all as read")
struct MarkAllReadTests {
    @Test func folderListUsesTheFolderCommand() {
        #expect(MarkAllRead.commands(for: ThreadQuery(view: "folder:f1"), viewCommand: false, inboxFolders: [], spaceMailboxIds: nil) == [.folderMarkAllRead(folderId: "f1")])
    }

    @Test func otherListsSendTheViewCommand() {
        let cmds = MarkAllRead.commands(for: ThreadQuery(view: "inbox", mailbox: "mb_1", split: "people"), viewCommand: true, inboxFolders: [], spaceMailboxIds: nil)
        #expect(cmds == [.viewMarkAllRead(view: "inbox", split: "people", space: nil, mailbox: "mb_1")])
        #expect(cmds?.first?.json(id: "c") == ["id": .string("c"), "type": .string("view.markAllRead"), "view": .string("inbox"), "split": .string("people"), "mailbox": .string("mb_1")])
    }

    @Test func olderHubReadsTheInboxFolderByFolder() throws {
        let folders = [try inboxFolder("fa", "a"), try inboxFolder("fb", "b")]
        #expect(MarkAllRead.commands(for: ThreadQuery(view: "inbox"), viewCommand: false, inboxFolders: folders, spaceMailboxIds: nil) == [.folderMarkAllRead(folderId: "fa"), .folderMarkAllRead(folderId: "fb")])
        #expect(MarkAllRead.commands(for: ThreadQuery(view: "inbox", space: "s"), viewCommand: false, inboxFolders: folders, spaceMailboxIds: ["b"]) == [.folderMarkAllRead(folderId: "fb")])
        #expect(MarkAllRead.commands(for: ThreadQuery(view: "starred"), viewCommand: false, inboxFolders: folders, spaceMailboxIds: nil) == nil)
    }

    @Test func notOfferedForSearchOrSent() {
        for v in ["search", "sent", "drafts", "scheduled"] {
            #expect(MarkAllRead.commands(for: ThreadQuery(view: v), viewCommand: true, inboxFolders: [], spaceMailboxIds: nil) == nil)
        }
    }

    @Test func folderUnreadCountRule() {
        #expect(FolderRole.allCases.filter(\.showsUnreadCount) == [.inbox, .important, .starred, .custom])
    }
}

@Suite("Search highlighting and scope")
struct SearchTermsTests {
    @Test func leavesOutOperatorsNegationsAndOr() {
        #expect(SearchTerms.of(#"invoice OR receipt -spam from:anna has:attachment "big deal""#) == ["big deal", "invoice", "receipt", "anna"])
        #expect(SearchTerms.of("a (budget)") == ["budget"])
    }

    @Test func scopesToTheListUnlessAPlaceIsNamed() {
        let scope = SearchScope.scope(view: "folder:f1", folderPath: { _ in "Clients/Acme" }, tagName: { _ in nil })
        #expect(scope == #"in:"Clients/Acme""#)
        #expect(SearchScope.scoped("invoice", scope: scope) == #"in:"Clients/Acme" invoice"#)
        #expect(SearchScope.scoped("in:sent invoice", scope: scope) == "in:sent invoice")
        #expect(SearchScope.scope(view: "inbox", folderPath: { _ in nil }, tagName: { _ in nil }) == "")
        #expect(SearchScope.scoped("x", scope: "") == "x")
    }
}

@Suite("Fold messages you've read")
struct FoldTests {
    @Test func onFoldsReadHistoryOffOpensEverything() throws {
        let ms = [try message("1", seen: true), try message("2", seen: true), try message("3", seen: false), try message("4", seen: true)]
        #expect(ThreadDetailStore.initiallyOpen(ms, foldRead: true) == ["3", "4"])
        #expect(ThreadDetailStore.initiallyOpen(ms, foldRead: false) == ["1", "2", "3", "4"])
    }

    @Test func runsOfThreeFoldIntoOneLine() throws {
        let ms = try (1...6).map { try message("\($0)", seen: true) }
        let items = ThreadDetailStore.items(ms, foldRead: true) { $0 == "6" }
        #expect(items.map(\.id) == ["1", "fold-2", "6"])
        #expect(ThreadDetailStore.items(ms, foldRead: false) { _ in false }.count == 6)
    }
}

@Suite struct PrintDocumentTests {
    @Test func printsEveryMessageInFullAndKeepsStylesApart() {
        let doc = PrintDocument.conversation(subject: "Plans & <ideas>", parts: [
            .init(from: "Bob <bob@example.com>", date: "Mon", to: "You", html: "<style>p{color:red}</style><p>Hi <img src=\"/api/v1/proxy/image?u=1\"></p>", text: nil),
            .init(from: "You", date: "Tue", to: "", html: nil, text: "Thanks <3"),
        ], imageOrigin: "http://127.0.0.1:4100")
        #expect(doc.contains("<title>Plans &amp; &lt;ideas&gt;</title>"))
        #expect(doc.contains("img-src data: http://127.0.0.1:4100"))
        #expect(doc.contains("src=\"http://127.0.0.1:4100/api/v1/proxy/image?u=1\""))
        #expect(doc.contains("Thanks &lt;3"))
        #expect(doc.components(separatedBy: "<template shadowrootmode=\"open\">").count - 1 == 2)
        #expect(doc.contains("script-src 'none'"))
    }
}
