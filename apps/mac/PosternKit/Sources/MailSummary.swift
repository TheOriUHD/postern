import Foundation
#if canImport(FoundationModels)
import FoundationModels
#endif

/// A short summary of a conversation, written on this device by Apple's on-device model
/// (Apple Intelligence). Nothing leaves the device; where the model isn't available the
/// button isn't offered.
public enum MailSummary {
    /// One message as the model reads it.
    public struct Part: Sendable {
        public var from: String
        public var date: Date
        public var text: String

        public init(from: String, date: Date, text: String) {
            self.from = from
            self.date = date
            self.text = text
        }
    }

    /// Whether this device can summarize now.
    public static var isAvailable: Bool {
        #if canImport(FoundationModels)
        if #available(iOS 26.0, macOS 26.0, *) {
            if case .available = SystemLanguageModel.default.availability { return true }
        }
        #endif
        return false
    }

    /// The model's context is small: long mail is cut, newest messages kept.
    public static let maxCharacters = 9_000

    /// The text the model gets: oldest first, each message trimmed, quotes left out.
    public static func prompt(subject: String, parts: [Part]) -> String {
        var blocks: [String] = []
        var budget = maxCharacters
        for p in parts.reversed() {
            let text = withoutQuotes(p.text).trimmingCharacters(in: .whitespacesAndNewlines)
            guard !text.isEmpty, budget > 200 else { continue }
            let cut = String(text.prefix(min(budget, 3_000)))
            budget -= cut.count
            blocks.insert("From: \(p.from)\nDate: \(p.date.formatted(date: .abbreviated, time: .shortened))\n\n\(cut)", at: 0)
        }
        return "Subject: \(subject)\n\n" + blocks.joined(separator: "\n\n---\n\n")
    }

    /// Lines quoted from earlier mail ("> …", and everything after "On … wrote:").
    static func withoutQuotes(_ text: String) -> String {
        var out: [Substring] = []
        for line in text.split(separator: "\n", omittingEmptySubsequences: false) {
            let t = line.trimmingCharacters(in: .whitespaces)
            if t.hasPrefix(">") { continue }
            if (t.hasPrefix("On ") || t.hasPrefix("Am ")) && (t.hasSuffix("wrote:") || t.hasSuffix("schrieb:")) { break }
            if t.hasPrefix("-----Original Message-----") || t.hasPrefix("---------- Forwarded message") { break }
            out.append(line)
        }
        return out.joined(separator: "\n")
    }

    public enum Failure: LocalizedError {
        case unavailable
        public var errorDescription: String? { String(localized: "Summaries need Apple Intelligence on this device.") }
    }

    /// Summarizes in the app's language, streaming the text as it grows.
    public static func summarize(subject: String, parts: [Part], onPartial: @escaping @MainActor (String) -> Void) async throws -> String {
        #if canImport(FoundationModels)
        if #available(iOS 26.0, macOS 26.0, *) {
            guard case .available = SystemLanguageModel.default.availability else { throw Failure.unavailable }
            let german = (Locale.preferredLanguages.first ?? "en").hasPrefix("de")
            let instructions = """
            You summarize email conversations for the person who received them. Write \(german ? "in German" : "in English"). \
            Use at most three short bullet points starting with "• ", then, if the person is asked to do something, \
            one line starting with "\(german ? "Zu tun:" : "To do:")". Mention who wants what and any dates. \
            Never invent facts that aren't in the mail. Ignore signatures, disclaimers and quoted older messages.
            """
            let session = LanguageModelSession(instructions: instructions)
            var last = ""
            for try await snapshot in session.streamResponse(to: prompt(subject: subject, parts: parts)) {
                last = snapshot.content
                let text = last
                await onPartial(text)
            }
            return last.trimmingCharacters(in: .whitespacesAndNewlines)
        }
        #endif
        throw Failure.unavailable
    }
}
