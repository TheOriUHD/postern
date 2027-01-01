import Foundation

/// The demo's signature library, as the Hub keeps it: one list, addresses refer to it.
extension DemoHub {
    /// Moves the snapshot's per-address signatures into a library.
    func setUpSignatures() {
        if var hub = bootstrap["hub"] as? Object {
            var caps = hub["capabilities"] as? [String] ?? []
            if !caps.contains("signatureLibrary") { caps.append("signatureLibrary") }
            hub["capabilities"] = caps
            bootstrap["hub"] = hub
        }
        var library: [Object] = []
        var identities = bootstrap["identities"] as? [Object] ?? []
        for i in identities.indices {
            guard let html = identities[i]["signatureHtml"] as? String, !html.isEmpty else { continue }
            let id = "sig_demo\(i)"
            let email = identities[i]["email"] as? String ?? ""
            let name = email.hasPrefix("hello@") ? "Household" : email.hasSuffix("gmail.com") ? "Personal" : "Work"
            library.append(["id": id, "name": name, "html": html, "sortOrder": library.count, "updatedAt": ""])
            identities[i]["signatureNewId"] = id
            identities[i]["signatureReplyId"] = id
        }
        bootstrap["identities"] = identities
        bootstrap["signatures"] = library
        for i in identities.indices { refreshIdentity(at: i) }
    }

    /// An address's copy of what it is assigned, as the Hub sends it.
    private func refreshIdentity(at i: Int) {
        var all = bootstrap["identities"] as? [Object] ?? []
        let library = bootstrap["signatures"] as? [Object] ?? []
        var identity = all[i]
        var held: [Object] = []
        for (ref, html) in [("signatureNewId", "signatureHtml"), ("signatureReplyId", "signatureReplyHtml")] {
            let id = identity[ref] as? String ?? ""
            let entry = library.first { $0["id"] as? String == id }
            if entry == nil { identity[ref] = "" }
            identity[html] = entry?["html"] as? String ?? ""
            if let entry, !held.contains(where: { $0["id"] as? String == id }) {
                held.append(["id": id, "name": entry["name"] ?? "", "html": entry["html"] ?? ""])
            }
        }
        identity["signatures"] = held
        all[i] = identity
        bootstrap["identities"] = all
    }

    private func refreshIdentities() {
        for i in (bootstrap["identities"] as? [Object] ?? []).indices { refreshIdentity(at: i) }
        cursor += 1
    }

    /// PATCH /identities/{id}: which entry is for what.
    func assignDemoSignature(at i: Int, _ body: Object) {
        var all = bootstrap["identities"] as? [Object] ?? []
        for key in ["signatureNewId", "signatureReplyId", "signaturePlacement"] { if let v = body[key] { all[i][key] = v } }
        bootstrap["identities"] = all
        refreshIdentity(at: i)
    }

    /// /api/v1/signatures; nil when the request is for something else.
    func answerSignatures(method: String, path: [String], body: Object) -> (Int, Data)? {
        guard path.first == "signatures" else { return nil }
        var library = bootstrap["signatures"] as? [Object] ?? []
        func json(_ value: Any) -> (Int, Data) { (200, (try? JSONSerialization.data(withJSONObject: value)) ?? Data()) }
        switch (method, path.count) {
        case ("GET", 1): return json(["signatures": library])
        case ("POST", 1):
            let id = body["id"] as? String ?? "sig_demo\(cursor)"
            if let prev = library.first(where: { $0["id"] as? String == id }) { return json(prev) }
            let entry: Object = ["id": id, "name": body["name"] ?? "Signature", "html": body["html"] ?? "",
                                 "sortOrder": body["sortOrder"] ?? library.count, "updatedAt": ""]
            library.append(entry)
            bootstrap["signatures"] = library
            cursor += 1
            return json(entry)
        case ("PATCH", 2):
            guard let i = library.firstIndex(where: { $0["id"] as? String == path[1] }) else { return (404, Data()) }
            for key in ["name", "html", "sortOrder"] { if let v = body[key] { library[i][key] = v } }
            bootstrap["signatures"] = library
            refreshIdentities()
            return json(library[i])
        case ("DELETE", 2):
            library.removeAll { $0["id"] as? String == path[1] }
            bootstrap["signatures"] = library
            refreshIdentities()
            return (204, Data())
        default:
            return (404, Data())
        }
    }
}
