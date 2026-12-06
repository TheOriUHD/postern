import AppKit
import XCTest

/// The compose window: recipients, format bar, files, send later, remind, templates, conflicts.
final class ComposeTests: PosternUITestCase {
    private func newMessage() -> XCUIElement {
        app.typeKey("n", modifierFlags: .command)
        let body = element("compose.body")
        XCTAssertTrue(body.waitForExistence(timeout: 15), "New Message did not open")
        return body
    }

    func testAutocompleteFormatBarAndSend() {
        launchToInbox()
        let body = newMessage()
        let to = element("compose.to")
        to.click()
        // A seeded correspondent: the suggestion list offers the full address.
        to.typeText("priya")
        let suggestion = app.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS[c] 'priya'")).element(boundBy: 1)
        XCTAssertTrue(suggestion.waitForExistence(timeout: 10), "no contact suggestion")
        to.typeText("\r")
        let subject = unique("Composed")
        element("compose.subject").click()
        element("compose.subject").typeText(subject)

        // The format bar is hidden until asked for, the Mail way.
        XCTAssertFalse(element("compose.formatBar").exists)
        app.typeKey("t", modifierFlags: [.shift, .command])
        XCTAssertTrue(element("compose.formatBar").waitForExistence(timeout: 5))
        body.click()
        body.typeText("Bold words ")
        app.typeKey("b", modifierFlags: .command)
        body.typeText("here")
        XCTAssertTrue(element("format.style").exists && element("format.color").exists && element("format.clear").exists)
        shot("compose-format-bar-\(appearance)")
        app.typeKey("t", modifierFlags: [.shift, .command])
        XCTAssertTrue(waitGone(element("compose.formatBar"), timeout: 5))

        element("compose.send").click()
        XCTAssertTrue(waitGone(body, timeout: 20), "the window did not close after Send")
        sidebar("sent")
        XCTAssertTrue(row(subject, timeout: 60).exists)
    }

    func testPasteImageShowsTheTray() {
        launchToInbox()
        let body = newMessage()
        let img = NSImage(size: NSSize(width: 40, height: 30), flipped: false) { r in
            NSColor.systemTeal.setFill(); r.fill(); return true
        }
        NSPasteboard.general.clearContents()
        NSPasteboard.general.writeObjects([img])
        body.click()
        app.typeKey("v", modifierFlags: .command)
        let tray = element("compose.attachments")
        let inline = body.images.firstMatch
        eventually(15, "the pasted picture shows") { tray.exists || inline.exists }
        shot("compose-attachment-\(appearance)")
        closeDiscarding()
    }

    func testSendLaterAndRemindMenus() {
        launchToInbox()
        _ = newMessage()
        // Send is a split button: its arrow, on the right, opens Send Later.
        element("compose.send").coordinate(withNormalizedOffset: CGVector(dx: 0.9, dy: 0.5)).click()
        XCTAssertTrue(app.menuItems["Pick a Date and Time…"].waitForExistence(timeout: 5))
        app.menuItems.element(boundBy: 0).click()
        element("compose.remind").click()
        XCTAssertTrue(app.menuItems["Pick a Date…"].waitForExistence(timeout: 5))
        app.typeKey(.escape, modifierFlags: [])
        closeDiscarding()
    }

    func testTemplateShortcut() {
        let name = unique("Tpl")
        let shortcut = "t" + String(UUID().uuidString.prefix(4)).lowercased()
        let created = hub("POST", "/api/v1/templates", ["name": name, "shortcut": shortcut, "html": "<p>Template text \(name)</p>"])
        defer { if let id = created?["id"] as? String { hub("DELETE", "/api/v1/templates/\(id)") } }
        launchToInbox()
        let body = newMessage()
        body.click()
        body.typeText(";\(shortcut)\t")
        eventually(10, "the template text is inserted") { (body.value as? String ?? "").contains("Template text") }
        closeDiscarding()
    }

    func testDraftChangedOnAnotherDeviceShowsTheConflict() throws {
        launchToInbox()
        let body = newMessage()
        let subject = unique("Conflict")
        element("compose.subject").click()
        element("compose.subject").typeText(subject)
        body.click()
        body.typeText("Mine")
        app.typeKey("s", modifierFlags: .command)
        var draft: [String: Any]?
        eventually(30, "the draft reaches the Hub") {
            draft = hubList("/api/v1/drafts").first { ($0["subject"] as? String) == subject }
            return draft != nil
        }
        let id = try XCTUnwrap(draft?["id"] as? String)
        var changed = draft ?? [:]
        changed["subject"] = subject + " (phone)"
        changed["html"] = "<p>Theirs</p>"
        hub("PUT", "/api/v1/drafts/\(id)", changed)
        body.typeText(" and more")
        app.typeKey("s", modifierFlags: .command)
        XCTAssertTrue(app.buttons["Keep Mine"].waitForExistence(timeout: 30), "no conflict banner after a 409")
        shot("compose-conflict-\(appearance)")
        app.buttons["Keep Mine"].click()
        XCTAssertTrue(waitGone(app.buttons["Keep Mine"]))
        closeDiscarding()
    }

    func testSignaturePicker() throws {
        launchToInbox()
        _ = newMessage()
        let picker = element("compose.signature")
        guard picker.waitForExistence(timeout: 5) else { throw XCTSkip("no identities with signatures on the dev Hub") }
        picker.click()
        XCTAssertTrue(app.menuItems["None"].waitForExistence(timeout: 5))
        app.typeKey(.escape, modifierFlags: [])
        closeDiscarding()
    }

    private func closeDiscarding() {
        app.typeKey("w", modifierFlags: .command)
        // Closing keeps the draft (autosaved); a sheet may ask first.
        let delete = app.buttons["Delete Draft"]
        if delete.waitForExistence(timeout: 2) { delete.click() }
    }

    var appearance: String { "light" }
}
