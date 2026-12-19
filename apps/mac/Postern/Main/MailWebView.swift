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
    @Environment(\.colorScheme) private var colorScheme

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

        init(height: Binding<CGFloat>) {
            _height = height
        }

        func userContentController(_ ucc: WKUserContentController, didReceive message: WKScriptMessage) {
            guard let n = message.body as? NSNumber else { return }
            let h = CGFloat(truncating: n)
            if h > 0, abs(h - height) >= 1 { height = min(h, 200_000) }
        }

        func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction) async -> WKNavigationActionPolicy {
            // The document itself (loadHTMLString → about:blank) is the only navigation allowed.
            if action.navigationType == .other, allowNextLoad, action.request.url?.absoluteString == "about:blank" {
                allowNextLoad = false
                return .allow
            }
            if action.navigationType == .linkActivated, let url = action.request.url {
                Self.openExternally(url)
            }
            return .cancel
        }

        func webView(_ webView: WKWebView, createWebViewWith configuration: WKWebViewConfiguration, for action: WKNavigationAction, windowFeatures: WKWindowFeatures) -> WKWebView? {
            if let url = action.request.url { Self.openExternally(url) }
            return nil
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
