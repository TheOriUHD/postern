import Foundation
import Observation

/// One open conversation: its messages (GET /threads/{id}) and their bodies
/// (GET /messages/{id}/body), loaded as messages are expanded.
@MainActor
@Observable
public final class ThreadDetailStore {
    public enum BodyLoad: Sendable, Equatable {
        case loading
        case loaded(MessageBody)
        case failed(String)
    }

    public let threadId: ID
    public private(set) var thread: ThreadSummary?
    public private(set) var messages: [Message] = []
    public private(set) var bodies: [ID: BodyLoad] = [:]
    public private(set) var expanded: Set<ID> = []
    public private(set) var error: String?
    public private(set) var isLoading = false
    /// Opened from a message row (conversations off): this message starts expanded, and the
    /// conversation view scrolls to it.
    public var focusMessageId: ID? {
        didSet {
            if let id = focusMessageId, messages.contains(where: { $0.id == id }), !expanded.contains(id) {
                expanded.insert(id)
                Task { await loadBody(id) }
            }
        }
    }

    /// Opened from the Sent view: `focusMessageId` is the user's own message, and it opens
    /// in place of the newest one (a reply stays closed once read).
    @ObservationIgnored public var focusReplacesNewest = false

    @ObservationIgnored private let store: MailStore
    @ObservationIgnored private var observer: UUID?
    @ObservationIgnored private var reloadTask: Task<Void, Never>?

    public init(store: MailStore, threadId: ID, summary: ThreadSummary?) {
        self.store = store
        self.threadId = threadId
        self.thread = summary
        observer = store.observeThreads { [weak self] e in self?.handle(e) }
    }

    public func close() {
        if let observer { store.unobserve(observer) }
        observer = nil
        reloadTask?.cancel()
    }

    public func load() async {
        guard !Task.isCancelled else { return }
        isLoading = true
        defer { isLoading = false }
        do {
            let d = try await store.api.thread(threadId)
            // The selection may have advanced while the engine was preparing this reply.
            try Task.checkCancellation()
            let firstLoad = messages.isEmpty
            thread = d.thread
            store.remember([d.thread])
            messages = d.messages
            error = nil
            // A dangerous message never shows pictures that came loaded.
            if let b = d.newestBody, !(isDangerous(b.messageId) && b.remoteContent == .loaded) { bodies[b.messageId] = .loaded(b) }
            let opened = Self.initiallyOpen(d.messages, foldRead: store.settings.conversationView,
                                            instead: focusReplacesNewest ? focusMessageId : nil)
            if firstLoad {
                expanded = opened
                if let focus = focusMessageId, d.messages.contains(where: { $0.id == focus }) { expanded.insert(focus) }
            } else { expanded.formUnion(opened) }
            try Task.checkCancellation()
            // All at once: one body that takes long doesn't keep the others empty.
            await withTaskGroup(of: Void.self) { group in
                for id in expanded {
                    group.addTask { await self.loadBody(id) }
                }
            }
        } catch is CancellationError {
        } catch {
            self.error = error.localizedDescription
        }
    }

    /// "Fold messages you've read" (the account's conversationView, the same in every app): on,
    /// unread messages and the newest one open and read history stays folded; off, every
    /// message opens in full.
    nonisolated public static func initiallyOpen(_ messages: [Message], foldRead: Bool, instead: ID? = nil) -> Set<ID> {
        guard foldRead else { return Set(messages.map(\.id)) }
        var open = Set(messages.filter { !$0.seen }.map(\.id))
        if let instead, messages.contains(where: { $0.id == instead }) {
            open.insert(instead)
        } else if let last = messages.last(where: { !$0.isDraft }) ?? messages.last { open.insert(last.id) }
        return open
    }

    /// A message of a conversation as shown, or a run of three or more folded messages drawn
    /// as one "N earlier messages" line (web, Mac and iOS alike).
    public enum Item: Identifiable, Sendable {
        case message(Message)
        case folded([Message])
        public var id: String {
            switch self {
            case .message(let m): m.id
            case .folded(let ms): "fold-" + (ms.first?.id ?? "")
            }
        }
    }

    /// The conversation as shown: with "Fold messages you've read" on, runs of three or more
    /// closed messages between the first and the last fold into one line.
    nonisolated public static func items(_ messages: [Message], foldRead: Bool, isExpanded: (ID) -> Bool) -> [Item] {
        guard foldRead else { return messages.map(Item.message) }
        var out: [Item] = []
        var run: [Message] = []
        func flush() {
            if run.count >= 3 { out.append(.folded(run)) } else { out += run.map(Item.message) }
            run = []
        }
        for (i, m) in messages.enumerated() {
            if !isExpanded(m.id) && i > 0 && i < messages.count - 1 { run.append(m) } else { flush(); out.append(.message(m)) }
        }
        flush()
        return out
    }

    public func isExpanded(_ id: ID) -> Bool { expanded.contains(id) }

    public func toggle(_ id: ID) {
        if expanded.contains(id) {
            expanded.remove(id)
        } else {
            expanded.insert(id)
            Task { await loadBody(id) }
        }
    }

    public func expandAll() {
        for m in messages where !expanded.contains(m.id) {
            expanded.insert(m.id)
            Task { await loadBody(m.id) }
        }
    }

    public func loadBody(_ id: ID, loadRemote: Bool? = nil) async {
        if loadRemote == nil, let b = bodies[id] {
            if case .loaded = b { return }
            if case .loading = b { return }
        }
        if loadRemote == nil || bodies[id] == nil { bodies[id] = .loading }
        if loadRemote != nil { explicitPictures.insert(id) }
        do {
            let b = try await store.api.body(messageId: id, loadRemote: isDangerous(id) ? false : loadRemote)
            bodies[id] = .loaded(b)
        } catch is CancellationError {
            bodies[id] = nil
        } catch {
            bodies[id] = .failed(error.localizedDescription)
        }
    }

    /// Messages shown as plain text ("Show as plain text"), for this session only.
    public private(set) var plainText: Set<ID> = []
    /// Their text bodies (GET /messages/{id}/body?format=text).
    public private(set) var textBodies: [ID: BodyLoad] = [:]

    public func isPlainText(_ id: ID) -> Bool { plainText.contains(id) }

    /// Switches a message between its formatted body and plain text. An older Hub without
    /// `format=text` falls back to the text part of the normal body.
    public func setPlainText(_ id: ID, _ on: Bool) {
        guard on else {
            plainText.remove(id)
            return
        }
        plainText.insert(id)
        if case .loaded = textBodies[id] { return }
        textBodies[id] = .loading
        Task {
            do {
                textBodies[id] = .loaded(try await store.api.plainTextBody(messageId: id))
            } catch is CancellationError {
                textBodies[id] = nil
            } catch {
                if case .loaded(let b) = bodies[id], b.text != nil {
                    textBodies[id] = .loaded(MessageBody(messageId: id, html: nil, text: b.text, quoteLine: b.quoteLine, signature: b.signature))
                } else {
                    textBodies[id] = .failed(error.localizedDescription)
                }
            }
        }
    }

    /// The body to show: the plain-text one while "Show as plain text" is on.
    public func shownBody(_ id: ID) -> BodyLoad? {
        plainText.contains(id) ? textBodies[id] : bodies[id]
    }

    /// Shows remote images of one message this time (the engine fetches them through its proxy).
    public func loadRemoteImages(_ id: ID) {
        Task { await loadBody(id, loadRemote: true) }
    }

    /// Messages whose pictures were chosen by hand (Load Pictures): the account setting no
    /// longer applies to them.
    private var explicitPictures: Set<ID> = []

    /// "Pictures in messages" changed (here or on another device), or a sender's pictures are
    /// now always allowed: every body shown under the account setting is fetched again. The
    /// old body stays on screen until the new one is there.
    public func reloadBodiesForPictureSetting(from email: String? = nil) {
        let key = email?.lowercased()
        for (id, state) in bodies where !explicitPictures.contains(id) {
            guard case .loaded = state else { continue }
            if let key, let m = messages.first(where: { $0.id == id }) {
                let from = m.from.email.lowercased()
                let matches = key.hasPrefix("@") ? from.hasSuffix(key) || from.hasSuffix("." + key.dropFirst()) : from == key
                if !matches { continue }
            }
            Task { [weak self] in
                guard let self else { return }
                if let b = try? await self.store.api.body(messageId: id, loadRemote: self.isDangerous(id) ? false : nil) { self.bodies[id] = .loaded(b) }
            }
        }
    }

    /// A message marked dangerous: its remote pictures stay off and its links ask first.
    public func isDangerous(_ id: ID) -> Bool { messages.first { $0.id == id }?.risk == .dangerous }

    /// What "This is safe" took off, for its Undo.
    @ObservationIgnored private var cleared: [ID: RiskLevel] = [:]

    /// "This is safe" (or its Undo) on the messages, before the Hub confirms it.
    private func showSafe(_ safe: Bool) {
        var reload: [ID] = []
        for i in messages.indices {
            let id = messages[i].id
            if safe, let r = messages[i].risk {
                cleared[id] = r
                messages[i].risk = nil
                messages[i].markedSafe = true
                if r == .dangerous, case .loaded = bodies[id] { reload.append(id) }
            } else if !safe, let r = cleared.removeValue(forKey: id) {
                messages[i].risk = r
                messages[i].markedSafe = false
                if r == .dangerous, case .loaded = bodies[id] {
                    explicitPictures.remove(id)
                    reload.append(id)
                }
            }
        }
        // Pictures follow the account's setting again (or go off again).
        for id in reload {
            Task { [weak self] in
                guard let self else { return }
                if let b = try? await self.store.api.body(messageId: id, loadRemote: self.isDangerous(id) ? false : nil) { self.bodies[id] = .loaded(b) }
            }
        }
    }

    /// The answer of "Check with AI".
    public func setAiCheck(_ check: AiCheck, of id: ID) {
        if let i = messages.firstIndex(where: { $0.id == id }) { messages[i].aiCheck = check }
    }

    /// Applies a local change (read, flag) before the feed confirms it.
    public func update(_ change: (inout ThreadSummary) -> Void) {
        if var t = thread {
            change(&t)
            thread = t
        }
    }

    private func handle(_ e: MailStore.ThreadEvent) {
        switch e {
        case .upsert(let t) where t.id == threadId:
            let grew = t.messageCount != (thread?.messageCount ?? t.messageCount)
            let readChanged = t.unreadCount != thread?.unreadCount || t.flagged != thread?.flagged
            let riskBefore = thread?.risk
            let riskChanged = thread != nil && t.risk != riskBefore
            thread = t
            var newRisk = false
            if riskChanged {
                if t.risk == nil { showSafe(true) } else if riskBefore == nil, !cleared.isEmpty { showSafe(false) } else { newRisk = true }
            }
            if grew || readChanged || newRisk { scheduleReload() }
        case .invalidate:
            scheduleReload()
        default:
            break
        }
    }

    private func scheduleReload() {
        reloadTask?.cancel()
        reloadTask = Task { [weak self] in
            try? await Task.sleep(for: .milliseconds(300))
            guard !Task.isCancelled else { return }
            await self?.load()
        }
    }
}
