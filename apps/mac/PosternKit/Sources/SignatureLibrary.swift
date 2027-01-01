import Foundation

/// One entry of a person's signature library (protocol LibrarySignature, capability
/// "signatureLibrary"). Addresses refer to it, so editing it changes it everywhere it is used.
public struct LibrarySignature: Codable, Sendable, Hashable, Identifiable {
    public var id: String
    public var name: String
    public var html: String
    public var sortOrder: Int
    public var updatedAt: String

    public init(id: String = Signature.newID(), name: String, html: String, sortOrder: Int = 0, updatedAt: String = "") {
        self.id = id
        self.name = name
        self.html = html
        self.sortOrder = sortOrder
        self.updatedAt = updatedAt
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(String.self, forKey: .id)
        name = try c.string(.name)
        html = try c.string(.html)
        sortOrder = try c.int(.sortOrder)
        updatedAt = try c.string(.updatedAt)
    }

    enum CodingKeys: String, CodingKey { case id, name, html, sortOrder, updatedAt }
}

/// What an address is assigned a signature for.
public enum SignatureUse: String, Sendable, Hashable, CaseIterable {
    case new, reply
}

/// What one address uses a signature for ("Used by" in the editor).
public struct SignatureUses: Sendable, Hashable {
    public var new: Bool
    public var reply: Bool

    public init(new: Bool = false, reply: Bool = false) {
        self.new = new
        self.reply = reply
    }

    public var any: Bool { new || reply }
}

/// An address as the library sees it: which entry it uses for what.
public struct SignatureAddress: Sendable, Hashable, Identifiable {
    public var id: ID
    public var email: String
    public var newId: String
    public var replyId: String

    public init(id: ID, email: String, set: SignatureSet) {
        self.id = id
        self.email = email
        newId = set.newId
        replyId = set.replyId
    }

    public init(_ identity: Identity) { self.init(id: identity.id, email: identity.email, set: identity.signatureSet) }
    public init(_ identity: SettingsIdentity) { self.init(id: identity.id, email: identity.email, set: identity.signatureSet) }

    public func uses(_ signature: String) -> SignatureUses {
        SignatureUses(new: newId == signature, reply: replyId == signature)
    }

    public func assigned(_ use: SignatureUse) -> String { use == .new ? newId : replyId }
}

public enum SignatureLibraryRules {
    /// The addresses that use a signature.
    public static func users(of id: String, in addresses: [SignatureAddress]) -> [SignatureAddress] {
        addresses.filter { $0.uses(id).any }
    }

    /// "a@x.com · b@y.com (replies and forwards)", or that no address uses it.
    public static func usedByText(_ id: String, in addresses: [SignatureAddress]) -> String {
        let list = users(of: id, in: addresses).map { a in
            let u = a.uses(id)
            if u.new && u.reply { return a.email }
            return u.new ? String(localized: "\(a.email) (new mail)") : String(localized: "\(a.email) (replies and forwards)")
        }
        return list.isEmpty ? String(localized: "Not used by any address") : list.joined(separator: " · ")
    }

    /// What deleting it does, in words.
    public static func deleteMessage(_ id: String, in addresses: [SignatureAddress]) -> String {
        let users = users(of: id, in: addresses).map(\.email)
        switch users.count {
        case 0: return String(localized: "No address uses it.")
        case 1: return String(localized: "\(users[0]) uses it and will have no signature there.")
        default: return String(localized: "These addresses use it and will have no signature there: \(users.joined(separator: ", "))")
        }
    }

    /// A name no other signature has yet: "Signature", "Signature 2", …
    public static func freeName(_ wanted: String, in library: [LibrarySignature]) -> String {
        let taken = Set(library.map { $0.name.lowercased() })
        guard taken.contains(wanted.lowercased()) else { return wanted }
        var n = 2
        while taken.contains("\(wanted) \(n)".lowercased()) { n += 1 }
        return "\(wanted) \(n)"
    }

    /// A sender's choices in the composer: the whole library, the assigned one first.
    public static func choices(_ library: [LibrarySignature], for identity: Identity?, reply: Bool) -> [LibrarySignature] {
        let first = identity.map { SignatureAddress($0).assigned(reply ? .reply : .new) } ?? ""
        return library.filter { $0.id == first } + library.filter { $0.id != first }
    }
}

/// The plain starting points for a new signature: ordinary text to change.
public enum SignatureStart: String, Sendable, Hashable, CaseIterable, Identifiable {
    case closing, company, handwritten, empty

    public var id: String { rawValue }

    public var label: String {
        switch self {
        case .closing: String(localized: "Name and Closing Line")
        case .company: String(localized: "Company")
        case .handwritten: String(localized: "Handwritten")
        case .empty: String(localized: "Empty")
        }
    }

    /// The new signature's name.
    public var name: String {
        switch self {
        case .company: String(localized: "Company")
        case .handwritten: String(localized: "Handwritten")
        default: String(localized: "Signature")
        }
    }

    public func html(userName: String) -> String {
        let name = userName.trimmingCharacters(in: .whitespaces)
        let me = SignatureHTML.escapeAttr(name.isEmpty ? String(localized: "Your name") : name)
        func e(_ s: String) -> String { SignatureHTML.escapeAttr(s) }
        return switch self {
        case .closing: "<p>\(e(String(localized: "Kind regards")))<br>\(me)</p>"
        case .company:
            "<p><strong>\(me)</strong><br>\(e(String(localized: "Your role")))</p><p>\(e(String(localized: "Company name")))<br>"
                + "\(e(String(localized: "Phone number")))<br>\(e(String(localized: "www.example.com")))</p>"
                + "<p>\(e(String(localized: "Legal notice: registered office, register number, managing directors")))</p>"
        case .handwritten: "<p>\(me)</p>"
        case .empty: ""
        }
    }
}

extension APIClient {
    public func signatureLibrary() async throws -> [LibrarySignature] {
        try await list("/api/v1/signatures")
    }

    /// Creates an entry under `id` (a repeated create returns the existing one).
    public func createSignature(id: String = SettingsID.new("sig"), name: String, html: String, sortOrder: Int? = nil) async throws -> LibrarySignature {
        var body: [String: JSONValue] = ["id": .string(id), "name": .string(name), "html": .string(html)]
        if let sortOrder { body["sortOrder"] = .number(Double(sortOrder)) }
        return try await send("POST", "/api/v1/signatures", json: body)
    }

    public func updateSignature(_ id: String, name: String? = nil, html: String? = nil) async throws -> LibrarySignature {
        var body: [String: JSONValue] = [:]
        if let name { body["name"] = .string(name) }
        if let html { body["html"] = .string(html) }
        return try await send("PATCH", "/api/v1/signatures/\(Self.escape(id))", json: body)
    }

    public func deleteSignature(_ id: String) async throws {
        try await sendNoContent("DELETE", "/api/v1/signatures/\(Self.escape(id))")
    }

    /// Changes which entry an address uses ("" = none) and where it goes in replies.
    @discardableResult
    public func assignSignature(_ identity: ID, new: String? = nil, reply: String? = nil, placement: SignaturePlacement? = nil) async throws -> SettingsIdentity {
        var body: [String: JSONValue] = [:]
        if let new { body["signatureNewId"] = .string(new) }
        if let reply { body["signatureReplyId"] = .string(reply) }
        if let placement { body["signaturePlacement"] = .string(placement.rawValue) }
        return try await send("PATCH", "/api/v1/identities/\(Self.escape(identity))", json: body)
    }

    /// Saves the editor: the entry (`existing` nil: a new one), then "Used by" for every address
    /// where it differs from how things are.
    @discardableResult
    public func saveSignature(_ existing: String?, newID: String, name: String, html: String,
                              uses: [ID: SignatureUses], addresses: [SignatureAddress]) async throws -> LibrarySignature {
        let saved: LibrarySignature
        if let existing {
            saved = try await updateSignature(existing, name: name, html: html)
        } else {
            saved = try await createSignature(id: newID, name: name, html: html)
        }
        for a in addresses {
            guard let want = uses[a.id] else { continue }
            let has = a.uses(saved.id)
            guard want != has else { continue }
            try await assignSignature(a.id, new: want.new == has.new ? nil : (want.new ? saved.id : ""),
                                      reply: want.reply == has.reply ? nil : (want.reply ? saved.id : ""))
        }
        return saved
    }

    /// Undo of a delete: the same entry, and the addresses that used it use it again.
    public func restoreSignature(_ signature: LibrarySignature, users: [SignatureAddress]) async throws {
        _ = try await createSignature(id: signature.id, name: signature.name, html: signature.html, sortOrder: signature.sortOrder)
        for a in users {
            let was = a.uses(signature.id)
            try await assignSignature(a.id, new: was.new ? signature.id : nil, reply: was.reply ? signature.id : nil)
        }
    }
}
