using System.Buffers.Binary;
using System.IO.Compression;
using System.Net;
using Postern.Core.Api;
using Postern.Core.Compose;
using Postern.Core.Models;

namespace Postern.Core.Tests;

public class SignaturePictureTests
{
    private const string Host = "https://signature.postern.invalid/img/";

    [Fact]
    public void ImgTag_EscapesAndCarriesTheSize()
    {
        var up = new UploadResult { Id = "upl_abc123", Width = 180, Height = 60 };
        Assert.Equal("<p><img src=\"/api/v1/uploads/upl_abc123\" width=\"180\" height=\"60\" alt=\"Logo &quot;A&amp;B&quot; &lt;x&gt;\"></p>",
            SignaturePictures.ImgTag(up, "Logo \"A&B\" <x>"));
        Assert.Equal("<p><img src=\"/api/v1/uploads/upl_a\" alt=\"x\"></p>", SignaturePictures.ImgTag(new UploadResult { Id = "upl_a" }, "x"));
    }

    [Theory]
    [InlineData(SignaturePictureKind.Handwriting, "drawing.png", "Handwritten signature")]
    [InlineData(SignaturePictureKind.Picture, "C:\\Users\\a\\Company logo.final.png", "Company logo.final")]
    [InlineData(SignaturePictureKind.Picture, "/tmp/me.jpeg", "me")]
    [InlineData(SignaturePictureKind.Picture, ".png", "Picture")]
    [InlineData(SignaturePictureKind.Picture, null, "Picture")]
    public void AltText(SignaturePictureKind kind, string? file, string alt) => Assert.Equal(alt, SignaturePictures.AltText(kind, file));

    [Fact]
    public void AltText_Localized() => Assert.Equal("Handschriftliche Unterschrift", SignaturePictures.AltText(SignaturePictureKind.Handwriting, "x.png", "Handschriftliche Unterschrift"));

    [Fact]
    public void FormValues()
    {
        Assert.Equal("picture", SignaturePictures.FormValue(SignaturePictureKind.Picture));
        Assert.Equal("handwriting", SignaturePictures.FormValue(SignaturePictureKind.Handwriting));
    }

    [Theory]
    [InlineData("/api/v1/uploads/upl_0a9z", "upl_0a9z")]
    [InlineData(" /api/v1/uploads/upl_1 ", "upl_1")]
    [InlineData("/api/v1/uploads/upl_1/x", null)]
    [InlineData("/api/v1/uploads/att_1", null)]
    [InlineData("https://evil.example/api/v1/uploads/upl_1", null)]
    [InlineData("/api/v1/uploads/upl_ABC", null)]
    [InlineData("", null)]
    public void UploadIdOf(string src, string? id) => Assert.Equal(id, SignaturePictures.UploadIdOf(src));

    [Fact]
    public void UploadIds_FindsEachOnce()
    {
        var html = "<p>Hi</p><p><img src=\"/api/v1/uploads/upl_1\" alt=\"a\"></p><img alt=\"b\" src=\"https://x.test/p.png\"><IMG SRC=\"/api/v1/uploads/upl_2\"><img src=\"/api/v1/uploads/upl_1\">";
        Assert.Equal(["upl_1", "upl_2"], SignaturePictures.UploadIds(html));
        Assert.Empty(SignaturePictures.UploadIds(null));
    }

    [Fact]
    public void Display_RoundTrips()
    {
        var html = "<p>Jane</p><p><img src=\"/api/v1/uploads/upl_9\" width=\"120\" height=\"40\" alt=\"Handwritten signature\"></p><p><img src=\"https://cdn.test/logo.png\"></p>";
        var shown = SignaturePictures.ToDisplay(html, Host);
        Assert.Contains("src=\"" + Host + "upl_9\"", shown);
        Assert.Contains("src=\"https://cdn.test/logo.png\"", shown);
        Assert.Equal(html, SignaturePictures.FromDisplay(shown, Host));
        Assert.Equal("upl_9", SignaturePictures.IdOfDisplay(Host + "upl_9", Host));
        Assert.Null(SignaturePictures.IdOfDisplay(Host + "upl_9/../x", Host));
        Assert.Null(SignaturePictures.IdOfDisplay("https://other.invalid/img/upl_9", Host));
        // Only upload ids are mapped back; anything else at the display host stays as it was.
        Assert.Equal("<img src=\"" + Host + "bad id\">", SignaturePictures.FromDisplay("<img src=\"" + Host + "bad id\">", Host));
    }

    [Fact]
    public void PasteSanitizer_KeepsSignaturePictures()
    {
        var clean = PasteSanitizer.Sanitize("<p><img src=\"/api/v1/uploads/upl_7\" width=\"100\" height=\"30\" alt=\"Me\" onerror=\"x()\"></p><img src=\"/etc/passwd\"><img src=\"/api/v1/attachments/att_1\">");
        Assert.Equal("<p><img src=\"/api/v1/uploads/upl_7\" width=\"100\" height=\"30\" alt=\"Me\"></p>", clean);
    }

    [Fact]
    public void DraftHtml_KeepsSignaturePictureSources()
    {
        var sig = "<p>Jane</p><p><img src=\"/api/v1/uploads/upl_9\" width=\"120\" height=\"40\" alt=\"Handwritten signature\"></p>";
        var joined = DraftHtml.Join(new DraftParts("<p>Hello</p>", sig, ""));
        var parts = DraftHtml.Split(joined);
        Assert.Equal(sig, parts.Signature);
        // Mapping inline pictures of the text to cid: leaves the signature's alone.
        Assert.Equal(joined, DraftHtml.MapImageSources(joined, new Dictionary<string, string> { ["https://compose.postern.invalid/img/upl_1"] = "cid:x" }));
    }

    [Theory]
    [InlineData("a.PNG", "image/png")]
    [InlineData("a.jpg", "image/jpeg")]
    [InlineData("a.jpeg", "image/jpeg")]
    [InlineData("a.gif", "image/gif")]
    [InlineData("a.webp", null)]
    [InlineData("a.heic", null)]
    [InlineData("a.bmp", null)]
    public void HubContentType(string name, string? type) => Assert.Equal(type, SignaturePictures.HubContentType(name));

    [Fact]
    public void Sniff()
    {
        Assert.Equal("image/png", SignaturePictures.SniffContentType(new byte[] { 0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0 }));
        Assert.Equal("image/jpeg", SignaturePictures.SniffContentType(new byte[] { 0xFF, 0xD8, 0xFF, 0xE0 }));
        Assert.Equal("image/gif", SignaturePictures.SniffContentType("GIF89a"u8));
        Assert.Null(SignaturePictures.SniffContentType("hello"u8));
        Assert.Equal("logo.png", SignaturePictures.PngName("C:/x/logo.webp"));
    }

    [Fact]
    public async Task Upload_SendsTheSignatureFieldAndDecodesTheSize()
    {
        var h = new StubHandler(_ => new HttpResponseMessage(HttpStatusCode.Created)
        {
            Content = new StringContent("""{"id":"upl_77","filename":"signature.png","contentType":"image/png","size":1234,"contentId":"c1@postern","width":160,"height":48}"""),
        });
        var api = new PosternApiClient(new HttpClient(h), new Uri("http://127.0.0.1:63009/"), "t");
        var up = await api.UploadSignaturePictureAsync(new MemoryStream([1, 2, 3]), "signature.png", "image/png", SignaturePictureKind.Handwriting);
        Assert.Equal("upl_77", up.Id);
        Assert.Equal(160, up.Width);
        Assert.Equal(48, up.Height);
        var req = Assert.Single(h.Requests);
        Assert.Equal(HttpMethod.Post, req.Method);
        Assert.EndsWith("/api/v1/uploads", req.RequestUri!.AbsoluteUri);
        Assert.Contains("name=signature", h.Bodies[0]);
        Assert.Contains("handwriting", h.Bodies[0]);
        Assert.Contains("filename=signature.png", h.Bodies[0]);
        Assert.DoesNotContain("name=inline", h.Bodies[0]);
    }

    [Fact]
    public async Task Upload_EmptyDrawingIsAnError()
    {
        var h = new StubHandler(_ => new HttpResponseMessage(HttpStatusCode.BadRequest)
        {
            Content = new StringContent("""{"error":{"code":"bad_request","message":"The signature is empty: draw or choose a picture with something on it"}}"""),
        });
        var api = new PosternApiClient(new HttpClient(h), new Uri("http://127.0.0.1:63009/"), "t");
        var e = await Assert.ThrowsAsync<PosternApiException>(() => api.UploadSignaturePictureAsync(new MemoryStream([1]), "s.png", "image/png", SignaturePictureKind.Handwriting));
        Assert.Equal(HttpStatusCode.BadRequest, e.Status);
    }
}

public class SignatureInkTests
{
    [Fact]
    public void Strokes_UndoAndClear()
    {
        var ink = new SignatureInk();
        Assert.True(ink.IsEmpty);
        ink.BeginStroke(new(10, 10));
        Assert.True(ink.AddPoint(new(20, 10)));
        Assert.False(ink.AddPoint(new(20.2, 10.1)));
        ink.EndStroke();
        ink.BeginStroke(new(5, 5));
        ink.EndStroke();
        Assert.Equal(2, ink.Strokes.Count);
        Assert.True(ink.Undo());
        Assert.Single(ink.Strokes);
        Assert.Equal(2, ink.Strokes[0].Count);
        ink.Clear();
        Assert.True(ink.IsEmpty);
        Assert.False(ink.Undo());
        Assert.False(ink.AddPoint(new(1, 1)));
    }

    [Fact]
    public void Smooth_KeepsTheEndsAndStaysInside()
    {
        var pts = new List<InkPoint> { new(0, 0), new(10, 10), new(20, 0), new(30, 10) };
        var s = SignatureInk.Smooth(pts);
        Assert.Equal(pts[0], s[0]);
        Assert.Equal(pts[^1], s[^1]);
        Assert.True(s.Count > pts.Count);
        Assert.All(s, p => Assert.InRange(p.Y, 0, 10));
    }

    [Fact]
    public void Png_IsTransparentWithInkAtTwiceTheSize()
    {
        var ink = new SignatureInk();
        ink.BeginStroke(new(10, 20));
        ink.AddPoint(new(90, 20));
        ink.EndStroke();
        var png = ink.ToPng(100, 40);
        Assert.Equal(new byte[] { 0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A }, png[..8]);
        Assert.Equal(200, BinaryPrimitives.ReadInt32BigEndian(png.AsSpan(16)));
        Assert.Equal(80, BinaryPrimitives.ReadInt32BigEndian(png.AsSpan(20)));
        Assert.Equal(6, png[25]); // RGBA
        // IHDR CRC
        Assert.Equal(Png.Crc32(png.AsSpan(12, 17)), BinaryPrimitives.ReadUInt32BigEndian(png.AsSpan(29)));

        var pixels = Decode(png, 200, 80);
        Assert.Equal(0, Alpha(pixels, 200, 2, 2)); // corner: no paper
        Assert.Equal(255, Alpha(pixels, 200, 100, 40)); // on the line
        Assert.Equal(0, Alpha(pixels, 200, 100, 60)); // below it
        Assert.Equal(0x14, pixels[(40 * 200 + 100) * 4]);
    }

    [Fact]
    public void Png_ADotIsDrawn()
    {
        var ink = new SignatureInk();
        ink.BeginStroke(new(5, 5));
        ink.EndStroke();
        var pixels = Decode(ink.ToPng(10, 10), 20, 20);
        Assert.Equal(255, Alpha(pixels, 20, 10, 10));
    }

    private static int Alpha(byte[] rgba, int w, int x, int y) => rgba[(y * w + x) * 4 + 3];

    private static byte[] Decode(byte[] png, int w, int h)
    {
        var at = 8;
        using var idat = new MemoryStream();
        while (at < png.Length)
        {
            var len = BinaryPrimitives.ReadInt32BigEndian(png.AsSpan(at));
            var type = System.Text.Encoding.ASCII.GetString(png, at + 4, 4);
            if (type == "IDAT") idat.Write(png, at + 8, len);
            at += 12 + len;
        }
        idat.Position = 0;
        using var z = new ZLibStream(idat, CompressionMode.Decompress);
        using var raw = new MemoryStream();
        z.CopyTo(raw);
        var bytes = raw.ToArray();
        Assert.Equal(h * (w * 4 + 1), bytes.Length);
        var o = new byte[w * h * 4];
        for (var y = 0; y < h; y++)
        {
            Assert.Equal(0, bytes[y * (w * 4 + 1)]);
            Array.Copy(bytes, y * (w * 4 + 1) + 1, o, y * w * 4, w * 4);
        }
        return o;
    }
}
