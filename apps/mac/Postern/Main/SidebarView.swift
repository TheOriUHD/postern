import PosternKit
import SwiftUI

/// Source-list sidebar: the built-in lists, Spaces, mailboxes (each in its colour, folders
/// beneath) and tags.
struct SidebarView: View {
    @Bindable var model: WindowModel
    @State private var expandedMailboxes: Set<ID> = []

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
            }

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
    private func mailboxMenu(_ mb: Mailbox) -> some View {
        Button("Mark All as Read") {
            if let inbox = store.folders.first(where: { $0.mailboxId == mb.id && $0.role == .inbox }) { model.markAllRead(folder: inbox.id) }
        }
        .disabled((store.counts.mailboxes[mb.id] ?? 0) == 0)
    }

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

    @ViewBuilder
    private func mailboxRow(_ mb: Mailbox) -> some View {
        let tree = folderNodes(mb.id)
        let label = MailboxLabel(mailbox: mb)
            .badge(store.counts.mailboxes[mb.id] ?? 0)
            .tag(SidebarItem.mailbox(mb.id))
            .modifier(ThreadDropTarget(model: model) { ids in
                // Into this mailbox's Inbox (conversations of other mailboxes can't move here).
                if let inbox = store.folders.first(where: { $0.mailboxId == mb.id && $0.role == .inbox }) { model.move(ids, to: inbox) }
            })
            .contextMenu { mailboxMenu(mb) }
            .help(mb.status == .authError ? (mb.statusMessage ?? String(localized: "This mailbox needs you to sign in again on your Hub.")) : mb.email)
        if tree.isEmpty {
            label
        } else {
            DisclosureGroup(isExpanded: binding(for: mb.id)) {
                OutlineGroup(tree, children: \.children) { node in
                    FolderLabel(folder: node.folder)
                        .tag(SidebarItem.folder(node.folder.id))
                        .modifier(ThreadDropTarget(model: model) { ids in model.move(ids, to: node.folder) })
                        .contextMenu {
                            Button("Mark All as Read") { model.markAllRead(folder: node.folder.id) }
                                .disabled(node.folder.unreadCount == 0)
                        }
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
        FolderNode.build(store.folderTree(mailbox: mailbox).map(\.folder).filter { $0.role != .inbox && $0.selectable })
    }
}

/// Accepts conversations dragged from the list, highlighting while they hover.
struct ThreadDropTarget: ViewModifier {
    let model: WindowModel
    let action: ((Set<ID>) -> Void)?
    @State private var targeted = false

    init(model: WindowModel, action: ((Set<ID>) -> Void)?) {
        self.model = model
        self.action = action
    }

    func body(content: Content) -> some View {
        if let action {
            content
                .dropDestination(for: String.self) { items, _ in
                    guard let ids = items.lazy.compactMap(ThreadDrag.decode).first else { return false }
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

    var body: some View {
        Label {
            Text(mailbox.title)
                .lineLimit(1)
                .truncationMode(.middle)
        } icon: {
            ZStack(alignment: .bottomTrailing) {
                Image(systemName: "tray.fill")
                    .foregroundStyle(mailbox.swiftColor)
                if mailbox.status == .authError || mailbox.status == .degraded {
                    Image(systemName: "exclamationmark.circle.fill")
                        .symbolRenderingMode(.palette)
                        .foregroundStyle(.white, mailbox.status == .authError ? .red : .orange)
                        .font(.system(size: 8, weight: .bold))
                        .offset(x: 3, y: 3)
                }
            }
        }
    }
}

struct FolderLabel: View {
    let folder: Folder

    var body: some View {
        Label(folder.name, systemImage: Self.symbol(folder.role))
            .badge(showsCount ? folder.unreadCount : 0)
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

    var body: some View {
        if let (text, symbol, tint) = status {
            HStack(spacing: 6) {
                Image(systemName: symbol).foregroundStyle(tint)
                Text(text).lineLimit(1)
                Spacer(minLength: 0)
            }
            .font(.callout)
            .foregroundStyle(.secondary)
            .padding(.horizontal, 14)
            .padding(.vertical, 8)
            .contentShape(Rectangle())
            // Locked: the line brings the unlock prompt back.
            .onTapGesture { if store.locked { store.unlockPromptHidden = false } }
            .accessibilityAddTraits(store.locked ? .isButton : [])
        }
    }

    private var status: (String, String, Color)? {
        if store.locked {
            return (String(localized: "Mail locked – click to unlock"), "lock.fill", .orange)
        }
        if store.connection == .offline {
            return (String(localized: "Mail engine not connected"), "bolt.horizontal.circle", .orange)
        }
        let reconnect = store.mailboxes.filter { $0.status == .authError }.count
        if reconnect > 0 {
            return (String(localized: "\(reconnect) mailbox needs signing in"), "exclamationmark.triangle.fill", .red)
        }
        let loading = store.mailboxes.filter { $0.status == .backfilling || $0.status == .connecting }
        if !loading.isEmpty {
            let pct = Int((loading.map(\.backfillProgress).reduce(0, +) / Double(loading.count)) * 100)
            return (String(localized: "Downloading mail… \(pct)%"), "arrow.down.circle", .secondary)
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
