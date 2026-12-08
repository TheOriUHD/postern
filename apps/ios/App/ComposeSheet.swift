import PhotosUI
import PosternKit
import SwiftUI

struct ComposeSheet: View {
    @State private var model: ComposeModel
    private let mail: MailModel

    @Environment(\.dismiss) private var dismiss
    @Environment(Toasts.self) private var toasts
    @State private var showCc = false
    @State private var importing = false
    @State private var photos: [PhotosPickerItem] = []
    @State private var pickingPhotos = false
    @State private var scheduling: Scheduling?
    @State private var asking: String?
    @State private var confirmDiscard = false
    @FocusState private var focus: Field?

    enum Field: Hashable { case to, cc, bcc, subject, body }
    enum Scheduling: String, Identifiable { case sendLater, followUp; var id: String { rawValue } }

    init(mail: MailModel, request: ComposeRequest) {
        self.mail = mail
        _model = State(initialValue: ComposeModel(store: mail.store, request: request))
    }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    RecipientField(label: "To", store: mail.store, addresses: $model.to, text: $model.typedTo, commit: { model.commit(\.typedTo, into: \.to) }, focus: $focus, field: .to) {
                        if !showCc && model.cc.isEmpty && model.bcc.isEmpty {
                            Button("Cc/Bcc") { showCc = true }.font(.subheadline)
                        }
                    }
                    if showCc || !model.cc.isEmpty || !model.bcc.isEmpty {
                        RecipientField(label: "Cc", store: mail.store, addresses: $model.cc, text: $model.typedCc, commit: { model.commit(\.typedCc, into: \.cc) }, focus: $focus, field: .cc) { EmptyView() }
                        RecipientField(label: "Bcc", store: mail.store, addresses: $model.bcc, text: $model.typedBcc, commit: { model.commit(\.typedBcc, into: \.bcc) }, focus: $focus, field: .bcc) { EmptyView() }
                    }
                    from
                    TextField("Subject", text: $model.subject)
                        .focused($focus, equals: .subject)
                        .padding(.vertical, 12)
                    Divider()
                    notices
                    // Not a vertical TextField: Return on a hardware keyboard ends editing there.
                    TextEditor(text: $model.text)
                        .focused($focus, equals: .body)
                        .scrollDisabled(true)
                        .scrollContentBackground(.hidden)
                        .frame(minHeight: 180, alignment: .top)
                        .accessibilityLabel("Message")
                        .overlay(alignment: .topLeading) {
                            if model.text.isEmpty {
                                Text("Write your message")
                                    .foregroundStyle(Color(uiColor: .placeholderText))
                                    .padding(.horizontal, 5)
                                    .padding(.top, 8)
                                    .allowsHitTesting(false)
                                    .accessibilityHidden(true)
                            }
                        }
                        .padding(.horizontal, -5)
                        .padding(.vertical, 4)
                    if let signature = model.signature {
                        Text(ComposeModel.plainText(signature)).foregroundStyle(.secondary).padding(.bottom, 12)
                    }
                    if !model.quote.isEmpty {
                        DisclosureGroup(model.replyMode == .forward ? "Forwarded message" : "Quoted text") {
                            Text(ComposeModel.plainText(DraftHTML.quoteInner(model.quote)))
                                .font(.footnote)
                                .foregroundStyle(.secondary)
                                .frame(maxWidth: .infinity, alignment: .leading)
                        }
                        .font(.subheadline)
                    }
                    attachments
                }
                .padding(.horizontal, 16)
                .frame(maxWidth: 780)
                .frame(maxWidth: .infinity)
            }
            .scrollDismissesKeyboard(.interactively)
            .disabled(model.phase == .loading || model.phase == .sending)
            .navigationTitle(model.title)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { toolbar }
        }
        .interactiveDismissDisabled()
        .task {
            await model.load()
            // The fields are disabled while loading and take focus only once that has drawn.
            try? await Task.sleep(for: .milliseconds(350))
            if focus == nil { focus = model.to.isEmpty ? .to : .body }
        }
        .fileImporter(isPresented: $importing, allowedContentTypes: [.item], allowsMultipleSelection: true) { result in
            for url in (try? result.get()) ?? [] { model.attach(url: url) }
        }
        .photosPicker(isPresented: $pickingPhotos, selection: $photos, matching: .images)
        .onChange(of: photos) { _, items in
            guard !items.isEmpty else { return }
            photos = []
            Task {
                for (i, item) in items.enumerated() {
                    guard let data = try? await item.loadTransferable(type: Data.self) else { continue }
                    let type = item.supportedContentTypes.first
                    model.attach(data: data, filename: "Photo \(i + 1).\(type?.preferredFilenameExtension ?? "jpg")", contentType: type?.preferredMIMEType)
                }
            }
        }
        .sheet(item: $scheduling) { kind in
            NavigationStack {
                Group {
                    switch kind {
                    case .sendLater:
                        TimeList(title: "Send Later", presets: TimePresets.sendLater(), remove: model.sendAt == nil ? nil : "Send Now Instead") {
                            model.sendAt = $0
                            scheduling = nil
                        }
                    case .followUp:
                        TimeList(title: "Remind Me If No Reply", presets: TimePresets.followUp(), remove: model.followUpAt == nil ? nil : "Remove Reminder") {
                            model.followUpAt = $0
                            scheduling = nil
                        }
                    }
                }
                .pickerBar { scheduling = nil }
            }
            .presentationDetents([.medium, .large])
        }
        .alert("Send anyway?", isPresented: Binding(get: { asking != nil }, set: { if !$0 { asking = nil } })) {
            Button("Send") { send() }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text(asking ?? "")
        }
        .alert("Couldn’t send", isPresented: Binding(get: { if case .failed = model.phase { true } else { false } }, set: { _ in })) {
            Button("OK") { model.keepEditing() }
        } message: {
            if case .failed(let message) = model.phase { Text(message) }
        }
    }

    private var from: some View {
        VStack(spacing: 0) {
            HStack {
                Text("From").foregroundStyle(.secondary)
                Menu {
                    Picker("From", selection: $model.identityId) {
                        ForEach(mail.store.identities) { i in
                            Text(i.email).tag(Optional(i.id))
                        }
                    }
                } label: {
                    HStack(spacing: 4) {
                        Text(model.identity?.email ?? "Choose").lineLimit(1)
                        Image(systemName: "chevron.up.chevron.down").font(.caption2)
                    }
                }
                Spacer()
            }
            .padding(.vertical, 12)
            Divider()
        }
    }

    @ViewBuilder
    private var notices: some View {
        Group {
            if let d = model.sendAt { Chip(text: "Sends \(MailDate.long(d))", color: .accentColor, symbol: "clock") }
            if let d = model.followUpAt { Chip(text: "Reminds you \(MailDate.long(d)) if nobody replies", color: .orange, symbol: "bell") }
            if model.hasFormatting {
                Text("This draft has formatting. Changing the text here turns it into plain text.")
                    .font(.footnote).foregroundStyle(.secondary)
            }
            if let error = model.saveError {
                Text("Not saved: \(error)").font(.footnote).foregroundStyle(.red)
            }
        }
        .padding(.top, 8)
    }

    @ViewBuilder
    private var attachments: some View {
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
            .padding(.top, 8)
        }
    }

    @ToolbarContentBuilder
    private var toolbar: some ToolbarContent {
        ToolbarItem(placement: .cancellationAction) {
            Button("Close", systemImage: "xmark") {
                model.commitRecipients()
                guard model.nothingToKeep else { confirmDiscard = true; return }
                Task {
                    _ = await model.closeAndKeep()
                    dismiss()
                }
            }
                .confirmationDialog("Keep this draft?", isPresented: $confirmDiscard, titleVisibility: .hidden) {
                    Button("Save Draft") {
                        Task {
                            if await model.closeAndKeep() { toasts.show("Saved to Drafts") }
                            dismiss()
                        }
                    }
                    Button("Delete Draft", role: .destructive) {
                        Task {
                            await model.discard()
                            dismiss()
                        }
                    }
                }
        }
        ToolbarItemGroup(placement: .primaryAction) {
            Menu("Add", systemImage: "paperclip") {
                Button("Photos", systemImage: "photo") { pickingPhotos = true }
                Button("Files", systemImage: "folder") { importing = true }
                Divider()
                Button("Send Later…", systemImage: "clock") { scheduling = .sendLater }
                Button("Remind Me If No Reply…", systemImage: "bell") { scheduling = .followUp }
            }
        }
        ToolbarItem(placement: .confirmationAction) {
            Button("Send", systemImage: "arrow.up") {
                model.commitRecipients()
                if let w = model.warning { asking = w } else { send() }
            }
            .disabled(!model.canSend)
        }
    }

    private func send() {
        Task {
            guard let item = await model.send() else { return }
            dismiss()
            if item.isUndoWindow {
                let mail = mail
                toasts.show("Sending…", undo: {
                    Task {
                        do {
                            let draft = try await mail.store.api.cancelOutbox(item.id)
                            mail.store.noteDraft(draft)
                            mail.open(draft: draft.id)
                        } catch {
                            mail.toasts.show("Too late, it was already sent.")
                        }
                    }
                }, seconds: Double(mail.store.settings.undoSendSeconds))
            } else {
                toasts.show("Will send \(MailDate.long(item.sendAt))")
            }
        }
    }
}

/// Addresses as chips with a field that suggests contacts.
private struct RecipientField<Accessory: View>: View {
    let label: String
    let store: MailStore
    @Binding var addresses: [Address]
    @Binding var text: String
    let commit: () -> Void
    var focus: FocusState<ComposeSheet.Field?>.Binding
    let field: ComposeSheet.Field
    @ViewBuilder let accessory: () -> Accessory

    @State private var suggestions: [Address] = []

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Text(label).foregroundStyle(.secondary)
                Flow(spacing: 6) {
                    ForEach(addresses, id: \.email) { a in
                        Menu {
                            Text(a.email)
                            Button("Remove", systemImage: "trash", role: .destructive) { addresses.removeAll { $0.email == a.email } }
                        } label: {
                            Chip(text: a.displayName, color: .accentColor)
                        }
                    }
                    TextField("", text: $text)
                        .keyboardType(.emailAddress)
                        .textContentType(.emailAddress)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .focused(focus, equals: field)
                        // Folds away once there are addresses and you've moved on.
                        .frame(width: typing ? 160 : 1)
                        .onSubmit { commit() }
                        .onChange(of: text) { _, t in
                            if t.hasSuffix(",") || t.hasSuffix(";") || t.hasSuffix(" ") { commit() }
                        }
                        .accessibilityLabel(label)
                }
                Spacer(minLength: 0)
                accessory()
            }
            .padding(.vertical, 12)
            .contentShape(.rect)
            .onTapGesture { focus.wrappedValue = field }
            if focus.wrappedValue == field {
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
        .onChange(of: focus.wrappedValue) { old, _ in
            if old == field { commit() }
        }
        .task(id: text) {
            let q = text.trimmingCharacters(in: .whitespaces)
            guard !q.isEmpty else { suggestions = []; return }
            try? await Task.sleep(for: .milliseconds(150))
            guard !Task.isCancelled, let found = try? await store.api.contacts(matching: q, limit: 6) else { return }
            suggestions = found.compactMap { c in c.emails.first.map { Address(name: c.name, email: $0) } }
        }
    }

    private var typing: Bool { focus.wrappedValue == field || addresses.isEmpty || !text.isEmpty }

    private func add(_ a: Address) {
        if !addresses.contains(where: { $0.email.caseInsensitiveCompare(a.email) == .orderedSame }) { addresses.append(a) }
        suggestions = []
    }
}
