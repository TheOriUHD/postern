import PosternKit
import SafariServices
import SwiftUI
import UIKit

struct MailboxSettingsList: View {
    let model: SettingsModel
    @State private var adding = false

    var body: some View {
        List {
            ForEach(model.mailboxes) { m in
                NavigationLink {
                    MailboxDetail(model: model, id: m.id)
                } label: {
                    HStack(spacing: 12) {
                        Circle().fill(Color(hex: m.color)).frame(width: 10, height: 10)
                        VStack(alignment: .leading, spacing: 1) {
                            Text(m.email).lineLimit(1)
                            Text(m.status == .authError ? m.statusMessage ?? String(localized: "Sign in again") : m.status == .degraded ? m.statusText.text : model.sharedSubtitle(m) ?? m.providerLabel)
                                .font(.footnote)
                                .foregroundStyle(m.status == .authError ? AnyShapeStyle(.red) : AnyShapeStyle(.secondary))
                        }
                    }
                }
            }
            Button("Add Mailbox", systemImage: "plus") { adding = true }
        }
        .navigationTitle("Mailboxes")
        .sheet(isPresented: $adding, onDismiss: { Task { await model.store.pull(); await model.load() } }) {
            AddMailboxView(store: model.store)
        }
    }
}

struct MailboxDetail: View {
    let model: SettingsModel
    let id: ID
    @State private var name = ""
    @State private var confirmRemove = false
    @State private var signingIn = false
    /// The provider's page asking for more access.
    @State private var consent: URL?
    @Environment(\.dismiss) private var dismiss

    private var mailbox: AccountsMailbox? { model.mailboxes.first { $0.id == id } }

    var body: some View {
        Form {
            if let m = mailbox {
                Section {
                    LabeledContent("Address", value: m.email)
                    LabeledContent("Provider", value: m.providerLabel)
                    if let shared = model.sharedSubtitle(m) { Text(shared).foregroundStyle(.secondary) }
                    TextField("Name", text: $name)
                        .onSubmit { Task { await model.rename(id, name) } }
                }
                Section {
                    LabeledContent("Mail", value: m.statusText.text)
                    if let d = m.lastSyncAt { LabeledContent("Last updated", value: MailDate.long(d)) }
                    // A shared mailbox opens with its parent's sign-in.
                    if m.status == .authError && m.sharedVia == nil { Button("Sign In Again", systemImage: "key") { signingIn = true } }
                } footer: {
                    if let details = m.statusText.details { Text(details) }
                }
                MoreAccessSection(model: model, mailbox: m, consent: $consent)
                Section {
                    NavigationLink("Addresses") { MailboxAddresses(model: model, mailbox: m) }
                    if m.provider == "microsoft", m.sharedVia == nil, m.extras.has(MailboxExtras.sharedMailboxes), model.store.can(MailCapability.sharedMailboxes) {
                        AddSharedMailboxButton(model: model, mailbox: m)
                    }
                }
                Section {
                    Toggle("Pause this mailbox", isOn: Binding(get: { m.status == .paused }, set: { on in Task { await model.setPaused(id, on) } }))
                } footer: {
                    Text("While paused, no new mail is fetched. Everything already here stays.")
                }
                Section {
                    Picker("Notifications", selection: Binding(get: { m.notify }, set: { model.setNotify([id], $0) })) {
                        ForEach(AccountsMailbox.Notify.allCases, id: \.self) { Text($0.choiceLabel).tag($0) }
                    }
                    Picker("Sound", selection: Binding(get: { m.sound }, set: { model.setSound(id, $0) })) {
                        ForEach(AccountsMailbox.Sound.allCases, id: \.self) { Text($0.choiceLabel).tag($0) }
                    }
                } footer: {
                    if m.notify == .people { Text("Not newsletters or automated mail") }
                }
                Section {
                    Button("Download Mail Again") { Task { await model.resync(id) } }
                    Button("Remove Mailbox", role: .destructive) { confirmRemove = true }
                        .confirmationDialog("Remove \(m.email)?", isPresented: $confirmRemove, titleVisibility: .visible) {
                            Button("Remove", role: .destructive) {
                                Task {
                                    await model.remove(id)
                                    dismiss()
                                }
                            }
                        } message: {
                            Text("It is removed from every device. The mail stays with your provider.")
                        }
                }
            }
        }
        .navigationTitle(mailbox?.title ?? String(localized: "Mailbox"))
        .onAppear { name = mailbox?.displayName ?? "" }
        .sheet(item: $consent, onDismiss: { Task { await model.load(); await model.store.pull() } }) { SafariView(url: $0).ignoresSafeArea() }
        .sheet(isPresented: $signingIn, onDismiss: { Task { await model.store.pull(); await model.load() } }) {
            AddMailboxView(store: model.store, again: mailbox)
        }
    }
}

/// What is wrong with a mailbox, in plain words, and the button that helps (the "!" in Mailboxes).
struct MailboxTroubleSheet: View {
    let store: MailStore
    let toasts: Toasts
    let id: ID
    @State private var settings: SettingsModel?
    @State private var signingIn = false
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            Form {
                if let m = store.mailbox(id), m.hasTrouble {
                    Section {
                        Label(m.troubleTitle, systemImage: "exclamationmark.triangle.fill")
                            .font(.headline)
                            .symbolRenderingMode(.multicolor)
                        Text(m.troubleReason)
                        LabeledContent("Address", value: m.email)
                        if let via = m.sharedVia {
                            Text("Shared · via \(store.mailbox(via)?.email ?? via)").foregroundStyle(.secondary)
                        }
                    }
                    Section {
                        if m.status == .authError && m.sharedVia == nil {
                            Button("Sign In Again", systemImage: "key") { signingIn = true }
                                .disabled(full == nil)
                        }
                        if let settings {
                            NavigationLink {
                                MailboxDetail(model: settings, id: id)
                            } label: {
                                Label("Mailbox Settings", systemImage: "gearshape")
                            }
                        }
                    }
                } else {
                    Label("This mailbox works again.", systemImage: "checkmark.circle.fill").foregroundStyle(.green)
                }
            }
            .navigationTitle(store.mailbox(id)?.title ?? String(localized: "Mailbox"))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) { Button("Done", systemImage: "checkmark") { dismiss() } }
            }
        }
        .task {
            let model = SettingsModel(store: store, toasts: toasts)
            await model.load()
            settings = model
        }
        .sheet(isPresented: $signingIn, onDismiss: { Task { await store.pull(); await settings?.load() } }) {
            AddMailboxView(store: store, again: full)
        }
    }

    private var full: AccountsMailbox? { settings?.mailboxes.first { $0.id == id } }
}

private extension AccountsMailbox {
    var title: String { displayName.isEmpty ? email : displayName }
}

/// iCloud is the one people can't guess, so it gets its steps spelled out and a guide.
private enum ICloud {
    static let guide = URL(string: "https://docs.posternmail.app/providers/icloud/")!
    static let steps = [
        String(localized: "Tap “Create an app password” and sign in to your Apple Account."),
        String(localized: "Open Sign-In and Security → App-Specific Passwords, add one and name it Postern."),
        String(localized: "Copy the password Apple shows, come back and paste it below. Your normal Apple password won’t work."),
    ]
}

struct AddMailboxView: View {
    let store: MailStore
    /// A mailbox whose saved sign-in stopped working: sign in to it again.
    var again: AccountsMailbox?
    @Environment(\.dismiss) private var dismiss
    @Environment(\.openURL) private var openURL

    private enum Step {
        case provider
        case email(AccountsProviderPick)
        case method(AccountsDiscoverResult)
        case password(AccountsDiscoverResult)
        case token(AccountsDiscoverResult)
        case browser(URL)
        case device(AccountsDeviceFlowStart)
        case done
    }

    @State private var step = Step.provider
    @State private var email = ""
    @State private var password = ""
    @State private var token = ""
    @State private var displayName = ""
    @State private var username = ""
    @State private var sessionUrl = ""
    @State private var imap = AccountsServerConfig(host: "", port: 993, security: .tls)
    @State private var smtp = AccountsServerConfig(host: "", port: 587, security: .starttls)
    @State private var busy = false
    @State private var problem: String?
    @State private var safari: URL?

    var body: some View {
        NavigationStack {
            Form {
                content
                if let problem {
                    Label(problem, systemImage: "exclamationmark.circle").foregroundStyle(.red)
                }
            }
            .disabled(busy)
            .overlay { if busy { ProgressView().controlSize(.large) } }
            .navigationTitle(again == nil ? "Add Mailbox" : "Sign In Again")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Close", systemImage: "xmark") { dismiss() }
                }
            }
        }
        .sheet(item: $safari) { SafariView(url: $0).ignoresSafeArea() }
        .task {
            guard let again, case .provider = step else { return }
            email = again.email
            await discover(nil)
        }
    }

    @ViewBuilder
    private var content: some View {
        switch step {
        case .provider where again != nil:
            // Looking the address up; a problem shows below.
            Section { Button("Try Again") { Task { await discover(nil) } }.disabled(busy) }
        case .provider:
            Section("Where does your mail live?") {
                ForEach(AccountsProviderPick.allCases) { p in
                    Button {
                        step = .email(p)
                    } label: {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(p.name).font(.headline).foregroundStyle(.primary)
                            Text(p.examples).font(.footnote).foregroundStyle(.secondary)
                        }
                    }
                    // On the label, "primary" would still mean the button's blue.
                    .foregroundStyle(.primary)
                }
            }
        case .email(let p):
            Section(p.field) {
                TextField(p.placeholder, text: $email)
                    .keyboardType(.emailAddress)
                    .textContentType(.emailAddress)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .onSubmit { Task { await discover(p) } }
            }
            Button("Continue") { Task { await discover(p) } }
                .disabled(!email.contains("@"))
        case .method(let d):
            Section {
                if let help = d.help { Text(help).foregroundStyle(.secondary) }
                ForEach(d.authMethods, id: \.self) { m in
                    Button(d.label(for: m)) { Task { await choose(d, m) } }
                }
            }
        case .password(let d):
            passwordSections(d)
        case .token(let d):
            Section {
                if let help = d.help { Text(help).foregroundStyle(.secondary) }
                SecureField("API token", text: $token)
                TextField("Your name on outgoing mail (optional)", text: $displayName)
                TextField("JMAP session URL", text: $sessionUrl)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
            }
            Button("Connect") {
                if let again { return signIn(again.id, token: token) }
                connect(.jmap(email: d.email, displayName: displayName, sessionUrl: sessionUrl, token: token))
            }
            .disabled(token.isEmpty || (again == nil && sessionUrl.isEmpty))
        case .browser(let url):
            Section {
                Text("Finish signing in on the provider’s page. The mailbox appears here as soon as it’s connected.")
                Button("Open the sign-in page") { safari = url }
                HStack { ProgressView(); Text("Waiting…").foregroundStyle(.secondary) }
            }
        case .device(let flow):
            Section("Enter this code on Microsoft’s page") {
                Text(flow.userCode)
                    .font(.system(.largeTitle, design: .monospaced).weight(.semibold))
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity)
                Button("Copy code and open the page") {
                    UIPasteboard.general.string = flow.userCode
                    safari = URL(string: flow.verificationUri)
                }
                HStack { ProgressView(); Text("Waiting…").foregroundStyle(.secondary) }
            }
        case .done:
            Section {
                Label("\(email) is connected", systemImage: "checkmark.circle.fill").foregroundStyle(.green)
                Text(again == nil ? "Your mail is downloading. It appears on your other devices too." : "Mail picks up where it stopped.").foregroundStyle(.secondary)
                Button("Done") { dismiss() }
            }
        }
    }

    @ViewBuilder
    private func passwordSections(_ d: AccountsDiscoverResult) -> some View {
        Section(d.providerLabel) {
            if d.providerLabel == "iCloud" {
                ForEach(Array(ICloud.steps.enumerated()), id: \.offset) { i, text in
                    Label {
                        Text(text).foregroundStyle(.secondary)
                    } icon: {
                        Text("\(i + 1).").fontWeight(.semibold)
                    }
                    .font(.subheadline)
                }
                if !["icloud.com", "me.com", "mac.com"].contains(d.email.split(separator: "@").last.map { $0.lowercased() } ?? "") {
                    Text("Your own domain on iCloud+: if signing in fails, use your @icloud.com address as the username.")
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                }
            } else if let help = d.help {
                Text(help).foregroundStyle(.secondary)
            }
            if let s = d.appPasswordUrl, let url = URL(string: s) {
                Button("Create an app password", systemImage: "arrow.up.forward.app") { openURL(url) }
            }
            if d.providerLabel == "iCloud" {
                Button("Step-by-step guide", systemImage: "book") { safari = ICloud.guide }
            }
        }
        Section {
            SecureField(d.appPasswordUrl != nil ? "App password" : "Password", text: $password)
            if again == nil { TextField("Your name on outgoing mail (optional)", text: $displayName) }
        }
        if again == nil { Section {
            DisclosureGroup("Server settings") {
                TextField("Username", text: $username)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                server("IMAP", $imap)
                server("SMTP", $smtp)
            }
        } }
        Button("Connect") {
            if let again { return signIn(again.id, password: password) }
            connect(.password(email: d.email, displayName: displayName, username: username, password: password, imap: imap, smtp: smtp))
        }
        .disabled(password.isEmpty || (again == nil && (!imap.isComplete || !smtp.isComplete)))
    }

    private func server(_ label: String, _ v: Binding<AccountsServerConfig>) -> some View {
        VStack(alignment: .leading) {
            TextField(String(localized: "\(label) server"), text: v.host)
                .keyboardType(.URL)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
            HStack {
                TextField("Port", value: v.port, format: .number.grouping(.never))
                    .keyboardType(.numberPad)
                    .frame(width: 80)
                Picker("Security", selection: v.security) {
                    Text("SSL/TLS").tag(AccountsServerConfig.Security.tls)
                    Text("STARTTLS").tag(AccountsServerConfig.Security.starttls)
                    Text("None").tag(AccountsServerConfig.Security.none)
                }
            }
        }
    }

    private func discover(_ pick: AccountsProviderPick?) async {
        busy = true
        problem = nil
        defer { busy = false }
        do {
            let d = try await store.api.discoverMailbox(email: email.trimmingCharacters(in: .whitespaces))
            if let i = d.imap { imap = i }
            if let s = d.smtp { smtp = s }
            username = d.usernameHint ?? d.email
            sessionUrl = d.jmapSessionUrl ?? ""
            if let m = pick?.prefer.first(where: { d.authMethods.contains($0) }) {
                await choose(d, m)
            } else if d.authMethods.count == 1 {
                await choose(d, d.authMethods[0])
            } else {
                step = .method(d)
            }
        } catch {
            problem = SettingsErrorText.describe(error)
        }
    }

    private func choose(_ d: AccountsDiscoverResult, _ method: AccountsAuthMethod) async {
        problem = nil
        do {
            switch method {
            case .password: step = .password(d)
            case .token: step = .token(d)
            case .oauth:
                let known = Set(try await store.api.mailboxesFull().map(\.id))
                let start = try await store.api.mailboxOAuthStart(provider: d.provider, loginHint: d.email, mailboxId: again?.id)
                guard let url = URL(string: start.authUrl), url.scheme == "https" else {
                    problem = String(localized: "The Hub sent an address that can’t be opened.")
                    return
                }
                step = .browser(url)
                safari = url
                waitForMailbox(known: known)
            case .oauthDevice:
                let flow = try await store.api.mailboxDeviceStart(loginHint: d.email, mailboxId: again?.id)
                step = .device(flow)
                waitForDevice(flow)
            case .unknown:
                problem = String(localized: "Update Postern to use this way of signing in.")
            }
        } catch {
            problem = SettingsErrorText.describe(error)
        }
    }

    private func connect(_ request: AccountsAddMailbox) {
        busy = true
        problem = nil
        Task {
            defer { busy = false }
            do {
                _ = try await store.api.addMailbox(request)
                password = ""
                token = ""
                step = .done
            } catch {
                problem = SettingsErrorText.describe(error)
            }
        }
    }

    private func signIn(_ id: ID, password newPassword: String? = nil, token newToken: String? = nil) {
        busy = true
        problem = nil
        Task {
            defer { busy = false }
            do {
                _ = try await store.api.updateMailboxCredentials(id, password: newPassword, token: newToken)
                password = ""
                token = ""
                step = .done
            } catch {
                problem = SettingsErrorText.describe(error)
            }
        }
    }

    /// The provider returns to the Hub; the mailbox shows up in the list when it is in.
    private func waitForMailbox(known: Set<ID>) {
        Task {
            for _ in 0..<150 {
                try? await Task.sleep(for: .seconds(2))
                guard case .browser = step else { return }
                if let list = try? await store.api.mailboxesFull(),
                   list.contains(where: { m in again.map { m.id == $0.id && m.status != .authError } ?? !known.contains(m.id) }) {
                    safari = nil
                    step = .done
                    return
                }
            }
        }
    }

    private func waitForDevice(_ flow: AccountsDeviceFlowStart) {
        Task {
            while case .device(let current) = step, current.flowId == flow.flowId {
                try? await Task.sleep(for: .seconds(max(flow.interval, 2)))
                guard let status = try? await store.api.mailboxDeviceStatus(flow.flowId) else { continue }
                if status.status == "complete" {
                    safari = nil
                    step = .done
                } else if status.status != "pending" {
                    safari = nil
                    problem = status.message ?? String(localized: "The code expired. Start again.")
                    step = .provider
                }
            }
        }
    }
}

extension URL: @retroactive Identifiable {
    public var id: String { absoluteString }
}

struct SafariView: UIViewControllerRepresentable {
    let url: URL

    func makeUIViewController(context: Context) -> SFSafariViewController { SFSafariViewController(url: url) }
    func updateUIViewController(_ controller: SFSafariViewController, context: Context) {}
}
