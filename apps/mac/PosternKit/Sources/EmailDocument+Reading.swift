import Foundation

/// Reading depth on top of `EmailDocument`: folding quoted history, plain text with its quote
/// folded, and the link hover / mismatch bridge.
///
/// Quoted history folds without any page script: a hidden checkbox (`#mc-qc`) sits in front of
/// the mail (`#mc-body`), a `<label>` for it ("…") goes where the quote starts, and CSS hides
/// `[data-quote]` while the box is unticked. The web view's own height script (a
/// ResizeObserver) reports the new height when it opens.
extension EmailDocument {
    /// Accessible name of the "…" toggle.
    public static let showQuoteLabel = String(localized: "Show quoted text")

    static let quoteCSS =
        ".mc-qc{position:absolute;opacity:0;width:0;height:0;margin:0;pointer-events:none;}"
        + "#mc-qc:not(:checked)~#mc-body [data-quote],#mc-qc:not(:checked)~#mc-body [data-mc-rest]~*{display:none!important;}"
        + ".mc-quote-toggle{display:inline-block;margin:8px 0;padding:0 9px;border-radius:9px;background:rgba(128,128,128,.18);color:inherit;"
        + "font:700 13px/18px -apple-system,system-ui,sans-serif;letter-spacing:1px;cursor:pointer;-webkit-user-select:none;user-select:none;}"
        + ".mc-quote-toggle:hover{background:rgba(128,128,128,.3);}"
        + "#mc-qc:checked~#mc-body .mc-quote-toggle{opacity:.7;}"
        + "@media print{.mc-quote-toggle{display:none!important;}}"

    // MARK: Quoted history

    /// Puts the "…" toggle in front of the quoted history and wraps the mail so CSS can fold
    /// it. The Hub's `[data-quote]` wins; without it the client looks for the usual markers
    /// (Gmail, Apple Mail, Thunderbird, Outlook, "On … wrote:" / "Am … schrieb …:"). The mail
    /// is returned unchanged when there is no quote, or when the quote is all there is.
    public static func foldQuotes(_ html: String, label: String = showQuoteLabel) -> String {
        var marked = html
        var start = quoteMarker(in: marked)
        if start == nil, let found = detectQuote(in: marked) {
            marked = found.html
            start = quoteMarker(in: marked)
        }
        guard let start else { return html }
        // Nothing worth showing before the quote (a forward without a note): leave it open.
        if !hasVisibleText(String(marked[..<start.lowerBound])) { return html }
        let name = label.replacingOccurrences(of: "\"", with: "&quot;").replacingOccurrences(of: "<", with: "&lt;")
        let toggle = "<label for=\"mc-qc\" class=\"mc-quote-toggle\" role=\"button\" aria-label=\"\(name)\" title=\"\(name)\">…</label>"
        marked.insert(contentsOf: toggle, at: start.lowerBound)
        return "<input type=\"checkbox\" id=\"mc-qc\" class=\"mc-qc\" aria-hidden=\"true\" tabindex=\"-1\"><div id=\"mc-body\">\(marked)</div>"
    }

    /// Does the mail (or plain text turned into HTML) have quoted history the app can fold?
    public static func hasFoldableQuote(_ html: String) -> Bool {
        foldQuotes(html) != html
    }

    /// The opening tag that carries `data-quote`.
    static func quoteMarker(in html: String) -> Range<String.Index>? {
        html.firstRange(of: /<[a-zA-Z][a-zA-Z0-9]*\b[^>]*?\sdata-quote(?:\s*=\s*(?:"[^"]*"|'[^']*'|[^\s>]+))?(?=[\s\/>])[^>]*>/)
    }

    /// The client's own detection (the Hub sent no marker): marks the first quote start with
    /// `data-quote`, and with `data-mc-rest` when the quote is that element plus everything
    /// after it at the same level (Outlook, "On … wrote:" lines, Thunderbird's prefix).
    static func detectQuote(in html: String) -> (html: String, at: String.Index)? {
        typealias Finder = (String) -> (Range<String.Index>, rest: Bool)?
        let finders: [Finder] = [
            { s in s.firstRange(of: /<(?:div|blockquote)\b[^>]*\sclass\s*=\s*["'][^"']*\bgmail_quote\b[^"']*["'][^>]*>/.ignoresCase()).map { ($0, false) } },
            { s in s.firstRange(of: /<blockquote\b[^>]*\stype\s*=\s*["']?cite\b[^>]*>/.ignoresCase()).map { ($0, false) } },
            { s in s.firstRange(of: /<div\b[^>]*\sclass\s*=\s*["'][^"']*\bmoz-cite-prefix\b[^"']*["'][^>]*>/.ignoresCase()).map { ($0, true) } },
            { s in s.firstRange(of: /<div\b[^>]*\sid\s*=\s*["']?(?:appendonsend|divRplyFwdMsg)\b[^>]*>/.ignoresCase()).map { ($0, true) } },
            { s in
                // "On … wrote:" / "Am … schrieb …:" / "-----Original Message-----" as its own block.
                guard let m = s.firstMatch(of: /<(div|p)\b[^>]*>\s*(?:<(?:span|b|strong|i|em|font|br|a)\b[^>]*>\s*)*(?:On\s[^<]{1,300}?wrote|Am\s[^<]{1,300}?schrieb[^<]{0,150}?|Le\s[^<]{1,300}?a\s+écrit)\s*:\s*(?:<\/?[^>]+>\s*)*?<\/\1>/.ignoresCase())
                    ?? s.firstMatch(of: /<(div|p)\b[^>]*>\s*(?:<(?:span|b|strong|i|em|font|br)\b[^>]*>\s*)*-{3,}\s*(?:Original Message|Ursprüngliche Nachricht)\s*-{3,}/.ignoresCase())
                else { return nil }
                guard let open = s[m.range].firstRange(of: /<(div|p)\b[^>]*>/.ignoresCase()) else { return nil }
                return (open, true)
            },
        ]
        var best: (Range<String.Index>, Bool)?
        for f in finders {
            guard let hit = f(html) else { continue }
            if best == nil || hit.0.lowerBound < best!.0.lowerBound { best = (hit.0, hit.rest) }
        }
        guard let (range, rest) = best else { return nil }
        let tag = String(html[range])
        guard let nameEnd = tag.firstIndex(where: { $0 == " " || $0 == ">" || $0 == "\t" || $0 == "\n" || $0 == "/" }) else { return nil }
        let attrs = " data-quote=\"\"" + (rest ? " data-mc-rest=\"\"" : "")
        var newTag = tag
        newTag.insert(contentsOf: attrs, at: nameEnd)
        var out = html
        out.replaceSubrange(range, with: newTag)
        return (out, range.lowerBound)
    }

    /// Is there readable text in this piece of HTML (tags, styles and spaces don't count)?
    static func hasVisibleText(_ html: String) -> Bool {
        var s = html.replacing(/<(style|head|title)\b[^>]*>[\s\S]*?<\/\1>/.ignoresCase(), with: "")
        s = s.replacing(/<[^>]*>/, with: "")
        s = s.replacing(/&(?:nbsp|#160|#xa0|zwnj|#8203);/.ignoresCase(), with: "")
        return s.contains { !$0.isWhitespace && $0 != "\u{200B}" }
    }

    // MARK: Plain text

    /// Plain text as HTML, with web addresses as links, and the trailing quoted history (from
    /// the Hub's `quoteLine`, else the client's own look) marked so `build` folds it.
    public static func textAsHTML(_ text: String, quoteLine: Int?, detectQuote: Bool = true) -> String {
        let lines = text.components(separatedBy: "\n")
        let start = quoteLine ?? (detectQuote ? quoteStart(inText: text) : nil)
        guard let start, start > 0, start < lines.count else { return textAsHTML(text) }
        let before = lines[..<start].joined(separator: "\n").replacing(/\s+$/, with: "")
        let quoted = lines[start...].joined(separator: "\n")
        guard before.contains(where: { !$0.isWhitespace }) else { return textAsHTML(text) }
        return textAsHTML(before) + textAsHTML(quoted).replacingOccurrences(of: "<pre class=\"mc-text\"", with: "<pre data-quote=\"\" class=\"mc-text\"")
    }

    /// The first line of trailing quoted history in a text body: an "On … wrote:" /
    /// "Am … schrieb …:" line (also when it wraps onto a second line), an "Original Message"
    /// line, or the first `>` line. nil when there is none or nothing comes before it.
    public static func quoteStart(inText text: String) -> Int? {
        let lines = text.components(separatedBy: "\n")
        for (i, raw) in lines.enumerated() {
            let line = raw.trimmingCharacters(in: .whitespaces)
            let next = i + 1 < lines.count ? lines[i + 1].trimmingCharacters(in: .whitespaces) : ""
            let hit = line.hasPrefix(">") || isAttribution(line) || (!next.isEmpty && isAttribution(line + " " + next) && !isAttribution(next))
                || isOriginalMessage(line)
            guard hit else { continue }
            let before = lines[..<i].joined(separator: "\n")
            return before.contains(where: { !$0.isWhitespace }) ? i : nil
        }
        return nil
    }

    /// "On Tue, 3 Dec 2026 at 10:00, Ada <ada@x.test> wrote:", "Am 03.12.2026 um 10:00 schrieb Ada:".
    static func isAttribution(_ line: String) -> Bool {
        let l = line.lowercased()
        guard l.hasSuffix(":"), l.count < 400 else { return false }
        return (l.hasPrefix("on ") && l.contains("wrote")) || (l.hasPrefix("am ") && l.contains("schrieb")) || (l.hasPrefix("le ") && l.contains("écrit"))
    }

    static func isOriginalMessage(_ line: String) -> Bool {
        let l = line.lowercased()
        return l.hasPrefix("-----") && (l.contains("original message") || l.contains("ursprüngliche nachricht"))
    }

    /// The document content of a body and the look it gets: HTML as it is, text as text with
    /// its quote marked (also for "Show as plain text").
    public static func content(for body: MessageBody, plainText: Bool = false) -> (html: String, appearance: Appearance) {
        if !plainText, let html = body.html { return (html, appearance(of: html)) }
        return (textAsHTML(body.text ?? "", quoteLine: body.quoteLine), .themed)
    }

    /// Readable text of a body, for language detection: the text part, else the HTML without
    /// tags; quoted history left out where it is marked.
    public static func readableText(of body: MessageBody, limit: Int = 4000) -> String {
        if let text = body.text {
            let lines = text.components(separatedBy: "\n")
            let end = body.quoteLine ?? quoteStart(inText: text) ?? lines.count
            return String(lines.prefix(max(1, end)).joined(separator: "\n").prefix(limit))
        }
        var html = body.html ?? ""
        if let q = quoteMarker(in: html) {
            html = String(html[..<q.lowerBound])
        } else if let found = detectQuote(in: html) {
            html = String(found.html[..<found.at])
        }
        html = html.replacing(/<(style|head|title|script)\b[^>]*>[\s\S]*?<\/\1>/.ignoresCase(), with: " ")
        html = html.replacing(/<br\s*\/?>|<\/(?:p|div|li|tr|h\d)>/.ignoresCase(), with: "\n")
        html = html.replacing(/<[^>]*>/, with: " ")
        html = html.replacingOccurrences(of: "&nbsp;", with: " ").replacingOccurrences(of: "&amp;", with: "&")
            .replacingOccurrences(of: "&lt;", with: "<").replacingOccurrences(of: "&gt;", with: ">").replacingOccurrences(of: "&quot;", with: "\"")
        html = html.replacing(/[ \t]+/, with: " ").replacing(/\n\s*\n+/, with: "\n\n")
        return String(html.trimmingCharacters(in: .whitespacesAndNewlines).prefix(limit))
    }

    // MARK: Links

    /// What the app script in the mail view posts to the `mc` handler.
    public enum ScriptMessage: Sendable, Equatable {
        /// The content height in CSS pixels (a number).
        case height(Double)
        /// The pointer is over a link (nil: it left it). `{link: {href, host, shown, x, y, width, height}}`;
        /// the rectangle is in CSS pixels of the view.
        case hover(LinkInfo?, rect: CGRectValue?)
        /// A link whose text shows another domain was clicked; the click was stopped. Ask first.
        /// `{open: {href, host, shown}}`.
        case openChecked(LinkInfo)
        case unknown

        public init(_ body: Any) {
            if let n = body as? NSNumber, !(body is Bool) {
                self = .height(n.doubleValue)
                return
            }
            guard let dict = body as? [String: Any] else { self = .unknown; return }
            if dict.keys.contains("link") {
                let link = dict["link"] as? [String: Any]
                self = .hover(link.flatMap { LinkInfo(script: $0) }, rect: link.flatMap(CGRectValue.init(script:)))
            } else if let open = dict["open"] as? [String: Any], let info = LinkInfo(script: open) {
                self = .openChecked(info)
            } else {
                self = .unknown
            }
        }
    }

    /// A link's place in the view (CSS pixels), plain numbers so it stays platform-neutral.
    public struct CGRectValue: Sendable, Equatable {
        public var x, y, width, height: Double
        init?(script: [String: Any]) {
            guard let x = (script["x"] as? NSNumber)?.doubleValue, let y = (script["y"] as? NSNumber)?.doubleValue else { return nil }
            self.x = x
            self.y = y
            width = (script["width"] as? NSNumber)?.doubleValue ?? 0
            height = (script["height"] as? NSNumber)?.doubleValue ?? 0
        }
    }

    /// Links whose text shows another domain (`data-mismatch`), by absolute address → shown
    /// domain. The navigation delegate checks clicked addresses against it too, in case the
    /// app script didn't run.
    public static func mismatchedLinks(in html: String) -> [String: String] {
        var out: [String: String] = [:]
        for m in html.matches(of: /<a\b([^>]*)>/.ignoresCase()) {
            let attrs = String(m.output.1)
            guard let shown = attrValue(attrs, "data-mismatch"), !shown.isEmpty, let href = attrValue(attrs, "href") else { continue }
            let decoded = decodeEntities(href.trimmingCharacters(in: .whitespacesAndNewlines))
            guard let url = URL(string: decoded) else { continue }
            out[url.absoluteString] = decodeEntities(shown)
        }
        return out
    }

    static func decodeEntities(_ s: String) -> String {
        guard s.contains("&") else { return s }
        return s.replacingOccurrences(of: "&quot;", with: "\"").replacingOccurrences(of: "&#39;", with: "'").replacingOccurrences(of: "&lt;", with: "<")
            .replacingOccurrences(of: "&gt;", with: ">").replacingOccurrences(of: "&#x2F;", with: "/").replacingOccurrences(of: "&amp;", with: "&")
    }

    /// Hover and click handling for links, in the app's script world (page scripts stay off).
    static let linkScript = """
    (function(){
      function post(m){try{window.webkit.messageHandlers.mc.postMessage(m);}catch(e){}}
      function info(a){
        var href=a.getAttribute('href')||'';var u;
        try{u=new URL(href);}catch(e){return null;}
        if(u.protocol!=='http:'&&u.protocol!=='https:')return null;
        var r=a.getBoundingClientRect();
        return {href:u.href,host:(a.getAttribute('data-host')||u.host).toLowerCase(),shown:a.getAttribute('data-mismatch')||'',x:r.left,y:r.top,width:r.width,height:r.height};
      }
      function linkAt(t){while(t&&t.nodeType!==1)t=t.parentNode;return t&&t.closest?t.closest('a[href]'):null;}
      var cur=null;
      document.addEventListener('mouseover',function(e){
        var a=linkAt(e.target);if(a===cur)return;cur=a;post({link:a?info(a):null});
      },true);
      document.addEventListener('mouseout',function(e){
        if(!e.relatedTarget&&cur){cur=null;post({link:null});}
      },true);
      document.addEventListener('click',function(e){
        var a=linkAt(e.target);if(!a||!a.getAttribute('data-mismatch'))return;
        var i=info(a);if(!i)return;
        e.preventDefault();e.stopPropagation();post({open:i});
      },true);
    })();
    """
}
