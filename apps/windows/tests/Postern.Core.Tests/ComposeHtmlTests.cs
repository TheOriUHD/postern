using Postern.Core.Compose;

namespace Postern.Core.Tests;

/// <summary>The conversions of <see cref="ComposeHtml"/> one by one (COMPOSE-HTML.md §1–4, §7).</summary>
public class ComposeHtmlTests
{
    private static string N(string html) => ComposeHtml.Normalize(html);

    [Theory]
    [InlineData("rgb(192, 0, 0)", "#c00000")]
    [InlineData("rgba(0,112,192,0.5)", "#0070c0")]
    [InlineData("rgb(0 176 80)", "#00b050")]
    [InlineData("#FF0", "#ffff00")]
    [InlineData("#00B050", "#00b050")]
    [InlineData("Red", "#ff0000")]
    [InlineData("rebeccapurple", "#663399")]
    [InlineData("transparent", null)]
    [InlineData("rgba(0,0,0,0)", null)]
    [InlineData("inherit", null)]
    [InlineData("nonsense", null)]
    public void ReadsColours(string css, string? hex) => Assert.Equal(hex, Colors.Parse(css));

    [Fact]
    public void WritesOneSpanInOrderWithoutDefaults()
    {
        Assert.Equal("<p><span style=\"font-family:Verdana, Geneva, sans-serif;font-size:12px;color:#0070c0;background-color:#ffff00\">x</span></p>",
            N("<p><span style=\"background:yellow\"><span style=\"color:rgb(0,112,192)\"><font face=\"Verdana\" size=\"2\">x</font></span></span></p>"));
        // Black (the default) and the editor's own font are never written.
        Assert.Equal("<p>x</p>", N("<p><span style=\"color:#000;font-family:'Segoe UI Variable Text', 'Segoe UI', sans-serif\">x</span></p>"));
        // 9pt = 12px; keywords as the browser shows them; medium is normal.
        Assert.Equal("<p><span style=\"font-size:12px\">a</span> <span style=\"font-size:18px\">b</span> c</p>",
            N("<p><span style=\"font-size:9pt\">a</span> <span style=\"font-size:large\">b</span> <span style=\"font-size:medium\">c</span></p>"));
    }

    [Fact]
    public void MatchesFontStacks()
    {
        Assert.Equal("sans", ComposeFonts.ByStack("Arial, Helvetica, sans-serif")!.Key);
        Assert.Equal("serif", ComposeFonts.ByStack("Georgia, \"Times New Roman\", serif")!.Key);
        // Only the first family given: the named font, not the generic stack that starts with it.
        Assert.Equal("arial", ComposeFonts.ByStack("arial")!.Key);
        Assert.Equal("georgia", ComposeFonts.ByStack("'Georgia'")!.Key);
        Assert.Equal("mono", ComposeFonts.ByStack("\"Courier New\", monospace")!.Key);
        Assert.Equal("calibri", ComposeFonts.ByStack("Calibri, sans-serif")!.Key);
        Assert.Null(ComposeFonts.ByStack("Roboto, Arial"));
        Assert.Equal("<p><span style=\"font-family:Roboto, 'Helvetica Neue', sans-serif\">x</span></p>", N("<p><span style='font-family: Roboto,\"Helvetica Neue\" ,sans-serif'>x</span></p>"));
    }

    [Fact]
    public void ReadsWordGoogleDocsAndOutlook()
    {
        // Google Docs wraps everything in <b style="font-weight:normal">.
        Assert.Equal("<p><b>Bold</b> plain <sup>2</sup></p>",
            N("<b style=\"font-weight:normal;\" id=\"docs-internal-guid-1\"><p dir=\"ltr\"><span style=\"font-weight:700\">Bold</span> plain <span style=\"vertical-align:super\">2</span></p></b>"));
        // Outlook: margin in pt, Calibri, windowtext.
        Assert.Equal("<p style=\"margin-left:40px\"><span style=\"font-family:Calibri, Carlito, sans-serif\">Hi</span></p>",
            N("<p class=MsoNormal style='margin-left:36.0pt'><span lang=DE style='font-family:\"Calibri\",sans-serif;color:windowtext'>Hi<o:p></o:p></span></p>"));
        Assert.Equal("<p>A</p><p>B</p>", N("<div dir=\"ltr\"><div>A</div><div>B</div></div>"));
    }

    [Fact]
    public void IndentsByLevels()
    {
        Assert.Equal("<p style=\"margin-left:80px\">x</p>", N("<blockquote style=\"margin:0 0 0 40px;border:none;padding:0\"><blockquote style=\"margin: 0 0 0 40px; border: none; padding: 0px;\">x</blockquote></blockquote>"));
        Assert.Equal("<p style=\"margin-left:40px\">x</p>", N("<p style=\"padding-left:30px\">x</p>"));
        Assert.Equal("<p style=\"margin-left:320px\">x</p>", N("<p style=\"margin-left:2000px\">x</p>"));
        Assert.Equal("<p style=\"text-align:right\">x</p>", N("<p align=\"right\">x</p>"));
        Assert.Equal("<p style=\"text-align:right\">x</p>", N("<p style=\"text-align:end\">x</p>"));
        Assert.Equal("<p style=\"text-align:center\">x</p><p>y</p>", N("<div style=\"text-align:center\"><p>x</p><p style=\"text-align:left\">y</p></div>"));
    }

    [Fact]
    public void NestsListsTheOneWay()
    {
        // Chrome puts an indented list next to the item instead of inside it.
        Assert.Equal("<ul><li>a<ul><li>b</li></ul></li><li>c</li></ul>", N("<ul><li>a</li><ul><li>b</li></ul><li>c</li></ul>"));
        Assert.Equal("<ol start=\"5\"><li>x</li></ol>", N("<ol start=\"5\"><li><p>x</p></li></ol>"));
        Assert.Equal("<ul><li><br></li></ul>", N("<ul><li></li></ul>"));
        Assert.Equal("<ul><li>a<br>b</li></ul>", N("<ul><li><p>a</p><p>b</p></li></ul>"));
    }

    [Fact]
    public void KeepsLinesAndSpaces()
    {
        // A last <br> after text shows nothing; two show an empty line.
        Assert.Equal("<p>a</p><p>a<br><br></p><p><br></p>", N("<p>a<br></p><p>a<br><br></p><p><br></p>"));
        Assert.Equal("<p>a &nbsp; b</p>", N("<p> a &nbsp;  b </p>"));
        Assert.Equal("<p>a b</p>", N("<p>a\n\tb</p>"));
        Assert.Equal("<pre>  x\n\ty &lt; z</pre>", N("<pre><code class=\"language-js\">  x\n\ty &lt; z</code></pre>"));
        Assert.Equal("<p>loose</p><hr><p>text</p>", N("loose<hr>text"));
    }

    [Fact]
    public void PicturesKeepWidthAndHeightOnlyTogether()
    {
        Assert.Equal("<p><img src=\"cid:a\" width=\"320\" height=\"200\"></p>", N("<img src=\"cid:a\" width=\"320\" height=\"200\" style=\"border:0\">"));
        Assert.Equal("<p><img src=\"cid:a\"></p>", N("<img src=\"cid:a\" height=\"200\">"));
        Assert.Equal("<p><img src=\"/api/v1/uploads/u1?sig=x&amp;exp=1\" alt=\"\" width=\"640\"></p>", N("<img src=\"/api/v1/uploads/u1?sig=x&amp;exp=1\" alt=\"\" style=\"width: 640px\">"));
        Assert.Equal("<p><img src=\"postern-asset:logo\"></p>", N("<img src=\"postern-asset:logo\">"));
        Assert.Equal("", N("<img src=\"javascript:x\"><img src=\"file:///c:/x.png\">"));
        Assert.Equal("<p><a href=\"https://x.example\"><img src=\"https://x.example/a.png\"></a></p>", N("<a href=\"https://x.example\"><img src=\"https://x.example/a.png\"></a>"));
    }

    [Fact]
    public void LinksKeepSafeSchemesOnly()
    {
        Assert.Equal("<p>a <a href=\"tel:+491\">b</a> c</p>", N("<p><a href=\"ftp://x\">a</a> <a href=\"tel:+491\">b</a> <a href=\"#top\">c</a></p>"));
        Assert.Equal("<p><a href=\"https://x.example/?a=&quot;b&quot;\">q</a></p>", N("<p><a href='https://x.example/?a=\"b\"'>q</a></p>"));
    }

    [Fact]
    public void TablesComeOutBare()
    {
        Assert.Equal("<table><tbody><tr><th>H</th></tr><tr><td rowspan=\"2\" style=\"text-align:center\">a</td><td>b</td></tr><tr><td>f</td></tr></tbody></table>",
            N("<table border=1 cellpadding=4><tfoot><tr><td>f</td></tr></tfoot><thead><tr><th align=left>H</th></tr></thead><tbody><tr><td rowspan=2 align=center>a</td><td><ul><li>b</li></ul></td></tr></tbody></table>"));
    }

    [Fact]
    public void QuotesKeepCite()
    {
        Assert.Equal("<blockquote type=\"cite\"><p>q</p></blockquote>", N("<blockquote type=\"cite\" style=\"margin:0 0 0 .8ex;border-left:1px #ccc solid\">q</blockquote>"));
    }

    [Fact]
    public void IsIdempotentOnMessyInput()
    {
        string[] samples =
        [
            "<div><b>a<i>b</b>c</i></div><p>x<p>y",
            "<ul><li>1<li>2<ol><li>2.1</ol><li>3</ul>text",
            "<table><tr><td>a<td>b<tr><td colspan=3>c</table><span style=\"color:red;font-size:14pt\"><u><a href=\"https://e.example\">l</a></u></span>",
            "<h5 style=\"text-align:justify;margin-left:1in\">h</h5><mark><s>m</s></mark><font size=7>big</font>",
        ];
        foreach (var s in samples)
        {
            var once = N(s);
            Assert.Equal(once, N(once));
        }
    }

    [Fact]
    public void ConvertsToAndFromPlainText()
    {
        var html = "<p>Hi <b>there</b></p><p><br></p><ul><li>one<ol><li>sub</li></ol></li></ul><blockquote type=\"cite\"><p>quoted<br>two</p><blockquote><p>deeper</p></blockquote></blockquote><pre>code\n  more</pre><p><a href=\"https://x.example\">link</a><img src=\"cid:x\"></p>";
        Assert.Equal("Hi there\n\n• one\n    1. sub\n> quoted\n> two\n> > deeper\ncode\n  more\nlink", ComposeHtml.ToPlainText(html));
        Assert.Equal("<p>a</p><p><br></p><p>&nbsp;b &nbsp;c&nbsp;</p>", ComposeHtml.FromPlainText("a\n\n b  c "));
        Assert.True(ComposeHtml.HasFormatting("<p><b>x</b></p>"));
        Assert.True(ComposeHtml.HasFormatting("<p style=\"text-align:center\">x</p>"));
        Assert.False(ComposeHtml.HasFormatting("<p>x<br>y</p><p><br></p>"));
    }
}

public class ComposeFontSettingsTests
{
    [Fact]
    public async Task PatchesTheIdentityFont()
    {
        var h = new StubHandler(_ => new HttpResponseMessage(System.Net.HttpStatusCode.OK)
        {
            Content = new StringContent("""{"id":"idn_1","mailboxId":"mbx_1","email":"a@b.test","name":"A","signatureHtml":"","isDefault":true,"sortOrder":0,"composeFont":"georgia","composeFontSize":18}"""),
        });
        var api = new Postern.Core.Api.PosternApiClient(new HttpClient(h), new Uri("http://127.0.0.1:63009/"), "t");
        var i = await api.SetIdentityComposeFontAsync("idn_1", "georgia", 18);
        Assert.Equal(HttpMethod.Patch, h.Requests[0].Method);
        Assert.EndsWith("/api/v1/identities/idn_1", h.Requests[0].RequestUri!.AbsoluteUri);
        Assert.Equal("""{"composeFont":"georgia","composeFontSize":18}""", h.Bodies[0]);
        Assert.Equal(("georgia", 18), (i.ComposeFont, i.ComposeFontSize));
        await Assert.ThrowsAsync<ArgumentException>(() => api.SetIdentityComposeFontAsync("idn_1", "comic", 0));
        await Assert.ThrowsAsync<ArgumentException>(() => api.SetIdentityComposeFontAsync("idn_1", "", 15));
    }

    [Fact]
    public void ReadsIdentitiesWithAndWithoutAFont()
    {
        var old = Postern.Core.Models.Identity.FromJson(System.Text.Json.Nodes.JsonNode.Parse("""{"id":"i","email":"x@y.test"}""")!.AsObject());
        Assert.Equal(("", 0), (old.ComposeFont, old.ComposeFontSize));
        Assert.Equal(10, ComposeFonts.All.Count);
        Assert.Equal(["sans", "serif", "mono", "arial", "calibri", "georgia", "helvetica", "times", "trebuchet", "verdana"], ComposeFonts.All.Select(f => f.Key));
        Assert.Equal([12, 0, 18, 24], ComposeFonts.Sizes.Select(s => s.Px));
    }
}
