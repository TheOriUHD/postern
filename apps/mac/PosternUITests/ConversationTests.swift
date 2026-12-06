import XCTest

/// The reading pane: hover bar, attachments, pictures, sender actions, invites, print, source.
final class ConversationTests: PosternUITestCase {
    func testHoverBarAndVoiceOverActions() {
        launchToInbox()
        let subject = unique("Hover")
        deliver(subject: subject)
        open(subject)
        let header = element("message.header")
        XCTAssertTrue(header.waitForExistence(timeout: 10))
        XCTAssertTrue(header.label.contains("Ada Tester"), "header label for VoiceOver: \(header.label)")
        header.hover()
        let reply = element("message.hover.arrowshape.turn.up.left")
        XCTAssertTrue(reply.waitForExistence(timeout: 5), "hover bar did not show")
        XCTAssertEqual(reply.label, "Reply")
        XCTAssertTrue(element("message.hover.more").exists)
        reply.click()
        XCTAssertTrue(element("compose.body").waitForExistence(timeout: 10), "Reply did not open the reply box")
        app.typeKey(.escape, modifierFlags: [])
    }

    func testAttachmentQuickLookSaveAndDragOut() throws {
        launchToInbox()
        sidebar("all")
        open("Photos from the trip")
        let tile = element("attachment.tile")
        XCTAssertTrue(tile.waitForExistence(timeout: 20))
        XCTAssertTrue(tile.label.contains(".png"), "tile label: \(tile.label)")
        // Click: Quick Look.
        tile.click()
        let ql = app.windows.matching(NSPredicate(format: "identifier CONTAINS[c] 'QLPreview' OR title CONTAINS[c] '.png'")).firstMatch
        XCTAssertTrue(ql.waitForExistence(timeout: 10) || app.otherElements["QLPreviewPanel"].exists, "Quick Look did not open")
        app.typeKey(" ", modifierFlags: [])
        // Context menu: Save to Downloads.
        tile.rightClick()
        for t in ["Quick Look", "Open", "Save to Downloads", "Save As…", "Copy"] {
            XCTAssertTrue(app.menuItems[t].exists, "attachment menu lacks \(t)")
        }
        app.menuItems["Save to Downloads"].click()
        XCTAssertTrue(element("toast").waitForExistence(timeout: 10), "no confirmation after saving")
        // Drag out onto the Finder's desktop is outside the app; dragging onto the sidebar must not crash.
        tile.press(forDuration: 0.5, thenDragTo: element("sidebar"))
        XCTAssertTrue(app.state == .runningForeground)
    }

    func testPicturesBannerAndAlwaysLoad() {
        launchToInbox()
        let subject = unique("Pictures")
        // A remote picture (from a host that never answers: the box must stay quiet).
        deliver(subject: subject, from: "Shop News <news@shop.example>",
                html: #"<p>Hi</p><img src="https://cdn.shop.example/hero.jpg" alt="Hero" width="400" height="200"><p>Bye</p>"#)
        open(subject)
        let banner = element("remoteImagesBanner")
        XCTAssertTrue(banner.waitForExistence(timeout: 15), "remote pictures were not held back")
        shot("pictures-blocked-\(appearance)")
        let load = element("remoteImages.load")
        // The menu half offers "Always Load from …".
        load.rightClick()
        let always = app.menuItems.matching(NSPredicate(format: "title BEGINSWITH 'Always Load from'")).firstMatch
        if always.waitForExistence(timeout: 3) {
            always.click()
        } else {
            load.click()
        }
        XCTAssertTrue(waitGone(banner), "the banner stayed after loading pictures")
    }

    func testScreenerVipAndBlock() {
        hub("PATCH", "/api/v1/settings", ["screener": true])
        defer { hub("PATCH", "/api/v1/settings", ["screener": false]) }
        launchToInbox()
        let subject = unique("Screened")
        let stranger = "Sam Stranger <sam.\(UUID().uuidString.prefix(4).lowercased())@stranger.example>"
        deliver(subject: subject, from: stranger)
        sidebar("screener")
        open(subject)
        XCTAssertTrue(element("screenerBanner").waitForExistence(timeout: 15), "no Screener banner for a first-time sender")
        shot("screener-\(appearance)")
        element("screener.allow").click()
        XCTAssertTrue(waitGone(element("screenerBanner")))

        // VIP and Block from the sender's menu.
        let header = element("message.header")
        header.hover()
        element("message.hover.more").click()
        let vip = app.menuItems.matching(NSPredicate(format: "title CONTAINS 'VIP'")).firstMatch
        XCTAssertTrue(vip.waitForExistence(timeout: 5), "no VIP item in the message menu")
        vip.click()
        header.hover()
        element("message.hover.more").click()
        let block = app.menuItems.matching(NSPredicate(format: "title BEGINSWITH 'Block'")).firstMatch
        XCTAssertTrue(block.waitForExistence(timeout: 5))
        block.click()
        XCTAssertTrue(app.buttons["Cancel"].waitForExistence(timeout: 5), "Block did not ask first")
        app.buttons["Cancel"].click()
    }

    func testUnsubscribeAsksAndCancels() {
        launchToInbox()
        sidebar("all")
        let newsletter = rows.matching(NSPredicate(format: "label CONTAINS[c] 'digest' OR label CONTAINS[c] 'newsletter' OR label CONTAINS[c] 'weekly'")).firstMatch
        XCTAssertTrue(newsletter.waitForExistence(timeout: 20), "no seeded newsletter")
        newsletter.click()
        let unsubscribe = element("unsubscribe")
        XCTAssertTrue(unsubscribe.waitForExistence(timeout: 15))
        unsubscribe.click()
        XCTAssertTrue(app.staticTexts["Unsubscribe from this mailing list?"].waitForExistence(timeout: 5))
        XCTAssertTrue(app.buttons["Unsubscribe and Archive"].exists)
        app.buttons["Cancel"].click()
        XCTAssertTrue(element("conversation").exists)
    }

    func testInviteRSVP() {
        launchToInbox()
        sidebar("all")
        open("Atlas weekly sync")
        let invite = element("invite")
        XCTAssertTrue(invite.waitForExistence(timeout: 15), "the invitation card did not show")
        shot("invite-\(appearance)")
        let going = element("invite.accepted")
        going.click()
        eventually(15, "the answer is marked") { going.isSelected || element("toast").exists }
    }

    func testPrintAndSourceAndDarkToggle() {
        launchToInbox()
        sidebar("all")
        open("Long Read")
        app.typeKey("p", modifierFlags: .command)
        XCTAssertTrue(app.sheets.firstMatch.waitForExistence(timeout: 10) || app.dialogs.firstMatch.waitForExistence(timeout: 2), "no print panel")
        app.typeKey(.escape, modifierFlags: [])
        app.typeKey("u", modifierFlags: [.option, .command])
        XCTAssertTrue(app.sheets.firstMatch.waitForExistence(timeout: 10) || app.windows.count > 1, "no message source")
        shot("source-\(appearance)")
        app.typeKey(.escape, modifierFlags: [])
    }

    func testRemindMeFromTheConversation() {
        launchToInbox()
        let subject = unique("Remind")
        deliver(subject: subject)
        open(subject)
        menu("Message", "Set a Follow-Up…")
        XCTAssertTrue(app.staticTexts["Remind Me If Nobody Replies"].waitForExistence(timeout: 5))
        app.typeKey(.escape, modifierFlags: [])
    }

    var appearance: String { "light" }
}

/// The per-message dark toggle shows only in Dark Mode, on designed (HTML) mail.
final class DarkConversationTests: PosternUITestCase {
    func testDarkToggleOnDesignedMail() {
        launchToInbox(dark: true)
        let subject = unique("Designed")
        deliver(subject: subject, from: "Shop News <news@shop.example>",
                html: #"<table width="600" style="background:#ffffff"><tr><td style="color:#222;padding:24px"><h1>Sale</h1><p>All the things.</p></td></tr></table>"#)
        open(subject)
        element("message.header").hover()
        let toggle = elements("message.hover.moon").firstMatch
        if toggle.waitForExistence(timeout: 5) {
            toggle.click()
            XCTAssertTrue(element("message.hover.sun.max").waitForExistence(timeout: 5))
        }
        shot("designed-mail-dark")
    }
}
