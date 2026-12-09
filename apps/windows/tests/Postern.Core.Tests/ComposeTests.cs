using Postern.Core.Compose;
using Postern.Core.Models;
using Xunit;

namespace Postern.Core.Tests;

/// <summary>Ported from apps/web/test/compose-html.test.ts: the draft HTML the composer writes must be what the Hub and the web write.</summary>
public class DraftHtmlTests
{
    // What hub/internal/mail/compose/prefill.go writes for a reply and a forward.
    private const string HubReply =
        "<p><br></p>\n<div class=\"mc-signature\" data-mc-signature=\"idn_work\"><b>Alice</b><br>ACME</div>\n<div class=\"mc-quote\">\n<div class=\"mc-attribution\">On Mon, 2 Jan 2026 at 10:00, Bob &lt;bob@example.com&gt; wrote:</div>\n<blockquote type=\"cite\" style=\"margin:0 0 0 .8ex;border-left:1px solid #ccc;padding-left:1ex\">\n<table><tr><td>Hello <img src=\"https://tracker.example/p.gif\" alt=\"logo\"></td></tr></table>\n</blockquote>\n</div>";
    private const string HubForward = "<p><br></p>\n<div class=\"mc-forward\">---------- Forwarded message ---------<br>\nFrom: Bob &lt;bob@example.com&gt;<br>\n<br>\n<p>Original</p>\n</div>";

    [Fact]
    public void SplitsHubReplyAndKeepsQuoteAsItCame()
    {
        var p = DraftHtml.Split(HubReply);
        Assert.Equal("<p></p>", p.Body);
        Assert.Equal("<b>Alice</b><br>ACME", p.Signature);
        Assert.StartsWith("<div class=\"mc-quote\">", p.Quote);
        Assert.Contains("<table><tr><td>Hello", p.Quote);
        Assert.EndsWith("</div>", p.Quote);
    }

    [Fact]
    public void SplitsForwardWithoutSignature()
    {
        var p = DraftHtml.Split(HubForward);
        Assert.Equal("<p></p>", p.Body);
        Assert.Null(p.Signature);
        Assert.StartsWith("<div class=\"mc-forward\">", p.Quote);
    }

    [Fact]
    public void WritesTheHubsSignatureMarker()
    {
        var html = DraftHtml.Join(new DraftParts("<p>Hi</p>", "<p>Alice</p>", ""));
        Assert.Equal("<p>Hi</p><div class=\"mc-signature\" data-mc-signature=\"1\" data-signature=\"1\"><p>Alice</p></div>", html);
    }

    [Fact]
    public void RoundTrips()
    {
        var typed = DraftHtml.Split(HubReply) with { Body = "<p>Thanks, see you <strong>then</strong>.</p>" };
        var again = DraftHtml.Split(DraftHtml.Join(typed));
        Assert.Equal(typed, again);
        Assert.Equal(typed, DraftHtml.Split(DraftHtml.Join(again)));
    }

    [Fact]
    public void RemembersRemovedSignature()
    {
        var html = DraftHtml.Join(new DraftParts("<p>Hi</p>", "<p>Alice</p>", "", SignatureRemoved: true));
        Assert.Contains("data-mc-signature", html);
        Assert.DoesNotContain("Alice", html);
        Assert.Equal(new DraftParts("<p>Hi</p>", null, "", true), DraftHtml.Split(html));
    }

    [Fact]
    public void OpensEarlierWebDrafts()
    {
        var p = DraftHtml.Split("<p>Hi</p><div data-signature=\"1\"><p>Alice</p></div><div data-quote=\"1\"><p>On … wrote:</p><blockquote>old</blockquote></div>");
        Assert.Equal("<p>Hi</p>", p.Body);
        Assert.Equal("<p>Alice</p>", p.Signature);
        Assert.Equal("<div data-quote=\"1\"><p>On … wrote:</p><blockquote>old</blockquote></div>", p.Quote);
    }

    [Fact]
    public void OpensDemoFormat()
    {
        var withSig = DraftHtml.Split("<p></p><div data-signature=\"1\">Alice</div><p>On Jan 1, Bob wrote:</p><blockquote><p>Hello</p></blockquote>");
        Assert.Equal("<p></p>", withSig.Body);
        Assert.Equal("Alice", withSig.Signature);
        Assert.Equal("<div data-quote=\"1\"><p>On Jan 1, Bob wrote:</p><blockquote><p>Hello</p></blockquote></div>", withSig.Quote);
        const string bare = "<p>Sure.</p><p>On Jan 1, Bob wrote:</p><blockquote><p>Hello</p></blockquote>";
        var noSig = DraftHtml.Split(bare, reply: true);
        Assert.Equal("<p>Sure.</p>", noSig.Body);
        Assert.Contains("Bob wrote:", noSig.Quote);
        Assert.Equal(noSig, DraftHtml.Split(DraftHtml.Join(noSig), reply: true));
        Assert.Equal(new DraftParts(bare, null, ""), DraftHtml.Split(bare));
    }

    [Fact]
    public void OpensPhoneDrafts()
    {
        var p = DraftHtml.Split("<div data-mc-body=\"1\"><div>Hi</div></div><div data-mc-signature=\"1\"><br>-- <br>Alice</div><div data-mc-tail=\"1\"><br><blockquote>old</blockquote></div>");
        Assert.Equal("<div data-mc-body=\"1\"><div>Hi</div></div>", p.Body);
        Assert.Equal("<br>-- <br>Alice", p.Signature);
        Assert.Equal("<div data-mc-tail=\"1\"><br><blockquote>old</blockquote></div>", p.Quote);
    }

    [Fact]
    public void KeepsTypedBlockquote()
    {
        const string html = "<p>As the manual says:</p><blockquote><p>Do not press the red button.</p></blockquote><p>So I didn't.</p>";
        Assert.Equal(new DraftParts(html, null, ""), DraftHtml.Split(html));
    }

    [Fact]
    public void NotFooledByMarkersInsideQuote()
    {
        const string quote = "<div class=\"mc-quote\"><blockquote type=\"cite\"><p>Earlier</p><div class=\"mc-signature\" data-mc-signature=\"x\">Bob</div><div class=\"mc-quote\"><blockquote>older</blockquote></div></blockquote></div>";
        var p = DraftHtml.Split("<p>Reply</p>" + quote);
        Assert.Equal("<p>Reply</p>", p.Body);
        Assert.Null(p.Signature);
        Assert.Equal(quote, p.Quote);
    }

    [Fact]
    public void CopesWithGreaterThanInAttributesAndNestedSignature()
    {
        var p = DraftHtml.Split("<p><a href=\"https://example.com/?a=1>2\">x</a></p><div class=\"mc-signature\" data-mc-signature=\"1\"><div><div>Alice</div><img src=\"a.png\"></div></div><div class=\"mc-quote\">q</div>");
        Assert.Equal("<p><a href=\"https://example.com/?a=1>2\">x</a></p>", p.Body);
        Assert.Equal("<div><div>Alice</div><img src=\"a.png\"></div>", p.Signature);
        Assert.Equal("<div class=\"mc-quote\">q</div>", p.Quote);
    }

    [Fact]
    public void EmptyInputIsEmptyBody()
    {
        Assert.Equal(new DraftParts("<p></p>", null, ""), DraftHtml.Split(""));
        Assert.Equal("<p></p>", DraftHtml.Split("<p><br></p>").Body);
        Assert.Equal(new DraftParts("<p>Just text</p>", null, ""), DraftHtml.Split("<p>Just text</p>"));
    }

    [Fact]
    public void MapsInlinePictures()
    {
        var map = new Dictionary<string, string> { ["blob:abc"] = "cid:img1" };
        Assert.Equal("<p><img src=\"cid:img1\" alt=\"a\"></p><p><img src=\"https://x/y.png\"></p>",
            DraftHtml.MapImageSources("<p><img src=\"blob:abc\" alt=\"a\"></p><p><img src=\"https://x/y.png\"></p>", map));
        Assert.Equal("<p>none</p>", DraftHtml.MapImageSources("<p>none</p>", new Dictionary<string, string>()));
    }

    [Fact]
    public void PlainTextRoundTrip()
    {
        var html = DraftHtml.FromText("Hi <Bob>\n\nSee you & bye");
        Assert.DoesNotContain("<Bob>", html);
        var text = DraftHtml.ToText(html);
        Assert.Contains("Hi <Bob>", text);
        Assert.Contains("See you & bye", text);
    }
}

public class AddressTests
{
    [Fact]
    public void ParsesNamesAndBareAddresses()
    {
        Assert.Equal(new Address { Name = "Ada Lovelace", Email = "ada@example.com" }, Addresses.Parse("Ada Lovelace <ada@example.com>"));
        Assert.Equal(new Address { Name = "Doe, Jane", Email = "j@example.com" }, Addresses.Parse("\"Doe, Jane\" <j@example.com>"));
        Assert.Equal(new Address { Email = "bob@example.com" }, Addresses.Parse("mailto:bob@example.com"));
        Assert.Null(Addresses.Parse("not an address"));
    }

    [Fact]
    public void SplitsListsRespectingQuotes()
    {
        var (valid, invalid) = Addresses.ParseList("\"Doe, Jane\" <j@example.com>; bob@example.com, nope");
        Assert.Equal(["j@example.com", "bob@example.com"], valid.Select(a => a.Email));
        Assert.Equal(["nope"], invalid);
    }

    [Theory]
    [InlineData("   jane@example.test")]
    [InlineData("\u00a0\u200bjane@example.test \n")]
    [InlineData("\tjane@example.test, ")]
    [InlineData("jane@example.test.")]
    [InlineData("<jane@example.test>")]
    [InlineData("<jane@example.test")]
    [InlineData("mailto:jane@example.test?subject=Hi")]
    public void DropsWhatPastingBringsAlong(string pasted)
    {
        var (valid, invalid) = Addresses.ParseList(pasted);
        Assert.Equal([new Address { Email = "jane@example.test" }], valid);
        Assert.Empty(invalid);
    }

    [Theory]
    [InlineData("\"Shah, Priya\" <priya@x.test>  sam@x.test", "priya@x.test sam@x.test")]
    [InlineData("Ann <a@x.test> Ben <b@x.test>", "a@x.test b@x.test")]
    [InlineData("a@x.test Bob <b@x.test>", "a@x.test b@x.test")]
    [InlineData("jane@x.test <jane@x.test>", "jane@x.test")]
    public void KeepsAddressesWithOnlyASpaceBetween(string pasted, string expected)
    {
        var (valid, invalid) = Addresses.ParseList(pasted);
        Assert.Empty(invalid);
        Assert.Equal(expected, string.Join(' ', valid.Select(a => a.Email)));
    }

    [Fact]
    public void KeepsNamesAndSplitsPastedLists()
    {
        Assert.Equal([new Address { Name = "Doe, Jane", Email = "jane@example.test" }], Addresses.ParseList("Doe, Jane <jane@example.test>").Valid);
        Assert.Equal(["a@x.test", "b@x.test", "c@x.test", "d@x.test", "e@x.test"], Addresses.ParseList("a@x.test, b@x.test; c@x.test\r\nd@x.test e@x.test").Valid.Select(a => a.Email));
        Assert.Equal(["Jane"], Addresses.ParseList("Jane, bob@x.test").Invalid);
    }

    [Fact]
    public void FormatQuotesNamesThatNeedIt()
    {
        Assert.Equal("\"Doe, Jane\" <j@example.com>", Addresses.Format(new Address { Name = "Doe, Jane", Email = "j@example.com" }));
        Assert.Equal("a@example.com", Addresses.Format(new Address { Email = "a@example.com" }));
    }

    [Fact]
    public void ParsesMailtoLinks()
    {
        var m = Addresses.ParseMailto("mailto:ada@example.com,bob@example.com?cc=cy@example.com&subject=Hello%20there&body=Line%201%0D%0ALine+2&In-Reply-To=%3Cm1%40x%3E")!;
        Assert.Equal(["ada@example.com", "bob@example.com"], m.To.Select(a => a.Email));
        Assert.Equal(["cy@example.com"], m.Cc.Select(a => a.Email));
        Assert.Equal("Hello there", m.Subject);
        Assert.Equal("Line 1\nLine 2", m.Body);
        Assert.Equal("<m1@x>", m.InReplyTo);
        Assert.Null(Addresses.ParseMailto("https://example.com"));
    }

    [Fact]
    public void MailtoKeepsPlusInAddresses()
    {
        var m = Addresses.ParseMailto("mailto:ada+news@example.com?cc=b+c@example.com")!;
        Assert.Equal("ada+news@example.com", m.To[0].Email);
        Assert.Equal("b+c@example.com", m.Cc[0].Email);
    }
}
