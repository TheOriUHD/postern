import XCTest

/// The Mac App Store screenshots: v3-store-*.png, 2560×1600 on a Retina screen.
/// `scripts/ui-test.sh StoreShots`. The mail on screen is made up and delivered here, so the
/// inbox shows it above devmail's test corpus (which has odd mail on purpose).
final class StoreShots: PosternUITestCase {
    private func look(_ appearance: String) -> [String: String] {
        ["POSTERN_DEV_WINDOW": "1280x800", "POSTERN_DEV_APPEARANCE": appearance]
    }
    nonisolated(unsafe) private static var seeded = false

    func testLight() {
        seed()
        launchToInbox(environment: look("light"))
        open("Spring launch plan")
        settle(3)
        shot("store-1-conversation")

        app.typeKey("r", modifierFlags: .command)
        if element("compose.body").waitForExistence(timeout: 10) {
            settle(1)
            app.typeText("Thursday works for me. I'll bring the numbers for the pricing page and a first draft of the announcement.")
            settle(1)
            shot("store-3-reply")
        }
        app.typeKey(.escape, modifierFlags: [])
        settle(1)

        open("The slow garden: December")
        settle(3)
        shot("store-2-newsletter")

        open("Spring launch plan")
        app.typeKey("k", modifierFlags: .command)
        settle(2)
        shot("store-4-palette")
        app.typeKey(.escape, modifierFlags: [])
    }

    func testDark() {
        seed()
        launchToInbox(dark: true, environment: look("dark"))
        open("Saturday hike")
        settle(3)
        shot("store-5-dark")
    }

    /// Oldest first: the last one is at the top of the inbox.
    private func seed() {
        // Both tests share one Hub: send the mail once.
        if Self.seeded { return }
        Self.seeded = true
        // Enough rows that the corpus below stays off screen.
        mail("City Library <desk@library.example>", "Your reservation has arrived", "It is waiting on the hold shelf for seven days.", to: "you@personal.test")
        mail("Ines Brandt <ines@clientco.example>", "Thanks for yesterday", "The team found the walkthrough really useful. Notes to follow.")
        mail("Studio Calendar <calendar@studio.example>", "Friday: team lunch", "12:30 at the corner place. Tell Ben if you can't make it.")
        mail("Nora Feld <nora@harbor.example>", "Your tickets for the print fair", "Two tickets for Saturday are attached to your account. Doors open at 10.", to: "you@personal.test")
        mail("Bookshop Lind <orders@lind.example>", "Your order is ready to collect", "Both books arrived. We'll hold them at the counter until the end of the month.", to: "you@personal.test")
        mail("Ben Okafor <ben@studio.example>", "Contract signed", "All signed on our side. I filed the copy in the shared folder.")
        mail("Mira Sol <mira@studio.example>", "Photos for the case study", "I picked six that work well. The one by the window is my favourite for the header.")
        mail("Greenline Energy <billing@greenline.example>", "Your November statement", "Your statement is ready. Nothing to do: it is paid by direct debit on the 15th.", to: "you@personal.test")
        mail("Jonas Weber <jonas@clientco.example>", "Re: Workshop agenda", "That order makes sense. Could we move the demo before lunch? Then people can try it over coffee.")
        mail("Studio Calendar <calendar@studio.example>", "Tomorrow: design review at 11:00", "Room Birch. Mira presents the new onboarding screens.")
        newsletter()
        mail("Mum <mum@family.example>", "Saturday hike", "Shall we take the ridge path on Saturday? I'll bring sandwiches and the big flask. Meet at the car park at nine.\n\nLove, Mum", to: "you@personal.test")
        thread()
    }

    private func thread() {
        let first = deliver(subject: "Spring launch plan", from: "Mira Sol <mira@studio.example>", text: "Hi,\n\nhere is where we are for the spring launch:\n\n1. The new site goes live on 12 March\n2. Pricing page: copy is in review\n3. Announcement mail to existing customers the same morning\n\nCan you look at the pricing page this week?\n\nMira")
        settle(1)
        deliver(subject: "Re: Spring launch plan", from: "Ben Okafor <ben@studio.example>", text: "Looks good to me. I'd send the announcement a day later, once we know the site holds up.\n\nBen", replyingTo: first)
        settle(1)
        deliver(subject: "Re: Spring launch plan", from: "Mira Sol <mira@studio.example>", text: "Fair point. Let's decide on Thursday: 10:00 in Birch, 30 minutes. I'll bring the timeline and the open questions.\n\nMira", replyingTo: first)
    }

    private func newsletter() {
        let html = """
        <html><body style="margin:0;background:#f4efe6;font-family:Georgia,serif;color:#2c2a26">
        <table width="100%" cellpadding="0" cellspacing="0"><tr><td align="center" style="padding:24px">
        <table width="560" cellpadding="0" cellspacing="0" style="background:#fffdf8;border-radius:12px">
        <tr><td style="background:#2f4a3a;color:#f4efe6;padding:36px 40px;border-radius:12px 12px 0 0">
        <div style="font-size:13px;letter-spacing:2px">THE SLOW GARDEN</div>
        <div style="font-size:32px;line-height:1.2;padding-top:10px">What to do while the beds are asleep</div></td></tr>
        <tr><td style="padding:32px 40px;font-size:17px;line-height:1.6">
        <p>Winter is the best planning season. Nothing is urgent, the seed catalogues are out, and last summer's mistakes are still fresh enough to learn from.</p>
        <h3 style="font-size:20px;margin:28px 0 8px">Three small jobs for December</h3>
        <p>Oil the tools. Sort the seed tin and throw out what is older than three years. Draw the beds on paper and write down what grew where.</p>
        <p><a href="https://slowgarden.example/december" style="display:inline-block;background:#c2562f;color:#ffffff;text-decoration:none;padding:12px 22px;border-radius:8px">Read the December list</a></p>
        </td></tr></table></td></tr></table></body></html>
        """
        request(config.devmail + "/send", method: "POST", json: ["from": "The Slow Garden <hello@slowgarden.example>", "to": ["you@personal.test"], "subject": "The slow garden: December", "html": html], token: nil)
        settle(1)
    }

    private func mail(_ from: String, _ subject: String, _ text: String, to: String = "you@work.test") {
        deliver(subject: subject, from: from, to: to, text: text)
        settle(1)
    }

    private func deliver(subject: String, from: String, text: String, replyingTo first: [String: Any]) {
        var body: [String: Any] = ["from": from, "to": ["you@work.test"], "subject": subject, "text": text]
        if let id = first["messageId"] as? String { body["inReplyTo"] = id }
        request(config.devmail + "/send", method: "POST", json: body, token: nil)
    }

    private func settle(_ seconds: TimeInterval) {
        RunLoop.current.run(until: Date().addingTimeInterval(seconds))
    }
}
