import Testing
@testable import PosternKit

@Suite("Recipients")
struct RecipientsTests {
    private func emails(_ s: String) -> [String] { Recipients.parse(s).map(\.email) }

    @Test("Spaces and invisible characters around a pasted address go away")
    func padding() {
        #expect(emails("   jane@example.test") == ["jane@example.test"])
        #expect(emails("\u{00A0}\u{200B}jane@example.test \n") == ["jane@example.test"])
        #expect(emails("\tjane@example.test, ") == ["jane@example.test"])
        #expect(emails("jane@example.test.") == ["jane@example.test"])
        #expect(emails("<jane@example.test>") == ["jane@example.test"])
        #expect(emails("mailto:jane@example.test?subject=Hi") == ["jane@example.test"])
        #expect(emails("   ") == [])
    }

    @Test("Names are kept")
    func names() {
        #expect(Recipients.parse("  Jane Doe <jane@example.test> ") == [Address(name: "Jane Doe", email: "jane@example.test")])
        #expect(Recipients.parse("\"Doe, Jane\" <jane@example.test>") == [Address(name: "Doe, Jane", email: "jane@example.test")])
        #expect(Recipients.parse("Doe, Jane <jane@example.test>") == [Address(name: "Doe, Jane", email: "jane@example.test")])
        #expect(Recipients.parse("<jane@example.test") == [Address(email: "jane@example.test")])
    }

    @Test("Lists split, repeats drop")
    func lists() {
        #expect(emails("a@x.test, b@x.test; c@x.test\nd@x.test e@x.test") == ["a@x.test", "b@x.test", "c@x.test", "d@x.test", "e@x.test"])
        #expect(emails("a@x.test, A@X.test") == ["a@x.test"])
        #expect(emails("Ann <a@x.test>, Bob <b@x.test>") == ["a@x.test", "b@x.test"])
    }

    @Test("Addresses with only a space between them are all kept")
    func sideBySide() {
        #expect(emails("\"Shah, Priya\" <priya@x.test>  sam@x.test") == ["priya@x.test", "sam@x.test"])
        #expect(emails("Ann <a@x.test> Ben <b@x.test>") == ["a@x.test", "b@x.test"])
        #expect(emails("a@x.test Bob <b@x.test>") == ["a@x.test", "b@x.test"])
        #expect(Recipients.parse("jane@x.test <jane@x.test>") == [Address(email: "jane@x.test")])
    }

    @Test("What is no address stays as typed")
    func invalid() {
        #expect(emails(" jane ") == ["jane"])
        #expect(emails("Jane, bob@x.test") == ["Jane", "bob@x.test"])
        #expect(!Recipients.isAddress("jane"))
        #expect(!Recipients.isAddress("jane@x"))
        #expect(!Recipients.isAddress("a b@x.test"))
        #expect(Recipients.isAddress("jane+tag@mail.example.co.uk"))
    }

    @Test("A pill goes back to text that parses to itself")
    func roundTrip() {
        for a in [Address(email: "a@x.test"), Address(name: "Jane Doe", email: "j@x.test"), Address(name: "Doe, Jane", email: "j@x.test")] {
            #expect(Recipients.parse(Recipients.text(for: a)) == [a])
        }
    }
}
