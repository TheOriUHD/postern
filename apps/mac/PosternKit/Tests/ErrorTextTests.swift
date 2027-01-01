import Foundation
import Testing
@testable import PosternKit

/// Which words of an error reach a person; the same cases as web, core and Windows.
@Suite("Error text")
struct ErrorTextTests {
    struct Cases: Decodable {
        struct Answer: Decodable { let name: String; let status: Int; let code: String; let userText: Bool; let message: String; let shown: Bool }
        let readable: [String]
        let technical: [String]
        let answers: [Answer]
    }

    static func cases() throws -> Cases {
        var dir = URL(filePath: #filePath)
        while dir.path != "/" {
            dir.deleteLastPathComponent()
            let file = dir.appending(path: "packages/protocol/testdata/error-text-cases.json")
            if FileManager.default.fileExists(atPath: file.path) { return try JSONDecoder().decode(Cases.self, from: Data(contentsOf: file)) }
        }
        throw CocoaError(.fileNoSuchFile)
    }

    @Test func sentencesAreShownAndTechnicalTextIsNot() throws {
        for m in try Self.cases().readable { #expect(SettingsErrorText.readable(m) != nil, "\(m)") }
        for m in try Self.cases().technical { #expect(SettingsErrorText.readable(m) == nil, "\(m)") }
    }

    @Test func answersFollowTheHubsFlag() throws {
        for c in try Self.cases().answers {
            let shown = SettingsErrorText.shown(code: c.code, message: c.message, userText: c.userText)
            #expect((shown != nil) == c.shown, "\(c.name)")
        }
    }

    @Test func nothingTechnicalInTheAppsOwnFallbacks() {
        for e in [APIError.decoding("/api/v1/info: DecodingError"), .transport("x509: boom"), .server(status: 502, code: "http_502", message: "")] {
            #expect(!SettingsErrorText.isTechnical(e.localizedDescription))
        }
    }
}
