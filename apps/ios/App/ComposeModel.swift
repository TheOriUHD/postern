import Observation
import PosternKit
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
/// there. The text is edited rich (BodyEditor, the HTML every Postern editor shares), or as
/// plain text for a plain-text message.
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
    private(set) var signature: String?
    private var signatureRemoved = false
    private(set) var quote = ""
    private(set) var attachments: [ComposeAttachment] = []
    var sendAt: Date?
    var followUpAt: Date?

    private(set) var replyMode: ReplyMode?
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
        connectEditor()
    }

    /// Connects the editor to this message.
    private func connectEditor() {
        let store = store
        editor.templates = { store.templates }
        editor.onTemplate = { [weak self] in self?.templateInserted($0) }
        editor.onChange = { [weak self] in self?.changed() }
        editor.onUploadInline = { [weak self] att, data in self?.uploadInline(att, data: data) }
        editor.loadUpload = { id in try? await store.api.uploadData(id) }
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
        defer {
            loadingContent = false
            if phase == .loading { phase = .editing }
        }
        switch request.kind {
        case .new(let identity):
            identityId = identity ?? store.defaultIdentity?.id
            identityTouched = identity != nil
            applyComposeFont()
            editor.setHTML("")
            signature = nonEmpty(self.identity?.signatureHtml)
        case .mailto(let link):
            identityId = store.defaultIdentity?.id
            to = link.to
            cc = link.cc
            bcc = link.bcc
            subject = link.subject
            applyComposeFont()
            editor.setHTML(MailtoLink.textToHTML(link.body))
            signature = nonEmpty(identity?.signatureHtml)
        case .reply(let mode, let messageId, _):
            replyMode = mode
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
                take(html: p.html, reply: true)
                if signature == nil && !signatureRemoved { signature = nonEmpty(identity?.signatureHtml) }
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
    }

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
        quote = parts.quote
        loadedHTML = parts.body
        editor.setHTML(parts.body, uploads: inlineUploads)
    }

    private func nonEmpty(_ s: String?) -> String? {
        guard let s, !s.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return nil }
        return s
    }

    /// The From menu: your addresses under their mailboxes.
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
        // Swap the signature only while it is still the previous sender's.
        if !signatureRemoved, signature == nonEmpty(store.identity(old)?.signatureHtml) || signature == nil {
            signature = nonEmpty(identity?.signatureHtml)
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

    /// The body as written; a draft nobody changed here goes back exactly as it came.
    private var bodyHTML: String {
        if !loadedHTML.isEmpty && !editor.edited { return loadedHTML }
        return editor.html()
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
            && attachments.isEmpty && editor.isEmpty && replyMode == nil
    }

    private var input: DraftInput {
        if editor.isPlain {
            // Plain text: the text holds everything, signature and quote included (COMPOSE-HTML.md §7).
            return DraftInput(id: draftId, identityId: identityId, to: to, cc: cc, bcc: bcc, subject: subject, html: "",
                              attachmentIds: attachments.compactMap { $0.upload?.id },
                              replyMode: replyMode, inReplyToMessageId: inReplyToMessageId, forwardOfMessageId: forwardOfMessageId,
                              includeOriginalAttachments: replyMode == .forward ? includeOriginalAttachments : nil,
                              inReplyToHeader: inReplyToHeader, referencesHeader: referencesHeader, baseUpdatedAt: created ? baseUpdatedAt : nil,
                              text: editor.plainString, plainText: true)
        }
        let body = bodyHTML
        let html = DraftHTML.join(.init(body: body, signature: signatureRemoved ? nil : signature, signatureRemoved: signatureRemoved, quote: quote))
        return DraftInput(id: draftId, identityId: identityId, to: to, cc: cc, bcc: bcc, subject: subject, html: html,
                          attachmentIds: attachments.compactMap { $0.upload?.id } + inlineIds(in: body),
                          replyMode: replyMode, inReplyToMessageId: inReplyToMessageId, forwardOfMessageId: forwardOfMessageId,
                          includeOriginalAttachments: replyMode == .forward ? includeOriginalAttachments : nil,
                          inReplyToHeader: inReplyToHeader, referencesHeader: referencesHeader, baseUpdatedAt: created ? baseUpdatedAt : nil)
    }

    // MARK: Signature and templates

    /// The sender's signature, when this message goes without it.
    var removedSignature: String? { signatureRemoved ? nonEmpty(identity?.signatureHtml) : nil }

    func removeSignature() {
        signature = nil
        signatureRemoved = true
        changed()
    }

    func addSignature() {
        signatureRemoved = false
        signature = nonEmpty(identity?.signatureHtml)
        changed()
    }

    /// Puts the signature into the text, to change it for this message only.
    func editSignature() {
        guard let signature else { return }
        editor.appendHTML(signature)
        removeSignature()
    }

    /// A template went into the text: its subject is used when the message has none yet.
    func templateInserted(_ template: MailTemplate) {
        if let s = template.subject?.trimmingCharacters(in: .whitespaces), !s.isEmpty, subject.trimmingCharacters(in: .whitespaces).isEmpty { subject = s }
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
                editor.remove(att)
                saveError = String(localized: "Couldn’t add the picture: \(error.localizedDescription)")
            }
        }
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

    var canSend: Bool { phase == .editing && (!(to + cc + bcc).isEmpty || [typedTo, typedCc, typedBcc].contains { $0.contains("@") }) && !attachments.contains { $0.state == .uploading } && !editor.inlineUploadsPending }

    /// Why the message can't go as it is (the Hub would refuse it): fixed before sending.
    var blocker: String? {
        let bad = (to + cc + bcc).map(\.email).filter { !Recipients.isAddress($0) }
        if !bad.isEmpty { return String(localized: "\(bad.joined(separator: ", ")) doesn’t look like an email address.") }
        return nil
    }

    /// Every reason to ask before sending, in the order they are asked.
    var warnings: [String] {
        var out: [String] = []
        if attachments.contains(where: { if case .failed = $0.state { true } else { false } }) { out.append(String(localized: "A file couldn’t be uploaded and won’t be sent.")) }
        if attachments.isEmpty && !includeOriginalAttachments && ComposeText.textMentionsAttachment(editor.plainString) {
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
        isEmpty || (!created && replyMode != nil && !editor.edited && attachments.isEmpty)
    }

    /// Closing keeps the draft; an empty new one is dropped. Returns true when one was kept.
    func closeAndKeep() async -> Bool {
        guard phase == .editing else { return false }
        if isEmpty {
            await discard()
            return false
        }
        // An untouched reply leaves nothing behind.
        if !created && replyMode != nil && !editor.edited && attachments.isEmpty {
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
