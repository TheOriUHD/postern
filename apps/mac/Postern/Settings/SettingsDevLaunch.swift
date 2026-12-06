#if DEBUG
import AppKit
import PosternKit
import SwiftUI

/// Development only (Debug builds): open the Settings window on launch, at a given pane, and
/// optionally the rule editor or the admin window, so scripts can screenshot every screen of
/// a development build without driving the UI.
///   POSTERN_DEV_SETTINGS_PANE=<SettingsPane raw value>
///   POSTERN_DEV_SETTINGS_OPEN=admin | rule:new | rule:<rule id> | rule:<rule id>:activity
enum SettingsDevLaunch {
    static var env: [String: String] { ProcessInfo.processInfo.environment }

    /// Called once the app has finished launching: picks Postern ▸ Settings… like the menu does.
    @MainActor static func openIfAsked() {
        guard env["POSTERN_DEV_SETTINGS_PANE"] != nil || env["POSTERN_DEV_SETTINGS_OPEN"] != nil else { return }
        Task { @MainActor in
            try? await Task.sleep(for: .seconds(1.5))
            guard let appMenu = NSApp.mainMenu?.items.first?.submenu,
                  let i = appMenu.items.firstIndex(where: { $0.keyEquivalent == "," && $0.keyEquivalentModifierMask == .command }) else { return }
            NSApp.activate()
            appMenu.performActionForItem(at: i)
        }
        // POSTERN_DEV_SNAPSHOT=/path.png [POSTERN_DEV_SNAPSHOT_WINDOW=title] [POSTERN_DEV_SNAPSHOT_DELAY=s]:
        // draws that window (title bar included) into a PNG from its own views, which works
        // while the screen is locked, then quits.
        if let path = env["POSTERN_DEV_SNAPSHOT"] {
            let want = env["POSTERN_DEV_SNAPSHOT_WINDOW"] ?? ""
            let delay = Double(env["POSTERN_DEV_SNAPSHOT_DELAY"] ?? "") ?? 8
            Task { @MainActor in
                try? await Task.sleep(for: .seconds(delay))
                let windows = NSApp.windows.filter { $0.isVisible && !$0.title.isEmpty }
                let w = windows.first { !want.isEmpty && $0.title.localizedCaseInsensitiveContains(want) } ?? NSApp.keyWindow ?? windows.first
                if let w, let view = w.contentView?.superview ?? w.contentView {
                    let darkOrLight = w.effectiveAppearance
                    var data: Data?
                    // Behind-window vibrancy needs the window server; draw it within the window.
                    func flatten(_ v: NSView) {
                        if let e = v as? NSVisualEffectView { e.blendingMode = .withinWindow; e.state = .active }
                        v.subviews.forEach(flatten)
                    }
                    flatten(view)
                    view.layoutSubtreeIfNeeded()
                    view.display()
                    darkOrLight.performAsCurrentDrawingAppearance {
                        if let rep = view.bitmapImageRepForCachingDisplay(in: view.bounds) {
                            view.cacheDisplay(in: view.bounds, to: rep)
                            data = rep.representation(using: .png, properties: [:])
                        }
                    }
                    if let data { try? data.write(to: FileManager.default.temporaryDirectory.appendingPathComponent((path as NSString).lastPathComponent)) }
                }
                print("snapshot windows:", NSApp.windows.map { "\($0.title)|\($0.isVisible)" })
                NSApp.terminate(nil)
            }
        }
    }
}

struct SettingsDevLaunchModifier: ViewModifier {
    @Binding var paneRaw: String
    @Environment(\.openWindow) private var openWindow
    @State private var done = false

    func body(content: Content) -> some View {
        content.task {
            guard !done else { return }
            done = true
            if let p = SettingsDevLaunch.env["POSTERN_DEV_SETTINGS_PANE"], SettingsPane(rawValue: p) != nil { paneRaw = p }
            guard let open = SettingsDevLaunch.env["POSTERN_DEV_SETTINGS_OPEN"] else { return }
            try? await Task.sleep(for: .seconds(1))
            if open == "admin" {
                openWindow(id: SettingsWindowID.admin)
            } else if open.hasPrefix("rule:") {
                let id = String(open.dropFirst(5).split(separator: ":").first ?? "")
                openWindow(id: SettingsWindowID.rule, value: RuleWindowTarget(ruleId: id == "new" ? nil : id))
            }
            NSApp.activate()
        }
    }
}
#endif
