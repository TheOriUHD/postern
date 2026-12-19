import AppKit
import Foundation
import Testing
@testable import PosternKit

@Suite("Compose text checks")
struct ComposeTextTests {
    @Test func everyListedWordCounts() {
        for w in ComposeText.attachmentWords {
            #expect(ComposeText.textMentionsAttachment("Hi, \(w) you'll find it."), "\(w)")
        }
    }

    @Test func wholeWordsInAnyCase() {
        #expect(ComposeText.textMentionsAttachment("See the ATTACHED report"))
        #expect(ComposeText.textMentionsAttachment("Die Datei ist angehängt."))
        #expect(ComposeText.textMentionsAttachment("Voir la pièce   jointe"))
        #expect(!ComposeText.textMentionsAttachment("Our reattachment policy"))
        #expect(!ComposeText.textMentionsAttachment("Unanhangbar"))
        #expect(!ComposeText.textMentionsAttachment("Thanks for lunch"))
    }

    @Test func quotedTextDoesNotCount() {
        #expect(ComposeText.mentionsAttachment(html: "<p>See the attached report</p>"))
        #expect(!ComposeText.mentionsAttachment(html: "<p>Thanks!</p><blockquote type=\"cite\">attached is the file</blockquote>"))
        #expect(!ComposeText.mentionsAttachment(html: "<p>Ok</p><blockquote>a<blockquote>b</blockquote>attached</blockquote><p>done</p>"))
        #expect(ComposeText.stripQuotes("x<blockquote>a<blockquote>b</blockquote>c</blockquote>y") == "xy")
    }

    @Test func templateShortcutsStartAWord() {
        let t = ["thx", "a", "grüße"]
        #expect(ComposeText.templateAtCaret("Hello ;thx", templates: t, shortcut: { $0 })?.template == "thx")
        #expect(ComposeText.templateAtCaret(";THX", templates: t, shortcut: { $0 })?.length == 4)
        #expect(ComposeText.templateAtCaret("x\n;a", templates: t, shortcut: { $0 })?.template == "a")
        #expect(ComposeText.templateAtCaret("Viele ;grüße", templates: t, shortcut: { $0 })?.template == "grüße")
        #expect(ComposeText.templateAtCaret("foo;thx", templates: t, shortcut: { $0 }) == nil)
        #expect(ComposeText.templateAtCaret("Hello ;nope", templates: t, shortcut: { $0 }) == nil)
    }
}

@Suite("Compose pictures")
@MainActor
struct ComposePictureTests {
    let font = NSFont.systemFont(ofSize: 13)

    @Test func picturesThatAreNotUploadsSurviveARoundTrip() {
        let html = #"<p>Logo <img src="https://example.com/logo.png" alt="Logo" width="120"> and <img src="cid:sig@x"> end</p>"#
        let text = RichTextHTML.editorText(from: html, baseFont: font)
        let out = RichTextHTML.html(from: text)
        #expect(out.contains(#"<img src="https://example.com/logo.png" alt="Logo" width="120">"#))
        #expect(out.contains(#"src="cid:sig@x""#))
        #expect(!out.contains("IMG"))
    }

    @Test func unsafeSourcesAreDropped() {
        let text = RichTextHTML.editorText(from: #"<p>a<img src="javascript:alert(1)">b<img src="file:///etc/passwd">c</p>"#, baseFont: font)
        let out = RichTextHTML.html(from: text)
        #expect(!out.contains("<img"))
        #expect(out.contains("abc"))
    }

    @Test func callerSuppliesKnownUploads() {
        let text = RichTextHTML.editorText(from: #"<p><img src="cid:u1@postern"></p>"#, baseFont: font) { ref in
            #expect(ref.src == "cid:u1@postern")
            let a = InlineImageAttachment()
            a.contentId = "u1@postern"
            a.uploadId = "upl_1"
            a.width = 200
            return a
        }
        #expect(RichTextHTML.html(from: text) == #"<p><img src="cid:u1@postern" alt="image" width="200"></p>"#)
    }

    @Test func embeddedPicturesAreShown() {
        let png = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: 4, pixelsHigh: 2, bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0)!
            .representation(using: .png, properties: [:])!
        let ref = RichTextHTML.ImageRef(src: "data:image/png;base64," + png.base64EncodedString(), alt: nil, width: nil, height: nil)
        let att = RichTextHTML.keptImage(ref)
        #expect(att?.image != nil)
        #expect(att?.src == ref.src)
    }

    @Test func largePicturesAreScaledForSending() {
        let rep = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: 3000, pixelsHigh: 1500, bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0)!
        let png = rep.representation(using: .png, properties: [:])!
        let scaled = RichTextHTML.scaledForMail(png, maxPixelWidth: 960)
        #expect(scaled?.contentType == "image/png")
        let back = scaled.flatMap { NSBitmapImageRep(data: $0.data) }
        #expect(back?.pixelsWide == 960)
        #expect(back?.pixelsHigh == 480)
        let jpg = rep.representation(using: .jpeg, properties: [:])!
        #expect(RichTextHTML.scaledForMail(jpg, maxPixelWidth: 960)?.contentType == "image/jpeg")
        #expect(RichTextHTML.scaledForMail(png, maxPixelWidth: 4000) == nil)
    }

    @Test func pastedTextKeepsWhatCanBeSent() {
        let s = NSMutableAttributedString(string: "before ")
        let pasted = NSAttributedString(string: "Big red", attributes: [.font: NSFont(name: "Times New Roman", size: 30) ?? font, .foregroundColor: NSColor.red, .backgroundColor: NSColor.yellow])
        s.append(pasted)
        RichTextHTML.normalizePasted(s, in: NSRange(location: 7, length: 7), baseFont: font)
        let attrs = s.attributes(at: 8, effectiveRange: nil)
        // Highlights stay (COMPOSE-HTML.md §2), and a menu font keeps its stack.
        #expect(attrs[.posternBackground] as? String == "#ffff00")
        #expect(attrs[.posternColor] as? String == "#ff0000" || (attrs[.posternColor] as? String)?.hasPrefix("#ff") == true)
        let html = RichTextHTML.html(from: s)
        #expect(html.contains(#"<span style="font-family:'Times New Roman', Times, serif;color:#ff0000;background-color:#ffff00">"#), "\(html)")
    }
}
