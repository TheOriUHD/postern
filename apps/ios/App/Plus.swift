import PosternKit
import SwiftUI

// Postern+ (the hosted Hub): the wordmark, the sign-in's words and the Account section.

/// "Postern" in the title font with a yellow "+" (no space). Read as "Postern+".
struct PlusWordmark: View {
    var size: CGFloat = 17
    var weight: Font.Weight = .bold
    @Environment(\.colorScheme) private var scheme

    static func plusColor(_ scheme: ColorScheme) -> Color {
        scheme == .dark ? Color(hex: "#F5C518") : Color(hex: "#B38600")
    }

    var body: some View {
        Text(text)
            .font(.system(size: size, weight: weight))
            .accessibilityLabel(Text(verbatim: "Postern+"))
    }

    private var text: AttributedString {
        var plus = AttributedString("+")
        plus.foregroundColor = Self.plusColor(scheme)
        return AttributedString("Postern") + plus
    }
}

/// Set when the Postern+ sign-in ran out of time (the browser sheet is then closed by cancelling).
@MainActor
final class TimeoutFlag {
    private(set) var value = false
    func set() { value = true }
}

/// What a Postern+ sign-in that didn't finish says.
enum PlusCopy {
    static func problem(_ failure: PlusSignIn.Failure) -> (title: String, detail: String) {
        let unfinished = String(localized: "Sign-in didn’t finish")
        switch failure {
        case .denied:
            return (String(localized: "Sign-in cancelled"), String(localized: "You didn’t allow Postern on this device. Sign in again whenever you like."))
        case .stateMismatch:
            return (unfinished, String(localized: "The answer from the browser didn’t match this request. Try again."))
        case .badHub:
            return (unfinished, String(localized: "The sign-in pointed to an unknown Hub. Try again."))
        case .expired:
            return (unfinished, String(localized: "This sign-in has expired. Start again from the app."))
        case .offline:
            return (String(localized: "Couldn’t reach Postern+"), String(localized: "Check your internet connection and try again."))
        case .other(let message):
            return (unfinished, message ?? String(localized: "The sign-in page sent an incomplete answer. Try again."))
        }
    }

    static var timedOut: (title: String, detail: String) {
        (String(localized: "Sign-in didn’t finish"), String(localized: "The browser didn’t answer in time. Try again."))
    }

    static func statusText(_ s: PlusStatus) -> String {
        switch s.status {
        case .trial:
            if let d = s.trialEndsAt { return String(localized: "Free trial until \(PlusSignIn.formatDate(d))") }
            return String(localized: "Active")
        case .active:
            if let d = s.periodEndsAt { return String(localized: "Active, renews on \(PlusSignIn.formatDate(d))") }
            return String(localized: "Active")
        case .pastDue:
            return String(localized: "Payment due")
        case .canceled:
            if let d = s.periodEndsAt { return String(localized: "Ends on \(PlusSignIn.formatDate(d))") }
            return String(localized: "Canceled")
        case .readOnly:
            return String(localized: "Read-only")
        }
    }
}

/// Settings ▸ Postern+: the plan, managing it in the browser, and deleting the account (owner)
/// or leaving the family plan (member). Shown only on a Postern+ Hub.
struct PlusAccountSection: View {
    let status: PlusStatus
    @Environment(AppSession.self) private var session
    @Environment(\.openURL) private var openURL
    @Environment(\.dismiss) private var dismiss
    @State private var deletion: PlusAccountDeletion?
    @State private var confirming = false
    @State private var showingStepUp = false
    @State private var finished: Date?
    @State private var failure: String?

    private var member: Bool { status.role == .member }

    var body: some View {
        Section {
            if status.free != true {
                LabeledContent {
                    Text(verbatim: status.plan.displayName)
                } label: {
                    Text("Plan")
                }
            }
            // While it's free the status only matters when syncing is paused.
            if status.free != true || status.status == .readOnly {
                LabeledContent {
                    Text(PlusCopy.statusText(status))
                        .foregroundStyle(status.status == .pastDue || status.status == .readOnly ? AnyShapeStyle(.orange) : AnyShapeStyle(.secondary))
                } label: {
                    Text("Status")
                }
            }
            if member {
                Label("Member of a family plan", systemImage: "person.2")
                    .foregroundStyle(.secondary)
            }
            Button {
                openURL(status.portal)
            } label: {
                Label("Manage account", systemImage: "arrow.up.forward.app")
            }
            Button(role: .destructive) {
                confirming = true
            } label: {
                Text(member ? LocalizedStringKey("Leave family plan") : "Delete account")
            }
            .disabled(deletion?.step == .working)
        } header: {
            PlusWordmark(size: 15, weight: .semibold)
                .textCase(nil)
        } footer: {
            VStack(alignment: .leading, spacing: 6) {
                if status.status == .readOnly {
                    Text("Syncing is paused. Manage your account to continue.")
                }
                Text("Opens your Postern+ account in the browser.")
            }
        }
        .alert(Text(member ? LocalizedStringKey("Leave the family plan?") : "Delete your Postern+ account?"), isPresented: $confirming) {
            Button(member ? LocalizedStringKey("Leave") : "Delete account", role: .destructive) { start() }
            Button("Cancel", role: .cancel) {}
        } message: {
            if member {
                Text("Your user on this Hub is deleted with its mailboxes and settings. The rest of the family keeps using Postern+. Your mail at your providers isn’t touched.")
            } else {
                Text("Your Hub stops right away. Your mailboxes, settings and the mail stored on it are deleted, and backups are erased within 30 days. Family members lose access too. Your mail at your providers, like Gmail, isn’t touched.")
            }
        }
        .sheet(isPresented: $showingStepUp, onDismiss: {
            if case .stepUp = deletion?.step { deletion?.reset() }
        }) {
            if let deletion {
                PlusStepUpSheet(deletion: deletion) { openURL(deletion.browserURL) }
            }
        }
        .onChange(of: deletion?.step) { _, step in
            switch step {
            case .stepUp: showingStepUp = true
            case .done(let date):
                showingStepUp = false
                finished = date
            case .failed(let message):
                showingStepUp = false
                failure = message
                deletion?.reset()
            default: break
            }
        }
        .alert(Text(member ? LocalizedStringKey("You left the family plan") : "Account deleted"), isPresented: Binding(get: { finished != nil }, set: { if !$0 { signOut() } })) {
            Button("OK") { signOut() }
        } message: {
            if let finished {
                let date = PlusSignIn.formatDate(finished)
                if member {
                    Text("Your user is deleted by \(date). You’re now signed out.")
                } else {
                    Text("Your Hub has stopped and everything is deleted by \(date). We’ve emailed you a confirmation. You’re now signed out.")
                }
            }
        }
        .alert("Couldn’t delete your account", isPresented: Binding(get: { failure != nil }, set: { if !$0 { failure = nil } })) {
            Button("OK", role: .cancel) { failure = nil }
        } message: {
            Text(failure ?? "")
        }
    }

    private func start() {
        guard let api = session.hubClient() else { return }
        let d = PlusAccountDeletion(status: status, api: api)
        deletion = d
        Task { await d.start() }
    }

    /// The account is gone on the Hub: sign this device out as on a normal sign-out.
    private func signOut() {
        guard finished != nil else { return }
        finished = nil
        dismiss()
        DraftSafe.standard.removeAll()
        UserDefaults.standard.removeObject(forKey: SearchSuggestionList.recentKey)
        Task { await session.signOut() }
    }
}

/// "Confirm it's you": the password, a 2FA code, or the browser.
private struct PlusStepUpSheet: View {
    let deletion: PlusAccountDeletion
    let openBrowser: () -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var secret = ""
    @FocusState private var focused: Bool

    private var proof: PlusAccountDeletion.Proof {
        if case .stepUp(let p) = deletion.step { return p }
        return lastProof
    }
    @State private var lastProof: PlusAccountDeletion.Proof = .password
    private var working: Bool { deletion.step == .working }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    switch proof {
                    case .password:
                        SecureField("Password", text: $secret)
                            .textContentType(.password)
                            .focused($focused)
                            .submitLabel(.go)
                            .onSubmit(confirm)
                    case .code:
                        TextField("2FA code", text: $secret)
                            .textContentType(.oneTimeCode)
                            .keyboardType(.numberPad)
                            .focused($focused)
                    case .browserOnly:
                        EmptyView()
                    }
                } header: {
                    Text(explanation)
                        .textCase(nil)
                        .font(.body)
                        .foregroundStyle(.primary)
                        .padding(.bottom, 4)
                } footer: {
                    if let message = deletion.stepUpMessage, proof != .browserOnly {
                        Text(message).foregroundStyle(.red)
                    }
                }
                if proof != .password {
                    Section {
                        Button {
                            openBrowser()
                            deletion.reset()
                            dismiss()
                        } label: {
                            Label("Continue in browser", systemImage: "safari")
                        }
                    }
                }
            }
            .navigationTitle("Confirm it’s you")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") {
                        deletion.reset()
                        dismiss()
                    }
                }
                if proof != .browserOnly {
                    ToolbarItem(placement: .confirmationAction) {
                        if working {
                            ProgressView()
                        } else {
                            Button("Confirm", action: confirm)
                                .disabled(secret.trimmingCharacters(in: .whitespaces).isEmpty)
                        }
                    }
                }
            }
        }
        .presentationDetents([.medium])
        .interactiveDismissDisabled(working)
        .onAppear {
            if case .stepUp(let p) = deletion.step { lastProof = p }
            focused = true
        }
        .onChange(of: deletion.step) { _, step in
            if case .stepUp(let p) = step {
                if p != lastProof { secret = "" }
                lastProof = p
            }
        }
    }

    private var explanation: LocalizedStringKey {
        switch proof {
        case .password: "Enter your password to continue."
        case .code: "Enter a code from your authenticator app, or finish in your browser."
        case .browserOnly: "Finish deleting your account in your browser."
        }
    }

    private func confirm() {
        let value = secret.trimmingCharacters(in: .whitespaces)
        guard !value.isEmpty, !working else { return }
        Task {
            if proof == .password { await deletion.confirm(password: secret) } else { await deletion.confirm(code: value) }
        }
    }
}
