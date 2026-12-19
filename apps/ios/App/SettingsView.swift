import PosternKit
import SwiftUI

/// What the settings screens edit. Account settings live on the Hub and reach every device.
@MainActor
@Observable
final class SettingsModel {
    let store: MailStore
    private let toasts: Toasts
    private(set) var account = SettingsAccount.defaults
    private(set) var mailboxes: [AccountsMailbox] = []
    private(set) var devices: [DevicesDevice] = []
    private(set) var loaded = false

    init(store: MailStore, toasts: Toasts) {
        self.store = store
        self.toasts = toasts
    }

    func report(_ problem: String) { toasts.show(problem) }

    func load() async {
        do {
            account = try await store.api.settingsDocument().account
            mailboxes = try await store.api.mailboxesFull().sorted { $0.sortOrder < $1.sortOrder }
            loaded = true
        } catch {
            toasts.show(String(localized: "Couldn’t load settings: \(error.localizedDescription)"))
        }
    }

    func loadDevices() async {
        do { devices = try await store.api.devices() } catch { toasts.show(String(localized: "Couldn’t load your devices: \(error.localizedDescription)")) }
    }

    /// Changes one account setting: shown at once, put back if the Hub says no.
    func set(_ key: SettingsAccount.CodingKeysPublic, _ value: JSONValue) {
        let before = account
        let patch = SettingsPatch.account(key, value)
        account = patch.applied(to: SettingsDocument(account: account, device: .defaults)).account
        Task {
            do {
                account = try await store.api.updateSettings(patch).account
                await store.pull()
            } catch {
                account = before
                toasts.show(String(localized: "That couldn’t be saved: \(error.localizedDescription)"))
            }
        }
    }

    func binding<T: Hashable>(_ path: KeyPath<SettingsAccount, T>, _ key: SettingsAccount.CodingKeysPublic, _ json: @escaping (T) -> JSONValue) -> Binding<T> {
        Binding(get: { self.account[keyPath: path] }, set: { self.set(key, json($0)) })
    }

    /// The same notification choice on one mailbox or several.
    func setNotify(_ ids: Set<ID>, _ notify: AccountsMailbox.Notify) {
        for i in mailboxes.indices where ids.contains(mailboxes[i].id) && mailboxes[i].notify != notify {
            let before = mailboxes[i]
            mailboxes[i].notify = notify
            Task {
                do {
                    _ = try await store.api.updateMailbox(before.id, notify: notify)
                } catch {
                    if let j = mailboxes.firstIndex(where: { $0.id == before.id }) { mailboxes[j] = before }
                    toasts.show(String(localized: "That choice couldn’t be saved. Try again."))
                }
            }
        }
    }

    func rename(_ id: ID, _ name: String) async {
        do {
            _ = try await store.api.updateMailbox(id, displayName: name)
            await load()
            await store.pull()
        } catch {
            toasts.show(String(localized: "Couldn’t rename it: \(error.localizedDescription)"))
        }
    }

    func setPaused(_ id: ID, _ paused: Bool) async {
        do {
            _ = try await store.api.updateMailbox(id, paused: paused)
            await load()
            await store.pull()
        } catch {
            toasts.show(paused ? String(localized: "The mailbox couldn’t be paused. Try again.") : String(localized: "The mailbox couldn’t be resumed. Try again."))
        }
    }

    func resync(_ id: ID) async {
        do {
            try await store.api.resyncMailbox(id)
            toasts.show(String(localized: "Downloading again"))
        } catch {
            toasts.show(String(localized: "Couldn’t start that: \(error.localizedDescription)"))
        }
    }

    func remove(_ id: ID) async {
        do {
            try await store.api.removeMailbox(id)
            await store.pull()
            await load()
        } catch {
            toasts.show(String(localized: "Couldn’t remove it: \(error.localizedDescription)"))
        }
    }

    func revoke(_ id: ID) async {
        do {
            try await store.api.revokeDevice(id)
            await loadDevices()
        } catch {
            toasts.show(String(localized: "Couldn’t sign that device out: \(error.localizedDescription)"))
        }
    }
}

struct SettingsView: View {
    @State private var model: SettingsModel?
    let mail: MailModel
    @Environment(\.dismiss) private var dismiss
    @Environment(Toasts.self) private var toasts
    @Environment(AppSession.self) private var session
    @State private var confirmSignOut = false
    /// The Hub's update status, for admins: "Update available" next to Hub Updates.
    @State private var hubUpdate: HubUpdateStatus?

    init(model: MailModel) {
        mail = model
    }

    var body: some View {
        NavigationStack {
            Group {
                if let model {
                    form(model)
                } else {
                    ProgressView()
                }
            }
            .navigationTitle("Settings")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("Done", systemImage: "checkmark") { dismiss() }
                }
            }
        }
        .tint(Color(hex: model?.account.accent ?? mail.store.settings.accent))
        .modifier(ToastOverlay())
        .task {
            let m = SettingsModel(store: mail.store, toasts: toasts)
            model = m
            await m.load()
            if isAdmin { hubUpdate = try? await mail.store.api.adminUpdates() }
            // Postern+ Hubs show their account; a self-hosted Hub answers 404 and shows nothing.
            if !session.isDemo { await session.refreshPlus() }
        }
    }

    private var lockBinding: Binding<Bool> {
        Binding(get: { AppLock.shared.enabled }, set: { on in
            Task {
                guard await AppLock.shared.change(to: on) else {
                    toasts.show(String(localized: "App Lock needs a passcode on \(EngineHost.thisDevice)."))
                    return
                }
                do {
                    mail.store.noteDeviceSettings(try await mail.store.api.updateSettings(.device("appLock", .bool(on))).device)
                } catch {
                    toasts.show(String(localized: "That couldn’t be saved: \(error.localizedDescription)"))
                }
            }
        })
    }

    private var isAdmin: Bool { !session.isDemo && mail.store.user?.role == "admin" }

    private var hubURL: URL? {
        session.isDemo ? nil : session.saved.flatMap { URL(string: $0.hubURL) }
    }

    private func form(_ model: SettingsModel) -> some View {
        Form {
            if !session.isDemo, let plus = session.plus {
                PlusAccountSection(status: plus)
            }
            LanguageSettingsSection(model: model)
            Section {
                NavigationLink {
                    MailboxSettingsList(model: model)
                } label: {
                    // Not .badge: it lands outside the chevron.
                    LabeledContent {
                        Text(model.mailboxes.count, format: .number)
                    } label: {
                        Label("Mailboxes", systemImage: "tray.2")
                    }
                }
                NavigationLink {
                    NotificationSettings(model: model)
                } label: {
                    Label("Notifications", systemImage: "bell")
                }
                NavigationLink {
                    AppearanceSettings(model: model)
                } label: {
                    Label("Appearance", systemImage: "paintpalette")
                }
                NavigationLink {
                    ReadingSettings(model: model)
                } label: {
                    Label("Reading and Writing", systemImage: "text.alignleft")
                }
                NavigationLink {
                    SwipeSettings(model: model)
                } label: {
                    Label("Swipe Actions", systemImage: "hand.draw")
                }
                NavigationLink {
                    DeviceSettingsList(model: model)
                } label: {
                    Label("Devices", systemImage: "laptopcomputer.and.iphone")
                }
                if !session.isDemo, WatchConnection.shared.paired || WatchConnection.shared.deviceId != nil {
                    NavigationLink {
                        WatchSettings(toasts: toasts)
                    } label: {
                        Label("Apple Watch", systemImage: "applewatch")
                    }
                }
            }
            if !session.isDemo {
                Section {
                    Toggle(isOn: lockBinding) { Label("App Lock", systemImage: "lock") }
                } footer: {
                    Text("Face ID, Touch ID or your passcode before Postern shows your mail.")
                }
            }
            if isAdmin {
                Section {
                    NavigationLink {
                        HubUpdatesScreen(model: model)
                    } label: {
                        LabeledContent {
                            if let v = hubUpdate?.latest?.version, hubUpdate?.available == true {
                                Text("\(v) available")
                            }
                        } label: {
                            Label("Hub Updates", systemImage: "arrow.down.circle")
                        }
                    }
                } footer: {
                    Text("Only admins of your Hub see this.")
                }
            }
            Section {
                if !session.isDemo {
                    NavigationLink {
                        AccountScreen(model: model, hubURL: hubURL)
                    } label: {
                        Label("Account", systemImage: "person.crop.circle")
                    }
                    NavigationLink {
                        SecurityLogScreen(model: model)
                    } label: {
                        Label("Security Log", systemImage: "lock.shield")
                    }
                }
                NavigationLink {
                    AboutScreen(model: model, hubURL: hubURL, onDevice: session.engineEndpoint != nil)
                } label: {
                    Label("About", systemImage: "info.circle")
                }
                Button(session.isDemo ? "Leave Demo" : "Sign Out", role: .destructive) {
                    if session.isDemo {
                        dismiss()
                        session.leaveDemo()
                    } else {
                        confirmSignOut = true
                    }
                }
                    .confirmationDialog("Sign out of Postern?", isPresented: $confirmSignOut, titleVisibility: .visible) {
                        Button("Sign Out", role: .destructive) {
                            dismiss()
                            DraftSafe.standard.removeAll()
                            UserDefaults.standard.removeObject(forKey: SearchSuggestionList.recentKey)
                            Task { await session.signOut() }
                        }
                    } message: {
                        Text("Mail stored on this device is removed. Your mailboxes stay on your Hub.")
                    }
            }
        }
    }
}

private struct ReadingSettings: View {
    let model: SettingsModel

    var body: some View {
        Form {
            Section("Inbox") {
                Toggle("Split inbox", isOn: model.binding(\.splitInbox, .splitInbox) { .bool($0) })
                Toggle("Screen new senders", isOn: model.binding(\.screener, .screener) { .bool($0) })
            }
            Section("Reading") {
                Picker("Mark as read", selection: model.binding(\.markReadOnOpen, .markReadOnOpen) { .string($0.rawValue) }) {
                    Text("When opened").tag(SettingsAccount.MarkRead.immediately)
                    Text("After 2 seconds").tag(SettingsAccount.MarkRead.delay)
                    Text("Never").tag(SettingsAccount.MarkRead.never)
                }
                Picker("Remote pictures", selection: model.binding(\.remoteImages, .remoteImages) { .string($0.rawValue) }) {
                    Text("Ask first").tag(SettingsAccount.RemoteImages.block)
                    Text("From known senders").tag(SettingsAccount.RemoteImages.known)
                    Text("Always").tag(SettingsAccount.RemoteImages.allow)
                }
                Picker("After archiving", selection: model.binding(\.afterArchive, .afterArchive) { .string($0.rawValue) }) {
                    Text("Next conversation").tag(SettingsAccount.AfterArchive.next)
                    Text("Previous conversation").tag(SettingsAccount.AfterArchive.previous)
                    Text("Back to the list").tag(SettingsAccount.AfterArchive.list)
                }
            }
            SnoozeTimesSection(model: model)
            Section("Writing") {
                Picker("Reply button", selection: model.binding(\.defaultReply, .defaultReply) { .string($0.rawValue) }) {
                    Text("Reply").tag(SettingsAccount.DefaultReply.reply)
                    Text("Reply all").tag(SettingsAccount.DefaultReply.replyAll)
                }
                Picker("Undo send", selection: model.binding(\.undoSendSeconds, .undoSendSeconds) { .number(Double($0)) }) {
                    ForEach([0, 5, 10, 20, 30], id: \.self) { s in
                        Text(s == 0 ? "Off" : "\(s) seconds").tag(s)
                    }
                }
            }
        }
        .navigationTitle("Reading and Writing")
    }
}

private struct SwipeSettings: View {
    let model: SettingsModel

    var body: some View {
        Form {
            picker(String(localized: "Swipe right"), \.swipeRight, .swipeRight)
            longPicker(String(localized: "Long swipe right"), \.swipeRightLong, .swipeRightLong)
            picker(String(localized: "Swipe left"), \.swipeLeft, .swipeLeft)
            longPicker(String(localized: "Long swipe left"), \.swipeLeftLong, .swipeLeftLong)
        }
        .navigationTitle("Swipe Actions")
    }

    /// A full swipe across the row: its own action, or the short swipe's.
    private func longPicker(_ title: String, _ path: KeyPath<SettingsAccount, SettingsAccount.LongSwipeAction>, _ key: SettingsAccount.CodingKeysPublic) -> some View {
        Section {
            Picker(title, selection: model.binding(path, key) { .string($0.rawValue) }) {
                Text("Same as a short swipe").tag(SettingsAccount.LongSwipeAction.same)
                Text("Archive").tag(SettingsAccount.LongSwipeAction.archive)
                Text("Trash").tag(SettingsAccount.LongSwipeAction.trash)
                Text("Read or unread").tag(SettingsAccount.LongSwipeAction.read)
                Text("Star").tag(SettingsAccount.LongSwipeAction.flag)
                Text("Snooze").tag(SettingsAccount.LongSwipeAction.snooze)
                Text("Nothing").tag(SettingsAccount.LongSwipeAction.none)
            }
        } footer: {
            Text("Swiping all the way across the row. A shorter swipe shows both buttons when they differ.")
        }
    }

    private func picker(_ title: String, _ path: KeyPath<SettingsAccount, SettingsAccount.Swipe>, _ key: SettingsAccount.CodingKeysPublic) -> some View {
        Picker(title, selection: model.binding(path, key) { .string($0.rawValue) }) {
            Text("Archive").tag(SettingsAccount.Swipe.archive)
            Text("Trash").tag(SettingsAccount.Swipe.trash)
            Text("Read or unread").tag(SettingsAccount.Swipe.read)
            Text("Star").tag(SettingsAccount.Swipe.flag)
            Text("Snooze").tag(SettingsAccount.Swipe.snooze)
            Text("Nothing").tag(SettingsAccount.Swipe.none)
        }
        .pickerStyle(.inline)
    }
}

private struct DeviceSettingsList: View {
    let model: SettingsModel
    @State private var revoking: DevicesDevice?
    @State private var showingCode = false

    var body: some View {
        List {
            ForEach(DevicesDevice.sorted(model.devices, current: model.store.device?.id)) { d in
                VStack(alignment: .leading, spacing: 2) {
                    Text(d.name)
                    Text(d.current ? String(localized: "This device") : d.lastSeenAt.map { String(localized: "Last seen \(MailDate.short($0))") } ?? d.platform)
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                }
                .swipeActions {
                    if !d.current {
                        Button("Sign Out", role: .destructive) { revoking = d }.tint(.red)
                    }
                }
            }
        }
        .navigationTitle("Devices")
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Button("Connect a Device", systemImage: "plus") { showingCode = true }
            }
        }
        .sheet(isPresented: $showingCode, onDismiss: { Task { await model.loadDevices() } }) {
            ShowCodeSheet(store: model.store)
        }
        .task { await model.loadDevices() }
        .refreshable { await model.loadDevices() }
        .confirmationDialog("Sign out \(revoking?.name ?? String(localized: "this device"))?", isPresented: Binding(get: { revoking != nil }, set: { if !$0 { revoking = nil } }), titleVisibility: .visible) {
            Button("Sign Out", role: .destructive) {
                if let id = revoking?.id { Task { await model.revoke(id) } }
            }
        }
    }
}

/// The account's language (synced, every device) and this iPhone's own choice (Mac AccountPanes
/// LanguageSection, web Settings → Account). iOS reads the app's language at launch.
private struct LanguageSettingsSection: View {
    let model: SettingsModel
    private let language = AppLanguage.shared

    var body: some View {
        Section {
            Picker("Language", selection: Binding(get: { model.account.language }, set: { v in
                language.noteAccount(v)
                model.set(.language, .string(v))
            })) {
                Text("System").tag(AppLanguageResolver.system)
                Text(verbatim: "English").tag("en")
                Text(verbatim: "Deutsch").tag("de")
                if !Self.known.contains(model.account.language) {
                    Text(verbatim: Self.name(model.account.language)).tag(model.account.language)
                }
            }
            Picker("Language on this iPhone", selection: Binding(get: { language.local }, set: { language.setLocal($0) })) {
                Text("Same as your account").tag(AppLanguageResolver.followAccount)
                Text("System").tag(AppLanguageResolver.system)
                Text(verbatim: "English").tag("en")
                Text(verbatim: "Deutsch").tag("de")
            }
        } footer: {
            if language.needsRestart {
                Text("Takes effect when you restart Postern.")
            } else {
                Text("For all your devices. This iPhone can use another language.")
            }
        }
    }

    private static let known: Set<String> = [AppLanguageResolver.system, "en", "de"]

    private static func name(_ tag: String) -> String {
        Locale(identifier: tag).localizedString(forIdentifier: tag)?.localizedCapitalized ?? tag
    }
}


/// When snoozed mail comes back: This Evening, Tomorrow / Next Week / In a Month, This Weekend.
private struct SnoozeTimesSection: View {
    let model: SettingsModel

    private var times: SnoozeTimes { model.account.snoozeTimes }

    var body: some View {
        Section {
            clock("Morning", times.morningClock) { t, h, m in t.morning = SnoozeTimes.format(hour: h, minute: m) }
            clock("Evening", times.eveningClock) { t, h, m in t.evening = SnoozeTimes.format(hour: h, minute: m) }
            Picker("Weekend starts on", selection: Binding(get: { times.weekend }, set: { d in save { $0.weekend = d } })) {
                Text("Saturday").tag(SnoozeTimes.Weekend.sat)
                Text("Sunday").tag(SnoozeTimes.Weekend.sun)
            }
            clock("Weekend time", times.weekendClock) { t, h, m in t.weekendTime = SnoozeTimes.format(hour: h, minute: m) }
        } header: {
            Text("Snooze Times")
        } footer: {
            Text("Morning is for Tomorrow, Next Week and In a Month; Evening for This Evening.")
        }
    }

    private func clock(_ title: LocalizedStringKey, _ value: (hour: Int, minute: Int), _ change: @escaping (inout SnoozeTimes, Int, Int) -> Void) -> some View {
        let date = Binding<Date>(get: {
            Calendar.current.date(bySettingHour: value.hour, minute: value.minute, second: 0, of: Date()) ?? Date()
        }, set: { d in
            let c = Calendar.current.dateComponents([.hour, .minute], from: d)
            save { change(&$0, c.hour ?? 0, c.minute ?? 0) }
        })
        return DatePicker(title, selection: date, displayedComponents: .hourAndMinute)
    }

    private func save(_ edit: (inout SnoozeTimes) -> Void) {
        var t = times
        edit(&t)
        guard t != times else { return }
        model.set(.snoozeTimes, JSONValue.of(t))
    }
}
