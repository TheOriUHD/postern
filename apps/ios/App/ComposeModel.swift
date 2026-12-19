import Observation
import PosternKit
import PosternShared
import SwiftUI
import UniformTypeIdentifiers

/// What a new message starts from.
struct ComposeRequest: Identifiable, Hashable {
    enum Kind: Hashable {
        case new(identityId: ID?)
        case reply(mode: ReplyMode, messageId: ID, threadId: ID)
        case draft(id: ID)
        case mailto(MailtoLink)
    }

    let id = UUID()
    var kind: Kind
    /// Files to attach once the message is open (shared from another app, dropped on Postern).
    var files: [URL] = []
    /// The share (PendingShares) these files came from; removed once they are attached.
    var shareId: String?

    static func new(identityId: ID? = nil) -> ComposeRequest { .init(kind: .new(identityId: identityId)) }
}

struct ComposeAttachment: Identifiable, Equatable {
    enum State: Equatable { case uploading, done(Upload), failed(String) }
    let id = UUID()
    var filename: String
    var size: Int64
    var state: State

    var upload: Upload? { if case .done(let u) = state { u } else { nil } }
}

/// One message being written, saved as a draft shortly after the last change and sent from
/// there. The text is edited as plain text; formatting written on another device is kept as
/// long as the text isn't changed here.
@MainActor
@Observable
final class ComposeModel {
    enum Phase: Equatable { case loading, editing, sending, done, failed(String) }

    let store: MailStore
    private let request: ComposeRequest
    private(set) var phase: Phase = .loading
    private(set) var saveError: String?
    /// A newer version of this draft was saved on another device: the user picks one.
    private(set) var conflict: Draft?

    private var draftId: PosternKit.ID
    private var created = false
    private var baseUpdatedAt: String?

    var identityId: PosternKit.ID? { didSet { if identityId != oldValue { identityChanged(from: oldValue) } } }
    var to: [Address] = [] { didSet { changed() } }
    var cc: [Address] = [] { didSet { changed() } }
    var bcc: [Address] = [] { didSet { changed() } }
    /// Typed in To, Cc or Bcc and not yet made into an address.
    var typedTo = ""
    var typedCc = ""
    var typedBcc = ""
    var subject = "" { didSet { changed() } }
    var text = "" { didSet { if text != oldValue { changed() } } }
    /// The signature's HTML under the text; nil for none.
    private(set) var signature: String?
    /// No signature: an empty marker is written so the Hub adds none either.
    private var signatureRemoved = false
    /// In a reply, the signature goes under the quoted text.
    private(set) var signatureBelow = false
    /// Picked, edited or removed by hand: switching the sender leaves it alone.
    private var signatureChosen = false
    private(set) var quote = ""
    private(set) var attachments: [ComposeAttachment] = []
    var sendAt: Date?
    var followUpAt: Date?

    private(set) var replyMode: ReplyMode?
    /// To and Cc of the message being replied to (the Bcc hint for Reply all).
    private var originalVisible: [Address]?
    private var inReplyToMessageId: PosternKit.ID?
    private var forwardOfMessageId: PosternKit.ID?
    private var includeOriginalAttachments = false
    private var inReplyToHeader: String?
    private var referencesHeader: [String]?

    /// The body as it was loaded, so unchanged text goes back exactly as it came.
    private var loadedHTML = ""
    private var loadedText = ""
    private var inlineIds: [PosternKit.ID] = []
    private var saveTask: Task<Void, Never>?
    private var loadingContent = true

    /// Who the copy on this device belongs to; nil keeps none (the demo).
    private let owner: String?
    private var copyKey = ""
    private var copyTask: Task<Void, Never>?
    /// Counts changes, so a save only drops the copy of what it actually saved.
    private var revision = 0
    /// Composers on screen: their copies are not for picking up yet.
    static var open: Set<String> = []

    init(store: MailStore, request: ComposeRequest, owner: String?) {
        self.store = store
        self.request = request
        self.owner = owner
        if case .draft(let id) = request.kind {
            draftId = id
        } else {
            let chars = Array("abcdefghijklmnopqrstuvwxyz0123456789")
            draftId = "drf_" + String((0..<26).map { _ in chars.randomElement()! })
        }
        copyKey = draftId
    }

    var identity: Identity? { store.identity(identityId) }

    var title: String {
        let s = subject.trimmingCharacters(in: .whitespaces)
        if !s.isEmpty { return s }
        return switch replyMode {
        case .reply, .replyAll: String(localized: "Reply")
        case .forward: String(localized: "Forward")
        case nil: String(localized: "New Message")
        }
    }

    var hasFormatting: Bool { loadedHTML.contains(/<(b|strong|i|em|u|a|ul|ol|img|table|h[1-6]|blockquote)[\s>\/]/) }

    // MARK: Loading

    func load() async {
        defer {
            loadingContent = false
            if phase == .loading { phase = .editing }
        }
        switch request.kind {
        case .new(let identity):
            identityId = identity ?? store.defaultIdentity?.id
            signature = defaultSignature
        case .mailto(let link):
            identityId = store.defaultIdentity?.id
            to = link.to
            cc = link.cc
            bcc = link.bcc
            subject = link.subject
            text = link.body
            signature = defaultSignature
        case .reply(let mode, let messageId, _):
            replyMode = mode
            do {
                let p = try await store.api.prefill(mode: mode, messageId: messageId)
                identityId = p.identityId ?? store.defaultIdentity?.id
                (to, cc, bcc, subject) = (p.to, p.cc, p.bcc, p.subject)
                replyMode = p.replyMode ?? mode
                inReplyToMessageId = p.inReplyToMessageId
                forwardOfMessageId = p.forwardOfMessageId
                includeOriginalAttachments = p.includeOriginalAttachments ?? false
                inReplyToHeader = p.inReplyToHeader
                referencesHeader = p.referencesHeader
                take(html: p.html, reply: true)
                // An older Hub writes no signature into the reply.
                if signature == nil && !signatureRemoved {
                    signature = defaultSignature
                    signatureBelow = !quote.isEmpty && identity?.signatureSet.placement == .below
                }
                if replyMode == .replyAll, case .reply(_, _, let threadId) = request.kind,
                   let m = try? await store.api.thread(threadId).messages.first(where: { $0.id == messageId }) {
                    originalVisible = m.to + m.cc
                }
            } catch {
                phase = .failed(error.localizedDescription)
            }
        case .draft(let id):
            do {
                var found = store.drafts.first { $0.id == id }
                if found == nil { found = try await store.api.drafts().first { $0.id == id } }
                guard let d = found else {
                    phase = .failed(String(localized: "This draft is gone."))
                    return
                }
                created = true
                apply(draft: d)
            } catch {
                phase = .failed(error.localizedDescription)
            }
        }
        for url in request.files { attach(url: url) }
        if let share = request.shareId { PendingShares.remove(share) }
    }

    /// The saved draft's id, once there is one on the Hub (Handoff continues it elsewhere).
    var handoffDraftId: PosternKit.ID? { created ? draftId : nil }

    private func apply(draft d: Draft) {
        baseUpdatedAt = d.updatedAtRaw
        identityId = d.identityId ?? store.defaultIdentity?.id
        (to, cc, bcc, subject) = (d.to, d.cc, d.bcc, d.subject)
        replyMode = d.replyMode
        inReplyToMessageId = d.inReplyToMessageId
        forwardOfMessageId = d.forwardOfMessageId
        includeOriginalAttachments = d.includeOriginalAttachments
        inReplyToHeader = d.inReplyToHeader
        referencesHeader = d.referencesHeader.isEmpty ? nil : d.referencesHeader
        take(html: d.html, reply: d.replyMode != nil)
        attachments = d.attachments.filter { $0.contentId == nil }.map { ComposeAttachment(filename: $0.filename, size: $0.size, state: .done($0)) }
        inlineIds = d.attachments.filter { $0.contentId != nil }.map(\.id)
    }

    private func take(html: String, reply: Bool) {
        let parts = DraftHTML.split(html, reply: reply)
        signature = parts.signature
        signatureRemoved = parts.signatureRemoved
        signatureBelow = parts.signatureBelow
        quote = parts.quote
        loadedHTML = parts.body
        loadedText = Self.plainText(parts.body)
        text = loadedText
    }

    private func nonEmpty(_ s: String?) -> String? {
        guard let s, !s.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return nil }
        return s
    }

    private func identityChanged(from old: PosternKit.ID?) {
        guard !loadingContent else { return }
        // Swap the signature only while it is still the previous sender's (for new mail or replies).
        let before = nonEmpty(store.identity(old)?.signatureHTML(for: replyMode))
        if !signatureChosen, signature == before {
            signature = defaultSignature
            // A reply without a signature keeps saying so, or the Hub would add one.
            signatureRemoved = signature == nil && (replyMode != nil || signatureRemoved)
            if replyMode != nil, !quote.isEmpty { signatureBelow = identity?.signatureSet.placement == .below }
        }
        changed()
    }

    /// Readable text of a bit of draft HTML.
    static func plainText(_ html: String) -> String {
        var s = html.replacingOccurrences(of: "\n", with: " ")
        s = s.replacingOccurrences(of: #"<br\s*/?>\s*</(p|div)>"#, with: "</$1>", options: [.regularExpression, .caseInsensitive])
        s = s.replacingOccurrences(of: #"<br\s*/?>|</(p|div|li|h[1-6]|blockquote|tr)>"#, with: "\n", options: [.regularExpression, .caseInsensitive])
        s = s.replacingOccurrences(of: "<[^>]*>", with: "", options: .regularExpression)
        for (entity, char) in [("&nbsp;", " "), ("&lt;", "<"), ("&gt;", ">"), ("&quot;", "\""), ("&#39;", "'"), ("&amp;", "&")] {
            s = s.replacingOccurrences(of: entity, with: char)
        }
        return s.trimmingCharacters(in: .newlines)
    }

    // MARK: Saving

    private var bodyHTML: String {
        if !loadedHTML.isEmpty && text == loadedText { return loadedHTML }
        return text.isEmpty ? DraftHTML.emptyBody : MailtoLink.textToHTML(text)
    }

    func commit(_ typed: ReferenceWritableKeyPath<ComposeModel, String>, into list: ReferenceWritableKeyPath<ComposeModel, [Address]>) {
        let parsed = Recipients.parse(self[keyPath: typed])
        self[keyPath: typed] = ""
        for a in parsed where !self[keyPath: list].contains(where: { $0.email.caseInsensitiveCompare(a.email) == .orderedSame }) {
            self[keyPath: list].append(a)
        }
    }

    /// Send and Close must not leave a half-confirmed address behind.
    func commitRecipients() {
        commit(\.typedTo, into: \.to)
        commit(\.typedCc, into: \.cc)
        commit(\.typedBcc, into: \.bcc)
    }

    private var isEmpty: Bool {
        to.isEmpty && cc.isEmpty && bcc.isEmpty && subject.trimmingCharacters(in: .whitespaces).isEmpty
            && attachments.isEmpty && text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && replyMode == nil
    }

    private var input: DraftInput {
        let html = DraftHTML.join(.init(body: bodyHTML, signature: signatureRemoved ? nil : signature, signatureRemoved: signatureRemoved, quote: quote,
                                        signatureBelow: signatureBelow))
        return DraftInput(id: draftId, identityId: identityId, to: to, cc: cc, bcc: bcc, subject: subject, html: html,
                          attachmentIds: attachments.compactMap { $0.upload?.id } + inlineIds,
                          replyMode: replyMode, inReplyToMessageId: inReplyToMessageId, forwardOfMessageId: forwardOfMessageId,
                          includeOriginalAttachments: replyMode == .forward ? includeOriginalAttachments : nil,
                          inReplyToHeader: inReplyToHeader, referencesHeader: referencesHeader, baseUpdatedAt: created ? baseUpdatedAt : nil)
    }

    // MARK: Signature and templates

    /// The sender's signature for this kind of message (new mail, or a reply or forward).
    private var defaultSignature: String? { nonEmpty(identity?.signatureHTML(for: replyMode)) }

    /// The sender's signatures, to pick from.
    var signatures: [Signature] { identity?.signatureSet.signatures ?? [] }

    /// The sender's signature this message has, unchanged; nil when it has none or one edited here.
    var signatureID: String? {
        guard let signature else { return nil }
        return signatures.first { $0.html == signature }?.id
    }

    /// One of the sender's signatures, or none.
    func use(_ chosen: Signature?) {
        set(signature: chosen?.html)
    }

    func removeSignature() { set(signature: nil) }

    /// The signature changed for this message only (pictures and formatting kept).
    func set(signature html: String?) {
        signature = nonEmpty(html)
        signatureRemoved = signature == nil
        signatureChosen = true
        changed()
    }

    func insert(_ template: MailTemplate) {
        append(Self.plainText(template.html))
        if let s = template.subject, !s.isEmpty, subject.trimmingCharacters(in: .whitespaces).isEmpty { subject = s }
    }

    private func append(_ more: String) {
        var base = text
        while base.hasSuffix("\n") { base.removeLast() }
        text = base.isEmpty ? more : base + "\n\n" + more
    }

    // MARK: The copy on this device

    /// Written moments after each change, and at once when the app leaves the screen.
    func keepCopy() {
        copyTask?.cancel()
        guard let owner, phase == .editing || phase == .sending, !nothingToKeep else { return }
        var body = input
        for (typed, list) in [(typedTo, \DraftInput.to), (typedCc, \DraftInput.cc), (typedBcc, \DraftInput.bcc)] {
            body[keyPath: list] += Recipients.parse(typed)
        }
        DraftSafe.standard.write(UnsentDraft(owner: owner, draft: body, exists: created), key: copyKey)
    }

    private func dropCopy() {
        copyTask?.cancel()
        DraftSafe.standard.remove(key: copyKey)
    }

    func appeared() { Self.open.insert(copyKey) }
    func disappeared() { Self.open.remove(copyKey) }

    func changed() {
        guard !loadingContent, phase == .editing else { return }
        revision += 1
        copyTask?.cancel()
        copyTask = Task { [weak self] in
            try? await Task.sleep(for: .milliseconds(250))
            guard !Task.isCancelled else { return }
            self?.keepCopy()
        }
        saveTask?.cancel()
        saveTask = Task { [weak self] in
            try? await Task.sleep(for: .milliseconds(1200))
            guard !Task.isCancelled, let self else { return }
            // save() cancels a pending autosave; this one is no longer pending.
            self.saveTask = nil
            await self.save()
        }
    }

    @discardableResult
    private func save(force: Bool = false) async -> Bool {
        saveTask?.cancel()
        if !created && isEmpty && !force { return true }
        // Waiting for the user to pick a version: autosaves would only hit the conflict again.
        if conflict != nil && !force { return false }
        let saving = revision
        do {
            var body = input
            let d: Draft
            if created {
                do {
                    d = try await store.api.updateDraft(draftId, body)
                } catch let e as APIError where e.isNotFound {
                    d = try await create(&body)
                } catch let e as APIError where e.isConflict {
                    // Changed on another device meanwhile: ask which version to keep (as the Mac
                    // and web do) instead of leaving two drafts. The copy on this device stays.
                    if let other = try? await store.api.drafts().first(where: { $0.id == draftId }) {
                        conflict = other
                        saveError = String(localized: "Changed on another device")
                        return false
                    }
                    d = try await create(&body)
                }
            } else {
                d = try await store.api.createDraft(body)
                created = true
            }
            baseUpdatedAt = d.updatedAtRaw
            store.noteDraft(d)
            saveError = nil
            if revision == saving { dropCopy() }
            return true
        } catch {
            saveError = error.localizedDescription
            return false
        }
    }

    /// Conflict: this device's version is saved over the other one.
    func keepMine() async {
        guard let other = conflict else { return }
        baseUpdatedAt = other.updatedAtRaw
        conflict = nil
        saveError = nil
        await save(force: true)
    }

    /// Conflict: the other device's version replaces what is on screen.
    func useOther() {
        guard let other = conflict else { return }
        conflict = nil
        saveError = nil
        saveTask?.cancel()
        loadingContent = true
        apply(draft: other)
        loadingContent = false
        dropCopy()
    }

    private func create(_ body: inout DraftInput) async throws -> Draft {
        let chars = Array("abcdefghijklmnopqrstuvwxyz0123456789")
        draftId = "drf_" + String((0..<26).map { _ in chars.randomElement()! })
        body.id = draftId
        body.baseUpdatedAt = nil
        return try await store.api.createDraft(body)
    }

    // MARK: Attachments

    func attach(url: URL) {
        let access = url.startAccessingSecurityScopedResource()
        defer { if access { url.stopAccessingSecurityScopedResource() } }
        guard let data = try? Data(contentsOf: url) else { return }
        attach(data: data, filename: url.lastPathComponent, contentType: UTType(filenameExtension: url.pathExtension)?.preferredMIMEType)
    }

    func attach(data: Data, filename: String, contentType: String?) {
        let a = ComposeAttachment(filename: filename, size: Int64(data.count), state: .uploading)
        attachments.append(a)
        Task {
            let state: ComposeAttachment.State
            do {
                state = .done(try await store.api.upload(data: data, filename: filename, contentType: contentType ?? "application/octet-stream"))
            } catch {
                state = .failed(error.localizedDescription)
            }
            if let i = attachments.firstIndex(where: { $0.id == a.id }) {
                attachments[i].state = state
                changed()
            }
        }
    }

    func remove(_ id: UUID) {
        attachments.removeAll { $0.id == id }
        changed()
    }

    // MARK: Sending

    var canSend: Bool { phase == .editing && (!(to + cc + bcc).isEmpty || [typedTo, typedCc, typedBcc].contains { $0.contains("@") }) && !attachments.contains { $0.state == .uploading } }

    /// Why the message can't go as it is (the Hub would refuse it): fixed before sending.
    var blocker: String? {
        let bad = (to + cc + bcc).map(\.email).filter { !Recipients.isAddress($0) }
        if !bad.isEmpty { return String(localized: "\(bad.joined(separator: ", ")) doesn’t look like an email address.") }
        return nil
    }

    /// Recipient warnings: outside the organisation, Reply all to many, Bcc hints.
    var recipientChecks: RecipientChecks {
        RecipientChecks(.init(to: to, cc: cc, bcc: bcc, from: identity?.email ?? "", isReplyAll: replyMode == .replyAll,
                              originalVisible: originalVisible, ownAddresses: store.identities.map(\.email) + store.mailboxes.map(\.email),
                              warnExternal: store.settings.warnExternalRecipients))
    }

    /// One question before sending.
    struct SendQuestion: Equatable {
        var title: String
        var message: String
    }

    /// Every question before sending, in the order they are asked: the warnings, then
    /// "Send this message?" when the account asks for it (or Reply all goes to many people).
    var sendQuestions: [SendQuestion] {
        var out = warnings.map { SendQuestion(title: String(localized: "Send anyway?"), message: $0) }
        let checks = recipientChecks
        if store.settings.confirmBeforeSend || checks.replyAllCount != nil {
            out.append(SendQuestion(title: String(localized: "Send this message?"), message: checks.confirmSummary))
        }
        return out
    }

    /// Every reason to ask before sending, in the order they are asked.
    var warnings: [String] {
        var out: [String] = []
        if attachments.contains(where: { if case .failed = $0.state { true } else { false } }) { out.append(String(localized: "A file couldn’t be uploaded and won’t be sent.")) }
        if attachments.isEmpty && !includeOriginalAttachments && ComposeText.textMentionsAttachment(text) {
            out.append(String(localized: "You mention an attachment, but none is added."))
        }
        if subject.trimmingCharacters(in: .whitespaces).isEmpty { out.append(String(localized: "This message has no subject.")) }
        return out
    }

    func send() async -> OutboxItem? {
        phase = .sending
        guard await save(force: true) else {
            phase = .failed(saveError ?? String(localized: "The draft couldn’t be saved."))
            return nil
        }
        do {
            let undo = sendAt == nil ? store.settings.undoSendSeconds : nil
            let item = try await store.api.sendDraft(draftId, SendRequest(sendAt: sendAt, undoSeconds: undo, followUpAt: followUpAt))
            store.noteOutbox(item)
            store.forgetDraft(draftId)
            dropCopy()
            phase = .done
            return item
        } catch {
            phase = .failed(error.localizedDescription)
            return nil
        }
    }

    func keepEditing() { phase = .editing }

    func discard() async {
        saveTask?.cancel()
        dropCopy()
        phase = .done
        if created {
            try? await store.api.deleteDraft(draftId)
            store.forgetDraft(draftId)
        }
    }

    /// Nothing written yet, or a reply nobody has touched: closing needn't ask.
    var nothingToKeep: Bool {
        isEmpty || (!created && replyMode != nil && text == loadedText && attachments.isEmpty)
    }

    /// Closing keeps the draft; an empty new one is dropped. Returns true when one was kept.
    func closeAndKeep() async -> Bool {
        guard phase == .editing else { return false }
        if isEmpty {
            await discard()
            return false
        }
        // An untouched reply leaves nothing behind.
        if !created && replyMode != nil && text == loadedText && attachments.isEmpty {
            phase = .done
            return false
        }
        saveTask?.cancel()
        keepCopy()
        let ok = await save(force: true)
        copyTask?.cancel()
        phase = .done
        return ok
    }
}
