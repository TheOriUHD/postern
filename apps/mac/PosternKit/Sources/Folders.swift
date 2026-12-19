import Foundation

// Folder management (apps/web/src/features/mail/folderModel.ts and FolderMenu.tsx): the Hub
// calls, which folders can be changed and where they may go, what deleting one does, the folders
// a conversation can be moved to (recent ones first), and which folders the sidebar shows.

// MARK: - Hub calls

/// Where a folder goes when it is moved: under another folder, or to the top level.
public enum FolderParent: Sendable, Hashable {
    case topLevel
    case folder(ID)
}

/// A rename or move made from this device, so the folder on screen can follow it (on IMAP the
/// folder, and every folder below it, gets a new id).
public struct FolderRename: Sendable, Hashable {
    public var mailboxId: ID
    public var from: String
    public var to: String
    public var at: Date

    public init(mailboxId: ID, from: String, to: String, at: Date = .now) {
        self.mailboxId = mailboxId
        self.from = from
        self.to = to
        self.at = at
    }

    /// Recent enough to follow (the new folders arrive through the change feed shortly after).
    public var isFresh: Bool { Date.now.timeIntervalSince(at) < 15 }
}

extension APIClient {
    /// POST /api/v1/folders: creates a folder at the provider (409 when the parent has one of that name).
    public func createFolder(mailboxId: ID, name: String, parentId: ID? = nil) async throws -> Folder {
        struct Body: Encodable { var mailboxId: ID; var name: String; var parentId: ID? }
        return try await send("POST", "/api/v1/folders", json: Body(mailboxId: mailboxId, name: name, parentId: parentId))
    }

    /// PUT /api/v1/folders/{id}: renames and/or moves a custom folder with its subfolders. IMAP
    /// folders come back with a new id.
    public func updateFolder(_ id: ID, name: String? = nil, parent: FolderParent? = nil) async throws -> Folder {
        try await send("PUT", "/api/v1/folders/\(Self.escape(id))", json: Self.updateFolderBody(name: name, parent: parent))
    }

    static func updateFolderBody(name: String?, parent: FolderParent?) -> [String: JSONValue] {
        var body: [String: JSONValue] = [:]
        if let name { body["name"] = .string(name) }
        switch parent {
        case .topLevel: body["parentId"] = .null
        case .folder(let p): body["parentId"] = .string(p)
        case nil: break
        }
        return body
    }

    /// DELETE /api/v1/folders/{id}: deletes the folder and its subfolders; returns every id that went.
    public func deleteFolder(_ id: ID) async throws -> [ID] {
        struct Result: Decodable { var deletedIds: [ID]? }
        let r: Result = try await send("DELETE", "/api/v1/folders/\(Self.escape(id))")
        return r.deletedIds ?? [id]
    }

    /// PATCH /api/v1/folders/{id}: favorite, hidden, order and colour, synced to every device.
    /// An empty `color` removes it.
    public func updateFolderPrefs(_ id: ID, favorite: Bool? = nil, hidden: Bool? = nil, sortOrder: Int? = nil, color: String? = nil) async throws -> Folder {
        var body: [String: JSONValue] = [:]
        if let favorite { body["favorite"] = .bool(favorite) }
        if let hidden { body["hidden"] = .bool(hidden) }
        if let sortOrder { body["sortOrder"] = .number(Double(sortOrder)) }
        if let color { body["color"] = .string(color) }
        return try await send("PATCH", "/api/v1/folders/\(Self.escape(id))", json: body)
    }
}

// MARK: - Store operations

extension MailStore {
    /// Creates a folder and puts it in the store at once.
    public func createFolder(mailboxId: ID, name: String, parentId: ID? = nil) async throws -> Folder {
        let f = try await api.createFolder(mailboxId: mailboxId, name: name.trimmingCharacters(in: .whitespacesAndNewlines), parentId: parentId)
        noteFolder(f)
        return f
    }

    /// Renames and/or moves a custom folder. When the id changed (IMAP), the old one is gone and
    /// the subfolders follow through the change feed.
    @discardableResult
    public func changeFolder(_ f: Folder, name: String? = nil, parent: FolderParent? = nil) async throws -> Folder {
        let next = try await api.updateFolder(f.id, name: name?.trimmingCharacters(in: .whitespacesAndNewlines), parent: parent)
        noteFolderRename(FolderRename(mailboxId: f.mailboxId, from: f.path, to: next.path))
        if next.id != f.id { forgetFolders([f.id]) }
        noteFolder(next)
        Task { await pull() }
        return next
    }

    /// Deletes a custom folder and its subfolders; returns the ids that went.
    @discardableResult
    public func deleteFolder(_ f: Folder) async throws -> [ID] {
        let ids = try await api.deleteFolder(f.id)
        forgetFolders(ids + [f.id])
        Task { await pull() }
        return ids
    }

    /// Favorite, hidden or colour: shown at once, put back if the Hub says no.
    public func setFolderPrefs(_ f: Folder, favorite: Bool? = nil, hidden: Bool? = nil, color: String? = nil) async throws {
        var local = f
        if let favorite { local.favorite = favorite }
        if let hidden { local.hidden = hidden }
        if let color { local.color = color.isEmpty ? nil : color }
        noteFolder(local)
        do {
            noteFolder(try await api.updateFolderPrefs(f.id, favorite: favorite, hidden: hidden, color: color))
        } catch {
            if var now = folder(f.id) {
                now.favorite = f.favorite
                now.hidden = f.hidden
                now.color = f.color
                noteFolder(now)
            }
            throw error
        }
    }

    /// The folder `id` went away: where it is now (followed by path), or nil when it is just gone
    /// (go to its mailbox's inbox: `goneFolders[id]?.mailboxId`). `waiting` is true while a rename
    /// from this device is still arriving.
    public func whereFolderWent(_ id: ID) -> (folder: Folder?, waiting: Bool) {
        guard folder(id) == nil, let gone = goneFolders[id] else { return (nil, false) }
        let rename = lastFolderRename.flatMap { $0.isFresh ? $0 : nil }
        if let now = FolderModel.follow(gone, in: folders, rename: rename) { return (now, false) }
        if let r = rename, r.mailboxId == gone.mailboxId, gone.path == r.from || gone.path.hasPrefix(r.from + "/") { return (nil, true) }
        return (nil, false)
    }
}

// MARK: - Rules

public enum FolderModel {
    /// The same colours as tags (web FOLDER_COLORS).
    public static let palette: [String] = ["#3b6cf6", "#e5484d", "#30a46c", "#f5a524", "#8e4ec6", "#12a594", "#d6409f", "#6e56cf"]

    public static func colorName(_ hex: String) -> String {
        switch hex.lowercased() {
        case "#3b6cf6": String(localized: "Blue")
        case "#e5484d": String(localized: "Red")
        case "#30a46c": String(localized: "Green")
        case "#f5a524": String(localized: "Amber")
        case "#8e4ec6": String(localized: "Purple")
        case "#12a594": String(localized: "Teal")
        case "#d6409f": String(localized: "Pink")
        case "#6e56cf": String(localized: "Violet")
        default: hex
        }
    }

    /// Only the user's own folders can be renamed, moved or deleted; inbox, sent, trash… stay.
    public static func isCustom(_ f: Folder) -> Bool { f.role == .custom }

    /// Gmail labels can't go under the inbox; IMAP, Outlook and JMAP folders can.
    public static func canHoldFolders(_ f: Folder, mailbox: Mailbox?) -> Bool {
        f.role == .custom || (f.role == .inbox && mailbox?.provider != "gmail")
    }

    /// The folder and every folder below it.
    public static func subtreeIds(_ folders: [Folder], root: ID) -> Set<ID> {
        var out: Set<ID> = [root]
        var grew = true
        while grew {
            grew = false
            for f in folders where !out.contains(f.id) {
                if let p = f.parentId, out.contains(p) {
                    out.insert(f.id)
                    grew = true
                }
            }
        }
        return out
    }

    /// Where `folder` can be moved inside its mailbox: folders that can hold folders, except
    /// itself, its subfolders and the parent it is in now. `topLevel`: whether "Top Level" is a move.
    public static func moveDestinations(_ folder: Folder, in folders: [Folder], mailbox: Mailbox?, showHidden: Bool = false) -> (topLevel: Bool, parents: [Folder]) {
        let list = folders.filter { $0.mailboxId == folder.mailboxId }
        let own = subtreeIds(list, root: folder.id)
        let parents = list
            .filter { !own.contains($0.id) && $0.id != folder.parentId && canHoldFolders($0, mailbox: mailbox) && (showHidden || !$0.hidden) }
            .sorted { a, b in
                if a.role == .inbox || b.role == .inbox { return a.role == .inbox && b.role != .inbox }
                return a.path.localizedStandardCompare(b.path) == .orderedAscending
            }
        return (folder.parentId != nil, parents)
    }

    /// Can a dragged folder be dropped onto `target` (nil: the mailbox itself, the top level)?
    public static func canNest(_ folder: Folder, into target: Folder?, in folders: [Folder], mailbox: Mailbox?) -> Bool {
        guard isCustom(folder) else { return false }
        guard let target else { return folder.parentId != nil }
        if target.mailboxId != folder.mailboxId || target.id == folder.parentId || target.id == folder.id { return false }
        if !canHoldFolders(target, mailbox: mailbox) { return false }
        return !subtreeIds(folders, root: folder.id).contains(target.id)
    }

    /// Is `name` already used next to where the folder would go? (The Hub answers 409 too.)
    public static func nameTaken(_ name: String, in folders: [Folder], mailboxId: ID, parentId: ID?, except: ID? = nil) -> Bool {
        let n = name.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        return folders.contains { $0.id != except && $0.mailboxId == mailboxId && $0.parentId == parentId && $0.name.lowercased() == n }
    }

    /// What's wrong with a name, or nil. Mirrors the Hub's rules.
    public static func nameProblem(_ name: String) -> String? {
        let n = name.trimmingCharacters(in: .whitespacesAndNewlines)
        if n.isEmpty { return String(localized: "Enter a folder name.") }
        if n.count > 200 { return String(localized: "That name is too long.") }
        if n.contains("/") || n.contains("\\") { return String(localized: "A folder name can't contain / or \\.") }
        return nil
    }

    /// The question a delete asks: what goes, and what happens to the mail.
    public static func deleteQuestion(_ folder: Folder, in folders: [Folder], mailbox: Mailbox?) -> (title: String, message: String, subfolders: Int) {
        let subfolders = subtreeIds(folders, root: folder.id).count - 1
        let what: String = switch subfolders {
        case 0: String(localized: "“\(folder.name)” is deleted.")
        case 1: String(localized: "“\(folder.name)” and its subfolder are deleted.")
        default: String(localized: "“\(folder.name)” and its \(subfolders) subfolders are deleted.")
        }
        let mail = mailbox?.folderDelete == .keep
            ? String(localized: "Conversations keep their other labels and stay in All Mail.")
            : String(localized: "Its mail moves to the trash.")
        return (String(localized: "Delete “\(folder.name)”?"), "\(what) \(mail)", subfolders)
    }

    static let notATarget: Set<FolderRole> = [.drafts, .sent, .all, .starred, .important]

    /// Folders a conversation can be moved into (any mailbox): selectable, not Sent, Drafts or
    /// All Mail, not hidden.
    public static func isMoveTarget(_ f: Folder) -> Bool {
        f.selectable && !notATarget.contains(f.role) && !f.hidden
    }

    /// The command that moves conversations to `folder`. Inside their own mailbox, Inbox,
    /// Archive, Trash and Junk use their own commands; to another mailbox it is always a move (the
    /// Hub copies the mail there and puts the originals in the trash). `threads` are the summaries
    /// known for the ids; an unknown one counts as in the folder's mailbox.
    public static func moveCommand(_ ids: [ID], to folder: Folder, threads: [ThreadSummary]) -> (command: MailCommand, acrossMailboxes: Bool) {
        let byId = Dictionary(threads.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
        let across = ids.contains { id in byId[id].map { !$0.mailboxIds.contains(folder.mailboxId) } ?? false }
        if !across {
            switch folder.role {
            case .inbox: return (.moveToInbox(threadIds: ids), false)
            case .archive: return (.archive(threadIds: ids), false)
            case .trash: return (.trash(threadIds: ids), false)
            case .spam: return (.spam(threadIds: ids, spam: true), false)
            default: break
            }
        }
        return (.move(threadIds: ids, folderId: folder.id), across)
    }

    // MARK: Recent move targets

    public static let recentsKey = "moveRecents"
    public static let recentsMax = 5

    /// The newest first, each once, at most `max`.
    public static func pushRecent(_ list: [ID], _ id: ID, max: Int = recentsMax) -> [ID] {
        Array(([id] + list.filter { $0 != id }).prefix(max))
    }

    public static func readRecents(_ defaults: UserDefaults = .standard) -> [ID] {
        Array((defaults.stringArray(forKey: recentsKey) ?? []).prefix(recentsMax))
    }

    public static func rememberMoveTarget(_ id: ID, _ defaults: UserDefaults = .standard) {
        defaults.set(pushRecent(readRecents(defaults), id), forKey: recentsKey)
    }

    /// Recent targets that still exist and can be moved to, in order.
    public static func recentTargets(_ recents: [ID], in folders: [Folder]) -> [Folder] {
        let byId = Dictionary(folders.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
        return recents.compactMap { byId[$0] }.filter(isMoveTarget)
    }

    // MARK: Sidebar

    /// One mailbox's folders under its row (the row itself is the inbox): system folders first,
    /// then the user's as a tree, hidden ones only when shown. Children follow their parent.
    public static func sidebarFolders(_ folders: [Folder], mailbox: ID, showHidden: Bool) -> [(folder: Folder, depth: Int)] {
        let visible = folders.filter { $0.mailboxId == mailbox && $0.selectable && $0.role != .inbox && (showHidden || !$0.hidden) }
        return FolderTree.build(visible)
    }

    /// The Favorites section: favorite folders of the mailboxes on screen, in mailbox order.
    public static func favorites(_ folders: [Folder], mailboxes: [Mailbox], showHidden: Bool) -> [Folder] {
        let order = Dictionary(mailboxes.enumerated().map { ($1.id, $0) }, uniquingKeysWith: { a, _ in a })
        return folders
            .filter { $0.favorite && order[$0.mailboxId] != nil && (showHidden || !$0.hidden) }
            .sorted { a, b in
                let ma = order[a.mailboxId] ?? 0, mb = order[b.mailboxId] ?? 0
                if ma != mb { return ma < mb }
                if a.sortOrder != b.sortOrder { return a.sortOrder < b.sortOrder }
                return a.path.localizedStandardCompare(b.path) == .orderedAscending
            }
    }

    /// The folder on screen went away (renamed on IMAP, where the id follows the name; moved; or
    /// deleted). Where to go: the folder at its new path when a rename is known, else the same
    /// path, else nil (the caller goes to the mailbox's inbox).
    public static func follow(_ gone: Folder, in folders: [Folder], rename: FolderRename?) -> Folder? {
        var path = gone.path
        if let r = rename, r.mailboxId == gone.mailboxId {
            if path == r.from { path = r.to } else if path.hasPrefix(r.from + "/") { path = r.to + path.dropFirst(r.from.count) }
        }
        return folders.first { $0.mailboxId == gone.mailboxId && $0.path == path && $0.id != gone.id }
    }
}

// MARK: - Drag and drop

/// Text dragged inside the mail window: conversations from the list ("postern:threads:a,b"),
/// or a folder from the sidebar ("postern:folder:<id>"), as the web app does.
public enum SidebarDrag: Sendable, Hashable {
    case threads(Set<ID>)
    case folder(ID)

    static let threadsPrefix = "postern:threads:"
    static let folderPrefix = "postern:folder:"

    public var encoded: String {
        switch self {
        case .threads(let ids): Self.threadsPrefix + ids.sorted().joined(separator: ",")
        case .folder(let id): Self.folderPrefix + id
        }
    }

    public init?(_ s: String) {
        if s.hasPrefix(Self.threadsPrefix) {
            let ids = s.dropFirst(Self.threadsPrefix.count).split(separator: ",").map(String.init)
            guard !ids.isEmpty else { return nil }
            self = .threads(Set(ids))
        } else if s.hasPrefix(Self.folderPrefix) {
            let id = String(s.dropFirst(Self.folderPrefix.count))
            guard !id.isEmpty else { return nil }
            self = .folder(id)
        } else {
            return nil
        }
    }
}
