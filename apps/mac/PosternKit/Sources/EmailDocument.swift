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

        public init(html: String, appearance: Appearance, dark: Bool, textColor: String, backgroundColor: String, linkColor: String, imageOrigin: String?) {
            self.html = html
            self.appearance = appearance
            self.dark = dark
            self.textColor = textColor
            self.backgroundColor = backgroundColor
            self.linkColor = linkColor
            self.imageOrigin = imageOrigin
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
        return """
        <!doctype html><html><head><meta charset="utf-8">
        <meta http-equiv="Content-Security-Policy" content="\(csp(imageOrigin: o.imageOrigin))">
        <meta name="referrer" content="no-referrer">
        <meta name="color-scheme" content="\(darkThemed ? "dark" : "light")">
        <style>
        \(page)
        body{font-family:-apple-system,system-ui,"Helvetica Neue",sans-serif;font-size:14px;line-height:1.5;-webkit-text-size-adjust:100%;word-wrap:break-word;overflow-wrap:anywhere;padding:\(padding);}
        #mc-root{overflow:hidden;}
        img{max-width:100%!important;height:auto!important;box-sizing:border-box;}
        img:not([src]),img[src=""]{height:2.6em!important;max-height:2.6em;min-width:2.6em;border-radius:6px;background:rgba(128,128,128,.12);font-size:12px;color:rgba(128,128,128,.9);overflow:hidden;vertical-align:middle;}
        table{max-width:100%!important;}
        td,th{word-break:normal;}
        pre,code{white-space:pre-wrap;}
        blockquote{margin:0 0 0 .6em;padding-left:.8em;border-left:3px solid \(themed ? "rgba(128,128,128,.45)" : "#d0d0d0");color:inherit;}
        \(darkFix)
        a{color:\(link)\(darkThemed ? "!important" : "");}
        .mc-text{font:inherit;margin:0;white-space:pre-wrap;}
        </style></head><body><div id="mc-root">\(o.html)</div></body></html>
        """
    }

    /// Plain text as HTML, with web addresses as links.
    public static func textAsHTML(_ text: String) -> String {
        let escaped = text
            .replacingOccurrences(of: "&", with: "&amp;")
            .replacingOccurrences(of: "<", with: "&lt;")
            .replacingOccurrences(of: ">", with: "&gt;")
            .replacingOccurrences(of: "\"", with: "&quot;")
        let linked = escaped.replacing(/\bhttps?:\/\/[^\s<>"']*[^\s<>"'.,;:!?)\]]/) { m in
            "<a href=\"\(m.output)\">\(m.output)</a>"
        }
        return "<pre class=\"mc-text\">\(linked)</pre>"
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
    /// forbids them). Scales wide mail down to fit, reports the content height, and in dark mode
    /// resets text colours that would be unreadable on the dark pane.
    public static func measureScript(relight: Bool) -> String {
        """
        (function(){
          var root=document.getElementById('mc-root');
          if(!root||window.__mcReady)return;
          window.__mcReady=true;
          var last=-1,scale=1,timer=0;
          function post(h){try{window.webkit.messageHandlers.mc.postMessage(h);}catch(e){}}
          function fit(){
            var vw=document.documentElement.clientWidth||window.innerWidth;
            root.style.zoom='';scale=1;
            var sw=Math.max(root.scrollWidth,document.body.scrollWidth);
            if(sw>vw+4){scale=Math.max(0.4,vw/sw);root.style.zoom=String(scale);}
          }
          function measure(){
            timer=0;fit();
            var cs=getComputedStyle(document.body);
            var h=Math.ceil(root.offsetTop+root.scrollHeight*scale+parseFloat(cs.paddingBottom||'0')+2);
            if(Math.abs(h-last)<1)return;
            last=h;post(h);
          }
          function schedule(){if(!timer)timer=setTimeout(measure,50);}
          var imgs=document.images;
          for(var i=0;i<imgs.length;i++){imgs[i].addEventListener('load',schedule);imgs[i].addEventListener('error',schedule);}
          \(relight ? relightScript : "")
          measure();
          window.addEventListener('load',schedule);
          window.addEventListener('resize',schedule);
          if(window.ResizeObserver){try{new ResizeObserver(schedule).observe(root);}catch(e){}}
          setTimeout(schedule,300);setTimeout(schedule,1500);
        })();
        """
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
