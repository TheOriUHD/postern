import Foundation
import os

/// "Try the demo": a Hub that lives in memory and answers from a snapshot of made-up mail, so the
/// app can be tried (and reviewed) without a server. Nothing leaves the device or is kept.
public final class DemoHub: @unchecked Sendable {
    public static let address = URL(string: "https://demo.postern.invalid")!
    private static let current = OSAllocatedUnfairLock<DemoHub?>(initialState: nil)
    private typealias Object = [String: Any]

    private let lock = NSLock()
    private var bootstrap: Object
    private var settings: Object
    private var threads: [Object]
    private var messages: [String: [Object]]
    private let bodies: [String: Object]
    private let contacts: Any
    private var drafts: [Object] = []
    /// Files added to drafts in the demo: kept in memory only.
    private var uploads: [String: (meta: Object, data: Data)] = [:]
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
        settings = root["settings"] as? Object ?? [:]
        threads = list
        messages = root["messages"] as? [String: [Object]] ?? [:]
        bodies = root["bodies"] as? [String: Object] ?? [:]
        contacts = root["contacts"] ?? ["contacts": []]
        cursor = (boot["cursor"] as? NSNumber)?.int64Value ?? 1
    }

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
        let raw = Self.rawBody(request)
        let body = (try? JSONSerialization.jsonObject(with: raw) as? Object) ?? [:]

        switch (method, path.first ?? "", path.count) {
        case ("GET", "info", 1): return ok(bootstrap["hub"] ?? [:])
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
            for c in commands { run(c) }
            cursor += 1
            return ok(["results": commands.map { c -> Object in
                // Like the Hub after a one-click unsubscribe; nothing is sent from the demo.
                if c["type"] as? String == "thread.unsubscribe" { return ["id": c["id"] ?? "", "ok": true, "data": ["method": "oneclick"]] }
                return ["id": c["id"] ?? "", "ok": true]
            }, "cursor": cursor])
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
            cursor += 1
            return ok(all[i])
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
        case ("GET", "identities", 1): return ok(["identities": bootstrap["identities"] ?? []])
        case ("PATCH", "identities", 2):
            var list = bootstrap["identities"] as? [Object] ?? []
            guard let i = list.firstIndex(where: { $0["id"] as? String == path[1] }) else { return fail(404, "not_found", "This address is gone.") }
            list[i].merge(body) { _, new in new }
            bootstrap["identities"] = list
            cursor += 1
            return ok(list[i])
        default:
            return fail(409, "demo", "This isn’t part of the demo. Connect your own Hub to use it.")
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
        return threads.filter { t in
            guard contains(t, view: view, roles: roles) else { return false }
            if let boxes, boxes.isDisjoint(with: t["mailboxIds"] as? [String] ?? []) { return false }
            if view == "inbox", let split = query["split"], !split.isEmpty,
               let s = (bootstrap["splits"] as? [Object])?.first(where: { $0["id"] as? String == split }),
               let category = Self.category(of: s), t["category"] as? String != category { return false }
            if filters.contains("is:unread"), (t["unreadCount"] as? Int ?? 0) == 0 { return false }
            if filters.contains("is:starred"), t["flagged"] as? Bool != true { return false }
            if filters.contains("has:attachment"), t["hasAttachments"] as? Bool != true { return false }
            if filters.contains("is:vip"), t["isVip"] as? Bool != true { return false }
            let people = (t["participants"] as? [Object] ?? []).map { "\($0["name"] ?? "") \($0["email"] ?? "")" }.joined(separator: " ")
            let text = "\(t["subject"] ?? "") \(t["snippet"] ?? "") \(people)".lowercased()
            return words.allSatisfy { text.contains($0) }
        }
        .sorted { a, b in
            let pa = a["pinned"] as? Bool == true, pb = b["pinned"] as? Bool == true
            if view == "inbox", pa != pb { return pa }
            return (a["lastMessageAt"] as? String ?? "") > (b["lastMessageAt"] as? String ?? "")
        }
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

    private func run(_ command: Object) {
        let type = command["type"] as? String ?? ""
        var ids = Set(command["threadIds"] as? [String] ?? [])
        if let one = command["threadId"] as? String { ids.insert(one) }
        let roles = folderRoles
        func folders(_ t: Object, _ role: String) -> [String] {
            let boxes = Set(t["mailboxIds"] as? [String] ?? [])
            return (bootstrap["folders"] as? [Object] ?? []).filter { $0["role"] as? String == role && boxes.contains($0["mailboxId"] as? String ?? "") }.compactMap { $0["id"] as? String }
        }
        if type == "thread.delete" {
            threads.removeAll { ids.contains($0["id"] as? String ?? "") }
            return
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
            case "thread.flag": t["flagged"] = command["flagged"]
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
            threads[i] = t
        }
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
