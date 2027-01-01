import PosternKit
import SwiftUI
import UniformTypeIdentifiers

/// Settings ▸ Templates: reusable replies, put into a message from the composer's menu or by
/// typing their ;shortcut. They live on the Hub, so every device has the same ones.
struct TemplateSettings: View {
    let model: SettingsModel
    @State private var templates: [SettingsTemplate] = []
    @State private var loaded = false
    @State private var editing: Editing?
    @State private var deleting: SettingsTemplate?

    enum Editing: Identifiable {
        case new
        case edit(SettingsTemplate)
        var id: String { if case .edit(let t) = self { t.id } else { "new" } }
    }

    var body: some View {
        Form {
            Section {
                ForEach(templates) { t in
                    Button { editing = .edit(t) } label: {
                        VStack(alignment: .leading, spacing: 2) {
                            HStack(spacing: 6) {
                                Text(t.name).foregroundStyle(.primary)
                                if let s = t.shortcut {
                                    Text(verbatim: ";\(s)")
                                        .font(.footnote.monospaced())
                                        .foregroundStyle(Ink.quiet)
                                }
                            }
                            Text(ComposeModel.plainText(t.html))
                                .font(.footnote)
                                .foregroundStyle(Ink.quiet)
                                .lineLimit(2)
                        }
                    }
                    .tint(.primary)
                    .swipeActions {
                        Button("Delete", systemImage: "trash", role: .destructive) { deleting = t }
                    }
                    .contextMenu {
                        Button("Edit", systemImage: "pencil") { editing = .edit(t) }
                        Button("Delete", systemImage: "trash", role: .destructive) { deleting = t }
                    }
                }
                Button("Add Template", systemImage: "plus") { editing = .new }
            } footer: {
                Text("Put a template into a message from the composer’s menu, or type ; and its shortcut, then tap it or press Tab.")
            }
        }
        .overlay {
            if !loaded { ProgressView() }
        }
        .navigationTitle("Templates")
        .task { await load() }
        .sheet(item: $editing) { e in
            TemplateEditor(model: model, template: { if case .edit(let t) = e { t } else { nil } }(), taken: shortcuts(except: e.id)) { saved in
                if let i = templates.firstIndex(where: { $0.id == saved.id }) { templates[i] = saved } else { templates.append(saved) }
            }
        }
        .confirmationDialog("Delete this template?", isPresented: Binding(get: { deleting != nil }, set: { if !$0 { deleting = nil } }), titleVisibility: .visible, presenting: deleting) { t in
            Button("Delete “\(t.name)”", role: .destructive) { Task { await delete(t) } }
        }
    }

    private func shortcuts(except id: String) -> Set<String> {
        Set(templates.filter { $0.id != id }.compactMap { $0.shortcut?.lowercased() })
    }

    private func load() async {
        do {
            templates = try await model.store.api.templates().sorted { $0.sortOrder < $1.sortOrder }
        } catch {
            model.report(String(localized: "Couldn’t load your templates: \(error.localizedDescription)"))
        }
        loaded = true
    }

    private func delete(_ t: SettingsTemplate) async {
        do {
            try await model.store.api.deleteTemplate(t.id)
            templates.removeAll { $0.id == t.id }
            await model.store.pull()
        } catch {
            model.report(String(localized: "That couldn’t be deleted: \(error.localizedDescription)"))
        }
    }
}

/// One template: name, shortcut, subject and text.
private struct TemplateEditor: View {
    let model: SettingsModel
    let template: SettingsTemplate?
    /// Shortcuts other templates use (lowercased).
    let taken: Set<String>
    let saved: (SettingsTemplate) -> Void

    @Environment(\.dismiss) private var dismiss
    @State private var name = ""
    @State private var shortcut = ""
    @State private var subject = ""
    /// The text, formatted like a message (no pictures: those belong to a message's uploads).
    @State private var editor = BodyEditor()
    @State private var saving = false
    /// The template's files (capability "templateAttachments"), uploaded as they are added.
    @State private var files: [Upload] = []
    @State private var uploading = 0
    @State private var addingFiles = false
    @State private var confirmDiscard = false

    private var hasFiles: Bool { model.store.hub?.has(MailCapability.templateAttachments) == true }

    /// The placeholders, by name: filled in when the template is inserted (TemplateFill).
    private static var placeholders: [(String, String)] {
        [
            (String(localized: "First name"), String(localized: "{first name}")),
            (String(localized: "Last name"), String(localized: "{last name}")),
            (String(localized: "Full name"), String(localized: "{full name}")),
            (String(localized: "Email address"), String(localized: "{email}")),
            (String(localized: "My name"), String(localized: "{my name}")),
            (String(localized: "My first name"), String(localized: "{my first name}")),
            (String(localized: "My email address"), String(localized: "{my email}")),
            (String(localized: "Date"), String(localized: "{date}")),
            (String(localized: "Weekday"), String(localized: "{weekday}")),
            (String(localized: "Time"), String(localized: "{time}")),
            (String(localized: "Cursor position"), "{cursor}"),
        ]
    }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    TextField("Name", text: $name)
                    HStack(spacing: 2) {
                        Text(verbatim: ";").foregroundStyle(.secondary)
                        TextField("Shortcut", text: $shortcut)
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled()
                    }
                    TextField("Subject (optional)", text: $subject)
                } footer: {
                    if let problem = shortcutProblem {
                        Text(problem).foregroundStyle(.red)
                    } else {
                        Text("The subject is used when the message has none yet.")
                    }
                }
                Section {
                    BodyInput(editor: editor, wantsFocus: false, minHeight: 180)
                } header: {
                    HStack {
                        Text("Text")
                        Spacer()
                        Menu("Insert Placeholder", systemImage: "curlybraces") {
                            ForEach(Self.placeholders, id: \.1) { p in
                                Button { editor.insertText(p.1) } label: { Text(verbatim: "\(p.0)  \(p.1)") }
                            }
                        }
                        .font(.footnote)
                        .textCase(nil)
                    }
                } footer: {
                    Text("Placeholders like {first name} are filled in when you insert the template.")
                }
                if hasFiles { filesSection }
            }
            .safeAreaInset(edge: .bottom, spacing: 0) {
                if editor.isFocused {
                    FormatBar(editor: editor, showFormats: { editor.toggleFormats() }, editLink: nil, insertPhoto: nil, takePhoto: nil)
                }
            }
            .navigationTitle(template == nil ? "New Template" : "Edit Template")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel", systemImage: "xmark") { if changed { confirmDiscard = true } else { dismiss() } }
                        .confirmationDialog("Discard your changes?", isPresented: $confirmDiscard, titleVisibility: .visible) {
                            Button("Discard Changes", role: .destructive) { dismiss() }
                            Button("Keep Editing", role: .cancel) {}
                        }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("Save", systemImage: "checkmark") { Task { await save() } }
                        .disabled(!canSave)
                }
            }
            .disabled(saving)
            .fileImporter(isPresented: $addingFiles, allowedContentTypes: [.item], allowsMultipleSelection: true) { result in
                if case .success(let urls) = result { add(urls) }
            }
        }
        .asksBeforeDiscarding(changed) { dismiss() }
        .onAppear {
            editor.useFormatPanel()
            guard let template else { return }
            name = template.name
            shortcut = template.shortcut ?? ""
            subject = template.subject ?? ""
            editor.setHTML(template.html)
            files = template.attachments
        }
    }

    /// Files that come with the template: added to the message each time it is inserted.
    private var filesSection: some View {
        Section {
            ForEach(files) { f in
                HStack {
                    Image(systemName: "paperclip").foregroundStyle(.secondary)
                    Text(f.filename).lineLimit(1).truncationMode(.middle)
                    Spacer()
                    Text(f.size.formatted(.byteCount(style: .file))).font(.footnote).foregroundStyle(.secondary)
                }
                .swipeActions {
                    Button("Remove", systemImage: "trash", role: .destructive) { files.removeAll { $0.id == f.id } }
                }
            }
            Button("Add Files…", systemImage: "plus") { addingFiles = true }
        } header: {
            HStack {
                Text("Files")
                if uploading > 0 { ProgressView().controlSize(.mini) }
            }
        } footer: {
            if files.isEmpty { Text("No files. Files you add here are attached each time you insert the template.") }
        }
    }

    private func add(_ urls: [URL]) {
        for url in urls {
            let access = url.startAccessingSecurityScopedResource()
            let data = try? Data(contentsOf: url)
            if access { url.stopAccessingSecurityScopedResource() }
            guard let data else { continue }
            let type = UTType(filenameExtension: url.pathExtension)?.preferredMIMEType
            uploading += 1
            Task {
                defer { uploading -= 1 }
                do {
                    files.append(try await model.store.api.upload(data: data, filename: url.lastPathComponent, contentType: type))
                } catch {
                    model.report(String(localized: "Couldn’t add \(url.lastPathComponent): \(error.localizedDescription)"))
                }
            }
        }
    }

    private var trimmedShortcut: String {
        var s = shortcut.trimmingCharacters(in: .whitespaces)
        if s.hasPrefix(";") { s.removeFirst() }
        return s
    }

    /// The Hub's rule (`compose/templates.go`): 1 to 32 letters, digits, _ or -.
    private var shortcutProblem: String? {
        let s = trimmedShortcut
        guard !s.isEmpty else { return nil }
        if s.wholeMatch(of: /[\p{L}\p{N}_-]{1,32}/) == nil {
            return String(localized: "A shortcut is up to 32 letters, digits, - or _, without spaces.")
        }
        if taken.contains(s.lowercased()) { return String(localized: "Another template uses this shortcut.") }
        return nil
    }

    private var canSave: Bool {
        !name.trimmingCharacters(in: .whitespaces).isEmpty && shortcutProblem == nil && !editor.isEmpty && !saving && uploading == 0
    }

    private var changed: Bool {
        name != (template?.name ?? "") || shortcut != (template?.shortcut ?? "") || subject != (template?.subject ?? "") || editor.edited
            || files.map(\.id) != (template?.attachments.map(\.id) ?? [])
    }

    private func save() async {
        saving = true
        defer { saving = false }
        do {
            let s = trimmedShortcut
            let subj = subject.trimmingCharacters(in: .whitespaces)
            let t = try await model.store.api.saveTemplate(id: template?.id, name: name.trimmingCharacters(in: .whitespaces),
                                                           shortcut: s.isEmpty ? nil : s, subject: subj.isEmpty ? nil : subj, html: editor.edited || template == nil ? editor.html() : template?.html ?? "")
            var result = t
            if hasFiles, files.map(\.id) != t.attachments.map(\.id) {
                result = try await model.store.api.setTemplateFiles(t.id, uploadIds: files.map(\.id))
            }
            saved(result)
            await model.store.pull()
            dismiss()
        } catch {
            model.report(String(localized: "That couldn’t be saved: \(error.localizedDescription)"))
        }
    }
}
