import PosternKit
import SwiftUI

/// Every settings screen, grouped like the web app's settings (features/settings/sections.ts).
enum SettingsPane: String, CaseIterable, Identifiable, Hashable {
    case account, security, devices
    case mailboxes, identities, spaces, tags, senders, splitInbox, templates
    case rules, ruleActivity, captured, queue
    case notifications, appearance, reading, shortcuts, ai, thisMac
    case hub

    var id: String { rawValue }

    enum Group: String, CaseIterable {
        case you = "You", mail = "Mail", rules = "Rules", app = "App", hub = "Hub"
    }

    var group: Group {
        switch self {
        case .account, .security, .devices: .you
        case .mailboxes, .identities, .spaces, .tags, .senders, .splitInbox, .templates: .mail
        case .rules, .ruleActivity, .captured, .queue: .rules
        case .notifications, .appearance, .reading, .shortcuts, .ai, .thisMac: .app
        case .hub: .hub
        }
    }

    var title: String {
        switch self {
        case .account: "Account"
        case .security: "Security"
        case .devices: "Devices"
        case .mailboxes: "Mailboxes"
        case .identities: "Identities & Signatures"
        case .spaces: "Spaces"
        case .tags: "Tags"
        case .senders: "Senders"
        case .splitInbox: "Split Inbox"
        case .templates: "Templates"
        case .rules: "Rules"
        case .ruleActivity: "Rule Activity"
        case .captured: "Captured Mail"
        case .queue: "Sending Queue"
        case .notifications: "Notifications"
        case .appearance: "Appearance"
        case .reading: "Reading & Sending"
        case .shortcuts: "Keyboard Shortcuts"
        case .ai: "AI Assist"
        case .thisMac: "This Mac"
        case .hub: "Hub Administration"
        }
    }

    var symbol: String {
        switch self {
        case .account: "person.crop.circle.fill"
        case .security: "lock.fill"
        case .devices: "laptopcomputer.and.iphone"
        case .mailboxes: "tray.2.fill"
        case .identities: "signature"
        case .spaces: "square.stack.3d.up.fill"
        case .tags: "tag.fill"
        case .senders: "person.2.fill"
        case .splitInbox: "rectangle.split.3x1.fill"
        case .templates: "doc.text.fill"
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
        case .identities: .indigo
        case .spaces: .purple
        case .tags: .orange
        case .senders: .green
        case .splitInbox: .cyan
        case .templates: .brown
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
                        Section(g.rawValue) {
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
                .navigationTitle(pane.wrappedValue?.title ?? "Settings")
                .safeAreaInset(edge: .top, spacing: 0) {
                    if let e = store.changeError {
                        SettingsErrorBanner(message: e) { store.changeError = nil }
                            .padding(.horizontal, 20).padding(.top, 10)
                    }
                }
        }
        .frame(minWidth: 820, idealWidth: 900, minHeight: 560, idealHeight: 680)
        .environment(\.settingsNavigate) { p in paneRaw = p.rawValue }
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
            case .identities: IdentitiesPane()
            case .spaces: SpacesPane()
            case .tags: TagsPane()
            case .senders: SendersPane()
            case .splitInbox: SplitInboxPane()
            case .templates: TemplatesPane()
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
