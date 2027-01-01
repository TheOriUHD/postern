import AuthenticationServices
import OSLog
import PosternKit
import SwiftUI

/// First run: Postern+ (the hosted Hub, signed in through the browser), or the address of the
/// user's own Hub and then that Hub's sign-in page in a browser sheet.
struct WelcomeView: View {
    private static let log = Logger(subsystem: "app.postern", category: "welcome")

    @Environment(AppSession.self) private var session
    @Environment(\.webAuthenticationSession) private var webAuth
    @Environment(\.openWindow) private var openWindow
    @Environment(\.dismissWindow) private var dismissWindow
    @Environment(\.openURL) private var openURL

    @AppStorage("lastHubAddress") private var address = ""
    @State private var step: Step = .idle
    @State private var problem: Problem?
    @FocusState private var fieldFocused: Bool
    /// "Use my own Hub" opened the address form (open from the start for a remembered address).
    @State private var ownHub = false
    /// The Postern+ sign-in while the browser is open (Cancel and the time limit stop it).
    @State private var plusTask: Task<Void, Never>?

    enum Step: Equatable { case idle, checking, browser, finishing, plusBrowser, plusFinishing }

    /// The browser gets this long to come back with the Postern+ sign-in.
    static let plusTimeout: Duration = .seconds(15 * 60)

    struct Problem: Equatable {
        var title: String
        var detail: String
        var openHub: URL?
    }

    var body: some View {
        VStack(spacing: 0) {
            Image(nsImage: NSApp.applicationIconImage)
                .resizable()
                .frame(width: 84, height: 84)
                .padding(.top, 30)
                .accessibilityHidden(true)

            Text("Welcome to Postern")
                .font(.largeTitle.weight(.semibold))
                .padding(.top, 10)
            Text("Connect this Mac to your Postern Hub. Your mailboxes, settings and Spaces come with it.")
                .multilineTextAlignment(.center)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
                .padding(.top, 6)
                .padding(.horizontal, 44)

            VStack(spacing: 10) {
                VStack(spacing: 3) {
                    PlusWordmark(size: 24, weight: .bold)
                    Text("We host your Hub. Sign in with your browser.")
                        .font(.callout)
                        .foregroundStyle(.secondary)
                        .multilineTextAlignment(.center)
                }
                Button(action: continueWithPlus) {
                    Text("Continue with Postern+").frame(maxWidth: .infinity)
                }
                .buttonStyle(.borderedProminent)
                .controlSize(.large)
                .keyboardShortcut(ownHub ? nil : .defaultAction)
                .disabled(step != .idle)
            }
            .padding(.horizontal, 56)
            .padding(.top, 22)

            HStack(spacing: 10) {
                VStack { Divider() }
                Text("or").font(.callout).foregroundStyle(.secondary)
                VStack { Divider() }
            }
            .accessibilityHidden(true)
            .padding(.horizontal, 56)
            .padding(.vertical, 14)

            Group {
                if ownHub {
                    VStack(alignment: .leading, spacing: 6) {
                        Text("Hub address")
                            .font(.callout.weight(.medium))
                        HStack(spacing: 8) {
                            TextField("mail.example.com", text: $address)
                                .textFieldStyle(.roundedBorder)
                                .controlSize(.large)
                                .textContentType(.URL)
                                .autocorrectionDisabled()
                                .focused($fieldFocused)
                                .disabled(step != .idle)
                                .onSubmit(connect)
                                .onChange(of: address) { problem = nil }
                            Button(action: connect) {
                                Text("Sign In…").frame(minWidth: 70)
                            }
                            .keyboardShortcut(.defaultAction)
                            .controlSize(.large)
                            .disabled(step != .idle || address.trimmingCharacters(in: .whitespaces).isEmpty)
                        }
                    }
                } else {
                    Button {
                        ownHub = true
                        Task { fieldFocused = true }
                    } label: {
                        Text("Use my own Hub").frame(maxWidth: .infinity)
                    }
                    .controlSize(.large)
                    .disabled(step != .idle)
                }
            }
            .padding(.horizontal, 56)

            problemView
                .frame(minHeight: 64, alignment: .top)
                .padding(.horizontal, 56)
                .padding(.top, 12)

            Spacer(minLength: 0)

            HStack {
                if step != .idle {
                    ProgressView().controlSize(.small)
                    Text(statusText)
                        .foregroundStyle(.secondary)
                        .font(.callout)
                }
                Spacer()
                if step == .plusBrowser {
                    Button("Cancel") { plusTask?.cancel() }
                        .controlSize(.large)
                }
            }
            .frame(minHeight: 28)
            .padding(.horizontal, 24)
            .padding(.vertical, 14)
            .background(.bar)
        }
        .frame(width: 500, height: 600)
        .onAppear {
            if !address.isEmpty {
                ownHub = true
                fieldFocused = true
            }
            if case .signedOut(let notice?) = session.phase {
                problem = Problem(title: String(localized: "Signed out"), detail: notice)
            }
        }
    }

    private var statusText: String {
        switch step {
        case .idle: ""
        case .checking: String(localized: "Looking for your Hub…")
        case .browser: String(localized: "Waiting for you to sign in…")
        case .finishing, .plusFinishing: String(localized: "Setting up your mail…")
        case .plusBrowser: String(localized: "Waiting for you to sign in in your browser…")
        }
    }

    private func continueWithPlus() {
        guard step == .idle else { return }
        problem = nil
        step = .plusBrowser
        plusTask = Task {
            await signInWithPlus()
            plusTask = nil
        }
    }

    /// Postern+: the portal signs the user in (or up) in the browser and hands over to their Hub,
    /// which answers with `postern://plus-callback`; then the same exchange as the Hub's own sign-in.
    private func signInWithPlus() async {
        defer { if step != .plusFinishing || session.saved == nil { step = .idle } }
        let pkce = HubSignIn.PKCE.make()
        let portal = PlusSignIn.portal
        let url = PlusSignIn.connectURL(portal: portal, deviceName: DeviceName.current, pkce: pkce,
                                        publicKey: session.deviceKeyForSignIn()?.publicKeyBase64URL)
        let outer = plusTask
        let timedOut = TimeoutFlag()
        let timer = Task {
            try? await Task.sleep(for: Self.plusTimeout)
            guard !Task.isCancelled else { return }
            timedOut.set()
            outer?.cancel()
        }
        defer { timer.cancel() }
        do {
            // Not ephemeral: the browser's own Postern+ sign-in is used again.
            let callback = try await webAuth.authenticate(using: url, callbackURLScheme: PlusSignIn.callbackScheme, preferredBrowserSession: .shared)
            try await PlusSignIn.finish(callback: callback, pkce: pkce, portal: portal, session: session) { step = .plusFinishing }
            openWindow(id: WindowID.main)
            dismissWindow(id: WindowID.welcome)
        } catch let e as ASWebAuthenticationSessionError where e.code == .canceledLogin {
            if timedOut.value { show(PlusCopy.timedOut) }
        } catch let failure as PlusSignIn.Failure {
            show(PlusCopy.problem(failure))
        } catch {
            if timedOut.value { show(PlusCopy.timedOut) }
            else if !(error is CancellationError) { show((String(localized: "Sign-in didn’t finish"), error.localizedDescription)) }
        }
    }

    private func show(_ p: (title: String, detail: String)) {
        problem = Problem(title: p.title, detail: p.detail)
    }

    @ViewBuilder
    private var problemView: some View {
        if let problem {
            HStack(alignment: .top, spacing: 8) {
                Image(systemName: "exclamationmark.circle.fill")
                    .foregroundStyle(.orange)
                VStack(alignment: .leading, spacing: 2) {
                    Text(problem.title).font(.callout.weight(.semibold))
                    Text(problem.detail)
                        .font(.callout)
                        .foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                    if let url = problem.openHub {
                        Button("Open \(url.host() ?? "Hub") in Your Browser") { openURL(url) }
                            .buttonStyle(.link)
                            .font(.callout)
                            .padding(.top, 2)
                    }
                }
                Spacer(minLength: 0)
            }
        } else {
            Text("Mail is fetched directly by this Mac. The Hub keeps your accounts and settings in sync across your devices.")
                .font(.callout)
                .foregroundStyle(.tertiary)
                .fixedSize(horizontal: false, vertical: true)
        }
    }

    private func connect() {
        guard step == .idle else { return }
        guard let hub = HubSignIn.normalizeHubAddress(address) else {
            problem = Problem(title: String(localized: "That isn’t a Hub address"),
                              detail: String(localized: "Enter the address you open your Hub at, like mail.example.com. It must use HTTPS."))
            return
        }
        problem = nil
        Task { await signIn(hub) }
    }

    private func signIn(_ hub: URL) async {
        step = .checking
        defer { if step != .finishing { step = .idle } }

        // Is there a Hub at this address? A Hub behind Cloudflare Access answers with its
        // gateway's sign-in page instead; the browser sign-in handles that.
        var hubName: String?
        do {
            let info = try await APIClient(baseURL: hub, token: nil).info()
            if info.mode == "engine" {
                problem = Problem(title: String(localized: "That’s a Postern app, not a Hub"), detail: String(localized: "Enter the address of your Hub."))
                return
            }
            if info.setupRequired {
                problem = Problem(title: String(localized: "This Hub isn’t set up yet"),
                                  detail: String(localized: "Create the first account in your browser, then come back and sign in."), openHub: hub)
                return
            }
            hubName = info.name
        } catch APIError.gateway {
        } catch APIError.transport(let why) {
            Self.log.info("hub check: \(why, privacy: .public)")
            problem = Problem(title: String(localized: "Couldn’t reach \(hub.host() ?? String(localized: "the Hub"))"),
                              detail: String(localized: "Check the address and your connection, then try again."))
            return
        } catch APIError.server(let status, _, _) where status >= 500 {
            problem = Problem(title: String(localized: "Couldn’t reach \(hub.host() ?? String(localized: "the Hub"))"),
                              detail: String(localized: "Your Hub isn't answering. Try again in a moment."))
            return
        } catch {
            // A web page, a 404 or something else that isn't a Hub's answer.
            Self.log.info("hub check: \(String(describing: error), privacy: .public)")
            problem = Problem(title: String(localized: "There is no Postern Hub at this address"),
                              detail: String(localized: "Checked \(hub.absoluteString). A Hub address looks like mail.example.com."))
            return
        }

        step = .browser
        let pkce = HubSignIn.PKCE.make()
        let url = HubSignIn.loginURL(hub: hub, pkce: pkce, deviceName: DeviceName.current, deviceKey: session.deviceKeyForSignIn())
        let callback: URL
        do {
            callback = try await webAuth.authenticate(using: url, callbackURLScheme: HubSignIn.callbackScheme, preferredBrowserSession: .ephemeral)
        } catch let e as ASWebAuthenticationSessionError where e.code == .canceledLogin {
            return
        } catch {
            problem = Problem(title: String(localized: "Couldn’t open the sign-in page"), detail: error.localizedDescription)
            return
        }

        switch HubSignIn.parseRedirect(callback, expectedState: pkce.state) {
        case .denied:
            problem = Problem(title: String(localized: "Sign-in cancelled"), detail: String(localized: "You didn’t allow Postern on this Mac. Sign in again whenever you like."))
        case .stateMismatch:
            problem = Problem(title: String(localized: "Couldn’t finish signing in"), detail: String(localized: "The answer from the sign-in page didn’t match this request. Try again."))
        case .invalid(let message):
            problem = Problem(title: String(localized: "Couldn’t finish signing in"), detail: message ?? String(localized: "The sign-in page sent an incomplete answer. Try again."))
        case .code(let code, let edge):
            step = .finishing
            do {
                let auth = try await HubSignIn.exchange(hub: hub, code: code, verifier: pkce.verifier, edgeHeaders: edge)
                try await session.signedIn(hub: hub, auth: auth, edgeHeaders: auth.edgeHeaders ?? edge, hubName: hubName)
                openWindow(id: WindowID.main)
                dismissWindow(id: WindowID.welcome)
            } catch {
                step = .idle
                problem = Problem(title: String(localized: "Couldn’t finish signing in"), detail: error.localizedDescription)
            }
        }
    }
}
