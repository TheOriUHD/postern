import PosternKit
import SwiftUI
import UIKit

extension AccountsMailbox.Notify {
    var choiceLabel: String {
        switch self {
        case .default: "Use global setting"
        case .all: "All new mail"
        case .vip: "VIPs only"
        case .none: "Off"
        }
    }

    var rowValue: String {
        switch self {
        case .default: "Global"
        case .all: "All"
        case .vip: "VIPs"
        case .none: "Off"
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
            Section("New mail") {
                Picker("Notify me about", selection: model.binding(\.notifyMode, .notifyMode) { .string($0.rawValue) }) {
                    Text("All new mail").tag(SettingsAccount.NotifyMode.all)
                    Text("VIPs only").tag(SettingsAccount.NotifyMode.vip)
                    Text("Off").tag(SettingsAccount.NotifyMode.none)
                }
                Toggle("Show sender and subject", isOn: model.binding(\.notifyPreviewOnMobile, .notifyPreviewOnMobile) { .bool($0) })
            }
            .selectionDisabled()

            Section("Quiet hours") {
                Toggle("Quiet hours", isOn: quiet(\.enabled))
                if model.account.quietHours.enabled {
                    DatePicker("From", selection: time(\.start), displayedComponents: .hourAndMinute)
                    DatePicker("To", selection: time(\.end), displayedComponents: .hourAndMinute)
                }
            }
            .selectionDisabled()

            Section("Per mailbox") {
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
            }

            Section {
                Button("Open iOS notification settings") {
                    if let url = URL(string: UIApplication.openNotificationSettingsURLString) { UIApplication.shared.open(url) }
                }
            } footer: {
                Text("Push notifications aren’t wired up in this build yet. These choices already apply to your other devices.")
            }
            .selectionDisabled()
        }
        .environment(\.editMode, $editMode)
        .navigationTitle(editMode == .active ? "\(picked.count) selected" : "Notifications")
        .toolbar {
            if model.mailboxes.count > 1 {
                ToolbarItem(placement: .primaryAction) {
                    Button(editMode == .active ? "Done" : "Select") {
                        picked = []
                        withAnimation { editMode = editMode == .active ? .inactive : .active }
                    }
                }
            }
            if editMode == .active {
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
