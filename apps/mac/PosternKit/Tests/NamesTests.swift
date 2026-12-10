import Testing
@testable import PosternKit

struct NamesTests {
    @Test(arguments: [
        ("Ada Lovelace", "Ada"),
        ("Jean-Luc Picard", "Jean-Luc"),
        ("Mary O'Brien", "Mary"),
        ("Ludwig van Beethoven", "Ludwig"),
        ("J. R. R. Tolkien", "J."),
        ("Lovelace, Ada", "Ada"),
        ("Pat", "Pat"),
        ("Sam Chen", "Sam"),
        // Not a person: kept whole.
        ("The Daily Byte", "The Daily Byte"),
        ("Weekly Insights", "Weekly Insights"),
        ("Product Digest", "Product Digest"),
        ("GitHub Notifications", "GitHub Notifications"),
        ("ACME Support", "ACME Support"),
        ("IBM Cloud", "IBM Cloud"),
        ("Die Zeit", "Die Zeit"),
        ("Le Monde", "Le Monde"),
        ("Postern Team", "Postern Team"),
        ("Bank of Somewhere", "Bank of Somewhere"),
        ("Shop 24", "Shop 24"),
        ("Smith & Sons", "Smith & Sons"),
        ("noreply", "noreply"),
        ("Alice via Docs", "Alice via Docs"),
        ("A Very Long Sender Name Here", "A Very Long Sender Name Here"),
        ("\"Grace Hopper\"", "Grace"),
    ])
    func short(_ input: String, _ expected: String) {
        #expect(PersonName.short(input) == expected)
    }

    @Test func addressShortName() {
        let me: Set<String> = ["me@x.test"]
        #expect(Address(name: "Me Myself", email: "ME@x.test").shortName(me: me, meLabel: "me") == "me")
        #expect(Address(name: nil, email: "news@daily.test").shortName(me: me, meLabel: "me") == "news")
        #expect(Address(name: "The Daily Byte", email: "a@b.test").shortName(me: me, meLabel: "me") == "The Daily Byte")
    }
}

struct BlockedImageTests {
    @Test func blockedPictureBecomesQuietBox() {
        let out = EmailDocument.tidyBlockedImages(#"<p><img alt="Logo" width="600" height="300"></p>"#, label: "Image not loaded")
        #expect(out.contains(#"class="mc-img-off""#))
        #expect(out.contains(#"aria-label="Image not loaded: Logo""#))
        #expect(out.contains("width:600px;height:300px"))
        #expect(!out.contains("<img"))
    }

    @Test func spacersAndSilentPicturesGo() {
        #expect(EmailDocument.tidyBlockedImages(#"a<img width="1" height="1">b"#) == "ab")
        #expect(EmailDocument.tidyBlockedImages("a<img>b") == "ab")
    }

    @Test func picturesWithASourceStay() {
        let html = #"<img src="http://127.0.0.1:1/api/v1/proxy/image?u=x" alt="x" width="10">"#
        #expect(EmailDocument.tidyBlockedImages(html) == html)
    }

    @Test func documentCarriesTheBoxStyleAndFailureHandler() {
        let doc = EmailDocument.build(.init(html: "<img alt=a width=50%>", appearance: .themed, dark: false, textColor: "#000", backgroundColor: "#fff", linkColor: "#00f", imageOrigin: nil))
        #expect(doc.contains(".mc-img-off{"))
        #expect(doc.contains("width:50%"))
        #expect(EmailDocument.measureScript(relight: false).contains("replaceChild(box,img)"))
    }
}

import AppKit

@MainActor
struct RichTextStyleExportTests {
    @Test func headingsAndColourBecomeTheWebSubset() {
        let base = NSFont.systemFont(ofSize: 14)
        let s = NSMutableAttributedString()
        s.append(NSAttributedString(string: "Title\n", attributes: [.font: RichTextStyle.heading.font(base: base), .posternHeading: 2]))
        s.append(NSAttributedString(string: "Sub\n", attributes: [.font: RichTextStyle.subheading.font(base: base), .posternHeading: 3]))
        s.append(NSAttributedString(string: "plain ", attributes: [.font: base]))
        s.append(NSAttributedString(string: "red", attributes: [.font: base, .posternColor: "#d93025"]))
        let html = RichTextHTML.html(from: s)
        #expect(html == #"<h2>Title</h2><h3>Sub</h3><p>plain <span style="color:#d93025">red</span></p>"#)
    }

    @Test func badColourValuesAreDropped() {
        let s = NSAttributedString(string: "x", attributes: [.font: NSFont.systemFont(ofSize: 14), .posternColor: "red;background:url(x)"])
        #expect(RichTextHTML.html(from: s) == "<p>x</p>")
    }
}

struct MailtoTests {
    @Test func parsesAllParts() throws {
        let m = try #require(MailtoLink.parse("mailto:ada@x.test,Bob%20B%20%3Cbob@y.test%3E?cc=c@z.test&BCC=d@z.test&subject=Hello%20there&body=Line%201%0D%0ALine+2"))
        #expect(m.to.map(\.email) == ["ada@x.test", "bob@y.test"])
        #expect(m.to[1].name == "Bob B")
        #expect(m.cc.map(\.email) == ["c@z.test"])
        #expect(m.bcc.map(\.email) == ["d@z.test"])
        #expect(m.subject == "Hello there")
        #expect(m.body == "Line 1\nLine 2")
        #expect(m.bodyHTML == "<p>Line 1<br>Line 2</p>")
    }

    @Test func rejectsOtherSchemesAndJunk() {
        #expect(MailtoLink.parse("https://x.test") == nil)
        #expect(MailtoLink.parse("mailto:not-an-address")?.to.isEmpty == true)
        #expect(MailtoLink.textToHTML("<b>&") == "<p>&lt;b&gt;&amp;</p>")
    }
}

struct MailboxNamesTests {
    @Test func domainWhenUniqueWholeAddressWhenShared() {
        let names = MailboxNames.short([
            ("a", "ada@gmail.com", "Gmail"),
            ("b", "Ada.L@gmail.com", "Gmail"),
            ("c", "ada@work.example", "IMAP"),
        ])
        #expect(names == ["a": "ada@gmail.com", "b": "Ada.L@gmail.com", "c": "work.example"])
    }

    @Test func sameAddressTwiceGetsItsProvider() {
        let names = MailboxNames.short([("a", "ada@gmail.com", "Gmail"), ("b", "ada@gmail.com", "IMAP")])
        #expect(names == ["a": "gmail.com · Gmail", "b": "gmail.com · IMAP"])
    }
}
