#if POSTERN_UPDATER
import AppKit
import PosternKit
import SwiftUI

// The self-updater's UI in the Developer ID build (PosternKit/Sources/Updater.swift has the
// rest): Postern ▸ Check for Updates…, a small Software Update window, the Updates section in
// Settings ▸ This Mac, and a line at the bottom of the sidebar when an update is ready.
// Not compiled into the App Store build (POSTERN_UPDATER is off in Release).

@MainActor
enum AppUpdates {
    static let shared = Updater()
    static let windowID = "updates"
}

/// Postern ▸ Check for Updates… (and Restart to Update when one is ready).
struct UpdateCommands: Commands {
    let updater: Updater
    @Environment(\.openWindow) private var openWindow

    var body: some Commands {
        CommandGroup(after: .appInfo) {
            Button("Check for Updates…") {
                openWindow(id: AppUpdates.windowID)
                Task { await updater.check(userInitiated: true) }
            }
            .disabled(updater.isBusy)
            if let v = updater.readyVersion {
                Button("Restart to Update to \(v)") { updater.restartToUpdate() }
            }
        }
    }
}

/// The Software Update window.
struct UpdateWindow: View {
    let updater: Updater

    var body: some View {
        HStack(alignment: .top, spacing: 16) {
            Image(nsImage: NSApp.applicationIconImage)
                .resizable()
                .frame(width: 64, height: 64)
            VStack(alignment: .leading, spacing: 10) {
                Text("Postern \(updater.currentVersion)").font(.headline)
                UpdateStatusView(updater: updater)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .padding(20)
        .frame(width: 440)
        .fixedSize(horizontal: false, vertical: true)
    }
}

/// What the updater is doing, in one or two lines, with the one button that fits.
struct UpdateStatusView: View {
    let updater: Updater

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            switch updater.state {
            case .idle:
                Text(updater.checkedAt == nil ? "Not checked yet." : "You have the newest version.")
                if let at = updater.checkedAt {
                    Text("Checked \(at.formatted(.relative(presentation: .named))).")
                        .font(.callout).foregroundStyle(.secondary)
                }
                button("Check Now") { await updater.check(userInitiated: true) }
            case .checking:
                HStack(spacing: 8) {
                    ProgressView().controlSize(.small)
                    Text("Checking for updates…")
                }
            case .available(let v):
                Text("Postern \(v) is available.")
                if let why = updater.manualReason {
                    Text(why).font(.callout).foregroundStyle(.secondary)
                }
                notesLink
                button("Download Disk Image") {
                    await updater.downloadDiskImage { NSWorkspace.shared.activateFileViewerSelecting([$0]) }
                }
            case .downloading(let v, let fraction):
                Text("Downloading Postern \(v)…")
                ProgressView(value: fraction ?? 0).frame(maxWidth: 260)
            case .ready(let v):
                Text("Postern \(v) is ready. It installs when you quit Postern.")
                notesLink
                Button("Restart to Update") { updater.restartToUpdate() }
                    .keyboardShortcut(.defaultAction)
            case .saved(let v, let file):
                Text("The disk image of Postern \(v) is in your Downloads folder. Open it and drag Postern to Applications.")
                Button("Show in Finder") { NSWorkspace.shared.activateFileViewerSelecting([file]) }
            case .failed(let message):
                Text(message).foregroundStyle(.secondary)
                button("Try Again") { await updater.check(userInitiated: true) }
            }
        }
        .textSelection(.enabled)
    }

    @ViewBuilder private var notesLink: some View {
        if let notes = updater.notes {
            Link("What's new", destination: notes).font(.callout)
        }
    }

    private func button(_ title: LocalizedStringKey, action: @escaping @MainActor () async -> Void) -> some View {
        Button(title) { Task { await action() } }
            .disabled(updater.isBusy)
    }
}

/// Settings ▸ This Mac ▸ Updates.
struct UpdateSettingsSection: View {
    @Bindable var updater: Updater

    var body: some View {
        Section {
            Toggle(isOn: $updater.automatic) {
                Text("Check for updates automatically")
                Text("At start and every 30 minutes. Updates download in the background and install when you quit Postern.")
            }
            .accessibilityIdentifier("thisMac.updates.automatic")
            Picker(selection: $updater.channel) {
                Text("Stable").tag(UpdateChannel.stable)
                Text("Beta").tag(UpdateChannel.beta)
            } label: {
                Text("Channel")
                Text("Beta gets new versions earlier, and they may have more bugs.")
            }
            .accessibilityIdentifier("thisMac.updates.channel")
            LabeledContent("Version", value: updater.currentVersion)
            UpdateStatusView(updater: updater)
        } header: {
            Text("Updates")
        }
    }
}

/// A line at the bottom of the sidebar while an update waits.
struct UpdateSidebarNotice: View {
    let updater: Updater

    var body: some View {
        if case .ready(let v) = updater.state {
            HStack(spacing: 6) {
                Image(systemName: "arrow.down.circle.fill").foregroundStyle(.tint)
                Text("Postern \(v) is ready").lineLimit(1)
                Spacer(minLength: 4)
                Button("Restart") { updater.restartToUpdate() }
                    .controlSize(.small)
                    .accessibilityIdentifier("sidebar.restartToUpdate")
            }
            .font(.callout)
            .foregroundStyle(.secondary)
            .padding(.horizontal, 14)
            .padding(.vertical, 8)
        }
    }
}
#endif
