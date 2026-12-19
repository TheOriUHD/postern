import PosternKit
import SwiftUI

/// Every settings screen, grouped like the web app's settings (features/settings/sections.ts).
enum SettingsPane: String, CaseIterable, Identifiable, Hashable {
    case account, security, devices
    case mailboxes, outOfOffice, identities, spaces, tags, senders, splitInbox, templates, importExport
    case rules, ruleActivity, captured, queue, importRules
    case notifications, appearance, reading, shortcuts, ai, thisMac
    case hub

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
        case .mailboxes, .outOfOffice, .identities, .spaces, .tags, .senders, .splitInbox, .templates, .importExport: .mail
        case .rules, .ruleActivity, .captured, .queue, .importRules: .rules
        case .notifications, .appearance, .reading, .shortcuts, .ai, .thisMac: .app
        case .hub: .hub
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
        case .hub: String(localized: "Hub Administration")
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
        case .identities: "signature"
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
        case .hub: "server.rack"
        }
    }

    var tint: Color {
        switch self {
        case .account: .blue
        case .security: .gray
        case .devices: .teal
        case .mailboxes: .brand
        case .outOfOffice: .teal
        case .importRules: .green
        case .identities: .indigo
        case .spaces: .purple
        case .tags: .orange
        case .senders: .green
        case .splitInbox: .cyan
        case .templates: .brown
        case .importExport: .teal
        case .rules: .indigo
        case .ruleActivity: .gray
        case .captured: .orange
        case .queue: .blue
        case .notifications: .red
        case .appearance: .pink
        case .reading: .brand
        case .shortcuts: .gray
        case .ai: .purple
        case .thisMac: .gray
        case .hub: .black
        }
    }
}

extension SettingsPane {
    static let openRequest = Notification.Name("app.postern.settings.open")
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

    private var visiblePanes: [SettingsPane] {
        SettingsPane.allCases.filter { p in
            (p != .hub || store.isAdmin) && (search.isEmpty || p.title.localizedCaseInsensitiveContains(search) || p.group.rawValue.localizedCaseInsensitiveContains(search))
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
                                    Text(p.title)
                                } icon: {
                                    Image(systemName: p.symbol)
                                        .font(.system(size: 11, weight: .semibold))
                                        .foregroundStyle(.white)
                                        .frame(width: 22, height: 22)
                                        .background(p.tint.gradient, in: RoundedRectangle(cornerRadius: 6, style: .continuous))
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
                .navigationTitle(pane.wrappedValue?.title ?? String(localized: "Settings"))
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
            case .hub: HubSummaryPane()
            } }
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
        }
    }
}
