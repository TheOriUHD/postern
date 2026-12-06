using Postern.Core.Engine;

namespace Postern.Core.Tests;

public class EngineProtocolTests
{
    [Fact]
    public void ReadyLine()
    {
        var r = Assert.IsType<EngineEvent.Ready>(EngineProtocol.ParseLine("""{"event":"ready","url":"http://127.0.0.1:63009","token":"mcl_abc"}"""));
        Assert.Equal(new Uri("http://127.0.0.1:63009"), r.Url);
        Assert.Equal("mcl_abc", r.Token);
        Assert.DoesNotContain("mcl_abc", r.ToString());
    }

    [Theory]
    [InlineData("""{"event":"ready","url":"https://127.0.0.1:63009","token":"t"}""")] // not plain http
    [InlineData("""{"event":"ready","url":"http://10.0.0.5:63009","token":"t"}""")] // not loopback
    [InlineData("""{"event":"ready","url":"http://127.0.0.1","token":"t"}""")] // no port
    [InlineData("""{"event":"ready","url":"http://127.0.0.1:1","token":""}""")] // no token
    [InlineData("""{"level":"INFO","msg":"listening"}""")] // a log line
    [InlineData("listening on 127.0.0.1")]
    [InlineData("{broken")]
    public void NotProtocol(string line) => Assert.Null(EngineProtocol.ParseLine(line));

    [Fact]
    public void SignedOutLine() => Assert.IsType<EngineEvent.SignedOut>(EngineProtocol.ParseLine("""  {"event":"signedOut"}  """));

    [Fact]
    public void Redact() =>
        Assert.Equal("""{"event":"ready","url":"http://127.0.0.1:1","token":"<redacted>"}""",
            EngineProtocol.Redact("""{"event":"ready","url":"http://127.0.0.1:1","token":"mcl_secret"}"""));

    [Fact]
    public void Arguments() =>
        Assert.Equal(["engine", "--hub", "https://h.example", "--data-dir", @"C:\d", "--listen", "127.0.0.1:0"],
            EngineProtocol.Arguments("https://h.example", @"C:\d", 0));

    [Fact]
    public void Environment_TokenInEnvNeverStrayHeaders()
    {
        var inherited = new Dictionary<string, string?>
        {
            ["PATH"] = "x",
            ["POSTERN_HUB_EDGE_HEADERS"] = "{\"X-Stray\":\"1\"}",
            ["MC_HUB_TOKEN"] = "old",
            ["MC_HUB_EDGE_HEADERS"] = "old",
        };
        var env = EngineProtocol.Environment(inherited, "hub-token", null);
        Assert.Equal("hub-token", env["POSTERN_HUB_TOKEN"]);
        Assert.Equal("json", env["POSTERN_LOG_FORMAT"]);
        Assert.Equal("x", env["PATH"]);
        Assert.False(env.ContainsKey("POSTERN_HUB_EDGE_HEADERS"));
        Assert.False(env.ContainsKey("MC_HUB_TOKEN"));
        Assert.False(env.ContainsKey("MC_HUB_EDGE_HEADERS"));
        var withEdge = EngineProtocol.Environment(inherited, "t", new Dictionary<string, string> { ["CF-Access-Client-Id"] = "id" });
        Assert.Equal("{\"CF-Access-Client-Id\":\"id\"}", withEdge["POSTERN_HUB_EDGE_HEADERS"]);
    }

    [Fact]
    public void RestartDelay_DoublesAndCaps()
    {
        var b = TimeSpan.FromSeconds(1);
        var max = TimeSpan.FromSeconds(30);
        Assert.Equal(TimeSpan.FromSeconds(1), EngineProtocol.RestartDelay(0, b, max));
        Assert.Equal(TimeSpan.FromSeconds(2), EngineProtocol.RestartDelay(1, b, max));
        Assert.Equal(TimeSpan.FromSeconds(16), EngineProtocol.RestartDelay(4, b, max));
        Assert.Equal(TimeSpan.FromSeconds(30), EngineProtocol.RestartDelay(10, b, max));
        Assert.Equal(TimeSpan.FromSeconds(30), EngineProtocol.RestartDelay(1000, b, max));
    }

    [Fact]
    public void AddressInUse_IncludingTheWindowsWording()
    {
        Assert.True(EngineProtocol.IsAddressInUse(["listen tcp 127.0.0.1:5000: bind: Only one usage of each socket address (protocol/network address/port) is normally permitted."]));
        Assert.True(EngineProtocol.IsAddressInUse(["bind: address already in use"]));
        Assert.False(EngineProtocol.IsAddressInUse(["all good"]));
    }
}

/// <summary>A scripted engine process.</summary>
internal sealed class FakeProcess : IEngineProcess
{
    public required EngineStartInfo Info { get; init; }
    public Action<FakeProcess>? OnStart { get; init; }
    public bool StdinClosed { get; private set; }
    public bool Killed { get; private set; }
    public int Id => 4242;
    public bool HasExited { get; private set; }
    public event Action<string>? StdoutLine;
    public event Action<string>? StderrLine;
    public event Action<int>? Exited;

    public void Start() => OnStart?.Invoke(this);
    public void Out(string line) => StdoutLine?.Invoke(line);
    public void Err(string line) => StderrLine?.Invoke(line);

    public void Exit(int code)
    {
        if (HasExited) return;
        HasExited = true;
        Exited?.Invoke(code);
    }

    public void CloseStdin()
    {
        StdinClosed = true;
        Task.Run(() => Exit(0));
    }

    public void Kill()
    {
        Killed = true;
        Task.Run(() => Exit(1));
    }

    public void Dispose() { }
}

internal sealed class FakeFactory(params Action<FakeProcess>[] scripts) : IEngineProcessFactory
{
    public List<FakeProcess> Started { get; } = [];

    public IEngineProcess Create(EngineStartInfo info)
    {
        var script = scripts[Math.Min(Started.Count, scripts.Length - 1)];
        var p = new FakeProcess { Info = info, OnStart = script };
        Started.Add(p);
        return p;
    }
}

public sealed class EngineSupervisorTests : IDisposable
{
    private readonly string _dir = Directory.CreateTempSubdirectory("postern-test-").FullName;
    private readonly string _exe;

    public EngineSupervisorTests()
    {
        _exe = Path.Combine(_dir, "postern-hub.exe");
        File.WriteAllText(_exe, "fake");
    }

    public void Dispose() => Directory.Delete(_dir, true);

    private EngineOptions Options(int port = 0) => new()
    {
        EnginePath = _exe,
        HubOrigin = "https://mail.example.com",
        DataDir = Path.Combine(_dir, "data"),
        HubToken = "hub-token",
        RememberedPort = port,
        ReadyTimeout = TimeSpan.FromMilliseconds(500),
        BackoffBase = TimeSpan.FromMilliseconds(10),
        BackoffMax = TimeSpan.FromMilliseconds(40),
        MaxAttempts = 3,
        InheritedEnvironment = new Dictionary<string, string?> { ["PATH"] = "x" },
    };

    private static Action<FakeProcess> Ready(int port) =>
        p => Task.Run(() => p.Out($$"""{"event":"ready","url":"http://127.0.0.1:{{port}}","token":"mcl_t{{port}}"}"""));

    [Fact]
    public async Task Start_ReturnsTheEndpointAndPassesTheTokenInTheEnvironment()
    {
        var factory = new FakeFactory(Ready(51000));
        var ports = new List<int>();
        await using var s = new EngineSupervisor(Options(51000), factory, portFree: _ => true);
        s.PortChosen += ports.Add;
        var ep = await s.StartAsync();
        Assert.Equal(new Uri("http://127.0.0.1:51000"), ep.Url);
        Assert.Equal("mcl_t51000", ep.Token);
        Assert.True(s.IsRunning);
        Assert.Equal([51000], ports);
        var info = factory.Started[0].Info;
        Assert.Equal(_exe, info.FileName);
        Assert.Contains("127.0.0.1:51000", info.Arguments);
        Assert.DoesNotContain("hub-token", info.Arguments);
        Assert.Equal("hub-token", info.Environment["POSTERN_HUB_TOKEN"]);
    }

    [Fact]
    public async Task Start_SkipsABusyRememberedPort()
    {
        var factory = new FakeFactory(Ready(52001));
        await using var s = new EngineSupervisor(Options(52000), factory, portFree: _ => false);
        await s.StartAsync();
        Assert.Contains("127.0.0.1:0", factory.Started[0].Info.Arguments);
    }

    [Fact]
    public async Task Start_RetriesOnPortZeroWhenTheRememberedPortWasTaken()
    {
        var factory = new FakeFactory(
            p => Task.Run(() => { p.Err("bind: Only one usage of each socket address (protocol/network address/port) is normally permitted."); p.Exit(1); }),
            Ready(52002));
        await using var s = new EngineSupervisor(Options(52000), factory, portFree: _ => true);
        var ep = await s.StartAsync();
        Assert.Equal(52002, ep.Url.Port);
        Assert.Contains("127.0.0.1:52000", factory.Started[0].Info.Arguments);
        Assert.Contains("127.0.0.1:0", factory.Started[1].Info.Arguments);
    }

    [Fact]
    public async Task Start_SignedOutBeforeReady()
    {
        var factory = new FakeFactory(p => Task.Run(() => { p.Out("""{"event":"signedOut"}"""); p.Exit(3); }));
        await using var s = new EngineSupervisor(Options(), factory);
        await Assert.ThrowsAsync<EngineSignedOutException>(s.StartAsync);
    }

    [Fact]
    public async Task Start_ExitBeforeReadyReportsTheLastLinesRedacted()
    {
        var factory = new FakeFactory(p => Task.Run(() => { p.Err("cannot open database"); p.Out("""{"event":"x","token":"secret"}"""); p.Exit(1); }));
        await using var s = new EngineSupervisor(Options(), factory);
        var e = await Assert.ThrowsAsync<EngineStartException>(s.StartAsync);
        Assert.Equal(EngineFailureKind.Exited, e.Kind);
        Assert.Contains("cannot open database", e.Lines);
        Assert.DoesNotContain(e.Lines, l => l.Contains("secret"));
    }

    [Fact]
    public async Task Start_TimesOutAndKills()
    {
        var factory = new FakeFactory(_ => { });
        await using var s = new EngineSupervisor(Options(), factory);
        var e = await Assert.ThrowsAsync<EngineStartException>(s.StartAsync);
        Assert.Equal(EngineFailureKind.Timeout, e.Kind);
        Assert.True(factory.Started[0].Killed);
    }

    [Fact]
    public async Task Start_WithoutBinary()
    {
        File.Delete(_exe);
        await using var s = new EngineSupervisor(Options(), new FakeFactory(Ready(1)));
        Assert.Equal(EngineFailureKind.Unavailable, (await Assert.ThrowsAsync<EngineStartException>(s.StartAsync)).Kind);
    }

    [Fact]
    public async Task Crash_IsRestartedWithTheSamePort()
    {
        var factory = new FakeFactory(Ready(53000), Ready(53000));
        await using var s = new EngineSupervisor(Options(), factory);
        var restarted = new TaskCompletionSource<EngineEndpoint>();
        var crashed = 0;
        s.Crashed += (_, _) => crashed++;
        s.Restarted += ep => restarted.TrySetResult(ep);
        await s.StartAsync();
        factory.Started[0].Exit(2);
        var ep = await restarted.Task.WaitAsync(TimeSpan.FromSeconds(5));
        Assert.Equal(53000, ep.Url.Port);
        Assert.Equal(1, crashed);
        Assert.Equal(1, s.Restarts);
        Assert.Contains("127.0.0.1:53000", factory.Started[1].Info.Arguments);
    }

    [Fact]
    public async Task SignedOutWhileRunning()
    {
        var factory = new FakeFactory(Ready(54000));
        await using var s = new EngineSupervisor(Options(), factory);
        var signedOut = new TaskCompletionSource();
        s.SignedOut += () => signedOut.TrySetResult();
        await s.StartAsync();
        factory.Started[0].Out("""{"event":"signedOut"}""");
        factory.Started[0].Exit(3);
        await signedOut.Task.WaitAsync(TimeSpan.FromSeconds(5));
        await Task.Delay(100);
        Assert.Single(factory.Started); // never restarted
    }

    [Fact]
    public async Task DataFolderInUse_GivesUpWithoutLooping()
    {
        var factory = new FakeFactory(Ready(55000));
        await using var s = new EngineSupervisor(Options(), factory);
        var gaveUp = new TaskCompletionSource<EngineStartException>();
        s.GaveUp += e => gaveUp.TrySetResult(e);
        await s.StartAsync();
        factory.Started[0].Exit(4);
        var e = await gaveUp.Task.WaitAsync(TimeSpan.FromSeconds(5));
        Assert.Contains(e.Lines, l => l.Contains("another mail engine is running"));
        Assert.Single(factory.Started);
    }

    [Fact]
    public async Task RepeatedFailures_GiveUpThenRestartNowWorks()
    {
        var failing = (Action<FakeProcess>)(p => Task.Run(() => { p.Err("boom"); p.Exit(1); }));
        var factory = new FakeFactory(Ready(56000), failing, failing, failing, Ready(56000));
        await using var s = new EngineSupervisor(Options(), factory);
        var gaveUp = new TaskCompletionSource<EngineStartException>();
        var failures = 0;
        s.RestartFailed += _ => Interlocked.Increment(ref failures);
        s.GaveUp += e => gaveUp.TrySetResult(e);
        await s.StartAsync();
        factory.Started[0].Exit(1);
        var e = await gaveUp.Task.WaitAsync(TimeSpan.FromSeconds(5));
        Assert.Equal(EngineFailureKind.GaveUp, e.Kind);
        Assert.Equal(3, failures);
        Assert.Equal(4, factory.Started.Count);

        var restarted = new TaskCompletionSource<EngineEndpoint>();
        s.Restarted += ep => restarted.TrySetResult(ep);
        s.RestartNow();
        await restarted.Task.WaitAsync(TimeSpan.FromSeconds(5));
        Assert.Equal(5, factory.Started.Count);
    }

    [Fact]
    public async Task Stop_ClosesStdinAndDoesNotRestart()
    {
        var factory = new FakeFactory(Ready(57000));
        var s = new EngineSupervisor(Options(), factory);
        var crashed = false;
        s.Crashed += (_, _) => crashed = true;
        await s.StartAsync();
        await s.StopAsync(TimeSpan.FromSeconds(2));
        Assert.True(factory.Started[0].StdinClosed);
        Assert.False(factory.Started[0].Killed);
        await Task.Delay(100);
        Assert.False(crashed);
        Assert.Single(factory.Started);
        Assert.False(s.IsRunning);
    }
}
