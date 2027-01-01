import PosternKit
import SwiftUI

/// Mailbox ▸ Subscriptions…: every mailing list and newsletter, how much it sent lately and when.
/// Select one or several (⌘-click, ⇧-click, ⌘A) and Unsubscribe, Unsubscribe and Archive,
/// Archive All or Block; the same actions are in each row's context menu.
struct SubscriptionsSheet: View {
    let model: WindowModel
    @Environment(\.dismiss) private var dismiss
    @State private var subs: [Subscription] = []
    @State private var loading = true
    @State private var error: String?
    @State private var query = ""
    @State private var filter: Filter = .all
    @State private var selection: Set<String> = []
    @State private var asking: [Subscription]?
    @State private var busy = false

    enum Filter: Hashable { case all, active, unsubscribed }

    private var store: MailStore { model.store }

    private var rows: [Subscription] {
        subs.filter { s in
            s.matches(query) && (filter == .all || (filter == .unsubscribed) == (s.unsubscribedAt != nil))
        }
    }

    private var picked: [Subscription] { subs.filter { selection.contains($0.id) } }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            VStack(alignment: .leading, spacing: 4) {
                Text("Subscriptions").font(.title2.weight(.semibold))
                Text("Mailing lists and newsletters that wrote to you in the last year, the busiest first.")
                    .foregroundStyle(.secondary)
            }
            .padding([.horizontal, .top], 20)
            .padding(.bottom, 12)

            HStack {
                TextField("Search Subscriptions", text: $query)
                    .textFieldStyle(.roundedBorder)
                    .frame(maxWidth: 260)
                Spacer()
                Picker("Show", selection: $filter) {
                    Text("All").tag(Filter.all)
                    Text("Still Subscribed").tag(Filter.active)
                    Text("Unsubscribed").tag(Filter.unsubscribed)
                }
                .pickerStyle(.segmented)
                .labelsHidden()
                .fixedSize()
            }
            .padding(.horizontal, 20)
            .padding(.bottom, 10)

            content
                .frame(minHeight: 320)

            Divider()
            HStack(spacing: 8) {
                Text(selection.isEmpty ? String(localized: "Select lists to act on several at once.") : String(localized: "\(picked.count) selected"))
                    .font(.callout)
                    .foregroundStyle(.secondary)
                Spacer()
                if busy { ProgressView().controlSize(.small) }
                Button("Unsubscribe…") { asking = picked }
                    .disabled(picked.allSatisfy { !$0.canUnsubscribe } || busy)
                Button("Archive All") { model.archiveAll(from: picked); markArchived(picked) }
                    .disabled(picked.allSatisfy { $0.inboxThreadIds.isEmpty })
                Button("Block") { model.block(picked); markBlocked(picked) }
                    .disabled(picked.allSatisfy(\.blocked))
                Button("Done") { dismiss() }
                    .keyboardShortcut(.defaultAction)
            }
            .padding(16)
        }
        .frame(minWidth: 720, idealWidth: 780, minHeight: 520, idealHeight: 600)
        .task { await load() }
        .confirmationDialog(askTitle, isPresented: Binding(get: { asking != nil }, set: { if !$0 { asking = nil } }), presenting: asking) { list in
            Button("Unsubscribe and Archive") { run(list, archive: true) }
            Button("Unsubscribe") { run(list, archive: false) }
            Button("Cancel", role: .cancel) {}
        } message: { list in
            let n = list.filter(\.canUnsubscribe).count
            Text(n < list.count
                ? String(localized: "The sender is asked to stop. Postern sends the request itself, by web or by email, from the mailbox the mail arrived at. \(list.count - n) of them offer no way to unsubscribe.")
                : String(localized: "The sender is asked to stop. Postern sends the request itself, by web or by email, from the mailbox the mail arrived at."))
        }
    }

    @ViewBuilder
    private var content: some View {
        if loading && subs.isEmpty {
            ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
        } else if let error, subs.isEmpty {
            ContentUnavailableView {
                Label("Couldn't load your subscriptions", systemImage: "exclamationmark.triangle")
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
                ForEach(rows) { s in
                    row(s)
                        .tag(s.id)
                        .contextMenu { menu(for: s) }
                }
            }
            .listStyle(.inset(alternatesRowBackgrounds: true))
        }
    }

    private func row(_ s: Subscription) -> some View {
        HStack(alignment: .top, spacing: 12) {
            Image(systemName: s.unsubscribedAt != nil ? "envelope.badge.shield.half.filled" : "newspaper")
                .foregroundStyle(.secondary)
                .frame(width: 18)
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 6) {
                    Text(s.displayName).font(.body.weight(.medium)).lineLimit(1)
                    if s.unsubscribedAt != nil { MailChip(text: String(localized: "Unsubscribed"), color: .green, symbol: "checkmark") }
                    if s.blocked { MailChip(text: String(localized: "Blocked"), color: .red, symbol: "hand.raised.fill") }
                }
                Text(s.name.trimmingCharacters(in: .whitespaces).isEmpty ? (s.listId ?? "") : s.email)
                    .font(.callout).foregroundStyle(.secondary).lineLimit(1)
                Text(details(s)).font(.callout).foregroundStyle(.secondary).lineLimit(1)
            }
            Spacer(minLength: 8)
            if !s.inboxThreadIds.isEmpty {
                Text("\(s.inboxThreadIds.count) in Inbox")
                    .font(.callout).monospacedDigit().foregroundStyle(.secondary)
            }
        }
        .padding(.vertical, 3)
        .help(s.canUnsubscribe ? "" : String(localized: "This sender offers no way to unsubscribe. Block it instead."))
    }

    @ViewBuilder
    private func menu(for s: Subscription) -> some View {
        // A right-click on a selected row acts on the whole selection, as in Mail.
        let list = selection.contains(s.id) ? picked : [s]
        Button("Unsubscribe…") { asking = list }.disabled(list.allSatisfy { !$0.canUnsubscribe })
        Button("Archive All") { model.archiveAll(from: list); markArchived(list) }.disabled(list.allSatisfy { $0.inboxThreadIds.isEmpty })
        Button("Block") { model.block(list); markBlocked(list) }.disabled(list.allSatisfy(\.blocked))
    }

    private func details(_ s: Subscription) -> String {
        let recent = s.recentCount == 1 ? String(localized: "1 mail in 30 days") : String(localized: "\(s.recentCount) mails in 30 days")
        let last = String(localized: "last \(MailDate.short(s.lastDate))")
        let boxes = s.mailboxIds.compactMap { store.mailbox($0)?.email }.joined(separator: ", ")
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

    private func run(_ list: [Subscription], archive: Bool) {
        busy = true
        Task {
            let done = await model.unsubscribe(list, andArchive: archive)
            let now = Date()
            for i in subs.indices where done.contains(subs[i].id) { subs[i].unsubscribedAt = now }
            if archive { markArchived(list) }
            selection = []
            busy = false
        }
    }

    private func markArchived(_ list: [Subscription]) {
        let ids = Set(list.map(\.id))
        for i in subs.indices where ids.contains(subs[i].id) { subs[i].inboxThreadIds = [] }
    }

    private func markBlocked(_ list: [Subscription]) {
        let ids = Set(list.map(\.id))
        for i in subs.indices where ids.contains(subs[i].id) { subs[i].blocked = true }
    }
}
