import Foundation
import WebKit

/// The editing core of the signature editor on the Mac and on iPhone/iPad: a small rich-text
/// editor in a web view (contenteditable), so signatures keep exactly the HTML they are sent
/// with — text, links, lists and pictures — without a round trip through attributed strings.
///
/// Pictures stored on the Hub (`/api/v1/uploads/<id>`) are shown through the `postern-pic:`
/// scheme, which loads them with the app's credentials; `html` always has the Hub form.
@MainActor
public final class SignatureEditorController: NSObject {
    public enum Command: String, Sendable {
        case bold, italic, underline, insertUnorderedList, removeFormat
    }

    /// A picture file pasted or dropped into the editor.
    public struct DroppedFile: Sendable {
        public var data: Data
        public var filename: String
        public var contentType: String
    }

    public let webView: WKWebView
    /// The signature as HTML (Hub form), updated as the user types.
    public private(set) var html: String
    /// Whether a picture is selected (for a Remove Picture button).
    public private(set) var pictureSelected = false
    public var onChange: ((String) -> Void)?
    public var onFiles: (([DroppedFile]) -> Void)?
    public var onPictureSelection: ((Bool) -> Void)?
    /// The content's height in points (for a preview that sizes itself).
    public var onHeight: ((Double) -> Void)?

    private let loader: SignaturePictureLoader
    private var loaded = false
    private var pending: [String] = []

    /// - Parameters:
    ///   - pictures: pictures can be pasted or dropped in (signatures yes, templates no).
    ///   - fontSize: the body text size in points.
    ///   - loadPicture: the bytes of a Hub upload (APIClient.uploadData).
    ///   - editable: false shows the signature read-only (the composer's preview).
    ///   - paper: white paper with dark text in every appearance, as a recipient sees it (black
    ///     ink shows in dark mode).
    ///   - thumbnail: a small picture of the signature for a list (pictures kept low).
    public init(html: String, placeholder: String = "", pictures: Bool = true, editable: Bool = true, fontSize: Double,
                paper: Bool = false, thumbnail: Bool = false,
                loadPicture: @escaping @Sendable (ID) async throws -> Data) {
        self.html = html
        loader = SignaturePictureLoader(load: loadPicture)
        let config = WKWebViewConfiguration()
        config.setURLSchemeHandler(loader, forURLScheme: SignatureHTML.editorScheme)
        config.websiteDataStore = .nonPersistent()
        let ucc = WKUserContentController()
        config.userContentController = ucc
        webView = WKWebView(frame: .zero, configuration: config)
        super.init()
        ucc.add(WeakHandler(self), name: "editor")
        #if os(macOS)
        webView.setValue(false, forKey: "drawsBackground")
        #else
        webView.isOpaque = false
        webView.backgroundColor = .clear
        webView.scrollView.backgroundColor = .clear
        #endif
        webView.loadHTMLString(Self.page(html: SignatureHTML.toEditor(html), placeholder: placeholder, pictures: pictures, editable: editable, fontSize: fontSize,
                                         paper: paper, thumbnail: thumbnail),
                               baseURL: URL(string: "\(SignatureHTML.editorScheme):///"))
    }

    /// Replaces the content (Revert, another signature).
    public func load(_ html: String) {
        self.html = html
        run("setHTML(\(Self.jsString(SignatureHTML.toEditor(html))))")
    }

    public func exec(_ command: Command) {
        run("exec(\(Self.jsString(command.rawValue)))")
    }

    /// Links the selection to `url`, or inserts the address as a link when nothing is selected.
    public func link(_ url: String) {
        run("link(\(Self.jsString(url)))")
    }

    /// Inserts a signature picture (an `<img>` from SignatureHTML.pictureTag) at the caret.
    public func insertPicture(_ tag: String) {
        run("insertHTML(\(Self.jsString(SignatureHTML.toEditor(tag))))")
    }

    /// The same, above everything else (a drawn signature with the name below).
    public func insertPictureAtStart(_ tag: String) {
        run("insertFirst(\(Self.jsString(SignatureHTML.toEditor(tag))))")
    }

    public func removeSelectedPicture() {
        run("removePic()")
    }

    public func focus() {
        run("document.getElementById('ed').focus()")
    }

    private func run(_ js: String) {
        guard loaded else {
            pending.append(js)
            return
        }
        webView.evaluateJavaScript(js, completionHandler: nil)
    }

    fileprivate func received(_ body: Any) {
        guard let msg = body as? [String: Any], let kind = msg["kind"] as? String else { return }
        switch kind {
        case "ready":
            loaded = true
            let queued = pending
            pending = []
            for js in queued { webView.evaluateJavaScript(js, completionHandler: nil) }
        case "change":
            guard let inner = msg["html"] as? String else { return }
            let next = Self.normalized(SignatureHTML.fromEditor(inner))
            guard next != html else { return }
            html = next
            onChange?(next)
        case "height":
            if let h = msg["value"] as? Double { onHeight?(h) } else if let h = msg["value"] as? Int { onHeight?(Double(h)) }
        case "pic":
            pictureSelected = msg["selected"] as? Bool ?? false
            onPictureSelection?(pictureSelected)
        case "files":
            guard let list = msg["files"] as? [[String: Any]] else { return }
            let files: [DroppedFile] = list.compactMap { f in
                guard let b64 = f["b64"] as? String, let data = Data(base64Encoded: b64) else { return nil }
                return DroppedFile(data: data, filename: f["name"] as? String ?? "picture.png", contentType: f["type"] as? String ?? "image/png")
            }
            if !files.isEmpty { onFiles?(files) }
        default:
            break
        }
    }

    /// An editor left with only empty paragraphs or a lone <br> is no signature.
    static func normalized(_ html: String) -> String {
        SignatureHTML.isEmpty(html) ? "" : html.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    static func jsString(_ s: String) -> String {
        let data = (try? JSONSerialization.data(withJSONObject: [s])) ?? Data("[\"\"]".utf8)
        let arr = String(decoding: data, as: UTF8.self)
        return String(arr.dropFirst().dropLast())
    }

    static func page(html: String, placeholder: String, pictures: Bool, editable: Bool = true, fontSize: Double,
                     paper: Bool = false, thumbnail: Bool = false) -> String {
        let looks = (paper ? ":root { color-scheme: light; } html, body { background: #fff; } body { color: #151a24; }" : "")
            + (thumbnail ? " #ed { padding: 6px 8px; } #ed img { max-height: 40px; width: auto; }" : "")
        return """
        <!doctype html><html><head><meta charset="utf-8">
        <meta name="viewport" content="width=device-width,initial-scale=1">
        <meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src \(SignatureHTML.editorScheme): https: data:; style-src 'unsafe-inline'; script-src 'unsafe-inline'">
        <style>
        :root { color-scheme: light dark; }
        html, body { margin: 0; padding: 0; background: transparent; }
        body { font: \(Int(fontSize))px -apple-system, system-ui, sans-serif; color: CanvasText; -webkit-text-size-adjust: 100%; }
        #ed { min-height: \(editable ? "100vh" : "0"); box-sizing: border-box; padding: \(editable ? "8px 10px" : "0"); outline: none; word-wrap: break-word; }
        #ed:empty::before { content: attr(data-placeholder); color: GrayText; pointer-events: none; }
        #ed p { margin: 0; }
        #ed img { max-width: 100%; height: auto; vertical-align: bottom; border-radius: 2px; }
        #ed img.sel { outline: 2px solid -apple-system-control-accent; outline-offset: 2px; }
        a { color: LinkText; }
        \(looks)
        </style></head><body>
        <div id="ed" contenteditable="\(editable ? "true" : "false")" role="\(editable ? "textbox" : "group")" aria-multiline="true" data-placeholder="\(SignatureHTML.escapeAttr(placeholder))">\(html)</div>
        <script>
        const ed = document.getElementById('ed');
        const pictures = \(pictures ? "true" : "false");
        const post = (m) => window.webkit.messageHandlers.editor.postMessage(m);
        const clean = () => { if (ed.innerHTML === '<br>' || ed.innerHTML === '<p><br></p>') ed.innerHTML = ''; };
        const changed = () => { clean(); post({kind: 'change', html: ed.innerHTML}); };
        let selected = null;
        function select(img) {
          if (selected) selected.classList.remove('sel');
          selected = img;
          if (img) img.classList.add('sel');
          post({kind: 'pic', selected: !!img});
        }
        ed.addEventListener('input', () => { select(null); changed(); });
        ed.addEventListener('click', (e) => { select(e.target.tagName === 'IMG' ? e.target : null); });
        ed.addEventListener('keydown', (e) => {
          if (selected && (e.key === 'Backspace' || e.key === 'Delete')) { e.preventDefault(); removePic(); }
        });
        function setHTML(h) { ed.innerHTML = h; select(null); }
        function exec(c) { ed.focus(); document.execCommand(c, false, null); changed(); }
        function link(u) {
          ed.focus();
          const s = window.getSelection();
          if (s && !s.isCollapsed) document.execCommand('createLink', false, u);
          else { const a = document.createElement('a'); a.href = u; a.textContent = u.replace(/^mailto:/, ''); insertNode(a); }
          changed();
        }
        function insertNode(n) {
          const s = window.getSelection();
          if (!s || !s.rangeCount || !ed.contains(s.anchorNode)) { ed.appendChild(n); return; }
          const r = s.getRangeAt(0); r.deleteContents(); r.insertNode(n); r.setStartAfter(n); r.collapse(true);
          s.removeAllRanges(); s.addRange(r);
        }
        function insertHTML(h) {
          const t = document.createElement('template'); t.innerHTML = h;
          const s = window.getSelection();
          if (!s || !s.rangeCount || !ed.contains(s.anchorNode)) ed.appendChild(t.content);
          else { ed.focus(); document.execCommand('insertHTML', false, h); }
          changed();
        }
        function insertFirst(h) { ed.insertAdjacentHTML('afterbegin', h); changed(); }
        function removePic() {
          if (!selected) return;
          const p = selected.parentElement;
          selected.remove();
          if (p && p !== ed && p.tagName === 'P' && !p.textContent.trim() && !p.querySelector('img')) p.remove();
          select(null); changed();
        }
        async function takeFiles(list, e) {
          const files = [...(list || [])].filter((f) => f.type.startsWith('image/'));
          if (!files.length) return false;
          e.preventDefault();
          if (!pictures) return true;
          const out = [];
          for (const f of files) {
            const buf = new Uint8Array(await f.arrayBuffer());
            let bin = ''; for (let i = 0; i < buf.length; i += 0x8000) bin += String.fromCharCode.apply(null, buf.subarray(i, i + 0x8000));
            out.push({name: f.name || 'picture.png', type: f.type, b64: btoa(bin)});
          }
          post({kind: 'files', files: out});
          return true;
        }
        ed.addEventListener('paste', (e) => {
          const d = e.clipboardData;
          if (d && d.files && d.files.length && !d.types.includes('text/html')) takeFiles(d.files, e);
        });
        ed.addEventListener('drop', (e) => { if (e.dataTransfer) takeFiles(e.dataTransfer.files, e); });
        new ResizeObserver(() => post({kind: 'height', value: Math.ceil(ed.scrollHeight)})).observe(ed);
        post({kind: 'ready'});
        </script></body></html>
        """
    }
}

/// Forwards script messages without the web view keeping the controller alive.
private final class WeakHandler: NSObject, WKScriptMessageHandler {
    weak var target: SignatureEditorController?
    init(_ target: SignatureEditorController) { self.target = target }
    func userContentController(_ ucc: WKUserContentController, didReceive message: WKScriptMessage) {
        MainActor.assumeIsolated { target?.received(message.body) }
    }
}

/// Serves `postern-pic:///<upload id>` to web views from the Hub (authenticated by the app).
public final class SignaturePictureLoader: NSObject, WKURLSchemeHandler, @unchecked Sendable {
    private let load: @Sendable (ID) async throws -> Data
    private let lock = NSLock()
    private var cache: [ID: Data] = [:]
    private var stopped: Set<ObjectIdentifier> = []

    public init(load: @escaping @Sendable (ID) async throws -> Data) {
        self.load = load
    }

    public func webView(_ webView: WKWebView, start task: any WKURLSchemeTask) {
        guard let url = task.request.url, let id = SignatureHTML.uploadID(fromEditorURL: url) else {
            task.didFailWithError(URLError(.badURL))
            return
        }
        let key = ObjectIdentifier(task)
        let cached = lock.withLock { cache[id] }
        nonisolated(unsafe) let t = task
        Task { @MainActor in
            var data = cached
            if data == nil { data = try? await self.load(id) }
            let gone = self.lock.withLock { self.stopped.remove(key) != nil }
            if gone { return }
            guard let data else {
                t.didFailWithError(URLError(.fileDoesNotExist))
                return
            }
            self.lock.withLock { self.cache[id] = data }
            t.didReceive(URLResponse(url: url, mimeType: Self.mimeType(data), expectedContentLength: data.count, textEncodingName: nil))
            t.didReceive(data)
            t.didFinish()
        }
    }

    public func webView(_ webView: WKWebView, stop task: any WKURLSchemeTask) {
        _ = lock.withLock { stopped.insert(ObjectIdentifier(task)) }
    }

    static func mimeType(_ d: Data) -> String {
        let b = [UInt8](d.prefix(4))
        if b.starts(with: [0x89, 0x50, 0x4E, 0x47]) { return "image/png" }
        if b.starts(with: [0xFF, 0xD8]) { return "image/jpeg" }
        if b.starts(with: [0x47, 0x49, 0x46]) { return "image/gif" }
        return "application/octet-stream"
    }
}
