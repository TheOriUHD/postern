import XCTest

/// mailto:, new-mail notice, menu bar extra, sign-in approval.
final class SystemIntegrationTests: PosternUITestCase {
    func testMailtoOpensAFilledMessage() throws {
        launchToInbox()
        let url = try XCTUnwrap(URL(string: "mailto:ada@tester.example?subject=From%20a%20link&body=Hello%20there"))
        if #available(macOS 14.0, *) {
            app.open(url)
        } else {
            throw XCTSkip("XCUIApplication.open needs macOS 14")
        }
        let subject = element("compose.subject")
        XCTAssertTrue(subject.waitForExistence(timeout: 15), "the link did not open a message")
        XCTAssertEqual(subject.value as? String, "From a link")
        XCTAssertTrue((element("compose.body").value as? String ?? "").contains("Hello there"))
        app.typeKey("w", modifierFlags: .command)
    }

    func testNewMailWhileInFrontIsAToastThatOpensIt() {
        launchToInbox()
        let subject = unique("Toast")
        // The Hub decides to notify (default: everything in the Inbox); the app is in front: a toast.
        deliver(subject: subject, from: "Grace Hopper <grace@navy.example>")
        let toast = element("toast")
        XCTAssertTrue(toast.waitForExistence(timeout: 60), "no in-app notice for new mail")
        XCTAssertTrue(toast.label.contains("Grace") || toast.label.contains(subject), toast.label)
        shot("toast-\(appearance)")
        let open = toast.buttons["Open"]
        if open.exists {
            open.click()
            XCTAssertTrue(element("conversation").waitForExistence(timeout: 15))
            XCTAssertTrue(element("message.header").label.contains("Grace"))
        }
    }

    func testMenuBarExtra() {
        launchToInbox(defaults: ["menuBarExtra": "YES"])
        let item = app.statusItems.firstMatch
        XCTAssertTrue(item.waitForExistence(timeout: 10), "no menu bar item")
        XCTAssertTrue(item.label.hasPrefix("Postern"), "status item label: \(item.label)")
        item.click()
        XCTAssertTrue(app.menuItems["New Message"].waitForExistence(timeout: 5))
        XCTAssertTrue(app.menuItems["Open Postern"].exists)
        app.menuItems["New Message"].click()
        XCTAssertTrue(element("compose.body").waitForExistence(timeout: 10))
        app.typeKey("w", modifierFlags: .command)
    }

    func testSignInRequestIsAskedAnywhere() throws {
        launchToInbox()
        let code = try XCTUnwrap(hub("POST", "/api/v1/pairing", [:])?["code"] as? String, "no pairing code")
        // A new "phone" claims the code: the app asks for approval, whatever window is in front.
        let claim = request(config.hub + "/api/v1/pairing/claim", method: "POST",
                            json: ["code": code, "client": "ios", "deviceName": "UI Test Phone"], token: nil)
        XCTAssertNotNil(claim?["claimId"])
        let window = app.windows["Sign-In Request"]
        XCTAssertTrue(window.waitForExistence(timeout: 30), "no sign-in request prompt")
        XCTAssertTrue(window.staticTexts["Sign in on UI Test Phone?"].exists)
        shot("pairing-\(appearance)", of: window)
        // Deny is the safe default (Esc).
        element("pairing.deny").click()
        XCTAssertTrue(waitGone(window))
    }

    var appearance: String { "light" }
}
