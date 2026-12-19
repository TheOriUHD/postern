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
