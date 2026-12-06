import PosternKit
import SwiftUI

/// The middle column: conversations of the current place, newest first, paged as you scroll.
struct ThreadListView: View {
    @Bindable var model: WindowModel

    var body: some View {
        let list = model.list
        Group {
            if !list.loaded {
                ProgressView()
                    .controlSize(.small)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if let error = list.error, list.threads.isEmpty {
                ContentUnavailableView {
                    Label("Couldn't Load Conversations", systemImage: "exclamationmark.triangle")
                } description: {
                    Text(error)
                } actions: {
                    Button("Try Again") { Task { await list.load() } }
                }
            } else if list.threads.isEmpty {
                emptyState
            } else {
                threadList(list)
            }
        }
        .safeAreaInset(edge: .top, spacing: 0) {
            if model.showsSplitPicker {
                SplitPicker(model: model)
            }
        }
        .navigationTitle(model.title)
        .navigationSubtitle(model.subtitle)
        .navigationSplitViewColumnWidth(min: 280, ideal: 360, max: 520)
    }

    private func threadList(_ list: ThreadListStore) -> some View {
        List(selection: $model.selection) {
            ForEach(list.threads) { t in
                ThreadRow(thread: t, store: model.store)
                    .tag(t.id)
                    .listRowSeparator(.visible)
            }
            if list.hasMore {
                HStack {
                    Spacer()
                    ProgressView().controlSize(.small)
                    Spacer()
                }
                .listRowSeparator(.hidden)
                .onAppear { Task { await list.loadMore() } }
            }
        }
        .listStyle(.inset)
        // Rows are all this tall; a row inserted by a live update must not start out shorter.
        .environment(\.defaultMinListRowHeight, ThreadRow.height)
        .contextMenu(forSelectionType: ID.self) { ids in
            contextMenu(ids)
        } primaryAction: { ids in
            model.selection = ids
        }
        .onDeleteCommand {
            if model.canTrash { model.trash() }
        }
    }

    @ViewBuilder
    private func contextMenu(_ ids: Set<ID>) -> some View {
        if !ids.isEmpty {
            let threads = model.list.threads.filter { ids.contains($0.id) }
            let unread = threads.contains { $0.isUnread }
            let flagged = !threads.isEmpty && threads.allSatisfy(\.flagged)
            Button(unread ? "Mark as Read" : "Mark as Unread", systemImage: unread ? "envelope.open" : "envelope.badge") { model.toggleRead(ids) }
            Button(flagged ? "Unflag" : "Flag", systemImage: flagged ? "flag.slash" : "flag") { model.toggleFlag(ids) }
            Divider()
            if model.canArchiveView {
                Button("Archive", systemImage: "archivebox") { model.archive(ids) }
            }
            if model.query.view != "trash" {
                Button("Move to Trash", systemImage: "trash") { model.trash(ids) }
            }
        }
    }

    @ViewBuilder
    private var emptyState: some View {
        if model.activeSearch != nil {
            ContentUnavailableView.search(text: model.activeSearch ?? "")
        } else if model.query.view == "inbox" {
            ContentUnavailableView {
                Label("Inbox Zero", systemImage: "tray")
            } description: {
                Text("Nothing waiting for you here.")
            }
        } else {
            ContentUnavailableView {
                Label("No Conversations", systemImage: "tray")
            } description: {
                Text("There’s nothing in \(model.title).")
            }
        }
    }
}

/// People · Notifications · Newsletters, when the account splits its inbox.
private struct SplitPicker: View {
    @Bindable var model: WindowModel

    var body: some View {
        Picker("Section", selection: $model.split) {
            Text("All").tag(String?.none)
            Text("People").tag(String?.some("people"))
            Text("Notifications").tag(String?.some("notifications"))
            Text("Newsletters").tag(String?.some("newsletters"))
        }
        .pickerStyle(.segmented)
        .labelsHidden()
        .controlSize(.small)
        .padding(.horizontal, 12)
        .padding(.vertical, 6)
        .background(.bar)
    }
}

/// One conversation: mailbox colour marker, unread dot, sender, date, subject and preview.
struct ThreadRow: View {
    static let height: CGFloat = 74

    let thread: ThreadSummary
    let store: MailStore
    var showsMailbox = true

    var body: some View {
        HStack(alignment: .top, spacing: 0) {
            marker
            VStack(alignment: .leading, spacing: 2) {
                HStack(alignment: .firstTextBaseline, spacing: 6) {
                    Text(senders)
                        .font(.body.weight(thread.isUnread ? .semibold : .regular))
                        .lineLimit(1)
                    if thread.messageCount > 1 {
                        Text("\(thread.messageCount)")
                            .font(.caption.weight(.medium))
                            .monospacedDigit()
                            .foregroundStyle(.secondary)
                    }
                    Spacer(minLength: 4)
                    statusIcons
                    Text(MailDate.short(thread.lastMessageAt))
                        .font(.callout)
                        .monospacedDigit()
                        .foregroundStyle(.secondary)
                        .fixedSize()
                }
                Text(thread.subject.isEmpty ? String(localized: "(No Subject)") : thread.subject)
                    .font(.callout.weight(thread.isUnread ? .medium : .regular))
                    .lineLimit(1)
                // Every row has the same height (two preview lines reserved), as in Mail: rows
                // inserted by live updates then never need a height the table has not measured.
                Text(thread.snippet.isEmpty ? " " : thread.snippet)
                    .font(.callout)
                    .foregroundStyle(.secondary)
                    .lineLimit(2, reservesSpace: true)
            }
        }
        .padding(.vertical, 5)
        .accessibilityElement(children: .combine)
        .accessibilityLabel(accessibilityText)
    }

    /// Colour bar of the mailbox (or mailboxes) the conversation lives in, then the unread dot.
    private var marker: some View {
        HStack(alignment: .top, spacing: 5) {
            VStack(spacing: 2) {
                ForEach(markerColors.indices, id: \.self) { i in
                    RoundedRectangle(cornerRadius: 1.5).fill(markerColors[i])
                }
            }
            .frame(width: 3)
            .padding(.vertical, 2)
            .opacity(showsMailbox ? 1 : 0)
            Circle()
                .fill(thread.isUnread ? Color.accentColor : .clear)
                .frame(width: 8, height: 8)
                .padding(.top, 5)
        }
        .frame(width: 22, alignment: .leading)
        .padding(.trailing, 2)
    }

    private var markerColors: [Color] {
        let colors = thread.mailboxIds.prefix(3).compactMap { store.mailbox($0)?.swiftColor }
        return colors.isEmpty ? [Color.secondary.opacity(0.3)] : colors
    }

    @ViewBuilder
    private var statusIcons: some View {
        HStack(spacing: 4) {
            if thread.pinned { Image(systemName: "pin.fill").foregroundStyle(.secondary) }
            if thread.snoozedUntil != nil { Image(systemName: "clock").foregroundStyle(.secondary) }
            if thread.hasAttachments { Image(systemName: "paperclip").foregroundStyle(.secondary) }
            if thread.draftCount > 0 { Image(systemName: "pencil").foregroundStyle(.red) }
            if thread.flagged { Image(systemName: "flag.fill").foregroundStyle(.orange) }
        }
        .font(.caption)
        .imageScale(.medium)
    }

    /// "Alex Rivera" for one sender, "Alex, Sam, Jordan" for a conversation.
    private var senders: String {
        let people = thread.participants.isEmpty ? [thread.lastFrom] : thread.participants
        if people.count == 1 { return people[0].displayName }
        var seen = Set<String>()
        let names = people.reversed().compactMap { a -> String? in
            guard seen.insert(a.email.lowercased()).inserted else { return nil }
            let first = a.name?.split(separator: " ").first.map(String.init)
            return first ?? String(a.email.split(separator: "@").first ?? "")
        }
        return names.prefix(3).joined(separator: ", ")
    }

    private var accessibilityText: String {
        var parts: [String] = []
        if thread.isUnread { parts.append(String(localized: "Unread")) }
        if thread.flagged { parts.append(String(localized: "Flagged")) }
        parts.append(senders)
        parts.append(thread.subject)
        parts.append(MailDate.short(thread.lastMessageAt))
        parts.append(thread.snippet)
        return parts.joined(separator: ", ")
    }
}
