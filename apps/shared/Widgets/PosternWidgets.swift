import AppIntents
import PosternShared
import SwiftUI
import WidgetKit

/// Postern's widgets on iPhone, iPad and the Mac: unread count (Home and Lock Screen), the Inbox
/// with Archive and Read buttons, VIPs, a "New Message" control and the send countdown. They read
/// the snapshot the app writes into the App Group; the app reloads them when the mail changes.
@main
struct PosternWidgets: WidgetBundle {
    var body: some Widget {
        UnreadWidget()
        InboxWidget()
        VIPWidget()
        #if os(iOS)
        NewMessageControl()
        SendLiveActivity()
        #endif
    }
}

// MARK: - Timeline

struct MailEntry: TimelineEntry {
    let date: Date
    let snapshot: SharedSnapshot
    /// nil: every mailbox.
    let mailbox: String?
    let mailboxTitle: String?

    var unread: Int { snapshot.unread(mailbox: mailbox) }

    static let preview = MailEntry(date: Date(), snapshot: .preview, mailbox: nil, mailboxTitle: nil)
}

struct MailProvider: AppIntentTimelineProvider {
    func placeholder(in context: Context) -> MailEntry { .preview }

    func snapshot(for configuration: MailboxWidgetConfiguration, in context: Context) async -> MailEntry {
        context.isPreview && !SharedSnapshotStore.read().signedIn ? .preview : entry(configuration)
    }

    func timeline(for configuration: MailboxWidgetConfiguration, in context: Context) async -> Timeline<MailEntry> {
        // The app reloads the widgets whenever mail changes; ask again in an hour regardless.
        Timeline(entries: [entry(configuration)], policy: .after(Date().addingTimeInterval(3600)))
    }

    private func entry(_ c: MailboxWidgetConfiguration) -> MailEntry {
        let s = SharedSnapshotStore.read()
        let id = c.mailbox?.id
        return MailEntry(date: Date(), snapshot: s, mailbox: id, mailboxTitle: id.flatMap { m in s.mailboxes.first { $0.id == m }?.title })
    }
}

extension SharedSnapshot {
    static let preview = SharedSnapshot(updatedAt: Date(), signedIn: true, demo: true, inboxUnread: 4, mailboxes: [], inbox: [
        SharedThread(id: "p1", subject: String(localized: "Lunch on Friday?"), senderName: "Ada Lovelace", senderEmail: "ada@example.com",
                     snippet: String(localized: "Shall we try the new place by the river?"), date: Date().addingTimeInterval(-600),
                     unread: true, vip: true, flagged: false, mailboxIds: []),
        SharedThread(id: "p2", subject: String(localized: "Your order has shipped"), senderName: "Shop", senderEmail: "shop@example.com",
                     snippet: String(localized: "It arrives on Thursday."), date: Date().addingTimeInterval(-3600),
                     unread: true, vip: false, flagged: false, mailboxIds: []),
        SharedThread(id: "p3", subject: String(localized: "Notes from today"), senderName: "Grace Hopper", senderEmail: "grace@example.com",
                     snippet: String(localized: "Here is what we agreed on."), date: Date().addingTimeInterval(-7200),
                     unread: false, vip: true, flagged: true, mailboxIds: []),
    ])
}

// MARK: - Unread

struct UnreadWidget: Widget {
    var body: some WidgetConfiguration {
        AppIntentConfiguration(kind: "app.postern.unread", intent: MailboxWidgetConfiguration.self, provider: MailProvider()) { entry in
            UnreadView(entry: entry)
                .containerBackground(.fill.tertiary, for: .widget)
                .widgetURL(PosternLink.place(entry.mailbox.map { "mailbox:\($0)" } ?? "inbox").url)
        }
        .configurationDisplayName("Unread")
        .description("How many conversations in your Inbox are unread.")
        .supportedFamilies(Self.families)
    }

    static var families: [WidgetFamily] {
        #if os(iOS)
        [.systemSmall, .accessoryCircular, .accessoryRectangular, .accessoryInline]
        #else
        [.systemSmall]
        #endif
    }
}

struct UnreadView: View {
    let entry: MailEntry
    @Environment(\.widgetFamily) private var family

    private var title: String { entry.mailboxTitle ?? String(localized: "Inbox") }

    var body: some View {
        if !entry.snapshot.signedIn {
            SignedOutView(compact: family != .systemSmall)
        } else {
            switch family {
            #if os(iOS)
            case .accessoryCircular:
                ZStack {
                    AccessoryWidgetBackground()
                    VStack(spacing: 0) {
                        Image(systemName: "envelope.fill").font(.caption)
                        Text(entry.unread, format: .number).font(.title3.weight(.semibold)).minimumScaleFactor(0.5)
                    }
                }
                .accessibilityLabel(Text("\(entry.unread) unread"))
            case .accessoryInline:
                Label("\(entry.unread) unread", systemImage: "envelope")
            case .accessoryRectangular:
                VStack(alignment: .leading, spacing: 2) {
                    Label(title, systemImage: "envelope.fill").font(.headline).widgetAccentable()
                    Text("\(entry.unread) unread").font(.body)
                    if let t = entry.snapshot.threads(mailbox: entry.mailbox).first(where: \.unread), !entry.snapshot.contentHidden {
                        Text(t.senderName).font(.caption).lineLimit(1).privacySensitive()
                    }
                }
            #endif
            default:
                VStack(alignment: .leading, spacing: 4) {
                    HStack {
                        Image(systemName: "envelope.fill").foregroundStyle(.tint)
                        Spacer()
                        if entry.snapshot.demo { Text("Demo").font(.caption2).foregroundStyle(.secondary) }
                    }
                    Spacer(minLength: 0)
                    Text(entry.unread, format: .number)
                        .font(.system(size: 44, weight: .semibold, design: .rounded))
                        .minimumScaleFactor(0.5)
                        .contentTransition(.numericText())
                    Text(entry.unread == 1 ? String(localized: "unread conversation") : String(localized: "unread conversations"))
                        .font(.caption)
                        .foregroundStyle(.secondary)
                    Text(title).font(.caption.weight(.medium)).lineLimit(1)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
        }
    }
}

// MARK: - Inbox and VIPs

struct InboxWidget: Widget {
    var body: some WidgetConfiguration {
        AppIntentConfiguration(kind: "app.postern.inbox", intent: MailboxWidgetConfiguration.self, provider: MailProvider()) { entry in
            ThreadsView(entry: entry, vipOnly: false)
                .containerBackground(.fill.tertiary, for: .widget)
        }
        .configurationDisplayName("Inbox")
        .description("Your newest mail, with Archive and Read buttons.")
        .supportedFamilies(Self.families)
    }

    static var families: [WidgetFamily] {
        #if os(iOS)
        [.systemMedium, .systemLarge, .systemExtraLarge]
        #else
        [.systemMedium, .systemLarge, .systemExtraLarge]
        #endif
    }
}

struct VIPWidget: Widget {
    var body: some WidgetConfiguration {
        AppIntentConfiguration(kind: "app.postern.vip", intent: MailboxWidgetConfiguration.self, provider: MailProvider()) { entry in
            ThreadsView(entry: entry, vipOnly: true)
                .containerBackground(.fill.tertiary, for: .widget)
        }
        .configurationDisplayName("VIPs")
        .description("The newest mail from your VIPs.")
        .supportedFamilies(Self.families)
    }

    static var families: [WidgetFamily] {
        #if os(iOS)
        [.systemMedium, .systemLarge, .accessoryRectangular]
        #else
        [.systemMedium, .systemLarge]
        #endif
    }
}

struct ThreadsView: View {
    let entry: MailEntry
    let vipOnly: Bool
    @Environment(\.widgetFamily) private var family

    private var limit: Int {
        switch family {
        case .systemMedium: 2
        case .systemLarge: 5
        case .systemExtraLarge: 5
        default: 1
        }
    }

    private var title: String {
        vipOnly ? String(localized: "VIPs") : (entry.mailboxTitle ?? String(localized: "Inbox"))
    }

    var body: some View {
        let s = entry.snapshot
        if !s.signedIn {
            SignedOutView(compact: false)
        } else {
            let threads = s.threads(mailbox: entry.mailbox, vipOnly: vipOnly, limit: limit)
            #if os(iOS)
            if family == .accessoryRectangular {
                accessory(threads.first, hidden: s.contentHidden)
            } else {
                list(threads, s)
            }
            #else
            list(threads, s)
            #endif
        }
    }

    #if os(iOS)
    @ViewBuilder
    private func accessory(_ t: SharedThread?, hidden: Bool) -> some View {
        VStack(alignment: .leading, spacing: 1) {
            Label("VIPs", systemImage: "star.fill").font(.headline).widgetAccentable()
            if let t, !hidden {
                Text(t.senderName).font(.body).lineLimit(1).privacySensitive()
                Text(t.subject).font(.caption).lineLimit(1).privacySensitive()
            } else {
                Text("No new mail").font(.caption)
            }
        }
        .widgetURL(t.map { PosternLink.thread(id: $0.id).url } ?? PosternLink.place("inbox").url)
    }
    #endif

    private func list(_ threads: [SharedThread], _ s: SharedSnapshot) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 6) {
                Image(systemName: vipOnly ? "star.fill" : "tray.fill").foregroundStyle(.tint)
                Text(title).font(.headline).lineLimit(1)
                Spacer()
                let n = s.unread(mailbox: entry.mailbox)
                if !vipOnly, n > 0 {
                    Text(n, format: .number).font(.subheadline.weight(.semibold)).foregroundStyle(.secondary)
                }
                Link(destination: PosternLink.compose.url) {
                    Image(systemName: "square.and.pencil").font(.subheadline.weight(.semibold))
                }
                .accessibilityLabel(Text("New Message"))
            }
            if s.contentHidden {
                Spacer()
                Label("Open Postern to see your mail. App Lock is on.", systemImage: "lock.fill")
                    .font(.caption)
                    .foregroundStyle(.secondary)
                Spacer()
            } else if threads.isEmpty {
                Spacer()
                Text(vipOnly ? String(localized: "No mail from your VIPs in the Inbox.") : String(localized: "Inbox zero"))
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                    .frame(maxWidth: .infinity)
                Spacer()
            } else {
                ForEach(threads) { t in
                    ThreadLine(thread: t)
                    if t.id != threads.last?.id { Divider() }
                }
                Spacer(minLength: 0)
            }
        }
    }
}

struct ThreadLine: View {
    let thread: SharedThread

    var body: some View {
        HStack(alignment: .center, spacing: 8) {
            Link(destination: PosternLink.thread(id: thread.id).url) {
                HStack(alignment: .top, spacing: 6) {
                    Circle()
                        .fill(thread.unread ? Color.accentColor : .clear)
                        .frame(width: 7, height: 7)
                        .padding(.top, 5)
                    VStack(alignment: .leading, spacing: 1) {
                        HStack(spacing: 4) {
                            if thread.vip { Image(systemName: "star.fill").font(.caption2).foregroundStyle(.yellow) }
                            Text(thread.senderName).font(.subheadline.weight(thread.unread ? .semibold : .regular)).lineLimit(1)
                            Spacer(minLength: 4)
                            Text(thread.date, format: .relative(presentation: .numeric, unitsStyle: .narrow))
                                .font(.caption2)
                                .foregroundStyle(.secondary)
                        }
                        Text(thread.subject.isEmpty ? String(localized: "(no subject)") : thread.subject)
                            .font(.caption)
                            .lineLimit(1)
                            .foregroundStyle(.secondary)
                    }
                    .privacySensitive()
                }
            }
            Button(intent: MarkConversationReadIntent(ConversationEntity(thread))) {
                Image(systemName: "envelope.open")
            }
            .buttonStyle(.plain)
            .foregroundStyle(.secondary)
            .opacity(thread.unread ? 1 : 0)
            .disabled(!thread.unread)
            .accessibilityLabel(Text("Mark as Read"))
            Button(intent: ArchiveConversationIntent(ConversationEntity(thread))) {
                Image(systemName: "archivebox")
            }
            .buttonStyle(.plain)
            .foregroundStyle(.tint)
            .accessibilityLabel(Text("Archive"))
        }
        .font(.subheadline)
    }
}

struct SignedOutView: View {
    let compact: Bool

    var body: some View {
        if compact {
            Label("Postern", systemImage: "envelope")
        } else {
            VStack(spacing: 6) {
                Image(systemName: "envelope").font(.title2).foregroundStyle(.tint)
                Text("Open Postern to sign in.").font(.caption).multilineTextAlignment(.center).foregroundStyle(.secondary)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }
}
