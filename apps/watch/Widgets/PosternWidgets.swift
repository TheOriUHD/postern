import SwiftUI
import WidgetKit

/// Complications and the Smart Stack card: the Inbox's unread count and who wrote last.
/// Reads the snapshot the app writes after each load (InboxSnapshot, app group); the app also
/// refreshes it in the background and asks WidgetKit to reload.
@main
struct PosternWidgets: WidgetBundle {
    var body: some Widget {
        InboxWidget()
    }
}

struct InboxEntry: TimelineEntry {
    let date: Date
    let snapshot: InboxSnapshot
}

struct InboxProvider: TimelineProvider {
    func placeholder(in context: Context) -> InboxEntry {
        InboxEntry(date: Date(), snapshot: .placeholder)
    }

    func getSnapshot(in context: Context, completion: @escaping (InboxEntry) -> Void) {
        completion(InboxEntry(date: Date(), snapshot: context.isPreview ? .placeholder : (InboxSnapshot.load() ?? .placeholder)))
    }

    func getTimeline(in context: Context, completion: @escaping (Timeline<InboxEntry>) -> Void) {
        let snap = InboxSnapshot.load() ?? .signedOut
        // The app reloads the timeline when mail changes; ask again in an hour regardless.
        completion(Timeline(entries: [InboxEntry(date: Date(), snapshot: snap)], policy: .after(Date().addingTimeInterval(3600))))
    }
}

struct InboxWidget: Widget {
    var body: some WidgetConfiguration {
        StaticConfiguration(kind: "app.postern.watch.inbox", provider: InboxProvider()) { entry in
            InboxWidgetView(entry: entry)
                .containerBackground(for: .widget) { Color.accentColor.opacity(0.25) }
                .widgetURL(entry.snapshot.newestThreadId.flatMap { URL(string: "posternwatch://thread/\($0)") } ?? URL(string: "posternwatch://inbox"))
        }
        .configurationDisplayName(String(localized: "Inbox"))
        .description(String(localized: "Unread mail and who wrote last."))
        .supportedFamilies([.accessoryCircular, .accessoryRectangular, .accessoryInline, .accessoryCorner])
    }
}

struct InboxWidgetView: View {
    let entry: InboxEntry
    @Environment(\.widgetFamily) private var family

    private var snap: InboxSnapshot { entry.snapshot }
    private var signedOut: Bool { snap.state == .signedOut }

    var body: some View {
        switch family {
        case .accessoryCircular:
            ZStack {
                AccessoryWidgetBackground()
                VStack(spacing: 0) {
                    Image(systemName: "envelope.fill")
                        .font(.system(size: 13, weight: .semibold))
                        .widgetAccentable()
                    Text(signedOut ? "–" : "\(snap.unread)")
                        .font(.system(size: 19, weight: .semibold, design: .rounded))
                        .minimumScaleFactor(0.6)
                        .contentTransition(.numericText())
                }
            }
            .accessibilityLabel(accessibility)
        case .accessoryCorner:
            Image(systemName: "envelope.fill")
                .font(.system(size: 20, weight: .semibold))
                .widgetAccentable()
                .widgetLabel(signedOut ? String(localized: "Postern") : String(localized: "\(snap.unread) unread"))
                .accessibilityLabel(accessibility)
        case .accessoryInline:
            Label(inlineText, systemImage: "envelope.fill")
        default:
            rectangular
        }
    }

    private var rectangular: some View {
        VStack(alignment: .leading, spacing: 1) {
            HStack(spacing: 4) {
                Image(systemName: "envelope.fill")
                    .widgetAccentable()
                Text(signedOut ? String(localized: "Postern") : (snap.unread == 0 ? String(localized: "No unread mail") : String(localized: "\(snap.unread) unread")))
                    .font(.headline)
                    .widgetAccentable()
                    .lineLimit(1)
            }
            if signedOut {
                Text(String(localized: "Connect on your iPhone"))
                    .font(.footnote)
                    .foregroundStyle(.secondary)
                    .lineLimit(2)
            } else {
                if let sender = snap.newestSender {
                    Text(sender)
                        .font(.footnote.weight(.semibold))
                        .lineLimit(1)
                }
                if let subject = snap.newestSubject {
                    Text(subject)
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .combine)
    }

    private var inlineText: String {
        if signedOut { return String(localized: "Postern") }
        if snap.unread == 0 { return String(localized: "No unread mail") }
        if let s = snap.newestSender { return String(localized: "\(snap.unread) · \(s)") }
        return String(localized: "\(snap.unread) unread")
    }

    private var accessibility: String {
        signedOut ? String(localized: "Postern, not connected") : String(localized: "\(snap.unread) unread messages")
    }
}

#Preview(as: .accessoryRectangular) {
    InboxWidget()
} timeline: {
    InboxEntry(date: .now, snapshot: .placeholder)
}
