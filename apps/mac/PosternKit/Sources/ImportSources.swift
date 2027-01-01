import Foundation

/// The mail files behind what a person picked. Apple Mail's "Export Mailbox" saves a folder
/// "Name.mbox" holding a file called "mbox" (and child mailboxes as folders of their own), and
/// Thunderbird's folders are mbox files without an extension, so both folders and such files count.
public enum ImportSources {
    public static func expand(_ picked: [URL]) throws -> [URL] {
        var out: [URL] = []
        for url in picked {
            if isDirectory(url) {
                let found = mailFiles(in: url)
                if found.isEmpty { throw ImportUploader.ImportError.emptyFolder(url.lastPathComponent) }
                out += found
            } else if url.pathExtension.isEmpty {
                guard looksLikeMbox(url) else { throw ImportUploader.ImportError.unsupported(url.lastPathComponent) }
                out.append(url)
            } else {
                out.append(url)
            }
        }
        return out
    }

    /// The format a file that `expand` returned goes up as (nil: not something Postern imports).
    static func format(of url: URL) -> ImportFormat? {
        url.pathExtension.isEmpty ? .mbox : ImportFormat(fileExtension: url.pathExtension)
    }

    private static func isDirectory(_ url: URL) -> Bool {
        (try? url.resourceValues(forKeys: [.isDirectoryKey]))?.isDirectory == true
    }

    private static func mailFiles(in folder: URL) -> [URL] {
        let children = (try? FileManager.default.contentsOfDirectory(at: folder, includingPropertiesForKeys: [.isDirectoryKey],
                                                                     options: [.skipsHiddenFiles])) ?? []
        return children.sorted { $0.path < $1.path }.flatMap { url -> [URL] in
            if isDirectory(url) { return mailFiles(in: url) }
            // "mbox" inside an Apple Mail export; "table_of_contents" beside it is not mail.
            let ext = url.pathExtension.lowercased()
            if ["mbox", "mbx", "eml"].contains(ext) { return [url] }
            return ext.isEmpty && looksLikeMbox(url) ? [url] : []
        }
    }

    private static func looksLikeMbox(_ url: URL) -> Bool {
        guard let handle = try? FileHandle(forReadingFrom: url) else { return false }
        defer { try? handle.close() }
        return (try? handle.read(upToCount: 5)) == Data("From ".utf8)
    }
}
