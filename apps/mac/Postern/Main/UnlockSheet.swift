import AppKit
import PosternKit
import SwiftUI

/// Zero-access: the Hub keeps the mail encrypted after a restart until a device unlocks it, and
/// this Mac has no key to do it by itself (signed in with a passkey, or the password changed
/// elsewhere). The password stays on this Mac: the engine derives the keys here.
struct UnlockSheet: View {
    let store: MailStore
    @Environment(AppSession.self) private var session
    @State private var password = ""
    @State private var busy = false
    @State private var error: String?
    @FocusState private var focused: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            HStack(alignment: .top, spacing: 12) {
                Image(nsImage: NSApp.applicationIconImage).resizable().frame(width: 48, height: 48)
                VStack(alignment: .leading, spacing: 6) {
                    Text("Unlock Your Mail").font(.headline)
                    Text("Your Hub restarted and keeps your mail locked with your password. Enter your password to unlock your mail. This Mac then keeps a key, so it unlocks your mail by itself next time.")
                        .font(.callout).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
                }
            }
            SecureField("Password", text: $password)
                .textContentType(.password)
                .focused($focused)
                .onSubmit(unlock)
                .disabled(busy)
                .accessibilityIdentifier("unlock.password")
            if let error {
                Text(error).font(.callout).foregroundStyle(.red).fixedSize(horizontal: false, vertical: true)
            }
            HStack {
                if busy { ProgressView().controlSize(.small) }
                Spacer()
                Button("Not Now") { store.unlockPromptHidden = true }
                    .keyboardShortcut(.cancelAction)
                Button("Unlock", action: unlock)
                    .keyboardShortcut(.defaultAction)
                    .disabled(busy || password.isEmpty)
                    .accessibilityIdentifier("unlock.submit")
            }
        }
        .padding(20)
        .frame(width: 440)
        .onAppear { focused = true }
    }

    private func unlock() {
        guard !password.isEmpty, !busy else { return }
        Task {
            busy = true
            error = nil
            defer { busy = false }
            do {
                try await session.unlock(password: password)
                password = ""
            } catch let e as APIError where e.status == 403 {
                error = String(localized: "That password doesn’t unlock your mail. Try again.")
                password = ""
            } catch {
                self.error = SettingsErrorText.describe(error, fallback: String(localized: "Couldn’t unlock your mail. Try again."))
            }
        }
    }
}
