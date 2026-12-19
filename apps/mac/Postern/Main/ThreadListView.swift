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

/// The middle column: conversations of the current place, newest first, paged as you scroll.
struct ThreadListView: View {
    @Bindable var model: WindowModel
    @AppStorage("listDensity") private var localDensity: ListDensity = .standard
    @AppStorage("listAvatars") private var avatars = false

    private var density: ListDensity { .effective(account: model.store.settings.density, local: localDensity) }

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
                if model.showsSplitPicker { SplitPicker(model: model) }
                if model.activeSearch != nil {
                    SearchScopeBar(model: model)
                    SearchChipBar(model: model)
                }
                if model.selection.count > 1 && !model.isLocalList { SelectionBar(model: model) }
            }
        }
        .toolbar {
            // Over the list's trailing edge: the select menu, and while several conversations are
            // selected, the X that clears them in the same spot (web: the list header's select button).
            ToolbarItem(placement: .primaryAction) {
                Button { model.compose(.new()) } label: { Label("New Message", systemImage: "square.and.pencil") }
                    .help("New Message (⌘N)")
            }
            ToolbarItem(placement: .primaryAction) {
                if !model.isLocalList {
                    SelectMenu(model: model)
                }
            }
        }
        .navigationTitle(model.title)
        .navigationSubtitle(model.subtitle)
        .navigationSplitViewColumnWidth(min: 300, ideal: 380, max: 560)
    }

    @ViewBuilder
    private var threads: some View {
        let list = model.list
        if !list.loaded {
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
        } else {
            threadList(list)
        }
    }

    private var multipleMailboxes: Bool { model.store.mailboxes.count > 1 }

    private func threadList(_ list: ThreadListStore) -> some View {
        let pinned = model.query.view == "inbox" && list.threads.contains(where: \.pinned)
        let extras = model.searchExtras
        let top = extras?.top ?? []
        return List(selection: $model.selection) {
            if pinned {
                Section("Pinned") { rows(list.threads.filter(\.pinned)) }
                Section("Everything Else") { rows(list.threads.filter { !$0.pinned }) }
            } else if !top.isEmpty {
                let topIds = Set(top.map(\.id))
                let rest = list.threads.filter { !topIds.contains($0.id) }
                Section("Top Results") { rows(top) }
                if !rest.isEmpty { Section("All Results") { rows(rest) } }
            } else {
                rows(list.threads)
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
        }
        .onDeleteCommand {
            if model.canTrash { model.trash() }
        }
        .refreshable { await model.refresh() }
        .animation(.snappy(duration: 0.25), value: list.threads.map(\.id))
    }

    private func rows(_ threads: [ThreadSummary]) -> some View {
        ForEach(threads) { t in
            ThreadRow(thread: t, store: model.store, density: density, avatars: avatars, showMailbox: multipleMailboxes,
                      highlight: model.activeSearch)
                .tag(t.id)
                .overlay {
                    if model.markingCursor == t.id {
                        RoundedRectangle(cornerRadius: 6).strokeBorder(Color.accentColor, lineWidth: 2)
                            .padding(.horizontal, -6)
                            .accessibilityHidden(true)
                    }
                }
                .listRowSeparator(.visible)
                .swipeActions(edge: .leading, allowsFullSwipe: true) { swipe(model.store.settings.swipeRight, t) }
                .swipeActions(edge: .trailing, allowsFullSwipe: true) { swipe(model.store.settings.swipeLeft, t) }
                .itemProvider {
                    NSItemProvider(object: ThreadDrag.encode(t.id) as NSString)
                }
                .transition(.asymmetric(insertion: .opacity, removal: .move(edge: .leading).combined(with: .opacity)))
                .onAppear { model.visibleThreadIds.insert(t.id) }
                .onDisappear { model.visibleThreadIds.remove(t.id) }
        }
    }

    @ViewBuilder
    private func swipe(_ action: String, _ t: ThreadSummary) -> some View {
        switch action {
        case "archive" where !["archive", "trash", "spam", "sent"].contains(model.query.view):
            Button { model.archive([t.id]) } label: { Label("Archive", systemImage: "archivebox") }.tint(.indigo)
        case "trash":
            Button(role: .destructive) { model.trash([t.id]) } label: { Label("Trash", systemImage: "trash") }
        case "read":
            Button { model.toggleRead([t.id]) } label: {
                Label(t.isUnread ? "Read" : "Unread", systemImage: t.isUnread ? "envelope.open" : "envelope.badge")
            }.tint(.blue)
        case "flag":
            Button { model.toggleFlag([t.id]) } label: { Label(t.flagged ? "Unstar" : "Star", systemImage: t.flagged ? "star.slash" : "star") }.tint(.orange)
        case "snooze":
            Button { model.picker = .snooze([t.id]) } label: { Label("Snooze", systemImage: "clock") }.tint(.purple)
        default:
            EmptyView()
        }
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
                if thread.messageCount > 1 {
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
            }
            if density.snippetLines > 0, !thread.snippet.isEmpty {
                Text(highlighted(thread.snippet))
                    .font(.system(size: 12))
                    .foregroundStyle(.secondary)
                    .lineLimit(density.snippetLines, reservesSpace: density == .comfortable)
            }
        }
    }

    private var compact: some View {
        HStack(spacing: 8) {
            Text(senders)
                .font(.system(size: 12.5, weight: unread ? .semibold : .regular))
                .lineLimit(1)
                .frame(width: 150, alignment: .leading)
            Text(highlighted(thread.subject.isEmpty ? String(localized: "(No Subject)") : thread.subject))
                .font(.system(size: 12.5, weight: unread ? .medium : .regular))
                .foregroundStyle(unread ? .primary : .secondary)
                .lineLimit(1)
                .layoutPriority(1)
            if !thread.snippet.isEmpty {
                Text(thread.snippet)
                    .font(.system(size: 12))
                    .foregroundStyle(.tertiary)
                    .lineLimit(1)
            }
            Spacer(minLength: 4)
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
            if thread.pinned { Image(systemName: "pin.fill").foregroundStyle(.orange) }
            if thread.muted { Image(systemName: "bell.slash.fill").foregroundStyle(.secondary) }
            if thread.followUpAt != nil { Image(systemName: "arrowshape.turn.up.backward.badge.clock").foregroundStyle(.purple) }
            if thread.snoozedUntil != nil { Image(systemName: "clock.fill").foregroundStyle(.purple) }
            if thread.hasAttachments { Image(systemName: "paperclip").foregroundStyle(.secondary) }
            if thread.flagged { Image(systemName: "star.fill").foregroundStyle(.orange) }
        }
        .font(.system(size: 10))
        .imageScale(.small)
    }

    @ViewBuilder
    private var tagChips: some View {
        let tags = thread.tagIds.compactMap { store.tag($0) }.prefix(2)
        ForEach(Array(tags)) { tag in
            Text(tag.name)
                .font(.system(size: 10, weight: .medium))
                .padding(.horizontal, 5)
                .padding(.vertical, 1)
                .foregroundStyle(tag.swiftColor)
                .background(Capsule().fill(tag.swiftColor.opacity(0.15)))
                .lineLimit(1)
                .fixedSize()
        }
    }

    private var mailboxColor: Color {
        thread.mailboxIds.first.flatMap { store.mailbox($0) }?.swiftColor ?? .secondary
    }

    private var dateText: String {
        // Snoozed conversations show when they come back.
        if let s = thread.snoozedUntil, s > Date() { return MailDate.short(s) }
        return MailDate.short(thread.sortKey)
    }

    private var senders: String {
        let me = Set(store.mailboxes.map { $0.email.lowercased() })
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
        if thread.flagged { parts.append(String(localized: "Starred")) }
        if thread.hasAttachments { parts.append(String(localized: "Has attachments")) }
        return parts.joined(separator: ", ")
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
            } else if let s = model.activeSearch {
                if let extras = model.searchExtras, extras.server != .idle {
                    // The server's answer shows in a list of its own.
                    List(selection: Binding(get: { model.selection }, set: { model.selection = $0 })) {
                        ServerSearchSection(model: model, extras: extras) { threads in
                            ForEach(threads) { t in
                                ThreadRow(thread: t, store: model.store, showMailbox: model.store.mailboxes.count > 1, highlight: s).tag(t.id)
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
                let name = splits.first { $0.id == id }?.name ?? id.capitalized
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
        let store = model.store
        Task {
            try? await store.api.deleteDraft(d.id)
            store.forgetDraft(d.id)
            ToastCenter.shared.show(String(localized: "Draft deleted")) {
                var body = d.input
                body.baseUpdatedAt = nil
                if let back = try? await store.api.createDraft(body) { store.noteDraft(back) }
            }
        }
    }
}

/// Scheduled and failed sends (GET /outbox).
private struct OutboxList: View {
    let model: WindowModel
    @State private var confirmStop: OutboxItem?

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
                                Text(o.error ?? String(localized: "Sending failed")).font(.caption).foregroundStyle(.red).lineLimit(2)
                            } else {
                                Text("Sends \(o.sendAt.formatted(date: .abbreviated, time: .shortened))").font(.caption).foregroundStyle(.secondary)
                            }
                            HStack {
                                Button(o.status == .failed ? "Try Again" : "Send Now") { sendNow(o) }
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
