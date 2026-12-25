using System.Net;
using Microsoft.UI.Dispatching;
using Postern.Core.Api;
using Postern.Core.Auth;
using Postern.Core.Engine;
using Postern.Core.Live;
using Postern.Core.Models;
using Postern.Core.State;
using Postern.Core.Localization;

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
    private static readonly HttpClient EngineHttp = new(DevScamFake.Wrap(DevSearchFake.Wrap(new SocketsHttpHandler
    {
        // The engine is on loopback: never through a proxy.
        UseProxy = false,
        AllowAutoRedirect = false,
        PooledConnectionLifetime = TimeSpan.FromMinutes(5),
    })))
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
    private DateTime _restartNotice;
    /// <summary>The Hub announced a restart and is away right now: an update, not an outage.</summary>
    public bool IsUpdatingHub => !HubOnline && DateTime.UtcNow - _restartNotice < TimeSpan.FromSeconds(30);

    public event Action? StatusChanged;
    public event Action? NavigationChanged;
    public event Action<ChangeSummary>? MailChanged;
    public event Action? ConnectionChanged;
    /// <summary>A notification from the Hub (new mail, reminders, failed sends), relayed by the engine. The Hub already applied notify mode, quiet hours and VIPs.</summary>
    public event Action<MailNotification>? Notified;
    /// <summary>Someone used a code from "Connect a device" and waits for this device to approve.</summary>
    public event Action<Postern.Core.Models.WsPairingRequest>? PairingRequested;
    /// <summary>The Inbox unread count changed (taskbar badge, tray, window title).</summary>
    public event Action<int>? InboxUnreadChanged;
    /// <summary>
    /// Zero-access: true when the Hub keeps the data locked and this computer can't unlock it
    /// (no account key, or one that no longer fits): ask for the password. Raised again while it
    /// stays locked; false once, when unlocked.
    /// </summary>
    public event Action<bool>? AccountLockChanged;
    /// <summary>A mailbox's out-of-office was changed in Settings: the mail list's banner looks again.</summary>
    public event Action? OutOfOfficeChanged;
    public void RaiseOutOfOfficeChanged() => OutOfOfficeChanged?.Invoke();
    /// <summary>Rules were saved or deleted in Settings: the Quick Steps look again.</summary>
    public event Action? RulesChanged;
    public void RaiseRulesChanged() => RulesChanged?.Invoke();
    public bool AccountLocked { get; private set; }
    private bool _keyOffered;
    private bool _deviceKeyRegistered;
    public int InboxUnread { get; private set; }

    /// <summary>The profile was saved in Settings: the mail window shows the new name.</summary>
    public void UpdateUser(Func<User, User> change)
    {
        if (State.User is not { } u) return;
        State.SetUser(change(u));
        NavigationChanged?.Invoke();
    }

    /// <summary>A folder was created, renamed, moved, deleted or changed here: the sidebar shows it at once (the change feed confirms it).</summary>
    public void ChangeFolders(Action<MailState> change)
    {
        change(State);
        NavigationChanged?.Invoke();
    }

    /// <summary>The Hub was renamed in Settings → Admin.</summary>
    public void UpdateHubName(string name)
    {
        if (State.Hub is not { } h || name.Length == 0) return;
        State.SetHub(h with { Name = name });
        if (_account.HubName != name)
        {
            _account = _account with { HubName = name };
            try { AccountStore.Save(_account); } catch (IOException) { }
        }
        NavigationChanged?.Invoke();
    }

    /// <summary>Set by the mail window whenever it loaded the counts.</summary>
    public void SetInboxUnread(int n)
    {
        if (n == InboxUnread) return;
        InboxUnread = n;
        InboxUnreadChanged?.Invoke(n);
    }

    /// <summary>AccountSettings and DeviceSettings as the Hub sent them (GET /api/v1/settings); empty until loaded.</summary>
    public System.Text.Json.Nodes.JsonObject AccountSettings { get; private set; } = new();
    public System.Text.Json.Nodes.JsonObject DeviceSettings { get; private set; } = new();

    /// <summary>Raised on the UI thread when the settings were loaded or changed (also from the settings window).</summary>
    public event Action? SettingsChanged;

    public string Setting(string key, string fallback) =>
        AccountSettings[key] is System.Text.Json.Nodes.JsonValue v && v.TryGetValue<string>(out var s) && s.Length > 0 ? s : fallback;

    public bool SettingBool(string key, bool fallback) =>
        AccountSettings[key] is System.Text.Json.Nodes.JsonValue v && v.TryGetValue<bool>(out var b) ? b : fallback;

    public bool DeviceBool(string key, bool fallback) =>
        DeviceSettings[key] is System.Text.Json.Nodes.JsonValue v && v.TryGetValue<bool>(out var b) ? b : fallback;

    public void SetSettings(System.Text.Json.Nodes.JsonObject account, System.Text.Json.Nodes.JsonObject device)
    {
        AccountSettings = account.DeepClone().AsObject();
        DeviceSettings = device.DeepClone().AsObject();
        NoteAccountLanguage();
        SettingsChanged?.Invoke();
    }

    /// <summary>Remembers the account's language for the next start (the language applies at start).</summary>
    private void NoteAccountLanguage()
    {
        if (AccountSettings.ContainsKey("language")) Desktop.DesktopSettings.AccountLanguage = Setting("language", "system");
    }

    private async Task LoadSettingsAsync()
    {
        try
        {
            var s = await Api!.GetJsonAsync("/api/v1/settings");
            if (s?["account"] is System.Text.Json.Nodes.JsonObject a) AccountSettings = a.DeepClone().AsObject();
            if (s?["device"] is System.Text.Json.Nodes.JsonObject d) DeviceSettings = d.DeepClone().AsObject();
            // Appearance: the theme follows the account setting unless a Debug --theme forced one.
            if (!ThemeForced) AppTheme.Set(AppTheme.Parse(Setting("theme", "system")));
            NoteAccountLanguage();
            SettingsChanged?.Invoke();
            await ReportTimeZoneAsync();
        }
        catch (PosternApiException e)
        {
            Log.Info("settings: " + e.Message);
        }
    }

    /// <summary>Quiet hours and rule times are in the user's time zone: tells the Hub where this computer is
    /// when the account says otherwise. A failure is retried at the next start.</summary>
    private async Task ReportTimeZoneAsync()
    {
        var zone = Postern.Core.Settings.UserTimeZone.ToReport(Setting("timeZone", ""), TimeZoneInfo.Local);
        if (zone is null) return;
        try
        {
            var body = new System.Text.Json.Nodes.JsonObject { ["account"] = new System.Text.Json.Nodes.JsonObject { ["timeZone"] = zone } };
            var s = await Api!.SendJsonAsync(HttpMethod.Patch, "/api/v1/settings", body);
            if (s?["account"] is System.Text.Json.Nodes.JsonObject a) AccountSettings = a.DeepClone().AsObject();
        }
        catch (PosternApiException e)
        {
            Log.Info("settings: time zone: " + e.Message);
        }
    }

    /// <summary>Set by --theme (Debug) so the account's theme does not override it.</summary>
    public static bool ThemeForced { get; set; }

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
            // Zero-access: read at every (re)start, so a key that arrived later is passed on too.
            AccountKey = KeyStore.AccountKey,
            // This computer's copy of the mail index, encrypted when the user asked for it (read at every start).
            CacheKeys = () => KeyStore.CacheKeys(Desktop.DesktopSettings.EncryptCache),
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

    /// <summary>
    /// Stops the engine and starts it again (Settings › Security › "Encrypt mail on this computer":
    /// it rewrites its copy of the mail index under the new key as it starts).
    /// </summary>
    public async Task RestartEngineAsync()
    {
        if (_engine is null || _disposed) return;
        Log.Info("engine: restarting on request");
        SetStatus(SessionStatus.Restarting);
        await _engine.StopAsync();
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
#if DEBUG
        if (DevOptions.EngineFile is { } engineFile)
        {
            // UI tests only (Debug, test data folder): they check what the app's engine holds.
            var o = new System.Text.Json.Nodes.JsonObject { ["url"] = ep.Url.ToString(), ["token"] = ep.Token };
            File.WriteAllText(engineFile, o.ToJsonString());
        }
#endif
        Api = new PosternApiClient(EngineHttp, ep.Url, ep.Token);
        Api.LockedAnswer += () => OnUi(() => OnLockedAnswer());
        try
        {
            var sw = System.Diagnostics.Stopwatch.StartNew();
            State.ApplyBootstrap(await Api.GetBootstrapAsync());
            Log.Info($"bootstrap in {sw.ElapsedMilliseconds} ms");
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
        _ = LoadSettingsAsync();
        _ = RegisterDeviceKeyAsync();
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
        _live.HubUpdating += on => OnUi(() =>
        {
            _restartNotice = on ? DateTime.UtcNow : default;
            ConnectionChanged?.Invoke();
            // Still away after the patience: the bar says so like any outage.
            if (on) _ = Task.Delay(TimeSpan.FromSeconds(31)).ContinueWith(_ => OnUi(() => ConnectionChanged?.Invoke()));
        });
        _live.EngineStatus += s => OnUi(() =>
        {
            if (s.HubOnline && !HubOnline) _restartNotice = default;
            HubOnline = s.HubOnline;
            ConnectionChanged?.Invoke();
        });
        _live.Notification += n => OnUi(() =>
        {
            Log.Info($"notification: {n.Kind} {n.Id}");
            Notified?.Invoke(n);
        });
        _live.PairingRequest += p => OnUi(() =>
        {
            Log.Info($"pairing request: {p.ClaimId} ({p.Client})");
            PairingRequested?.Invoke(p);
        });
        _live.PairingOpen += open => OnUi(() => Postern.App.Views.Settings.PairingApprovalDialog.Keep(open));
        _live.AccountLocked += locked => OnUi(async () => await OnAccountLockAsync(locked));
        _live.Unauthorized += _ => OnUi(SignedOutByHub);
        _live.Start();

        Problem = null;
        SetStatus(SessionStatus.Ready);
        NavigationChanged?.Invoke();
        MailChanged?.Invoke(new ChangeSummary { Threads = true, Counts = true, Navigation = true });
    }

    // ───────────────────────────────────────── zero-access ──

    /// <summary>
    /// Registers this computer's public key with the Hub (PUT /devices/current/key, through the
    /// engine) once per app session: after every sign-in and at every start (idempotent; an older Hub without the route answers 404).
    /// </summary>
    private async Task RegisterDeviceKeyAsync()
    {
        var api = Api;
        if (api is null || _deviceKeyRegistered) return;
        try
        {
            await api.RegisterDeviceKeyAsync(KeyStore.Device().PublicKeyBase64);
            _deviceKeyRegistered = true;
            Log.Info("device key registered");
        }
        catch (PosternApiException e)
        {
            // An older Hub (404) or offline: the next session start tries again.
            Log.Info("device key: " + e.Message);
        }
    }

    /// <summary>
    /// The engine says the Hub is locked (account.locked, or a hello with locked) or unlocked. When
    /// this computer holds K the engine should have it: give it once more (a PUT that failed, a key
    /// stored after the engine started) before asking for the password.
    /// </summary>
    private async Task OnAccountLockAsync(bool locked)
    {
        if (!locked)
        {
            _keyOffered = false;
            SetAccountLocked(false);
            return;
        }
        if (!_keyOffered && KeyStore.AccountKey() is { } k && Api is { } api)
        {
            _keyOffered = true;
            try
            {
                await api.SetEngineAccountKeyAsync(k);
                Log.Info("locked: gave the engine the account key");
                return; // account.unlocked follows, or account.locked again when the key no longer fits
            }
            catch (PosternApiException e)
            {
                Log.Info("locked: could not give the engine the account key: " + e.Message);
            }
            finally
            {
                System.Security.Cryptography.CryptographicOperations.ZeroMemory(k);
            }
        }
        SetAccountLocked(true);
    }

    /// <summary>
    /// A 423 "locked" answer. The engine saw it too and is unlocking (it says account.locked when it
    /// can't), so with K here only make sure the engine has it; without K ask now.
    /// </summary>
    private void OnLockedAnswer()
    {
        if (KeyStore.AccountKey() is { } k)
        {
            System.Security.Cryptography.CryptographicOperations.ZeroMemory(k);
            if (!_keyOffered) _ = OnAccountLockAsync(true);
            return;
        }
        SetAccountLocked(true);
    }

    /// <summary>
    /// The password from the unlock prompt: the engine derives the keys here, unlocks the Hub and
    /// returns K, which is kept for next time. Throws <see cref="PosternApiException"/> (403: wrong password).
    /// </summary>
    public async Task UnlockWithPasswordAsync(string password)
    {
        var api = Api ?? throw new PosternApiException(null, "network", Loc.Get("Session_NotConnected"));
        var k = await api.UnlockWithPasswordAsync(password);
        KeyStore.SetAccountKey(k);
        System.Security.Cryptography.CryptographicOperations.ZeroMemory(k);
        _keyOffered = false;
        SetAccountLocked(false);
        MailChanged?.Invoke(new ChangeSummary { Threads = true, Counts = true, Navigation = true });
    }

    /// <summary>A pairing approval: K sealed to the new device's public key, or null when this computer holds no K or the key is unusable.</summary>
    public static string? SealAccountKeyFor(string? publicKeyBase64)
    {
        if (string.IsNullOrEmpty(publicKeyBase64)) return null;
        byte[] pub;
        try
        {
            pub = Convert.FromBase64String(publicKeyBase64);
        }
        catch (FormatException)
        {
            return null;
        }
        if (!DeviceKey.IsValidPublicKey(pub) || KeyStore.AccountKey() is not { } k) return null;
        try
        {
            return Convert.ToBase64String(DeviceKey.SealTo(pub, k, DeviceKey.PurposePairing));
        }
        finally
        {
            System.Security.Cryptography.CryptographicOperations.ZeroMemory(k);
        }
    }

    /// <summary>Raises <see cref="AccountLockChanged"/> on every "still locked" too (the window decides whether to ask again), and once on unlock.</summary>
    private void SetAccountLocked(bool locked)
    {
        if (AccountLocked == locked && !locked) return;
        if (AccountLocked != locked) Log.Info(locked ? "zero-access: the Hub is locked and this computer can't unlock it" : "zero-access: unlocked");
        AccountLocked = locked;
        AccountLockChanged?.Invoke(locked);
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
                    Splits = total.Splits || s.Splits,
                    Settings = total.Settings || s.Settings,
                };
                if (!page.HasMore) break;
            }
            if (total.SignedOut)
            {
                SignedOutByHub();
                return;
            }
            if (total.Navigation) NavigationChanged?.Invoke();
            // Settings changed on another device (or by the Hub): applied here too (web store "settings").
            if (total.Settings) _ = LoadSettingsAsync();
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
        KeyStore.DeleteAll();
        DeleteEngineData();
        // Signed out on purpose: no unsaved message text stays behind (web resetCompose keepLocal false).
        new Postern.Core.Compose.LocalDrafts(new Postern.Core.Compose.FolderDraftCopyStore(AppPaths.ComposeDrafts)).Clear();
        SetStatus(SessionStatus.SignedOut);
    }

    private void SignedOutByHub()
    {
        if (Status == SessionStatus.SignedOut) return;
        Log.Info("signed out by the Hub");
        AccountStore.Delete();
        KeyStore.DeleteAll();
        Problem = (Loc.Get("Session_SignedOutTitle"), Loc.Get("Session_SignedOutDetail"));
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
            EngineFailureKind.Unavailable => (Loc.Get("Session_IncompleteTitle"), Loc.Get("Session_IncompleteDetail")),
            EngineFailureKind.Timeout => (Loc.Get("Session_TimeoutTitle"), Loc.Get("Session_TimeoutDetail")),
            _ when e.Lines.Any(l => l.Contains("another mail engine is running", StringComparison.OrdinalIgnoreCase)) =>
                (Loc.Get("Session_AlreadyRunningTitle"), Loc.Get("Session_AlreadyRunningDetail")),
            _ => (Loc.Get("Status_FailedTitle"), Loc.Get("Session_StoppedDetail")),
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
