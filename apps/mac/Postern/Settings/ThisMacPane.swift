import PosternKit
import ServiceManagement
import SwiftUI

/// This Mac's connection to its Hub: address, engine, sign out (the original Settings view).
struct ThisMacPane: View {
    @Environment(AppSession.self) private var session
    @State private var confirmSignOut = false
    @State private var engine = EngineHost.status()
    @State private var openAtLogin = SMAppService.mainApp.status == .enabled
    @State private var loginNote: String?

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
            Section {
                Toggle(isOn: Binding(get: { openAtLogin }, set: setOpenAtLogin)) {
                    Text("Open at login")
                    Text(loginNote ?? "Postern starts when you log in, so mail and notifications arrive right away.")
                }
            } header: {
                Text("Startup")
            } footer: {
                Text("Spelling and grammar checking follow Edit ▸ Spelling and Grammar, like in every Mac app.").foregroundStyle(.secondary)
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

    /// Login items through SMAppService (works in the sandbox; macOS may ask in System Settings).
    private func setOpenAtLogin(_ on: Bool) {
        do {
            if on { try SMAppService.mainApp.register() } else { try SMAppService.mainApp.unregister() }
            loginNote = SMAppService.mainApp.status == .requiresApproval
                ? "Allow Postern in System Settings ▸ General ▸ Login Items to finish." : nil
        } catch {
            loginNote = "macOS didn't allow this: \(error.localizedDescription)"
        }
        openAtLogin = SMAppService.mainApp.status == .enabled || SMAppService.mainApp.status == .requiresApproval
    }

    private var engineText: String {
        if engine.running {
            return engine.hubOnline ? String(localized: "Running, connected to the Hub") : String(localized: "Running, Hub unreachable")
        }
        if engine.signedOut { return String(localized: "Signed out by the Hub") }
        return engine.error.map { String(localized: "Stopped (\($0))") } ?? String(localized: "Stopped")
    }
}
