import PosternKit
import SwiftUI

struct MailboxesView: View {
    @Bindable var model: MailModel
    /// A side column next to the list, which has its own New Message button.
    var wide = false
    @State private var space: ID?

    private var store: MailStore { model.store }

    var body: some View {
        List(selection: $model.place) {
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
                    Label("Subscriptions", systemImage: "newspaper")
                }
                .foregroundStyle(.primary)
            }

            ForEach(visibleMailboxes) { mailbox in
                Section {
                    link(.mailbox(mailbox.id), count: store.counts.mailboxes[mailbox.id] ?? 0) {
                        HStack(spacing: 12) {
                            Circle().fill(Color(hex: mailbox.color)).frame(width: 10, height: 10)
                            VStack(alignment: .leading, spacing: 1) {
                                Text(mailbox.title).lineLimit(1).truncationMode(.middle)
                                Text(subtitle(mailbox))
                                    .font(.footnote)
                                    .foregroundStyle(mailbox.status == .authError ? AnyShapeStyle(.red) : AnyShapeStyle(.secondary))
                                    .lineLimit(1)
                            }
                        }
                    }
                    .contextMenu {
                        if let inbox = store.folders.first(where: { $0.mailboxId == mailbox.id && $0.role == .inbox }) {
                            markAllReadButton(inbox.id, unread: store.counts.mailboxes[mailbox.id] ?? 0)
                        }
                    }
                    ForEach(store.folderTree(mailbox: mailbox.id), id: \.folder.id) { entry in
                        let f = entry.folder
                        if f.role == .custom && !f.hidden && f.selectable {
                            link(.folder(f.id), count: f.role.showsUnreadCount ? f.unreadCount : 0) {
                                Label(f.name, systemImage: "folder")
                                    .padding(.leading, CGFloat(entry.depth) * 14)
                            }
                            .contextMenu { markAllReadButton(f.id, unread: f.unreadCount) }
                        }
                    }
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
                    }
                }
            }
        }
        .listStyle(.insetGrouped)
        .navigationTitle("Mailboxes")
        .navigationBarTitleDisplayMode(wide ? .inline : .automatic)
        .refreshable { await model.refresh() }
        .toolbar {
            ToolbarItem(placement: .topBarLeading) {
                Button("Settings", systemImage: "gearshape") { model.showingSettings = true }
            }
            if !wide {
                ToolbarItem(placement: .primaryAction) {
                    Button("New Message", systemImage: "square.and.pencil") { model.compose() }
                }
            }
        }
        .task {
            await store.refreshDrafts()
            await store.refreshOutbox()
        }
    }

    private var visibleMailboxes: [Mailbox] {
        guard let space, let s = store.space(space) else { return store.mailboxes }
        return store.mailboxes.filter { s.mailboxIds.contains($0.id) }
    }

    private func subtitle(_ m: Mailbox) -> String {
        switch m.status {
        case .authError: m.statusMessage ?? String(localized: "Sign in again")
        case .degraded: m.statusMessage ?? String(localized: "Having trouble connecting")
        case .backfilling: String(localized: "Downloading \(Int(m.backfillProgress * 100)) %")
        case .connecting: String(localized: "Connecting…")
        case .paused: String(localized: "Paused")
        default: m.providerLabel
        }
    }

    private func markAllReadButton(_ folder: ID, unread: Int) -> some View {
        Button("Mark All as Read", systemImage: "envelope.open") {
            model.act([.folderMarkAllRead(folderId: folder)], note: String(localized: "Marked all as read"))
        }
        .disabled(unread == 0)
    }

    private func row(_ place: Place, _ title: String, _ symbol: String, count: Int) -> some View {
        link(place, count: count) {
            Label(title, systemImage: symbol)
        }
    }

    private func link(_ place: Place, count: Int, @ViewBuilder label: () -> some View) -> some View {
        NavigationLink(value: place) {
            // Not .badge: it lands outside the chevron.
            // Not LabeledContent either: with a long address in a side column it puts the count below.
            HStack {
                label()
                Spacer(minLength: 8)
                if count > 0 { Text(count, format: .number).monospacedDigit().foregroundStyle(.secondary).fixedSize() }
            }
            .contentShape(Rectangle())
            // The list says nothing when the current place is tapped again. Only that row
            // listens, and only as a side column: elsewhere a gesture swallows the tap.
            .simultaneousGesture(TapGesture().onEnded { model.pickAgain() }, isEnabled: wide && model.place == place)
        }
    }
}
