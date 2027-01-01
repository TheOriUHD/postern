import Foundation

/// Turns an error into words for a person: what happened and what to do next (the web's
/// lib/errors.ts errorText). Transport internals and status codes never reach the screen.
public enum SettingsErrorText {
    /// 503 provider_error from the engine: "Your Hub is unreachable" (packages/core engine.ts).
    public static func isHubUnreachable(_ e: Error) -> Bool {
        guard case .server(let status, let code, _)? = e as? APIError else { return false }
        return status == 503 && code == "provider_error"
    }

    public static func code(_ e: Error) -> String? {
        if case .server(_, let code, _)? = e as? APIError { return code }
        return nil
    }

    public static func describe(_ e: Error, fallback: String = String(localized: "Something went wrong. Try again.")) -> String {
        if isHubUnreachable(e) { return String(localized: "Your Hub can't be reached right now. Try again once it's back.") }
        if let api = e as? APIError {
            switch api {
            case .transport: return String(localized: "Can't connect right now. Check your connection and try again.")
            case .gateway: return String(localized: "The access check in front of your Hub turned this request away. Sign in again.")
            case .decoding: return fallback
            case let .server(status, code, message):
                switch code {
                case "unauthorized": return String(localized: "You've been signed out. Sign in again to continue.")
                case "rate_limited": return String(localized: "Too many tries. Wait a minute, then try again.")
                case "too_large": return String(localized: "That's too large to send. Try something smaller.")
                case "csrf", "gone": return String(localized: "This is out of date. Close Settings and try again.")
                default: break
                }
                if status == 429 { return String(localized: "Too many tries. Wait a minute, then try again.") }
                if code != "internal", let words = readable(message) { return words }
                if code.hasPrefix("http_"), status >= 500 { return String(localized: "Your Hub isn't answering. Try again in a moment.") }
                if status >= 500 || code == "internal" { return String(localized: "Something went wrong on your Hub. Try again in a moment.") }
                return fallback
            }
        }
        if e is CancellationError { return String(localized: "That was canceled.") }
        return readable(e.localizedDescription) ?? fallback
    }

    /// The exact marks of text written by a transport, a protocol or a script, never by us. The
    /// same list as in packages/core api.ts and SettingsText.cs, tested with
    /// packages/protocol/testdata/error-text-cases.json.
    private static let marks = [
        "imap:", "smtp:", "smtp error ", "dial tcp", "dial udp", "read tcp ", "write tcp ", "x509:", "tls:",
        "i/o timeout", "no such host", "context deadline exceeded", "connection reset by peer", "econnrefused", "econnreset",
        "sql:", "json:", "get \"http", "post \"http", "failed to fetch", "load failed", "networkerror", "network request failed",
        "request failed (", "unexpected token", "is not a function", "cannot read properties", "[object ",
    ]
    private static let starts = ["http ", "typeerror", "referenceerror", "syntaxerror", "rangeerror", "error:", "{", "<"]

    /// Whether `message` is plainly not a sentence for a person.
    static func isTechnical(_ message: String) -> Bool {
        let m = message.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        if starts.contains(where: m.hasPrefix) || marks.contains(where: m.contains) { return true }
        return m.contains("_") && !m.contains(" ") // a bare code: "invalid_request"
    }

    /// Codes whose message every Hub, old ones too, wrote by hand.
    private static let handWritten: Set<String> = [
        "invalid_request", "unauthorized", "forbidden", "not_found", "conflict", "gone", "too_large", "rate_limited",
        "totp_required", "setup_required", "auth_failed", "not_configured", "reauth_required", "plan_limit", "read_only", "locked",
    ]

    /// The words of an error answer that may be shown, or nil when the app has to use its own:
    /// `userText` is the Hub saying its sentence is meant for the person.
    public static func shown(code: String, message: String, userText: Bool) -> String? {
        let m = message.trimmingCharacters(in: .whitespacesAndNewlines)
        // A route this Hub doesn't have: it is older than the app.
        if code == "not_found", ["Endpoint not found", "Adresse nicht gefunden"].contains(m.trimmingCharacters(in: ["."])) {
            return String(localized: "Your Hub can't do this yet. Update it to the latest version.")
        }
        if userText { return m.isEmpty ? nil : m }
        return handWritten.contains(code) ? plain(m) : nil
    }

    /// The message itself unless it is empty or plainly technical.
    static func plain(_ message: String) -> String? {
        let m = message.trimmingCharacters(in: .whitespacesAndNewlines)
        return m.isEmpty || isTechnical(m) ? nil : m
    }

    /// A message fit to show as is: a sentence, not a stack trace or status code. Otherwise nil.
    public static func readable(_ message: String?) -> String? {
        let m = (message ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        if m.isEmpty || isTechnical(m) { return nil }
        let s = m.prefix(1).uppercased() + m.dropFirst()
        return s.last.map { ".!?…".contains($0) } == true ? s : s + "."
    }
}
