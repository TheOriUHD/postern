import PosternKit
import SwiftUI

/// "Summarize": a few lines about the conversation, written on this device by Apple
/// Intelligence. Nothing is sent anywhere.
struct SummaryView: View {
    let detail: ThreadDetailStore
    @Environment(\.dismiss) private var dismiss
    @State private var text = ""
    @State private var error: String?
    @State private var working = true

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 14) {
                    if let error {
                        Label(error, systemImage: "exclamationmark.triangle").foregroundStyle(.secondary)
                    } else if text.isEmpty {
                        HStack(spacing: 10) {
                            ProgressView()
                            Text("Reading the conversation…").foregroundStyle(.secondary)
                        }
                    } else {
                        Text(text)
                            .textSelection(.enabled)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                    if !working, error == nil {
                        Label("Written on this device by Apple Intelligence. Check anything important in the mail itself.", systemImage: "apple.intelligence")
                            .font(.footnote)
                            .foregroundStyle(.secondary)
                    }
                }
                .padding(20)
            }
            .navigationTitle("Summary")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("Done") { dismiss() }
                }
                if !working, !text.isEmpty {
                    ToolbarItem(placement: .primaryAction) {
                        ShareLink(item: text) { Label("Share", systemImage: "square.and.arrow.up") }
                    }
                }
            }
        }
        .presentationDetents([.medium, .large])
        .task { await run() }
    }

    private func run() async {
        defer { working = false }
        let messages = detail.messages.filter { !$0.isDraft }
        for m in messages {
            if case .loaded = detail.bodies[m.id] { continue }
            await detail.loadBody(m.id)
        }
        let parts = messages.map { m -> MailSummary.Part in
            var body = m.snippet
            if case .loaded(let b) = detail.bodies[m.id] {
                if let t = b.text, !t.isEmpty { body = t } else if let h = b.html { body = ComposeModel.plainText(h) }
            }
            return MailSummary.Part(from: m.from.displayName, date: m.date, text: body)
        }
        do {
            text = try await MailSummary.summarize(subject: detail.thread?.subject ?? messages.first?.subject ?? "", parts: parts) { partial in
                text = partial
            }
        } catch {
            self.error = error.localizedDescription
        }
    }
}
