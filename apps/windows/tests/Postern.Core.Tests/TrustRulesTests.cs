using Postern.Core.Desktop;
using Postern.Core.Display;

namespace Postern.Core.Tests;

/// <summary>"Always load from …" domain (same rule as packages/core and PosternKit) and the attachment Mark-of-the-Web.</summary>
public class TrustRulesTests
{
    [Theory]
    [InlineData("no-reply@news.email.amazon.co.uk", "amazon.co.uk")]
    [InlineData("a@GitHub.com", "github.com")]
    [InlineData("a@mail.example.de", "example.de")]
    [InlineData("someone@gmail.com", null)]
    [InlineData("someone@gmx.at", null)]
    [InlineData("someone@mail.yahoo.co.uk", null)]
    [InlineData("someone@localhost", null)]
    [InlineData("no address", null)]
    [InlineData("a@bad_host.com", null)]
    public void SenderDomain_IsTheSiteButNeverAPublicMailService(string email, string? site)
    {
        Assert.Equal(site, SenderDomain.Site(email));
    }

    [Fact]
    public void MarkOfTheWeb_IsTheInternetZone()
    {
        Assert.Equal("[ZoneTransfer]\r\nZoneId=3\r\n", MarkOfTheWeb.Content());
        Assert.Contains("HostUrl=mailto:a@example.com\r\n", MarkOfTheWeb.Content("mailto:a@example.com"));
    }

    [Fact]
    public void MarkOfTheWeb_IsWrittenNextToTheFileOnWindows()
    {
        var path = Path.Combine(Path.GetTempPath(), $"motw-{Guid.NewGuid():N}.docx");
        File.WriteAllText(path, "x");
        try
        {
            var written = MarkOfTheWeb.Apply(path);
            if (!OperatingSystem.IsWindows())
            {
                Assert.False(written);
                return;
            }
            Assert.True(written);
            Assert.Equal(MarkOfTheWeb.Content(), File.ReadAllText(path + ":Zone.Identifier"));
        }
        finally
        {
            File.Delete(path);
        }
    }
}

public class WarningBarTests
{
    [Fact]
    public void FirstTimeSender_IsNotADangerWarning()
    {
        var m = new Postern.Core.Models.Message
        {
            Warnings =
            [
                new() { Kind = "first_time_sender", Message = "First message from this sender." },
                new() { Kind = "lookalike_domain", Message = "Looks like paypal.com." },
            ],
        };
        Assert.Equal(["lookalike_domain"], m.DangerWarnings.Select(w => w.Kind));
    }
}

public class SenderVipTests
{
    [Fact]
    public void PerMessageVip_IsTheSendersOwnFlag()
    {
        var vips = new Postern.Core.State.SenderVips();
        var thread = new Postern.Core.Models.ThreadSummary
        {
            IsVip = true, // Anna is a VIP; Ben is not
            Participants = [new() { Email = "anna@x.test" }, new() { Email = "ben@x.test" }],
        };
        Assert.False(vips.Shown("ben@x.test", thread)); // unknown, several people: not assumed
        var answer = System.Text.Json.Nodes.JsonNode.Parse("""{"contacts":[{"emails":["Anna@x.test"],"vip":true},{"emails":["ben@x.test"],"vip":false}]}""");
        vips.NoteFromContacts("anna@x.test", answer);
        vips.NoteFromContacts("ben@x.test", answer);
        vips.NoteFromContacts("carl@x.test", answer);
        Assert.True(vips.Shown("anna@x.test", thread));
        Assert.False(vips.Shown("ben@x.test", thread));
        Assert.False(vips.Get("carl@x.test"));
        vips.Note("ben@x.test", true);
        Assert.True(vips.Shown("BEN@x.test", thread));
        // Only one person and the conversation is VIP: that person is.
        Assert.True(vips.Shown("dora@x.test", new Postern.Core.Models.ThreadSummary { IsVip = true, Participants = [new() { Email = "dora@x.test" }] }));
    }
}
