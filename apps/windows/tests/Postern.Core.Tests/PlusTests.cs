using System.Globalization;
using System.Net;
using System.Text;
using System.Text.Json;
using Postern.Core.Api;
using Postern.Core.Auth;
using Postern.Core.Desktop;
using Postern.Core.Models;

namespace Postern.Core.Tests;

/// <summary>Postern+ sign-in and hosted mode; the same cases as packages/core/test/plus.test.ts.</summary>
public class PlusSignInTests
{
    private const string P = "https://plus.posternmail.app";
    private const string Hub = "https://abcdefghij.hub.posternmail.app";

    private static string Cb(string q) => "postern://plus-callback?" + q;

    [Fact]
    public void Portal_FallsBackToTheDefault()
    {
        Assert.Equal(PlusSignIn.DefaultPortal, PlusSignIn.PortalUrl(""));
        Assert.Equal(PlusSignIn.DefaultPortal, PlusSignIn.PortalUrl(null));
        Assert.Equal(PlusSignIn.DefaultPortal, PlusSignIn.PortalUrl("http://evil.example"));
        Assert.Equal(PlusSignIn.DefaultPortal, PlusSignIn.PortalUrl("not a url"));
        Assert.Equal(PlusSignIn.DefaultPortal, PlusSignIn.PortalUrl("ftp://plus.example"));
        Assert.Equal("http://localhost:8790", PlusSignIn.PortalUrl("http://localhost:8790/"));
        Assert.Equal("http://portal.test", PlusSignIn.PortalUrl("http://portal.test"));
        Assert.Equal("https://plus.staging.example", PlusSignIn.PortalUrl("https://plus.staging.example/x"));
    }

    [Fact]
    public void Portal_ReadsTheEnvironment()
    {
        var before = Environment.GetEnvironmentVariable(PlusSignIn.PortalEnvironmentVariable);
        try
        {
            Environment.SetEnvironmentVariable(PlusSignIn.PortalEnvironmentVariable, "http://127.0.0.1:8790");
            Assert.Equal("http://127.0.0.1:8790", PlusSignIn.Portal());
            Environment.SetEnvironmentVariable(PlusSignIn.PortalEnvironmentVariable, "http://evil.example");
            Assert.Equal(PlusSignIn.DefaultPortal, PlusSignIn.Portal());
            Environment.SetEnvironmentVariable(PlusSignIn.PortalEnvironmentVariable, null);
            Assert.Equal(PlusSignIn.DefaultPortal, PlusSignIn.Portal());
        }
        finally
        {
            Environment.SetEnvironmentVariable(PlusSignIn.PortalEnvironmentVariable, before);
        }
    }

    [Theory]
    [InlineData("de-DE", "de")]
    [InlineData("de-AT", "de")]
    [InlineData("en-US", "en")]
    [InlineData("fr-FR", "en")]
    [InlineData(null, "en")]
    public void Lang(string? ui, string expected) => Assert.Equal(expected, PlusSignIn.Lang(ui));

    [Fact]
    public void ConnectUrl_CarriesTheContractsParameters()
    {
        var u = PlusSignIn.ConnectUrl(P, "Anna’s PC", new string('c', 43), "s1", "BAAA_-", "de");
        Assert.Equal(P + "/app/connect", u.GetLeftPart(UriPartial.Path));
        var q = AppLogin.QueryOf(u.AbsoluteUri);
        Assert.Equal("windows", q["client"]);
        Assert.Equal("Anna’s PC", q["device"]);
        Assert.Equal("postern://plus-callback", q["redirect_uri"]);
        Assert.Equal(new string('c', 43), q["code_challenge"]);
        Assert.Equal("S256", q["code_challenge_method"]);
        Assert.Equal("BAAA_-", q["public_key"]);
        Assert.Equal("s1", q["state"]);
        Assert.Equal("de", q["lang"]);
        Assert.Contains("redirect_uri=postern%3A%2F%2Fplus-callback", u.AbsoluteUri);
        var noKey = PlusSignIn.ConnectUrl(P, "x", "c", "s", null, "fr");
        var nq = AppLogin.QueryOf(noKey.AbsoluteUri);
        Assert.False(nq.ContainsKey("public_key"));
        Assert.Equal("en", nq["lang"]);
    }

    [Fact]
    public void PortalPage() =>
        Assert.Equal("http://localhost:8790/delete", PlusSignIn.PortalPage("http://localhost:8790/", "/delete").AbsoluteUri);

    [Theory]
    [InlineData("https://abcdefghij.hub.posternmail.app", Hub)]
    [InlineData("https://abcdefghij.hub.posternmail.app/", Hub)]
    [InlineData("https://ABCDEFGHIJ.hub.posternmail.app", Hub)]
    public void AllowedHub_Accepts(string hub, string expected) =>
        Assert.Equal(expected, PlusSignIn.AllowedHub(hub, P)!.GetLeftPart(UriPartial.Authority));

    [Theory]
    [InlineData("http://abcdefghij.hub.posternmail.app")]
    [InlineData("https://abcdefghij.hub.posternmail.app:8443")]
    [InlineData("https://abcdefghij.hub.posternmail.app/x")]
    [InlineData("https://abcdefghij.hub.posternmail.app?x=1")]
    [InlineData("https://abcdefghij.hub.posternmail.app#x")]
    [InlineData("https://u:p@abcdefghij.hub.posternmail.app")]
    [InlineData("https://evil.example")]
    [InlineData("https://hub.posternmail.app")]
    [InlineData("https://a.b.hub.posternmail.app")]
    [InlineData("https://-a.hub.posternmail.app")]
    [InlineData("https://x.hub.posternmail.app.evil.example")]
    [InlineData("https://localhost:9000")]
    [InlineData("")]
    [InlineData(null)]
    [InlineData("::")]
    [InlineData("/etc/passwd")]
    public void AllowedHub_Rejects(string? hub) => Assert.Null(PlusSignIn.AllowedHub(hub, P));

    [Fact]
    public void AllowedHub_DevelopmentPortalTakesLocalHubsOnly()
    {
        Assert.Equal("http://localhost:9101", PlusSignIn.AllowedHub("http://localhost:9101", "http://localhost:8790")!.GetLeftPart(UriPartial.Authority));
        Assert.Equal("http://127.0.0.1:9101", PlusSignIn.AllowedHub("http://127.0.0.1:9101", "http://localhost:8790")!.GetLeftPart(UriPartial.Authority));
        Assert.Null(PlusSignIn.AllowedHub(Hub, "http://localhost:8790"));
    }

    [Theory]
    [InlineData("postern://plus-callback?a=1", true)]
    [InlineData("POSTERN://plus-callback", true)]
    [InlineData("postern://plus-callback/?code=x", true)]
    [InlineData("postern://auth?code=x", false)]
    [InlineData("postern://plus-callbackx", false)]
    [InlineData("https://plus-callback", false)]
    [InlineData(null, false)]
    public void IsCallback(string? url, bool expected) => Assert.Equal(expected, PlusSignIn.IsCallback(url));

    [Fact]
    public void ParseCallback_Code()
    {
        var edge = Convert.ToBase64String(Encoding.UTF8.GetBytes("{\"CF-Access-Client-Id\":\"id\"}")).TrimEnd('=').Replace('+', '-').Replace('/', '_');
        var c = Assert.IsType<PlusCallback.Code>(PlusSignIn.ParseCallback(Cb($"hub={Uri.EscapeDataString(Hub)}&code=C&state=S&edge={edge}"), "S", P));
        Assert.Equal(Hub, c.Hub.GetLeftPart(UriPartial.Authority));
        Assert.Equal("C", c.Value);
        Assert.Equal("id", c.EdgeHeaders!["CF-Access-Client-Id"]);
        var plain = Assert.IsType<PlusCallback.Code>(PlusSignIn.ParseCallback(Cb($"hub={Uri.EscapeDataString(Hub)}&code=C&state=S"), "S", P));
        Assert.Null(plain.EdgeHeaders);
    }

    [Fact]
    public void ParseCallback_ChecksStateFirst()
    {
        var hub = Uri.EscapeDataString(Hub);
        Assert.IsType<PlusCallback.StateMismatch>(PlusSignIn.ParseCallback(Cb($"hub={hub}&code=C&state=T"), "S", P));
        Assert.IsType<PlusCallback.StateMismatch>(PlusSignIn.ParseCallback(Cb($"hub={hub}&code=C"), "S", P));
        Assert.IsType<PlusCallback.StateMismatch>(PlusSignIn.ParseCallback(Cb($"hub={hub}&code=C&state="), "", P));
        // A bad Hub or an error with the wrong state is still a state mismatch.
        Assert.IsType<PlusCallback.StateMismatch>(PlusSignIn.ParseCallback(Cb("error=access_denied&state=T"), "S", P));
        Assert.IsType<PlusCallback.StateMismatch>(PlusSignIn.ParseCallback(Cb("hub=https%3A%2F%2Fevil.example&code=C&state=T"), "S", P));
    }

    [Fact]
    public void ParseCallback_Failures()
    {
        Assert.IsType<PlusCallback.Denied>(PlusSignIn.ParseCallback(Cb("error=access_denied&state=S"), "S", P));
        Assert.Equal("Nope", Assert.IsType<PlusCallback.Invalid>(PlusSignIn.ParseCallback(Cb("error=server_error&error_description=Nope&state=S"), "S", P)).Message);
        Assert.Null(Assert.IsType<PlusCallback.Invalid>(PlusSignIn.ParseCallback(Cb($"hub={Uri.EscapeDataString(Hub)}&state=S"), "S", P)).Message);
        Assert.IsType<PlusCallback.BadHub>(PlusSignIn.ParseCallback(Cb("hub=https%3A%2F%2Fevil.example&code=C&state=S"), "S", P));
        Assert.IsType<PlusCallback.BadHub>(PlusSignIn.ParseCallback(Cb("code=C&state=S"), "S", P));
        Assert.IsType<PlusCallback.Invalid>(PlusSignIn.ParseCallback("postern://auth?code=C&state=S", "S", P));
    }

    [Fact]
    public void PlanName()
    {
        Assert.Equal("Postern+", PlusSignIn.PlanName("plus"));
        Assert.Equal("Postern+ Family", PlusSignIn.PlanName("family"));
        Assert.Equal("Postern+", PlusSignIn.PlanName(null));
    }

    [Fact]
    public void StepUp()
    {
        static PosternApiException Err(string body) => PosternApiClient.ErrorFromBody(HttpStatusCode.Forbidden, body);
        var pw = PlusSignIn.StepUp(Err("{\"error\":{\"code\":\"reauth_required\",\"message\":\"Enter your password\",\"details\":{\"password\":true}}}"));
        Assert.Equal(new PlusStepUp(true, "Enter your password"), pw);
        var code = PlusSignIn.StepUp(Err("{\"error\":{\"code\":\"reauth_required\",\"message\":\"Sign in again\",\"details\":{\"password\":false}}}"));
        Assert.Equal(new PlusStepUp(false, "Sign in again"), code);
        Assert.Equal(new PlusStepUp(false, "x"), PlusSignIn.StepUp(Err("{\"error\":{\"code\":\"reauth_required\",\"message\":\"x\"}}")));
        Assert.Null(PlusSignIn.StepUp(Err("{\"error\":{\"code\":\"forbidden\",\"message\":\"No\"}}")));
        Assert.Null(PlusSignIn.StepUp(new InvalidOperationException("x")));
    }

    [Fact]
    public void FormatDate_FollowsTheLanguage()
    {
        var d = new DateTimeOffset(2026, 12, 19, 12, 0, 0, TimeSpan.Zero).ToLocalTime();
        var when = new DateTimeOffset(d.Year, d.Month, d.Day, 12, 0, 0, d.Offset);
        Assert.Equal("19.12.2026", PlusSignIn.FormatDate(when, new CultureInfo("de-DE")));
        Assert.Equal("Dec 19, 2026", PlusSignIn.FormatDate(when, new CultureInfo("en-US")));
    }

    [Fact]
    public void LaunchArguments_CarryTheCallback()
    {
        var url = Cb($"hub={Uri.EscapeDataString(Hub)}&code=C&state=S");
        var req = DesktopRules.ParseLaunch(["--background", url]);
        Assert.Equal(url, req.PlusCallback);
        Assert.False(req.IsEmpty);
        Assert.Null(DesktopRules.ParseLaunch(["postern://auth?code=x"]).PlusCallback);
        Assert.True(DesktopRules.ParseLaunch([]).IsEmpty);
    }
}

public class PlusHubTests
{
    private static readonly Uri Hub = new("https://abcdefghij.hub.posternmail.app");

    private static HttpResponseMessage Json(string body, HttpStatusCode status = HttpStatusCode.OK) =>
        new(status) { Content = new StringContent(body, Encoding.UTF8, "application/json") };

    [Fact]
    public async Task Status_ReadsThePlan()
    {
        var h = new StubHandler(_ => Json("{\"hosted\":true,\"portalUrl\":\"https://plus.posternmail.app\",\"plan\":\"family\",\"status\":\"active\",\"periodEndsAt\":\"2027-01-19T00:00:00Z\",\"role\":\"member\"}"));
        var s = await new HubClient(new HttpClient(h)).GetPlusStatusAsync(Hub, "tok", null);
        Assert.NotNull(s);
        Assert.Equal("family", s.Plan);
        Assert.Equal("active", s.Status);
        Assert.True(s.IsMember);
        Assert.Equal(new DateTimeOffset(2027, 1, 19, 0, 0, 0, TimeSpan.Zero), s.PeriodEndsAt);
        Assert.Null(s.TrialEndsAt);
        var req = Assert.Single(h.Requests);
        Assert.Equal(Hub + "api/v1/plus", req.RequestUri!.AbsoluteUri);
        Assert.Equal("Bearer", req.Headers.Authorization!.Scheme);
        Assert.Equal("tok", req.Headers.Authorization.Parameter);
        Assert.Equal("desktop", req.Headers.GetValues("X-MC-Client").Single());
    }

    [Theory]
    [InlineData(HttpStatusCode.NotFound)]
    [InlineData(HttpStatusCode.MethodNotAllowed)]
    public async Task Status_SelfHostedIsNull(HttpStatusCode status)
    {
        var h = new StubHandler(_ => Json("{\"error\":{\"code\":\"not_found\",\"message\":\"Not found\"}}", status));
        Assert.Null(await new HubClient(new HttpClient(h)).GetPlusStatusAsync(Hub, "tok", null));
    }

    [Fact]
    public async Task Status_OtherErrorsThrow()
    {
        var h = new StubHandler(_ => Json("{\"error\":{\"code\":\"internal\",\"message\":\"Boom\"}}", HttpStatusCode.InternalServerError));
        var e = await Assert.ThrowsAsync<PosternApiException>(() => new HubClient(new HttpClient(h)).GetPlusStatusAsync(Hub, "tok", null));
        Assert.Equal("internal", e.Code);
        var offline = new StubHandler(_ => throw new HttpRequestException("down"));
        Assert.Equal("network", (await Assert.ThrowsAsync<PosternApiException>(() => new HubClient(new HttpClient(offline)).GetPlusStatusAsync(Hub, "tok", null))).Code);
    }

    [Fact]
    public async Task Status_NotHostedIsNull()
    {
        var h = new StubHandler(_ => Json("{\"hosted\":false}"));
        Assert.Null(await new HubClient(new HttpClient(h)).GetPlusStatusAsync(Hub, "tok", null));
    }

    [Fact]
    public async Task Delete_SendsTheStepUpAndReadsTheDate()
    {
        var h = new StubHandler(_ => Json("{\"deletesAt\":\"2027-01-18T10:00:00Z\",\"manageUrl\":\"https://plus.posternmail.app/delete\"}", HttpStatusCode.Accepted));
        var client = new HubClient(new HttpClient(h));
        var r = await client.DeletePlusAccountAsync(Hub, "tok", null, new PlusDeleteAccountRequest { Password = "pw" });
        Assert.Equal(new DateTimeOffset(2027, 1, 18, 10, 0, 0, TimeSpan.Zero), r.DeletesAt);
        Assert.Equal("https://plus.posternmail.app/delete", r.ManageUrl);
        Assert.Equal(Hub + "api/v1/plus/delete-account", h.Requests[0].RequestUri!.AbsoluteUri);
        Assert.Equal(HttpMethod.Post, h.Requests[0].Method);
        Assert.Equal("{\"password\":\"pw\"}", h.Bodies[0]);
        await client.DeletePlusAccountAsync(Hub, "tok", null, new PlusDeleteAccountRequest());
        Assert.Equal("{}", h.Bodies[1]);
        await client.DeletePlusAccountAsync(Hub, "tok", null, new PlusDeleteAccountRequest { Code = "123456" });
        Assert.Equal("{\"code\":\"123456\"}", h.Bodies[2]);
    }

    [Fact]
    public async Task Delete_StepUpIsReadable()
    {
        var h = new StubHandler(_ => Json("{\"error\":{\"code\":\"reauth_required\",\"message\":\"Confirm it's you\",\"details\":{\"password\":true}}}", HttpStatusCode.Forbidden));
        var e = await Assert.ThrowsAsync<PosternApiException>(() => new HubClient(new HttpClient(h)).DeletePlusAccountAsync(Hub, "tok", null, new PlusDeleteAccountRequest()));
        Assert.Equal(new PlusStepUp(true, "Confirm it's you"), PlusSignIn.StepUp(e));
    }

    [Fact]
    public async Task EdgeHeadersGoToTheHubOnly()
    {
        var h = new StubHandler(_ => Json("{\"hosted\":true,\"plan\":\"plus\",\"status\":\"trial\",\"role\":\"owner\"}"));
        await new HubClient(new HttpClient(h)).GetPlusStatusAsync(Hub, "tok", new Dictionary<string, string> { ["CF-Access-Client-Id"] = "a" });
        Assert.Equal("a", h.Requests[0].Headers.GetValues("CF-Access-Client-Id").Single());
    }

    [Fact]
    public void HubInfo_ReadsHostedFields()
    {
        var info = JsonSerializer.Deserialize("{\"name\":\"x\",\"apiVersion\":1,\"auth\":{},\"hosted\":true,\"plusPortal\":\"https://plus.posternmail.app\"}", Postern.Core.Json.PosternJsonContext.Default.HubInfo)!;
        Assert.True(info.Hosted);
        Assert.Equal("https://plus.posternmail.app", info.PlusPortal);
    }
}

public class PlusConnectFlowTests
{
    private const string Portal = "https://plus.posternmail.app";
    private const string HubOrigin = "https://abcdefghij.hub.posternmail.app";

    private static (PlusConnectFlow Flow, StubHandler Handler, DeviceKey Key) Make(Func<HttpRequestMessage, HttpResponseMessage> respond, TimeSpan? timeout = null)
    {
        var key = DeviceKey.Create();
        var h = new StubHandler(respond);
        var flow = new PlusConnectFlow(Portal, key, "PC-1", "en", new HubClient(new HttpClient(h)), timeout, new Pkce("verifier", "challenge", "S"));
        return (flow, h, key);
    }

    private static string Callback(string q) => "postern://plus-callback?" + q;

    private static HttpResponseMessage Auth(string? sealedKey) =>
        new(HttpStatusCode.OK)
        {
            Content = new StringContent(
                "{\"user\":{\"id\":\"u1\",\"email\":\"a@example.com\",\"name\":\"A\",\"role\":\"admin\"},\"device\":{\"id\":\"d1\",\"name\":\"PC-1\"},\"token\":\"mcd_tok\""
                + (sealedKey is null ? "" : $",\"sealedAccountKey\":\"{sealedKey}\"") + "}",
                Encoding.UTF8, "application/json"),
        };

    [Fact]
    public void ConnectUrl_UsesTheDeviceKeyAndChallenge()
    {
        var (flow, _, key) = Make(_ => throw new InvalidOperationException());
        var q = AppLogin.QueryOf(flow.ConnectUrl.AbsoluteUri);
        Assert.Equal(key.PublicKeyBase64Url, q["public_key"]);
        Assert.Equal("challenge", q["code_challenge"]);
        Assert.Equal("S", q["state"]);
        Assert.Equal("PC-1", q["device"]);
        Assert.Equal("windows", q["client"]);
    }

    [Fact]
    public async Task SignsInAndOpensTheAccountKey()
    {
        var accountKey = Enumerable.Range(1, 32).Select(i => (byte)i).ToArray();
        DeviceKey? key = null;
        var (flow, h, k) = Make(_ => Auth(Convert.ToBase64String(DeviceKey.SealTo(key!.PublicKey, accountKey, DeviceKey.PurposePairing))));
        key = k;
        Uri? opened = null;
        var run = flow.RunAsync(u =>
        {
            opened = u;
            return Task.CompletedTask;
        });
        Assert.True(flow.IsWaiting);
        Assert.False(flow.Deliver("postern://auth?code=x&state=S"));
        Assert.True(flow.Deliver(Callback($"hub={Uri.EscapeDataString(HubOrigin)}&code=C1&state=S")));
        var ok = Assert.IsType<PlusSignInOutcome.SignedIn>(await run);
        Assert.Equal(flow.ConnectUrl, opened);
        Assert.Equal(HubOrigin, ok.Hub.GetLeftPart(UriPartial.Authority));
        Assert.Equal("mcd_tok", ok.Auth.Token);
        Assert.Equal(accountKey, ok.AccountKey);
        var req = Assert.Single(h.Requests);
        Assert.Equal(HubOrigin + "/api/v1/auth/app-token", req.RequestUri!.AbsoluteUri);
        Assert.Equal("{\"code\":\"C1\",\"codeVerifier\":\"verifier\"}", h.Bodies[0]);
        Assert.False(flow.Deliver(Callback("state=S")));
    }

    [Fact]
    public async Task WithoutASealedKey_NoAccountKey()
    {
        var (flow, _, _) = Make(_ => Auth(null));
        var run = flow.RunAsync(_ => Task.CompletedTask);
        flow.Deliver(Callback($"hub={Uri.EscapeDataString(HubOrigin)}&code=C1&state=S"));
        Assert.Null(Assert.IsType<PlusSignInOutcome.SignedIn>(await run).AccountKey);
    }

    [Theory]
    [InlineData("error=access_denied&state=S", PlusSignInError.Denied)]
    [InlineData("hub=https%3A%2F%2Fabcdefghij.hub.posternmail.app&code=C&state=X", PlusSignInError.StateMismatch)]
    [InlineData("hub=https%3A%2F%2Fevil.example&code=C&state=S", PlusSignInError.UnknownHub)]
    [InlineData("hub=https%3A%2F%2Fabcdefghij.hub.posternmail.app&state=S", PlusSignInError.Other)]
    public async Task CallbackFailures(string query, PlusSignInError expected)
    {
        var (flow, h, _) = Make(_ => throw new InvalidOperationException("must not redeem"));
        var run = flow.RunAsync(_ => Task.CompletedTask);
        flow.Deliver(Callback(query));
        Assert.Equal(expected, Assert.IsType<PlusSignInOutcome.Failed>(await run).Error);
        Assert.Empty(h.Requests);
    }

    [Fact]
    public async Task ExpiredCode()
    {
        var (flow, _, _) = Make(_ => new HttpResponseMessage(HttpStatusCode.BadRequest)
        {
            Content = new StringContent("{\"error\":{\"code\":\"invalid_code\",\"message\":\"expired\"}}", Encoding.UTF8, "application/json"),
        });
        var run = flow.RunAsync(_ => Task.CompletedTask);
        flow.Deliver(Callback($"hub={Uri.EscapeDataString(HubOrigin)}&code=C&state=S"));
        Assert.Equal(PlusSignInError.Expired, Assert.IsType<PlusSignInOutcome.Failed>(await run).Error);
    }

    [Fact]
    public async Task Offline()
    {
        var (flow, _, _) = Make(_ => throw new HttpRequestException("no route"));
        var run = flow.RunAsync(_ => Task.CompletedTask);
        flow.Deliver(Callback($"hub={Uri.EscapeDataString(HubOrigin)}&code=C&state=S"));
        Assert.Equal(PlusSignInError.Offline, Assert.IsType<PlusSignInOutcome.Failed>(await run).Error);
    }

    [Fact]
    public async Task OtherHubError()
    {
        var (flow, _, _) = Make(_ => new HttpResponseMessage(HttpStatusCode.InternalServerError)
        {
            Content = new StringContent("{\"error\":{\"code\":\"internal\",\"message\":\"Boom\"}}", Encoding.UTF8, "application/json"),
        });
        var run = flow.RunAsync(_ => Task.CompletedTask);
        flow.Deliver(Callback($"hub={Uri.EscapeDataString(HubOrigin)}&code=C&state=S"));
        var f = Assert.IsType<PlusSignInOutcome.Failed>(await run);
        Assert.Equal(PlusSignInError.Other, f.Error);
        Assert.Equal("Boom", f.Message);
    }

    [Fact]
    public async Task Cancel_EndsQuietly()
    {
        var (flow, _, _) = Make(_ => throw new InvalidOperationException());
        var run = flow.RunAsync(_ => Task.CompletedTask);
        flow.Cancel();
        Assert.IsType<PlusSignInOutcome.Cancelled>(await run);
        Assert.False(flow.Deliver(Callback("state=S")));
    }

    [Fact]
    public async Task OuterTokenCancels()
    {
        var (flow, _, _) = Make(_ => throw new InvalidOperationException());
        using var cts = new CancellationTokenSource();
        var run = flow.RunAsync(_ => Task.CompletedTask, cts.Token);
        cts.Cancel();
        Assert.IsType<PlusSignInOutcome.Cancelled>(await run);
    }

    [Fact]
    public async Task TimesOut()
    {
        var (flow, _, _) = Make(_ => throw new InvalidOperationException(), TimeSpan.FromMilliseconds(50));
        var f = Assert.IsType<PlusSignInOutcome.Failed>(await flow.RunAsync(_ => Task.CompletedTask));
        Assert.Equal(PlusSignInError.Timeout, f.Error);
        Assert.False(flow.IsWaiting);
    }

    [Fact]
    public void DefaultTimeoutIsFifteenMinutes() => Assert.Equal(TimeSpan.FromMinutes(15), PlusConnectFlow.DefaultTimeout);

    [Fact]
    public async Task BrowserFailure()
    {
        var (flow, _, _) = Make(_ => throw new InvalidOperationException());
        var f = Assert.IsType<PlusSignInOutcome.Failed>(await flow.RunAsync(_ => throw new InvalidOperationException("no browser")));
        Assert.Equal(PlusSignInError.Other, f.Error);
        Assert.Equal("no browser", f.Message);
    }
}
