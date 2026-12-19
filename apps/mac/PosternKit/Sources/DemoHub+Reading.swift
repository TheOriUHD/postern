import Foundation

/// Demo data and answers for reading depth and import/export: quoted history (English and
/// German), a link whose text shows another domain, signed messages of every status, an
/// attached .eml, plain-text bodies, raw messages, "download all" zips, import jobs and folder
/// export. Everything is made up; nothing leaves the device.
extension DemoHub {
    typealias DemoObject = [String: Any]

    /// Threads, messages and bodies added to the snapshot (in the personal inbox, a few days
    /// old, so the first screen of the demo stays as it was).
    static func readingDemo(now: Date) -> (threads: [DemoObject], messages: [String: [DemoObject]], bodies: [String: DemoObject]) {
        func at(days: Double, hours: Double = 0) -> String { APIJSON.formatDate(now.addingTimeInterval(-(days * 86_400 + hours * 3_600))) }
        let me: DemoObject = ["name": "Jordan Ellis", "email": "jordan.ellis@gmail.com"]
        let inbox = ["fld_demo000c", "fld_demo000f"]
        var threads: [DemoObject] = []
        var messages: [String: [DemoObject]] = [:]
        var bodies: [String: DemoObject] = [:]

        func add(thread id: String, subject: String, category: String, items: [(id: String, from: DemoObject, date: String, html: String?, text: String?, quoteLine: Int?, signature: DemoObject?, attachments: [DemoObject])]) {
            let last = items.last!
            threads.append([
                "id": id, "subject": subject, "snippet": Self.snippet(last.html ?? last.text ?? ""),
                "participants": items.reduce(into: [DemoObject]()) { out, m in
                    if !out.contains(where: { $0["email"] as? String == m.from["email"] as? String }) { out.append(m.from) }
                },
                "lastFrom": last.from, "messageCount": items.count, "unreadCount": 0, "lastMessageAt": last.date,
                "mailboxIds": ["mbx_personal"], "folderIds": inbox, "tagIds": [], "flagged": false,
                "hasAttachments": items.contains { !$0.attachments.isEmpty }, "draftCount": 0, "inInbox": true, "pinned": false,
                "muted": false, "category": category, "isVip": false, "screened": false, "sortKey": last.date,
            ])
            messages[id] = items.map { m in
                [
                    "id": m.id, "threadId": id, "mailboxId": "mbx_personal", "folderIds": inbox, "from": m.from, "to": [me], "cc": [], "bcc": [], "replyTo": [],
                    "subject": subject, "date": m.date, "snippet": Self.snippet(m.html ?? m.text ?? ""), "seen": true, "flagged": false, "answered": false,
                    "isDraft": false, "tagIds": [], "attachments": m.attachments, "size": 4_096 + (m.html ?? m.text ?? "").utf8.count,
                    "messageIdHeader": "<\(m.id)@demo.postern.invalid>", "references": [], "warnings": [], "bodyState": "available",
                ]
            }
            for m in items {
                var b: DemoObject = ["messageId": m.id, "remoteContent": "none", "trackersBlocked": 0]
                if let h = m.html { b["html"] = h }
                if let t = m.text { b["text"] = t }
                if let q = m.quoteLine { b["quoteLine"] = q }
                if let s = m.signature { b["signature"] = s }
                bodies[m.id] = b
            }
        }

        // 1. German reply with quoted history (marked by the Hub), signed with S/MIME.
        let lena: DemoObject = ["name": "Lena Fischer", "email": "lena.fischer@posteo.de"]
        add(thread: "thr_demo_rd01", subject: "Re: Wohnungsübergabe am Samstag", category: "people", items: [
            (id: "msg_demo_rd01", from: lena, date: at(days: 3, hours: 2),
             html: """
             <div><p>Hallo Jordan,</p><p>Samstag um 10 Uhr passt mir gut. Ich bringe das Übergabeprotokoll und die zweite Schlüsselkarte mit. \
             Den Zählerstand für Strom lesen wir am besten gemeinsam ab.</p><p>Viele Grüße<br>Lena</p>\
             <div data-quote=""><div>Am 12.12.2026 um 09:14 schrieb Jordan Ellis &lt;jordan.ellis@gmail.com&gt;:</div>\
             <blockquote><p>Hallo Lena,</p><p>würde dir Samstagvormittag für die Übergabe passen? Ich könnte ab 10 Uhr.</p><p>Danke!<br>Jordan</p></blockquote></div></div>
             """,
             text: "Hallo Jordan,\n\nSamstag um 10 Uhr passt mir gut. Ich bringe das Übergabeprotokoll und die zweite Schlüsselkarte mit. Den Zählerstand für Strom lesen wir am besten gemeinsam ab.\n\nViele Grüße\nLena\n\nAm 12.12.2026 um 09:14 schrieb Jordan Ellis <jordan.ellis@gmail.com>:\n> Hallo Lena,\n>\n> würde dir Samstagvormittag für die Übergabe passen? Ich könnte ab 10 Uhr.\n>\n> Danke!\n> Jordan",
             quoteLine: 7,
             signature: ["kind": "smime", "status": "valid", "signer": "Lena Fischer <lena.fischer@posteo.de>", "email": "lena.fischer@posteo.de",
                         "keyId": "3F9A0C1E7B2D4A6F8E1C3B5D7A9F0E2C4B6D8A1F3E5C7B9D0A2F4E6C8B1D3A5F",
                         "detail": "Certificate issued by Demo Trust CA, valid until 2027-11-30"],
             attachments: []),
        ])

        // 2. A link whose text shows another domain, next to ordinary links; English quote, plain text.
        let bank: DemoObject = ["name": "PayPal Service", "email": "service@paypa1-support.example"]
        add(thread: "thr_demo_rd02", subject: "Your account has been limited", category: "notifications", items: [
            (id: "msg_demo_rd02", from: bank, date: at(days: 4, hours: 5),
             html: """
             <div><p>Dear customer,</p><p>We noticed unusual activity and limited your account. Confirm your details within 24 hours at \
             <a href="https://paypa1-secure.example/login?case=88213" data-host="paypa1-secure.example" data-mismatch="paypal.com">paypal.com</a> \
             to restore full access.</p><p>Read more in our <a href="https://help.paypa1-secure.example/limits" data-host="help.paypa1-secure.example">Help Center</a>.</p>\
             <p>Thank you,<br>Account Services</p></div>
             """,
             text: nil, quoteLine: nil, signature: nil, attachments: []),
        ])

        // 3. Signed messages of every status (PGP and S/MIME), a plain-text one with ">" quotes.
        let mira: DemoObject = ["name": "Mira Okafor", "email": "mira@okafor.dev"]
        let ops: DemoObject = ["name": "Release Bot", "email": "releases@buildfarm.example"]
        add(thread: "thr_demo_rd03", subject: "Release signing key rotation", category: "people", items: [
            (id: "msg_demo_rd03", from: mira, date: at(days: 5, hours: 6), html: nil,
             text: "Hi Jordan,\n\nwe rotate the release signing key on Monday. The new fingerprint is in the signature of this mail; please check it against the one on the website before you trust it.\n\nMira",
             quoteLine: nil,
             signature: ["kind": "pgp", "status": "valid", "signer": "Mira Okafor <mira@okafor.dev>", "email": "mira@okafor.dev", "keyId": "8D3A71F02BC94E6D5A1F0E3C7B29D84A16E5C0F7"],
             attachments: []),
            (id: "msg_demo_rd04", from: ops, date: at(days: 5, hours: 4), html: nil,
             text: "Build 2026.12.3 is signed with the new key.\n\nChecksums are attached to the release page.",
             quoteLine: nil,
             signature: ["kind": "pgp", "status": "unknownKey", "signer": "Release Bot <releases@buildfarm.example>", "keyId": "C41E09B7A3F2D86E51B04A9C7E3D2F18A6B5C9E0"],
             attachments: []),
            (id: "msg_demo_rd05", from: mira, date: at(days: 5, hours: 2), html: nil,
             text: "Small correction to the timing: we switch at 14:00 UTC.\n\nOn Mon, 14 Dec 2026 at 09:02, Mira Okafor <mira@okafor.dev> wrote:\n> Hi Jordan,\n>\n> we rotate the release signing key on Monday.",
             quoteLine: 2,
             signature: ["kind": "smime", "status": "untrusted", "signer": "Mira Okafor <mira@okafor.dev>", "email": "mira@okafor.dev",
                         "keyId": "A7C3E91F0B5D2846E1A9C7F3B05D28E4A6C1F9B3D7E2A05C8F4B61D9E3A7C02F", "detail": "certificate expired 2026-11-30"],
             attachments: []),
            (id: "msg_demo_rd06", from: ops, date: at(days: 5), html: nil,
             text: "Build 2026.12.4 is ready.\n\nThis message was changed after it was signed.",
             quoteLine: nil,
             signature: ["kind": "pgp", "status": "invalid", "signer": "Release Bot <releases@buildfarm.example>", "keyId": "C41E09B7A3F2D86E51B04A9C7E3D2F18A6B5C9E0", "detail": "signature does not match the signed data"],
             attachments: []),
        ])

        // 4. A forwarded booking as an attached .eml, next to a PDF.
        let sam: DemoObject = ["name": "Sam Ellis", "email": "sam.ellis@gmail.com"]
        add(thread: "thr_demo_rd04", subject: "Fwd: Your train booking", category: "people", items: [
            (id: "msg_demo_rd07", from: sam, date: at(days: 6, hours: 3),
             html: "<div><p>Here’s the booking for the trip, the tickets are in the attached mail.</p><p>Sam</p></div>",
             text: nil, quoteLine: nil, signature: nil,
             attachments: [
                ["id": "att_demo_rd_eml", "filename": "Your train booking.eml", "contentType": "message/rfc822", "size": bookingEML.utf8.count, "inline": false, "message": true],
                ["id": "att_demo_rd_pdf", "filename": "Seat reservation.pdf", "contentType": "application/pdf", "size": demoPDF.count, "inline": false],
            ]),
        ])
        return (threads, messages, bodies)
    }

    static func snippet(_ s: String) -> String {
        let text = s.replacing(/<[^>]*>/, with: " ").replacingOccurrences(of: "&lt;", with: "<").replacingOccurrences(of: "&gt;", with: ">")
            .replacing(/\s+/, with: " ").trimmingCharacters(in: .whitespaces)
        return String(text.prefix(160))
    }

    static let bookingEML = """
    From: Alpine Rail <bookings@alpinerail.example>\r
    To: Sam Ellis <sam.ellis@gmail.com>\r
    Subject: Your train booking\r
    Date: Tue, 8 Dec 2026 18:20:00 +0100\r
    Message-ID: <booking-55120@alpinerail.example>\r
    MIME-Version: 1.0\r
    Content-Type: text/plain; charset=utf-8\r
    \r
    Booking 55120\r
    \r
    Zurich HB 08:32 -> Chur 09:47, 2 adults, coach 7, seats 61 and 62.\r
    \r
    Manage your booking at https://alpinerail.example/b/55120\r
    """

    /// A one-page PDF that says "Seat reservation".
    static let demoPDF: Data = {
        let stream = "BT /F1 18 Tf 72 720 Td (Seat reservation - coach 7, seats 61 and 62) Tj ET"
        var pdf = "%PDF-1.4\n"
        var offsets: [Int] = []
        let objects = [
            "<< /Type /Catalog /Pages 2 0 R >>",
            "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
            "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
            "<< /Length \(stream.utf8.count) >>\nstream\n\(stream)\nendstream",
            "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
        ]
        for (i, o) in objects.enumerated() {
            offsets.append(pdf.utf8.count)
            pdf += "\(i + 1) 0 obj\n\(o)\nendobj\n"
        }
        let xref = pdf.utf8.count
        pdf += "xref\n0 \(objects.count + 1)\n0000000000 65535 f \n" + offsets.map { String(format: "%010d 00000 n \n", $0) }.joined()
        pdf += "trailer\n<< /Size \(objects.count + 1) /Root 1 0 R >>\nstartxref\n\(xref)\n%%EOF\n"
        return Data(pdf.utf8)
    }()

    // MARK: Answers

    /// Answers the reading and import/export routes; nil for everything else.
    func answerReading(method: String, path: [String], query: [String: String], request: URLRequest) -> (Int, Data)? {
        switch (method, path.first ?? "", path.count) {
        case ("GET", "messages", 3) where path[2] == "body" && query["format"] == "text":
            guard let b = bodies[path[1]] else { return failure(404, "not_found", "This message is gone.") }
            var out: DemoObject = ["messageId": path[1], "remoteContent": "none", "trackersBlocked": 0]
            if let t = b["text"] as? String {
                out["text"] = t
                if let q = b["quoteLine"] { out["quoteLine"] = q }
            } else {
                let text = Self.text(fromHTML: b["html"] as? String ?? "")
                out["text"] = text
                if let q = EmailDocument.quoteStart(inText: text) { out["quoteLine"] = q }
            }
            if let s = b["signature"] { out["signature"] = s }
            return success(out)
        case ("GET", "messages", 3) where path[2] == "raw":
            guard let m = message(path[1]) else { return failure(404, "not_found", "This message is gone.") }
            return (200, Data(rawMessage(m).utf8))
        case ("GET", "messages", 3) where path[2] == "attachments.zip":
            guard let m = message(path[1]) else { return failure(404, "not_found", "This message is gone.") }
            let files = (m["attachments"] as? [DemoObject] ?? []).filter { $0["inline"] as? Bool != true }.compactMap { a -> (String, Data)? in
                guard let id = a["id"] as? String, let data = attachmentBytes(id) else { return nil }
                return (a["filename"] as? String ?? id, data)
            }
            return files.isEmpty ? failure(404, "not_found", "This message has no attachments.") : (200, DemoZip.make(files))
        case ("GET", "attachments", 3) where path[2] == "message":
            guard path[1] == "att_demo_rd_eml" else { return failure(404, "not_found", "This attachment isn’t a message.") }
            return success(Self.bookingMessage)
        case ("GET", "attachments", 2):
            guard let data = attachmentBytes(path[1]) else { return nil }
            return (200, data)
        case ("POST", "import", 1):
            let body = Self.jsonBody(request)
            let format = body["format"] as? String ?? ""
            guard ["mbox", "eml"].contains(format) else { return failure(400, "unsupported", "The demo imports .mbox and .eml files.") }
            let id = "imp_demo\(importJobs.count + 1)"
            importJobs[id] = ["id": id, "folderId": body["folderId"] ?? "", "format": format, "state": "uploading", "received": 0, "imported": 0, "failed": 0]
            return (201, (try? JSONSerialization.data(withJSONObject: importJobs[id]!)) ?? Data())
        case ("PUT", "import", 3) where path[2] == "data":
            guard var job = importJobs[path[1]] else { return failure(404, "not_found", "No such import.") }
            let received = job["received"] as? Int ?? 0
            guard Int(query["offset"] ?? "") == received else {
                return (409, (try? JSONSerialization.data(withJSONObject: ["error": ["code": "conflict", "message": "Wrong offset.", "details": ["received": received]]])) ?? Data())
            }
            let data = Self.bodyData(request)
            job["received"] = received + data.count
            // Messages in an mbox start with a "From " line.
            let text = String(decoding: data, as: UTF8.self)
            let count = text.hasPrefix("From ") ? 1 : 0
            job["found"] = (job["found"] as? Int ?? 0) + count + text.components(separatedBy: "\nFrom ").count - 1
            importJobs[path[1]] = job
            return success(job)
        case ("POST", "import", 3) where path[2] == "files":
            guard var job = importJobs[path[1]] else { return failure(404, "not_found", "No such import.") }
            let data = Self.bodyData(request)
            job["received"] = (job["received"] as? Int ?? 0) + data.count
            job["found"] = (job["found"] as? Int ?? 0) + 1
            importJobs[path[1]] = job
            return success(job)
        case ("POST", "import", 3) where path[2] == "finish":
            guard var job = importJobs[path[1]] else { return failure(404, "not_found", "No such import.") }
            job["state"] = "running"
            job["total"] = job["found"] as? Int ?? 0
            importJobs[path[1]] = job
            return success(job)
        case ("GET", "import", 2):
            guard var job = importJobs[path[1]] else { return failure(404, "not_found", "No such import.") }
            if job["state"] as? String == "running" {
                // Half on the first look, all on the next; nothing is stored in the demo.
                let total = job["total"] as? Int ?? 0
                let done = job["imported"] as? Int ?? 0
                if done == 0, total > 1 {
                    job["imported"] = total / 2
                } else {
                    job["imported"] = total
                    job["state"] = "done"
                }
                importJobs[path[1]] = job
            }
            return success(job)
        case ("DELETE", "import", 2):
            guard var job = importJobs[path[1]] else { return failure(404, "not_found", "No such import.") }
            job["state"] = "cancelled"
            importJobs[path[1]] = job
            return (204, Data())
        case ("POST", "folders", 3) where path[2] == "export":
            return success(["url": "/api/v1/demo-export/\(path[1])?exp=0&sig=demo"])
        case ("GET", "demo-export", 2):
            let folder = path[1]
            let ids = threads.filter { ($0["folderIds"] as? [String] ?? []).contains(folder) }.compactMap { $0["id"] as? String }
            let mbox = ids.flatMap { messages[$0] ?? [] }.map { m in
                let raw = rawMessage(m).replacingOccurrences(of: "\r\n", with: "\n")
                    .replacing(/(?m)^(>*From )/, with: { ">" + $0.output.1 })
                return "From demo@postern.invalid Thu Jan  1 00:00:00 2026\n\(raw)\n"
            }.joined(separator: "\n")
            return (200, Data(mbox.utf8))
        default:
            return nil
        }
    }

    private func message(_ id: String) -> DemoObject? {
        messages.values.joined().first { $0["id"] as? String == id }
    }

    private func attachmentBytes(_ id: String) -> Data? {
        switch id {
        case "att_demo_rd_eml": Data(Self.bookingEML.utf8)
        case "att_demo_rd_pdf": Self.demoPDF
        default: nil
        }
    }

    /// The message as it would have arrived, made from the demo's fields.
    private func rawMessage(_ m: DemoObject) -> String {
        func addr(_ a: Any?) -> String {
            guard let a = a as? DemoObject else { return "" }
            let email = a["email"] as? String ?? ""
            if let n = a["name"] as? String, !n.isEmpty { return "\"\(n)\" <\(email)>" }
            return email
        }
        let date = (m["date"] as? String).flatMap(APIJSON.parseDate) ?? Date()
        let f = DateFormatter()
        f.locale = Locale(identifier: "en_US_POSIX")
        f.timeZone = .gmt
        f.dateFormat = "EEE, dd MMM yyyy HH:mm:ss Z"
        let rfc = f.string(from: date)
        let b = bodies[m["id"] as? String ?? ""] ?? [:]
        let html = b["html"] as? String
        let text = b["text"] as? String ?? Self.text(fromHTML: html ?? "")
        var lines = [
            "From: \(addr(m["from"]))",
            "To: \((m["to"] as? [Any] ?? []).map(addr).joined(separator: ", "))",
            "Subject: \(m["subject"] as? String ?? "")",
            "Date: \(rfc)",
            "Message-ID: \(m["messageIdHeader"] as? String ?? "<demo@postern.invalid>")",
            "MIME-Version: 1.0",
        ]
        if let html {
            let boundary = "demo-alt"
            lines += ["Content-Type: multipart/alternative; boundary=\"\(boundary)\"", "", "--\(boundary)", "Content-Type: text/plain; charset=utf-8", "", text,
                      "--\(boundary)", "Content-Type: text/html; charset=utf-8", "", html, "--\(boundary)--"]
        } else {
            lines += ["Content-Type: text/plain; charset=utf-8", "", text]
        }
        return lines.joined(separator: "\r\n") + "\r\n"
    }

    static func text(fromHTML html: String) -> String {
        var s = html.replacing(/<br\s*\/?>|<\/(?:p|div|blockquote|li|tr|h\d)>/.ignoresCase(), with: "\n")
        s = s.replacing(/<[^>]*>/, with: "")
        s = s.replacingOccurrences(of: "&lt;", with: "<").replacingOccurrences(of: "&gt;", with: ">").replacingOccurrences(of: "&nbsp;", with: " ").replacingOccurrences(of: "&amp;", with: "&")
        return s.replacing(/\n{3,}/, with: "\n\n").trimmingCharacters(in: .whitespacesAndNewlines)
    }

    static var bookingMessage: DemoObject { [
        "subject": "Your train booking",
        "from": ["name": "Alpine Rail", "email": "bookings@alpinerail.example"],
        "to": [["name": "Sam Ellis", "email": "sam.ellis@gmail.com"]],
        "cc": [],
        "date": "2026-12-08T17:20:00Z",
        "text": "Booking 55120\n\nZurich HB 08:32 -> Chur 09:47, 2 adults, coach 7, seats 61 and 62.\n\nManage your booking at https://alpinerail.example/b/55120",
        "html": "<div><p><b>Booking 55120</b></p><p>Zurich HB 08:32 → Chur 09:47, 2 adults, coach 7, seats 61 and 62.</p><p><a href=\"https://alpinerail.example/b/55120\" data-host=\"alpinerail.example\">Manage your booking</a></p></div>",
        "remoteContent": "none",
        "trackersBlocked": 0,
        "signature": ["kind": "smime", "status": "valid", "signer": "Alpine Rail <bookings@alpinerail.example>", "email": "bookings@alpinerail.example"],
        "attachments": [["id": "att_demo_rd_pdf", "filename": "Seat reservation.pdf", "contentType": "application/pdf", "size": 600, "inline": false,
                         "url": "/api/v1/attachments/att_demo_rd_pdf?exp=0&sig=demo"]],
    ] }

    static func bodyData(_ request: URLRequest) -> Data {
        if let d = request.httpBody { return d }
        guard let stream = request.httpBodyStream else { return Data() }
        stream.open()
        defer { stream.close() }
        var all = Data()
        var chunk = [UInt8](repeating: 0, count: 65_536)
        while stream.hasBytesAvailable {
            let n = stream.read(&chunk, maxLength: chunk.count)
            if n <= 0 { break }
            all.append(chunk, count: n)
        }
        return all
    }

    static func jsonBody(_ request: URLRequest) -> DemoObject {
        (try? JSONSerialization.jsonObject(with: bodyData(request)) as? DemoObject) ?? [:]
    }

    func success(_ value: Any) -> (Int, Data) { (200, (try? JSONSerialization.data(withJSONObject: value)) ?? Data()) }

    func failure(_ status: Int, _ code: String, _ message: String) -> (Int, Data) {
        (status, (try? JSONSerialization.data(withJSONObject: ["error": ["code": code, "message": message]])) ?? Data())
    }
}

/// A zip with stored (uncompressed) entries, for the demo's "download all".
enum DemoZip {
    static func make(_ files: [(String, Data)]) -> Data {
        var out = Data()
        var central = Data()
        func le16(_ v: Int) -> Data { withUnsafeBytes(of: UInt16(truncatingIfNeeded: v).littleEndian) { Data($0) } }
        func le32(_ v: UInt32) -> Data { withUnsafeBytes(of: v.littleEndian) { Data($0) } }
        for (name, data) in files {
            let n = Data(name.utf8)
            let crc = crc32(data)
            let offset = UInt32(out.count)
            out += le32(0x0403_4B50) + le16(20) + le16(0x0800) + le16(0) + le16(0) + le16(0x21)
            out += le32(crc) + le32(UInt32(data.count)) + le32(UInt32(data.count)) + le16(n.count) + le16(0) + n + data
            central += le32(0x0201_4B50) + le16(20) + le16(20) + le16(0x0800) + le16(0) + le16(0) + le16(0x21)
            central += le32(crc) + le32(UInt32(data.count)) + le32(UInt32(data.count)) + le16(n.count) + le16(0) + le16(0) + le16(0) + le16(0)
            central += le32(0) + le32(offset) + n
        }
        let start = UInt32(out.count)
        out += central
        out += le32(0x0605_4B50) + le16(0) + le16(0) + le16(files.count) + le16(files.count) + le32(UInt32(central.count)) + le32(start) + le16(0)
        return out
    }

    static func crc32(_ data: Data) -> UInt32 {
        var c: UInt32 = 0xFFFF_FFFF
        for b in data {
            c ^= UInt32(b)
            for _ in 0..<8 { c = (c >> 1) ^ (0xEDB8_8320 & (0 &- (c & 1))) }
        }
        return ~c
    }
}
