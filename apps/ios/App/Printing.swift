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
        let messages = detail.messages.filter { !$0.isDraft && (message == nil || $0.id == message) }
        guard !messages.isEmpty else { return }
        let j = PrintJob()
        job = j
        Task {
            for m in messages {
                if case .loaded = detail.bodies[m.id] { continue }
                await detail.loadBody(m.id)
            }
            let html = document(subject: subject, messages: messages, bodies: detail.bodies)
            j.run(html: html, title: subject.isEmpty ? String(localized: "(no subject)") : subject,
                  base: model.engineOrigin.flatMap(URL.init(string:))) {
                job = nil
            }
        }
    }

    static func document(subject: String, messages: [Message], bodies: [ID: ThreadDetailStore.BodyLoad]) -> String {
        var out = """
        <!doctype html><html><head><meta charset="utf-8">
        <meta http-equiv="Content-Security-Policy" content="script-src 'none'">
        <style>
        body { font: 11pt -apple-system, Helvetica, sans-serif; color: #000; margin: 0; }
        h1 { font-size: 16pt; margin: 0 0 12pt; }
        .msg { border-top: 1px solid #bbb; padding-top: 10pt; margin-top: 14pt; page-break-inside: auto; }
        .head { font-size: 9.5pt; color: #333; margin-bottom: 10pt; }
        .head b { color: #000; }
        .text { white-space: pre-wrap; }
        img { max-width: 100%; height: auto; }
        table { max-width: 100%; }
        </style></head><body>
        """
        out += "<h1>\(escape(subject.isEmpty ? String(localized: "(no subject)") : subject))</h1>"
        for m in messages {
            out += "<div class=\"msg\"><div class=\"head\">"
            out += "<div><b>\(escape(String(localized: "From"))):</b> \(escape(line([m.from])))</div>"
            if !m.to.isEmpty { out += "<div><b>To:</b> \(escape(line(m.to)))</div>" }
            if !m.cc.isEmpty { out += "<div><b>Cc:</b> \(escape(line(m.cc)))</div>" }
            out += "<div><b>\(escape(String(localized: "Date"))):</b> \(escape(m.date.formatted(date: .complete, time: .shortened)))</div>"
            let files = m.attachments.filter { !$0.inline }.map(\.filename)
            if !files.isEmpty { out += "<div><b>\(escape(String(localized: "Attachments"))):</b> \(escape(files.joined(separator: ", ")))</div>" }
            out += "</div>"
            if case .loaded(let b) = bodies[m.id] {
                if let html = b.html, !html.isEmpty {
                    out += "<div>\(html)</div>"
                } else {
                    out += "<div class=\"text\">\(escape(b.text ?? m.snippet))</div>"
                }
            } else {
                out += "<div class=\"text\">\(escape(m.snippet))</div>"
            }
            out += "</div>"
        }
        return out + "</body></html>"
    }

    private static func line(_ addresses: [Address]) -> String {
        addresses.map { a in a.name.map { "\($0) <\(a.email)>" } ?? a.email }.joined(separator: ", ")
    }

    static func escape(_ s: String) -> String {
        s.replacingOccurrences(of: "&", with: "&amp;").replacingOccurrences(of: "<", with: "&lt;")
            .replacingOccurrences(of: ">", with: "&gt;").replacingOccurrences(of: "\"", with: "&quot;")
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
