using System.Net;
using Postern.Core.Api;
using Postern.Core.Compose;
using Postern.Core.Models;
using Postern.Core.Rendering;
using Xunit;

namespace Postern.Core.Tests;

/// <summary>Links, checks before sending and the attachment hint, as apps/web's compose tests expect.</summary>
public class ComposeRulesTests
{
    [Theory]
    [InlineData("example.com", "https://example.com")]
    [InlineData("  https://example.com/a?b=1 ", "https://example.com/a?b=1")]
    [InlineData("http://x.test", "http://x.test")]
    [InlineData("ada@example.com", "mailto:ada@example.com")]
    [InlineData("mailto:ada@example.com", "mailto:ada@example.com")]
    [InlineData("tel:+49301234", "tel:+49301234")]
    [InlineData("example.com:8080/x", "https://example.com:8080/x")]
    [InlineData("localhost/app", "https://localhost/app")]
    [InlineData("www.example.co.uk/path", "https://www.example.co.uk/path")]
    public void NormalizesLinks(string input, string expected) => Assert.Equal(expected, ComposeRules.NormalizeLink(input));

    [Theory]
    [InlineData("")]
    [InlineData("   ")]
    [InlineData("javascript:alert(1)")]
    [InlineData("JavaScript:alert(1)")]
    [InlineData("data:text/html,<b>x</b>")]
    [InlineData("file:///C:/Windows/win.ini")]
    [InlineData("vbscript:x")]
    [InlineData("two words.com")]
    [InlineData("nodot")]
    [InlineData("a.b")]
    public void RefusesLinksThatHaveNoPlaceInMail(string input) => Assert.Null(ComposeRules.NormalizeLink(input));

    [Theory]
    [InlineData("<p>See the attached report</p>", true)]
    [InlineData("<p>Attachment follows</p>", true)]
    [InlineData("<p>Anbei die Unterlagen</p>", true)]
    [InlineData("<p>Voici la pièce jointe</p>", true)]
    [InlineData("<p>No files here</p>", false)]
    [InlineData("<p>Thanks</p><blockquote>I attached it</blockquote>", false)]
    [InlineData("<p>reattachment of the cable</p>", false)]
    public void SpotsAMentionedAttachment(string html, bool expected) => Assert.Equal(expected, ComposeRules.MentionsAttachment(html));

    [Fact]
    public void EveryListedAttachmentWordCountsAsAWholeWord()
    {
        foreach (var w in ComposeRules.AttachmentWords) Assert.True(ComposeRules.TextMentionsAttachment($"Hi, {w} you'll find it."), w);
        Assert.True(ComposeRules.TextMentionsAttachment("Die Datei ist ANGEHÄNGT."));
        Assert.True(ComposeRules.TextMentionsAttachment("Voir la pièce   jointe"));
        Assert.False(ComposeRules.TextMentionsAttachment("Unanhangbar"));
        Assert.False(ComposeRules.TextMentionsAttachment("emotional attachmentsfoo"));
    }

    [Fact]
    public void NestedQuotesDoNotCount()
    {
        Assert.False(ComposeRules.MentionsAttachment("<p>Ok</p><blockquote>a<blockquote>b</blockquote>attached</blockquote><p>done</p>"));
        Assert.Equal("xy", ComposeRules.StripQuotes("x<blockquote>a<blockquote>b</blockquote>c</blockquote>y"));
    }

    [Fact]
    public void PastedEmbeddedPicturesAreTakenOutForUploading()
    {
        var png = new byte[] { 0x89, 0x50, 0x4E, 0x47, 1, 2, 3 };
        var html = PasteSanitizer.Sanitize($"<p>Chart <img src=\"data:image/png;base64,{Convert.ToBase64String(png)}\" alt=\"c\" width=\"200\"> <img src=\"data:image/tiff;base64,AAAA\"> <img src=\"https://example.com/x.png\"></p>");
        var pictures = new List<PastedPicture>();
        var outHtml = PasteSanitizer.TakeDataImages(html, "https://compose.postern.invalid/img/", pictures, 1 << 20);
        var p = Assert.Single(pictures);
        Assert.Equal("image/png", p.ContentType);
        Assert.Equal(png, p.Data);
        Assert.Equal("picture.png", p.FileName);
        Assert.DoesNotContain("data:", outHtml);
        Assert.Contains($"<img src=\"https://compose.postern.invalid/img/{p.Id}\" alt=\"c\" width=\"200\">", outHtml);
        Assert.Contains("https://example.com/x.png", outHtml);
        // Too large: left out, not kept as data:.
        var none = new List<PastedPicture>();
        var onlyEmbedded = PasteSanitizer.Sanitize($"<p><img src=\"data:image/png;base64,{Convert.ToBase64String(png)}\"></p>");
        Assert.Equal("<p></p>", PasteSanitizer.TakeDataImages(onlyEmbedded, "x/", none, 3));
        Assert.Empty(none);
    }

    private static Address A(string email) => new() { Email = email };

    [Fact]
    public void ChecksBeforeSending()
    {
        Assert.Equal(new SendProblem("to", "Add at least one recipient."), ComposeRules.Check([], [], []));
        Assert.Null(ComposeRules.Check([], [], [A("x@example.com")]));
        var bad = ComposeRules.Check([A("ok@example.com")], [A("nope")], []);
        Assert.Equal("cc", bad!.Field);
        Assert.Equal("“nope” is not an email address. Fix or remove it.", bad.Message);
        Assert.Equal("quote", ComposeRules.Check([A("a@example.com")], [], [], "forward", quoteFailed: true)!.Field);
        Assert.Null(ComposeRules.Check([A("a@example.com")], [], [], "reply", quoteFailed: true));
    }

    [Fact]
    public void BodyHasContent()
    {
        Assert.False(ComposeRules.BodyHasContent("<p></p>"));
        Assert.False(ComposeRules.BodyHasContent("<p><br></p>"));
        Assert.True(ComposeRules.BodyHasContent("<p>x</p>"));
        Assert.True(ComposeRules.BodyHasContent("<p><img src=\"blob:1\"></p>"));
    }

    [Fact]
    public void SwapsTheSignatureOnlyWhileItIsTheSendersOwn()
    {
        Assert.Equal("<p>B</p>", ComposeRules.SignatureAfterSwitch("<p>A</p>", false, "<p>A</p>", "<p>B</p>"));
        Assert.Equal("<p>B</p>", ComposeRules.SignatureAfterSwitch(null, false, "<p>A</p>", "<p>B</p>"));
        Assert.Equal("<p>Edited</p>", ComposeRules.SignatureAfterSwitch("<p>Edited</p>", false, "<p>A</p>", "<p>B</p>"));
        Assert.Equal("<p>A</p>", ComposeRules.SignatureAfterSwitch("<p>A</p>", true, "<p>A</p>", "<p>B</p>"));
        Assert.Null(ComposeRules.SignatureAfterSwitch("<p>A</p>", false, "<p>A</p>", ""));
    }

    [Fact]
    public void TitlesTheWindow()
    {
        Assert.Equal("New message", ComposeRules.Title("", null, false));
        Assert.Equal("Reply", ComposeRules.Title(" ", "reply", true));
        Assert.Equal("Forward", ComposeRules.Title("", "forward", true));
        Assert.Equal("Re: Hi", ComposeRules.Title("Re: Hi", "reply", true));
    }
}

public class PasteSanitizerTests
{
    [Fact]
    public void KeepsFormattingInTheComposeSubset()
    {
        Assert.Equal("<p><span style=\"color:#ff0000\"><b>Bold</b> <i>it</i> <u>u</u> <s>s</s></span></p><ul><li>One</li></ul><blockquote><p>q</p></blockquote>",
            PasteSanitizer.Sanitize("<p class=\"x\" style=\"color:red\"><b>Bold</b> <i>it</i> <u>u</u> <s>s</s></p><ul><li>One</li></ul><blockquote>q</blockquote>"));
    }

    [Fact]
    public void DropsScriptsStylesAndHandlers()
    {
        var html = "<html><head><style>p{color:red}</style><title>T</title></head><body><!--StartFragment--><p onclick=\"evil()\" onmouseover='x()'>Hi</p><script>alert(1)</script><script src=x></script><iframe src=\"https://e.test\">fallback</iframe><!--EndFragment--></body></html>";
        Assert.Equal("<p>Hi</p>", PasteSanitizer.Sanitize(html));
    }

    [Fact]
    public void KeepsSafeLinksOnly()
    {
        Assert.Equal("<p><a href=\"https://example.com/?a=1&amp;b=2\">x</a></p>", PasteSanitizer.Sanitize("<a href=\"https://example.com/?a=1&amp;b=2\" target=_blank>x</a>"));
        Assert.Equal("<p>x</p>", PasteSanitizer.Sanitize("<a href=\"javascript:alert(1)\">x</a>"));
        Assert.Equal("<p>x</p>", PasteSanitizer.Sanitize("<a href=\" JAVASCRIPT:alert(1)\">x</a>"));
        Assert.Equal("<p><a href=\"mailto:a@b.test\">m</a></p>", PasteSanitizer.Sanitize("<A HREF='mailto:a@b.test'>m</A>"));
    }

    [Fact]
    public void KeepsWebPicturesAndDropsOthers()
    {
        Assert.Equal("<p><img src=\"https://e.test/a.png\" alt=\"A\"></p>", PasteSanitizer.Sanitize("<img src=\"https://e.test/a.png\" alt=\"A\" onerror=\"x()\">"));
        Assert.Equal("", PasteSanitizer.Sanitize("<img src=\"file:///C:/secret.png\">"));
        Assert.Equal("", PasteSanitizer.Sanitize("<img src=\"cid:part1@other.mail\">"));
        Assert.Equal("", PasteSanitizer.Sanitize("<img src=\"data:image/svg+xml;base64,AAAA\">"));
        Assert.Equal("<p><img src=\"data:image/png;base64,AAAA\"></p>", PasteSanitizer.Sanitize("<img src=\"data:image/png;base64,AAAA\">"));
    }

    [Fact]
    public void FlattensOfficeMarkupAndUnknownTags()
    {
        Assert.Equal("<p>Word text</p>", PasteSanitizer.Sanitize("<p class=MsoNormal><o:p>Word text</o:p></p><xml><w:WordDocument>junk</w:WordDocument></xml>"));
        Assert.Equal("<p><span style=\"font-family:Arial, sans-serif\">A</span> B</p>", PasteSanitizer.Sanitize("<p><font face=Arial>A</font> <custom-el>B</custom-el></p>"));
        Assert.Equal("<p>a &lt; b</p>", PasteSanitizer.Sanitize("a < b"));
    }

    [Fact]
    public void NestedDroppedElementsAreDroppedWhole()
    {
        Assert.Equal("<p>after</p>", PasteSanitizer.Sanitize("<svg><svg><text>x</text></svg><text>y</text></svg><p>after</p>"));
        Assert.Equal("<p>c</p>", PasteSanitizer.Sanitize("<td colspan=\"2\" bgcolor=red>c</td>"));
    }
}

public class ConversationDocumentTests
{
    [Fact]
    public void BuildsOneDocumentWithCleanHeaders()
    {
        var parts = new List<MailDocument.ConversationPart>
        {
            new("Bob <bob@example.com>", "You <you@work.test>", null, "Mon 10:00", new MessageBody { Html = "<p>Hello <img src=\"/api/v1/proxy/image?u=1\"></p>" }, ["a.pdf"]),
            new("You <you@work.test>", "Bob <bob@example.com>", "Eve <eve@x.test>", "Mon 11:00", new MessageBody { Text = "Thanks <3" }, []),
            new("Ann", null, null, "Tue", null, []),
        };
        var doc = MailDocument.BuildConversation("Plans & <ideas>", parts, new Uri("http://127.0.0.1:4100"))!;
        Assert.Contains("<h1 class=\"mc-subject\">Plans &amp; &lt;ideas&gt;</h1>", doc);
        Assert.Contains("<b>Bob &lt;bob@example.com&gt;</b>", doc);
        Assert.Contains("Cc: Eve &lt;eve@x.test&gt;", doc);
        Assert.Contains("Attachments: a.pdf", doc);
        Assert.Contains("src=\"http://127.0.0.1:4100/api/v1/proxy/image?u=1\"", doc);
        Assert.Contains("Thanks &lt;3", doc);
        Assert.Contains("isn't available on this computer", doc);
        Assert.Contains("script-src 'none'", doc);
        Assert.Contains("@media print", doc);
        Assert.Equal(3, doc.Split("class=\"mc-msg\"").Length - 1);
        // A mail's own CSS stays inside its message.
        Assert.Equal(3, doc.Split("<template shadowrootmode=\"open\">").Length - 1);
    }

    [Fact]
    public void FallsBackToTextWhenTooLarge()
    {
        var huge = new MessageBody { Html = "<p>" + new string('x', MailDocument.MaxDocumentChars) + "</p>", Text = "short" };
        var doc = MailDocument.BuildConversation("s", [new("a", null, null, "d", huge, [])], null);
        Assert.NotNull(doc);
        Assert.Contains("<pre class=\"mc-text\" dir=\"auto\">short</pre>", doc);
    }
}

public class ApiErrorDetailsTests
{
    [Fact]
    public void KeepsConflictDetails()
    {
        var e = PosternApiClient.ErrorFromBody(HttpStatusCode.Conflict, "{\"error\":{\"code\":\"conflict\",\"message\":\"changed\",\"details\":{\"draft\":{\"id\":\"drf_1\",\"updatedAt\":\"2026-01-01T00:00:00Z\"}}}}");
        Assert.Equal("conflict", e.Code);
        Assert.Equal("drf_1", e.Details!.Value.GetProperty("draft").GetProperty("id").GetString());
    }
}
