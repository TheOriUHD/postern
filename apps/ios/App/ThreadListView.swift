import PosternKit
import SwiftUI

struct ThreadListView: View {
    @Bindable var model: MailModel
    /// Several columns are showing, so search belongs to this one rather than the screen's corner.
    var wide = false
    /// The column layout: where the message goes; nil for rows beside it.
    var place: ReadingPlace?
    @State private var editMode = EditMode.inactive
    @State private var picked: Set<ID> = []
    @State private var longOffline = false
    @State private var narrowed: (scope: String, counts: Counts)?
    /// Rows on screen now, for Select Visible.
    @State private var onScreen: Set<ID> = []
    @State private var selectingAll = false
    @FocusState private var searchFocused: Bool
    @FocusState private var keyboardHere: Bool
    @State private var savingSearch = false
    @State private var newSearchName = ""
    /// How wide the list is: a table needs room.
    @State private var listWidth: CGFloat = 0
    @AppStorage(ColumnList.widthsKey) private var storedWidths = ""

    private var store: MailStore { model.store }
    private var list: ThreadListStore { model.list }
    private var selecting: Bool { editMode == .active }

    var body: some View {
        mainList
            .alert("Save Search", isPresented: $savingSearch) {
                TextField("Name", text: $newSearchName)
                Button("Save") {
                    let n = newSearchName.trimmingCharacters(in: .whitespaces)
                    if !n.isEmpty { Task { await model.saveSearch(named: n) } }
                }
                Button("Cancel", role: .cancel) {}
            } message: {
                Text("It shows in Mailboxes under Saved Searches, with its unread count.")
            }
            .onChange(of: model.shown) {
                editMode = .inactive
                picked = []
            }
            // Another tab, a search or the mail itself took rows away: their marks go with them, so
            // nothing is archived or trashed that isn't on screen.
            .onChange(of: listed) { if let listed { picked.formIntersection(listed) } }
    }

    /// The rows there are to mark; nil until the list has arrived.
    private var listed: Set<ID>? {
        guard list.loaded else { return nil }
        let extras = model.searchExtras
        var rows = list.threads + (extras?.top ?? [])
        if case .done(let found, _)? = extras?.server { rows += found }
        return Set(rows.map(\.rowKey))
    }

    private var mainList: some View {
        searchableList
            .refreshable { await model.refresh() }
            .toolbar { toolbar }
            .task(id: store.connection == .online) {
                longOffline = false
                guard store.connection != .online else { return }
                try? await Task.sleep(for: .seconds(4))
                if !Task.isCancelled { longOffline = true }
            }
            .onChange(of: model.finished) { finishSelecting() }
            // "No reply yet" comes with the Inbox, and again as its mail changes.
            .task(id: NudgeKey(shown: model.showsNudges, newest: list.threads.first?.id, count: list.threads.count)) {
                if model.showsNudges { await model.loadNudges() }
            }
            // The order, conversations on or off, or the Hub's capabilities changed: another list.
            .onChange(of: model.query) { model.syncList() }
    }

    private var searchableList: some View {
        // One list with a set for its selection: one open conversation, or several marked. A
        // two-finger swipe down the rows (or ⇧/⌘-click with a pointer) starts marking.
        List(selection: selection) { rows }
        .listStyle(.plain)
        .focused($keyboardHere)
        // The selection shows where the keyboard is; no frame around it as well.
        .focusEffectDisabled()
        .environment(\.defaultMinListRowHeight, columns == nil ? 44 : 34)
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { listWidth = $0 }
        .environment(\.editMode, $editMode)
        .overlay { emptyState }
        // Touching Mailboxes, the rows would reach under it, and a row swiped to the right would be
        // pushed along by its width as well: a hole behind the button.
        .padding(.leading, wide ? 1 : 0)
        .safeAreaInset(edge: .top, spacing: 0) {
            VStack(spacing: 0) {
                OutOfOfficeBanner(store: store)
                if let columns {
                    // Over the header, so the titles stand right on their columns.
                    if showsFilters { filterChips.padding(.vertical, 6).background(Color(uiColor: .systemBackground)) }
                    if model.isSearching { SearchChipRow(model: model).padding(.vertical, 6).background(Color(uiColor: .systemBackground)) }
                    if showsActiveFilters { activeFilters.padding(.vertical, 6).background(Color(uiColor: .systemBackground)) }
                    ColumnHeader(model: model, columns: store.settings.listColumns, shown: columns.shown, widths: columns.widths, selecting: selecting)
                }
            }
        }
        .navigationTitle(selecting ? String(localized: "\(picked.count) selected") : model.title)
        // Left to itself the field lands in the empty conversation column when there is one.
        .searchable(text: $model.searchText, placement: searchPlace, prompt: "Search mail")
        .searchToolbarBehavior(wide ? .automatic : .minimize)
        .searchSuggestions { SearchSuggestionList(model: model) }
        .modifier(SearchScopes(model: model))
        .searchFocused($searchFocused)
        .onChange(of: model.searchRequests) { searchFocused = true }
        .onChange(of: searchFocused) { model.searchActive = searchFocused }
        .onSubmit(of: .search) { model.submitSearch() }
    }

    /// In the bar with the column layout: a field below the bar comes in late when a message closes,
    /// can stay behind over it, and takes a line from the list.
    private var searchPlace: SearchFieldPlacement {
        guard wide else { return .automatic }
        return place != nil ? .toolbar : .navigationBarDrawer(displayMode: .always)
    }

    /// The columns on screen and their widths; nil while the list shows rows.
    private var columns: (shown: [ListColumn], widths: [ListColumn: CGFloat])? {
        guard wide, model.showsColumns else { return nil }
        // Not measured yet: a table all the same, or rows would flash first.
        let width = listWidth > 0 ? listWidth : 700
        let shown = ColumnLayout.shown(store.settings.listColumns, width: width)
        return (shown, ColumnList.widths(shown, total: width, stored: ColumnList.stored(storedWidths)))
    }

    private var selection: Binding<Set<ID>> {
        Binding {
            selecting ? picked : Set(model.openThread.map { [model.selectedRow ?? $0] } ?? [])
        } set: { new in
            if selecting {
                picked = new
            } else if new.count > 1 {
                picked = new
                editMode = .active
            } else {
                model.selectedRow = new.first
                if new.isEmpty { model.openThread = nil }
            }
        }
    }

    /// The inbox tabs, with their counts for the space or mailbox shown.
    private var filterChips: some View {
        filters
            .task(id: countsKey) {
                let key = countsKey
                guard key.isNarrowed, let c = try? await store.api.counts(space: key.space, mailbox: key.mailbox) else { return }
                narrowed = (key.scope, c)
            }
    }

    /// The table has room for its buttons in the bar; at the bottom they would lie on rows or on the message.
    private var buttonsOnTop: Bool { wide && place != nil }

    @ViewBuilder
    private var rows: some View {
        let table = columns != nil
        if showsFilters && !table {
            filterChips
                .listRowInsets(EdgeInsets(top: 4, leading: 0, bottom: 8, trailing: 0))
                .listRowSeparator(.hidden)
                .selectionDisabled()
        }
        if model.isSearching && !table {
            SearchChipRow(model: model)
                .listRowInsets(EdgeInsets(top: 4, leading: 0, bottom: 8, trailing: 0))
                .listRowSeparator(.hidden)
                .selectionDisabled()
        }
        if showsActiveFilters && !table {
            activeFilters
                .listRowInsets(EdgeInsets(top: 4, leading: 0, bottom: 8, trailing: 0))
                .listRowSeparator(.hidden)
                .selectionDisabled()
        }
        let top = model.searchExtras?.top ?? []
        if model.isSearching, list.loaded, list.threads.isEmpty, top.isEmpty, list.error == nil {
            ContentUnavailableView.search(text: model.search ?? "")
                .listRowSeparator(.hidden)
                .selectionDisabled()
        }
        if let v = emptiable, !selecting {
            Button(role: .destructive) { model.confirmEmpty = v } label: {
                Label(v == "spam" ? "Empty Spam" : "Empty Trash", systemImage: "trash.slash")
                    .font(.subheadline.weight(.medium))
            }
            .buttonStyle(.bordered)
            .buttonBorderShape(.capsule)
            .tint(.red)
            .controlSize(.small)
            .listRowInsets(EdgeInsets(top: 4, leading: 16, bottom: 8, trailing: 16))
            .listRowSeparator(.hidden)
            .selectionDisabled()
        }
        if model.showsNudges && !model.nudges.isEmpty && !selecting {
            NudgesSection(model: model, inset: table ? ColumnList.inset : 16)
        }
        let loadAt = list.threads.suffix(5).first?.rowKey
        if !top.isEmpty {
            // The best matches first, then the others: no conversation twice.
            let topIds = Set(top.map(\.id))
            let rest = list.threads.filter { !topIds.contains($0.id) }
            Section("Top Results") { ForEach(top, id: \.rowKey) { row($0, loadAt: nil) } }
            if !rest.isEmpty { Section("All Results") { ForEach(rest, id: \.rowKey) { row($0, loadAt: loadAt) } } }
        }
        ForEach(top.isEmpty ? sections : []) { section in
            if let title = section.title {
                Section {
                    ForEach(section.rows, id: \.rowKey) { row($0, loadAt: loadAt) }
                } header: {
                    if table {
                        Text(title).listRowInsets(EdgeInsets(top: Gap.m, leading: ColumnList.inset, bottom: Gap.xs, trailing: ColumnList.inset))
                    } else {
                        Text(title)
                    }
                }
            } else {
                ForEach(section.rows, id: \.rowKey) { row($0, loadAt: loadAt) }
            }
        }
        if list.isLoadingMore {
            ProgressView().frame(maxWidth: .infinity).listRowSeparator(.hidden)
        } else if !list.hasMore, list.loaded, let extras = model.searchExtras, extras.offersServerSearch {
            ServerSearchRows(model: model, extras: extras) { threads in ForEach(threads, id: \.rowKey) { row($0, loadAt: nil) } }
        }
    }

    /// The search's words, marked in the rows.
    private var highlightTerms: [String] { model.search.map(SearchQuery.highlightTerms) ?? [] }

    /// A coloured conversation's tint. On a phone the open one keeps the plain background, so no
    /// grey row is left standing for a moment after going back to the list.
    private func surface(_ thread: ThreadSummary) -> AnyView? {
        let selected = selection.wrappedValue.contains(thread.rowKey)
        if let color = thread.color { return AnyView(RowTint(color: color, selected: selected && (wide || selecting))) }
        guard selected else { return nil }
        // With the keyboard in the list iOS draws the row's text for its own selection: leave it that.
        if keyboardHere { return nil }
        // Beside other columns the selection looks as in Mailboxes, not the system's grey block.
        if wide { return AnyView(SidebarSelection(selected: true, inset: 4).background(Color(uiColor: .systemBackground))) }
        return selecting ? nil : AnyView(Color(uiColor: .systemBackground))
    }

    private func row(_ thread: ThreadSummary, loadAt: ID?) -> some View {
        let right = swipes(right: true), left = swipes(right: false)
        let columns = columns
        return Group {
            if let columns {
                ColumnRow(thread: thread, store: store, view: model.view, columns: columns.shown, widths: columns.widths, highlight: highlightTerms,
                          beside: ColumnLayout.besideSubject(store.settings.listColumns, width: listWidth))
            } else {
                ThreadRow(thread: thread, store: store, view: model.view, sort: list.query.effectiveSort, highlight: highlightTerms)
            }
        }
            .tag(thread.rowKey)
            .listRowInsets(columns == nil ? EdgeInsets(top: 10, leading: 6, bottom: 10, trailing: 16)
                                          : EdgeInsets(top: 0, leading: ColumnList.inset, bottom: 0, trailing: ColumnList.inset + ColumnList.trail))
            .listRowBackground(surface(thread))
            // A full swipe does the long action; a shorter one shows both buttons when they differ.
            .swipeActions(edge: .trailing, allowsFullSwipe: left.long != "none") { swipeButtons(left, thread) }
            .swipeActions(edge: .leading, allowsFullSwipe: right.long != "none") { swipeButtons(right, thread) }
            .contextMenu { ThreadMenu(model: model, ids: [thread.rowKey]) }
            // iPad: drag onto a folder, mailbox or tag in Mailboxes (the marked ones when this is one of them).
            .mailDrag(.threads(selecting && picked.contains(thread.rowKey) ? picked : [thread.rowKey]), enabled: wide)
            .modifier(ThreadRowActions(model: model, thread: thread))
            .onAppear {
                onScreen.insert(thread.rowKey)
                if thread.rowKey == loadAt { Task { await list.loadMore() } }
            }
            .onDisappear { onScreen.remove(thread.rowKey) }
    }

    /// The rows under their headers: Pinned first in the Inbox, then Today, Yesterday… when
    /// the list is sorted by date and the account wants them.
    private var sections: [RowSection] {
        let rows = list.threads
        guard !rows.isEmpty else { return [] }
        guard DateGroups.shown(enabled: store.settings.dateGroups, sort: list.query.effectiveSort) else {
            return [RowSection(id: "all", title: nil, rows: rows)]
        }
        var out: [RowSection] = []
        var rest = rows[...]
        if model.view == "inbox" {
            let pinned = rows.prefix { $0.pinned }
            if !pinned.isEmpty {
                out.append(RowSection(id: "pinned", title: String(localized: "Pinned"), rows: Array(pinned)))
                rest = rows.dropFirst(pinned.count)
            }
        }
        let heads = DateGroups.headers(rest.map(\.sortKey))
        for (i, h) in heads.enumerated() {
            let start = rest.startIndex + h.row
            let end = i + 1 < heads.count ? rest.startIndex + heads[i + 1].row : rest.endIndex
            out.append(RowSection(id: h.bucket.key, title: h.bucket.label, rows: Array(rest[start..<end])))
        }
        return out
    }

    /// Trash or Spam with something in it, on a Hub that empties them.
    private var emptiable: String? {
        let v = model.view
        guard model.listPower, v == "trash" || v == "spam", !list.threads.isEmpty, !model.isSearching else { return nil }
        return v
    }

    private var showsFilters: Bool {
        guard !model.isSearching, case .view("inbox") = model.shown else { return false }
        return store.settings.splitInbox
    }

    /// The synced counts cover every account; a narrowed list has its own.
    private var countsKey: ListCountsKey {
        ListCountsKey(space: model.query.space, mailbox: model.query.mailbox, all: store.counts)
    }

    private var listCounts: Counts? {
        let key = countsKey
        if !key.isNarrowed { return key.all }
        return narrowed?.scope == key.scope ? narrowed?.counts : nil
    }

    private var filters: some View {
        VStack(alignment: .leading, spacing: 8) {
            if store.settings.splitInbox {
                chipRow {
                    FilterChip(title: String(localized: "All"), selected: model.split == nil) { model.split = nil }
                    ForEach(store.inboxSplits.filter(\.enabled)) { s in
                        let n = listCounts?.splits[s.id]?.unread ?? 0
                        FilterChip(title: n > 0 ? "\(s.displayName) \(n)" : s.displayName, selected: model.split == s.id) { model.split = s.id }
                    }
                }
            }
        }
    }

    private var showsActiveFilters: Bool { model.listPower && !model.filters.isEmpty && !selecting }

    /// What the list is filtered by, each with an x that takes it off (as on the web and Windows).
    private var activeFilters: some View {
        chipRow {
            ForEach(QuickFilter.allCases.filter(model.filters.contains)) { f in
                Button { model.toggle(f) } label: {
                    HStack(spacing: 6) {
                        Image(systemName: "line.3.horizontal.decrease").imageScale(.small)
                        Text(f.label).lineLimit(1)
                        Image(systemName: "xmark").imageScale(.small)
                    }
                    .font(.subheadline.weight(.medium))
                    .foregroundStyle(.tint)
                    .padding(.horizontal, 12)
                    .padding(.vertical, 8)
                    .background(.tint.opacity(0.14), in: Capsule())
                    .contentShape(Capsule())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(Text("Stop filtering by \(f.label)"))
            }
        }
    }

    private func chipRow(@ViewBuilder _ content: () -> some View) -> some View {
        ScrollView(.horizontal) {
            HStack(spacing: 8, content: content).padding(.horizontal, 16)
        }
        .scrollIndicators(.hidden)
    }

    @ViewBuilder
    private var emptyState: some View {
        // A search's chips and "Search on server" stay usable with no results.
        if list.threads.isEmpty && !model.isSearching {
            if let error = list.error {
                ContentUnavailableView {
                    Label("Couldn’t load this list", systemImage: "exclamationmark.triangle")
                } description: {
                    Text(error)
                } actions: {
                    Button("Try Again") { Task { await list.load() } }
                }
            } else if !list.loaded {
                ProgressView()
            } else if !model.filters.isEmpty {
                ContentUnavailableView {
                    Label("Nothing here matches the filter.", systemImage: "line.3.horizontal.decrease.circle")
                } description: {
                    Text(QuickFilter.caption(model.filters) ?? "")
                } actions: {
                    Button("Clear Filter") { model.filters = [] }
                }
            } else if model.isSearching {
                ContentUnavailableView.search(text: model.searchText)
            } else {
                ContentUnavailableView(model.view == "inbox" ? "Inbox zero" : "Nothing here", systemImage: "tray")
            }
        }
    }

    private var showsBanner: Bool {
        store.locked || store.isUpdatingHub || !store.hubOnline || (longOffline && store.connection != .online)
    }

    @ViewBuilder
    private var banner: some View {
        // A dropped connection usually comes back within a second or two (back from the
        // background, the engine restarting): only a longer one is worth a banner.
        let offline = longOffline && store.connection != .online
        if store.locked {
            // Zero-access: the Hub keeps the mail locked. Tapping brings the unlock prompt back.
            Button { store.unlockPromptHidden = false } label: {
                Label("Mail locked · Unlock", systemImage: "lock.fill")
                    .labelStyle(.titleAndIcon)
                    .font(.footnote.weight(.medium))
                    .lineLimit(1)
                    .fixedSize()
                    .padding(.horizontal, 14)
                    .padding(.vertical, 9)
            }
            .buttonStyle(.plain)
            .foregroundStyle(.orange)
            .glassEffect(.regular.interactive(), in: Capsule())
            .transition(.opacity)
        } else if store.isUpdatingHub {
            HStack(spacing: 6) {
                ProgressView().controlSize(.small)
                Text("Updating…")
            }
            .font(.footnote.weight(.medium))
            .foregroundStyle(.secondary)
            .lineLimit(1)
            .fixedSize()
            .padding(.horizontal, 14)
            .padding(.vertical, 9)
            .glassEffect(.regular, in: Capsule())
            .transition(.opacity)
            .accessibilityElement(children: .combine)
        } else if offline || !store.hubOnline {
            // A small pill in the navigation bar, centred between its buttons: the list keeps its
            // place and the title stays where it is.
            Label(offline ? "Reconnecting…" : "Hub offline",
                  systemImage: offline ? "arrow.triangle.2.circlepath" : "icloud.slash")
                .labelStyle(.titleAndIcon)
                .font(.footnote.weight(.medium))
                .foregroundStyle(.secondary)
                .lineLimit(1)
                .fixedSize()
                .padding(.horizontal, 14)
                .padding(.vertical, 9)
                .glassEffect(.regular, in: Capsule())
                .transition(.opacity)
                .accessibilityElement(children: .combine)
        }
    }

    /// A swipe's short and long action ("same" already resolved).
    private func swipes(right: Bool) -> (short: String, long: String) {
        (store.settings.swipeAction(right: right, long: false), store.settings.swipeAction(right: right, long: true))
    }

    /// The long action first (a full swipe performs the first button), then the short one.
    @ViewBuilder
    private func swipeButtons(_ s: (short: String, long: String), _ t: ThreadSummary) -> some View {
        if s.long != "none" { swipeButton(s.long, t) }
        if s.short != s.long && s.short != "none" { swipeButton(s.short, t) }
    }

    @ViewBuilder
    private func swipeButton(_ action: String, _ t: ThreadSummary) -> some View {
        let spec: (String, String, Color)? = switch action {
        case "archive": t.inInbox ? (String(localized: "Archive"), "archivebox", .green) : (String(localized: "Inbox"), "tray.and.arrow.down", .green)
        case "trash": (String(localized: "Trash"), "trash", .red)
        case "read": t.isUnread ? (String(localized: "Read"), "envelope.open", .accentColor) : (String(localized: "Unread"), "envelope.badge", .accentColor)
        case "flag" where t.isMessageRow: (t.flagged ? String(localized: "Unflag") : String(localized: "Flag"), t.flagged ? "flag.slash" : "flag", .orange)
        case "flag": (t.flagged ? String(localized: "Unstar") : String(localized: "Star"), t.flagged ? "star.slash" : "star", .orange)
        case "snooze": (String(localized: "Snooze"), "clock", .purple)
        default: nil
        }
        if let spec {
            Button(spec.0, systemImage: spec.1) { model.perform(action, on: t) }
                .tint(spec.2)
        }
    }

    /// All Accounts, or one connected mailbox, for the list on screen.
    private var accountMenu: some View {
        let names = MailboxNames.short(store.mailboxes)
        return Menu {
            Picker("Account", selection: $model.mailboxFilter) {
                Label("All Accounts", systemImage: "tray.2").tag(ID?.none)
                ForEach(store.mailboxes) { m in
                    Label { Text(names[m.id] ?? m.email) } icon: { MenuDot(color: Color(hex: m.color)) }.tag(ID?.some(m.id))
                }
            }
        } label: {
            Image(systemName: model.mailboxFilter == nil ? "person.crop.circle" : "person.crop.circle.fill")
        }
        .accessibilityLabel(Text("Account"))
    }

    @ToolbarContentBuilder
    private var toolbar: some ToolbarContent {
        // On a phone this item is only there while there is something to say: empty, it still takes
        // the place of the small title, and a scrolled or sideways list would have no name.
        if wide || showsBanner {
            ToolbarItem(placement: .principal) {
                ZStack {
                    // This item takes the title's place, so beside other columns it says it itself.
                    if wide && !showsBanner && (place == nil || selecting) {
                        Text(selecting ? String(localized: "\(picked.count) selected") : model.title).font(.headline).lineLimit(1)
                    }
                    banner
                }
                    .animation(.snappy(duration: 0.25), value: [longOffline && store.connection != .online, store.hubOnline, store.locked, store.isUpdatingHub])
            }
        }
        if place != nil && !selecting {
            // Over the list it names, not somewhere in the middle of a wide bar.
            ToolbarItem(placement: .topBarLeading) {
                Text(model.title).font(.title3.bold()).lineLimit(1).fixedSize().accessibilityAddTraits(.isHeader)
            }
            .sharedBackgroundVisibility(.hidden)
        }
        if selecting {
            ToolbarItem(placement: .topBarLeading) { selectMenu }
            ToolbarItem(placement: .confirmationAction) {
                Button("Done") { finishSelecting() }
            }
            ToolbarItemGroup(placement: .bottomBar) {
                if model.canArchiveHere {
                    Button("Archive", systemImage: "archivebox") { model.archive(picked); finishSelecting() }.disabled(picked.isEmpty)
                } else {
                    Button("Move to Inbox", systemImage: "tray.and.arrow.down") { model.moveToInbox(picked); finishSelecting() }.disabled(picked.isEmpty)
                }
                Spacer()
                Button("Trash", systemImage: "trash") { model.trash(picked); finishSelecting() }.disabled(picked.isEmpty)
                Spacer()
                Button("Read or Unread", systemImage: "envelope.badge") { model.toggleRead(picked); finishSelecting() }.disabled(picked.isEmpty)
                Spacer()
                Menu("More", systemImage: "ellipsis") { ThreadMenu(model: model, ids: picked) }
                    // Opened from the bottom, iOS would otherwise list it upside down.
                    .menuOrder(.fixed)
                    .disabled(picked.isEmpty)
            }
        } else {
            if model.showsAccountMenu {
                ToolbarItem(placement: .primaryAction) { accountMenu }
            }
            if buttonsOnTop {
                if model.listPower {
                    ToolbarItem(placement: .primaryAction) { filterButton }
                }
                ToolbarItem(placement: .primaryAction) { composeButton }
                ToolbarItem(placement: .primaryAction) { moreMenu }
                // The open message's own buttons follow in the same bar: a pill of their own.
                ToolbarSpacer(.fixed, placement: .primaryAction)
            } else {
            if model.listPower {
                // Beside other columns with the list's other choices; on a phone in reach of the thumb.
                ToolbarItem(placement: wide ? .primaryAction : .bottomBar) { filterButton }
            }
            ToolbarItem(placement: .primaryAction) { moreMenu }
            ToolbarSpacer(.flexible, placement: .bottomBar)
            if !wide {
                DefaultToolbarItem(kind: .search, placement: .bottomBar)
                ToolbarSpacer(.fixed, placement: .bottomBar)
            }
            ToolbarItem(placement: .bottomBar) { composeButton }
            }
        }
    }

    private var moreMenu: some View {
        Menu("More", systemImage: "ellipsis") {
            Button("Select", systemImage: "checkmark.circle") { editMode = .active }
            if model.isSearching, store.hub?.has("savedSearches") == true {
                Button("Save Search…", systemImage: "folder.badge.plus") {
                    newSearchName = model.search ?? ""
                    savingSearch = true
                }
            }
            Button("Refresh", systemImage: "arrow.clockwise") { Task { await model.refresh() } }
            if model.markAllReadCommands != nil {
                Button("Mark All as Read", systemImage: "envelope.open") { model.markAllRead() }
            }
            if model.listPower { sortMenu }
            if wide, ColumnList.available, model.hasColumns { layoutMenu }
            if wide {
                Button("Command Palette", systemImage: "command") { model.showingPalette = true }
                Button("Keyboard Shortcuts", systemImage: "keyboard") { model.showingShortcuts = true }
            }
            if let v = emptiable {
                Section {
                    Button(v == "spam" ? "Empty Spam" : "Empty Trash", systemImage: "trash.slash", role: .destructive) { model.confirmEmpty = v }
                }
            }
        }
    }

    private var composeButton: some View {
        Button("New Message", systemImage: "square.and.pencil") { model.compose() }
    }

    /// Sort By ▸ Date / Sender / Subject / Size, and the order (synced: every device).
    private var sortMenu: some View {
        let sort = store.settings.sortBy
        return Menu {
            Picker("Sort By", selection: Binding(get: { sort }, set: { model.sort(by: $0) })) {
                ForEach(ListSort.allCases, id: \.self) { Text($0.label).tag($0) }
            }
            .pickerStyle(.inline)
            Picker("Order", selection: Binding(get: { store.settings.sortOrder }, set: { model.sort(by: sort, order: $0) })) {
                ForEach([sort.naturalOrder, sort.naturalOrder == .asc ? .desc : .asc], id: \.self) { Text(sort.orderLabel($0)).tag($0) }
            }
            .pickerStyle(.inline)
        } label: {
            Label("Sort By", systemImage: "arrow.up.arrow.down")
            Text(verbatim: "\(sort.label), \(sort.orderLabel(store.settings.sortOrder))")
        }
    }

    /// Rows or columns and, with columns, where an open message goes (synced: every device).
    private var layoutMenu: some View {
        Menu("Layout", systemImage: "rectangle.split.1x2") {
            Toggle("Use Column Layout", isOn: Binding(get: { model.showsColumns }, set: { model.setListLayout($0 ? .columns : .rows) }))
            if model.showsColumns {
                Picker("Message Position", selection: Binding(get: { store.settings.readingPane }, set: { model.setReadingPane($0) })) {
                    Text("Beside the List").tag("right")
                    Text("Below the List").tag("bottom")
                    Text("In Place of the List").tag("off")
                }
                .pickerStyle(.inline)
            }
        }
    }

    /// The filter button: a tap shows what the list can be filtered by. (Never a silent switch
    /// with the choices behind a long press: nobody finds those.)
    private var filterButton: some View {
        Menu {
            Section("Filter By") {
                ForEach(QuickFilter.allCases) { f in
                    Toggle(f.label, isOn: Binding(get: { model.filters.contains(f) }, set: { _ in model.toggle(f) }))
                }
            }
            if !model.filters.isEmpty {
                Button("Clear Filter", systemImage: "xmark.circle") { model.filters = [] }
            }
        } label: {
            Label("Filter", systemImage: model.filters.isEmpty ? "line.3.horizontal.decrease.circle" : "line.3.horizontal.decrease.circle.fill")
        }
        .menuOrder(.fixed)
        .accessibilityValue(QuickFilter.caption(model.filters) ?? String(localized: "Off"))
    }

    /// Select the First 10/25/50/100, Select Visible, Select All (web and Mac: the select menu).
    @ViewBuilder
    private var selectMenu: some View {
        if selectingAll {
            ProgressView()
        } else {
            Menu("Select", systemImage: "checklist") {
                Menu("Select the First") {
                    ForEach([10, 25, 50, 100], id: \.self) { n in
                        Button { selectFirst(n) } label: { Text(verbatim: "\(n)") }
                    }
                }
                Button("Select Visible", systemImage: "rectangle.dashed") {
                    picked = Set(list.threads.map(\.rowKey).filter { onScreen.contains($0) })
                }
                Button("Select All", systemImage: "checkmark.circle.fill") { selectAll() }
                if !picked.isEmpty {
                    Button("Deselect All", systemImage: "circle") { picked = [] }
                }
            }
        }
    }

    private func selectFirst(_ n: Int) {
        Task {
            await list.loadPages(until: { list.threads.count >= n }, maxPages: 20)
            picked = Set(list.threads.prefix(n).map(\.rowKey))
        }
    }

    private func selectAll() {
        selectingAll = true
        Task {
            await list.loadPages(maxPages: 100)
            selectingAll = false
            picked = Set(list.threads.map(\.rowKey))
        }
    }

    private func finishSelecting() {
        picked = []
        editMode = .inactive
    }
}

/// Rows under one header of the list.
private struct RowSection: Identifiable {
    let id: String
    let title: String?
    let rows: [ThreadSummary]
}

private struct NudgeKey: Hashable {
    let shown: Bool
    let newest: ID?
    let count: Int
}


/// A coloured conversation's row: the whole row tinted. The tint takes the place of the system's
/// highlight, so a selected row draws its own: darker, with the colour as a bar at the edge.
struct RowTint: View {
    let color: Int
    var selected = false
    @Environment(\.colorScheme) private var colorScheme

    var body: some View {
        let hue = Color(hex: FlagColors.hex(color))
        ZStack(alignment: .leading) {
            Color(.systemBackground)
            if selected { Color(.systemGray3) }
            hue.opacity(FlagColors.rowTintOpacity(color, dark: colorScheme == .dark))
            if selected { hue.frame(width: 5) }
        }
    }
}

/// One conversation (or one message, conversations off) in a list: unread is heavier with an
/// accent dot, and the mailbox's colour sits next to the date.
struct ThreadRow: View {
    let thread: ThreadSummary
    let store: MailStore
    let view: String
    /// Sorted by size, the date's place shows the size.
    var sort: ListSort = .date
    /// Search terms to mark in the subject and snippet.
    var highlight: [String] = []
    @Environment(\.backgroundProminence) private var prominence
    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        // At the accessibility sizes the date and the marks get a line of their own, and the
        // subject two, instead of being squeezed to a few letters.
        let large = typeSize.isAccessibilitySize
        let unread = thread.isUnread
        let compact = store.settings.density == "compact"
        HStack(alignment: .top, spacing: 8) {
            Circle()
                .fill(unread ? (prominence == .increased ? .white : Color.accentColor) : .clear)
                .frame(width: 10, height: 10)
                .padding(.top, 6)
            if !compact && store.settings.showAvatars { Avatar(address: avatarAddress) }
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 6) {
                    if thread.isVip { Image(systemName: "star.fill").font(.caption).foregroundStyle(Color.star) }
                    // The mark loses its word before the name gets squeezed.
                    Text(sender).fontWeight(unread ? .bold : .medium).lineLimit(1).layoutPriority(1)
                    if let risk = thread.risk { RiskMark(level: risk).layoutPriority(0.5) }
                    Spacer(minLength: 4)
                    if !large { when(unread) }
                }
                HStack(spacing: 6) {
                    if thread.pinned { Image(systemName: "pin.fill").font(.caption2).foregroundStyle(.orange) }
                    Text(marked(thread.subject.isEmpty ? String(localized: "(no subject)") : thread.subject))
                        .font(.subheadline)
                        .fontWeight(unread ? .semibold : .regular)
                        .lineLimit(large ? 2 : 1)
                    Spacer(minLength: 4)
                    if !large { marks }
                }
                if large {
                    Flow(spacing: Gap.s) {
                        when(unread)
                        marks
                    }
                }
                if previewLines > 0, !thread.snippet.isEmpty || thread.draftCount > 0 {
                    Text("\(Text(thread.draftCount > 0 ? "Draft · " : "").foregroundStyle(.red))\(Text(marked(thread.snippet)))")
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                        .lineLimit(previewLines)
                }
                if thread.snoozedUntil != nil || thread.followUpAt != nil || !thread.tagIds.isEmpty || thread.screened {
                    Flow(spacing: 6) {
                        if let d = thread.snoozedUntil { Chip(text: MailDate.long(d), color: .purple, symbol: "clock") }
                        if let d = thread.followUpAt { Chip(text: String(localized: "Follow up \(MailDate.long(d))"), color: .orange, symbol: "bell") }
                        if thread.screened { Chip(text: String(localized: "New sender"), symbol: "person.crop.circle.badge.questionmark") }
                        ForEach(thread.tagIds.prefix(3), id: \.self) { id in
                            if let t = store.tag(id) { Chip(text: t.name, color: Color(hex: t.color)) }
                        }
                    }
                    .padding(.top, 4)
                }
            }
            // Dividers start at the text column; by default they follow the first
            // text in the row, which here is the avatar's initials.
            .alignmentGuide(.listRowSeparatorLeading) { $0[.leading] }
        }
        .accessibilityElement(children: .combine)
        .accessibilityValue([thread.risk?.word, unread ? String(localized: "Unread") : nil, thread.color.map { String(localized: "Color: \(FlagColors.name($0))") }].compactMap { $0 }.joined(separator: ", "))
    }

    /// How many messages, the mailbox's colour and the date.
    @ViewBuilder
    private func when(_ unread: Bool) -> some View {
        if thread.messageCount > 1 { Text("\(thread.messageCount)").font(.footnote).foregroundStyle(.secondary).lineLimit(1).fixedSize() }
        ForEach(thread.mailboxIds.prefix(3), id: \.self) { id in
            if store.mailboxes.count > 1, let m = store.mailbox(id) {
                Circle().fill(Color(hex: m.color)).frame(width: 7, height: 7)
            }
        }
        Text(sort == .size ? ByteSize.label(thread.size ?? 0) : MailDate.short(thread.lastMessageAt))
            .font(.footnote)
            .foregroundStyle(unread && prominence != .increased ? AnyShapeStyle(.tint) : AnyShapeStyle(.secondary))
            .lineLimit(1)
            .fixedSize()
    }

    /// Due date, attachment, flag and notification marks.
    @ViewBuilder
    private var marks: some View {
        if thread.flagged, let due = thread.flagDueAt {
            Text(FlagDue.label(due))
                .font(.caption)
                .foregroundStyle(FlagDue.overdue(due) ? AnyShapeStyle(.red) : AnyShapeStyle(.secondary))
                .lineLimit(1)
        }
        if thread.hasAttachments { Image(systemName: "paperclip").font(.caption).foregroundStyle(.secondary) }
        if thread.flagged {
            // A coloured flag from Hubs that keep colours; the star otherwise.
            if let c = thread.flagColor {
                Image(systemName: "flag.fill").font(.caption).foregroundStyle(Color(hex: FlagColors.hex(c)))
                    .accessibilityLabel(String(localized: "Flagged \(FlagColors.name(c))"))
            } else {
                Image(systemName: "star.fill").font(.caption).foregroundStyle(Color.star)
            }
        }
        if thread.muted { Image(systemName: "speaker.slash").font(.caption).faintText() }
        else if thread.notifyReplies {
            Image(systemName: "bell.fill").font(.caption).foregroundStyle(.secondary)
                .accessibilityLabel("Notifies about replies")
        }
    }

    /// The account's preview lines; compact rows show at most one.
    private var previewLines: Int {
        let n = store.settings.previewLines
        return store.settings.density == "compact" ? min(1, n) : n
    }

    private func marked(_ text: String) -> AttributedString {
        SearchHighlight.attributed(text, terms: highlight) { a, r in a[r].backgroundColor = .yellow.opacity(0.35) }
    }

    private var mine: Set<String> {
        Set(store.mailboxes.map { $0.email.lowercased() } + store.identities.map { $0.email.lowercased() })
    }

    private var sender: String {
        let me = mine
        if view == "sent" {
            return String(localized: "To: \(thread.recipientNames(own: me).joined(separator: ", "))")
        }
        var names: [String] = []
        for a in thread.participants {
            let n = me.contains(a.email.lowercased()) ? String(localized: "me") : a.displayName
            if !names.contains(n) { names.append(n) }
        }
        return names.isEmpty ? thread.lastFrom.displayName : names.joined(separator: ", ")
    }

    private var avatarAddress: Address {
        view == "sent" ? thread.participants.first { !mine.contains($0.email.lowercased()) } ?? thread.participants.first ?? thread.lastFrom : thread.lastFrom
    }
}

/// The actions on one conversation or several.
struct ThreadMenu: View {
    let model: MailModel
    let ids: Set<ID>
    @Environment(\.openWindow) private var openWindow

    /// Rows of a message list: read and flag act on those messages.
    private var messages: Bool { ids.contains { model.list.row($0)?.isMessageRow == true } }

    var body: some View {
        let threads = ids.compactMap(model.thread)
        if Windows.available, ids.count == 1, let id = ids.first {
            Button("Open in New Window", systemImage: "macwindow.badge.plus") { openWindow(value: MessageWindowValue(threadId: model.conversations(ids).first ?? id)) }
        }
        Section {
            if model.canArchiveHere {
                Button("Archive", systemImage: "archivebox") { model.archive(ids) }
            }
            if threads.contains(where: { !$0.inInbox }) {
                Button("Move to Inbox", systemImage: "tray.and.arrow.down") { model.moveToInbox(ids) }
            }
            Button(threads.contains(where: \.isUnread) ? "Mark as Read" : "Mark as Unread", systemImage: "envelope.badge") { model.toggleRead(ids) }
            let flagged = !threads.isEmpty && threads.allSatisfy(\.flagged)
            if messages {
                Button(flagged ? "Unflag" : "Flag", systemImage: "flag") { model.toggleFlag(ids) }
            } else {
                Button(flagged ? "Unstar" : "Star", systemImage: "star") { model.toggleFlag(ids) }
            }
            if model.listPower { FlagMenu(model: model, ids: ids) }
            if model.hasThreadColor { ColorMenu(model: model, ids: ids) }
            Button(!threads.isEmpty && threads.allSatisfy(\.pinned) ? "Unpin" : "Pin", systemImage: "pin") { model.togglePin(ids) }
        }
        Section {
            Button("Snooze…", systemImage: "clock") { model.picker = .snooze(ids) }
            Button("Follow Up…", systemImage: "bell") { model.picker = .followUp(ids) }
            Button("Move…", systemImage: "folder") { model.picker = .move(ids) }
            Button("Tags…", systemImage: "tag") { model.picker = .tag(ids) }
            Button(!threads.isEmpty && threads.allSatisfy(\.muted) ? "Unmute" : "Mute", systemImage: "speaker.slash") { model.toggleMute(ids) }
            // Muting wins: no reply notifications for muted conversations.
            let unmuted = threads.filter { !$0.muted }
            if !unmuted.isEmpty {
                let on = unmuted.allSatisfy(\.notifyReplies)
                Button(on ? "Stop Notifying" : "Notify Me About Replies", systemImage: on ? "bell.slash" : "bell") { model.toggleNotifyReplies(ids) }
            }
        }
        Section {
            Button(model.view == "spam" ? "Not Spam" : "Report Spam", systemImage: "xmark.bin") { model.spam(ids) }
            if model.view != "spam" {
                Button("Report Phishing", systemImage: "exclamationmark.shield") { model.askReportPhishing(ids) }
            }
            Button("Trash", systemImage: "trash", role: .destructive) { model.trash(ids) }
        }
    }
}

/// Color ▸ the seven row colours and No Color (Hubs with "threadColor"; independent of the flag).
struct ColorMenu: View {
    let model: MailModel
    let ids: Set<ID>

    var body: some View {
        let threads = model.conversations(ids).compactMap(model.store.cachedThread)
        let colors = Set(threads.map(\.color))
        let current: Int? = colors.count == 1 ? colors.first ?? nil : nil
        Menu {
            Section {
                ForEach(0..<FlagColors.count, id: \.self) { c in
                    Toggle(isOn: Binding(get: { current == c }, set: { _ in model.color(ids, c) })) {
                        Label { Text(FlagColors.name(c)) } icon: { Self.swatch(c) }
                    }
                }
            }
            Button("No Color", systemImage: "square.slash") { model.color(ids, nil) }
                .disabled(threads.allSatisfy { $0.color == nil })
        } label: {
            Label("Color", systemImage: "paintpalette")
        }
    }

    static func swatch(_ c: Int) -> Image {
        let color = UIColor(Color(hex: FlagColors.hex(c)))
        let image = UIImage(systemName: "square.fill")?.withTintColor(color, renderingMode: .alwaysOriginal)
        return image.map { Image(uiImage: $0) } ?? Image(systemName: "square.fill")
    }
}

/// Flag Color and Due Date ▸ the seven colours, a due date, Unflag (Hubs with "listPower").
struct FlagMenu: View {
    let model: MailModel
    let ids: Set<ID>

    var body: some View {
        let threads = model.conversations(ids).compactMap(model.store.cachedThread)
        let flagged = !threads.isEmpty && threads.allSatisfy(\.flagged)
        Menu {
            Section {
                ForEach(0..<FlagColors.count, id: \.self) { c in
                    Button { model.flag(ids, color: c) } label: {
                        Label { Text(FlagColors.name(c)) } icon: { Self.swatch(c) }
                    }
                }
            }
            Menu("Due Date", systemImage: "calendar") {
                ForEach(FlagDue.presets()) { p in
                    Button(p.label) { model.setDue(ids, .at(p.date)) }
                }
                Button("Custom…") { model.picker = .flagDue(ids) }
                if threads.contains(where: { $0.flagDueAt != nil }) {
                    Button("No Due Date", systemImage: "calendar.badge.minus") { model.setDue(ids, .clear) }
                }
            }
            if flagged {
                Button("Unflag", systemImage: "flag.slash") { model.act([.flag(threadIds: model.conversations(ids), flagged: false)], note: String(localized: "Unflagged")) }
            }
        } label: {
            Label("Flag Color and Due Date", systemImage: "flag")
        }
    }

    /// A flag in its colour (menus draw template images in one colour otherwise).
    static func swatch(_ c: Int) -> Image {
        let color = UIColor(Color(hex: FlagColors.hex(c)))
        let image = UIImage(systemName: "flag.fill")?.withTintColor(color, renderingMode: .alwaysOriginal)
        return image.map { Image(uiImage: $0) } ?? Image(systemName: "flag.fill")
    }
}
