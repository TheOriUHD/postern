import PosternKit
import SwiftUI

// Folder management (as on the Mac and the web): the folder and mailbox menus, New Folder /
// Rename / Move, the Delete Folder question, swipe actions, and drag and drop onto Mailboxes on
// iPad. The rules are PosternKit's FolderModel.

/// Mailboxes preference on this device: show folders the user hid.
enum FolderPrefs {
    static let showHiddenKey = "showHiddenFolders"
    static var showHidden: Bool { UserDefaults.standard.bool(forKey: showHiddenKey) }
}

/// What folder management asks for.
enum FolderDialog: Identifiable {
    /// A new folder in `mailboxId` (under `parentId`); `moving`: conversations to move into it once made.
    case create(mailboxId: ID, parentId: ID?, moving: Set<ID>? = nil)
    case rename(Folder)
    case move(Folder)

    var id: String {
        switch self {
        case .create(let m, let p, _): "create:\(m):\(p ?? "")"
        case .rename(let f): "rename:\(f.id)"
        case .move(let f): "move:\(f.id)"
        }
    }

    var isMove: Bool { if case .move = self { true } else { false } }
}

// MARK: - Operations

extension MailModel {
    private func failed(_ what: String, _ error: Error) {
        toasts.show("\(what) \(error.localizedDescription)")
    }

    /// Creates or renames from the name prompt; problems come back as a toast.
    func submitFolderName(_ dialog: FolderDialog, name: String) {
        let mailboxId: ID, parentId: ID?, editing: Folder?
        switch dialog {
        case .create(let m, let p, _): (mailboxId, parentId, editing) = (m, p, nil)
        case .rename(let f): (mailboxId, parentId, editing) = (f.mailboxId, f.parentId, f)
        case .move: return
        }
        if let problem = FolderModel.nameProblem(name) ?? (FolderModel.nameTaken(name, in: store.folders, mailboxId: mailboxId, parentId: parentId, except: editing?.id)
            ? String(localized: "There's already a folder with that name here.") : nil) {
            toasts.show(problem)
            return
        }
        if let editing, name.trimmingCharacters(in: .whitespaces) == editing.name { return }
        Task {
            do {
                if let editing {
                    let next = try await store.changeFolder(editing, name: name)
                    follow(from: editing.id, to: next)
                    toasts.show(String(localized: "Renamed to “\(next.name)”"))
                } else {
                    let f = try await store.createFolder(mailboxId: mailboxId, name: name, parentId: parentId)
                    if case .create(_, _, let moving?) = dialog, !moving.isEmpty {
                        move(moving, to: f)
                    } else {
                        toasts.show(String(localized: "Created “\(f.name)”"))
                    }
                }
            } catch {
                failed(editing != nil ? String(localized: "Couldn't rename the folder.") : String(localized: "Couldn't create the folder."), error)
            }
        }
    }

    /// Moves a custom folder (and its subfolders) under another folder or to the top level.
    func moveFolder(_ f: Folder, to parent: FolderParent) {
        Task {
            do {
                let next = try await store.changeFolder(f, parent: parent)
                follow(from: f.id, to: next)
                if case .folder(let pid) = parent, let p = store.folder(pid) {
                    toasts.show(String(localized: "Moved “\(f.name)” into \(p.name)"))
                } else {
                    toasts.show(String(localized: "Moved “\(f.name)” to the top level"))
                }
            } catch {
                failed(String(localized: "Couldn't move the folder."), error)
            }
        }
    }

    func deleteFolder(_ f: Folder) {
        Task {
            do {
                let ids = try await store.deleteFolder(f)
                if case .folder(let open) = place, ids.contains(open) || open == f.id { place = .mailbox(f.mailboxId) }
                toasts.show(String(localized: "Deleted “\(f.name)”"))
            } catch {
                failed(String(localized: "Couldn't delete the folder."), error)
            }
        }
    }

    func setFolderPrefs(_ f: Folder, favorite: Bool? = nil, hidden: Bool? = nil, color: String? = nil) {
        Task {
            do {
                try await store.setFolderPrefs(f, favorite: favorite, hidden: hidden, color: color)
            } catch {
                failed(String(localized: "Couldn't change the folder."), error)
            }
        }
        if hidden == true, !FolderPrefs.showHidden {
            toasts.show(String(localized: "“\(f.name)” is hidden")) { [weak self] in
                guard let self, let now = self.store.folder(f.id) else { return }
                self.setFolderPrefs(now, hidden: false)
            }
        }
    }

    /// A folder dragged onto `target` (nil: its mailbox row, the top level).
    func nest(folder id: ID, into target: Folder?) -> Bool {
        guard let f = store.folder(id), FolderModel.canNest(f, into: target, in: store.folders, mailbox: store.mailbox(f.mailboxId)) else { return false }
        moveFolder(f, to: target.map { .folder($0.id) } ?? .topLevel)
        return true
    }

    private func follow(from old: ID, to next: Folder) {
        if case .folder(let open) = place, open == old, next.id != old { place = .folder(next.id) }
    }

    /// The folder on screen went away (another device renamed or deleted it, or an IMAP rename
    /// gave it new ids): go where it is now, or to its mailbox's inbox.
    func followFolders() {
        guard case .folder(let id) = place, store.folder(id) == nil, store.goneFolders[id] != nil else { return }
        let (now, waiting) = store.whereFolderWent(id)
        if let now {
            place = .folder(now.id)
        } else if !waiting, let gone = store.goneFolders[id] {
            place = .mailbox(gone.mailboxId)
        }
    }

    /// What dropping on a built-in list does (nil: not a drop target).
    func dropAction(view: String) -> ((Set<ID>) -> Void)? {
        switch view {
        case "inbox": { [weak self] in self?.moveToInbox($0) }
        case "archive": { [weak self] in self?.archive($0) }
        case "trash": { [weak self] in self?.trash($0) }
        case "spam": { [weak self] ids in self?.act([.spam(threadIds: Array(ids), spam: true)], note: String(localized: "Moved to Spam")) }
        case "starred": { [weak self] ids in self?.act([.flag(threadIds: Array(ids), flagged: true)], note: String(localized: "Starred")) }
        case "snoozed": { [weak self] in self?.picker = .snooze($0) }
        default: nil
        }
    }
}

// MARK: - Menus

/// A folder's long-press menu in Mailboxes.
struct FolderMenu: View {
    let model: MailModel
    let folder: Folder
    @AppStorage(FolderPrefs.showHiddenKey) private var showHidden = false

    var body: some View {
        let mailbox = model.store.mailbox(folder.mailboxId)
        let custom = FolderModel.isCustom(folder)
        Section {
            Button("Mark All as Read", systemImage: "envelope.open") {
                model.act([.folderMarkAllRead(folderId: folder.id)], note: String(localized: "Marked all as read"))
            }
            .disabled(folder.unreadCount == 0)
        }
        Section {
            if FolderModel.canHoldFolders(folder, mailbox: mailbox) {
                Button("New Subfolder…", systemImage: "folder.badge.plus") {
                    model.folderDialog = .create(mailboxId: folder.mailboxId, parentId: folder.id)
                }
            }
            if custom {
                Button("Rename…", systemImage: "pencil") { model.folderDialog = .rename(folder) }
                Button("Move To…", systemImage: "folder") { model.folderDialog = .move(folder) }
            }
        }
        Section {
            Button(folder.favorite ? "Remove from Favorites" : "Add to Favorites", systemImage: folder.favorite ? "star.slash" : "star") {
                model.setFolderPrefs(folder, favorite: !folder.favorite)
            }
            Picker(selection: Binding(get: { folder.color?.lowercased() ?? "" }, set: { model.setFolderPrefs(folder, color: $0) })) {
                Text("No Color").tag("")
                ForEach(FolderModel.palette, id: \.self) { hex in
                    Label {
                        Text(FolderModel.colorName(hex))
                    } icon: {
                        Image(systemName: "circle.fill").foregroundStyle(Color(hex: hex))
                    }
                    .tag(hex)
                }
            } label: {
                Label("Color", systemImage: "paintpalette")
            }
            .pickerStyle(.menu)
            Button(folder.hidden ? "Show Folder" : "Hide Folder", systemImage: folder.hidden ? "eye" : "eye.slash") {
                model.setFolderPrefs(folder, hidden: !folder.hidden)
            }
            Toggle("Show Hidden Folders", systemImage: "eye", isOn: $showHidden)
        }
        if custom {
            Button("Delete Folder…", systemImage: "trash", role: .destructive) { model.folderToDelete = folder }
        }
    }
}

/// A mailbox row's long-press menu: new folders, the inbox as a favorite, hidden folders.
struct MailboxFolderMenu: View {
    let model: MailModel
    let mailbox: Mailbox
    @AppStorage(FolderPrefs.showHiddenKey) private var showHidden = false

    var body: some View {
        let inbox = model.store.folders.first { $0.mailboxId == mailbox.id && $0.role == .inbox }
        if let inbox {
            Section {
                Button("Mark All as Read", systemImage: "envelope.open") {
                    model.act([.folderMarkAllRead(folderId: inbox.id)], note: String(localized: "Marked all as read"))
                }
                .disabled((model.store.counts.mailboxes[mailbox.id] ?? 0) == 0)
            }
        }
        Section {
            Button("New Folder…", systemImage: "folder.badge.plus") { model.folderDialog = .create(mailboxId: mailbox.id, parentId: nil) }
            if let inbox, mailbox.provider != "gmail" {
                Button("New Folder in Inbox…", systemImage: "tray") { model.folderDialog = .create(mailboxId: mailbox.id, parentId: inbox.id) }
            }
        }
        Section {
            if let inbox {
                Button(inbox.favorite ? "Remove Inbox from Favorites" : "Add Inbox to Favorites", systemImage: inbox.favorite ? "star.slash" : "star") {
                    model.setFolderPrefs(inbox, favorite: !inbox.favorite)
                }
            }
            Toggle("Show Hidden Folders", systemImage: "eye", isOn: $showHidden)
        }
    }
}

// MARK: - Prompts

extension View {
    /// The name prompt, the Move sheet and the Delete Folder question, and following the folder on screen.
    func folderDialogs(_ model: MailModel) -> some View {
        modifier(FolderDialogsModifier(model: model))
    }
}

private struct FolderDialogsModifier: ViewModifier {
    @Bindable var model: MailModel
    @State private var name = ""

    private var naming: FolderDialog? {
        guard let d = model.folderDialog, !d.isMove else { return nil }
        return d
    }

    func body(content: Content) -> some View {
        content
            .alert(title, isPresented: Binding(get: { naming != nil }, set: { if !$0 { model.folderDialog = nil } }), presenting: naming) { d in
                TextField("Name", text: $name)
                Button(isRename ? "Rename" : "Create") { model.submitFolderName(d, name: name) }
                Button("Cancel", role: .cancel) {}
            } message: { _ in
                Text(message)
            }
            .sheet(isPresented: Binding(get: { model.folderDialog?.isMove == true }, set: { if !$0 { model.folderDialog = nil } })) {
                if case .move(let f) = model.folderDialog {
                    MoveFolderSheet(model: model, folder: f)
                }
            }
            .alert(deleteTitle, isPresented: Binding(get: { model.folderToDelete != nil }, set: { if !$0 { model.folderToDelete = nil } }),
                   presenting: model.folderToDelete) { f in
                Button("Delete Folder", role: .destructive) { model.deleteFolder(f) }
                Button("Cancel", role: .cancel) {}
            } message: { f in
                Text(FolderModel.deleteQuestion(f, in: model.store.folders, mailbox: model.store.mailbox(f.mailboxId)).message)
            }
            .onChange(of: model.folderDialog?.id) {
                if case .rename(let f) = model.folderDialog { name = f.name } else { name = "" }
            }
            .onChange(of: model.store.folders.map(\.id)) { model.followFolders() }
    }

    private var isRename: Bool { if case .rename = naming { true } else { false } }

    private var title: String {
        switch naming {
        case .rename: String(localized: "Rename Folder")
        case .create(_, let p?, _) where model.store.folder(p)?.role != .inbox: String(localized: "New Subfolder")
        default: String(localized: "New Folder")
        }
    }

    private var message: String {
        guard case .create(let m, let p, _) = naming else { return "" }
        let mailbox = model.store.mailbox(m)?.title ?? ""
        if let parent = p.flatMap(model.store.folder) { return String(localized: "Inside \(parent.path) in \(mailbox).") }
        return String(localized: "At the top level of \(mailbox).")
    }

    private var deleteTitle: String {
        guard let f = model.folderToDelete else { return "" }
        return FolderModel.deleteQuestion(f, in: model.store.folders, mailbox: model.store.mailbox(f.mailboxId)).title
    }
}

/// Move “Folder” To: the folders it can go under in its mailbox, and the top level.
private struct MoveFolderSheet: View {
    let model: MailModel
    let folder: Folder
    @Environment(\.dismiss) private var dismiss
    @AppStorage(FolderPrefs.showHiddenKey) private var showHidden = false
    @State private var search = ""

    var body: some View {
        let d = FolderModel.moveDestinations(folder, in: model.store.folders, mailbox: model.store.mailbox(folder.mailboxId), showHidden: showHidden)
        let parents = d.parents.filter { search.isEmpty || $0.path.localizedCaseInsensitiveContains(search) }
        NavigationStack {
            List {
                if d.topLevel, search.isEmpty {
                    Button {
                        pick(.topLevel)
                    } label: {
                        Label("Top Level", systemImage: "folder")
                    }
                    .foregroundStyle(.primary)
                }
                ForEach(parents) { p in
                    Button {
                        pick(.folder(p.id))
                    } label: {
                        Label {
                            Text(p.role == .inbox ? String(localized: "Inbox") : p.path)
                        } icon: {
                            Image(systemName: p.role == .inbox ? "tray" : "folder").foregroundStyle(p.color.map { Color(hex: $0) } ?? .accentColor)
                        }
                    }
                    .foregroundStyle(.primary)
                }
            }
            .overlay {
                if parents.isEmpty, !(d.topLevel && search.isEmpty) { ContentUnavailableView.search(text: search) }
            }
            .searchable(text: $search, placement: .navigationBarDrawer(displayMode: .always))
            .navigationTitle(String(localized: "Move “\(folder.name)” To"))
            .pickerBar { dismiss() }
        }
        .presentationDetents([.medium, .large])
    }

    private func pick(_ parent: FolderParent) {
        model.moveFolder(folder, to: parent)
        dismiss()
    }
}

// MARK: - Drag and drop (iPad)

extension View {
    /// Accepts conversations (and folders) dragged onto a row in Mailboxes, highlighting while they hover.
    func mailDrop(threads: ((Set<ID>) -> Void)?, folder: ((ID) -> Bool)? = nil) -> some View {
        modifier(MailDropTarget(threads: threads, folder: folder))
    }

    /// Lets a row be dragged onto Mailboxes (iPad, where both are on screen).
    @ViewBuilder
    func mailDrag(_ payload: SidebarDrag, enabled: Bool) -> some View {
        if enabled { draggable(payload.encoded) } else { self }
    }
}

private struct MailDropTarget: ViewModifier {
    let threads: ((Set<ID>) -> Void)?
    let folder: ((ID) -> Bool)?
    @State private var targeted = false

    func body(content: Content) -> some View {
        if threads != nil || folder != nil {
            content
                .dropDestination(for: String.self) { items, _ in
                    switch items.lazy.compactMap(SidebarDrag.init).first {
                    case .threads(let ids):
                        guard let threads else { return false }
                        threads(ids)
                        return true
                    case .folder(let id):
                        return folder?(id) ?? false
                    case nil:
                        return false
                    }
                } isTargeted: { targeted = $0 }
                .listRowBackground(targeted ? Color.accentColor.opacity(0.25) : nil)
        } else {
            content
        }
    }
}
