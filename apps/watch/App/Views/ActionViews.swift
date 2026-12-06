import SwiftUI

/// Every action on a conversation, as a list (from "More" on a row or in a conversation).
struct ThreadActionsView: View {
    let thread: ThreadSummary
    var canReply = false
    var onReply: (() -> Void)?
    /// Called after an action; `true` when the conversation left the Inbox.
    var onDone: ((Bool) -> Void)?
    @Environment(\.dismiss) private var dismiss
    private let model = AppModel.shared

    private var actions: [ThreadAction] {
        ThreadAction.allCases.filter { $0 != .reply || (canReply && onReply != nil) }
    }

    var body: some View {
        NavigationStack {
            List {
                ForEach(actions) { action in
                    if action == .snooze {
                        NavigationLink {
                            SnoozeView(thread: thread, onDone: {
                                dismiss()
                                onDone?(true)
                            })
                        } label: {
                            ActionLabel(action: action, thread: thread)
                        }
                    } else {
                        Button(role: action == .trash ? .destructive : nil) {
                            run(action)
                        } label: {
                            ActionLabel(action: action, thread: thread)
                        }
                    }
                }
            }
        }
    }

    private func run(_ action: ThreadAction) {
        dismiss()
        if action == .reply {
            // Let this sheet go before the reply sheet comes up.
            Task {
                try? await Task.sleep(for: .milliseconds(350))
                onReply?()
            }
            return
        }
        model.perform(action, on: thread)
        onDone?(action == .archive || action == .trash)
    }
}

private struct ActionLabel: View {
    let action: ThreadAction
    let thread: ThreadSummary

    var body: some View {
        Label {
            Text(action.title(for: thread))
        } icon: {
            Image(systemName: action.symbol(for: thread))
                .foregroundStyle(color)
        }
    }

    private var color: Color {
        switch action {
        case .trash: .red
        case .toggleStar: .yellow
        case .snooze: .purple
        case .archive: .indigo
        default: .accentColor
        }
    }
}

/// Later Today / Tomorrow / Next Week.
struct SnoozeView: View {
    let thread: ThreadSummary
    var onDone: (() -> Void)?
    @Environment(\.dismiss) private var dismiss
    private let model = AppModel.shared

    var body: some View {
        List {
            ForEach(SnoozeOptions.options()) { option in
                Button {
                    model.snooze(thread, until: option.date)
                    if let onDone { onDone() } else { dismiss() }
                } label: {
                    VStack(alignment: .leading, spacing: 1) {
                        Text(option.title)
                        Text(SnoozeOptions.subtitle(for: option.date))
                            .font(.footnote)
                            .foregroundStyle(.secondary)
                    }
                }
            }
        }
        .navigationTitle(String(localized: "Snooze"))
    }
}
