import PosternKit
import SwiftUI
import UniformTypeIdentifiers

/// How dense the conversation list is (View ▸ List Density).
enum ListDensity: String, CaseIterable, Identifiable {
    case compact, standard, comfortable
    var id: String { rawValue }
    var title: LocalizedStringKey {
        switch self {
        case .compact: "Compact"
        case .standard: "Standard"
        case .comfortable: "Comfortable"
        }
    }
    /// The list follows the account's Density (Settings ▸ Appearance, shared with every app).
    /// Its "Comfortable" is Standard here, unless View ▸ List Density picked the roomier
    /// two-line rows on this Mac.
    static func effective(account: String, local: ListDensity) -> ListDensity {
        account == "compact" ? .compact : (local == .comfortable ? .comfortable : .standard)
    }

    /// Snippet lines under the subject.
    var snippetLines: Int {
        switch self {
        case .compact: 0
        case .standard: 1
        case .comfortable: 2
        }
    }
}

/// List supplies one item per dragged row. Also accept older items containing several IDs.
enum ThreadDrag {
    static let prefix = "postern:threads:"
    static func encode(_ id: ID) -> String { prefix + id }
    static func decode(_ items: [String]) -> Set<ID> {
        var ids = Set<ID>()
        for item in items where item.hasPrefix(prefix) {
            ids.formUnion(item.dropFirst(prefix.count).split(separator: ",").map(String.init))
        }
        return ids
    }
}

/// The middle column: conversations of the current place, in the chosen order, paged as you scroll.
struct ThreadListView: View {
    @Bindable var model: WindowModel
    @AppStorage("listDensity") private var localDensity: ListDensity = .standard
    @AppStorage("listAvatars") private var avatars = false
    /// How wide the list is: a table needs room.
    @State private var width: CGFloat = 0

    private var settings: AccountSettings { model.store.settings }

    private var density: ListDensity { .effective(account: model.store.settings.density, local: localDensity) }

    /// The rows there are to mark; nil until the list has arrived.
    private var listedKeys: Set<ID>? {
        guard model.list.loaded else { return nil }
        var rows = model.list.threads + (model.searchExtras?.top ?? [])
        if case .done(let found, _)? = model.searchExtras?.server { rows += found }
        return Set(rows.map(\.rowKey))
    }

    var body: some View {
        Group {
            switch model.sidebar {
            case .drafts: DraftsList(model: model)
            case .outbox: OutboxList(model: model)
            case .attachments: AttachmentsBrowser(model: model)
            default: threads
            }
        }
        .safeAreaInset(edge: .top, spacing: 0) {
            VStack(spacing: 0) {
                OutOfOfficeBanner(store: model.store)
                if model.showsSplitPicker { SplitPicker(model: model) }
                if model.activeSearch != nil {
                    SearchScopeBar(model: model)
                    SearchChipBar(model: model)
                }
                if model.selection.count > 1 && !model.isLocalList {
                    SelectionBar(model: model)
                } else if !model.isLocalList && (QuickFilter.caption(model.filters) != nil || model.canEmpty) {
                    ListHeader(model: model)
                }
                if showsNudges { NudgesBar(model: model, nudges: model.nudges) }
            }
        }
        .toolbar {
            // The account and the order: one glass group in the title row, like the other pills.
            ToolbarItemGroup(placement: .primaryAction) {
                if model.showsAccountMenu { AccountMenu(model: model) }
                if model.hasListPower && !model.isLocalList { SortMenu(model: model) }
            }
            // Over the list's trailing edge: the select menu, and while several conversations are
            // selected, the X that clears them in the same spot (web: the list header's select button).
            ToolbarItem(placement: .primaryAction) {
                Button { model.compose(.new()) } label: { Label("New Message", systemImage: "square.and.pencil") }
                    .help("New Message (⌘N)")
            }
            ToolbarItemGroup(placement: .primaryAction) {
                if model.sidebar != .drafts && model.sidebar != .outbox {
                    if model.hasListPower && model.selection.count <= 1 { FilterMenu(model: model) }
                    SelectMenu(model: model)
                }
            }
        }
        // A setting from another device (sort, conversations) or the Hub's capabilities changed.
        .onChange(of: model.query) { _, _ in model.syncList() }
        // Marked rows that left the list (moved or archived on another device) lose their mark, so no
        // action reaches mail that isn't on screen. (A single open row may leave a filtered list.)
        .onChange(of: listedKeys) { _, listed in
            if let listed, model.marking || model.selection.count > 1 { model.selection.formIntersection(listed) }
        }
        .navigationTitle(model.title)
        .navigationSubtitle(model.subtitle)
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
    }

    @ViewBuilder
    private var threads: some View {
        let list = model.list
        let table = model.showsColumns && ColumnLayout.usesTable(settings.listLayout, width: width)
        if !list.loaded && table && list.error == nil {
            // The header stays while another order or place loads.
            columns(list)
        } else if !list.loaded {
            SkeletonList(density: density)
        } else if let error = list.error, list.threads.isEmpty {
            ContentUnavailableView {
                Label(model.store.connection == .offline ? "You're Offline" : "Couldn't Load Conversations",
                      systemImage: model.store.connection == .offline ? "wifi.slash" : "exclamationmark.triangle")
            } description: {
                Text(error)
            } actions: {
                Button("Try Again") { Task { await list.load() } }
            }
        } else if list.threads.isEmpty {
            EmptyListView(model: model)
        } else if table {
            columns(list)
        } else {
            threadList(list)
        }
    }

    private func columns(_ list: ThreadListStore) -> some View {
        VStack(spacing: 0) {
            ColumnTable(model: model, listId: ObjectIdentifier(list), rows: tableRows(list),
                        columns: settings.listColumns, shown: ColumnLayout.shown(settings.listColumns, width: width),
                        selection: model.selection, cursor: model.markingCursor,
                        sort: list.query.effectiveSort, order: list.query.effectiveOrder, sortable: model.hasListPower,
                        recipients: model.query.view == "sent", highlight: model.activeSearch,
                        tags: model.store.tags, mailboxes: model.store.mailboxes, listPower: model.hasListPower)
                .accessibilityIdentifier("threadTable")
            if !list.hasMore, let extras = model.searchExtras, extras.offersServerSearch {
                ServerSearchBar(extras: extras)
            }
        }
    }

    private func tableRows(_ list: ThreadListStore) -> [ColumnTable.Row] {
        var out: [ColumnTable.Row] = []
        func add(_ title: String?, _ threads: [ThreadSummary]) {
            if let title { out.append(.header(title)) }
            out += threads.map(ColumnTable.Row.thread)
        }
        let extras = model.searchExtras
        let top = extras?.top ?? []
        if !top.isEmpty {
            add(String(localized: "Top Results"), top)
            let ids = Set(top.map(\.id))
            let rest = list.threads.filter { !ids.contains($0.id) }
            if !rest.isEmpty { add(String(localized: "All Results"), rest) }
        } else {
            out.reserveCapacity(list.threads.count + 8)
            for section in sections(list.threads) { add(section.title, section.rows) }
        }
        if !list.hasMore, let extras, extras.offersServerSearch {
            let more = extras.serverOnly(excluding: list.threads)
            if !more.isEmpty { add(String(localized: "On the Server"), more) }
        }
        return out
    }

    private var multipleMailboxes: Bool { model.store.mailboxes.count > 1 }

    /// Rows under one heading: Pinned, a date ("Today", "Last Week"…), or none.
    private struct RowSection: Identifiable {
        var id: String
        var title: String?
        var rows: [ThreadSummary]
    }

    private func sections(_ threads: [ThreadSummary]) -> [RowSection] {
        let pinnedOnTop = model.query.view == "inbox" && threads.contains(where: \.pinned)
        let rest = pinnedOnTop ? threads.filter { !$0.pinned } : threads
        var out: [RowSection] = []
        if pinnedOnTop { out.append(RowSection(id: "pinned", title: String(localized: "Pinned"), rows: threads.filter(\.pinned))) }
        if model.showsDateGroups, !rest.isEmpty {
            let heads = DateGroups.headers(rest.map(\.sortKey))
            for (i, h) in heads.enumerated() {
                let end = i + 1 < heads.count ? heads[i + 1].row : rest.count
                out.append(RowSection(id: "date-" + h.bucket.key, title: h.bucket.label, rows: Array(rest[h.row..<end])))
            }
        } else if pinnedOnTop {
            out.append(RowSection(id: "rest", title: String(localized: "Everything Else"), rows: rest))
        } else {
            out.append(RowSection(id: "all", title: nil, rows: rest))
        }
        return out
    }

    /// "No reply yet" sits on the unfiltered Inbox only.
    private var showsNudges: Bool {
        model.sidebar == .inbox && model.activeSearch == nil && model.split == nil && model.nudges.enabled && !model.nudges.nudges.isEmpty
    }

    @ViewBuilder
    private func threadList(_ list: ThreadListStore) -> some View {
        let extras = model.searchExtras
        let top = extras?.top ?? []
        List(selection: $model.selection) {
            if !top.isEmpty {
                let topIds = Set(top.map(\.id))
                let rest = list.threads.filter { !topIds.contains($0.id) }
                Section("Top Results") { rows(top) }
                if !rest.isEmpty { Section("All Results") { rows(rest) } }
            } else {
                ForEach(sections(list.threads)) { section in
                    if let title = section.title {
                        Section { rows(section.rows) } header: { Text(title) }
                    } else {
                        rows(section.rows)
                    }
                }
            }
            if list.hasMore {
                HStack {
                    Spacer()
                    ProgressView().controlSize(.small)
                    Spacer()
                }
                .listRowSeparator(.hidden)
                .onAppear { Task { await list.loadMore() } }
            } else if let extras, extras.offersServerSearch {
                ServerSearchSection(model: model, extras: extras) { rows($0) }
            }
        }
        .listStyle(.inset)
        .accessibilityIdentifier("threadList")
        .environment(\.defaultMinListRowHeight, ThreadRow.minHeight(density))
        .contextMenu(forSelectionType: ID.self) { ids in
            ThreadActionsMenu(model: model, ids: ids)
        } primaryAction: { ids in
            model.selection = ids
            // Double-click opens the conversation in its own window, as in Mail.
            if ids.count == 1, let id = ids.first, model.query.view != "drafts" { MessageWindows.open(.thread(id)) }
        }
        .onDeleteCommand {
            if model.canTrash { model.trash() }
        }
        .refreshable { await model.refresh() }
        .animation(Motion.movement(.snappy(duration: 0.25)), value: list.threads.map(\.rowKey))
    }

    private func rows(_ threads: [ThreadSummary]) -> some View {
        ForEach(threads, id: \.rowKey) { t in
            let key = t.rowKey
            HoverRow(model: model, thread: t) {
                ThreadRow(thread: t, store: model.store, density: density, avatars: settings.showAvatars, showMailbox: multipleMailboxes,
                          highlight: model.activeSearch, previewLines: settings.previewLines, listPower: model.hasListPower,
                          showsSize: model.list.query.effectiveSort == .size,
                          selected: model.selection.contains(key), recipients: model.query.view == "sent")
            }
            .tag(key)
            // A selected row keeps the system's highlight; its colour shows as a swatch.
            .listRowBackground(t.color.flatMap { model.selection.contains(key) ? nil : RowTint(color: $0) })
            .overlay {
                if model.markingCursor == key {
                    RoundedRectangle(cornerRadius: 6).strokeBorder(Color.accentColor, lineWidth: 2)
                        .padding(.horizontal, -6)
                        .accessibilityHidden(true)
                }
            }
            .listRowSeparator(.visible)
            .swipeActions(edge: .leading, allowsFullSwipe: settings.swipeAction(right: true, long: true) != "none") { swipes(right: true, t) }
            .swipeActions(edge: .trailing, allowsFullSwipe: settings.swipeAction(right: false, long: true) != "none") { swipes(right: false, t) }
            .itemProvider {
                let provider = NSItemProvider(object: ThreadDrag.encode(key) as NSString)
                // Dropped on Finder or another app: the newest message as an .eml file.
                let api = model.store.api
                let threadId = t.id
                MessageFiles.register(provider, subject: t.subject, api: api) {
                    let d = try await api.thread(threadId)
                    guard let m = d.messages.last(where: { !$0.isDraft }) ?? d.messages.last else { throw CancellationError() }
                    return m.id
                }
                return provider
            }
            .transition(.asymmetric(insertion: .opacity, removal: .slide(from: .leading)))
            .onAppear { model.visibleThreadIds.insert(key) }
            .onDisappear { model.visibleThreadIds.remove(key) }
        }
    }

    /// A full (long) swipe does the first button: the long action, then the short one when it differs.
    @ViewBuilder
    private func swipes(right: Bool, _ t: ThreadSummary) -> some View {
        let short = settings.swipeAction(right: right, long: false)
        let long = settings.swipeAction(right: right, long: true)
        swipe(long, t)
        if long != short { swipe(short, t) }
    }

    @ViewBuilder
    private func swipe(_ action: String, _ t: ThreadSummary) -> some View {
        let key: Set<ID> = [t.rowKey]
        switch action {
        case "archive" where !["archive", "trash", "spam", "sent"].contains(model.query.view):
            Button { model.archive(key) } label: { Label("Archive", systemImage: "archivebox") }.tint(.indigo)
        case "trash":
            Button(role: .destructive) { model.trash(key) } label: { Label("Trash", systemImage: "trash") }
        case "read":
            Button { model.toggleRead(key) } label: {
                Label(t.isUnread ? "Read" : "Unread", systemImage: t.isUnread ? "envelope.open" : "envelope.badge")
            }.tint(.blue)
        case "flag":
            Button { model.toggleFlag(key) } label: { Label(t.flagged ? "Unstar" : "Star", systemImage: t.flagged ? "star.slash" : "star") }.tint(.orange)
        case "snooze":
            Button { model.picker = .snooze(key) } label: { Label("Snooze", systemImage: "clock") }.tint(.purple)
        default:
            EmptyView()
        }
    }
}

/// A row with small buttons at its trailing edge while the pointer is over it (Archive or Move to
/// Inbox, Trash, Flag, Read/Unread), like the web and Windows rows. Hidden while several are selected.
private struct HoverRow<Content: View>: View {
    let model: WindowModel
    let thread: ThreadSummary
    @ViewBuilder let content: () -> Content
    @State private var hovering = false

    private var key: Set<ID> { [thread.rowKey] }
    private var archiveMeaningless: Bool { ["archive", "trash", "spam", "sent"].contains(model.query.view) }

    var body: some View {
        content()
            .overlay(alignment: .topTrailing) {
                if hovering && model.selection.count <= 1 {
                    HoverButtons(model: model, thread: thread)
                        .padding(.top, 2)
                        .transition(.opacity)
                }
            }
            .onHover { hovering = $0 }
            // The same actions for VoiceOver, which reads the row as one element.
            .accessibilityAction(named: Text(archiveMeaningless ? "Move to Inbox" : "Archive")) {
                if archiveMeaningless { model.moveToInbox(key) } else { model.archive(key) }
            }
            .accessibilityAction(named: Text("Move to Trash")) { model.trash(key) }
            .accessibilityAction(named: Text(thread.flagged ? "Unstar" : "Star")) { model.toggleFlag(key) }
            .accessibilityAction(named: Text(thread.isUnread ? "Mark as Read" : "Mark as Unread")) { model.toggleRead(key) }
    }
}

/// Archive (or Move to Inbox), Trash, Flag and Read/Unread, floating over a row.
struct HoverButtons: View {
    let model: WindowModel
    let thread: ThreadSummary

    private var key: Set<ID> { [thread.rowKey] }
    private var archiveMeaningless: Bool { ["archive", "trash", "spam", "sent"].contains(model.query.view) }

    var body: some View {
        HStack(spacing: 0) {
            if archiveMeaningless {
                button(model.query.view == "spam" ? "Not Junk" : "Move to Inbox", "tray.and.arrow.down") { model.moveToInbox(key) }
            } else {
                button("Archive", "archivebox") { model.archive(key) }
            }
            button(model.inTrashOrSpam ? "Delete Forever…" : "Move to Trash", "trash") { model.trash(key) }
            button(thread.flagged ? "Unstar" : "Star", thread.flagged ? "star.slash" : "star") { model.toggleFlag(key) }
            button(thread.isUnread ? "Mark as Read" : "Mark as Unread", thread.isUnread ? "envelope.open" : "envelope.badge") { model.toggleRead(key) }
        }
        .padding(2)
        .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 6))
        .overlay(RoundedRectangle(cornerRadius: 6).strokeBorder(.separator, lineWidth: 0.5))
    }

    private func button(_ title: LocalizedStringResource, _ symbol: String, _ action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Image(systemName: symbol)
                .font(.system(size: 11))
                .frame(width: 22, height: 18)
                .contentShape(Rectangle())
        }
        .buttonStyle(IconBarButtonStyle())
        .quickTip(title)
        .accessibilityLabel(Text(title))
    }
}

/// Over the list, only when there's something to say: what the quick filter shows with one click
/// to clear it, and Empty Trash / Empty Junk.
private struct ListHeader: View {
    let model: WindowModel

    var body: some View {
        HStack(spacing: 8) {
            if let caption = QuickFilter.caption(model.filters) {
                Text(caption)
                    .foregroundStyle(Color.accentColor)
                    .lineLimit(1)
                    .truncationMode(.tail)
                Button { model.filters = [] } label: { Image(systemName: "xmark.circle.fill") }
                    .buttonStyle(.borderless)
                    .foregroundStyle(.secondary)
                    .help("Clear the Filter")
                    .accessibilityLabel(Text("Clear the Filter"))
            }
            Spacer(minLength: 4)
            if model.canEmpty {
                Button(model.query.view == "trash" ? "Empty Trash" : "Empty Junk") { model.askToEmpty() }
                    .buttonStyle(.link)
            }
        }
        .font(.callout)
        .controlSize(.small)
        .padding(.horizontal, 12)
        .padding(.vertical, 4)
        .background(.bar)
        .overlay(alignment: .bottom) { Divider() }
    }
}

/// Narrows the current view to one connected mailbox. The icon takes the mailbox's colour.
private struct AccountMenu: View {
    @Bindable var model: WindowModel

    var body: some View {
        let selected = model.accountFilter.flatMap { model.store.mailbox($0) }
        let title = selected?.title ?? String(localized: "All Accounts")
        Menu {
            Picker("Account", selection: $model.accountFilter) {
                Text("All Accounts").tag(ID?.none)
                ForEach(model.store.mailboxes) { mb in
                    Label {
                        Text(mb.title)
                    } icon: {
                        Image(systemName: "circle.fill").foregroundStyle(mb.swiftColor)
                    }
                    .tag(ID?.some(mb.id))
                }
            }
            .pickerStyle(.inline)
            .labelsHidden()
        } label: {
            Label {
                Text(title)
            } icon: {
                Image(systemName: selected == nil ? "person.2" : "person.crop.circle.fill")
                    .foregroundStyle(selected?.swiftColor ?? Color.primary)
            }
        }
        .menuIndicator(.hidden)
        .help(title)
        .accessibilityLabel(Text("Account"))
        .accessibilityValue(Text(title))
    }
}

/// The order (also View ▸ Sort By).
private struct SortMenu: View {
    let model: WindowModel

    var body: some View {
        let sort = model.list.query.effectiveSort
        let order = model.list.query.effectiveOrder
        Menu {
            SortMenuItems(model: model)
            Divider()
            if model.hasColumns {
                Toggle("Use Column Layout", isOn: Binding(get: { model.showsColumns }, set: { model.setListLayout($0 ? .columns : .rows) }))
            }
            ReadingPanePicker(model: model)
        } label: {
            Label("Sort By", systemImage: "arrow.up.arrow.down")
        }
        .menuIndicator(.hidden)
        .help(Text("Sort: \(sort.label), \(sort.orderLabel(order))"))
        .accessibilityValue(Text("\(sort.label), \(sort.orderLabel(order))"))
    }
}

/// Where an open message goes: beside the list, below it, or in its place (View menu and the
/// list's menu; the same setting as Settings ▸ Appearance ▸ Reading pane).
struct ReadingPanePicker: View {
    let model: WindowModel?

    var body: some View {
        Picker("Message Position", selection: Binding(get: { model?.readingPane ?? "right" }, set: { model?.setReadingPane($0) })) {
            Text("Beside the List").tag("right")
            Text("Below the List").tag("bottom")
            Text("In Place of the List").tag("off")
        }
        .pickerStyle(.menu)
    }
}

/// Date / Sender / Subject / Size, then the two orders in the chosen sort's words.
struct SortMenuItems: View {
    let model: WindowModel

    var body: some View {
        let sort = model.store.settings.sortBy
        let order = model.store.settings.sortOrder
        Picker("Sort By", selection: Binding(get: { sort }, set: { model.setSort($0) })) {
            ForEach(ListSort.allCases, id: \.self) { s in Text(s.label).tag(s) }
        }
        .pickerStyle(.inline)
        Divider()
        Picker("Order", selection: Binding(get: { order }, set: { model.setSort(sort, order: $0) })) {
            ForEach([sort.naturalOrder, sort.naturalOrder == .desc ? ListOrder.asc : .desc], id: \.self) { o in
                Text(sort.orderLabel(o)).tag(o)
            }
        }
        .pickerStyle(.inline)
        if model.store.settings.sortBy == .date {
            Divider()
            Toggle("Group by Date", isOn: Binding(get: { model.store.settings.dateGroups }, set: { v in
                model.updateSettings(SettingsPatch(account: ["dateGroups": .bool(v)])) { $0.dateGroups = v }
            }))
        }
    }
}

/// The quick filter button: Unread, Flagged, With Attachments, To Me, From VIPs (several at once).
/// Filled while a filter is on. This window's own; kept while moving between places.
struct FilterMenu: View {
    let model: WindowModel

    var body: some View {
        let on = !model.filters.isEmpty
        Menu {
            ForEach(QuickFilter.allCases) { f in
                Toggle(f.label, isOn: Binding(get: { model.filters.contains(f) }, set: { _ in model.toggleFilter(f) }))
            }
            if on {
                Divider()
                Button("Clear the Filter") { model.filters = [] }
            }
        } label: {
            Label("Filter", systemImage: on ? "line.3.horizontal.decrease.circle.fill" : "line.3.horizontal.decrease.circle")
        }
        .help(on ? (QuickFilter.caption(model.filters) ?? "") : String(localized: "Filter the List"))
        .accessibilityValue(Text(QuickFilter.caption(model.filters) ?? ""))
    }
}

/// The select button over the list: Select the First 10/25/50/100, Select Visible, Select All.
/// While several conversations are selected it turns into the X that clears them.
private struct SelectMenu: View {
    let model: WindowModel

    var body: some View {
        if model.selection.count > 1 {
            Button { model.selection = [] } label: { Label("Clear Selection", systemImage: "xmark") }
                .help("Clear Selection (Esc)")
                .keyboardShortcut(.cancelAction)
        } else if model.selectingAll {
            ProgressView().controlSize(.small).help("Loading every conversation…")
        } else {
            Menu {
                Menu("Select the First") {
                    ForEach([10, 25, 50, 100], id: \.self) { n in
                        Button { model.selectFirst(n) } label: { Text(verbatim: "\(n)") }
                    }
                }
                Button("Select Visible") { model.selectVisible() }
                Button("Select All") { model.selectEverything() }
            } label: {
                Label("Select", systemImage: "checklist")
            }
            .help("Select Conversations")
            .disabled(model.list.threads.isEmpty)
        }
    }
}

/// While several conversations are selected, over the list: what can be done to them on the
/// left, how many on the right (the X that clears them sits above, where the select button was).
private struct SelectionBar: View {
    let model: WindowModel

    var body: some View {
        let n = model.selection.count
        let loaded = model.list.threads.count
        HStack(spacing: 2) {
            if model.canArchive { icon("Archive", "archivebox") { model.archive() } }
            if model.canTrash { icon("Move to Trash", "trash") { model.trash() } }
            icon(model.selectionHasUnread ? "Mark as Read" : "Mark as Unread",
                 model.selectionHasUnread ? "envelope.open" : "envelope.badge") { model.toggleRead() }
            icon("Move…", "folder") { model.picker = .move(model.selection) }
            icon("Snooze…", "clock") { model.picker = .snooze(model.selection) }
            Menu {
                ThreadActionsMenu(model: model, ids: model.selection)
            } label: {
                Image(systemName: "ellipsis.circle")
            }
            .menuStyle(.borderlessButton)
            .menuIndicator(.hidden)
            .fixedSize()
            .help("More")
            Spacer(minLength: 8)
            if n < loaded {
                Button { model.selectAll() } label: { Text("All \(loaded)") }
                    .buttonStyle(.link)
                    .help("Select All \(loaded) Loaded")
                    .padding(.trailing, 8)
            }
            Text("\(n) selected")
                .font(.callout.weight(.semibold))
                .monospacedDigit()
                .lineLimit(1)
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 5)
        .background(.bar)
        .overlay(alignment: .bottom) { Divider() }
    }

    private func icon(_ title: LocalizedStringKey, _ symbol: String, _ action: @escaping () -> Void) -> some View {
        Button(action: action) { Image(systemName: symbol).frame(width: 26, height: 22) }
            .buttonStyle(.borderless)
            .help(Text(title))
            .accessibilityLabel(Text(title))
    }
}

/// One conversation in the list.
struct ThreadRow: View {
    let thread: ThreadSummary
    let store: MailStore
    var density: ListDensity = .standard
    var avatars = false
    var showMailbox = true
    var highlight: String?
    /// Lines of message text under the subject (synced setting); compact rows show at most one.
    var previewLines = 2
    /// The Hub knows flag colours and due dates.
    var listPower = false
    /// Sorted by size: the size takes the date's place.
    var showsSize = false
    /// Part of the selection: the row's colour moves from the background into a swatch.
    var selected = false
    /// The Sent view: the row names who you wrote to.
    var recipients = false

    static func minHeight(_ d: ListDensity) -> CGFloat {
        switch d {
        case .compact: 30
        case .standard: 58
        case .comfortable: 74
        }
    }

    @Environment(\.colorScheme) private var colorScheme
    @Environment(\.backgroundProminence) private var prominence

    private var unread: Bool { thread.isUnread }

    /// The date of an unread conversation is in the accent colour, lifted in dark mode so small
    /// text keeps its contrast (#3b6cf6 on the dark list is under 4:1). On a selected row
    /// (accent background) it follows the row's text colour, else it would vanish.
    private var dateStyle: AnyShapeStyle {
        if prominence == .increased { return AnyShapeStyle(.secondary) }
        guard unread else { return AnyShapeStyle(.secondary) }
        return colorScheme == .dark ? AnyShapeStyle(Color.accentColor.mix(with: .white, by: 0.35)) : AnyShapeStyle(Color.accentColor)
    }

    var body: some View {
        HStack(alignment: density == .compact ? .center : .top, spacing: 8) {
            marker
            if avatars && density != .compact {
                AvatarView(address: thread.lastFrom, size: density == .comfortable ? 34 : 28)
                    .padding(.top, 1)
            }
            if density == .compact { compact } else { full }
        }
        .padding(.vertical, density == .compact ? 2 : 4)
        .accessibilityElement(children: .combine)
        .accessibilityLabel(accessibilityText)
        .accessibilityIdentifier("threadRow")
    }

    /// Unread dot and, with several mailboxes, a slim bar in the mailbox colour.
    private var marker: some View {
        HStack(spacing: 3) {
            if showMailbox {
                Capsule()
                    .fill(mailboxColor)
                    .frame(width: 3, height: density == .compact ? 14 : 22)
                    .padding(.top, density == .compact ? 0 : 2)
            }
            Circle()
                .fill(unread ? (prominence == .increased ? Color.white : Color.accentColor) : .clear)
                .frame(width: 8, height: 8)
                .padding(.top, density == .compact ? 0 : 5)
        }
        .frame(width: showMailbox ? 14 : 9, alignment: .leading)
    }

    private var full: some View {
        VStack(alignment: .leading, spacing: 2) {
            HStack(alignment: .firstTextBaseline, spacing: 5) {
                Text(senders)
                    .font(.system(size: 13, weight: unread ? .semibold : .regular))
                    .foregroundStyle(.primary)
                    .lineLimit(1)
                    // The mark loses its word before the name gets squeezed.
                    .layoutPriority(1)
                if let risk = thread.risk { RiskMark(level: risk).layoutPriority(0.5) }
                if thread.messageCount > 1 && !thread.isMessageRow {
                    Text("\(thread.messageCount)")
                        .font(.caption2.monospacedDigit())
                        .foregroundStyle(.secondary)
                        .padding(.horizontal, 4)
                        .background(Capsule().strokeBorder(.tertiary, lineWidth: 0.5))
                }
                if thread.isVip { Image(systemName: "crown.fill").font(.caption2).foregroundStyle(.yellow) }
                if thread.draftCount > 0 { Text("Draft").font(.caption2.weight(.semibold)).foregroundStyle(.red) }
                Spacer(minLength: 4)
                icons
                Text(dateText)
                    .font(.caption)
                    .foregroundStyle(dateStyle)
                    .monospacedDigit()
                    .lineLimit(1)
                    .fixedSize()
            }
            HStack(spacing: 6) {
                Text(highlighted(thread.subject.isEmpty ? String(localized: "(No Subject)") : thread.subject))
                    .font(.system(size: 12.5, weight: unread ? .medium : .regular))
                    .foregroundStyle(unread ? .primary : .secondary)
                    .lineLimit(1)
                tagChips
                Spacer(minLength: 0)
                dueLabel
            }
            if previewLines > 0, !thread.snippet.isEmpty {
                Text(highlighted(thread.snippet))
                    .font(.system(size: 12))
                    .foregroundStyle(.secondary)
                    .lineLimit(previewLines, reservesSpace: density == .comfortable)
            }
        }
    }

    private var compact: some View {
        HStack(spacing: 8) {
            HStack(spacing: 4) {
                if let risk = thread.risk { RiskMark(level: risk, showsWord: false) }
                Text(senders)
                    .font(.system(size: 12.5, weight: unread ? .semibold : .regular))
                    .lineLimit(1)
            }
            .frame(width: 150, alignment: .leading)
            Text(highlighted(thread.subject.isEmpty ? String(localized: "(No Subject)") : thread.subject))
                .font(.system(size: 12.5, weight: unread ? .medium : .regular))
                .foregroundStyle(unread ? .primary : .secondary)
                .lineLimit(1)
                .layoutPriority(1)
            if previewLines > 0, !thread.snippet.isEmpty {
                Text(thread.snippet)
                    .font(.system(size: 12))
                    .faintText()
                    .lineLimit(1)
            }
            Spacer(minLength: 4)
            dueLabel
            icons
            Text(dateText)
                .font(.caption)
                .foregroundStyle(dateStyle)
                .monospacedDigit()
                .fixedSize()
        }
    }

    private var icons: some View {
        HStack(spacing: 3) {
            if selected, let color = thread.color { swatch(color) }
            if thread.pinned { Image(systemName: "pin.fill").foregroundStyle(.orange) }
            if thread.muted { Image(systemName: "bell.slash.fill").foregroundStyle(.secondary) }
            if thread.notifyReplies && !thread.muted {
                Image(systemName: "bell.fill").foregroundStyle(.secondary).accessibilityLabel("Notifying about replies")
            }
            if thread.followUpAt != nil { Image(systemName: "arrowshape.turn.up.backward.badge.clock").foregroundStyle(.purple) }
            if thread.snoozedUntil != nil { Image(systemName: "clock.fill").foregroundStyle(.purple) }
            if thread.hasAttachments { Image(systemName: "paperclip").foregroundStyle(.secondary) }
            if thread.flagged {
                if listPower {
                    Image(systemName: "flag.fill")
                        .foregroundStyle(Color(hex: FlagColors.hex(thread.flagColor)) ?? .orange)
                        .accessibilityLabel(Text(String(localized: "Flagged \(FlagColors.name(thread.flagColor))")))
                } else {
                    Image(systemName: "star.fill").foregroundStyle(.orange)
                }
            }
        }
        .font(.system(size: 10))
        .imageScale(.small)
    }

    /// The row's colour on a selected row, ringed in white so blue on the blue highlight reads.
    private func swatch(_ color: Int) -> some View {
        RoundedRectangle(cornerRadius: 3)
            .fill(Color(hex: FlagColors.hex(color)) ?? .gray)
            .frame(width: 10, height: 10)
            .overlay(RoundedRectangle(cornerRadius: 3).strokeBorder(.white, lineWidth: 1.5))
            .shadow(color: .black.opacity(0.25), radius: 0.5)
    }

    /// "Due Tue", red once overdue.
    @ViewBuilder
    private var dueLabel: some View {
        if listPower, thread.flagged, let due = thread.flagDueAt {
            Text(FlagDue.label(due))
                .font(.caption2.weight(.medium))
                .foregroundStyle(FlagDue.overdue(due) && prominence != .increased ? AnyShapeStyle(Color.red) : AnyShapeStyle(.secondary))
                .lineLimit(1)
                .fixedSize()
        }
    }

    @ViewBuilder
    private var tagChips: some View {
        let tags = thread.tagIds.compactMap { store.tag($0) }.prefix(2)
        ForEach(Array(tags)) { tag in
            Text(tag.name)
                .font(.system(size: 10, weight: .medium))
                .padding(.horizontal, 5)
                .padding(.vertical, 1)
                .foregroundStyle(prominence == .increased ? .white : tag.swiftColor)
                .background(Capsule().fill(prominence == .increased ? .white.opacity(0.22) : tag.swiftColor.opacity(0.15)))
                .contrastEdge(Capsule())
                .lineLimit(1)
                .fixedSize()
        }
    }

    private var mailboxColor: Color {
        thread.mailboxIds.first.flatMap { store.mailbox($0) }?.swiftColor ?? .secondary
    }

    private var dateText: String {
        if showsSize, let size = thread.size { return ByteSize.label(size) }
        // Snoozed conversations show when they come back.
        if let s = thread.snoozedUntil, s > Date() { return MailDate.short(s) }
        return MailDate.short(thread.sortKey)
    }

    private var senders: String {
        let me = Set(store.mailboxes.map { $0.email.lowercased() })
        if recipients { return thread.recipientNames(own: me).joined(separator: ", ") }
        // First names for people only: "The Daily Byte" stays whole instead of becoming "The".
        let names = thread.participants.map { $0.shortName(me: me, meLabel: String(localized: "me")) }
        var seen = Set<String>()
        let unique = names.filter { seen.insert($0).inserted }
        if unique.count <= 1 { return thread.lastFrom.displayName }
        if unique.count <= 3 { return unique.joined(separator: ", ") }
        // Like the web: the first participant, then the last two.
        return "\(unique[0]) … \(unique.suffix(2).joined(separator: ", "))"
    }

    /// The search's words marked in the text: free words and body:/subject: values, never
    /// operators, OR/AND or negated words.
    private func highlighted(_ text: String) -> AttributedString {
        guard let q = highlight else { return AttributedString(text) }
        return SearchHighlight.attributed(text, terms: SearchQuery.highlightTerms(q)) { a, r in
            a[r].backgroundColor = .yellow.opacity(0.35)
        }
    }

    private var accessibilityText: String {
        var parts = [senders, thread.subject, thread.snippet, dateText]
        if unread { parts.insert(String(localized: "Unread"), at: 0) }
        if let risk = thread.risk { parts.insert(risk.word, at: 0) }
        if thread.flagged { parts.append(listPower ? String(localized: "Flagged \(FlagColors.name(thread.flagColor))") : String(localized: "Starred")) }
        if listPower, thread.flagged, let due = thread.flagDueAt { parts.append(FlagDue.label(due)) }
        if let color = thread.color { parts.append(String(localized: "Color: \(FlagColors.name(color))")) }
        if thread.hasAttachments { parts.append(String(localized: "Has attachments")) }
        return parts.joined(separator: ", ")
    }
}

/// A coloured conversation's row: the whole row tinted, inset like the selection highlight.
struct RowTint: View {
    let color: Int
    @Environment(\.colorScheme) private var colorScheme

    var body: some View {
        RoundedRectangle(cornerRadius: 6)
            .fill((Color(hex: FlagColors.hex(color)) ?? .gray).opacity(FlagColors.rowTintOpacity(color, dark: colorScheme == .dark)))
            .padding(.horizontal, 10)
            .padding(.vertical, 0.5)
    }
}

struct AvatarView: View {
    let address: Address
    var size: CGFloat = 32

    var body: some View {
        Circle()
            .fill(Avatar.color(address.email).gradient)
            .frame(width: size, height: size)
            .overlay(
                Text(Avatar.initials(address))
                    .font(.system(size: size * 0.4, weight: .semibold, design: .rounded))
                    .foregroundStyle(.white)
            )
            .accessibilityHidden(true)
    }
}

/// Grey placeholder rows while the first page loads.
private struct SkeletonList: View {
    let density: ListDensity

    var body: some View {
        List {
            ForEach(0..<10, id: \.self) { i in
                ThreadRow(thread: Self.placeholder(i), store: MailStore(api: APIClient(baseURL: URL(string: "http://127.0.0.1")!, token: nil)),
                          density: density, showMailbox: false)
                    .redacted(reason: .placeholder)
            }
        }
        .listStyle(.inset)
        .disabled(true)
        .accessibilityLabel("Loading conversations")
    }

    static func placeholder(_ i: Int) -> ThreadSummary {
        let json = #"{"id":"sk\#(i)","subject":"Loading the conversation subject","snippet":"A line of the newest message, so the row has its height while loading","participants":[],"lastFrom":{"name":"Sender Name","email":"x@y"},"messageCount":1,"unreadCount":0,"lastMessageAt":"2026-01-01T00:00:00Z","mailboxIds":[],"folderIds":[],"tagIds":[],"flagged":false,"hasAttachments":false,"draftCount":0,"inInbox":true,"pinned":false,"muted":false,"category":"people","isVip":false,"screened":false}"#
        return try! APIJSON.decoder().decode(ThreadSummary.self, from: Data(json.utf8))
    }
}

/// Empty lists: inbox zero, nothing here, nothing found.
private struct EmptyListView: View {
    let model: WindowModel

    var body: some View {
        Group {
            if model.store.mailboxes.isEmpty {
                ContentUnavailableView("No Mailboxes Yet", systemImage: "tray",
                                       description: Text("Add a mailbox on your Hub, then it appears here."))
            } else if !model.filters.isEmpty {
                ContentUnavailableView {
                    Label("Nothing Matches the Filter", systemImage: "line.3.horizontal.decrease.circle")
                } description: {
                    Text(QuickFilter.caption(model.filters) ?? "")
                } actions: {
                    Button("Clear the Filter") { model.filters = [] }
                }
            } else if let s = model.activeSearch {
                if let extras = model.searchExtras, extras.server != .idle {
                    // The server's answer shows in a list of its own.
                    List(selection: Binding(get: { model.selection }, set: { model.selection = $0 })) {
                        ServerSearchSection(model: model, extras: extras) { threads in
                            ForEach(threads) { t in
                                ThreadRow(thread: t, store: model.store, showMailbox: model.store.mailboxes.count > 1, highlight: s).tag(t.id)
                                    .listRowBackground(t.color.map { RowTint(color: $0) })
                            }
                        }
                    }
                    .listStyle(.inset)
                } else {
                    ContentUnavailableView {
                        Label("No Results for “\(s)”", systemImage: "magnifyingglass")
                    } description: {
                        Text("Check the spelling or search all mail.")
                    } actions: {
                        if !model.searchAllMail { Button("Search All Mail") { model.searchAllMail = true } }
                        if let extras = model.searchExtras, extras.offersServerSearch {
                            Button("Search on Server") { Task { await extras.searchServer() } }
                        }
                    }
                }
            } else if case .saved = model.sidebar {
                ContentUnavailableView("Nothing Matches This Search", systemImage: "magnifyingglass",
                                       description: Text("Mail that matches it shows up here."))
            } else {
                switch model.query.view {
                case "inbox":
                    ContentUnavailableView {
                        Label(model.split != nil ? "Nothing in This Section" : "Inbox Zero", systemImage: "checkmark.seal")
                    } description: {
                        Text(model.split != nil ? "New mail for this section shows up here." : "You're all caught up.")
                    }
                case "starred": ContentUnavailableView("No Starred Conversations", systemImage: "star", description: Text("Star a conversation to keep it at hand."))
                case "snoozed": ContentUnavailableView("Nothing Snoozed", systemImage: "clock", description: Text("Snoozed conversations come back to your Inbox when it's time."))
                case "followups": ContentUnavailableView("No Follow-Ups", systemImage: "arrowshape.turn.up.backward.badge.clock", description: Text("Set a follow-up and you'll be reminded if nobody replies."))
                case "screener": ContentUnavailableView("No One Waiting", systemImage: "person.crop.circle.badge.checkmark", description: Text("First-time senders wait here until you decide."))
                case "trash": ContentUnavailableView("Trash Is Empty", systemImage: "trash")
                case "spam": ContentUnavailableView("No Junk", systemImage: "xmark.bin")
                default: ContentUnavailableView("No Conversations", systemImage: "tray")
                }
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }
}

/// Split Inbox sections above the list.
private struct SplitPicker: View {
    @Bindable var model: WindowModel
    @State private var narrowed: (scope: String, counts: Counts)?

    var body: some View {
        let query = model.query
        let key = ListCountsKey(space: query.space, mailbox: query.mailbox, all: model.store.counts)
        let counts = !key.isNarrowed ? key.all : narrowed?.scope == key.scope ? narrowed?.counts : nil
        let splits = model.store.inboxSplits.filter(\.enabled)
        let ids = splits.isEmpty ? InboxCategory.allCases.map(\.rawValue) : splits.map(\.id)
        Picker("Section", selection: $model.split) {
            Text("Everything").tag(String?.none)
            ForEach(ids, id: \.self) { id in
                let name = splits.first { $0.id == id }?.displayName ?? Split.builtinName(id) ?? id.capitalized
                let n = counts?.splits[id]?.unread ?? 0
                Text(n > 0 ? "\(name) \(n)" : name).tag(String?.some(id))
            }
        }
        .pickerStyle(.segmented)
        .labelsHidden()
        .controlSize(.small)
        .padding(.horizontal, 12)
        .padding(.vertical, 6)
        .background(.bar)
        .task(id: key) {
            guard key.isNarrowed, let c = try? await model.store.api.counts(space: key.space, mailbox: key.mailbox) else { return }
            narrowed = (key.scope, c)
        }
    }
}

/// "Searching: Inbox | All Mail" while a search is active.
private struct SearchScopeBar: View {
    @Bindable var model: WindowModel

    var body: some View {
        HStack(spacing: 8) {
            Text("Search:").foregroundStyle(.secondary)
            Picker("Scope", selection: $model.searchAllMail) {
                Text(model.sidebarTitleForScope).tag(false)
                Text("All Mail").tag(true)
            }
            .pickerStyle(.segmented)
            .labelsHidden()
            .fixedSize()
            Spacer()
            Text(model.list.hasMore ? String(localized: "\(model.list.threads.count)+ results") : String(localized: "\(model.list.threads.count) results")).foregroundStyle(.secondary)
            if model.store.hub?.has("savedSearches") == true {
                SaveSearchButton(model: model)
            }
        }
        .font(.callout)
        .controlSize(.small)
        .padding(.horizontal, 12)
        .padding(.vertical, 6)
        .background(.bar)
    }
}

extension WindowModel {
    var sidebarTitleForScope: String {
        switch sidebar ?? .inbox {
        case .view(let v): SmartView.named(v)?.title ?? v
        case .space(let id): store.space(id)?.name ?? ""
        case .mailbox(let id): store.mailbox(id)?.title ?? ""
        case .folder(let id): store.folder(id)?.name ?? ""
        case .tag(let id): store.tag(id)?.name ?? ""
        case .saved(let id): savedSearch(id)?.name ?? ""
        case .drafts, .outbox, .attachments: String(localized: "Inbox")
        }
    }
}

/// Drafts (GET /drafts): open one to keep writing.
private struct DraftsList: View {
    let model: WindowModel
    @State private var selection: ID?

    var body: some View {
        let drafts = model.store.drafts.sorted { $0.updatedAt > $1.updatedAt }
        if drafts.isEmpty {
            ContentUnavailableView("No Drafts", systemImage: "doc", description: Text("Messages you start and don't send wait here."))
        } else {
            List(selection: $selection) {
                ForEach(drafts) { d in
                    VStack(alignment: .leading, spacing: 2) {
                        HStack {
                            Text(d.to.isEmpty ? String(localized: "No Recipients") : d.to.map(\.displayName).joined(separator: ", "))
                                .font(.system(size: 13, weight: .semibold))
                                .lineLimit(1)
                            Spacer()
                            Text(MailDate.short(d.updatedAt)).font(.caption).foregroundStyle(.secondary)
                        }
                        Text(d.subject.isEmpty ? String(localized: "(No Subject)") : d.subject).lineLimit(1)
                        Text(RichTextHTML.plainText(DraftHTML.split(d.html, reply: d.replyMode != nil).body).trimmingCharacters(in: .whitespacesAndNewlines))
                            .font(.callout).foregroundStyle(.secondary).lineLimit(1)
                    }
                    .padding(.vertical, 4)
                    .tag(d.id)
                    .contextMenu {
                        Button("Open Draft") { model.compose(.init(kind: .draft(id: d.id))) }
                        Button("Delete Draft", role: .destructive) { delete(d) }
                    }
                }
            }
            .listStyle(.inset)
            .contextMenu(forSelectionType: ID.self) { _ in } primaryAction: { ids in
                if let id = ids.first { model.compose(.init(kind: .draft(id: id))) }
            }
            .onDeleteCommand { if let id = selection, let d = drafts.first(where: { $0.id == id }) { delete(d) } }
        }
    }

    private func delete(_ d: Draft) {
        let store = model.store, id = d.id
        // Off the list at once; deleted when the Undo is over, or when the app quits.
        store.deleteDraft(id) { error in
            ToastCenter.shared.show(String(localized: "Couldn't delete the draft: \(error.localizedDescription)"))
        }
        ToastCenter.shared.show(String(localized: "Draft deleted"), stays: .seconds(6)) { store.keepDraft(id) }
    }
}

/// Scheduled and failed sends (GET /outbox).
private struct OutboxList: View {
    let model: WindowModel
    @State private var confirmStop: OutboxItem?
    @State private var confirmAgain: OutboxItem?

    var body: some View {
        let items = model.store.pendingOutbox
        if items.isEmpty {
            ContentUnavailableView("Nothing Scheduled", systemImage: "clock.arrow.circlepath", description: Text("Messages you send later wait here until it's time."))
        } else {
            List {
                ForEach(items) { o in
                    HStack(alignment: .top, spacing: 10) {
                        Image(systemName: o.status == .failed ? "exclamationmark.triangle.fill" : "clock.fill")
                            .foregroundStyle(o.status == .failed ? .red : .purple)
                        VStack(alignment: .leading, spacing: 2) {
                            Text(o.to.map(\.displayName).joined(separator: ", ")).font(.system(size: 13, weight: .semibold)).lineLimit(1)
                            Text(o.subject.isEmpty ? String(localized: "(No Subject)") : o.subject).lineLimit(1)
                            if o.status == .failed {
                                Text(o.error ?? String(localized: "Sending failed")).font(.caption).foregroundStyle(.red).lineLimit(4).help(o.error ?? "")
                            } else if let why = SendRecovery.notSentYet(o) {
                                Text(why).font(.caption).foregroundStyle(.orange).lineLimit(4).help(why)
                            } else {
                                Text("Sends \(o.sendAt.formatted(date: .abbreviated, time: .shortened))").font(.caption).foregroundStyle(.secondary)
                            }
                            HStack {
                                Button(o.status == .failed ? "Try Again" : "Send Now") {
                                    if o.maybeSent { confirmAgain = o } else { sendNow(o) }
                                }
                                Button(o.status == .failed ? "Edit" : "Stop and Edit…") {
                                    if o.status == .failed { stop(o) } else { confirmStop = o }
                                }
                            }
                            .controlSize(.small)
                            .padding(.top, 2)
                        }
                    }
                    .padding(.vertical, 4)
                }
            }
            .listStyle(.inset)
            .confirmationDialog("Stop This Message?", isPresented: Binding(get: { confirmStop != nil }, set: { if !$0 { confirmStop = nil } }), presenting: confirmStop) { o in
                Button("Stop and Edit") { stop(o) }
                Button("Cancel", role: .cancel) {}
            } message: { _ in
                Text("It goes back to your drafts and won't be sent until you send it again.")
            }
            .confirmationDialog(SendRecovery.sendAgainQuestion, isPresented: Binding(get: { confirmAgain != nil }, set: { if !$0 { confirmAgain = nil } }), presenting: confirmAgain) { o in
                Button("Send Again") { sendNow(o) }
                Button("Cancel", role: .cancel) {}
            }
        }
    }

    private func sendNow(_ o: OutboxItem) {
        let store = model.store
        Task {
            do {
                let item = try await store.api.sendNow(o.id)
                store.noteOutbox(item)
                ToastCenter.shared.show(String(localized: "Sending…"))
            } catch {
                ToastCenter.shared.show(error.localizedDescription)
            }
            await store.refreshOutbox()
        }
    }

    private func stop(_ o: OutboxItem) {
        let store = model.store
        Task {
            do {
                let d = try await store.api.cancelOutbox(o.id)
                store.noteDraft(d)
                await store.refreshOutbox()
                model.compose(.init(kind: .draft(id: d.id)))
            } catch {
                ToastCenter.shared.show(error.localizedDescription)
            }
        }
    }
}
