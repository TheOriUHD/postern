import Foundation

/// Removes tracking parameters (utm_*, fbclid, gclid, mc_eid, _hsenc, …) from http(s) links.
/// The engine already does it for HTML bodies (AccountSettings.stripLinkTracking); the apps use
/// this for links they open from plain-text bodies and anything they linkify themselves. The same
/// list as the Hub, web (packages/core) and Windows (Postern.Core).
public enum LinkCleaner {
    /// Exact parameter names, lower-cased; anything starting with "utm_" goes too.
    public static let trackingParameters: Set<String> = [
        "fbclid", "gclid", "gclsrc", "dclid", "gbraid", "wbraid", "msclkid", "mc_cid", "mc_eid",
        "_hsenc", "_hsmi", "__hstc", "__hssc", "__hsfp", "hsctatracking", "mkt_tok", "yclid", "igshid",
        "_ga", "_gl", "oly_anon_id", "oly_enc_id", "rb_clickid", "s_cid", "vero_conv", "vero_id",
        "wickedid", "ttclid", "twclid", "li_fat_id", "epik", "sc_cid", "ml_subscriber",
        "ml_subscriber_hash", "trk_contact", "trk_msg", "trk_module", "trk_sid",
    ]

    public static func isTracking(_ name: String) -> Bool {
        let n = name.lowercased()
        return n.hasPrefix("utm_") || trackingParameters.contains(n)
    }

    /// The link without tracking parameters; everything else (order, encoding, fragment) stays
    /// exactly as it was. Links that aren't http(s), or have nothing to remove, come back as they are.
    public static func clean(_ link: String) -> String {
        guard let schemeEnd = link.range(of: "://") else { return link }
        let scheme = link[..<schemeEnd.lowerBound].lowercased()
        guard scheme == "http" || scheme == "https" else { return link }
        guard let q = link.firstIndex(of: "?") else { return link }
        let hash = link[q...].firstIndex(of: "#")
        let query = link[link.index(after: q)..<(hash ?? link.endIndex)]
        let fragment = hash.map { String(link[$0...]) } ?? ""
        let pairs = query.split(separator: "&", omittingEmptySubsequences: false)
        let kept = pairs.filter { pair in
            let rawName = pair.split(separator: "=", maxSplits: 1, omittingEmptySubsequences: false).first.map(String.init) ?? ""
            let name = rawName.replacingOccurrences(of: "+", with: " ").removingPercentEncoding ?? rawName
            return !isTracking(name)
        }
        guard kept.count != pairs.count else { return link }
        let base = String(link[..<q])
        let rest = kept.joined(separator: "&")
        return base + (rest.isEmpty ? "" : "?" + rest) + fragment
    }

    public static func clean(_ url: URL) -> URL {
        let s = clean(url.absoluteString)
        return s == url.absoluteString ? url : (URL(string: s) ?? url)
    }
}
