import AppKit
import Observation
import OSLog
import PosternKit
import PosternShared
import SwiftUI
import UniformTypeIdentifiers

/// What a compose window (or the reply under a conversation) starts from.
struct ComposeRequest: Codable, Hashable, Sendable {
    enum Kind: Codable, Hashable, Sendable {
        case new(identityId: ID?, to: [Address])
        case reply(mode: ReplyMode, messageId: ID, threadId: ID)
        case draft(id: ID)
        /// A mailto: link (recipients, subject, text).
        case mailto(MailtoLink)
        /// What another app shared (Share menu, Services): text and files kept in the App Group.
        case share(id: String)
        /// A composer whose window closed before its message was safe: the same one again.
        case resume(key: String)
    }

    var id = UUID()
    var kind: Kind
    /// Files to attach once the message is open (a marked-up attachment).
    var files: [URL] = []

    static func new(identityId: ID? = nil, to: [Address] = [], files: [URL] = []) -> ComposeRequest {
        .init(kind: .new(identityId: identityId, to: to), files: files)
    }
}

/// A file on its way into the message: uploading, uploaded, or failed.
struct ComposeAttachment: Identifiable, Equatable {
    /// `sharing`: being put in OneDrive / Google Drive to go out as a link.
    enum State: Equatable { case uploading, sharing, done(Upload), failed(String) }
    let id: UUID
    var filename: String
    var size: Int64
    var contentType: String
    var state: State
    /// The bytes, kept for Quick Look and for retrying a failed upload.
    var data: Data?
    /// Larger than the Hub takes (alone, or with the other files): it can go as a cloud link.
    var tooLarge = false

    var upload: Upload? { if case .done(let u) = state { u } else { nil } }
}

/// One message being written: recipients, text, signature, quote and files, saved as a draft
/// on the engine (POST/PUT /drafts, 1.2 s after the last change) and sent from there.
@MainActor
@Observable
final class ComposeModel: Identifiable {
    /// `unopened`: the draft or the message answered couldn't be loaded; nothing can be typed or saved.
    enum Phase: Equatable { case loading, editing, sending, sent, failed(String), unopened(String) }
    enum SaveState: Equatable { case clean, dirty, saving, saved(Date), error(String) }

    let id = UUID()
    let store: MailStore
    let request: ComposeRequest
    private(set) var phase: Phase = .loading
    private(set) var saveState: SaveState = .clean

    private(set) var draftId: PosternKit.ID
    private var created = false
    /// The draft as saved on the Hub, for Handoff to another device (nil until it is saved).
    var handoffDraftId: ID? { created ? draftId : nil }
    private var baseUpdatedAt: String?

    var identityId: ID? { didSet { if identityId != oldValue { identityChanged(from: oldValue) } } }
    var identityTouched = false
    var smartFromHint: Identity?
    var to: [Address] = [] { didSet { changed(); scheduleSmartFrom() } }
    var cc: [Address] = [] { didSet { changed() } }
    var bcc: [Address] = [] { didSet { changed() } }
    /// Typed into To, Cc or Bcc and not a pill yet; Send and Close take it along.
    var typedTo = ""
    var typedCc = ""
    var typedBcc = ""
    var showCc = false
    var showBcc = false
    var subject = "" { didSet { changed() } }
    /// HTML of the signature block (nil: none). Shown under the text, not edited in it.
    private(set) var signature: String?
    private(set) var signatureRemoved = false
    /// The signature goes under the quote (the sender's setting for replies).
    private(set) var signatureBelow = false
    /// The Hub's reply prefill left the signature off because the address has none for replies
    /// (not the person): switching the sender may still bring one.
    private var signatureOffByDefault = false
    /// Quoted original or forwarded message, as it will be sent.
    private(set) var quote = ""
    var quoteShown = false
    private(set) var attachments: [ComposeAttachment] = []
    private(set) var replyMode: ReplyMode?
    /// Reply all: the To and Cc of the message being answered (for the "you were Bcc'd" hint).
    private(set) var originalVisible: [Address]?
    private(set) var inReplyToMessageId: ID?
    private(set) var forwardOfMessageId: ID?
    var includeOriginalAttachments = false { didSet { changed() } }
    private var inReplyToHeader: String?
    private var referencesHeader: [String]?
    private(set) var threadId: ID?
    var sendAt: Date?
    var followUpAt: Date?
    /// Send Later ▸ Archive after sending (on by default when Send and archive is turned on).
    var archiveAfterSend = false
    /// Ask the recipients for a read receipt (saved with the draft).
    var requestReadReceipt = false { didSet { if requestReadReceipt != oldValue { changed() } } }
    /// S/MIME: what the person chose for this message; nil leaves it to the certificate.
    var sign: Bool? { didSet { if sign != oldValue { changed() } } }
    private var certificates: [SmimeCertificate] = []
    /// Set when a newer version of the draft was saved elsewhere.
    var conflict: Draft?
    /// The editor; its text is read when saving.
    let editor = RichTextController()
    /// A menu bar command the view carries out (it owns the sheets and the send checks).
    enum MenuAction: Equatable { case send, sendAndArchive, attach, link, sendLater }
    var menuAction: MenuAction?

    // MARK: Safety net

    /// Composers that hold unsent text, by their key: flushed on Quit, and their copies on disk
    /// are not for picking up yet.
    private(set) static var open: [String: ComposeModel] = [:]
    /// The same for this composer's copy on disk, whatever its draft id becomes.
    let copyKey: String
    /// The text a send handed over and no later save has shown to be still a draft.
    private var handed: DraftInput?
    private var lastSaved: DraftInput?
    /// The outbox already had this message: the composer closes.
    private(set) var sentElsewhere: OutboxItem?
    /// An earlier version went out; this text is a new message now.
    private(set) var notice: String?
    private var copyTask: Task<Void, Never>?
    private var retryTask: Task<Void, Never>?
    private var revision = 0
    private var uploadFailures = 0
    private var loaded = false
    private var closing = false
    /// The window went while the message was on its way out: a failure brings it back.
    private var closedWhileSending = false

    private var saveTask: Task<Void, Never>?
    private var smartFromTask: Task<Void, Never>?
    private var loadingContent = true
    private static let log = Logger(subsystem: "app.postern", category: "compose")
    static let autosaveDelay: Duration = .milliseconds(1200)

    init(store: MailStore, request: ComposeRequest) {
        self.store = store
        self.request = request
        let id = if case .draft(let id) = request.kind { id } else { Self.newDraftId() }
        draftId = id
        copyKey = Self.newDraftId()
        editor.onChange = { [weak self] in self?.changed() }
        editor.onFiles = { [weak self] urls, inline in self?.attach(urls: urls, inline: inline) }
        editor.onImageData = { [weak self] data, name in self?.attachInlineImage(data, filename: name) }
        editor.onFileData = { [weak self] data, name, type in self?.attach(data: data, filename: name, contentType: type) }
        editor.onUploadInline = { [weak self] att, data in self?.uploadInline(att, data: data) }
        editor.templates = { [weak self] in self?.store.templates ?? [] }
        editor.fillTemplate = { [weak self] html, marker in self?.fillPlaceholders(html, html: true, cursorMarker: marker) ?? html }
        editor.onTemplate = { [weak self] t in self?.templateInserted(t) }
        editor.sendsOnReturn = { [weak self] in self?.store.settings.sendShortcut == "enter" }
        editor.onSend = { [weak self] in self?.menuAction = .send }
        editor.onLink = { [weak self] in self?.menuAction = .link }
        let api = store.api
        editor.loadPicture = { id in try? await api.uploadData(id) }
    }

    static func newDraftId() -> ID {
        let chars = Array("abcdefghijklmnopqrstuvwxyz0123456789")
        return "drf_" + String((0..<26).map { _ in chars.randomElement()! })
    }

    var identity: Identity? { store.identity(identityId) }
    var isReply: Bool { replyMode == .reply || replyMode == .replyAll }
    var isForward: Bool { replyMode == .forward }

    /// Send and archive applies: a reply or forward, the setting on, and a Hub that can do it.
    var canSendAndArchive: Bool {
        (inReplyToMessageId != nil || forwardOfMessageId != nil) && store.settings.sendAndArchive
            && store.hub?.has(MailCapability.sendAndArchive) == true
    }

    /// The Hub can ask for read receipts.
    var canRequestReadReceipt: Bool { store.hub?.has(MailCapability.readReceipts) == true }

    var windowTitle: String {
        let s = subject.trimmingCharacters(in: .whitespaces)
        if !s.isEmpty { return s }
        switch replyMode {
        case .reply, .replyAll: return String(localized: "Reply")
        case .forward: return String(localized: "Forward")
        case nil: return String(localized: "New Message")
        }
    }

    // MARK: Loading

    func load() async {
        // A window that comes back shows the composer as it was.
        guard !loaded else { return }
        loaded = true
        Self.open[copyKey] = self
        loadingContent = true
        certificates = SmimeCache.known(store.api)
        Task { certificates = await SmimeCache.refresh(store.api) }
        defer {
            loadingContent = false
            if phase == .loading { phase = .editing }
        }
        switch request.kind {
        case .resume:
            phase = .unopened(String(localized: "This draft is gone."))
        case .new(let identityId, let to):
            self.identityId = identityId ?? store.defaultIdentity?.id
            self.identityTouched = identityId != nil
            self.to = to
            signature = modeSignature(identity)
            editor.setHTML(DraftHTML.emptyBody, images: [:])
        case .mailto(let link):
            identityId = store.defaultIdentity?.id
            to = link.to
            cc = link.cc
            bcc = link.bcc
            showCc = !link.cc.isEmpty
            showBcc = !link.bcc.isEmpty
            subject = link.subject
            signature = modeSignature(identity)
            editor.setHTML(link.body.isEmpty ? DraftHTML.emptyBody : link.bodyHTML, images: [:])
            // The link's content is worth keeping as a draft even before the first keystroke.
            if !link.to.isEmpty || !link.subject.isEmpty || !link.body.isEmpty { changedAfterLoad = true }
        case .share(let id):
            identityId = store.defaultIdentity?.id
            signature = nonEmpty(identity?.signatureHtml)
            if let (share, files) = PendingShares.load(id) {
                subject = share.subject
                editor.setHTML(share.text.isEmpty ? DraftHTML.emptyBody : MailtoLink.textToHTML(share.text), images: [:])
                attach(urls: files)
                PendingShares.remove(id)
                changedAfterLoad = true
            } else {
                editor.setHTML(DraftHTML.emptyBody, images: [:])
            }
        case .reply(let mode, let messageId, let threadId):
            self.threadId = threadId
            replyMode = mode
            do {
                let p = try await store.api.prefill(mode: mode, messageId: messageId)
                apply(input: p)
                if mode == .forward { quoteShown = true }
                if mode == .replyAll, let d = try? await store.api.thread(threadId), let m = d.messages.first(where: { $0.id == messageId }) {
                    originalVisible = m.to + m.cc
                }
            } catch {
                phase = .unopened(error.localizedDescription)
                return
            }
        case .draft(let id):
            do {
                let d: Draft
                if let known = store.drafts.first(where: { $0.id == id }) { d = known } else {
                    guard let found = try await store.api.drafts().first(where: { $0.id == id }) else {
                        phase = .unopened(String(localized: "This draft is gone."))
                        return
                    }
                    d = found
                }
                created = true
                baseUpdatedAt = d.updatedAtRaw
                threadId = d.threadId
                attachments = d.attachments.filter { $0.contentId == nil }.map {
                    ComposeAttachment(id: UUID(), filename: $0.filename, size: $0.size, contentType: $0.contentType, state: .done($0))
                }
                await apply(draft: d)
            } catch {
                phase = .unopened(error.localizedDescription)
                return
            }
        }
        if !created {
            // New messages, replies and forwards start with the account's choice.
            requestReadReceipt = canRequestReadReceipt && store.settings.requestReadReceipts
        }
        archiveAfterSend = canSendAndArchive
        saveState = created ? .saved(Date()) : .clean
        if !request.files.isEmpty, phase == .loading {
            attach(urls: request.files)
            changedAfterLoad = true
        }
        if changedAfterLoad {
            changedAfterLoad = false
            loadingContent = false
            changed()
        }
    }

    /// Try Again on a composer that couldn't be opened.
    func reopen() async {
        guard case .unopened = phase else { return }
        phase = .loading
        loaded = false
        await load()
    }

    /// Set by a load whose content should be saved without an edit (a mailto: link).
    private var changedAfterLoad = false

    /// A reply written in a notification: the Hub's reply prefill with `text` on top, sent at
    /// once with the account's undo-send delay. Returns nil when it couldn't be sent.
    static func quickReply(store: MailStore, messageId: ID, threadId: ID, text: String) async -> (OutboxItem?, String?) {
        let m = ComposeModel(store: store, request: .init(kind: .reply(mode: .reply, messageId: messageId, threadId: threadId)))
        await m.load()
        if case .unopened(let e) = m.phase { return (nil, e) }
        m.editor.setHTML(MailtoLink.textToHTML(text), images: [:])
        let item = await m.send()
        if item == nil, case .failed(let e) = m.phase { return (nil, e) }
        return (item, nil)
    }

    /// The sender's signature for this kind of message: new mail, or replies and forwards.
    private func modeSignature(_ i: Identity?) -> String? {
        nonEmpty(i?.signatureHTML(for: replyMode))
    }

    private func nonEmpty(_ s: String?) -> String? {
        guard let s, !s.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return nil }
        return s
    }

    /// Fills the window from the Hub's prefill (reply/forward) or a template.
    private func apply(input p: DraftInput) {
        identityId = p.identityId ?? store.defaultIdentity?.id
        to = p.to
        cc = p.cc
        bcc = p.bcc
        showCc = !p.cc.isEmpty
        showBcc = !p.bcc.isEmpty
        subject = p.subject
        replyMode = p.replyMode ?? replyMode
        inReplyToMessageId = p.inReplyToMessageId
        forwardOfMessageId = p.forwardOfMessageId
        includeOriginalAttachments = p.includeOriginalAttachments ?? false
        inReplyToHeader = p.inReplyToHeader
        referencesHeader = p.referencesHeader
        let parts = DraftHTML.split(p.html, reply: true)
        signature = parts.signature ?? (parts.signatureRemoved ? nil : modeSignature(identity))
        signatureRemoved = parts.signatureRemoved
        signatureOffByDefault = parts.signatureRemoved
        signatureBelow = parts.signature != nil ? parts.signatureBelow : (replyMode != nil && identity?.signatureSet.placement == .below)
        quote = parts.quote
        editor.setHTML(parts.body, images: [:])
    }

    private func apply(draft d: Draft) async {
        identityId = d.identityId
        identityTouched = true
        to = d.to
        cc = d.cc
        bcc = d.bcc
        showCc = !d.cc.isEmpty
        showBcc = !d.bcc.isEmpty
        subject = d.subject
        replyMode = d.replyMode
        inReplyToMessageId = d.inReplyToMessageId
        forwardOfMessageId = d.forwardOfMessageId
        includeOriginalAttachments = d.includeOriginalAttachments
        inReplyToHeader = d.inReplyToHeader
        referencesHeader = d.referencesHeader.isEmpty ? nil : d.referencesHeader
        requestReadReceipt = d.requestReadReceipt
        sign = d.sign
        let parts = DraftHTML.split(d.html, reply: d.replyMode != nil)
        signature = parts.signature
        signatureRemoved = parts.signatureRemoved
        signatureBelow = parts.signatureBelow
        quote = parts.quote
        // Inline pictures: fetch the uploads they point to (cid:<contentId>).
        var images: [String: (Data, Upload)] = [:]
        for u in d.attachments where u.contentId != nil {
            if let data = try? await store.api.uploadData(u.id) { images["cid:\(u.contentId!)"] = (data, u) }
        }
        editor.setHTML(parts.body, images: images)
    }

    // MARK: Changes and saving

    private func changed() {
        guard !loadingContent, phase == .editing || phase == .loading || phase.isFailed else { return }
        revision += 1
        saveState = .dirty
        copyTask?.cancel()
        copyTask = Task { [weak self] in
            try? await Task.sleep(for: .milliseconds(250))
            guard !Task.isCancelled else { return }
            self?.keepCopy()
        }
        saveTask?.cancel()
        saveTask = Task { [weak self] in
            try? await Task.sleep(for: Self.autosaveDelay)
            guard !Task.isCancelled, let self else { return }
            // save() cancels a pending autosave: this one is no longer pending (it used to cancel itself, so
            // autosaves never reached the Hub and the window said "CancellationError").
            self.saveTask = nil
            await self.save()
        }
    }

    var bodyHTML: String { editor.html() }

    var html: String {
        DraftHTML.join(.init(body: bodyHTML, signature: signatureRemoved ? nil : signature, signatureRemoved: signatureRemoved, quote: quote,
                             signatureBelow: signatureBelow))
    }

    var isEmpty: Bool {
        to.isEmpty && cc.isEmpty && bcc.isEmpty && subject.trimmingCharacters(in: .whitespaces).isEmpty
            && attachments.isEmpty && DraftHTML.Parts(body: bodyHTML).bodyIsEmpty && replyMode == nil
    }

    var input: DraftInput {
        let inlineIds = editor.inlineUploadIds()
        var d = DraftInput(id: draftId, identityId: identityId, to: to, cc: cc, bcc: bcc, subject: subject, html: html,
                          attachmentIds: attachments.compactMap { $0.upload?.id } + inlineIds,
                          replyMode: replyMode, inReplyToMessageId: inReplyToMessageId, forwardOfMessageId: forwardOfMessageId,
                          includeOriginalAttachments: isForward ? includeOriginalAttachments : nil,
                          inReplyToHeader: inReplyToHeader, referencesHeader: referencesHeader, baseUpdatedAt: created ? baseUpdatedAt : nil)
        d.requestReadReceipt = requestReadReceipt ? true : nil
        d.sign = sign
        return d
    }

    /// The copy on this Mac until the Hub has the text (DraftSafe, as on the iPhone): it is what
    /// is left when the app quits or crashes first.
    func keepCopy() {
        copyTask?.cancel()
        if case .unopened = phase { return }
        guard phase != .sent, phase != .loading, saveState != .clean || uploadsPending || notice != nil,
              let owner = Self.owner(store) else { return }
        if case .saved = saveState, !uploadsPending { return }
        var body = input
        body.to += Recipients.parse(typedTo)
        body.cc += Recipients.parse(typedCc)
        body.bcc += Recipients.parse(typedBcc)
        DraftSafe.standard.write(UnsentDraft(owner: owner, draft: body, exists: created, handed: handed), key: copyKey)
    }

    private func dropCopy() {
        copyTask?.cancel()
        DraftSafe.standard.remove(key: copyKey)
    }

    static func owner(_ store: MailStore) -> String? {
        guard let session = AppDelegate.session, !session.isDemo, let hub = session.saved?.hubURL, let user = store.user?.id else { return nil }
        return DraftSafe.owner(hub: hub, userId: user)
    }

    /// Sent, discarded or safely in Drafts: nothing of this composer is left to look after.
    private func finish() {
        retryTask?.cancel()
        saveTask?.cancel()
        dropCopy()
        phase = .sent
        Self.open[copyKey] = nil
        Self.parked[copyKey] = nil
    }

    /// Saves now (creates the draft the first time). Empty new messages are not saved.
    @discardableResult
    func save(force: Bool = false) async -> Bool {
        saveTask?.cancel()
        guard phase == .editing || phase == .sending || phase.isFailed else { return false }
        if !created && isEmpty && !force { saveState = .clean; return true }
        saveState = .saving
        let saving = revision
        do {
            var body = input
            let d: Draft
            do {
                if created {
                    d = try await store.api.updateDraft(draftId, body)
                } else {
                    d = try await store.api.createDraft(body)
                    created = true
                }
            } catch let e as APIError where e.isAlreadySending || (created && e.isNotFound) {
                // Sent or deleted meanwhile. An older Hub answers "not found" for a message in
                // its outbox: it is asked before anything becomes a second draft.
                if let item = SendRecovery.item(in: try await store.api.outbox(), draftId: draftId) {
                    return try await alreadySending(item, body)
                }
                if e.isAlreadySending { throw e }
                // Deleted elsewhere: start a new one with the same content.
                d = try await createAgain(&body)
            }
            stored(d, body, revision: saving)
            return true
        } catch is CancellationError {
            saveState = .dirty // a newer save replaces this one
            keepCopy()
            return false
        } catch let e as APIError where e.isConflict && !e.isAlreadySending {
            conflict = (try? await store.api.drafts())?.first { $0.id == draftId }
            saveState = .error(String(localized: "Changed on another device"))
            keepCopy()
            return false
        } catch {
            Self.log.error("draft save failed: \(error.localizedDescription, privacy: .public)")
            saveState = .error(error.localizedDescription)
            keepCopy()
            return false
        }
    }

    private func createAgain(_ body: inout DraftInput) async throws -> Draft {
        draftId = Self.newDraftId()
        body.id = draftId
        body.baseUpdatedAt = nil
        let d = try await store.api.createDraft(body)
        created = true
        return d
    }

    /// The Hub stored this text: it is a draft there.
    private func stored(_ d: Draft, _ body: DraftInput, revision saving: Int) {
        baseUpdatedAt = d.updatedAtRaw
        threadId = d.threadId ?? threadId
        store.noteDraft(d)
        handed = nil
        lastSaved = body
        saveState = .saved(Date())
        if revision == saving { dropCopy() }
    }

    /// The draft is in the outbox. Text as it was handed over: the composer is done. Changed
    /// since: it becomes a new message, and says that the earlier one is on its way.
    private func alreadySending(_ item: OutboxItem, _ input: DraftInput) async throws -> Bool {
        var body = input
        if item.status == .failed {
            // It did not go out: back to the drafts, with what is here.
            let back = try await store.api.cancelOutbox(item.id)
            body.baseUpdatedAt = back.updatedAtRaw
            stored(try await store.api.updateDraft(draftId, body), body, revision: revision)
            notice = item.error
            if item.maybeSent {
                // Never sent again on the way: the person is asked, and Send is the answer.
                notice = SendRecovery.sendAgainQuestion
                if phase == .sending { phase = .editing; return false }
            }
            return true
        }
        store.noteOutbox(item)
        store.forgetDraft(draftId)
        if let was = handed ?? lastSaved, SendRecovery.sameMessage(was, body) {
            sentElsewhere = item
            saveState = .saved(Date())
            finish()
            ToastCenter.shared.show(SendRecovery.notice(item))
            return true
        }
        handed = nil
        let saving = revision
        let d = try await createAgain(&body)
        stored(d, body, revision: saving)
        notice = SendRecovery.earlierVersion(item)
        // Never sent on in the same breath: a second message only goes when the person says so.
        if phase == .sending { phase = .editing }
        ToastCenter.shared.show(SendRecovery.earlierVersion(item))
        return false
    }

    /// Conflict: keep this window's version (saved over the other one).
    func keepMine() async {
        guard let other = conflict else { return }
        baseUpdatedAt = other.updatedAtRaw
        conflict = nil
        await save(force: true)
    }

    /// Conflict: take the other device's version into this window.
    func useOther() async {
        guard let other = conflict else { return }
        conflict = nil
        baseUpdatedAt = other.updatedAtRaw
        loadingContent = true
        await apply(draft: other)
        loadingContent = false
        handed = nil
        lastSaved = nil
        saveState = .saved(Date())
        dropCopy()
    }

    // MARK: Signing (S/MIME)

    /// The certificate of the From address, when it has one.
    var signingCertificate: SmimeCertificate? {
        guard let email = identity?.email else { return nil }
        return certificates.first { $0.covers(email) }
    }

    /// The "Signed" toggle shows for an address with a certificate (and for a draft that asked
    /// to be signed, so it can be turned off).
    var offersSigning: Bool { signingCertificate != nil || sign == true }

    var isSigned: Bool {
        get { sign ?? signingCertificate?.signsByDefault ?? false }
        set { sign = newValue }
    }

    // MARK: From and signature

    var identitiesByMailbox: [(Mailbox?, [Identity])] {
        var out: [(Mailbox?, [Identity])] = []
        for mb in store.mailboxes {
            let ids = store.identities.filter { $0.mailboxId == mb.id }
            if !ids.isEmpty { out.append((mb, ids)) }
        }
        let known = Set(store.mailboxes.map(\.id))
        let orphans = store.identities.filter { !known.contains($0.mailboxId) }
        if !orphans.isEmpty { out.append((nil, orphans)) }
        return out
    }

    private func identityChanged(from old: ID?) {
        guard !loadingContent else { return }
        sign = nil // the choice was about the previous sender
        // Swap the signature only while it is still the previous sender's.
        let oldSig = modeSignature(store.identity(old))
        if (!signatureRemoved && (signature == oldSig || signature == nil)) || (signatureRemoved && signatureOffByDefault) {
            signature = modeSignature(identity)
            // The new sender has no signature for this kind of message: none, as the Hub would.
            signatureRemoved = replyMode != nil && signature == nil
            signatureOffByDefault = signatureRemoved
            signatureBelow = replyMode != nil && identity?.signatureSet.placement == .below
        }
        changed()
    }

    func chooseIdentity(_ id: ID) {
        identityTouched = true
        smartFromHint = nil
        identityId = id
    }

    func removeSignature() {
        signatureRemoved = true
        signatureOffByDefault = false
        changed()
    }

    func restoreSignature() {
        signatureRemoved = false
        signatureOffByDefault = false
        if signature == nil { signature = modeSignature(identity) ?? nonEmpty(identity?.signatureHtml) }
        changed()
    }

    /// Whether the sender has a signature that "Add My Signature" can bring back.
    var canRestoreSignature: Bool {
        signatureRemoved && (signature != nil || modeSignature(identity) != nil || nonEmpty(identity?.signatureHtml) != nil)
    }

    /// A signature that can be put under this message.
    struct SignatureChoice: Identifiable, Hashable {
        var id: String
        var label: String
        var html: String
    }

    /// Signatures that can be put under this message (Mail's Signature pop-up): the sender's
    /// signatures first, then other addresses' ones, each text once.
    var signatureChoices: [SignatureChoice] {
        // The library: all of it, the one assigned to this kind of message first.
        if store.has(MailCapability.signatureLibrary) {
            return SignatureLibraryRules.choices(store.signatureLibrary, for: identity, reply: replyMode != nil)
                .filter { !$0.html.isEmpty }
                .map { SignatureChoice(id: $0.id, label: $0.name, html: $0.html) }
        }
        var seen = Set<String>()
        var out: [SignatureChoice] = []
        let ordered = (identity.map { [$0] } ?? []) + store.identities.filter { $0.id != identityId }
        for i in ordered {
            for sig in i.signatureSet.signatures {
                guard let html = nonEmpty(sig.html), seen.insert(html).inserted else { continue }
                let label = i.id == identityId ? sig.name : "\(sig.name) – \(i.email)"
                out.append(SignatureChoice(id: "\(i.id)/\(sig.id)", label: label, html: html))
            }
        }
        return out
    }

    /// The signature under the message now (nil: none, or edited by hand).
    var signatureChoiceId: String? {
        guard !signatureRemoved, let sig = signature else { return nil }
        return signatureChoices.first { $0.html == sig }?.id
    }

    /// Puts one of the signatures under the message, or none (nil).
    func chooseSignature(_ choiceId: String?) {
        guard let choiceId, let choice = signatureChoices.first(where: { $0.id == choiceId }) else {
            removeSignature()
            return
        }
        signature = choice.html
        signatureRemoved = false
        signatureOffByDefault = false
        changed()
    }

    /// Moves the signature into the text so it can be edited for this message.
    func editSignatureInline() {
        guard let sig = signature else { return }
        editor.appendHTML(sig)
        signatureRemoved = true
        changed()
    }

    /// Smart From: for new mail, the sender you usually use with these people.
    private func scheduleSmartFrom() {
        guard !loadingContent, replyMode == nil, !to.isEmpty else { return }
        smartFromTask?.cancel()
        let recipients = to
        smartFromTask = Task { [weak self] in
            try? await Task.sleep(for: .milliseconds(400))
            guard let self, !Task.isCancelled, let id = try? await self.store.api.suggestIdentity(to: recipients), id != self.identityId,
                  let suggested = self.store.identity(id) else {
                self?.smartFromHint = nil
                return
            }
            if self.identityTouched { self.smartFromHint = suggested } else { self.identityId = id }
        }
    }

    /// A template put in with its ;shortcut or the Templates menu: its subject (placeholders
    /// filled in) is used when the message has none yet, and its files are added.
    private func templateInserted(_ t: MailTemplate) {
        if let s = t.subject?.trimmingCharacters(in: .whitespaces), !s.isEmpty, subject.trimmingCharacters(in: .whitespaces).isEmpty {
            subject = fillPlaceholders(s, html: false)
        }
        guard !t.attachments.isEmpty, store.hub?.has(MailCapability.templateAttachments) == true else { return }
        // Fresh copies of the template's files for this draft (POST /templates/{id}/use).
        let placeholders = t.attachments.map { u in
            ComposeAttachment(id: UUID(), filename: u.filename, size: u.size, contentType: u.contentType, state: .uploading)
        }
        attachments += placeholders
        Task {
            do {
                let uploads = try await store.api.useTemplate(t.id)
                attachments.removeAll { a in placeholders.contains { $0.id == a.id } }
                attachments += uploads.map { ComposeAttachment(id: UUID(), filename: $0.filename, size: $0.size, contentType: $0.contentType, state: .done($0)) }
                changed()
            } catch {
                attachments.removeAll { a in placeholders.contains { $0.id == a.id } }
                uploadFailures += 1
                ToastCenter.shared.show(String(localized: "Couldn't add the template's files: \(error.localizedDescription)"))
            }
        }
    }

    /// Fills {first name}, {date} and the other template placeholders: the first To recipient,
    /// the sender, this Mac's clock and the app's language.
    func fillPlaceholders(_ text: String, html: Bool, cursorMarker: String = "") -> String {
        commitRecipients()
        let me = identity
        let ctx = TemplateFill.Context(recipient: to.first, identityName: me?.name ?? "", identityEmail: me?.email ?? "",
                                       now: Date(), language: Bundle.main.preferredLocalizations.first ?? "en")
        return TemplateFill.fill(text, ctx, html: html, cursorMarker: cursorMarker)
    }

    /// The Templates menu: the template's text at the caret.
    func insertTemplate(_ t: MailTemplate) {
        editor.insertTemplate(t)
    }

    // MARK: Quote

    var quoteForDisplay: String { DraftHTML.quoteInner(quote) }

    func editQuote() {
        guard !quote.isEmpty else { return }
        editor.appendHTML(DraftHTML.quoteForEditing(quote), asQuote: isReply)
        quote = ""
        changed()
    }

    private var removedQuote: String?

    func removeQuote() {
        removedQuote = quote
        quote = ""
        changed()
        ToastCenter.shared.show(String(localized: "Quoted text removed")) { [weak self] in
            guard let self, let q = self.removedQuote else { return }
            self.quote = q
            self.changed()
        }
    }

    // MARK: Attachments

    func attach(urls: [URL], inline: Bool = false) {
        for url in urls {
            let access = url.startAccessingSecurityScopedResource()
            defer { if access { url.stopAccessingSecurityScopedResource() } }
            guard let data = try? Data(contentsOf: url) else {
                // Never left out without a word: it shows as failed, and sending asks.
                attachments.append(ComposeAttachment(id: UUID(), filename: url.lastPathComponent, size: 0, contentType: "application/octet-stream",
                                                     state: .failed(String(localized: "Couldn't read this file"))))
                continue
            }
            let type = UTType(filenameExtension: url.pathExtension)
            if inline, type?.conforms(to: .image) == true {
                attachInlineImage(data, filename: url.lastPathComponent)
            } else {
                attach(data: data, filename: url.lastPathComponent, contentType: type?.preferredMIMEType)
            }
        }
    }

    func attach(data: Data, filename: String, contentType: String?) {
        var a = ComposeAttachment(id: UUID(), filename: filename, size: Int64(data.count),
                                  contentType: contentType ?? "application/octet-stream", state: .uploading, data: data)
        // Over the Hub's limit (alone or with the files already here): not uploaded; offered as a
        // OneDrive / Google Drive link where the mailbox allows it.
        let limit = store.hub?.uploadLimit ?? 25 * 1024 * 1024
        let others = attachments.filter { !$0.tooLarge && $0.state != .sharing }.reduce(Int64(0)) { $0 + $1.size }
        if a.size > limit || others + a.size > limit {
            a.tooLarge = true
            a.state = .failed(tooLargeText(limit: limit, alone: a.size > limit))
            attachments.append(a)
            return
        }
        attachments.append(a)
        upload(a.id)
    }

    private func tooLargeText(limit: Int64, alone: Bool) -> String {
        let max = limit.formatted(.byteCount(style: .file))
        return alone ? String(localized: "Larger than \(max), the most your Hub sends.") : String(localized: "All files together would be over \(max).")
    }

    // MARK: Cloud links

    /// The sender's mailbox, when it can put large files in OneDrive or Google Drive.
    private var cloudMailbox: Mailbox? {
        guard store.hub?.has(MailCapability.cloudLinks) == true, let id = identity?.mailboxId, let mb = store.mailbox(id) else { return nil }
        return mb
    }

    /// Files can go out as links (the mailbox allows it).
    var canShareAsLink: Bool { cloudMailbox?.extras.has(MailboxExtras.cloudFiles) == true }

    /// The mailbox could allow links, but hasn't been asked yet.
    var canAllowLinks: Bool {
        guard let mb = cloudMailbox else { return false }
        return mb.extras.offers(MailboxExtras.cloudFiles) && !mb.extras.has(MailboxExtras.cloudFiles)
    }

    /// "Allow OneDrive links…" / "Allow Google Drive links…"
    var allowLinksTitle: String {
        cloudMailbox?.provider == "gmail" ? String(localized: "Allow Google Drive links…") : String(localized: "Allow OneDrive links…")
    }

    /// Puts the file in the mailbox account's OneDrive / Google Drive and adds a link to it to the
    /// text (after what's written, before the signature and the quote), in place of the file.
    func shareAsLink(_ id: UUID) {
        guard let mb = cloudMailbox, let i = attachments.firstIndex(where: { $0.id == id }) else { return }
        let a = attachments[i]
        let uploadId = a.upload?.id
        guard a.data != nil || uploadId != nil else { return }
        setState(id, .sharing)
        Task {
            do {
                let link = try await store.api.cloudLink(mailboxId: mb.id, data: uploadId == nil ? a.data : nil, filename: a.filename,
                                                         contentType: a.contentType, uploadId: uploadId)
                attachments.removeAll { $0.id == id }
                editor.appendHTML(link.html)
                changed()
            } catch {
                setState(id, .failed(String(localized: "Couldn't share it as a link: \(error.localizedDescription)")))
            }
        }
    }

    /// Asks Microsoft or Google for the cloud-files access (the browser opens, as when signing in again).
    func allowLinks() {
        guard let mb = cloudMailbox else { return }
        let extras = Array(Set(mb.extras.granted + [MailboxExtras.cloudFiles])).sorted()
        Task {
            do {
                let r = try await store.api.mailboxOAuthExtras(provider: mb.provider == "microsoft" ? "microsoft" : "gmail", mailboxId: mb.id,
                                                               extras: extras, loginHint: mb.email)
                if let url = URL(string: r.authUrl) { NSWorkspace.shared.open(url) }
                ToastCenter.shared.show(String(localized: "Finish in your browser, then share the file as a link."))
            } catch {
                ToastCenter.shared.show(error.localizedDescription)
            }
        }
    }

    private func upload(_ id: UUID) {
        guard let a = attachments.first(where: { $0.id == id }), let data = a.data else { return }
        setState(id, .uploading)
        Task {
            do {
                let u = try await store.api.upload(data: data, filename: a.filename, contentType: a.contentType)
                setState(id, .done(u))
                changed()
            } catch let e as APIError where e.status == 413 {
                if let i = attachments.firstIndex(where: { $0.id == id }) { attachments[i].tooLarge = true }
                setState(id, .failed(String(localized: "It's too large.")))
            } catch {
                setState(id, .failed(error.localizedDescription))
            }
        }
    }

    private func setState(_ id: UUID, _ s: ComposeAttachment.State) {
        if let i = attachments.firstIndex(where: { $0.id == id }) { attachments[i].state = s }
    }

    func retry(_ id: UUID) {
        guard let a = attachments.first(where: { $0.id == id }), !a.tooLarge else { return }
        upload(id)
    }

    func remove(_ id: UUID) {
        attachments.removeAll { $0.id == id }
        changed()
    }

    /// A picture pasted or dropped into the text: shown at once, uploaded inline (cid:).
    func attachInlineImage(_ data: Data, filename: String) {
        let att = editor.insertImage(data, filename: filename)
        uploadInline(att, data: data)
    }

    /// Uploads a picture that is already in the text. It goes out no larger than twice the width
    /// it is shown at (sharp on Retina screens), not at the camera's full size.
    func uploadInline(_ att: InlineImageAttachment, data: Data) {
        att.isUploading = true
        let filename = att.filename
        let shown = att.width ?? Int(RichTextHTML.maxImageWidth)
        Task {
            do {
                var body = data
                var type = UTType(filenameExtension: (filename as NSString).pathExtension)?.preferredMIMEType ?? "image/png"
                var name = filename
                if let small = RichTextHTML.scaledForMail(data, maxPixelWidth: shown * 2) {
                    body = small.data
                    type = small.contentType
                    if type == "image/png", !name.lowercased().hasSuffix(".png") { name = (name as NSString).deletingPathExtension + ".png" }
                }
                let u = try await store.api.upload(data: body, filename: name, contentType: type, inline: true)
                att.contentId = u.contentId
                att.uploadId = u.id
                att.src = nil
                att.isUploading = false
                changed()
            } catch {
                att.isUploading = false
                uploadFailures += 1
                ToastCenter.shared.show(String(localized: "Couldn't add the picture: \(error.localizedDescription)"))
                editor.remove(att)
            }
        }
    }

    var uploadsPending: Bool {
        attachments.contains { $0.state == .uploading || $0.state == .sharing } || editor.inlineUploadsPending()
    }

    // MARK: Sending

    enum SendProblem: Equatable { case noRecipients, invalid([String]), uploading, failedUploads, attachmentMentioned, noSubject }

    /// Checks that stop sending (or ask first).
    func problems() -> [SendProblem] {
        commitRecipients()
        var out: [SendProblem] = []
        let all = to + cc + bcc
        if all.isEmpty { out.append(.noRecipients) }
        let bad = all.map(\.email).filter { !Self.isValidEmail($0) }
        if !bad.isEmpty { out.append(.invalid(bad)) }
        if attachments.contains(where: { if case .failed = $0.state { true } else { false } }) { out.append(.failedUploads) }
        if subject.trimmingCharacters(in: .whitespaces).isEmpty { out.append(.noSubject) }
        if attachments.isEmpty && !includeOriginalAttachments && ComposeText.mentionsAttachment(html: bodyHTML) {
            out.append(.attachmentMentioned)
        }
        return out
    }

    nonisolated static func isValidEmail(_ s: String) -> Bool { Recipients.isAddress(s) }

    /// Recipient warnings: outside the organisation, reply all to many, Bcc hints.
    var recipientChecks: RecipientChecks {
        let typed = Recipients.parse(typedTo), typedC = Recipients.parse(typedCc), typedB = Recipients.parse(typedBcc)
        let own = store.identities.map(\.email) + store.mailboxes.map(\.email)
        return RecipientChecks(.init(to: to + typed, cc: cc + typedC, bcc: bcc + typedB,
                                     from: identity?.email ?? store.mailboxes.first?.email ?? "",
                                     isReplyAll: replyMode == .replyAll, originalVisible: originalVisible,
                                     ownAddresses: own, warnExternal: store.settings.warnExternalRecipients))
    }

    /// AccountSettings.confirmBeforeSend: ask "Send this message?" before sending.
    var confirmsBeforeSend: Bool { store.settings.confirmBeforeSend }

    func commitRecipients() {
        func take(_ typed: ReferenceWritableKeyPath<ComposeModel, String>, into list: ReferenceWritableKeyPath<ComposeModel, [Address]>) {
            guard !self[keyPath: typed].isEmpty else { return }
            let have = Set(self[keyPath: list].map { $0.email.lowercased() })
            let add = Recipients.parse(self[keyPath: typed]).filter { !have.contains($0.email.lowercased()) }
            self[keyPath: typed] = ""
            if !add.isEmpty { self[keyPath: list] += add }
        }
        take(\.typedTo, into: \.to)
        take(\.typedCc, into: \.cc)
        take(\.typedBcc, into: \.bcc)
    }

    /// Saves, then queues the draft. Returns the outbox item, or nil with `phase = .failed`.
    /// `archive`: Send and archive (the Hub archives the conversation once it has gone out);
    /// a scheduled send archives when Send Later ▸ Archive after sending is on.
    func send(archive: Bool = false) async -> OutboxItem? {
        guard phase == .editing || phase.isFailed else { return nil }
        retryTask?.cancel()
        notice = nil
        phase = .sending
        // Wait for uploads (up to five minutes). Only a message with every file in it goes.
        let failures = uploadFailures
        var waited = 0
        while uploadsPending && waited < 3000 {
            try? await Task.sleep(for: .milliseconds(100))
            waited += 1
        }
        if uploadsPending || uploadFailures != failures || failedAttachment != nil {
            return sendFailed(String(localized: "A file couldn't be uploaded. Remove it or try again."))
        }
        guard await save(force: true) else {
            // Changed since an earlier send: already said, and nothing goes out by itself.
            if phase == .editing { return nil }
            return sendFailed(saveStateMessage ?? String(localized: "The draft couldn't be saved."))
        }
        if phase == .sent { return nil } // the outbox had it already
        do {
            let undo = sendAt == nil ? store.settings.undoSendSeconds : nil
            let archiving = canSendAndArchive && (archive || (sendAt != nil && archiveAfterSend))
            handed = handed ?? lastSaved
            let item = try await store.api.sendDraft(draftId, SendRequest(sendAt: sendAt, undoSeconds: undo, followUpAt: followUpAt, archive: archiving))
            store.noteOutbox(item)
            store.forgetDraft(draftId)
            finish()
            return item
        } catch {
            // The answer may have been lost with the message queued.
            if let item = SendRecovery.item(in: (try? await store.api.outbox()) ?? [], draftId: draftId), item.status != .failed {
                store.noteOutbox(item)
                store.forgetDraft(draftId)
                finish()
                return item
            }
            askLater()
            return sendFailed(error.localizedDescription)
        }
    }

    private func sendFailed(_ message: String) -> OutboxItem? {
        phase = .failed(message)
        if closedWhileSending {
            closedWhileSending = false
            comeBack(String(localized: "Not saved. Your message is open again."))
        }
        return nil
    }

    /// After a send without an answer: save again until the Hub answers, which closes the
    /// composer if the message is in its outbox.
    private func askLater() {
        retryTask?.cancel()
        retryTask = Task { [weak self] in
            for wait in [3, 8, 20, 45, 60, 60, 60, 60] {
                try? await Task.sleep(for: .seconds(wait))
                guard !Task.isCancelled, let self, self.phase.isFailed || self.phase == .editing else { return }
                if await self.save(force: true) { return }
            }
        }
    }

    var saveStateMessage: String? { if case .error(let m) = saveState { m } else { nil } }

    private var failedAttachment: ComposeAttachment? {
        attachments.first { if case .failed = $0.state { true } else { false } }
    }

    /// Deletes the draft; the toast offers to bring it back.
    func discard() async {
        commitRecipients()
        saveTask?.cancel()
        let snapshot = input
        let wasCreated = created
        finish()
        if wasCreated {
            try? await store.api.deleteDraft(draftId)
            store.forgetDraft(draftId)
        }
        guard wasCreated || !isEmpty else { return }
        let api = store.api
        let st = store
        ToastCenter.shared.show(String(localized: "Draft deleted")) {
            var body = snapshot
            body.baseUpdatedAt = nil
            if let d = try? await api.createDraft(body) {
                st.noteDraft(d)
                ComposeRouter.shared.open(.init(kind: .draft(id: d.id)))
            }
        }
    }

    // MARK: Picking up again

    private static var recovering = false

    /// Unsent text a quit or a crash left on this Mac goes to Drafts, and says so.
    static func recoverCopies(_ store: MailStore) async {
        guard !recovering, let owner = owner(store), !store.identities.isEmpty else { return }
        recovering = true
        defer { recovering = false }
        let safe = DraftSafe.standard
        let left = safe.all(owner: owner).filter { open[$0.key] == nil }
        let found = await store.recover(left, from: safe)
        guard let last = found.last else { return }
        let text = found.count == 1 ? String(localized: "Unsent message saved to Drafts") : String(localized: "\(found.count) unsent messages saved to Drafts")
        ToastCenter.shared.show(text, actionTitle: String(localized: "Open")) { ComposeRouter.shared.open(.init(kind: .draft(id: last))) }
    }

    /// Quit: every unsent message is written to disk first. False: a file still uploading
    /// would be lost, and the person said to wait.
    static func mayQuit() -> Bool {
        for m in open.values {
            m.commitRecipients()
            m.keepCopy()
        }
        guard open.values.contains(where: \.uploadsPending) else { return true }
        let alert = NSAlert()
        alert.messageText = String(localized: "A file is still uploading. Quit anyway?")
        alert.informativeText = String(localized: "The message is kept, without that file.")
        alert.addButton(withTitle: String(localized: "Cancel"))
        alert.addButton(withTitle: String(localized: "Quit Anyway"))
        return alert.runModal() == .alertSecondButtonReturn
    }

    // MARK: Closing

    /// Everything typed is on the Hub: another composer can pick the draft up from there.
    var isSafeOnHub: Bool {
        if case .saved = saveState, created, !uploadsPending, failedAttachment == nil, notice == nil { return true }
        return false
    }

    /// Another window continues the draft: this composer is finished with it.
    func handOver() { finish() }

    /// Composers on their way back into a window, by their key.
    static var parked: [String: ComposeModel] = [:]

    /// Closing the window keeps the draft (saved now); empty new drafts are deleted, and a
    /// reply or forward closed without a change is not kept at all. Uploads go on and are saved
    /// with it. When it can't be saved, the message comes back in a window: false.
    @discardableResult
    func closeAndKeep() async -> Bool {
        if case .unopened = phase { Self.open[copyKey] = nil; Self.parked[copyKey] = nil; return true }
        if phase == .sending { closedWhileSending = true }
        guard !closing, phase == .editing || phase.isFailed else { return true }
        closing = true
        defer { closing = false }
        commitRecipients()
        if !uploadsPending && notice == nil {
            if !created && saveState == .clean { finish(); return true }
            if isEmpty && replyMode == nil {
                if created { try? await store.api.deleteDraft(draftId); store.forgetDraft(draftId) }
                finish()
                return true
            }
        }
        if uploadsPending {
            keepCopy()
            ToastCenter.shared.show(String(localized: "Saving when the files are uploaded…"))
            let before = Set(attachments.filter { if case .failed = $0.state { true } else { false } }.map(\.id))
            let failures = uploadFailures
            while uploadsPending { try? await Task.sleep(for: .milliseconds(100)) }
            let failed = attachments.first { a in if case .failed = a.state { !before.contains(a.id) } else { false } }
            if failed != nil || uploadFailures != failures {
                comeBack(failed.map { String(localized: "“\($0.filename)” could not be attached. Your message is open again.") }
                    ?? String(localized: "A file couldn't be uploaded. Remove it or try again."))
                return false
            }
        }
        var saved = false
        if case .saved = saveState, created { saved = true }
        if !saved { saved = await save(force: true) }
        if phase == .sent { return true }
        guard saved else {
            comeBack(String(localized: "Not saved. Your message is open again."))
            return false
        }
        let missing = failedAttachment?.filename
        finish()
        ToastCenter.shared.show(missing.map { String(localized: "Saved to Drafts without “\($0)”, which could not be attached.") }
            ?? String(localized: "Saved to Drafts"))
        return true
    }

    /// The window (or the reply under a conversation) is gone and the text is not safe on the
    /// Hub: it opens again in a window of its own.
    func comeBack(_ message: String) {
        keepCopy()
        guard AppDelegate.session?.phase == .ready else { return } // the copy stays on disk
        Self.parked[copyKey] = self
        ComposeRouter.shared.open(.init(kind: .resume(key: copyKey)))
        ToastCenter.shared.show(message)
    }
}

extension ComposeModel.Phase {
    var isFailed: Bool { if case .failed = self { true } else { false } }
}
