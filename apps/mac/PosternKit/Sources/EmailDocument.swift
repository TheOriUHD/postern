import Foundation

/// Wraps message HTML (already cleaned by the engine's allow-list sanitiser) in a document for
/// a WKWebView, as apps/mobile/src/lib/emailDocument.ts does on the phone:
/// - a Content Security Policy that forbids every script, form, frame and fetch except images
///   from `data:` and the engine's own signed API links;
/// - base styles that follow the system font and shrink wide tables and images to fit.
/// Page JavaScript is also switched off in the web view (see docs/dev/mail-rendering-security.md).
public enum EmailDocument {
    /// themed: simple mail in the window's colours. sheet: designed mail on its own light page.
    /// sheetDarkened: designed mail turned dark (colours inverted, pictures kept as they are).
    public enum Appearance: Sendable, Hashable { case themed, sheet, sheetDarkened }

    public struct Options: Sendable {
        public var html: String
        public var appearance: Appearance
        public var dark: Bool
        /// CSS colours of the pane behind the mail ("themed" mail takes them).
        public var textColor: String
        public var backgroundColor: String
        public var linkColor: String
        /// Origin of the engine ("http://127.0.0.1:PORT"); images may come from it. nil: data: only.
        public var imageOrigin: String?
        /// Body text size in CSS pixels before `textScale` (iOS passes the Dynamic Type body size).
        public var fontSize: Double
        /// Text zoom (⌘+ / ⌘−): 1 is normal. Scales the body text; mail that fixes its own sizes
        /// keeps them (the Mac app zooms the whole page with `WKWebView.pageZoom` for that).
        public var textScale: Double
        /// Fold the trailing quoted history behind a "…" toggle (`[data-quote]` from the Hub, or
        /// the client's own detection when the Hub sent no marker).
        public var foldQuotes: Bool

        public init(html: String, appearance: Appearance, dark: Bool, textColor: String, backgroundColor: String, linkColor: String, imageOrigin: String?,
                    fontSize: Double = 14, textScale: Double = 1, foldQuotes: Bool = true) {
            self.html = html
            self.appearance = appearance
            self.dark = dark
            self.textColor = textColor
            self.backgroundColor = backgroundColor
            self.linkColor = linkColor
            self.imageOrigin = imageOrigin
            self.fontSize = fontSize
            self.textScale = textScale
            self.foldQuotes = foldQuotes
        }
    }

    public static func csp(imageOrigin: String?) -> String {
        let img = (["data:"] + (imageOrigin.map { [$0] } ?? [])).joined(separator: " ")
        return [
            "default-src 'none'",
            "img-src \(img)",
            "style-src 'unsafe-inline'",
            "font-src data:",
            "script-src 'none'",
            "object-src 'none'",
            "form-action 'none'",
            "frame-src 'none'",
            "base-uri 'none'",
        ].joined(separator: "; ")
    }

    public static func build(_ o: Options) -> String {
        let themed = o.appearance == .themed
        let darkThemed = themed && o.dark
        let page: String
        switch o.appearance {
        case .themed:
            page = "html,body{margin:0;padding:0;background:\(o.backgroundColor);color:\(o.textColor);}"
        case .sheet:
            // In dark mode the light page is dimmed a little so it doesn't glare.
            page = "html,body{margin:0;padding:0;background:#FFFFFF;color:#111111;}" + (o.dark ? "html{filter:brightness(0.92);}" : "")
        case .sheetDarkened:
            page = "html,body{margin:0;padding:0;background:#EAEAEA;color:#111111;}html{filter:invert(1) hue-rotate(180deg);}"
                + "img,picture,video,svg,[background],[style*='background-image']{filter:invert(1) hue-rotate(180deg);}"
        }
        let darkFix = darkThemed ? "html,body{color:\(o.textColor)!important;}body *{background-color:transparent!important;}" : ""
        let link = themed ? o.linkColor : "#1a5fd6"
        let padding = themed ? "0" : "16px"
        let size = max(6, min(96, o.fontSize * max(0.5, min(3, o.textScale))))
        let sizeCSS = size == size.rounded() ? String(Int(size)) : String(format: "%.2f", size)
        let content = tidyBlockedImages(o.html)
        let folded = o.foldQuotes ? foldQuotes(content) : content
        return """
        <!doctype html><html><head><meta charset="utf-8">
        <meta http-equiv="Content-Security-Policy" content="\(csp(imageOrigin: o.imageOrigin))">
        <meta name="referrer" content="no-referrer">
        <meta name="color-scheme" content="\(darkThemed ? "dark" : "light")">
        <style>
        \(page)
        body{font-family:-apple-system,system-ui,"Helvetica Neue",sans-serif;font-size:\(sizeCSS)px;line-height:1.5;-webkit-text-size-adjust:100%;word-wrap:break-word;overflow-wrap:anywhere;padding:\(padding);}
        #mc-root{overflow:hidden;}
        img{max-width:100%!important;height:auto!important;box-sizing:border-box;}
        \(placeholderCSS)
        table{max-width:100%!important;}
        td,th{word-break:normal;}
        :is(th,td):where(.mc-heading){overflow-wrap:break-word;}
        pre,code{white-space:pre-wrap;}
        blockquote{margin:0 0 0 .6em;padding-left:.8em;border-left:3px solid \(themed ? "rgba(128,128,128,.45)" : "#d0d0d0");color:inherit;}
        \(darkFix)
        a{color:\(link)\(darkThemed ? "!important" : "");}
        .mc-text{font:inherit;margin:0;white-space:pre-wrap;}
        \(quoteCSS)
        </style></head><body><div id="mc-root">\(folded)</div></body></html>
        """
    }

    /// What a picture that is not shown says (its description follows).
    public static let imageOffLabel = String(localized: "Image not loaded")

    /// A picture that is not shown (blocked, or it could not be loaded): a quiet box of its size
    /// with its description, as in the web app and on the phone, instead of WebKit's broken-image
    /// frame. The box never grows past the text column, and a huge declared height is capped.
    static let placeholderCSS =
        ".mc-img-off{display:inline-flex;align-items:center;justify-content:center;box-sizing:border-box;min-width:24px;min-height:24px;max-width:100%!important;max-height:160px;"
        + "padding:2px 8px;overflow:hidden;vertical-align:middle;border-radius:6px;border:1px dashed rgba(128,128,128,.45);background:rgba(128,128,128,.07);"
        + "color:#8a8d96;font:500 12px/1.3 -apple-system,system-ui,sans-serif;text-align:center;text-decoration:none;}"

    /// An `<img>` without a source (pictures are off, or the engine could not fetch this one)
    /// becomes a `.mc-img-off` box of the same size with the picture's description in it.
    /// Spacer pictures (1×1) and pictures that say nothing about themselves are removed.
    /// Port of packages/core `tidyBlockedImages`.
    public static func tidyBlockedImages(_ html: String, label: String = imageOffLabel) -> String {
        guard html.range(of: "<img", options: .caseInsensitive) != nil else { return html }
        return html.replacing(/<img\b([^>]*)>/.ignoresCase()) { m -> String in
            var attrs = String(m.output.1)
            if attrs.hasSuffix("/") { attrs.removeLast() }
            if !(attrValue(attrs, "src") ?? "").trimmingCharacters(in: .whitespaces).isEmpty { return String(m.output.0) }
            let alt = (attrValue(attrs, "alt") ?? "").trimmingCharacters(in: .whitespaces)
            let w = cssSize(attrValue(attrs, "width")), h = cssSize(attrValue(attrs, "height"))
            let tiny = (w?.px ?? 99) <= 2 || (h?.px ?? 99) <= 2
            if tiny || (alt.isEmpty && w == nil && h == nil) { return "" }
            let style = [w.map { "width:\($0.css)" }, h.map { "height:\($0.css)" }, attrValue(attrs, "style")]
                .compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: ";")
            func quoted(_ x: String) -> String { x.replacingOccurrences(of: "\"", with: "&quot;").replacingOccurrences(of: "<", with: "&lt;") }
            let name = quoted(alt.isEmpty ? label : "\(label): \(alt)")
            let styleAttr = style.isEmpty ? "" : " style=\"\(quoted(style))\""
            return "<span class=\"mc-img-off\" role=\"img\" aria-label=\"\(name)\"\(styleAttr)>\(alt.replacingOccurrences(of: "<", with: "&lt;"))</span>"
        }
    }

    static func attrValue(_ attrs: String, _ name: String) -> String? {
        let pattern = "(?:^|\\s)\(name)\\s*=\\s*(?:\"([^\"]*)\"|'([^']*)'|([^\\s\"'>]+))"
        guard let re = try? NSRegularExpression(pattern: pattern, options: [.caseInsensitive]),
              let m = re.firstMatch(in: attrs, range: NSRange(attrs.startIndex..., in: attrs)) else { return nil }
        for i in 1...3 {
            if let r = Range(m.range(at: i), in: attrs) { return String(attrs[r]) }
        }
        return ""
    }

    static func cssSize(_ raw: String?) -> (css: String, px: Double?)? {
        guard let raw, let m = raw.wholeMatch(of: /\s*([0-9]+(?:\.[0-9]+)?)\s*(%|px)?\s*/), let n = Double(m.output.1) else { return nil }
        let num = n == n.rounded() ? String(Int(n)) : String(n)
        return m.output.2 == "%" ? ("\(num)%", nil) : ("\(num)px", n)
    }

    /// Plain text as HTML, with web addresses as links.
    public static func textAsHTML(_ text: String) -> String {
        func esc(_ s: String) -> String {
            s.replacingOccurrences(of: "&", with: "&amp;")
                .replacingOccurrences(of: "<", with: "&lt;")
                .replacingOccurrences(of: ">", with: "&gt;")
                .replacingOccurrences(of: "\"", with: "&quot;")
        }
        let linked = TextLinks.pieces(in: text).map { p in
            p.href.map { "<a href=\"\(esc($0))\">\(esc(p.text))</a>" } ?? esc(p.text)
        }.joined()
        return "<pre class=\"mc-text\" dir=\"auto\">\(linked)</pre>"
    }

    /// Message HTML refers to images by signed links relative to the API ("/api/v1/proxy/image?…",
    /// "/api/v1/attachments/…?exp=…&sig=…"). They need no session, so the web view loads them
    /// itself once they are absolute. Links to an older engine port are pointed at the current one.
    public static func absolutizeAPIURLs(_ html: String, origin: String) -> String {
        var out = html.replacing(/((?:\s(?:src|background|poster))\s*=\s*["'])\/api\//.ignoresCase()) { m in "\(m.output.1)\(origin)/api/" }
        out = out.replacing(/(url\(\s*["']?)\/api\//.ignoresCase()) { m in "\(m.output.1)\(origin)/api/" }
        out = out.replacing(/https?:\/\/(?:127\.0\.0\.1|localhost|\[::1\]):\d+\/api\//.ignoresCase()) { _ in "\(origin)/api/" }
        return out
    }

    // MARK: Does the mail bring its own look?

    /// "themed" for mail without its own backgrounds or fixed-width layout (it then takes the
    /// pane's colours, dark mode included); anything designed is a "sheet" kept on white.
    public static func appearance(of html: String) -> Appearance {
        if html.contains(/<table[^>]+width\s*=\s*["']?\d{3}/.ignoresCase()) { return .sheet }
        if html.contains(/\bbackground\s*=\s*["']?\s*\S/.ignoresCase()) || html.contains(/background(?:-image)?\s*:[^;"'}]*url\(/.ignoresCase()) { return .sheet }
        var seen = 0
        for m in html.matches(of: /\bbgcolor\s*=\s*["']?\s*([^"'\s>]+)/.ignoresCase()) {
            seen += 1
            if seen > 400 || !isPlainBackground(String(m.output.1)) { return .sheet }
        }
        for m in html.matches(of: /background(?:-color)?\s*:\s*([^;"'}]+)/.ignoresCase()) {
            seen += 1
            if seen > 400 || !isPlainBackground(String(m.output.1)) { return .sheet }
        }
        return .themed
    }

    static func isPlainBackground(_ value: String) -> Bool {
        let v = value.replacing(/!important/.ignoresCase(), with: "").trimmingCharacters(in: .whitespaces)
        let first = v.split(separator: " ").first.map(String.init) ?? ""
        return first.wholeMatch(of: /(?:#fff(?:fff)?|white|transparent|none|inherit|initial|unset|window|rgba?\(\s*255\s*,\s*255\s*,\s*255\s*(?:,\s*[\d.]+\s*)?\)|rgba\([^)]*,\s*0(?:\.0+)?\s*\))/.ignoresCase()) != nil
    }

    // MARK: App-side script

    /// Runs in the app's own script world (never the page's: page scripts are off and the CSP
    /// forbids them). Scales wide mail down to fit, reports the content height, in dark mode
    /// resets text colours that would be unreadable on the dark pane, and reports links under
    /// the pointer and clicks on mismatched links (`ScriptMessage`).
    public static func measureScript(relight: Bool) -> String {
        """
        (function(){
          var root=document.getElementById('mc-root');
          if(!root||window.__mcReady)return;
          window.__mcReady=true;
          var last=-1,scale=1,timer=0;
          var headings=Array.from(root.querySelectorAll('th,thead>tr>td')),headingWidth=0;
          function post(h){try{window.webkit.messageHandlers.mc.postMessage(h);}catch(e){}}
          // The mail's own background, when one covers its whole width: the page's margin would
          // only draw a frame around it. White doesn't count (its text may rely on the margin).
          function ownBackground(){
            var el=root,w=root.clientWidth;
            for(var d=0;d<8;d++){
              var kids=Array.prototype.filter.call(el.children,function(k){return k.offsetWidth>0&&k.offsetHeight>0;});
              if(!kids.length)return '';
              var k=kids.reduce(function(a,b){return b.offsetHeight>a.offsetHeight?b:a;});
              if(k.offsetWidth<w-2||k.offsetHeight<el.offsetHeight*0.9)return '';
              var c=getComputedStyle(k).backgroundColor,n=(c.match(/[\\d.]+/g)||[]).map(Number);
              if(n.length>=3&&(n.length<4||n[3]===1)&&!(n[0]>=254&&n[1]>=254&&n[2]>=254))return c;
              el=k;
            }
            return '';
          }
          var margin=parseFloat(getComputedStyle(document.body).paddingLeft)>0;
          // Keep whole words only for inline labels. Layout boxes such as flex and grid
          // can clip their text without overflowing the heading or the box itself.
          function isLabel(cell){
            if(getComputedStyle(cell).display!=='table-cell')return false;
            return Array.prototype.every.call(cell.getElementsByTagName('*'),el=>{
              if(el.matches('img,.mc-img-off'))return !el.hasAttribute('width')&&!el.style.width;
              return getComputedStyle(el).display==='inline';
            });
          }
          function overflows(box){
            if(!box.clientWidth)return false;
            if(box.scrollWidth>box.clientWidth+1)return true;
            // A float can extend past the start edge without increasing scrollWidth.
            if(box===root)return false;
            var parent=box.parentElement;
            while(parent&&parent!==root&&!parent.clientWidth)parent=parent.parentElement;
            if(!parent)return false;
            var rect=box.getBoundingClientRect(),bounds=parent.getBoundingClientRect();
            return rect.left<bounds.left-1||rect.right>bounds.right+1;
          }
          function headingOverflows(cell){
            // A link can overflow just its heading, or a nested table can spill out of
            // an enclosing column, even when the message as a whole fits.
            for(var box=cell;box;box=box.parentElement){
              if(overflows(box))return true;
              if(box===root)break;
            }
            return Array.prototype.some.call(cell.getElementsByClassName('mc-img-off'),overflows);
          }
          function fit(){
            root.style.zoom='';scale=1;
            if(margin){
              document.body.style.padding='';document.body.style.backgroundColor='';document.documentElement.style.backgroundColor='';
              var own=ownBackground();
              if(own){document.body.style.padding='0';document.body.style.backgroundColor=own;document.documentElement.style.backgroundColor=own;}
            }
            // Against the room inside the page's margins: #mc-root clips what sticks out.
            var vw=root.clientWidth||document.documentElement.clientWidth||window.innerWidth;
            // Mail can change its layout at a breakpoint. Read styles before changing classes.
            if(vw!==headingWidth){
              var labels=headings.map(isLabel);
              headings.forEach((c,i)=>c.classList.toggle('mc-heading',labels[i]));
              headingWidth=vw;
            }
            // Wrap wide headings first so short labels beside them can stay intact.
            // Batch the reads before changing the layout, then check what still overflows.
            var crowded=headings.filter(c=>c.classList.contains('mc-heading')&&headingOverflows(c));
            crowded.filter(c=>c.offsetWidth>vw/2).forEach(c=>c.classList.remove('mc-heading'));
            crowded.filter(headingOverflows).forEach(c=>c.classList.remove('mc-heading'));
            var sw=root.scrollWidth;
            if(sw>vw+1){scale=Math.max(0.4,vw/sw);root.style.zoom=String(scale);}
          }
          function measure(){
            timer=0;fit();
            var cs=getComputedStyle(document.body);
            var h=Math.ceil(root.offsetTop+root.scrollHeight*scale+parseFloat(cs.paddingBottom||'0')+2);
            if(Math.abs(h-last)<1)return;
            last=h;post(h);
          }
          function schedule(){if(!timer)timer=setTimeout(measure,50);}
          function size(v){return /%$/.test(v)?v:parseFloat(v)+'px';}
          function off(img){
            var p=img.parentNode;if(!p)return;
            var w=img.getAttribute('width')||'',h=img.getAttribute('height')||'';
            if(parseFloat(w)<=2||parseFloat(h)<=2){p.removeChild(img);schedule();return;}
            var alt=(img.getAttribute('alt')||'').trim();
            var box=document.createElement('span');
            box.className='mc-img-off';
            box.setAttribute('role','img');
            box.setAttribute('aria-label',alt?\(jsString(imageOffLabel))+': '+alt:\(jsString(imageOffLabel)));
            box.setAttribute('style',(parseFloat(w)?'width:'+size(w)+';':'')+(parseFloat(h)?'height:'+size(h)+';':'')+(img.getAttribute('style')||''));
            box.textContent=alt;
            p.replaceChild(box,img);
            schedule();
          }
          var imgs=Array.prototype.slice.call(document.images);
          for(var i=0;i<imgs.length;i++){(function(img){
            img.addEventListener('load',schedule);
            img.addEventListener('error',function(){off(img);});
            if(img.complete&&img.naturalWidth===0&&img.getAttribute('src'))off(img);
          })(imgs[i]);}
          \(relight ? relightScript : "")
          \(linkScript)
          measure();
          window.addEventListener('load',schedule);
          window.addEventListener('resize',schedule);
          if(window.ResizeObserver){try{new ResizeObserver(schedule).observe(root);}catch(e){}}
          setTimeout(schedule,300);setTimeout(schedule,1500);
        })();
        """
    }

    static func jsString(_ s: String) -> String {
        let data = try? JSONSerialization.data(withJSONObject: [s])
        let arr = data.map { String(decoding: $0, as: UTF8.self) } ?? "[\"\"]"
        return String(arr.dropFirst().dropLast())
    }

    static let relightScript = """
    (function(){
      function lin(c){c=c/255;return c<=0.03928?c/12.92:Math.pow((c+0.055)/1.055,2.4);}
      var all=root.getElementsByTagName('*');
      var n=Math.min(all.length,4000);
      for(var k=0;k<n;k++){
        var el=all[k];
        if(el.tagName==='A')continue;
        var m=/rgba?\\((\\d+),\\s*(\\d+),\\s*(\\d+)/.exec(getComputedStyle(el).color||'');
        if(!m)continue;
        var L=0.2126*lin(+m[1])+0.7152*lin(+m[2])+0.0722*lin(+m[3]);
        if((L+0.05)/0.061<3)el.style.setProperty('color','inherit','important');
      }
    })();
    """
}
