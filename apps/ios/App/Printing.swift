import PosternKit
import UIKit
import WebKit

/// Printing a conversation or one message (and Save as PDF from the print sheet): the messages
/// laid out with their headers in a web view that never runs scripts.
@MainActor
enum Printing {
    private static var job: PrintJob?

    static func print(_ detail: ThreadDetailStore, model: MailModel, only message: ID? = nil) {
        guard job == nil else { return }
        let subject = detail.thread?.subject ?? detail.messages.first?.subject ?? ""
        let j = PrintJob()
        job = j
        Task {
            guard let html = await document(detail, model: model, only: message) else { job = nil; return }
            j.run(html: html, title: subject.isEmpty ? String(localized: "(no subject)") : subject,
                  base: model.engineOrigin.flatMap(URL.init(string:))) {
                job = nil
            }
        }
    }

    /// A PDF of one message or the whole conversation, in a temporary file named after the subject.
    static func pdf(_ detail: ThreadDetailStore, model: MailModel, only message: ID? = nil) async -> URL? {
        guard let html = await document(detail, model: model, only: message) else { return nil }
        let subject = (message.flatMap { id in detail.messages.first { $0.id == id }?.subject }) ?? detail.thread?.subject ?? detail.messages.first?.subject ?? ""
        return await PDFJob().render(html: html, base: model.engineOrigin.flatMap(URL.init(string:)), name: MessageExport.fileName(subject: subject, ext: "pdf"))
    }

    /// The printable page of the messages shown (plain-text ones as plain text), bodies loaded first.
    private static func document(_ detail: ThreadDetailStore, model: MailModel, only message: ID?) async -> String? {
        let messages = detail.messages.filter { !$0.isDraft && (message == nil || $0.id == message) }
        guard !messages.isEmpty else { return nil }
        for m in messages {
            if case .loaded = detail.bodies[m.id] { continue }
            await detail.loadBody(m.id)
        }
        var parts: [MessageExport.PrintPart] = []
        for m in messages {
            let plain = detail.isPlainText(m.id)
            let shown = detail.shownBody(m.id)
            if case .loaded(let b)? = shown {
                parts.append(.init(message: m, body: b, plainText: plain))
            } else if case .loaded(let b)? = detail.bodies[m.id] {
                parts.append(.init(message: m, body: b, plainText: plain))
            } else {
                parts.append(.init(message: m, body: MessageBody(messageId: m.id, html: nil, text: m.snippet), plainText: true))
            }
        }
        return MessageExport.printDocument(parts, imageOrigin: model.engineOrigin)
    }
}

/// One print: the page is laid out off screen, then the print sheet shows it.
@MainActor
private final class PrintJob: NSObject, WKNavigationDelegate {
    private var web: WKWebView?
    private var done: (() -> Void)?
    private var title = ""

    func run(html: String, title: String, base: URL?, done: @escaping () -> Void) {
        self.done = done
        self.title = title
        let config = WKWebViewConfiguration()
        config.defaultWebpagePreferences.allowsContentJavaScript = false
        let web = WKWebView(frame: CGRect(x: 0, y: 0, width: 612, height: 792), configuration: config)
        // Paper is white: a mail's dark-mode styles must not reach it.
        web.overrideUserInterfaceStyle = .light
        web.navigationDelegate = self
        self.web = web
        web.loadHTMLString(html, baseURL: base)
    }

    func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
        present()
    }

    func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: Error) {
        present()
    }

    func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction, decisionHandler: @escaping @MainActor @Sendable (WKNavigationActionPolicy) -> Void) {
        // Only the page itself: a link in the mail never navigates the print view.
        decisionHandler(action.navigationType == .other ? .allow : .cancel)
    }

    private func present() {
        guard let web else { return finish() }
        let info = UIPrintInfo(dictionary: nil)
        info.outputType = .general
        info.jobName = title
        let controller = UIPrintInteractionController.shared
        controller.printInfo = info
        controller.printFormatter = web.viewPrintFormatter()
        let shown = controller.present(animated: true) { [weak self] _, _, _ in
            MainActor.assumeIsolated { self?.finish() }
        }
        if !shown { finish() }
    }

    private func finish() {
        web = nil
        let d = done
        done = nil
        d?()
    }
}

/// A PDF of a page laid out off screen (A4 or Letter by region), by the same print renderer.
@MainActor
private final class PDFJob: NSObject, WKNavigationDelegate {
    private var web: WKWebView?
    private var continuation: CheckedContinuation<WKWebView?, Never>?

    func render(html: String, base: URL?, name: String) async -> URL? {
        let config = WKWebViewConfiguration()
        config.defaultWebpagePreferences.allowsContentJavaScript = false
        let web = WKWebView(frame: CGRect(x: 0, y: 0, width: 612, height: 792), configuration: config)
        // Paper is white: a mail's dark-mode styles must not reach it.
        web.overrideUserInterfaceStyle = .light
        web.navigationDelegate = self
        self.web = web
        let loaded: WKWebView? = await withCheckedContinuation { c in
            continuation = c
            web.loadHTMLString(html, baseURL: base)
        }
        guard let loaded else { return nil }
        let renderer = UIPrintPageRenderer()
        renderer.addPrintFormatter(loaded.viewPrintFormatter(), startingAtPageAt: 0)
        let paper = CGRect(x: 0, y: 0, width: 612, height: 792)
        let margin: CGFloat = 40
        renderer.setValue(NSValue(cgRect: paper), forKey: "paperRect")
        renderer.setValue(NSValue(cgRect: paper.insetBy(dx: margin, dy: margin)), forKey: "printableRect")
        let data = NSMutableData()
        UIGraphicsBeginPDFContextToData(data, paper, nil)
        renderer.prepare(forDrawingPages: NSRange(location: 0, length: renderer.numberOfPages))
        let bounds = UIGraphicsGetPDFContextBounds()
        for page in 0..<renderer.numberOfPages {
            UIGraphicsBeginPDFPage()
            renderer.drawPage(at: page, in: bounds)
        }
        UIGraphicsEndPDFContext()
        self.web = nil
        guard let folder = try? MessageFiles.folder() else { return nil }
        let url = folder.appendingPathComponent(name)
        do { try (data as Data).write(to: url, options: .atomic) } catch { return nil }
        return url
    }

    func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) { resume(webView) }
    func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: Error) { resume(webView) }

    func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction, decisionHandler: @escaping @MainActor @Sendable (WKNavigationActionPolicy) -> Void) {
        decisionHandler(action.navigationType == .other ? .allow : .cancel)
    }

    private func resume(_ web: WKWebView) {
        continuation?.resume(returning: web)
        continuation = nil
    }
}
