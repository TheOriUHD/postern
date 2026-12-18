import SwiftUI

/// The unified Inbox, in the Hub's order. Crown scrolls, pull refreshes, rows swipe.
struct InboxView: View {
    private let model = AppModel.shared
    @State private var actionsFor: ThreadSummary?
    @State private var snoozing: ThreadSummary?

    var body: some View {
        List {
            if model.connection == .offline && !model.inbox.threads.isEmpty {
                OfflineRow()
            }
            ForEach(model.inbox.threads) { t in
                NavigationLink(value: t) {
                    ThreadRow(thread: t)
                }
                .swipeActions(edge: .trailing, allowsFullSwipe: true) {
                    if let action = model.settings.swipeLeft.threadAction {
                        swipeButton(action, t)
                    }
                    Button {
                        actionsFor = t
                    } label: {
                        Label(String(localized: "More"), systemImage: "ellipsis")
                    }
                    .tint(.gray)
                }
                .swipeActions(edge: .leading, allowsFullSwipe: true) {
                    if let action = model.settings.swipeRight.threadAction {
                        swipeButton(action, t)
                    }
                }
            }
            footer
        }
        .navigationTitle(String(localized: "Inbox"))
        .refreshable { await model.refresh() }
        .overlay { emptyState }
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                NavigationLink(value: AppPlace.search) {
                    Image(systemName: "magnifyingglass")
                        .accessibilityLabel(String(localized: "Search"))
                }
            }
        }
        .sheet(item: $actionsFor) { t in
            ThreadActionsView(thread: t)
        }
        .sheet(item: $snoozing) { t in
            NavigationStack { SnoozeView(thread: t) }
        }
    }

    @ViewBuilder
    private func swipeButton(_ action: ThreadAction, _ t: ThreadSummary) -> some View {
        Button(role: action == .trash ? .destructive : nil) {
            if action == .snooze { snoozing = t } else { model.perform(action, on: t) }
        } label: {
            Label(action.title(for: t), systemImage: action.symbol(for: t))
        }
        .tint(tint(action))
    }

    private func tint(_ a: ThreadAction) -> Color {
        switch a {
        case .archive: .indigo
        case .trash: .red
        case .toggleRead: .blue
        case .toggleStar: .yellow
        case .snooze: .purple
        case .reply: .accentColor
        }
    }

    @ViewBuilder
    private var footer: some View {
        if model.inbox.hasMore {
            HStack {
                Spacer()
                ProgressView()
                Spacer()
            }
            .listRowBackground(Color.clear)
            .task(id: model.inbox.threads.count) { await model.loadMore() }
        } else if !model.inbox.threads.isEmpty, let updated = model.lastUpdated {
            Text(footerText(updated))
                .font(.footnote)
                .foregroundStyle(.secondary)
                .frame(maxWidth: .infinity)
                .multilineTextAlignment(.center)
                .listRowBackground(Color.clear)
        }
    }

    private func footerText(_ updated: Date) -> String {
        let time = updated.formatted(date: .omitted, time: .shortened)
        if case .online(.phone) = model.connection { return String(localized: "Updated \(time) through your iPhone") }
        return String(localized: "Updated \(time)")
    }

    @ViewBuilder
    private var emptyState: some View {
        if model.inbox.threads.isEmpty {
            if !model.hasLoaded {
                ProgressView()
            } else if model.locked {
                ContentUnavailableView {
                    Label(String(localized: "Mail Locked"), systemImage: "lock.fill")
                } description: {
                    Text(String(localized: "Open Postern on your iPhone to unlock your mail."))
                } actions: {
                    Button(String(localized: "Try Again")) { Task { await model.refresh() } }
                }
            } else if model.connection == .offline {
                ContentUnavailableView {
                    Label(String(localized: "Can't Reach Your Hub"), systemImage: "wifi.exclamationmark")
                } description: {
                    Text(model.phoneReachable ? String(localized: "Neither this watch nor your iPhone can reach it right now.") : String(localized: "Check the watch's connection, or bring your iPhone closer."))
                } actions: {
                    Button(String(localized: "Try Again")) { Task { await model.refresh() } }
                }
            } else {
                ContentUnavailableView(String(localized: "No Mail"), systemImage: "tray", description: Text(String(localized: "Your Inbox is empty.")))
            }
        }
    }
}

/// "Offline": the list is what the watch saw last.
private struct OfflineRow: View {
    private let model = AppModel.shared

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            Label(String(localized: "Offline"), systemImage: "wifi.slash")
                .font(.footnote.weight(.semibold))
            if let updated = model.lastUpdated {
                Text(String(localized: "Mail from \(updated.formatted(date: .omitted, time: .shortened))"))
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            }
        }
        .listRowBackground(Color.clear)
        .accessibilityElement(children: .combine)
    }
}

/// One conversation in a list: who wrote, when, the subject and the start of the text.
struct ThreadRow: View {
    let thread: ThreadSummary
    private let model = AppModel.shared

    var body: some View {
        HStack(alignment: .top, spacing: 5) {
            if model.showsMailboxColors {
                Capsule()
                    .fill(model.mailbox(thread.mailboxIds.first).flatMap { Color(hex: $0.color) } ?? .clear)
                    .frame(width: 3)
                    .padding(.vertical, 2)
                    .accessibilityHidden(true)
            }
            Circle()
                .fill(thread.isUnread ? Color.accentColor : .clear)
                .frame(width: 7, height: 7)
                .padding(.top, 6)
            VStack(alignment: .leading, spacing: 1) {
                HStack(alignment: .firstTextBaseline, spacing: 4) {
                    // A first name says more than "Kwame M…" when the whole name has no room.
                    let who = MailFormat.senders(thread, me: model.me)
                    ViewThatFits(in: .horizontal) {
                        Text(who).lineLimit(1)
                        Text(PersonName.short(who)).lineLimit(1)
                    }
                    .font(.headline)
                    Spacer(minLength: 2)
                    if thread.flagged {
                        Image(systemName: "star.fill")
                            .font(.system(size: 10))
                            .foregroundStyle(.yellow)
                            .accessibilityLabel(String(localized: "Starred"))
                    }
                    Text(MailFormat.rowDate(thread.lastMessageAt))
                        .font(.caption2)
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                        .layoutPriority(1)
                }
                Text(MailFormat.subject(thread.subject))
                    .font(.subheadline)
                    .lineLimit(1)
                let snippet = MailFormat.preview(snippet: thread.snippet, subject: thread.subject)
                if !snippet.isEmpty {
                    Text(snippet)
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                        .lineLimit(2)
                }
            }
        }
        .padding(.vertical, 3)
        .fixedSize(horizontal: false, vertical: true)
        .accessibilityElement(children: .combine)
        .accessibilityLabel(accessibilityText)
    }

    private var accessibilityText: String {
        var parts: [String] = []
        if thread.isUnread { parts.append(String(localized: "Unread")) }
        parts.append(MailFormat.senders(thread, me: model.me))
        parts.append(MailFormat.subject(thread.subject))
        parts.append(MailFormat.rowDate(thread.lastMessageAt))
        if thread.flagged { parts.append(String(localized: "Starred")) }
        return parts.joined(separator: ", ")
    }
}

extension Color {
    init?(hex: String) {
        guard let c = HexColor.rgb(hex) else { return nil }
        self.init(red: c.r, green: c.g, blue: c.b)
    }
}
