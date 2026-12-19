import AuthenticationServices
import PosternKit
import SwiftUI

/// First run: the Hub's address, then the Hub's own sign-in page in a browser sheet.
struct WelcomeView: View {
    @Environment(AppSession.self) private var session
    @Environment(\.webAuthenticationSession) private var webAuth
    @Environment(\.openWindow) private var openWindow
    @Environment(\.dismissWindow) private var dismissWindow
    @Environment(\.openURL) private var openURL

    @AppStorage("lastHubAddress") private var address = ""
    @State private var step: Step = .idle
    @State private var problem: Problem?
    @FocusState private var fieldFocused: Bool

    enum Step: Equatable { case idle, checking, browser, finishing }

    struct Problem: Equatable {
        var title: String
        var detail: String
        var openHub: URL?
    }

    var body: some View {
        VStack(spacing: 0) {
            Image(nsImage: NSApp.applicationIconImage)
                .resizable()
                .frame(width: 96, height: 96)
                .padding(.top, 36)
                .accessibilityHidden(true)

            Text("Welcome to Postern")
                .font(.largeTitle.weight(.semibold))
                .padding(.top, 14)
            Text("Connect this Mac to your Postern Hub. Your mailboxes, settings and Spaces come with it.")
                .multilineTextAlignment(.center)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
                .padding(.top, 6)
                .padding(.horizontal, 44)

            VStack(alignment: .leading, spacing: 6) {
                Text("Hub address")
                    .font(.callout.weight(.medium))
                TextField("mail.example.com", text: $address)
                    .textFieldStyle(.roundedBorder)
                    .controlSize(.large)
                    .textContentType(.URL)
                    .autocorrectionDisabled()
                    .focused($fieldFocused)
                    .disabled(step != .idle)
                    .onSubmit(connect)
                    .onChange(of: address) { problem = nil }
            }
            .padding(.horizontal, 56)
            .padding(.top, 26)

            problemView
                .frame(minHeight: 64, alignment: .top)
                .padding(.horizontal, 56)
                .padding(.top, 10)

            Spacer(minLength: 0)

            HStack {
                if step != .idle {
                    ProgressView().controlSize(.small)
                    Text(statusText)
                        .foregroundStyle(.secondary)
                        .font(.callout)
                }
                Spacer()
                Button(action: connect) {
                    Text("Sign In…").frame(minWidth: 80)
                }
                .keyboardShortcut(.defaultAction)
                .controlSize(.large)
                .disabled(step != .idle || address.trimmingCharacters(in: .whitespaces).isEmpty)
            }
            .padding(.horizontal, 24)
            .padding(.vertical, 18)
            .background(.bar)
        }
        .frame(width: 500, height: 520)
        .onAppear {
            fieldFocused = true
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
        case .finishing: String(localized: "Setting up your mail…")
        }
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
        } catch let e as APIError {
            if case .server(let status, _, _) = e, status == 404 {
                problem = Problem(title: String(localized: "No Postern Hub at this address"), detail: String(localized: "Check the address and try again."))
            } else {
                problem = Problem(title: String(localized: "Couldn’t reach \(hub.host() ?? String(localized: "the Hub"))"), detail: e.localizedDescription)
            }
            return
        } catch {
            problem = Problem(title: String(localized: "Couldn’t reach \(hub.host() ?? String(localized: "the Hub"))"), detail: error.localizedDescription)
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
