import AppKit
import PosternKit
import SwiftUI
import UniformTypeIdentifiers

// MARK: - Language

/// The account's language (synced, web Account ▸ Language) and this Mac's own override.
struct LanguageSection: View {
    @Environment(SettingsStore.self) private var store
    private let language = AppLanguage.shared

    var body: some View {
        Section {
            Picker(selection: Binding(get: { store.account.language }, set: { v in
                language.noteAccount(v)
                Task { await store.setAccount(.language, .string(v)) }
            })) {
                Text("System").tag(AppLanguageResolver.system)
                Text(verbatim: "English").tag("en")
                Text(verbatim: "Deutsch").tag("de")
                if !Self.known.contains(store.account.language) {
                    Text(verbatim: Self.name(store.account.language)).tag(store.account.language)
                }
            } label: {
                Text("Language")
                Text("For all your devices. This computer can use another language below.")
            }
            Picker(selection: Binding(get: { language.local }, set: { language.setLocal($0) })) {
                Text("Same as your account").tag(AppLanguageResolver.followAccount)
                Text("System").tag(AppLanguageResolver.system)
                Text(verbatim: "English").tag("en")
                Text(verbatim: "Deutsch").tag("de")
                if !Self.known.contains(language.local) && language.local != AppLanguageResolver.followAccount {
                    Text(verbatim: Self.name(language.local)).tag(language.local)
                }
            } label: {
                Text("Language on this Mac")
                if language.needsRestart {
                    Text("Takes effect when you restart Postern.")
                }
            }
        }
        .onChange(of: store.account.language, initial: true) { _, v in
            if store.loaded { language.noteAccount(v) }
        }
    }

    private static let known: Set<String> = [AppLanguageResolver.system, "en", "de"]

    /// A tag set elsewhere (another device, the API): its name in its own language.
    private static func name(_ tag: String) -> String {
        Locale(identifier: tag).localizedString(forIdentifier: tag)?.localizedCapitalized ?? tag
    }
}

// MARK: - Account

/// Name, sign-in email, password, export and deleting the account (web Account.tsx).
struct AccountPane: View {
    @Environment(SettingsStore.self) private var store
    @Environment(AppSession.self) private var session

    @State private var name = ""
    @State private var email = ""
    @State private var emailPassword = ""
    @State private var profile = SettingsAction()
    @State private var profileSaved = false

    @State private var currentPassword = ""
    @State private var newPassword = ""
    @State private var confirmPassword = ""
    @State private var password = SettingsAction()
    @State private var passwordChanged = false

    @State private var export = SettingsAction()
    @State private var confirmSignOut = false
    @State private var deleting = false

    private var user: AccountsUser? { store.user }
    private var emailChanged: Bool { email.trimmingCharacters(in: .whitespaces).lowercased() != (user?.email ?? "").lowercased() }
    private var profileDirty: Bool { name.trimmingCharacters(in: .whitespaces) != (user?.name ?? "") || emailChanged }
    private var emailProblem: String? {
        let e = email.trimmingCharacters(in: .whitespaces)
        return emailChanged && !e.isEmpty && !SettingsEmail.isValid(e) ? String(localized: "Enter a full email address, like you@example.com.") : nil
    }
    private var passwordProblem: String? {
        if !newPassword.isEmpty && newPassword.count < 10 { return String(localized: "Use at least 10 characters.") }
        if !confirmPassword.isEmpty && confirmPassword != newPassword { return String(localized: "The two new passwords don't match.") }
        return nil
    }

    var body: some View {
        Form {
            Section {
                HStack(spacing: 14) {
                    Text(initials)
                        .font(.title2.weight(.semibold))
                        .foregroundStyle(.white)
                        .frame(width: 52, height: 52)
                        .background(Color.brand.gradient, in: Circle())
                    VStack(alignment: .leading, spacing: 2) {
                        Text(user?.name.isEmpty == false ? user!.name : (user?.email ?? "")).font(.title3.weight(.semibold))
                        Text(user?.email ?? "").foregroundStyle(.secondary)
                        HStack(spacing: 6) {
                            if user?.isAdmin == true { SettingsChip(text: String(localized: "Hub admin"), tint: .brand) }
                            if let d = user?.createdAt { Text("Member since \(d.formatted(.dateTime.month(.wide).year()))").font(.caption).foregroundStyle(.secondary) }
                        }
                    }
                }
                .padding(.vertical, 4)
            }

            // Postern+ Hubs: the hosted account (a self-hosted Hub answers 404 and shows nothing).
            if let plus = session.plus {
                PlusAccountSection(status: plus)
            }

            LanguageSection()

            Section {
                TextField("Name", text: $name, prompt: Text("Your name"))
                TextField("Sign-in email", text: $email, prompt: Text("you@example.com"))
                    .textContentType(.emailAddress)
                SettingsFieldError(message: emailProblem)
                if emailChanged {
                    SecureField("Current password", text: $emailPassword, prompt: Text("Needed to change your sign-in email"))
                        .textContentType(.password)
                }
                if let e = profile.error { SettingsFieldError(message: e) }
                HStack {
                    if profileSaved { Label("Saved", systemImage: "checkmark.circle.fill").foregroundStyle(.green).font(.callout) }
                    Spacer()
                    Button("Revert") { reset() }.disabled(!profileDirty)
                    Button("Save Profile") { saveProfile() }
                        .keyboardShortcut(.defaultAction)
                        .disabled(!profileDirty || emailProblem != nil || name.trimmingCharacters(in: .whitespaces).isEmpty
                                  || (emailChanged && emailPassword.isEmpty) || profile.busy)
                }
            } header: {
                Text("Profile")
            } footer: {
                Text("Your name is shown to other people on this Hub. The email is what you sign in with; your mailboxes are set up under Mailboxes.")
                    .foregroundStyle(.secondary)
            }

            if store.hub?.auth.password != false {
                Section {
                    SecureField("Current password", text: $currentPassword).textContentType(.password)
                    SecureField("New password", text: $newPassword).textContentType(.newPassword)
                    SecureField("Repeat new password", text: $confirmPassword).textContentType(.newPassword)
                    SettingsFieldError(message: passwordProblem ?? password.error)
                    HStack {
                        if passwordChanged { Label("Password changed. Your other devices were signed out.", systemImage: "checkmark.circle.fill").foregroundStyle(.green).font(.callout) }
                        Spacer()
                        Button("Change Password") { changePassword() }
                            .disabled(currentPassword.isEmpty || newPassword.count < 10 || newPassword != confirmPassword || password.busy)
                    }
                } header: {
                    Text("Password")
                } footer: {
                    Text("Changing it signs out your other devices. At least 10 characters; a long phrase is easier to remember and harder to guess.").foregroundStyle(.secondary)
                }
            }

            Section("Your data") {
                LabeledContent {
                    Button("Export…") { exportData() }.disabled(export.busy)
                } label: {
                    Text("Export your account")
                    Text("Settings, rules, contacts, templates and sender choices as a JSON file. Mail stays on your mail servers.")
                }
                SettingsFieldError(message: export.error)
            }

            Section {
                LabeledContent {
                    Button("Sign Out…") { confirmSignOut = true }
                } label: {
                    Text("Sign out on this Mac")
                    Text("Removes this Mac from your Hub and deletes the mail stored on it.")
                }
                // On Postern+ the account is deleted with the Postern+ account (above).
                if session.plus == nil {
                    LabeledContent {
                        Button("Delete Account…", role: .destructive) { deleting = true }
                    } label: {
                        Text("Delete your account")
                        Text("Deletes your account, mailboxes, rules and settings from this Hub. Mail on your mail servers isn't touched.")
                    }
                }
            }
        }
        .formStyle(.grouped)
        .onAppear(perform: reset)
        .task { await session.refreshPlus() }
        .onChange(of: user) { reset() }
        .confirmationDialog("Sign out of your Hub on this Mac?", isPresented: $confirmSignOut) {
            Button("Sign Out", role: .destructive) { DraftSafe.standard.removeAll(); Task { await session.signOut() } }
        } message: {
            Text("Mail stored on this Mac is deleted. Your mail stays on your mail servers and your settings stay on your Hub.")
        }
        .sheet(isPresented: $deleting) {
            SettingsPasswordPrompt(title: String(localized: "Delete your account?"),
                           message: String(localized: "This can't be undone. Your mailboxes, rules, settings and devices are removed from this Hub. Enter your password to confirm."),
                           confirm: String(localized: "Delete Account"), destructive: true) { pw in
                do {
                    try await store.api.deleteAccount(password: pw)
                    DraftSafe.standard.removeAll()
                    await session.signOut()
                    return nil
                } catch {
                    return SettingsErrorText.describe(error, fallback: String(localized: "Your account wasn't deleted. Try again."))
                }
            }
        }
    }

    private var initials: String {
        let source = (user?.name.isEmpty == false ? user?.name : user?.email) ?? "?"
        let words = source.split(whereSeparator: { " .@_-".contains($0) }).prefix(2)
        return words.compactMap { $0.first.map { String($0).uppercased() } }.joined().ifEmpty("?")
    }

    private func reset() {
        name = user?.name ?? ""
        email = user?.email ?? ""
        emailPassword = ""
    }

    private func saveProfile() {
        profileSaved = false
        profile.run(fallback: String(localized: "Your profile wasn't saved. Try again.")) {
            let n = name.trimmingCharacters(in: .whitespaces)
            let e = email.trimmingCharacters(in: .whitespaces)
            let u = try await store.api.updateAccount(name: n != user?.name ? n : nil,
                                                      email: emailChanged ? e : nil,
                                                      currentPassword: emailChanged ? emailPassword : nil)
            store.noteUser(u)
            profileSaved = true
        }
    }

    private func changePassword() {
        passwordChanged = false
        password.run(fallback: String(localized: "Your password wasn't changed. Try again.")) {
            try await store.api.changePassword(current: currentPassword, new: newPassword)
            currentPassword = ""; newPassword = ""; confirmPassword = ""
            passwordChanged = true
        }
    }

    private func exportData() {
        export.run(fallback: String(localized: "The export couldn't be made. Try again.")) {
            let data = try await store.api.exportAccount()
            let day = Date().formatted(.iso8601.year().month().day())
            try SettingsFiles.save(data, suggestedName: "postern-export-\(day).json", type: .json)
        }
    }
}

extension String {
    func ifEmpty(_ other: String) -> String { isEmpty ? other : self }
}

// MARK: - Security

/// Two-step sign-in, passkeys and recent sign-in activity (web Account.tsx security part).
struct SecurityPane: View {
    @Environment(SettingsStore.self) private var store
    @Environment(AppSession.self) private var session

    @State private var passkeys: SettingsLoad<[AccountsPasskey]> = .loading
    @State private var events: SettingsLoad<[AccountsSecurityEvent]> = .loading
    @State private var settingUp = false
    @State private var turningOff = false
    @State private var removing: AccountsPasskey?
    @State private var action = SettingsAction()
    @State private var openedPasskeyPage = false

    var body: some View {
        Form {
            Section {
                LabeledContent {
                    if store.user?.totpEnabled == true {
                        Button("Turn Off…") { turningOff = true }
                    } else {
                        Button("Set Up…") { settingUp = true }
                    }
                } label: {
                    HStack(spacing: 6) {
                        Text("Authenticator app")
                        if store.user?.totpEnabled == true { SettingsChip(text: String(localized: "On"), tint: .green) }
                    }
                    Text(store.user?.totpEnabled == true
                         ? "Signing in asks for a code from your authenticator app."
                         : "Ask for a code from an authenticator app after your password.")
                }
            } header: {
                Text("Two-step sign-in")
            }

            Section {
                switch passkeys {
                case .loading: SettingsPaneLoading()
                case .failed(let m): SettingsFieldError(message: m)
                case .loaded(let list):
                    if list.isEmpty {
                        Text("No passkeys yet.").foregroundStyle(.secondary)
                    }
                    ForEach(list) { p in
                        HStack {
                            Image(systemName: "person.badge.key.fill").foregroundStyle(.secondary)
                            VStack(alignment: .leading) {
                                Text(p.name.isEmpty ? String(localized: "Passkey") : p.name)
                                Text("Added \(SettingsDate.short(p.createdAt)) · Last used \(SettingsDate.relative(p.lastUsedAt))")
                                    .font(.caption).foregroundStyle(.secondary)
                            }
                            Spacer()
                            Button("Remove…") { removing = p }
                        }
                    }
                }
                if store.hub?.auth.passkeys == true {
                    HStack {
                        if openedPasskeyPage {
                            Text("Finish in your browser, then come back here.").font(.callout).foregroundStyle(.secondary)
                        }
                        Spacer()
                        Button("Add a Passkey…") { addPasskey() }
                    }
                }
                SettingsFieldError(message: action.error)
            } header: {
                Text("Passkeys")
            } footer: {
                Text(store.hub?.auth.passkeys == true
                     ? "Sign in with Touch ID or a security key instead of your password. Passkeys belong to your Hub's web address, so they're added on your Hub's page in your browser."
                     : "Passkeys need your Hub to be reached over HTTPS at its public address.")
                    .foregroundStyle(.secondary)
            }

            Section("Recent activity") {
                switch events {
                case .loading: SettingsPaneLoading()
                case .failed(let m): SettingsFieldError(message: m)
                case .loaded(let list):
                    if list.isEmpty { Text("Nothing yet.").foregroundStyle(.secondary) }
                    ForEach(list) { e in
                        HStack(alignment: .firstTextBaseline) {
                            Image(systemName: e.isWarning ? "exclamationmark.triangle.fill" : "checkmark.shield")
                                .foregroundStyle(e.isWarning ? .orange : .secondary)
                            VStack(alignment: .leading, spacing: 1) {
                                Text(e.label)
                                if !e.meta.isEmpty { Text(e.meta).font(.caption).foregroundStyle(.secondary) }
                            }
                            Spacer()
                            Text(SettingsDate.short(e.at)).font(.caption).foregroundStyle(.secondary).monospacedDigit()
                        }
                    }
                }
            }
        }
        .formStyle(.grouped)
        .task { await load() }
        .onReceive(NotificationCenter.default.publisher(for: NSApplication.didBecomeActiveNotification)) { _ in
            if openedPasskeyPage { Task { await load(); await store.load() } }
        }
        .sheet(isPresented: $settingUp) { TotpSetupSheet() }
        .sheet(isPresented: $turningOff) {
            SettingsPasswordPrompt(title: String(localized: "Turn off two-step sign-in?"),
                           message: String(localized: "Signing in will only ask for your password. Your recovery codes stop working."),
                           confirm: String(localized: "Turn Off"), destructive: true) { pw in
                do {
                    try await store.api.totpDisable(password: pw)
                    await store.load()
                    await load()
                    return nil
                } catch { return SettingsErrorText.describe(error, fallback: String(localized: "Two-step sign-in is still on. Try again.")) }
            }
        }
        .confirmationDialog("Remove this passkey?", isPresented: Binding(get: { removing != nil }, set: { if !$0 { removing = nil } }), presenting: removing) { p in
            Button("Remove", role: .destructive) {
                action.run(fallback: String(localized: "The passkey wasn't removed. Try again.")) {
                    try await store.api.deletePasskey(p.id)
                    await load()
                }
            }
        } message: { p in
            Text("\(p.name.isEmpty ? String(localized: "This passkey") : p.name) can't be used to sign in any more.")
        }
    }

    private func load() async {
        do { passkeys = .loaded(try await store.api.passkeys()) } catch { passkeys = .failed(SettingsErrorText.describe(error)) }
        do { events = .loaded(try await store.api.securityEvents(limit: 30)) } catch { events = .failed(SettingsErrorText.describe(error)) }
    }

    private func addPasskey() {
        guard let base = session.saved?.hubURL, let url = URL(string: base)?.appending(path: "settings/security") else { return }
        NSWorkspace.shared.open(url)
        openedPasskeyPage = true
    }
}

/// Authenticator setup: scan, confirm a code, keep the recovery codes.
struct TotpSetupSheet: View {
    @Environment(SettingsStore.self) private var store
    @Environment(\.dismiss) private var dismiss
    @State private var setup: SettingsLoad<AccountsTotpSetup> = .loading
    @State private var code = ""
    @State private var action = SettingsAction()
    @State private var recovery: [String]?
    /// The Hub wants the password first: this Mac signed in a while ago.
    @State private var needPassword = false
    @State private var password = ""

    var body: some View {
        VStack(alignment: .leading, spacing: 16) {
            if let recovery {
                Label("Two-step sign-in is on", systemImage: "checkmark.shield.fill").font(.title3.weight(.semibold)).foregroundStyle(.green)
                Text("Keep these recovery codes somewhere safe. Each one signs you in once if you lose your authenticator.")
                    .foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
                LazyVGrid(columns: [GridItem(.flexible()), GridItem(.flexible())], spacing: 8) {
                    ForEach(recovery, id: \.self) { c in
                        Text(c).font(.system(.body, design: .monospaced)).textSelection(.enabled)
                    }
                }
                .padding(12)
                .background(.quaternary.opacity(0.5), in: RoundedRectangle(cornerRadius: 8))
                HStack {
                    SettingsCopyButton(text: recovery.joined(separator: "\n"), label: String(localized: "Copy Codes"))
                    Spacer()
                    Button("I Saved Them") { dismiss() }.keyboardShortcut(.defaultAction)
                }
            } else {
                Text("Set up an authenticator app").font(.title3.weight(.semibold))
                switch setup {
                case .loading where needPassword:
                    VStack(alignment: .leading, spacing: 8) {
                        Text("Enter your password to continue.").foregroundStyle(.secondary)
                        SecureField("Password", text: $password).textContentType(.password).frame(width: 280).onSubmit(begin)
                        SettingsFieldError(message: action.error)
                    }
                    HStack {
                        Spacer()
                        Button("Cancel", role: .cancel) { dismiss() }.keyboardShortcut(.cancelAction)
                        Button("Continue", action: begin).keyboardShortcut(.defaultAction).disabled(password.isEmpty || action.busy)
                    }
                case .loading: SettingsPaneLoading()
                case .failed(let m):
                    SettingsErrorBanner(message: m)
                    HStack { Spacer(); Button("Close") { dismiss() } }
                case .loaded(let s):
                    HStack(alignment: .top, spacing: 18) {
                        SettingsQRView(text: s.otpauthUrl, size: 150)
                        VStack(alignment: .leading, spacing: 8) {
                            Text("1. Scan this with your authenticator app (1Password, Google Authenticator, the Passwords app…).")
                            Text("Can't scan? Enter this key:").foregroundStyle(.secondary)
                            Text(s.groupedSecret).font(.system(.body, design: .monospaced)).textSelection(.enabled)
                            Text("2. Enter the 6-digit code it shows.")
                            TextField("Code", text: $code, prompt: Text("123456"))
                                .font(.system(.title3, design: .monospaced))
                                .frame(width: 140)
                                .onChange(of: code) { code = String(code.filter(\.isNumber).prefix(6)) }
                                .onSubmit(confirm)
                            SettingsFieldError(message: action.error)
                        }
                        .fixedSize(horizontal: false, vertical: true)
                    }
                    HStack {
                        Spacer()
                        Button("Cancel", role: .cancel) { dismiss() }.keyboardShortcut(.cancelAction)
                        Button("Turn On", action: confirm).keyboardShortcut(.defaultAction).disabled(code.count != 6 || action.busy)
                    }
                }
            }
        }
        .padding(22)
        .frame(width: 520)
        .task { await load() }
        .interactiveDismissDisabled(recovery != nil)
    }

    private func begin() {
        guard !password.isEmpty, !action.busy else { return }
        Task { await load() }
    }

    private func load() async {
        action.busy = true
        action.error = nil
        defer { action.busy = false }
        do {
            setup = .loaded(try await store.api.totpSetup(password: password.isEmpty ? nil : password))
            password = ""
        } catch {
            if SettingsErrorText.code(error) == "reauth_required" {
                // The Hub's words: a wrong password, or that this account has none and has to sign in again.
                if needPassword { action.error = SettingsErrorText.describe(error) }
                needPassword = true
                return
            }
            setup = .failed(SettingsErrorText.describe(error))
        }
    }

    private func confirm() {
        guard code.count == 6 else { return }
        action.run(fallback: String(localized: "That code didn't work. Check the time on your phone and try the newest code.")) {
            let r = try await store.api.totpEnable(code: code)
            recovery = r.recoveryCodes
            await store.load()
        }
    }
}
