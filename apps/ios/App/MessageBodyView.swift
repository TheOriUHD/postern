import PosternKit
import SwiftUI
import UIKit
import WebKit

/// The lines between a message's header and its text: its signature, how it is shown, pictures and trackers.
struct MessageNotes: View {
    let detail: ThreadDetailStore
    let message: Message
    let content: MessageBody
    let alwaysLoad: () -> Void

    private var plain: Bool { detail.isPlainText(message.id) }
    private var dangerous: Bool { message.risk == .dangerous }

    @ViewBuilder
    var body: some View {
        if let signature = content.signature {
            SignatureBadgeButton(signature: signature).padding(.leading, MessageLines.text)
        }
        let trackers = TrackerText.line(blocked: content.trackersBlocked, names: content.trackers, linksCleaned: content.linksCleaned)
        if plain {
            NoteLine(symbol: "doc.plaintext") { Text("Shown as plain text") } end: {
                Button("Show Formatted") { detail.setPlainText(message.id, false) }
            }
        } else if content.remoteContent == .blocked, !dangerous {
            NoteLine(symbol: "photo") { Text("Pictures aren’t loaded") } end: {
                Menu("Load") {
                    Button("This Time") { detail.loadRemoteImages(message.id) }
                    if !message.from.email.isEmpty {
                        Button("Always from \(message.from.displayName)", action: alwaysLoad)
                    }
                }
            }
        }
        // Trackers stay blocked even once pictures load.
        if !plain, let trackers {
            NoteLine(symbol: "shield.lefthalf.filled") { Text(trackers) }
        }
    }
}

struct MessageBodyView: View {
    let detail: ThreadDetailStore
    let message: Message
    let engineOrigin: String?
    /// AccountSettings.stripLinkTracking: links open without utm_*, fbclid, … (the engine
    /// cleans HTML bodies already; this covers plain text and older engines).
    var stripLinks = true
    /// "Translate…" (banner or menu): the parent shows the system translation.
    @Binding var translating: Bool
    @Binding var translationDismissed: Bool
    @State private var height: CGFloat = 40
    /// The web view has drawn the message at least once.
    @State private var drawn = false
    @State private var hovered: LinkInfo?
    @State private var checking: LinkInfo?
    @Environment(\.openURL) private var openURL

    /// The space beside a message's header and text.
    static let inset: CGFloat = MessageLines.edge

    private var plain: Bool { detail.isPlainText(message.id) }
    /// Marked dangerous: pictures stay off and links ask before they open.
    private var dangerous: Bool { message.risk == .dangerous }

    var body: some View {
        switch detail.shownBody(message.id) {
        case .loaded(let body):
            VStack(alignment: .leading, spacing: Gap.m) {
                if !translationDismissed, case .loaded(let original) = detail.bodies[message.id], let source = LanguageCache.shared.language(of: original) {
                    TranslationBanner(source: source) { translating = true } dismiss: { translationDismissed = true }
                }
                if let notice = body.encryptedNotice {
                    NoteLine(symbol: "lock") { Text(notice).fixedSize(horizontal: false, vertical: true) }
                        .accessibilityIdentifier("encryptedNotice")
                }
                let content = EmailDocument.content(for: body, plainText: plain)
                MailWebView(html: content.html, appearance: content.appearance, engineOrigin: engineOrigin, stripLinks: stripLinks, height: $height,
                            hover: { hovered = $0 }, check: { checking = $0 }, confirmLinks: dangerous, ready: { drawn = true })
                    .frame(height: drawn ? height : BodyPlaceholder.height)
                    .clipped()
                    .overlay(alignment: .topLeading) {
                        if !drawn { BodyPlaceholder().padding(.horizontal, content.appearance == .themed ? Self.inset : 0) }
                    }
                    .overlay(alignment: .bottomLeading) { LinkStatusBar(link: hovered) }
                    .animation(.easeOut(duration: 0.12), value: hovered)
                    // Designed mail brings its own page and margins: it runs from edge to edge.
                    .padding(.horizontal, content.appearance == .themed ? 0 : -Self.inset)
            }
            .linkMismatchAlert($checking, risky: dangerous) { openURL(stripLinks ? LinkCleaner.clean($0) : $0) }
        case .failed(let error):
            HStack {
                Text(error).foregroundStyle(.secondary)
                Spacer()
                if plain {
                    Button("Show Formatted") { detail.setPlainText(message.id, false) }
                } else {
                    Button("Try Again") { Task { await detail.loadBody(message.id) } }
                }
            }
            .font(.subheadline)
        default:
            BodyPlaceholder()
                .task { await detail.loadBody(message.id) }
        }
    }
}

/// Message views with their web process already running. Starting one takes seconds on a busy
/// device, and every message view has its own, so one is made ahead while the list or a message is read.
@MainActor
enum MailWebViews {
    private static var spare: WKWebView?
    private static var preparing = false

    static func take() -> WKWebView {
        let view = spare ?? make()
        spare = nil
        prepare()
        return view
    }

    static func prepare() {
        guard spare == nil, !preparing else { return }
        preparing = true
        Task {
            // Not in the middle of drawing the message that took the last one.
            try? await Task.sleep(for: .milliseconds(600))
            preparing = false
            guard spare == nil else { return }
            let view = make()
            view.loadHTMLString("", baseURL: nil)
            spare = view
        }
    }

    private static func make() -> WKWebView {
        let config = WKWebViewConfiguration()
        config.websiteDataStore = .nonPersistent()
        config.defaultWebpagePreferences.allowsContentJavaScript = false
        config.preferences.javaScriptCanOpenWindowsAutomatically = false
        config.mediaTypesRequiringUserActionForPlayback = .all
        config.dataDetectorTypes = []
        return WKWebView(frame: .zero, configuration: config)
    }
}

/// Where the text will be: empty at first, quiet lines when it takes longer than a moment.
struct BodyPlaceholder: View {
    static let height: CGFloat = 72
    @State private var shown = false

    var body: some View {
        VStack(alignment: .leading, spacing: Gap.m) {
            ForEach([300, 260, 180], id: \.self) { width in
                Capsule().fill(Color(uiColor: .tertiarySystemFill)).frame(maxWidth: CGFloat(width)).frame(height: 10)
            }
        }
        .padding(.vertical, Gap.s)
        .frame(maxWidth: .infinity, minHeight: Self.height, alignment: .topLeading)
        .opacity(shown ? 1 : 0)
        .task {
            try? await Task.sleep(for: .milliseconds(500))
            shown = true
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text("Loading message…"))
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
    /// The link under the pointer (iPad), nil when it leaves.
    var hover: (LinkInfo?) -> Void = { _ in }
    /// A link whose text shows another domain was activated: ask before opening it.
    var check: (LinkInfo) -> Void = { _ in }
    /// Every web link asks first.
    var confirmLinks = false
    /// The first time the page says how tall it is: it is on screen.
    var ready: () -> Void = {}
    @Environment(\.colorScheme) private var colorScheme
    @Environment(\.openURL) private var openURL
    /// Dynamic Type: the message text follows the reading size the person chose.
    @Environment(\.dynamicTypeSize) private var typeSize

    func makeCoordinator() -> Coordinator { Coordinator(height: $height) }

    func makeUIView(context: Context) -> WKWebView {
        let view = MailWebViews.take()
        view.configuration.userContentController.add(context.coordinator, contentWorld: .defaultClient, name: "mc")
        view.navigationDelegate = context.coordinator
        view.uiDelegate = context.coordinator
        // Our own long-press menu (the real host); the page behind a link is never fetched.
        view.allowsLinkPreview = true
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
        context.coordinator.hover = hover
        context.coordinator.ready = ready
        context.coordinator.check = check
        context.coordinator.confirmLinks = confirmLinks
        context.coordinator.mismatched = EmailDocument.mismatchedLinks(in: html)
        // http, https and mailto only; everything else (file:, javascript:, custom schemes) is dropped.
        context.coordinator.open = { url in
            if let scheme = url.scheme?.lowercased(), ["http", "https", "mailto"].contains(scheme) { openURL(strip ? LinkCleaner.clean(url) : url) }
        }
        let fontSize = UIFontMetrics(forTextStyle: .body).scaledValue(for: 16)
        let key = "\(html.hashValue)|\(colorScheme == .dark)|\(appearance)|\(engineOrigin ?? "")|\(fontSize)|\(typeSize)"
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
            imageOrigin: engineOrigin,
            fontSize: Double(fontSize)))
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
        var hover: (LinkInfo?) -> Void = { _ in }
        var check: (LinkInfo) -> Void = { _ in }
        var ready: () -> Void = {}
        var confirmLinks = false
        /// Links whose text shows another domain (in case the page script didn't stop the tap).
        var mismatched: [String: String] = [:]

        init(height: Binding<CGFloat>) {
            _height = height
        }

        func userContentController(_ ucc: WKUserContentController, didReceive message: WKScriptMessage) {
            switch EmailDocument.ScriptMessage(message.body) {
            case .height(let cssHeight):
                let h = CGFloat(cssHeight)
                if h > 0, abs(h - height) >= 1 { height = min(h, 200_000) }
                if h > 0 { ready() }
            case .hover(let link, _): hover(link)
            case .openChecked(let link): check(link)
            case .unknown: break
            }
        }

        /// A tap on a link: ask first when its text shows another domain.
        func activate(_ url: URL) {
            let web = ["http", "https"].contains(url.scheme?.lowercased() ?? "")
            if confirmLinks, web {
                check(LinkInfo(url: url, shown: mismatched[url.absoluteString]))
            } else if let shown = mismatched[url.absoluteString] {
                check(LinkInfo(url: url, shown: shown))
            } else {
                open(url)
            }
        }

        func webView(_ webView: WKWebView, contextMenuConfigurationFor elementInfo: WKContextMenuElementInfo, completionHandler: @escaping (UIContextMenuConfiguration?) -> Void) {
            guard let url = elementInfo.linkURL else { return completionHandler(nil) }
            let web = ["http", "https"].contains(url.scheme?.lowercased() ?? "")
            let info = LinkInfo(url: url, shown: mismatched[url.absoluteString])
            let title = web ? info.host : url.absoluteString
            completionHandler(UIContextMenuConfiguration(identifier: nil, previewProvider: web && !confirmLinks ? { LinkPreviewController(link: info) } : nil) { [weak self] _ in
                var actions: [UIMenuElement] = []
                if let scheme = url.scheme?.lowercased(), ["http", "https", "mailto"].contains(scheme) {
                    actions.append(UIAction(title: String(localized: "Open"), image: UIImage(systemName: "safari")) { _ in
                        MainActor.assumeIsolated { self?.activate(url) }
                    })
                }
                actions.append(UIAction(title: String(localized: "Copy Link"), image: UIImage(systemName: "doc.on.doc")) { _ in
                    UIPasteboard.general.url = url
                })
                return UIMenu(title: title, children: actions)
            })
        }

        func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction) async -> WKNavigationActionPolicy {
            // The document itself (loadHTMLString → about:blank) is the only navigation allowed.
            if action.navigationType == .other, allowNextLoad, action.request.url?.absoluteString == "about:blank" {
                allowNextLoad = false
                return .allow
            }
            if action.navigationType == .linkActivated, let url = action.request.url { activate(url) }
            return .cancel
        }

        func webView(_ webView: WKWebView, createWebViewWith configuration: WKWebViewConfiguration, for action: WKNavigationAction, windowFeatures: WKWindowFeatures) -> WKWebView? {
            if let url = action.request.url { activate(url) }
            return nil
        }
    }
}
