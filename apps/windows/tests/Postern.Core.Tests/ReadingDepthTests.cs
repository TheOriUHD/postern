using System.Net;
using System.Text.Json;
using System.Text.Json.Nodes;
using Postern.Core.Api;
using Postern.Core.Import;
using Postern.Core.Json;
using Postern.Core.Models;
using Postern.Core.Rendering;

namespace Postern.Core.Tests;

public class LinkSafetyTests
{
    [Theory]
    [InlineData("https://www.PayPal.com/login?x=1", "www.paypal.com")]
    [InlineData("http://example.com:8080/a", "example.com:8080")]
    [InlineData("https://example.com:443/a", "example.com")]
    [InlineData("https://bücher.de/", "xn--bcher-kva.de")]
    [InlineData("www.example.org/path", "www.example.org")]
    [InlineData("https://xn--pypal-4ve.com/", "xn--pypal-4ve.com")]
    public void HostOf_LowercaseAsciiWithPortOnlyWhenNotDefault(string url, string host) =>
        Assert.Equal(host, LinkSafety.HostOf(url));

    [Theory]
    [InlineData("mailto:sam@example.com")]
    [InlineData("javascript:alert(1)")]
    [InlineData("")]
    [InlineData("tel:+49301234")]
    public void HostOf_NullForOtherSchemes(string url) => Assert.Null(LinkSafety.HostOf(url));

    [Theory]
    [InlineData("login.secure.paypal.com", "paypal.com")]
    [InlineData("shop.amazon.co.uk", "amazon.co.uk")]
    [InlineData("example.de", "example.de")]
    [InlineData("192.168.1.10", "192.168.1.10")]
    [InlineData("a.b.example.com:8443", "example.com")]
    public void RegistrableDomain(string host, string domain) => Assert.Equal(domain, LinkSafety.RegistrableDomain(host));

    [Fact]
    public void HoverParts_StrongRegistrableDomain()
    {
        var parts = LinkSafety.HoverParts("https://login.paypal.com.evil.example/path?q=1");
        Assert.Equal("evil.example", parts.Single(p => p.Strong).Text);
        Assert.Equal("https://login.paypal.com.evil.example/path?q=1", string.Concat(parts.Select(p => p.Text)));
    }

    [Fact]
    public void HoverParts_UsesHubHost()
    {
        var parts = LinkSafety.HoverParts("https://bücher.de/x", host: "xn--bcher-kva.de");
        Assert.Contains(parts, p => p.Strong && p.Text == "xn--bcher-kva.de");
    }

    [Fact]
    public void Index_ReadsHubAttributesAndFindsClickedAddress()
    {
        const string html = """
            <p><a href="https://evil.example/login?a=1&amp;b=2" data-host="evil.example" data-mismatch="paypal.com">paypal.com</a>
            <a href='https://news.example.org'>Read</a> <a href="mailto:x@y.z">mail</a></p>
            """;
        var index = LinkSafety.Index(html);
        var hit = LinkSafety.Find(index, "https://evil.example/login?a=1&b=2");
        Assert.NotNull(hit);
        Assert.Equal("evil.example", hit!.Host);
        Assert.Equal("paypal.com", hit.Mismatch);
        // The WebView reports a bare host with a slash.
        var plain = LinkSafety.Find(index, "https://news.example.org/");
        Assert.Equal("news.example.org", plain!.Host);
        Assert.Null(plain.Mismatch);
        Assert.Null(LinkSafety.Find(index, "https://other.example/"));
    }
}

public class QuoteTextTests
{
    [Fact]
    public void Detect_TrailingQuoteWithEnglishHeader()
    {
        var text = "Sounds good.\n\nSam\n\nOn Mon, 3 Mar 2025 at 10:00, Alex <a@x.de> wrote:\n> Shall we meet?\n>\n> Alex\n";
        Assert.Equal(4, QuoteText.Detect(text));
        var (visible, quoted) = QuoteText.Split(text, null);
        Assert.Equal("Sounds good.\n\nSam", visible);
        Assert.StartsWith("On Mon", quoted);
    }

    [Fact]
    public void Detect_GermanHeaderAndOutlookBlock()
    {
        Assert.Equal(2, QuoteText.Detect("Passt.\n\nAm 03.03.2025 um 10:00 schrieb Alex Beispiel:\n> Treffen wir uns?"));
        Assert.Equal(2, QuoteText.Detect("Danke!\n\n-----Ursprüngliche Nachricht-----\nVon: Alex\nGesendet: Montag\n\nText"));
        Assert.Equal(2, QuoteText.Detect("Thanks\n\nFrom: Alex <a@x.de>\nSent: Monday\nTo: Sam\n\nOld text"));
    }

    [Fact]
    public void Detect_NothingWhenWholeMessageIsQuoted()
    {
        Assert.Null(QuoteText.Detect("> only a quote\n> more"));
        Assert.Null(QuoteText.Detect("No quote here.\nJust text."));
        Assert.Null(QuoteText.Detect("> quote in the middle\nreply below"));
    }

    [Fact]
    public void Split_UsesHubQuoteLine()
    {
        var (visible, quoted) = QuoteText.Split("a\nb\nc\nd", 2);
        Assert.Equal("a\nb", visible);
        Assert.Equal("c\nd", quoted);
        Assert.Null(QuoteText.Split("a\nb", 0).Quoted);
        Assert.Null(QuoteText.Split("a\nb", 9).Quoted);
    }
}

public class ReadingDocumentTests
{

    [Fact]
    public void HubMarkFoldsAnywhere_FallbackMarkersOnlyWhenNotFirst()
    {
        var marked = MailDocument.Build(new MessageBody { Html = "<div><div data-quote=\"\">Am Montag schrieb Alex:</div></div>" }, null)!;
        Assert.Contains("#mc-q:not(:checked)~#mc-root [data-quote]{display:none!important;}", marked);
        Assert.Contains("id=\"mc-q\"", marked);
        var old = MailDocument.Build(new MessageBody { Html = "<p>Hi</p><div class=\"gmail_quote\">x</div>" }, null)!;
        Assert.Contains(".gmail_quote", old);
        Assert.Contains(":not(:first-child)", old);
    }

    [Fact]
    public void TextBodyFoldsFromQuoteLine()
    {
        var doc = MailDocument.Build(new MessageBody { Text = "Yes.\nOn Monday Alex wrote:\n> Hi?", QuoteLine = 1 }, null)!;
        Assert.Contains("<div data-quote=\"\"><pre class=\"mc-text\" dir=\"auto\">On Monday Alex wrote:", doc);
        Assert.Contains("class=\"mc-qt\"", doc);
        var none = MailDocument.Build(new MessageBody { Text = "Just text" }, null)!;
        Assert.DoesNotContain("id=\"mc-q\"", none);
    }

    [Fact]
    public void ZoomAndPrintHeader()
    {
        var doc = MailDocument.Build(new MessageBody { Text = "x" }, null, zoom: 1.25, header: new MailDocument.PrintHeader("Plans", "Sam <s@x.de>", "Alex", null, "Monday"))!;
        Assert.Contains("html{zoom:1.25;}", doc);
        Assert.Contains("<div class=\"mc-ph\"><h1>Plans</h1><b>Sam &lt;s@x.de&gt;</b>", doc);
        Assert.DoesNotContain("zoom:", MailDocument.Build(new MessageBody { Text = "x" }, null)!.Replace("'zoom'", ""));
    }

    [Fact]
    public void NoLimitForServedDocuments()
    {
        var big = new MessageBody { Html = new string('a', MailDocument.MaxDocumentChars + 10) };
        Assert.Null(MailDocument.Build(big, null));
        Assert.NotNull(MailDocument.Build(big, null, limit: false));
    }
}

public class ReadingProtocolTests
{
    [Fact]
    public void DecodesSignatureQuoteLineAndEmbeddedMessage()
    {
        var body = JsonSerializer.Deserialize("""{"messageId":"m1","text":"a","remoteContent":"none","trackersBlocked":0,"quoteLine":3,"signature":{"kind":"smime","status":"untrusted","signer":"Sam <s@x.de>","keyId":"AB12","detail":"certificate expired"}}""", PosternJsonContext.Default.MessageBody)!;
        Assert.Equal(3, body.QuoteLine);
        Assert.Equal("untrusted", body.Signature!.Status);
        var em = JsonSerializer.Deserialize("""{"subject":"Fwd","from":{"email":"a@x.de"},"to":[],"cc":[],"date":"","html":"<p>x</p>","remoteContent":"blocked","trackersBlocked":1,"attachments":[{"id":"att_1","filename":"inner.eml","contentType":"message/rfc822","size":10,"inline":false,"message":true,"url":"/api/v1/attachments/att_1?exp=1&sig=2"}]}""", PosternJsonContext.Default.EmbeddedMessage)!;
        Assert.True(em.Attachments[0].AsAttachment().IsMessage);
        Assert.Equal("blocked", em.AsBody().RemoteContent);
        var att = JsonSerializer.Deserialize("""{"id":"a","filename":"x.eml","contentType":"message/rfc822","size":1,"inline":false,"message":true}""", PosternJsonContext.Default.Attachment)!;
        Assert.True(att.IsMessage);
    }

    [Fact]
    public void AiConfigured()
    {
        Assert.True(PosternApiClient.AiConfigured(new JsonObject { ["provider"] = "anthropic", ["model"] = "", ["hasKey"] = true }));
        Assert.False(PosternApiClient.AiConfigured(new JsonObject { ["provider"] = "anthropic", ["model"] = "", ["hasKey"] = false }));
        Assert.True(PosternApiClient.AiConfigured(new JsonObject { ["provider"] = "openai-compatible", ["baseUrl"] = "http://ollama:11434/v1", ["hasKey"] = false }));
        Assert.False(PosternApiClient.AiConfigured(null));
    }

    [Fact]
    public async Task TextFormatAndHeadersRoutes()
    {
        var h = new StubHandler(r => r.RequestUri!.AbsolutePath.EndsWith("/headers", StringComparison.Ordinal)
            ? new HttpResponseMessage(HttpStatusCode.OK) { Content = new StringContent("""{"origin":{"mailedBy":"x.de","spf":"pass","encrypted":true},"headers":[{"name":"From","value":"a"}]}""") }
            : new HttpResponseMessage(HttpStatusCode.OK) { Content = new StringContent("""{"messageId":"m 1","text":"t","remoteContent":"none","trackersBlocked":0}""") });
        var api = new PosternApiClient(new HttpClient(h), new Uri("http://127.0.0.1:1/"), "tok");
        await api.GetMessageTextAsync("m 1");
        Assert.Equal("/api/v1/messages/m%201/body?format=text", h.Requests[0].RequestUri!.PathAndQuery);
        var headers = await api.GetMessageHeadersAsync("m1");
        Assert.Equal("pass", headers.Origin.Spf);
        Assert.True(headers.Origin.Encrypted);
    }
}

public class MailImportTests
{
    private static string TempFile(string name, int size)
    {
        var dir = Path.Combine(Path.GetTempPath(), "postern-import-" + Guid.NewGuid().ToString("N"));
        Directory.CreateDirectory(dir);
        var path = Path.Combine(dir, name);
        File.WriteAllBytes(path, Enumerable.Range(0, size).Select(i => (byte)('a' + i % 26)).ToArray());
        return path;
    }

    [Fact]
    public void FormatAndChunks()
    {
        Assert.Equal("eml", MailImport.FormatFor(["a.eml", "b.EML"]));
        Assert.Equal("mbox", MailImport.FormatFor(["Inbox", "x.mbox"]));
        Assert.Equal("pst", MailImport.FormatFor(["o.pst"]));
        Assert.Null(MailImport.FormatFor(["a.eml", "b.mbox"]));
        Assert.Equal([(0L, 4), (4L, 4), (8L, 2)], MailImport.Chunks(10, 4).ToList());
        Assert.Equal([(8L, 2)], MailImport.Chunks(10, 4, from: 8).ToList());
    }

    [Fact]
    public async Task Mbox_ChunksAtOffsetsAndResumesAfterConflict()
    {
        var path = TempFile("Inbox.mbox", 10);
        long received = 0;
        var conflictOnce = true;
        var finished = false;
        var polls = 0;
        var h = new StubHandler(r =>
        {
            var p = r.RequestUri!.PathAndQuery;
            string Job(string state, int imported = 0) => $$"""{"id":"imp_1","folderId":"f1","format":"mbox","state":"{{state}}","received":{{received}},"imported":{{imported}},"failed":1,"total":4}""";
            HttpResponseMessage Ok(string json, HttpStatusCode s = HttpStatusCode.OK) => new(s) { Content = new StringContent(json) };
            if (r.Method == HttpMethod.Post && p == "/api/v1/import") return Ok(Job("uploading"), HttpStatusCode.Created);
            if (r.Method == HttpMethod.Put && p.StartsWith("/api/v1/import/imp_1/data?offset=", StringComparison.Ordinal))
            {
                var offset = long.Parse(p[(p.IndexOf('=') + 1)..]);
                var len = r.Content!.Headers.ContentLength ?? 0;
                if (offset == 4 && conflictOnce)
                {
                    // The first chunk's answer was "lost": the Hub already has 8 bytes.
                    conflictOnce = false;
                    received = 8;
                    return Ok("""{"error":{"code":"conflict","message":"offset"}}""", HttpStatusCode.Conflict);
                }
                Assert.Equal(received, offset);
                received = offset + len;
                return Ok(Job("uploading"));
            }
            if (r.Method == HttpMethod.Post && p == "/api/v1/import/imp_1/finish") { finished = true; return Ok(Job("running")); }
            if (r.Method == HttpMethod.Get && p == "/api/v1/import/imp_1") return Ok(finished && ++polls > 1 ? Job("done", 3) : Job(finished ? "running" : "uploading"));
            return Ok("{}", HttpStatusCode.NotFound);
        });
        var api = new PosternApiClient(new HttpClient(h), new Uri("http://127.0.0.1:1/"), "tok");
        // The Hub accepted 4 bytes, then says it has 8 (as if a retried chunk had landed): the upload goes on at 8.
        var reports = new List<ImportProgress>();
        var import = new MailImport(api) { ChunkBytes = 4, PollInterval = TimeSpan.Zero };
        var outcome = await import.RunAsync("f1", [path], new Progress<ImportProgress>(reports.Add));
        Assert.Equal(new ImportOutcome(3, 1, null, false), outcome);
        var offsets = h.Requests.Where(r => r.Method == HttpMethod.Put).Select(r => r.RequestUri!.Query).ToList();
        Assert.Equal(["?offset=0", "?offset=4", "?offset=8"], offsets);
        Assert.Equal(10, received);
    }

    [Fact]
    public async Task Eml_OneRequestPerFile_CancelDeletesJob()
    {
        var a = TempFile("a.eml", 5);
        var b = TempFile("b.eml", 6);
        using var cts = new CancellationTokenSource();
        var h = new StubHandler(r =>
        {
            var p = r.RequestUri!.PathAndQuery;
            HttpResponseMessage Ok(string json) => new(HttpStatusCode.OK) { Content = new StringContent(json) };
            const string job = """{"id":"imp_2","folderId":"f1","format":"eml","state":"uploading","received":0,"imported":0,"failed":0}""";
            if (p == "/api/v1/import/imp_2/files")
            {
                cts.Cancel(); // the user presses Cancel during the first file
                return Ok(job);
            }
            return Ok(job);
        });
        var api = new PosternApiClient(new HttpClient(h), new Uri("http://127.0.0.1:1/"), "tok");
        var outcome = await new MailImport(api) { PollInterval = TimeSpan.Zero }.RunAsync("f1", [a, b], null, cts.Token);
        Assert.True(outcome.Cancelled);
        Assert.Contains(h.Requests, r => r.Method == HttpMethod.Delete && r.RequestUri!.AbsolutePath == "/api/v1/import/imp_2");
        Assert.Equal(1, h.Requests.Count(r => r.RequestUri!.AbsolutePath == "/api/v1/import/imp_2/files"));
        Assert.Contains("\"format\":\"eml\"", h.Bodies[0]);
    }
}

public class TextZoomTests
{
    [Fact]
    public void StepsUpDownAndReset()
    {
        Assert.Equal(1.1, TextZoom.Step(1, 1));
        Assert.Equal(0.9, TextZoom.Step(1, -1));
        Assert.Equal(3, TextZoom.Step(3, 1));
        Assert.Equal(0.5, TextZoom.Step(0.5, -1));
        Assert.Equal(1.25, TextZoom.Step(1.2, 1));
        Assert.Equal(1, TextZoom.Step(2, 0));
        Assert.Equal(1, TextZoom.Clamp(9));
        Assert.Equal("125 %", TextZoom.Percent(1.25));
    }
}
