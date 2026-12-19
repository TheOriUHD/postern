import Contacts
import PosternKit
import SwiftUI
import UIKit
import WebKit

/// Pictures for senders, in this order: the photo of a contact on this device (photos and
/// addresses never leave it), then the icon of a company's domain, fetched by the Hub through its
/// image proxy (the phone contacts no one else; the sender is never contacted), then initials.
@MainActor
@Observable
final class SenderPictures {
    static let shared = SenderPictures()

    /// Off in the demo: its made-up senders would get a stranger's logo.
    var siteIcons = true
    /// The Hub (or this device's engine) that fetches site icons. None: initials only.
    var api: APIClient?
    private(set) var photos: [String: UIImage] = [:]
    private(set) var icons: [String: UIImage] = [:]
    @ObservationIgnored private var asked: Set<String> = []

    func photo(_ email: String) -> UIImage? { photos[email.lowercased()] }

    /// The site whose icon stands for this address: companies only, never a public mail service.
    func site(_ email: String) -> String? {
        guard siteIcons, let site = SenderDomain.site(of: email) else { return nil }
        return site
    }

    func loadIcon(_ site: String) async {
        guard icons[site] == nil, !asked.contains(site), let api else { return }
        asked.insert(site)
        do {
            if let image = UIImage(data: try await api.siteIcon(site)) { icons[site] = image }
        } catch APIError.server {
            // No icon for this site (or a Hub without the icon proxy): initials.
        } catch {
            asked.remove(site) // offline: try again next time
        }
    }

    /// BIMI brand logos by URL (protocol Message.brand: SVG behind a signed Hub URL).
    private(set) var brands: [String: UIImage] = [:]
    @ObservationIgnored private var brandsAsked: Set<String> = []

    func brand(_ logo: String) -> UIImage? { brands[logo] }

    /// Fetches and draws a brand logo once per URL. Anything that goes wrong leaves the
    /// ordinary picture in place.
    func loadBrand(_ logo: String) async {
        guard brands[logo] == nil, !brandsAsked.contains(logo), let api else { return }
        brandsAsked.insert(logo)
        guard let data = try? await api.brandLogo(logo) else {
            brandsAsked.remove(logo)
            return
        }
        // UIImage reads SVG on recent systems; otherwise WebKit draws it.
        if let image = UIImage(data: data), image.size.width > 0 {
            brands[logo] = image
        } else if let image = await SVGSnapshot.render(data, size: 128) {
            brands[logo] = image
        }
    }

    /// Reads contact photos if access was already granted. Never asks.
    func loadContacts() async {
        let status = CNContactStore.authorizationStatus(for: .contacts)
        guard status == .authorized || status == .limited else {
            photos = [:]
            return
        }
        let found = await Task.detached(priority: .utility) { () -> [String: Data] in
            var found: [String: Data] = [:]
            let keys = [CNContactEmailAddressesKey, CNContactThumbnailImageDataKey] as [CNKeyDescriptor]
            try? CNContactStore().enumerateContacts(with: CNContactFetchRequest(keysToFetch: keys)) { contact, _ in
                guard let data = contact.thumbnailImageData else { return }
                for e in contact.emailAddresses {
                    let email = (e.value as String).trimmingCharacters(in: .whitespaces).lowercased()
                    if !email.isEmpty, found[email] == nil { found[email] = data }
                }
            }
            return found
        }.value
        photos = found.compactMapValues(UIImage.init(data:))
    }

    /// The system's one-time question, then the photos.
    func askForContacts() async {
        guard CNContactStore.authorizationStatus(for: .contacts) == .notDetermined else { return }
        if (try? await CNContactStore().requestAccess(for: .contacts)) == true { await loadContacts() }
    }
}

/// Draws an SVG with WebKit, off screen, scripts off, nothing loaded from the network.
@MainActor
enum SVGSnapshot {
    static func render(_ svg: Data, size: CGFloat) async -> UIImage? {
        guard let text = String(data: svg, encoding: .utf8), text.contains("<svg") else { return nil }
        let config = WKWebViewConfiguration()
        config.websiteDataStore = .nonPersistent()
        config.defaultWebpagePreferences.allowsContentJavaScript = false
        let view = WKWebView(frame: CGRect(x: -size * 4, y: -size * 4, width: size, height: size), configuration: config)
        view.isOpaque = false
        view.backgroundColor = .clear
        view.scrollView.backgroundColor = .clear
        view.isUserInteractionEnabled = false
        let window = UIApplication.shared.connectedScenes.compactMap { ($0 as? UIWindowScene)?.keyWindow }.first
        window?.addSubview(view)
        defer { view.removeFromSuperview() }
        let html = """
        <html><head><meta name="viewport" content="width=\(Int(size)),initial-scale=1"><meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src data:; style-src 'unsafe-inline'">\
        <style>html,body{margin:0;padding:0;background:transparent}img{width:\(Int(size))px;height:\(Int(size))px;display:block}</style></head>\
        <body><img src="data:image/svg+xml;base64,\(svg.base64EncodedString())"></body></html>
        """
        let waiter = LoadWaiter()
        view.navigationDelegate = waiter
        view.loadHTMLString(html, baseURL: nil)
        guard await waiter.wait() else { return nil }
        try? await Task.sleep(for: .milliseconds(80))
        let config2 = WKSnapshotConfiguration()
        config2.rect = CGRect(x: 0, y: 0, width: size, height: size)
        return try? await view.takeSnapshot(configuration: config2)
    }

    @MainActor
    private final class LoadWaiter: NSObject, WKNavigationDelegate {
        private var continuation: CheckedContinuation<Bool, Never>?
        private var result: Bool?

        func wait() async -> Bool {
            if let result { return result }
            return await withCheckedContinuation { c in
                continuation = c
                Task { @MainActor in
                    try? await Task.sleep(for: .seconds(5))
                    self.finish(false)
                }
            }
        }

        private func finish(_ ok: Bool) {
            guard result == nil else { return }
            result = ok
            continuation?.resume(returning: ok)
            continuation = nil
        }

        func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) { finish(true) }
        func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: Error) { finish(false) }
        func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) { finish(false) }
    }
}
