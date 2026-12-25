import AppKit
import PosternKit
import SwiftUI

/// The connected mail accounts (web MailboxSettings): colour, sender name, notifications,
/// pause, download again, update the sign-in, remove; add a new one.
struct MailboxesPane: View {
    @Environment(SettingsStore.self) private var store
    @State private var adding = false
    @State private var reconnecting: AccountsMailbox?
    @State private var resyncing: AccountsMailbox?
    @State private var removing: AccountsMailbox?
    @State private var action = SettingsAction()
    @State private var notice: String?

    private func takeReconnectRequest() {
        guard let id = SettingsPane.reconnectRequested, let mb = store.mailboxes.first(where: { $0.id == id }) else { return }
        SettingsPane.reconnectRequested = nil
        reconnecting = mb
    }

    var body: some View {
        Form {
            Section {
                SettingsExplainer("The mail accounts you've connected. Your mail stays with Gmail, Outlook and the rest; your Hub keeps the sign-ins and settings for all your devices.")
                if let notice { Label(notice, systemImage: "checkmark.circle.fill").foregroundStyle(.green).font(.callout) }
                SettingsFieldError(message: action.error)
            }
            if store.mailboxes.isEmpty {
                Section {
                    Text("No mailboxes yet. Add Gmail, Outlook, iCloud, Fastmail or any other mail account.").foregroundStyle(.secondary)
                }
            }
            ForEach(store.mailboxes) { mb in
                mailboxSection(mb)
            }
        }
        .formStyle(.grouped)
        .settingsPaneBar {
            Button { adding = true } label: { Label("Add Mailbox…", systemImage: "plus") }
                .help("Add a mailbox")
        }
        // "Sign In Again" in the sidebar's warning lands here.
        .onAppear { takeReconnectRequest() }
        .onChange(of: store.mailboxes.map(\.id)) { takeReconnectRequest() }
        .onReceive(NotificationCenter.default.publisher(for: SettingsPane.openRequest)) { _ in takeReconnectRequest() }
        .task {
            // Status and download progress change while the pane is open.
            while !Task.isCancelled {
                await store.reloadMailboxes()
                try? await Task.sleep(for: .seconds(5))
            }
        }
        .sheet(isPresented: $adding, onDismiss: { Task { await store.reloadMailboxes() } }) { AddMailboxSheet() }
        .sheet(item: $reconnecting, onDismiss: { Task { await store.reloadMailboxes() } }) { mb in ReconnectSheet(mailbox: mb) }
        .confirmationDialog("Download \(resyncing?.email ?? "") again?", isPresented: Binding(get: { resyncing != nil }, set: { if !$0 { resyncing = nil } }), presenting: resyncing) { mb in
            Button("Download Again") {
                action.run {
                    try await store.api.resyncMailbox(mb.id)
                    notice = String(localized: "Downloading \(mb.email) again.")
                    await store.reloadMailboxes()
                }
            }
        } message: { mb in
            Text("All mail of this mailbox is fetched again from \(mb.providerLabel). Nothing is deleted, but it can take a while and uses data.")
        }
        .confirmationDialog("Remove \(removing?.email ?? "")?", isPresented: Binding(get: { removing != nil }, set: { if !$0 { removing = nil } }), presenting: removing) { mb in
            Button("Remove Mailbox", role: .destructive) {
                action.run(fallback: String(localized: "The mailbox wasn't removed. Try again.")) {
                    try await store.api.removeMailbox(mb.id)
                    store.forgetMailbox(mb.id)
                    notice = String(localized: "\(mb.email) was removed.")
                }
            }
        } message: { mb in
            Text("Its mail disappears from Postern on all your devices. Nothing is deleted at \(mb.providerLabel).")
        }
    }

    @ViewBuilder private func mailboxSection(_ mb: AccountsMailbox) -> some View {
        let st = mb.statusText
        Section {
            HStack(alignment: .top, spacing: 12) {
                Image(systemName: providerSymbol(mb))
                    .font(.system(size: 15, weight: .semibold))
                    .foregroundStyle(.white)
                    .frame(width: 32, height: 32)
                    .background((Color(hex: mb.color) ?? .brand).gradient, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
                VStack(alignment: .leading, spacing: 3) {
                    Text(mb.email).font(.headline)
                    if let via = mb.sharedVia {
                        Text("Shared · via \(store.mailboxes.first { $0.id == via }?.email ?? via)")
                            .font(.callout)
                            .foregroundStyle(.secondary)
                    }
                    HStack(spacing: 4) {
                        Circle().fill(toneColor(st.tone)).frame(width: 7, height: 7)
                        Text(statusLine(mb, st)).foregroundStyle(.secondary)
                    }
                    .font(.callout)
                    if mb.status == .backfilling || (!mb.backfillDone && mb.status == .live) {
                        ProgressView(value: min(max(mb.backfillProgress, 0), 1))
                            .progressViewStyle(.linear)
                            .frame(maxWidth: 260)
                    }
                    if let d = st.details, !d.isEmpty {
                        DisclosureGroup("Technical details") {
                            Text(d).font(.caption.monospaced()).foregroundStyle(.secondary).textSelection(.enabled)
                        }
                        .font(.caption)
                    }
                }
                Spacer()
                if mb.status == .authError, mb.sharedVia == nil {
                    Button("Reconnect…") { reconnecting = mb }.buttonStyle(.borderedProminent)
                }
            }
            .padding(.vertical, 2)

            LabeledContent("Color") {
                SettingsSwatches(selection: Binding(get: { mb.color }, set: { c in update(mb) { try await store.api.updateMailbox(mb.id, color: c) } }), size: 16)
            }
            SettingsSavedField(title: "Sender name", value: mb.displayName, prompt: String(localized: "Your name")) { v in
                store.noteMailbox(try await store.api.updateMailbox(mb.id, displayName: v))
            }
            Picker("Notifications", selection: Binding(get: { mb.notify }, set: { n in update(mb) { try await store.api.updateMailbox(mb.id, notify: n) } })) {
                Text("Use my default").tag(AccountsMailbox.Notify.default)
                Text("All new mail").tag(AccountsMailbox.Notify.all)
                Text("People only").tag(AccountsMailbox.Notify.people)
                Text("VIPs only").tag(AccountsMailbox.Notify.vip)
                Text("None").tag(AccountsMailbox.Notify.none)
            }
            if mb.notify == .people {
                Text("Not newsletters or automated mail").font(.caption).foregroundStyle(.secondary)
            }
            Picker("Sound", selection: Binding(get: { mb.sound }, set: { v in
                MailSounds.preview(v)
                update(mb) { try await store.api.updateMailbox(mb.id, sound: v) }
            })) {
                ForEach(AccountsMailbox.Sound.allCases, id: \.self) { Text(MailSounds.name($0)).tag($0) }
            }
            .accessibilityIdentifier("mailbox.sound")
            HStack {
                let paused = mb.status == .paused
                Button {
                    update(mb) {
                        let next = try await store.api.updateMailbox(mb.id, paused: !paused)
                        notice = paused ? String(localized: "\(mb.email) is getting mail again.") : String(localized: "\(mb.email) is paused. No new mail is fetched.")
                        return next
                    }
                } label: { Label(paused ? "Resume" : "Pause", systemImage: paused ? "play.fill" : "pause.fill") }
                Button { resyncing = mb } label: { Label("Download Again…", systemImage: "arrow.clockwise") }
                // A shared mailbox signs in with the mailbox it is shared through.
                if mb.sharedVia == nil {
                    Button("Update Sign-in…") { reconnecting = mb }
                }
                Spacer()
                Button("Remove…", role: .destructive) { removing = mb }
            }
            .controlSize(.small)
            if !mb.extras.available.isEmpty, mb.isOAuth, mb.sharedVia == nil {
                MailboxMoreAccess(mailbox: mb)
            }
        } footer: {
            EmptyView()
        }
    }

    private func update(_ mb: AccountsMailbox, _ work: @escaping @MainActor () async throws -> AccountsMailbox) {
        notice = nil
        action.run(fallback: String(localized: "That wasn't saved. Try again.")) {
            store.noteMailbox(try await work())
        }
    }

    private func statusLine(_ mb: AccountsMailbox, _ st: AccountsMailboxStatusText) -> String {
        var s = "\(mb.providerLabel) · \(st.text)"
        if mb.status == .live, let at = mb.lastSyncAt { s += String(localized: " · checked \(SettingsDate.relative(at))") }
        return s
    }

    private func toneColor(_ t: AccountsMailboxStatusText.Tone) -> Color {
        switch t {
        case .ok: .green
        case .warn: .orange
        case .error: .red
        case .muted: .secondary
        }
    }

    private func providerSymbol(_ mb: AccountsMailbox) -> String {
        switch mb.provider {
        case "gmail": "g.circle.fill"
        case "microsoft": "m.circle.fill"
        case "jmap": "bolt.horizontal.fill"
        default: "envelope.fill"
        }
    }
}

/// Signs a mailbox in again: the provider's page for Google and Microsoft, a new password or
/// token otherwise (web ReconnectDialog).
struct ReconnectSheet: View {
    var mailbox: AccountsMailbox
    @Environment(SettingsStore.self) private var store
    @Environment(\.dismiss) private var dismiss
    @State private var secret = ""
    @State private var action = SettingsAction()
    @State private var openedBrowser = false
    @State private var microsoftCode = false

    private var oauth: Bool { mailbox.isOAuth }

    var body: some View {
        if microsoftCode {
            AddMailboxSheet(startEmail: mailbox.email, startProvider: .microsoft, reconnectId: mailbox.id)
        } else {
            VStack(alignment: .leading, spacing: 14) {
                Text("Reconnect \(mailbox.email)").font(.headline)
                Text(openedBrowser
                     ? "Finish signing in to \(mailbox.providerLabel) in your browser. The mailbox status here follows by itself."
                     : oauth ? "Sign in to \(mailbox.providerLabel) again so mail keeps arriving."
                     : mailbox.provider == "jmap" ? "Enter a new API token." : "Enter the password, or a new app password.")
                    .foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
                if !oauth {
                    SecureField(mailbox.provider == "jmap" ? "API token" : "Password", text: $secret).onSubmit(submit)
                }
                SettingsFieldError(message: action.error)
                HStack {
                    Spacer()
                    Button(openedBrowser ? "Done" : "Cancel", role: .cancel) { dismiss() }.keyboardShortcut(.cancelAction)
                    if !openedBrowser {
                        Button(oauth ? "Continue to \(mailbox.providerLabel)" : "Reconnect", action: submit)
                            .keyboardShortcut(.defaultAction)
                            .disabled(action.busy || (!oauth && secret.isEmpty))
                    }
                }
            }
            .padding(20)
            .frame(width: 420)
        }
    }

    private func submit() {
        guard !action.busy, oauth || !secret.isEmpty else { return }
        action.run(fallback: String(localized: "\(mailbox.email) is not reconnected.")) {
            if oauth {
                do {
                    let r = try await store.api.mailboxOAuthStart(provider: mailbox.provider == "microsoft" ? "microsoft" : "gmail",
                                                                  loginHint: mailbox.email, mailboxId: mailbox.id)
                    if let url = URL(string: r.authUrl) { NSWorkspace.shared.open(url) }
                    openedBrowser = true
                } catch where mailbox.provider == "microsoft" && SettingsErrorText.code(error) == "not_configured" {
                    // Microsoft signs in with a code when the Hub has no browser sign-in for it.
                    microsoftCode = true
                }
                return
            }
            let next = try await store.api.updateMailboxCredentials(mailbox.id, password: mailbox.provider == "jmap" ? nil : secret,
                                                                    token: mailbox.provider == "jmap" ? secret : nil)
            store.noteMailbox(next)
            dismiss()
        }
    }
}
