#if os(iOS)
import ActivityKit
import AppIntents
import PosternShared
import SwiftUI
import WidgetKit

/// Control Center, the Lock Screen and the Action button: a new message in one tap.
struct NewMessageControl: ControlWidget {
    var body: some ControlWidgetConfiguration {
        StaticControlConfiguration(kind: "app.postern.control.compose") {
            ControlWidgetButton(action: OpenURLIntent(PosternLink.compose.url)) {
                Label("New Message", systemImage: "square.and.pencil")
            }
        }
        .displayName("New Message")
        .description("Opens a new message in Postern.")
    }
}

/// The message waiting to go: a countdown with Undo while the undo time runs, or the send-later
/// time, on the Lock Screen and in the Dynamic Island.
struct SendLiveActivity: Widget {
    var body: some WidgetConfiguration {
        ActivityConfiguration(for: SendActivityAttributes.self) { context in
            SendActivityView(context: context)
                .padding(16)
                .activityBackgroundTint(nil)
        } dynamicIsland: { context in
            DynamicIsland {
                DynamicIslandExpandedRegion(.leading) {
                    Label {
                        Text(context.attributes.undoWindow ? String(localized: "Sending") : String(localized: "Send later"))
                    } icon: {
                        Image(systemName: "paperplane.fill")
                    }
                    .font(.subheadline.weight(.semibold))
                    // Clear of the Island's round corners, which cut off what sits against them.
                    .padding(.leading, 8)
                    .padding(.top, 4)
                }
                DynamicIslandExpandedRegion(.trailing) {
                    TimeLeft(context: context).font(.subheadline.monospacedDigit())
                        .lineLimit(1)
                        .minimumScaleFactor(0.8)
                        .padding(.trailing, 8)
                        .padding(.top, 4)
                }
                DynamicIslandExpandedRegion(.bottom) {
                    HStack {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(context.attributes.subject.isEmpty ? String(localized: "(no subject)") : context.attributes.subject)
                                .font(.subheadline).lineLimit(1)
                            Text("To \(context.attributes.recipients)").font(.caption).foregroundStyle(.secondary).lineLimit(1)
                        }
                        Spacer()
                        UndoButton(context: context)
                    }
                    .padding(.horizontal, 8)
                    .padding(.bottom, 6)
                }
            } compactLeading: {
                Image(systemName: "paperplane.fill").foregroundStyle(.tint)
            } compactTrailing: {
                TimeLeft(context: context).font(.caption2.monospacedDigit()).lineLimit(1).minimumScaleFactor(0.7).frame(maxWidth: 52)
            } minimal: {
                Image(systemName: "paperplane.fill").foregroundStyle(.tint)
            }
        }
    }
}

private struct SendActivityView: View {
    let context: ActivityViewContext<SendActivityAttributes>

    var body: some View {
        HStack(spacing: 12) {
            Image(systemName: icon)
                .font(.title2)
                .foregroundStyle(.tint)
            VStack(alignment: .leading, spacing: 2) {
                Text(headline).font(.headline)
                Text(context.attributes.subject.isEmpty ? String(localized: "(no subject)") : context.attributes.subject)
                    .font(.subheadline).lineLimit(1)
                Text("To \(context.attributes.recipients)").font(.caption).foregroundStyle(.secondary).lineLimit(1)
            }
            Spacer()
            VStack(alignment: .trailing, spacing: 6) {
                TimeLeft(context: context).font(.headline.monospacedDigit())
                UndoButton(context: context)
            }
        }
    }

    private var finished: Bool { context.isStale || context.state.phase != .waiting }

    private var icon: String {
        switch context.state.phase {
        case .canceled: "arrow.uturn.backward.circle.fill"
        case .sent: "checkmark.circle.fill"
        case .waiting: context.isStale ? "clock.fill" : "paperplane.fill"
        }
    }

    private var headline: String {
        switch context.state.phase {
        case .canceled: String(localized: "Not sent. Back in Drafts.")
        case .sent: String(localized: "Sent")
        case .waiting:
            context.isStale ? String(localized: "Send time reached")
                : (context.attributes.undoWindow ? String(localized: "Sending…") : String(localized: "Sends at \(context.state.sendAt.formatted(date: .omitted, time: .shortened))"))
        }
    }
}

private struct TimeLeft: View {
    let context: ActivityViewContext<SendActivityAttributes>

    var body: some View {
        if context.state.phase == .waiting, !context.isStale, context.state.sendAt > Date() {
            Text(timerInterval: Date()...context.state.sendAt, countsDown: true)
                .multilineTextAlignment(.trailing)
        } else {
            Text(verbatim: "")
        }
    }
}

private struct UndoButton: View {
    let context: ActivityViewContext<SendActivityAttributes>

    var body: some View {
        if context.state.phase == .waiting, !context.isStale {
            Button(intent: CancelSendIntent(outboxId: context.attributes.outboxId)) {
                Label(context.attributes.undoWindow ? String(localized: "Undo") : String(localized: "Don’t Send"), systemImage: "arrow.uturn.backward")
                    .font(.subheadline.weight(.semibold))
            }
            .buttonStyle(.bordered)
            .tint(.accentColor)
        }
    }
}
#endif
