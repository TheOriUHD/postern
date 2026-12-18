using System.Net;
using System.Threading.Channels;
using Postern.Core.Api;
using Postern.Core.Live;
using Postern.Core.Models;

namespace Postern.Core.Tests;

internal sealed class StubHandler(Func<HttpRequestMessage, HttpResponseMessage> respond) : HttpMessageHandler
{
    public List<HttpRequestMessage> Requests { get; } = [];
    public List<string?> Bodies { get; } = [];

    protected override async Task<HttpResponseMessage> SendAsync(HttpRequestMessage request, CancellationToken ct)
    {
        Requests.Add(request);
        Bodies.Add(request.Content is null ? null : await request.Content.ReadAsStringAsync(ct));
        return respond(request);
    }

    public static HttpResponseMessage Json(string fixture, HttpStatusCode status = HttpStatusCode.OK) =>
        new(status) { Content = new StringContent(Fixture.Text(fixture), System.Text.Encoding.UTF8, "application/json") };
}

public class ApiClientTests
{
    private static readonly Uri Engine = new("http://127.0.0.1:63009/");

    [Fact]
    public async Task Threads_QueryAndHeaders()
    {
        var h = new StubHandler(_ => StubHandler.Json("threads_inbox.json"));
        var api = new PosternApiClient(new HttpClient(h), Engine, "mcl_local");
        var page = await api.GetThreadsAsync(new ThreadListQuery { View = "folder:fld_1", Mailbox = "mbx 1", Limit = 50, Cursor = "c/2" });
        Assert.Equal(5, page.Threads.Count);
        var req = Assert.Single(h.Requests);
        Assert.Equal("http://127.0.0.1:63009/api/v1/threads?view=folder%3Afld_1&mailbox=mbx%201&cursor=c%2F2&limit=50", req.RequestUri!.AbsoluteUri);
        Assert.Equal("Bearer", req.Headers.Authorization!.Scheme);
        Assert.Equal("mcl_local", req.Headers.Authorization.Parameter);
        Assert.Equal("desktop", req.Headers.GetValues("X-MC-Client").Single());
    }

    [Fact]
    public async Task Errors_BecomeTypedExceptions()
    {
        var h = new StubHandler(_ => StubHandler.Json("error_not_found.json", HttpStatusCode.NotFound));
        var api = new PosternApiClient(new HttpClient(h), Engine, "t");
        var e = await Assert.ThrowsAsync<PosternApiException>(() => api.GetThreadAsync("thr_x"));
        Assert.Equal("not_found", e.Code);
        Assert.Equal(HttpStatusCode.NotFound, e.Status);
    }

    [Fact]
    public async Task NetworkFailure_IsAPosternApiException()
    {
        var h = new StubHandler(_ => throw new HttpRequestException("refused"));
        var api = new PosternApiClient(new HttpClient(h), Engine, "t");
        Assert.Equal("network", (await Assert.ThrowsAsync<PosternApiException>(() => api.GetCountsAsync())).Code);
    }

    [Fact]
    public async Task CheckMail_PostsJson()
    {
        var h = new StubHandler(_ => new HttpResponseMessage(HttpStatusCode.OK) { Content = new StringContent("""{"mailboxIds":["mbx_1"]}""") });
        var api = new PosternApiClient(new HttpClient(h), Engine, "t");
        var r = await api.CheckMailAsync();
        Assert.Equal(["mbx_1"], r.MailboxIds);
        Assert.Equal(HttpMethod.Post, h.Requests[0].Method);
        Assert.Equal("{}", h.Bodies[0]);
    }

    [Fact]
    public async Task Body_RemoteParameter()
    {
        var h = new StubHandler(_ => StubHandler.Json("message_body.json"));
        var api = new PosternApiClient(new HttpClient(h), Engine, "t");
        await api.GetMessageBodyAsync("msg_1", "load");
        await api.GetMessageBodyAsync("msg_1", "anything-else");
        Assert.EndsWith("/api/v1/messages/msg_1/body?remote=load", h.Requests[0].RequestUri!.AbsoluteUri);
        Assert.EndsWith("/api/v1/messages/msg_1/body", h.Requests[1].RequestUri!.AbsoluteUri);
    }

    [Fact]
    public void WebSocketUrl() => Assert.Equal("ws://127.0.0.1:63009/api/v1/ws", new PosternApiClient(new HttpClient(), Engine, "t").WebSocketUrl.AbsoluteUri);
}

public class HubClientTests
{
    [Fact]
    public async Task Info_RejectsSomethingThatIsNotAHub()
    {
        var h = new StubHandler(_ => new HttpResponseMessage(HttpStatusCode.OK) { Content = new StringContent("<html>router</html>") });
        var e = await Assert.ThrowsAsync<PosternApiException>(() => new HubClient(new HttpClient(h)).GetInfoAsync(new Uri("https://h.example")));
        Assert.Equal("not_a_hub", e.Code);
    }

    [Fact]
    public async Task Info_RecognisesAnAccessGateway()
    {
        var h = new StubHandler(_ =>
        {
            var r = new HttpResponseMessage(HttpStatusCode.Found);
            r.Headers.Location = new Uri("https://team.cloudflareaccess.com/cdn-cgi/access/login");
            return r;
        });
        var e = await Assert.ThrowsAsync<PosternApiException>(() => new HubClient(new HttpClient(h)).GetInfoAsync(new Uri("https://h.example")));
        Assert.Equal("gateway", e.Code);
    }

    [Fact]
    public async Task AppToken_ExchangesTheCodeAndKeepsRedirectEdgeHeaders()
    {
        var h = new StubHandler(_ => StubHandler.Json("auth_result.json"));
        var edge = new Dictionary<string, string> { ["CF-Access-Client-Id"] = "id" };
        var auth = await new HubClient(new HttpClient(h)).ExchangeAppTokenAsync(new Uri("https://h.example"), "code1", "verifier1", edge);
        Assert.Equal("test-token-not-real", auth.Token);
        Assert.Equal("id", auth.EdgeHeaders!["CF-Access-Client-Id"]);
        var req = h.Requests[0];
        Assert.Equal("https://h.example/api/v1/auth/app-token", req.RequestUri!.AbsoluteUri);
        Assert.Equal("id", req.Headers.GetValues("CF-Access-Client-Id").Single());
        Assert.Equal("""{"code":"code1","codeVerifier":"verifier1"}""", h.Bodies[0]);
    }

    [Fact]
    public async Task AppToken_NoEdgeHeadersOverPlainHttp()
    {
        var h = new StubHandler(_ => StubHandler.Json("auth_result.json"));
        await new HubClient(new HttpClient(h)).ExchangeAppTokenAsync(new Uri("http://192.168.1.2:8080"), "c", "v", new Dictionary<string, string> { ["CF-Access-Client-Id"] = "id" });
        Assert.False(h.Requests[0].Headers.Contains("CF-Access-Client-Id"));
    }

    [Theory]
    [InlineData("https://h.example/api/v1/info", 302, "https://other.example/", true)]
    [InlineData("https://h.example/api/v1/info", 302, "/cdn-cgi/access/login", true)]
    [InlineData("https://h.example/api/v1/info", 302, "/elsewhere", false)]
    [InlineData("https://h.example/api/v1/info", 200, "https://other.example/", false)]
    public void GatewayRedirect(string req, int status, string loc, bool expected) =>
        Assert.Equal(expected, HubClient.IsGatewayRedirect(new Uri(req), (HttpStatusCode)status, new Uri(loc, UriKind.RelativeOrAbsolute)));
}

/// <summary>A WebSocket that plays scripted server messages.</summary>
internal sealed class FakeSocket : ILiveSocket
{
    public Channel<string?> Incoming { get; } = Channel.CreateUnbounded<string?>();
    public List<string> Sent { get; } = [];
    public int? CloseStatus { get; set; }

    public Task ConnectAsync(Uri url, CancellationToken ct) => Task.CompletedTask;

    public Task SendTextAsync(string text, CancellationToken ct)
    {
        lock (Sent) Sent.Add(text);
        if (text.Contains("\"ping\"")) Incoming.Writer.TryWrite("""{"type":"pong"}""");
        return Task.CompletedTask;
    }

    public async Task<string?> ReceiveTextAsync(CancellationToken ct) => await Incoming.Reader.ReadAsync(ct);

    public void Dispose() { }
}

public class LiveConnectionTests
{
    [Fact]
    public async Task AuthFirst_ThenHelloChangesAndNotifications()
    {
        var sock = new FakeSocket();
        var lines = File.ReadAllLines(Fixture.Path("ws_messages.jsonl"));
        foreach (var l in lines) sock.Incoming.Writer.TryWrite(l);
        await using var live = new LiveConnection(new Uri("ws://127.0.0.1:1/api/v1/ws"), "mcl_tok", () => sock);
        var hello = new TaskCompletionSource<WsHello>();
        var changes = new List<long>();
        var notified = new TaskCompletionSource<MailNotification>();
        var liveStates = new List<bool>();
        live.Hello += h => hello.TrySetResult(h);
        live.ChangesAvailable += c => { lock (changes) changes.Add(c); };
        live.Notification += n => notified.TrySetResult(n);
        live.LiveChanged += v => { lock (liveStates) liveStates.Add(v); };
        live.Start();
        Assert.Equal(347, (await hello.Task.WaitAsync(TimeSpan.FromSeconds(5))).Cursor);
        Assert.Equal("Fixture ping", (await notified.Task.WaitAsync(TimeSpan.FromSeconds(5))).Body);
        await Task.Delay(50);
        Assert.Equal("""{"type":"auth","token":"mcl_tok"}""", sock.Sent[0]);
        lock (changes) Assert.Equal([348, 354], changes);
        Assert.True(live.IsLive);
    }

    [Fact]
    public async Task ZeroAccess_LockedHelloAndEvents()
    {
        var sock = new FakeSocket();
        sock.Incoming.Writer.TryWrite("""{"type":"hello","cursor":1,"serverTime":"2026-12-05T16:00:00Z","deviceId":"dev_1","locked":true}""");
        sock.Incoming.Writer.TryWrite("""{"type":"account.locked"}""");
        sock.Incoming.Writer.TryWrite("""{"type":"account.unlocked"}""");
        await using var live = new LiveConnection(new Uri("ws://127.0.0.1:1/api/v1/ws"), "t", () => sock);
        var seen = new List<bool>();
        var done = new TaskCompletionSource();
        live.AccountLocked += l =>
        {
            lock (seen)
            {
                seen.Add(l);
                if (seen.Count == 3) done.TrySetResult();
            }
        };
        live.Start();
        await done.Task.WaitAsync(TimeSpan.FromSeconds(5));
        lock (seen) Assert.Equal([true, true, false], seen);
    }

    [Fact]
    public async Task Revoked_StopsForGood()
    {
        var made = 0;
        var unauthorized = new TaskCompletionSource<bool>();
        await using var live = new LiveConnection(new Uri("ws://127.0.0.1:1/api/v1/ws"), "t", () =>
        {
            made++;
            var s = new FakeSocket();
            s.Incoming.Writer.TryWrite("""{"type":"hello","cursor":1,"serverTime":"2026-12-05T16:00:00Z","deviceId":"dev_1"}""");
            s.Incoming.Writer.TryWrite("""{"type":"session.revoked"}""");
            return s;
        }, reconnectMin: TimeSpan.FromMilliseconds(5));
        live.Unauthorized += revoked => unauthorized.TrySetResult(revoked);
        live.Start();
        Assert.True(await unauthorized.Task.WaitAsync(TimeSpan.FromSeconds(5)));
        await Task.Delay(100);
        Assert.Equal(1, made);
        Assert.False(live.IsLive);
    }

    [Fact]
    public async Task Closed_Reconnects()
    {
        var made = 0;
        var secondHello = new TaskCompletionSource();
        await using var live = new LiveConnection(new Uri("ws://127.0.0.1:1/api/v1/ws"), "t", () =>
        {
            var n = Interlocked.Increment(ref made);
            var s = new FakeSocket();
            s.Incoming.Writer.TryWrite("""{"type":"hello","cursor":1,"serverTime":"2026-12-05T16:00:00Z","deviceId":"dev_1"}""");
            if (n == 1) s.Incoming.Writer.TryWrite(null); // server closed
            return s;
        }, reconnectMin: TimeSpan.FromMilliseconds(5), reconnectMax: TimeSpan.FromMilliseconds(20));
        live.Hello += _ => { if (Volatile.Read(ref made) >= 2) secondHello.TrySetResult(); };
        live.Start();
        await secondHello.Task.WaitAsync(TimeSpan.FromSeconds(5));
        Assert.True(made >= 2);
    }

    [Fact]
    public async Task MissingPong_Reconnects()
    {
        var made = 0;
        var reconnected = new TaskCompletionSource();
        await using var live = new LiveConnection(new Uri("ws://127.0.0.1:1/api/v1/ws"), "t", () =>
        {
            var n = Interlocked.Increment(ref made);
            if (n >= 2) reconnected.TrySetResult();
            return new SilentSocket();
        }, pingInterval: TimeSpan.FromMilliseconds(20), pongTimeout: TimeSpan.FromMilliseconds(20), reconnectMin: TimeSpan.FromMilliseconds(5));
        live.Start();
        await reconnected.Task.WaitAsync(TimeSpan.FromSeconds(5));
    }

    [Fact]
    public void Backoff_GrowsWithJitterAndCaps()
    {
        var min = TimeSpan.FromSeconds(1);
        var max = TimeSpan.FromSeconds(30);
        Assert.Equal(TimeSpan.FromMilliseconds(800), LiveConnection.BackoffDelay(0, min, max, 0));
        Assert.Equal(TimeSpan.FromMilliseconds(1200), LiveConnection.BackoffDelay(0, min, max, 1));
        Assert.Equal(TimeSpan.FromSeconds(36), LiveConnection.BackoffDelay(20, min, max, 1));
    }

    /// <summary>Accepts everything, answers nothing (a dead connection the OS has not noticed).</summary>
    private sealed class SilentSocket : ILiveSocket
    {
        public int? CloseStatus => null;
        public Task ConnectAsync(Uri url, CancellationToken ct) => Task.CompletedTask;
        public Task SendTextAsync(string text, CancellationToken ct) => Task.CompletedTask;
        public async Task<string?> ReceiveTextAsync(CancellationToken ct)
        {
            await Task.Delay(Timeout.Infinite, ct);
            return null;
        }
        public void Dispose() { }
    }
}
