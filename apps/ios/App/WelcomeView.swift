import AuthenticationServices
import PosternKit
import SwiftUI
import UIKit

/// First run: the Hub's address, then the Hub's own sign-in page in a browser sheet.
struct WelcomeView: View {
    @Binding var pairing: PairingLink?
    @State private var connecting: ConnectSheet.Start?
    @Environment(AppSession.self) private var session
    @Environment(\.webAuthenticationSession) private var webAuth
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
                        if step != .idle { ProgressView().tint(.white) }
                        Text(statusText)
                    }
                    .frame(maxWidth: .infinity)
                    .padding(.vertical, 6)
                }
                .buttonStyle(.borderedProminent)
                .disabled(step != .idle || address.trimmingCharacters(in: .whitespaces).isEmpty)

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
            if case .signedOut(let notice?) = session.phase {
                problem = Problem(title: String(localized: "Signed out"), detail: notice)
            }
            #if DEBUG
            // Simulator checks: start the sign-in without typing the address.
            if let hub = ProcessInfo.processInfo.environment["POSTERN_DEV_HUB"] { address = hub }
            #endif
        }
    }

    private var statusText: String {
        switch step {
        case .idle: String(localized: "Sign In")
        case .checking: String(localized: "Looking for your Hub…")
        case .browser: String(localized: "Waiting for you to sign in…")
        case .finishing: String(localized: "Setting up your mail…")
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
        } catch {
            problem = Problem(title: String(localized: "Couldn’t reach \(hub.host() ?? String(localized: "the Hub"))"), detail: error.localizedDescription)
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
