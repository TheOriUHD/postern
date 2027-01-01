import Foundation
import Testing
@testable import PosternKit

@Suite("What an import takes")
struct ImportSourcesTests {
    private func folder() throws -> URL {
        let dir = FileManager.default.temporaryDirectory.appending(path: "import-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        return dir
    }

    private func write(_ text: String, _ url: URL) throws {
        try FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
        try Data(text.utf8).write(to: url)
    }

    @Test func appleMailExports() throws {
        let dir = try folder()
        defer { try? FileManager.default.removeItem(at: dir) }
        try write("From a@b\nSubject: x\n\nhi\n", dir.appending(path: "Old.mbox/mbox"))
        try write("binary index", dir.appending(path: "Old.mbox/table_of_contents"))
        try write("From a@b\n\n", dir.appending(path: "Old/Child.mbox/mbox"))
        // One export folder.
        #expect(try ImportSources.expand([dir.appending(path: "Old.mbox")]).map(\.lastPathComponent) == ["mbox"])
        // A folder holding several, with child mailboxes.
        #expect(try ImportSources.expand([dir]).count == 2)
    }

    @Test func filesWithoutExtensionMustBeMbox() throws {
        let dir = try folder()
        defer { try? FileManager.default.removeItem(at: dir) }
        try write("From a@b\n\n", dir.appending(path: "Inbox"))
        try write("hello", dir.appending(path: "notes"))
        #expect(try ImportSources.expand([dir.appending(path: "Inbox")]).count == 1)
        #expect(throws: ImportUploader.ImportError.unsupported("notes")) { try ImportSources.expand([dir.appending(path: "notes")]) }
    }

    @Test func aFolderWithoutMailSaysSo() throws {
        let dir = try folder()
        defer { try? FileManager.default.removeItem(at: dir) }
        #expect(throws: ImportUploader.ImportError.emptyFolder(dir.lastPathComponent)) { try ImportSources.expand([dir]) }
    }
}
