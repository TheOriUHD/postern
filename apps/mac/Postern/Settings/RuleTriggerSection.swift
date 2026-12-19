import PosternKit
import SwiftUI

/// The rule editor's "When" section: when mail arrives, every so often (in which folders), only
/// when I run it (a Quick Step: toolbar, icon, ⌃⌘ shortcut), or after I send mail.
struct RuleTriggerSection: View {
    @Binding var d: RuleDraft
    var errors: RuleDraft.FieldErrors
    /// Folders a periodic rule can look in, with their labels.
    var folders: [(Folder, String)]
    var onEdit: () -> Void

    var body: some View {
        Section {
            Picker("Runs", selection: Binding(get: { d.trigger }, set: { t in onEdit(); d.setTrigger(t) })) {
                ForEach(RuleTrigger.allCases, id: \.self) { Text(RuleWords.triggerChoice($0)).tag($0) }
            }
            .pickerStyle(.radioGroup)
            switch d.trigger {
            case .newMail:
                Text("Each new message is checked as it arrives.").font(.callout).foregroundStyle(.secondary)
            case .periodic:
                periodic
            case .manual:
                manual
            case .send:
                Text("Runs on your own mail after you send it (its copy in Sent). Rules that send, redirect or delete for good don't run here.")
                    .font(.callout).foregroundStyle(.secondary)
            }
            SettingsFieldError(message: errors["trigger"] ?? errors["intervalMinutes"] ?? errors["folderIds"] ?? errors["quickStep"])
        } header: {
            Text("When")
        }
    }

    @ViewBuilder private var periodic: some View {
        Picker("Every", selection: Binding(get: { d.intervalMinutes }, set: { v in onEdit(); d.intervalMinutes = v })) {
            ForEach(RuleDraft.intervals, id: \.self) { Text(RuleWords.interval($0)).tag($0) }
            if !RuleDraft.intervals.contains(d.intervalMinutes) { Text(RuleWords.interval(d.intervalMinutes)).tag(d.intervalMinutes) }
        }
        LabeledContent("In folders") {
            Menu {
                Button { onEdit(); d.folderIds = [] } label: {
                    if d.folderIds.isEmpty { Label("Inbox", systemImage: "checkmark") } else { Text("Inbox") }
                }
                Divider()
                ForEach(folders, id: \.0.id) { f, label in
                    Button {
                        onEdit()
                        if d.folderIds.contains(f.id) { d.folderIds.removeAll { $0 == f.id } } else { d.folderIds.append(f.id) }
                    } label: {
                        if d.folderIds.contains(f.id) { Label(label, systemImage: "checkmark") } else { Text(label) }
                    }
                }
            } label: {
                Text(folderSummary)
            }
            .fixedSize()
        }
        Text("Looks at the mail already in these folders each time, like applying the rule by hand. Steps that send mail, call a web address or delete for good don't run.")
            .font(.callout).foregroundStyle(.secondary)
    }

    private var folderSummary: String {
        if d.folderIds.isEmpty { return String(localized: "Inbox") }
        let names = d.folderIds.compactMap { id in folders.first { $0.0.id == id }?.0.name }
        return names.isEmpty ? String(localized: "\(d.folderIds.count) folders") : ListFormatter.localizedString(byJoining: names)
    }

    @ViewBuilder private var manual: some View {
        Toggle("Show as a Quick Step", isOn: Binding(get: { d.quickStep != nil }, set: { on in
            onEdit()
            d.quickStep = on ? QuickStepOptions(toolbar: true, shortcut: nil, icon: .bolt) : nil
        }))
        if let q = d.quickStep {
            Toggle("Show in the toolbar", isOn: Binding(get: { q.toolbar }, set: { v in onEdit(); d.quickStep?.toolbar = v }))
            Picker("Icon", selection: Binding(get: { q.icon ?? .bolt }, set: { v in onEdit(); d.quickStep?.icon = v })) {
                ForEach(QuickStepIcon.allCases, id: \.self) { i in
                    Label(i.rawValue, systemImage: i.symbol).labelStyle(.iconOnly).tag(i)
                }
            }
            Picker("Shortcut", selection: Binding(get: { q.shortcut ?? 0 }, set: { v in onEdit(); d.quickStep?.shortcut = v == 0 ? nil : v })) {
                Text("None").tag(0)
                ForEach(1...9, id: \.self) { n in Text("⌃⌘\(n)").tag(n) }
            }
        }
        Text("Runs only when you start it: on the conversations you picked, from the toolbar, the Message menu or its shortcut, or on a whole folder with Run on Folder.")
            .font(.callout).foregroundStyle(.secondary)
    }
}
