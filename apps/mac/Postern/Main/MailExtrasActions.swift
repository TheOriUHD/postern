import AppKit
import Observation
import PosternKit
import SwiftUI

/// "No reply yet": conversations where your message is still unanswered (GET /nudges), shown at
/// the top of the Inbox. Reloads with the Inbox: when conversations change, and on refresh.
@MainActor
@Observable
final class NudgeStore {
    private(set) var nudges: [Nudge] = []
    /// The section is folded to its title.
    var collapsed = UserDefaults.standard.object(forKey: "nudgesCollapsed") as? Bool ?? true {
        didSet { UserDefaults.standard.set(collapsed, forKey: "nudgesCollapsed") }
    }
    /// "Show all N": more than the first three rows.
    var showAll = false

    @ObservationIgnored private let store: MailStore
    @ObservationIgnored private var observer: UUID?
    @ObservationIgnored private var reloadTask: Task<Void, Never>?

    init(store: MailStore) {
        self.store = store
    }

    /// The Hub can suggest them and the setting is on.
    var enabled: Bool { store.hub?.has(MailCapability.nudges) == true && store.settings.nudges }

    func start() {
        guard observer == nil else { return }
        observer = store.observeThreads { [weak self] _ in self?.scheduleReload() }
        Task { await load() }
    }

    func close() {
        if let observer { store.unobserve(observer) }
        observer = nil
        reloadTask?.cancel()
    }

    func load() async {
        guard enabled else {
            nudges = []
            return
        }
        guard let list = try? await store.api.nudges() else { return }
        withAnimation(.snappy(duration: 0.2)) { nudges = list }
    }

    private func scheduleReload() {
        reloadTask?.cancel()
        reloadTask = Task { [weak self] in
            try? await Task.sleep(for: .seconds(2))
            guard !Task.isCancelled else { return }
            await self?.load()
        }
    }

    /// Hidden until someone writes again (POST /nudges/{threadId}/dismiss).
    func dismiss(_ n: Nudge) {
        withAnimation(.snappy(duration: 0.2)) { nudges.removeAll { $0.id == n.id } }
        Task {
            do {
                try await store.api.dismissNudge(threadId: n.thread.id)
            } catch {
                ToastCenter.shared.show(String(localized: "Couldn't hide it: \(error.localizedDescription)"))
                await load()
            }
        }
    }
}

extension WindowModel {
    /// Send and archive: the Hub archives the conversation once the message has gone out. The
    /// window moves on now, as after Archive (Settings ▸ After archiving).
    func archivedBySending(_ threadId: ID) {
        guard selection == [threadId], !["archive", "trash", "spam"].contains(query.view) else { return }
        let ids = list.threads.map(\.id)
        let index = ids.firstIndex(of: threadId) ?? 0
        withAnimation(.snappy(duration: 0.25)) {
            store.applyOptimistic([.archive(threadIds: [threadId])])
        }
        guard !list.threads.contains(where: { $0.id == threadId }) else { return }
        let remaining = list.threads
        if remaining.isEmpty || store.settings.afterArchive == .list {
            selection = []
        } else {
            let i = store.settings.afterArchive == .previous ? max(0, index - 1) : min(index, remaining.count - 1)
            selection = [remaining[i].id]
        }
    }

    /// Clean up applies: three or more messages and a Hub that can do it.
    func canCleanUp(_ threadId: ID) -> Bool {
        guard store.hub?.has(MailCapability.threadCleanup) == true else { return false }
        if let d = detail, d.threadId == threadId, !d.messages.isEmpty {
            return d.messages.filter { !$0.isDraft && !$0.isReaction }.count >= 3
        }
        let t = list.threads.first { $0.id == threadId } ?? (detail?.threadId == threadId ? detail?.thread : nil)
        return (t?.messageCount ?? 0) >= 3
    }

    /// Clean up conversation: asks the Hub which messages are fully quoted later (dry run), then
    /// confirms with their count.
    func startCleanUp(_ threadId: ID) {
        Task {
            do {
                let ids = try await store.api.cleanUpThread(threadId, dryRun: true)
                if ids.isEmpty {
                    ToastCenter.shared.show(String(localized: "Nothing to clean up — every message has text that isn't quoted later."))
                } else {
                    confirmation = .cleanUp(threadId, ids.count)
                }
            } catch {
                ToastCenter.shared.show(String(localized: "Couldn't clean up the conversation: \(error.localizedDescription)"))
            }
        }
    }

    func cleanUp(_ threadId: ID) {
        Task {
            do {
                let ids = try await store.api.cleanUpThread(threadId, dryRun: false)
                ToastCenter.shared.show(ids.count == 1 ? String(localized: "1 message moved to Trash") : String(localized: "\(ids.count) messages moved to Trash"))
                if let d = detail, d.threadId == threadId { await d.load() }
                await list.refresh()
            } catch {
                ToastCenter.shared.show(String(localized: "Couldn't clean up the conversation: \(error.localizedDescription)"))
            }
        }
    }

    /// Reactions apply to this message: a Hub that sends them, not list mail, not your own.
    func canReact(to m: Message) -> Bool {
        guard store.hub?.has(MailCapability.reactions) == true, m.canReact else { return false }
        let mine = Set(store.identities.map { $0.email.lowercased() } + store.mailboxes.map { $0.email.lowercased() })
        return !mine.contains(m.from.email.lowercased())
    }

    /// Sends a reaction (a short mail, in the outbox with the usual undo window).
    func react(_ emoji: String, to m: Message) {
        let hintKey = "reactionHintShown"
        if !UserDefaults.standard.bool(forKey: hintKey), store.mailbox(m.mailboxId)?.provider != "gmail" {
            UserDefaults.standard.set(true, forKey: hintKey)
            ToastCenter.shared.show(String(localized: "Gmail shows this as a reaction; other apps show a short email."))
        }
        let api = store.api
        let st = store
        let d = detail
        Task {
            do {
                let item = try await api.react(messageId: m.id, emoji: emoji)
                st.noteOutbox(item)
                let undo: @MainActor () async -> Void = {
                    do {
                        let draft = try await api.cancelOutbox(item.id)
                        // A reaction is not worth keeping as a draft.
                        try? await api.deleteDraft(draft.id)
                        await st.refreshOutbox()
                    } catch {
                        ToastCenter.shared.show(String(localized: "Too late to call it back: \(error.localizedDescription)"))
                    }
                }
                ToastCenter.shared.show(item.isUndoWindow ? String(localized: "Sending \(emoji)…") : String(localized: "Sent \(emoji)"), undo: item.isUndoWindow ? undo : nil)
                if item.isUndoWindow { registerExternalUndo(String(localized: "Reaction"), undo) }
                // The chip appears once the reaction mail is back from the server.
                if let d {
                    try? await Task.sleep(for: .seconds(max(2, item.sendAt.timeIntervalSinceNow + 3)))
                    if d.threadId == m.threadId { await d.load() }
                }
            } catch {
                ToastCenter.shared.show(String(localized: "Couldn't send the reaction: \(error.localizedDescription)"))
            }
        }
    }
}

/// "No reply yet (2)": one slim row over the Inbox that opens inline. Each row opens its
/// conversation; × hides it until someone writes again. Outside the list, so there's no heading
/// gap before the first date section.
struct NudgesBar: View {
    let model: WindowModel
    @Bindable var nudges: NudgeStore

    var body: some View {
        VStack(spacing: 0) {
            Button {
                withAnimation(.snappy(duration: 0.2)) { nudges.collapsed.toggle() }
            } label: {
                HStack(spacing: 6) {
                    Image(systemName: "arrowshape.turn.up.backward.badge.clock")
                        .foregroundStyle(.orange)
                    Text("No reply yet")
                    Text(nudges.nudges.count.formatted()).foregroundStyle(.tertiary).monospacedDigit()
                    Spacer()
                    Image(systemName: "chevron.right")
                        .font(.system(size: 9, weight: .bold))
                        .foregroundStyle(.secondary)
                        .rotationEffect(.degrees(nudges.collapsed ? 0 : 90))
                }
                .font(.callout)
                .padding(.horizontal, 16)
                .frame(height: 24)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(Text("No reply yet, \(nudges.nudges.count)"))
            .accessibilityHint(nudges.collapsed ? Text("Shows the conversations") : Text("Hides the conversations"))
            .accessibilityIdentifier("nudges.header")
            if !nudges.collapsed {
                if nudges.showAll && nudges.nudges.count > 3 {
                    ScrollView { rows(nudges.nudges) }.frame(height: 190)
                } else {
                    rows(Array(nudges.nudges.prefix(3)))
                    if nudges.nudges.count > 3 {
                        Button("Show All \(nudges.nudges.count)") { withAnimation(.snappy(duration: 0.2)) { nudges.showAll = true } }
                            .buttonStyle(.link)
                            .font(.caption)
                            .padding(.bottom, 4)
                    }
                }
            }
            Divider()
        }
        .background(.bar)
    }

    private func rows(_ list: [Nudge]) -> some View {
        VStack(spacing: 2) {
            ForEach(list) { n in
                NudgeRow(nudge: n, open: { model.openThread(n.thread.id) }, dismiss: { nudges.dismiss(n) })
            }
        }
        .padding(.horizontal, 16)
        .padding(.bottom, 4)
    }
}

private struct NudgeRow: View {
    let nudge: Nudge
    let open: () -> Void
    let dismiss: () -> Void
    @State private var hover = false

    var body: some View {
        HStack(spacing: 8) {
            Image(systemName: "arrowshape.turn.up.backward.badge.clock")
                .foregroundStyle(.orange)
                .font(.callout)
            VStack(alignment: .leading, spacing: 1) {
                HStack(spacing: 6) {
                    Text(nudge.recipientsText.isEmpty ? nudge.thread.subject : nudge.recipientsText)
                        .font(.callout.weight(.medium))
                        .lineLimit(1)
                    Spacer(minLength: 4)
                    Text(sentText)
                        .font(.caption)
                        .foregroundStyle(.secondary)
                        .fixedSize()
                }
                Text(nudge.thread.subject.isEmpty ? String(localized: "(No Subject)") : nudge.thread.subject)
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
            }
            Button(action: dismiss) {
                Image(systemName: "xmark").font(.system(size: 9, weight: .bold))
            }
            .buttonStyle(.borderless)
            .foregroundStyle(.secondary)
            .opacity(hover ? 1 : 0.4)
            .help("Dismiss")
            .accessibilityLabel("Dismiss")
        }
        .padding(.vertical, 2)
        .contentShape(Rectangle())
        .onTapGesture(perform: open)
        .onHover { hover = $0 }
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isButton)
        .accessibilityAction(named: "Dismiss", dismiss)
        .accessibilityIdentifier("nudge")
    }

    private var sentText: String {
        let d = nudge.daysAgo()
        return d == 1 ? String(localized: "Sent yesterday") : String(localized: "Sent \(d) days ago")
    }
}
