import PosternKit
import SwiftUI

/// Source-list sidebar: the built-in lists, Spaces, mailboxes (each in its colour, folders
/// beneath) and tags.
struct SidebarView: View {
    @Bindable var model: WindowModel
    @State private var expandedMailboxes: Set<ID> = []
    @AppStorage(FolderPrefs.showHiddenKey) private var showHidden = false

    private var store: MailStore { model.store }

    var body: some View {
        List(selection: $model.sidebar) {
            Section {
                ForEach(visibleViews) { v in
                    Label(v.title, systemImage: v.symbol)
                        .badge(v.counts ? store.counts.unread(view: v.id) : 0)
                        .tag(SidebarItem.view(v.id))
                        .accessibilityIdentifier("sidebar.\(v.id)")
                        .modifier(ThreadDropTarget(model: model, action: dropAction(view: v.id)))
                        .contextMenu { viewMenu(v.id) }
                    if v.id == "followups" {
                        Label("Drafts", systemImage: "doc")
                            .badge(store.drafts.count)
                            .tag(SidebarItem.drafts)
                            .accessibilityIdentifier("sidebar.drafts")
                        if !store.pendingOutbox.isEmpty || model.sidebar == .outbox {
                            Label("Scheduled", systemImage: "paperplane.circle")
                                .badge(store.pendingOutbox.count)
                                .tag(SidebarItem.outbox)
                        }
                    }
                }
                // Not a list of its own: opens the Subscriptions sheet (every mailing list and newsletter).
                Button {
                    model.subscriptionsShown = true
                } label: {
                    Label("Subscriptions", systemImage: "newspaper")
                }
                .buttonStyle(.plain)
                .accessibilityIdentifier("sidebar.subscriptions")
                AttachmentsSidebarEntry(model: model)
            }

            let favorites = FolderModel.favorites(store.folders, mailboxes: store.mailboxes, showHidden: showHidden)
            if !favorites.isEmpty {
                Section("Favorites") {
                    ForEach(favorites) { f in
                        folderRow(f, mailboxName: store.mailboxes.count > 1)
                    }
                }
            }
            SavedSearchesSection(model: model)

            if !store.spaces.isEmpty {
                Section("Spaces") {
                    ForEach(store.spaces) { space in
                        Label {
                            Text(space.name)
                        } icon: {
                            SpaceIcon(space: space)
                        }
                        .badge(store.spaceUnread[space.id] ?? 0)
                        .tag(SidebarItem.space(space.id))
                    }
                }
            }

            if !store.mailboxes.isEmpty {
                Section("Mailboxes") {
                    ForEach(store.mailboxes) { mb in
                        mailboxRow(mb)
                    }
                }
            }

            Section("Tags") {
                ForEach(store.tags) { tag in
                    Label {
                        Text(tag.name)
                    } icon: {
                        Image(systemName: "tag.fill").foregroundStyle(tag.swiftColor)
                    }
                    .badge(store.counts.tags[tag.id]?.unread ?? 0)
                    .tag(SidebarItem.tag(tag.id))
                    .accessibilityIdentifier("sidebar.tag.\(tag.name)")
                    .modifier(ThreadDropTarget(model: model) { ids in model.setTag(ids, tag: tag, add: true) })
                }
                Button {
                    newTag = ""
                    creatingTag = true
                } label: {
                    Label("New Tag…", systemImage: "plus")
                        .foregroundStyle(.secondary)
                }
                .buttonStyle(.plain)
            }
        }
        .listStyle(.sidebar)
        .accessibilityIdentifier("sidebar")
        .safeAreaInset(edge: .bottom, spacing: 0) {
            VStack(spacing: 0) {
                #if POSTERN_UPDATER
                UpdateSidebarNotice(updater: AppUpdates.shared)
                #endif
                SyncStatusFooter(store: store)
            }
        }
        .navigationSplitViewColumnWidth(min: 190, ideal: 230, max: 340)
        .alert("New Tag", isPresented: $creatingTag) {
            TextField("Name", text: $newTag)
            Button("Create") {
                let n = newTag.trimmingCharacters(in: .whitespaces)
                if !n.isEmpty { Task { await model.createTag(named: n, for: []) } }
            }
            Button("Cancel", role: .cancel) {}
        }
    }

    @State private var creatingTag = false
    @State private var newTag = ""

    /// What dropping conversations on a built-in list does (nil: not a drop target).
    private func dropAction(view: String) -> ((Set<ID>) -> Void)? {
        switch view {
        case "inbox": { model.moveToInbox($0) }
        case "archive": { model.archive($0) }
        case "trash": { model.trash($0) }
        case "spam": { model.spam($0) }
        case "starred": { ids in model.act([.flag(threadIds: Array(ids), flagged: true)], label: String(localized: "Star")) }
        case "snoozed": { model.picker = .snooze($0) }
        default: nil
        }
    }

    @ViewBuilder
    private func viewMenu(_ id: String) -> some View {
        Button("Open in New Tab") { model.openInNewTab(.view(id)) }
        if id == "inbox" || (store.hub?.has("viewMarkAllRead") ?? false) && !["sent", "drafts"].contains(id) {
            Button("Mark All as Read") { markAllRead(.view(id)) }
                .disabled(SmartView.all.first { $0.id == id }?.counts == true && store.counts.unread(view: id) == 0)
        }
    }

    @ViewBuilder
    /// "Mark All as Read" on a list in the sidebar: the list, whether or not it is the one open.
    private func markAllRead(_ item: SidebarItem) {
        if model.sidebar == item { model.markAllRead(); return }
        let q: ThreadQuery
        switch item {
        case .view(let v): q = ThreadQuery(view: v)
        default: return
        }
        guard let commands = MarkAllRead.commands(for: q, viewCommand: store.hub?.has("viewMarkAllRead") ?? false,
                                                  inboxFolders: store.folders.filter { $0.role == .inbox }, spaceMailboxIds: nil) else { return }
        model.act(commands, label: String(localized: "Marked all as read"), undoable: false)
    }

    private var visibleViews: [SmartView] {
        SmartView.all.filter { v in
            switch v.id {
            case "screener": store.settings.screener
            case "followups": store.hub?.has("followUp") ?? true
            case "snoozed": store.hub?.has("snooze") ?? true
            default: true
            }
        }
    }

    /// "team@example.com — Shared · via pat@example.com" for shared mailboxes.
    private func sharedHelp(_ mb: Mailbox) -> String {
        guard let via = mb.sharedVia else { return mb.email }
        return "\(mb.email) — " + String(localized: "Shared · via \(store.mailbox(via)?.email ?? via)")
    }

    @ViewBuilder
    private func mailboxRow(_ mb: Mailbox) -> some View {
        let tree = folderNodes(mb.id)
        let label = MailboxLabel(mailbox: mb, store: store)
            .badge(store.counts.mailboxes[mb.id] ?? 0)
            .tag(SidebarItem.mailbox(mb.id))
            .modifier(ThreadDropTarget(model: model, action: { ids in model.moveToInbox(ids, of: mb) },
                                       folderAction: { id in model.nest(folder: id, into: nil) }))
            .contextMenu { MailboxFolderMenu(model: model, mailbox: mb) }
            .help(mb.hasTrouble ? mb.troubleReason : sharedHelp(mb))
        if tree.isEmpty {
            label
        } else {
            DisclosureGroup(isExpanded: binding(for: mb.id)) {
                OutlineGroup(tree, children: \.children) { node in
                    folderRow(node.folder, mailboxName: false)
                }
            } label: {
                label
            }
        }
    }

    private func binding(for id: ID) -> Binding<Bool> {
        Binding(get: { expandedMailboxes.contains(id) }, set: { open in
            if open { expandedMailboxes.insert(id) } else { expandedMailboxes.remove(id) }
        })
    }

    /// The mailbox's folders except its inbox (the mailbox row itself is the inbox).
    private func folderNodes(_ mailbox: ID) -> [FolderNode] {
        FolderNode.build(FolderModel.sidebarFolders(store.folders, mailbox: mailbox, showHidden: showHidden).map(\.folder))
    }

    /// A folder in the sidebar: its menu, conversations and folders dropped on it, and (the
    /// user's own folders) dragged onto another folder to nest it.
    @ViewBuilder
    private func folderRow(_ f: Folder, mailboxName: Bool) -> some View {
        let takesThreads = f.selectable && ![.drafts, .sent, .all, .starred, .important].contains(f.role)
        let row = FolderLabel(folder: f, mailbox: mailboxName ? store.mailbox(f.mailboxId) : nil)
            .tag(SidebarItem.folder(f.id))
            .modifier(ThreadDropTarget(model: model, action: takesThreads ? { ids in model.move(ids, to: f) } : nil,
                                       folderAction: FolderModel.canHoldFolders(f, mailbox: store.mailbox(f.mailboxId)) ? { id in model.nest(folder: id, into: f) } : nil))
            .contextMenu { FolderMenu(model: model, folder: f) }
        if FolderModel.isCustom(f) {
            row.onDrag { NSItemProvider(object: SidebarDrag.folder(f.id).encoded as NSString) }
        } else {
            row
        }
    }
}

/// Accepts conversations dragged from the list, highlighting while they hover.
struct ThreadDropTarget: ViewModifier {
    let model: WindowModel
    let action: ((Set<ID>) -> Void)?
    /// A folder dropped here (nests it); false when it can't go here.
    let folderAction: ((ID) -> Bool)?
    @State private var targeted = false

    init(model: WindowModel, action: ((Set<ID>) -> Void)?, folderAction: ((ID) -> Bool)? = nil) {
        self.model = model
        self.action = action
        self.folderAction = folderAction
    }

    func body(content: Content) -> some View {
        if action != nil || folderAction != nil {
            content
                .dropDestination(for: String.self) { items, _ in
                    // A folder dragged onto a folder nests it; conversations come one per dragged
                    // row (or several in one item, from older drags).
                    let drags = items.compactMap(SidebarDrag.init)
                    if let folder = drags.lazy.compactMap({ if case .folder(let id) = $0 { id } else { nil } }).first {
                        return folderAction?(folder) ?? false
                    }
                    let ids = ThreadDrag.decode(items)
                    guard !ids.isEmpty, let action else { return false }
                    action(ids)
                    return true
                } isTargeted: { targeted = $0 }
                .listRowBackground(targeted ? RoundedRectangle(cornerRadius: 6).fill(Color.accentColor.opacity(0.25)).padding(.horizontal, 10) : nil)
        } else {
            content
        }
    }
}

struct FolderNode: Identifiable, Hashable {
    let folder: Folder
    var children: [FolderNode]?
    var id: ID { folder.id }

    /// Nests folders under their parents, keeping the order FolderTree gave them.
    static func build(_ folders: [Folder]) -> [FolderNode] {
        let ids = Set(folders.map(\.id))
        var kids: [ID: [Folder]] = [:]
        var roots: [Folder] = []
        for f in folders {
            if let p = f.parentId, ids.contains(p) { kids[p, default: []].append(f) } else { roots.append(f) }
        }
        func node(_ f: Folder, depth: Int) -> FolderNode {
            let c = depth < 12 ? (kids[f.id] ?? []).map { node($0, depth: depth + 1) } : []
            return FolderNode(folder: f, children: c.isEmpty ? nil : c)
        }
        return roots.map { node($0, depth: 0) }
    }
}

struct MailboxLabel: View {
    let mailbox: Mailbox
    let store: MailStore
    @State private var explaining = false

    var body: some View {
        Label {
            HStack(spacing: 4) {
                Text(mailbox.title)
                    .lineLimit(1)
                    .truncationMode(.middle)
                if mailbox.hasTrouble {
                    Spacer(minLength: 0)
                    mark
                }
            }
        } icon: {
            Image(systemName: "tray.fill")
                .foregroundStyle(mailbox.swiftColor)
        }
    }

    /// Something is wrong with this mailbox; a click says what, and what to do.
    private var mark: some View {
        Button {
            explaining = true
        } label: {
            Image(systemName: "exclamationmark.triangle.fill")
                .foregroundStyle(mailbox.status == .authError ? Color.red : Color.orange)
                .imageScale(.medium)
                .frame(width: 20, height: 18)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help(mailbox.troubleReason)
        .accessibilityLabel(Text("\(mailbox.troubleTitle): \(mailbox.title)"))
        .accessibilityHint(Text("Shows what is wrong"))
        .popover(isPresented: $explaining, arrowEdge: .trailing) {
            MailboxTroubleView(mailboxes: [mailbox], store: store) { explaining = false }
        }
    }
}

/// What is wrong with one or several mailboxes, and the button that helps.
struct MailboxTroubleView: View {
    let mailboxes: [Mailbox]
    let store: MailStore
    let done: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            ForEach(mailboxes) { mb in
                VStack(alignment: .leading, spacing: 6) {
                    Label(mb.troubleTitle, systemImage: "exclamationmark.triangle.fill")
                        .font(.headline)
                        .symbolRenderingMode(.multicolor)
                    Text(mb.email).font(.callout).foregroundStyle(.secondary)
                    Text(mb.troubleReason)
                        .font(.callout)
                        .fixedSize(horizontal: false, vertical: true)
                        .textSelection(.enabled)
                    if let via = mb.sharedVia {
                        Text("Shared · via \(store.mailbox(via)?.email ?? via)").font(.callout).foregroundStyle(.secondary)
                    }
                    // Side by side if the words are short enough, else one below the other.
                    ViewThatFits(in: .horizontal) {
                        HStack { actions(mb) }
                        VStack(alignment: .leading) { actions(mb) }
                    }
                    .padding(.top, 2)
                }
                if mb.id != mailboxes.last?.id { Divider() }
            }
        }
        .padding(16)
        // Opened from a sidebar row, which would cut every line to one.
        .lineLimit(nil)
        .frame(width: 320, alignment: .leading)
    }

    @ViewBuilder private func actions(_ mb: Mailbox) -> some View {
        if mb.status == .authError && mb.sharedVia == nil {
            Button("Sign In Again…") { open(mb, reconnect: true) }.buttonStyle(.borderedProminent).fixedSize()
        }
        Button("Mailbox Settings…") { open(mb, reconnect: false) }.fixedSize()
    }

    private func open(_ mb: Mailbox, reconnect: Bool) {
        done()
        SettingsPane.reconnectRequested = reconnect ? mb.id : nil
        SettingsPane.open(.mailboxes)
    }
}

struct FolderLabel: View {
    let folder: Folder
    /// Shown after the name (Favorites, with more than one mailbox).
    var mailbox: Mailbox?

    var body: some View {
        Label {
            HStack(spacing: 4) {
                Text(folder.title).lineLimit(1)
                if let mailbox {
                    Text(mailbox.title).font(.caption).foregroundStyle(.tertiary).lineLimit(1).truncationMode(.middle)
                }
            }
        } icon: {
            Image(systemName: Self.symbol(folder.role))
                .foregroundStyle(folder.color.flatMap { Color(hex: $0) } ?? mailbox?.swiftColor ?? Color.accentColor)
        }
        .badge(showsCount ? folder.unreadCount : 0)
        .opacity(folder.hidden ? 0.55 : 1)
    }

    private var showsCount: Bool { folder.role.showsUnreadCount }

    static func symbol(_ role: FolderRole) -> String {
        switch role {
        case .inbox: "tray"
        case .sent: "paperplane"
        case .drafts: "doc"
        case .archive: "archivebox"
        case .trash: "trash"
        case .spam: "xmark.bin"
        case .all: "tray.full"
        case .important: "exclamationmark.circle"
        case .starred: "star"
        case .custom: "folder"
        }
    }
}

struct SpaceIcon: View {
    let space: Space

    var body: some View {
        if let icon = space.icon, icon.unicodeScalars.first?.properties.isEmojiPresentation == true {
            Text(icon)
        } else if let icon = space.icon, NSImage(systemSymbolName: icon, accessibilityDescription: nil) != nil {
            Image(systemName: icon).foregroundStyle(space.swiftColor)
        } else {
            Image(systemName: "circle.grid.2x2.fill").foregroundStyle(space.swiftColor)
        }
    }
}

/// One quiet line at the foot of the sidebar: what the mail is doing, if anything worth saying.
struct SyncStatusFooter: View {
    let store: MailStore
    @State private var explaining = false

    var body: some View {
        if let (text, symbol, tint) = status {
            HStack(spacing: 6) {
                Image(systemName: symbol).foregroundStyle(tint)
                Text(text).lineLimit(2).fixedSize(horizontal: false, vertical: true)
                Spacer(minLength: 0)
            }
            .font(.callout)
            .foregroundStyle(.secondary)
            .padding(.horizontal, 14)
            .padding(.vertical, 8)
            // The list scrolls underneath.
            .background(.bar)
            .contentShape(Rectangle())
            // Locked: the line brings the unlock prompt back. A mailbox in trouble: it says why.
            .onTapGesture { tapped() }
            .accessibilityElement(children: .combine)
            .accessibilityAddTraits(store.locked || showsTrouble ? .isButton : [])
            .accessibilityAction { tapped() }
            .help(showsTrouble ? String(localized: "Shows what is wrong") : "")
            .popover(isPresented: $explaining, arrowEdge: .trailing) {
                MailboxTroubleView(mailboxes: troubled, store: store) { explaining = false }
            }
        }
    }

    private func tapped() {
        if store.locked { store.unlockPromptHidden = false } else if showsTrouble { explaining = true }
    }

    private var showsTrouble: Bool { !store.locked && store.connection != .offline && !troubled.isEmpty }

    /// The mailboxes to sign in again, else those that can't get mail right now.
    private var troubled: [Mailbox] {
        let auth = store.mailboxes.filter { $0.status == .authError }
        return auth.isEmpty ? store.mailboxes.filter { $0.status == .degraded } : auth
    }

    private var status: (String, String, Color)? {
        if store.locked {
            return (String(localized: "Mail locked – click to unlock"), "lock.fill", .orange)
        }
        if store.connection == .offline {
            return (String(localized: "Mail engine not connected"), "bolt.horizontal.circle", .orange)
        }
        if let first = troubled.first {
            if first.status == .authError {
                return (String(localized: "\(troubled.count) mailbox needs signing in"), "exclamationmark.triangle.fill", .red)
            }
            return (String(localized: "\(troubled.count) mailbox has trouble getting mail"), "exclamationmark.triangle.fill", .orange)
        }
        let loading = store.mailboxes.filter { $0.status == .backfilling || $0.status == .connecting }
        if !loading.isEmpty {
            let pct = Int((loading.map(\.backfillProgress).reduce(0, +) / Double(loading.count)) * 100)
            return (String(localized: "Downloading mail… \(pct)%"), "arrow.down.circle", .secondary)
        }
        if store.isUpdatingHub {
            return (String(localized: "Updating your Hub…"), "arrow.triangle.2.circlepath", .secondary)
        }
        if !store.hubOnline {
            return (String(localized: "Hub unreachable – working offline"), "icloud.slash", .secondary)
        }
        if store.mailboxes.isEmpty, store.loaded {
            return (String(localized: "No mailboxes yet – add one on your Hub"), "tray", .secondary)
        }
        return nil
    }
}
