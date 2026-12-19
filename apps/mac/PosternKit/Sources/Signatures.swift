import Foundation

/// One named signature of an address (protocol Signature).
public struct Signature: Codable, Sendable, Hashable, Identifiable {
    public var id: String
    public var name: String
    public var html: String

    public init(id: String = Signature.newID(), name: String, html: String) {
        self.id = id
        self.name = name
        self.html = html
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.string(.id)
        name = try c.string(.name)
        html = try c.string(.html)
    }

    enum CodingKeys: String, CodingKey { case id, name, html }

    /// A fresh id the Hub accepts ([a-z0-9_]{1,40}).
    public static func newID() -> String {
        "sig_" + UUID().uuidString.lowercased().replacingOccurrences(of: "-", with: "").prefix(12)
    }

    /// The signature's text without tags, for lists and menus.
    public var preview: String {
        SignatureHTML.plainText(html)
    }
}

/// Where a signature goes in replies and forwards.
public enum SignaturePlacement: String, Codable, Sendable, Hashable, CaseIterable {
    case above, below
}

/// What kind of picture goes into a signature (POST /uploads field "signature").
public enum SignaturePictureKind: String, Sendable, Hashable {
    /// A logo or photo: kept as it is, scaled down.
    case picture
    /// A handwritten signature: the Hub removes the paper, trims it and adds a light edge.
    case handwriting
}

/// The signature fields an identity carries (shared by Identity and SettingsIdentity).
public struct SignatureSet: Sendable, Hashable {
    public var signatures: [Signature]
    public var newId: String
    public var replyId: String
    public var placement: SignaturePlacement

    public init(signatures: [Signature], newId: String, replyId: String, placement: SignaturePlacement) {
        self.signatures = signatures
        self.newId = newId
        self.replyId = replyId
        self.placement = placement
    }

    /// From an identity's JSON; an older Hub without `signatures` has one signature for both.
    init(decoding signatures: [Signature]?, newId: String, replyId: String, placement: String, legacyHTML: String) {
        if let signatures {
            self.signatures = signatures
            self.newId = signatures.contains { $0.id == newId } ? newId : ""
            self.replyId = signatures.contains { $0.id == replyId } ? replyId : ""
        } else if !legacyHTML.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            self.signatures = [Signature(id: "sig_main", name: String(localized: "Signature"), html: legacyHTML)]
            self.newId = "sig_main"
            self.replyId = "sig_main"
        } else {
            self.signatures = []
            self.newId = ""
            self.replyId = ""
        }
        self.placement = SignaturePlacement(rawValue: placement) ?? .above
    }

    public func signature(_ id: String) -> Signature? {
        id.isEmpty ? nil : signatures.first { $0.id == id }
    }

    /// The signature HTML for new mail (nil) or a reply or forward; "" for none.
    public func html(for replyMode: ReplyMode?) -> String {
        signature(replyMode == nil ? newId : replyId)?.html ?? ""
    }
}

extension Identity {
    /// The signature for new mail (replyMode nil) or for a reply or forward ("" for none).
    public func signatureHTML(for replyMode: ReplyMode?) -> String {
        signatureSet.html(for: replyMode)
    }
}

/// Helpers for signature HTML: pictures stored on the Hub, plain text, the img tag.
public enum SignatureHTML {
    /// The path a signature refers to a picture by (the Hub sends it as a cid: part).
    public static func picturePath(_ uploadId: ID) -> String { "/api/v1/uploads/\(uploadId)" }

    /// The custom URL scheme editors and previews load signature pictures through (authenticated
    /// by the app, see SignaturePictureLoader).
    public static let editorScheme = "postern-pic"

    /// An `<img>` for a signature picture, in its own paragraph.
    public static func pictureTag(_ upload: Upload, alt: String) -> String {
        var tag = #"<img src="\#(picturePath(upload.id))""#
        if let w = upload.width, w > 0 { tag += #" width="\#(w)""# }
        if let h = upload.height, h > 0 { tag += #" height="\#(h)""# }
        tag += #" alt="\#(escapeAttr(alt))">"#
        return "<p>\(tag)</p>"
    }

    /// The alt text for a picture: "Handwritten signature" or the file name without extension.
    public static func altText(kind: SignaturePictureKind, filename: String) -> String {
        switch kind {
        case .handwriting: return String(localized: "Handwritten signature")
        case .picture:
            let stem = (filename as NSString).deletingPathExtension.trimmingCharacters(in: .whitespaces)
            return stem.isEmpty ? String(localized: "Picture") : stem
        }
    }

    /// Ids of the Hub pictures the HTML refers to, each once, in order.
    public static func pictureIDs(in html: String) -> [ID] {
        var out: [ID] = []
        for m in html.matches(of: /\/api\/v1\/uploads\/(upl_[0-9a-z]+)/) where !out.contains(String(m.1)) {
            out.append(String(m.1))
        }
        return out
    }

    /// Hub picture URLs → the editor scheme (`postern-pic:///upl_…`), so a web view can show them.
    public static func toEditor(_ html: String) -> String {
        html.replacing(/(\ssrc\s*=\s*["'])\/api\/v1\/uploads\/(upl_[0-9a-z]+)(["'])/) { m in
            "\(m.output.1)\(editorScheme):///\(m.output.2)\(m.output.3)"
        }
    }

    /// The editor scheme back to Hub picture URLs.
    public static func fromEditor(_ html: String) -> String {
        html.replacing(/(\ssrc\s*=\s*["'])postern-pic:\/\/\/(upl_[0-9a-z]+)(["'])/) { m in
            "\(m.output.1)/api/v1/uploads/\(m.output.2)\(m.output.3)"
        }
    }

    /// The upload id of an editor-scheme URL.
    public static func uploadID(fromEditorURL url: URL) -> ID? {
        guard url.scheme == editorScheme else { return nil }
        let id = url.path.trimmingCharacters(in: CharacterSet(charactersIn: "/"))
        return id.wholeMatch(of: /upl_[0-9a-z]+/) != nil ? id : nil
    }

    /// Text without tags; a picture counts as its alt text in brackets.
    public static func plainText(_ html: String) -> String {
        var s = html.replacing(/(?i)<img\b[^>]*>/) { m in
            let tag = String(m.output)
            if let alt = tag.firstMatch(of: /(?i)\salt\s*=\s*"([^"]*)"/)?.1, !alt.isEmpty { return " [\(alt)] " }
            return " "
        }
        s = s.replacingOccurrences(of: #"(?i)<br\s*/?>|</p>|</div>|</li>"#, with: "\n", options: .regularExpression)
        s = s.replacingOccurrences(of: "<[^>]*>", with: "", options: .regularExpression)
        for (k, v) in [("&nbsp;", " "), ("&lt;", "<"), ("&gt;", ">"), ("&quot;", "\""), ("&#39;", "'"), ("&amp;", "&")] {
            s = s.replacingOccurrences(of: k, with: v)
        }
        return s.split(separator: "\n").map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty }.joined(separator: "\n")
    }

    /// True when the signature has neither text nor pictures.
    public static func isEmpty(_ html: String) -> Bool {
        plainText(html).isEmpty && !html.contains(/(?i)<img\b/)
    }

    static func escapeAttr(_ s: String) -> String {
        s.replacingOccurrences(of: "&", with: "&amp;").replacingOccurrences(of: "\"", with: "&quot;")
            .replacingOccurrences(of: "<", with: "&lt;").replacingOccurrences(of: ">", with: "&gt;")
    }
}
