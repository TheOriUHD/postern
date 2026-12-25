import Foundation

/// Demo data and answers for the fake-mail warnings and the optional AI check. Everything is made
/// up (the domains don't exist); nothing leaves the device.
extension DemoHub {
    private static var german: Bool { Locale.preferredLanguages.first?.hasPrefix("de") == true }
    private static func text(_ en: String, _ de: String) -> String { german ? de : en }

    /// Three conversations a few days old: one dangerous, one suspicious, one the AI found
    /// nothing wrong with.
    static func scamDemo(now: Date) -> (threads: [DemoObject], messages: [String: [DemoObject]], bodies: [String: DemoObject]) {
        func at(_ days: Double) -> String { APIJSON.formatDate(now.addingTimeInterval(-days * 86_400)) }
        let me: DemoObject = ["name": "Jordan Ellis", "email": "jordan.ellis@gmail.com"]
        let inbox = ["fld_demo000c", "fld_demo000f"]
        var threads: [DemoObject] = []
        var messages: [String: [DemoObject]] = [:]
        var bodies: [String: DemoObject] = [:]

        func add(_ key: String, from: DemoObject, subject: String, days: Double, html: String, senderDomain: String,
                 risk: String?, warnings: [(String, String)], aiCheck: (String, Int, String)?) {
            let thread = "thr_demo_\(key)", id = "msg_demo_\(key)", date = at(days)
            var t: DemoObject = [
                "id": thread, "subject": subject, "snippet": snippet(html), "participants": [from], "lastFrom": from,
                "messageCount": 1, "unreadCount": 1, "lastMessageAt": date, "mailboxIds": ["mbx_personal"], "folderIds": inbox,
                "tagIds": [], "flagged": false, "hasAttachments": false, "draftCount": 0, "inInbox": true, "pinned": false,
                "muted": false, "category": "notifications", "isVip": false, "screened": false, "sortKey": date,
            ]
            var m: DemoObject = [
                "id": id, "threadId": thread, "mailboxId": "mbx_personal", "folderIds": inbox, "from": from, "to": [me], "cc": [], "bcc": [],
                "replyTo": [], "subject": subject, "date": date, "snippet": snippet(html), "seen": false, "flagged": false,
                "answered": false, "isDraft": false, "tagIds": [], "attachments": [], "size": 4_096 + html.utf8.count,
                "messageIdHeader": "<\(id)@demo.postern.invalid>", "references": [], "bodyState": "available", "senderDomain": senderDomain,
                "warnings": warnings.map { ["kind": $0.0, "message": $0.1] },
            ]
            if let risk { t["risk"] = risk; m["risk"] = risk }
            if let c = aiCheck { m["aiCheck"] = ["verdict": c.0, "score": c.1, "reason": c.2, "checkedAt": date] }
            threads.append(t)
            messages[thread] = [m]
            bodies[id] = ["messageId": id, "html": html, "remoteContent": "none", "trackersBlocked": 0]
        }

        add("scam1", from: ["name": "DHL Paketdienst", "email": "service@dhl.paket-status.x7kqz2.top"],
            subject: text("Your parcel could not be delivered", "Ihr Paket konnte nicht zugestellt werden"), days: 1.6,
            html: text("""
                <div><p>Dear customer,</p><p>Your parcel is waiting at our depot. Pay the €1.99 customs fee within 24 hours, or it goes back to the sender.</p>\
                <p><a href="https://dhl.paket-status.x7kqz2.top/pay?id=88213" data-host="dhl.paket-status.x7kqz2.top">Pay now and schedule delivery</a></p><p>Your DHL team</p></div>
                """, """
                <div><p>Sehr geehrte Kundin, sehr geehrter Kunde,</p><p>Ihr Paket wartet in unserem Depot. Bezahlen Sie die Zollgebühr von 1,99 € innerhalb von 24 Stunden, sonst geht es zurück.</p>\
                <p><a href="https://dhl.paket-status.x7kqz2.top/pay?id=88213" data-host="dhl.paket-status.x7kqz2.top">Jetzt bezahlen und Zustellung planen</a></p><p>Ihr DHL Team</p></div>
                """),
            senderDomain: "x7kqz2.top", risk: "dangerous",
            warnings: [
                ("brand_impersonation", text("It calls itself DHL, but the address isn't DHL's.", "Die Mail nennt sich DHL, die Adresse gehört aber nicht zu DHL.")),
                ("suspicious_domain", text("The sender's domain looks made up.", "Die Domain des Absenders sieht ausgedacht aus.")),
                ("suspicious_link", text("A link leads to an address that imitates DHL.", "Ein Link führt auf eine Adresse, die DHL nachahmt.")),
                ("first_time_sender", text("First mail from this sender.", "Erste Mail von diesem Absender.")),
            ],
            aiCheck: ("dangerous", 96, text("It asks for a small payment under time pressure, a common parcel scam.",
                                            "Sie fordert unter Zeitdruck eine kleine Zahlung – eine typische Paket-Masche.")))

        add("scam2", from: ["name": "Amazon Kundenservice", "email": "konto@amazon.kunden-hinweis.example"],
            subject: text("Please confirm your payment method", "Bitte bestätigen Sie Ihre Zahlungsart"), days: 2.1,
            html: text("<div><p>Hello,</p><p>we couldn't charge your card. <a href=\"https://kunden-hinweis.example/konto\" data-host=\"kunden-hinweis.example\">Check your account</a>.</p></div>",
                       "<div><p>Hallo,</p><p>Ihre Karte konnte nicht belastet werden. <a href=\"https://kunden-hinweis.example/konto\" data-host=\"kunden-hinweis.example\">Konto prüfen</a>.</p></div>"),
            senderDomain: "kunden-hinweis.example", risk: "suspicious",
            warnings: [("brand_impersonation", text("It calls itself Amazon, but the address isn't Amazon's.", "Die Mail nennt sich Amazon, die Adresse gehört aber nicht zu Amazon."))],
            aiCheck: nil)

        add("scam3", from: ["name": "Mira Sandhu", "email": "mira@sandhu-studio.example"],
            subject: text("Quote for the shelves", "Angebot für die Regale"), days: 2.4,
            html: text("<div><p>Hi Jordan,</p><p>here is the quote we talked about: three oak shelves, ready in two weeks.</p><p>Mira</p></div>",
                       "<div><p>Hallo Jordan,</p><p>hier das besprochene Angebot: drei Eichenregale, in zwei Wochen fertig.</p><p>Mira</p></div>"),
            senderDomain: "sandhu-studio.example", risk: nil,
            warnings: [("first_time_sender", text("First mail from this sender.", "Erste Mail von diesem Absender."))],
            aiCheck: ("legit", 6, text("An ordinary reply about an order.", "Eine gewöhnliche Antwort zu einer Bestellung.")))
        return (threads, messages, bodies)
    }

    /// "This is safe" and its Undo, on the conversation and its messages.
    func markSafe(_ thread: String, safe: Bool) {
        guard let i = threads.firstIndex(where: { $0["id"] as? String == thread }) else { return }
        if safe {
            if let r = threads[i]["risk"] as? String { safeRisk[thread] = r }
            threads[i]["risk"] = nil
        } else if let r = safeRisk[thread] {
            threads[i]["risk"] = r
        }
        messages[thread] = messages[thread]?.map { m in
            var m = m
            if safe {
                if let r = m["risk"] as? String { safeRisk[m["id"] as? String ?? ""] = r; m["risk"] = nil; m["markedSafe"] = true }
            } else if let r = safeRisk[m["id"] as? String ?? ""] {
                m["risk"] = r
                m["markedSafe"] = nil
            }
            return m
        }
    }

    /// GET/PUT /ai/config and POST /ai/check. Nothing is sent anywhere.
    func answerAI(method: String, path: [String], body: DemoObject) -> DemoObject? {
        switch (method, path.first ?? "", path.dropFirst().first ?? "") {
        case ("GET", "ai", "config"): return aiConfig
        case ("PUT", "ai", "config"):
            for k in ["provider", "model", "baseUrl"] { aiConfig[k] = body[k] }
            if !(body["apiKey"] as? String ?? "").isEmpty { aiConfig["hasKey"] = true }
            return aiConfig
        case ("POST", "ai", "check"):
            let wanted = body["messageId"] as? String ?? ""
            for (thread, list) in messages {
                guard let j = list.firstIndex(where: { $0["id"] as? String == wanted }) else { continue }
                let risk = list[j]["risk"] as? String
                let check: DemoObject = [
                    "verdict": risk ?? "legit", "score": risk == "dangerous" ? 96 : risk == "suspicious" ? 63 : 6,
                    "reason": risk == nil ? Self.text("Nothing in it asks for anything unusual.", "Nichts darin verlangt etwas Ungewöhnliches.")
                        : Self.text("The sender and the links don't fit who it claims to be.", "Absender und Links passen nicht zu dem, was sie vorgibt zu sein."),
                    "checkedAt": APIJSON.formatDate(Date()),
                ]
                var next = list
                next[j]["aiCheck"] = check
                messages[thread] = next
                return check
            }
            return nil
        default: return nil
        }
    }
}
