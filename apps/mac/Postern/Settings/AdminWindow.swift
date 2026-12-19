import PosternKit
import SwiftUI

/// The Hub Administration entry in Settings: the Hub's health at a glance and the button to
/// the full administration window.
struct HubSummaryPane: View {
    @Environment(SettingsStore.self) private var store
    @Environment(\.openWindow) private var openWindow
    @State private var status: SettingsLoad<AdminStatus> = .loading
    @State private var update: HubUpdateStatus?

    var body: some View {
        Form {
            Section {
                HStack(spacing: 14) {
                    Image(systemName: "server.rack")
                        .font(.system(size: 26))
                        .foregroundStyle(.white)
                        .frame(width: 52, height: 52)
                        .background(Color.brand.gradient, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
                    VStack(alignment: .leading, spacing: 2) {
                        Text(store.hub?.name ?? String(localized: "Your Hub")).font(.title3.weight(.semibold))
                        Text("Settings for everyone on your Hub. Only admins see this.").foregroundStyle(.secondary)
                    }
                    Spacer()
                    Button("Open Hub Administration…") { openWindow(id: SettingsWindowID.admin) }
                        .buttonStyle(.borderedProminent)
                }
                .padding(.vertical, 4)
            }
            switch status {
            case .loading: Section { SettingsPaneLoading() }
            case .failed(let m): Section { SettingsFieldError(message: m) }
            case .loaded(let st): AdminStatusSections(status: st, update: update)
            }
        }
        .formStyle(.grouped)
        .task {
            do { status = .loaded(try await store.api.adminStatus()) } catch { status = .failed(SettingsErrorText.describe(error)) }
            update = try? await store.api.adminUpdates()
        }
    }
}

/// Status warnings and figures, shared by the summary and the admin window.
struct AdminStatusSections: View {
    var status: AdminStatus
    /// The Hub's update status, when it could be read.
    var update: HubUpdateStatus?

    var body: some View {
        if !status.warnings.isEmpty {
            Section {
                ForEach(status.warnings, id: \.self) { w in
                    Label(w, systemImage: "exclamationmark.triangle.fill").foregroundStyle(.orange)
                }
            }
        }
        Section("Status") {
            LabeledContent("Version") {
                VStack(alignment: .trailing, spacing: 2) {
                    Text(status.version).font(.body.monospaced())
                    if let u = update, u.available, let latest = u.latest?.version {
                        Text("Version \(latest) is available. See Updates in Hub Administration.").font(.callout).foregroundStyle(.orange)
                    }
                }
            }
            LabeledContent("Running for", value: status.uptimeText)
            LabeledContent("People", value: "\(status.users)")
            LabeledContent("Database", value: SettingsBytes.of(status.dbSizeBytes))
            LabeledContent("Mail storage", value: SettingsBytes.of(status.blobSizeBytes))
            LabeledContent("Free disk space", value: SettingsBytes.of(status.freeDiskBytes))
            LabeledContent("Web address") { Text(status.publicUrl ?? String(localized: "Not set")).font(.body.monospaced()).textSelection(.enabled) }
            LabeledContent("Secure connection (https)", value: status.tls ? String(localized: "Yes") : String(localized: "No"))
            LabeledContent("Phone notifications", value: status.relay.configured ? (status.relay.ok ? String(localized: "Working") : String(localized: "Can't be reached")) : String(localized: "Not set up"))
            LabeledContent("Last backup", value: status.lastBackupAt.map { SettingsDate.short($0) } ?? String(localized: "Never"))
        }
    }
}

// MARK: - The administration window

enum AdminPane: String, CaseIterable, Identifiable {
    case status, updates, hub, people, invites, signIn, mailboxes
    var id: String { rawValue }
    var title: String {
        switch self {
        case .status: String(localized: "Status")
        case .updates: String(localized: "Updates")
        case .hub: String(localized: "Your Hub")
        case .people: String(localized: "People")
        case .invites: String(localized: "Invites")
        case .signIn: String(localized: "Google & Microsoft")
        case .mailboxes: String(localized: "Mailboxes")
        }
    }
    var symbol: String {
        switch self {
        case .status: "gauge.with.dots.needle.67percent"
        case .updates: "arrow.down.circle"
        case .hub: "server.rack"
        case .people: "person.2.fill"
        case .invites: "envelope.badge.person.crop"
        case .signIn: "key.fill"
        case .mailboxes: "tray.2.fill"
        }
    }
}

/// Hub administration in its own window (web Admin page): status, name and registration,
/// people, invites, Google and Microsoft sign-in, and every mailbox's health.
struct AdminWindow: View {
    var body: some View {
        WithSettingsStore { store in
            if store.loaded && !store.isAdmin {
                ContentUnavailableView("Only admins of your Hub can see this", systemImage: "lock")
                    .frame(minWidth: 480, minHeight: 320)
            } else {
                AdminContent()
            }
        }
    }
}

private struct AdminContent: View {
    @Environment(SettingsStore.self) private var store
    @State private var pane: AdminPane? = .status

    var body: some View {
        NavigationSplitView {
            List(AdminPane.allCases, selection: $pane) { p in
                Label(p.title, systemImage: p.symbol).tag(p)
            }
            .navigationSplitViewColumnWidth(min: 180, ideal: 200)
        } detail: {
            Group {
                switch pane ?? .status {
                case .status: AdminStatusPane()
                case .updates: AdminUpdatesPane()
                case .hub: AdminHubPane()
                case .people: AdminPeoplePane()
                case .invites: AdminInvitesPane()
                case .signIn: AdminProvidersPane()
                case .mailboxes: AdminHealthPane()
                }
            }
            .navigationTitle((pane ?? .status).title)
            .navigationSubtitle(store.hub?.name ?? "")
        }
        .frame(minWidth: 820, minHeight: 560)
    }
}

private struct AdminStatusPane: View {
    @Environment(SettingsStore.self) private var store
    @State private var status: SettingsLoad<AdminStatus> = .loading
    @State private var update: HubUpdateStatus?

    var body: some View {
        Group {
            switch status {
            case .loading: SettingsPaneLoading()
            case .failed(let m): SettingsLoadFailed(message: m) { await load() }
            case .loaded(let st): Form { AdminStatusSections(status: st, update: update) }.formStyle(.grouped)
            }
        }
        .task { await load() }
        .toolbar { ToolbarItem { Button { Task { await load() } } label: { Label("Refresh", systemImage: "arrow.clockwise") } } }
    }

    private func load() async {
        do { status = .loaded(try await store.api.adminStatus()) } catch { status = .failed(SettingsErrorText.describe(error)) }
        update = try? await store.api.adminUpdates()
    }
}

private struct AdminHubPane: View {
    @Environment(SettingsStore.self) private var store
    @State private var name = ""
    @State private var action = SettingsAction()
    @State private var saved = false

    var body: some View {
        Form {
            Section {
                LabeledContent {
                    HStack {
                        TextField("Name", text: $name).labelsHidden().onSubmit(saveName)
                        Button("Save", action: saveName)
                            .disabled(name.trimmingCharacters(in: .whitespaces).isEmpty || name.trimmingCharacters(in: .whitespaces) == store.hub?.name || action.busy)
                    }
                } label: {
                    Text("Name")
                    Text("Shown on the sign-in page and in notifications.")
                }
                Picker(selection: Binding(get: { store.hub?.auth.registration ?? "invite" }, set: { v in
                    action.run(fallback: String(localized: "That wasn't saved. Try again.")) { store.noteHub(try await store.api.adminUpdateHub(registration: v)); saved = true }
                })) {
                    Text("By invite").tag("invite")
                    Text("Closed").tag("closed")
                } label: {
                    Text("New accounts")
                    Text("By invite: admins add people with a link. Closed: nobody can join.")
                }
                .pickerStyle(.segmented)
                if let e = action.error { SettingsFieldError(message: e) } else if saved { Label("Saved", systemImage: "checkmark.circle.fill").foregroundStyle(.green).font(.callout) }
            }
        }
        .formStyle(.grouped)
        .onAppear { name = store.hub?.name ?? "" }
    }

    private func saveName() {
        let n = name.trimmingCharacters(in: .whitespaces)
        guard !n.isEmpty, n != store.hub?.name else { return }
        saved = false
        action.run(fallback: String(localized: "That wasn't saved. Try again.")) { store.noteHub(try await store.api.adminUpdateHub(name: n)); saved = true }
    }
}

private struct AdminPeoplePane: View {
    @Environment(SettingsStore.self) private var store
    @State private var users: SettingsLoad<[AdminUser]> = .loading
    @State private var action = SettingsAction()
    @State private var resetting: AdminUser?
    @State private var disabling: AdminUser?
    @State private var deleting: AdminUser?
    @State private var temp: (user: AdminUser, password: String)?
    @State private var inviting = false
    @State private var note: String?

    var body: some View {
        Form {
            Section {
                switch users {
                case .loading: SettingsPaneLoading()
                case .failed(let m): SettingsLoadFailed(message: m) { await load() }
                case .loaded(let list):
                    ForEach(list) { u in row(u) }
                }
                if let e = action.error { SettingsFieldError(message: e) } else if let note { Text(note).font(.callout).foregroundStyle(.secondary) }
            }
        }
        .formStyle(.grouped)
        .toolbar { ToolbarItem { Button { inviting = true } label: { Label("Invite Someone", systemImage: "person.badge.plus") }.help("Invite someone") } }
        .task { await load() }
        .sheet(isPresented: $inviting) { SettingsInviteSheet() }
        .sheet(isPresented: Binding(get: { temp != nil }, set: { if !$0 { temp = nil } })) {
            if let temp {
                VStack(alignment: .leading, spacing: 12) {
                    Text("Temporary password for \(temp.user.name)").font(.headline)
                    Text("Pass it on privately. It isn't shown again, and they should change it after signing in.").foregroundStyle(.secondary)
                    Text(temp.password).font(.system(.title3, design: .monospaced)).textSelection(.enabled)
                        .padding(10).frame(maxWidth: .infinity, alignment: .leading)
                        .background(.quaternary.opacity(0.4), in: RoundedRectangle(cornerRadius: 8))
                    HStack {
                        SettingsCopyButton(text: temp.password)
                        Spacer()
                        Button("Done") { self.temp = nil }.keyboardShortcut(.defaultAction)
                    }
                }
                .padding(20).frame(width: 420)
            }
        }
        .confirmationDialog(resetting?.zeroAccess == true ? "Start over for \(resetting?.name ?? "")?" : "Reset the password of \(resetting?.name ?? "")?", isPresented: Binding(get: { resetting != nil }, set: { if !$0 { resetting = nil } }), presenting: resetting) { u in
            if u.zeroAccess {
                Button("Start Over", role: .destructive) {
                    action.run { temp = (u, try await store.api.adminResetPassword(u.id, startOver: true).temporaryPassword) }
                }
            } else {
                Button("Reset Password") {
                    action.run { temp = (u, try await store.api.adminResetPassword(u.id).temporaryPassword) }
                }
            }
        } message: { u in
            if u.zeroAccess {
                Text("\(u.name) has an encryption password, which you can't reset. They can set a new one with their recovery key on the sign-in page. Only if they lost that too: starting over turns the encryption password off, and their mailbox sign-ins and the mail saved on this Hub can't be read any more. Their mail stays with their mail providers; they sign in to their mailboxes again.")
            } else {
                Text("Their current password stops working right away. You get a temporary password to pass on to them.")
            }
        }
        .confirmationDialog("Disable \(disabling?.name ?? "")?", isPresented: Binding(get: { disabling != nil }, set: { if !$0 { disabling = nil } }), presenting: disabling) { u in
            Button("Disable", role: .destructive) {
                action.run { _ = try await store.api.adminUpdateUser(u.id, disabled: true); note = String(localized: "\(u.name) is disabled"); await load() }
            }
        } message: { _ in Text("They are signed out everywhere and can't sign in until you enable them again. Their mailboxes and settings are kept.") }
        .confirmationDialog("Delete \(deleting?.name ?? "")'s account?", isPresented: Binding(get: { deleting != nil }, set: { if !$0 { deleting = nil } }), presenting: deleting) { u in
            Button("Delete Account", role: .destructive) {
                action.run { try await store.api.adminDeleteUser(u.id); note = String(localized: "\(u.name)'s account was deleted."); await load() }
            }
        } message: { _ in Text("Their account, mailboxes, rules and settings are removed from this Hub. This can't be undone. Mail on their mail servers isn't touched.") }
    }

    private func row(_ u: AdminUser) -> some View {
        HStack(spacing: 10) {
            Image(systemName: "person.crop.circle.fill").font(.title2).foregroundStyle(u.disabled ? Color.secondary : Color.brand)
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 6) {
                    Text(u.name.ifEmpty(u.email))
                    if u.isAdmin { SettingsChip(text: String(localized: "Admin"), tint: .brand) }
                    if u.disabled { SettingsChip(text: String(localized: "Disabled"), tint: .red) }
                    if u.id == store.user?.id { SettingsChip(text: String(localized: "You")) }
                }
                Text([u.email, u.mailboxCount == 1 ? String(localized: "1 mailbox") : "\(u.mailboxCount) mailboxes", u.totpEnabled ? "two-step verification on" : nil,
                      u.lastSeenAt.map { String(localized: "last seen \(SettingsDate.relative($0))") }].compactMap { $0 }.joined(separator: " · "))
                    .font(.caption).foregroundStyle(.secondary)
            }
            Spacer()
            if u.id != store.user?.id {
                if u.disabled {
                    Button("Enable") {
                        action.run { _ = try await store.api.adminUpdateUser(u.id, disabled: false); note = String(localized: "\(u.name) can sign in again"); await load() }
                    }
                }
                Menu {
                    Button("Reset Password…") { resetting = u }
                    Button(u.isAdmin ? "Make Member" : "Make Admin") {
                        action.run { _ = try await store.api.adminUpdateUser(u.id, role: u.isAdmin ? "member" : "admin"); await load() }
                    }
                    if !u.disabled { Button("Disable…") { disabling = u } }
                    Divider()
                    Button("Delete Account…", role: .destructive) { deleting = u }
                } label: { Image(systemName: "ellipsis.circle") }
                    .menuStyle(.borderlessButton).menuIndicator(.hidden).fixedSize()
            }
        }
        .padding(.vertical, 2)
    }

    private func load() async {
        do { users = .loaded(try await store.api.adminUsers()) } catch { users = .failed(SettingsErrorText.describe(error)) }
    }
}

private struct SettingsInviteSheet: View {
    @Environment(SettingsStore.self) private var store
    @Environment(\.dismiss) private var dismiss
    @State private var email = ""
    @State private var role = "member"
    @State private var invite: AdminInvite?
    @State private var action = SettingsAction()

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(invite == nil ? "Invite someone" : "Invite ready").font(.headline)
            Text(invite == nil ? "They get their own private account on your Hub." : "Send this link. It works once and expires in 7 days.").foregroundStyle(.secondary)
            if let invite {
                Text(invite.url).font(.system(.body, design: .monospaced)).textSelection(.enabled)
                    .padding(10).frame(maxWidth: .infinity, alignment: .leading)
                    .background(.quaternary.opacity(0.4), in: RoundedRectangle(cornerRadius: 8))
                HStack { SettingsCopyButton(text: invite.url, label: String(localized: "Copy Link")); Spacer(); Button("Done") { dismiss() }.keyboardShortcut(.defaultAction) }
            } else {
                TextField("Their email (optional)", text: $email, prompt: Text("name@example.com"))
                Text("With an address, only that person can use the link.").font(.caption).foregroundStyle(.secondary)
                Picker("Role", selection: $role) {
                    Text("Member").tag("member")
                    Text("Admin").tag("admin")
                }
                .pickerStyle(.segmented)
                SettingsFieldError(message: action.error)
                HStack {
                    Spacer()
                    Button("Cancel", role: .cancel) { dismiss() }.keyboardShortcut(.cancelAction)
                    Button("Create Invite Link") {
                        let e = email.trimmingCharacters(in: .whitespaces)
                        if !e.isEmpty && !SettingsEmail.isValid(e) { action.error = String(localized: "Enter a full email address, or leave it empty."); return }
                        action.run(fallback: String(localized: "The invite wasn't created. Try again.")) { invite = try await store.api.adminCreateInvite(email: e, role: role) }
                    }
                    .keyboardShortcut(.defaultAction)
                    .disabled(action.busy)
                }
            }
        }
        .padding(20)
        .frame(width: 440)
    }
}

private struct AdminInvitesPane: View {
    @Environment(SettingsStore.self) private var store
    @State private var invites: SettingsLoad<[AdminInvite]> = .loading
    @State private var revoking: AdminInvite?
    @State private var inviting = false
    @State private var action = SettingsAction()

    var body: some View {
        Form {
            Section("Open invites") {
                switch invites {
                case .loading: SettingsPaneLoading()
                case .failed(let m): SettingsLoadFailed(message: m) { await load() }
                case .loaded(let all):
                    let open = all.filter { $0.usedAt == nil }
                    if open.isEmpty { Text("No open invites.").foregroundStyle(.secondary) }
                    ForEach(open) { i in
                        HStack {
                            VStack(alignment: .leading, spacing: 2) {
                                Text(i.email ?? String(localized: "Anyone with the link"))
                                Text("\(i.role == "admin" ? String(localized: "Admin") : String(localized: "Member")) · expires \(SettingsDate.relative(i.expiresAt))").font(.caption).foregroundStyle(.secondary)
                            }
                            Spacer()
                            SettingsCopyButton(text: i.url, label: String(localized: "Copy Link"))
                            Button(role: .destructive) { revoking = i } label: { Image(systemName: "trash") }.buttonStyle(.borderless).help("Revoke invite")
                        }
                    }
                }
                SettingsFieldError(message: action.error)
            }
        }
        .formStyle(.grouped)
        .toolbar { ToolbarItem { Button { inviting = true } label: { Label("Invite Someone", systemImage: "person.badge.plus") }.help("Invite someone") } }
        .task { await load() }
        .sheet(isPresented: $inviting, onDismiss: { Task { await load() } }) { SettingsInviteSheet() }
        .confirmationDialog("Revoke this invite?", isPresented: Binding(get: { revoking != nil }, set: { if !$0 { revoking = nil } }), presenting: revoking) { i in
            Button("Revoke Invite", role: .destructive) { action.run { try await store.api.adminDeleteInvite(i.id); await load() } }
        } message: { _ in Text("The link stops working. You can create a new invite at any time.") }
    }

    private func load() async {
        do { invites = .loaded(try await store.api.adminInvites()) } catch { invites = .failed(SettingsErrorText.describe(error)) }
    }
}

private struct AdminProvidersPane: View {
    @Environment(SettingsStore.self) private var store
    @State private var providers: SettingsLoad<AdminProviderApps> = .loading
    @State private var gId = ""
    @State private var gSecret = ""
    @State private var msId = ""
    @State private var msTenant = "common"
    @State private var google = SettingsAction()
    @State private var microsoft = SettingsAction()
    @State private var gSaved = false
    @State private var msSaved = false

    var body: some View {
        Form {
            switch providers {
            case .loading: SettingsPaneLoading()
            case .failed(let m): SettingsLoadFailed(message: m) { await load() }
            case .loaded(let pr):
                Section {
                    SettingsExplainer("Lets people add Gmail and Outlook mailboxes by signing in. Without this they can still use an app password.")
                }
                Section {
                    step(1, String(localized: "In Google Cloud Console, create a project and enable the Gmail API."))
                    step(2, String(localized: "Configure the OAuth consent screen: user type External, then Publish app so its status is “In production”."),
                         hint: String(localized: "Unverified is fine for personal use (up to 100 people). Don't leave it in Testing: Google then ends the sign-in after 7 days and every Gmail mailbox asks to sign in again each week."))
                    step(3, String(localized: "Under Data Access, add the scope https://mail.google.com/."))
                    step(4, String(localized: "Create an OAuth client ID of type “Web application” with exactly this redirect URI:"))
                    HStack {
                        Text(pr.google.redirectUri).font(.system(.callout, design: .monospaced)).textSelection(.enabled)
                        Spacer()
                        SettingsCopyButton(text: pr.google.redirectUri)
                    }
                    step(5, String(localized: "Paste the client ID and secret here."))
                    TextField("Client ID", text: $gId).disabled(pr.google.source == "env")
                    SecureField("Client secret", text: $gSecret, prompt: Text(pr.google.hasSecret ? "••••••••" : "")).disabled(pr.google.source == "env")
                    HStack {
                        if let e = google.error { Text(e).foregroundStyle(.red).font(.callout) } else if gSaved { Label("Google sign-in saved", systemImage: "checkmark.circle.fill").foregroundStyle(.green).font(.callout) }
                        Spacer()
                        Button("Save") {
                            gSaved = false
                            google.run(fallback: String(localized: "Google sign-in wasn't saved. Try again.")) {
                                providers = .loaded(try await store.api.adminSetGoogle(clientId: gId.trimmingCharacters(in: .whitespaces), clientSecret: gSecret))
                                gSecret = ""
                                gSaved = true
                            }
                        }
                        .disabled(gId.trimmingCharacters(in: .whitespaces).isEmpty || pr.google.source == "env" || google.busy)
                    }
                } header: {
                    HStack { Text("Google (Gmail)"); Spacer(); sourceChip(pr.google.source) }
                }
                Section {
                    step(1, String(localized: "In the Azure portal, register an app (“Accounts in any organizational directory and personal Microsoft accounts”)."))
                    step(2, String(localized: "Under Authentication, enable “Allow public client flows”. People sign in with a code on Microsoft's page, so no redirect URI is needed."))
                    step(3, String(localized: "Add delegated permissions: IMAP.AccessAsUser.All, SMTP.Send, offline_access (or Mail.ReadWrite + Mail.Send for Graph)."))
                    TextField("Application (client) ID", text: $msId).disabled(pr.microsoft.source == "env")
                    TextField("Tenant", text: $msTenant, prompt: Text("common")).disabled(pr.microsoft.source == "env")
                    HStack {
                        if let e = microsoft.error { Text(e).foregroundStyle(.red).font(.callout) } else if msSaved { Label("Microsoft sign-in saved", systemImage: "checkmark.circle.fill").foregroundStyle(.green).font(.callout) }
                        Spacer()
                        Button("Save") {
                            msSaved = false
                            microsoft.run(fallback: String(localized: "Microsoft sign-in wasn't saved. Try again.")) {
                                providers = .loaded(try await store.api.adminSetMicrosoft(clientId: msId.trimmingCharacters(in: .whitespaces), tenant: msTenant.trimmingCharacters(in: .whitespaces)))
                                msSaved = true
                            }
                        }
                        .disabled(msId.trimmingCharacters(in: .whitespaces).isEmpty || pr.microsoft.source == "env" || microsoft.busy)
                    }
                } header: {
                    HStack { Text("Microsoft (Outlook, Microsoft 365)"); Spacer(); sourceChip(pr.microsoft.source) }
                }
            }
        }
        .formStyle(.grouped)
        .task { await load() }
    }

    private func step(_ n: Int, _ text: String, hint: String? = nil) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Text("\(n).").foregroundStyle(.secondary).monospacedDigit()
            VStack(alignment: .leading, spacing: 2) {
                Text(text)
                if let hint { Text(hint).font(.caption).foregroundStyle(.secondary) }
            }
        }
    }

    private func sourceChip(_ source: String) -> some View {
        SettingsChip(text: source == "none" ? String(localized: "Not set up") : source == "env" ? String(localized: "Set in the Hub's configuration") : String(localized: "Set up"), tint: source == "none" ? .secondary : .green)
    }

    private func load() async {
        do {
            let p = try await store.api.adminProviders()
            providers = .loaded(p)
            gId = p.google.clientId
            msId = p.microsoft.clientId
            msTenant = p.microsoft.tenant.ifEmpty("common")
        } catch { providers = .failed(SettingsErrorText.describe(error)) }
    }
}

private struct AdminHealthPane: View {
    @Environment(SettingsStore.self) private var store
    @State private var health: SettingsLoad<[AdminSyncHealth]> = .loading

    var body: some View {
        Group {
            switch health {
            case .loading: SettingsPaneLoading()
            case .failed(let m): SettingsLoadFailed(message: m) { await load() }
            case .loaded(let list):
                if list.isEmpty {
                    ContentUnavailableView("Nobody has added a mailbox yet", systemImage: "tray")
                } else {
                    Table(list) {
                        TableColumn("Mailbox") { h in
                            HStack(spacing: 6) { SettingsColorDot(hex: h.mailbox.color); Text(h.mailbox.email) }
                        }
                        TableColumn("Owner") { h in Text(h.ownerEmail).foregroundStyle(.secondary) }
                        TableColumn("Status") { h in
                            let st = h.mailbox.statusText
                            Text(st.text)
                                .foregroundStyle(st.tone == .error ? .red : st.tone == .warn ? .orange : .primary)
                                .help(h.lastError ?? st.details ?? "")
                        }
                        TableColumn("Messages") { h in Text(h.messageCount.formatted()).monospacedDigit() }
                            .width(80)
                        TableColumn("Behind by") { h in Text(h.lagSeconds.map { AccountsMailboxStatusText.lag($0) } ?? "—").monospacedDigit() }
                            .width(110)
                    }
                }
            }
        }
        .task { await load() }
        .toolbar { ToolbarItem { Button { Task { await load() } } label: { Label("Refresh", systemImage: "arrow.clockwise") } } }
    }

    private func load() async {
        do { health = .loaded(try await store.api.adminSyncHealth()) } catch { health = .failed(SettingsErrorText.describe(error)) }
    }
}
