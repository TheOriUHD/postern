import Foundation

/// What the compact signature badge next to the sender shows, and the rows of its details
/// popover. Platform views pick the colour from `tone` (green, red, orange, grey).
public struct SignatureBadge: Sendable, Hashable {
    public enum Tone: String, Sendable, Hashable { case good, bad, warning, neutral }

    public struct Row: Sendable, Hashable, Identifiable {
        public var label: String
        public var value: String
        /// Monospaced (fingerprints).
        public var monospaced: Bool
        public var id: String { label }
    }

    public var signature: MessageSignature
    public var title: String
    /// SF Symbol name.
    public var systemImage: String
    public var tone: Tone
    /// One sentence for the popover: what the status means.
    public var explanation: String

    public init(_ s: MessageSignature) {
        signature = s
        switch s.status {
        case .valid:
            title = String(localized: "Signed")
            systemImage = "checkmark.seal.fill"
            tone = .good
            explanation = String(localized: "The signature matches the message, and the signer’s key is trusted.")
        case .invalid:
            title = String(localized: "Signature invalid")
            systemImage = "xmark.seal.fill"
            tone = .bad
            explanation = String(localized: "The message was changed after it was signed, or the signature is damaged.")
        case .untrusted:
            title = String(localized: "Signature not trusted")
            systemImage = "exclamationmark.triangle.fill"
            tone = .warning
            explanation = String(localized: "The signature matches, but the certificate isn’t trusted, has expired, or belongs to another address.")
        case .unknownKey:
            title = String(localized: "Signed, key unknown")
            systemImage = "questionmark.diamond"
            tone = .neutral
            explanation = String(localized: "The message is signed, but the Hub has no public key for the signer to check it with.")
        }
    }

    /// "PGP" or "S/MIME".
    public var kindName: String { signature.kind == .pgp ? "PGP" : "S/MIME" }

    /// Kind, signer, key and detail, for the popover.
    public var rows: [Row] {
        var out = [Row(label: String(localized: "Type"), value: kindName, monospaced: false)]
        if let signer = signature.signer ?? signature.email { out.append(Row(label: String(localized: "Signed by"), value: signer, monospaced: false)) }
        if let key = signature.keyId {
            out.append(Row(label: signature.kind == .pgp ? String(localized: "Fingerprint") : String(localized: "Certificate"), value: Self.grouped(key), monospaced: true))
        }
        if let detail = signature.detail { out.append(Row(label: String(localized: "Details"), value: detail, monospaced: false)) }
        return out
    }

    /// "ABCD1234EF…" in groups of four for reading aloud or comparing.
    public static func grouped(_ hex: String) -> String {
        let clean = hex.replacingOccurrences(of: ":", with: "").replacingOccurrences(of: " ", with: "")
        guard clean.count > 8, clean.allSatisfy(\.isHexDigit) else { return hex }
        var out = ""
        for (i, c) in clean.uppercased().enumerated() {
            if i > 0, i % 4 == 0 { out.append(" ") }
            out.append(c)
        }
        return out
    }
}
