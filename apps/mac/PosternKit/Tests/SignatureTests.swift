import Foundation
import Testing
@testable import PosternKit

@Suite struct SignatureTests {
    private func identity(_ json: String) throws -> Identity {
        try APIJSON.decoder().decode(Identity.self, from: Data(json.utf8))
    }

    @Test func olderHubOneSignatureForBoth() throws {
        let i = try identity(#"{"id":"idn_1","mailboxId":"mbx_1","email":"a@b.test","name":"A","signatureHtml":"<p>A</p>","isDefault":true,"sortOrder":0}"#)
        #expect(i.signatureSet.signatures.count == 1)
        #expect(i.signatureHTML(for: nil) == "<p>A</p>")
        #expect(i.signatureHTML(for: .reply) == "<p>A</p>")
        #expect(i.signatureSet.placement == .above)
    }

    @Test func newAndReplySignatures() throws {
        let i = try identity(#"""
        {"id":"idn_1","mailboxId":"mbx_1","email":"a@b.test","name":"A","signatureHtml":"<p>Long</p>","isDefault":true,"sortOrder":0,
         "signatures":[{"id":"sig_long","name":"Long","html":"<p>Long</p>"},{"id":"sig_short","name":"Short","html":"<p>– A.</p>"}],
         "signatureNewId":"sig_long","signatureReplyId":"sig_short","signatureReplyHtml":"<p>– A.</p>","signaturePlacement":"below"}
        """#)
        #expect(i.signatureHTML(for: nil) == "<p>Long</p>")
        #expect(i.signatureHTML(for: .forward) == "<p>– A.</p>")
        #expect(i.signatureSet.placement == .below)
        // Round trip (the identity is cached as JSON).
        let again = try APIJSON.decoder().decode(Identity.self, from: try JSONEncoder().encode(i))
        #expect(again.signatureSet == i.signatureSet)
        let none = try identity(#"{"id":"idn_1","mailboxId":"mbx_1","email":"a@b.test","name":"A","signatureHtml":"","isDefault":true,"sortOrder":0,"signatures":[],"signatureNewId":"","signatureReplyId":"gone"}"#)
        #expect(none.signatureHTML(for: .reply) == "")
        #expect(none.signatureSet.replyId == "")
    }

    @Test func pictureTagsAndEditorURLs() throws {
        let up = Upload(id: "upl_01abc", filename: "Logo.png", contentType: "image/png", size: 10, contentId: "upl_01abc@postern", width: 120, height: 40)
        let tag = SignatureHTML.pictureTag(up, alt: #"ACME "logo" <b>"#)
        #expect(tag == #"<p><img src="/api/v1/uploads/upl_01abc" width="120" height="40" alt="ACME &quot;logo&quot; &lt;b&gt;"></p>"#)
        #expect(SignatureHTML.altText(kind: .picture, filename: "Logo.png") == "Logo")
        let html = "<p>A</p>" + tag + #"<img src="/api/v1/uploads/upl_01abc"><img src="https://x.test/a.png">"#
        #expect(SignatureHTML.pictureIDs(in: html) == ["upl_01abc"])
        let editor = SignatureHTML.toEditor(html)
        #expect(editor.contains(#"src="postern-pic:///upl_01abc""#))
        #expect(editor.contains("https://x.test/a.png"))
        #expect(SignatureHTML.fromEditor(editor) == html)
        #expect(SignatureHTML.uploadID(fromEditorURL: URL(string: "postern-pic:///upl_01abc")!) == "upl_01abc")
        #expect(SignatureHTML.uploadID(fromEditorURL: URL(string: "postern-pic:///../etc")!) == nil)
        #expect(SignatureHTML.plainText(#"<p>Alice</p><p><img src="x" alt="Handwritten signature"></p>"#) == "Alice\n[Handwritten signature]")
        #expect(!SignatureHTML.isEmpty(#"<p><img src="/api/v1/uploads/upl_1"></p>"#))
        #expect(SignatureHTML.isEmpty("<p> </p>"))
    }

    @Test func uploadDecodesDisplaySize() throws {
        let up = try APIJSON.decoder().decode(Upload.self, from: Data(#"{"id":"upl_1","filename":"s.png","contentType":"image/png","size":5,"contentId":"c","width":300,"height":80}"#.utf8))
        #expect(up.width == 300 && up.height == 80)
    }

    @Test func draftWithSignatureBelowTheQuote() {
        let quote = #"<div class="mc-quote"><div class="mc-attribution">Carol wrote:</div><blockquote type="cite"><p>Hi</p></blockquote></div>"#
        let parts = DraftHTML.Parts(body: "<p>Thanks</p>", signature: "<p>– A.</p>", quote: quote, signatureBelow: true)
        let html = DraftHTML.join(parts)
        #expect(html.hasSuffix(#"<p>– A.</p></div>"#))
        #expect(html.range(of: "– A.")!.lowerBound > html.range(of: "</blockquote>")!.lowerBound)
        let back = DraftHTML.split(html, reply: true)
        #expect(back == parts)
        // As the Hub prefill writes it (newline, the Hub's marker).
        let hub = "<p><br></p>\n" + quote + "\n" + #"<div class="mc-signature" data-mc-signature="idn_1"><p>– A.</p></div>"#
        let p = DraftHTML.split(hub, reply: true)
        #expect(p.signature == "<p>– A.</p>" && p.signatureBelow && p.quote == quote)
        // No signature for replies: the empty marker, above the quote.
        let none = DraftHTML.split("<p><br></p>\n" + DraftHTML.signatureRemovedMarker + "\n" + quote, reply: true)
        #expect(none.signatureRemoved && !none.signatureBelow && none.quote == quote)
        // Above stays above.
        let above = DraftHTML.Parts(body: "<p>Thanks</p>", signature: "<p>A</p>", quote: quote)
        #expect(DraftHTML.split(DraftHTML.join(above), reply: true) == above)
    }

    #if os(macOS)
    /// Bug 20 / C2: pictures kept by their address (signature pictures, web pictures) must
    /// survive the rich-text round trip instead of becoming "IMG0" or vanishing.
    @Test @MainActor func addressedPicturesSurviveRichText() {
        let html = #"<p>Jo</p><p><img src="/api/v1/uploads/upl_abc" width="200" height="80" alt="Handwritten signature"></p>"#
        let attrs = RichTextHTML.imageAttributes(html)
        #expect(attrs.count == 1)
        #expect(attrs[0]["src"] == "/api/v1/uploads/upl_abc")
        #expect(attrs[0]["width"] == "200")
        #expect(attrs[0]["alt"] == "Handwritten signature")
        let (text, srcs) = RichTextHTML.attributedString(from: html, baseFont: .systemFont(ofSize: 13))
        #expect(srcs == ["/api/v1/uploads/upl_abc"])
        let r = (text.string as NSString).range(of: RichTextHTML.imagePlaceholder(0))
        #expect(r.location != NSNotFound)
        let att = InlineImageAttachment()
        att.src = srcs[0]
        att.htmlWidth = 200
        att.htmlHeight = 80
        att.alt = "Handwritten signature"
        text.replaceCharacters(in: r, with: NSAttributedString(attachment: att))
        let out = RichTextHTML.html(from: text)
        #expect(out.contains(#"<img src="/api/v1/uploads/upl_abc" alt="Handwritten signature" width="200" height="80">"#))
        #expect(!out.contains("IMG0"))
    }
    #endif
}
