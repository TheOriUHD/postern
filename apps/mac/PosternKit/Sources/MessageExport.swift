import Foundation
import NaturalLanguage

/// Saving, printing and translating a message: file names, the printable document with the
/// message's headers, language detection for the translation banner, and the text zoom steps.
/// The platform part (NSPrintOperation / UIPrintInteractionController, WKWebView.createPDF,
/// the Translation framework) stays in each app.
public enum MessageExport {
    /// A file name for a message ("Quarterly report.eml"), safe on every file system.
    public static func fileName(subject: String, ext: String) -> String {
        var base = subject.trimmingCharacters(in: .whitespacesAndNewlines)
        base = base.replacing(/[\/\\:*?"<>|\u{0}-\u{1F}\u{7F}]+/, with: "-")
        base = base.replacing(/^[.\-\s]+/, with: "")
        if base.isEmpty { base = String(localized: "Message") }
        if base.count > 120 { base = String(base.prefix(120)).trimmingCharacters(in: .whitespaces) }
        return "\(base).\(ext)"
    }

    /// One message in a printed document.
    public struct PrintPart: Sendable {
        public var subject: String
        public var from: Address
        public var to: [Address]
        public var cc: [Address]
        public var date: Date?
        /// The body as `EmailDocument.content(for:)` gives it.
        public var html: String
        /// The names of its files, listed on paper.
        public var attachments: [String]

        public init(subject: String, from: Address, to: [Address], cc: [Address], date: Date?, html: String, attachments: [String] = []) {
            self.subject = subject
            self.from = from
            self.to = to
            self.cc = cc
            self.date = date
            self.html = html
            self.attachments = attachments
        }

        public init(message: Message, body: MessageBody, plainText: Bool = false) {
            self.init(subject: message.subject, from: message.from, to: message.to, cc: message.cc, date: message.date,
                      html: EmailDocument.content(for: body, plainText: plainText).html,
                      attachments: message.visibleAttachments.map(\.filename))
        }
    }

    /// A light, printable page: each message with its headers (From, To, Cc, Date, Subject)
    /// over its full body, quoted history open. Load it in a WKWebView with the same
    /// restrictions as the reading view, then print it or make a PDF of it.
    public static func printDocument(_ parts: [PrintPart], imageOrigin: String?, locale: Locale = .current) -> String {
        let date = Date.FormatStyle(date: .complete, time: .shortened, locale: locale)
        func esc(_ s: String) -> String {
            s.replacingOccurrences(of: "&", with: "&amp;").replacingOccurrences(of: "<", with: "&lt;").replacingOccurrences(of: ">", with: "&gt;")
        }
        func people(_ a: [Address]) -> String {
            a.map { addr in addr.name.map { "\($0) <\(addr.email)>" } ?? addr.email }.map(esc).joined(separator: ", ")
        }
        var body = ""
        for (i, p) in parts.enumerated() {
            var rows: [(String, String)] = [(String(localized: "From:"), people([p.from]))]
            if !p.to.isEmpty { rows.append((String(localized: "To:"), people(p.to))) }
            if !p.cc.isEmpty { rows.append((String(localized: "Cc:"), people(p.cc))) }
            if let d = p.date { rows.append((String(localized: "Date:"), esc(d.formatted(date)))) }
            rows.append((String(localized: "Subject:"), esc(p.subject)))
            if !p.attachments.isEmpty { rows.append((String(localized: "Attachments:"), p.attachments.map(esc).joined(separator: ", "))) }
            let head = rows.map { "<tr><th>\(esc($0.0))</th><td>\($0.1)</td></tr>" }.joined()
            let content = imageOrigin.map { EmailDocument.absolutizeAPIURLs(p.html, origin: $0) } ?? p.html
            body += "<section class=\"mc-print\(i > 0 ? " mc-print-next" : "")\"><table class=\"mc-print-head\">\(head)</table><div class=\"mc-print-body\">\(EmailDocument.tidyBlockedImages(content))</div></section>"
        }
        let style = """
        .mc-print-head{border-collapse:collapse;margin:0 0 12px;font:12px/1.45 -apple-system,system-ui,sans-serif;color:#333;}
        .mc-print-head th{text-align:right;vertical-align:top;padding:0 8px 2px 0;font-weight:600;white-space:nowrap;color:#666;}
        .mc-print-head td{padding:0 0 2px;}
        .mc-print-body{border-top:1px solid #ccc;padding-top:12px;}
        .mc-print-next{break-before:page;page-break-before:always;}
        @page{margin:16mm;}
        body{padding:0!important;}
        """
        return EmailDocument.build(.init(html: "<style>\(style)</style>" + body, appearance: .sheet, dark: false,
                                         textColor: "#111111", backgroundColor: "#FFFFFF", linkColor: "#1a5fd6",
                                         imageOrigin: imageOrigin, foldQuotes: false))
    }

    // MARK: Translation

    /// The language a message is written in, when the recogniser is reasonably sure (nil for
    /// short or mixed text).
    public static func detectLanguage(of text: String, minimumConfidence: Double = 0.6) -> Locale.Language? {
        let sample = String(text.prefix(4000))
        guard sample.filter(\.isLetter).count >= 20 else { return nil }
        let r = NLLanguageRecognizer()
        r.processString(sample)
        guard let (lang, p) = r.languageHypotheses(withMaximum: 1).first, p >= minimumConfidence, lang != .undetermined else { return nil }
        return Locale.Language(identifier: lang.rawValue)
    }

    /// The language the app's text is in (the UI language), e.g. "de" or "en".
    public static var uiLanguage: Locale.Language {
        Locale.Language(identifier: Bundle.main.preferredLocalizations.first ?? Locale.current.language.languageCode?.identifier ?? "en")
    }

    /// Offer "Translate to {UI language}" when the text is clearly in another language.
    public static func shouldOfferTranslation(_ text: String, into target: Locale.Language = uiLanguage) -> Locale.Language? {
        guard let source = detectLanguage(of: text) else { return nil }
        return source.languageCode == target.languageCode ? nil : source
    }

    /// "German", "Englisch": a language's name in the UI language.
    public static func languageName(_ language: Locale.Language, in locale: Locale = .current) -> String {
        let code = language.languageCode?.identifier ?? language.minimalIdentifier
        return locale.localizedString(forLanguageCode: code) ?? code
    }
}

/// Text zoom for the reading view (⌘+ / ⌘− / ⌘0 on the Mac), kept per device.
public enum TextZoom {
    public static let steps: [Double] = [0.75, 0.85, 1, 1.15, 1.3, 1.5, 1.75, 2, 2.5]
    public static let defaultsKey = "reading.textZoom"

    public static func larger(than z: Double) -> Double { steps.first { $0 > z + 0.001 } ?? steps.last! }
    public static func smaller(than z: Double) -> Double { steps.last { $0 < z - 0.001 } ?? steps.first! }
    public static func clamp(_ z: Double) -> Double { min(steps.last!, max(steps.first!, z.isFinite && z > 0 ? z : 1)) }

    /// The stored zoom (1 when never set).
    public static func stored(_ defaults: UserDefaults = .standard) -> Double {
        let z = defaults.double(forKey: defaultsKey)
        return z == 0 ? 1 : clamp(z)
    }

    public static func store(_ z: Double, _ defaults: UserDefaults = .standard) {
        let v = clamp(z)
        if abs(v - 1) < 0.001 { defaults.removeObject(forKey: defaultsKey) } else { defaults.set(v, forKey: defaultsKey) }
    }
}
