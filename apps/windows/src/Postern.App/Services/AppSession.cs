using System.Net;
using Microsoft.UI.Dispatching;
using Postern.Core.Api;
using Postern.Core.Auth;
using Postern.Core.Engine;
using Postern.Core.Live;
using Postern.Core.Models;
using Postern.Core.State;

namespace Postern.App.Services;

public enum SessionStatus
{
    Starting,
    Ready,
    /// <summary>The engine stopped unexpectedly and is being restarted.</summary>
    Restarting,
    /// <summary>The engine could not be started (see <see cref="AppSession.Problem"/>); Retry is possible.</summary>
    Failed,
    SignedOut,
}

/// <summary>
/// One signed-in session: the engine process, the API client for it, live updates and the
/// navigation state. All events are raised on the UI thread.
/// </summary>
public sealed class AppSession : IAsyncDisposable
{
    private static readonly HttpClient EngineHttp = new(new SocketsHttpHandler
    {
        // The engine is on loopback: never through a proxy.
        UseProxy = false,
        AllowAutoRedirect = false,
        PooledConnectionLifetime = TimeSpan.FromMinutes(5),
    })
    { Timeout = TimeSpan.FromSeconds(60) };

    private readonly DispatcherQueue _ui;
    private readonly SemaphoreSlim _pull = new(1, 1);
    private Account _account;
    private EngineSupervisor? _engine;
    private LiveConnection? _live;
    private bool _disposed;

    public AppSession(Account account, DispatcherQueue ui)
    {
        _account = account;
        _ui = ui;
    }

    public Account Account => _account;
    public MailState State { get; } = new();
    public PosternApiClient? Api { get; private set; }
    public SessionStatus Status { get; private set; } = SessionStatus.Starting;
    /// <summary>What went wrong, for the status screen (plain words) and its details (engine output).</summary>
    public (string Title, string Detail)? Problem { get; private set; }
    /// <summary>The last lines the engine printed (redacted), shown under "Details".</summary>
    public string ProblemTechnical { get; private set; } = "";
    public bool HubOnline { get; private set; } = true;
    public bool IsLive { get; private set; }

    public event Action? StatusChanged;
    public event Action? NavigationChanged;
    public event Action<ChangeSummary>? MailChanged;
    public event Action? ConnectionChanged;
    public event Action<MailNotification>? Notified;

    public async Task StartAsync()
    {
        SetStatus(SessionStatus.Starting);
        var hubId = HubAddress.IdFor(_account.Hub);
        _engine = new EngineSupervisor(new EngineOptions
        {
            EnginePath = AppPaths.EngineBinary,
            HubOrigin = HubAddress.Origin(_account.Hub),
            DataDir = AppPaths.EngineData(hubId),
            HubToken = _account.Token,
            EdgeHeaders = _account.EdgeHeaders,
            RememberedPort = _account.EnginePort,
        }, log: Log.Engine.Write);
        _engine.PortChosen += port =>
        {
            if (port == _account.EnginePort) return;
            _account = _account with { EnginePort = port };
            try { AccountStore.Save(_account); } catch (IOException) { }
        };
        _engine.Restarted += ep => OnUi(async () => await ConnectAsync(ep));
        _engine.Crashed += (code, delay) => OnUi(() =>
        {
            Log.Info($"engine exited ({code}), restarting in {delay.TotalSeconds:0.#} s");
            SetStatus(SessionStatus.Restarting);
        });
        _engine.SignedOut += () => OnUi(SignedOutByHub);
        _engine.GaveUp += e => OnUi(() => Fail(e));

        try
        {
            var ep = await _engine.StartAsync();
            await ConnectAsync(ep);
        }
        catch (EngineSignedOutException)
        {
            SignedOutByHub();
        }
        catch (EngineStartException e)
        {
            Fail(e);
        }
    }

    public void Retry()
    {
        if (_engine is null) return;
        SetStatus(SessionStatus.Starting);
        _engine.RestartNow();
    }

    private async Task ConnectAsync(EngineEndpoint ep)
    {
        if (_disposed) return;
        Log.Info($"engine ready on {ep.Url}");
        Api = new PosternApiClient(EngineHttp, ep.Url, ep.Token);
        try
        {
            State.ApplyBootstrap(await Api.GetBootstrapAsync());
        }
        catch (PosternApiException e) when (e.IsUnauthorized)
        {
            SignedOutByHub();
            return;
        }
        catch (PosternApiException e)
        {
            Fail(new EngineStartException(EngineFailureKind.Exited, "bootstrap failed: " + e.Message, [e.Message]));
            return;
        }
        HubOnline = State.Hub?.HubOnline ?? true;
        if (!string.IsNullOrEmpty(State.Hub?.Name) && State.Hub!.Name != _account.HubName)
        {
            _account = _account with { HubName = State.Hub.Name };
            try { AccountStore.Save(_account); } catch (IOException) { }
        }

        if (_live is not null) await _live.DisposeAsync();
        _live = new LiveConnection(Api.WebSocketUrl, ep.Token, log: Log.Info);
        _live.LiveChanged += live => OnUi(() =>
        {
            IsLive = live;
            ConnectionChanged?.Invoke();
        });
        _live.Hello += _ => OnUi(async () => await PullChangesAsync());
        _live.ChangesAvailable += _ => OnUi(async () => await PullChangesAsync());
        _live.EngineStatus += s => OnUi(() =>
        {
            HubOnline = s.HubOnline;
            ConnectionChanged?.Invoke();
        });
        _live.Notification += n => OnUi(() => Notified?.Invoke(n));
        _live.Unauthorized += _ => OnUi(SignedOutByHub);
        _live.Start();

        Problem = null;
        SetStatus(SessionStatus.Ready);
        NavigationChanged?.Invoke();
        MailChanged?.Invoke(new ChangeSummary { Threads = true, Counts = true, Navigation = true });
    }

    /// <summary>Applies everything after our cursor (one pull at a time; a pull that finds nothing is cheap).</summary>
    private async Task PullChangesAsync()
    {
        var api = Api;
        if (api is null || _disposed) return;
        if (!await _pull.WaitAsync(0)) return; // a pull is running; it fetches up to the newest cursor anyway
        try
        {
            ChangeSummary total = new();
            var threadIds = new HashSet<string>();
            for (var i = 0; i < 50; i++)
            {
                var page = await api.GetChangesAsync(State.Cursor);
                var s = State.Apply(page);
                threadIds.UnionWith(s.ThreadIds);
                total = total with
                {
                    Navigation = total.Navigation || s.Navigation,
                    Threads = total.Threads || s.Threads,
                    Counts = total.Counts || s.Counts,
                    SignedOut = total.SignedOut || s.SignedOut,
                };
                if (!page.HasMore) break;
            }
            if (total.SignedOut)
            {
                SignedOutByHub();
                return;
            }
            if (total.Navigation) NavigationChanged?.Invoke();
            if (total.Threads || total.Counts) MailChanged?.Invoke(total with { ThreadIds = threadIds });
        }
        catch (PosternApiException e) when (e.Status == HttpStatusCode.Gone)
        {
            // The cursor expired: start over from a fresh bootstrap.
            Log.Info("changes: cursor expired, bootstrapping again");
            State.ApplyBootstrap(await api.GetBootstrapAsync());
            NavigationChanged?.Invoke();
            MailChanged?.Invoke(new ChangeSummary { Threads = true, Counts = true, Navigation = true });
        }
        catch (PosternApiException e)
        {
            Log.Info("changes: " + e.Message);
        }
        finally
        {
            _pull.Release();
        }
    }

    /// <summary>Signs this computer out of the Hub, stops the engine and forgets the account.</summary>
    public async Task SignOutAsync()
    {
        var api = Api;
        if (api is not null)
        {
            try
            {
                await api.LogoutAsync();
            }
            catch (PosternApiException e)
            {
                // Offline: the Hub keeps the device until it is removed there; the local copy goes anyway.
                Log.Info("sign out: Hub not reached: " + e.Message);
            }
        }
        await DisposeAsync();
        AccountStore.Delete();
        DeleteEngineData();
        SetStatus(SessionStatus.SignedOut);
    }

    private void SignedOutByHub()
    {
        if (Status == SessionStatus.SignedOut) return;
        Log.Info("signed out by the Hub");
        AccountStore.Delete();
        Problem = ("You were signed out", "This computer was removed from your Hub, or its sign-in expired. Sign in again to continue.");
        SetStatus(SessionStatus.SignedOut);
        _ = DisposeAsync().AsTask();
    }

    private void DeleteEngineData()
    {
        var dir = AppPaths.EngineData(HubAddress.IdFor(_account.Hub));
        try
        {
            if (Directory.Exists(dir)) Directory.Delete(dir, true);
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            Log.Info("sign out: could not remove the local mail copy: " + e.Message);
        }
    }

    private void Fail(EngineStartException e)
    {
        Log.Info($"engine: {e.Kind}: {e.Message}\n  " + string.Join("\n  ", e.Lines));
        ProblemTechnical = string.Join(Environment.NewLine, e.Lines.Prepend(e.Message));
        Problem = e.Kind switch
        {
            EngineFailureKind.Unavailable => ("Postern is incomplete", "The mail service that comes with Postern is missing. Reinstall Postern."),
            EngineFailureKind.Timeout => ("Postern is taking too long to start", "Your mail did not open in time. Try again; if it keeps happening, restart your computer."),
            _ when e.Lines.Any(l => l.Contains("another mail engine is running", StringComparison.OrdinalIgnoreCase)) =>
                ("Postern is already running", "Another Postern window or an earlier copy is still using your mail. Close it, then try again."),
            _ => ("Postern couldn't open your mail", "The mail service on this computer stopped. Try again; the details below help if it keeps happening."),
        };
        SetStatus(SessionStatus.Failed);
    }

    private void SetStatus(SessionStatus s)
    {
        Status = s;
        StatusChanged?.Invoke();
    }

    private void OnUi(Action a) => _ui.TryEnqueue(() =>
    {
        if (!_disposed || Status == SessionStatus.SignedOut) a();
    });

    private void OnUi(Func<Task> a) => _ui.TryEnqueue(async () =>
    {
        if (_disposed) return;
        try
        {
            await a();
        }
        catch (Exception e)
        {
            Log.Info("session: " + e);
        }
    });

    public async ValueTask DisposeAsync()
    {
        if (_disposed) return;
        _disposed = true;
        if (_live is not null) await _live.DisposeAsync();
        if (_engine is not null) await _engine.StopAsync();
    }
}
