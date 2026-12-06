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
                }
            }

            if !store.spaces.isEmpty {
                Section("Spaces") {
                    ForEach(store.spaces) { space in
                        Label {
                            Text(space.name)
                        } icon: {
                            SpaceIcon(space: space)
                        }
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

            if !store.tags.isEmpty {
                Section("Tags") {
                    ForEach(store.tags) { tag in
                        Label {
                            Text(tag.name)
                        } icon: {
                            Image(systemName: "tag.fill").foregroundStyle(tag.swiftColor)
                        }
                        .badge(store.counts.tags[tag.id]?.unread ?? 0)
                        .tag(SidebarItem.tag(tag.id))
                    }
                }
            }
        }
        .listStyle(.sidebar)
        .safeAreaInset(edge: .bottom, spacing: 0) {
            SyncStatusFooter(store: store)
        }
        .navigationSplitViewColumnWidth(min: 190, ideal: 230, max: 340)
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
            .help(mb.status == .authError ? (mb.statusMessage ?? String(localized: "This mailbox needs you to sign in again on your Hub.")) : mb.email)
        if tree.isEmpty {
            label
        } else {
            DisclosureGroup(isExpanded: binding(for: mb.id)) {
                OutlineGroup(tree, children: \.children) { node in
                    FolderLabel(folder: node.folder)
                        .tag(SidebarItem.folder(node.folder.id))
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

    private var showsCount: Bool {
        ![.sent, .drafts, .trash, .spam, .all, .archive].contains(folder.role)
    }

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
        }
    }

    private var status: (String, String, Color)? {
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
