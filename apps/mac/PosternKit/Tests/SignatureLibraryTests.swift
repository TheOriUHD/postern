import Foundation
import Testing
@testable import PosternKit

@Suite struct SignatureLibraryTests {
    private let library = [
        LibrarySignature(id: "a", name: "Signature", html: "<p>A</p>", sortOrder: 0),
        LibrarySignature(id: "b", name: "Company", html: "<p>B</p>", sortOrder: 1),
    ]

    private func address(_ id: String, new: String, reply: String) -> SignatureAddress {
        SignatureAddress(id: id, email: "\(id)@x.test", set: SignatureSet(signatures: [], newId: new, replyId: reply, placement: .above))
    }

    @Test func usersAndDeleteWords() {
        let list = [address("one", new: "a", reply: "b"), address("two", new: "a", reply: "a"), address("three", new: "", reply: "")]
        #expect(SignatureLibraryRules.users(of: "a", in: list).map(\.id) == ["one", "two"])
        #expect(SignatureLibraryRules.users(of: "b", in: list).map(\.id) == ["one"])
        #expect(SignatureLibraryRules.usedByText("a", in: list).contains("two@x.test"))
        #expect(SignatureLibraryRules.deleteMessage("a", in: list).contains("one@x.test, two@x.test"))
        #expect(SignatureLibraryRules.users(of: "gone", in: list).isEmpty)
    }

    @Test func freeNamesAndStartingPoints() {
        #expect(SignatureLibraryRules.freeName("signature", in: library) == "signature 2")
        #expect(SignatureLibraryRules.freeName("Handwritten", in: library) == "Handwritten")
        #expect(SignatureStart.empty.html(userName: "Ada") == "")
        #expect(SignatureStart.closing.html(userName: "Ada <b>").contains("Ada &lt;b&gt;"))
    }

    @Test func composerListsTheAssignedOneFirst() throws {
        let i = try APIJSON.decoder().decode(Identity.self, from: Data(#"""
        {"id":"idn_1","mailboxId":"mbx_1","email":"a@b.test","name":"A","signatureHtml":"<p>B</p>","isDefault":true,"sortOrder":0,
         "signatures":[{"id":"b","name":"Company","html":"<p>B</p>"}],"signatureNewId":"b","signatureReplyId":""}
        """#.utf8))
        #expect(SignatureLibraryRules.choices(library, for: i, reply: false).map(\.id) == ["b", "a"])
        #expect(SignatureLibraryRules.choices(library, for: i, reply: true).map(\.id) == ["a", "b"])
    }

    @Test func feedAndBootstrapCarryTheLibrary() throws {
        let change = try APIJSON.decoder().decode(Change.self, from: Data(#"""
        {"seq":1,"entity":"signature","op":"upsert","id":"sig_1","data":{"id":"sig_1","name":"Work","html":"<p>W</p>","sortOrder":2,"updatedAt":"2026-12-27T10:00:00Z"}}
        """#.utf8))
        guard case .signature(let sg) = change.payload else {
            Issue.record("not a signature")
            return
        }
        #expect(sg.name == "Work" && sg.sortOrder == 2)
    }
}
