using System.Net;
using System.Net.Sockets;
using Postern.Core.Localization;

namespace Postern.Core.Engine;

/// <summary>Why the engine did not start or keeps stopping.</summary>
public enum EngineFailureKind
{
    /// <summary>No engine binary next to the app.</summary>
    Unavailable,
    /// <summary>The process could not be started at all.</summary>
    Spawn,
    /// <summary>No ready line in time.</summary>
    Timeout,
    /// <summary>It stopped before it was ready (or another engine holds the data folder).</summary>
    Exited,
    /// <summary>Too many failed restarts in a row.</summary>
    GaveUp,
}

public sealed class EngineStartException(EngineFailureKind kind, string message, IReadOnlyList<string>? lines = null) : Exception(message)
{
    public EngineFailureKind Kind { get; } = kind;
    /// <summary>What the engine printed last (redacted), for the log and the details of an error message.</summary>
    public IReadOnlyList<string> Lines { get; } = lines ?? [];
}

/// <summary>The Hub revoked this computer (or its token is invalid); the engine has wiped its data.</summary>
public sealed class EngineSignedOutException() : Exception(Loc.Get("Engine_SignedOut"));

public sealed record EngineOptions
{
    public required string EnginePath { get; init; }
    /// <summary>Hub origin, e.g. https://mail.example.com.</summary>
    public required string HubOrigin { get; init; }
    public required string DataDir { get; init; }
    public required string HubToken { get; init; }
    public IReadOnlyDictionary<string, string>? EdgeHeaders { get; init; }
    /// <summary>Zero-access: the account key K at each (re)start (read every time, so a key that arrived later is passed on), or null.</summary>
    public Func<byte[]?>? AccountKey { get; init; }
    /// <summary>The keys for this computer's copy of the mail index at each (re)start (an option that can change), or null: plain.</summary>
    public Func<CacheKeys?>? CacheKeys { get; init; }
    /// <summary>Port of an earlier run (0: let the OS pick). Kept stable so the engine's address stays the same.</summary>
    public int RememberedPort { get; init; }
    public TimeSpan ReadyTimeout { get; init; } = TimeSpan.FromSeconds(30);
    public TimeSpan BackoffBase { get; init; } = TimeSpan.FromSeconds(1);
    public TimeSpan BackoffMax { get; init; } = TimeSpan.FromSeconds(30);
    /// <summary>Consecutive failed (re)starts before giving up.</summary>
    public int MaxAttempts { get; init; } = 6;
    /// <summary>Uptime after which a crash counts as a fresh failure (resets the backoff).</summary>
    public TimeSpan StableAfter { get; init; } = TimeSpan.FromSeconds(60);
    /// <summary>Environment the engine inherits (default: the app's own).</summary>
    public IReadOnlyDictionary<string, string?>? InheritedEnvironment { get; init; }
}

/// <summary>
/// One engine process for one Hub, restarted with backoff when it crashes. The Windows
/// counterpart of apps/desktop/src/main/engine.ts. Events are raised on thread-pool threads.
/// </summary>
public sealed class EngineSupervisor : IAsyncDisposable
{
    private readonly EngineOptions _o;
    private readonly IEngineProcessFactory _factory;
    private readonly Action<string> _log;
    private readonly Func<int, bool> _portFree;
    private readonly object _gate = new();
    private IEngineProcess? _child;
    private EngineEndpoint? _endpoint;
    private bool _stopping;
    private int _attempts;
    private DateTimeOffset _readyAt;
    private CancellationTokenSource? _restartCts;
    private int _port;
    private List<string> _lastLines = [];
    private TaskCompletionSource? _exitedTcs;

    public EngineSupervisor(EngineOptions options, IEngineProcessFactory? factory = null, Action<string>? log = null, Func<int, bool>? portFree = null)
    {
        _o = options;
        _factory = factory ?? new SystemEngineProcessFactory();
        _log = log ?? (_ => { });
        _portFree = portFree ?? IsPortFree;
    }

    /// <summary>A restart after a crash is ready (the first start completes StartAsync instead).</summary>
    public event Action<EngineEndpoint>? Restarted;
    /// <summary>The Hub token is no longer valid; the engine wiped its data and exited.</summary>
    public event Action? SignedOut;
    /// <summary>The engine died; a restart follows after the delay.</summary>
    public event Action<int, TimeSpan>? Crashed;
    /// <summary>One restart attempt failed; another follows unless GaveUp comes next.</summary>
    public event Action<EngineStartException>? RestartFailed;
    /// <summary>Given up until <see cref="RestartNow"/>.</summary>
    public event Action<EngineStartException>? GaveUp;
    /// <summary>The engine answers on a port: remember it for the next launch.</summary>
    public event Action<int>? PortChosen;

    public EngineEndpoint? Current { get { lock (_gate) return _endpoint; } }
    public bool IsRunning { get { lock (_gate) return _child is not null && _endpoint is not null; } }
    public int Restarts { get; private set; }
    public IReadOnlyList<string> LastArguments { get; private set; } = [];

    /// <summary>
    /// First start. Throws <see cref="EngineSignedOutException"/> for a revoked token, or
    /// <see cref="EngineStartException"/>. A remembered port that is busy is skipped this time only
    /// (two engines never share a data folder: the engine itself refuses with exit code 4).
    /// </summary>
    public async Task<EngineEndpoint> StartAsync()
    {
        lock (_gate) _stopping = false;
        var remembered = _o.RememberedPort;
        _port = remembered > 0 && _portFree(remembered) ? remembered : 0;
        try
        {
            return await SpawnOnceAsync().ConfigureAwait(false);
        }
        catch (EngineStartException e) when (_port != 0 && e.Kind == EngineFailureKind.Exited && EngineProtocol.IsAddressInUse(e.Lines) && !_stopping)
        {
            // The port was taken in the meantime: let the OS pick one, this time only.
            _port = 0;
            return await SpawnOnceAsync().ConfigureAwait(false);
        }
    }

    /// <summary>Retry now (after giving up).</summary>
    public void RestartNow()
    {
        lock (_gate)
        {
            if (_child is not null || _stopping) return;
            _restartCts?.Cancel();
            _attempts = 0;
        }
        ScheduleRestart(new EngineStartException(EngineFailureKind.Exited, "restart requested"), TimeSpan.Zero, crashCode: null);
    }

    /// <summary>
    /// Stops the engine: closes its stdin (it closes its database and exits), and kills it
    /// when it is still there after <paramref name="grace"/>.
    /// </summary>
    public async Task StopAsync(TimeSpan? grace = null)
    {
        IEngineProcess? proc;
        Task exited;
        lock (_gate)
        {
            _stopping = true;
            _restartCts?.Cancel();
            proc = _child;
            exited = _exitedTcs?.Task ?? Task.CompletedTask;
        }
        if (proc is null) return;
        proc.CloseStdin();
        var wait = grace ?? TimeSpan.FromSeconds(4);
        if (await Task.WhenAny(exited, Task.Delay(wait)).ConfigureAwait(false) != exited)
        {
            _log($"--- engine still running {wait.TotalSeconds:0.#} s after stdin closed, stopping it");
            proc.Kill();
            await Task.WhenAny(exited, Task.Delay(2000)).ConfigureAwait(false);
        }
    }

    public async ValueTask DisposeAsync() => await StopAsync().ConfigureAwait(false);

    private Task<EngineEndpoint> SpawnOnceAsync()
    {
        if (!File.Exists(_o.EnginePath))
            return Task.FromException<EngineEndpoint>(new EngineStartException(EngineFailureKind.Unavailable, "no engine binary in this build: " + _o.EnginePath));
        Directory.CreateDirectory(_o.DataDir);
        var args = EngineProtocol.Arguments(_o.HubOrigin, _o.DataDir, _port);
        LastArguments = args;
        var inherited = _o.InheritedEnvironment ?? CurrentEnvironment();
        var env = EngineProtocol.Environment(inherited, _o.HubToken, _o.EdgeHeaders, _o.AccountKey?.Invoke(), _o.CacheKeys?.Invoke());
        _log($"\n--- {DateTimeOffset.Now:O} starting engine for {_o.HubOrigin} ({string.Join(' ', args)})");

        var proc = _factory.Create(new EngineStartInfo(_o.EnginePath, args, env));
        var tcs = new TaskCompletionSource<EngineEndpoint>(TaskCreationOptions.RunContinuationsAsynchronously);
        var exitedTcs = new TaskCompletionSource(TaskCreationOptions.RunContinuationsAsynchronously);
        var tail = new List<string>();
        var ready = false;
        var signedOut = false;
        var tailGate = new object();
        void Remember(string line)
        {
            lock (tailGate)
            {
                tail.Add(EngineProtocol.Redact(line));
                if (tail.Count > 6) tail.RemoveAt(0);
                _lastLines = [.. tail];
            }
        }
        List<string> Tail() { lock (tailGate) return [.. tail]; }

        var timeoutCts = new CancellationTokenSource();
        proc.StdoutLine += line =>
        {
            _log(EngineProtocol.Redact(line));
            var ev = EngineProtocol.ParseLine(line);
            if (ev is null)
            {
                Remember(line);
                return;
            }
            if (ev is EngineEvent.SignedOut)
            {
                signedOut = true;
                return;
            }
            if (ready || ev is not EngineEvent.Ready r) return;
            ready = true;
            var ep = new EngineEndpoint(r.Url, r.Token);
            lock (_gate)
            {
                _endpoint = ep;
                _readyAt = DateTimeOffset.UtcNow;
            }
            _port = r.Url.Port;
            PortChosen?.Invoke(_port);
            tcs.TrySetResult(ep);
        };
        proc.StderrLine += line =>
        {
            _log(line);
            Remember(line);
        };
        proc.Exited += code =>
        {
            _log($"--- engine exited code={code}");
            exitedTcs.TrySetResult();
            bool stopping;
            lock (_gate)
            {
                if (_child == proc)
                {
                    _child = null;
                    _endpoint = null;
                }
                stopping = _stopping;
            }
            var isSignedOut = signedOut || code == EngineProtocol.ExitSignedOut;
            var lines = Tail();
            var leftover = code == EngineProtocol.ExitDataDirInUse;
            if (leftover && !lines.Any(l => l.Contains("another mail engine is running", StringComparison.OrdinalIgnoreCase)))
                lines.Add("another mail engine is running on this data folder");
            if (!ready)
            {
                tcs.TrySetException(isSignedOut
                    ? new EngineSignedOutException()
                    : new EngineStartException(EngineFailureKind.Exited, $"stopped while starting (exit {code})", lines));
                return;
            }
            if (stopping) return;
            if (isSignedOut)
            {
                lock (_gate) _stopping = true;
                SignedOut?.Invoke();
                return;
            }
            if (leftover)
            {
                // Another engine holds this data folder: restarting would only fail the same way.
                GaveUp?.Invoke(new EngineStartException(EngineFailureKind.Exited, $"another mail engine is running (exit {code})", lines));
                return;
            }
            lock (_gate)
            {
                if (DateTimeOffset.UtcNow - _readyAt >= _o.StableAfter) _attempts = 0;
            }
            ScheduleRestart(new EngineStartException(EngineFailureKind.Exited, $"exited ({code})", lines), null, code);
        };

        lock (_gate)
        {
            _child = proc;
            _endpoint = null;
            _exitedTcs = exitedTcs;
        }
        try
        {
            proc.Start();
        }
        catch (Exception e) when (e is System.ComponentModel.Win32Exception or InvalidOperationException or IOException)
        {
            lock (_gate)
            {
                if (_child == proc) _child = null;
            }
            exitedTcs.TrySetResult();
            _log("--- spawn error: " + e.Message);
            return Task.FromException<EngineEndpoint>(new EngineStartException(EngineFailureKind.Spawn, "could not start the engine: " + e.Message, [e.Message]));
        }

        _ = Task.Delay(_o.ReadyTimeout, timeoutCts.Token).ContinueWith(t =>
        {
            if (t.IsCanceled || tcs.Task.IsCompleted) return;
            _log($"--- engine not ready after {_o.ReadyTimeout.TotalSeconds:0} s, stopping it");
            proc.Kill();
            tcs.TrySetException(new EngineStartException(EngineFailureKind.Timeout, $"not ready after {_o.ReadyTimeout.TotalSeconds:0} s", Tail()));
        }, TaskScheduler.Default);

        return WaitReady();

        async Task<EngineEndpoint> WaitReady()
        {
            try
            {
                return await tcs.Task.ConfigureAwait(false);
            }
            finally
            {
                // The timer must not fire for a later restart of this supervisor.
                timeoutCts.Cancel();
                timeoutCts.Dispose();
            }
        }
    }

    private void ScheduleRestart(EngineStartException err, TimeSpan? delayOverride, int? crashCode)
    {
        TimeSpan delay;
        CancellationTokenSource cts;
        lock (_gate)
        {
            if (_stopping) return;
            if (_attempts >= _o.MaxAttempts)
            {
                var lines = err.Lines.Count > 0 ? err.Lines : _lastLines;
                var gaveUp = new EngineStartException(EngineFailureKind.GaveUp, $"gave up after {_attempts} attempts: {err.Message}", lines);
                ThreadPool.QueueUserWorkItem(_ => GaveUp?.Invoke(gaveUp));
                return;
            }
            delay = delayOverride ?? EngineProtocol.RestartDelay(_attempts, _o.BackoffBase, _o.BackoffMax);
            _attempts++;
            _restartCts?.Dispose();
            _restartCts = cts = new CancellationTokenSource();
        }
        if (crashCode is { } c) Crashed?.Invoke(c, delay);
        _ = Task.Run(async () =>
        {
            try
            {
                await Task.Delay(delay, cts.Token).ConfigureAwait(false);
            }
            catch (OperationCanceledException)
            {
                return;
            }
            lock (_gate)
            {
                if (_stopping) return;
            }
            try
            {
                var ep = await SpawnOnceAsync().ConfigureAwait(false);
                Restarts++;
                bool stopping;
                lock (_gate) stopping = _stopping;
                if (!stopping) Restarted?.Invoke(ep);
            }
            catch (EngineSignedOutException)
            {
                lock (_gate) _stopping = true;
                SignedOut?.Invoke();
            }
            catch (EngineStartException e)
            {
                lock (_gate)
                {
                    if (_stopping) return;
                }
                if (EngineProtocol.IsAddressInUse(e.Lines)) _port = 0;
                RestartFailed?.Invoke(e);
                ScheduleRestart(e, null, null);
            }
        });
    }

    private static IReadOnlyDictionary<string, string?> CurrentEnvironment()
    {
        var d = new Dictionary<string, string?>(StringComparer.OrdinalIgnoreCase);
        foreach (System.Collections.DictionaryEntry e in System.Environment.GetEnvironmentVariables())
            d[(string)e.Key] = e.Value as string;
        return d;
    }

    /// <summary>True when nothing listens on 127.0.0.1:<paramref name="port"/> (exclusive bind succeeds).</summary>
    public static bool IsPortFree(int port)
    {
        try
        {
            using var s = new Socket(AddressFamily.InterNetwork, SocketType.Stream, ProtocolType.Tcp) { ExclusiveAddressUse = true };
            s.Bind(new IPEndPoint(IPAddress.Loopback, port));
            return true;
        }
        catch (SocketException)
        {
            return false;
        }
    }
}
