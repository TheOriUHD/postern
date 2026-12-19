import XCTest
@testable import PosternKit

/// Runs every case of the shared placeholder vectors (packages/protocol/testdata).
final class TemplateFillTests: XCTestCase {
    struct Vectors: Decodable {
        struct Person: Decodable { var name: String; var email: String }
        struct Case: Decodable {
            var `in`: String
            var to: Person?
            var identity: Person?
            var lang: String
            var html: Bool
            var out: String
        }
        var now: String
        var cases: [Case]
    }

    func testSharedVectors() throws {
        let url = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("packages/protocol/testdata/template-placeholders.json")
        let v = try JSONDecoder().decode(Vectors.self, from: Data(contentsOf: url))
        let parse = DateFormatter()
        parse.locale = Locale(identifier: "en_US_POSIX")
        parse.timeZone = TimeZone(identifier: "Europe/Berlin")
        parse.dateFormat = "yyyy-MM-dd'T'HH:mm:ss"
        let now = try XCTUnwrap(parse.date(from: v.now))
        XCTAssertGreaterThan(v.cases.count, 10)
        for c in v.cases {
            let ctx = TemplateFill.Context(
                recipient: c.to.map { Address(name: $0.name, email: $0.email) },
                identityName: c.identity?.name ?? "", identityEmail: c.identity?.email ?? "",
                now: now, language: c.lang, timeZone: TimeZone(identifier: "Europe/Berlin")!)
            XCTAssertEqual(TemplateFill.fill(c.in, ctx, html: c.html), c.out, "input: \(c.in)")
        }
    }

    func testCursorMarker() {
        let ctx = TemplateFill.Context(recipient: nil)
        XCTAssertEqual(TemplateFill.fill("a{cursor}b", ctx, html: false, cursorMarker: "|"), "a|b")
        XCTAssertTrue(TemplateFill.hasPlaceholders("Hi {Vorname}"))
        XCTAssertFalse(TemplateFill.hasPlaceholders("Hi {nobody}"))
    }
}
