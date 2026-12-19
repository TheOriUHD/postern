import AppKit
import PosternKit
import SwiftUI

// Folder management in the sidebar (apps/web/src/features/mail/FolderMenu.tsx): the folder and
// mailbox context menus, the New Folder / Rename / Move sheets, the Delete Folder question, and
// what dropping a folder on another one does. The rules are PosternKit's FolderModel.

/// Sidebar preference on this Mac: show folders the user hid.
enum FolderPrefs {
    static let showHiddenKey = "showHiddenFolders"
    static var showHidden: Bool { UserDefaults.standard.bool(forKey: showHiddenKey) }
}

/// The sheets folder management opens.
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
}

// MARK: - Operations

extension WindowModel {
    private func failed(_ what: String, _ error: Error) {
        ToastCenter.shared.show("\(what) \(error.localizedDescription)")
    }

    /// Creates a folder; returns it, or throws for the sheet to show.
    func createFolder(mailboxId: ID, name: String, parentId: ID?) async throws -> Folder {
        try await store.createFolder(mailboxId: mailboxId, name: name, parentId: parentId)
    }

    /// Renames a custom folder; the sidebar follows it when its id changes (IMAP).
    func renameFolder(_ f: Folder, to name: String) async throws {
        let next = try await store.changeFolder(f, name: name)
        follow(from: f.id, to: next)
        ToastCenter.shared.show(String(localized: "Renamed to “\(next.name)”"))
    }

    /// Moves a custom folder (and its subfolders) under another folder or to the top level.
    func moveFolder(_ f: Folder, to parent: FolderParent) {
        Task {
            do {
                let next = try await store.changeFolder(f, parent: parent)
                follow(from: f.id, to: next)
                if case .folder(let pid) = parent, let p = store.folder(pid) {
                    ToastCenter.shared.show(String(localized: "Moved “\(f.name)” into \(p.name)"))
                } else {
                    ToastCenter.shared.show(String(localized: "Moved “\(f.name)” to the top level"))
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
                if case .folder(let open) = sidebar, ids.contains(open) || open == f.id { sidebar = .mailbox(f.mailboxId) }
                ToastCenter.shared.show(String(localized: "Deleted “\(f.name)”"))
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
            ToastCenter.shared.show(String(localized: "“\(f.name)” is hidden"), actionTitle: String(localized: "Undo")) { [weak self] in
                guard let self, let now = self.store.folder(f.id) else { return }
                try? await self.store.setFolderPrefs(now, hidden: false)
            }
        }
    }

    /// A folder dragged onto `target` (nil: its mailbox row, the top level).
    func nest(folder id: ID, into target: Folder?) -> Bool {
        guard let f = store.folder(id) else { return false }
        let mailbox = store.mailbox(f.mailboxId)
        guard FolderModel.canNest(f, into: target, in: store.folders, mailbox: mailbox) else { return false }
        moveFolder(f, to: target.map { .folder($0.id) } ?? .topLevel)
        return true
    }

    private func follow(from old: ID, to next: Folder) {
        if case .folder(let open) = sidebar, open == old, next.id != old { sidebar = .folder(next.id) }
    }

    /// The folder on screen went away (another device renamed or deleted it, or an IMAP rename
    /// gave it and its subfolders new ids): go where it is now, or to its mailbox's inbox.
    func followFolders() {
        guard case .folder(let id) = sidebar, store.folder(id) == nil, store.goneFolders[id] != nil else { return }
        let (now, waiting) = store.whereFolderWent(id)
        if let now {
            sidebar = .folder(now.id)
        } else if !waiting, let gone = store.goneFolders[id] {
            sidebar = .mailbox(gone.mailboxId)
        }
    }
}

// MARK: - Menus

/// A folder's context menu in the sidebar.
struct FolderMenu: View {
    let model: WindowModel
    let folder: Folder
    @AppStorage(FolderPrefs.showHiddenKey) private var showHidden = false

    var body: some View {
        let mailbox = model.store.mailbox(folder.mailboxId)
        let custom = FolderModel.isCustom(folder)
        let nests = FolderModel.canHoldFolders(folder, mailbox: mailbox)
        Button("Open in New Tab") { model.openInNewTab(.folder(folder.id)) }
        Button("Mark All as Read") { model.markAllRead(folder: folder.id) }
            .disabled(folder.unreadCount == 0)
        if folder.offersNotifyToggle {
            Toggle("Notify About New Mail", isOn: Binding(get: { model.folderNotifies(folder) }, set: { model.setFolderNotify(folder, $0) }))
        }
        Divider()
        if nests {
            Button("New Subfolder…", systemImage: "folder.badge.plus") {
                model.folderDialog = .create(mailboxId: folder.mailboxId, parentId: folder.id)
            }
        }
        if custom {
            Button("Rename…", systemImage: "pencil") { model.folderDialog = .rename(folder) }
            Button("Move To…", systemImage: "folder") { model.folderDialog = .move(folder) }
        }
        if nests { Divider() }
        Button(folder.favorite ? "Remove from Favorites" : "Add to Favorites", systemImage: folder.favorite ? "star.slash" : "star") {
            model.setFolderPrefs(folder, favorite: !folder.favorite)
        }
        FolderColorMenu(model: model, folder: folder)
        Button(folder.hidden ? "Show in Sidebar" : "Hide in Sidebar", systemImage: folder.hidden ? "eye" : "eye.slash") {
            model.setFolderPrefs(folder, hidden: !folder.hidden)
        }
        Toggle("Show Hidden Folders", isOn: $showHidden)
        if custom {
            Divider()
            Button("Delete Folder…", systemImage: "trash", role: .destructive) { model.folderToDelete = folder }
        }
    }
}

/// Color ▸ No Color, Blue, Red…, with a tick on the current one.
struct FolderColorMenu: View {
    let model: WindowModel
    let folder: Folder

    var body: some View {
        Picker(selection: Binding(get: { folder.color?.lowercased() ?? "" }, set: { model.setFolderPrefs(folder, color: $0) })) {
            Text("No Color").tag("")
            ForEach(FolderModel.palette, id: \.self) { hex in
                Label {
                    Text(FolderModel.colorName(hex))
                } icon: {
                    Image(nsImage: ColorDot.image(hex))
                }
                .tag(hex)
            }
        } label: {
            Label("Color", systemImage: "paintpalette")
        }
        .pickerStyle(.menu)
    }
}

/// A mailbox row's context menu: new folders, the inbox as a favorite, hidden folders.
struct MailboxFolderMenu: View {
    let model: WindowModel
    let mailbox: Mailbox
    @AppStorage(FolderPrefs.showHiddenKey) private var showHidden = false

    var body: some View {
        let inbox = model.store.folders.first { $0.mailboxId == mailbox.id && $0.role == .inbox }
        Button("Open in New Tab") { model.openInNewTab(.mailbox(mailbox.id)) }
        Button("Mark All as Read") {
            if let inbox { model.markAllRead(folder: inbox.id) }
        }
        .disabled((model.store.counts.mailboxes[mailbox.id] ?? 0) == 0)
        Divider()
        Button("New Folder…", systemImage: "folder.badge.plus") { model.folderDialog = .create(mailboxId: mailbox.id, parentId: nil) }
        if let inbox, mailbox.provider != "gmail" {
            Button("New Folder in Inbox…", systemImage: "tray") { model.folderDialog = .create(mailboxId: mailbox.id, parentId: inbox.id) }
        }
        if let inbox {
            Button(inbox.favorite ? "Remove Inbox from Favorites" : "Add Inbox to Favorites", systemImage: inbox.favorite ? "star.slash" : "star") {
                model.setFolderPrefs(inbox, favorite: !inbox.favorite)
            }
        }
        Divider()
        Button("Out of Office…", systemImage: "airplane") { SettingsPane.open(.outOfOffice) }
        Toggle("Show Hidden Folders", isOn: $showHidden)
    }
}

/// A coloured circle for menus, which draw SF Symbols in one colour.
enum ColorDot {
    @MainActor static func image(_ hex: String, size: CGFloat = 12) -> NSImage {
        let color = NSColor(Color(hex: hex) ?? .secondary)
        let img = NSImage(size: NSSize(width: size, height: size), flipped: false) { rect in
            color.setFill()
            NSBezierPath(ovalIn: rect.insetBy(dx: 1, dy: 1)).fill()
            return true
        }
        img.isTemplate = false
        return img
    }
}

// MARK: - Sheets and the delete question

extension View {
    /// The folder sheets and the Delete Folder… question, and following the folder on screen.
    func folderDialogs(_ model: WindowModel) -> some View {
        modifier(FolderDialogsModifier(model: model))
    }
}

private struct FolderDialogsModifier: ViewModifier {
    @Bindable var model: WindowModel

    func body(content: Content) -> some View {
        content
            .sheet(item: $model.folderDialog) { d in
                switch d {
                case .create, .rename: FolderNameSheet(model: model, dialog: d)
                case .move(let f): MoveFolderSheet(model: model, folder: f)
                }
            }
            .alert(deleteTitle, isPresented: Binding(get: { model.folderToDelete != nil }, set: { if !$0 { model.folderToDelete = nil } }),
                   presenting: model.folderToDelete) { f in
                Button("Delete Folder", role: .destructive) { model.deleteFolder(f) }
                Button("Cancel", role: .cancel) {}
            } message: { f in
                Text(FolderModel.deleteQuestion(f, in: model.store.folders, mailbox: model.store.mailbox(f.mailboxId)).message)
            }
            .onChange(of: model.store.folders.map(\.id)) { model.followFolders() }
    }

    private var deleteTitle: String {
        guard let f = model.folderToDelete else { return "" }
        return FolderModel.deleteQuestion(f, in: model.store.folders, mailbox: model.store.mailbox(f.mailboxId)).title
    }
}

/// New Folder / New Subfolder / Rename Folder.
private struct FolderNameSheet: View {
    let model: WindowModel
    let dialog: FolderDialog
    @Environment(\.dismiss) private var dismiss
    @State private var name = ""
    @State private var error: String?
    @State private var busy = false
    @FocusState private var focused: Bool

    private var editing: Folder? { if case .rename(let f) = dialog { f } else { nil } }
    private var mailboxId: ID {
        switch dialog {
        case .create(let m, _, _): m
        case .rename(let f), .move(let f): f.mailboxId
        }
    }
    private var parentId: ID? {
        switch dialog {
        case .create(_, let p, _): p
        case .rename(let f), .move(let f): f.parentId
        }
    }

    var body: some View {
        let parent = parentId.flatMap(model.store.folder)
        let mailbox = model.store.mailbox(mailboxId)?.title ?? ""
        VStack(alignment: .leading, spacing: 10) {
            Text(editing != nil ? "Rename Folder" : parent != nil ? "New Subfolder" : "New Folder").font(.headline)
            if editing == nil {
                Text(parent.map { String(localized: "Inside \($0.path) in \(mailbox).") } ?? String(localized: "At the top level of \(mailbox)."))
                    .font(.callout)
                    .foregroundStyle(.secondary)
            }
            TextField("Name", text: $name)
                .textFieldStyle(.roundedBorder)
                .focused($focused)
                .onSubmit(submit)
                .onChange(of: name) { error = nil }
            if let error {
                Text(error).font(.callout).foregroundStyle(.red)
            }
            HStack {
                if busy { ProgressView().controlSize(.small) }
                Spacer()
                Button("Cancel", role: .cancel) { dismiss() }.keyboardShortcut(.cancelAction)
                Button(editing != nil ? "Rename" : "Create", action: submit)
                    .keyboardShortcut(.defaultAction)
                    .disabled(busy || name.trimmingCharacters(in: .whitespaces).isEmpty)
            }
        }
        .padding(16)
        .frame(width: 360)
        .onAppear {
            name = editing?.name ?? ""
            focused = true
        }
    }

    private func submit() {
        guard !busy else { return }
        if let problem = FolderModel.nameProblem(name) ?? (FolderModel.nameTaken(name, in: model.store.folders, mailboxId: mailboxId, parentId: parentId, except: editing?.id)
            ? String(localized: "There's already a folder with that name here.") : nil) {
            error = problem
            return
        }
        if let editing, name.trimmingCharacters(in: .whitespaces) == editing.name {
            dismiss()
            return
        }
        busy = true
        Task {
            defer { busy = false }
            do {
                if let editing {
                    try await model.renameFolder(editing, to: name)
                } else {
                    let f = try await model.createFolder(mailboxId: mailboxId, name: name, parentId: parentId)
                    if case .create(_, _, let moving?) = dialog, !moving.isEmpty {
                        model.move(moving, to: f)
                    } else {
                        ToastCenter.shared.show(String(localized: "Created “\(f.name)”"))
                    }
                }
                dismiss()
            } catch {
                self.error = error.localizedDescription
            }
        }
    }
}

/// Move “Folder” To…: the folders it can go under in its mailbox, and the top level.
private struct MoveFolderSheet: View {
    let model: WindowModel
    let folder: Folder
    @Environment(\.dismiss) private var dismiss
    @AppStorage(FolderPrefs.showHiddenKey) private var showHidden = false
    @State private var filter = ""
    @State private var selected: String?
    @FocusState private var focused: Bool

    private static let top = "#top"

    private var rows: [(id: String, title: String, folder: Folder?)] {
        let d = FolderModel.moveDestinations(folder, in: model.store.folders, mailbox: model.store.mailbox(folder.mailboxId), showHidden: showHidden)
        var out: [(String, String, Folder?)] = d.topLevel ? [(Self.top, String(localized: "Top Level"), nil)] : []
        out += d.parents.map { ($0.id, $0.role == .inbox ? String(localized: "Inbox") : $0.path, $0) }
        return out.filter { filter.isEmpty || $0.1.localizedCaseInsensitiveContains(filter) }.map { (id: $0.0, title: $0.1, folder: $0.2) }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("Move “\(folder.name)” To").font(.headline)
            TextField("Filter folders", text: $filter)
                .textFieldStyle(.roundedBorder)
                .focused($focused)
                .onSubmit { if let r = rows.first { pick(r.id) } }
            List(selection: $selected) {
                ForEach(rows, id: \.id) { r in
                    Label {
                        Text(r.title)
                    } icon: {
                        Image(systemName: r.folder?.role == .inbox ? "tray" : "folder")
                            .foregroundStyle(r.folder?.color.flatMap { Color(hex: $0) } ?? .secondary)
                    }
                    .tag(r.id)
                }
            }
            .listStyle(.bordered)
            .frame(height: 240)
            .contextMenu(forSelectionType: String.self) { _ in } primaryAction: { s in
                if let id = s.first { pick(id) }
            }
            .overlay {
                if rows.isEmpty { Text("No folder with that name").foregroundStyle(.secondary) }
            }
            HStack {
                Spacer()
                Button("Cancel", role: .cancel) { dismiss() }.keyboardShortcut(.cancelAction)
                Button("Move") { if let selected { pick(selected) } }
                    .keyboardShortcut(.defaultAction)
                    .disabled(selected == nil)
            }
        }
        .padding(16)
        .frame(width: 380)
        .onAppear { focused = true }
    }

    private func pick(_ id: String) {
        model.moveFolder(folder, to: id == Self.top ? .topLevel : .folder(id))
        dismiss()
    }
}
