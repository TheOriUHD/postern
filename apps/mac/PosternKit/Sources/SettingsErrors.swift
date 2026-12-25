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
                if status >= 500 || code == "internal" { return String(localized: "Something went wrong on your Hub. Try again in a moment.") }
                return readable(message) ?? fallback
            }
        }
        if e is CancellationError { return String(localized: "That was canceled.") }
        return readable(e.localizedDescription) ?? fallback
    }

    nonisolated(unsafe) private static let technical = /failed to fetch|load failed|networkerror|request failed|^http \d|^\w*error\b|^typeerror|unexpected token|is not a function|undefined|null\b|[{}<>]|\b[45]\d\d\b|^\w+_\w+$|i\/o timeout|econn|dial tcp|^imap:|^smtp:/.ignoresCase()

    /// The message itself unless it is empty or plainly technical (of any length).
    static func plain(_ message: String) -> String? {
        let m = message.trimmingCharacters(in: .whitespacesAndNewlines)
        return m.isEmpty || m.contains(technical) ? nil : m
    }

    /// A message fit to show as is: a sentence, not a stack trace or status code. Otherwise nil.
    public static func readable(_ message: String?) -> String? {
        let m = (message ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        if m.isEmpty || m.count > 220 || m.contains(technical) { return nil }
        let s = m.prefix(1).uppercased() + m.dropFirst()
        return s.last.map { ".!?…".contains($0) } == true ? s : s + "."
    }
}
