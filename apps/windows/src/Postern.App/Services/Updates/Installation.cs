using System.Diagnostics;
using System.Reflection;
using Microsoft.Win32;
using Postern.Core.Updates;

namespace Postern.App.Services.Updates;

/// <summary>
/// This copy of Postern as Windows knows it: its version, whether it was installed by the Postern
/// installer (installer/Postern.iss, per user, %LOCALAPPDATA%\Programs\Postern), and how to start
/// that installer for an update.
/// </summary>
public static class Installation
{
    /// <summary>The installer's AppId (installer/Postern.iss). Its uninstall entry is HKCU\…\Uninstall\{AppId}_is1.</summary>
    public const string AppId = "{C05536D6-CE25-4AFB-B64A-CD0B8292D342}";
    private const string UninstallKey = @"Software\Microsoft\Windows\CurrentVersion\Uninstall\" + AppId + "_is1";

    /// <summary>
    /// Named mutex held while Postern runs (Release builds and Debug builds on the developer's own data).
    /// The installer waits for it to go away before it replaces files (installer/Postern.iss).
    /// </summary>
    public const string RunningMutex = "PosternAppRunning";

    /// <summary>The version this build carries (InformationalVersion, stamped by scripts/package.ps1), without build metadata.</summary>
    public static string VersionText { get; } = ReadVersion();

    public static SemVersion Version { get; } = SemVersion.TryParse(VersionText, out var v) ? v : SemVersion.Parse("0.0.0");

    private static string ReadVersion()
    {
        var info = typeof(Installation).Assembly.GetCustomAttribute<AssemblyInformationalVersionAttribute>()?.InformationalVersion;
        if (string.IsNullOrEmpty(info)) return typeof(Installation).Assembly.GetName().Version?.ToString(3) ?? "0.0.0";
        var plus = info.IndexOf('+');
        return plus >= 0 ? info[..plus] : info;
    }

    /// <summary>The folder the installer put Postern in, when this copy runs from there; otherwise null.</summary>
    public static string? InstalledFolder()
    {
        try
        {
            using var k = Registry.CurrentUser.OpenSubKey(UninstallKey);
            if (k?.GetValue("InstallLocation") is not string loc || loc.Length == 0) return null;
            var installed = Path.TrimEndingDirectorySeparator(Path.GetFullPath(loc));
            var here = Path.TrimEndingDirectorySeparator(Path.GetFullPath(AppContext.BaseDirectory));
            return string.Equals(installed, here, StringComparison.OrdinalIgnoreCase) ? installed : null;
        }
        catch (Exception e) when (e is UnauthorizedAccessException or IOException or System.Security.SecurityException or ArgumentException)
        {
            return null;
        }
    }

    /// <summary>
    /// Starts a downloaded installer silently. It waits until this Postern (and its engine) has exited,
    /// replaces the files and, with <paramref name="relaunch"/>, starts the new Postern. Its log goes to
    /// logs\update-install.log. Returns false when Windows wouldn't start it.
    /// </summary>
    public static bool StartInstaller(string setup, bool relaunch)
    {
        try
        {
            var log = Path.Combine(AppPaths.Logs, "update-install.log");
            var args = $"/VERYSILENT /SUPPRESSMSGBOXES /NORESTART /NOCANCEL /CLOSEAPPLICATIONS /LOG=\"{log}\"";
            if (relaunch) args += " /RELAUNCH=1";
            // Shell execute: the installer inherits none of this process's handles (an inherited pipe
            // to the engine would keep the engine from noticing that Postern quit).
            using var p = Process.Start(new ProcessStartInfo(setup, args) { UseShellExecute = true, WorkingDirectory = Path.GetDirectoryName(setup)! });
            Log.Info($"update: installer started ({Path.GetFileName(setup)}, relaunch={relaunch}, pid {p?.Id})");
            return p is not null;
        }
        catch (Exception e) when (e is System.ComponentModel.Win32Exception or InvalidOperationException or IOException)
        {
            Log.Info("update: the installer didn't start: " + e.Message);
            return false;
        }
    }
}
