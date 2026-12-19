import XCTest
@testable import PosternKit

/// Toggling quote off on an empty line leaves nothing of the quote behind.
final class QuoteTypingTests: XCTestCase {
    func testUnquoteResetsIndentColourAndMarker() {
        var t: [NSAttributedString.Key: Any] = [.font: PlatformFont.systemFont(ofSize: 14), .foregroundColor: RichTextHTML.defaultTextColor]
        RichTextHTML.setTypingQuote(&t, level: 1)
        XCTAssertEqual(t[.posternQuote] as? Int, 1)
        XCTAssertGreaterThan((t[.paragraphStyle] as? NSParagraphStyle)?.headIndent ?? 0, 0)
        XCTAssertNotEqual(t[.foregroundColor] as? PlatformColor, RichTextHTML.defaultTextColor)

        RichTextHTML.setTypingQuote(&t, level: 0)
        XCTAssertNil(t[.posternQuote])
        let style = t[.paragraphStyle] as? NSParagraphStyle
        XCTAssertEqual(style?.headIndent, 0)
        XCTAssertEqual(style?.firstLineHeadIndent, 0)
        XCTAssertEqual(t[.foregroundColor] as? PlatformColor, RichTextHTML.defaultTextColor)
        XCTAssertFalse(RichTextHTML.html(from: NSAttributedString(string: "Hi", attributes: t)).contains("blockquote"))
    }

    func testUnquoteKeepsAChosenColour() {
        var t: [NSAttributedString.Key: Any] = [.posternColor: "#d93025", .foregroundColor: PlatformColor.red, .posternQuote: 1]
        RichTextHTML.setTypingQuote(&t, level: 0)
        XCTAssertEqual(t[.foregroundColor] as? PlatformColor, PlatformColor.red)
    }
}
