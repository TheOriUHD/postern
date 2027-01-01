import Foundation
import SQLite3

/// A copy on the device of a message being written, until the draft is saved. It is what is
/// left when the app is closed or killed before that.
public struct UnsentDraft: Codable, Sendable, Equatable {
    /// Hub address and user: another account never picks it up.
    public var owner: String
    public var draft: DraftInput
    /// A draft with `draft.id` already exists, so this changes it.
    public var exists: Bool
    /// The text a send handed over, its outcome not yet known.
    public var handed: DraftInput?

    public init(owner: String, draft: DraftInput, exists: Bool, handed: DraftInput? = nil) {
        self.owner = owner
        self.draft = draft
        self.exists = exists
        self.handed = handed
    }
}

public struct DraftSafe: Sendable {
    public let folder: URL

    public init(folder: URL) { self.folder = folder }

    public static var standard: DraftSafe {
        DraftSafe(folder: URL.applicationSupportDirectory.appending(path: "unsent", directoryHint: .isDirectory))
    }

    public static func owner(hub: String, userId: String) -> String { "\(hub)|\(userId)" }

    private func file(_ key: String) -> URL {
        folder.appending(path: key.filter { $0.isLetter || $0.isNumber || $0 == "_" || $0 == "-" } + ".json")
    }

    /// `key` stays the same for one composer, even when its draft id changes.
    public func write(_ copy: UnsentDraft, key: String) {
        try? FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        guard let data = try? JSONEncoder().encode(copy) else { return }
        #if os(iOS)
        try? data.write(to: file(key), options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
        #else
        try? data.write(to: file(key), options: .atomic)
        #endif
    }

    public func remove(key: String) { try? FileManager.default.removeItem(at: file(key)) }

    public func removeAll() { try? FileManager.default.removeItem(at: folder) }

    public func all(owner: String) -> [(key: String, copy: UnsentDraft)] {
        let files = (try? FileManager.default.contentsOfDirectory(at: folder, includingPropertiesForKeys: nil)) ?? []
        return files.compactMap { url in
            guard url.pathExtension == "json", let data = try? Data(contentsOf: url),
                  let copy = try? JSONDecoder().decode(UnsentDraft.self, from: data), copy.owner == owner else { return nil }
            return (url.deletingPathExtension().lastPathComponent, copy)
        }
    }
}

/// Unsent text of the app this one replaces (apps/mobile/src/lib/localDrafts.ts), kept in
/// expo-sqlite's key-value store.
public enum LegacyDrafts {
    private static let prefix = "mailclient.compose.v1/"
    private static let quoteSuffix = "#quote"

    public static var database: URL {
        URL.documentsDirectory.appending(path: "SQLite/ExpoSQLiteStorage")
    }

    private struct Stored: Decodable {
        struct Fields: Decodable {
            struct Meta: Decodable {
                var replyMode: ReplyMode?
                var inReplyToMessageId: String?
                var forwardOfMessageId: String?
                var includeOriginalAttachments: Bool?
                var inReplyToHeader: String?
                var referencesHeader: [String]?
            }
            struct File: Decodable { var id: String }
            var identityId: String?
            var to: [Address]?
            var cc: [Address]?
            var bcc: [Address]?
            var subject: String?
            var text: String?
            var signatureOff: Bool?
            var quoteHasSignature: Bool?
            var attachments: [File]?
            var extraAttachmentIds: [String]?
            var meta: Meta?
        }
        var v: Int
        var key: String
        var owner: String
        var draftId: String?
        var createId: String
        var baseUpdatedAt: String?
        var synced: Bool?
        var fields: Fields
    }

    /// This user's copies that never reached a draft. `signature` is the sender's, as HTML.
    public static func read(_ database: URL, userId: String, owner: String, signature: (String?) -> String?) -> [(key: String, copy: UnsentDraft)] {
        let rows = values(database)
        return rows.compactMap { row in
            guard row.key.hasPrefix(prefix), !row.key.hasSuffix(quoteSuffix),
                  let s = try? JSONDecoder().decode(Stored.self, from: Data(row.value.utf8)),
                  s.v == 1, s.synced != true, s.owner.hasPrefix("\(userId):"), !s.owner.hasSuffix(":demo") else { return nil }
            let f = s.fields
            let sig = f.signatureOff == true || f.quoteHasSignature == true ? nil : signature(f.identityId).flatMap { $0.isEmpty ? nil : $0 }
            let text = f.text ?? ""
            let html = DraftHTML.join(.init(body: text.isEmpty ? DraftHTML.emptyBody : MailtoLink.textToHTML(text),
                                            signature: sig, signatureRemoved: f.signatureOff == true,
                                            quote: rows[row.key + quoteSuffix] ?? ""))
            let draft = DraftInput(id: s.draftId ?? s.createId, identityId: f.identityId, to: f.to ?? [], cc: f.cc ?? [], bcc: f.bcc ?? [],
                                   subject: f.subject ?? "", html: html,
                                   attachmentIds: (f.attachments ?? []).map(\.id) + (f.extraAttachmentIds ?? []),
                                   replyMode: f.meta?.replyMode, inReplyToMessageId: f.meta?.inReplyToMessageId,
                                   forwardOfMessageId: f.meta?.forwardOfMessageId,
                                   includeOriginalAttachments: f.meta?.includeOriginalAttachments,
                                   inReplyToHeader: f.meta?.inReplyToHeader, referencesHeader: f.meta?.referencesHeader,
                                   baseUpdatedAt: s.draftId == nil ? nil : s.baseUpdatedAt)
            return ("legacy-" + s.createId, UnsentDraft(owner: owner, draft: draft, exists: s.draftId != nil))
        }
    }

    static func values(_ database: URL) -> [String: String] {
        var db: OpaquePointer?
        // Read-write so a write-ahead log left by a killed app is taken in.
        guard FileManager.default.fileExists(atPath: database.path),
              sqlite3_open_v2(database.path, &db, SQLITE_OPEN_READWRITE, nil) == SQLITE_OK else {
            sqlite3_close(db)
            return [:]
        }
        defer { sqlite3_close(db) }
        var query: OpaquePointer?
        guard sqlite3_prepare_v2(db, "SELECT key, value FROM storage", -1, &query, nil) == SQLITE_OK else { return [:] }
        defer { sqlite3_finalize(query) }
        var out: [String: String] = [:]
        while sqlite3_step(query) == SQLITE_ROW {
            guard let k = sqlite3_column_text(query, 0), let v = sqlite3_column_text(query, 1) else { continue }
            out[String(cString: k)] = String(cString: v)
        }
        return out
    }
}

extension MailStore {
    /// Turns unsent copies left behind into drafts. Returns the last one saved and how many.
    public func recover(_ copies: [(key: String, copy: UnsentDraft)], from safe: DraftSafe) async -> (last: ID?, count: Int) {
        var last: ID?
        var count = 0
        for (key, copy) in copies {
            var body = copy.draft
            let saved: Draft
            do {
                // Sent meanwhile exactly as it is here (the answer was lost): nothing to recover.
                if let id = body.id, let handed = copy.handed, SendRecovery.sameMessage(handed, body),
                   SendRecovery.item(in: try await api.outbox(), draftId: id).map({ $0.status != .failed }) == true {
                    safe.remove(key: key)
                    continue
                }
                if copy.exists, let id = body.id {
                    do {
                        saved = try await api.updateDraft(id, body)
                    } catch let e as APIError where e.isNotFound || e.isConflict {
                        // Gone, sent or changed elsewhere meanwhile: keep this one beside it.
                        body.id = nil
                        body.baseUpdatedAt = nil
                        saved = try await api.createDraft(body)
                    }
                } else {
                    do {
                        saved = try await api.createDraft(body)
                    } catch let e as APIError where e.isConflict {
                        body.id = nil
                        saved = try await api.createDraft(body)
                    }
                }
            } catch {
                continue // stays for the next start
            }
            safe.remove(key: key)
            noteDraft(saved)
            last = saved.id
            count += 1
        }
        return (last, count)
    }
}
