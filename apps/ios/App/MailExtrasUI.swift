import PosternKit
import QuickLook
import SwiftUI

// Send and archive, read receipts, reactions, nudges, clean up, cloud links and provider extras:
// the pieces the conversation, the list, compose and settings share.

extension MailStore {
    /// Whether the Hub has a feature (HubInfo.capabilities); older Hubs show nothing new.
    func can(_ capability: String) -> Bool { hub?.has(capability) ?? false }
}

/// A message for the user, as an error.
struct ShownProblem: LocalizedError {
    let text: String
    var errorDescription: String? { text }
}

/// The largest file, and the most all files of one message may add up to (HubInfo.maxUploadBytes).
enum UploadLimit {
    static let fallback: Int64 = 25 * 1024 * 1024

    static func fetch(_ api: APIClient) async -> Int64 {
        struct Info: Decodable { var maxUploadBytes: Int64? }
        guard let info = try? await api.send("GET", "/api/v1/info", as: Info.self), let n = info.maxUploadBytes, n > 0 else { return fallback }
        return n
    }
}

/// Optional provider features of a mailbox (Mailbox.extras): names, and the new consent that turns one on.
enum MoreAccess {
    static func label(_ extra: String, provider: String) -> String {
        switch extra {
        case MailboxExtras.contacts: String(localized: "Contacts (read only)")
        case MailboxExtras.cloudFiles: provider == "microsoft" ? String(localized: "OneDrive links for large files") : String(localized: "Google Drive links for large files")
        case MailboxExtras.sharedMailboxes: String(localized: "Shared mailboxes")
        default: extra
        }
    }

    static func allowLinks(provider: String) -> String {
        provider == "microsoft" ? String(localized: "Allow OneDrive Links…") : String(localized: "Allow Google Drive Links…")
    }

    static func cloudName(provider: String) -> String { provider == "microsoft" ? "OneDrive" : "Google Drive" }

    /// The provider's consent page that adds `extra` to what is granted already.
    static func consentURL(_ api: APIClient, provider: String, mailboxId: ID, email: String, granted: [String], adding extra: String) async throws -> URL {
        var wanted = granted
        if !wanted.contains(extra) { wanted.append(extra) }
        let start = try await api.mailboxOAuthExtras(provider: provider, mailboxId: mailboxId, extras: wanted, loginHint: email)
        guard let url = URL(string: start.authUrl), url.scheme == "https" else {
            throw ShownProblem(text: String(localized: "The Hub sent an address that can’t be opened."))
        }
        return url
    }
}

/// Downloads an attachment into a temporary file for Quick Look.
enum AttachmentFile {
    static func download(_ api: APIClient, _ a: PosternKit.Attachment) async throws -> URL {
        let data = try await api.attachmentData(a.id)
        let folder = FileManager.default.temporaryDirectory.appendingPathComponent("attachments/\(a.id)", isDirectory: true)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        // The name comes from the mail: keep only its last part.
        let name = (a.filename as NSString).lastPathComponent
        let url = folder.appendingPathComponent(name.isEmpty || name == ".." || name == "." ? "attachment" : name)
        try data.write(to: url)
        return url
    }
}

// MARK: - Read receipts

/// "Anna asked for a read receipt." Never answered on its own.
struct ReadReceiptBanner: View {
    let model: MailModel
    let message: Message
    @State private var busy = false

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Label("\(message.from.displayName) asked for a read receipt.", systemImage: "envelope.badge")
                .font(.subheadline)
            HStack(spacing: 8) {
                Button("Send Receipt") { answer(true) }
                    .buttonStyle(.borderedProminent)
                Button("Don’t Send") { answer(false) }
                    .buttonStyle(.bordered)
            }
            .controlSize(.small)
            .disabled(busy)
        }
        .padding(10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Color.accentColor.opacity(0.08), in: RoundedRectangle(cornerRadius: 12))
    }

    private func answer(_ send: Bool) {
        busy = true
        Task {
            defer { busy = false }
            do {
                _ = try await model.store.api.answerReadReceipt(messageId: message.id, send: send)
                withAnimation(.snappy(duration: 0.25)) { _ = model.answeredReceipts.insert(message.id) }
                if send { model.toasts.show(String(localized: "Read receipt sent")) }
            } catch {
                model.toasts.show(String(localized: "Couldn’t answer: \(error.localizedDescription)"))
            }
        }
    }
}

// MARK: - Reactions

/// The reactions on a message as chips ("👍 2"), and the React button with its palette.
struct ReactionBar: View {
    let model: MailModel
    let message: Message
    let canReact: Bool

    var body: some View {
        if !message.reactions.isEmpty || canReact {
            Flow(spacing: 6) {
                ForEach(message.reactions, id: \.emoji) { r in
                    Text(verbatim: r.count > 1 ? "\(r.emoji) \(r.count)" : r.emoji)
                        .font(.subheadline)
                        .padding(.horizontal, 10)
                        .padding(.vertical, 4)
                        .background(r.mine ? AnyShapeStyle(Color.accentColor.opacity(0.18)) : AnyShapeStyle(Color(uiColor: .secondarySystemBackground)), in: Capsule())
                        .overlay { if r.mine { Capsule().strokeBorder(Color.accentColor.opacity(0.5)) } }
                        .accessibilityLabel("\(r.emoji): \(r.whoText)")
                }
                if canReact {
                    Menu {
                        ForEach(MessageReaction.palette, id: \.self) { emoji in
                            Button { model.react(emoji, to: message) } label: { Text(verbatim: emoji) }
                        }
                    } label: {
                        Image(systemName: "face.smiling")
                            .font(.subheadline)
                            .padding(.horizontal, 10)
                            .padding(.vertical, 5)
                            .background(Color(uiColor: .secondarySystemBackground), in: Capsule())
                    }
                    .menuStyle(.button)
                    .buttonStyle(.plain)
                    .foregroundStyle(.secondary)
                    .accessibilityLabel("React")
                }
            }
        }
    }
}

// MARK: - No reply yet

/// Conversations where your message is still unanswered, at the top of the Inbox.
struct NudgesSection: View {
    let model: MailModel
    @AppStorage("nudgesFolded") private var folded = false
    @State private var showAll = false

    var body: some View {
        let nudges = model.nudges
        Section {
            if !folded {
                ForEach(showAll ? nudges : Array(nudges.prefix(3))) { n in
                    row(n)
                }
                if nudges.count > 3 && !showAll {
                    Button("Show All \(nudges.count)") { withAnimation { showAll = true } }
                        .font(.subheadline)
                        .selectionDisabled()
                }
            }
        } header: {
            Button {
                withAnimation(.snappy(duration: 0.25)) { folded.toggle() }
            } label: {
                HStack(spacing: 6) {
                    Text("No reply yet")
                    Text(nudges.count, format: .number).foregroundStyle(.secondary)
                    Spacer()
                    Image(systemName: "chevron.down")
                        .rotationEffect(.degrees(folded ? -90 : 0))
                        .foregroundStyle(.secondary)
                }
                .font(.subheadline.weight(.semibold))
                .contentShape(.rect)
            }
            .buttonStyle(.plain)
            .accessibilityValue(folded ? Text("Collapsed") : Text("Expanded"))
        }
    }

    private func row(_ n: Nudge) -> some View {
        HStack(spacing: 10) {
            Button {
                model.open(nudge: n)
            } label: {
                VStack(alignment: .leading, spacing: 2) {
                    Text(n.recipientsText.isEmpty ? n.thread.lastFrom.displayName : n.recipientsText)
                        .fontWeight(.medium)
                        .lineLimit(1)
                    Text(n.thread.subject.isEmpty ? String(localized: "(no subject)") : n.thread.subject)
                        .font(.subheadline)
                        .lineLimit(1)
                    Text(Self.sent(n.daysAgo()))
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .contentShape(.rect)
            }
            .buttonStyle(.plain)
            Button("Dismiss", systemImage: "xmark") { model.dismiss(nudge: n) }
                .labelStyle(.iconOnly)
                .buttonStyle(.borderless)
                .foregroundStyle(.secondary)
        }
        .selectionDisabled()
        .swipeActions(edge: .trailing) {
            Button("Dismiss", systemImage: "xmark") { model.dismiss(nudge: n) }.tint(.gray)
        }
        .contextMenu {
            Button("Remind Me…", systemImage: "bell") { model.picker = .followUp([n.thread.id]) }
            Button("Dismiss", systemImage: "xmark") { model.dismiss(nudge: n) }
        }
    }

    static func sent(_ days: Int) -> String {
        days <= 1 ? String(localized: "Sent yesterday") : String(localized: "Sent \(days) days ago")
    }
}

// MARK: - Model

extension MailModel {
    /// Shows the nudges above the list: the plain Inbox, the setting on, a Hub that has them.
    var showsNudges: Bool {
        guard case .view("inbox") = shown, !isSearching, mailboxFilter == nil, split == nil else { return false }
        return store.can(MailCapability.nudges) && store.settings.nudges
    }

    func loadNudges() async {
        guard store.can(MailCapability.nudges), store.settings.nudges else {
            nudges = []
            return
        }
        if let found = try? await store.api.nudges() {
            store.remember(found.map(\.thread))
            nudges = found
        }
    }

    func open(nudge: Nudge) {
        store.remember([nudge.thread])
        openThread = nudge.thread.id
    }

    func dismiss(nudge: Nudge) {
        withAnimation(.snappy(duration: 0.25)) { nudges.removeAll { $0.id == nudge.id } }
        Task {
            do {
                try await store.api.dismissNudge(threadId: nudge.thread.id)
            } catch {
                toasts.show(String(localized: "Couldn’t hide it: \(error.localizedDescription)"))
                await loadNudges()
            }
        }
    }

    /// One emoji as an answer; the usual undo-send toast applies (it goes out as a message).
    func react(_ emoji: String, to message: Message) {
        let gmail = store.mailbox(message.mailboxId)?.provider == "gmail"
        Task {
            do {
                let item = try await store.api.react(messageId: message.id, emoji: emoji)
                store.noteOutbox(item)
                var note = String(localized: "Reacted with \(emoji)")
                if !gmail && !UserDefaults.standard.bool(forKey: "reactionHintShown") {
                    UserDefaults.standard.set(true, forKey: "reactionHintShown")
                    note = String(localized: "Gmail shows this as a reaction; other apps show a short email.")
                }
                guard item.isUndoWindow else {
                    toasts.show(note)
                    return
                }
                toasts.show(note, undo: { [weak self] in
                    guard let self else { return }
                    Task {
                        do {
                            let draft = try await self.store.api.cancelOutbox(item.id)
                            try? await self.store.api.deleteDraft(draft.id)
                            self.store.forgetDraft(draft.id)
                        } catch {
                            self.toasts.show(String(localized: "Too late, it was already sent."))
                        }
                    }
                }, seconds: Double(store.settings.undoSendSeconds))
            } catch {
                toasts.show(String(localized: "Couldn’t react: \(error.localizedDescription)"))
            }
        }
    }

    /// The open conversation was archived by Send and archive: go on as after archiving it here.
    func leaveArchived(threadId: ID) {
        guard openThread == threadId else { return }
        let ids = list.threads.map(\.id)
        let index = ids.firstIndex(of: threadId)
        withAnimation(.snappy(duration: 0.25)) { store.applyOptimistic([.archive(threadIds: [threadId])]) }
        let rest = list.threads.filter { $0.id != threadId }
        guard let index, !rest.isEmpty, store.settings.afterArchive != .list else {
            openThread = nil
            return
        }
        let i = store.settings.afterArchive == .previous ? max(0, index - 1) : min(index, rest.count - 1)
        openThread = rest[i].id
    }
}
