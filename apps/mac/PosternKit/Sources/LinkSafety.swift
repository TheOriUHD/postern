import Foundation

/// Where a link in a message really goes: its host, the registrable domain in it ("the part
/// that matters", shown bold), and — when the Hub found one — the different domain the link's
/// text shows. The Hub marks links with `data-host` and `data-mismatch`; older Hubs don't, and
/// then the host comes from the address itself (hover only, no mismatch check).
public struct LinkInfo: Sendable, Hashable {
    public var url: URL
    /// Lowercase ASCII host (punycode stays `xn--…`, so look-alike letters show), with a port
    /// only when it isn't the default one.
    public var host: String
    /// The registrable domain of the host ("evil.example" for "paypal.com.evil.example"); the
    /// address itself for an IP address.
    public var domain: String
    /// The domain the link's text shows when it differs from where the link goes.
    public var shown: String?

    public init(url: URL, host: String? = nil, shown: String? = nil) {
        self.url = url
        let h = (host?.isEmpty == false ? host! : LinkInfo.host(of: url)).lowercased()
        self.host = h
        self.domain = RegistrableDomain.of(host: h) ?? ""
        let s = shown?.trimmingCharacters(in: .whitespacesAndNewlines)
        self.shown = (s?.isEmpty ?? true) ? nil : s
    }

    /// From a message the app script sent (`{href, host, shown}`); nil for anything but http(s).
    public init?(script: [String: Any]) {
        guard let href = script["href"] as? String, let url = URL(string: href),
              let scheme = url.scheme?.lowercased(), scheme == "http" || scheme == "https" else { return nil }
        self.init(url: url, host: script["host"] as? String, shown: script["shown"] as? String)
    }

    public var isMismatch: Bool { shown != nil }

    /// The host split around its registrable domain, for drawing that part bold:
    /// ("secure.", "paypal.com", "") or ("", "192.168.0.1", "").
    public var hostParts: (prefix: String, domain: String, suffix: String) {
        let bare = host.split(separator: ":", maxSplits: 1).first.map(String.init) ?? host
        let port = host.count > bare.count ? String(host.dropFirst(bare.count)) : ""
        guard !domain.isEmpty, bare.hasSuffix(domain) else { return ("", bare, port) }
        return (String(bare.dropLast(domain.count)), domain, port)
    }

    /// The address as shown in a tooltip: scheme, host and path, the query cut short.
    public var displayAddress: String {
        var s = url.absoluteString
        if s.count > 120 { s = String(s.prefix(117)) + "…" }
        return s
    }

    /// Host of an address: lowercase, IDN as punycode, default ports left out.
    public static func host(of url: URL) -> String {
        // encodedHost keeps (or makes) IDN hosts punycode, so look-alike letters show.
        guard var h = URLComponents(url: url, resolvingAgainstBaseURL: false)?.encodedHost ?? url.host(percentEncoded: true) else { return "" }
        h = h.lowercased()
        if h.hasSuffix(".") { h.removeLast() }
        if let port = url.port {
            let scheme = url.scheme?.lowercased()
            if !((scheme == "http" && port == 80) || (scheme == "https" && port == 443)) { h += ":\(port)" }
        }
        return h
    }

    /// The text of the confirmation for a link whose text shows another domain.
    public var mismatchMessage: (title: String, body: String, open: String, cancel: String) {
        (String(localized: "Check this link"),
         String(localized: "The link text shows \(shown ?? "") but it opens \(host)."),
         String(localized: "Open \(host)"),
         String(localized: "Cancel"))
    }
}

/// The registrable domain ("eTLD+1") of a host: "mail.google.com" → "google.com",
/// "news.amazon.co.uk" → "amazon.co.uk". A short built-in list of multi-label public suffixes
/// (country second levels like co.uk and com.au, and common hosting suffixes) stands in for the
/// full Public Suffix List, which the Hub uses.
public enum RegistrableDomain {
    /// Two-label public suffixes under a country code: "<label>.<cc>".
    static let countrySecondLevels: Set<String> = ["co", "com", "org", "net", "ac", "gov", "edu", "ne", "or", "gv", "go", "gob", "nic", "mil", "ltd", "plc", "nhs", "sch", "me", "info", "biz", "nom", "res", "gen", "firm", "ind", "web"]
    /// Other public suffixes with more than one label (shared hosting: every user is their own site).
    static let multiLabel: Set<String> = [
        "github.io", "gitlab.io", "pages.dev", "workers.dev", "vercel.app", "netlify.app", "herokuapp.com", "firebaseapp.com", "web.app",
        "appspot.com", "azurewebsites.net", "cloudfront.net", "amazonaws.com", "s3.amazonaws.com", "blogspot.com", "wordpress.com",
        "substack.com", "glitch.me", "onrender.com", "fly.dev", "ngrok.io", "ngrok-free.app", "duckdns.org", "dyndns.org",
        "co.com", "uk.com", "us.com", "eu.com", "de.com", "com.de", "sharepoint.com", "myshopify.com", "wixsite.com", "weebly.com",
        "squarespace.com", "notion.site", "carrd.co", "framer.app", "webflow.io", "readthedocs.io", "r2.dev", "translate.goog",
    ]

    /// nil for an empty host; an IP address is its own domain.
    public static func of(host raw: String) -> String? {
        var host = raw.lowercased()
        if let colon = host.lastIndex(of: ":"), !host.hasPrefix("[") { host = String(host[..<colon]) }
        if host.hasSuffix(".") { host.removeLast() }
        guard !host.isEmpty else { return nil }
        if host.hasPrefix("[") || host.allSatisfy({ $0.isNumber || $0 == "." }) { return host }
        let labels = host.split(separator: ".").map(String.init)
        guard labels.count > 1 else { return host }
        // The longest matching multi-label suffix wins.
        for n in stride(from: min(3, labels.count - 1), through: 2, by: -1) {
            let suffix = labels.suffix(n).joined(separator: ".")
            if multiLabel.contains(suffix) { return labels.suffix(n + 1).joined(separator: ".") }
        }
        let tld = labels[labels.count - 1], second = labels[labels.count - 2]
        if labels.count > 2, tld.count == 2, countrySecondLevels.contains(second) {
            return labels.suffix(3).joined(separator: ".")
        }
        return labels.suffix(2).joined(separator: ".")
    }

    /// The domain a piece of link text names, when the text is itself an address or a domain
    /// ("paypal.com", "https://bank.de/login", "www.x.de"); nil for ordinary words.
    public static func shownDomain(inLinkText text: String) -> String? {
        let t = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !t.isEmpty, !t.contains(" ") else { return nil }
        let withScheme = t.contains("://") ? t : "http://" + t
        guard let url = URL(string: withScheme), let h = url.host(), h.contains(".") else { return nil }
        let labels = h.split(separator: ".")
        guard let tld = labels.last, tld.count >= 2, tld.allSatisfy(\.isLetter) || tld.hasPrefix("xn--") else { return nil }
        return LinkInfo.host(of: url)
    }
}
