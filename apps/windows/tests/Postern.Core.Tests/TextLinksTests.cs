using Postern.Core.Models;
using Postern.Core.Rendering;
using Xunit;

namespace Postern.Core.Tests;

public sealed class TextLinksTests
{
    private static List<string> Links(string s) => TextLinks.Split(s).Where(p => p.Href is not null).Select(p => p.Href!).ToList();

    [Fact]
    public void KeepsBracketsOfTheAddressAndDropsPunctuation()
    {
        Assert.Equal(["https://en.wikipedia.org/wiki/Foo_(bar)"], Links("See https://en.wikipedia.org/wiki/Foo_(bar)."));
        Assert.Equal(["https://example.com/paren", "https://example.com/angle", "http://example.com/end"],
            Links("(https://example.com/paren) <https://example.com/angle> http://example.com/end."));
        Assert.Equal(["https://www.example.com", "mailto:bob@example.com"], Links("www.example.com, or bob@example.com."));
        Assert.Empty(Links("awww.no and @handle and a@b"));
        const string s = "a www.example.com (b) bob@example.com. c";
        Assert.Equal(s, string.Concat(TextLinks.Split(s).Select(p => p.Text)));
    }

    [Fact]
    public void AnEncryptedMessageSaysSo()
    {
        var doc = MailDocument.Build(new MessageBody { Encrypted = "smime" }, null)!;
        Assert.Contains("class=\"mc-encrypted\"", doc);
        Assert.DoesNotContain("class=\"mc-encrypted\"", MailDocument.Build(new MessageBody { Text = "hi" }, null)!);
    }
}
