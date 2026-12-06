import AppKit
import PosternKit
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
    @Environment(\.dismissWindow) private var dismissWindow
    @Environment(\.dismiss) private var dismiss

    init(store: MailStore, request: ComposeRequest) {
        _model = State(initialValue: ComposeModel(store: store, request: request))
    }

    var body: some View {
        ComposeView(model: model, style: .window) {
            dismiss()
        }
        .frame(minWidth: 560, idealWidth: 720, minHeight: 420, idealHeight: 640)
        .navigationTitle(model.windowTitle)
        .task { await model.load() }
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
    @State private var blocking: String?
    @State private var linkSheet = false
    @State private var linkText = ""
    @State private var importing = false
    @State private var dropTargeted = false
    @FocusState private var subjectFocused: Bool

    enum ConfirmSend: Identifiable {
        case noSubject, attachment
        var id: Self { self }
    }

    var body: some View {
        VStack(spacing: 0) {
            if case .failed(let message) = model.phase {
                banner(message, symbol: "exclamationmark.triangle.fill", tint: .orange)
            }
            if model.conflict != nil {
                conflictBanner
            }
            header
            FormatBar(editor: model.editor, attach: { importing = true }, link: openLinkSheet)
                .padding(.horizontal, 16)
                .padding(.vertical, 6)
            Divider()
            editorArea
            if !model.attachments.isEmpty || (model.isForward && model.includeOriginalAttachments) {
                Divider()
                AttachmentTray(model: model)
            }
            if style == .inline { inlineBar }
        }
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
            Button("Send Anyway") { startSend(skipping: [c]) }
            Button("Cancel", role: .cancel) {}
        } message: { c in
            Text(c == .noSubject ? "This message has no subject." : "The text mentions an attachment, but nothing is attached.")
        }
        .sheet(isPresented: $linkSheet) { linkEditor }
        .focusedSceneValue(\.composeModel, model)
        .onChange(of: model.menuAction) { _, a in
            guard let a else { return }
            model.menuAction = nil
            switch a {
            case .send: startSend()
            case .attach: importing = true
            case .link: openLinkSheet()
            case .sendLater: break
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
        confirm == .noSubject ? String(localized: "Send Without a Subject?") : String(localized: "Forgot an Attachment?")
    }

    // MARK: Header

    private var header: some View {
        VStack(spacing: 0) {
            FieldRow(label: "To:") {
                RecipientField(addresses: $model.to, api: model.store.api)
                    .frame(minHeight: 22)
                if !model.showCc || !model.showBcc {
                    HStack(spacing: 8) {
                        if !model.showCc { Button("Cc") { model.showCc = true }.buttonStyle(.link) }
                        if !model.showBcc { Button("Bcc") { model.showBcc = true }.buttonStyle(.link) }
                    }
                    .font(.callout)
                }
            }
            if model.showCc {
                Divider().padding(.leading, 16)
                FieldRow(label: "Cc:") { RecipientField(addresses: $model.cc, api: model.store.api).frame(minHeight: 22) }
            }
            if model.showBcc {
                Divider().padding(.leading, 16)
                FieldRow(label: "Bcc:") { RecipientField(addresses: $model.bcc, api: model.store.api).frame(minHeight: 22) }
            }
            Divider().padding(.leading, 16)
            FieldRow(label: "Subject:") {
                TextField("", text: $model.subject)
                    .textFieldStyle(.plain)
                    .focused($subjectFocused)
                    .onSubmit { model.editor.focus() }
            }
            if model.store.identities.count > 1 || model.smartFromHint != nil {
                Divider().padding(.leading, 16)
                FieldRow(label: "From:") {
                    fromMenu
                    Spacer()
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

    private var fromMenu: some View {
        Menu {
            ForEach(Array(model.identitiesByMailbox.enumerated()), id: \.offset) { _, group in
                Section(group.0?.title ?? "") {
                    ForEach(group.1) { i in
                        Button {
                            model.chooseIdentity(i.id)
                        } label: {
                            if i.id == model.identityId { Label(i.label, systemImage: "checkmark") } else { Text(i.label) }
                        }
                    }
                }
            }
        } label: {
            HStack(spacing: 6) {
                if let mb = model.identity.flatMap({ model.store.mailbox($0.mailboxId) }) {
                    Circle().fill(mb.swiftColor).frame(width: 8, height: 8)
                }
                Text(model.identity?.label ?? String(localized: "Choose a sender"))
            }
        }
        .menuStyle(.borderlessButton)
        .fixedSize()
    }

    // MARK: Text, signature, quote

    private var editorArea: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 10) {
                GrowingTextView(controller: model.editor, minHeight: style == .inline ? 90 : 200)
                    .padding(.horizontal, 16)
                    .padding(.top, 8)
                if let sig = model.signature, !model.signatureRemoved {
                    SignatureBlock(html: sig, remove: model.removeSignature, edit: model.editSignatureInline)
                        .padding(.horizontal, 16)
                } else if model.signatureRemoved, model.identity.map({ !$0.signatureHtml.isEmpty }) == true {
                    Button("Add My Signature") { model.restoreSignature() }
                        .buttonStyle(.link)
                        .font(.caption)
                        .padding(.horizontal, 16)
                }
                if !model.quote.isEmpty {
                    QuoteBlock(model: model)
                        .padding(.horizontal, 16)
                }
            }
            .padding(.bottom, 16)
        }
        .scrollIndicators(.automatic)
        .frame(minHeight: style == .inline ? 120 : 220, maxHeight: style == .inline ? 420 : .infinity)
    }

    // MARK: Bars

    @ToolbarContentBuilder
    private var windowToolbar: some ToolbarContent {
        ToolbarItem(placement: .navigation) {
            SendButton(model: model, send: { startSend() })
        }
        ToolbarItemGroup(placement: .primaryAction) {
            SaveStatus(state: model.saveState)
            RemindMenu(model: model)
            Button { importing = true } label: { Label("Attach Files", systemImage: "paperclip") }
                .help("Attach Files (⇧⌘A)")
            Button(role: .destructive) {
                Task { await model.discard(); close() }
            } label: { Label("Delete Draft", systemImage: "trash") }
                .help("Delete Draft")
        }
    }

    private var inlineBar: some View {
        HStack(spacing: 10) {
            SendButton(model: model, send: { startSend() })
            RemindMenu(model: model)
            Button { importing = true } label: { Image(systemName: "paperclip") }
                .buttonStyle(.borderless)
                .help("Attach Files")
            Spacer()
            SaveStatus(state: model.saveState)
            if let popOut {
                Button {
                    Task {
                        await model.save(force: true)
                        popOut()
                    }
                } label: { Image(systemName: "arrow.up.left.and.arrow.down.right") }
                    .buttonStyle(.borderless)
                    .help("Open in a Window")
            }
            Button(role: .destructive) {
                Task { await model.discard(); close() }
            } label: { Image(systemName: "trash") }
                .buttonStyle(.borderless)
                .help("Delete Draft")
        }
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

    func startSend(skipping: Set<ConfirmSend> = []) {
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
        if problems.contains(.attachmentMentioned), !skipping.contains(.attachment) { confirm = .attachment; return }
        if problems.contains(.noSubject), !skipping.contains(.noSubject), !skipping.contains(.attachment) { confirm = .noSubject; return }
        Task {
            guard let item = await model.send() else { return }
            close()
            Self.announce(item, model: model)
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

/// Send, with Send Later presets in its menu.
struct SendButton: View {
    @Bindable var model: ComposeModel
    let send: () -> Void
    @State private var custom = false

    var body: some View {
        HStack(spacing: 6) {
            Button(action: send) {
                Label(model.sendAt == nil ? "Send" : "Send Later", systemImage: model.sendAt == nil ? "paperplane.fill" : "clock.fill")
                    .labelStyle(.titleAndIcon)
            }
            .buttonStyle(.borderedProminent)
            .keyboardShortcut(.return, modifiers: .command)
            .help(model.sendAt.map { String(localized: "Send at \($0.formatted(date: .abbreviated, time: .shortened)) (⌘↩)") } ?? String(localized: "Send (⌘↩)"))
            .disabled(model.phase == .sending || model.phase == .loading)
            Menu {
                Section("Send Later") {
                    ForEach(TimePresets.sendLater()) { p in
                        Button("\(p.label) — \(p.date.formatted(.dateTime.weekday(.abbreviated).hour().minute()))") { model.sendAt = p.date }
                    }
                    Button("Pick a Date and Time…") { custom = true }
                }
                if model.sendAt != nil {
                    Divider()
                    Button("Send Now Instead") { model.sendAt = nil }
                }
            } label: {
                Image(systemName: "clock")
            }
            .menuIndicator(.hidden)
            .menuStyle(.borderlessButton)
            .fixedSize()
            .help("Send Later")
            .popover(isPresented: $custom) {
                WhenPicker(title: "Send Later", presets: TimePresets.sendLater(), current: model.sendAt) { d in
                    model.sendAt = d
                    custom = false
                }
            }
            if let at = model.sendAt {
                Text(at.formatted(date: .abbreviated, time: .shortened))
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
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
            Label(model.followUpAt.map { String(localized: "Remind \($0.formatted(.dateTime.month().day()))") } ?? String(localized: "Remind Me"),
                  systemImage: model.followUpAt == nil ? "bell" : "bell.fill")
        }
        .menuIndicator(.hidden)
        .fixedSize()
        .help("Remind me if nobody replies")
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

/// Bold, italic, lists, quote level, link, attach.
struct FormatBar: View {
    let editor: RichTextController
    let attach: () -> Void
    let link: () -> Void

    var body: some View {
        HStack(spacing: 2) {
            toggle("bold", on: editor.isBold, help: "Bold (⌘B)") { editor.toggleBold() }
            toggle("italic", on: editor.isItalic, help: "Italic (⌘I)") { editor.toggleItalic() }
            toggle("underline", on: editor.isUnderline, help: "Underline (⌘U)") { editor.toggleUnderline() }
            toggle("strikethrough", on: editor.isStrike, help: "Strikethrough") { editor.toggleStrike() }
            Divider().frame(height: 16).padding(.horizontal, 6)
            toggle("list.bullet", on: editor.listKind == .bullet, help: "Bulleted List") { editor.toggleList(.bullet) }
            toggle("list.number", on: editor.listKind == .numbered, help: "Numbered List") { editor.toggleList(.numbered) }
            toggle("increase.quotelevel", on: editor.quoteLevel > 0, help: "Increase Quote Level (⌘')") { editor.changeQuoteLevel(1) }
            toggle("decrease.quotelevel", on: false, help: "Decrease Quote Level (⌥⌘')") { editor.changeQuoteLevel(-1) }
                .disabled(editor.quoteLevel == 0)
            Divider().frame(height: 16).padding(.horizontal, 6)
            toggle("link", on: editor.selectedLink != nil, help: "Add Link (⌘K)", action: link)
            toggle("textformat.characters.dottedunderline", on: false, help: "Clear Formatting") { editor.clearFormatting() }
            Spacer()
        }
        .buttonStyle(.borderless)
    }

    private func toggle(_ symbol: String, on: Bool, help: LocalizedStringKey, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Image(systemName: symbol)
                .frame(width: 24, height: 22)
                .background(on ? Color.accentColor.opacity(0.18) : .clear, in: RoundedRectangle(cornerRadius: 5))
                .foregroundStyle(on ? Color.accentColor : .primary)
        }
        .help(help)
        .accessibilityLabel(Text(help))
        .accessibilityAddTraits(on ? .isSelected : [])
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

/// The signature under the text: shown as it will look, with Remove and Edit.
private struct SignatureBlock: View {
    let html: String
    let remove: () -> Void
    let edit: () -> Void
    @State private var hover = false

    var body: some View {
        HStack(alignment: .top) {
            VStack(alignment: .leading, spacing: 4) {
                Text("--").foregroundStyle(.tertiary)
                Text(AttributedString(RichTextHTML.plainText(html).trimmingCharacters(in: .whitespacesAndNewlines)))
                    .foregroundStyle(.secondary)
                    .textSelection(.enabled)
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
                    withAnimation(.snappy) { model.quoteShown.toggle() }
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

/// Files attached to the message being written.
private struct AttachmentTray: View {
    @Bindable var model: ComposeModel

    var body: some View {
        ScrollView(.horizontal) {
            HStack(spacing: 8) {
                if model.isForward && model.includeOriginalAttachments {
                    Label("Original attachments", systemImage: "paperclip")
                        .font(.caption)
                        .padding(.horizontal, 10)
                        .padding(.vertical, 6)
                        .background(Capsule().fill(Color.secondary.opacity(0.12)))
                }
                ForEach(model.attachments) { a in
                    HStack(spacing: 6) {
                        Image(nsImage: NSWorkspace.shared.icon(for: UTType(mimeType: a.contentType) ?? .data))
                            .resizable()
                            .frame(width: 18, height: 18)
                        VStack(alignment: .leading, spacing: 0) {
                            Text(a.filename).lineLimit(1).truncationMode(.middle)
                            switch a.state {
                            case .uploading: Text("Uploading…").foregroundStyle(.secondary)
                            case .done: Text(a.size.formatted(.byteCount(style: .file))).foregroundStyle(.secondary)
                            case .failed(let m): Text(m).foregroundStyle(.red)
                            }
                        }
                        .font(.caption)
                        .frame(maxWidth: 180, alignment: .leading)
                        if case .uploading = a.state { ProgressView().controlSize(.mini) }
                        if case .failed = a.state {
                            Button { model.retry(a.id) } label: { Image(systemName: "arrow.clockwise") }
                                .buttonStyle(.borderless)
                                .help("Try Again")
                        }
                        Button { model.remove(a.id) } label: { Image(systemName: "xmark.circle.fill").foregroundStyle(.secondary) }
                            .buttonStyle(.borderless)
                            .help("Remove")
                    }
                    .padding(.leading, 8)
                    .padding(.trailing, 6)
                    .padding(.vertical, 5)
                    .background(RoundedRectangle(cornerRadius: 7).fill(Color.secondary.opacity(0.1)))
                }
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 8)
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
