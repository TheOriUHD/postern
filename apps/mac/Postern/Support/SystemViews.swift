import AppKit
import PosternKit
import SwiftUI

// MARK: - Sign-in request window

/// The approval prompt for a device that used a "Connect a Device" code. Its own small window,
/// so it appears wherever the user is (mail, Settings, another app via the notification).
struct PairingApprovalWindow: View {
    @Environment(AppSession.self) private var session
    @Environment(\.dismiss) private var dismiss
    @State private var center = PairingCenter.shared

    var body: some View {
        Group {
            if let r = center.queue.first, let api = session.store?.api {
                PairingApprovalView(request: r, api: api) { center.finish(r.claimId) }
                    .id(r.claimId)
            } else {
                Color.clear.frame(width: 1, height: 1)
                    .onAppear { dismiss() }
            }
        }
        .onChange(of: center.queue.isEmpty) { _, empty in if empty { dismiss() } }
    }
}

struct PairingApprovalView: View {
    let request: DevicesPairingRequest
    let api: APIClient
    let done: () -> Void
    @Environment(AppSession.self) private var session
    @State private var needPassword = false
    @State private var password = ""
    @State private var busy = false
    @State private var error: String?
    @State private var result: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            if let result {
                Label(result, systemImage: "checkmark.circle.fill").font(.title3.weight(.semibold)).foregroundStyle(.green)
                HStack { Spacer(); Button("Done", action: done).keyboardShortcut(.defaultAction) }
            } else {
                HStack(alignment: .top, spacing: 12) {
                    Image(nsImage: NSApp.applicationIconImage).resizable().frame(width: 48, height: 48)
                    VStack(alignment: .leading, spacing: 6) {
                        Text("Sign in on \(request.deviceName)?").font(.headline)
                        Text(request.code != nil
                             ? "A device used your code to sign in. Approve only if it's the device you're holding and it shows the same code."
                             : "Someone is using a code from “Connect a Device” to sign in to your account. Approve only if that's you, on a device you're holding.")
                            .font(.callout).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
                    }
                }
                HStack(spacing: 14) {
                    Image(systemName: request.client == "ios" || request.client == "android" ? "iphone" : "laptopcomputer")
                        .font(.title).foregroundStyle(.secondary)
                    VStack(alignment: .leading) {
                        Text(request.deviceName).font(.headline)
                        Text(clientName).foregroundStyle(.secondary)
                    }
                    Spacer()
                    if let c = request.code {
                        VStack(alignment: .trailing) {
                            Text(c).font(.system(.title2, design: .monospaced).weight(.semibold))
                                .accessibilityLabel("Code \(c)")
                            Text("Same code on the device?").font(.caption).foregroundStyle(.secondary)
                        }
                    }
                }
                .padding(12)
                .background(.quaternary.opacity(0.4), in: RoundedRectangle(cornerRadius: 10))
                if needPassword {
                    Text("Your Hub password, to confirm it's you. The new device will be able to use your mailboxes.")
                        .font(.callout).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
                    SecureField("Password", text: $password)
                        .textContentType(.password)
                        .onSubmit { decide(true) }
                        .accessibilityIdentifier("pairing.password")
                }
                if let error {
                    Text(error).font(.callout).foregroundStyle(.red).fixedSize(horizontal: false, vertical: true)
                }
                HStack {
                    Spacer()
                    // Deny takes the keyboard: a key press meant for something else must never approve a device.
                    Button("Deny") { decide(false) }
                        .keyboardShortcut(.cancelAction)
                        .disabled(busy)
                        .accessibilityIdentifier("pairing.deny")
                    Button("Approve") { decide(true) }
                        .disabled(busy || (needPassword && password.isEmpty))
                        .accessibilityIdentifier("pairing.approve")
                }
            }
        }
        .padding(20)
        .frame(width: 440)
    }

    private var clientName: String {
        switch request.client {
        case "ios": "iOS"
        case "android": String(localized: "Android")
        case "desktop": String(localized: "Desktop app")
        default: String(localized: "Web browser")
        }
    }

    private func decide(_ approve: Bool) {
        Task {
            busy = true
            error = nil
            PairingCenter.shared.answering = request.claimId
            defer { busy = false }
            do {
                if approve {
                    // The account key goes along, sealed to the new device: it opens the mail without the password.
                    try await api.approvePairing(request.claimId, password: password.isEmpty ? nil : password, sealedAccountKey: session.sealedAccountKey(for: request))
                } else {
                    try await api.denyPairing(request.claimId)
                }
                result = approve ? String(localized: "\(request.deviceName) is signed in") : String(localized: "Sign-in denied")
                if !approve { done() }
            } catch {
                if approve, SettingsErrorText.code(error) == "reauth_required" {
                    self.error = needPassword && !password.isEmpty ? String(localized: "That password isn't right.") : nil
                    needPassword = true
                    PairingCenter.shared.answering = nil
                    return
                }
                if SettingsErrorText.code(error) == "conflict" {
                    // Someone was quicker on another device.
                    done()
                    return
                }
                self.error = SettingsErrorText.describe(error, fallback: approve ? String(localized: "Couldn't approve the sign-in.") : String(localized: "Couldn't deny the sign-in."))
            }
        }
    }
}

// MARK: - Menu bar extra

/// The menu bar extra's menu: unread count, the newest unread mail, New Message, Open Postern.
struct MenuBarMenu: View {
    @Environment(AppSession.self) private var session
    @State private var system = SystemIntegration.shared

    var body: some View {
        if session.phase == .ready {
            Text(system.inboxUnread == 0 ? String(localized: "No Unread Mail") : system.inboxUnread == 1 ? String(localized: "1 Unread in Inbox") : String(localized: "\(system.inboxUnread) Unread in Inbox"))
            if !system.recent.isEmpty, !(AppLock.shared.enabled && AppLock.shared.locked) {
                Divider()
                ForEach(system.recent) { t in
                    Button {
                        SystemIntegration.shared.showMailWindow()
                        SystemIntegration.shared.open(threadId: t.id, messageIdHeader: nil)
                    } label: {
                        Text("\(t.lastFrom.displayName) — \(t.subject.isEmpty ? String(localized: "(No Subject)") : t.subject)")
                    }
                }
            }
            Divider()
            Button("New Message") {
                NSApp.activate()
                ComposeRouter.shared.open(.new())
            }
            .keyboardShortcut("n")
            Button("Get New Mail") { Task { try? await session.store?.api.checkMail() } }
        } else {
            Text(session.saved == nil ? "Not Signed In" : "Opening Your Mail…")
        }
        Divider()
        Button("Open Postern") { SystemIntegration.shared.showMailWindow() }
        SettingsLink { Text("Settings…") }
            .keyboardShortcut(",")
        Divider()
        Button("Quit Postern") { NSApp.terminate(nil) }
            .keyboardShortcut("q")
    }
}

/// The menu bar icon: an envelope, with the unread count beside it when there is mail.
struct MenuBarLabel: View {
    @State private var system = SystemIntegration.shared

    var body: some View {
        Image(nsImage: Self.image(count: system.inboxUnread))
            .accessibilityLabel(system.inboxUnread > 0 ? "Postern, \(system.inboxUnread) unread" : "Postern")
    }

    /// A template image (the menu bar tints it): the symbol, then the count.
    static func image(count: Int) -> NSImage {
        let symbol = NSImage(systemSymbolName: count > 0 ? "envelope.badge" : "envelope", accessibilityDescription: "Postern")?
            .withSymbolConfiguration(.init(pointSize: 13, weight: .regular)) ?? NSImage()
        let text = count > 0 ? NSAttributedString(string: count > 999 ? "999+" : "\(count)",
                                                  attributes: [.font: NSFont.monospacedDigitSystemFont(ofSize: 12, weight: .medium), .foregroundColor: NSColor.black]) : nil
        let textWidth = text.map { ceil($0.size().width) + 3 } ?? 0
        let size = NSSize(width: ceil(symbol.size.width) + textWidth, height: 16)
        let img = NSImage(size: size, flipped: false) { _ in
            symbol.draw(in: NSRect(x: 0, y: (16 - symbol.size.height) / 2, width: symbol.size.width, height: symbol.size.height))
            if let text {
                let h = text.size().height
                text.draw(at: NSPoint(x: symbol.size.width + 3, y: (16 - h) / 2))
            }
            return true
        }
        img.isTemplate = true
        return img
    }
}
