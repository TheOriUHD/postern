import Testing
@testable import PosternKit

struct TextLinksTests {
    private func links(_ s: String) -> [String] { TextLinks.pieces(in: s).compactMap(\.href) }

    @Test func bracketsAndPunctuation() {
        #expect(links("See https://en.wikipedia.org/wiki/Foo_(bar).") == ["https://en.wikipedia.org/wiki/Foo_(bar)"])
        #expect(links("(https://example.com/paren) <https://example.com/angle> http://example.com/end.")
            == ["https://example.com/paren", "https://example.com/angle", "http://example.com/end"])
        #expect(links("https://example.com/x。好") == ["https://example.com/x"])
    }

    @Test func wwwAndAddresses() {
        #expect(links("www.example.com, or bob@example.com.") == ["https://www.example.com", "mailto:bob@example.com"])
        #expect(links("awww.no and @handle and a@b") == [])
        let s = "a www.example.com (b) bob@example.com. c"
        #expect(TextLinks.pieces(in: s).map(\.text).joined() == s)
    }

    @Test func plainTextAsHTML() {
        let html = EmailDocument.textAsHTML("<b> www.example.com & https://example.com/?a=1&b=2")
        #expect(html.contains("&lt;b&gt;"))
        #expect(html.contains("<a href=\"https://www.example.com\">www.example.com</a>"))
        #expect(html.contains("<a href=\"https://example.com/?a=1&amp;b=2\">"))
    }

    @Test func nobodyAsSender() {
        #expect(!Address(email: "").displayName.isEmpty)
    }
}
