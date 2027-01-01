import AppKit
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
    @AppStorage(SystemIntegration.dockBadgeKey) private var dockBadge = "inbox"
    @AppStorage(SystemIntegration.menuBarKey) private var menuBarExtra = false
    @AppStorage(QuickComposeHotKey.enabledKey) private var quickCompose = false
    @State private var combo = QuickComposeHotKey.combo
    @State private var recording = false
    @State private var hotKeyNote: String?
    @State private var lock = AppLock.shared
    @State private var lockNote: String?
    @AppStorage(AppLock.afterKey) private var lockAfter = AppLock.defaultAfter
    @Environment(SettingsStore.self) private var settings

    var body: some View {
        Form {
            Section("Hub") {
                LabeledContent("Address", value: session.saved?.hubURL ?? "—")
                if let name = session.store?.hub?.name ?? session.saved?.hubName {
                    LabeledContent("Name") {
                        if name == "Postern+" { PlusWordmark(weight: .regular) } else { Text(name) }
                    }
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
                    Text(loginNote ?? String(localized: "Postern starts when you log in, so mail and notifications arrive right away."))
                }
            } header: {
                Text("Startup")
            } footer: {
                Text("Spelling and grammar checking follow Edit ▸ Spelling and Grammar, like in every Mac app.").foregroundStyle(.secondary)
            }
            Section {
                Picker(selection: $dockBadge) {
                    Text("Unread in Inbox").tag("inbox")
                    Text("Off").tag("off")
                } label: {
                    Text("Dock badge")
                    Text("The number on Postern's icon in the Dock.")
                }
                Toggle(isOn: $menuBarExtra) {
                    Text("Show in the menu bar")
                    Text("Unread count, the newest mail and New Message, from the menu bar.")
                }
                .accessibilityIdentifier("thisMac.menuBar")
                Toggle(isOn: $quickCompose) {
                    Text("Quick compose shortcut")
                    Text(hotKeyNote ?? String(localized: "Press \(combo.display) in any app to write a new message."))
                }
                .accessibilityIdentifier("thisMac.quickCompose")
                if quickCompose {
                    LabeledContent("Shortcut") {
                        HotKeyRecorder(combo: $combo, recording: $recording)
                    }
                }
                SpotlightSettingsRow()
            } header: {
                Text("On this Mac")
            }
            .onChange(of: combo) { _, c in
                QuickComposeHotKey.combo = c
                QuickComposeHotKey.shared.apply()
                hotKeyNote = QuickComposeHotKey.shared.failure
            }
            .onChange(of: quickCompose) { _, _ in
                QuickComposeHotKey.shared.apply()
                hotKeyNote = QuickComposeHotKey.shared.failure
            }
            if !session.isDemo {
                Section {
                    Toggle(isOn: Binding(get: { lock.enabled }, set: setLock)) {
                        Text("App Lock")
                        Text(lockNote ?? (lock.biometry == .touchID
                            ? String(localized: "Touch ID or your Mac's password before Postern shows your mail.")
                            : String(localized: "Your Mac's password before Postern shows your mail.")))
                    }
                    .accessibilityIdentifier("thisMac.appLock")
                    if lock.enabled {
                        Picker("Lock", selection: $lockAfter) {
                            ForEach(AppLock.afterChoices, id: \.self) { s in Text(AppLock.afterTitle(s)).tag(s) }
                        }
                        .accessibilityIdentifier("thisMac.appLockAfter")
                    }
                } header: {
                    Text("Privacy")
                } footer: {
                    Text("Postern also locks when your screen locks or your Mac sleeps, and with Postern ▸ Lock Postern.").foregroundStyle(.secondary)
                }
            }
            #if POSTERN_UPDATER
            UpdateSettingsSection(updater: AppUpdates.shared)
            #endif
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
            Button("Sign Out", role: .destructive) { DraftSafe.standard.removeAll(); Task { await session.signOut() } }
        } message: {
            Text("Mail stored on this Mac is deleted. Your mail stays on your mail servers and your settings stay on your Hub.")
        }
    }

    private func setLock(_ on: Bool) {
        Task {
            guard await AppLock.shared.change(to: on) else {
                lockNote = String(localized: "App Lock wasn't changed.")
                return
            }
            lockNote = nil
            await settings.setDevice("appLock", .bool(on))
        }
    }

    /// Login items through SMAppService (works in the sandbox; macOS may ask in System Settings).
    private func setOpenAtLogin(_ on: Bool) {
        do {
            if on { try SMAppService.mainApp.register() } else { try SMAppService.mainApp.unregister() }
            loginNote = SMAppService.mainApp.status == .requiresApproval
                ? String(localized: "Allow Postern in System Settings ▸ General ▸ Login Items to finish.") : nil
        } catch {
            loginNote = String(localized: "macOS didn't allow this: \(error.localizedDescription)")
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

/// Records a global shortcut: click, then press the keys (⌘, ⌃ or ⌥ plus a key). Esc cancels.
struct HotKeyRecorder: View {
    @Binding var combo: QuickComposeHotKey.Combo
    @Binding var recording: Bool
    @State private var monitor: Any?
    @State private var hint: String?

    var body: some View {
        HStack(spacing: 8) {
            Button {
                recording ? stop() : start()
            } label: {
                Text(recording ? String(localized: "Type the Shortcut…") : combo.display)
                    .font(.system(.body, design: .rounded).weight(.medium))
                    .frame(minWidth: 110)
            }
            .accessibilityIdentifier("thisMac.quickComposeRecorder")
            .accessibilityLabel(recording ? "Type the shortcut" : "Shortcut \(combo.display). Click to change.")
            if combo != .default {
                Button("Reset") { combo = .default }.buttonStyle(.link)
            }
            if let hint { Text(hint).font(.caption).foregroundStyle(.red) }
        }
        .onDisappear(perform: stop)
    }

    private func start() {
        recording = true
        hint = nil
        monitor = NSEvent.addLocalMonitorForEvents(matching: .keyDown) { e in
            if e.keyCode == 53 { // Esc
                stop()
                return nil
            }
            let flags = e.modifierFlags.intersection([.command, .option, .control, .shift])
            let key = (e.charactersIgnoringModifiers ?? "").uppercased()
            let c = QuickComposeHotKey.Combo(keyCode: UInt32(e.keyCode), modifiers: flags.rawValue, key: key.isEmpty ? "?" : key)
            if c.isAcceptable {
                combo = c
                stop()
            } else {
                hint = String(localized: "Use ⌘, ⌃ or ⌥ with a key.")
            }
            return nil
        }
    }

    private func stop() {
        recording = false
        if let monitor { NSEvent.removeMonitor(monitor) }
        monitor = nil
    }
}
