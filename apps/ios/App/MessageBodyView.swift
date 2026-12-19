import PosternKit
import SwiftUI
import UIKit
import WebKit

struct MessageBodyView: View {
    let detail: ThreadDetailStore
    let message: Message
    let engineOrigin: String?
    /// AccountSettings.stripLinkTracking: links open without utm_*, fbclid, … (the engine
    /// cleans HTML bodies already; this covers plain text and older engines).
    var stripLinks = true
    let alwaysLoad: () -> Void
    @State private var height: CGFloat = 40

    var body: some View {
        switch detail.bodies[message.id] {
        case .loaded(let body):
            VStack(alignment: .leading, spacing: 10) {
                let trackers = TrackerText.line(blocked: body.trackersBlocked, names: body.trackers, linksCleaned: body.linksCleaned)
                if body.remoteContent == .blocked {
                    HStack {
                        Label("Pictures aren’t loaded", systemImage: "photo")
                            .foregroundStyle(.secondary)
                        Spacer()
                        Menu("Load") {
                            Button("This Time") { detail.loadRemoteImages(message.id) }
                            if !message.from.email.isEmpty {
                                Button("Always from \(message.from.displayName)", action: alwaysLoad)
                            }
                        }
                    }
                    .font(.subheadline)
                } else if body.trackersBlocked > 0 {
                    Label(String(localized: "\(body.trackersBlocked) trackers removed"), systemImage: "shield.lefthalf.filled")
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                }
                // Trackers stay blocked even once pictures load.
                if let trackers {
                    Label(trackers, systemImage: "shield.lefthalf.filled")
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                }
                let html = body.html ?? EmailDocument.textAsHTML(body.text ?? "")
                let appearance = body.html == nil ? EmailDocument.Appearance.themed : EmailDocument.appearance(of: html)
                MailWebView(html: html, appearance: appearance, engineOrigin: engineOrigin, stripLinks: stripLinks, height: $height)
                    .frame(height: height)
                    // Designed mail sits on a white sheet with rounded corners.
                    .clipShape(RoundedRectangle(cornerRadius: appearance == .themed ? 0 : 12))
            }
        case .failed(let error):
            HStack {
                Text(error).foregroundStyle(.secondary)
                Spacer()
                Button("Try Again") { Task { await detail.loadBody(message.id) } }
            }
            .font(.subheadline)
        default:
            ProgressView()
                .frame(maxWidth: .infinity, minHeight: 60)
                .task { await detail.loadBody(message.id) }
        }
    }
}

/// A message body in a WKWebView with page JavaScript off, a strict CSP in the document,
/// no persistent website data, and every link opened outside the view.
/// The view is as tall as its content; the conversation scrolls.
struct MailWebView: UIViewRepresentable {
    let html: String
    let appearance: EmailDocument.Appearance
    let engineOrigin: String?
    var stripLinks = true
    @Binding var height: CGFloat
    @Environment(\.colorScheme) private var colorScheme
    @Environment(\.openURL) private var openURL

    func makeCoordinator() -> Coordinator { Coordinator(height: $height) }

    func makeUIView(context: Context) -> WKWebView {
        let config = WKWebViewConfiguration()
        config.websiteDataStore = .nonPersistent()
        config.defaultWebpagePreferences.allowsContentJavaScript = false
        config.preferences.javaScriptCanOpenWindowsAutomatically = false
        config.mediaTypesRequiringUserActionForPlayback = .all
        config.dataDetectorTypes = []
        config.userContentController.add(context.coordinator, contentWorld: .defaultClient, name: "mc")
        let view = WKWebView(frame: .zero, configuration: config)
        view.navigationDelegate = context.coordinator
        view.uiDelegate = context.coordinator
        view.allowsLinkPreview = false
        view.isOpaque = false
        view.backgroundColor = .clear
        view.scrollView.backgroundColor = .clear
        view.scrollView.isScrollEnabled = false
        view.accessibilityLabel = String(localized: "Message")
        return view
    }

    func updateUIView(_ view: WKWebView, context: Context) {
        let openURL = self.openURL
        let strip = stripLinks
        // http, https and mailto only; everything else (file:, javascript:, custom schemes) is dropped.
        context.coordinator.open = { url in
            if let scheme = url.scheme?.lowercased(), ["http", "https", "mailto"].contains(scheme) { openURL(strip ? LinkCleaner.clean(url) : url) }
        }
        let key = "\(html.hashValue)|\(colorScheme == .dark)|\(appearance)|\(engineOrigin ?? "")"
        guard context.coordinator.loadedKey != key else { return }
        context.coordinator.loadedKey = key
        let traits = UITraitCollection(userInterfaceStyle: colorScheme == .dark ? .dark : .light)
        func css(_ c: UIColor) -> String {
            var r: CGFloat = 0, g: CGFloat = 0, b: CGFloat = 0, a: CGFloat = 0
            c.resolvedColor(with: traits).getRed(&r, green: &g, blue: &b, alpha: &a)
            return String(format: "#%02x%02x%02x", Int((r * 255).rounded()), Int((g * 255).rounded()), Int((b * 255).rounded()))
        }
        let doc = EmailDocument.build(.init(
            html: engineOrigin.map { EmailDocument.absolutizeAPIURLs(html, origin: $0) } ?? html,
            appearance: appearance,
            dark: colorScheme == .dark,
            textColor: css(.label),
            backgroundColor: css(.systemBackground),
            linkColor: css(.link),
            imageOrigin: engineOrigin))
        let ucc = view.configuration.userContentController
        ucc.removeAllUserScripts()
        ucc.addUserScript(WKUserScript(source: EmailDocument.measureScript(relight: colorScheme == .dark && appearance == .themed),
                                       injectionTime: .atDocumentEnd, forMainFrameOnly: true, in: .defaultClient))
        // The shared document is laid out for the width it is given, not a desktop page.
        let viewport = #"<meta name="viewport" content="width=device-width, initial-scale=1">"#
        context.coordinator.allowNextLoad = true
        view.loadHTMLString(doc.contains("name=\"viewport\"") ? doc : doc.replacingOccurrences(of: "<head>", with: "<head>" + viewport), baseURL: nil)
    }

    static func dismantleUIView(_ view: WKWebView, coordinator: Coordinator) {
        view.configuration.userContentController.removeAllScriptMessageHandlers()
        view.stopLoading()
    }

    @MainActor
    final class Coordinator: NSObject, WKNavigationDelegate, WKUIDelegate, WKScriptMessageHandler {
        @Binding var height: CGFloat
        var loadedKey: String?
        var allowNextLoad = false
        var open: (URL) -> Void = { _ in }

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
            if action.navigationType == .linkActivated, let url = action.request.url { open(url) }
            return .cancel
        }

        func webView(_ webView: WKWebView, createWebViewWith configuration: WKWebViewConfiguration, for action: WKNavigationAction, windowFeatures: WKWindowFeatures) -> WKWebView? {
            if let url = action.request.url { open(url) }
            return nil
        }
    }
}
