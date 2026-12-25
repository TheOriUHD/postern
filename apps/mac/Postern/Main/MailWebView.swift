import AppKit
import PosternKit
import SwiftUI
import WebKit

/// A message body in a WKWebView with page JavaScript off, a strict CSP in the document,
/// no persistent website data, and every link opened outside the app.
/// The view is as tall as its content; the conversation's scroll view does the scrolling.
struct MailWebView: NSViewRepresentable {
    let html: String
    let appearance: EmailDocument.Appearance
    let engineOrigin: String?
    @Binding var height: CGFloat
    /// Every web link asks first (a message marked dangerous).
    var confirmLinks = false
    @Environment(\.colorScheme) private var colorScheme
    /// View ▸ Make Text Bigger / Smaller: the whole page zooms, as in Safari and Mail.
    @AppStorage(TextZoom.defaultsKey) private var zoom = 1.0
    @Environment(\.linkHover) private var linkHover

    func makeCoordinator() -> Coordinator { Coordinator(height: $height) }

    func makeNSView(context: Context) -> MailBodyWebView {
        let config = WKWebViewConfiguration()
        config.websiteDataStore = .nonPersistent()
        config.defaultWebpagePreferences.allowsContentJavaScript = false
        config.preferences.javaScriptCanOpenWindowsAutomatically = false
        config.preferences.isElementFullscreenEnabled = false
        config.mediaTypesRequiringUserActionForPlayback = .all
        config.suppressesIncrementalRendering = false
        config.userContentController.add(context.coordinator, contentWorld: .defaultClient, name: "mc")
        let view = MailBodyWebView(frame: .zero, configuration: config)
        view.navigationDelegate = context.coordinator
        view.uiDelegate = context.coordinator
        view.allowsMagnification = false
        view.allowsBackForwardNavigationGestures = false
        view.allowsLinkPreview = false
        view.setAccessibilityLabel(String(localized: "Message"))
        // Designed mail sits on a white sheet with rounded corners (a layer mask: SwiftUI's
        // clipShape does not clip a hosted web view reliably).
        view.wantsLayer = true
        return view
    }

    func updateNSView(_ view: MailBodyWebView, context: Context) {
        let z = TextZoom.clamp(zoom)
        context.coordinator.hover = linkHover
        context.coordinator.confirmLinks = confirmLinks
        context.coordinator.mismatched = EmailDocument.mismatchedLinks(in: html)
        if abs(view.pageZoom - z) > 0.001 {
            // The content reports its height in page pixels; the frame is in points.
            context.coordinator.zoom = z
            view.pageZoom = z
            let c = context.coordinator
            if let h = c.lastCSSHeight { DispatchQueue.main.async { c.report(h) } }
        }
        let dark = colorScheme == .dark && appearance == .themed
        let key = "\(html.hashValue)|\(colorScheme == .dark)|\(appearance)|\(engineOrigin ?? "")"
        guard context.coordinator.loadedKey != key else { return }
        view.layer?.cornerRadius = appearance == .themed ? 0 : 10
        view.layer?.masksToBounds = appearance != .themed
        context.coordinator.loadedKey = key
        let look = NSAppearance(named: colorScheme == .dark ? .darkAqua : .aqua) ?? view.effectiveAppearance
        let doc = EmailDocument.build(.init(
            html: engineOrigin.map { EmailDocument.absolutizeAPIURLs(html, origin: $0) } ?? html,
            appearance: appearance,
            dark: colorScheme == .dark,
            textColor: NSColor.textColor.cssHex(in: look),
            backgroundColor: NSColor.textBackgroundColor.cssHex(in: look),
            linkColor: NSColor.linkColor.cssHex(in: look),
            imageOrigin: engineOrigin))
        let ucc = view.configuration.userContentController
        ucc.removeAllUserScripts()
        ucc.addUserScript(WKUserScript(source: EmailDocument.measureScript(relight: dark), injectionTime: .atDocumentEnd,
                                       forMainFrameOnly: true, in: .defaultClient))
        context.coordinator.allowNextLoad = true
        view.loadHTMLString(doc, baseURL: nil)
    }

    static func dismantleNSView(_ view: MailBodyWebView, coordinator: Coordinator) {
        view.configuration.userContentController.removeAllScriptMessageHandlers()
        view.stopLoading()
    }

    /// AccountSettings.stripLinkTracking: links opened from a message lose their tracking
    /// parameters (the engine already cleans HTML; this covers plain text and older engines).
    @MainActor static var cleanLinks = true

    @MainActor
    final class Coordinator: NSObject, WKNavigationDelegate, WKUIDelegate, WKScriptMessageHandler {
        @Binding var height: CGFloat
        var loadedKey: String?
        var allowNextLoad = false
        var zoom = 1.0
        var lastCSSHeight: Double?
        var hover: (LinkInfo?) -> Void = { _ in }
        /// The message is marked dangerous: links ask before they open.
        var confirmLinks = false
        /// Links whose text shows another domain (in case the app script didn't stop the click).
        var mismatched: [String: String] = [:]

        init(height: Binding<CGFloat>) {
            _height = height
        }

        func userContentController(_ ucc: WKUserContentController, didReceive message: WKScriptMessage) {
            switch EmailDocument.ScriptMessage(message.body) {
            case .height(let h): report(h)
            case .hover(let link, _): hover(link)
            case .openChecked(let link): LinkCheck.confirm(link, in: message.webView?.window, risky: confirmLinks)
            case .unknown: break
            }
        }

        func report(_ cssHeight: Double) {
            lastCSSHeight = cssHeight
            let h = CGFloat(cssHeight * zoom)
            if h > 0, abs(h - height) >= 1 { height = min(h, 200_000) }
        }

        func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction) async -> WKNavigationActionPolicy {
            // The document itself (loadHTMLString → about:blank) is the only navigation allowed.
            if action.navigationType == .other, allowNextLoad, action.request.url?.absoluteString == "about:blank" {
                allowNextLoad = false
                return .allow
            }
            if action.navigationType == .linkActivated, let url = action.request.url {
                if confirmLinks {
                    ask(url, in: webView.window)
                } else if let shown = mismatched[url.absoluteString] {
                    LinkCheck.confirm(LinkInfo(url: url, shown: shown), in: webView.window)
                } else {
                    Self.openExternally(url)
                }
            }
            return .cancel
        }

        func webView(_ webView: WKWebView, createWebViewWith configuration: WKWebViewConfiguration, for action: WKNavigationAction, windowFeatures: WKWindowFeatures) -> WKWebView? {
            if let url = action.request.url {
                if confirmLinks { ask(url, in: webView.window) } else { Self.openExternally(url) }
            }
            return nil
        }

        /// A message marked dangerous: every web link says where it goes before it opens.
        @MainActor
        private func ask(_ url: URL, in window: NSWindow?) {
            guard ["http", "https"].contains(url.scheme?.lowercased() ?? "") else { return Self.openExternally(url) }
            LinkCheck.confirm(LinkInfo(url: url, shown: mismatched[url.absoluteString]), in: window, risky: true)
        }

        /// http, https and mailto only; everything else (file:, javascript:, custom schemes) is dropped.
        /// mailto: opens Postern's own composer, not the Mac's default mail app.
        @MainActor
        static func openExternally(_ url: URL) {
            guard let scheme = url.scheme?.lowercased(), ["http", "https", "mailto"].contains(scheme) else { return }
            if scheme == "mailto" {
                SystemIntegration.shared.handle(url: url)
                return
            }
            NSWorkspace.shared.open(MailWebView.cleanLinks ? LinkCleaner.clean(url) : url)
        }
    }
}

/// Lets the conversation scroll when the pointer is over a message.
final class MailBodyWebView: WKWebView {
    override func scrollWheel(with event: NSEvent) {
        nextResponder?.scrollWheel(with: event)
    }
}

extension NSColor {
    /// "#rrggbb" of a dynamic system colour in a given appearance.
    func cssHex(in appearance: NSAppearance) -> String {
        var out = "#000000"
        appearance.performAsCurrentDrawingAppearance {
            guard let c = self.usingColorSpace(.sRGB) else { return }
            let r = Int((c.redComponent * 255).rounded()), g = Int((c.greenComponent * 255).rounded()), b = Int((c.blueComponent * 255).rounded())
            out = String(format: "#%02x%02x%02x", r, g, b)
        }
        return out
    }
}
