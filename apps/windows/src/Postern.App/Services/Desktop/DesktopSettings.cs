using System.Text.Json;
using System.Text.Json.Nodes;

namespace Postern.App.Services.Desktop;

/// <summary>
/// Windows-only choices for this computer that the web app has no equivalent for, kept in the
/// app's own file (desktop.json next to account.json): keep running in the notification area
/// when the window is closed, open at sign-in, updates, and the recent searches.
/// </summary>
public static class DesktopSettings
{
    private static readonly object Gate = new();
    private static JsonObject? _data;

    private static string FilePath => Path.Combine(AppPaths.Root, "desktop.json");

    public static event Action? Changed;

    private static JsonObject Data
    {
        get
        {
            lock (Gate)
            {
                if (_data is not null) return _data;
                try
                {
                    _data = File.Exists(FilePath) ? JsonNode.Parse(File.ReadAllText(FilePath)) as JsonObject : null;
                }
                catch (Exception e) when (e is IOException or JsonException or UnauthorizedAccessException)
                {
                    Log.Info("desktop settings: " + e.Message);
                }
                return _data ??= new JsonObject();
            }
        }
    }

    private static void Save()
    {
        lock (Gate)
        {
            try
            {
                Directory.CreateDirectory(AppPaths.Root);
                var tmp = FilePath + ".tmp";
                File.WriteAllText(tmp, Data.ToJsonString(new JsonSerializerOptions { WriteIndented = true }));
                File.Move(tmp, FilePath, true);
            }
            catch (Exception e) when (e is IOException or UnauthorizedAccessException)
            {
                Log.Info("desktop settings: not saved: " + e.Message);
            }
        }
        Changed?.Invoke();
    }

    private static bool Bool(string key, bool fallback) =>
        Data[key] is JsonValue v && v.TryGetValue<bool>(out var b) ? b : fallback;

    private static void SetBool(string key, bool value)
    {
        Data[key] = value;
        Save();
    }

    /// <summary>Text size of the reading pane (1 = 100 %), from Ctrl+plus / Ctrl+minus / Ctrl+0.</summary>
    public static double ReaderZoom
    {
        get => Postern.Core.Rendering.TextZoom.Clamp(Data["readerZoom"] is JsonValue v && v.TryGetValue<double>(out var d) ? d : 1);
        set
        {
            Data["readerZoom"] = Postern.Core.Rendering.TextZoom.Clamp(value);
            Save();
        }
    }

    /// <summary>Where a new message is written, with the label of each choice.</summary>
    public static readonly (string Value, string Label)[] ComposePlaces =
        [("pane", "ComposePlace_Pane"), ("corner", "ComposePlace_Corner"), ("window", "ComposePlace_Window")];

    /// <summary>Raised when <see cref="ComposePlace"/> changes: a message being written moves there.</summary>
    public static event Action? ComposePlaceChanged;

    /// <summary>"pane" (in the reading pane's place), "corner" (a card in the lower right) or "window" (its own).</summary>
    public static string ComposePlace
    {
        get
        {
#if DEBUG
            // UI tests that write in a window of its own.
            if (Environment.GetEnvironmentVariable("POSTERN_COMPOSE_PLACE") is { Length: > 0 } forced && Data["composePlace"] is null) return forced;
#endif
            return Data["composePlace"] is JsonValue v && v.TryGetValue<string>(out var s) && ComposePlaces.Any(p => p.Value == s) ? s : "pane";
        }
        set
        {
            if (value == ComposePlace) return;
            Data["composePlace"] = value;
            Save();
            ComposePlaceChanged?.Invoke();
        }
    }

    /// <summary>How list and message share the room, by layout ("rows", "table", "below"): the list's part.</summary>
    public static Dictionary<string, double> Division
    {
        get => Data["division"] is JsonObject o
            ? o.Where(p => p.Value is JsonValue v && v.TryGetValue<double>(out var d) && d is > 0 and < 1).ToDictionary(p => p.Key, p => p.Value!.GetValue<double>())
            : [];
        set
        {
            Data["division"] = new JsonObject(value.Select(p => KeyValuePair.Create(p.Key, (JsonNode?)JsonValue.Create(p.Value))));
            Save();
        }
    }

    /// <summary>Closing the window keeps Postern in the notification area, where new mail still notifies.</summary>
    public static bool KeepRunning
    {
        get => Bool("keepRunning", false);
        set => SetBool("keepRunning", value);
    }

    /// <summary>
    /// The last light/dark choice ("system" | "light" | "dark"), so the next start can give the whole
    /// app that theme before the first window (code-built and collapsed parts resolve against it).
    /// </summary>
    public static string Theme
    {
        get => Data["theme"] is JsonValue v && v.TryGetValue<string>(out var s) ? s : "system";
        set
        {
            if (Theme == value) return;
            Data["theme"] = value;
            Save();
        }
    }

    /// <summary>
    /// This computer's language: "account" (default: same as the account), "system", "en" or "de".
    /// Applies at the next start. Saved before the account setting existed: "en"/"de" stay overrides.
    /// </summary>
    public static string Language
    {
        get => Postern.Core.Localization.AppLanguage.NormalizeLocal(Str("language"));
        set
        {
            var v = Postern.Core.Localization.AppLanguage.NormalizeLocal(value);
            SetStr("language", v == Postern.Core.Localization.AppLanguage.FollowAccount ? null : v);
        }
    }

    /// <summary>The account's language (AccountSettings.language) as last synced, so the next start can use it before the Hub answers.</summary>
    public static string AccountLanguage
    {
        get => Str("accountLanguage") ?? Postern.Core.Localization.AppLanguage.System;
        set => SetStr("accountLanguage", string.IsNullOrWhiteSpace(value) ? null : value.Trim());
    }

    /// <summary>Mirrors the Run entry (the registry is the truth; this remembers the choice).</summary>
    public static bool OpenAtLogin
    {
        get => Bool("openAtLogin", false);
        set => SetBool("openAtLogin", value);
    }

    /// <summary>Settings › Updates › Check for updates automatically (on by default).</summary>
    public static bool AutoUpdate
    {
        get => Bool("autoUpdate", true);
        set => SetBool("autoUpdate", value);
    }

    /// <summary>Settings › Updates › channel: "stable" (default) or "beta".</summary>
    public static string UpdateChannel
    {
        get => Postern.Core.Updates.UpdateFeed.Channel(Str("updateChannel"));
        set => SetStr("updateChannel", Postern.Core.Updates.UpdateFeed.Channel(value));
    }

    /// <summary>The version whose installer was last started, so the next start can tell when it didn't install.</summary>
    public static string? UpdateInstallAttempt
    {
        get => Str("updateInstallAttempt");
        set => SetStr("updateInstallAttempt", value);
    }

    /// <summary>The sidebar also lists folders hidden with "Hide from sidebar" (dimmed), on this computer.</summary>
    public static bool ShowHiddenFolders
    {
        get => Bool("showHiddenFolders", false);
        set => SetBool("showHiddenFolders", value);
    }

    /// <summary>The folders conversations were last moved to, newest first (the move picker's "Recent"; web mc-move-recent).</summary>
    public static IReadOnlyList<string> MoveRecents
    {
        get => Data["moveRecents"] is JsonArray a
            ? [.. a.Select(n => n is JsonValue v && v.TryGetValue<string>(out var s) ? s : null).OfType<string>().Take(Postern.Core.State.FolderModel.RecentsMax)]
            : [];
        set
        {
            Data["moveRecents"] = new JsonArray([.. value.Take(Postern.Core.State.FolderModel.RecentsMax).Select(id => (JsonNode?)JsonValue.Create(id))]);
            Save();
        }
    }

    // ───────────────────────────── privacy and desktop extras (batch 3C) ──

    /// <summary>
    /// The account's "appLock" device setting as last seen, so the next start is locked before
    /// the Hub (or the engine) answers. The Hub's value is the truth; this only follows it.
    /// </summary>
    public static bool AppLockSeen
    {
        get => Bool("appLockSeen", false);
        set { if (AppLockSeen != value) SetBool("appLockSeen", value); }
    }

    /// <summary>App Lock › Lock: seconds away before Postern locks (0, 60, 300, 900, 3600). This computer only, like the Mac's and iPhone's.</summary>
    public static int AppLockAfter
    {
        get => Postern.Core.Desktop.AppLockRules.NormalizeAfter(Data["appLockAfter"] is JsonValue v && v.TryGetValue<int>(out var n) ? n : null);
        set
        {
            Data["appLockAfter"] = Postern.Core.Desktop.AppLockRules.NormalizeAfter(value);
            Save();
        }
    }

    /// <summary>Postern's windows are left out of screenshots, recordings and screen sharing.</summary>
    public static bool HideFromCapture
    {
        get => Bool("hideFromCapture", false);
        set => SetBool("hideFromCapture", value);
    }

    /// <summary>The engine's copy of the mail index is encrypted with a key kept by DPAPI (applies at the next start).</summary>
    public static bool EncryptCache
    {
        get => Bool("encryptCache", false);
        set => SetBool("encryptCache", value);
    }

    /// <summary>The global "New message" shortcut is on (off by default).</summary>
    public static bool QuickCompose
    {
        get => Bool("quickCompose", false);
        set => SetBool("quickCompose", value);
    }

    /// <summary>Which global shortcut (GlobalHotkey.Choices).</summary>
    public static string QuickComposeKeys
    {
        get => Postern.Core.Desktop.GlobalHotkey.Parse(Str("quickComposeKeys")).Value;
        set => SetStr("quickComposeKeys", Postern.Core.Desktop.GlobalHotkey.Parse(value).Value);
    }

    /// <summary>The unread count on the taskbar button: "inbox" (default) or "off".</summary>
    public static string Badge
    {
        get => Str("badge") == "off" ? "off" : "inbox";
        set => SetStr("badge", value == "off" ? "off" : null);
    }

    /// <summary>The jump list's recent conversations (left out while App Lock is on).</summary>
    public static IReadOnlyList<Postern.Core.Desktop.RecentThreads.Entry> RecentThreads
    {
        get => Data["recentThreads"] is JsonArray a
            ? a.OfType<JsonObject>().Select(o => o["id"] is JsonValue id && id.TryGetValue<string>(out var i) && Postern.Core.Desktop.DesktopRules.IsThreadId(i)
                ? new Postern.Core.Desktop.RecentThreads.Entry(i, o["title"] is JsonValue t && t.TryGetValue<string>(out var tt) ? tt : "") : null)
                .OfType<Postern.Core.Desktop.RecentThreads.Entry>().ToList()
            : [];
        set
        {
            Data["recentThreads"] = new JsonArray(value.Select(e => (JsonNode)new JsonObject { ["id"] = e.Id, ["title"] = e.Title }).ToArray());
            Save();
        }
    }

    private static string? Str(string key) => Data[key] is JsonValue v && v.TryGetValue<string>(out var s) ? s : null;

    private static void SetStr(string key, string? value)
    {
        if (Str(key) == value) return;
        if (value is null) Data.Remove(key);
        else Data[key] = value;
        Save();
    }

    public static IReadOnlyList<string> RecentSearches
    {
        get => Data["recentSearches"] is JsonArray a ? a.Select(n => n?.GetValueKind() == JsonValueKind.String ? n.GetValue<string>() : null).OfType<string>().ToList() : [];
        set
        {
            Data["recentSearches"] = new JsonArray(value.Select(v => (JsonNode)JsonValue.Create(v)!).ToArray());
            Save();
        }
    }
}
