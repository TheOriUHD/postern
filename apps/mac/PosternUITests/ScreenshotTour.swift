import XCTest

/// v3-*.png of every major surface, light and dark, for review (POSTERN_UI_SHOTS).
final class ScreenshotTour: PosternUITestCase {
    func testLight() { tour(dark: false) }
    func testDark() { tour(dark: true) }

    private func tour(dark: Bool) {
        let mode = dark ? "dark" : "light"
        launchToInbox(dark: dark)
        window.click()
        shot("inbox-\(mode)")

        open("Q3 roadmap review")
        shot("conversation-\(mode)")

        sidebar("all")
        open("Long Read")
        shot("newsletter-\(mode)")

        open("Photos from the trip")
        shot("attachments-\(mode)")

        app.typeKey("r", modifierFlags: .command)
        if element("compose.body").waitForExistence(timeout: 10) { shot("inline-reply-\(mode)") }
        app.typeKey(.escape, modifierFlags: [])

        app.typeKey("n", modifierFlags: .command)
        if element("compose.body").waitForExistence(timeout: 10) {
            app.typeKey("t", modifierFlags: [.shift, .command])
            shot("compose-\(mode)", of: app.windows["New Message"].exists ? app.windows["New Message"] : app.windows.firstMatch)
            app.typeKey("t", modifierFlags: [.shift, .command])
            app.typeKey("w", modifierFlags: .command)
            let delete = app.buttons["Delete Draft"]
            if delete.waitForExistence(timeout: 2) { delete.click() }
        }

        app.typeKey("k", modifierFlags: .command)
        RunLoop.current.run(until: Date().addingTimeInterval(1))
        shot("palette-\(mode)")
        app.typeKey(.escape, modifierFlags: [])

        app.typeKey(",", modifierFlags: .command)
        RunLoop.current.run(until: Date().addingTimeInterval(2))
        shot("settings-\(mode)", of: app.windows.firstMatch)
    }
}
