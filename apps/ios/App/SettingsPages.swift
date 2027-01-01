import PosternKit
import SwiftUI
import UIKit

/// Theme, accent, density and clock: account settings, so they apply on every device.
struct AppearanceSettings: View {
    let model: SettingsModel
    @AppStorage(ReadingHeader.key) private var readingHeader = ReadingHeader.scrolls

    private static let accents = [
        (String(localized: "Blue"), "#3B6CF6"), (String(localized: "Violet"), "#6B4DF2"), (String(localized: "Red"), "#E5484D"), (String(localized: "Orange"), "#F76B15"),
        (String(localized: "Green"), "#30A46C"), (String(localized: "Teal"), "#12A594"), (String(localized: "Pink"), "#D6409F"), (String(localized: "Graphite"), "#646E82"),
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
                HStack(spacing: 0) {
                    ForEach(Self.accents, id: \.1) { name, hex in
                        if hex != Self.accents.first?.1 { Spacer(minLength: 4) }
                        let on = model.account.accent.caseInsensitiveCompare(hex) == .orderedSame
                        Button {
                            model.set(.accent, .string(hex))
                        } label: {
                            Circle()
                                .fill(Color(hex: hex))
                                .frame(width: 30, height: 30)
                                .overlay { if on { Image(systemName: "checkmark").font(.subheadline.weight(.bold)).foregroundStyle(.white) } }
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel(name)
                        .accessibilityAddTraits(on ? .isSelected : [])
                    }
                }
                .frame(maxWidth: 420)
                .padding(.vertical, 4)
            } header: {
                Text("Accent color")
            } footer: {
                Text("Theme and accent color apply to Postern on all your devices.")
            }
            Section {
                ReadingBarPicker()
            } header: {
                Text("Buttons Below a Message")
            } footer: {
                Text("Archive, Trash, Move, Snooze and Reply. This choice is for this device.")
            }
            Section {
                ChoiceRow("Above the message", selection: $readingHeader) {
                    ForEach(ReadingHeader.allCases) { Text($0.title).tag($0) }
                }
            } footer: {
                Text("What stays in view while you scroll a message. This choice is for this device.")
            }
            Section {
                ChoiceRow("List density", selection: model.binding(\.density, .density) { .string($0.rawValue) }) {
                    Text("Comfortable").tag(SettingsAccount.Density.comfortable)
                    Text("Compact").tag(SettingsAccount.Density.compact)
                }
                ChoiceRow("Time format", selection: model.binding(\.timeFormat, .timeFormat) { .string($0.rawValue) }) {
                    Text("Match system").tag(SettingsAccount.TimeFormat.system)
                    Text("12-hour").tag(SettingsAccount.TimeFormat.twelve)
                    Text("24-hour").tag(SettingsAccount.TimeFormat.twentyFour)
                }
            } footer: {
                Text("Compact hides pictures and shows one line of preview.")
            }
            Section {
                if ColumnList.available, model.store.has("listColumns") {
                    ChoiceRow("Mail list", selection: model.binding(\.listLayout, .listLayout) { .string($0.rawValue) }) {
                        Text("Rows").tag(ListLayout.rows)
                        Text("Columns").tag(ListLayout.columns)
                    }
                    if model.account.listLayout == .columns {
                        ChoiceRow("Reading pane", selection: model.binding(\.readingPane, .readingPane) { .string($0.rawValue) }) {
                            Text("Right").tag(SettingsAccount.ReadingPane.right)
                            Text("Bottom").tag(SettingsAccount.ReadingPane.bottom)
                            Text("Off").tag(SettingsAccount.ReadingPane.off)
                        }
                    }
                }
                Toggle("Group messages into conversations", isOn: model.binding(\.conversationView, .conversationView) { .bool($0) })
                Toggle("Group by date", isOn: model.binding(\.dateGroups, .dateGroups) { .bool($0) })
                ChoiceRow("Preview lines", selection: model.binding(\.previewLines, .previewLines) { .number(Double($0)) }) {
                    Text("None").tag(0)
                    ForEach(1...3, id: \.self) { n in Text(verbatim: "\(n)").tag(n) }
                }
                Toggle("Sender pictures", isOn: model.binding(\.showAvatars, .showAvatars) { .bool($0) })
            } header: {
                Text("Message List")
            } footer: {
                if model.store.has("listPower") {
                    Text("Turn off conversations to list every message on its own; opening one still shows the whole conversation. Date headings such as Today and Yesterday show when the list is sorted by date.")
                } else {
                    Text("Listing every message on its own needs a newer Hub. Date headings such as Today and Yesterday show when the list is sorted by date.")
                }
            }
        }
        .navigationTitle("Appearance")
        .navigationBarTitleDisplayMode(.inline)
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
                    LabeledContent("Role", value: user.isAdmin ? String(localized: "Administrator") : String(localized: "Member"))
                    LabeledContent("Two-step sign-in", value: user.totpEnabled ? String(localized: "On") : String(localized: "Off"))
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
                model.report(String(localized: "Name updated"))
            } catch {
                model.report(String(localized: "Your name couldn’t be saved: \(error.localizedDescription)"))
            }
        }
    }
}

struct SecurityLogScreen: View {
    let model: SettingsModel
    @State private var events: [AccountsSecurityEvent]?
    @State private var problem: String?

    private static let labels = [
        "login": String(localized: "Signed in"), "login_failed": String(localized: "Sign-in failed"), "logout": String(localized: "Signed out"),
        "device_paired": String(localized: "Device connected"), "device_revoked": String(localized: "Device signed out"),
        "password_changed": String(localized: "Password changed"), "totp_enabled": String(localized: "Two-step sign-in turned on"),
        "totp_disabled": String(localized: "Two-step sign-in turned off"), "passkey_added": String(localized: "Passkey added"),
        "passkey_removed": String(localized: "Passkey removed"), "mailbox_added": String(localized: "Mailbox added"),
        "mailbox_removed": String(localized: "Mailbox removed"), "export": String(localized: "Data exported"),
        "vault_access": String(localized: "Mailbox sign-ins sent to one of your devices"),
        "encryption_enabled": String(localized: "Encryption password turned on"),
        "encryption_disabled": String(localized: "Encryption password turned off"),
        "password_recovered": String(localized: "New password set with the recovery key"),
        "recovery_failed": String(localized: "Failed attempt with a recovery key"),
    ]

    var body: some View {
        List(events ?? []) { e in
            VStack(alignment: .leading, spacing: 2) {
                Text(Self.labels[e.kind] ?? String(localized: "Account activity"))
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
                LabeledContent("Mail is loaded", value: onDevice ? String(localized: "On this device") : String(localized: "Through your Hub"))
                if onDevice, !store.hubOnline {
                    LabeledContent("Your Hub", value: String(localized: "Can’t be reached"))
                }
            } header: {
                Text("Your mail")
            } footer: {
                Text(onDevice
                    ? "Mail keeps working when your Hub is away; changes reach it when it’s back."
                    : "Mail needs your Hub to be reachable.")
            }
            Section("Your Hub") {
                LabeledContent("Name") {
                    if store.hub?.name == "Postern+" { PlusWordmark(weight: .regular) } else { Text(store.hub?.name ?? "—") }
                }
                LabeledContent("Address", value: hubURL?.host() ?? String(localized: "Demo"))
                LabeledContent("Version", value: store.hub?.version ?? "—")
                if let hubURL { Button("Open Your Hub in a Browser", systemImage: "safari") { openURL(hubURL) } }
            }
            Section("Details") {
                LabeledContent("App version", value: "\(info("CFBundleShortVersionString")) (\(info("CFBundleVersion")))")
                LabeledContent("Connection", value: store.connection == .online ? String(localized: "Connected") : store.connection == .offline ? String(localized: "Not connected") : String(localized: "Connecting…"))
            }
        }
        .navigationTitle("About")
    }
}
