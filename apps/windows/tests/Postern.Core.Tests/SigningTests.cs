using System.Net;
using System.Text.Json.Nodes;
using Postern.Core.Api;
using Postern.Core.Compose;
using Postern.Core.Models;
using Postern.Core.Settings;

namespace Postern.Core.Tests;

/// <summary>S/MIME signing (docs/dev/SMIME.md): when the toggle shows, what a draft carries, the routes.</summary>
public class SigningTests
{
    private static readonly DateTimeOffset Now = new(2026, 6, 1, 12, 0, 0, TimeSpan.Zero);

    private static SmimeCertificate Cert(bool byDefault = true, bool expired = false, int days = 200) =>
        new() { Id = "smime_1", Emails = ["pat@example.test"], SignByDefault = byDefault, Expired = expired, NotAfter = Now.AddDays(days) };

    [Fact]
    public void Expiry_WarnsFromThirtyDays()
    {
        Assert.Equal(Signing.Expiry.Fine, Signing.ExpiryOf(Cert(days: 31), Now));
        Assert.Equal(Signing.Expiry.Soon, Signing.ExpiryOf(Cert(days: 30), Now));
        Assert.Equal(Signing.Expiry.Expired, Signing.ExpiryOf(Cert(days: -1), Now));
        Assert.Equal(Signing.Expiry.Expired, Signing.ExpiryOf(Cert(expired: true), Now));
    }

    [Fact]
    public void Toggle_ShownOnlyWithACertificate_OnByDefault()
    {
        List<SmimeCertificate> all = [Cert()];
        Assert.NotNull(Signing.For(all, "Pat@Example.test"));
        Assert.Null(Signing.For(all, "other@example.test"));
        Assert.Null(Signing.For(null, "pat@example.test"));

        Assert.False(Signing.ToggleShown(null, null));
        Assert.True(Signing.ToggleShown(Cert(), null));
        Assert.False(Signing.ToggleShown(Cert(expired: true), null));
        Assert.True(Signing.ToggleShown(null, true)); // so it can be turned off again

        Assert.True(Signing.ToggleOn(Cert(), null));
        Assert.False(Signing.ToggleOn(Cert(byDefault: false), null));
        Assert.False(Signing.ToggleOn(Cert(expired: true), null));
        Assert.False(Signing.ToggleOn(Cert(), false));
    }

    [Fact]
    public void Draft_CarriesSignOnlyWhenChosen()
    {
        var untouched = new JsonObject();
        Signing.Write(untouched, null);
        Assert.False(untouched.ContainsKey("sign"));
        Assert.Null(Signing.Read(untouched));
        foreach (var on in new[] { true, false })
        {
            var draft = new JsonObject();
            Signing.Write(draft, on);
            Assert.Equal(on, Signing.Read((JsonObject)JsonNode.Parse(draft.ToJsonString())!));
        }
    }

    [Fact]
    public async Task Api_Routes()
    {
        const string cert = """{"id":"smime_1","emails":["pat@example.test"],"name":"Pat","issuer":"Test CA","notBefore":"2026-01-01T00:00:00.000Z","notAfter":"2027-01-01T00:00:00.000Z","expired":false,"signByDefault":true,"fingerprint":"AB"}""";
        var h = new StubHandler(r => new HttpResponseMessage(HttpStatusCode.OK)
        {
            Content = new StringContent(r.Method == HttpMethod.Get ? $$"""{"certificates":[{{cert}}]}""" : r.Method == HttpMethod.Delete ? "{}" : $$"""{"certificate":{{cert}}}"""),
        });
        var api = new PosternApiClient(new HttpClient(h), new Uri("http://127.0.0.1:63009/"), "t");

        var listed = Assert.Single(await api.GetSmimeCertificatesAsync());
        Assert.Equal(("Pat", "Test CA", true, 2027), (listed.Name, listed.Issuer, listed.SignByDefault, listed.NotAfter!.Value.Year));
        Assert.Equal("smime_1", (await api.AddSmimeCertificateAsync([1, 2, 3], "pw")).Id);
        await api.SetSmimeSignByDefaultAsync("smime_1", false);
        await api.RemoveSmimeCertificateAsync("smime_1");

        Assert.Equal(["GET /api/v1/smime", "POST /api/v1/smime", "PATCH /api/v1/smime/smime_1", "DELETE /api/v1/smime/smime_1"],
            h.Requests.Select(r => $"{r.Method} {r.RequestUri!.AbsolutePath}"));
        Assert.Equal("""{"data":"AQID","password":"pw"}""", h.Bodies[1]);
        Assert.Equal("""{"signByDefault":false}""", h.Bodies[2]);
    }

    [Fact]
    public void Section_IsFoundByItsOtherNames()
    {
        Assert.Equal("certificates", SettingsSections.Find("smime")!.Id);
        Assert.Equal("certificates", SettingsSections.Search("certificate", isAdmin: false)[0].Id);
    }
}
