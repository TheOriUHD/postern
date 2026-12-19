import PosternKit
import SwiftUI

struct ThreadListView: View {
    @Bindable var model: MailModel
    /// Several columns are showing, so search belongs to this one rather than the screen's corner.
    var wide = false
    @State private var editMode = EditMode.inactive
    @State private var picked: Set<ID> = []
    @State private var longOffline = false
    @State private var narrowed: (scope: String, counts: Counts)?
    /// Rows on screen now, for Select Visible.
    @State private var onScreen: Set<ID> = []
    @State private var selectingAll = false
    @State private var savingSearch = false
    @State private var newSearchName = ""

    private var store: MailStore { model.store }
    private var list: ThreadListStore { model.list }
    private var selecting: Bool { editMode == .active }

    var body: some View {
        Group {
            // Two lists' worth of selection: one open conversation, or several marked.
            if selecting {
                List(selection: $picked) { rows }
            } else {
                List(selection: $model.openThread) { rows }
            }
        }
        .listStyle(.plain)
        .environment(\.editMode, $editMode)
        .overlay { emptyState }
        .navigationTitle(selecting ? "\(picked.count) selected" : model.title)
        // Left to itself the field lands in the empty conversation column when there is one.
        .searchable(text: $model.searchText, placement: wide ? .navigationBarDrawer(displayMode: .always) : .automatic, prompt: "Search mail")
        .searchToolbarBehavior(wide ? .automatic : .minimize)
        .searchSuggestions { SearchSuggestionList(model: model) }
        .modifier(SearchScopes(model: model))
        .onSubmit(of: .search) { model.submitSearch() }
        .refreshable { await model.refresh() }
        .toolbar { toolbar }
        .task(id: store.connection == .online) {
            longOffline = false
            guard store.connection != .online else { return }
            try? await Task.sleep(for: .seconds(4))
            if !Task.isCancelled { longOffline = true }
        }
        .onChange(of: model.finished) { finishSelecting() }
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
    }

    @ViewBuilder
    private var rows: some View {
        if showsFilters {
            filters
                .task(id: countsKey) {
                    let key = countsKey
                    guard key.isNarrowed, let c = try? await store.api.counts(space: key.space, mailbox: key.mailbox) else { return }
                    narrowed = (key.scope, c)
                }
                .listRowInsets(EdgeInsets(top: 4, leading: 0, bottom: 8, trailing: 0))
                .listRowSeparator(.hidden)
                .selectionDisabled()
        }
        if model.isSearching {
            SearchChipRow(model: model)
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
        if !top.isEmpty {
            Section("Top Results") { threadRows(top) }
            let topIds = Set(top.map(\.id))
            let rest = list.threads.filter { !topIds.contains($0.id) }
            if !rest.isEmpty { Section("All Results") { threadRows(rest) } }
        } else {
            threadRows(list.threads)
        }
        if list.isLoadingMore {
            ProgressView().frame(maxWidth: .infinity).listRowSeparator(.hidden)
        } else if !list.hasMore, list.loaded, let extras = model.searchExtras, extras.offersServerSearch {
            ServerSearchRows(model: model, extras: extras) { threadRows($0) }
        }
    }

    /// The search's words, marked in the rows.
    private var highlightTerms: [String] { model.search.map(SearchQuery.highlightTerms) ?? [] }

    private func threadRows(_ threads: [ThreadSummary]) -> some View {
        let terms = highlightTerms
        return ForEach(threads) { thread in
            ThreadRow(thread: thread, store: store, view: model.view, highlight: terms)
                .tag(thread.id)
                .listRowInsets(EdgeInsets(top: 10, leading: 6, bottom: 10, trailing: 16))
                .swipeActions(edge: .trailing) { swipeButton(store.settings.swipeLeft, thread) }
                .swipeActions(edge: .leading) { swipeButton(store.settings.swipeRight, thread) }
                .contextMenu { ThreadMenu(model: model, ids: [thread.id]) }
                // iPad: drag onto a folder, mailbox or tag in Mailboxes (the marked ones when this is one of them).
                .mailDrag(.threads(selecting && picked.contains(thread.id) ? picked : [thread.id]), enabled: wide)
                .onAppear {
                    onScreen.insert(thread.id)
                    if thread.id == list.threads.suffix(5).first?.id { Task { await list.loadMore() } }
                }
                .onDisappear { onScreen.remove(thread.id) }
        }
    }

    private var showsFilters: Bool {
        guard !model.isSearching, case .view("inbox") = model.shown else { return false }
        return store.mailboxes.count > 1 || store.settings.splitInbox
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
                        FilterChip(title: n > 0 ? "\(s.name) \(n)" : s.name, selected: model.split == s.id) { model.split = s.id }
                    }
                }
            }
            if store.mailboxes.count > 1 {
                let names = MailboxNames.short(store.mailboxes)
                chipRow {
                    ForEach(store.mailboxes) { m in
                        FilterChip(title: names[m.id] ?? m.email,
                                   color: Color(hex: m.color), selected: model.mailboxFilter == m.id) {
                            model.mailboxFilter = model.mailboxFilter == m.id ? nil : m.id
                        }
                    }
                }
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
            } else if model.isSearching {
                ContentUnavailableView.search(text: model.searchText)
            } else {
                ContentUnavailableView(model.view == "inbox" ? "Inbox zero" : "Nothing here", systemImage: "tray")
            }
        }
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
        } else if offline || !store.hubOnline {
            // A small pill in the navigation bar, centred between its buttons: the list keeps its
            // place and the title stays where it is.
            Label(offline ? "Reconnecting…" : "Hub offline · changes sync later",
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

    @ViewBuilder
    private func swipeButton(_ action: String, _ t: ThreadSummary) -> some View {
        let spec: (String, String, Color)? = switch action {
        case "archive": t.inInbox ? (String(localized: "Archive"), "archivebox", .green) : (String(localized: "Inbox"), "tray.and.arrow.down", .green)
        case "trash": (String(localized: "Trash"), "trash", .red)
        case "read": t.isUnread ? (String(localized: "Read"), "envelope.open", .accentColor) : (String(localized: "Unread"), "envelope.badge", .accentColor)
        case "flag": (t.flagged ? String(localized: "Unstar") : String(localized: "Star"), t.flagged ? "star.slash" : "star", .orange)
        case "snooze": (String(localized: "Snooze"), "clock", .purple)
        default: nil
        }
        if let spec {
            Button(spec.0, systemImage: spec.1) { model.perform(action, on: t) }
                .tint(spec.2)
        }
    }

    @ToolbarContentBuilder
    private var toolbar: some ToolbarContent {
        ToolbarItem(placement: .principal) {
            ZStack { banner }
                .animation(.snappy(duration: 0.25), value: [longOffline && store.connection != .online, store.hubOnline, store.locked])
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
            ToolbarItem(placement: .primaryAction) {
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
                }
            }
            ToolbarSpacer(.flexible, placement: .bottomBar)
            if !wide {
                DefaultToolbarItem(kind: .search, placement: .bottomBar)
                ToolbarSpacer(.fixed, placement: .bottomBar)
            }
            ToolbarItem(placement: .bottomBar) {
                Button("New Message", systemImage: "square.and.pencil") { model.compose() }
            }
        }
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
                    picked = Set(list.threads.map(\.id).filter { onScreen.contains($0) })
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
            picked = Set(list.threads.prefix(n).map(\.id))
        }
    }

    private func selectAll() {
        selectingAll = true
        Task {
            await list.loadPages(maxPages: 100)
            selectingAll = false
            picked = Set(list.threads.map(\.id))
        }
    }

    private func finishSelecting() {
        picked = []
        editMode = .inactive
    }
}

/// One conversation in a list: unread is heavier with an accent dot, and the mailbox's colour
/// sits next to the date.
struct ThreadRow: View {
    let thread: ThreadSummary
    let store: MailStore
    let view: String
    /// Search terms to mark in the subject and snippet.
    var highlight: [String] = []

    var body: some View {
        let unread = thread.isUnread
        let compact = store.settings.density == "compact"
        HStack(alignment: .top, spacing: 8) {
            Circle()
                .fill(unread ? Color.accentColor : .clear)
                .frame(width: 10, height: 10)
                .padding(.top, 6)
            if !compact { Avatar(address: avatarAddress) }
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 6) {
                    if thread.isVip { Image(systemName: "star.fill").font(.caption).foregroundStyle(Color.star) }
                    Text(sender).fontWeight(unread ? .bold : .medium).lineLimit(1)
                    Spacer(minLength: 4)
                    if thread.messageCount > 1 { Text("\(thread.messageCount)").font(.footnote).foregroundStyle(.secondary) }
                    ForEach(thread.mailboxIds.prefix(3), id: \.self) { id in
                        if store.mailboxes.count > 1, let m = store.mailbox(id) {
                            Circle().fill(Color(hex: m.color)).frame(width: 7, height: 7)
                        }
                    }
                    Text(MailDate.short(thread.lastMessageAt))
                        .font(.footnote)
                        .foregroundStyle(unread ? AnyShapeStyle(.tint) : AnyShapeStyle(.secondary))
                }
                HStack(spacing: 6) {
                    if thread.pinned { Image(systemName: "pin.fill").font(.caption2).foregroundStyle(.orange) }
                    Text(marked(thread.subject.isEmpty ? String(localized: "(no subject)") : thread.subject))
                        .font(.subheadline)
                        .fontWeight(unread ? .semibold : .regular)
                        .lineLimit(1)
                    Spacer(minLength: 4)
                    if thread.hasAttachments { Image(systemName: "paperclip").font(.caption).foregroundStyle(.secondary) }
                    if thread.flagged { Image(systemName: "star.fill").font(.caption).foregroundStyle(Color.star) }
                    if thread.muted { Image(systemName: "speaker.slash").font(.caption).foregroundStyle(.tertiary) }
                }
                if !thread.snippet.isEmpty || thread.draftCount > 0 {
                    Text("\(Text(thread.draftCount > 0 ? "Draft · " : "").foregroundStyle(.red))\(Text(marked(thread.snippet)))")
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                        .lineLimit(compact ? 1 : 2)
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
        .accessibilityValue(unread ? "Unread" : "")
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
            let to = thread.participants.filter { !me.contains($0.email.lowercased()) }.map(\.displayName)
            return String(localized: "To: \(to.isEmpty ? "me" : to.joined(separator: ", "))")
        }
        var names: [String] = []
        for a in thread.participants {
            let n = me.contains(a.email.lowercased()) ? "me" : a.displayName
            if !names.contains(n) { names.append(n) }
        }
        return names.isEmpty ? thread.lastFrom.displayName : names.joined(separator: ", ")
    }

    private var avatarAddress: Address {
        view == "sent" ? thread.participants.first { !mine.contains($0.email.lowercased()) } ?? thread.lastFrom : thread.lastFrom
    }
}

/// The actions on one conversation or several.
struct ThreadMenu: View {
    let model: MailModel
    let ids: Set<ID>

    var body: some View {
        let threads = ids.compactMap(model.thread)
        Section {
            if model.canArchiveHere {
                Button("Archive", systemImage: "archivebox") { model.archive(ids) }
            }
            if threads.contains(where: { !$0.inInbox }) {
                Button("Move to Inbox", systemImage: "tray.and.arrow.down") { model.moveToInbox(ids) }
            }
            Button(threads.contains(where: \.isUnread) ? "Mark as Read" : "Mark as Unread", systemImage: "envelope.badge") { model.toggleRead(ids) }
            Button(!threads.isEmpty && threads.allSatisfy(\.flagged) ? "Unstar" : "Star", systemImage: "star") { model.toggleFlag(ids) }
            Button(!threads.isEmpty && threads.allSatisfy(\.pinned) ? "Unpin" : "Pin", systemImage: "pin") { model.togglePin(ids) }
        }
        Section {
            Button("Snooze…", systemImage: "clock") { model.picker = .snooze(ids) }
            Button("Follow Up…", systemImage: "bell") { model.picker = .followUp(ids) }
            Button("Move…", systemImage: "folder") { model.picker = .move(ids) }
            Button("Tags…", systemImage: "tag") { model.picker = .tag(ids) }
            Button(!threads.isEmpty && threads.allSatisfy(\.muted) ? "Unmute" : "Mute", systemImage: "speaker.slash") { model.toggleMute(ids) }
        }
        Section {
            Button(model.view == "spam" ? "Not Spam" : "Report Spam", systemImage: "xmark.bin") { model.spam(ids) }
            Button("Trash", systemImage: "trash", role: .destructive) { model.trash(ids) }
        }
    }
}
