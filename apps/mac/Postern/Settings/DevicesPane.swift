import PosternKit
import SwiftUI

/// Every device signed in to the account: rename, sign out, connect a new one (web Devices).
struct DevicesPane: View {
    @Environment(SettingsStore.self) private var store
    @State private var devices: SettingsLoad<[DevicesDevice]> = .loading
    @State private var renaming: DevicesDevice?
    @State private var newName = ""
    @State private var revoking: DevicesDevice?
    @State private var pairing = false
    @State private var action = SettingsAction()

    var body: some View {
        Form {
            Section {
                HStack(alignment: .center, spacing: 16) {
                    VStack(alignment: .leading, spacing: 2) {
                        Text("Connect a device")
                        Text("Sign in on your phone or another computer with a code or QR code, no password needed.")
                            .font(.callout)
                            .foregroundStyle(.secondary)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                    Spacer(minLength: 0)
                    Button("Connect a Device…") { pairing = true }
                }
            }

            Section {
                switch devices {
                case .loading: SettingsPaneLoading()
                case .failed(let m): SettingsLoadFailed(message: m) { await load() }
                case .loaded(let list):
                    ForEach(DevicesDevice.sorted(list, current: store.device?.id)) { d in
                        row(d)
                    }
                }
                SettingsFieldError(message: action.error)
            } header: {
                Text("Signed-in devices")
            } footer: {
                Text("Signing a device out removes its access at once. It needs a new sign-in to come back.").foregroundStyle(.secondary)
            }

        }
        .formStyle(.grouped)
        .task { await load() }
        // A sign-in was approved or denied in the approval window: show the new list.
        .onChange(of: PairingCenter.shared.revision) { _, _ in Task { await load() } }
        .sheet(isPresented: $pairing, onDismiss: { Task { await load() } }) { PairDeviceSheet() }
        .sheet(item: $renaming) { d in
            VStack(alignment: .leading, spacing: 14) {
                Text("Rename device").font(.headline)
                TextField("Name", text: $newName).onSubmit { rename(d) }
                HStack {
                    Spacer()
                    Button("Cancel", role: .cancel) { renaming = nil }.keyboardShortcut(.cancelAction)
                    Button("Rename") { rename(d) }.keyboardShortcut(.defaultAction)
                        .disabled(newName.trimmingCharacters(in: .whitespaces).isEmpty)
                }
            }
            .padding(20).frame(width: 340)
        }
        .confirmationDialog("Sign out \(revoking?.name ?? "")?", isPresented: Binding(get: { revoking != nil }, set: { if !$0 { revoking = nil } }), presenting: revoking) { d in
            Button("Sign Out", role: .destructive) {
                action.run(fallback: String(localized: "That device is still signed in. Try again.")) {
                    try await store.api.revokeDevice(d.id)
                    await load()
                }
            }
        } message: { _ in
            Text("It loses access to your mail on this Hub right away.")
        }
    }

    private func row(_ d: DevicesDevice) -> some View {
        HStack(spacing: 12) {
            Image(systemName: icon(d))
                .font(.title3)
                .foregroundStyle(.secondary)
                .frame(width: 28)
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 6) {
                    Text(d.name)
                    if d.current { SettingsChip(text: String(localized: "This Mac"), tint: .brand) }
                }
                Text(detail(d)).font(.caption).foregroundStyle(.secondary)
            }
            Spacer()
            Menu {
                Button("Rename…") { newName = d.name; renaming = d }
                if !d.current {
                    Divider()
                    Button("Sign Out…", role: .destructive) { revoking = d }
                }
            } label: {
                Image(systemName: "ellipsis.circle")
            }
            .menuStyle(.borderlessButton)
            .menuIndicator(.hidden)
            .fixedSize()
            .help("Rename or sign out")
        }
        .padding(.vertical, 2)
    }

    private func icon(_ d: DevicesDevice) -> String {
        switch d.client {
        case "ios": "iphone"
        case "android": "smartphone"
        case "watchos": "applewatch"
        case "desktop": "laptopcomputer"
        default: "globe"
        }
    }

    private func detail(_ d: DevicesDevice) -> String {
        var parts: [String] = []
        let kind = switch d.client {
        case "ios": String(localized: "iOS app")
        case "android": String(localized: "Android app")
        case "watchos": String(localized: "Apple Watch")
        case "desktop": String(localized: "Desktop app")
        default: String(localized: "Web browser")
        }
        parts.append(kind)
        if let p = d.shownPlatform { parts.append(p) }
        parts.append(d.current ? String(localized: "Active now") : String(localized: "Last seen \(SettingsDate.relative(d.lastSeenAt))"))
        if let ip = d.lastIp, !ip.isEmpty { parts.append(ip) }
        if d.pushEnabled { parts.append(String(localized: "Notifications on")) }
        return parts.joined(separator: " · ")
    }

    private func load() async {
        do { devices = .loaded(try await store.api.devices()) } catch { devices = .failed(SettingsErrorText.describe(error)) }
    }

    private func rename(_ d: DevicesDevice) {
        let n = newName.trimmingCharacters(in: .whitespaces)
        guard !n.isEmpty else { return }
        renaming = nil
        action.run(fallback: String(localized: "The device wasn't renamed. Try again.")) {
            _ = try await store.api.renameDevice(d.id, name: n)
            await load()
        }
    }
}

/// "Connect a device": a one-time code and QR code. When the other device uses it, this sheet
/// closes and the app-wide approval window asks (PairingCenter; web PairDeviceDialog +
/// PairingApprovals). `approval` stays for a request handed in directly.
struct PairDeviceSheet: View {
    @Environment(SettingsStore.self) private var store
    @Environment(AppSession.self) private var session
    @Environment(\.dismiss) private var dismiss
    @State private var code: SettingsLoad<DevicesPairingCode> = .loading
    @State private var attempt = 0
    @State private var now = Date()
    @State private var request: DevicesPairingRequest?
    @State private var needPassword = false
    @State private var password = ""
    @State private var decision = SettingsAction()
    @State private var result: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 16) {
            if let result {
                Label(result, systemImage: "checkmark.circle.fill").font(.title3.weight(.semibold)).foregroundStyle(.green)
                HStack { Spacer(); Button("Done") { dismiss() }.keyboardShortcut(.defaultAction) }
            } else if let request {
                approval(request)
            } else {
                codeView
            }
        }
        .padding(22)
        .frame(width: 520)
        .task(id: attempt) { await makeCode() }
        .task {
            while !Task.isCancelled {
                now = Date()
                try? await Task.sleep(for: .seconds(1))
            }
        }
        // The code was used: the app-wide prompt (its own window) takes over, as on the web.
        .onChange(of: PairingCenter.shared.queue.isEmpty) { _, empty in if !empty { dismiss() } }
    }

    @ViewBuilder private var codeView: some View {
        Text("Connect a device").font(.title3.weight(.semibold))
        Text("Scan this with the Postern app on your phone, or open the link on another computer. Postern then asks you to approve the sign-in.")
            .foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
        switch code {
        case .loading:
            SettingsPaneLoading().frame(height: 200)
        case .failed(let m):
            SettingsErrorBanner(message: String(localized: "Couldn't create a code. \(m)"))
            HStack { Spacer(); Button("Try Again") { attempt += 1 } }
        case .loaded(let c):
            let left = max(0, Int(c.expiresAt.timeIntervalSince(now).rounded()))
            HStack(alignment: .top, spacing: 20) {
                if left > 0 {
                    SettingsQRView(text: c.qr, size: 180)
                } else {
                    Text("This code has expired")
                        .foregroundStyle(.secondary)
                        .frame(width: 200, height: 200)
                        .background(.quaternary.opacity(0.4), in: RoundedRectangle(cornerRadius: 10))
                }
                VStack(alignment: .leading, spacing: 10) {
                    Text("Code").font(.caption).foregroundStyle(.secondary)
                    Text(c.code).font(.system(size: 26, weight: .semibold, design: .monospaced)).textSelection(.enabled)
                    Text(left > 0 ? String(localized: "Works for another \(left / 60):\(String(format: "%02d", left % 60))") : String(localized: "Get a new code to continue."))
                        .font(.callout).foregroundStyle(.secondary).monospacedDigit()
                    if left > 0 { SettingsCopyButton(text: c.url, label: String(localized: "Copy Link")) }
                    Button { attempt += 1 } label: { Label("New Code", systemImage: "arrow.clockwise") }
                    Spacer(minLength: 0)
                    HStack(spacing: 6) {
                        ProgressView().controlSize(.mini)
                        Text("Waiting for the other device…").font(.caption).foregroundStyle(.secondary)
                    }
                    .opacity(left > 0 ? 1 : 0)
                }
            }
        }
        HStack { Spacer(); Button("Done") { dismiss() }.keyboardShortcut(.cancelAction) }
    }

    @ViewBuilder private func approval(_ r: DevicesPairingRequest) -> some View {
        Text("Sign in on \(r.deviceName)?").font(.title3.weight(.semibold))
        Text(r.code != nil
             ? "A device used your code to sign in. Approve only if it's the device you're holding and it shows the same code."
             : "Someone is using a code from “Connect a device” to sign in to your account. Approve only if that's you, on a device you're holding.")
            .foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
        HStack(spacing: 14) {
            Image(systemName: r.client == "ios" || r.client == "android" ? "iphone" : "laptopcomputer").font(.largeTitle).foregroundStyle(.secondary)
            VStack(alignment: .leading) {
                Text(r.deviceName).font(.headline)
                Text(r.client == "ios" ? "iOS" : r.client == "android" ? "Android" : r.client == "desktop" ? "Desktop app" : "Web browser")
                    .foregroundStyle(.secondary)
            }
            Spacer()
            if let c = r.code {
                VStack(alignment: .trailing) {
                    Text(c).font(.system(.title2, design: .monospaced).weight(.semibold))
                    Text("Same code on the device?").font(.caption).foregroundStyle(.secondary)
                }
            }
        }
        .padding(14)
        .background(.quaternary.opacity(0.4), in: RoundedRectangle(cornerRadius: 10))
        if needPassword {
            Text("Enter your password to let a new device in. It will be able to use your mailboxes.")
                .font(.callout).foregroundStyle(.secondary)
            SecureField("Password", text: $password).textContentType(.password)
        }
        SettingsFieldError(message: decision.error)
        HStack {
            Spacer()
            // Deny takes the default: a key press meant for something else must never approve a device.
            Button("Deny") { decide(false, r) }.keyboardShortcut(.cancelAction).disabled(decision.busy)
            Button("Approve") { decide(true, r) }.disabled(decision.busy || (needPassword && password.isEmpty))
        }
    }

    private func makeCode() async {
        code = .loading
        do { code = .loaded(try await store.api.createPairingCode()) } catch { code = .failed(SettingsErrorText.describe(error)) }
    }

    private func decide(_ approve: Bool, _ r: DevicesPairingRequest) {
        Task {
            decision.busy = true
            decision.error = nil
            defer { decision.busy = false }
            do {
                if approve {
                    try await store.api.approvePairing(r.claimId, password: password.isEmpty ? nil : password, sealedAccountKey: session.sealedAccountKey(for: r))
                } else {
                    try await store.api.denyPairing(r.claimId)
                }
                result = approve ? String(localized: "\(r.deviceName) is signed in") : String(localized: "Sign-in denied")
                request = nil
            } catch {
                if approve, SettingsErrorText.code(error) == "reauth_required" {
                    decision.error = needPassword && !password.isEmpty ? String(localized: "That password isn't right.") : nil
                    needPassword = true
                    return
                }
                decision.error = SettingsErrorText.describe(error, fallback: approve ? String(localized: "Couldn't approve the sign-in.") : String(localized: "Couldn't deny the sign-in."))
            }
        }
    }
}
