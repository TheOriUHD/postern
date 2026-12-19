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
