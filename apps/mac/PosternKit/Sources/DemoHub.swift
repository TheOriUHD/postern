import Foundation
import os

/// "Try the demo": a Hub that lives in memory and answers from a snapshot of made-up mail, so the
/// app can be tried (and reviewed) without a server. Nothing leaves the device or is kept.
public final class DemoHub: @unchecked Sendable {
    public static let address = URL(string: "https://demo.postern.invalid")!
    private static let current = OSAllocatedUnfairLock<DemoHub?>(initialState: nil)
    typealias Object = [String: Any]

    private let lock = NSLock()
    private var bootstrap: Object
    private var settings: Object
    var threads: [Object]
    var messages: [String: [Object]]
    var bodies: [String: Object]
    /// Imports started in the demo (DemoHub+Reading).
    var importJobs: [String: Object] = [:]
    private let contacts: Any
    private var drafts: [Object] = []
    private var cursor: Int64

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
        let body = Self.object(request)

        switch (method, path.first ?? "", path.count) {
        case ("GET", "info", 1): return ok(bootstrap["hub"] ?? [:])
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
        case ("POST", "compose", 2): return ok(prefill(body))
        default:
            return fail(409, "demo", "This isn’t part of the demo. Connect your own Hub to use it.")
        }
    }

    private static func object(_ request: URLRequest) -> Object {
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
        return data.flatMap { try? JSONSerialization.jsonObject(with: $0) as? Object } ?? [:]
    }

    private func ok(_ value: Any) -> (Int, Data) { (200, (try? JSONSerialization.data(withJSONObject: value)) ?? Data()) }

    private func fail(_ status: Int, _ code: String, _ message: String) -> (Int, Data) {
        (status, (try? JSONSerialization.data(withJSONObject: ["error": ["code": code, "message": message]])) ?? Data())
    }

    // MARK: Mail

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
        let words = (query["q"] ?? "").lowercased().split(separator: " ").filter { !$0.contains(":") }
        let filters = Set((query["q"] ?? "").lowercased().split(separator: " ").filter { $0.contains(":") })
        let quick = QuickFilter.parse(query["filter"])
        let sort = ListSort(rawValue: query["sort"] ?? "") ?? .date
        let order = ListOrder(rawValue: query["order"] ?? "") ?? .desc
        let messageRows = query["unit"] == "message" && view != "snoozed" && view != "followups"
        let me = Set((bootstrap["identities"] as? [Object] ?? []).compactMap { ($0["email"] as? String)?.lowercased() })
        let rows: [Object] = messageRows ? threads.flatMap { t in (messages[t["id"] as? String ?? ""] ?? []).filter { $0["isDraft"] as? Bool != true }.map { messageRow($0, of: t, roles: roles) } } : threads.map(withSize)
        let picked = rows.filter { t in
            guard contains(t, view: view, roles: roles) else { return false }
            if let boxes, boxes.isDisjoint(with: t["mailboxIds"] as? [String] ?? []) { return false }
            if view == "inbox", let split = query["split"], !split.isEmpty,
               let s = (bootstrap["splits"] as? [Object])?.first(where: { $0["id"] as? String == split }),
               let category = Self.category(of: s), t["category"] as? String != category { return false }
            if filters.contains("is:unread"), (t["unreadCount"] as? Int ?? 0) == 0 { return false }
            if filters.contains("is:starred"), t["flagged"] as? Bool != true { return false }
            if filters.contains("has:attachment"), t["hasAttachments"] as? Bool != true { return false }
            if filters.contains("is:vip"), t["isVip"] as? Bool != true { return false }
            if quick.contains(.unread), (t["unreadCount"] as? Int ?? 0) == 0 { return false }
            if quick.contains(.flagged), t["flagged"] as? Bool != true { return false }
            if quick.contains(.attachments), t["hasAttachments"] as? Bool != true { return false }
            if quick.contains(.vip), t["isVip"] as? Bool != true { return false }
            if quick.contains(.tome) {
                let own = (messages[t["id"] as? String ?? ""] ?? []).filter { m in (t["messageId"] as? String).map { $0 == m["id"] as? String } ?? true }
                let toMe = own.contains { m in ((m["to"] as? [Object] ?? []) + (m["cc"] as? [Object] ?? [])).contains { me.contains(($0["email"] as? String ?? "").lowercased()) } }
                if !toMe { return false }
            }
            let people = (t["participants"] as? [Object] ?? []).map { "\($0["name"] ?? "") \($0["email"] ?? "")" }.joined(separator: " ")
            let text = "\(t["subject"] ?? "") \(t["snippet"] ?? "") \(people)".lowercased()
            return words.allSatisfy { text.contains($0) }
        }
        // The Hub's order: decode once and compare the way the app does.
        let decoder = APIJSON.decoder()
        let decoded: [(Object, ThreadSummary)] = picked.compactMap { o in
            guard let data = try? JSONSerialization.data(withJSONObject: o), let t = try? decoder.decode(ThreadSummary.self, from: data) else { return nil }
            return (o, t)
        }
        return decoded.sorted { ListOrdering.before($0.1, $1.1, view: view, sort: sort, order: order) }.map(\.0)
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

    private func save(draft input: Object, id: String?) -> Object {
        let id = id ?? "drf_demo\(drafts.count + 1)"
        let now = APIJSON.formatDate(Date())
        let old = drafts.first { $0["id"] as? String == id }
        var d = input
        d["id"] = id
        d["attachments"] = [Object]()
        d["createdAt"] = old?["createdAt"] ?? now
        d["updatedAt"] = now
        drafts.removeAll { $0["id"] as? String == id }
        drafts.insert(d, at: 0)
        return d
    }

    private func prefill(_ input: Object) -> Object {
        let mode = input["mode"] as? String ?? "reply"
        let id = input["messageId"] as? String
        guard let m = messages.values.joined().first(where: { $0["id"] as? String == id }) else { return ["to": [], "cc": [], "bcc": [], "subject": "", "html": "<p></p>"] }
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
            "html": "<p></p>",
            "replyMode": mode,
        ]
        draft[mode == "forward" ? "forwardOfMessageId" : "inReplyToMessageId"] = id
        return draft
    }
}
