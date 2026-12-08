import PosternKit
import SwiftUI

struct MailboxesView: View {
    @Bindable var model: MailModel
    @State private var space: ID?

    private var store: MailStore { model.store }

    var body: some View {
        List(selection: $model.place) {
            if !store.spaces.isEmpty {
                Section {
                    ScrollView(.horizontal) {
                        HStack(spacing: 8) {
                            FilterChip(title: "All mailboxes", selected: space == nil) { space = nil }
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
                        row(.drafts, "Drafts", "doc.text", count: store.drafts.count)
                        row(.scheduled, "Scheduled", "clock.arrow.circlepath", count: store.pendingOutbox.count)
                    }
                }
            }

            ForEach(visibleMailboxes) { mailbox in
                Section {
                    NavigationLink(value: Place.mailbox(mailbox.id)) {
                        HStack(spacing: 12) {
                            Circle().fill(Color(hex: mailbox.color)).frame(width: 10, height: 10)
                            VStack(alignment: .leading, spacing: 1) {
                                Text(mailbox.title).lineLimit(1)
                                Text(subtitle(mailbox))
                                    .font(.footnote)
                                    .foregroundStyle(mailbox.status == .authError ? AnyShapeStyle(.red) : AnyShapeStyle(.secondary))
                                    .lineLimit(1)
                            }
                        }
                    }
                    .badge(store.counts.mailboxes[mailbox.id] ?? 0)
                    ForEach(store.folderTree(mailbox: mailbox.id), id: \.folder.id) { entry in
                        let f = entry.folder
                        if f.role == .custom && !f.hidden && f.selectable {
                            NavigationLink(value: Place.folder(f.id)) {
                                Label(f.name, systemImage: "folder")
                                    .padding(.leading, CGFloat(entry.depth) * 14)
                            }
                            .badge(f.unreadCount)
                        }
                    }
                }
            }

            if !store.tags.isEmpty {
                Section("Tags") {
                    ForEach(store.tags) { tag in
                        NavigationLink(value: Place.tag(tag.id)) {
                            Label {
                                Text(tag.name)
                            } icon: {
                                Image(systemName: "tag.fill").foregroundStyle(Color(hex: tag.color))
                            }
                        }
                        .badge(store.counts.tags[tag.id]?.unread ?? 0)
                    }
                }
            }
        }
        .listStyle(.insetGrouped)
        .navigationTitle("Mailboxes")
        .refreshable { await model.refresh() }
        .toolbar {
            ToolbarItem(placement: .topBarLeading) {
                Button("Settings", systemImage: "gearshape") { model.showingSettings = true }
            }
            ToolbarItem(placement: .primaryAction) {
                Button("New Message", systemImage: "square.and.pencil") { model.compose() }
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
        case .authError: m.statusMessage ?? "Sign in again"
        case .degraded: m.statusMessage ?? "Having trouble connecting"
        case .backfilling: "Downloading \(Int(m.backfillProgress * 100)) %"
        case .connecting: "Connecting…"
        case .paused: "Paused"
        default: m.providerLabel
        }
    }

    private func row(_ place: Place, _ title: String, _ symbol: String, count: Int) -> some View {
        NavigationLink(value: place) {
            Label(title, systemImage: symbol)
        }
        .badge(count)
    }
}
