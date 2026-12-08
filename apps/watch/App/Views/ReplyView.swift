import SwiftUI

/// A quick reply: dictate, Scribble or type with the system input, or pick a saved answer.
/// Goes out from the identity the Hub picks for the conversation (Smart From); Undo while the
/// account's undo window lasts.
struct ReplyView: View {
    let message: Message
    @Environment(\.dismiss) private var dismiss
    @State private var sending = false
    private let model = AppModel.shared

    var body: some View {
        NavigationStack {
            List {
                Section {
                    TextFieldLink(prompt: Text(String(localized: "Reply"))) {
                        Label(String(localized: "Write or Dictate"), systemImage: "mic.fill")
                            .foregroundStyle(Color.accentColor)
                    } onSubmit: { text in
                        send(text)
                    }
                    .disabled(sending)
                } header: {
                    Text(String(localized: "To \(MailFormat.sender(message.from))"))
                        .textCase(nil)
                        .lineLimit(1)
                }

                Section {
                    if let templates = model.templates {
                        ForEach(QuickReply.cannedReplies(templates: templates)) { reply in
                            Button {
                                send(reply.text)
                            } label: {
                                Text(reply.label)
                                    .lineLimit(2)
                            }
                            .disabled(sending)
                        }
                    } else {
                        ProgressView().frame(maxWidth: .infinity)
                    }
                } header: {
                    Text(String(localized: "Quick Replies"))
                        .textCase(nil)
                }
            }
            .navigationTitle(String(localized: "Reply"))
            .overlay {
                if sending {
                    ZStack {
                        Rectangle().fill(.black.opacity(0.6)).ignoresSafeArea()
                        VStack(spacing: 6) {
                            ProgressView()
                            Text(String(localized: "Sending…")).font(.footnote)
                        }
                    }
                }
            }
        }
        // The app's own toast sits under this sheet: a reply that did not go out must say so here.
        .overlay(alignment: .bottom) {
            if model.toast?.isError == true { ToastView() }
        }
        .task { await model.loadTemplates() }
    }

    private func send(_ text: String) {
        guard !sending, !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return }
        sending = true
        Task {
            let sent = await model.sendReply(text, to: message)
            sending = false
            if sent { dismiss() }
        }
    }
}
