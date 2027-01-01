import Foundation
import Testing
@testable import PosternKit

@Suite("Deleting a draft with Undo", .serialized)
@MainActor
struct DraftDeletionTests {
    /// A store on the demo's mail with one draft in it.
    func store() async throws -> (MailStore, ID) {
        let url = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("../../../ios/Resources/demo.json").standardized
        let demo = try #require(DemoHub(snapshot: Data(contentsOf: url)))
        let store = MailStore(api: demo.client(), listens: false)
        try await store.load()
        let id = "drf_00000000000000000000000000"
        let draft = try await store.api.createDraft(DraftInput(id: id, identityId: store.identities.first?.id, to: [], cc: [], bcc: [],
                                                               subject: "Keep me", html: "<p>x</p>", attachmentIds: []))
        store.noteDraft(draft)
        return (store, draft.id)
    }

    func onHub(_ store: MailStore, _ id: ID) async throws -> Bool {
        try await store.api.drafts().contains { $0.id == id }
    }

    @Test("Gone from the list at once, on the Hub only after the window")
    func waits() async throws {
        let (store, id) = try await store()
        store.deleteDraft(id, after: .milliseconds(300)) { _ in Issue.record("failed") }
        #expect(!store.drafts.contains { $0.id == id })
        // Reading the drafts again must not bring it back to the list.
        await store.refreshDrafts()
        #expect(!store.drafts.contains { $0.id == id })
        #expect(try await onHub(store, id))
        try await Task.sleep(for: .milliseconds(600))
        #expect(try await !onHub(store, id))
        #expect(!store.hasDraftDeletions)
    }

    @Test("Undo keeps it")
    func undo() async throws {
        let (store, id) = try await store()
        store.deleteDraft(id, after: .milliseconds(100)) { _ in Issue.record("failed") }
        store.keepDraft(id)
        #expect(store.drafts.contains { $0.id == id })
        try await Task.sleep(for: .milliseconds(300))
        #expect(try await onHub(store, id))
    }

    @Test("Leaving the app deletes it at once")
    func flush() async throws {
        let (store, id) = try await store()
        store.deleteDraft(id, after: .seconds(60)) { _ in Issue.record("failed") }
        await store.flushDraftDeletions()
        #expect(try await !onHub(store, id))
        #expect(!store.hasDraftDeletions)
    }
}
