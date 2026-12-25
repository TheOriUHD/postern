using System.Net.WebSockets;
using System.Text;
using System.Text.Json;
using Postern.Core.Json;
using Postern.Core.Models;

namespace Postern.Core.Live;

/// <summary>Minimal WebSocket surface (ClientWebSocket in the app, a fake in tests).</summary>
public interface ILiveSocket : IDisposable
{
    Task ConnectAsync(Uri url, CancellationToken ct);
    Task SendTextAsync(string text, CancellationToken ct);
    /// <summary>The next text message, or null when the socket closed (see <see cref="CloseStatus"/>).</summary>
    Task<string?> ReceiveTextAsync(CancellationToken ct);
    int? CloseStatus { get; }
}

public sealed class ClientLiveSocket : ILiveSocket
{
    private readonly ClientWebSocket _ws = new();

    public int? CloseStatus => (int?)_ws.CloseStatus;

    public Task ConnectAsync(Uri url, CancellationToken ct) => _ws.ConnectAsync(url, ct);

    public Task SendTextAsync(string text, CancellationToken ct) =>
        _ws.SendAsync(Encoding.UTF8.GetBytes(text), WebSocketMessageType.Text, true, ct);

    public async Task<string?> ReceiveTextAsync(CancellationToken ct)
    {
        var buffer = new byte[16 * 1024];
        using var ms = new MemoryStream();
        while (true)
        {
            WebSocketReceiveResult r;
            try
            {
                r = await _ws.ReceiveAsync(buffer, ct).ConfigureAwait(false);
            }
            catch (WebSocketException)
            {
                return null;
            }
            if (r.MessageType == WebSocketMessageType.Close) return null;
            ms.Write(buffer, 0, r.Count);
            if (ms.Length > 4 * 1024 * 1024) return null;
            if (r.EndOfMessage) return r.MessageType == WebSocketMessageType.Text ? Encoding.UTF8.GetString(ms.ToArray()) : "";
        }
    }

    public void Dispose() => _ws.Dispose();
}

/// <summary>
/// Live updates from the engine: GET /api/v1/ws, {"type":"auth","token"} first, a ping
/// every 30 s (no pong within 10 s: the socket is dead), reconnect with backoff. Close
/// codes 4001 (session revoked) and 4401 (unauthorized) stop it for good. The same
/// behaviour as packages/core/src/sync.ts. Events are raised on thread-pool threads.
/// </summary>
public sealed class LiveConnection : IAsyncDisposable
{
    public const int CloseRevoked = 4001;
    public const int CloseUnauthorized = 4401;

    private readonly Uri _url;
    private readonly string _token;
    private readonly Func<ILiveSocket> _socketFactory;
    private readonly TimeSpan _pingInterval;
    private readonly TimeSpan _pongTimeout;
    private readonly TimeSpan _reconnectMin;
    private readonly TimeSpan _reconnectMax;
    private readonly Action<string> _log;
    private CancellationTokenSource? _cts;
    private Task? _loop;
    private long _lastPong;

    public LiveConnection(Uri url, string token, Func<ILiveSocket>? socketFactory = null, TimeSpan? pingInterval = null, TimeSpan? pongTimeout = null,
        TimeSpan? reconnectMin = null, TimeSpan? reconnectMax = null, Action<string>? log = null)
    {
        _url = url;
        _token = token;
        _socketFactory = socketFactory ?? (() => new ClientLiveSocket());
        _pingInterval = pingInterval ?? TimeSpan.FromSeconds(30);
        _pongTimeout = pongTimeout ?? TimeSpan.FromSeconds(10);
        _reconnectMin = reconnectMin ?? TimeSpan.FromSeconds(1);
        _reconnectMax = reconnectMax ?? TimeSpan.FromSeconds(30);
        _log = log ?? (_ => { });
    }

    /// <summary>True between "hello" and the socket closing.</summary>
    public bool IsLive { get; private set; }

    public event Action<bool>? LiveChanged;
    public event Action<WsHello>? Hello;
    /// <summary>The change log advanced: fetch /sync/changes from your cursor.</summary>
    public event Action<long>? ChangesAvailable;
    public event Action<MailNotification>? Notification;
    /// <summary>Someone used a code from "Connect a device": approve or deny on this device.</summary>
    public event Action<WsPairingRequest>? PairingRequest;
    public event Action<IReadOnlyList<string>>? PairingOpen;
    public event Action<WsEngineStatus>? EngineStatus;
    public event Action<bool>? HubUpdating;
    /// <summary>Zero-access: true when the data is locked and needs the password (account.locked, or a locked hello), false once unlocked.</summary>
    public event Action<bool>? AccountLocked;
    /// <summary>Signed out (revoked or unauthorized): no more reconnects.</summary>
    public event Action<bool>? Unauthorized;

    public void Start()
    {
        if (_loop is not null) return;
        _cts = new CancellationTokenSource();
        _loop = Task.Run(() => RunAsync(_cts.Token));
    }

    /// <summary>Drop the socket and reconnect at once (resume from sleep, network change).</summary>
    public void ReconnectNow() => _kick?.TrySetResult();

    private TaskCompletionSource? _kick;

    public async ValueTask DisposeAsync()
    {
        _cts?.Cancel();
        if (_loop is not null)
        {
            try { await _loop.ConfigureAwait(false); } catch (OperationCanceledException) { }
        }
        _cts?.Dispose();
    }

    public static TimeSpan BackoffDelay(int attempt, TimeSpan min, TimeSpan max, double jitter01)
    {
        var baseMs = Math.Min(max.TotalMilliseconds, min.TotalMilliseconds * Math.Pow(2, Math.Min(attempt, 30)));
        // ±20 % so many clients do not reconnect in lockstep.
        return TimeSpan.FromMilliseconds(baseMs * (0.8 + 0.4 * Math.Clamp(jitter01, 0, 1)));
    }

    private async Task RunAsync(CancellationToken ct)
    {
        var attempt = 0;
        while (!ct.IsCancellationRequested)
        {
            var result = await RunOnceAsync(ct).ConfigureAwait(false);
            SetLive(false);
            if (result.revoked || result.unauthorized)
            {
                _log($"live: signed out (close {result.closeStatus})");
                Unauthorized?.Invoke(result.revoked);
                return;
            }
            if (ct.IsCancellationRequested) return;
            attempt = result.wasLive ? 0 : attempt + 1;
            var delay = result.kicked ? TimeSpan.Zero : BackoffDelay(attempt, _reconnectMin, _reconnectMax, Random.Shared.NextDouble());
            _log($"live: disconnected (close {result.closeStatus?.ToString() ?? "-"}), reconnecting in {delay.TotalSeconds:0.#} s");
            try
            {
                await Task.Delay(delay, ct).ConfigureAwait(false);
            }
            catch (OperationCanceledException)
            {
                return;
            }
        }
    }

    private async Task<(bool wasLive, bool revoked, bool unauthorized, bool kicked, int? closeStatus)> RunOnceAsync(CancellationToken outer)
    {
        using var socket = _socketFactory();
        using var cts = CancellationTokenSource.CreateLinkedTokenSource(outer);
        var kick = new TaskCompletionSource(TaskCreationOptions.RunContinuationsAsynchronously);
        _kick = kick;
        var wasLive = false;
        try
        {
            using (var connectTimeout = CancellationTokenSource.CreateLinkedTokenSource(cts.Token))
            {
                connectTimeout.CancelAfter(TimeSpan.FromSeconds(15));
                await socket.ConnectAsync(_url, connectTimeout.Token).ConfigureAwait(false);
            }
            await socket.SendTextAsync(JsonSerializer.Serialize(new WsAuth("auth", _token), PosternJsonContext.Default.WsAuth), cts.Token).ConfigureAwait(false);
            Interlocked.Exchange(ref _lastPong, Environment.TickCount64);
            var pinger = PingLoopAsync(socket, cts);
            _ = kick.Task.ContinueWith(_ => cts.Cancel(), TaskScheduler.Default);
            while (!cts.IsCancellationRequested)
            {
                var text = await socket.ReceiveTextAsync(cts.Token).ConfigureAwait(false);
                if (text is null) break;
                var msg = ServerWsMessage.Parse(text);
                switch (msg)
                {
                    case WsHello h:
                        wasLive = true;
                        SetLive(true);
                        Hello?.Invoke(h);
                        if (h.Locked) AccountLocked?.Invoke(true);
                        break;
                    case WsAccountLocked:
                        AccountLocked?.Invoke(true);
                        break;
                    case WsAccountUnlocked:
                        AccountLocked?.Invoke(false);
                        break;
                    case WsChanges c:
                        ChangesAvailable?.Invoke(c.Cursor);
                        break;
                    case WsNotification n:
                        Notification?.Invoke(n.Notification);
                        break;
                    case WsPairingRequest p:
                        PairingRequest?.Invoke(p);
                        break;
                    case WsPairingOpen o:
                        PairingOpen?.Invoke(o.ClaimIds);
                        break;
                    case WsHubUpdating u:
                        HubUpdating?.Invoke(u.Updating);
                        break;
                    case WsEngineStatus s:
                        EngineStatus?.Invoke(s);
                        break;
                    case WsPong:
                        Interlocked.Exchange(ref _lastPong, Environment.TickCount64);
                        break;
                    case WsSessionRevoked:
                        return (wasLive, true, false, false, CloseRevoked);
                    case WsError e when e.Code == "unauthorized":
                        return (wasLive, false, true, false, CloseUnauthorized);
                }
            }
            cts.Cancel();
            try { await pinger.ConfigureAwait(false); } catch (OperationCanceledException) { }
        }
        catch (OperationCanceledException)
        {
            // stopped, kicked or timed out
        }
        catch (Exception e) when (e is WebSocketException or IOException or System.Net.Http.HttpRequestException or InvalidOperationException)
        {
            _log("live: " + e.Message);
        }
        var status = socket.CloseStatus;
        return (wasLive, status == CloseRevoked, status == CloseUnauthorized, kick.Task.IsCompleted && !outer.IsCancellationRequested, status);
    }

    private async Task PingLoopAsync(ILiveSocket socket, CancellationTokenSource cts)
    {
        var ping = JsonSerializer.Serialize(new WsPing("ping"), PosternJsonContext.Default.WsPing);
        while (!cts.IsCancellationRequested)
        {
            await Task.Delay(_pingInterval, cts.Token).ConfigureAwait(false);
            var sentAt = Environment.TickCount64;
            await socket.SendTextAsync(ping, cts.Token).ConfigureAwait(false);
            await Task.Delay(_pongTimeout, cts.Token).ConfigureAwait(false);
            if (Interlocked.Read(ref _lastPong) < sentAt)
            {
                _log("live: no pong, reconnecting");
                cts.Cancel();
                return;
            }
        }
    }

    private void SetLive(bool live)
    {
        if (IsLive == live) return;
        IsLive = live;
        LiveChanged?.Invoke(live);
    }
}
