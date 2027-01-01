import PosternKit
import SwiftUI

struct MailboxesView: View {
    @Bindable var model: MailModel
    /// A side column next to the list, which has its own New Message button.
    var wide = false
    @FocusState private var keyboardHere: Bool
    @State private var space: ID?
    /// Edit: hidden folders show (with Show/Hide), favorites can be starred, and each mailbox
    /// offers New Folder.
    @State private var editing = false
    /// The heading with the Edit button is on screen.
    @State private var headerShown = false
    @State private var collapsed: Set<ID> = []
    @AppStorage(FolderPrefs.showHiddenKey) private var showHidden = false
    /// Folder notification switches changed here, until the Hub's copy says so too.
    @State private var notifyNow: [ID: Bool] = [:]
    /// The mailbox whose warning is open.
    @State private var trouble: ID?

    private var store: MailStore { model.store }

    var body: some View {
        List(selection: $model.place) {
            Group {
            if !store.spaces.isEmpty {
                Section {
                    ScrollView(.horizontal) {
                        HStack(spacing: 8) {
                            FilterChip(title: String(localized: "All mailboxes"), selected: space == nil) { space = nil }
                            ForEach(store.spaces) { s in
                                FilterChip(title: s.name, color: Color(hex: s.color), selected: space == s.id) {
                                    space = s.id
                                    model.place = .space(s.id)
                                }
                            }
                        }
                    }
                    .scrollIndicators(.hidden)
                    .listRowInsets(EdgeInsets())
                    .listRowBackground(Color.clear)
                }
            }

            Section {
                ForEach(SmartView.all) { v in
                    if v.id != "screener" || store.settings.screener {
                        row(.view(v.id), v.title, v.symbol, count: ["inbox", "starred", "snoozed", "followups", "screener"].contains(v.id) ? store.counts.unread(view: v.id) : 0)
                            .mailDrop(threads: wide ? model.dropAction(view: v.id) : nil)
                    }
                    if v.id == "sent" {
                        row(.drafts, String(localized: "Drafts"), "doc.text", count: store.drafts.count)
                        row(.scheduled, String(localized: "Scheduled"), "clock.arrow.circlepath", count: store.pendingOutbox.count)
                    }
                }
                // Opens a sheet, not a list: every mailing list and newsletter.
                Button {
                    model.showingSubscriptions = true
                } label: {
                    Label { Text("Subscriptions").foregroundStyle(Color.primary) } icon: { Image(systemName: "newspaper") }
                }
                AttachmentsMailboxRow(model: model, wide: wide)
            }

            let favorites = FolderModel.favorites(store.folders, mailboxes: visibleMailboxes, showHidden: showHidden || editing)
            if !favorites.isEmpty {
                Section("Favorites") {
                    ForEach(favorites) { f in
                        folderRow(f, depth: 0, hasChildren: false, mailboxName: store.mailboxes.count > 1)
                    }
                }
            }
            SavedSearchesSection(model: model, wide: wide)

            ForEach(visibleMailboxes) { mailbox in
                Section {
                    link(.mailbox(mailbox.id), count: store.counts.mailboxes[mailbox.id] ?? 0) {
                        HStack(spacing: 12) {
                            // A label, so the address starts where the folder names below it do.
                            Label {
                                VStack(alignment: .leading, spacing: 1) {
                                    Text(mailbox.title).lineLimit(1).truncationMode(.middle)
                                    Text(subtitle(mailbox))
                                        .font(.footnote)
                                        .foregroundStyle(mailbox.status == .authError ? AnyShapeStyle(.red) : AnyShapeStyle(.secondary))
                                        .lineLimit(1)
                                }
                            } icon: {
                                Circle().fill(Color(hex: mailbox.color)).frame(width: 12, height: 12)
                            }
                            if mailbox.hasTrouble {
                                Spacer(minLength: 0)
                                troubleButton(mailbox)
                            }
                        }
                    }
                    .accessibilityActions {
                        if mailbox.hasTrouble { Button("Shows what is wrong") { trouble = mailbox.id } }
                    }
                    .contextMenu { MailboxFolderMenu(model: model, mailbox: mailbox) }
                    .mailDrop(threads: wide ? { model.moveToInbox($0, of: mailbox) } : nil,
                              folder: wide ? { model.nest(folder: $0, into: nil) } : nil)
                    let rows = folderRows(mailbox.id)
                    ForEach(Array(rows.enumerated()), id: \.element.folder.id) { i, entry in
                        let hasChildren = rows.indices.contains(i + 1) && rows[i + 1].depth > entry.depth
                        folderRow(entry.folder, depth: entry.depth, hasChildren: hasChildren, mailboxName: false)
                    }
                    if editing {
                        Button {
                            model.folderDialog = .create(mailboxId: mailbox.id, parentId: nil)
                        } label: {
                            Label("New Folder", systemImage: "folder.badge.plus")
                        }
                    }
                } header: {
                    if mailbox.id == visibleMailboxes.first?.id { accountsHeader }
                }
            }

            if !store.tags.isEmpty {
                Section("Tags") {
                    ForEach(store.tags) { tag in
                        link(.tag(tag.id), count: store.counts.tags[tag.id]?.unread ?? 0) {
                            Label {
                                Text(tag.name)
                            } icon: {
                                Image(systemName: "tag.fill").foregroundStyle(Color(hex: tag.color))
                            }
                        }
                        .mailDrop(threads: wide ? { ids in model.act([.tag(threadIds: model.conversations(ids), tagId: tag.id, add: true)], note: String(localized: "Tagged “\(tag.name)”")) } : nil)
                    }
                }
            }
            }
            // As a side column (iPad) the rows sit flat on the same surface as the list and the
            // conversation: no cards, no second grey, selection in the accent tint, as Apple Mail.
            .modifier(FlatSidebarRows(enabled: wide))
        }
        .listStyle(.insetGrouped)
        .focused($keyboardHere)
        .focusEffectDisabled()
        .listSectionSpacing(wide ? .compact : .default)
        .contentMargins(.top, wide ? 4 : nil, for: .scrollContent)
        .scrollContentBackground(wide ? .hidden : .automatic)
        .background { if wide { Color(uiColor: .systemBackground).ignoresSafeArea() } }
        .navigationTitle("Mailboxes")
        .navigationBarTitleDisplayMode(wide ? .inline : .automatic)
        .refreshable { await model.refresh() }
        .toolbar {
            ToolbarItem(placement: .topBarLeading) {
                Button("Settings", systemImage: "gearshape") { model.showingSettings = true }
            }
            // The way out stays in reach while the list is scrolled.
            if editing && !headerShown {
                ToolbarItem(placement: .topBarTrailing) { editButton }
            }
            if !wide {
                ToolbarItem(placement: .primaryAction) {
                    Button("New Message", systemImage: "square.and.pencil") { model.compose() }
                }
            }
        }
        .onChange(of: store.folders) { notifyNow = notifyNow.filter { id, on in store.folder(id)?.notify != on } }
        .task {
            await store.refreshDrafts()
            await store.refreshOutbox()
        }
    }

    /// Edit stands over the mailboxes, where what it changes is, not at the top of the screen.
    private var accountsHeader: some View {
        HStack {
            Text("Accounts")
            Spacer()
            editButton
                .labelStyle(.iconOnly)
                .font(.body.weight(.medium))
                .buttonStyle(.borderless)
        }
        .textCase(nil)
        .onAppear { headerShown = true }
        .onDisappear { headerShown = false }
    }

    private var editButton: some View {
        // Not withAnimation: the list would fade the rows around the ones it adds. The rows' own
        // ends and this symbol animate by themselves.
        Button { editing.toggle() } label: {
            Label(editing ? "Done" : "Edit Folders", systemImage: editing ? "checkmark" : "slider.horizontal.3")
                .contentTransition(.symbolEffect(.replace))
                .animation(.default, value: editing)
                .frame(minWidth: 44, minHeight: 32, alignment: .trailing)
                .contentShape(Rectangle())
        }
    }

    private var visibleMailboxes: [Mailbox] {
        guard let space, let s = store.space(space) else { return store.mailboxes }
        return store.mailboxes.filter { s.mailboxIds.contains($0.id) }
    }

    /// New mail that lands in this folder (by a rule or a filter) notifies like inbox mail.
    private func setNotify(_ f: Folder, _ on: Bool) {
        notifyNow[f.id] = on
        Task {
            do {
                _ = try await store.api.updateFolder(f.id, notify: on)
                await store.pull()
                model.toasts.show(on ? String(localized: "New mail in \(f.title) notifies you") : String(localized: "No more notifications for \(f.title)"))
            } catch {
                notifyNow[f.id] = nil
                model.toasts.show(String(localized: "That choice couldn’t be saved. Try again."))
            }
        }
    }

    private func subtitle(_ m: Mailbox) -> String {
        switch m.status {
        case .authError, .degraded: m.troubleTitle
        case .backfilling: String(localized: "Downloading \(Int(m.backfillProgress * 100)) %")
        case .connecting: String(localized: "Connecting…")
        case .paused: String(localized: "Paused")
        default: m.sharedVia.map { parent in String(localized: "Shared · via \(store.mailbox(parent)?.email ?? parent)") } ?? m.providerLabel
        }
    }

    /// The "!" of a mailbox in trouble: says why, and offers what helps.
    private func troubleButton(_ m: Mailbox) -> some View {
        Button {
            trouble = m.id
        } label: {
            Image(systemName: "exclamationmark.triangle.fill")
                .foregroundStyle(m.status == .authError ? Color.red : Color.orange)
                .font(.title3)
                .frame(width: 44, height: 44)
                .contentShape(Rectangle())
        }
        .buttonStyle(.borderless)
        .accessibilityLabel(Text("\(m.troubleTitle): \(m.title)"))
        .accessibilityHint(Text("Shows what is wrong"))
        .popover(isPresented: Binding(get: { trouble == m.id }, set: { if !$0 { trouble = nil } })) {
            MailboxTroubleSheet(store: store, toasts: model.toasts, id: m.id)
                .frame(idealWidth: 340, idealHeight: 340)
                .presentationDetents([.medium, .large])
        }
    }

    /// One mailbox's folders under its row (the row is the inbox): Sent, Archive, Trash… then the
    /// user's own as a tree; a collapsed folder hides what is below it.
    private func folderRows(_ mailbox: ID) -> [(folder: Folder, depth: Int)] {
        var out: [(folder: Folder, depth: Int)] = []
        var hideBelow: Int?
        for entry in FolderModel.sidebarFolders(store.folders, mailbox: mailbox, showHidden: showHidden || editing) {
            if let d = hideBelow, entry.depth > d { continue }
            hideBelow = collapsed.contains(entry.folder.id) ? entry.depth : nil
            out.append(entry)
        }
        return out
    }

    @ViewBuilder
    private func folderRow(_ f: Folder, depth: Int, hasChildren: Bool, mailboxName: Bool) -> some View {
        let label = HStack(spacing: 6) {
            if depth > 0 { Color.clear.frame(width: CGFloat(depth) * 20, height: 1) }
            Label {
                VStack(alignment: .leading, spacing: 1) {
                    HStack(spacing: 4) {
                        Text(f.title).lineLimit(1)
                        if notifyNow[f.id] ?? f.notify {
                            Image(systemName: "bell.fill").font(.caption2).foregroundStyle(.secondary)
                                .accessibilityLabel(Text("Notifies about new mail"))
                        }
                    }
                    if mailboxName, let mb = store.mailbox(f.mailboxId) {
                        Text(mb.title).font(.footnote).foregroundStyle(.secondary).lineLimit(1).truncationMode(.middle)
                    }
                }
            } icon: {
                Image(systemName: FolderSymbol.of(f.role))
                    .foregroundStyle(f.color.map { Color(hex: $0) } ?? .accentColor)
            }
        }
        .opacity(f.hidden ? 0.5 : 1)
        let count = [.sent, .drafts, .trash, .spam, .all, .archive].contains(f.role) ? 0 : f.unreadCount
        let takesThreads = f.selectable && ![.drafts, .sent, .all, .starred, .important].contains(f.role)
        // One row in both modes, with only its end changing: two kinds of row would make every
        // mailbox fade out and in again when Edit starts.
        link(.folder(f.id), count: editing ? 0 : count) {
            label
        } end: {
            if editing {
                HStack(spacing: 0) {
                    endButton(f.favorite ? "star.fill" : "star", f.favorite ? .star : .secondary, f.favorite ? "Remove from Favorites" : "Add to Favorites") {
                        model.setFolderPrefs(f, favorite: !f.favorite)
                    }
                    endButton(f.hidden ? "eye.slash" : "eye", .secondary, f.hidden ? "Show Folder" : "Hide Folder") {
                        model.setFolderPrefs(f, hidden: !f.hidden)
                    }
                }
                .padding(.trailing, -8)
                .transition(.opacity)
            } else if hasChildren {
                // At the end, in the place of the row's own chevron: before the name it pushed the
                // folder further in than the folders inside it.
                let shut = collapsed.contains(f.id)
                endButton("chevron.down", .accentColor, shut ? "Expand" : "Collapse", small: true, turned: shut) {
                    withAnimation { if shut { collapsed.remove(f.id) } else { collapsed.insert(f.id) } }
                }
                .padding(.trailing, -12)
            }
        }
        .navigationLinkIndicatorVisibility(editing || hasChildren ? .hidden : .automatic)
        .selectionDisabled(editing)
        .contextMenu {
            FolderMenu(model: model, folder: f)
            if f.offersNotifyToggle {
                Toggle(isOn: Binding(get: { notifyNow[f.id] ?? f.notify }, set: { setNotify(f, $0) })) {
                    Label("Notify about new mail", systemImage: "bell")
                }
            }
        }
        .swipeActions(edge: .leading) {
            Button {
                model.setFolderPrefs(f, favorite: !f.favorite)
            } label: {
                Label(f.favorite ? "Unfavorite" : "Favorite", systemImage: f.favorite ? "star.slash" : "star")
            }
            .tint(.yellow)
        }
        .swipeActions(edge: .trailing) {
            if FolderModel.isCustom(f) {
                Button {
                    model.folderToDelete = f
                } label: {
                    Label("Delete", systemImage: "trash")
                }
                .tint(.red)
                Button {
                    model.folderDialog = .rename(f)
                } label: {
                    Label("Rename", systemImage: "pencil")
                }
            } else {
                Button {
                    model.setFolderPrefs(f, hidden: !f.hidden)
                } label: {
                    Label(f.hidden ? "Show" : "Hide", systemImage: f.hidden ? "eye" : "eye.slash")
                }
            }
        }
        .mailDrop(threads: wide && takesThreads ? { model.move($0, to: f) } : nil,
                  folder: wide && FolderModel.canHoldFolders(f, mailbox: store.mailbox(f.mailboxId)) ? { model.nest(folder: $0, into: f) } : nil)
        .mailDrag(.folder(f.id), enabled: wide && FolderModel.isCustom(f) && !editing)
    }

    private func row(_ place: Place, _ title: String, _ symbol: String, count: Int) -> some View {
        link(place, count: count) {
            Label(title, systemImage: symbol)
        }
    }

    /// A button at a row's end: a wide target that doesn't make the row any taller.
    private func endButton(_ symbol: String, _ color: Color, _ name: LocalizedStringKey, small: Bool = false, turned: Bool = false, _ action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Image(systemName: symbol)
                .font(small ? .footnote.weight(.semibold) : .body)
                .foregroundStyle(color)
                .rotationEffect(.degrees(turned ? -90 : 0))
                .frame(width: small ? 32 : 40, height: 20)
                .contentShape(Rectangle().inset(by: -10))
        }
        .buttonStyle(.borderless)
        .accessibilityLabel(Text(name))
    }

    private func link(_ place: Place, count: Int, @ViewBuilder label: () -> some View, @ViewBuilder end: () -> some View = { EmptyView() }) -> some View {
        NavigationLink(value: place) {
            // Not .badge: it lands outside the chevron.
            // Not LabeledContent either: with a long address in a side column it puts the count below.
            HStack {
                label()
                Spacer(minLength: 8)
                if count > 0 { Text(count, format: .number).monospacedDigit().foregroundStyle(.secondary).fixedSize() }
                end()
            }
            .animation(.easeOut(duration: 0.2), value: editing)
            .contentShape(Rectangle())
            // The list says nothing when the current place is tapped again. Only that row
            // listens, and only as a side column: elsewhere a gesture swallows the tap.
            .simultaneousGesture(TapGesture().onEnded { model.pickAgain() }, isEnabled: wide && model.place == place)
        }
        .listRowBackground(MailboxSurface.of(place, model, wide: wide, focused: keyboardHere))
        // Conversations dragged here (iPad): moved, tagged, archived…
    }
}

/// The surface under a row of Mailboxes.
@MainActor
enum MailboxSurface {
    /// On a phone the open place keeps the plain card: the system's grey would otherwise still be
    /// there after going back, and vanish a moment later.
    static func of(_ place: Place, _ model: MailModel, wide: Bool, focused: Bool = false) -> AnyView? {
        if wide { return AnyView(SidebarSelection(selected: model.place == place, focused: focused)) }
        return model.place == place ? AnyView(Color(uiColor: .secondarySystemGroupedBackground)) : nil
    }
}

/// Side-column rows: no card behind them and no separators between them.
private struct FlatSidebarRows: ViewModifier {
    let enabled: Bool
    func body(content: Content) -> some View {
        if enabled {
            content
                .listRowBackground(Color.clear)
                .listRowSeparator(.hidden)
        } else {
            content
        }
    }
}

/// The selected place in a side column: a light accent fill, not the system's grey block.
struct SidebarSelection: View {
    let selected: Bool
    /// The keyboard is in the list: iOS draws the row's text white then, which needs the full accent.
    var focused = false
    var inset: CGFloat = 8
    @Environment(\.colorScheme) private var scheme
    var body: some View {
        // iOS cuts the first and last row of a section with its own, larger corner. This shape stays inside
        // it: with a smaller corner or closer to the top, the cut showed as a kink at both ends.
        RoundedRectangle(cornerRadius: 16, style: .continuous)
            .fill(selected ? AnyShapeStyle(.tint.opacity(focused ? 1 : scheme == .dark ? 0.3 : 0.15)) : AnyShapeStyle(Color.clear))
            .padding(.horizontal, inset)
            .padding(.vertical, 2)
            .background { NoFocusFrame() }
    }
}

/// With the keyboard in a list iOS frames the row as well as filling it. The fill is enough; the frame
/// belongs to the cell, which only UIKit reaches.
private struct NoFocusFrame: UIViewRepresentable {
    final class Finder: UIView {
        override func didMoveToWindow() {
            super.didMoveToWindow()
            var view = superview
            while let v = view {
                if let cell = v as? UICollectionViewCell { cell.focusEffect = nil; return }
                view = v.superview
            }
        }
    }

    func makeUIView(context: Context) -> Finder {
        let v = Finder()
        v.isUserInteractionEnabled = false
        return v
    }

    func updateUIView(_ view: Finder, context: Context) {}
}

enum FolderSymbol {
    static func of(_ role: FolderRole) -> String {
        switch role {
        case .inbox: "tray"
        case .sent: "paperplane"
        case .drafts: "doc.text"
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
