import PosternKit
import SwiftUI

// Out-of-office on iPhone and iPad: Settings → Out of Office lists the mailboxes, each with its
// automatic reply; the mail list shows a slim banner while one is on.

struct OutOfOfficeList: View {
    let model: SettingsModel

    var body: some View {
        List {
            Section {
                ForEach(model.mailboxes) { m in
                    NavigationLink(m.email) { OutOfOfficeScreen(store: model.store, mailbox: m) }
                }
            } footer: {
                Text("An automatic reply while you're away. It runs at your mail provider where it can, so it answers even when Postern is closed.")
            }
        }
        .navigationTitle("Out of Office")
    }
}

struct OutOfOfficeScreen: View {
    let store: MailStore
    let mailbox: AccountsMailbox

    @State private var state: OutOfOffice?
    @State private var input = OutOfOfficeInput(enabled: false)
    @State private var useStart = false
    @State private var useEnd = false
    @State private var busy = false
    @State private var problem: String?
    @Environment(\.openURL) private var openURL
    @Environment(Toasts.self) private var toasts
    @Environment(\.dismiss) private var dismiss
    @Environment(\.closeSheet) private var closeSheet
    @State private var confirmDiscard = false

    private var dirty: Bool {
        guard let o = state else { return false }
        return input != o.input || useStart != (o.start != nil) || useEnd != (o.end != nil)
    }

    var body: some View {
        Form {
            if let o = state {
                if o.needsPermission {
                    Section {
                        Text("Postern needs your permission to change this mailbox's settings at \(mailbox.providerLabel).")
                        Button("Allow Postern to Change Mailbox Settings") { grant() }
                    }
                }
                if let e = o.error { Section { Label(e, systemImage: "info.circle").foregroundStyle(.secondary) } }
                Section {
                    Toggle("Automatic reply", isOn: $input.enabled)
                    Toggle("Start at", isOn: $useStart)
                    if useStart { DatePicker("Start", selection: Binding(get: { input.start ?? .now }, set: { input.start = $0 })) }
                    Toggle("End at", isOn: $useEnd)
                    if useEnd { DatePicker("End", selection: Binding(get: { input.end ?? .now.addingTimeInterval(7 * 86_400) }, set: { input.end = $0 })) }
                } footer: {
                    if o.active { Text("Answering now.") }
                }
                Section("Message") {
                    if o.hasSubject { TextField("Subject", text: $input.subject, prompt: Text("Out of office")) }
                    TextField("Message", text: $input.message, axis: .vertical).lineLimit(4...12)
                }
                if o.hasExternalMessage {
                    Section("Message for people outside my organisation") {
                        TextField("Message", text: Binding(get: { input.externalMessage ?? "" }, set: { input.externalMessage = $0 }), axis: .vertical).lineLimit(3...10)
                    }
                }
                if let label = o.contactsOnlyLabel {
                    Section { Toggle(label, isOn: Binding(get: { input.contactsOnly ?? false }, set: { input.contactsOnly = $0 })) }
                }
                Section {
                    if let problem { Text(problem).foregroundStyle(.red) }
                } footer: {
                    Text(o.runsAt)
                }
            } else if let problem {
                Section { Text(problem).foregroundStyle(.secondary) }
            } else {
                ProgressView()
            }
        }
        .navigationTitle(mailbox.email)
        .navigationBarTitleDisplayMode(.inline)
        .navigationBarBackButtonHidden(dirty)
        .asksBeforeDiscarding(dirty) { closeSheet?() }
        .toolbar {
            if dirty {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { confirmDiscard = true }
                        .confirmationDialog("Discard your changes?", isPresented: $confirmDiscard, titleVisibility: .visible) {
                            Button("Discard Changes", role: .destructive) { dismiss() }
                            Button("Keep Editing", role: .cancel) {}
                        }
                }
            }
            ToolbarItem(placement: .confirmationAction) {
                if busy { ProgressView() } else { Button("Save") { save() }.disabled(state == nil) }
            }
        }
        .task { await load() }
    }

    private func apply(_ o: OutOfOffice) {
        state = o
        input = o.input
        useStart = o.start != nil
        useEnd = o.end != nil
    }

    private func load() async {
        do { apply(try await store.api.outOfOffice(mailboxId: mailbox.id)) } catch { problem = error.localizedDescription }
    }

    private func save() {
        var body = input
        if !useStart { body.start = nil } else if body.start == nil { body.start = .now }
        if !useEnd { body.end = nil } else if body.end == nil { body.end = .now.addingTimeInterval(7 * 86_400) }
        if let p = body.problem { problem = p; return }
        busy = true
        problem = nil
        Task {
            defer { busy = false }
            do {
                let o = try await store.api.updateOutOfOffice(mailboxId: mailbox.id, body)
                apply(o)
                if !o.needsPermission { toasts.show(String(localized: "Saved")) }
                await OutOfOfficeStatus.shared.load(store, force: true)
            } catch {
                problem = String(localized: "The automatic reply wasn't saved: \(error.localizedDescription)")
            }
        }
    }

    private func grant() {
        Task {
            do { try await MailboxGrant.open(store.api, mailboxId: mailbox.id, provider: mailbox.provider, email: mailbox.email, grants: ["mailSettings"], openURL: openURL) } catch {
                toasts.show(error.localizedDescription)
            }
        }
    }
}

/// Which mailboxes answer automatically right now.
@MainActor
@Observable
final class OutOfOfficeStatus {
    static let shared = OutOfOfficeStatus()

    struct Active: Identifiable, Equatable {
        let id: ID
        let email: String
        let until: Date?
        let state: OutOfOffice
    }

    private(set) var active: [Active] = []
    @ObservationIgnored private var loadedAt: Date?

    func load(_ store: MailStore, force: Bool = false) async {
        if !force, let loadedAt, Date().timeIntervalSince(loadedAt) < 300 { return }
        loadedAt = Date()
        var out: [Active] = []
        for m in store.mailboxes {
            guard let o = try? await store.api.outOfOffice(mailboxId: m.id), o.active else { continue }
            out.append(Active(id: m.id, email: m.email, until: o.end, state: o))
        }
        active = out
    }

    func turnOff(_ a: Active, store: MailStore, toasts: Toasts) async {
        var input = a.state.input
        input.enabled = false
        do {
            _ = try await store.api.updateOutOfOffice(mailboxId: a.id, input)
            active.removeAll { $0.id == a.id }
            toasts.show(String(localized: "Out of office is off for \(a.email)"))
        } catch {
            toasts.show(String(localized: "Out of office wasn't turned off: \(error.localizedDescription)"))
        }
    }
}

/// "Out of office is on for <mailbox> until <date>" with Turn Off, over the mail list.
struct OutOfOfficeBanner: View {
    let store: MailStore
    @Environment(Toasts.self) private var toasts
    private var status: OutOfOfficeStatus { .shared }

    var body: some View {
        VStack(spacing: 0) {
            ForEach(status.active) { a in
                HStack(spacing: 8) {
                    Image(systemName: "airplane").foregroundStyle(.teal)
                    Text(a.until.map { String(localized: "Out of office is on for \(a.email) until \(MailDate.long($0))") } ?? String(localized: "Out of office is on for \(a.email)"))
                        .font(.footnote).lineLimit(2)
                    Spacer(minLength: 4)
                    Button("Turn Off") { Task { await status.turnOff(a, store: store, toasts: toasts) } }
                        .font(.footnote.weight(.semibold))
                        .buttonStyle(.borderless)
                }
                .padding(.horizontal, 16)
                .padding(.vertical, 8)
                .background(Color.teal.opacity(0.12))
            }
        }
        .task(id: store.mailboxes.map(\.id)) { await status.load(store) }
    }
}
