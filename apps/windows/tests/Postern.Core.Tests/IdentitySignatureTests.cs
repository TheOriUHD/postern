using System.Text.Json;
using System.Text.Json.Nodes;
using Postern.Core.Compose;
using Postern.Core.Json;
using Postern.Core.Models;

namespace Postern.Core.Tests;

public class IdentitySignatureTests
{
    private const string NewHubJson = """
        {"id":"idt_1","mailboxId":"mbx_1","email":"jane@example.test","name":"Jane","signatureHtml":"<p>Jane, Example Ltd</p>",
         "replyTo":"","isDefault":true,"sortOrder":0,
         "signatures":[{"id":"sig_work","name":"Work","html":"<p>Jane, Example Ltd</p>"},{"id":"sig_short","name":"Short","html":"<p>J.</p>"}],
         "signatureNewId":"sig_work","signatureReplyId":"sig_short","signatureReplyHtml":"<p>J.</p>","signaturePlacement":"below"}
        """;

    private const string OldHubJson = """
        {"id":"idt_2","mailboxId":"mbx_1","email":"old@example.test","name":"","signatureHtml":"<p>Old</p>","isDefault":false,"sortOrder":1}
        """;

    private static Identity Decode(string json) => JsonSerializer.Deserialize(json, PosternJsonContext.Default.Identity)!;

    [Fact]
    public void Json_DecodesAndRoundTrips()
    {
        var i = Decode(NewHubJson);
        Assert.Equal(2, i.Signatures!.Count);
        Assert.Equal("Short", i.Signatures[1].Name);
        Assert.Equal("sig_short", i.SignatureReplyId);
        Assert.Equal("below", i.SignaturePlacement);
        Assert.Equal("Jane <jane@example.test>", i.Label);
        var again = Decode(JsonSerializer.Serialize(i, PosternJsonContext.Default.Identity));
        Assert.Equal(i with { Signatures = null }, again with { Signatures = null });
        Assert.Equal(i.Signatures, again.Signatures);
        Assert.DoesNotContain("label", JsonSerializer.Serialize(i, PosternJsonContext.Default.Identity));

        var old = Decode(OldHubJson);
        Assert.Null(old.Signatures);
        Assert.Null(old.SignaturePlacement);
        Assert.Equal("old@example.test", old.Label);
        Assert.Equal("idt_2", IdentitySignatures.Parse(JsonNode.Parse(OldHubJson))!.Id);
        Assert.Null(IdentitySignatures.Parse(JsonNode.Parse("[1]")));
    }

    [Fact]
    public void SignatureFor_NewAndReply()
    {
        var i = Decode(NewHubJson);
        Assert.Equal("<p>Jane, Example Ltd</p>", IdentitySignatures.SignatureFor(i, null));
        Assert.Equal("<p>J.</p>", IdentitySignatures.SignatureFor(i, "reply"));
        Assert.Equal("<p>J.</p>", IdentitySignatures.SignatureFor(i, "forward"));
        Assert.Equal("", IdentitySignatures.SignatureFor(i with { SignatureReplyHtml = null }, "reply"));
        Assert.True(IdentitySignatures.PlacesBelow(i, "replyAll"));
        Assert.False(IdentitySignatures.PlacesBelow(i, null));

        // An older Hub: one signature for everything, above.
        var old = Decode(OldHubJson);
        Assert.Equal("<p>Old</p>", IdentitySignatures.SignatureFor(old, "reply"));
        Assert.False(IdentitySignatures.PlacesBelow(old, "reply"));
    }

    [Fact]
    public void SignatureAfterSwitch_UsesTheReplySignature()
    {
        var a = Decode(NewHubJson);
        var b = a with { Id = "idt_3", SignatureHtml = "<p>B new</p>", SignatureReplyHtml = "<p>B reply</p>" };
        Assert.Equal("<p>B reply</p>", ComposeRules.SignatureAfterSwitch("<p>J.</p>", false, a, b, "reply"));
        Assert.Equal("<p>B new</p>", ComposeRules.SignatureAfterSwitch("<p>Jane, Example Ltd</p>", false, a, b, null));
        // Changed by hand: kept.
        Assert.Equal("<p>mine</p>", ComposeRules.SignatureAfterSwitch("<p>mine</p>", false, a, b, "reply"));
        // Left off: stays off.
        Assert.Null(ComposeRules.SignatureAfterSwitch(null, true, a, b, "reply"));
        // To a sender without a reply signature: none.
        Assert.Null(ComposeRules.SignatureAfterSwitch("<p>J.</p>", false, a, b with { SignatureReplyHtml = "" }, "forward"));
    }

    [Fact]
    public void Ids_AndPatch()
    {
        var id = IdentitySignatures.NewId();
        Assert.StartsWith("sig_", id);
        Assert.True(IdentitySignatures.IsValidId(id));
        Assert.NotEqual(id, IdentitySignatures.NewId());
        Assert.False(IdentitySignatures.IsValidId("Sig-1"));
        Assert.False(IdentitySignatures.IsValidId(new string('a', 41)));

        var list = new List<Signature> { new() { Id = "sig_a", Name = "A", Html = "<p>a</p>" } };
        var p = IdentitySignatures.ListPatch(list, "sig_a", "sig_gone");
        Assert.Equal("""{"signatures":[{"id":"sig_a","name":"A","html":"\u003Cp\u003Ea\u003C/p\u003E"}],"signatureNewId":"sig_a","signatureReplyId":""}""", p.ToJsonString());
        Assert.Throws<ArgumentException>(() => IdentitySignatures.ListPatch(Enumerable.Range(0, 21).Select(i => new Signature { Id = "sig_" + i }).ToList(), null, null));

        Assert.Equal("Signature", IdentitySignatures.FreeName([], "Signature"));
        Assert.Equal("Signature 3", IdentitySignatures.FreeName(["signature", "Signature 2"], "Signature"));
    }
}

public class DraftHtmlPlacementTests
{
    private const string Quote = "<div data-quote=\"1\"><p>On Monday, Ann wrote:</p><blockquote><p>Hi</p></blockquote></div>";

    [Fact]
    public void Below_SplitsAndJoinsInTheSameOrder()
    {
        // As the Hub's reply prefill writes it with placement "below".
        var html = "<p><br></p>\n" + Quote + "\n<div class=\"mc-signature\" data-mc-signature=\"idt_1\"><p>J.</p></div>";
        var parts = DraftHtml.Split(html, reply: true);
        Assert.True(parts.SignatureBelow);
        Assert.Equal("<p>J.</p>", parts.Signature);
        Assert.Equal(Quote, parts.Quote);
        Assert.Equal(DraftHtml.EmptyBody, parts.Body);

        var joined = DraftHtml.Join(parts with { Body = "<p>Thanks</p>" });
        Assert.Equal("<p>Thanks</p>" + Quote + DraftHtml.SigOpen + "<p>J.</p></div>", joined);
        var again = DraftHtml.Split(joined, reply: true);
        Assert.True(again.SignatureBelow);
        Assert.Equal("<p>Thanks</p>", again.Body);
        Assert.Equal(Quote, again.Quote);
        Assert.Equal("<p>J.</p>", again.Signature);
        Assert.Equal(joined, DraftHtml.Join(again));
    }

    [Fact]
    public void Below_NoneMarkerStaysAfterTheQuote()
    {
        var html = "<p><br></p>" + Quote + DraftHtml.SigRemoved;
        var parts = DraftHtml.Split(html, reply: true);
        Assert.True(parts.SignatureBelow);
        Assert.True(parts.SignatureRemoved);
        Assert.Null(parts.Signature);
        Assert.Equal(Quote, parts.Quote);
        Assert.Equal(DraftHtml.EmptyBody + Quote + DraftHtml.SigRemoved, DraftHtml.Join(parts));
    }

    [Fact]
    public void Above_IsUnchanged()
    {
        var html = "<p>Hi</p>" + DraftHtml.SigOpen + "<p>J.</p></div>" + Quote;
        var parts = DraftHtml.Split(html, reply: true);
        Assert.False(parts.SignatureBelow);
        Assert.Equal("<p>J.</p>", parts.Signature);
        Assert.Equal(Quote, parts.Quote);
        Assert.Equal(html, DraftHtml.Join(parts));
        // A quote without any signature.
        var plain = DraftHtml.Split("<p>Hi</p>" + Quote, reply: true);
        Assert.False(plain.SignatureBelow);
        Assert.Null(plain.Signature);
        Assert.Equal(Quote, plain.Quote);
    }

    [Fact]
    public void Below_WithoutAQuoteJoinsLikeAbove()
    {
        var p = new DraftParts("<p>Hi</p>", "<p>J.</p>", "", SignatureBelow: true);
        Assert.Equal("<p>Hi</p>" + DraftHtml.SigOpen + "<p>J.</p></div>", DraftHtml.Join(p));
    }
}
