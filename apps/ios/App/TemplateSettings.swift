import PosternKit
import SwiftUI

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
                                        .foregroundStyle(.secondary)
                                }
                            }
                            Text(ComposeModel.plainText(t.html))
                                .font(.footnote)
                                .foregroundStyle(.secondary)
                                .lineLimit(2)
                        }
                    }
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
    @State private var body_ = TemplateBody()
    @State private var saving = false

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
                Section("Text") {
                    TemplateBodyField(body: body_)
                        .frame(minHeight: 180)
                }
            }
            .navigationTitle(template == nil ? "New Template" : "Edit Template")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel", systemImage: "xmark") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("Save", systemImage: "checkmark") { Task { await save() } }
                        .disabled(!canSave)
                }
            }
            .disabled(saving)
        }
        .interactiveDismissDisabled(changed)
        .onAppear {
            guard let template else { return }
            name = template.name
            shortcut = template.shortcut ?? ""
            subject = template.subject ?? ""
            body_.load(html: template.html)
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
        !name.trimmingCharacters(in: .whitespaces).isEmpty && shortcutProblem == nil && !body_.isEmpty && !saving
    }

    private var changed: Bool {
        name != (template?.name ?? "") || shortcut != (template?.shortcut ?? "") || subject != (template?.subject ?? "") || body_.edited
    }

    private func save() async {
        saving = true
        defer { saving = false }
        do {
            let s = trimmedShortcut
            let subj = subject.trimmingCharacters(in: .whitespaces)
            let t = try await model.store.api.saveTemplate(id: template?.id, name: name.trimmingCharacters(in: .whitespaces),
                                                           shortcut: s.isEmpty ? nil : s, subject: subj.isEmpty ? nil : subj, html: body_.html())
            saved(t)
            await model.store.pull()
            dismiss()
        } catch {
            model.report(String(localized: "That couldn’t be saved: \(error.localizedDescription)"))
        }
    }
}

/// A template's text being edited.
@MainActor
@Observable
final class TemplateBody {
    var text = ""
    private var loadedHTML = ""
    private var loadedText = ""

    func load(html: String) {
        loadedHTML = html
        loadedText = ComposeModel.plainText(html)
        text = loadedText
    }

    var isEmpty: Bool { text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }
    var edited: Bool { text != loadedText }

    func html() -> String {
        if !loadedHTML.isEmpty && text == loadedText { return loadedHTML }
        return MailtoLink.textToHTML(text)
    }
}

private struct TemplateBodyField: View {
    @Bindable var body_: TemplateBody
    init(body: TemplateBody) { body_ = body }

    var body: some View {
        TextEditor(text: $body_.text)
    }
}
