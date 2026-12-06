import PosternKit
import SwiftUI

/// Postern ▸ Settings…: this Mac's connection to its Hub.
struct SettingsView: View {
    @Environment(AppSession.self) private var session
    @State private var confirmSignOut = false
    @State private var engine = EngineHost.status()

    var body: some View {
        Form {
            Section("Hub") {
                LabeledContent("Address", value: session.saved?.hubURL ?? "—")
                if let name = session.store?.hub?.name ?? session.saved?.hubName {
                    LabeledContent("Name", value: name)
                }
                if let email = session.store?.user?.email ?? session.saved?.userEmail {
                    LabeledContent("Signed in as", value: email)
                }
                if let device = session.store?.device?.name {
                    LabeledContent("This Mac", value: device)
                }
            }
            Section("Mail engine") {
                LabeledContent("Status", value: engineText)
                if let v = session.store?.hub?.engineVersion {
                    LabeledContent("Version", value: v)
                }
                if let n = session.store?.pendingChanges, n > 0 {
                    LabeledContent("Changes waiting for the Hub", value: "\(n)")
                }
            }
            Section {
                HStack {
                    Text("Signing out removes this Mac from your Hub and deletes the mail stored on it.")
                        .font(.callout)
                        .foregroundStyle(.secondary)
                    Spacer()
                    Button("Sign Out…", role: .destructive) { confirmSignOut = true }
                        .disabled(session.saved == nil)
                }
            }
        }
        .formStyle(.grouped)
        .frame(width: 480)
        .fixedSize(horizontal: false, vertical: true)
        .task {
            while !Task.isCancelled {
                engine = EngineHost.status()
                try? await Task.sleep(for: .seconds(2))
            }
        }
        .confirmationDialog("Sign out of your Hub on this Mac?", isPresented: $confirmSignOut) {
            Button("Sign Out", role: .destructive) { Task { await session.signOut() } }
        } message: {
            Text("Mail stored on this Mac is deleted. Your mail stays on your mail servers and your settings stay on your Hub.")
        }
    }

    private var engineText: String {
        if engine.running {
            return engine.hubOnline ? String(localized: "Running, connected to the Hub") : String(localized: "Running, Hub unreachable")
        }
        if engine.signedOut { return String(localized: "Signed out by the Hub") }
        return engine.error.map { String(localized: "Stopped (\($0))") } ?? String(localized: "Stopped")
    }
}
