import PosternKit
import SwiftUI
import UIKit

/// Theme, accent, density and clock: account settings, so they apply on every device.
struct AppearanceSettings: View {
    let model: SettingsModel

    private static let accents = [
        ("Blue", "#3B6CF6"), ("Violet", "#6B4DF2"), ("Red", "#E5484D"), ("Orange", "#F76B15"),
        ("Green", "#30A46C"), ("Teal", "#12A594"), ("Pink", "#D6409F"), ("Graphite", "#646E82"),
    ]

    var body: some View {
        Form {
            Section("Theme") {
                Picker("Theme", selection: model.binding(\.theme, .theme) { .string($0.rawValue) }) {
                    Text("Match system").tag(SettingsAccount.Theme.system)
                    Text("Light").tag(SettingsAccount.Theme.light)
                    Text("Dark").tag(SettingsAccount.Theme.dark)
                }
                .pickerStyle(.inline)
                .labelsHidden()
            }
            Section {
                Flow(spacing: 14) {
                    ForEach(Self.accents, id: \.1) { name, hex in
                        let on = model.account.accent.caseInsensitiveCompare(hex) == .orderedSame
                        Button {
                            model.set(.accent, .string(hex))
                        } label: {
                            Circle()
                                .fill(Color(hex: hex))
                                .frame(width: 36, height: 36)
                                .overlay { if on { Image(systemName: "checkmark").font(.headline).foregroundStyle(.white) } }
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel(name)
                        .accessibilityAddTraits(on ? .isSelected : [])
                    }
                }
                .padding(.vertical, 4)
            } header: {
                Text("Accent color")
            } footer: {
                Text("Theme and accent color apply to Postern on all your devices.")
            }
            Section {
                Picker("List density", selection: model.binding(\.density, .density) { .string($0.rawValue) }) {
                    Text("Comfortable").tag(SettingsAccount.Density.comfortable)
                    Text("Compact").tag(SettingsAccount.Density.compact)
                }
                Picker("Time format", selection: model.binding(\.timeFormat, .timeFormat) { .string($0.rawValue) }) {
                    Text("Match system").tag(SettingsAccount.TimeFormat.system)
                    Text("12-hour").tag(SettingsAccount.TimeFormat.twelve)
                    Text("24-hour").tag(SettingsAccount.TimeFormat.twentyFour)
                }
            } footer: {
                Text("Compact hides pictures and shows one line of preview.")
            }
        }
        .navigationTitle("Appearance")
    }
}

/// Theme and clock for the whole app, sheets and alerts included.
enum Appearance {
    @MainActor
    static func apply(_ settings: AccountSettings) {
        let style: UIUserInterfaceStyle = switch settings.theme {
        case "light": .light
        case "dark": .dark
        default: .unspecified
        }
        for scene in UIApplication.shared.connectedScenes {
            for window in (scene as? UIWindowScene)?.windows ?? [] { window.overrideUserInterfaceStyle = style }
        }
        MailDate.timeFormat = settings.timeFormat
    }
}

struct AccountScreen: View {
    let model: SettingsModel
    let hubURL: URL?
    @Environment(\.openURL) private var openURL
    @State private var user: AccountsUser?
    @State private var name = ""
    @State private var saving = false

    private var changed: Bool {
        let n = name.trimmingCharacters(in: .whitespaces)
        return user != nil && !n.isEmpty && n != user?.name
    }

    var body: some View {
        Form {
            Section("Name") {
                TextField("Name", text: $name)
                    .textContentType(.name)
                    .onSubmit { save() }
                if changed { Button("Save") { save() }.disabled(saving) }
            }
            Section {
                LabeledContent("Email", value: user?.email ?? model.store.user?.email ?? "")
                if let user {
                    LabeledContent("Role", value: user.isAdmin ? "Administrator" : "Member")
                    LabeledContent("Two-step sign-in", value: user.totpEnabled ? "On" : "Off")
                    LabeledContent("Passkeys", value: String(user.passkeyCount))
                }
                if let hubURL {
                    Button("Open the Web App", systemImage: "safari") { openURL(hubURL.appending(path: "settings")) }
                }
            }
        }
        .navigationTitle("Account")
        .task {
            name = model.store.user?.name ?? ""
            guard let session = try? await model.store.api.accountSession() else { return }
            user = session.user
            name = session.user.name
        }
    }

    private func save() {
        guard changed, !saving else { return }
        saving = true
        Task {
            defer { saving = false }
            do {
                user = try await model.store.api.updateAccount(name: name.trimmingCharacters(in: .whitespaces), email: nil, currentPassword: nil)
                await model.store.pull()
                model.report("Name updated")
            } catch {
                model.report("Your name couldn’t be saved: \(error.localizedDescription)")
            }
        }
    }
}

struct SecurityLogScreen: View {
    let model: SettingsModel
    @State private var events: [AccountsSecurityEvent]?
    @State private var problem: String?

    private static let labels = [
        "login": "Signed in", "login_failed": "Sign-in failed", "logout": "Signed out",
        "device_paired": "Device connected", "device_revoked": "Device signed out",
        "password_changed": "Password changed", "totp_enabled": "Two-step sign-in turned on",
        "totp_disabled": "Two-step sign-in turned off", "passkey_added": "Passkey added",
        "passkey_removed": "Passkey removed", "mailbox_added": "Mailbox added",
        "mailbox_removed": "Mailbox removed", "export": "Data exported",
        "vault_access": "Mailbox sign-ins sent to one of your devices",
        "encryption_enabled": "Encryption password turned on",
        "encryption_disabled": "Encryption password turned off",
        "password_recovered": "New password set with the recovery key",
        "recovery_failed": "Failed attempt with a recovery key",
    ]

    var body: some View {
        List(events ?? []) { e in
            VStack(alignment: .leading, spacing: 2) {
                Text(Self.labels[e.kind] ?? "Account activity")
                    .foregroundStyle(e.kind == "login_failed" ? AnyShapeStyle(.red) : AnyShapeStyle(.primary))
                Text([e.at.map(MailDate.long), e.deviceName, e.ip].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · "))
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            }
        }
        .overlay {
            if let problem {
                ContentUnavailableView("The log couldn’t be loaded", systemImage: "exclamationmark.triangle", description: Text(problem))
            } else if events == nil {
                ProgressView()
            } else if events?.isEmpty == true {
                ContentUnavailableView("Nothing yet", systemImage: "lock.shield", description: Text("Sign-ins, new devices and changes to your account show up here."))
            }
        }
        .navigationTitle("Security Log")
        .task { await load() }
        .refreshable { await load() }
    }

    private func load() async {
        do {
            events = try await model.store.api.securityEvents(limit: 100)
            problem = nil
        } catch {
            problem = error.localizedDescription
        }
    }
}

struct AboutScreen: View {
    let model: SettingsModel
    /// nil in the demo.
    let hubURL: URL?
    /// Mail is served by the engine on this device.
    let onDevice: Bool
    @Environment(\.openURL) private var openURL

    private var store: MailStore { model.store }

    private func info(_ key: String) -> String { Bundle.main.object(forInfoDictionaryKey: key) as? String ?? "" }

    var body: some View {
        Form {
            Section {
                LabeledContent("Mail is loaded", value: onDevice ? "On \(EngineHost.thisDevice)" : "Through your Hub")
                if onDevice, !store.hubOnline {
                    LabeledContent("Your Hub", value: "Can’t be reached")
                }
            } header: {
                Text("Your mail")
            } footer: {
                Text(onDevice
                    ? "Mail keeps working when your Hub is away; changes reach it when it’s back."
                    : "Mail needs your Hub to be reachable.")
            }
            Section("Your Hub") {
                LabeledContent("Name", value: store.hub?.name ?? "—")
                LabeledContent("Address", value: hubURL?.host() ?? "Demo")
                LabeledContent("Version", value: store.hub?.version ?? "—")
                if let hubURL { Button("Open Your Hub in a Browser", systemImage: "safari") { openURL(hubURL) } }
            }
            Section("Details") {
                LabeledContent("App version", value: "\(info("CFBundleShortVersionString")) (\(info("CFBundleVersion")))")
                LabeledContent("Connection", value: store.connection == .online ? "Connected" : store.connection == .offline ? "Not connected" : "Connecting…")
            }
        }
        .navigationTitle("About")
    }
}
