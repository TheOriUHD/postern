#if DEBUG
import PosternKit
import SwiftUI

/// Development only, for the App Store screenshots (scripts/store-shots/ios.sh):
/// POSTERN_DEV_DEMO=<path to a DemoHub snapshot> starts in the demo, and
/// POSTERN_DEV_SHOW=inbox | list | mailboxes | thread:<n> | id:<thread> | search:<text> | compose:<mailto link> |
/// ai (Settings ▸ AI) | appearance (Settings ▸ Appearance) | signatures[:edit|new|hand|address] (Settings ▸ Signatures) opens a screen. POSTERN_DEV_SET=columns,bottom,ai changes settings first.
@MainActor
enum DevShots {
    private static let env = ProcessInfo.processInfo.environment

    static var opensAI: Bool { env["POSTERN_DEV_SHOW"] == "ai" }
    static var opensAppearance: Bool { env["POSTERN_DEV_SHOW"] == "appearance" }
    static var opensSignatures: Bool { env["POSTERN_DEV_SHOW"]?.hasPrefix("signatures") == true }
    /// "signatures:<what>": the editor for the first one, a new one, a handwritten one, or an address's page.
    static var signaturesTarget: String { env["POSTERN_DEV_SHOW"]?.split(separator: ":").dropFirst().first.map(String.init) ?? "" }

    static func startDemo(_ session: AppSession) async -> Bool {
        guard let path = env["POSTERN_DEV_DEMO"], let data = FileManager.default.contents(atPath: path),
              let demo = DemoHub(snapshot: data) else { return false }
        await session.startDemo(demo)
        return true
    }

    static func show(_ model: MailModel, column: Binding<NavigationSplitViewColumn>, columns: Binding<NavigationSplitViewVisibility>, wide: Bool) async {
        guard let show = env["POSTERN_DEV_SHOW"] else { return }
        try? await Task.sleep(for: .seconds(2))
        let set = Set((env["POSTERN_DEV_SET"] ?? "").split(separator: ",").map(String.init))
        if set.contains("columns") { model.setListLayout(.columns) }
        for pane in ["bottom", "off", "right"] where set.contains(pane) {
            try? await model.store.updateAccount(SettingsPatch(account: ["readingPane": .string(pane)])) { $0.readingPane = pane }
        }
        if set.contains("ai") {
            try? await model.store.updateAccount(SettingsPatch(account: ["aiEnabled": .bool(true)])) { $0.aiEnabled = true }
            _ = try? await model.store.api.setAIConfig(provider: "openai-compatible", model: nil, baseUrl: AIProviderChoice.openAIBase, apiKey: "test-key")
        }
        try? await Task.sleep(for: .seconds(1))
        let parts = show.split(separator: ":", maxSplits: 1).map(String.init)
        let arg = parts.count > 1 ? parts[1] : ""
        func open(_ n: Int) {
            guard model.list.threads.indices.contains(n) else { return }
            model.selectedRow = model.list.threads[n].rowKey
            column.wrappedValue = .detail
        }
        switch parts[0] {
        case "mailboxes":
            if wide { open(Int(arg) ?? 0); columns.wrappedValue = .all } else { model.place = nil; column.wrappedValue = .sidebar }
        case "thread": open(Int(arg) ?? 0)
        case "id":
            model.selectedRow = arg
            model.openThread = arg
            column.wrappedValue = .detail
        case "list": break
        case "ai", "appearance", "signatures": model.showingSettings = true
        case "search":
            if wide { open(0) }
            model.searchText = arg
            model.submitSearch()
        case "compose":
            if wide { open(0) }
            if let link = MailtoLink.parse(arg) { model.composing = ComposeRequest(kind: .mailto(link)) }
        default: if wide { open(0) }
        }
    }
}
#endif
