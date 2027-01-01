import AuthenticationServices
import OSLog
import PosternKit
import SwiftUI
import UIKit

/// First run: Postern+ (the hosted Hub, signed in through the browser), or the address of the
/// user's own Hub and then that Hub's sign-in page in a browser sheet.
struct WelcomeView: View {
    private static let log = Logger(subsystem: "app.postern", category: "welcome")

    @Binding var pairing: PairingLink?
    @State private var connecting: ConnectSheet.Start?
    @Environment(AppSession.self) private var session
    @Environment(\.webAuthenticationSession) private var webAuth
    @Environment(\.openURL) private var openURL

    @AppStorage("lastHubAddress") private var address = ""
    @State private var step: Step = .idle
    @State private var problem: Problem?
    @FocusState private var fieldFocused: Bool
    /// "Use my own Hub" opened the address form (open from the start for a remembered address).
    @State private var ownHub = false
    /// The Postern+ sign-in while the browser is open (the time limit stops it).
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
        ScrollView {
            VStack(spacing: 20) {
                Image("Logo")
                    .resizable()
                    .frame(width: 96, height: 96)
                    .clipShape(RoundedRectangle(cornerRadius: 22, style: .continuous))
                    .padding(.top, 48)
                    .accessibilityHidden(true)

                VStack(spacing: 8) {
                    Text("Welcome to Postern")
                        .font(.largeTitle.bold())
                    Text("Add your mailboxes once. Have them on every device.")
                        .foregroundStyle(.secondary)
                }
                .multilineTextAlignment(.center)

                plusArea

                HStack(spacing: 12) {
                    VStack { Divider() }
                    Text("or").font(.footnote).foregroundStyle(.secondary)
                    VStack { Divider() }
                }
                .accessibilityHidden(true)

                if ownHub {
                    VStack(spacing: 12) {
                        VStack(alignment: .leading, spacing: 8) {
                            Text("Hub address").font(.subheadline.weight(.medium))
                            TextField("mail.example.com", text: $address)
                                .textContentType(.URL)
                                .keyboardType(.URL)
                                .textInputAutocapitalization(.never)
                                .autocorrectionDisabled()
                                .submitLabel(.go)
                                .focused($fieldFocused)
                                .disabled(step != .idle)
                                .onSubmit(connect)
                                .onChange(of: address) { problem = nil }
                                .padding(14)
                                .background(Color(uiColor: .secondarySystemBackground), in: RoundedRectangle(cornerRadius: 12))
                        }

                        Button(action: connect) {
                            HStack(spacing: 8) {
                                if step == .checking || step == .browser || step == .finishing { ProgressView() }
                                Text(statusText)
                            }
                            .frame(maxWidth: .infinity)
                            .padding(.vertical, 6)
                        }
                        .buttonStyle(.bordered)
                        .disabled(step != .idle || address.trimmingCharacters(in: .whitespaces).isEmpty)
                    }
                    .transition(.slide(from: .top))
                } else {
                    Button {
                        Motion.animate(.snappy) { ownHub = true }
                        fieldFocused = true
                    } label: {
                        Text("Use my own Hub")
                            .frame(maxWidth: .infinity)
                            .padding(.vertical, 6)
                    }
                    .buttonStyle(.bordered)
                    .disabled(step != .idle)
                }

                HStack(spacing: 24) {
                    Button("Scan QR Code", systemImage: "qrcode.viewfinder") { connecting = .scan }
                    Button("Try the Demo", systemImage: "play.circle") { Task { await Demo.start(session) } }
                }
                .font(.subheadline.weight(.medium))
                .disabled(step != .idle)

                if let problem {
                    VStack(alignment: .leading, spacing: 4) {
                        Label(problem.title, systemImage: "exclamationmark.circle.fill")
                            .font(.subheadline.weight(.semibold))
                            .foregroundStyle(.orange)
                        Text(problem.detail)
                            .font(.subheadline)
                            .foregroundStyle(.secondary)
                        if let url = problem.openHub {
                            Button("Open \(url.host() ?? "Hub") in your browser") { openURL(url) }
                                .font(.subheadline)
                        }
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                } else {
                    Text("Your mail is fetched directly by this device. The Hub keeps your accounts and settings in step across your devices.")
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                        .multilineTextAlignment(.center)
                }
            }
            .frame(maxWidth: 420)
            .padding(.horizontal, 24)
            .frame(maxWidth: .infinity)
        }
        .scrollDismissesKeyboard(.interactively)
        .sheet(item: $connecting) { ConnectSheet(start: $0) }
        .onChange(of: pairing, initial: true) {
            guard let link = pairing else { return }
            pairing = nil
            connecting = .link(link)
        }
        .onAppear {
            if !address.isEmpty { ownHub = true }
            if case .signedOut(let notice?) = session.phase {
                problem = Problem(title: String(localized: "Signed out"), detail: notice)
            }
            #if DEBUG
            // Simulator checks: start the sign-in without typing the address.
            if let hub = ProcessInfo.processInfo.environment["POSTERN_DEV_HUB"] { address = hub }
            #endif
        }
    }

    /// Postern+ first: the hosted Hub, signed in through the browser.
    private var plusArea: some View {
        VStack(spacing: 12) {
            VStack(spacing: 4) {
                PlusWordmark(size: 28, weight: .bold)
                Text("We host your Hub. Sign in with your browser.")
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                    .multilineTextAlignment(.center)
            }
            Button(action: continueWithPlus) {
                HStack(spacing: 8) {
                    if step == .plusBrowser || step == .plusFinishing { ProgressView().tint(.white) }
                    Text(plusButtonText)
                }
                .frame(maxWidth: .infinity)
                .padding(.vertical, 6)
            }
            .buttonStyle(.borderedProminent)
            .disabled(step != .idle)
        }
        .padding(.top, 8)
    }

    private var plusButtonText: LocalizedStringKey {
        switch step {
        case .plusBrowser: "Waiting for you to sign in in your browser…"
        case .plusFinishing: "Setting up your mail…"
        default: "Continue with Postern+"
        }
    }

    private var statusText: String {
        switch step {
        case .idle, .plusBrowser, .plusFinishing: String(localized: "Sign In")
        case .checking: String(localized: "Looking for your Hub…")
        case .browser: String(localized: "Waiting for you to sign in…")
        case .finishing: String(localized: "Setting up your mail…")
        }
    }

    private func continueWithPlus() {
        guard step == .idle else { return }
        problem = nil
        fieldFocused = false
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
        // The browser gets 15 minutes; then the sign-in stops with a message.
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

    private func connect() {
        guard step == .idle else { return }
        guard let hub = HubSignIn.normalizeHubAddress(address) else {
            problem = Problem(title: String(localized: "That isn’t a Hub address"),
                              detail: String(localized: "Enter the address you open your Hub at, like mail.example.com. It must use HTTPS."))
            return
        }
        problem = nil
        fieldFocused = false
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
        do {
            let url = HubSignIn.loginURL(hub: hub, pkce: pkce, deviceName: DeviceName.current, deviceKey: session.deviceKeyForSignIn())
            let callback = try await webAuth.authenticate(using: url, callbackURLScheme: HubSignIn.callbackScheme, preferredBrowserSession: .ephemeral)
            switch HubSignIn.parseRedirect(callback, expectedState: pkce.state) {
            case .code(let code, let edgeHeaders):
                step = .finishing
                let auth = try await HubSignIn.exchange(hub: hub, code: code, verifier: pkce.verifier, edgeHeaders: edgeHeaders)
                try await session.signedIn(hub: hub, auth: auth, edgeHeaders: auth.edgeHeaders ?? edgeHeaders, hubName: hubName)
            case .denied:
                problem = Problem(title: String(localized: "Sign-in cancelled"), detail: String(localized: "You didn’t allow Postern on this device. Sign in again whenever you like."))
            case .stateMismatch:
                problem = Problem(title: String(localized: "Sign-in didn’t finish"), detail: String(localized: "The answer from the sign-in page didn’t match this request. Try again."))
            case .invalid(let message):
                problem = Problem(title: String(localized: "Sign-in didn’t finish"), detail: message ?? String(localized: "The sign-in page sent an incomplete answer. Try again."))
            }
        } catch let e as ASWebAuthenticationSessionError where e.code == .canceledLogin {
        } catch {
            step = .idle
            problem = Problem(title: String(localized: "Sign-in didn’t finish"), detail: error.localizedDescription)
        }
    }
}
