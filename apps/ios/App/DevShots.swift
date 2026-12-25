#if DEBUG
import PosternKit
import SwiftUI

/// Development only, for the App Store screenshots (scripts/store-shots/ios.sh):
/// POSTERN_DEV_DEMO=<path to a DemoHub snapshot> starts in the demo, and
/// POSTERN_DEV_SHOW=inbox | mailboxes | thread:<n> | search:<text> | compose:<mailto link> opens a screen.
@MainActor
enum DevShots {
    private static let env = ProcessInfo.processInfo.environment

    static func startDemo(_ session: AppSession) async -> Bool {
        guard let path = env["POSTERN_DEV_DEMO"], let data = FileManager.default.contents(atPath: path),
              let demo = DemoHub(snapshot: data) else { return false }
        await session.startDemo(demo)
        return true
    }

    static func show(_ model: MailModel, column: Binding<NavigationSplitViewColumn>, columns: Binding<NavigationSplitViewVisibility>, wide: Bool) async {
        guard let show = env["POSTERN_DEV_SHOW"] else { return }
        try? await Task.sleep(for: .seconds(2))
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
