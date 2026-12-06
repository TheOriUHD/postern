using Postern.Core.Api;
using Postern.Core.Auth;
using Postern.Core.Engine;
using Postern.Core.Live;
using Postern.Core.Models;
using Postern.Core.Rendering;
using Postern.Core.State;

namespace Postern.Core.Tests;

/// <summary>
/// Runs the real engine binary against a local dev Hub with devmail's fake mail. Skipped
/// unless these are set (scripts/dev-hub.ps1 -Test sets them up on Windows):
///   POSTERN_E2E_ENGINE      path to postern-hub(.exe)
///   POSTERN_E2E_HUB         dev Hub URL, e.g. http://127.0.0.1:28080
///   POSTERN_E2E_TOKEN_FILE  file with a device token for that Hub (a test account)
/// Never point it at a real Hub.
/// </summary>
public class EngineEndToEndTests
{
    private static (string engine, Uri hub, string token)? Config()
    {
        var engine = Environment.GetEnvironmentVariable("POSTERN_E2E_ENGINE");
        var hub = Environment.GetEnvironmentVariable("POSTERN_E2E_HUB");
        var tokenFile = Environment.GetEnvironmentVariable("POSTERN_E2E_TOKEN_FILE");
        if (string.IsNullOrEmpty(engine) || string.IsNullOrEmpty(hub) || string.IsNullOrEmpty(tokenFile)) return null;
        return (engine, HubAddress.Normalize(hub)!, File.ReadAllText(tokenFile).Trim());
    }

    [Fact]
    public async Task RealEngine_StartsSyncsServesTheApiAndStops()
    {
        var cfg = Config();
        Assert.SkipWhen(cfg is null, "POSTERN_E2E_ENGINE / POSTERN_E2E_HUB / POSTERN_E2E_TOKEN_FILE not set");
        var (engine, hub, token) = cfg!.Value;
        var data = Directory.CreateTempSubdirectory("postern-e2e-").FullName;
        var log = new List<string>();
        var sup = new EngineSupervisor(new EngineOptions
        {
            EnginePath = engine,
            HubOrigin = HubAddress.Origin(hub),
            DataDir = Path.Combine(data, "engine", HubAddress.IdFor(hub)),
            HubToken = token,
        }, log: l => { lock (log) log.Add(l); });
        try
        {
            var ep = await sup.StartAsync();
            Assert.Equal("127.0.0.1", ep.Url.Host);
            lock (log) Assert.DoesNotContain(log, l => l.Contains(ep.Token));

            using var http = new HttpClient { Timeout = TimeSpan.FromSeconds(20) };
            var api = new PosternApiClient(http, ep.Url, ep.Token);
            var info = await api.GetInfoAsync();
            Assert.Equal("engine", info.Mode);
            Assert.Equal(HubAddress.Origin(hub), info.HubUrl);

            var state = new MailState();
            state.ApplyBootstrap(await api.GetBootstrapAsync());
            Assert.NotEmpty(state.Mailboxes);

            // The engine syncs from devmail itself: wait for mail in the inbox.
            ThreadPage page = new();
            for (var i = 0; i < 60 && page.Threads.Count == 0; i++)
            {
                page = await api.GetThreadsAsync(new ThreadListQuery { View = "inbox", Limit = 20 });
                if (page.Threads.Count == 0) await Task.Delay(500);
            }
            Assert.NotEmpty(page.Threads);
            var detail = await api.GetThreadAsync(page.Threads[0].Id);
            Assert.NotEmpty(detail.Messages);
            var body = detail.NewestBody ?? await api.GetMessageBodyAsync(detail.Messages[^1].Id);
            Assert.NotNull(MailDocument.Build(body, ep.Url));
            var counts = await api.GetCountsAsync();
            Assert.True(counts.Views.ContainsKey("inbox"));
            foreach (var m in state.Mailboxes)
                Assert.NotEmpty(state.FoldersOf(m.Id));

            await using var live = new LiveConnection(api.WebSocketUrl, ep.Token);
            var hello = new TaskCompletionSource<WsHello>();
            live.Hello += h => hello.TrySetResult(h);
            live.Start();
            Assert.True((await hello.Task.WaitAsync(TimeSpan.FromSeconds(15))).Cursor > 0);

            var changes = await api.GetChangesAsync(state.Cursor);
            state.Apply(changes);
            Assert.True(state.Cursor >= changes.Cursor);
        }
        finally
        {
            await sup.StopAsync(TimeSpan.FromSeconds(8));
            Assert.False(sup.IsRunning);
            // Closing stdin stopped it cleanly; it never had to be killed.
            lock (log)
            {
                Assert.DoesNotContain(log, l => l.Contains("stopping it", StringComparison.Ordinal));
                Assert.Contains(log, l => l.StartsWith("--- engine exited code=0", StringComparison.Ordinal));
            }
            try { Directory.Delete(data, true); } catch (IOException) { }
        }
    }
}
