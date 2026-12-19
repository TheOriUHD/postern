import XCTest

/// The list and the window: menus, keys, drag and drop, toolbar, tabs.
final class MailWindowTests: PosternUITestCase {
    func testNewMailArrivesAndShowsAShortSenderName() {
        launchToInbox()
        let subject = unique("Arrival")
        deliver(subject: subject, from: "The Daily Byte <news@dailybyte.example>")
        let r = row(subject, timeout: 60)
        // Not a person's name: shown whole, not cut to "The".
        XCTAssertTrue(r.label.contains("The Daily Byte"), r.label)
        XCTAssertTrue(r.label.hasPrefix("Unread"), "a new conversation reads as unread to VoiceOver: \(r.label)")
    }

    func testContextMenuArchiveAndUndo() {
        launchToInbox()
        let subject = unique("Context")
        deliver(subject: subject)
        let r = row(subject, timeout: 60)
        r.rightClick()
        let archive = app.menuItems["Archive"]
        XCTAssertTrue(archive.waitForExistence(timeout: 5))
        for title in ["Reply", "Forward", "Move to Trash", "Snooze…", "Move To…", "Mute Conversation"] {
            XCTAssertTrue(app.menuItems[title].exists, "context menu lacks \(title)")
        }
        archive.click()
        XCTAssertTrue(waitGone(r), "archived conversation stayed in the Inbox")
        app.typeKey("z", modifierFlags: .command)
        XCTAssertTrue(row(subject, timeout: 20).exists, "undo did not bring it back")
    }

    func testSingleKeysAndGoSequences() {
        launchToInbox()
        let subject = unique("Keys")
        deliver(subject: subject)
        // s stars, e archives, g a goes to Archive, g i back to the Inbox.
        row(subject, timeout: 60).click()
        app.typeKey("s", modifierFlags: [])
        eventually(10, "starred") { row(subject).label.contains("Starred") }
        app.typeKey("e", modifierFlags: [])
        XCTAssertTrue(waitGone(row(subject, timeout: 5)))
        app.typeKey("g", modifierFlags: [])
        app.typeKey("a", modifierFlags: [])
        XCTAssertTrue(row(subject, timeout: 20).exists, "g a did not show the archive")
        app.typeKey("g", modifierFlags: [])
        app.typeKey("i", modifierFlags: [])
        XCTAssertTrue(element("threadList").waitForExistence(timeout: 10))
        // ? lists the shortcuts.
        app.typeKey("?", modifierFlags: [.shift])
        XCTAssertTrue(app.staticTexts["Keyboard Shortcuts"].waitForExistence(timeout: 5) || app.sheets.firstMatch.waitForExistence(timeout: 5))
        app.typeKey(.escape, modifierFlags: [])
    }

    func testClickingSubjectSwitchesConversations() {
        launchToInbox(defaults: ["listDensity": "standard", "listAvatars": "NO"])
        let first = unique("First conversation"), second = unique("Second conversation")
        deliver(subject: first)
        deliver(subject: second)
        for subject in [first, second] {
            // Click the subject itself. The empty part of the row already worked.
            row(subject).coordinate(withNormalizedOffset: CGVector(dx: 0.25, dy: 0.5)).click()
            XCTAssertTrue(element("conversation").staticTexts[subject].waitForExistence(timeout: 10))
        }
    }

    func testDragConversationOntoSidebarArchive() {
        launchToInbox()
        let subject = unique("Drag")
        deliver(subject: subject)
        let r = row(subject, timeout: 60)
        let target = element("sidebar.archive")
        XCTAssertTrue(target.waitForExistence(timeout: 10))
        r.press(forDuration: 0.4, thenDragTo: target)
        XCTAssertTrue(waitGone(r), "drop on Archive did not move it")
        sidebar("archive")
        XCTAssertTrue(row(subject, timeout: 20).exists)
    }

    func testSwipeLeftArchives() {
        launchToInbox()
        let subject = unique("Swipe")
        deliver(subject: subject)
        let r = row(subject, timeout: 60)
        // A two-finger swipe is a horizontal scroll on the row.
        r.scroll(byDeltaX: -260, deltaY: 0)
        if !waitGone(r, timeout: 6) {
            // The swipe revealed the actions without a full swipe: press the first one.
            let button = r.buttons.firstMatch
            if button.exists { button.click() }
            XCTAssertTrue(waitGone(r), "swiping did not archive")
        }
    }

    func testDeleteForeverAsks() {
        launchToInbox()
        let subject = unique("Forever")
        deliver(subject: subject)
        row(subject, timeout: 60).click()
        app.typeKey(.delete, modifierFlags: .command)
        sidebar("trash")
        let r = row(subject, timeout: 20)
        r.rightClick()
        app.menuItems["Delete Forever…"].click()
        let sheet = app.sheets.firstMatch
        XCTAssertTrue(sheet.waitForExistence(timeout: 5) || app.dialogs.firstMatch.waitForExistence(timeout: 2))
        XCTAssertTrue(app.staticTexts["Delete this conversation forever?"].exists)
        app.buttons["Delete Forever"].click()
        XCTAssertTrue(waitGone(r))
    }

    func testTabsAndNewViewerWindow() {
        launchToInbox()
        let before = app.windows.count
        app.typeKey("t", modifierFlags: .command)
        // A tab is a window of the same group; the tab bar shows.
        eventually(10, "a second tab") { app.windows.count > before || app.tabGroups.firstMatch.exists }
        app.typeKey("w", modifierFlags: .command)
        app.typeKey("n", modifierFlags: [.option, .command])
        eventually(10, "a viewer window") { app.windows.count > before }
    }

    func testToolbarCustomisationSheetOpens() {
        launchToInbox()
        window.toolbars.firstMatch.rightClick()
        let item = app.menuItems["Customize Toolbar…"]
        XCTAssertTrue(item.waitForExistence(timeout: 5))
        item.click()
        XCTAssertTrue(app.sheets.firstMatch.waitForExistence(timeout: 5))
        // The hidden-by-default items are in the palette.
        for label in ["Move", "Tag", "Snooze"] {
            XCTAssertTrue(app.sheets.firstMatch.descendants(matching: .any)[label].exists, "\(label) is not offered")
        }
        app.sheets.firstMatch.buttons["Done"].click()
    }

    func testDefaultToolbarIsTheShortSet() {
        launchToInbox()
        let bar = window.toolbars.firstMatch
        XCTAssertTrue(bar.buttons["Archive"].exists || bar.descendants(matching: .any)["Archive"].exists)
        XCTAssertFalse(bar.descendants(matching: .any)["Snooze"].exists, "Snooze is not in Mail's default set")
        shot("toolbar-\(appearanceName)")
    }

    func testSearchFindsMail() {
        launchToInbox()
        let subject = unique("Searchable")
        deliver(subject: subject)
        _ = row(subject, timeout: 60)
        let field = window.searchFields.firstMatch
        XCTAssertTrue(field.waitForExistence(timeout: 5))
        field.click()
        field.typeText(String(subject.split(separator: " ").last!) + "\n")
        XCTAssertTrue(row(subject, timeout: 20).exists)
    }

    var appearanceName: String { "light" }
}
