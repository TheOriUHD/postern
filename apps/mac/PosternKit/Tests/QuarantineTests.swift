import Foundation
import Testing
@testable import PosternKit

#if os(macOS)

struct QuarantineTests {
    @Test func attachmentsWrittenToDiskAreQuarantined() throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("quarantine-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: dir) }
        let file = dir.appendingPathComponent("invoice.command")
        try Data("#!/bin/sh\necho hi\n".utf8).write(to: file)
        #expect(Quarantine.mark(file, sender: "billing@example.com"))
        #expect(Quarantine.isMarked(file))
        // A copy (Save to Downloads, Save As) keeps the flag.
        let copy = dir.appendingPathComponent("copy.command")
        try FileManager.default.copyItem(at: file, to: copy)
        #expect(Quarantine.isMarked(copy))
    }

    @Test func propertiesSayMailAttachment() {
        let p = Quarantine.properties(sender: "a@example.com")
        #expect(p[kLSQuarantineTypeKey as String] as? String == kLSQuarantineTypeEmailAttachment as String)
        #expect((p[kLSQuarantineOriginURLKey as String] as? URL)?.absoluteString == "mailto:a@example.com")
    }
}
#endif
