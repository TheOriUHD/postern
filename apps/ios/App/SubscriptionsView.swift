import PosternKit
import SwiftUI

/// Mailboxes ▸ Subscriptions: every mailing list and newsletter, how much it sent lately and
/// when. Swipe a row to archive all from it or block it; Select to act on several at once.
struct SubscriptionsView: View {
    let model: MailModel
    @Environment(\.dismiss) private var dismiss
    @State private var subs: [Subscription] = []
    @State private var loading = true
    @State private var error: String?
    @State private var query = ""
    @State private var filter: Filter = .all
    @State private var selection: Set<String> = []
    @State private var editMode: EditMode = .inactive
    @State private var asking: [Subscription]?
    @State private var busy = false

    enum Filter: Hashable { case all, active, unsubscribed }

    private var store: MailStore { model.store }
    private var rows: [Subscription] {
        subs.filter { s in s.matches(query) && (filter == .all || (filter == .unsubscribed) == (s.unsubscribedAt != nil)) }
    }
    private var picked: [Subscription] { subs.filter { selection.contains($0.id) } }

    var body: some View {
        NavigationStack {
            content
                .navigationTitle("Subscriptions")
                .navigationBarTitleDisplayMode(.inline)
                .searchable(text: $query, prompt: Text("Search Subscriptions"))
                .environment(\.editMode, $editMode)
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) {
                        Button("Done") { dismiss() }
                    }
                    ToolbarItemGroup(placement: .primaryAction) {
                        Menu {
                            Picker("Show", selection: $filter) {
                                Text("All").tag(Filter.all)
                                Text("Still Subscribed").tag(Filter.active)
                                Text("Unsubscribed").tag(Filter.unsubscribed)
                            }
                        } label: {
                            Label("Show", systemImage: "line.3.horizontal.decrease.circle")
                        }
                        Button(editMode.isEditing ? String(localized: "Cancel") : String(localized: "Select")) {
                            withAnimation {
                                editMode = editMode.isEditing ? .inactive : .active
                                selection = []
                            }
                        }
                        .disabled(subs.isEmpty)
                    }
                    if editMode.isEditing {
                        ToolbarItemGroup(placement: .bottomBar) {
                            Button("Unsubscribe") { asking = picked }
                                .disabled(picked.allSatisfy { !$0.canUnsubscribe } || busy)
                            Spacer()
                            Button("Archive All") { archive(picked) }
                                .disabled(picked.allSatisfy { $0.inboxThreadIds.isEmpty })
                            Spacer()
                            Button("Block", role: .destructive) { block(picked) }
                                .disabled(picked.allSatisfy(\.blocked))
                        }
                    }
                }
                .task { await load() }
                .refreshable { await load() }
                // After Undo (or mail moved elsewhere) the counts are read again.
                .onChange(of: model.store.counts) { Task { await load() } }
                .confirmationDialog(askTitle, isPresented: Binding(get: { asking != nil }, set: { if !$0 { asking = nil } }), titleVisibility: .visible, presenting: asking) { list in
                    Button("Unsubscribe and Archive") { run(list, archive: true) }
                    Button("Unsubscribe") { run(list, archive: false) }
                    Button("Cancel", role: .cancel) {}
                } message: { _ in
                    Text("The sender is asked to stop. Postern sends the request itself, by web or by email, from the mailbox the mail arrived at.")
                }
        }
    }

    @ViewBuilder
    private var content: some View {
        if loading && subs.isEmpty {
            ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
        } else if let error, subs.isEmpty {
            ContentUnavailableView {
                Label("Couldn’t load your subscriptions", systemImage: "exclamationmark.triangle")
            } description: {
                Text(error)
            } actions: {
                Button("Try Again") { Task { await load() } }
            }
        } else if subs.isEmpty {
            ContentUnavailableView("No mailing lists or newsletters in the last year.", systemImage: "newspaper")
        } else if rows.isEmpty && query.isEmpty {
            // Nothing passes the "Show" filter: that is no failed search.
            ContentUnavailableView(filter == .unsubscribed ? String(localized: "Nothing unsubscribed yet") : String(localized: "No subscriptions left"),
                                   systemImage: "newspaper")
        } else if rows.isEmpty {
            ContentUnavailableView.search(text: query)
        } else {
            List(selection: $selection) {
                Section {
                    ForEach(rows) { s in
                        row(s)
                            .tag(s.id)
                            .swipeActions(edge: .trailing) {
                                if !s.blocked {
                                    Button("Block", systemImage: "hand.raised") { block([s]) }.tint(.red)
                                }
                                if !s.inboxThreadIds.isEmpty {
                                    Button("Archive All", systemImage: "archivebox") { archive([s]) }.tint(.indigo)
                                }
                            }
                            .swipeActions(edge: .leading) {
                                if s.canUnsubscribe {
                                    Button("Unsubscribe", systemImage: "envelope.badge.shield.half.filled") { asking = [s] }.tint(.orange)
                                }
                            }
                            .contextMenu {
                                Button("Unsubscribe…", systemImage: "envelope.badge.shield.half.filled") { asking = [s] }.disabled(!s.canUnsubscribe)
                                Button("Archive All", systemImage: "archivebox") { archive([s]) }.disabled(s.inboxThreadIds.isEmpty)
                                Button("Block", systemImage: "hand.raised", role: .destructive) { block([s]) }.disabled(s.blocked)
                            }
                    }
                } footer: {
                    Text("Mailing lists and newsletters that wrote to you in the last year, the busiest first.")
                }
            }
            .listStyle(.insetGrouped)
        }
    }

    private func row(_ s: Subscription) -> some View {
        VStack(alignment: .leading, spacing: 3) {
            HStack(spacing: 6) {
                Text(s.displayName).font(.body.weight(.semibold)).lineLimit(1)
                if s.unsubscribedAt != nil { Badge(text: String(localized: "Unsubscribed"), color: .green) }
                if s.blocked { Badge(text: String(localized: "Blocked"), color: .red) }
                Spacer(minLength: 4)
                if !s.inboxThreadIds.isEmpty {
                    Text("\(s.inboxThreadIds.count) in Inbox").font(.footnote).monospacedDigit().foregroundStyle(.secondary)
                }
            }
            Text(s.name.trimmingCharacters(in: .whitespaces).isEmpty ? (s.listId ?? "") : s.email)
                .font(.footnote).foregroundStyle(.secondary).lineLimit(1)
            Text(details(s)).font(.footnote).foregroundStyle(.secondary).lineLimit(2)
        }
        .padding(.vertical, 2)
    }

    private func details(_ s: Subscription) -> String {
        let recent = s.recentCount == 1 ? String(localized: "1 mail in 30 days") : String(localized: "\(s.recentCount) mails in 30 days")
        let last = String(localized: "last \(s.lastDate.formatted(.relative(presentation: .named)))")
        let boxes = s.mailboxIds.compactMap { id in store.mailboxes.first { $0.id == id }?.email }.joined(separator: ", ")
        return [recent, last, boxes].filter { !$0.isEmpty }.joined(separator: " · ")
    }

    private var askTitle: String {
        guard let list = asking else { return "" }
        return list.count == 1 ? String(localized: "Unsubscribe from \(list[0].displayName)?") : String(localized: "Unsubscribe from \(list.count) lists?")
    }

    private func load() async {
        loading = true
        defer { loading = false }
        do {
            subs = try await store.api.subscriptions()
            error = nil
        } catch {
            self.error = error.localizedDescription
        }
    }

    private func archive(_ list: [Subscription]) {
        model.archiveAll(from: list)
        let ids = Set(list.map(\.id))
        for i in subs.indices where ids.contains(subs[i].id) { subs[i].inboxThreadIds = [] }
        leaveSelection()
    }

    private func block(_ list: [Subscription]) {
        model.block(list)
        let ids = Set(list.map(\.id))
        for i in subs.indices where ids.contains(subs[i].id) { subs[i].blocked = true }
        leaveSelection()
    }

    private func run(_ list: [Subscription], archive: Bool) {
        busy = true
        Task {
            let done = await model.unsubscribe(list, andArchive: archive)
            let now = Date()
            for i in subs.indices where done.contains(subs[i].id) {
                subs[i].unsubscribedAt = now
                if archive { subs[i].inboxThreadIds = [] }
            }
            busy = false
            leaveSelection()
        }
    }

    private func leaveSelection() {
        selection = []
        withAnimation { editMode = .inactive }
    }
}

/// A small coloured label after a list's name.
private struct Badge: View {
    let text: String
    let color: Color

    var body: some View {
        Text(text)
            .font(.caption2.weight(.semibold))
            .padding(.horizontal, 6)
            .padding(.vertical, 2)
            .foregroundStyle(color)
            .background(color.opacity(0.15), in: Capsule())
    }
}
