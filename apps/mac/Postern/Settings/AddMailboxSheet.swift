import AppKit
import PosternKit
import SwiftUI

/// Adding a mailbox (web AddMailboxDialog): pick where the mail lives, type the address, the
/// Hub looks up the servers, then sign in: Google and Microsoft in the browser (the Hub keeps
/// the sign-in and the mailbox arrives through sync), Microsoft with a code, or a password /
/// API token with the server settings.
struct AddMailboxSheet: View {
    var startEmail: String?
    var startProvider: AccountsProviderPick?
    /// Reconnecting an existing Microsoft mailbox with a code.
    var reconnectId: ID?

    @Environment(SettingsStore.self) private var store
    @Environment(\.dismiss) private var dismiss

    enum Step {
        case email
        case method(AccountsDiscoverResult)
        case password(AccountsDiscoverResult)
        case token(AccountsDiscoverResult)
        case browser(AccountsDiscoverResult, known: Set<ID>)
        case device(AccountsDiscoverResult, AccountsDeviceFlowStart)
        case done(ID)
    }

    @State private var step: Step = .email
    @State private var provider: AccountsProviderPick?
    @State private var email = ""
    @State private var busy = false
    @State private var problem: (title: String, body: String)?
    @State private var password = ""
    @State private var token = ""
    @State private var displayName = ""
    @State private var username = ""
    @State private var advanced = false
    @State private var imap = AccountsServerConfig(host: "", port: 993, security: .tls)
    @State private var smtp = AccountsServerConfig(host: "", port: 587, security: .starttls)
    @State private var sessionUrl = ""
    @State private var deviceStatus: String?

    /// The height of the step's content; the sheet grows with it up to `maxContentHeight`.
    @State private var contentHeight: CGFloat = 0

    /// Taller content (server settings open, a long explanation) scrolls above the buttons.
    private var maxContentHeight: CGFloat {
        max(300, min(520, (NSScreen.main?.visibleFrame.height ?? 800) - 240))
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 16) {
            HStack(alignment: .firstTextBaseline) {
                if canGoBack {
                    Button { back() } label: { Label("Back", systemImage: "chevron.left") }.buttonStyle(.borderless)
                }
                Text(title).font(.title3.weight(.semibold)).fixedSize(horizontal: false, vertical: true)
            }
            // The buttons stay in their own area below; only what is above them scrolls.
            ScrollViewReader { proxy in
                ScrollView {
                    VStack(alignment: .leading, spacing: 16) {
                        if let p = problem {
                            VStack(alignment: .leading, spacing: 4) {
                                Text(p.title).font(.headline)
                                Text(p.body).textSelection(.enabled)
                            }
                            .font(.callout)
                            .fixedSize(horizontal: false, vertical: true)
                            .padding(10)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .background(.red.opacity(0.08), in: RoundedRectangle(cornerRadius: 8))
                        }
                        content
                    }
                    // Room for focus rings, which the scroll view would otherwise clip.
                    .padding(4)
                    .onGeometryChange(for: CGFloat.self, of: \.size.height) { contentHeight = $0 }
                    .id("top")
                }
                .scrollBounceBehavior(.basedOnSize)
                .frame(height: min(contentHeight, maxContentHeight))
                .padding(-4)
                .onChange(of: problem?.body) { if problem != nil { proxy.scrollTo("top", anchor: .top) } }
            }
            if contentHeight > maxContentHeight { Divider() }
            footer
        }
        .padding(22)
        .frame(width: 520)
        .onAppear {
            if let startProvider { provider = startProvider }
            if let startEmail {
                email = startEmail
                Task { await discover(prefer: [.oauthDevice]) }
            }
        }
        .task(id: stepKey) { await watch() }
    }

    // MARK: Buttons

    @ViewBuilder private var footer: some View {
        HStack(spacing: 8) {
            switch step {
            case .email:
                Spacer()
                cancelButton
                if let p = provider {
                    Button {
                        Task { await discover(prefer: p.prefer) }
                    } label: {
                        HStack(spacing: 6) {
                            if busy { ProgressView().controlSize(.small) }
                            Text(p == .google ? "Sign in with Google" : p == .microsoft ? "Sign in with Microsoft" : "Continue")
                        }
                    }
                    .keyboardShortcut(.defaultAction)
                    .disabled(busy || email.trimmingCharacters(in: .whitespaces).isEmpty)
                }
            case .method, .device:
                Spacer()
                cancelButton
            case .browser(let d, _):
                Button("Open the Sign-in Page Again") { Task { await choose(d, .oauth) } }.disabled(busy)
                Spacer()
                cancelButton
            case .password(let d):
                Spacer()
                cancelButton
                Button {
                    Task { await submitPassword(d) }
                } label: {
                    HStack(spacing: 6) {
                        if busy { ProgressView().controlSize(.small) }
                        Text(busy ? "Checking the connection…" : "Connect")
                    }
                }
                .keyboardShortcut(.defaultAction)
                .disabled(busy || password.isEmpty || !imap.isComplete || !smtp.isComplete)
            case .token(let d):
                Spacer()
                cancelButton
                Button {
                    Task { await submitToken(d) }
                } label: {
                    HStack(spacing: 6) {
                        if busy { ProgressView().controlSize(.small) }
                        Text("Connect")
                    }
                }
                .keyboardShortcut(.defaultAction)
                .disabled(busy || token.isEmpty || sessionUrl.isEmpty)
            case .done:
                if reconnectId == nil {
                    Button("Add Another") { startOver() }
                }
                Spacer()
                Button("Done") { dismiss() }.keyboardShortcut(.defaultAction)
            }
        }
    }

    private var cancelButton: some View {
        Button("Cancel", role: .cancel) { dismiss() }.keyboardShortcut(.cancelAction)
    }

    /// A field under its label: long labels (German) wrap instead of being cut off.
    private func field(_ label: Text, @ViewBuilder _ content: () -> some View) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            label.fixedSize(horizontal: false, vertical: true)
            content().textFieldStyle(.roundedBorder).labelsHidden()
        }
    }

    private var stepKey: String {
        switch step {
        case .email: "email"
        case .method: "method"
        case .password: "password"
        case .token: "token"
        case .browser: "browser"
        case .device(_, let f): "device-\(f.flowId)"
        case .done(let id): "done-\(id)"
        }
    }

    private var title: String {
        switch step {
        case .email: provider.map { String(localized: "Connect \($0.name)") } ?? String(localized: "Add a mailbox")
        case .done: String(localized: "Mailbox added")
        case .method(let d), .password(let d), .token(let d), .browser(let d, _), .device(let d, _): String(localized: "Connect \(d.providerLabel)")
        }
    }

    private var canGoBack: Bool {
        switch step {
        case .email: provider != nil && startProvider == nil
        case .done: false
        default: true
        }
    }

    private func back() {
        problem = nil
        switch step {
        case .email: provider = nil
        case .method: step = .email
        case .password(let d), .token(let d), .browser(let d, _), .device(let d, _):
            step = d.authMethods.count > 1 ? .method(d) : .email
        case .done: break
        }
        password = ""; token = ""; deviceStatus = nil
    }

    // MARK: Steps

    @ViewBuilder private var content: some View {
        switch step {
        case .email:
            if let provider { emailStep(provider) } else { providerTiles }
        case .method(let d): methodStep(d)
        case .password(let d): passwordStep(d)
        case .token(let d): tokenStep(d)
        case .browser(let d, _): browserStep(d)
        case .device(_, let f): deviceStep(f)
        case .done(let id): doneStep(id)
        }
    }

    private var providerTiles: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("Where does your mail live? You can add more mailboxes later.").foregroundStyle(.secondary)
            LazyVGrid(columns: [GridItem(.flexible()), GridItem(.flexible())], spacing: 10) {
                ForEach(AccountsProviderPick.allCases) { p in
                    Button { provider = p } label: {
                        HStack(spacing: 10) {
                            Image(systemName: symbol(p)).font(.title2).frame(width: 30)
                            VStack(alignment: .leading, spacing: 2) {
                                Text(p.name).font(.headline)
                                Text(p.examples).font(.caption).foregroundStyle(.secondary)
                                    .fixedSize(horizontal: false, vertical: true)
                            }
                            Spacer()
                        }
                        .padding(12)
                        .frame(maxWidth: .infinity)
                        .contentShape(RoundedRectangle(cornerRadius: 10))
                        .background(.quaternary.opacity(0.35), in: RoundedRectangle(cornerRadius: 10))
                    }
                    .buttonStyle(.plain)
                }
            }
        }
    }

    private func emailStep(_ p: AccountsProviderPick) -> some View {
        field(Text(p.field)) {
            TextField(p.field, text: $email, prompt: Text(p.placeholder))
                .textContentType(.emailAddress)
                .onSubmit { Task { await discover(prefer: p.prefer) } }
        }
    }

    private func methodStep(_ d: AccountsDiscoverResult) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            if let h = d.help { Text(h).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true) }
            ForEach(Array(d.authMethods.enumerated()), id: \.offset) { i, m in
                Button { Task { await choose(d, m) } } label: {
                    HStack {
                        Image(systemName: m == .password || m == .token ? "key.fill" : "person.badge.shield.checkmark.fill").frame(width: 24)
                        Text(d.label(for: m)).fixedSize(horizontal: false, vertical: true)
                        Spacer()
                        if i == 0 { SettingsChip(text: String(localized: "Recommended"), tint: .brand) }
                        Image(systemName: "chevron.right").foregroundStyle(.tertiary)
                    }
                    .padding(12)
                    .contentShape(Rectangle())
                    .background(.quaternary.opacity(0.35), in: RoundedRectangle(cornerRadius: 10))
                }
                .buttonStyle(.plain)
                .disabled(busy)
            }
        }
    }

    private func passwordStep(_ d: AccountsDiscoverResult) -> some View {
        VStack(alignment: .leading, spacing: 12) {
            if let h = d.help {
                Text(h).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
                if let s = d.appPasswordUrl, let url = URL(string: s) {
                    Button { NSWorkspace.shared.open(url) } label: { Label("Create an App Password", systemImage: "arrow.up.forward.app") }
                }
                if d.providerLabel == "iCloud", let guide = URL(string: "https://docs.posternmail.app/providers/icloud/") {
                    Link("Step-by-step guide", destination: guide)
                }
            }
            field(d.appPasswordUrl != nil ? Text("App password") : Text("Password")) {
                SecureField(d.appPasswordUrl != nil ? "App password" : "Password", text: $password)
            }
            field(Text("Your name on outgoing mail")) {
                TextField("Your name on outgoing mail", text: $displayName, prompt: Text("Optional"))
            }
            DisclosureGroup(isExpanded: $advanced) {
                VStack(alignment: .leading, spacing: 10) {
                    field(Text("Username")) { TextField("Username", text: $username) }
                    serverFields(Text("Incoming (IMAP)"), $imap)
                    serverFields(Text("Outgoing (SMTP)"), $smtp)
                }
                .padding(.top, 8)
            } label: {
                Text("Server settings").onTapGesture { advanced.toggle() }
            }
        }
    }

    private func serverFields(_ label: Text, _ v: Binding<AccountsServerConfig>) -> some View {
        field(label) {
            HStack(spacing: 6) {
                TextField("Host", text: v.host, prompt: Text("imap.example.com"))
                TextField("Port", value: v.port, format: .number.grouping(.never)).frame(width: 60)
                Picker("Security", selection: v.security) {
                    Text("SSL/TLS").tag(AccountsServerConfig.Security.tls)
                    Text("STARTTLS").tag(AccountsServerConfig.Security.starttls)
                    Text("None").tag(AccountsServerConfig.Security.none)
                }
                .fixedSize()
            }
        }
    }

    private func tokenStep(_ d: AccountsDiscoverResult) -> some View {
        VStack(alignment: .leading, spacing: 12) {
            if let h = d.help { Text(h).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true) }
            if let s = d.appPasswordUrl, let url = URL(string: s) {
                Button { NSWorkspace.shared.open(url) } label: { Label("Create a Token", systemImage: "arrow.up.forward.app") }
            }
            field(Text("API token")) { SecureField("API token", text: $token) }
            field(Text("Your name on outgoing mail")) {
                TextField("Your name on outgoing mail", text: $displayName, prompt: Text("Optional"))
            }
            DisclosureGroup("Server address", isExpanded: $advanced) {
                field(Text("Server address (JMAP session URL)")) {
                    TextField("Server address (JMAP session URL)", text: $sessionUrl, prompt: Text("https://api.fastmail.com/jmap/session"))
                }
                .padding(.top, 8)
            }
        }
    }

    private func browserStep(_ d: AccountsDiscoverResult) -> some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("Finish signing in to \(d.providerLabel) in your browser.")
            Text("Your Hub keeps the sign-in, and \(d.email) appears here as soon as it's connected.")
                .foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
            HStack(spacing: 8) {
                ProgressView().controlSize(.small)
                Text("Waiting for your browser…").foregroundStyle(.secondary)
            }
        }
    }

    private func deviceStep(_ f: AccountsDeviceFlowStart) -> some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("Open Microsoft's sign-in page and enter this code:")
            Text(f.userCode)
                .font(.system(size: 30, weight: .semibold, design: .monospaced))
                .textSelection(.enabled)
                .frame(maxWidth: .infinity)
                .padding(.vertical, 8)
                .background(.quaternary.opacity(0.4), in: RoundedRectangle(cornerRadius: 10))
            HStack {
                SettingsCopyButton(text: f.userCode, label: String(localized: "Copy Code"))
                Button {
                    if let url = URL(string: f.verificationUri) { NSWorkspace.shared.open(url) }
                } label: { Label("Open \(URL(string: f.verificationUri).map { ($0.host ?? "") + $0.path } ?? f.verificationUri)", systemImage: "arrow.up.forward.app") }
                    .buttonStyle(.borderedProminent)
            }
            HStack(spacing: 8) {
                if let s = deviceStatus {
                    Text(s).foregroundStyle(.red)
                } else {
                    ProgressView().controlSize(.small)
                    Text("Waiting for you to finish on Microsoft's site…").foregroundStyle(.secondary)
                }
            }
        }
    }

    private func doneStep(_ id: ID) -> some View {
        let mb = store.mailboxes.first { $0.id == id }
        let done = mb?.backfillDone == true || mb?.status == .live && mb?.backfillProgress ?? 0 >= 1
        return VStack(alignment: .leading, spacing: 12) {
            Label("\(mb?.email ?? String(localized: "Your mailbox")) is connected", systemImage: "checkmark.circle.fill")
                .font(.headline).foregroundStyle(.green)
                .fixedSize(horizontal: false, vertical: true)
            Text(done ? "All caught up. New mail arrives here and on your other devices." : "Your mail is downloading. You can start now; older messages keep arriving.")
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            ProgressView(value: done ? 1 : min(max(mb?.backfillProgress ?? 0, 0), 1))
            Text(done ? "Up to date" : "\(Int(((mb?.backfillProgress ?? 0) * 100).rounded()))% downloaded")
                .font(.caption).foregroundStyle(.secondary).monospacedDigit()
        }
    }

    // MARK: Actions

    private func symbol(_ p: AccountsProviderPick) -> String {
        switch p {
        case .google: "g.circle.fill"
        case .microsoft: "m.circle.fill"
        case .icloud: "icloud.fill"
        case .other: "envelope.fill"
        }
    }

    private func startOver() {
        step = .email
        provider = nil
        email = ""; displayName = ""; username = ""; password = ""; token = ""
        advanced = false; problem = nil; deviceStatus = nil
    }

    private func explain(_ e: Error) -> (String, String) {
        if SettingsErrorText.isHubUnreachable(e) {
            return (String(localized: "Your Hub can't be reached"), String(localized: "This step needs your Hub. Mail keeps working on this Mac. Try again once it's back."))
        }
        switch SettingsErrorText.code(e) {
        case "auth_failed":
            return (String(localized: "The sign-in was rejected"), readableMessage(e) ?? String(localized: "Check the password. Many providers need an app password when two-step verification is on."))
        case "provider_error":
            return (String(localized: "The mail server didn't answer"), readableMessage(e) ?? String(localized: "Check the server settings below and try again."))
        case "not_configured":
            return (String(localized: "This way of signing in isn't set up on your Hub"),
                    store.isAdmin ? String(localized: "Add the Google or Microsoft app details in Settings under Hub, then try again.") : String(localized: "Ask the admin of your Hub to set it up, or use an app password instead."))
        default:
            return (String(localized: "That didn't work"), SettingsErrorText.describe(e))
        }
    }

    private func readableMessage(_ e: Error) -> String? {
        if case .server(_, _, let m)? = e as? APIError { return SettingsErrorText.readable(m) }
        return nil
    }

    private func discover(prefer: [AccountsAuthMethod]) async {
        let addr = email.trimmingCharacters(in: .whitespaces)
        guard SettingsEmail.isValid(addr) else {
            problem = (String(localized: "Enter a full email address"), String(localized: "For example name@example.com."))
            return
        }
        busy = true
        problem = nil
        defer { busy = false }
        do {
            let d = try await store.api.discoverMailbox(email: addr)
            if let i = d.imap { imap = i }
            if let s = d.smtp { smtp = s }
            username = d.usernameHint ?? d.email
            sessionUrl = d.jmapSessionUrl ?? ""
            if let m = prefer.first(where: { d.authMethods.contains($0) }) { await choose(d, m) }
            else if d.authMethods.count == 1 { await choose(d, d.authMethods[0]) }
            else { step = .method(d) }
        } catch {
            if SettingsErrorText.isHubUnreachable(error) { offlineManual(addr) } else { problem = explain(error) }
        }
    }

    /// The Hub is away: a password mailbox can still be added here (the engine checks it and
    /// passes the sign-in on to the Hub later).
    private func offlineManual(_ address: String) {
        let domain = String(address.split(separator: "@").last ?? "").lowercased()
        if domain == "gmail.com" || domain == "googlemail.com" {
            problem = (String(localized: "Your Hub can't be reached"), String(localized: "Google sign-in needs your Hub to be reachable."))
            return
        }
        imap = AccountsServerConfig(host: "imap.\(domain)", port: 993, security: .tls)
        smtp = AccountsServerConfig(host: "smtp.\(domain)", port: 587, security: .starttls)
        username = address
        advanced = true
        step = .password(AccountsDiscoverResult(email: address, provider: "imap", providerLabel: domain, authMethods: [.password],
                                                help: String(localized: "Your Hub can't be reached, so the server settings couldn't be looked up. Check them below. This Mac connects to the mail server itself and passes the sign-in on to your Hub later.")))
    }

    private func choose(_ d: AccountsDiscoverResult, _ m: AccountsAuthMethod) async {
        problem = nil
        switch m {
        case .password: step = .password(d); return
        case .token: step = .token(d); return
        default: break
        }
        busy = true
        defer { busy = false }
        do {
            if m == .oauth {
                // Like the desktop app: the sign-in runs in the browser and returns to the Hub,
                // which adds the mailbox; it shows up here through sync.
                let known = Set(store.mailboxes.map(\.id))
                let r = try await store.api.mailboxOAuthStart(provider: d.provider == "microsoft" ? "microsoft" : "gmail", loginHint: d.email, mailboxId: reconnectId)
                guard let url = URL(string: r.authUrl) else { throw APIError.decoding("authUrl") }
                step = .browser(d, known: known)
                NSWorkspace.shared.open(url)
            } else if m == .oauthDevice {
                let flow = try await store.api.mailboxDeviceStart(loginHint: d.email, mailboxId: reconnectId)
                deviceStatus = nil
                step = .device(d, flow)
            }
        } catch {
            problem = explain(error)
        }
    }

    private func submitPassword(_ d: AccountsDiscoverResult) async {
        busy = true
        problem = nil
        defer { busy = false }
        do {
            let mb = try await store.api.addMailbox(.password(email: d.email, displayName: displayName, username: username, password: password, imap: imap, smtp: smtp))
            store.noteMailbox(mb)
            step = .done(mb.id)
        } catch {
            problem = explain(error)
            if SettingsErrorText.code(error) == "provider_error" { advanced = true }
        }
    }

    private func submitToken(_ d: AccountsDiscoverResult) async {
        busy = true
        problem = nil
        defer { busy = false }
        do {
            let mb = try await store.api.addMailbox(.jmap(email: d.email, displayName: displayName, sessionUrl: sessionUrl, token: token))
            store.noteMailbox(mb)
            step = .done(mb.id)
        } catch {
            problem = explain(error)
        }
    }

    /// Background work for the current step: wait for the browser sign-in, poll the
    /// Microsoft code, follow the download progress.
    private func watch() async {
        switch step {
        case .browser(let d, let known):
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(3))
                await store.reloadMailboxes()
                if let added = store.mailboxes.first(where: { ($0.email.lowercased() == d.email.lowercased()) && (!known.contains($0.id) || $0.id == reconnectId) && $0.status != .authError }) {
                    if reconnectId == nil || added.id == reconnectId {
                        step = .done(added.id)
                        NSApp.activate()
                        return
                    }
                }
            }
        case .device(_, let f):
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(max(2, f.interval)))
                guard let s = try? await store.api.mailboxDeviceStatus(f.flowId) else { continue }
                switch s.status {
                case "complete":
                    if let mb = s.mailbox { store.noteMailbox(mb); step = .done(mb.id) }
                    return
                case "expired":
                    deviceStatus = String(localized: "The code expired. Start again to get a new one.")
                    return
                case "error":
                    deviceStatus = SettingsErrorText.readable(s.message) ?? String(localized: "Microsoft didn't allow access. Start again to get a new code.")
                    return
                default: continue
                }
            }
        case .done:
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(2))
                await store.reloadMailboxes()
            }
        default: return
        }
    }
}
