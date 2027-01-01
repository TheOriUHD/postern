import AppKit
import PosternKit
import PosternShared
import QuickLookUI
import SwiftUI
import UniformTypeIdentifiers

/// A compose window's content: one per ComposeRequest.
struct ComposeWindowRoot: View {
    let request: ComposeRequest?
    @Environment(AppSession.self) private var session

    var body: some View {
        if let store = session.store, let request {
            ComposeWindowContent(store: store, request: request)
        } else {
            ContentUnavailableView("Not Signed In", systemImage: "person.crop.circle.badge.questionmark",
                                   description: Text("Sign in to your Hub to write mail."))
                .frame(minWidth: 520, minHeight: 360)
        }
    }
}

private struct ComposeWindowContent: View {
    @State private var model: ComposeModel
    @Environment(AppSession.self) private var session
    @Environment(\.dismissWindow) private var dismissWindow
    @Environment(\.dismiss) private var dismiss

    init(store: MailStore, request: ComposeRequest) {
        var back: ComposeModel?
        if case .resume(let key) = request.kind { back = ComposeModel.parked[key] }
        _model = State(initialValue: back ?? ComposeModel(store: store, request: request))
    }

    /// Under the title, as in Mail and Notes: when it goes out (Send Later), else the draft's save state.
    private var windowSubtitle: String {
        if let at = model.sendAt { return String(localized: "Sends \(at.formatted(date: .abbreviated, time: .shortened))") }
        switch model.saveState {
        case .saving: return String(localized: "Saving…")
        case .saved: return String(localized: "Saved")
        case .error(let m): return m
        case .dirty, .clean: return ""
        }
    }

    var body: some View {
        ComposeView(model: model, style: .window) {
            dismiss()
        }
        .frame(minWidth: 560, idealWidth: 720, minHeight: 420, idealHeight: 640)
        .navigationTitle(model.windowTitle)
        .navigationSubtitle(windowSubtitle)
        .task { await model.load() }
        // Handoff: the draft, once saved, can be finished on the iPhone, iPad or another Mac.
        .userActivity(PosternActivity.draft, isActive: model.handoffDraftId != nil && !session.isDemo) { activity in
            activity.title = model.windowTitle
            activity.isEligibleForHandoff = true
            activity.isEligibleForSearch = false
            activity.isEligibleForPublicIndexing = false
            activity.userInfo = ["draftId": model.handoffDraftId ?? "", "hubUrl": session.saved?.hubURL ?? ""]
            activity.requiredUserInfoKeys = ["draftId"]
        }
        .onDisappear {
            // Closing the window keeps the draft.
            Task { await model.closeAndKeep() }
        }
    }
}

/// The message editor, in its own window or under a conversation.
struct ComposeView: View {
    enum Style { case window, inline }

    @Bindable var model: ComposeModel
    let style: Style
    /// Called when the message is sent, discarded or popped out.
    var close: () -> Void
    var popOut: (() -> Void)?

    @State private var confirm: ConfirmSend?
    /// Send checks already answered in this attempt.
    @State private var answered: Set<ConfirmSend> = []
    @State private var blocking: String?
    @State private var linkSheet = false
    /// Message ▸ Send Later…: when to send, then sent.
    @State private var laterSheet = false
    @State private var linkText = ""
    @State private var importing = false
    @State private var dropTargeted = false
    @FocusState private var subjectFocused: Bool
    /// The Cc or Bcc field just opened by its button: the cursor goes there.
    @State private var opened: String?
    @State private var tableSheet: TableDraft?

    enum ConfirmSend: Identifiable {
        case noSubject, attachment, confirmSend
        var id: Self { self }
    }
    /// The send the confirmation dialog would continue is Send and archive.
    @State private var pendingArchive = false

    var body: some View {
        if case .unopened(let message) = model.phase {
            ContentUnavailableView {
                Label("Couldn't Open This Draft", systemImage: "exclamationmark.triangle")
            } description: {
                Text(message)
            } actions: {
                Button("Try Again") { Task { await model.reopen() } }
                    .keyboardShortcut(.defaultAction)
                Button("Close") { close() }
                    .keyboardShortcut(.cancelAction)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        } else {
            editorBody
        }
    }

    private var editorBody: some View {
        VStack(spacing: 0) {
            if case .failed(let message) = model.phase {
                banner(message, symbol: "exclamationmark.triangle.fill", tint: .orange)
            }
            if let message = model.notice {
                banner(message, symbol: "exclamationmark.triangle.fill", tint: .orange)
            }
            if model.conflict != nil {
                conflictBanner
            }
            header
            FormatBar(editor: model.editor, link: openLinkSheet,
                      table: { tableSheet = TableDraft(editing: model.editor.selectedTable) })
                .padding(.horizontal, 16)
                .padding(.vertical, 6)
            Divider()
            // Files sit right under the header, where they are seen before sending (Mail shows
            // them in the text; a tray keeps them out of the way of writing).
            if !model.attachments.isEmpty || (model.isForward && model.includeOriginalAttachments) {
                AttachmentTray(model: model, add: { importing = true })
                Divider()
            }
            editorArea
            if style == .inline { inlineBar }
        }
        .recipientSuggestions()
        .background(style == .window ? Color(nsColor: .textBackgroundColor) : Color.clear)
        .overlay {
            if dropTargeted {
                RoundedRectangle(cornerRadius: 8).strokeBorder(Color.accentColor, lineWidth: 2).padding(4)
                    .allowsHitTesting(false)
            }
        }
        .onDrop(of: [.fileURL], isTargeted: $dropTargeted) { providers in
            Task { @MainActor in
                var urls: [URL] = []
                for p in providers {
                    if let url = try? await p.loadItem(forTypeIdentifier: UTType.fileURL.identifier) as? Data, let u = URL(dataRepresentation: url, relativeTo: nil) { urls.append(u) }
                }
                model.attach(urls: urls)
            }
            return true
        }
        .fileImporter(isPresented: $importing, allowedContentTypes: [.item], allowsMultipleSelection: true) { result in
            if case .success(let urls) = result { model.attach(urls: urls) }
        }
        .toolbar { if style == .window { windowToolbar } }
        .alert("Can't Send Yet", isPresented: Binding(get: { blocking != nil }, set: { if !$0 { blocking = nil } })) {
            Button("OK", role: .cancel) {}
        } message: {
            Text(blocking ?? "")
        }
        .confirmationDialog(confirmTitle, isPresented: Binding(get: { confirm != nil }, set: { if !$0 { confirm = nil } }), presenting: confirm) { c in
            // Each answer is remembered, so every check is asked once, one after the other.
            Button(c == .confirmSend ? "Send" : "Send Anyway") { startSend(skipping: answered.union([c]), archive: pendingArchive) }
            Button("Cancel", role: .cancel) { answered = [] }
        } message: { c in
            switch c {
            case .noSubject: Text("This message has no subject.")
            case .attachment: Text("The text mentions an attachment, but nothing is attached.")
            case .confirmSend: Text(model.recipientChecks.confirmSummary)
            }
        }
        .sheet(isPresented: $linkSheet) { linkEditor }
        .sheet(item: $tableSheet) { draft in
            TableSheet(draft: draft) { model.editor.insertTable($0) }
        }
        // Found in the outbox: this composer is done.
        .onChange(of: model.sentElsewhere) { _, item in if item != nil { close() } }
        .focusedSceneValue(\.composeModel, AppLock.shared.locked && AppLock.shared.enabled ? nil : model)
        .onChange(of: model.menuAction) { _, a in
            guard let a else { return }
            model.menuAction = nil
            switch a {
            case .send: startSend()
            case .sendAndArchive: if model.canSendAndArchive { startSend(archive: true) }
            case .attach: importing = true
            case .link: openLinkSheet()
            case .sendLater: laterSheet = true
            }
        }
        .sheet(isPresented: $laterSheet) {
            VStack(alignment: .trailing, spacing: 0) {
                WhenPicker(title: "Send Later", presets: TimePresets.sendLater(), current: model.sendAt) { d in
                    model.sendAt = d
                    laterSheet = false
                    startSend()
                }
                HStack {
                    if model.canSendAndArchive {
                        Toggle("Archive after sending", isOn: $model.archiveAfterSend)
                            .toggleStyle(.checkbox)
                            .accessibilityIdentifier("compose.archiveAfterSending")
                    }
                    Spacer()
                    Button("Cancel", role: .cancel) { laterSheet = false }
                        .keyboardShortcut(.cancelAction)
                }
                .padding([.horizontal, .bottom], 14)
            }
        }
        .disabled(model.phase == .sending)
        .overlay {
            if model.phase == .loading {
                ProgressView().controlSize(.small)
            }
        }
    }

    private var confirmTitle: String {
        switch confirm {
        case .noSubject: String(localized: "Send Without a Subject?")
        case .confirmSend: String(localized: "Send this message?")
        default: String(localized: "Forgot an Attachment?")
        }
    }

    // MARK: Header

    private var header: some View {
        let checks = model.recipientChecks
        return VStack(spacing: 0) {
            if !checks.hints.isEmpty {
                VStack(alignment: .leading, spacing: 3) {
                    ForEach(checks.hints, id: \.self) { hint in
                        Label(hint, systemImage: hint == checks.externalLine ? "building.2" : "info.circle")
                            .labelStyle(.titleAndIcon)
                    }
                }
                .font(.callout)
                .foregroundStyle(.secondary)
                .symbolRenderingMode(.hierarchical)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal, 16)
                .padding(.vertical, 6)
                .background(Color.orange.opacity(checks.externalCount > 0 ? 0.07 : 0.0))
                .accessibilityElement(children: .combine)
                .accessibilityIdentifier("compose.recipientHints")
                Divider()
            }
            FieldRow(label: "To:") {
                RecipientField(addresses: $model.to, typed: $model.typedTo, api: model.store.api, focusOnAppear: model.to.isEmpty && model.replyMode == nil, isExternal: checks.isExternal)
                if !model.showCc || !model.showBcc {
                    HStack(spacing: 8) {
                        if !model.showCc { Button("Cc") { opened = "compose.cc"; model.showCc = true }.buttonStyle(.link) }
                        if !model.showBcc { Button("Bcc") { opened = "compose.bcc"; model.showBcc = true }.buttonStyle(.link) }
                    }
                    .font(.callout)
                }
            }
            if model.showCc {
                Divider().padding(.leading, 16)
                FieldRow(label: "Cc:") { RecipientField(addresses: $model.cc, typed: $model.typedCc, api: model.store.api, identifier: "compose.cc", focusOnAppear: opened == "compose.cc", isExternal: checks.isExternal) }
            }
            if model.showBcc {
                Divider().padding(.leading, 16)
                FieldRow(label: "Bcc:") { RecipientField(addresses: $model.bcc, typed: $model.typedBcc, api: model.store.api, identifier: "compose.bcc", focusOnAppear: opened == "compose.bcc", isExternal: checks.isExternal) }
            }
            Divider().padding(.leading, 16)
            FieldRow(label: "Subject:") {
                TextField("", text: $model.subject)
                    .textFieldStyle(.plain)
                    .accessibilityLabel("Subject")
                    .accessibilityIdentifier("compose.subject")
                    .focused($subjectFocused)
                    .onSubmit { model.editor.focus() }
            }
            if model.store.identities.count > 1 || model.smartFromHint != nil || !model.signatureChoices.isEmpty || model.offersSigning {
                Divider().padding(.leading, 16)
                FieldRow(label: "From:") {
                    // A narrow reading pane has no room for all three: signing and signature go below.
                    ViewThatFits(in: .horizontal) {
                        HStack(spacing: 8) {
                            sender
                            Spacer(minLength: 8)
                            senderOptions
                        }
                        VStack(alignment: .leading, spacing: 6) {
                            sender
                            HStack(spacing: 12) { senderOptions }
                        }
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
            }
            if let hint = model.smartFromHint {
                HStack(spacing: 6) {
                    Image(systemName: "lightbulb")
                    Text("You usually write to these people from \(hint.email).")
                    Button("Switch") { model.chooseIdentity(hint.id) }.buttonStyle(.link)
                    Spacer()
                }
                .font(.caption)
                .foregroundStyle(.secondary)
                .padding(.horizontal, 16)
                .padding(.bottom, 6)
            }
            Divider()
        }
    }

    @ViewBuilder private var sender: some View {
        if model.store.identities.count > 1 || model.smartFromHint != nil {
            fromMenu
        } else {
            Text(model.identity?.label ?? "").foregroundStyle(.secondary)
        }
    }

    @ViewBuilder private var senderOptions: some View {
        if model.offersSigning {
            Toggle("Signed", isOn: $model.isSigned)
                .toggleStyle(.checkbox)
                .fixedSize()
                .help("Digitally sign this message with your certificate")
                .accessibilityIdentifier("compose.signed")
        }
        if !model.signatureChoices.isEmpty { signatureMenu }
    }

    private var fromMenu: some View {
        Menu {
            ForEach(Array(model.identitiesByMailbox.enumerated()), id: \.offset) { _, group in
                ForEach(group.1) { i in
                    Button {
                        model.chooseIdentity(i.id)
                    } label: {
                        if i.id == model.identityId { Label(Self.fromLabel(i), systemImage: "checkmark") } else { Text(Self.fromLabel(i)) }
                    }
                }
            }
        } label: {
            HStack(spacing: 6) {
                if let mb = model.identity.flatMap({ model.store.mailbox($0.mailboxId) }) {
                    Circle().fill(mb.swiftColor).frame(width: 8, height: 8)
                }
                Text(model.identity.map(Self.fromLabel) ?? String(localized: "Choose a sender"))
            }
        }
        .menuStyle(.borderlessButton)
        .fixedSize()
    }

    /// "Pat Doe <team@example.com> (on behalf)" for addresses sent on behalf of someone else.
    static func fromLabel(_ i: Identity) -> String {
        i.isOnBehalf ? String(localized: "\(i.label) (on behalf)") : i.label
    }

    /// Mail's Signature pop-up: None, or the signature of any of your addresses.
    private var signatureMenu: some View {
        HStack(spacing: 6) {
            Text("Signature:").foregroundStyle(.secondary).fixedSize()
            Picker("Signature", selection: Binding(get: { model.signatureChoiceId ?? (model.signatureRemoved || model.signature == nil ? "" : "custom") },
                                                   set: { model.chooseSignature($0.isEmpty || $0 == "custom" ? nil : $0) })) {
                Text("None").tag("")
                ForEach(model.signatureChoices) { c in Text(c.label).tag(c.id) }
                if model.signatureChoiceId == nil, !model.signatureRemoved, model.signature != nil {
                    Text("Edited").tag("custom")
                }
            }
            .labelsHidden()
            .pickerStyle(.menu)
            .fixedSize()
            .accessibilityIdentifier("compose.signature")
        }
    }

    // MARK: Text, signature, quote

    private var editorArea: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 10) {
                GrowingTextView(controller: model.editor, minHeight: style == .inline ? 90 : 200)
                    .padding(.horizontal, 16)
                    .padding(.top, 8)
                if !model.signatureBelow || model.quote.isEmpty { signatureArea }
                if !model.quote.isEmpty {
                    QuoteBlock(model: model)
                        .padding(.horizontal, 16)
                }
                if model.signatureBelow && !model.quote.isEmpty { signatureArea }
            }
            .padding(.bottom, 16)
        }
        .scrollIndicators(.automatic)
        .frame(minHeight: style == .inline ? 120 : 220, maxHeight: style == .inline ? 420 : .infinity)
    }

    /// The signature under the text (or under the quote, for bottom-posting).
    @ViewBuilder private var signatureArea: some View {
        if let sig = model.signature, !model.signatureRemoved {
            SignatureBlock(html: sig, api: model.store.api, remove: model.removeSignature, edit: model.editSignatureInline)
                .padding(.horizontal, 16)
        } else if model.canRestoreSignature {
            Button("Add My Signature") { model.restoreSignature() }
                .buttonStyle(.link)
                .font(.caption)
                .padding(.horizontal, 16)
        }
    }

    // MARK: Bars

    @ToolbarContentBuilder
    private var windowToolbar: some ToolbarContent {
        // Left to right: the title, the options, Send at the far right, as on iPhone and iPad.
        // Delete Draft comes first, away from Send.
        ToolbarItemGroup(placement: .primaryAction) {
            Button(role: .destructive) {
                Task { await model.discard(); close() }
            } label: { Label("Delete Draft", systemImage: "trash") }
                .help("Delete Draft")
            ComposeOptionsMenu(model: model)
            TemplatesMenu(model: model)
            RemindMenu(model: model)
            DeviceImportButton(editor: model.editor)
            Button { importing = true } label: { Label("Attach Files", systemImage: "paperclip") }
                .help("Attach Files (⇧⌘A)")
        }
        if #available(macOS 26, *) {
            ToolbarSpacer(.fixed, placement: .primaryAction)
        }
        if model.canSendAndArchive {
            ToolbarItem(placement: .primaryAction) {
                SendAndArchiveButton(model: model) { startSend(archive: true) }
            }
        }
        ToolbarItem(placement: .primaryAction) {
            SendSplitButton(model: model, send: { startSend() })
        }
    }

    private var inlineBar: some View {
        HStack(spacing: 14) {
            SendSplitButton(model: model, send: { startSend() })
            if model.canSendAndArchive {
                SendAndArchiveButton(model: model) { startSend(archive: true) }
                    .labelStyle(.titleAndIcon)
            }
            if let at = model.sendAt {
                Text(at.formatted(date: .abbreviated, time: .shortened))
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
            // The rest are plain icons, one style, as in Mail's reply bar.
            RemindMenu(model: model)
                .menuStyle(.borderlessButton)
            Button { importing = true } label: { Label("Attach Files", systemImage: "paperclip") }
                .help("Attach Files (⇧⌘A)")
            DeviceImportButton(editor: model.editor)
            TemplatesMenu(model: model)
                .menuStyle(.borderlessButton)
            ComposeOptionsMenu(model: model)
                .menuStyle(.borderlessButton)
            Spacer()
            SaveStatus(state: model.saveState)
            if let popOut {
                Button {
                    Task {
                        await model.save(force: true)
                        popOut()
                    }
                } label: { Label("Open in a Window", systemImage: "arrow.up.left.and.arrow.down.right") }
                    .help("Open in a Window")
            }
            Button(role: .destructive) {
                Task { await model.discard(); close() }
            } label: { Label("Delete Draft", systemImage: "trash") }
                .help("Delete Draft")
        }
        .buttonStyle(.borderless)
        .labelStyle(.iconOnly)
        .imageScale(.large)
        .foregroundStyle(.secondary)
        .padding(.horizontal, 14)
        .padding(.vertical, 8)
    }

    private func banner(_ text: String, symbol: String, tint: Color) -> some View {
        HStack(spacing: 8) {
            Image(systemName: symbol).foregroundStyle(tint)
            Text(text).lineLimit(3)
            Spacer()
        }
        .font(.callout)
        .padding(.horizontal, 16)
        .padding(.vertical, 8)
        .background(tint.opacity(0.12))
    }

    private var conflictBanner: some View {
        HStack(spacing: 10) {
            Image(systemName: "arrow.triangle.2.circlepath").foregroundStyle(.orange)
            Text("This draft was changed on another device.")
            Spacer()
            Button("Use Other Version") { Task { await model.useOther() } }
            Button("Keep Mine") { Task { await model.keepMine() } }
                .buttonStyle(.borderedProminent)
        }
        .font(.callout)
        .padding(.horizontal, 16)
        .padding(.vertical, 8)
        .background(Color.orange.opacity(0.12))
    }

    // MARK: Links

    private func openLinkSheet() {
        linkText = model.editor.selectedLink?.absoluteString ?? (model.editor.selectedText.contains("://") ? model.editor.selectedText : "https://")
        linkSheet = true
    }

    private var linkEditor: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("Add Link").font(.headline)
            TextField("Address", text: $linkText)
                .textFieldStyle(.roundedBorder)
                .frame(width: 360)
            HStack {
                if model.editor.selectedLink != nil {
                    Button("Remove Link") { model.editor.removeLink(); linkSheet = false }
                }
                Spacer()
                Button("Cancel", role: .cancel) { linkSheet = false }
                    .keyboardShortcut(.cancelAction)
                Button("OK") {
                    var s = linkText.trimmingCharacters(in: .whitespaces)
                    if !s.contains(":") { s = (s.contains("@") ? "mailto:" : "https://") + s }
                    if let url = URL(string: s), ["http", "https", "mailto"].contains(url.scheme?.lowercased() ?? "") {
                        model.editor.addLink(url)
                    }
                    linkSheet = false
                }
                .keyboardShortcut(.defaultAction)
            }
        }
        .padding(20)
    }

    // MARK: Send

    func startSend(skipping: Set<ConfirmSend> = [], archive: Bool = false) {
        pendingArchive = archive
        let problems = model.problems()
        if problems.contains(.noRecipients) {
            blocking = String(localized: "Add at least one recipient.")
            return
        }
        for p in problems {
            if case .invalid(let bad) = p {
                blocking = String(localized: "These addresses don't look right: \(bad.joined(separator: ", "))")
                return
            }
        }
        if problems.contains(.failedUploads) {
            blocking = String(localized: "A file couldn't be uploaded. Remove it or try again.")
            return
        }
        answered = skipping
        if problems.contains(.attachmentMentioned), !skipping.contains(.attachment) { confirm = .attachment; return }
        if problems.contains(.noSubject), !skipping.contains(.noSubject) { confirm = .noSubject; return }
        if model.confirmsBeforeSend, !skipping.contains(.confirmSend) { confirm = .confirmSend; return }
        answered = []
        Task {
            guard let item = await model.send(archive: archive) else { return }
            close()
            Self.announce(item, model: model)
            // Send and archive: the window moves on from the conversation now, as after Archive
            // (the Hub archives it once the message has gone out).
            if item.archive, item.isUndoWindow || item.sendAt <= Date().addingTimeInterval(60), let threadId = model.threadId {
                WindowModel.active?.archivedBySending(threadId)
            }
        }
    }

    /// "Sending…" with Undo (calls the message back into a draft), or "Scheduled for …".
    static func announce(_ item: OutboxItem, model: ComposeModel) {
        let store = model.store
        let text = item.isUndoWindow ? String(localized: "Sending…")
            : String(localized: "Scheduled for \(item.sendAt.formatted(date: .abbreviated, time: .shortened))")
        let undo: @MainActor () async -> Void = {
            do {
                let d = try await store.api.cancelOutbox(item.id)
                store.noteDraft(d)
                ComposeRouter.shared.open(.init(kind: .draft(id: d.id)))
                // Send and archive called back: the conversation stays where it was.
                if item.archive { await WindowModel.active?.list.refresh() }
            } catch {
                ToastCenter.shared.show(String(localized: "Too late to call it back: \(error.localizedDescription)"))
            }
        }
        ToastCenter.shared.show(text, undo: undo)
        WindowModel.active?.registerExternalUndo(String(localized: "Send"), undo)
        if item.isUndoWindow {
            let delay = max(1, item.sendAt.timeIntervalSinceNow) + 1.5
            Task {
                try? await Task.sleep(for: .seconds(delay))
                await store.refreshOutbox()
                if let o = store.outbox.first(where: { $0.id == item.id }) {
                    if o.status == .failed { ToastCenter.shared.show(String(localized: "Couldn't send “\(o.subject)”: \(o.error ?? "")")) }
                    else if o.status == .sent { ToastCenter.shared.show(String(localized: "Sent")) }
                } else if store.outbox.isEmpty || !store.outbox.contains(where: { $0.draftId == item.draftId }) {
                    ToastCenter.shared.show(String(localized: "Sent"))
                }
            }
        }
    }
}

/// Label and field, aligned like Mail's header rows.
private struct FieldRow<Content: View>: View {
    let label: LocalizedStringKey
    @ViewBuilder var content: Content

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Text(label)
                .foregroundStyle(.secondary)
                .frame(width: 62, alignment: .trailing)
            content
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 7)
    }
}

/// Send: one native split button (Send, with Send Later in its menu),
/// so the toolbar draws it as one control instead of squeezing two into one glass pill.
struct SendSplitButton: View {
    @Bindable var model: ComposeModel
    let send: () -> Void
    @State private var custom = false

    var body: some View {
        Menu {
            Section("Send Later") {
                ForEach(TimePresets.sendLater()) { p in
                    Button("\(p.label) — \(p.date.formatted(.dateTime.weekday(.abbreviated).hour().minute()))") {
                        model.sendAt = p.date
                        send()
                    }
                }
                Button("Pick a Date and Time…") { custom = true }
                if model.canSendAndArchive {
                    Toggle("Archive after sending", isOn: $model.archiveAfterSend)
                }
            }
            if model.sendAt != nil {
                Divider()
                Button("Send Now Instead") { model.sendAt = nil }
            }
        } label: {
            Label(model.sendAt == nil ? "Send" : "Send Later", systemImage: model.sendAt == nil ? "paperplane.fill" : "clock.fill")
                .labelStyle(.titleAndIcon)
        } primaryAction: {
            send()
        }
        .menuStyle(.button)
        .buttonStyle(.borderedProminent)
        .fixedSize()
        .keyboardShortcut(.return, modifiers: .command)
        .accessibilityIdentifier("compose.send")
        .help(model.sendAt.map { String(localized: "Send at \($0.formatted(date: .abbreviated, time: .shortened)) (⌘↩). Click and hold for Send Later.") }
              ?? String(localized: "Send (⌘↩). Click and hold, or use the arrow, for Send Later."))
        .disabled(model.phase == .sending || model.phase == .loading)
        .popover(isPresented: $custom) {
            WhenPicker(title: "Send Later", presets: TimePresets.sendLater(), current: model.sendAt) { d in
                model.sendAt = d
                custom = false
                send()
            }
        }
    }
}

/// Send and archive (⌘⇧↩, Message menu): for replies and forwards when the setting is on.
struct SendAndArchiveButton: View {
    @Bindable var model: ComposeModel
    let send: () -> Void

    var body: some View {
        Button(action: send) {
            Label("Send and Archive", systemImage: "archivebox")
        }
        .help("Send and archive the conversation (⇧⌘↩)")
        .accessibilityIdentifier("compose.sendAndArchive")
        .disabled(model.phase == .sending || model.phase == .loading)
    }
}

/// Options for this message: Request Read Receipt.
struct ComposeOptionsMenu: View {
    @Bindable var model: ComposeModel

    var body: some View {
        if model.canRequestReadReceipt {
            Menu {
                Toggle("Request Read Receipt", isOn: $model.requestReadReceipt)
                    .accessibilityIdentifier("compose.requestReadReceipt")
            } label: {
                Label("Options", systemImage: model.requestReadReceipt ? "checkmark.seal.fill" : "checkmark.seal")
            }
            .menuIndicator(.hidden)
            .help(model.requestReadReceipt ? "Options: a read receipt is requested" : "Options")
            .accessibilityIdentifier("compose.options")
        }
    }
}

/// Insert Template: the account's templates (Settings ▸ Templates); the text goes in at the
/// caret and the subject is used when the message has none. Hidden when there are none.
struct TemplatesMenu: View {
    @Bindable var model: ComposeModel

    var body: some View {
        if !model.store.templates.isEmpty {
            Menu {
                Section("Insert Template") {
                    ForEach(model.store.templates) { t in
                        Button(t.shortcut.map { "\(t.name)  ;\($0)" } ?? t.name) { model.insertTemplate(t) }
                    }
                }
            } label: {
                Label("Insert Template", systemImage: "doc.text")
            }
            .help("Insert Template")
            .accessibilityIdentifier("compose.templates")
        }
    }
}

/// "Remind me if nobody replies" (followUpAt on the send request).
struct RemindMenu: View {
    @Bindable var model: ComposeModel
    @State private var custom = false

    var body: some View {
        Menu {
            Section("Remind Me If No Reply") {
                ForEach(TimePresets.followUp()) { p in
                    Button(p.label) { model.followUpAt = p.date }
                }
                Button("Pick a Date…") { custom = true }
            }
            if model.followUpAt != nil {
                Divider()
                Button("Don't Remind Me") { model.followUpAt = nil }
            }
        } label: {
            if let at = model.followUpAt {
                // Set: say when, so it's visible at a glance.
                Label(String(localized: "Remind \(at.formatted(.dateTime.month().day()))"), systemImage: "bell.fill")
                    .labelStyle(.titleAndIcon)
            } else {
                Label("Remind Me", systemImage: "bell")
            }
        }
        .menuIndicator(.hidden)
        .fixedSize()
        .help("Remind me if nobody replies")
        .accessibilityIdentifier("compose.remind")
        .popover(isPresented: $custom) {
            WhenPicker(title: "Remind Me", presets: TimePresets.followUp(), current: model.followUpAt) { d in
                model.followUpAt = d
                custom = false
            }
        }
    }
}

struct SaveStatus: View {
    let state: ComposeModel.SaveState

    var body: some View {
        Group {
            switch state {
            case .saving: Text("Saving…")
            case .saved: Text("Saved")
            case .error(let m): Label(m, systemImage: "exclamationmark.triangle").foregroundStyle(.orange)
            case .dirty, .clean: Text(" ")
            }
        }
        .font(.caption)
        .foregroundStyle(.secondary)
        .lineLimit(1)
        .animation(.default, value: state)
    }
}

/// Mail's format bar: text style, bold / italic / underline / strikethrough, colour, lists,
/// quote, link, table, emoji and clear formatting. Always there.
struct FormatBar: View {
    let editor: RichTextController
    let link: () -> Void
    let table: () -> Void

    var body: some View {
        // Scrolls sideways in a narrow reply pane.
        ScrollView(.horizontal) { bar }
            .scrollIndicators(.never)
            .scrollBounceBehavior(.basedOnSize, axes: .horizontal)
            .controlSize(.small)
            .accessibilityElement(children: .contain)
            .accessibilityLabel("Format Bar")
            .accessibilityIdentifier("compose.formatBar")
    }

    private var bar: some View {
        HStack(spacing: 8) {
            Picker("Text Style", selection: Binding(get: { editor.style }, set: { editor.setStyle($0) })) {
                ForEach(RichTextStyle.allCases, id: \.self) { s in Text(s.title).tag(s) }
            }
            .labelsHidden()
            .pickerStyle(.menu)
            .fixedSize()
            .help("Text Style")
            .accessibilityIdentifier("format.style")

            ControlGroup {
                toggle("bold", "Bold (⌘B)", "format.bold", on: editor.isBold) { editor.toggleBold() }
                toggle("italic", "Italic (⌘I)", "format.italic", on: editor.isItalic) { editor.toggleItalic() }
                toggle("underline", "Underline (⌘U)", "format.underline", on: editor.isUnderline) { editor.toggleUnderline() }
                toggle("strikethrough", "Strikethrough (⇧⌘X)", "format.strike", on: editor.isStrike) { editor.toggleStrike() }
            }
            .fixedSize()

            colorMenu

            ControlGroup {
                toggle("list.bullet", "Bulleted List (⇧⌘7)", "format.bullets", on: editor.listKind == .bullet) { editor.toggleList(.bullet) }
                toggle("list.number", "Numbered List (⇧⌘8)", "format.numbers", on: editor.listKind == .numbered) { editor.toggleList(.numbered) }
            }
            .fixedSize()

            toggle("text.quote", "Quote (⌘\u{2019})", "format.quote", on: editor.quoteLevel > 0) { editor.toggleQuote() }
                .fixedSize()
            toggle("link", "Add Link (⌘K)", "format.link", on: editor.selectedLink != nil, action: link)
                .fixedSize()
            Button(action: table) { Label("Insert Table", systemImage: "tablecells") }
                .labelStyle(.iconOnly)
                .help("Insert Table")
                .accessibilityIdentifier("format.table")
                .fixedSize()
            Button { editor.showEmojiPicker() } label: { Label("Emoji & Symbols", systemImage: "face.smiling") }
                .labelStyle(.iconOnly)
                .help("Emoji & Symbols")
                .accessibilityIdentifier("format.emoji")
                .fixedSize()
            Button { editor.clearFormatting() } label: { Label("Clear Formatting", systemImage: "eraser") }
                .labelStyle(.iconOnly)
                .help("Clear Formatting")
                .accessibilityIdentifier("format.clear")
                .fixedSize()
        }
    }

    private var colorMenu: some View {
        Menu {
            Button { editor.setColor(nil) } label: { Label("Default Colour", systemImage: "circle.slash") }
            Divider()
            ForEach(RichTextController.palette, id: \.hex) { c in
                Button { editor.setColor(c.hex) } label: {
                    Label { Text(c.name) } icon: { Image(nsImage: Self.swatch(c.hex)) }
                }
            }
        } label: {
            Label {
                Text("Text Colour")
            } icon: {
                Image(nsImage: Self.swatch(editor.colorHex, letter: true))
            }
            .labelStyle(.iconOnly)
        }
        .menuIndicator(.visible)
        .fixedSize()
        .help("Text Colour")
        .accessibilityIdentifier("format.color")
    }

    /// A round colour swatch for menus (NSMenu draws images, not SwiftUI shapes). With
    /// `letter`, an "A" over a bar in the colour, like Mail's colour button.
    static func swatch(_ hex: String?, letter: Bool = false) -> NSImage {
        let color = hex.flatMap(NSColor.init(posternHex:)) ?? .labelColor
        let img = NSImage(size: NSSize(width: 14, height: 14), flipped: false) { r in
            if letter {
                let attrs: [NSAttributedString.Key: Any] = [.font: NSFont.systemFont(ofSize: 11, weight: .semibold), .foregroundColor: NSColor.labelColor]
                NSAttributedString(string: "A", attributes: attrs).draw(at: NSPoint(x: 3, y: 2.5))
                color.setFill()
                NSBezierPath(roundedRect: NSRect(x: 1, y: 0, width: 12, height: 2.5), xRadius: 1, yRadius: 1).fill()
            } else {
                color.setFill()
                NSBezierPath(ovalIn: r.insetBy(dx: 1.5, dy: 1.5)).fill()
            }
            return true
        }
        img.isTemplate = false
        return img
    }

    private func toggle(_ symbol: String, _ help: LocalizedStringKey, _ id: String, on: Bool, action: @escaping () -> Void) -> some View {
        Toggle(isOn: Binding(get: { on }, set: { _ in action() })) {
            Label(help, systemImage: symbol)
        }
        .toggleStyle(.button)
        .labelStyle(.iconOnly)
        .help(help)
        .accessibilityIdentifier(id)
    }
}

/// The text view sized to its content (the surrounding ScrollView scrolls).
struct GrowingTextView: NSViewRepresentable {
    let controller: RichTextController
    var minHeight: CGFloat

    func makeNSView(context: Context) -> GrowingContainer {
        let c = GrowingContainer(textView: controller.textView, minHeight: minHeight)
        return c
    }

    func updateNSView(_ view: GrowingContainer, context: Context) {
        view.minHeight = minHeight
    }

    func sizeThatFits(_ proposal: ProposedViewSize, nsView: GrowingContainer, context: Context) -> CGSize? {
        let width = proposal.width ?? 500
        return CGSize(width: width, height: nsView.height(for: width))
    }

    final class GrowingContainer: NSView {
        let textView: NSTextView
        var minHeight: CGFloat
        nonisolated(unsafe) private var observer: NSObjectProtocol?

        init(textView: NSTextView, minHeight: CGFloat) {
            self.textView = textView
            self.minHeight = minHeight
            super.init(frame: .zero)
            textView.removeFromSuperview()
            textView.isVerticallyResizable = false
            textView.autoresizingMask = []
            addSubview(textView)
            observer = NotificationCenter.default.addObserver(forName: NSText.didChangeNotification, object: textView, queue: .main) { [weak self] _ in
                MainActor.assumeIsolated { self?.invalidateIntrinsicContentSize() }
            }
        }

        required init?(coder: NSCoder) { fatalError() }

        deinit { if let observer { NotificationCenter.default.removeObserver(observer) } }

        override var isFlipped: Bool { true }

        /// Height of the text laid out at `width`; the text keeps wrapping at the view's own width.
        func height(for width: CGFloat) -> CGFloat {
            guard let lm = textView.layoutManager, let tc = textView.textContainer else { return minHeight }
            let inset = textView.textContainerInset
            let current = tc.containerSize
            tc.containerSize = NSSize(width: max(50, width - inset.width * 2), height: .greatestFiniteMagnitude)
            lm.ensureLayout(for: tc)
            let used = lm.usedRect(for: tc).height + inset.height * 2 + 4
            if bounds.width > 0 { tc.containerSize = NSSize(width: max(50, bounds.width - inset.width * 2), height: .greatestFiniteMagnitude) } else { tc.containerSize = current }
            return max(minHeight, ceil(used))
        }

        override var intrinsicContentSize: NSSize { NSSize(width: NSView.noIntrinsicMetric, height: height(for: bounds.width > 0 ? bounds.width : 500)) }

        override func layout() {
            super.layout()
            textView.textContainer?.widthTracksTextView = false
            textView.textContainer?.containerSize = NSSize(width: max(50, bounds.width - textView.textContainerInset.width * 2), height: .greatestFiniteMagnitude)
            textView.frame = NSRect(x: 0, y: 0, width: bounds.width, height: max(bounds.height, height(for: bounds.width)))
        }

        override func setFrameSize(_ newSize: NSSize) {
            super.setFrameSize(newSize)
            needsLayout = true
        }

        override func mouseDown(with event: NSEvent) {
            window?.makeFirstResponder(textView)
            textView.mouseDown(with: event)
        }
    }
}

/// The signature under the text: shown as it will look (pictures too), with Remove and Edit.
private struct SignatureBlock: View {
    let html: String
    let api: APIClient
    let remove: () -> Void
    let edit: () -> Void
    @State private var hover = false

    var body: some View {
        HStack(alignment: .top) {
            VStack(alignment: .leading, spacing: 4) {
                Text("--").foregroundStyle(.tertiary)
                SignaturePreview(html: html, api: api)
                    .opacity(0.85)
            }
            .font(.callout)
            Spacer()
            Menu {
                Button("Edit for This Message", action: edit)
                Button("Leave Off This Message", action: remove)
            } label: {
                Image(systemName: "ellipsis.circle")
            }
            .menuStyle(.borderlessButton)
            .menuIndicator(.hidden)
            .fixedSize()
            .opacity(hover ? 1 : 0.35)
            .help("Signature")
        }
        .padding(10)
        .background(RoundedRectangle(cornerRadius: 8).fill(Color.secondary.opacity(hover ? 0.08 : 0)))
        .onHover { hover = $0 }
    }
}

/// The quoted original (reply) or forwarded message, folded behind "•••" for replies.
private struct QuoteBlock: View {
    @Bindable var model: ComposeModel
    @State private var height: CGFloat = 40

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 8) {
                Button {
                    Motion.animate(.snappy) { model.quoteShown.toggle() }
                } label: {
                    Image(systemName: "ellipsis")
                        .font(.system(size: 11, weight: .bold))
                        .frame(width: 30, height: 16)
                        .background(Capsule().fill(Color.secondary.opacity(0.15)))
                }
                .buttonStyle(.plain)
                .help(model.quoteShown ? "Hide Quoted Text" : "Show Quoted Text")
                if model.quoteShown {
                    Menu("Quoted Text") {
                        Button("Edit Quoted Text") { model.editQuote() }
                        Button("Remove Quoted Text", role: .destructive) { model.removeQuote() }
                    }
                    .menuStyle(.borderlessButton)
                    .fixedSize()
                    .font(.caption)
                }
                if model.isForward, model.forwardOfMessageId != nil {
                    Toggle("Include original attachments", isOn: $model.includeOriginalAttachments)
                        .toggleStyle(.checkbox)
                        .font(.caption)
                }
            }
            if model.quoteShown {
                MailWebView(html: model.quoteForDisplay, appearance: .themed, engineOrigin: model.store.api.baseURL.absoluteString, height: $height)
                    .frame(height: height)
                    .opacity(0.9)
            }
        }
    }
}

/// Files attached to the message being written: a count and total size, then a tile per file
/// (a preview for pictures), with Quick Look, Retry and Remove.
private struct AttachmentTray: View {
    @Bindable var model: ComposeModel
    let add: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 6) {
                Image(systemName: "paperclip").foregroundStyle(.secondary)
                Text(summary).font(.caption).foregroundStyle(.secondary)
                Spacer()
                Button("Add…", action: add)
                    .buttonStyle(.link)
                    .font(.caption)
            }
            ScrollView(.horizontal) {
                HStack(spacing: 8) {
                    if model.isForward && model.includeOriginalAttachments {
                        Label("Original attachments", systemImage: "paperclip")
                            .font(.caption)
                            .padding(.horizontal, 10)
                            .padding(.vertical, 6)
                            .background(RoundedRectangle(cornerRadius: 8).fill(Color.secondary.opacity(0.1)))
                    }
                    ForEach(model.attachments) { a in
                        AttachmentTile(attachment: a, retry: { model.retry(a.id) }, remove: { model.remove(a.id) },
                                       shareLink: model.canShareAsLink ? { model.shareAsLink(a.id) } : nil,
                                       allowLinks: model.canAllowLinks ? (model.allowLinksTitle, { model.allowLinks() }) : nil)
                    }
                }
                .padding(.vertical, 2)
            }
            .scrollIndicators(.never)
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 8)
        .accessibilityElement(children: .contain)
        .accessibilityLabel("Attachments")
        .accessibilityIdentifier("compose.attachments")
    }

    private var summary: String {
        let n = model.attachments.count
        let total = model.attachments.reduce(Int64(0)) { $0 + $1.size }
        let files = n == 1 ? String(localized: "1 attachment") : String(localized: "\(n) attachments")
        return n == 0 ? String(localized: "Original attachments") : "\(files) · \(total.formatted(.byteCount(style: .file)))"
    }
}

private struct AttachmentTile: View {
    let attachment: ComposeAttachment
    let retry: () -> Void
    let remove: () -> Void
    /// The mailbox can put files in OneDrive / Google Drive: send this one as a link.
    var shareLink: (() -> Void)?
    /// The mailbox could, once allowed: "Allow OneDrive links…".
    var allowLinks: (String, () -> Void)?
    @State private var hover = false

    var body: some View {
        HStack(spacing: 8) {
            preview
                .frame(width: 34, height: 34)
                .clipShape(RoundedRectangle(cornerRadius: 5))
            VStack(alignment: .leading, spacing: 1) {
                Text(attachment.filename).lineLimit(1).truncationMode(.middle)
                switch attachment.state {
                case .uploading: Text("Uploading…").foregroundStyle(.secondary)
                case .sharing: Text("Sharing as a link…").foregroundStyle(.secondary)
                case .done: Text(attachment.size.formatted(.byteCount(style: .file))).foregroundStyle(.secondary)
                case .failed(let m): Text(m).foregroundStyle(.red).lineLimit(2).help(m)
                }
            }
            .font(.caption)
            .frame(maxWidth: 190, alignment: .leading)
            if attachment.state == .uploading || attachment.state == .sharing { ProgressView().controlSize(.mini) }
            if attachment.tooLarge, attachment.state != .sharing {
                if let shareLink {
                    Button("Share as Link", action: shareLink)
                        .controlSize(.small)
                        .accessibilityIdentifier("compose.attachment.shareLink")
                } else if let allowLinks {
                    Button(allowLinks.0, action: allowLinks.1)
                        .controlSize(.small)
                        .accessibilityIdentifier("compose.attachment.allowLinks")
                }
            } else if case .failed = attachment.state, attachment.data != nil {
                Button(action: retry) { Image(systemName: "arrow.clockwise") }
                    .buttonStyle(.borderless)
                    .help("Try Again")
                    .accessibilityLabel("Try Again")
            }
            Button(action: remove) { Image(systemName: "xmark.circle.fill").foregroundStyle(.secondary) }
                .buttonStyle(.borderless)
                .help("Remove")
                .accessibilityLabel("Remove \(attachment.filename)")
                .opacity(hover ? 1 : 0.55)
        }
        .padding(.leading, 6)
        .padding(.trailing, 8)
        .padding(.vertical, 5)
        .background(RoundedRectangle(cornerRadius: 8).fill(Color.secondary.opacity(hover ? 0.14 : 0.09)))
        .overlay(RoundedRectangle(cornerRadius: 8).strokeBorder(Color.primary.opacity(0.06)))
        .contrastEdge(cornerRadius: 8)
        .onHover { hover = $0 }
        .contextMenu {
            if let shareLink, !attachment.tooLarge, attachment.upload != nil || attachment.data != nil, attachment.state != .sharing {
                Button("Share as Link Instead", systemImage: "link", action: shareLink)
            }
            Button("Remove", systemImage: "xmark", action: remove)
        }
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("compose.attachment")
    }

    @ViewBuilder
    private var preview: some View {
        if UTType(mimeType: attachment.contentType)?.conforms(to: .image) == true, let data = attachment.data, let img = NSImage(data: data) {
            Image(nsImage: img).resizable().scaledToFill()
        } else {
            Image(nsImage: NSWorkspace.shared.icon(for: UTType(mimeType: attachment.contentType) ?? .data))
                .resizable()
                .scaledToFit()
                .padding(2)
        }
    }
}

/// Presets plus a free text field ("tomorrow 9am", "next friday").
struct WhenPicker: View {
    let title: LocalizedStringKey
    let presets: [TimePresets.Preset]
    var current: Date?
    var onClear: (() -> Void)?
    let pick: (Date) -> Void
    @State private var text = ""
    @State private var custom = Date().addingTimeInterval(3600)
    @FocusState private var focused: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text(title).font(.headline)
            VStack(spacing: 2) {
                ForEach(presets) { p in
                    Button {
                        pick(p.date)
                    } label: {
                        HStack {
                            Text(p.label)
                            Spacer()
                            Text(p.date.formatted(.dateTime.weekday(.abbreviated).day().month(.abbreviated).hour().minute()))
                                .foregroundStyle(.secondary)
                        }
                        .contentShape(Rectangle())
                        .padding(.vertical, 5)
                        .padding(.horizontal, 8)
                    }
                    .buttonStyle(PresetButtonStyle())
                }
            }
            Divider()
            TextField("Type a time, like “tomorrow 9am”", text: $text)
                .textFieldStyle(.roundedBorder)
                .focused($focused)
                .onSubmit { if let d = parsed { pick(d) } }
            if !text.isEmpty {
                Text(parsed.map { $0.formatted(date: .complete, time: .shortened) } ?? String(localized: "Can't read that time"))
                    .font(.caption)
                    .foregroundStyle(parsed == nil ? .red : .secondary)
            }
            HStack {
                DatePicker("", selection: $custom, in: Date()..., displayedComponents: [.date, .hourAndMinute])
                    .labelsHidden()
                    .datePickerStyle(.field)
                Button("Set") { pick(custom) }
            }
            if let onClear, current != nil {
                Button("Remove", role: .destructive, action: onClear)
                    .buttonStyle(.link)
            }
        }
        .padding(14)
        .frame(width: 320)
        .onAppear { focused = true }
    }

    private var parsed: Date? { TimePresets.parse(text) }
}

struct PresetButtonStyle: ButtonStyle {
    @State private var hover = false

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .background(RoundedRectangle(cornerRadius: 6).fill(configuration.isPressed ? Color.accentColor.opacity(0.25) : (hover ? Color.accentColor.opacity(0.12) : .clear)))
            .onHover { hover = $0 }
    }
}

extension FocusedValues {
    @Entry var composeModel: ComposeModel?
}

/// Continuity Camera: an iPhone or iPad nearby takes a photo, scans a document or draws a
/// sketch, and it lands in the message (photos and sketches in the text, scans attached as a
/// PDF). macOS fills the menu with the devices and what each can do.
private struct DeviceImportButton: View {
    let editor: RichTextController

    var body: some View {
        Button {
            editor.focus()
            let menu = NSMenu()
            let item = NSMenuItem(title: String(localized: "Insert from iPhone or iPad"), action: nil, keyEquivalent: "")
            item.identifier = NSMenuItem.importFromDeviceIdentifier
            menu.addItem(item)
            menu.popUp(positioning: nil, at: NSEvent.mouseLocation, in: nil)
        } label: {
            Label("Insert from iPhone or iPad", systemImage: "iphone")
        }
        .help("Insert a photo, scan or sketch from your iPhone or iPad")
        .accessibilityIdentifier("compose.insertFromDevice")
    }
}
