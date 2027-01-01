import PosternKit
import SwiftUI
import UIKit
import AVFoundation
import AudioToolbox

extension AccountsMailbox.Notify {
    var choiceLabel: String {
        switch self {
        case .default: String(localized: "Use global setting")
        case .all: String(localized: "All new mail")
        case .vip: String(localized: "VIPs only")
        case .people: String(localized: "People only")
        case .none: String(localized: "Off")
        }
    }

    var rowValue: String {
        switch self {
        case .default: String(localized: "Global")
        case .all: String(localized: "All")
        case .vip: "VIPs"
        case .people: String(localized: "People")
        case .none: String(localized: "Off")
        }
    }
}

extension AccountsMailbox.Sound {
    var choiceLabel: String {
        switch self {
        case .default: String(localized: "Default")
        case .chime: String(localized: "Chime")
        case .bell: String(localized: "Bell")
        case .ping: String(localized: "Ping")
        case .none: String(localized: "None (no sound)")
        }
    }
}

/// Plays a mailbox sound once, so it can be heard while picking it.
@MainActor
enum MailboxSoundPreview {
    private static var player: AVAudioPlayer?

    static func play(_ sound: AccountsMailbox.Sound) {
        player?.stop()
        player = nil
        switch sound {
        case .none: return
        case .default:
            AudioServicesPlaySystemSound(1007) // the system's notification sound
        default:
            guard let name = sound.fileName, let url = Bundle.main.url(forResource: name, withExtension: nil) else { return }
            try? AVAudioSession.sharedInstance().setCategory(.ambient)
            player = try? AVAudioPlayer(contentsOf: url)
            player?.play()
        }
    }
}

/// The global choice and, for several mailboxes, one choice each — settable in bulk.
struct NotificationSettings: View {
    let model: SettingsModel
    @State private var picked: Set<ID> = []
    @State private var editMode = EditMode.inactive

    var body: some View {
        List(selection: $picked) {
            Section {
                Toggle("Notifications on this device", isOn: Binding(get: { here && push.status != .denied }, set: turn))
                    .disabled(push.status == .denied)
                Toggle("Sound", isOn: Binding(get: { model.store.deviceSettings.sound }, set: sound))
                    .disabled(!here || push.status == .denied)
                if push.status == .denied, let url = URL(string: UIApplication.openNotificationSettingsURLString) {
                    Link("Open Settings", destination: url)
                }
            } footer: {
                if push.status == .denied {
                    Text("Notifications are turned off for Postern in the Settings app.")
                } else if push.badgesOff {
                    Text("Badges are turned off in the Settings app, so the app icon shows no unread number.")
                }
            }
            .selectionDisabled()

            Section {
                ChoiceRow("Notify me about", selection: model.binding(\.notifyMode, .notifyMode) { .string($0.rawValue) }) {
                    Text("All new mail").tag(SettingsAccount.NotifyMode.all)
                    Text("VIPs only").tag(SettingsAccount.NotifyMode.vip)
                    Text("People only").tag(SettingsAccount.NotifyMode.people)
                    Text("Off").tag(SettingsAccount.NotifyMode.none)
                }
                Toggle("Show sender and subject", isOn: model.binding(\.notifyPreviewOnMobile, .notifyPreviewOnMobile) { .bool($0) })
            } header: {
                Text("New mail")
            } footer: {
                if model.account.notifyMode == .people { Text("Not newsletters or automated mail") }
            }
            .selectionDisabled()

            Section {
                Toggle("Quiet hours", isOn: quiet(\.enabled))
                if model.account.quietHours.enabled {
                    DatePicker("From", selection: time(\.start), displayedComponents: .hourAndMinute)
                    DatePicker("To", selection: time(\.end), displayedComponents: .hourAndMinute)
                }
            }
            .selectionDisabled()

            Section {
                ForEach(model.mailboxes) { m in
                    Menu {
                        choices([m.id], current: m.notify)
                    } label: {
                        LabeledContent {
                            HStack(spacing: 4) {
                                Text(m.notify.rowValue)
                                Image(systemName: "chevron.up.chevron.down").font(.caption2)
                            }
                        } label: {
                            HStack(spacing: 10) {
                                Circle().fill(Color(hex: m.color)).frame(width: 10, height: 10)
                                Text(m.email).lineLimit(1).foregroundStyle(.primary)
                            }
                        }
                    }
                    // A settings row, not a blue link.
                    .tint(.primary)
                    .disabled(editMode == .active)
                    .tag(m.id)
                }
            } header: {
                HStack {
                    Text("Per mailbox")
                    Spacer()
                    // Beside the mailboxes it selects.
                    if model.mailboxes.count > 1, editMode != .active {
                        Button("Select") { withAnimation { editMode = .active } }
                            .font(.subheadline)
                            .buttonStyle(.borderless)
                    }
                }
                .textCase(nil)
            }

            Section {
                Button("Open iOS notification settings") {
                    if let url = URL(string: UIApplication.openNotificationSettingsURLString) { UIApplication.shared.open(url) }
                }
            }
            .selectionDisabled()
        }
        .environment(\.editMode, $editMode)
        .task { await push.refreshStatus() }
        .navigationTitle(editMode == .active ? "\(picked.count) selected" : "Notifications")
        .toolbar {
            if editMode == .active {
                ToolbarItem(placement: .primaryAction) {
                    Button("Done", systemImage: "checkmark") {
                        picked = []
                        withAnimation { editMode = .inactive }
                    }
                }
                ToolbarItem(placement: .bottomBar) {
                    Button("All") { picked = picked.count == model.mailboxes.count ? [] : Set(model.mailboxes.map(\.id)) }
                }
                ToolbarSpacer(.flexible, placement: .bottomBar)
                ToolbarItem(placement: .bottomBar) {
                    Menu("Set…") { choices(picked, current: nil) }.menuOrder(.fixed).disabled(picked.isEmpty)
                }
            }
        }
    }

    private var push: PushCenter { .shared }
    private var here: Bool { model.store.deviceSettings.notifications && push.granted }

    private func turn(_ on: Bool) {
        let store = model.store
        Task {
            do {
                store.noteDeviceSettings(try await store.api.updateSettings(.device("notifications", .bool(on))).device)
                if on { await push.enable(store, prompt: true) } else { await push.disable(store) }
            } catch {
                model.report(String(localized: "That couldn’t be saved. Try again."))
            }
        }
    }

    /// This device's Sound setting: the Hub keeps it, the notification extension follows it.
    private func sound(_ on: Bool) {
        let store = model.store
        Task {
            do {
                store.noteDeviceSettings(try await store.api.updateSettings(.device("sound", .bool(on))).device)
                NotificationSound.store(store.deviceSettings.sound)
            } catch {
                model.report(String(localized: "That couldn’t be saved. Try again."))
            }
        }
    }

    @ViewBuilder
    private func choices(_ ids: Set<ID>, current: AccountsMailbox.Notify?) -> some View {
        ForEach(AccountsMailbox.Notify.allCases, id: \.self) { n in
            Button {
                model.setNotify(ids, n)
                if editMode == .active {
                    picked = []
                    editMode = .inactive
                }
            } label: {
                if current == n { Label(n.choiceLabel, systemImage: "checkmark") } else { Text(n.choiceLabel) }
            }
        }
    }

    private func save(_ q: SettingsAccount.QuietHours) {
        model.set(.quietHours, .object(["enabled": .bool(q.enabled), "start": .string(q.start), "end": .string(q.end)]))
    }

    private func quiet(_ path: WritableKeyPath<SettingsAccount.QuietHours, Bool>) -> Binding<Bool> {
        Binding(get: { model.account.quietHours[keyPath: path] }, set: {
            var q = model.account.quietHours
            q[keyPath: path] = $0
            save(q)
        })
    }

    /// "22:00" as a time of day.
    private func time(_ path: WritableKeyPath<SettingsAccount.QuietHours, String>) -> Binding<Date> {
        Binding(get: {
            let parts = model.account.quietHours[keyPath: path].split(separator: ":").compactMap { Int($0) }
            return Calendar.current.date(bySettingHour: parts.first ?? 22, minute: parts.count > 1 ? parts[1] : 0, second: 0, of: .now) ?? .now
        }, set: {
            var q = model.account.quietHours
            let c = Calendar.current.dateComponents([.hour, .minute], from: $0)
            q[keyPath: path] = String(format: "%02d:%02d", c.hour ?? 0, c.minute ?? 0)
            save(q)
        })
    }
}
