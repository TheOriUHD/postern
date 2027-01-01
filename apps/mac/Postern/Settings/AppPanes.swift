import AppKit
import PosternKit
import SwiftUI
import UserNotifications

private extension SettingsStore {
    func binding<V>(_ get: @escaping (SettingsAccount) -> V, _ key: SettingsAccount.CodingKeysPublic, _ encode: @escaping (V) -> JSONValue) -> Binding<V> {
        Binding(get: { get(self.account) }, set: { v in Task { await self.setAccount(key, encode(v)) } })
    }

    func binding<E: RawRepresentable>(_ kp: KeyPath<SettingsAccount, E>, _ key: SettingsAccount.CodingKeysPublic) -> Binding<E> where E.RawValue == String {
        binding({ $0[keyPath: kp] }, key) { JSONValue.of($0) }
    }

    func binding(_ kp: KeyPath<SettingsAccount, Bool>, _ key: SettingsAccount.CodingKeysPublic) -> Binding<Bool> {
        binding({ $0[keyPath: kp] }, key) { .bool($0) }
    }
}

// MARK: - Notifications

/// What to notify about, quiet hours, this Mac, default mail app and alert channels (web NotificationSettings).
struct NotificationsPane: View {
    @Environment(SettingsStore.self) private var store
    /// macOS doesn't let Postern notify: the switch below can't bring anything.
    @State private var blocked = false

    private func checkPermission() {
        Task { blocked = await UNUserNotificationCenter.current().notificationSettings().authorizationStatus == .denied }
    }

    var body: some View {
        Form {
            Section {
                Picker(selection: store.binding(\.notifyMode, .notifyMode)) {
                    Text("All new mail").tag(SettingsAccount.NotifyMode.all)
                    Text("People only").tag(SettingsAccount.NotifyMode.people)
                    Text("VIPs only").tag(SettingsAccount.NotifyMode.vip)
                    Text("Nothing").tag(SettingsAccount.NotifyMode.none)
                } label: {
                    Text("Notify me about")
                    if store.account.notifyMode == .people { Text("Not newsletters or automated mail") }
                }
                .pickerStyle(.segmented)
                let q = store.account.quietHours
                Toggle(isOn: Binding(get: { q.enabled }, set: { v in setQuiet { $0.enabled = v } })) {
                    Text("Quiet hours")
                    Text(q.enabled ? "No notifications between \(q.start) and \(q.end)." : "Pause notifications at night.")
                }
                if q.enabled {
                    LabeledContent("From") {
                        HStack {
                            SettingsTimeField(value: q.start) { v in setQuiet { $0.start = v } }
                            Text("to").foregroundStyle(.secondary)
                            SettingsTimeField(value: q.end) { v in setQuiet { $0.end = v } }
                        }
                    }
                }
                Toggle(isOn: store.binding(\.notifyPreviewOnMobile, .notifyPreviewOnMobile)) {
                    Text("Show sender and subject on phones")
                    Text("Notifications for phones travel through Apple or Google. Off sends only “New mail”.")
                }
            } header: {
                Text("What to notify")
            } footer: {
                Text("Your Hub delivers notifications to all your devices, so they all follow the same rules.").foregroundStyle(.secondary)
            }

            Section {
                Toggle(isOn: Binding(get: { store.deviceSettings.notifications }, set: { v in Task { await store.setDevice("notifications", .bool(v)) } })) {
                    Text("Notifications on this Mac")
                    Text("Shown by macOS whenever Postern is not the window you're working in.")
                }
                .disabled(blocked)
                if blocked {
                    Label("Notifications are switched off for Postern in System Settings.", systemImage: "bell.slash")
                        .foregroundStyle(.secondary)
                }
                Toggle(isOn: Binding(get: { store.deviceSettings.sound }, set: { v in Task { await store.setDevice("sound", .bool(v)) } })) {
                    Text("Sound")
                    Text("Play a sound with each notification.")
                }
                LabeledContent {
                    Button("Open System Settings…") {
                        if let url = URL(string: "x-apple.systempreferences:com.apple.Notifications-Settings.extension") { NSWorkspace.shared.open(url) }
                    }
                } label: {
                    Text("Banners and alerts")
                    Text("How macOS shows Postern's notifications.")
                }
                .onAppear(perform: checkPermission)
                .onReceive(NotificationCenter.default.publisher(for: NSApplication.didBecomeActiveNotification)) { _ in checkPermission() }
                DefaultMailAppRow()
            } header: {
                Text("This Mac")
            } footer: {
                Text(store.device.map { "These apply only to \u{201C}\($0.name)\u{201D}. Each device keeps its own." } ?? "These apply only to this Mac.").foregroundStyle(.secondary)
            }

            AlertChannelsSection()
        }
        .formStyle(.grouped)
    }

    private func setQuiet(_ f: (inout SettingsAccount.QuietHours) -> Void) {
        var q = store.account.quietHours
        f(&q)
        Task { await store.setAccount(.quietHours, JSONValue.of(q)) }
    }
}

/// Makes Postern the app for mailto: links (macOS 12+ API). Shown only when this build
/// declares the mailto scheme, so the button always does something.
private struct DefaultMailAppRow: View {
    @State private var isDefault: Bool?
    @State private var error: String?

    private static var declaresMailto: Bool {
        let types = Bundle.main.object(forInfoDictionaryKey: "CFBundleURLTypes") as? [[String: Any]] ?? []
        return types.contains { ($0["CFBundleURLSchemes"] as? [String])?.contains("mailto") == true }
    }

    var body: some View {
        if Self.declaresMailto {
            LabeledContent {
                if isDefault == true {
                    SettingsChip(text: String(localized: "Postern is the default"), tint: .green)
                } else {
                    Button("Make Default") { makeDefault() }
                }
            } label: {
                Text("Default mail app")
                Text(isDefault == true ? String(localized: "Email links on this Mac open in Postern.") : error ?? String(localized: "Open email links on this Mac in Postern."))
            }
            .onAppear(perform: check)
            .onReceive(NotificationCenter.default.publisher(for: NSApplication.didBecomeActiveNotification)) { _ in check() }
        }
    }

    private func check() {
        let current = NSWorkspace.shared.urlForApplication(toOpen: URL(string: "mailto:someone@example.com")!)
        isDefault = current.flatMap { Bundle(url: $0)?.bundleIdentifier } == Bundle.main.bundleIdentifier
    }

    private func makeDefault() {
        NSWorkspace.shared.setDefaultApplication(at: Bundle.main.bundleURL, toOpenURLsWithScheme: "mailto") { err in
            Task { @MainActor in
                error = err == nil ? nil : String(localized: "Your Mac didn't accept the change. Set the default mail app in Mail ▸ Settings ▸ General.")
                check()
            }
        }
    }
}

/// ntfy, Discord and Gotify for rule alerts (web AlertChannelSettings).
private struct AlertChannelsSection: View {
    @Environment(SettingsStore.self) private var store
    @State private var channels: SettingsLoad<RulesAlertChannels> = .loading
    @State private var notBuilt = false

    var body: some View {
        Section {
            if notBuilt {
                Text("Your Hub doesn't have alerts yet. It comes with a Hub update.").foregroundStyle(.secondary)
            } else {
                switch channels {
                case .loading: SettingsPaneLoading()
                case .failed(let m): SettingsFieldError(message: m)
                case .loaded(let c):
                    ForEach(RulesAlertChannelKind.allCases) { k in
                        AlertChannelEditor(kind: k, channels: c) { channels = .loaded($0) }
                    }
                }
            }
        } header: {
            Text("Alerts about rules")
        } footer: {
            Text("Get a message elsewhere when rule mail needs you: sending was paused, a message couldn't be sent, or a mailbox needs you to sign in.")
                .foregroundStyle(.secondary)
        }
        .task {
            do { channels = .loaded(try await store.api.alertChannels()) } catch {
                if RuleWords.isNotImplemented(error) { notBuilt = true } else { channels = .failed(SettingsErrorText.describe(error)) }
            }
        }
    }
}

private struct AlertChannelEditor: View {
    var kind: RulesAlertChannelKind
    var channels: RulesAlertChannels
    var onSaved: (RulesAlertChannels) -> Void
    @Environment(SettingsStore.self) private var store

    struct Draft: Equatable { var enabled: Bool; var server: String; var topic: String; var secret = ""; var clearSecret = false }

    @State private var d = Draft(enabled: false, server: "", topic: "")
    @State private var busy = false
    @State private var error: String?
    @State private var note: String?

    private var saved: Draft {
        switch kind {
        case .ntfy: Draft(enabled: channels.ntfy.enabled, server: channels.ntfy.server, topic: channels.ntfy.topic)
        case .discord: Draft(enabled: channels.discord.enabled, server: "", topic: "")
        case .gotify: Draft(enabled: channels.gotify.enabled, server: channels.gotify.server, topic: "")
        }
    }

    private var secretSet: Bool {
        switch kind {
        case .ntfy: channels.ntfy.tokenConfigured
        case .discord: channels.discord.webhookConfigured
        case .gotify: channels.gotify.tokenConfigured
        }
    }

    private var dirty: Bool { d != saved }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Toggle(isOn: Binding(get: { d.enabled }, set: { v in
                d.enabled = v
                if !v || secretSet || kind == .ntfy { Task { await save() } }
            })) {
                Text(kind.name)
                Text(kind == .ntfy ? "Push messages through ntfy.sh or your own ntfy server." : kind == .discord ? "A message in a Discord channel." : "Push messages through your Gotify server.")
            }
            if d.enabled {
                if kind != .discord {
                    TextField("Server", text: $d.server, prompt: Text(kind == .ntfy ? "https://ntfy.sh" : "https://gotify.example.com"))
                }
                if kind == .ntfy {
                    TextField("Topic", text: $d.topic, prompt: Text("my-mail-alerts"))
                }
                HStack {
                    SecureField(kind == .discord ? "Webhook address" : kind == .ntfy ? "Access token (optional)" : "App token",
                                text: Binding(get: { d.secret }, set: { d.secret = $0; d.clearSecret = false }),
                                prompt: Text(d.clearSecret ? "Will be removed" : secretSet ? "Saved. Type to replace it." : kind == .discord ? "https://discord.com/api/webhooks/…" : ""))
                    if secretSet && d.secret.isEmpty && !d.clearSecret {
                        Button("Remove It") { d.clearSecret = true }.buttonStyle(.link)
                    }
                }
                HStack {
                    if let error { Text(error).foregroundStyle(.red).font(.callout) } else if let note { Text(note).foregroundStyle(.secondary).font(.callout) }
                    Spacer()
                    if busy { ProgressView().controlSize(.small) }
                    Button("Send Test") { Task { await test() } }.disabled(busy)
                    Button("Save") { Task { await save() } }.disabled(busy || !dirty)
                }
            }
        }
        .padding(.vertical, 2)
        .onAppear { d = saved }
    }

    private var input: RulesAlertChannelsInput {
        let secret: String? = d.clearSecret ? "" : (d.secret.trimmingCharacters(in: .whitespaces).isEmpty ? nil : d.secret.trimmingCharacters(in: .whitespaces))
        switch kind {
        case .ntfy: return RulesAlertChannelsInput(ntfy: .init(enabled: d.enabled, server: d.server.trimmingCharacters(in: .whitespaces), topic: d.topic.trimmingCharacters(in: .whitespaces), token: secret))
        case .discord: return RulesAlertChannelsInput(discord: .init(enabled: d.enabled, webhookUrl: secret))
        case .gotify: return RulesAlertChannelsInput(gotify: .init(enabled: d.enabled, server: d.server.trimmingCharacters(in: .whitespaces), token: secret))
        }
    }

    @discardableResult
    private func save() async -> Bool {
        busy = true
        error = nil
        note = nil
        defer { busy = false }
        do {
            let next = try await store.api.updateAlertChannels(input)
            onSaved(next)
            d = draft(from: next)
            note = String(localized: "Saved")
            return true
        } catch {
            self.error = RuleDraft.parseFieldError(error)?.message ?? SettingsErrorText.describe(error)
            return false
        }
    }

    private func draft(from c: RulesAlertChannels) -> Draft {
        switch kind {
        case .ntfy: Draft(enabled: c.ntfy.enabled, server: c.ntfy.server, topic: c.ntfy.topic)
        case .discord: Draft(enabled: c.discord.enabled, server: "", topic: "")
        case .gotify: Draft(enabled: c.gotify.enabled, server: c.gotify.server, topic: "")
        }
    }

    private func test() async {
        if dirty, !(await save()) { return }
        busy = true
        defer { busy = false }
        do {
            let r = try await store.api.testAlertChannel(kind)
            if r.ok { note = String(localized: "Test sent to \(kind.name). Check that it arrived."); error = nil } else { error = String(localized: "The test didn't arrive. \(r.error ?? "")") }
        } catch {
            self.error = String(localized: "The test didn't arrive. \(SettingsErrorText.describe(error))")
        }
    }
}

// MARK: - Appearance

/// Theme, accent, density, reading pane, folding, time format (web AppearanceSettings).
struct AppearancePane: View {
    @AppStorage(ReadingHeader.key) private var readingHeader = ReadingHeader.scrolls
    @Environment(SettingsStore.self) private var store
    @Environment(AppSession.self) private var session

    private var listPower: Bool { session.store?.has("listPower") ?? false }

    var body: some View {
        Form {
            Section {
                Picker("Theme", selection: store.binding(\.theme, .theme)) {
                    Label("Light", systemImage: "sun.max").tag(SettingsAccount.Theme.light)
                    Label("Dark", systemImage: "moon").tag(SettingsAccount.Theme.dark)
                    Label("System", systemImage: "circle.lefthalf.filled").tag(SettingsAccount.Theme.system)
                }
                .pickerStyle(.segmented)
                LabeledContent {
                    SettingsSwatches(selection: store.binding({ $0.accent }, .accent) { .string($0) }, colors: SettingsPalette.accents)
                } label: {
                    Text("Accent color")
                    Text("The color of selected items and main buttons.")
                }
                Picker(selection: store.binding(\.density, .density)) {
                    Text("Comfortable").tag(SettingsAccount.Density.comfortable)
                    Text("Compact").tag(SettingsAccount.Density.compact)
                } label: {
                    Text("Density")
                    Text("Compact fits more conversations on screen.")
                }
                .pickerStyle(.segmented)
                Picker(selection: store.binding(\.readingPane, .readingPane)) {
                    Text("Right").tag(SettingsAccount.ReadingPane.right)
                    Text("Bottom").tag(SettingsAccount.ReadingPane.bottom)
                    Text("Off").tag(SettingsAccount.ReadingPane.off)
                } label: {
                    Text("Reading pane")
                    Text("Where an open conversation appears next to the list.")
                }
                .pickerStyle(.segmented)
                Picker(selection: $readingHeader) {
                    ForEach(ReadingHeader.allCases) { Text($0.title).tag($0) }
                } label: {
                    Text("Above the message")
                    Text("What stays in view while you scroll a message. This choice is for this Mac.")
                }
                if session.store?.has("listColumns") ?? false {
                    Picker(selection: store.binding(\.listLayout, .listLayout)) {
                        Text("Rows").tag(ListLayout.rows)
                        Text("Columns").tag(ListLayout.columns)
                    } label: {
                        Text("Mail list")
                        Text("Columns shows one line per conversation in a table with a header.")
                    }
                    .pickerStyle(.segmented)
                }
                Toggle(isOn: store.binding(\.conversationView, .conversationView)) {
                    Text("Group messages into conversations")
                    Text(listPower ? "Turn off to list every message on its own. Opening one still shows the whole conversation."
                                   : "Turn off to open every message of a conversation in full. Listing every message on its own needs a newer Hub.")
                }
                Picker("Time format", selection: store.binding(\.timeFormat, .timeFormat)) {
                    Text("System").tag(SettingsAccount.TimeFormat.system)
                    Text("12-hour").tag(SettingsAccount.TimeFormat.twelve)
                    Text("24-hour").tag(SettingsAccount.TimeFormat.twentyFour)
                }
                .pickerStyle(.segmented)
            } footer: {
                Text("Synced to all your devices.").foregroundStyle(.secondary)
            }
            Section("Message list") {
                Picker(selection: store.binding({ $0.previewLines }, .previewLines) { .number(Double($0)) }) {
                    Text("None").tag(0)
                    Text(verbatim: "1").tag(1)
                    Text(verbatim: "2").tag(2)
                    Text(verbatim: "3").tag(3)
                } label: {
                    Text("Preview lines")
                    Text(store.account.density == .compact ? "Compact rows show at most one line." : "Lines of message text under the subject.")
                }
                .pickerStyle(.segmented)
                Toggle(isOn: store.binding(\.showAvatars, .showAvatars)) {
                    Text("Sender pictures")
                    Text("A picture or initials next to each conversation. Not in compact rows.")
                }
                Toggle(isOn: store.binding(\.dateGroups, .dateGroups)) {
                    Text("Group by date")
                    Text("Headings such as Today, Yesterday and Last Week when the list is sorted by date.")
                }
            }
        }
        .formStyle(.grouped)
    }
}

// MARK: - Reading & sending

struct ReadingPane: View {
    @Environment(SettingsStore.self) private var store
    @Environment(\.settingsNavigate) private var navigate

    private let swipes: [(SettingsAccount.Swipe, String)] = [(.archive, String(localized: "Archive")), (.trash, String(localized: "Move to Trash")), (.read, String(localized: "Mark as read or unread")),
                                                             (.flag, String(localized: "Star")), (.snooze, String(localized: "Snooze")), (.none, String(localized: "Nothing"))]

    var body: some View {
        Form {
            Section("Reading") {
                Picker("Mark as read", selection: store.binding(\.markReadOnOpen, .markReadOnOpen)) {
                    Text("When opened").tag(SettingsAccount.MarkRead.immediately)
                    Text("After 2 seconds").tag(SettingsAccount.MarkRead.delay)
                    Text("Only when I say so").tag(SettingsAccount.MarkRead.never)
                }
                Picker(selection: store.binding(\.remoteImages, .remoteImages)) {
                    Text("Ask every time").tag(SettingsAccount.RemoteImages.block)
                    Text("Load from people I know").tag(SettingsAccount.RemoteImages.known)
                    Text("Always load").tag(SettingsAccount.RemoteImages.allow)
                } label: {
                    Text("Pictures in messages")
                    Text("A picture loaded from the internet can tell the sender that you opened the message. Blocked pictures can be loaded with one click.")
                }
                Toggle(isOn: Binding(get: { store.deviceSettings.imagesThroughHub }, set: { v in Task { await store.setDevice("imagesThroughHub", .bool(v)) } })) {
                    Text("Load images through my Hub")
                    Text("In direct mode images otherwise load from this device, so senders can see its IP address. Used while your Hub is reachable.")
                }
                .accessibilityIdentifier("settings.imagesThroughHub")
                Toggle(isOn: store.binding(\.stripLinkTracking, .stripLinkTracking)) {
                    Text("Remove tracking from links")
                    Text("Takes tracking parts such as utm_source out of links before they open.")
                }
                Picker("After archiving or deleting", selection: store.binding(\.afterArchive, .afterArchive)) {
                    Text("Open the next (older) conversation").tag(SettingsAccount.AfterArchive.next)
                    Text("Open the previous (newer) conversation").tag(SettingsAccount.AfterArchive.previous)
                    Text("Go back to the list").tag(SettingsAccount.AfterArchive.list)
                }
                Toggle(isOn: store.binding(\.splitInbox, .splitInbox)) {
                    Text("Split inbox")
                    Text("Shows your Inbox as tabs, such as People, Notifications and Newsletters.")
                }
                Button("Choose the Tabs…") { navigate(.splitInbox) }.buttonStyle(.link)
                Toggle(isOn: store.binding(\.screener, .screener)) {
                    Text("Screener")
                    Text("Holds mail from first-time senders until you let them in.")
                }
                if store.hub?.has(MailCapability.nudges) == true {
                    Toggle(isOn: store.binding(\.nudges, .nudges)) {
                        Text("Suggest following up on mail without a reply")
                        Text("Shows “No reply yet” at the top of your Inbox.")
                    }
                }
                if store.hub?.has(MailCapability.readReceipts) == true {
                    Picker("Read receipts", selection: store.binding(\.readReceipts, .readReceipts)) {
                        Text("Ask me").tag(SettingsAccount.ReadReceipts.ask)
                        Text("Never send").tag(SettingsAccount.ReadReceipts.never)
                    }
                }
            }
            Section {
                Picker("Swipe left", selection: store.binding(\.swipeLeft, .swipeLeft)) {
                    ForEach(swipes, id: \.0) { Text($0.1).tag($0.0) }
                }
                Picker("Swipe right", selection: store.binding(\.swipeRight, .swipeRight)) {
                    ForEach(swipes, id: \.0) { Text($0.1).tag($0.0) }
                }
                Picker(selection: store.binding(\.swipeLeftLong, .swipeLeftLong)) {
                    Text("Same as a short swipe").tag(SettingsAccount.LongSwipeAction.same)
                    ForEach(swipes, id: \.0) { s in
                        if let a = SettingsAccount.LongSwipeAction(rawValue: s.0.rawValue) { Text(s.1).tag(a) }
                    }
                } label: {
                    Text("Long swipe left")
                    Text("Swiping most of the way across.")
                }
                Picker("Long swipe right", selection: store.binding(\.swipeRightLong, .swipeRightLong)) {
                    Text("Same as a short swipe").tag(SettingsAccount.LongSwipeAction.same)
                    ForEach(swipes, id: \.0) { s in
                        if let a = SettingsAccount.LongSwipeAction(rawValue: s.0.rawValue) { Text(s.1).tag(a) }
                    }
                }
            } header: {
                Text("Swiping")
            } footer: {
                Text("On trackpads and in the phone app.").foregroundStyle(.secondary)
            }
            SnoozeTimesSection()
            Section("Sending") {
                Picker(selection: store.binding({ $0.undoSendSeconds }, .undoSendSeconds) { .number(Double($0)) }) {
                    ForEach([0, 5, 10, 20, 30], id: \.self) { n in Text(n == 0 ? "Off" : "\(n) seconds").tag(n) }
                } label: {
                    Text("Undo send")
                    Text("How long you have to take a message back.")
                }
                Picker(selection: store.binding(\.defaultReply, .defaultReply)) {
                    Text("Reply").tag(SettingsAccount.DefaultReply.reply)
                    Text("Reply all").tag(SettingsAccount.DefaultReply.replyAll)
                } label: {
                    Text("Default reply")
                    Text("What the reply box under a conversation starts.")
                }
                .pickerStyle(.segmented)
                Picker(selection: store.binding(\.sendShortcut, .sendShortcut)) {
                    Text("⌘↩").tag(SettingsAccount.SendShortcut.modEnter)
                    Text("↩").tag(SettingsAccount.SendShortcut.enter)
                } label: {
                    Text("Send with")
                    Text(store.account.sendShortcut == .enter ? "Return sends; Shift-Return starts a new line." : "Return starts a new line.")
                }
                .pickerStyle(.segmented)
                Toggle(isOn: store.binding(\.warnExternalRecipients, .warnExternalRecipients)) {
                    Text("Warn about recipients outside my organisation")
                    Text("Marks addresses outside your own domain while you write.")
                }
                Toggle(isOn: store.binding(\.confirmBeforeSend, .confirmBeforeSend)) {
                    Text("Confirm before sending")
                    Text("Asks “Send this message?” with the recipients first.")
                }
                if store.hub?.has(MailCapability.sendAndArchive) == true {
                    Toggle(isOn: store.binding(\.sendAndArchive, .sendAndArchive)) {
                        Text("Send and archive")
                        Text("Show a Send and archive button when you reply or forward. The conversation is archived once the message has gone out.")
                    }
                }
                if store.hub?.has(MailCapability.readReceipts) == true {
                    Toggle("Request read receipts for new messages", isOn: store.binding(\.requestReadReceipts, .requestReadReceipts))
                }
            }
            PhishingReportSection()
            Section("Where your mail is kept") {
                Toggle(isOn: Binding(get: { store.account.hubMailCopy == .always }, set: { v in Task { await store.setAccount(.hubMailCopy, JSONValue.of(v ? SettingsAccount.HubMailCopy.always : .auto)) } })) {
                    Text("Keep a full copy of my mail on my Hub")
                    Text("The apps on your devices get mail straight from your mail providers. Your Hub keeps your account, mailbox sign-ins and settings in sync and delivers instant notifications; it only fetches mail itself while you use the web app or Apple Watch. Turn this on to have it keep a complete copy as well.")
                }
            }
        }
        .formStyle(.grouped)
    }
}

/// Where "Report Phishing" also sends a message (AccountSettings.phishingReportAddress).
private struct PhishingReportSection: View {
    @Environment(SettingsStore.self) private var store
    @State private var text = ""
    @State private var invalid = false

    var body: some View {
        Section {
            TextField(text: $text, prompt: Text(verbatim: "abuse@example.com")) {
                Text("Report phishing to")
            }
            .onSubmit(save)
            .onAppear { text = store.account.phishingReportAddress }
            .onChange(of: store.account.phishingReportAddress) { _, v in text = v }
            .accessibilityIdentifier("settings.phishingReportAddress")
            if invalid {
                Text("Enter an email address, or leave it empty.").font(.caption).foregroundStyle(.red)
            }
        } header: {
            Text("Phishing")
        } footer: {
            Text("Microsoft mailboxes report to Microsoft. Other mail is moved to Junk and, if set, forwarded to this address.").foregroundStyle(.secondary)
        }
        .onDisappear(perform: save)
    }

    private func save() {
        let v = text.trimmingCharacters(in: .whitespacesAndNewlines)
        invalid = !v.isEmpty && !SettingsEmail.isValid(v)
        guard !invalid, v != store.account.phishingReportAddress else { return }
        Task { await store.setAccount(.phishingReportAddress, .string(v)) }
    }
}

/// When snoozed mail comes back: Morning (Tomorrow, Next Week, Next Month), Evening (This
/// Evening), the weekend's day and time (This Weekend).
private struct SnoozeTimesSection: View {
    @Environment(SettingsStore.self) private var store

    private var times: SnoozeTimes { store.account.snoozeTimes }

    var body: some View {
        Section {
            LabeledContent {
                clock(\.morning)
            } label: {
                Text("Morning")
                Text("Tomorrow, Next Week and Next Month.")
            }
            LabeledContent {
                clock(\.evening)
            } label: {
                Text("Evening")
                Text("This Evening.")
            }
            Picker("Weekend starts on", selection: Binding(get: { times.weekend }, set: { v in save { $0.weekend = v } })) {
                Text("Saturday").tag(SnoozeTimes.Weekend.sat)
                Text("Sunday").tag(SnoozeTimes.Weekend.sun)
            }
            LabeledContent {
                clock(\.weekendTime)
            } label: {
                Text("Weekend time")
                Text("This Weekend.")
            }
        } header: {
            Text("Snooze times")
        } footer: {
            Text("When snoozed mail comes back.").foregroundStyle(.secondary)
        }
    }

    private func clock(_ key: WritableKeyPath<SnoozeTimes, String>) -> some View {
        let binding = Binding<Date>(get: {
            let c = SnoozeTimes.clock(times[keyPath: key], fallback: SnoozeTimes.defaults[keyPath: key])
            return Calendar.current.date(bySettingHour: c.hour, minute: c.minute, second: 0, of: Date()) ?? Date()
        }, set: { d in
            let c = Calendar.current.dateComponents([.hour, .minute], from: d)
            save { $0[keyPath: key] = SnoozeTimes.format(hour: c.hour ?? 8, minute: c.minute ?? 0) }
        })
        return DatePicker("", selection: binding, displayedComponents: .hourAndMinute)
            .labelsHidden()
            .datePickerStyle(.field)
            .fixedSize()
    }

    private func save(_ change: (inout SnoozeTimes) -> Void) {
        var t = times
        change(&t)
        guard t != times else { return }
        Task { await store.setAccount(.snoozeTimes, JSONValue.of(t)) }
    }
}

// MARK: - Keyboard shortcuts

/// Single-key shortcuts on or off, and rebinding each action (web ShortcutSettings).
struct ShortcutsPane: View {
    @Environment(SettingsStore.self) private var store
    @Environment(\.settingsNavigate) private var navigate
    @State private var recording: String?
    @State private var note: String?

    private var custom: [String: String] { store.account.customShortcuts }
    private var set: SettingsShortcuts.KeySet { SettingsShortcuts.KeySet(setting: store.account.shortcuts.rawValue) }

    var body: some View {
        Form {
            Section {
                Picker(selection: store.binding(\.shortcuts, .shortcuts)) {
                    Text("Gmail").tag(SettingsAccount.ShortcutMode.default)
                    Text("Outlook").tag(SettingsAccount.ShortcutMode.outlook)
                    Text("Off").tag(SettingsAccount.ShortcutMode.off)
                } label: {
                    Text("Keys")
                    switch store.account.shortcuts {
                    case .default: Text("Gmail's single keys: E archives, J and K move, R replies.")
                    case .outlook: Text("Outlook's keys: ⌘ with a letter, Delete, F1, F3. E is the only single letter.")
                    case .off: Text("Only shortcuts with ⌘. For VoiceOver and keyboard tools that use the same keys.")
                    }
                }
                .pickerStyle(.segmented)
            } footer: {
                Text(set == .outlook ? "Press F1 on any screen to see them all. ⌘K opens the command palette."
                                     : "Press ? on any screen to see them all. ⌘K opens the command palette.").foregroundStyle(.secondary)
            }
            ForEach(SettingsShortcuts.groups, id: \.self) { g in
                Section(SettingsShortcuts.groupTitle(g)) {
                    ForEach(SettingsShortcuts.defs(in: set).filter { $0.group == g }) { def in row(def) }
                    ForEach(SettingsShortcuts.fixed.filter { $0.group == g && ($0.id != "fixed.tags" || set != .off) }) { def in
                        LabeledContent {
                            if def.id == "fixed.tags" {
                                HStack(spacing: 4) {
                                    SettingsKeys(keys: "1")
                                    Text(verbatim: "–").foregroundStyle(.secondary)
                                    SettingsKeys(keys: "9")
                                }
                            } else {
                                SettingsKeys(keys: def.keys)
                            }
                        } label: {
                            Text(def.label)
                            Text(def.id == "fixed.tags" ? "Tags in the order of the sidebar." : "Always this key.")
                        }
                    }
                }
            }
        }
        .formStyle(.grouped)
    }

    @ViewBuilder private func row(_ def: SettingsShortcuts.Def) -> some View {
        if !def.rebindable {
            LabeledContent {
                SettingsKeys(keys: store.account.sendShortcut.rawValue)
            } label: {
                Text(def.label)
                Button("Follows “Send with”. Change it in Reading & Sending.") { navigate(.reading) }.buttonStyle(.link)
            }
        } else {
            let keys = SettingsShortcuts.bindings(custom, set: set)[def.id] ?? ""
            let isCustom = custom[def.id] != nil
            let clash = recording == def.id ? nil : SettingsShortcuts.conflict(for: def.id, keys: keys, custom: custom, set: set)
            LabeledContent {
                HStack(spacing: 8) {
                    if recording == def.id {
                        ShortcutRecorder(id: def.id, custom: custom, set: set, onDone: { k in
                            recording = nil
                            setKeys(def.id, k)
                        }, onCancel: { recording = nil })
                    } else {
                        if keys.isEmpty { Text("None").foregroundStyle(.tertiary) } else { SettingsKeys(keys: keys) }
                        if !isCustom, let alt = def.keys(in: set).dropFirst().first {
                            Text("or").foregroundStyle(.secondary).font(.caption)
                            SettingsKeys(keys: alt)
                        }
                    }
                    Menu {
                        Button(recording == def.id ? "Stop Recording" : "Change…") { recording = recording == def.id ? nil : def.id }
                        if !keys.isEmpty { Button("Remove") { setKeys(def.id, "") } }
                        if isCustom { Button("Reset to \(SettingsShortcuts.display(def.keys(in: set).first ?? "").joined(separator: " "))") { setKeys(def.id, nil) } }
                    } label: {
                        Image(systemName: "ellipsis.circle")
                    }
                    .menuStyle(.borderlessButton)
                    .menuIndicator(.hidden)
                    .fixedSize()
                }
            } label: {
                Text(def.label)
                if let clash {
                    Text("Also used by “\(SettingsShortcuts.label(clash))”: only one of them works. Change one.").foregroundStyle(.red)
                }
            }
            .contentShape(Rectangle())
            .onTapGesture(count: 2) { recording = def.id }
        }
    }

    private func setKeys(_ id: String, _ keys: String?) {
        var next = custom
        if let keys { next[id] = keys } else { next.removeValue(forKey: id) }
        Task { await store.setAccount(.customShortcuts, JSONValue.of(next)) }
    }
}

/// Key caps for a combo ("mod+k" → ⌘K, "g i" → G then I).
struct SettingsKeys: View {
    var keys: String
    var body: some View {
        HStack(spacing: 4) {
            ForEach(Array(SettingsShortcuts.display(keys).enumerated()), id: \.offset) { _, t in
                if t == "then" {
                    Text("then").font(.caption).foregroundStyle(.secondary)
                } else {
                    Text(t)
                        .font(.system(.callout, design: .rounded).weight(.medium))
                        .padding(.horizontal, 6)
                        .padding(.vertical, 1)
                        .frame(minWidth: 22)
                        .background(.quaternary.opacity(0.6), in: RoundedRectangle(cornerRadius: 5))
                        .overlay(RoundedRectangle(cornerRadius: 5).strokeBorder(.separator))
                }
            }
        }
    }
}

/// Records a shortcut: any key can start a two-key sequence; keys already used are refused
/// with the reason; Esc cancels (web Recorder).
private struct ShortcutRecorder: View {
    var id: String
    var custom: [String: String]
    var set: SettingsShortcuts.KeySet
    var onDone: (String) -> Void
    var onCancel: () -> Void
    @State private var first: String?
    @State private var clash: (keys: String, other: String)?
    @State private var monitor: Any?
    @State private var timer: Task<Void, Never>?

    var body: some View {
        Group {
            if let clash {
                HStack(spacing: 4) {
                    SettingsKeys(keys: clash.keys)
                    Text("is used by “\(SettingsShortcuts.label(clash.other))”. Press other keys, or Esc to cancel.").foregroundStyle(.red)
                }
            } else if let first {
                HStack(spacing: 4) { SettingsKeys(keys: first); Text("then… (a second key, or wait)").foregroundStyle(.secondary) }
            } else {
                Text("Press the keys… Esc cancels").foregroundStyle(Color.brand)
            }
        }
        .font(.callout)
        .padding(.horizontal, 8)
        .padding(.vertical, 3)
        .background(Color.brand.opacity(0.08), in: RoundedRectangle(cornerRadius: 6))
        .onAppear(perform: start)
        .onDisappear(perform: stop)
    }

    private func start() {
        monitor = NSEvent.addLocalMonitorForEvents(matching: [.keyDown]) { e in
            handle(e)
            return nil
        }
    }

    private func stop() {
        if let monitor { NSEvent.removeMonitor(monitor) }
        monitor = nil
        timer?.cancel()
    }

    private func handle(_ e: NSEvent) {
        timer?.cancel()
        let named: String? = switch e.keyCode {
        case 53: "esc"
        case 36, 76: "enter"
        case 126: "arrowup"
        case 125: "arrowdown"
        case 123: "arrowleft"
        case 124: "arrowright"
        case 51: "backspace"
        case 117: "delete"
        case 122: "f1"
        case 99: "f3"
        default: nil
        }
        let f = e.modifierFlags
        let chars = (f.contains(.command) ? e.charactersIgnoringModifiers : e.characters) ?? ""
        guard named != nil || !chars.isEmpty else { return }
        let combo = SettingsShortcuts.combo(characters: chars, command: f.contains(.command), option: f.contains(.option), shift: f.contains(.shift), named: named)
        switch SettingsShortcuts.record(first: first, combo: combo) {
        case .cancel: onCancel()
        case .done(let keys): finish(keys)
        case .wait(let k):
            clash = nil
            first = k
            timer = Task {
                try? await Task.sleep(for: .milliseconds(900))
                if !Task.isCancelled { finish(k) }
            }
        }
    }

    private func finish(_ keys: String) {
        first = nil
        if let other = SettingsShortcuts.conflict(for: id, keys: keys, custom: custom, set: set) {
            clash = (keys, other)
        } else {
            stop()
            onDone(keys)
        }
    }
}

// MARK: - AI assist

/// Optional AI features with the user's own key (web AiSettings).
struct AIPane: View {
    @Environment(SettingsStore.self) private var store
    @Environment(AppSession.self) private var session
    private var mail: MailStore? { session.store }
    @State private var config: SettingsLoad<SettingsAIConfig> = .loading
    @State private var provider = "anthropic"
    @State private var model = ""
    @State private var baseUrl = ""
    @State private var apiKey = ""
    @State private var action = SettingsAction()
    @State private var saved = false

    private var available: Bool { store.hub?.has("ai") == true }
    private var screening: Bool { store.hub?.has("aiScreening") == true }
    private var choice: AIProviderChoice { AIProviderChoice(rawValue: provider) ?? .anthropic }
    /// Screening needs a provider that is saved and usable.
    private var ready: Bool {
        if case .loaded(let c) = config { return c.ready }
        return false
    }

    var body: some View {
        Form {
            if !available {
                Section {
                    LabeledContent {
                        EmptyView()
                    } label: {
                        Text("Your Hub doesn't offer AI assist yet")
                        Text("Update the Hub to the latest version to use it.")
                    }
                }
            } else {
                Section {
                    Toggle(isOn: store.binding(\.aiEnabled, .aiEnabled)) {
                        Text("Show AI buttons")
                        Text("Adds Summarize to conversations and Draft with AI to replies.")
                    }
                }
                Section("AI service") {
                    switch config {
                    case .loading: SettingsPaneLoading()
                    case .failed(let m): SettingsLoadFailed(message: m) { await load() }
                    case .loaded(let c):
                        Picker("Provider", selection: $provider) {
                            Text("Anthropic").tag(AIProviderChoice.anthropic.rawValue)
                            Text("OpenAI").tag(AIProviderChoice.openai.rawValue)
                            Text("Other (OpenAI-compatible)").tag(AIProviderChoice.compatible.rawValue)
                        }
                        .pickerStyle(.menu)
                        .onChange(of: provider) { baseUrl = choice.field(from: baseUrl) }
                        TextField(text: $model, prompt: Text(verbatim: choice == .anthropic ? String(localized: "Automatic") : choice == .openai ? "gpt-5-mini" : "llama3.1")) {
                            Text("Model")
                            Text(choice == .anthropic ? "Leave it empty to use Haiku for summaries and Sonnet for drafting. A model you enter is used for both." : "The model name your service expects. It's used for summaries and drafting.")
                        }
                        if choice == .compatible {
                            TextField(text: $baseUrl, prompt: Text("http://ollama.local:11434/v1")) {
                                Text("Web address")
                                Text("For example http://ollama.local:11434/v1")
                            }
                        }
                        SecureField(text: $apiKey, prompt: Text(c.hasKey ? "••••••••" : "")) {
                            Text("API key")
                            Text(c.hasKey ? "A key is saved on your Hub. Enter a new one to replace it." : "Saved on your Hub, encrypted.")
                        }
                        HStack {
                            if let e = action.error { Text(e).foregroundStyle(.red).font(.callout) } else if saved { Label("AI settings saved", systemImage: "checkmark.circle.fill").foregroundStyle(.green).font(.callout) }
                            Spacer()
                            Button("Save") { save() }.keyboardShortcut(.defaultAction).disabled(action.busy)
                        }
                    }
                }
                if screening {
                    Section {
                        Picker("Check new mail for scams", selection: store.binding(\.aiScreening, .aiScreening)) {
                            Text("Off").tag(AiScreening.off)
                            Text("Show a rating").tag(AiScreening.rate)
                            Text("Show a rating and move scams to Spam").tag(AiScreening.spam)
                        }
                        .pickerStyle(.radioGroup)
                        .disabled(!ready)
                    } footer: {
                        Text("Only mail from people you don't know is checked. Its sender, subject, links and text are sent to your AI provider. Postern's own checks always run, also without AI.")
                            .foregroundStyle(.secondary)
                    }
                }
            }
        }
        .formStyle(.grouped)
        .task { if available { await load() } }
    }

    private func load() async {
        do {
            let c = try await store.api.aiConfig()
            config = .loaded(c)
            provider = AIProviderChoice(provider: c.provider, baseUrl: c.baseUrl).rawValue
            mail?.noteAIConfig(c)
            model = c.model
            baseUrl = c.baseUrl ?? ""
        } catch { config = .failed(SettingsErrorText.describe(error)) }
    }

    private func save() {
        saved = false
        action.run(fallback: String(localized: "The AI settings weren't saved. Try again.")) {
            let url = choice.baseUrl(typed: baseUrl)
            let c = try await store.api.setAIConfig(provider: choice.provider, model: model.isEmpty ? nil : model, baseUrl: url, apiKey: apiKey.isEmpty ? nil : apiKey)
            config = .loaded(c)
            mail?.noteAIConfig(c)
            apiKey = ""
            saved = true
        }
    }
}
