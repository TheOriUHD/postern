using Postern.Core.Auth;

namespace Postern.Core.Tests;

public class AppLoginTests
{
    // Expected values computed with the desktop app's implementation (apps/desktop/src/main/direct-policy.ts).
    [Fact]
    public void PkceChallenge_MatchesTheDesktopApp() =>
        Assert.Equal("9f0goW2WN0CSuU9-b6sSi-hzDqKUFAzhx_vwNZGT2Hs", Pkce.ChallengeFor("dBjftJeZ4CVP-mJ92K1i8s4VGBqhmBzr0_1M2xLuDw4"));

    [Fact]
    public void Pkce_IsRandomAndWellFormed()
    {
        var a = Pkce.Create();
        var b = Pkce.Create();
        Assert.NotEqual(a.Verifier, b.Verifier);
        Assert.NotEqual(a.State, b.State);
        Assert.Equal(43, a.Verifier.Length);
        Assert.Matches("^[A-Za-z0-9_-]+$", a.Verifier + a.Challenge + a.State);
        Assert.Equal(Pkce.ChallengeFor(a.Verifier), a.Challenge);
    }

    [Theory]
    [InlineData("https://mail.example.com", "mail.example.com-3dfbcefb")]
    [InlineData("http://127.0.0.1:28080", "127.0.0.1-28080-b6a80b95")]
    [InlineData("https://Mail.Example.com:8443", "mail.example.com-8443-e16fd8a2")]
    public void HubId_MatchesTheDesktopApp(string hub, string id) => Assert.Equal(id, HubAddress.IdFor(new Uri(hub)));

    [Fact]
    public void LoginUrl_CarriesPkceAndRedirect()
    {
        var p = new Pkce("v", "c-h_a", "s1");
        var u = AppLogin.LoginUrl(new Uri("https://mail.example.com/some/path"), p, "Postern on PC 1");
        Assert.Equal("https://mail.example.com/app-login", u.GetLeftPart(UriPartial.Path));
        var q = AppLogin.QueryOf(u.AbsoluteUri);
        Assert.Equal("postern://auth", q["redirect_uri"]);
        Assert.Equal("s1", q["state"]);
        Assert.Equal("c-h_a", q["code_challenge"]);
        Assert.Equal("S256", q["code_challenge_method"]);
        Assert.Equal("desktop", q["client"]);
        Assert.Equal("Postern on PC 1", q["device_name"]);
    }

    [Theory]
    [InlineData("postern://auth?code=x&state=s", true)]
    [InlineData("POSTERN://auth/?code=x", true)]
    [InlineData("mailclient://auth?code=x", true)]
    [InlineData("postern://authority", false)]
    [InlineData("https://auth?code=x", false)]
    [InlineData("postern://pair?code=x", false)]
    public void IsAuthRedirect(string url, bool expected) => Assert.Equal(expected, AppLogin.IsAuthRedirect(url));

    [Fact]
    public void ParseRedirect_SuccessWithEdgeHeaders()
    {
        const string edge = "eyJDRi1BY2Nlc3MtQ2xpZW50LUlkIjoiYWJjLmFjY2VzcyIsIkNGLUFjY2Vzcy1DbGllbnQtU2VjcmV0IjoiczNjcjN0In0";
        var r = Assert.IsType<AuthRedirect.Success>(AppLogin.ParseRedirect($"postern://auth?code=abc%2B1&state=s1&edge={edge}", "s1"));
        Assert.Equal("abc+1", r.Code);
        Assert.Equal("abc.access", r.EdgeHeaders!["CF-Access-Client-Id"]);
        Assert.Equal("s3cr3t", r.EdgeHeaders["CF-Access-Client-Secret"]);
    }

    [Fact]
    public void ParseRedirect_Failures()
    {
        Assert.Equal("state_mismatch", Assert.IsType<AuthRedirect.Failure>(AppLogin.ParseRedirect("postern://auth?code=a&state=other", "s1")).Error);
        var denied = Assert.IsType<AuthRedirect.Failure>(AppLogin.ParseRedirect("postern://auth?error=access_denied&state=s1&error_description=No", "s1"));
        Assert.Equal("access_denied", denied.Error);
        Assert.Equal("No", denied.Message);
        Assert.Equal("invalid", Assert.IsType<AuthRedirect.Failure>(AppLogin.ParseRedirect("postern://auth?state=s1", "s1")).Error);
        Assert.Equal("invalid", Assert.IsType<AuthRedirect.Failure>(AppLogin.ParseRedirect("https://x/?code=a&state=s1", "s1")).Error);
        // An invalid edge value is ignored (the code exchange reports the gateway problem).
        var ok = Assert.IsType<AuthRedirect.Success>(AppLogin.ParseRedirect("postern://auth?code=a&state=s1&edge=%%%", "s1"));
        Assert.Null(ok.EdgeHeaders);
    }

    [Fact]
    public void EdgeHeaders_Validation()
    {
        Assert.True(EdgeHeaders.IsValid(new Dictionary<string, string> { ["CF-Access-Client-Id"] = "a" }));
        Assert.False(EdgeHeaders.IsValid(new Dictionary<string, string> { ["Authorization"] = "Bearer x" }));
        Assert.False(EdgeHeaders.IsValid(new Dictionary<string, string> { ["Sec-Fetch-Mode"] = "x" }));
        Assert.False(EdgeHeaders.IsValid(new Dictionary<string, string> { ["X-Bad"] = "line\nbreak" }));
        Assert.False(EdgeHeaders.IsValid(new Dictionary<string, string> { ["a"] = "1", ["b"] = "2", ["c"] = "3", ["d"] = "4", ["e"] = "5" }));
        Assert.Null(EdgeHeaders.Usable(new Dictionary<string, string>()));
    }

    [Fact]
    public void EdgeHeaders_OnlyToTheHubOverTls()
    {
        var h = new Dictionary<string, string> { ["CF-Access-Client-Id"] = "a" };
        var hub = new Uri("https://mail.example.com");
        Assert.NotNull(EdgeHeaders.For(new Uri("https://mail.example.com/api/v1/info"), hub, h));
        Assert.NotNull(EdgeHeaders.For(new Uri("wss://mail.example.com/api/v1/ws"), hub, h));
        Assert.Null(EdgeHeaders.For(new Uri("https://evil.example.com/"), hub, h));
        Assert.Null(EdgeHeaders.For(new Uri("http://mail.example.com/"), hub, h));
        Assert.Null(EdgeHeaders.For(new Uri("http://mail.example.com/"), new Uri("http://mail.example.com"), h));
    }

    [Theory]
    [InlineData("mail.example.com", "https://mail.example.com/")]
    [InlineData(" https://mail.example.com/mail/inbox?x=1 ", "https://mail.example.com/")]
    [InlineData("http://192.168.1.20:8080", "http://192.168.1.20:8080/")]
    [InlineData("HTTPS://Mail.Example.com:443/", "https://mail.example.com/")]
    public void HubAddress_Normalize(string input, string expected) => Assert.Equal(expected, HubAddress.Normalize(input)!.AbsoluteUri);

    [Theory]
    [InlineData("")]
    [InlineData("   ")]
    [InlineData("ftp://mail.example.com")]
    [InlineData("mail example.com")]
    [InlineData("https://user:pw@mail.example.com")]
    [InlineData("javascript:alert(1)")]
    public void HubAddress_Rejects(string input) => Assert.Null(HubAddress.Normalize(input));

    [Fact]
    public void HubAddress_OriginHasNoTrailingSlash() =>
        Assert.Equal("http://127.0.0.1:28080", HubAddress.Origin(new Uri("http://127.0.0.1:28080/")));
}
