import Observation
import PosternKit
import PosternShared
import SwiftUI
import UniformTypeIdentifiers

/// What a new message starts from.
struct ComposeRequest: Identifiable, Hashable {
    enum Kind: Hashable {
        case new(identityId: PosternKit.ID?)
        case reply(mode: ReplyMode, messageId: PosternKit.ID, threadId: PosternKit.ID)
        case draft(id: PosternKit.ID)
        case mailto(MailtoLink)
        /// A composer that closed before its message was safe: the same one again.
        case resume(key: String)
    }

    let id = UUID()
    var kind: Kind
    /// Files to attach once the message is open (shared from another app, dropped on Postern).
    var files: [URL] = []
    /// The share (PendingShares) these files came from; removed once they are attached.
    var shareId: String?

    static func new(identityId: PosternKit.ID? = nil) -> ComposeRequest { .init(kind: .new(identityId: identityId)) }
}

struct ComposeAttachment: Identifiable, Equatable {
    enum State: Equatable { case uploading, done(Upload), failed(String) }
    let id = UUID()
    var filename: String
    var size: Int64
    var state: State

    var upload: Upload? { if case .done(let u) = state { u } else { nil } }
}

/// A file shared as a link to the sender's OneDrive or Google Drive instead of attached.
struct ComposeLink: Identifiable, Equatable {
    enum State: Equatable { case uploading, done(CloudLink), failed(String) }
    let id = UUID()
    var filename: String
    var size: Int64
    var state: State

    var link: CloudLink? { if case .done(let l) = state { l } else { nil } }
}

/// A file over the size limit: share it as a link, allow links first, or leave it.
struct Oversized: Identifiable {
    enum Offer { case link, allow, none }
    let id = UUID()
    var filename: String
    var size: Int64
    var limit: Int64
    var offer: Offer
    var provider: String
    /// A new file, or one already attached (`attachment`).
    var data: Data?
    var contentType: String?
    var attachment: UUID?
}

/// One message being written, saved as a draft shortly after the last change and sent from
/// there. The text is edited rich (BodyEditor, the HTML every Postern editor shares), or as
/// plain text for a plain-text message.
@MainActor
@Observable
final class ComposeModel {
    /// `unopened`: the draft or the message answered couldn't be loaded; nothing can be typed or saved.
    enum Phase: Equatable { case loading, editing, sending, done, failed(String), unopened(String) }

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
    /// The user picked the sender: Smart From only suggests from then on.
    private(set) var identityTouched = false
    /// Smart From's sender for these recipients, when the user picked another one.
    private(set) var smartFromHint: Identity?
    private var smartFromTask: Task<Void, Never>?
    var to: [Address] = [] { didSet { changed(); if to != oldValue { scheduleSmartFrom() } } }
    var cc: [Address] = [] { didSet { changed() } }
    var bcc: [Address] = [] { didSet { changed() } }
    /// Typed in To, Cc or Bcc and not yet made into an address.
    var typedTo = ""
    var typedCc = ""
    var typedBcc = ""
    var subject = "" { didSet { changed() } }
    /// The message text and its formatting.
    let editor = BodyEditor()
    /// The text without formatting.
    var text: String { editor.plainString }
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
    /// Ask the recipients for a read receipt (saved with the draft).
    var requestReadReceipt = false { didSet { if requestReadReceipt != oldValue { changed() } } }
    /// S/MIME: what the person chose for this message; nil leaves it to the certificate.
    var sign: Bool? { didSet { if sign != oldValue { changed() } } }
    private var certificates: [SmimeCertificate] = []
    /// Send later: archive the conversation once it has gone out.
    var archiveAfterSending = false
    /// The conversation this replies to or forwards from (Send and archive).
    private(set) var threadId: PosternKit.ID?
    private(set) var links: [ComposeLink] = []
    /// A file that is too large to attach, waiting for an answer.
    var oversized: Oversized?
    private var maxUploadBytes = UploadLimit.fallback

    private(set) var replyMode: ReplyMode?
    /// To and Cc of the message being replied to (the Bcc hint for Reply all).
    private var originalVisible: [Address]?
    private var inReplyToMessageId: PosternKit.ID?
    private var forwardOfMessageId: PosternKit.ID?
    /// Forwarding: the original message's files go along (the Hub adds them at send).
    var includeOriginalAttachments = false { didSet { if includeOriginalAttachments != oldValue { changed() } } }
    /// The forwarded message had files, so they can be put back after "Leave Out".
    private(set) var forwardHasAttachments = false
    private var inReplyToHeader: String?
    private var referencesHeader: [String]?

    /// The body as it was loaded, so unchanged text goes back exactly as it came.
    private var loadedHTML = ""
    /// The draft's inline pictures (uploads with a Content-ID).
    private var inlineUploads: [Upload] = []
    private var saveTask: Task<Void, Never>?
    private var loadingContent = true

    /// Who the copy on this device belongs to; nil keeps none (the demo).
    private let owner: String?
    private(set) var copyKey = ""
    private var copyTask: Task<Void, Never>?
    /// Counts changes, so a save only drops the copy of what it actually saved.
    private var revision = 0
    /// Composers on screen, or still saving: their copies are not for picking up yet.
    static var open: Set<String> = []
    /// Composers on their way back onto the screen, by their key.
    static var parked: [String: ComposeModel] = [:]
    /// The text a send handed over and no later save has shown to be still a draft.
    private var handed: DraftInput?
    private var lastSaved: DraftInput?
    /// The outbox already had this message: the composer closes.
    private(set) var sentElsewhere: OutboxItem?
    /// An earlier version went out; this text is a new message now.
    private(set) var notice: String?
    private var retryTask: Task<Void, Never>?
    private var loaded = false
    private var closing = false
    private var uploadFailures = 0

    init(store: MailStore, request: ComposeRequest, owner: String?) {
        self.store = store
        self.request = request
        self.owner = owner
        if case .draft(let id) = request.kind {
            draftId = id
        } else {
            draftId = Self.newDraftId()
        }
        copyKey = draftId
        connectEditor()
    }

    /// Connects the editor to this message.
    private func connectEditor() {
        let store = store
        editor.templates = { store.templates }
        editor.onTemplate = { [weak self] in self?.templateInserted($0) }
        editor.fillTemplate = { [weak self] html in
            guard let self else { return html }
            return TemplateFill.fill(html, self.fillContext(), html: true)
        }
        editor.onChange = { [weak self] in self?.changed() }
        editor.onUploadInline = { [weak self] att, data in self?.uploadInline(att, data: data) }
        editor.loadUpload = { id in try? await store.api.uploadData(id) }
    }

    private static func newDraftId() -> PosternKit.ID {
        let chars = Array("abcdefghijklmnopqrstuvwxyz0123456789")
        return "drf_" + String((0..<26).map { _ in chars.randomElement()! })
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

    var isPlain: Bool { editor.isPlain }

    // MARK: Loading

    func load() async {
        // A composer that comes back shows what it had.
        guard !loaded else { return }
        loaded = true
        defer {
            loadingContent = false
            if phase == .loading { phase = .editing }
        }
        certificates = SmimeCache.known(store.api)
        Task { certificates = await SmimeCache.refresh(store.api) }
        if store.can(MailCapability.cloudLinks) { maxUploadBytes = await UploadLimit.fetch(store.api) }
        let wantsReceipt = store.can(MailCapability.readReceipts) && store.settings.requestReadReceipts
        archiveAfterSending = store.settings.sendAndArchive
        switch request.kind {
        case .resume:
            phase = .unopened(String(localized: "This draft is gone."))
        case .new(let identity):
            requestReadReceipt = wantsReceipt
            identityId = identity ?? store.defaultIdentity?.id
            identityTouched = identity != nil
            applyComposeFont()
            editor.setHTML("")
            signature = defaultSignature
        case .mailto(let link):
            requestReadReceipt = wantsReceipt
            identityId = store.defaultIdentity?.id
            to = link.to
            cc = link.cc
            bcc = link.bcc
            subject = link.subject
            applyComposeFont()
            editor.setHTML(MailtoLink.textToHTML(link.body))
            signature = defaultSignature
        case .reply(let mode, let messageId, let thread):
            replyMode = mode
            threadId = thread
            do {
                let p = try await store.api.prefill(mode: mode, messageId: messageId)
                identityId = p.identityId ?? store.defaultIdentity?.id
                applyComposeFont()
                (to, cc, bcc, subject) = (p.to, p.cc, p.bcc, p.subject)
                replyMode = p.replyMode ?? mode
                inReplyToMessageId = p.inReplyToMessageId
                forwardOfMessageId = p.forwardOfMessageId
                includeOriginalAttachments = p.includeOriginalAttachments ?? false
                forwardHasAttachments = includeOriginalAttachments
                inReplyToHeader = p.inReplyToHeader
                referencesHeader = p.referencesHeader
                requestReadReceipt = p.requestReadReceipt ?? wantsReceipt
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
                phase = .unopened(error.localizedDescription)
                return
            }
        case .draft(let id):
            do {
                var found = store.drafts.first { $0.id == id }
                if found == nil { found = try await store.api.drafts().first { $0.id == id } }
                guard let d = found else {
                    phase = .unopened(String(localized: "This draft is gone."))
                    return
                }
                created = true
                apply(draft: d)
            } catch {
                phase = .unopened(error.localizedDescription)
                return
            }
        }
        for url in request.files { attach(url: url) }
        if let share = request.shareId { PendingShares.remove(share) }
    }

    /// Try Again on a composer that couldn't be opened.
    func reopen() async {
        guard case .unopened = phase else { return }
        phase = .loading
        loaded = false
        loadingContent = true
        await load()
    }

    /// The composers on screen, by the request their sheet shows.
    private final class Weak { weak var model: ComposeModel?; init(_ m: ComposeModel) { model = m } }
    private static var onScreen: [UUID: Weak] = [:]
    static func showing(_ request: UUID) -> ComposeModel? { onScreen[request]?.model }

    /// Something else wants the screen: what is here is saved first. Nil: it stays.
    func makeWay() async -> Closed? {
        switch phase {
        case .unopened, .done: return .dropped
        case .editing:
            let closed = await closeAndKeep()
            if case .failed = closed { return nil }
            return closed
        default: return nil
        }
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
        forwardHasAttachments = forwardHasAttachments || d.includeOriginalAttachments
        identityTouched = d.identityId != nil
        inReplyToHeader = d.inReplyToHeader
        referencesHeader = d.referencesHeader.isEmpty ? nil : d.referencesHeader
        requestReadReceipt = d.requestReadReceipt
        sign = d.sign
        threadId = d.threadId
        applyComposeFont()
        inlineUploads = d.attachments.filter { $0.contentId != nil }
        if d.plainText {
            // A plain-text draft: signature and quote are part of its text (COMPOSE-HTML.md §7).
            signature = nil
            signatureRemoved = true
            quote = ""
            loadedHTML = ""
            editor.setPlain(d.text)
        } else {
            take(html: d.html, reply: d.replyMode != nil)
        }
        attachments = d.attachments.filter { $0.contentId == nil }.map { ComposeAttachment(filename: $0.filename, size: $0.size, state: .done($0)) }
    }

    private func take(html: String, reply: Bool) {
        let parts = DraftHTML.split(html, reply: reply)
        signature = parts.signature
        signatureRemoved = parts.signatureRemoved
        signatureBelow = parts.signatureBelow
        quote = parts.quote
        loadedHTML = parts.body
        editor.setHTML(parts.body, uploads: inlineUploads)
    }

    private func nonEmpty(_ s: String?) -> String? {
        guard let s, !s.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return nil }
        return s
    }

    /// The From menu: your addresses in mailbox order.
    var identitiesByMailbox: [(mailbox: Mailbox?, identities: [Identity])] {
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

    /// The sender picked by hand: Smart From leaves it alone from now on.
    func chooseIdentity(_ id: PosternKit.ID) {
        identityTouched = true
        smartFromHint = nil
        identityId = id
    }

    /// Smart From: new mail goes from the address you usually use with these people (as on the
    /// web and the Mac). Once you picked one yourself, it is only suggested.
    private func scheduleSmartFrom() {
        guard !loadingContent, replyMode == nil else { return }
        smartFromTask?.cancel()
        guard !to.isEmpty else { smartFromHint = nil; return }
        let recipients = to
        smartFromTask = Task { [weak self] in
            try? await Task.sleep(for: .milliseconds(400))
            guard let self, !Task.isCancelled else { return }
            guard let id = try? await self.store.api.suggestIdentity(to: recipients), !Task.isCancelled,
                  id != self.identityId, let suggested = self.store.identity(id) else {
                if !Task.isCancelled { self.smartFromHint = nil }
                return
            }
            if self.identityTouched { self.smartFromHint = suggested } else { self.identityId = id }
        }
    }

    /// The editor shows the sender's compose font and size (the Hub applies them at send).
    private func applyComposeFont() {
        let system = RichTextHTML.defaultBaseFont
        editor.setBaseFont(identity?.composeBaseFont(system: system) ?? system)
    }

    private func identityChanged(from old: PosternKit.ID?) {
        applyComposeFont()
        guard !loadingContent else { return }
        sign = nil // the choice was about the previous sender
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

    /// The body as written; a draft nobody changed here goes back exactly as it came.
    private var bodyHTML: String {
        let shared = links.compactMap(\.link).map(\.html).joined()
        if !loadedHTML.isEmpty && !editor.edited { return loadedHTML + shared }
        return editor.html() + shared
    }

    /// Inline pictures the body shows: new ones from the editor, and the draft's own that are
    /// still in the text.
    private func inlineIds(in html: String) -> [PosternKit.ID] {
        var ids = editor.inlineUploadIds()
        for u in inlineUploads where !ids.contains(u.id) {
            if let cid = u.contentId, html.contains("cid:\(cid)") { ids.append(u.id) }
        }
        return ids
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
            && attachments.isEmpty && links.isEmpty && editor.isEmpty && replyMode == nil
    }

    private var input: DraftInput {
        if editor.isPlain {
            // Plain text: the text holds everything, signature and quote included (COMPOSE-HTML.md §7).
            var plain = DraftInput(id: draftId, identityId: identityId, to: to, cc: cc, bcc: bcc, subject: subject, html: "",
                              attachmentIds: attachments.compactMap { $0.upload?.id },
                              replyMode: replyMode, inReplyToMessageId: inReplyToMessageId, forwardOfMessageId: forwardOfMessageId,
                              includeOriginalAttachments: replyMode == .forward ? includeOriginalAttachments : nil,
                              inReplyToHeader: inReplyToHeader, referencesHeader: referencesHeader, baseUpdatedAt: created ? baseUpdatedAt : nil,
                              text: editor.plainString, plainText: true)
            plain.requestReadReceipt = requestReadReceipt ? true : nil
            plain.sign = sign
            return plain
        }
        let body = bodyHTML
        let html = DraftHTML.join(.init(body: body, signature: signatureRemoved ? nil : signature, signatureRemoved: signatureRemoved, quote: quote,
                                        signatureBelow: signatureBelow))
        var d = DraftInput(id: draftId, identityId: identityId, to: to, cc: cc, bcc: bcc, subject: subject, html: html,
                          attachmentIds: attachments.compactMap { $0.upload?.id } + inlineIds(in: body),
                          replyMode: replyMode, inReplyToMessageId: inReplyToMessageId, forwardOfMessageId: forwardOfMessageId,
                          includeOriginalAttachments: replyMode == .forward ? includeOriginalAttachments : nil,
                          inReplyToHeader: inReplyToHeader, referencesHeader: referencesHeader, baseUpdatedAt: created ? baseUpdatedAt : nil)
        d.requestReadReceipt = requestReadReceipt ? true : nil
        d.sign = sign
        return d
    }

    // MARK: Signature and templates

    /// The sender's signature for this kind of message (new mail, or a reply or forward).
    private var defaultSignature: String? { nonEmpty(identity?.signatureHTML(for: replyMode)) }

    /// The sender's signatures, to pick from.
    var signatures: [Signature] {
        // The library: all of it, the one assigned to this kind of message first.
        if store.has(MailCapability.signatureLibrary) {
            return SignatureLibraryRules.choices(store.signatureLibrary, for: identity, reply: replyMode != nil)
                .map { Signature(id: $0.id, name: $0.name, html: $0.html) }
        }
        return identity?.signatureSet.signatures ?? []
    }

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

    /// Fills a template's placeholders for the first recipient and this sender.
    private func fillContext() -> TemplateFill.Context {
        let language = Bundle.main.preferredLocalizations.first ?? "en"
        return TemplateFill.Context(recipient: to.first, identityName: identity?.name ?? "", identityEmail: identity?.email ?? "", language: language)
    }

    /// The template's files, copied for this draft by the Hub.
    private func addFiles(of template: MailTemplate) async {
        do {
            for u in try await store.api.useTemplate(template.id) {
                attachments.append(ComposeAttachment(filename: u.filename, size: u.size, state: .done(u)))
            }
            changed()
        } catch {
            saveError = String(localized: "The template’s files couldn’t be added: \(error.localizedDescription)")
        }
    }

    /// Puts the signature into the text, to change it for this message only.
    func editSignature() {
        guard let signature else { return }
        editor.appendHTML(signature)
        removeSignature()
    }

    /// A template went into the text: its subject (placeholders filled) is used when the message
    /// has none yet, and its files are added.
    func templateInserted(_ template: MailTemplate) {
        if let s = template.subject?.trimmingCharacters(in: .whitespaces), !s.isEmpty, subject.trimmingCharacters(in: .whitespaces).isEmpty {
            subject = TemplateFill.fill(s, fillContext(), html: false)
        }
        if !template.attachments.isEmpty, store.can(MailCapability.templateAttachments) { Task { await addFiles(of: template) } }
    }

    // MARK: Plain text

    /// What Make Plain Text would take away: formatting, pictures and links of the text, the
    /// signature or the quote.
    var plainTextLosesFormatting: Bool {
        if editor.hasFormatting || !quote.isEmpty { return true }
        guard !signatureRemoved, let signature else { return false }
        return signature.contains(/(?i)<(img|a|b|strong|i|em|u|s|table|ul|ol|span|font|h[1-6]|blockquote)[\s>\/]/)
    }

    /// Format ▸ Make Plain Text: the text, the signature (after "-- ") and the quote (lines
    /// starting with "> ") become one plain text, sent as text/plain only (COMPOSE-HTML.md §7).
    func makePlainText() {
        guard !editor.isPlain else { return }
        // Lists keep "- " and "1. ", quotes "> " (COMPOSE-HTML.md §7).
        var text = RichTextHTML.plainText(from: editor.textView.attributedText ?? NSAttributedString()).trimmingCharacters(in: .whitespacesAndNewlines)
        if !signatureRemoved, let signature, case let sig = RichTextHTML.plainText(signature).trimmingCharacters(in: .whitespacesAndNewlines), !sig.isEmpty {
            text += "\n\n-- \n" + sig
        }
        if !quote.isEmpty { text += "\n\n" + Self.quotedPlainText(quote) }
        signature = nil
        signatureRemoved = true
        quote = ""
        editor.setPlain(text, edited: true)
        changed()
    }

    /// Format ▸ Make Rich Text: each line becomes a paragraph.
    func makeRichText() {
        guard editor.isPlain else { return }
        editor.setHTML(RichTextHTML.html(fromPlainText: editor.plainString), edited: true)
        changed()
    }

    /// A quoted original as plain text: its attribution line, then its lines with "> " for each
    /// quote level.
    static func quotedPlainText(_ html: String) -> String {
        var lines: [String] = []
        var current = ""
        var depth = 0
        var lineDepth = 0
        func flush() {
            let prefix = String(repeating: ">", count: lineDepth)
            let line = current.trimmingCharacters(in: .whitespaces)
            lines.append(prefix.isEmpty ? line : (line.isEmpty ? prefix : prefix + " " + line))
            current = ""
            lineDepth = depth
        }
        for m in html.matches(of: /<[^>]*>|[^<]+/) {
            let token = String(m.output)
            if token.hasPrefix("<") {
                let closing = token.hasPrefix("</")
                let name = token.dropFirst(closing ? 2 : 1).prefix { $0.isLetter || $0.isNumber }.lowercased()
                switch name {
                case "blockquote":
                    if !current.isEmpty { flush() }
                    depth = max(0, depth + (closing ? -1 : 1))
                    lineDepth = depth
                case "br": flush()
                case "p", "div", "li", "tr", "h1", "h2", "h3", "h4", "h5", "h6", "pre", "ul", "ol", "table":
                    if !current.isEmpty { flush() }
                default: break
                }
            } else {
                if current.isEmpty { lineDepth = depth }
                current += plainText(token.replacingOccurrences(of: "\n", with: " "))
            }
        }
        if !current.isEmpty { flush() }
        // No runs of empty lines, none at the ends.
        var out: [String] = []
        for l in lines where !(l.isEmpty && (out.last?.isEmpty ?? true)) { out.append(l) }
        while out.last?.isEmpty == true { out.removeLast() }
        return out.joined(separator: "\n")
    }

    // MARK: Pictures in the text

    /// Uploads a picture put into the text (sent inline, as `cid:`). It goes up no larger than
    /// twice the width it is sent at, and as JPEG or PNG (mail readers can't show HEIC).
    private func uploadInline(_ att: InlineImageAttachment, data: Data) {
        att.isUploading = true
        let shown = att.width ?? 1024
        Task {
            do {
                var body = data
                var name = att.filename
                var type = UTType(filenameExtension: (name as NSString).pathExtension)?.preferredMIMEType ?? "image/png"
                let sendable = data.starts(with: [0xFF, 0xD8, 0xFF]) || data.starts(with: [0x89, 0x50, 0x4E, 0x47]) || data.starts(with: [0x47, 0x49, 0x46])
                if !sendable, let jpeg = UIImage(data: data)?.jpegData(compressionQuality: 0.85) {
                    body = jpeg
                    type = "image/jpeg"
                    name = (name as NSString).deletingPathExtension + ".jpg"
                }
                if let small = RichTextHTML.scaledForMail(body, maxPixelWidth: shown * 2) {
                    body = small.data
                    type = small.contentType
                    if type == "image/png", !name.lowercased().hasSuffix(".png") { name = (name as NSString).deletingPathExtension + ".png" }
                }
                let u = try await store.api.upload(data: body, filename: name, contentType: type, inline: true)
                att.contentId = u.contentId
                att.uploadId = u.id
                att.src = nil
                att.isUploading = false
                editor.uploaded(att)
            } catch {
                att.isUploading = false
                uploadFailures += 1
                editor.remove(att)
                saveError = String(localized: "Couldn’t add the picture: \(error.localizedDescription)")
            }
        }
    }

    // MARK: The copy on this device

    /// Written moments after each change, and at once when the app leaves the screen.
    func keepCopy() {
        copyTask?.cancel()
        if case .unopened = phase { return }
        guard let owner, phase != .done, phase != .loading, !nothingToKeep else { return }
        var body = input
        for (typed, list) in [(typedTo, \DraftInput.to), (typedCc, \DraftInput.cc), (typedBcc, \DraftInput.bcc)] {
            body[keyPath: list] += Recipients.parse(typed)
        }
        DraftSafe.standard.write(UnsentDraft(owner: owner, draft: body, exists: created, handed: handed), key: copyKey)
    }

    private func dropCopy() {
        copyTask?.cancel()
        DraftSafe.standard.remove(key: copyKey)
    }

    func appeared(as request: UUID) {
        Self.open.insert(copyKey)
        Self.onScreen[request] = Weak(self)
    }
    func disappeared() { if !closing { Self.open.remove(copyKey) } }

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
        if phase == .done { return true }
        if case .unopened = phase { return false }
        if !created && isEmpty && !force { return true }
        // Waiting for the user to pick a version: autosaves would only hit the conflict again.
        if conflict != nil && !force { return false }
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
                d = try await create(&body)
            } catch let e as APIError where created && e.isConflict {
                // Changed on another device meanwhile: ask which version to keep (as the Mac
                // and web do) instead of leaving two drafts. The copy on this device stays.
                if let other = try? await store.api.drafts().first(where: { $0.id == draftId }) {
                    conflict = other
                    saveError = String(localized: "Changed on another device")
                    keepCopy()
                    return false
                }
                d = try await create(&body)
            }
            stored(d, body, revision: saving)
            return true
        } catch {
            saveError = error.localizedDescription
            keepCopy()
            return false
        }
    }

    /// The Hub stored this text: it is a draft there.
    private func stored(_ d: Draft, _ body: DraftInput, revision saving: Int) {
        baseUpdatedAt = d.updatedAtRaw
        store.noteDraft(d)
        handed = nil
        lastSaved = body
        saveError = nil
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
            finish()
            return true
        }
        handed = nil
        let saving = revision
        let d = try await create(&body)
        stored(d, body, revision: saving)
        notice = SendRecovery.earlierVersion(item)
        // Never sent on in the same breath: a second message only goes when the person says so.
        if phase == .sending { phase = .editing }
        return false
    }

    /// Sent, discarded or safely in Drafts: nothing of this composer is left to look after.
    private func finish() {
        retryTask?.cancel()
        saveTask?.cancel()
        dropCopy()
        phase = .done
        Self.parked[copyKey] = nil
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
        handed = nil
        lastSaved = nil
        dropCopy()
    }

    private func create(_ body: inout DraftInput) async throws -> Draft {
        draftId = Self.newDraftId()
        body.id = draftId
        body.baseUpdatedAt = nil
        let d = try await store.api.createDraft(body)
        created = true
        return d
    }

    // MARK: Attachments

    func attach(url: URL) {
        let access = url.startAccessingSecurityScopedResource()
        defer { if access { url.stopAccessingSecurityScopedResource() } }
        guard let data = try? Data(contentsOf: url) else { attachFailed(url.lastPathComponent); return }
        attach(data: data, filename: url.lastPathComponent, contentType: UTType(filenameExtension: url.pathExtension)?.preferredMIMEType)
    }

    /// A file that couldn't be read is never left out without a word: it shows as failed, and
    /// sending asks.
    func attachFailed(_ filename: String) {
        attachments.append(ComposeAttachment(filename: filename, size: 0, state: .failed(String(localized: "Couldn’t read this file"))))
        changed()
    }

    func attach(data: Data, filename: String, contentType: String?) {
        let size = Int64(data.count)
        let total = attachments.reduce(0) { $0 + $1.size } + size
        if store.can(MailCapability.cloudLinks), size > maxUploadBytes || total > maxUploadBytes, let offer = cloudOffer {
            oversized = Oversized(filename: filename, size: size, limit: maxUploadBytes, offer: offer.offer, provider: offer.provider, data: data, contentType: contentType)
            return
        }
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

    // MARK: Cloud links

    /// The sending mailbox: links go to its OneDrive or Google Drive.
    private var sendingMailbox: Mailbox? { identity.flatMap { store.mailbox($0.mailboxId) } }

    /// What a too-large file can become with this sender: a link, or a link once allowed.
    var cloudOffer: (offer: Oversized.Offer, provider: String)? {
        guard store.can(MailCapability.cloudLinks), let m = sendingMailbox else { return nil }
        if m.extras.has(MailboxExtras.cloudFiles) { return (.link, m.provider) }
        if m.extras.offers(MailboxExtras.cloudFiles) { return (.allow, m.provider) }
        return (.none, m.provider)
    }

    var canShareLinks: Bool { cloudOffer?.offer == .link }

    /// Puts the file in the sender's cloud and adds the link to the message.
    func shareAsLink(_ o: Oversized) {
        guard let mailbox = sendingMailbox else { return }
        if let id = o.attachment, let a = attachments.first(where: { $0.id == id }), let upload = a.upload {
            share(filename: a.filename, size: a.size, mailboxId: mailbox.id, uploadId: upload.id, removing: id)
        } else if let data = o.data {
            share(filename: o.filename, size: o.size, mailboxId: mailbox.id, data: data, contentType: o.contentType)
        }
    }

    /// "Share as Link Instead" on a file that is attached already.
    func shareAsLink(attachment id: UUID) {
        guard let a = attachments.first(where: { $0.id == id }), a.upload != nil, let offer = cloudOffer else { return }
        shareAsLink(Oversized(filename: a.filename, size: a.size, limit: maxUploadBytes, offer: offer.offer, provider: offer.provider, attachment: id))
    }

    private func share(filename: String, size: Int64, mailboxId: PosternKit.ID, data: Data? = nil, contentType: String? = nil, uploadId: PosternKit.ID? = nil, removing: UUID? = nil) {
        let l = ComposeLink(filename: filename, size: size, state: .uploading)
        links.append(l)
        Task {
            let state: ComposeLink.State
            do {
                let link = try await store.api.cloudLink(mailboxId: mailboxId, data: data, filename: filename, contentType: contentType, uploadId: uploadId)
                state = .done(link)
                if let removing { attachments.removeAll { $0.id == removing } }
            } catch {
                state = .failed(error.localizedDescription)
            }
            if let i = links.firstIndex(where: { $0.id == l.id }) {
                links[i].state = state
                changed()
            }
        }
    }

    func removeLink(_ id: UUID) {
        links.removeAll { $0.id == id }
        changed()
    }

    /// The consent page that allows links for the sending mailbox.
    func allowLinksURL() async throws -> URL {
        guard let m = sendingMailbox else { throw ShownProblem(text: String(localized: "Choose who it’s from first.")) }
        return try await MoreAccess.consentURL(store.api, provider: m.provider, mailboxId: m.id, email: m.email, granted: m.extras.granted, adding: MailboxExtras.cloudFiles)
    }

    // MARK: Sending

    var canSend: Bool {
        phase == .editing && (!(to + cc + bcc).isEmpty || [typedTo, typedCc, typedBcc].contains { $0.contains("@") })
            && !uploadsPending
    }

    var uploadsPending: Bool {
        attachments.contains { $0.state == .uploading } || links.contains { $0.state == .uploading } || editor.inlineUploadsPending
    }

    /// Replies and forwards can archive their conversation once sent (Hub capability).
    var canSendAndArchive: Bool {
        replyMode != nil && (inReplyToMessageId != nil || forwardOfMessageId != nil) && store.can(MailCapability.sendAndArchive)
    }

    /// The Send and archive button: replies and forwards, with the setting on.
    var offersSendAndArchive: Bool { canSendAndArchive && store.settings.sendAndArchive }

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
        if links.contains(where: { if case .failed = $0.state { true } else { false } }) { out.append(String(localized: "A file couldn’t be shared as a link and won’t be sent.")) }
        if attachments.isEmpty && links.isEmpty && !includeOriginalAttachments && ComposeText.textMentionsAttachment(editor.plainString) {
            out.append(String(localized: "You mention an attachment, but none is added."))
        }
        if subject.trimmingCharacters(in: .whitespaces).isEmpty { out.append(String(localized: "This message has no subject.")) }
        return out
    }

    /// `archive`: Send and archive. Scheduled replies archive as "Archive after sending" says.
    func send(archive: Bool = false) async -> OutboxItem? {
        retryTask?.cancel()
        notice = nil
        phase = .sending
        guard await save(force: true) else {
            // Changed since an earlier send: already said, and nothing goes out by itself.
            if phase == .editing { return nil }
            phase = .failed(saveError ?? String(localized: "The draft couldn’t be saved."))
            return nil
        }
        if phase == .done { return nil } // the outbox had it already
        do {
            let undo = sendAt == nil ? store.settings.undoSendSeconds : nil
            let archiving = canSendAndArchive && (archive || (sendAt != nil && archiveAfterSending))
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
            keepCopy()
            askLater()
            phase = .failed(error.localizedDescription)
            return nil
        }
    }

    /// After a send without an answer: save again until the Hub answers, which closes the
    /// composer if the message is in its outbox.
    private func askLater() {
        retryTask?.cancel()
        retryTask = Task { [weak self] in
            for wait in [3, 8, 20, 45, 60, 60, 60, 60] {
                try? await Task.sleep(for: .seconds(wait))
                guard !Task.isCancelled, let self, self.phase != .done else { return }
                if await self.save(force: true) { return }
            }
        }
    }

    func keepEditing() { if case .failed = phase { phase = .editing } }

    func discard() async {
        let wasCreated = created
        finish()
        if wasCreated {
            try? await store.api.deleteDraft(draftId)
            store.forgetDraft(draftId)
        }
    }

    /// Nothing written yet, or a reply nobody has touched: closing needn't ask.
    var nothingToKeep: Bool {
        isEmpty || (!created && replyMode != nil && !editor.edited && attachments.isEmpty && links.isEmpty)
    }

    enum Closed: Equatable {
        /// In Drafts (`missing`: a file that had failed before and isn't in it).
        case saved(missing: String?)
        /// Nothing worth keeping, or it had gone out already.
        case dropped
        /// Not safe yet: the composer should come back and say this.
        case failed(String)
    }

    /// Closing keeps the draft; an empty new one is dropped. Uploads go on and are saved with it.
    func closeAndKeep() async -> Closed {
        guard phase == .editing, !closing else { return .dropped }
        closing = true
        defer { closing = false }
        if !uploadsPending && notice == nil {
            if isEmpty {
                await discard()
                return .dropped
            }
            // An untouched reply leaves nothing behind.
            if !created && replyMode != nil && !editor.edited && attachments.isEmpty && links.isEmpty {
                finish()
                return .dropped
            }
        }
        if uploadsPending {
            keepCopy()
            let before = Set(attachments.filter { if case .failed = $0.state { true } else { false } }.map(\.id))
            let failures = uploadFailures
            while uploadsPending { try? await Task.sleep(for: .milliseconds(100)) }
            let failed = attachments.first { a in if case .failed = a.state { !before.contains(a.id) } else { false } }
            if let failed { return .failed(String(localized: "“\(failed.filename)” could not be attached. Your message is open again.")) }
            if uploadFailures != failures { return .failed(String(localized: "A file couldn’t be uploaded. Remove it or try again.")) }
        }
        saveTask?.cancel()
        keepCopy()
        guard await save(force: true) else { return .failed(String(localized: "Not saved. Your message is open again.")) }
        if sentElsewhere != nil { return .dropped }
        copyTask?.cancel()
        let missing = attachments.first { if case .failed = $0.state { true } else { false } }?.filename
        finish()
        return .saved(missing: missing)
    }
}
