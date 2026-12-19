import Foundation

#if os(macOS)

/// Marks a mail attachment written to disk as downloaded, as Mail and Safari do, so Gatekeeper
/// checks an app or script before it runs and Office opens documents in Protected View. The
/// sandboxed builds get the flag from the system; the Developer ID build (no App Sandbox) has to
/// set it itself.
public enum Quarantine {
    /// The quarantine properties of a mail attachment from `sender`.
    public static func properties(sender: String? = nil) -> [String: Any] {
        var p: [String: Any] = [
            kLSQuarantineTypeKey as String: kLSQuarantineTypeEmailAttachment as String,
            kLSQuarantineAgentNameKey as String: "Postern",
            kLSQuarantineTimeStampKey as String: Date(),
        ]
        if let bundle = Bundle.main.bundleIdentifier { p[kLSQuarantineAgentBundleIdentifierKey as String] = bundle }
        if let sender, !sender.isEmpty, let url = URL(string: "mailto:" + sender) {
            p[kLSQuarantineOriginURLKey as String] = url
        }
        return p
    }

    /// Sets the flag on `url`, keeping one that is already there (a sandboxed write sets its
    /// own). Returns whether the file is quarantined afterwards.
    @discardableResult
    public static func mark(_ url: URL, sender: String? = nil) -> Bool {
        var u = url
        if isMarked(u) { return true }
        var values = URLResourceValues()
        values.quarantineProperties = properties(sender: sender)
        do {
            try u.setResourceValues(values)
        } catch {
            return false
        }
        return isMarked(u)
    }

    public static func isMarked(_ url: URL) -> Bool {
        var u = url
        u.removeCachedResourceValue(forKey: .quarantinePropertiesKey)
        return (try? u.resourceValues(forKeys: [.quarantinePropertiesKey]).quarantineProperties) != nil
    }
}
#endif
