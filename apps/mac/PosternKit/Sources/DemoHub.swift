import CoreGraphics
import Foundation
import ImageIO
import os
import UniformTypeIdentifiers

/// "Try the demo": a Hub that lives in memory and answers from a snapshot of made-up mail, so the
/// app can be tried (and reviewed) without a server. Nothing leaves the device or is kept.
public final class DemoHub: @unchecked Sendable {
    public static let address = URL(string: "https://demo.postern.invalid")!
    private static let current = OSAllocatedUnfairLock<DemoHub?>(initialState: nil)
    typealias Object = [String: Any]

    private let lock = NSLock()
    var bootstrap: Object
    private var settings: Object
    var threads: [Object]
    var messages: [String: [Object]]
    var bodies: [String: Object]
    /// Imports started in the demo (DemoHub+Reading).
    var importJobs: [String: Object] = [:]
    /// Risk levels "This is safe" took off, and the AI settings (DemoHub+Scam).
    var safeRisk: [String: String] = [:]
    var aiConfig: Object = ["provider": "anthropic", "model": "", "hasKey": false]
    private let contacts: Any
    private var drafts: [Object] = []
    /// S/MIME certificates added or removed in the demo.
    private lazy var certificates: [Object] = demoCertificates()
    /// Files added to drafts in the demo: kept in memory only.
    private var uploads: [String: (meta: Object, data: Data)] = [:]
    var cursor: Int64
    private var dismissedNudges: Set<String> = []

    /// `snapshot`: the bundled demo.json. Its dates move so that it was captured just now.
    public init?(snapshot: Data, now: Date = Date()) {
        var text = String(decoding: snapshot, as: UTF8.self)
        guard let first = try? JSONSerialization.jsonObject(with: snapshot) as? Object,
              let captured = (first["capturedAt"] as? String).flatMap(APIJSON.parseDate) else { return nil }
        let shift = now.timeIntervalSince(captured)
        let pattern = try! NSRegularExpression(pattern: #""(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?Z)""#)
        for m in pattern.matches(in: text, range: NSRange(text.startIndex..., in: text)).reversed() {
            guard let r = Range(m.range(at: 1), in: text), let d = APIJSON.parseDate(String(text[r])) else { continue }
            text.replaceSubrange(r, with: APIJSON.formatDate(d.addingTimeInterval(shift)))
        }
        guard let root = try? JSONSerialization.jsonObject(with: Data(text.utf8)) as? Object,
              let boot = root["bootstrap"] as? Object, let list = root["threads"] as? [Object] else { return nil }
        bootstrap = boot
        // The demo answers like a current Hub: sorting, quick filters, message lists, flag colours.
        if var hub = boot["hub"] as? Object {
            var caps = hub["capabilities"] as? [String] ?? []
            if !caps.contains("listPower") { caps.append("listPower") }
            if !caps.contains("threadColor") { caps.append("threadColor") }
            hub["capabilities"] = caps
            bootstrap["hub"] = hub
        }
        settings = root["settings"] as? Object ?? [:]
        threads = list
        messages = root["messages"] as? [String: [Object]] ?? [:]
        // Some colour on the flagged ones: orange due tomorrow, then blue, then purple.
        var flaggedSeen = 0
        for i in threads.indices where threads[i]["flagged"] as? Bool == true {
            switch flaggedSeen {
            case 0:
                threads[i]["flagColor"] = 1
                let cal = Calendar.current
                let tomorrow = cal.date(byAdding: .day, value: 1, to: now) ?? now
                threads[i]["flagDueAt"] = APIJSON.formatDate(cal.date(bySettingHour: 17, minute: 0, second: 0, of: tomorrow) ?? tomorrow)
            case 1: threads[i]["flagColor"] = 4
            case 2: threads[i]["flagColor"] = 5
            default: break
            }
            flaggedSeen += 1
        }
        bodies = root["bodies"] as? [String: Object] ?? [:]
        contacts = root["contacts"] ?? ["contacts": []]
        cursor = (boot["cursor"] as? NSNumber)?.int64Value ?? 1
        let reading = Self.readingDemo(now: now)
        threads += reading.threads
        messages.merge(reading.messages) { a, _ in a }
        bodies.merge(reading.bodies) { a, _ in a }
        addTrustDetails()
        let scam = Self.scamDemo(now: now)
        threads += scam.threads
        messages.merge(scam.messages) { a, _ in a }
        bodies.merge(scam.bodies) { a, _ in a }
        // Search depth: top results, server search, saved searches and the attachment list,
        // with one saved search to show in the sidebar.
        if var hub = bootstrap["hub"] as? Object {
            var caps = hub["capabilities"] as? [String] ?? []
            for c in ["searchTop", "searchServer", "savedSearches", "attachmentList", "scamCheck", "aiScreening", "listColumns", "ai"] where !caps.contains(c) { caps.append(c) }
            hub["capabilities"] = caps
            bootstrap["hub"] = hub
        }
        var splits = bootstrap["splits"] as? [Object] ?? []
        if !splits.contains(where: { $0["placement"] as? String == "sidebar" }) {
            splits.append(["id": "spl_demo_receipts", "name": "Invoices & Tickets", "builtin": false, "query": "invoice OR ticket OR receipt",
                           "enabled": true, "sortOrder": splits.count, "placement": "sidebar"])
            bootstrap["splits"] = splits
        }
        setUpSignatures()
    }

    /// Trust details the snapshot predates: named trackers, cleaned links, a verified brand
    /// logo for the bank's real address and a reply-to warning on the fake one.
    private func addTrustDetails() {
        let names = ["Mailchimp", "HubSpot", "Salesforce Marketing Cloud"]
        for (id, var b) in bodies {
            let n = b["trackersBlocked"] as? Int ?? 0
            guard n > 0 else { continue }
            if b["trackers"] == nil { b["trackers"] = Array(names.prefix(max(1, n - 1))) }
            if b["linksCleaned"] == nil { b["linksCleaned"] = n + 1 }
            bodies[id] = b
        }
        for (tid, list) in messages {
            messages[tid] = list.map { m in
                var m = m
                let from = (m["from"] as? Object)?["email"] as? String ?? ""
                if from == "alerts@harborbank.com", m["brand"] == nil {
                    m["brand"] = ["logo": "/api/v1/proxy/bimi?d=harborbank.com&demo=1", "verified": true]
                }
                if from == "security@harb0r-bank-alerts.com", var w = m["warnings"] as? [Object], !w.contains(where: { $0["kind"] as? String == "reply_to_mismatch" }) {
                    w.append(["kind": "reply_to_mismatch", "message": "Replies go to a different address (help@harb0r-support.net) than the sender's."])
                    m["warnings"] = w
                }
                return m
            }
        }
    }

    /// The demo bank's logo (SVG, as a Hub's BIMI proxy serves it).
    static let demoLogo = #"""
    <svg xmlns="http://www.w3.org/2000/svg" version="1.2" baseProfile="tiny-ps" viewBox="0 0 64 64"><title>Harbor Bank</title><rect width="64" height="64" fill="#0f4c81"/><path d="M14 44h36v4H14zM18 26h4v16h-4zM30 26h4v16h-4zM42 26h4v16h-4zM32 12l20 10H12z" fill="#fff"/></svg>
    """#

    /// An API client that talks to this demo and nothing else.
    public func client() -> APIClient {
        Self.current.withLock { $0 = self }
        let config = URLSessionConfiguration.ephemeral
        config.protocolClasses = [DemoProtocol.self]
        return APIClient(baseURL: Self.address, token: "demo", session: URLSession(configuration: config))
    }

    private final class DemoProtocol: URLProtocol, @unchecked Sendable {
        override class func canInit(with request: URLRequest) -> Bool { request.url?.host() == DemoHub.address.host() }
        override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }
        override func stopLoading() {}

        override func startLoading() {
            let (status, body) = DemoHub.current.withLock { $0 }?.answer(request) ?? (503, Data())
            let response = HTTPURLResponse(url: request.url!, statusCode: status, httpVersion: "HTTP/1.1", headerFields: ["Content-Type": "application/json"])!
            client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
            client?.urlProtocol(self, didLoad: body)
            client?.urlProtocolDidFinishLoading(self)
        }
    }

    // MARK: Requests

    func answer(_ request: URLRequest) -> (Int, Data) {
        lock.lock()
        defer { lock.unlock() }
        guard let url = request.url, let parts = URLComponents(url: url, resolvingAgainstBaseURL: false) else { return (400, Data()) }
        let path = parts.path.split(separator: "/").dropFirst(2).map(String.init) // without api/v1
        let query = Dictionary((parts.queryItems ?? []).compactMap { q in q.value.map { (q.name, $0) } }, uniquingKeysWith: { a, _ in a })
        let method = request.httpMethod ?? "GET"
        if let r = answerReading(method: method, path: path, query: query, request: request) { return r }
        let raw = Self.rawBody(request)
        let body = (try? JSONSerialization.jsonObject(with: raw) as? Object) ?? [:]

        if let r = answerSignatures(method: method, path: path, body: body) { return r }

        if path.first == "ai", let out = answerAI(method: method, path: path, body: body) { return ok(out) }

        switch (method, path.first ?? "", path.count) {
        case ("GET", "info", 1): return ok(hubInfo)
        // The Settings screens ask who is signed in.
        case ("GET", "auth", 2) where path[1] == "session":
            return ok(["user": bootstrap["user"] ?? [:], "device": bootstrap["device"] ?? [:]])
        case ("GET", "proxy", 2) where path[1] == "bimi": return (200, Data(Self.demoLogo.utf8))
        case ("PATCH", "folders", 2):
            var all = bootstrap["folders"] as? [Object] ?? []
            guard let i = all.firstIndex(where: { $0["id"] as? String == path[1] }) else { return fail(404, "not_found", "This folder is gone.") }
            for key in ["favorite", "hidden", "sortOrder", "notify"] where body[key] != nil { all[i][key] = body[key] }
            bootstrap["folders"] = all
            cursor += 1
            return ok(all[i])
        case ("PATCH", "mailboxes", 2):
            var all = bootstrap["mailboxes"] as? [Object] ?? []
            guard let i = all.firstIndex(where: { $0["id"] as? String == path[1] }) else { return fail(404, "not_found", "This mailbox is gone.") }
            for key in ["displayName", "color", "notify", "sound", "sortOrder", "paused"] where body[key] != nil { all[i][key] = body[key] }
            bootstrap["mailboxes"] = all
            cursor += 1
            return ok(all[i])
        case ("GET", "sync", 2) where path[1] == "bootstrap":
            var b = bootstrap
            b["hub"] = hubInfo
            b["cursor"] = cursor
            b["drafts"] = drafts
            b["settings"] = settings
            return ok(b)
        case ("GET", "sync", 2):
            // Anything that changed: the app reads everything again.
            if Int64(query["cursor"] ?? "") ?? 0 < cursor { return fail(410, "cursor_expired", "Start again.") }
            return ok(["cursor": cursor, "changes": [], "hasMore": false])
        case ("GET", "counts", 1): return ok(counts(space: query["space"], mailbox: query["mailbox"]))
        case ("GET", "threads", 1): return ok(["threads": list(query)])
        case ("GET", "threads", 2) where path[1] == "lookup":
            let wanted = query["messageIdHeader"]
            let found = messages.first { $0.value.contains { $0["messageIdHeader"] as? String == wanted } }
            return found.map { ok(["threadId": $0.key]) } ?? fail(404, "not_found", "No such message.")
        case ("GET", "threads", 2):
            guard let t = threads.first(where: { $0["id"] as? String == path[1] }) else { return fail(404, "not_found", "This conversation is gone.") }
            return ok(["thread": t, "messages": messages[path[1]] ?? []])
        case ("GET", "messages", 3) where path[2] == "body":
            return bodies[path[1]].map { ok($0) } ?? fail(404, "not_found", "This message is gone.")
        case ("POST", "commands", 1):
            let commands = body["commands"] as? [Object] ?? []
            let results = commands.map { c -> Object in
                let data = run(c)
                // Like the Hub after a one-click unsubscribe; nothing is sent from the demo.
                if c["type"] as? String == "thread.unsubscribe" { return ["id": c["id"] ?? "", "ok": true, "data": ["method": "oneclick"]] }
                if c["type"] as? String == "thread.reportPhishing" { return ["id": c["id"] ?? "", "ok": true, "data": ["reported": 0, "forwarded": 0]] }
                if let data { return ["id": c["id"] ?? "", "ok": true, "data": data] }
                return ["id": c["id"] ?? "", "ok": true]
            }
            cursor += 1
            return ok(["results": results, "cursor": cursor])
        case ("GET", "subscriptions", 1): return ok(["subscriptions": subscriptions(days: Int(query["days"] ?? "") ?? 30), "days": Int(query["days"] ?? "") ?? 30])
        case ("GET", "settings", 1): return ok(settings)
        case ("PATCH", "settings", 1):
            for key in ["account", "device"] {
                guard let patch = body[key] as? Object else { continue }
                settings[key] = (settings[key] as? Object ?? [:]).merging(patch) { _, new in new }
            }
            cursor += 1
            return ok(settings)
        case ("GET", "contacts", 1):
            let q = (query["q"] ?? "").lowercased()
            let all = (contacts as? Object)?["contacts"] as? [Object] ?? []
            return ok(["contacts": all.filter { c in
                q.isEmpty || "\(c["name"] ?? "") \((c["emails"] as? [String] ?? []).joined(separator: " "))".lowercased().contains(q)
            }])
        case ("GET", "mailboxes", 1): return ok(["mailboxes": bootstrap["mailboxes"] ?? []])
        case ("GET", "identities", 1): return ok(["identities": bootstrap["identities"] ?? []])
        case ("PATCH", "identities", 2):
            var all = bootstrap["identities"] as? [Object] ?? []
            guard let i = all.firstIndex(where: { $0["id"] as? String == path[1] }) else { return fail(404, "not_found", "This address is gone.") }
            if let key = body["composeFont"] as? String, !key.isEmpty, ComposeFonts.family(key: key) == nil { return fail(400, "invalid", "Unknown font.") }
            if let size = body["composeFontSize"] as? Int, ![0, 12, 18, 24].contains(size) { return fail(400, "invalid", "Unknown size.") }
            for key in ["name", "replyTo", "signatureHtml", "isDefault", "composeFont", "composeFontSize"] { if let v = body[key] { all[i][key] = v } }
            bootstrap["identities"] = all
            assignDemoSignature(at: i, body)
            cursor += 1
            return ok((bootstrap["identities"] as? [Object] ?? [])[i])
        case ("GET", "smime", 1): return ok(["certificates": certificates])
        case ("POST", "smime", 1):
            guard !(body["data"] as? String ?? "").isEmpty else { return fail(400, "invalid", "This isn’t a certificate file (.p12 or .pfx).") }
            // Pretends: the file is not opened.
            let added = demoCertificate(id: "smime_demo\(cursor)")
            certificates = [added]
            cursor += 1
            return ok(["certificate": added])
        case ("PATCH", "smime", 2):
            guard let i = certificates.firstIndex(where: { $0["id"] as? String == path[1] }) else { return fail(404, "not_found", "Certificate not found.") }
            if let on = body["signByDefault"] as? Bool { certificates[i]["signByDefault"] = on }
            cursor += 1
            return ok(["certificate": certificates[i]])
        case ("DELETE", "smime", 2):
            certificates.removeAll { $0["id"] as? String == path[1] }
            cursor += 1
            return ok([String: Any]())
        case ("GET", "devices", 1): return ok(["devices": [bootstrap["device"] ?? [:]]])
        case ("GET", "drafts", 1): return ok(["drafts": drafts])
        case ("POST", "drafts", 1), ("PUT", "drafts", 2), ("PATCH", "drafts", 2):
            return ok(save(draft: body, id: path.count > 1 ? path[1] : body["id"] as? String))
        case ("DELETE", "drafts", 2):
            drafts.removeAll { $0["id"] as? String == path[1] }
            return (204, Data())
        case ("POST", "drafts", 3) where path[2] == "send":
            guard let d = drafts.first(where: { $0["id"] as? String == path[1] }) else { return fail(404, "not_found", "This draft is gone.") }
            drafts.removeAll { $0["id"] as? String == path[1] }
            // Pretends: nothing is sent anywhere.
            let now = APIJSON.formatDate(Date())
            return ok(["id": "out_demo", "draftId": path[1], "identityId": d["identityId"] ?? "", "subject": d["subject"] ?? "", "to": d["to"] ?? [], "status": "sent", "sendAt": now, "isUndoWindow": false, "createdAt": now])
        case ("GET", "outbox", 1): return ok(["outbox": []])
        case ("POST", "compose", 2) where path[1] == "identity": return ok(["identityId": smartFrom(body).map { $0 as Any } ?? NSNull()])
        case ("POST", "compose", 2): return ok(prefill(body))
        case ("GET", "search", 2) where path[1] == "suggest": return ok(["suggestions": suggest(query["q"] ?? "")])
        case ("GET", "search", 2) where path[1] == "top":
            let q = query["q"] ?? ""
            guard SearchQuery.hasFreeText(q) else { return ok(["threads": []]) }
            let terms = SearchQuery.highlightTerms(q)
            let found = list(["view": "search", "q": q, "space": query["space"], "mailbox": query["mailbox"]].compactMapValues { $0 })
            let ranked = found.enumerated().sorted { a, b in
                func score(_ t: Object) -> Int {
                    let subject = (t["subject"] as? String ?? "").lowercased()
                    return terms.filter { subject.contains($0) }.count
                }
                let sa = score(a.element), sb = score(b.element)
                return sa != sb ? sa > sb : a.offset < b.offset
            }.map(\.element)
            return ok(["threads": Array(ranked.prefix(min(10, Int(query["limit"] ?? "") ?? 3)))])
        case ("POST", "search", 2) where path[1] == "server": return ok(serverSearch(body))
        case ("GET", "splits", 1): return ok(["splits": bootstrap["splits"] ?? []])
        case ("POST", "splits", 1):
            var splits = bootstrap["splits"] as? [Object] ?? []
            var s = body
            s["id"] = body["id"] as? String ?? "spl_demo\(splits.count + 1)"
            s["builtin"] = false
            s["enabled"] = body["enabled"] ?? true
            s["sortOrder"] = body["sortOrder"] ?? splits.count
            splits.append(s)
            bootstrap["splits"] = splits
            cursor += 1
            return ok(s)
        case ("PATCH", "splits", 2):
            var splits = bootstrap["splits"] as? [Object] ?? []
            guard let i = splits.firstIndex(where: { $0["id"] as? String == path[1] }) else { return fail(404, "not_found", "This saved search is gone.") }
            for key in ["name", "query", "enabled", "sortOrder", "placement"] { if let v = body[key] { splits[i][key] = v } }
            bootstrap["splits"] = splits
            cursor += 1
            return ok(splits[i])
        case ("DELETE", "splits", 2):
            bootstrap["splits"] = (bootstrap["splits"] as? [Object] ?? []).filter { $0["id"] as? String != path[1] }
            cursor += 1
            return (204, Data())
        case ("GET", "attachments", 1): return ok(attachmentPage(query))
        case ("GET", "attachments", 2):
            return file(path[1]).map { (200, $0) } ?? fail(404, "not_found", "This attachment is gone.")
        case ("GET", "nudges", 1): return ok(["nudges": nudges()])
        case ("POST", "nudges", 3) where path[2] == "dismiss":
            dismissedNudges.insert(path[1])
            return (204, Data())
        case ("POST", "threads", 3) where path[2] == "cleanup":
            // The demo's conversations quote nothing worth cleaning up.
            return ok(["messageIds": [String]()])
        case ("POST", "messages", 3) where path[2] == "react":
            let now = APIJSON.formatDate(Date())
            return ok(["id": "out_demo_reaction", "draftId": "drf_demo_reaction", "identityId": "", "subject": "", "to": [Any](), "status": "sent", "sendAt": now, "isUndoWindow": false, "createdAt": now])
        case ("POST", "messages", 3) where path[2] == "read-receipt":
            return ok(["state": body["send"] as? Bool == true ? "sent" : "declined"])
        case ("GET", "contacts", 2) where path[1] == "lookup":
            let email = (query["email"] ?? "").lowercased()
            let all = (contacts as? Object)?["contacts"] as? [Object] ?? []
            guard let c = all.first(where: { ($0["emails"] as? [String] ?? []).contains { $0.lowercased() == email } }) else {
                return fail(404, "not_found", "Nobody has this address.")
            }
            let emails = Set((c["emails"] as? [String] ?? []).map { $0.lowercased() })
            let recent = threads.filter { t in
                (t["participants"] as? [Object] ?? []).contains { emails.contains(($0["email"] as? String ?? "").lowercased()) }
            }.prefix(10)
            return ok(["contact": c, "recentThreads": Array(recent), "recentFiles": [Any]()])
        case ("POST", "templates", 3) where path[2] == "use": return ok(["attachments": [Any]()])
        case ("POST", "uploads", 1): return ok(upload(raw))
        case ("GET", "uploads", 2):
            guard let u = uploads[path[1]] else { return fail(404, "not_found", "This file is gone.") }
            return (200, u.data)
        case ("GET", "templates", 1): return ok(["templates": bootstrap["templates"] ?? []])
        case ("POST", "templates", 1), ("PATCH", "templates", 2):
            return ok(save(template: body, id: path.count > 1 ? path[1] : body["id"] as? String))
        case ("DELETE", "templates", 2):
            bootstrap["templates"] = (bootstrap["templates"] as? [Object] ?? []).filter { $0["id"] as? String != path[1] }
            cursor += 1
            return (204, Data())
        default:
            return fail(409, "demo", String(localized: "This isn’t part of the demo. Connect your own Hub to use it."))
        }
    }

    private static func rawBody(_ request: URLRequest) -> Data {
        var data = request.httpBody
        if data == nil, let stream = request.httpBodyStream {
            // URLSession hands a protocol the body as a stream.
            stream.open()
            defer { stream.close() }
            var all = Data()
            var chunk = [UInt8](repeating: 0, count: 4096)
            while stream.hasBytesAvailable {
                let n = stream.read(&chunk, maxLength: chunk.count)
                if n <= 0 { break }
                all.append(chunk, count: n)
            }
            data = all
        }
        return data ?? Data()
    }

    private func ok(_ value: Any) -> (Int, Data) { (200, (try? JSONSerialization.data(withJSONObject: value)) ?? Data()) }

    private func fail(_ status: Int, _ code: String, _ message: String) -> (Int, Data) {
        (status, (try? JSONSerialization.data(withJSONObject: ["error": ["code": code, "message": message]])) ?? Data())
    }

    // MARK: Mail

    /// The snapshot's HubInfo, with the features the demo can show.
    private var hubInfo: Object {
        var hub = bootstrap["hub"] as? Object ?? [:]
        var caps = hub["capabilities"] as? [String] ?? []
        for c in [MailCapability.nudges, MailCapability.threadCleanup, MailCapability.readReceipts, MailCapability.providerContacts, MailCapability.sendAndArchive]
        where !caps.contains(c) { caps.append(c) }
        hub["capabilities"] = caps
        return hub
    }

    /// "No reply yet": the two newest conversations in Sent that ended with your message.
    private func nudges() -> [Object] {
        let roles = folderRoles
        let sent = threads.filter { contains($0, view: "sent", roles: roles) && !dismissedNudges.contains($0["id"] as? String ?? "") }
        return sent.prefix(2).map { t in
            let msgs = messages[t["id"] as? String ?? ""] ?? []
            return ["thread": t, "sentAt": t["lastMessageAt"] ?? APIJSON.formatDate(Date()), "to": msgs.last?["to"] ?? []]
        }
    }

    private var folderRoles: [String: String] {
        Dictionary((bootstrap["folders"] as? [Object] ?? []).compactMap { f in
            (f["id"] as? String).map { ($0, f["role"] as? String ?? "custom") }
        }, uniquingKeysWith: { a, _ in a })
    }

    private func contains(_ t: Object, view: String, roles: [String: String]) -> Bool {
        let folders = t["folderIds"] as? [String] ?? []
        func has(_ role: String) -> Bool { folders.contains { roles[$0] == role } }
        let snoozed = (t["snoozedUntil"] as? String).flatMap(APIJSON.parseDate).map { $0 > Date() } == true
        let inInbox = t["inInbox"] as? Bool == true
        let binned = has("trash") || has("spam")
        switch view {
        case "inbox": return inInbox && !snoozed && t["screened"] as? Bool != true
        case "starred": return t["flagged"] as? Bool == true && !binned
        case "snoozed": return snoozed
        case "sent": return has("sent") && !binned
        case "archive": return has("archive") && !inInbox && !binned
        case "spam": return has("spam")
        case "trash": return has("trash")
        case "followups": return t["followUpAt"] is String
        case "screener": return t["screened"] as? Bool == true
        case "all", "search": return !binned
        default:
            if view.hasPrefix("saved:") { return !binned }
            if view.hasPrefix("folder:") { return folders.contains(String(view.dropFirst(7))) }
            if view.hasPrefix("tag:") { return (t["tagIds"] as? [String] ?? []).contains(String(view.dropFirst(4))) }
            return false
        }
    }

    private func scope(space: String?, mailbox: String?) -> Set<String>? {
        if let mailbox { return [mailbox] }
        guard let space, let s = (bootstrap["spaces"] as? [Object])?.first(where: { $0["id"] as? String == space }) else { return nil }
        return Set(s["mailboxIds"] as? [String] ?? [])
    }

    private func list(_ query: [String: String]) -> [Object] {
        let view = query["view"] ?? "inbox"
        let roles = folderRoles
        let boxes = scope(space: query["space"], mailbox: query["mailbox"])
        var q = query["q"] ?? ""
        if view.hasPrefix("saved:") { q = savedQuery(String(view.dropFirst(6))) ?? "" }
        // A search that names Trash or Spam looks there too.
        let binnedToo = view == "search" && ["in:trash", "in:spam"].contains { q.lowercased().contains($0) }
        let quick = QuickFilter.parse(query["filter"])
        let sort = ListSort(rawValue: query["sort"] ?? "") ?? .date
        let order = ListOrder(rawValue: query["order"] ?? "") ?? .desc
        let messageRows = query["unit"] == "message" && view != "snoozed" && view != "followups"
        let me = Set((bootstrap["identities"] as? [Object] ?? []).compactMap { ($0["email"] as? String)?.lowercased() })
        let rows: [Object] = messageRows ? threads.flatMap { t in (messages[t["id"] as? String ?? ""] ?? []).filter { $0["isDraft"] as? Bool != true }.map { messageRow($0, of: t, roles: roles) } } : threads.map { withSent(withSize($0), roles: roles) }
        let picked = rows.filter { t in
            guard contains(t, view: view, roles: roles) || (binnedToo && contains(t, view: "all", roles: [:])) else { return false }
            if let boxes, boxes.isDisjoint(with: t["mailboxIds"] as? [String] ?? []) { return false }
            if view == "inbox", let split = query["split"], !split.isEmpty,
               let s = (bootstrap["splits"] as? [Object])?.first(where: { $0["id"] as? String == split }),
               let category = Self.category(of: s), t["category"] as? String != category { return false }
            if quick.contains(.unread), (t["unreadCount"] as? Int ?? 0) == 0 { return false }
            if quick.contains(.flagged), t["flagged"] as? Bool != true { return false }
            if quick.contains(.attachments), t["hasAttachments"] as? Bool != true { return false }
            if quick.contains(.vip), t["isVip"] as? Bool != true { return false }
            if quick.contains(.tome) {
                let own = (messages[t["id"] as? String ?? ""] ?? []).filter { m in (t["messageId"] as? String).map { $0 == m["id"] as? String } ?? true }
                let toMe = own.contains { m in ((m["to"] as? [Object] ?? []) + (m["cc"] as? [Object] ?? [])).contains { me.contains(($0["email"] as? String ?? "").lowercased()) } }
                if !toMe { return false }
            }
            return matches(t, q, roles: roles)
        }
        // The Hub's order: decode once and compare the way the app does.
        let decoder = APIJSON.decoder()
        let decoded: [(Object, ThreadSummary)] = picked.compactMap { o in
            guard let data = try? JSONSerialization.data(withJSONObject: o), let t = try? decoder.decode(ThreadSummary.self, from: data) else { return nil }
            return (o, t)
        }
        return decoded.sorted { ListOrdering.before($0.1.listed(in: view), $1.1.listed(in: view), view: view, sort: sort, order: order) }.map(\.0)
    }

    /// The newest message in Sent, as the Hub says it (the Sent view orders by it).
    private func withSent(_ t: Object, roles: [String: String]) -> Object {
        let mine = (messages[t["id"] as? String ?? ""] ?? []).filter { m in
            m["isDraft"] as? Bool != true && (m["folderIds"] as? [String] ?? []).contains { roles[$0] == "sent" }
        }
        guard let last = mine.max(by: { ($0["date"] as? String ?? "") < ($1["date"] as? String ?? "") }) else { return t }
        var t = t
        t["sentAt"] = last["date"]
        t["sentMessageId"] = last["id"]
        t["sentSnippet"] = last["snippet"] ?? ""
        t["sentTo"] = Self.recipients(last)
        return t
    }

    /// protocol `ThreadSummary.sentTo`: To, else Cc and Bcc, five at most.
    private static func recipients(_ m: Object) -> [Object] {
        let to = m["to"] as? [Object] ?? []
        let all = to.isEmpty ? (m["cc"] as? [Object] ?? []) + (m["bcc"] as? [Object] ?? []) : to
        return Array(all.prefix(5))
    }

    /// A conversation with its size (all its messages).
    private func withSize(_ t: Object) -> Object {
        var t = t
        t["size"] = (messages[t["id"] as? String ?? ""] ?? []).reduce(0) { $0 + ($1["size"] as? Int ?? 0) }
        return t
    }

    /// One message as a list row (conversations off): `id` stays the conversation, counts are its own.
    private func messageRow(_ m: Object, of t: Object, roles: [String: String]) -> Object {
        var row = t
        let folders = m["folderIds"] as? [String] ?? []
        row["messageId"] = m["id"]
        row["sentTo"] = folders.contains { roles[$0] == "sent" } ? Self.recipients(m) : nil
        row["subject"] = m["subject"] ?? t["subject"]
        row["snippet"] = m["snippet"] ?? ""
        row["participants"] = [m["from"] ?? [:]]
        row["lastFrom"] = m["from"] ?? [:]
        row["messageCount"] = 1
        row["unreadCount"] = m["seen"] as? Bool == true ? 0 : 1
        row["lastMessageAt"] = m["date"]
        row["sortKey"] = m["date"]
        row["mailboxIds"] = [m["mailboxId"] ?? ""]
        row["folderIds"] = folders
        row["flagged"] = m["flagged"] as? Bool == true
        row["hasAttachments"] = (m["attachments"] as? [Object] ?? []).contains { $0["inline"] as? Bool != true }
        row["draftCount"] = 0
        row["inInbox"] = folders.contains { roles[$0] == "inbox" }
        row["size"] = m["size"] as? Int ?? 0
        if m["flagged"] as? Bool != true {
            row["flagColor"] = nil
            row["flagDueAt"] = nil
        } else {
            row["flagDueAt"] = nil
        }
        return row
    }

    private static func category(of split: Object) -> String? {
        for key in ["category", "builtin", "key", "name"] {
            if let v = (split[key] as? String)?.lowercased(), ["people", "notifications", "newsletters"].contains(v) { return v }
        }
        return nil
    }

    private func counts(space: String?, mailbox: String?) -> Object {
        let roles = folderRoles
        let boxes = scope(space: space, mailbox: mailbox)
        let mine = threads.filter { t in boxes.map { !$0.isDisjoint(with: t["mailboxIds"] as? [String] ?? []) } ?? true }
        func pair(_ list: [Object]) -> Object { ["total": list.count, "unread": list.filter { ($0["unreadCount"] as? Int ?? 0) > 0 }.count] }
        var views: Object = [:]
        for v in ["inbox", "starred", "snoozed", "followups", "screener"] { views[v] = pair(mine.filter { contains($0, view: v, roles: roles) }) }
        let inbox = mine.filter { contains($0, view: "inbox", roles: roles) }
        var splits: Object = [:]
        for s in bootstrap["splits"] as? [Object] ?? [] {
            guard let id = s["id"] as? String, let c = Self.category(of: s) else { continue }
            splits[id] = pair(inbox.filter { $0["category"] as? String == c })
        }
        for s in bootstrap["splits"] as? [Object] ?? [] where s["placement"] as? String == "sidebar" {
            guard let id = s["id"] as? String else { continue }
            let q = s["query"] as? String ?? ""
            splits[id] = pair(mine.filter { contains($0, view: "saved:\(id)", roles: roles) && matches($0, q, roles: roles) })
        }
        var perMailbox: Object = [:]
        for m in bootstrap["mailboxes"] as? [Object] ?? [] {
            guard let id = m["id"] as? String else { continue }
            perMailbox[id] = ["inboxUnread": pair(inbox.filter { ($0["mailboxIds"] as? [String] ?? []).contains(id) })["unread"]]
        }
        var tags: Object = [:]
        for tag in bootstrap["tags"] as? [Object] ?? [] {
            guard let id = tag["id"] as? String else { continue }
            tags[id] = pair(mine.filter { contains($0, view: "tag:\(id)", roles: roles) })
        }
        return ["views": views, "splits": splits, "mailboxes": perMailbox, "tags": tags]
    }

    /// Like the Hub's aggregation (hub/internal/mail/subscriptions.go), by sender: the demo has no List-Id.
    private func subscriptions(days: Int) -> [Object] {
        let roles = folderRoles
        let recentSince = Date().addingTimeInterval(-Double(days) * 86_400)
        let blocked = Set(((contacts as? Object)?["contacts"] as? [Object] ?? []).filter { $0["blocked"] as? Bool == true }
            .flatMap { $0["emails"] as? [String] ?? [] }.map { $0.lowercased() })
        var byKey: [String: Object] = [:]
        var order: [String] = []
        let rows = threads.flatMap { t in (messages[t["id"] as? String ?? ""] ?? []).map { (t, $0) } }
            .filter { _, m in m["listUnsubscribe"] is Object }
            .sorted { ($0.1["date"] as? String ?? "") > ($1.1["date"] as? String ?? "") }
        for (t, m) in rows {
            let folders = t["folderIds"] as? [String] ?? []
            if folders.contains(where: { roles[$0] == "trash" || roles[$0] == "spam" }) { continue }
            let from = m["from"] as? Object ?? [:]
            let email = (from["email"] as? String ?? "").lowercased()
            let key = "from:" + email
            let threadId = t["id"] as? String ?? ""
            var s = byKey[key] ?? {
                order.append(key)
                let lu = m["listUnsubscribe"] as? Object ?? [:]
                let method = lu["oneClick"] as? Bool == true ? "oneclick" : lu["url"] is String ? "url" : "mailto"
                return ["id": key, "name": from["name"] as? String ?? "", "email": email, "mailboxIds": [String](), "recentCount": 0,
                        "lastDate": m["date"] ?? "", "threadId": threadId, "unsubscribe": method, "inboxThreadIds": [String](),
                        "blocked": blocked.contains(email)]
            }()
            if let d = (m["date"] as? String).flatMap(APIJSON.parseDate), d >= recentSince { s["recentCount"] = (s["recentCount"] as? Int ?? 0) + 1 }
            var boxes = s["mailboxIds"] as? [String] ?? []
            if let mb = m["mailboxId"] as? String, !boxes.contains(mb) { boxes.append(mb) }
            s["mailboxIds"] = boxes
            var inbox = s["inboxThreadIds"] as? [String] ?? []
            if contains(t, view: "inbox", roles: roles), !inbox.contains(threadId) { inbox.append(threadId) }
            s["inboxThreadIds"] = inbox
            byKey[key] = s
        }
        return order.compactMap { byKey[$0] }.sorted { a, b in
            let ra = a["recentCount"] as? Int ?? 0, rb = b["recentCount"] as? Int ?? 0
            return ra != rb ? ra > rb : (a["lastDate"] as? String ?? "") > (b["lastDate"] as? String ?? "")
        }
    }

    /// Runs one command; returns its result data, if it has any (view.empty: the count).
    @discardableResult
    private func run(_ command: Object) -> Object? {
        let type = command["type"] as? String ?? ""
        if type.hasPrefix("message.") {
            runMessage(command)
            return nil
        }
        if type == "view.empty" { return ["count": empty(command)] }
        var ids = Set(command["threadIds"] as? [String] ?? [])
        if let one = command["threadId"] as? String { ids.insert(one) }
        let roles = folderRoles
        func folders(_ t: Object, _ role: String) -> [String] {
            let boxes = Set(t["mailboxIds"] as? [String] ?? [])
            return (bootstrap["folders"] as? [Object] ?? []).filter { $0["role"] as? String == role && boxes.contains($0["mailboxId"] as? String ?? "") }.compactMap { $0["id"] as? String }
        }
        if type == "thread.delete" {
            threads.removeAll { ids.contains($0["id"] as? String ?? "") }
            for id in ids { messages[id] = nil }
            return nil
        }
        for i in threads.indices where ids.contains(threads[i]["id"] as? String ?? "") {
            var t = threads[i]
            let id = t["id"] as? String ?? ""
            let current = t["folderIds"] as? [String] ?? []
            func without(_ gone: Set<String>) -> [String] { current.filter { !gone.contains(roles[$0] ?? "") } }
            switch type {
            case "thread.markRead":
                let read = command["read"] as? Bool == true
                t["unreadCount"] = read ? 0 : 1
                messages[id] = messages[id]?.map { var m = $0; m["seen"] = read; return m }
            case "thread.flag":
                let flagged = command["flagged"] as? Bool == true
                t["flagged"] = flagged
                if !flagged {
                    t["flagColor"] = nil
                    t["flagDueAt"] = nil
                } else {
                    if let color = command["color"] as? Int { t["flagColor"] = color }
                    if command.keys.contains("dueAt") { t["flagDueAt"] = command["dueAt"] as? String }
                }
                // The newest message carries a new flag; unflagging clears them all.
                if var list = messages[id], !list.isEmpty {
                    for j in list.indices where !flagged || j == list.count - 1 { list[j]["flagged"] = flagged || list[j]["flagged"] as? Bool == true }
                    messages[id] = list
                }
            case "thread.color": t["color"] = command["color"] as? Int
            case "thread.markSafe":
                markSafe(id, safe: command["safe"] as? Bool == true)
                continue
            case "thread.notifyReplies": t["notifyReplies"] = command["notifyReplies"]
            case "thread.reportPhishing":
                t["inInbox"] = false
                t["folderIds"] = folders(t, "spam")
            case "thread.pin": t["pinned"] = command["pinned"]
            case "thread.mute":
                t["muted"] = command["muted"]
                if command["muted"] as? Bool == true { t["inInbox"] = false }
            case "thread.archive":
                t["inInbox"] = false
                t["folderIds"] = without(["inbox"]) + folders(t, "archive")
            case "thread.moveToInbox":
                t["inInbox"] = true
                t["folderIds"] = without(["trash", "spam", "archive"]) + folders(t, "inbox")
            case "thread.trash":
                t["inInbox"] = false
                t["folderIds"] = folders(t, "trash")
            case "thread.spam":
                let spam = command["spam"] as? Bool == true
                t["inInbox"] = !spam
                t["folderIds"] = spam ? folders(t, "spam") : without(["spam"]) + folders(t, "inbox")
            case "thread.move":
                if let folder = command["folderId"] as? String {
                    t["folderIds"] = [folder]
                    t["inInbox"] = roles[folder] == "inbox"
                }
            case "thread.tag":
                var tags = t["tagIds"] as? [String] ?? []
                let tag = command["tagId"] as? String ?? ""
                tags.removeAll { $0 == tag }
                if command["add"] as? Bool == true { tags.append(tag) }
                t["tagIds"] = tags
            case "thread.snooze": t["snoozedUntil"] = command["until"] as? String
            case "thread.followUp": t["followUpAt"] = command["at"] as? String
            default: break
            }
            // Moves take the messages along (the demo keeps them in their conversation's folders).
            if let moved = t["folderIds"] as? [String], moved != current {
                messages[id] = messages[id]?.map { var m = $0; m["folderIds"] = moved.filter { f in roles[f] != nil }; return m }
            }
            threads[i] = t
        }
        return nil
    }

    /// message.* commands: the message changes, then its conversation follows from its messages.
    private func runMessage(_ command: Object) {
        let type = command["type"] as? String ?? ""
        let ids = Set(command["messageIds"] as? [String] ?? [])
        let roles = folderRoles
        func folder(_ mailbox: String, _ role: String) -> [String] {
            (bootstrap["folders"] as? [Object] ?? []).filter { $0["role"] as? String == role && $0["mailboxId"] as? String == mailbox }.compactMap { $0["id"] as? String }
        }
        var touched = Set<String>()
        for (tid, list) in messages {
            var list = list
            var changed = false
            for j in list.indices where ids.contains(list[j]["id"] as? String ?? "") {
                var m = list[j]
                let mailbox = m["mailboxId"] as? String ?? ""
                let current = m["folderIds"] as? [String] ?? []
                func without(_ gone: Set<String>) -> [String] { current.filter { !gone.contains(roles[$0] ?? "") } }
                switch type {
                case "message.markRead": m["seen"] = command["read"] as? Bool == true
                case "message.flag": m["flagged"] = command["flagged"] as? Bool == true
                case "message.trash": m["folderIds"] = folder(mailbox, "trash")
                case "message.archive": m["folderIds"] = without(["inbox"]) + folder(mailbox, "archive")
                case "message.moveToInbox": m["folderIds"] = without(["trash", "spam", "archive"]) + folder(mailbox, "inbox")
                case "message.spam":
                    m["folderIds"] = command["spam"] as? Bool == true ? folder(mailbox, "spam") : without(["spam"]) + folder(mailbox, "inbox")
                case "message.move":
                    if let f = command["folderId"] as? String { m["folderIds"] = [f] }
                default: break
                }
                list[j] = m
                changed = true
            }
            if changed {
                messages[tid] = list
                touched.insert(tid)
            }
        }
        for i in threads.indices {
            guard let id = threads[i]["id"] as? String, touched.contains(id), let list = messages[id] else { continue }
            var t = threads[i]
            var folders: [String] = []
            for m in list { for f in m["folderIds"] as? [String] ?? [] where !folders.contains(f) { folders.append(f) } }
            t["folderIds"] = folders
            t["inInbox"] = folders.contains { roles[$0] == "inbox" }
            t["unreadCount"] = list.filter { $0["seen"] as? Bool != true }.count
            let flagged = list.contains { $0["flagged"] as? Bool == true }
            t["flagged"] = flagged
            if !flagged {
                t["flagColor"] = nil
                t["flagDueAt"] = nil
            }
            threads[i] = t
        }
    }

    /// view.empty: deletes every conversation in Trash or Spam (of the given mailboxes); returns how many.
    private func empty(_ command: Object) -> Int {
        let role = command["view"] as? String == "spam" ? "spam" : "trash"
        let only = (command["mailbox"] as? String).map { Set($0.split(separator: ",").map(String.init)) }
        let roles = folderRoles
        let gone = threads.filter { t in
            if let only, only.isDisjoint(with: t["mailboxIds"] as? [String] ?? []) { return false }
            return (t["folderIds"] as? [String] ?? []).contains { roles[$0] == role }
        }.compactMap { $0["id"] as? String }
        threads.removeAll { gone.contains($0["id"] as? String ?? "") }
        for id in gone { messages[id] = nil }
        return gone.count
    }

    // MARK: Search depth

    private func savedQuery(_ id: String) -> String? {
        (bootstrap["splits"] as? [Object])?.first { $0["id"] as? String == id }?["query"] as? String
    }

    /// The query language, roughly: words, "phrases", -negation, OR, and the common operators.
    private func matches(_ t: Object, _ q: String, roles: [String: String]) -> Bool {
        let q = q.trimmingCharacters(in: .whitespaces)
        guard !q.isEmpty else { return true }
        return q.components(separatedBy: " OR ").contains { alternative in
            SearchQuery.tokens(alternative).allSatisfy { tok in
                let hit = matches(t, tok, roles: roles)
                return tok.negated ? !hit : hit
            }
        }
    }

    private func matches(_ t: Object, _ tok: SearchQuery.Token, roles: [String: String]) -> Bool {
        let v = tok.value.lowercased().trimmingCharacters(in: CharacterSet(charactersIn: "(){}"))
        let people = (t["participants"] as? [Object] ?? []).map { "\($0["name"] ?? "") \($0["email"] ?? "")" }.joined(separator: " ").lowercased()
        let files = attachments(of: t)
        let subject = (t["subject"] as? String ?? "").lowercased()
        let snippet = (t["snippet"] as? String ?? "").lowercased()
        let folders = t["folderIds"] as? [String] ?? []
        let date = (t["lastMessageAt"] as? String).flatMap(APIJSON.parseDate) ?? Date()
        switch tok.op {
        case nil:
            return v.isEmpty || "\(subject) \(snippet) \(people) \(files.map { $0.1["filename"] as? String ?? "" }.joined(separator: " "))".lowercased().contains(v)
        case "subject": return subject.contains(v)
        case "body": return snippet.contains(v)
        case "from":
            let from = t["lastFrom"] as? Object ?? [:]
            return "\(from["name"] ?? "") \(from["email"] ?? "")".lowercased().contains(v) || people.contains(v)
        case "to", "cc": return people.contains(v)
        case "filename": return files.contains { ($0.1["filename"] as? String ?? "").lowercased().contains(v) }
        case "is":
            switch v {
            case "unread": return (t["unreadCount"] as? Int ?? 0) > 0
            case "read": return (t["unreadCount"] as? Int ?? 0) == 0
            case "starred": return t["flagged"] as? Bool == true
            case "pinned": return t["pinned"] as? Bool == true
            case "vip": return t["isVip"] as? Bool == true
            case "muted": return t["muted"] as? Bool == true
            case "snoozed": return t["snoozedUntil"] is String
            default: return true
            }
        case "has":
            switch v {
            case "attachment": return t["hasAttachments"] as? Bool == true
            case "invite": return files.contains { ($0.1["contentType"] as? String ?? "").contains("calendar") }
            case "link": return true
            default: return files.contains { Self.kind($0.1) == v }
            }
        case "in":
            switch v {
            case "inbox": return t["inInbox"] as? Bool == true
            case "all": return true
            case "sent", "archive", "trash", "spam", "drafts": return folders.contains { roles[$0] == v }
            default:
                let names = (bootstrap["folders"] as? [Object] ?? []).filter { folders.contains($0["id"] as? String ?? "") }
                return names.contains { ($0["name"] as? String ?? "").lowercased() == v || ($0["path"] as? String ?? "").lowercased() == v }
            }
        case "mailbox":
            let boxes = (bootstrap["mailboxes"] as? [Object] ?? []).filter { ($0["email"] as? String ?? "").lowercased().contains(v) }.compactMap { $0["id"] as? String }
            return !Set(boxes).isDisjoint(with: t["mailboxIds"] as? [String] ?? [])
        case "tag":
            let tags = (bootstrap["tags"] as? [Object] ?? []).filter { ($0["name"] as? String ?? "").lowercased() == v }.compactMap { $0["id"] as? String }
            return !Set(tags).isDisjoint(with: t["tagIds"] as? [String] ?? [])
        case "newer_than", "older_than":
            guard let n = Double(v.dropLast()), let unit = v.last else { return true }
            let days: Double = switch unit { case "w": n * 7; case "m": n * 30; case "y": n * 365; default: n }
            let cut = Date().addingTimeInterval(-days * 86_400)
            return tok.op == "newer_than" ? date >= cut : date < cut
        case "after", "before", "newer", "older":
            let f = DateFormatter()
            f.locale = Locale(identifier: "en_US_POSIX")
            f.dateFormat = "yyyy-MM-dd"
            guard let d = f.date(from: v) ?? { f.dateFormat = "yyyy/MM/dd"; return f.date(from: v) }() else { return true }
            return tok.op == "after" || tok.op == "newer" ? date >= d : date < d
        default:
            return true
        }
    }

    /// (message, attachment) for every file of a conversation, pictures in the text left out.
    private func attachments(of t: Object) -> [(Object, Object)] {
        (messages[t["id"] as? String ?? ""] ?? []).flatMap { m in
            (m["attachments"] as? [Object] ?? []).filter { $0["inline"] as? Bool != true }.map { (m, $0) }
        }
    }

    private static func kind(_ a: Object) -> String {
        let type = (a["contentType"] as? String ?? "").lowercased()
        let ext = ((a["filename"] as? String ?? "") as NSString).pathExtension.lowercased()
        if type.hasPrefix("image/") { return "image" }
        if type == "application/pdf" || ext == "pdf" { return "pdf" }
        if ["doc", "docx", "odt", "rtf", "txt", "pages", "md"].contains(ext) || type.contains("word") { return "document" }
        if ["xls", "xlsx", "ods", "csv", "numbers"].contains(ext) || type.contains("sheet") || type.contains("excel") { return "spreadsheet" }
        if ["ppt", "pptx", "odp", "key"].contains(ext) || type.contains("presentation") || type.contains("powerpoint") { return "presentation" }
        if ["zip", "gz", "tgz", "tar", "7z", "rar"].contains(ext) || type.contains("zip") { return "archive" }
        if type.hasPrefix("audio/") { return "audio" }
        if type.hasPrefix("video/") { return "video" }
        return "other"
    }

    private func suggest(_ q: String) -> [Object] {
        let last = (q.split(separator: " ", omittingEmptySubsequences: false).last.map(String.init) ?? "").lowercased()
        guard !last.isEmpty else { return [] }
        let operators = ["from:", "to:", "subject:", "body:", "has:attachment", "has:pdf", "has:document", "has:spreadsheet",
                         "has:presentation", "has:image", "is:unread", "is:starred", "in:sent", "in:archive", "newer_than:7d"]
        var out: [Object] = operators.filter { $0.hasPrefix(last) && $0 != last }.map { ["kind": "operator", "label": $0, "insert": $0] }
        if !last.contains(":") {
            let all = (contacts as? Object)?["contacts"] as? [Object] ?? []
            for c in all {
                guard let email = (c["emails"] as? [String])?.first, "\(c["name"] ?? "") \(email)".lowercased().contains(last) else { continue }
                out.append(["kind": "contact", "label": "\(c["name"] as? String ?? email) <\(email)>", "insert": "from:\(email)"])
            }
        }
        return Array(out.prefix(8))
    }

    /// Like the providers' own search: also finds words that are only in the message text.
    private func serverSearch(_ input: Object) -> Object {
        let q = input["q"] as? String ?? ""
        let roles = folderRoles
        let boxes = scope(space: input["space"] as? String, mailbox: (input["mailbox"] as? String).flatMap { $0.contains(",") ? nil : $0 })
        let words = SearchQuery.highlightTerms(q)
        let found = threads.filter { t in
            guard contains(t, view: "search", roles: roles) else { return false }
            if let boxes, boxes.isDisjoint(with: t["mailboxIds"] as? [String] ?? []) { return false }
            if matches(t, q, roles: roles) { return true }
            guard !words.isEmpty else { return false }
            let text = (messages[t["id"] as? String ?? ""] ?? []).compactMap { m -> String? in
                let b = bodies[m["id"] as? String ?? ""]
                return (b?["text"] as? String) ?? (b?["html"] as? String)
            }.joined(separator: " ").lowercased()
            return words.allSatisfy { text.contains($0) }
        }
        .sorted { ($0["lastMessageAt"] as? String ?? "") > ($1["lastMessageAt"] as? String ?? "") }
        let mailboxes = (bootstrap["mailboxes"] as? [Object] ?? []).compactMap { $0["id"] as? String }.filter { boxes?.contains($0) ?? true }
        return ["threads": found, "mailboxes": mailboxes.map { id -> Object in
            ["mailboxId": id, "status": "searched", "matches": found.filter { ($0["mailboxIds"] as? [String] ?? []).contains(id) }.count]
        }]
    }

    private func attachmentPage(_ query: [String: String]) -> Object {
        let roles = folderRoles
        let boxes = scope(space: query["space"], mailbox: query["mailbox"])
        let kind = query["kind"] ?? "all"
        let from = (query["from"] ?? "").lowercased()
        let name = (query["q"] ?? "").lowercased()
        var items: [Object] = []
        for t in threads where contains(t, view: "all", roles: roles) {
            if let boxes, boxes.isDisjoint(with: t["mailboxIds"] as? [String] ?? []) { continue }
            for (m, a) in attachments(of: t) {
                let k = Self.kind(a)
                if kind != "all", k != kind { continue }
                let sender = m["from"] as? Object ?? [:]
                if !from.isEmpty, !"\(sender["name"] ?? "") \(sender["email"] ?? "")".lowercased().contains(from) { continue }
                if !name.isEmpty, !(a["filename"] as? String ?? "").lowercased().contains(name) { continue }
                var item = a
                item["kind"] = k
                item["messageId"] = m["id"] ?? ""
                item["threadId"] = t["id"] ?? ""
                item["mailboxId"] = m["mailboxId"] ?? (t["mailboxIds"] as? [String])?.first ?? ""
                item["from"] = sender
                item["subject"] = m["subject"] ?? t["subject"] ?? ""
                item["date"] = m["date"] ?? t["lastMessageAt"] ?? ""
                items.append(item)
            }
        }
        items.sort { ($0["date"] as? String ?? "") > ($1["date"] as? String ?? "") }
        let start = Int(query["cursor"] ?? "") ?? 0
        let limit = min(200, max(1, Int(query["limit"] ?? "") ?? 50))
        let page = Array(items.dropFirst(start).prefix(limit))
        let next = start + page.count < items.count ? String(start + page.count) : nil
        return ["attachments": page, "nextCursor": next.map { $0 as Any } ?? NSNull()]
    }

    /// Made-up file contents: a picture for images, a one-page PDF for PDFs, a line of text otherwise.
    private func file(_ id: String) -> Data? {
        let a = uploads[id]?.meta ?? threads.lazy.flatMap { self.attachments(of: $0) }.first { $0.1["id"] as? String == id }?.1
        guard let a else { return nil }
        let seed = id.unicodeScalars.reduce(0) { ($0 &* 31 &+ Int($1.value)) & 0xffff }
        switch Self.kind(a) {
        case "image": return Self.picture(seed: seed)
        case "pdf": return Self.pdf(seed: seed)
        default: return Data("A file from the Postern demo: \(a["filename"] as? String ?? "")\n".utf8)
        }
    }

    private static func picture(seed: Int) -> Data {
        let w = 640, h = 420
        guard let ctx = CGContext(data: nil, width: w, height: h, bitsPerComponent: 8, bytesPerRow: 0, space: CGColorSpaceCreateDeviceRGB(),
                                  bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue) else { return Data() }
        let skies: [(CGFloat, CGFloat, CGFloat)] = [(0.98, 0.62, 0.35), (0.35, 0.62, 0.92), (0.55, 0.40, 0.78), (0.95, 0.45, 0.50)]
        let sky = skies[seed % skies.count]
        let colors = [CGColor(red: sky.0, green: sky.1, blue: sky.2, alpha: 1), CGColor(red: 0.10, green: 0.18, blue: 0.30, alpha: 1)] as CFArray
        if let g = CGGradient(colorsSpace: CGColorSpaceCreateDeviceRGB(), colors: colors, locations: [0, 1]) {
            ctx.drawLinearGradient(g, start: CGPoint(x: 0, y: h), end: .zero, options: [])
        }
        ctx.setFillColor(CGColor(red: 1, green: 0.93, blue: 0.75, alpha: 0.9))
        ctx.fillEllipse(in: CGRect(x: 120 + seed % 300, y: 200, width: 110, height: 110))
        ctx.setFillColor(CGColor(red: 0.06, green: 0.12, blue: 0.16, alpha: 1))
        ctx.fill(CGRect(x: 0, y: 0, width: w, height: 120))
        guard let image = ctx.makeImage() else { return Data() }
        let out = NSMutableData()
        guard let dest = CGImageDestinationCreateWithData(out as CFMutableData, UTType.png.identifier as CFString, 1, nil) else { return Data() }
        CGImageDestinationAddImage(dest, image, nil)
        CGImageDestinationFinalize(dest)
        return out as Data
    }

    private static func pdf(seed: Int) -> Data {
        let out = NSMutableData()
        var box = CGRect(x: 0, y: 0, width: 595, height: 842)
        guard let consumer = CGDataConsumer(data: out as CFMutableData), let ctx = CGContext(consumer: consumer, mediaBox: &box, nil) else { return Data() }
        ctx.beginPDFPage(nil)
        ctx.setFillColor(CGColor(red: 0.23, green: 0.42, blue: 0.96, alpha: 1))
        ctx.fill(CGRect(x: 60, y: 742, width: 220, height: 28))
        ctx.setFillColor(CGColor(gray: 0.75, alpha: 1))
        for i in 0..<18 {
            let width = CGFloat(300 + (seed >> (i % 8) & 0xff))
            ctx.fill(CGRect(x: 60, y: 690 - CGFloat(i) * 30, width: min(475, width), height: 10))
        }
        ctx.endPDFPage()
        ctx.closePDF()
        return out as Data
    }

    private func save(draft input: Object, id: String?) -> Object {
        let id = id ?? "drf_demo\(drafts.count + 1)"
        let now = APIJSON.formatDate(Date())
        let old = drafts.first { $0["id"] as? String == id }
        var d = input
        d["id"] = id
        d["attachments"] = (input["attachmentIds"] as? [String] ?? []).compactMap { uploads[$0]?.meta }
        d["createdAt"] = old?["createdAt"] ?? now
        d["updatedAt"] = now
        drafts.removeAll { $0["id"] as? String == id }
        drafts.insert(d, at: 0)
        return d
    }

    /// Smart From, roughly as the Hub does it: the address of the mailbox where you last wrote
    /// with the first of these people.
    private func smartFrom(_ input: Object) -> String? {
        let wanted = Set((input["to"] as? [Object] ?? []).compactMap { ($0["email"] as? String)?.lowercased() })
        let identities = bootstrap["identities"] as? [Object] ?? []
        for m in messages.values.joined() {
            let people = ([m["from"]] + (m["to"] as? [Any] ?? []) + (m["cc"] as? [Any] ?? [])).compactMap { ($0 as? Object)?["email"] as? String }
            guard people.contains(where: { wanted.contains($0.lowercased()) }), let mailbox = m["mailboxId"] as? String else { continue }
            let mine = identities.filter { $0["mailboxId"] as? String == mailbox }
            return (mine.first { $0["isDefault"] as? Bool == true } ?? mine.first)?["id"] as? String
        }
        return nil
    }

    /// One certificate for the demo's own address, so signing can be seen.
    private func demoCertificates() -> [Object] { [demoCertificate(id: "smime_demo")] }

    private func demoCertificate(id: String) -> Object {
        let identities = bootstrap["identities"] as? [Object] ?? []
        let me = identities.first { $0["isDefault"] as? Bool == true } ?? identities.first
        let now = Date()
        return ["id": id, "emails": [me?["email"] as? String ?? "demo@example.com"], "name": me?["name"] as? String ?? "Demo",
                "issuer": "Demo Certificate Authority", "notBefore": APIJSON.formatDate(now.addingTimeInterval(-30 * 86400)),
                "notAfter": APIJSON.formatDate(now.addingTimeInterval(335 * 86400)), "expired": false, "signByDefault": true,
                "fingerprint": "demo"]
    }

    private func save(template input: Object, id: String?) -> Object {
        var list = bootstrap["templates"] as? [Object] ?? []
        let id = id ?? "tpl_demo\(list.count + 1)"
        var t = list.first { $0["id"] as? String == id } ?? ["sortOrder": list.count]
        t.merge(input) { _, new in new }
        t["id"] = id
        for key in ["shortcut", "subject"] where (t[key] as? String)?.isEmpty == true { t.removeValue(forKey: key) }
        if let i = list.firstIndex(where: { $0["id"] as? String == id }) { list[i] = t } else { list.append(t) }
        bootstrap["templates"] = list
        cursor += 1
        return t
    }

    /// A multipart upload (APIClient.upload): the file is kept for this session.
    private func upload(_ raw: Data) -> Object {
        let text = String(decoding: raw.prefix(2048), as: UTF8.self)
        let filename = text.firstMatch(of: /filename="([^"]*)"/).map { String($0.output.1) } ?? "file"
        let type = text.firstMatch(of: /Content-Type: ([^\r\n]+)/).map { String($0.output.1) } ?? "application/octet-stream"
        // The file's bytes: between the blank line after its headers and the closing boundary.
        var data = Data()
        if let start = raw.range(of: Data("filename=".utf8)).flatMap({ raw.range(of: Data("\r\n\r\n".utf8), in: $0.upperBound..<raw.endIndex) }),
           let end = raw.range(of: Data("\r\n--postern-".utf8), options: .backwards, in: start.upperBound..<raw.endIndex) {
            data = raw.subdata(in: start.upperBound..<end.lowerBound)
        }
        let id = "upl_demo\(uploads.count + 1)"
        var meta: Object = ["id": id, "filename": filename, "contentType": type, "size": data.count]
        if text.contains("name=\"inline\"") { meta["contentId"] = "\(id)@demo.postern.invalid" }
        uploads[id] = (meta, data)
        return meta
    }

    private func prefill(_ input: Object) -> Object {
        let mode = input["mode"] as? String ?? "reply"
        let id = input["messageId"] as? String
        let plain = input["plainText"] as? Bool ?? false
        guard let m = messages.values.joined().first(where: { $0["id"] as? String == id }) else { return ["to": [], "cc": [], "bcc": [], "subject": "", "html": plain ? "" : "<p></p>"] }
        let subject = m["subject"] as? String ?? ""
        let mailbox = m["mailboxId"] as? String
        let identity = (bootstrap["identities"] as? [Object])?.first { $0["mailboxId"] as? String == mailbox }
        let mine = Set((bootstrap["identities"] as? [Object] ?? []).compactMap { $0["email"] as? String })
        let prefix = mode == "forward" ? "Fwd: " : "Re: "
        var draft: Object = [
            "identityId": identity?["id"] ?? "",
            "to": mode == "forward" ? [] : [m["from"] ?? [:]],
            "cc": mode == "replyAll" ? ((m["to"] as? [Object] ?? []) + (m["cc"] as? [Object] ?? [])).filter { !mine.contains($0["email"] as? String ?? "") } : [],
            "bcc": [Object](),
            "subject": subject.lowercased().hasPrefix(prefix.lowercased()) ? subject : prefix + subject,
            "html": plain ? "" : "<p></p>",
            "replyMode": mode,
        ]
        if plain {
            draft["plainText"] = true
            let quoted = (m["snippet"] as? String ?? "").split(separator: "\n", omittingEmptySubsequences: false).map { "> " + $0 }.joined(separator: "\n")
            draft["text"] = "\n\n" + "On \((m["from"] as? Object)?["email"] as? String ?? "") wrote:\n" + quoted
        }
        draft[mode == "forward" ? "forwardOfMessageId" : "inReplyToMessageId"] = id
        return draft
    }
}
