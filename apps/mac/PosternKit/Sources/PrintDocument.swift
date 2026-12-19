import Foundation

/// The page "Print Conversation…" prints: every message in full (its own HTML, pictures from the
/// engine only), each in its own shadow root so one mail's styles can't restyle the others.
public enum PrintDocument {
    public struct Part: Sendable {
        public var from: String
        public var date: String
        public var to: String
        /// The message's HTML, or nil with `text`.
        public var html: String?
        public var text: String?

        public init(from: String, date: String, to: String, html: String?, text: String?) {
            self.from = from
            self.date = date
            self.to = to
            self.html = html
            self.text = text
        }
    }

    public static func conversation(subject: String, parts: [Part], imageOrigin: String?, toLabel: String = "To:") -> String {
        func esc(_ s: String) -> String {
            s.replacingOccurrences(of: "&", with: "&amp;").replacingOccurrences(of: "<", with: "&lt;")
                .replacingOccurrences(of: ">", with: "&gt;").replacingOccurrences(of: "\"", with: "&quot;")
        }
        var out = """
        <!doctype html><html><head><meta charset="utf-8">
        <meta http-equiv="Content-Security-Policy" content="\(EmailDocument.csp(imageOrigin: imageOrigin))">
        <title>\(esc(subject))</title><style>
        html,body{margin:0;padding:0;background:#fff;color:#000;}
        body{font:12px -apple-system,Helvetica,sans-serif;}
        h1{font-size:18px;margin:0 0 12px;}
        .m{border-top:1px solid #bbb;padding:10px 0 14px;break-inside:auto;}
        .h{color:#444;margin-bottom:8px;line-height:1.45;} .h b{color:#000;}
        </style></head><body><h1>\(esc(subject))</h1>
        """
        let sheet = "<style>:host{display:block;} img{max-width:100%!important;height:auto!important;} table{max-width:100%!important;} pre{white-space:pre-wrap;font:inherit;margin:0;} .mc-text{white-space:pre-wrap;}</style>"
        for p in parts {
            out += "<section class=\"m\"><div class=\"h\"><b>\(esc(p.from))</b><br>\(esc(p.date))"
            if !p.to.isEmpty { out += "<br>\(esc(toLabel)) \(esc(p.to))" }
            out += "</div><div><template shadowrootmode=\"open\">\(sheet)"
            if let h = p.html {
                out += imageOrigin.map { EmailDocument.absolutizeAPIURLs(h, origin: $0) } ?? h
            } else {
                out += EmailDocument.textAsHTML(p.text ?? "")
            }
            out += "</template></div></section>"
        }
        return out + "</body></html>"
    }
}
