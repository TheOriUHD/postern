import PosternKit
import SwiftUI

/// What the settings screens edit. Account settings live on the Hub and reach every device.
@MainActor
@Observable
final class SettingsModel {
    let store: MailStore
    private let toasts: Toasts
    private(set) var account = SettingsAccount.defaults
    /// This device's own settings (images through the Hub, sound, …).
    private(set) var device = SettingsDevice.defaults
    private(set) var mailboxes: [AccountsMailbox] = []
    private(set) var devices: [DevicesDevice] = []
    /// Sending addresses, per mailbox (Mailboxes ▸ a mailbox ▸ Addresses).
    var identities: [SettingsIdentity] = []
    private(set) var loaded = false

    init(store: MailStore, toasts: Toasts) {
        self.store = store
        self.toasts = toasts
    }

    func report(_ problem: String) { toasts.show(problem) }

    func load() async {
        do {
            let doc = try await store.api.settingsDocument()
            account = doc.account
            device = doc.device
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

    /// Changes one setting of this device.
    func setDevice(_ key: String, _ value: JSONValue) {
        let before = device
        let patch = SettingsPatch.device(key, value)
        device = patch.applied(to: SettingsDocument(account: account, device: device)).device
        Task {
            do {
                device = try await store.api.updateSettings(patch).device
                store.noteDeviceSettings(device)
            } catch {
                device = before
                toasts.show(String(localized: "That couldn’t be saved: \(error.localizedDescription)"))
            }
        }
    }

    /// The sound for new mail in these mailboxes; plays it so it can be heard.
    func setSound(_ id: ID, _ sound: AccountsMailbox.Sound) {
        guard let i = mailboxes.firstIndex(where: { $0.id == id }) else { return }
        let before = mailboxes[i]
        mailboxes[i].sound = sound
        MailboxSoundPreview.play(sound)
        guard before.sound != sound else { return }
        Task {
            do {
                _ = try await store.api.updateMailbox(id, sound: sound)
            } catch {
                if let j = mailboxes.firstIndex(where: { $0.id == id }) { mailboxes[j] = before }
                toasts.show(String(localized: "That choice couldn’t be saved. Try again."))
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
    @AppStorage(AppLock.afterKey) private var lockAfter = AppLock.defaultAfter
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
            #if DEBUG
            .navigationDestination(isPresented: Binding(get: { DevShots.opensAI && model != nil }, set: { _ in })) {
                if let model { AISettings(model: model) }
            }
            .navigationDestination(isPresented: Binding(get: { DevShots.opensSignatures && model != nil }, set: { _ in })) {
                if let model {
                    if DevShots.signaturesTarget == "address" {
                        AddressSettingsList(store: model.store, demo: session.isDemo)
                    } else {
                        SignatureLibraryList(store: model.store)
                    }
                }
            }
            .navigationDestination(isPresented: Binding(get: { DevShots.opensAppearance && model != nil }, set: { _ in })) {
                if let model { AppearanceSettings(model: model) }
            }
            #endif
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("Done", systemImage: "checkmark") { dismiss() }
                }
            }
        }
        .tint(Color(hex: model?.account.accent ?? mail.store.settings.accent))
        .environment(\.closeSheet, dismiss)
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
                    toasts.show(String(localized: "App Lock needs a passcode on this device."))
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
                    AddressSettingsList(store: model.store, demo: session.isDemo)
                } label: {
                    if mail.store.has(MailCapability.signatureLibrary) {
                        Label("Addresses", systemImage: "at")
                    } else {
                        Label("Addresses & Signatures", systemImage: "signature")
                    }
                }
                if mail.store.has(MailCapability.signatureLibrary) {
                    NavigationLink {
                        SignatureLibraryList(store: model.store)
                    } label: {
                        Label("Signatures", systemImage: "signature")
                    }
                }
                NavigationLink {
                    SigningSettings(api: model.store.api)
                } label: {
                    Label("Digital Signatures", systemImage: "checkmark.seal")
                }
                if !session.isDemo {
                    NavigationLink {
                        RulesSettingsList(model: model)
                    } label: {
                        Label("Rules", systemImage: "line.3.horizontal.decrease.circle")
                    }
                    NavigationLink {
                        OutOfOfficeList(model: model)
                    } label: {
                        Label("Out of Office", systemImage: "airplane")
                    }
                }
            }
            Section {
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
                    ReadingSettings(model: model, onDevice: session.engineEndpoint != nil)
                } label: {
                    Label("Reading", systemImage: "text.alignleft")
                }
                NavigationLink {
                    ComposeSettings(model: model)
                } label: {
                    Label("Composing", systemImage: "textformat")
                }
                NavigationLink {
                    TemplateSettings(model: model)
                } label: {
                    Label("Templates", systemImage: "text.badge.plus")
                }
                NavigationLink {
                    SwipeSettings(model: model)
                } label: {
                    Label("Swipe Actions", systemImage: "hand.draw")
                }
                if model.store.has("ai") {
                    NavigationLink {
                        AISettings(model: model)
                    } label: {
                        Label("AI", systemImage: "sparkles")
                    }
                }
            }
            Section {
                NavigationLink {
                    LanguageSettings(model: model)
                } label: {
                    LabeledContent {
                        Text(LanguageSettings.current(model))
                    } label: {
                        Label("Language", systemImage: "globe")
                    }
                }
                NavigationLink {
                    DeviceSettingsList(model: model)
                } label: {
                    Label("Devices", systemImage: "laptopcomputer.and.iphone")
                }
                if !session.isDemo {
                    NavigationLink {
                        ImportExportSettings(model: model)
                    } label: {
                        Label("Import and Export", systemImage: "square.and.arrow.down.on.square")
                    }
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
                    if AppLock.shared.enabled {
                        Picker(selection: $lockAfter) {
                            ForEach(AppLock.afterChoices, id: \.self) { s in Text(AppLock.afterTitle(s)).tag(s) }
                        } label: {
                            Label("Lock", systemImage: "timer")
                        }
                    }
                } footer: {
                    Text("Face ID, Touch ID or your passcode before Postern shows your mail.")
                }
                SpotlightSettingsSection()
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
    /// This iPhone runs its own engine (direct mode).
    let onDevice: Bool
    @State private var reportTo: String?
    private var store: MailStore { model.store }

    var body: some View {
        Form {
            Section("Inbox") {
                Toggle("Split inbox", isOn: model.binding(\.splitInbox, .splitInbox) { .bool($0) })
                Toggle("Screen new senders", isOn: model.binding(\.screener, .screener) { .bool($0) })
                if store.can(MailCapability.nudges) {
                    Toggle("Suggest following up on mail without a reply", isOn: model.binding(\.nudges, .nudges) { .bool($0) })
                }
            }
            Section("Messages") {
                ChoiceRow("Mark as read", selection: model.binding(\.markReadOnOpen, .markReadOnOpen) { .string($0.rawValue) }) {
                    Text("When opened").tag(SettingsAccount.MarkRead.immediately)
                    Text("After 2 seconds").tag(SettingsAccount.MarkRead.delay)
                    Text("Never").tag(SettingsAccount.MarkRead.never)
                }
                Toggle(isOn: model.binding(\.conversationView, .conversationView) { .bool($0) }) {
                    Text("Fold messages you’ve read")
                    Text("In a conversation, only the newest and unread messages open in full. Turn off to open every message.")
                }
                ChoiceRow("Remote pictures", selection: model.binding(\.remoteImages, .remoteImages) { .string($0.rawValue) }) {
                    Text("Ask first").tag(SettingsAccount.RemoteImages.block)
                    Text("From known senders").tag(SettingsAccount.RemoteImages.known)
                    Text("Always").tag(SettingsAccount.RemoteImages.allow)
                }
                Toggle("Remove tracking from links", isOn: model.binding(\.stripLinkTracking, .stripLinkTracking) { .bool($0) })
                ChoiceRow("After archiving", selection: model.binding(\.afterArchive, .afterArchive) { .string($0.rawValue) }) {
                    Text("Next conversation").tag(SettingsAccount.AfterArchive.next)
                    Text("Previous conversation").tag(SettingsAccount.AfterArchive.previous)
                    Text("Back to the list").tag(SettingsAccount.AfterArchive.list)
                }
            }
            if onDevice {
                Section {
                    Toggle("Load images through my Hub", isOn: Binding(get: { model.device.imagesThroughHub }, set: { model.setDevice("imagesThroughHub", .bool($0)) }))
                } footer: {
                    Text("In direct mode images otherwise load from this device, so senders can see its IP address. Used while your Hub is reachable.")
                }
            }
            Section {
                TextField("Report phishing to", text: Binding(get: { reportTo ?? model.account.phishingReportAddress }, set: { reportTo = $0 }), prompt: Text(verbatim: "abuse@example.com"))
                    .textContentType(.emailAddress)
                    .keyboardType(.emailAddress)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .onSubmit(saveReportTo)
            } header: {
                Text("Report phishing to")
            } footer: {
                Text("Microsoft mailboxes report to Microsoft. Other mail is moved to Spam and, if set, forwarded to this address.")
            }
            SnoozeTimesSection(model: model)
        }
        .navigationTitle("Reading")
        .onDisappear(perform: saveReportTo)
    }

    private func saveReportTo() {
        guard let typed = reportTo?.trimmingCharacters(in: .whitespacesAndNewlines) else { return }
        reportTo = nil
        guard typed != model.account.phishingReportAddress else { return }
        guard typed.isEmpty || SettingsEmail.isValid(typed) else {
            model.report(String(localized: "That isn’t an email address."))
            return
        }
        model.set(.phishingReportAddress, .string(typed))
    }
}

/// Replying and sending, at the top of Composing.
struct SendingSections: View {
    let model: SettingsModel
    private var store: MailStore { model.store }

    var body: some View {
            Section("Sending") {
                ChoiceRow("Reply button", selection: model.binding(\.defaultReply, .defaultReply) { .string($0.rawValue) }) {
                    Text("Reply").tag(SettingsAccount.DefaultReply.reply)
                    Text("Reply all").tag(SettingsAccount.DefaultReply.replyAll)
                }
                ChoiceRow("Undo send", selection: model.binding(\.undoSendSeconds, .undoSendSeconds) { .number(Double($0)) }) {
                    ForEach([0, 5, 10, 20, 30], id: \.self) { s in
                        Text(s == 0 ? "Off" : "\(s) seconds").tag(s)
                    }
                }
                Toggle("Warn about recipients outside my organisation", isOn: model.binding(\.warnExternalRecipients, .warnExternalRecipients) { .bool($0) })
                Toggle("Confirm before sending", isOn: model.binding(\.confirmBeforeSend, .confirmBeforeSend) { .bool($0) })
            }
            if store.can(MailCapability.sendAndArchive) {
                Section {
                    Toggle("Send and archive", isOn: model.binding(\.sendAndArchive, .sendAndArchive) { .bool($0) })
                } footer: {
                    Text("Show a Send and archive button when you reply or forward. The conversation is archived once the message has gone out.")
                }
            }
            if store.can(MailCapability.readReceipts) {
                Section {
                    ChoiceRow("Read receipts", selection: model.binding(\.readReceipts, .readReceipts) { .string($0.rawValue) }) {
                        Text("Ask me").tag(SettingsAccount.ReadReceipts.ask)
                        Text("Never send").tag(SettingsAccount.ReadReceipts.never)
                    }
                    Toggle("Request read receipts for new messages", isOn: model.binding(\.requestReadReceipts, .requestReadReceipts) { .bool($0) })
                }
            }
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
private struct LanguageSettings: View {
    let model: SettingsModel
    private let language = AppLanguage.shared

    var body: some View {
        Form {
            Section {
                Picker("All Devices", selection: Binding(get: { model.account.language }, set: { v in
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
            } footer: {
                if language.needsRestart { Text("Takes effect when you restart Postern.") }
            }
            Section {
                Picker("This Device", selection: Binding(get: { language.local }, set: { language.setLocal($0) })) {
                    Text("Same as your account").tag(AppLanguageResolver.followAccount)
                    Text("System").tag(AppLanguageResolver.system)
                    Text(verbatim: "English").tag("en")
                    Text(verbatim: "Deutsch").tag("de")
                }
            }
        }
        .pickerStyle(.inline)
        .navigationTitle("Language")
    }

    /// What this device shows, for the row in Settings.
    static func current(_ model: SettingsModel) -> String {
        let local = AppLanguage.shared.local
        let tag = local == AppLanguageResolver.followAccount ? model.account.language : local
        return tag == AppLanguageResolver.system ? String(localized: "System") : name(tag)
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
            ChoiceRow("Weekend starts on", selection: Binding(get: { times.weekend }, set: { d in save { $0.weekend = d } })) {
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
