import Foundation

/// Reading depth and import/export calls (batch 2D). Every route may be missing on an older
/// Hub: callers treat a 404 (`APIError.isNotFound`) as "not offered" and hide the feature.
extension APIClient {
    // MARK: Reading

    /// GET /messages/{id}/body?format=text: only `text` (the text/plain part, else the HTML as
    /// text), with `quoteLine` when found. For "Show as plain text".
    public func plainTextBody(messageId: ID) async throws -> MessageBody {
        try await send("GET", "/api/v1/messages/\(Self.escape(messageId))/body", query: [.init(name: "format", value: "text")])
    }

    /// GET /attachments/{id}/message: an attached message (message/rfc822 or .eml) as a message.
    /// `loadRemote`: nil = the user's setting; true/false = load or block remote pictures now.
    public func embeddedMessage(attachmentId: ID, loadRemote: Bool? = nil) async throws -> EmbeddedMessage {
        var q: [URLQueryItem] = []
        if let loadRemote { q.append(.init(name: "remote", value: loadRemote ? "load" : "block")) }
        return try await send("GET", "/api/v1/attachments/\(Self.escape(attachmentId))/message", query: q)
    }

    /// GET /messages/{id}/attachments.zip: every file of a message in one zip (404: none).
    public func attachmentsZip(messageId: ID) async throws -> Data {
        var r = request("GET", "/api/v1/messages/\(Self.escape(messageId))/attachments.zip")
        r.timeoutInterval = 600
        r.setValue("application/zip, */*", forHTTPHeaderField: "Accept")
        return try await perform(r)
    }

    // MARK: Import

    /// POST /import: starts an import into a folder. 400 for a format the Hub can't read (PST).
    public func startImport(folderId: ID, format: ImportFormat) async throws -> ImportJob {
        struct Body: Encodable { var folderId: String; var format: String }
        return try await send("POST", "/api/v1/import", json: Body(folderId: folderId, format: format.rawValue))
    }

    /// The answer to one chunk of an mbox/pst upload.
    public enum ChunkResult: Sendable, Equatable {
        /// Stored; the job as it is now.
        case accepted(ImportJob)
        /// The offset was not where the Hub is (a lost answer, a retry): go on from `received`.
        case resume(received: Int64)
    }

    /// PUT /import/{id}/data?offset=: the next chunk (≤ 32 MiB) of an mbox or pst file.
    public func uploadImportChunk(jobId: ID, offset: Int64, data: Data) async throws -> ChunkResult {
        var r = request("PUT", "/api/v1/import/\(Self.escape(jobId))/data", query: [.init(name: "offset", value: String(offset))])
        r.httpBody = data
        r.timeoutInterval = 600
        r.setValue("application/octet-stream", forHTTPHeaderField: "Content-Type")
        let (answer, http) = try await performRaw(r)
        if http.statusCode == 409, let received = Self.receivedOffset(in: answer) { return .resume(received: received) }
        try check(answer, http)
        if let job = try? APIJSON.decoder().decode(ImportJob.self, from: answer) { return .accepted(job) }
        // An answer without the job: the chunk is in.
        return .accepted(ImportJob(id: jobId, folderId: "", format: .mbox, state: .uploading, received: offset + Int64(data.count)))
    }

    /// The Hub's byte count in a 409 answer: `received` at the top, in `error`, or in `error.details`.
    static func receivedOffset(in data: Data) -> Int64? {
        guard let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any] else { return nil }
        func number(_ v: Any?) -> Int64? { (v as? NSNumber)?.int64Value }
        if let n = number(obj["received"]) { return n }
        let error = obj["error"] as? [String: Any]
        if let n = number(error?["received"]) { return n }
        return number((error?["details"] as? [String: Any])?["received"])
    }

    /// POST /import/{id}/files: one whole .eml file (≤ 50 MiB).
    public func uploadImportFile(jobId: ID, data: Data) async throws {
        var r = request("POST", "/api/v1/import/\(Self.escape(jobId))/files")
        r.httpBody = data
        r.timeoutInterval = 600
        r.setValue("message/rfc822", forHTTPHeaderField: "Content-Type")
        _ = try await perform(r)
    }

    /// POST /import/{id}/finish: everything is uploaded; the Hub imports in the background.
    public func finishImport(jobId: ID) async throws -> ImportJob {
        try await send("POST", "/api/v1/import/\(Self.escape(jobId))/finish")
    }

    public func importJob(_ jobId: ID) async throws -> ImportJob {
        try await send("GET", "/api/v1/import/\(Self.escape(jobId))")
    }

    /// DELETE /import/{id}: stops the import and drops what was uploaded.
    public func cancelImport(_ jobId: ID) async throws {
        try await sendNoContentOrJSON("DELETE", "/api/v1/import/\(Self.escape(jobId))")
    }

    // MARK: Export

    /// POST /folders/{id}/export: a signed address (valid 10 minutes, no session needed) that
    /// streams the folder as one .mbox file.
    public func folderExportURL(folderId: ID) async throws -> URL {
        struct R: Decodable { var url: String }
        let r: R = try await send("POST", "/api/v1/folders/\(Self.escape(folderId))/export")
        return resolve(r.url)
    }

    /// A Hub-relative address ("/api/v1/…?sig=…") made absolute against this client's Hub.
    public func resolve(_ relative: String) -> URL {
        if let u = URL(string: relative), u.scheme != nil { return u }
        return URL(string: relative, relativeTo: baseURL)?.absoluteURL ?? baseURL
    }

    /// Streams a signed Hub address (an export) into `destination`, replacing what is there.
    /// Sends the access-gateway headers, not the session.
    public func download(_ url: URL, to destination: URL) async throws {
        var r = URLRequest(url: url)
        r.timeoutInterval = 3600
        r.setValue(APIClient.clientKind, forHTTPHeaderField: "X-MC-Client")
        r.setValue("*/*", forHTTPHeaderField: "Accept")
        for (k, v) in edgeHeaders { r.setValue(v, forHTTPHeaderField: k) }
        let temp: URL
        let response: URLResponse
        do {
            (temp, response) = try await session.download(for: r)
        } catch let e as URLError where e.code == .cancelled {
            throw CancellationError()
        } catch {
            throw APIError.transport(error.localizedDescription)
        }
        guard let http = response as? HTTPURLResponse else { throw APIError.transport(String(localized: "No HTTP answer")) }
        if (300...399).contains(http.statusCode) { throw APIError.gateway }
        guard (200...299).contains(http.statusCode) else {
            let data = (try? Data(contentsOf: temp)) ?? Data()
            try? FileManager.default.removeItem(at: temp)
            try check(data, http)
            return
        }
        let fm = FileManager.default
        if fm.fileExists(atPath: destination.path) { try fm.removeItem(at: destination) }
        try fm.moveItem(at: temp, to: destination)
    }
}
