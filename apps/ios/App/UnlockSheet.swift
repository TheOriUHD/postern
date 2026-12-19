import PosternKit
import SwiftUI

/// Zero-access: the Hub keeps the mail encrypted after a restart until a device unlocks it, and
/// this device has no key to do it by itself (signed in with a passkey, or the password changed
/// elsewhere). The password stays on this device: the engine derives the keys here.
struct UnlockSheet: View {
    let store: MailStore
    @Environment(AppSession.self) private var session
    @State private var password = ""
    @State private var busy = false
    @State private var problem: String?
    @FocusState private var focused: Bool

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    SecureField("Password", text: $password)
                        .textContentType(.password)
                        .focused($focused)
                        .submitLabel(.go)
                        .onSubmit(unlock)
                } footer: {
                    Text("Your Hub restarted and keeps your mail locked with your password. Enter your password to unlock your mail. Postern then keeps a key on this device, so it unlocks your mail by itself next time.")
                }
                if let problem {
                    Label(problem, systemImage: "exclamationmark.circle").foregroundStyle(.red)
                }
            }
            .disabled(busy)
            .overlay { if busy { ProgressView().controlSize(.large) } }
            .navigationTitle("Unlock Your Mail")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Not Now") { store.unlockPromptHidden = true }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("Unlock", action: unlock).disabled(busy || password.isEmpty)
                }
            }
        }
        .presentationDetents([.medium, .large])
        .interactiveDismissDisabled(busy)
        .onAppear { focused = true }
    }

    private func unlock() {
        guard !password.isEmpty, !busy else { return }
        Task {
            busy = true
            problem = nil
            defer { busy = false }
            do {
                try await session.unlock(password: password)
                password = ""
            } catch let e as APIError where e.status == 403 {
                problem = String(localized: "That password doesn’t unlock your mail. Try again.")
                password = ""
            } catch {
                problem = SettingsErrorText.describe(error, fallback: String(localized: "Couldn’t unlock your mail. Try again."))
            }
        }
    }
}
