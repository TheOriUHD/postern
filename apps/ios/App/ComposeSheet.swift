import PhotosUI
import PosternKit
import PosternShared
import SwiftUI

struct ComposeSheet: View {
    @State private var model: ComposeModel
    private let mail: MailModel
    private let requestId: UUID

    @Environment(\.scenePhase) private var scenePhase
    private var editor: BodyEditor { model.editor }
    @State private var takingPhoto = false
    /// Photos and camera from the format bar go into the text, not the attachments.
    @State private var photosInline = false
    @State private var editingLink = false
    @State private var linkAddress = ""
    @State private var confirmPlain = false
    @Environment(\.dismiss) private var dismiss
    @Environment(Toasts.self) private var toasts
    @State private var showCc = false
    @State private var importing = false
    @State private var photos: [PhotosPickerItem] = []
    @State private var pickingPhotos = false
    @State private var scheduling: Scheduling?
    /// The questions still to ask before sending, one alert each.
    @State private var asking: [ComposeModel.SendQuestion] = []
    /// Why it can't be sent yet (an address the Hub would refuse).
    @State private var blocked: String?
    @State private var confirmDiscard = false
    /// The signature being changed for this message only.
    @State private var editingSignature = false
    @State private var signatureDraft = ""
    /// The questions before sending were asked for Send and archive.
    @State private var archiving = false
    /// The provider's page that allows OneDrive / Google Drive links.
    @State private var consent: URL?
    @FocusState private var focus: Field?
    /// The address fields and the body are UIKit's own, which `FocusState` can't drive.
    @State private var addressFocus: Field?

    /// "Schedule Send" was tapped in the sheet.
    @State private var scheduleNow = false

    /// One line of the header rows: label, chips, address and pill share it.
    @ScaledMetric(relativeTo: .body) private var lineHeight: CGFloat = 32
    @Environment(\.dynamicTypeSize) private var typeSize

    enum Field: Hashable { case to, cc, bcc, subject, body }
    enum Scheduling: String, Identifiable { case sendLater, followUp; var id: String { rawValue } }

    init(mail: MailModel, request: ComposeRequest, owner: String?) {
        self.mail = mail
        self.requestId = request.id
        var back: ComposeModel?
        if case .resume(let key) = request.kind { back = ComposeModel.parked[key] }
        _model = State(wrappedValue: back ?? ComposeModel(store: mail.store, request: request, owner: owner))
    }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    RecipientField(label: String(localized: "field.to", defaultValue: "To"), store: mail.store, addresses: $model.to, text: $model.typedTo, commit: { model.commit(\.typedTo, into: \.to) }, focus: $addressFocus, field: .to, external: external) {
                        if !showCc && model.cc.isEmpty && model.bcc.isEmpty {
                            Button("Cc/Bcc") { showCc = true }.font(.subheadline)
                        }
                    }
                    if showCc || !model.cc.isEmpty || !model.bcc.isEmpty {
                        RecipientField(label: "Cc", store: mail.store, addresses: $model.cc, text: $model.typedCc, commit: { model.commit(\.typedCc, into: \.cc) }, focus: $addressFocus, field: .cc, external: external) { EmptyView() }
                        RecipientField(label: String(localized: "Bcc"), store: mail.store, addresses: $model.bcc, text: $model.typedBcc, commit: { model.commit(\.typedBcc, into: \.bcc) }, focus: $addressFocus, field: .bcc, external: external) { EmptyView() }
                    }
                    recipientHints
                    from
                    TextField("Subject", text: $model.subject)
                        .focused($focus, equals: .subject)
                        .frame(minHeight: lineHeight)
                        .padding(.vertical, 10)
                    Divider()
                    notices
                    BodyInput(editor: editor, wantsFocus: addressFocus == .body)
                    .overlay(alignment: .topLeading) {
                        if editor.isEmpty && !editor.textView.hasText {
                            Text("Write your message")
                                .foregroundStyle(Color(uiColor: .placeholderText))
                                .padding(.top, 8)
                                .allowsHitTesting(false)
                                .accessibilityHidden(true)
                        }
                    }
                    .padding(.vertical, 4)
                    if !model.signatureBelow || model.quote.isEmpty { signature }
                    if !model.quote.isEmpty {
                        DisclosureGroup(model.replyMode == .forward ? "Forwarded message" : "Quoted text") {
                            Text(ComposeModel.plainText(DraftHTML.quoteInner(model.quote)))
                                .font(.footnote)
                                .foregroundStyle(.secondary)
                                .frame(maxWidth: .infinity, alignment: .leading)
                        }
                        .font(.subheadline)
                        if model.signatureBelow { signature.padding(.top, 12) }
                    }
                    attachments
                }
                .padding(.horizontal, 16)
                .frame(maxWidth: 780)
                .frame(maxWidth: .infinity)
            }
            .scrollDismissesKeyboard(.interactively)
            .safeAreaInset(edge: .bottom, spacing: 0) {
                if let trigger = editor.trigger {
                    TemplateSuggestions(trigger: trigger) { editor.insertTemplate($0) }
                } else if editor.isFocused && !editor.isPlain {
                    FormatBar(editor: editor, showFormats: { editor.toggleFormats() }, editLink: startLink,
                              insertPhoto: { photosInline = true; pickingPhotos = true },
                              takePhoto: UIImagePickerController.isSourceTypeAvailable(.camera) ? { photosInline = true; takingPhoto = true } : nil)
                }
            }
            .alert(editor.link == nil ? "Add Link" : "Edit Link", isPresented: $editingLink) {
                TextField("Address", text: $linkAddress)
                    .keyboardType(.URL)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                Button("OK") { finishLink() }
                if editor.link != nil {
                    Button("Remove Link", role: .destructive) { editor.removeLink() }
                }
                Button("Cancel", role: .cancel) {}
            } message: {
                if !editor.selectedText.isEmpty { Text(editor.selectedText) }
            }
            .alert("Make Plain Text?", isPresented: $confirmPlain) {
                Button("Make Plain Text") { model.makePlainText() }
                Button("Cancel", role: .cancel) {}
            } message: {
                Text("Formatting, pictures and links will be removed.")
            }
            .disabled(model.phase == .loading || model.phase == .sending)
            .overlay {
                if case .unopened(let message) = model.phase {
                    ContentUnavailableView {
                        Label("Couldn’t open this draft", systemImage: "exclamationmark.triangle")
                    } description: {
                        Text(message)
                    } actions: {
                        Button("Try Again") { Task { await model.reopen() } }
                            .buttonStyle(.borderedProminent)
                        Button("Close") { dismiss() }
                    }
                    .background(Color(uiColor: .systemBackground))
                }
            }
            .navigationTitle(model.title)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { toolbar }
        }
        .interactiveDismissDisabled()
        // iPad: files and pictures dropped on the message are attached.
        .modifier(FileDropTarget { model.attach(data: $0, filename: $1, contentType: $2) })
        // Handoff: the draft continues on the Mac or another iPhone or iPad (drafts sync via the Hub).
        .userActivity(PosternActivity.draft, isActive: model.handoffDraftId != nil && !Shared.session.isDemo) { activity in
            activity.title = model.title
            activity.isEligibleForHandoff = true
            activity.isEligibleForSearch = false
            activity.userInfo = ["draftId": model.handoffDraftId ?? "", "hubUrl": Shared.session.saved?.hubURL ?? ""]
            activity.requiredUserInfoKeys = ["draftId"]
        }
        .onAppear {
            model.appeared(as: requestId)
            editor.onFocus = { began in
                if began { addressFocus = .body } else if addressFocus == .body { addressFocus = nil }
            }
            editor.onLinkRequest = { startLink() }
            editor.useFormatPanel()
        }
        .onDisappear { model.disappeared() }
        // Found in the outbox: this composer is done.
        .onChange(of: model.sentElsewhere) { _, item in
            guard let item else { return }
            toasts.show(SendRecovery.notice(item))
            dismiss()
        }
        .onChange(of: scenePhase) { if scenePhase != .active { model.keepCopy() } }
        .onChange(of: [model.typedTo, model.typedCc, model.typedBcc]) { model.changed() }
        .fullScreenCover(isPresented: $takingPhoto) {
            CameraPicker { data in
                takingPhoto = false
                let inline = photosInline
                photosInline = false
                guard let data else { return }
                if inline { editor.insertImage(data, filename: "Photo.jpg") } else { model.attach(data: data, filename: "Photo.jpg", contentType: "image/jpeg") }
            }
            .ignoresSafeArea()
        }
        .task {
            await model.load()
            // The fields are disabled while loading and take focus only once that has drawn.
            try? await Task.sleep(for: .milliseconds(350))
            guard focus == nil, addressFocus == nil else { return }
            addressFocus = model.to.isEmpty ? .to : .body
        }
        .fileImporter(isPresented: $importing, allowedContentTypes: [.item], allowsMultipleSelection: true) { result in
            for url in (try? result.get()) ?? [] { model.attach(url: url) }
        }
        .photosPicker(isPresented: $pickingPhotos, selection: $photos, matching: photosInline ? .images : .any(of: [.images, .videos]))
        .onChange(of: pickingPhotos) { if !pickingPhotos && photos.isEmpty { photosInline = false } }
        .onChange(of: photos) { _, items in
            guard !items.isEmpty else { return }
            photos = []
            let inline = photosInline
            photosInline = false
            Task {
                for (i, item) in items.enumerated() {
                    let type = item.supportedContentTypes.first
                    guard let data = try? await item.loadTransferable(type: Data.self) else {
                        let kind = type?.conforms(to: .movie) == true ? String(localized: "Video") : String(localized: "Photo")
                        model.attachFailed("\(kind) \(i + 1).\(type?.preferredFilenameExtension ?? "jpg")")
                        continue
                    }
                    if inline, type?.conforms(to: .image) != false {
                        editor.insertImage(data, filename: "\(String(localized: "Photo")) \(i + 1).\(type?.preferredFilenameExtension ?? "jpg")")
                        continue
                    }
                    let kind = type?.conforms(to: .movie) == true ? String(localized: "Video") : String(localized: "Photo")
                    model.attach(data: data, filename: "\(kind) \(i + 1).\(type?.preferredFilenameExtension ?? "jpg")", contentType: type?.preferredMIMEType)
                }
            }
        }
        // Sent once the sheet is gone, so a question about the message can show.
        .sheet(item: $scheduling, onDismiss: {
            guard scheduleNow else { return }
            scheduleNow = false
            trySend(archive: false)
        }) { kind in
            NavigationStack {
                Group {
                    switch kind {
                    case .sendLater:
                        SendLaterList(current: model.sendAt, ready: model.canSend, archive: model.canSendAndArchive ? $model.archiveAfterSending : nil) {
                            model.sendAt = $0
                            scheduleNow = $0 != nil && model.canSend
                            scheduling = nil
                        }
                    case .followUp:
                        TimeList(title: String(localized: "Remind Me If No Reply"), presets: TimePresets.followUp(), remove: model.followUpAt == nil ? nil : String(localized: "Remove Reminder")) {
                            model.followUpAt = $0
                            scheduling = nil
                        }
                    }
                }
                .pickerBar { scheduling = nil }
            }
            .presentationDetents(kind == .sendLater ? [.large] : [.medium, .large])
        }
        .alert(oversizedTitle, isPresented: Binding(get: { model.oversized != nil }, set: { if !$0 { model.oversized = nil } }), presenting: model.oversized) { o in
            switch o.offer {
            case .link:
                Button("Share as a Link") { model.shareAsLink(o) }
                Button("Cancel", role: .cancel) {}
            case .allow:
                Button(MoreAccess.allowLinks(provider: o.provider)) { allowLinks() }
                Button("Cancel", role: .cancel) {}
            case .none:
                Button("OK", role: .cancel) {}
            }
        } message: { o in
            let limit = o.limit.formatted(.byteCount(style: .file))
            switch o.offer {
            case .link: Text("Files can add up to \(limit). Share this one as a link to your \(MoreAccess.cloudName(provider: o.provider)) instead?")
            case .allow: Text("Files can add up to \(limit). Allow \(MoreAccess.cloudName(provider: o.provider)) links to share larger files as links.")
            case .none: Text("Files can add up to \(limit).")
            }
        }
        .sheet(item: $consent, onDismiss: { Task { await mail.store.pull() } }) { SafariView(url: $0).ignoresSafeArea() }
        .alert(asking.first?.title ?? "", isPresented: Binding(get: { !asking.isEmpty }, set: { if !$0 { asking = [] } })) {
            Button(model.sendAt == nil ? "Send" : "Schedule Send") { answered() }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text(asking.first?.message ?? "")
        }
        .alert("Can’t send yet", isPresented: Binding(get: { blocked != nil }, set: { if !$0 { blocked = nil } })) {
            Button("OK", role: .cancel) {}
        } message: {
            Text(blocked ?? "")
        }
        .alert("Couldn’t send", isPresented: Binding(get: { if case .failed = model.phase { true } else { false } }, set: { _ in })) {
            Button("OK") { model.keepEditing() }
        } message: {
            if case .failed(let message) = model.phase { Text(message) }
        }
    }

    /// The signature under the text as it will be sent (pictures included), with a menu to pick
    /// another of the sender's signatures, edit it for this message or take it off.
    @ViewBuilder
    private var signature: some View {
        if model.signature != nil || !model.signatures.isEmpty {
            VStack(alignment: .leading, spacing: 6) {
                Menu {
                    Picker("Signature", selection: Binding(get: { model.signatureID ?? (model.signature == nil ? "" : "edited") },
                                                           set: { id in model.use(model.signatures.first { $0.id == id }) })) {
                        ForEach(model.signatures) { s in Text(s.name).tag(s.id) }
                        Text("No Signature").tag("")
                        if model.signature != nil && model.signatureID == nil {
                            Text("Edited for This Message").tag("edited")
                        }
                    }
                    if model.signature != nil {
                        Divider()
                        Button("Edit for This Message", systemImage: "pencil") {
                            signatureDraft = model.signature ?? ""
                            editingSignature = true
                        }
                    }
                } label: {
                    HStack(spacing: 4) {
                        Image(systemName: "signature")
                        Text(signatureLabel).lineLimit(1)
                        Image(systemName: "chevron.up.chevron.down").font(.caption2)
                    }
                    .font(.subheadline)
                }
                .accessibilityLabel("Signature: \(signatureLabel)")
                .accessibilityHint("Choose, edit or remove the signature")
                if let html = model.signature {
                    SignaturePreview(html: html, api: mail.store.api)
                        .opacity(0.7)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.bottom, 12)
            .sheet(isPresented: $editingSignature) {
                NavigationStack {
                    SignatureEditorScreen(html: $signatureDraft, api: mail.store.api)
                        .navigationTitle("Signature for This Message")
                        .navigationBarTitleDisplayMode(.inline)
                        .toolbar {
                            ToolbarItem(placement: .cancellationAction) {
                                Button("Cancel", systemImage: "xmark") { editingSignature = false }
                            }
                            ToolbarItem(placement: .confirmationAction) {
                                Button("Done", systemImage: "checkmark") {
                                    model.set(signature: signatureDraft)
                                    editingSignature = false
                                }
                            }
                        }
                }
            }
        }
    }

    private var signatureLabel: String {
        guard model.signature != nil else { return String(localized: "No Signature") }
        if let id = model.signatureID, let s = model.signatures.first(where: { $0.id == id }) { return s.name }
        return String(localized: "Edited for This Message")
    }

    /// Recipients outside the sending identity's organisation (amber chips).
    private var external: Set<String> { model.recipientChecks.external }

    /// "2 recipients are outside example.com", "You’re replying to 14 people", Bcc hints.
    @ViewBuilder
    private var recipientHints: some View {
        let hints = model.recipientChecks.hints
        if !hints.isEmpty {
            VStack(alignment: .leading, spacing: 4) {
                ForEach(hints, id: \.self) { h in
                    Label(h, systemImage: "exclamationmark.triangle")
                        .font(.footnote)
                        .foregroundStyle(.orange.mix(with: .primary, by: 0.3))
                }
            }
            .padding(.vertical, 8)
            .frame(maxWidth: .infinity, alignment: .leading)
            Divider()
        }
    }

    private var from: some View {
        VStack(alignment: .leading, spacing: 0) {
            // Side by side, or the pill below when the text is very large.
            let row = typeSize.isAccessibilitySize ? AnyLayout(VStackLayout(alignment: .leading, spacing: 8)) : AnyLayout(HStackLayout(spacing: 8))
            row {
                HStack(spacing: 8) {
                    Text("From").foregroundStyle(.secondary)
                    Menu {
                        ForEach(Array(model.identitiesByMailbox.enumerated()), id: \.offset) { _, group in
                            ForEach(group.identities) { i in
                                Button {
                                    model.chooseIdentity(i.id)
                                } label: {
                                    if i.id == model.identityId {
                                        Label(i.name.isEmpty ? i.email : i.name, systemImage: "checkmark")
                                    } else if i.id == model.smartFromHint?.id {
                                        Label(i.name.isEmpty ? i.email : i.name, systemImage: "lightbulb")
                                    } else {
                                        Text(i.name.isEmpty ? i.email : i.name)
                                    }
                                    // The menu's second line.
                                    Text(i.id == model.smartFromHint?.id ? String(localized: "\(i.email) · Suggested") : i.isOnBehalf ? String(localized: "\(i.email) (on behalf)") : i.email)
                                }
                            }
                        }
                    } label: {
                        HStack(spacing: 6) {
                            if let mb = model.identity.flatMap({ mail.store.mailbox($0.mailboxId) }), mail.store.mailboxes.count > 1 {
                                Circle().fill(Color(hex: mb.color)).frame(width: 8, height: 8)
                            }
                            if let i = model.identity {
                                // The very large text sizes need a line for each.
                                let text = typeSize.isAccessibilitySize ? AnyLayout(VStackLayout(alignment: .leading)) : AnyLayout(HStackLayout(spacing: 6))
                                text {
                                    Text(i.name.isEmpty ? i.email : i.name).foregroundStyle(.primary).lineLimit(1)
                                    if !i.name.isEmpty { Text(i.email).foregroundStyle(Ink.quiet).lineLimit(1) }
                                }
                            } else {
                                Text("Choose")
                            }
                            Image(systemName: "chevron.up.chevron.down").font(.caption2)
                        }
                    }
                    .accessibilityLabel("From")
                    .accessibilityValue(model.identity?.label ?? "")
                }
                .frame(minHeight: lineHeight)
                if !typeSize.isAccessibilitySize { Spacer(minLength: 0) }
                if model.offersSigning {
                    Toggle("Signed", systemImage: model.isSigned ? "checkmark.seal.fill" : "seal", isOn: $model.isSigned)
                        .toggleStyle(.button)
                        .controlSize(.small)
                        .font(.footnote)
                        .labelStyle(.titleAndIcon)
                        .fixedSize()
                        .accessibilityHint("Digitally sign this message with your certificate")
                        .accessibilityIdentifier("compose.signed")
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.vertical, 10)
            if let hint = model.smartFromHint {
                HStack(alignment: .firstTextBaseline, spacing: 6) {
                    Image(systemName: "lightbulb")
                    Text("You usually write to these people from \(hint.email).")
                    Button("Switch") { model.chooseIdentity(hint.id) }
                }
                .font(.footnote)
                .foregroundStyle(.secondary)
                .padding(.bottom, 10)
            }
            Divider()
        }
    }

    @ViewBuilder
    private var notices: some View {
        Group {
            if let d = model.sendAt {
                Button { scheduling = .sendLater } label: { Chip(text: String(localized: "Sends \(MailDate.long(d))"), color: .accentColor, symbol: "clock") }
                    .buttonStyle(.plain)
            }
            if let d = model.followUpAt { Chip(text: String(localized: "Reminds you \(MailDate.long(d)) if nobody replies"), color: .orange, symbol: "bell") }
            if model.isPlain {
                Label("Plain text", systemImage: "text.alignleft").font(.footnote).foregroundStyle(.secondary)
            }
            if let notice = model.notice {
                Label(notice, systemImage: "exclamationmark.triangle").font(.footnote).foregroundStyle(.orange)
            }
            if model.conflict != nil {
                VStack(alignment: .leading, spacing: 8) {
                    Label("This draft was changed on another device.", systemImage: "arrow.triangle.2.circlepath")
                        .font(.footnote)
                    HStack {
                        Button("Use Other Version") { model.useOther() }
                        Button("Keep Mine") { Task { await model.keepMine() } }
                            .buttonStyle(.borderedProminent)
                    }
                    .font(.footnote)
                    .controlSize(.small)
                }
                .padding(10)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(Color.orange.opacity(0.12), in: RoundedRectangle(cornerRadius: 12))
            } else if let error = model.saveError {
                Text("Not saved: \(error)").font(.footnote).foregroundStyle(.red)
            }
        }
        .padding(.top, 8)
    }

    @ViewBuilder
    private var attachments: some View {
        if model.replyMode == .forward && model.forwardHasAttachments {
            HStack(spacing: 10) {
                Image(systemName: "paperclip")
                if model.includeOriginalAttachments {
                    Text("The original attachments will be included.").font(.subheadline)
                    Spacer()
                    Button("Leave Them Out") { model.includeOriginalAttachments = false }
                        .font(.subheadline)
                } else {
                    Text("The original attachments are left out.").font(.subheadline).foregroundStyle(.secondary)
                    Spacer()
                    Button("Include Them") { model.includeOriginalAttachments = true }
                        .font(.subheadline)
                }
            }
            .padding(12)
            .background(Color(uiColor: .secondarySystemBackground), in: RoundedRectangle(cornerRadius: 14))
            .padding(.top, 8)
        }
        ForEach(model.attachments) { a in
            HStack(spacing: 10) {
                if a.state == .uploading { ProgressView() } else { Image(systemName: "doc") }
                VStack(alignment: .leading) {
                    Text(a.filename).font(.subheadline).lineLimit(1)
                    if case .failed(let e) = a.state {
                        Text(e).font(.caption).foregroundStyle(.red)
                    } else {
                        Text(a.size.formatted(.byteCount(style: .file))).font(.caption).foregroundStyle(.secondary)
                    }
                }
                Spacer()
                Button("Remove", systemImage: "xmark.circle.fill") { model.remove(a.id) }
                    .labelStyle(.iconOnly)
                    .foregroundStyle(.secondary)
            }
            .padding(12)
            .background(Color(uiColor: .secondarySystemBackground), in: RoundedRectangle(cornerRadius: 14))
            .contextMenu {
                if model.canShareLinks, a.upload != nil {
                    Button("Share as Link Instead", systemImage: "link") { model.shareAsLink(attachment: a.id) }
                }
                Button("Remove", systemImage: "trash", role: .destructive) { model.remove(a.id) }
            }
            .padding(.top, 8)
        }
        ForEach(model.links) { l in
            HStack(spacing: 10) {
                if l.state == .uploading { ProgressView() } else { Image(systemName: "link") }
                VStack(alignment: .leading) {
                    Text(l.filename).font(.subheadline).lineLimit(1)
                    switch l.state {
                    case .uploading:
                        Text("Uploading to \(MoreAccess.cloudName(provider: model.cloudOffer?.provider ?? ""))…").font(.caption).foregroundStyle(.secondary)
                    case .done:
                        Text("Shared as a link · \(l.size.formatted(.byteCount(style: .file)))").font(.caption).foregroundStyle(.secondary)
                    case .failed(let e):
                        Text(e).font(.caption).foregroundStyle(.red)
                    }
                }
                Spacer()
                Button("Remove", systemImage: "xmark.circle.fill") { model.removeLink(l.id) }
                    .labelStyle(.iconOnly)
                    .foregroundStyle(.secondary)
            }
            .padding(12)
            .background(Color(uiColor: .secondarySystemBackground), in: RoundedRectangle(cornerRadius: 14))
            .padding(.top, 8)
        }
    }

    private var oversizedTitle: String {
        guard let o = model.oversized else { return "" }
        return String(localized: "“\(o.filename)” is too large to attach")
    }

    private func allowLinks() {
        Task {
            do {
                consent = try await model.allowLinksURL()
            } catch {
                toasts.show(error.localizedDescription)
            }
        }
    }

    @ToolbarContentBuilder
    private var toolbar: some ToolbarContent {
        // No room for a title beside the buttons: it would show as "New Mes…".
        ToolbarItem(placement: .principal) { Color.clear.frame(width: 1, height: 1).accessibilityHidden(true) }
        ToolbarItem(placement: .cancellationAction) {
            Button("Close", systemImage: "xmark") {
                model.commitRecipients()
                guard model.nothingToKeep else { confirmDiscard = true; return }
                keepAndClose()
            }
                .confirmationDialog("Keep this draft?", isPresented: $confirmDiscard, titleVisibility: .hidden) {
                    Button("Save Draft") { keepAndClose() }
                    Button("Delete Draft", role: .destructive) {
                        Task {
                            await model.discard()
                            dismiss()
                        }
                    }
                }
        }
        ToolbarItemGroup(placement: .primaryAction) {
            // In sight beside Send, not tucked into More.
            Button("Send Later", systemImage: "clock") { scheduling = .sendLater }
            Menu("Add", systemImage: "paperclip") {
                Button("Photos", systemImage: "photo") { pickingPhotos = true }
                if UIImagePickerController.isSourceTypeAvailable(.camera) {
                    Button("Take Photo", systemImage: "camera") { takingPhoto = true }
                }
                Button("Files", systemImage: "folder") { importing = true }
            }
            Menu("More", systemImage: "ellipsis") {
                if !mail.store.templates.isEmpty {
                    Menu("Insert Template", systemImage: "text.badge.plus") {
                        ForEach(mail.store.templates) { t in
                            Button(t.name) { editor.insertTemplate(t) }
                        }
                    }
                }
                if mail.store.can(MailCapability.readReceipts) {
                    Toggle("Request Read Receipt", systemImage: "envelope.badge", isOn: $model.requestReadReceipt)
                }
                Button("Remind Me If No Reply…", systemImage: "bell") { scheduling = .followUp }
                Divider()
                if model.isPlain {
                    Button("Make Rich Text", systemImage: "textformat") { model.makeRichText() }
                } else {
                    Button("Make Plain Text", systemImage: "text.alignleft") {
                        if model.plainTextLosesFormatting { confirmPlain = true } else { model.makePlainText() }
                    }
                }
            }
        }
        if model.offersSendAndArchive {
            ToolbarItem(placement: .confirmationAction) {
                Button("Send and Archive", systemImage: "archivebox") { trySend(archive: true) }
                    .disabled(!model.canSend)
            }
        }
        ToolbarItem(placement: .confirmationAction) {
            Button(model.sendAt == nil ? "Send" : "Schedule Send", systemImage: model.sendAt == nil ? "arrow.up" : "clock.badge.checkmark") { trySend(archive: false) }
            .disabled(!model.canSend)
        }
    }

    /// Closes and keeps the draft. Files still uploading go on behind the closed sheet; if the
    /// message can't be kept whole, it comes back and says why.
    private func keepAndClose() {
        let model = model, mail = mail, toasts = toasts
        let waiting = model.uploadsPending
        if waiting {
            toasts.show(String(localized: "Saving when the files are uploaded…"))
            dismiss()
        }
        Task {
            switch await model.closeAndKeep() {
            case .saved(let missing):
                toasts.show(missing.map { String(localized: "Saved to Drafts without “\($0)”, which could not be attached.") }
                    ?? String(localized: "Saved to Drafts"))
            case .dropped: break
            case .failed(let message):
                // Still on screen: it stays, with the reason above the text.
                if !waiting {
                    toasts.show(model.saveError.map { String(localized: "Not saved: \($0)") } ?? message)
                    return
                }
                toasts.show(message)
                // Another message is being written: this one stays on disk and goes to Drafts.
                guard mail.composing == nil else {
                    ComposeModel.open.remove(model.copyKey)
                    break
                }
                ComposeModel.parked[model.copyKey] = model
                mail.composing = ComposeRequest(kind: .resume(key: model.copyKey))
                return
            }
            if !waiting { dismiss() }
        }
    }

    private func trySend(archive: Bool) {
        model.commitRecipients()
        if let b = model.blocker { blocked = b; return }
        archiving = archive
        let w = model.sendQuestions
        if w.isEmpty { send() } else { asking = w }
    }

    /// ⌘K and the link button: the address of the link at the caret, or a new one.
    private func startLink() {
        guard !editor.isPlain else { return }
        let selected = editor.selectedText.trimmingCharacters(in: .whitespacesAndNewlines)
        linkAddress = editor.link?.absoluteString ?? (selected.contains("@") && !selected.contains(" ") ? "mailto:\(selected)" : selected.hasPrefix("http") ? selected : "")
        editingLink = true
    }

    private func finishLink() {
        var address = linkAddress.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !address.isEmpty else { return }
        if !address.contains(":") { address = address.contains("@") ? "mailto:\(address)" : "https://\(address)" }
        guard let url = URL(string: address), ["http", "https", "mailto", "tel"].contains(url.scheme?.lowercased() ?? "") else {
            toasts.show(String(localized: "That isn’t a web, email or phone address."))
            return
        }
        editor.setLink(url)
    }

    /// "Send" on one question: the next one, or sending once all are answered.
    private func answered() {
        let rest = Array(asking.dropFirst())
        guard !rest.isEmpty else { send(); return }
        // After this alert has gone, so the next one can show.
        Task {
            try? await Task.sleep(for: .milliseconds(400))
            asking = rest
        }
    }

    private func send() {
        Task {
            let archive = archiving
            let scheduled = model.sendAt != nil
            guard let item = await model.send(archive: archive) else { return }
            dismiss()
            SendActivities.start(item)
            // The conversation beside the message goes as after archiving it.
            if item.archive, !scheduled, let thread = model.threadId { mail.leaveArchived(threadId: thread) }
            let mail = mail
            let text = item.isUndoWindow ? String(localized: "Sending…") : String(localized: "Will send \(MailDate.long(item.sendAt))")
            toasts.show(text, undo: {
                Task {
                    do {
                        let draft = try await mail.store.api.cancelOutbox(item.id)
                        mail.store.noteDraft(draft)
                        await SendActivities.end(item.id, phase: .canceled)
                        await mail.store.refreshOutbox()
                        mail.open(draft: draft.id)
                        if item.archive { await mail.list.refresh() }
                    } catch {
                        mail.toasts.show(String(localized: "Too late, it was already sent."))
                    }
                }
            }, seconds: item.isUndoWindow ? Double(mail.store.settings.undoSendSeconds) : 8)
        }
    }
}

/// The system camera; hands back a JPEG, or nil when cancelled.
private struct CameraPicker: UIViewControllerRepresentable {
    let done: (Data?) -> Void

    final class Coordinator: NSObject, UIImagePickerControllerDelegate, UINavigationControllerDelegate {
        let done: (Data?) -> Void
        init(done: @escaping (Data?) -> Void) { self.done = done }

        func imagePickerController(_ picker: UIImagePickerController, didFinishPickingMediaWithInfo info: [UIImagePickerController.InfoKey: Any]) {
            done((info[.originalImage] as? UIImage)?.jpegData(compressionQuality: 0.85))
        }

        func imagePickerControllerDidCancel(_ picker: UIImagePickerController) { done(nil) }
    }

    func makeCoordinator() -> Coordinator { Coordinator(done: done) }

    func makeUIViewController(context: Context) -> UIImagePickerController {
        let picker = UIImagePickerController()
        picker.sourceType = .camera
        picker.delegate = context.coordinator
        return picker
    }

    func updateUIViewController(_ picker: UIImagePickerController, context: Context) {}
}

/// Addresses as chips with a field that suggests contacts.
private struct RecipientField<Accessory: View>: View {
    let label: String
    let store: MailStore
    @Binding var addresses: [Address]
    @Binding var text: String
    let commit: () -> Void
    @Binding var focus: ComposeSheet.Field?
    let field: ComposeSheet.Field
    /// Lower-cased addresses outside the organisation: an amber chip.
    var external: Set<String> = []
    @ViewBuilder let accessory: () -> Accessory

    @State private var suggestions: [Address] = []
    @ScaledMetric(relativeTo: .body) private var lineHeight: CGFloat = 32

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            // Every part is one line high, so the label lines up with the first chip.
            HStack(alignment: .top, spacing: 8) {
                Text(label).foregroundStyle(.secondary).frame(minHeight: lineHeight)
                Flow(spacing: 6) {
                    ForEach(addresses, id: \.email) { a in
                        // Tap to edit; hold for the rest.
                        Button { edit(a) } label: {
                            let outside = external.contains(a.email.trimmingCharacters(in: .whitespaces).lowercased())
                            Chip(text: a.displayName, color: !Recipients.isAddress(a.email) ? .red : outside ? .orange : .accentColor,
                                 symbol: outside ? "building.2" : nil)
                        }
                        .buttonStyle(.plain)
                        .frame(height: lineHeight)
                        .contextMenu {
                            Text(a.email)
                            Button("Edit", systemImage: "pencil") { edit(a) }
                            Button("Copy Address", systemImage: "doc.on.doc") { UIPasteboard.general.string = a.email }
                            Button("Remove", systemImage: "trash", role: .destructive) { remove(a) }
                        }
                        .accessibilityLabel(external.contains(a.email.trimmingCharacters(in: .whitespaces).lowercased())
                            ? String(localized: "\(a.displayName), \(a.email), outside your organisation") : "\(a.displayName), \(a.email)")
                        .accessibilityHint("Edits this address")
                    }
                    AddressInput(label: label, text: $text, wantsFocus: focus == field,
                                 typed: typed,
                                 backspace: { if let last = addresses.last { edit(last) } },
                                 submit: commit,
                                 editing: { began in
                                     if began {
                                         focus = field
                                     } else {
                                         commit()
                                         if focus == field { focus = nil }
                                     }
                                 })
                        // Folds away once there are addresses and you've moved on.
                        .frame(width: typing ? 160 : 1, height: lineHeight)
                }
                Spacer(minLength: 0)
                accessory().frame(minHeight: lineHeight)
            }
            .padding(.vertical, 10)
            .contentShape(.rect)
            .onTapGesture { focus = field }
            if focus == field {
                ForEach(suggestions, id: \.email) { a in
                    Button {
                        add(a)
                        text = ""
                    } label: {
                        HStack(spacing: 10) {
                            Avatar(address: a, size: 32)
                            VStack(alignment: .leading) {
                                Text(a.displayName).foregroundStyle(.primary)
                                Text(a.email).font(.footnote).foregroundStyle(.secondary)
                            }
                        }
                        .padding(.vertical, 6)
                    }
                    .buttonStyle(.plain)
                }
            }
            Divider()
        }
        .task(id: text) {
            let q = text.trimmingCharacters(in: .whitespaces)
            guard !q.isEmpty else { suggestions = []; return }
            try? await Task.sleep(for: .milliseconds(150))
            guard !Task.isCancelled, let found = try? await store.api.contacts(matching: q, limit: 6) else { return }
            // Every address of a person, not just the first.
            var seen = Set<String>()
            suggestions = found.flatMap { c in c.emails.map { Address(name: c.name, email: $0) } }
                .filter { seen.insert($0.email.lowercased()).inserted }
                .prefix(8).map { $0 }
        }
    }

    private var typing: Bool { focus == field || addresses.isEmpty || !text.isEmpty }

    private func typed(from old: String, to raw: String) {
        let before = AddressInput.clean(old)
        let next = AddressInput.clean(raw)
        text = next
        // More than one new character at once is a paste or an AutoFill.
        let pasted = next.count - before.count > 1
        let parsed = Recipients.parse(next)
        let complete = !parsed.isEmpty && parsed.allSatisfy { Recipients.isAddress($0.email) }
        let separated = next.last == "," || next.last == ";"
        // A space ends an address only once it is one: names contain spaces.
        let spaced = next.last == " " && complete && next.filter({ $0 == "<" }).count == next.filter({ $0 == ">" }).count
        let quoting = next.filter({ $0 == "\"" }).count % 2 == 1
        if (pasted && complete) || (separated && !quoting) || spaced { commit() }
    }

    private func edit(_ a: Address) {
        commit()
        remove(a)
        text = Recipients.text(for: a)
        focus = field
    }

    private func remove(_ a: Address) { addresses.removeAll { $0.email == a.email } }

    private func add(_ a: Address) {
        if !addresses.contains(where: { $0.email.caseInsensitiveCompare(a.email) == .orderedSame }) { addresses.append(a) }
        suggestions = []
    }
}

/// UIKit's text field. SwiftUI's empties itself a moment after an address becomes a pill,
/// taking with it whatever was typed in between, and says nothing about Backspace in an
/// empty field. Here both happen while the keystroke is handled.
private struct AddressInput: UIViewRepresentable {
    let label: String
    @Binding var text: String
    let wantsFocus: Bool
    let typed: (_ old: String, _ new: String) -> Void
    let backspace: () -> Void
    let submit: () -> Void
    let editing: (_ began: Bool) -> Void

    /// Nothing starts with a space or a separator (a copied address often brings some).
    static func clean(_ raw: String) -> String {
        let invisible = CharacterSet.whitespacesAndNewlines.union(CharacterSet(charactersIn: "\u{00A0}\u{200B}\u{200E}\u{200F}\u{2060}\u{FEFF},;"))
        return String(String.UnicodeScalarView(raw.unicodeScalars.drop { invisible.contains($0) }))
    }

    final class Field: UITextField {
        var emptyBackspace: () -> Void = {}
        override func deleteBackward() {
            if (text ?? "").isEmpty { emptyBackspace() } else { super.deleteBackward() }
        }
    }

    @MainActor final class Coordinator: NSObject, UITextFieldDelegate {
        var parent: AddressInput
        var last = ""
        init(_ parent: AddressInput) { self.parent = parent }

        /// Brings the field in line when the text was changed by the code.
        func show(in field: UITextField) {
            let wanted = parent.text
            if AddressInput.clean(field.text ?? "") != wanted { field.text = wanted }
            last = field.text ?? ""
        }

        @objc func changed(_ field: UITextField) {
            // An input method mid-word (Japanese, Chinese) must be left alone.
            guard field.markedTextRange == nil else { return }
            parent.typed(last, field.text ?? "")
            show(in: field)
        }

        func textFieldShouldReturn(_ field: UITextField) -> Bool {
            parent.submit()
            show(in: field)
            return false
        }

        func textFieldDidBeginEditing(_ field: UITextField) { parent.editing(true) }
        func textFieldDidEndEditing(_ field: UITextField) { parent.editing(false) }
    }

    func makeCoordinator() -> Coordinator { Coordinator(self) }

    func makeUIView(context: Context) -> Field {
        let field = Field()
        field.delegate = context.coordinator
        field.addTarget(context.coordinator, action: #selector(Coordinator.changed), for: .editingChanged)
        field.font = .preferredFont(forTextStyle: .body)
        field.adjustsFontForContentSizeCategory = true
        field.keyboardType = .emailAddress
        field.textContentType = .emailAddress
        field.autocapitalizationType = .none
        field.autocorrectionType = .no
        field.spellCheckingType = .no
        field.accessibilityLabel = label
        field.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
        return field
    }

    func updateUIView(_ field: Field, context: Context) {
        let coordinator = context.coordinator
        coordinator.parent = self
        field.emptyBackspace = { [weak field] in
            coordinator.parent.backspace()
            if let field { coordinator.show(in: field) }
        }
        // Not `isEnabled`: turning that off ends editing in the middle of a view update.
        field.isUserInteractionEnabled = context.environment.isEnabled
        coordinator.show(in: field)
        if wantsFocus, !field.isFirstResponder {
            Task { @MainActor in
                if coordinator.parent.wantsFocus { field.becomeFirstResponder() }
            }
        }
    }

    func sizeThatFits(_ proposal: ProposedViewSize, uiView: Field, context: Context) -> CGSize? {
        CGSize(width: proposal.width ?? 160, height: uiView.intrinsicContentSize.height)
    }
}

/// Above the keyboard while a `;shortcut` is typed: the templates it could mean. Tap one, or
/// press Tab or Return once the whole shortcut is typed.
private struct TemplateSuggestions: View {
    let trigger: TemplateTrigger
    let insert: (MailTemplate) -> Void

    var body: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 8) {
                ForEach(trigger.suggestions) { t in
                    Button { insert(t) } label: {
                        HStack(spacing: 6) {
                            Text(t.name).lineLimit(1)
                            if let s = t.shortcut {
                                Text(verbatim: ";\(s)").font(.footnote.monospaced()).foregroundStyle(Ink.quiet)
                            }
                            if t.id == trigger.exact?.id {
                                Image(systemName: "arrow.right.to.line").font(.caption).foregroundStyle(Ink.quiet)
                                    .accessibilityHidden(true)
                            }
                        }
                        .padding(.horizontal, 12)
                        .padding(.vertical, 8)
                    }
                    .buttonStyle(.glass)
                    .accessibilityLabel(String(localized: "Insert template \(t.name)"))
                }
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 8)
        }
        .background(.bar)
        .accessibilityElement(children: .contain)
        .accessibilityLabel("Templates")
    }
}
