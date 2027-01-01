import PosternKit
import SwiftUI

/// Every settings screen, grouped like the web app's settings (features/settings/sections.ts).
enum SettingsPane: String, CaseIterable, Identifiable, Hashable {
    case account, security, devices
    case mailboxes, outOfOffice, identities, signatures, signing, spaces, tags, senders, splitInbox, templates, importExport
    case rules, ruleActivity, captured, queue, importRules
    case notifications, appearance, reading, shortcuts, ai, thisMac
    case hubStatus, hubUpdates, hubSettings, hubPeople, hubInvites, hubSignIn, hubMailboxes

    var id: String { rawValue }

    enum Group: String, CaseIterable {
        case you, mail, rules, app, hub

        var title: String {
            switch self {
            case .you: String(localized: "You")
            case .mail: String(localized: "Mail")
            case .rules: String(localized: "Rules")
            case .app: String(localized: "App")
            case .hub: String(localized: "Hub")
            }
        }
    }

    var group: Group {
        switch self {
        case .account, .security, .devices: .you
        case .mailboxes, .outOfOffice, .identities, .signatures, .signing, .spaces, .tags, .senders, .splitInbox, .templates, .importExport: .mail
        case .rules, .ruleActivity, .captured, .queue, .importRules: .rules
        case .notifications, .appearance, .reading, .shortcuts, .ai, .thisMac: .app
        case .hubStatus, .hubUpdates, .hubSettings, .hubPeople, .hubInvites, .hubSignIn, .hubMailboxes: .hub
        }
    }

    var title: String {
        switch self {
        case .account: String(localized: "Account")
        case .security: String(localized: "Security")
        case .devices: String(localized: "Devices")
        case .mailboxes: String(localized: "Mailboxes")
        case .outOfOffice: String(localized: "Out of Office")
        case .importRules: String(localized: "Switching to Postern")
        case .identities: String(localized: "Identities & Signatures")
        case .signatures: String(localized: "Signatures")
        case .signing: String(localized: "Digital Signatures")
        case .spaces: String(localized: "Spaces")
        case .tags: String(localized: "Tags")
        case .senders: String(localized: "Senders")
        case .splitInbox: String(localized: "Split Inbox")
        case .templates: String(localized: "Templates")
        case .importExport: String(localized: "Import and Export")
        case .rules: String(localized: "Rules")
        case .ruleActivity: String(localized: "Rule Activity")
        case .captured: String(localized: "Captured Mail")
        case .queue: String(localized: "Sending Queue")
        case .notifications: String(localized: "Notifications")
        case .appearance: String(localized: "Appearance")
        case .reading: String(localized: "Reading & Sending")
        case .shortcuts: String(localized: "Keyboard Shortcuts")
        case .ai: String(localized: "AI Assist")
        case .thisMac: String(localized: "This Mac")
        case .hubStatus: String(localized: "Status")
        case .hubUpdates: String(localized: "Updates")
        case .hubSettings: String(localized: "Your Hub")
        case .hubPeople: String(localized: "People")
        case .hubInvites: String(localized: "Invites")
        case .hubSignIn: String(localized: "Google & Microsoft")
        case .hubMailboxes: String(localized: "Hub Mailboxes")
        }
    }

    var symbol: String {
        switch self {
        case .account: "person.crop.circle.fill"
        case .security: "lock.fill"
        case .devices: "laptopcomputer.and.iphone"
        case .mailboxes: "tray.2.fill"
        case .outOfOffice: "airplane"
        case .importRules: "square.and.arrow.down.fill"
        case .identities: "at"
        case .signatures: "signature"
        case .signing: "checkmark.seal.fill"
        case .spaces: "square.stack.3d.up.fill"
        case .tags: "tag.fill"
        case .senders: "person.2.fill"
        case .splitInbox: "rectangle.split.3x1.fill"
        case .templates: "doc.text.fill"
        case .importExport: "square.and.arrow.down.on.square.fill"
        case .rules: "line.3.horizontal.decrease.circle.fill"
        case .ruleActivity: "clock.arrow.circlepath"
        case .captured: "archivebox.fill"
        case .queue: "paperplane.fill"
        case .notifications: "bell.badge.fill"
        case .appearance: "paintpalette.fill"
        case .reading: "envelope.open.fill"
        case .shortcuts: "keyboard.fill"
        case .ai: "sparkles"
        case .thisMac: "desktopcomputer"
        case .hubStatus: "gauge.with.dots.needle.67percent"
        case .hubUpdates: "arrow.down.circle.fill"
        case .hubSettings: "server.rack"
        case .hubPeople: "person.2.fill"
        case .hubInvites: "envelope.badge.person.crop"
        case .hubSignIn: "key.fill"
        case .hubMailboxes: "tray.2.fill"
        }
    }

    /// Calm, System-Settings-like tile colours: deeper hues, white glyphs with good contrast.
    var tint: Color {
        switch self {
        case .account: Color(red: 0.2, green: 0.45, blue: 0.85)
        case .security: Color(red: 0.42, green: 0.44, blue: 0.48)
        case .devices: Color(red: 0.16, green: 0.55, blue: 0.4)
        case .mailboxes: .brand
        case .outOfOffice: Color(red: 0.8, green: 0.32, blue: 0.52)
        case .importRules: Color(red: 0.14, green: 0.46, blue: 0.62)
        case .identities: Color(red: 0.36, green: 0.36, blue: 0.78)
        case .signatures: Color(red: 0.14, green: 0.46, blue: 0.62)
        case .signing: Color(red: 0.16, green: 0.55, blue: 0.4)
        case .spaces: Color(red: 0.58, green: 0.33, blue: 0.75)
        case .tags: Color(red: 0.88, green: 0.5, blue: 0.14)
        case .senders: Color(red: 0.25, green: 0.6, blue: 0.32)
        case .splitInbox: Color(red: 0.14, green: 0.46, blue: 0.62)
        case .templates: Color(red: 0.55, green: 0.4, blue: 0.28)
        case .importExport: Color(red: 0.3, green: 0.34, blue: 0.62)
        case .rules: Color(red: 0.3, green: 0.34, blue: 0.62)
        case .ruleActivity: Color(red: 0.42, green: 0.44, blue: 0.48)
        case .captured: Color(red: 0.8, green: 0.42, blue: 0.2)
        case .queue: Color(red: 0.2, green: 0.45, blue: 0.85)
        case .notifications: Color(red: 0.84, green: 0.27, blue: 0.27)
        case .appearance: Color(red: 0.8, green: 0.32, blue: 0.52)
        case .reading: .brand
        case .shortcuts: Color(red: 0.42, green: 0.44, blue: 0.48)
        case .ai: Color(red: 0.58, green: 0.33, blue: 0.75)
        case .thisMac: Color(red: 0.36, green: 0.4, blue: 0.46)
        case .hubStatus: Color(red: 0.16, green: 0.55, blue: 0.4)
        case .hubUpdates: Color(red: 0.2, green: 0.45, blue: 0.85)
        case .hubSettings: Color(red: 0.25, green: 0.28, blue: 0.34)
        case .hubPeople: Color(red: 0.88, green: 0.5, blue: 0.14)
        case .hubInvites: Color(red: 0.58, green: 0.33, blue: 0.75)
        case .hubSignIn: Color(red: 0.42, green: 0.44, blue: 0.48)
        case .hubMailboxes: Color(red: 0.84, green: 0.27, blue: 0.27)
        }
    }
}

/// A System-Settings-style tile: the glyph is fitted into a fixed inner box (about 60% of the
/// tile), so wide symbols shrink to keep comfortable padding on every side.
struct SettingsIconTile: View {
    var symbol: String
    var tint: Color
    var size: CGFloat = 22

    var body: some View {
        RoundedRectangle(cornerRadius: size * 0.27, style: .continuous)
            .fill(tint.gradient)
            .frame(width: size, height: size)
            .overlay {
                Image(systemName: symbol)
                    .resizable()
                    .scaledToFit()
                    .fontWeight(.semibold)
                    .foregroundStyle(.white)
                    .frame(width: size * 0.6, height: size * 0.6)
            }
    }
}

extension SettingsPane {
    static let openRequest = Notification.Name("app.postern.settings.open")
    /// A mailbox to sign in again, asked for from the sidebar; the Mailboxes screen takes it.
    @MainActor static var reconnectRequested: ID?
    /// A screen asked for before the Settings window was open.
    @MainActor static var requested: SettingsPane?

    /// Opens the Settings window at `pane` (the command palette's "Settings: …").
    @MainActor static func open(_ pane: SettingsPane) {
        requested = pane
        NotificationCenter.default.post(name: openRequest, object: pane.rawValue)
        NSApp.sendAction(Selector(("showSettingsWindow:")), to: nil, from: nil)
        NSApp.activate()
    }
}

/// Postern ▸ Settings…: a sidebar of every settings screen, like System Settings.
struct SettingsView: View {
    var body: some View {
        WithSettingsStore { _ in SettingsWindowContent() }
    }
}

struct SettingsWindowContent: View {
    @Environment(SettingsStore.self) private var store
    @SceneStorage("settings.pane") private var paneRaw = SettingsPane.account.rawValue
    @State private var search = ""

    private var pane: Binding<SettingsPane?> {
        Binding(get: { SettingsPane(rawValue: paneRaw) ?? .account }, set: { paneRaw = ($0 ?? .account).rawValue })
    }

    /// With the signature library, signatures have their own screen.
    private var hasSignatureLibrary: Bool { store.hub?.has(MailCapability.signatureLibrary) == true }

    private func title(_ p: SettingsPane) -> String {
        p == .identities && hasSignatureLibrary ? String(localized: "Identities") : p.title
    }

    private var visiblePanes: [SettingsPane] {
        SettingsPane.allCases.filter { p in
            (p.group != .hub || store.isAdmin) && (p != .signatures || hasSignatureLibrary)
                && (search.isEmpty || title(p).localizedCaseInsensitiveContains(search) || p.group.title.localizedCaseInsensitiveContains(search))
        }
    }

    var body: some View {
        NavigationSplitView {
            List(selection: pane) {
                ForEach(SettingsPane.Group.allCases, id: \.self) { g in
                    let items = visiblePanes.filter { $0.group == g }
                    if !items.isEmpty {
                        Section(g.title) {
                            ForEach(items) { p in
                                Label {
                                    Text(title(p))
                                } icon: {
                                    SettingsIconTile(symbol: p.symbol, tint: p.tint)
                                }
                                .tag(p)
                            }
                        }
                    }
                }
            }
            .frame(minWidth: 215)
            .navigationSplitViewColumnWidth(min: 215, ideal: 225, max: 280)
            .searchable(text: $search, placement: .sidebar, prompt: "Search")
            .toolbar(removing: .sidebarToggle)
        } detail: {
            detail
                .navigationTitle(pane.wrappedValue.map(title) ?? String(localized: "Settings"))
                .safeAreaInset(edge: .top, spacing: 0) {
                    if let e = store.changeError {
                        SettingsErrorBanner(message: e) { store.changeError = nil }
                            .padding(.horizontal, 20).padding(.top, 10)
                    }
                }
        }
        .frame(minWidth: 820, idealWidth: 900, minHeight: 560, idealHeight: 680)
        .environment(\.settingsNavigate) { p in paneRaw = p.rawValue }
        .onAppear {
            if let p = SettingsPane.requested { paneRaw = p.rawValue }
            SettingsPane.requested = nil
        }
        .onReceive(NotificationCenter.default.publisher(for: SettingsPane.openRequest)) { note in
            if let raw = note.object as? String, SettingsPane(rawValue: raw) != nil { paneRaw = raw }
            SettingsPane.requested = nil
        }
        #if DEBUG
        .modifier(SettingsDevLaunchModifier(paneRaw: $paneRaw))
        #endif
    }

    @ViewBuilder private var detail: some View {
        if let e = store.loadError, !store.loaded {
            SettingsLoadFailed(message: e) { await store.load() }
        } else if !store.loaded {
            SettingsPaneLoading()
        } else {
            Group { switch pane.wrappedValue ?? .account {
            case .account: AccountPane()
            case .security: SecurityPane()
            case .devices: DevicesPane()
            case .mailboxes: MailboxesPane()
            case .outOfOffice: OutOfOfficePane()
            case .importRules: RuleImportPane()
            case .identities: IdentitiesPane()
            case .signatures: SignaturesPane()
            case .signing: SigningPane()
            case .spaces: SpacesPane()
            case .tags: TagsPane()
            case .senders: SendersPane()
            case .splitInbox: SplitInboxPane()
            case .templates: TemplatesPane()
            case .importExport: ImportExportPane()
            case .rules: RulesPane()
            case .ruleActivity: RuleActivityPane(ruleId: nil)
            case .captured: CapturedMailPane()
            case .queue: SendingQueuePane()
            case .notifications: NotificationsPane()
            case .appearance: AppearancePane()
            case .reading: ReadingPane()
            case .shortcuts: ShortcutsPane()
            case .ai: AIPane()
            case .thisMac: ThisMacPane()
            case .hubStatus: AdminStatusPane()
            case .hubUpdates: AdminUpdatesPane()
            case .hubSettings: AdminHubPane()
            case .hubPeople: AdminPeoplePane()
            case .hubInvites: AdminInvitesPane()
            case .hubSignIn: AdminProvidersPane()
            case .hubMailboxes: AdminHealthPane()
            } }
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
        }
    }
}
