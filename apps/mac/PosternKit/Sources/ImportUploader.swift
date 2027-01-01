import Foundation

/// Imports .mbox, .eml (and .pst, where the Hub reads it) files into one folder: one job per
/// mbox/pst file, one job for all .eml files. mbox/pst go up in chunks (an access gateway such
/// as Cloudflare refuses bodies over 100 MB); a lost answer is safe because the Hub says where
/// it is (409 with `received`). After the upload the Hub imports in the background; this waits
/// for it and adds up the counts.
public struct ImportUploader: Sendable {
    public static let chunkSize = 32 * 1024 * 1024
    public static let maxEMLSize: Int64 = 50 * 1024 * 1024

    public struct Progress: Sendable, Equatable {
        public enum Phase: Sendable, Equatable { case uploading, importing, done }
        public var phase: Phase
        public var bytesSent: Int64
        public var bytesTotal: Int64
        public var imported: Int
        public var failed: Int
        /// Messages found so far in the files the Hub has started on (nil: not known yet).
        public var total: Int?

        /// 0…1 for a progress bar: the upload is the first half, the import the second.
        public var fraction: Double {
            switch phase {
            case .done: return 1
            case .uploading: return bytesTotal > 0 ? 0.5 * Double(bytesSent) / Double(bytesTotal) : 0
            case .importing:
                guard let total, total > 0 else { return 0.5 }
                return 0.5 + 0.5 * min(1, Double(imported + failed) / Double(total))
            }
        }
    }

    public struct Result: Sendable, Equatable {
        public var imported: Int
        public var failed: Int
        /// The first error a job reported (a job that failed as a whole).
        public var error: String?
    }

    public enum ImportError: Error, LocalizedError, Equatable {
        case unsupported(String)
        case tooLarge(String)
        case emptyFolder(String)
        case outlookData(String)
        /// The Hub no longer has the job: it restarted.
        case interrupted

        public var errorDescription: String? {
            switch self {
            case .unsupported(let name): String(localized: "\(name) isn’t an .mbox or .eml file.")
            case .emptyFolder(let name): String(localized: "There’s no mail in \(name). Choose .mbox or .eml files, or the folder Apple Mail exported.")
            case .outlookData: ImportUploader.outlookHint
            case .interrupted: String(localized: "The import stopped because your Hub restarted. Messages imported so far stay in the folder: check it before you import again.")
            case .tooLarge(let name): String(localized: "\(name) is larger than 50 MB.")
            }
        }
    }

    /// What someone coming from Outlook for Windows needs to know (the same words in every app).
    public static var outlookHint: String {
        String(localized: "Outlook for Windows saves mail as a .pst file, which Postern can't read. Import it into Thunderbird first, then save the folders as .mbox.")
    }

    let api: APIClient
    let pollInterval: Duration

    public init(api: APIClient, pollInterval: Duration = .seconds(1)) {
        self.api = api
        self.pollInterval = pollInterval
    }

    /// Uploads `files` into `folderId` and waits until the Hub has imported them.
    /// Cancelling the task cancels the Hub's job too.
    public func run(files: [URL], folderId: ID, progress: @Sendable (Progress) -> Void) async throws -> Result {
        var groups: [(ImportFormat, [URL])] = []
        var emls: [URL] = []
        let files = try ImportSources.expand(files)
        for f in files {
            if f.pathExtension.lowercased() == "pst" { throw ImportError.outlookData(f.lastPathComponent) }
            guard let format = ImportSources.format(of: f) else { throw ImportError.unsupported(f.lastPathComponent) }
            if format == .eml {
                if Self.size(of: f) > Self.maxEMLSize { throw ImportError.tooLarge(f.lastPathComponent) }
                emls.append(f)
            } else {
                groups.append((format, [f]))
            }
        }
        if !emls.isEmpty { groups.append((.eml, emls)) }

        var p = Progress(phase: .uploading, bytesSent: 0, bytesTotal: files.reduce(0) { $0 + Self.size(of: $1) }, imported: 0, failed: 0, total: nil)
        progress(p)
        var jobs: [ID] = []
        do {
            for (format, urls) in groups {
                let job = try await api.startImport(folderId: folderId, format: format)
                jobs.append(job.id)
                if format == .eml {
                    for u in urls {
                        try Task.checkCancellation()
                        let data = try Data(contentsOf: u)
                        try await api.uploadImportFile(jobId: job.id, data: data)
                        p.bytesSent += Int64(data.count)
                        progress(p)
                    }
                } else {
                    let start = p.bytesSent
                    try await uploadChunks(of: urls[0], jobId: job.id) { sent in
                        p.bytesSent = start + sent
                        progress(p)
                    }
                }
                _ = try await api.finishImport(jobId: job.id)
            }

            p.phase = .importing
            progress(p)
            var latest: [ID: ImportJob] = [:]
            // The Hub works on alone: a moment without an answer is no reason to say the import
            // failed (the person would start it again and get every message twice).
            var misses = 0
            while true {
                do {
                    for id in jobs where latest[id]?.isFinished != true {
                        latest[id] = try await api.importJob(id)
                    }
                    misses = 0
                } catch let error as APIError where error.isPassing && misses < 60 {
                    misses += 1
                }
                let all = jobs.compactMap { latest[$0] }
                p.imported = all.reduce(0) { $0 + $1.imported }
                p.failed = all.reduce(0) { $0 + $1.failed }
                let totals = all.compactMap(\.total)
                p.total = totals.isEmpty ? nil : totals.reduce(0, +)
                if all.count == jobs.count, all.allSatisfy(\.isFinished) {
                    p.phase = .done
                    progress(p)
                    return Result(imported: p.imported, failed: p.failed, error: all.first { $0.state == .failed }?.error)
                }
                progress(p)
                try await Task.sleep(for: pollInterval)
            }
        } catch {
            if error is CancellationError || Task.isCancelled {
                let started = jobs
                let api = self.api
                // The task is cancelled; tell the Hub from a fresh one.
                Task.detached { for id in started { try? await api.cancelImport(id) } }
            }
            if !jobs.isEmpty, (error as? APIError)?.status == 404 { throw ImportError.interrupted }
            throw error
        }
    }

    /// Sends a file in chunks from wherever the Hub says it is.
    func uploadChunks(of file: URL, jobId: ID, sent: (Int64) -> Void) async throws {
        let handle = try FileHandle(forReadingFrom: file)
        defer { try? handle.close() }
        let size = Self.size(of: file)
        var offset: Int64 = 0
        var resumes = 0
        while offset < size {
            try Task.checkCancellation()
            try handle.seek(toOffset: UInt64(offset))
            let chunk = try handle.read(upToCount: Self.chunkSize) ?? Data()
            if chunk.isEmpty { break }
            switch try await api.uploadImportChunk(jobId: jobId, offset: offset, data: chunk) {
            case .accepted:
                offset += Int64(chunk.count)
                resumes = 0
            case .resume(let received):
                resumes += 1
                if resumes > 3 || received < 0 || received > size {
                    throw APIError.server(status: 409, code: "conflict", message: String(localized: "The upload got out of step with the Hub."))
                }
                offset = received
            }
            sent(offset)
        }
    }

    static func size(of url: URL) -> Int64 {
        ((try? FileManager.default.attributesOfItem(atPath: url.path))?[.size] as? NSNumber)?.int64Value ?? 0
    }
}
