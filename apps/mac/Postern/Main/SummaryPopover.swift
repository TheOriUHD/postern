import AppKit
import PosternKit
import SwiftUI

/// "Summarize": a few lines about the conversation, written on this Mac by Apple Intelligence
/// (macOS 26 with Apple Intelligence on). Nothing is sent anywhere.
struct SummaryPopover: View {
    let detail: ThreadDetailStore
    @State private var text = ""
    @State private var error: String?
    @State private var working = true

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("Summary").font(.headline)
            if let error {
                Label(error, systemImage: "exclamationmark.triangle").foregroundStyle(.secondary)
            } else if text.isEmpty {
                HStack(spacing: 8) {
                    ProgressView().controlSize(.small)
                    Text("Reading the conversation…").foregroundStyle(.secondary)
                }
            } else {
                ScrollView {
                    Text(text)
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
                .frame(maxHeight: 320)
            }
            if !working, error == nil {
                HStack(alignment: .firstTextBaseline) {
                    Text("Written on this Mac by Apple Intelligence. Check anything important in the mail itself.")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                    Spacer()
                    Button("Copy") {
                        NSPasteboard.general.clearContents()
                        NSPasteboard.general.setString(text, forType: .string)
                    }
                    .controlSize(.small)
                }
            }
        }
        .padding(16)
        .frame(width: 380)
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
                if let t = b.text, !t.isEmpty { body = t } else if let h = b.html { body = ComposeText.plainText(h) }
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
