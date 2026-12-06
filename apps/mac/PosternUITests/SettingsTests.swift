import XCTest

/// Settings: every pane opens, This Mac's switches, the rule editor.
final class SettingsTests: PosternUITestCase {
    private let panes = ["Account", "Security", "Devices", "Mailboxes", "Identities & Signatures", "Spaces", "Tags", "Senders",
                         "Split Inbox", "Templates", "Rules", "Rule Activity", "Captured Mail", "Sending Queue",
                         "Notifications", "Appearance", "Reading", "Shortcuts", "This Mac"]

    private func openSettings() -> XCUIElement {
        app.typeKey(",", modifierFlags: .command)
        let settings = app.windows.matching(NSPredicate(format: "title IN %@", panes + ["Settings"])).firstMatch
        XCTAssertTrue(settings.waitForExistence(timeout: 10), "Settings did not open")
        return settings
    }

    private func go(_ pane: String, in settings: XCUIElement) {
        let item = settings.outlines.firstMatch.staticTexts[pane]
        XCTAssertTrue(item.waitForExistence(timeout: 5), "no pane \(pane)")
        item.click()
        eventually(10, "pane \(pane) shows") { settings.title == pane || app.windows[pane].exists }
    }

    func testEveryPaneOpens() {
        launchToInbox()
        let settings = openSettings()
        for p in panes {
            go(p, in: settings)
            XCTAssertFalse(settings.staticTexts["Couldn't load"].exists, "\(p) failed to load")
            shot("settings-\(p.lowercased().replacingOccurrences(of: " & ", with: "-").replacingOccurrences(of: " ", with: "-"))-\(appearance)",
                 of: app.windows[p].exists ? app.windows[p] : settings)
        }
    }

    func testThisMacSwitchesAndDefaultMailApp() {
        launchToInbox(defaults: ["menuBarExtra": "NO"])
        let settings = openSettings()
        go("This Mac", in: settings)
        XCTAssertTrue(element("thisMac.menuBar").exists)
        XCTAssertTrue(element("thisMac.quickCompose").exists)
        XCTAssertEqual(element("thisMac.quickCompose").value as? Int, 0, "quick compose is off by default")
        go("Notifications", in: settings)
        XCTAssertTrue(settings.staticTexts["Default mail app"].exists, "the default mail app row is hidden")
    }

    func testRuleEditorOpensAndCancels() {
        launchToInbox()
        let settings = openSettings()
        go("Rules", in: settings)
        settings.buttons["New Rule"].click()
        let rule = app.windows["Rule"].exists ? app.windows["Rule"] : app.windows.matching(NSPredicate(format: "title CONTAINS 'Rule'")).firstMatch
        XCTAssertTrue(rule.waitForExistence(timeout: 10), "the rule editor did not open")
        shot("rule-editor-\(appearance)", of: rule)
        rule.typeKey("w", modifierFlags: .command)
    }

    var appearance: String { "light" }
}
