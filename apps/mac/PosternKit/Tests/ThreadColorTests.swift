import Foundation
import Testing
@testable import PosternKit

@Suite("Conversation colours")
struct ThreadColorTests {
    @Test func commandJSON() {
        let set = MailCommand.color(threadIds: ["t1"], color: 4).json(id: "c1")
        #expect(set["type"] == .string("thread.color") && set["color"] == .number(4))
        #expect(MailCommand.color(threadIds: ["t1"], color: nil).json(id: "c2")["color"] == .null)
    }

    @Test func ruleActionsRoundTrip() throws {
        let decoded = try JSONDecoder().decode(RuleActions.self, from: Data(#"{"color":0}"#.utf8))
        #expect(decoded.color == 0)
        var draft = RuleDraft()
        draft.add(.make(.color))
        #expect(draft.actions.color == 4)
        #expect(draft.cannotAdd(.color) == .already)
        let json = String(decoding: try JSONEncoder().encode(draft.actions), as: UTF8.self)
        #expect(json.contains("\"color\":4"))
        #expect(draft.steps.isEmpty)
    }

    @Test func activityWords() {
        // Without the app's catalog the English source strings come back.
        #expect(RuleWords.activitySummary("Color red") == "Color: Red")
        #expect(RuleWords.activitySummary("Add tag x1") { _ in "Work" } == "Tag: Work")
        #expect(RuleWords.activitySummary("Something new") == "Something new")
        #expect(RuleWords.activityDetail("Queued (abc)") == "Queued")
    }
}

@Suite("Conversation colours: demo")
@MainActor
struct ThreadColorDemoTests {
    @Test func colourUndoAndFlagStayApart() async throws {
        let url = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("../../../ios/Resources/demo.json").standardized
        let demo = try #require(DemoHub(snapshot: Data(contentsOf: url)))
        let store = MailStore(api: demo.client(), listens: false)
        try await store.load()
        #expect(store.has("threadColor"))
        let first = try #require(try await store.api.threads(ThreadQuery(view: "inbox")).threads.first)
        // The App Store pictures are taken from this data: nothing is coloured in it.
        #expect(try await store.api.threads(ThreadQuery(view: "all")).threads.allSatisfy { $0.color == nil })

        let command = MailCommand.color(threadIds: [first.id], color: 3)
        try await store.run([command])
        var now = try await store.api.thread(first.id).thread
        #expect(now.color == 3 && now.flagged == first.flagged && now.flagColor == first.flagColor)

        // Undo puts back what each conversation had.
        let inverse = try #require(Inverse.of(.color(threadIds: [first.id], color: nil), before: [now], folders: FolderIndex([])))
        #expect(inverse == [.color(threadIds: [first.id], color: 3)])
        try await store.run([.color(threadIds: [first.id], color: nil)])
        now = try await store.api.thread(first.id).thread
        #expect(now.color == nil)
        #expect(Optimistic.apply(command, to: now, folders: FolderIndex([]))?.color == 3)
        store.stop()
    }
}
