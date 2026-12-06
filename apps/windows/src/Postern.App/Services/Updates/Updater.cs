using System.Runtime.InteropServices;
using System.Text.Json;
using System.Text.Json.Serialization;
using Microsoft.UI.Dispatching;
using Postern.App.Services.Desktop;
using Postern.Core.Updates;

namespace Postern.App.Services.Updates;

public enum UpdateState
{
    /// <summary>This build doesn't update itself (<see cref="Updater.OffReason"/> says why).</summary>
    Off,
    /// <summary>Not checked yet.</summary>
    Idle,
    Checking,
    UpToDate,
    /// <summary>A newer version exists, but this copy wasn't installed by the installer, so it can't install it.</summary>
    Available,
    Downloading,
    /// <summary>Downloaded and checked: installs when Postern quits, or now with "Restart to update".</summary>
    Ready,
    Failed,
}

/// <summary>
/// The self-updater (docs/dev/UPDATES.md): checks the feed at start and every 30 minutes (when
/// "Check for updates automatically" is on) or when asked, downloads the installer for this
/// architecture in the background, after checking its Ed25519 signature, and checks size and sha512.
/// The ready installer runs silently when Postern quits, or right away with "Restart to update",
/// which starts the new version afterwards.
///
/// Downloads live in %LOCALAPPDATA%\Postern\updates\&lt;version&gt;\, with staged.json describing the
/// ready one; a start on that version (or newer) clears the folder.
/// Lives on the UI thread: call it there; <see cref="Changed"/> is raised there.
/// </summary>
public sealed partial class Updater
{
    public static Updater Current { get; } = new();

    public static readonly TimeSpan Interval = TimeSpan.FromMinutes(30);
    private static readonly TimeSpan FirstCheck = TimeSpan.FromSeconds(8);

    private DispatcherQueue? _ui;
    private Timer? _timer;
    private UpdateClient? _client;
    private bool _busy;
    private bool _relaunch;
    private bool _installerStarted;
    private Staged? _staged;

    public UpdateState State { get; private set; } = UpdateState.Idle;
    /// <summary>Download progress, 0..1, while <see cref="State"/> is Downloading.</summary>
    public double Progress { get; private set; }
    /// <summary>The version being downloaded, ready or available.</summary>
    public SemVersion? NewVersion { get; private set; }
    /// <summary>What went wrong last, in words for people (also shown next to a ready update).</summary>
    public string? Problem { get; private set; }
    public DateTimeOffset? LastChecked { get; private set; }
    public string? OffReason { get; private set; }
    /// <summary>Whether this copy can install updates (it runs from where the installer put it).</summary>
    public bool CanInstall { get; private set; }
    /// <summary>A check runs right now (also while an update is ready).</summary>
    public bool IsChecking => _busy;

    public static string CurrentVersion => Installation.VersionText;

    public event Action? Changed;
    /// <summary>"Restart to update": the app should quit now (the installer starts as it exits).</summary>
    public event Action? RestartRequested;

    private static string Folder => Path.Combine(AppPaths.Root, "updates");
    private static string StagedFile => Path.Combine(Folder, "staged.json");
    private static string Target => UpdateFeed.WindowsTarget(RuntimeInformation.ProcessArchitecture);

    /// <summary>The feed's download link for this computer's installer (the website's buttons use the same).</summary>
    public string DownloadUrl => new Uri(_client?.FeedBase ?? new Uri(UpdateFeed.DefaultBase + "/"), $"download/{Target}").ToString();

    public void Start(DispatcherQueue ui)
    {
        if (_ui is not null) return;
        _ui = ui;
        var env = Environment.GetEnvironmentVariable(UpdateFeed.EnvironmentVariable);
#if DEBUG
        if (string.IsNullOrWhiteSpace(env))
        {
            Off("Development builds don't update themselves.");
            return;
        }
#endif
        if (UpdateFeed.Base(env) is not { } feed)
        {
            Off($"{UpdateFeed.EnvironmentVariable} isn't a web address, so Postern can't check for updates.");
            return;
        }
        var installed = Installation.InstalledFolder();
#if DEBUG
        // Debug runs with a test feed download like an installed copy, but never run the installer.
        CanInstall = true;
#else
        CanInstall = installed is not null;
#endif
        var http = new HttpClient(new SocketsHttpHandler { AutomaticDecompression = System.Net.DecompressionMethods.All, PooledConnectionLifetime = TimeSpan.FromMinutes(5) })
        {
            Timeout = TimeSpan.FromMinutes(30),
        };
        http.DefaultRequestHeaders.UserAgent.ParseAdd($"Postern-Windows/{CurrentVersion}");
        _client = new UpdateClient(http, feed);
        Log.Info($"update: version {CurrentVersion}, {Target}, feed {feed}, channel {DesktopSettings.UpdateChannel}, automatic {DesktopSettings.AutoUpdate}, installed {(installed ?? "no")}");
        LoadStaged();
        _timer = new Timer(_ => _ui?.TryEnqueue(() =>
        {
            if (DesktopSettings.AutoUpdate) _ = CheckAsync();
        }), null, FirstCheck, Interval);
    }

    private void Off(string reason)
    {
        OffReason = reason;
        State = UpdateState.Off;
        Log.Info($"update: off ({reason})");
    }

    private void Set(UpdateState s, string? problem = null)
    {
        State = s;
        Problem = problem;
        Changed?.Invoke();
    }

    /// <summary>Settings › Updates changed the channel or the automatic check: look again now.</summary>
    public void SettingsChanged()
    {
        if (State == UpdateState.Off) return;
        Changed?.Invoke();
        if (DesktopSettings.AutoUpdate) _ = CheckAsync();
    }

    /// <summary>Checks the feed now and downloads a newer version. Does nothing while a check runs.</summary>
    public async Task CheckAsync()
    {
        if (_client is null || _busy || State == UpdateState.Off) return;
        _busy = true;
        var channel = DesktopSettings.UpdateChannel;
        try
        {
            // A beta that is waiting is dropped when the person goes back to stable.
            if (_staged is not null && channel == UpdateFeed.Stable && _staged.Version.IsPrerelease)
            {
                Log.Info($"update: channel is stable, dropping the waiting beta {_staged.Version}");
                DropStaged();
            }
            if (State != UpdateState.Ready) Set(UpdateState.Checking);
            else Changed?.Invoke();
            var offer = await _client.CheckAsync(Installation.Version, channel, Target, _staged?.Version);
            LastChecked = DateTimeOffset.Now;
            if (offer is null)
            {
                Log.Info($"update: checked {channel}: nothing newer than {(_staged?.Version ?? Installation.Version)}");
                if (_staged is not null) Set(UpdateState.Ready);
                else Set(UpdateState.UpToDate);
                return;
            }
            Log.Info($"update: {channel} offers {offer.Version} ({offer.File.Name}, {offer.File.Size} bytes, signature ok)");
            NewVersion = offer.Version;
            if (!CanInstall)
            {
                Set(UpdateState.Available);
                return;
            }
            var ready = _staged;
            Progress = 0;
            if (ready is null) Set(UpdateState.Downloading);
            var folder = Path.Combine(Folder, offer.Version.ToString());
            var progress = new Progress<double>(p =>
            {
                Progress = p;
                if (State == UpdateState.Downloading) Changed?.Invoke();
            });
            var path = await _client.DownloadAsync(offer, folder, progress);
            var staged = new Staged(offer.Version.ToString(), offer.Channel, offer.File.File, offer.File.Size, offer.File.Sha512, offer.File.Sig, path);
            var previous = _staged;
            WriteStaged(staged);
            _staged = staged;
            if (previous is not null && previous.Path != path) DeleteFolderOf(previous.Path);
            DeleteOtherFolders(folder);
            NewVersion = offer.Version;
            Log.Info($"update: {offer.Version} downloaded and checked (size, sha512): {path}");
            Set(UpdateState.Ready);
        }
        catch (UpdateException e)
        {
            LastChecked = DateTimeOffset.Now;
            Log.Info($"update: {e.Message} ({e.Detail})");
            if (_staged is not null)
            {
                NewVersion = _staged.Version;
                Set(UpdateState.Ready, e.Message);
            }
            else Set(UpdateState.Failed, e.Message);
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException or HttpRequestException or TaskCanceledException)
        {
            LastChecked = DateTimeOffset.Now;
            Log.Info("update: " + e);
            if (_staged is not null) Set(UpdateState.Ready, "The update check didn't finish. Postern will try again later.");
            else Set(UpdateState.Failed, "The update check didn't finish. Postern will try again later.");
        }
        finally
        {
            _busy = false;
            Changed?.Invoke();
        }
    }

    /// <summary>"Restart to update": quit now; the installer replaces Postern and starts it again.</summary>
    public void RestartToUpdate()
    {
        if (State != UpdateState.Ready) return;
        Log.Info($"update: restart to update to {NewVersion}");
        _relaunch = true;
        // After the click that asked for it has returned (quitting inside it would close the window under the button).
        if (_ui is null || !_ui.TryEnqueue(DispatcherQueuePriority.Low, () => RestartRequested?.Invoke())) RestartRequested?.Invoke();
    }

    /// <summary>
    /// Postern is quitting: start the ready installer (silently; with "Restart to update" it starts the
    /// new Postern afterwards). Synchronous, because the process ends right after.
    /// </summary>
    public void OnExit()
    {
        if (_installerStarted || State != UpdateState.Ready || _staged is not { } s) return;
        _installerStarted = true;
        try
        {
            var f = s.ToFile();
            UpdateRules.Verify(f);
            // On the thread pool: blocking the UI thread on an await that resumes on it would deadlock.
            if (!Task.Run(() => UpdateRules.MatchesAsync(s.Path, f)).GetAwaiter().GetResult())
            {
                Log.Info($"update: {s.Path} changed since it was downloaded; not installing it");
                DropStaged();
                return;
            }
        }
        catch (Exception e) when (e is UpdateException or IOException or UnauthorizedAccessException)
        {
            Log.Info("update: not installing: " + e.Message);
            return;
        }
#if DEBUG
        Log.Info($"update: development build; not running the installer for {s.Version} (relaunch={_relaunch})");
#else
        DesktopSettings.UpdateInstallAttempt = s.Version.ToString();
        Installation.StartInstaller(s.Path, _relaunch);
#endif
    }

    // ───────────────────────────── the waiting update ──

    private sealed record Staged(
        [property: JsonPropertyName("version")] string VersionText,
        [property: JsonPropertyName("channel")] string Channel,
        [property: JsonPropertyName("file")] string File,
        [property: JsonPropertyName("size")] long Size,
        [property: JsonPropertyName("sha512")] string Sha512,
        [property: JsonPropertyName("sig")] string Sig,
        [property: JsonPropertyName("path")] string Path)
    {
        [JsonIgnore]
        public SemVersion Version => SemVersion.Parse(VersionText);

        public UpdateFile ToFile() => new(File, Size, Sha512, Sig);
    }

    [JsonSerializable(typeof(Staged))]
    private sealed partial class StagedJson : JsonSerializerContext;

    /// <summary>At start: an update that is waiting stays ready; one that is installed (or older) is cleared away.</summary>
    private void LoadStaged()
    {
        Staged? s = null;
        try
        {
            if (File.Exists(StagedFile)) s = JsonSerializer.Deserialize(File.ReadAllText(StagedFile), StagedJson.Default.Staged);
        }
        catch (Exception e) when (e is IOException or JsonException or UnauthorizedAccessException)
        {
            Log.Info("update: staged.json: " + e.Message);
        }
        var attempt = DesktopSettings.UpdateInstallAttempt;
        if (s is null)
        {
            // Nothing waiting; a part of an interrupted download stays for the next check to continue.
            if (attempt is not null) DesktopSettings.UpdateInstallAttempt = null;
            return;
        }
        if (!SemVersion.TryParse(s.VersionText, out var v) || v <= Installation.Version)
        {
            Log.Info($"update: now on {Installation.VersionText} (the waiting update was {s.VersionText}); clearing the downloads");
            if (attempt is not null) DesktopSettings.UpdateInstallAttempt = null;
            ClearFolder();
            return;
        }
        try
        {
            var f = s.ToFile();
            UpdateRules.Verify(f);
            var info = new FileInfo(s.Path);
            if (!info.Exists || info.Length != s.Size || !IsInside(s.Path, Folder)) throw new UpdateException("gone", s.Path);
        }
        catch (UpdateException e)
        {
            Log.Info($"update: the waiting update {s.VersionText} isn't usable ({e.Detail ?? e.Message}); clearing it");
            ClearFolder();
            return;
        }
        _staged = s;
        NewVersion = v;
        State = UpdateState.Ready;
        if (attempt == s.VersionText)
        {
            Problem = $"The update to {s.VersionText} didn't install. Restart Postern to try again.";
            Log.Info($"update: the last installer for {s.VersionText} didn't finish (still on {Installation.VersionText})");
        }
        else Log.Info($"update: {s.VersionText} is downloaded and waiting");
    }

    private static bool IsInside(string path, string folder) =>
        Path.GetFullPath(path).StartsWith(Path.GetFullPath(folder) + Path.DirectorySeparatorChar, StringComparison.OrdinalIgnoreCase);

    private static void WriteStaged(Staged s)
    {
        Directory.CreateDirectory(Folder);
        var tmp = StagedFile + ".tmp";
        File.WriteAllText(tmp, JsonSerializer.Serialize(s, StagedJson.Default.Staged));
        File.Move(tmp, StagedFile, true);
    }

    private void DropStaged()
    {
        if (_staged is { } s) DeleteFolderOf(s.Path);
        _staged = null;
        NewVersion = null;
        try
        {
            File.Delete(StagedFile);
        }
        catch (IOException)
        {
        }
    }

    private static void DeleteFolderOf(string path)
    {
        try
        {
            var dir = Path.GetDirectoryName(path);
            if (dir is not null && IsInside(dir + Path.DirectorySeparatorChar + "x", Folder) && Directory.Exists(dir)) Directory.Delete(dir, true);
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            Log.Info("update: " + e.Message);
        }
    }

    /// <summary>Removes downloads of other versions (parts of older offers), keeping <paramref name="keep"/>.</summary>
    private static void DeleteOtherFolders(string keep)
    {
        try
        {
            foreach (var d in Directory.GetDirectories(Folder))
                if (!string.Equals(Path.GetFullPath(d), Path.GetFullPath(keep), StringComparison.OrdinalIgnoreCase)) Directory.Delete(d, true);
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            Log.Info("update: " + e.Message);
        }
    }

    private static void ClearFolder()
    {
        try
        {
            if (Directory.Exists(Folder)) Directory.Delete(Folder, true);
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            Log.Info("update: " + e.Message);
        }
    }
}
