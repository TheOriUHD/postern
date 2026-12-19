using Microsoft.Win32;
using Postern.Core.Desktop;
using Postern.Core.Localization;

namespace Postern.App.Services.Desktop;

/// <summary>
/// What Postern writes to the registry, all under HKEY_CURRENT_USER and nothing else:
///
///   Software\Classes\Postern.mailto                (default) Loc.Get("Registration_MailLink"), "URL Protocol" ""
///   Software\Classes\Postern.mailto\DefaultIcon     (default) "&lt;exe&gt;",0
///   Software\Classes\Postern.mailto\shell\open\command  (default) "&lt;exe&gt;" "%1"
///   Software\Postern\Capabilities                  ApplicationName "Postern", ApplicationDescription, ApplicationIcon
///   Software\Postern\Capabilities\URLAssociations   mailto "Postern.mailto"
///   Software\RegisteredApplications                Postern "Software\Postern\Capabilities"
///   Software\Microsoft\Windows\CurrentVersion\Run   Postern "&lt;exe&gt;" --background  (only while "Open at sign-in" is on)
///   Software\Classes\postern                       (default) "URL:Postern", "URL Protocol" ""
///   Software\Classes\postern\shell\open\command    (default) "&lt;exe&gt;" "%1"
///
/// postern: links are how the browser hands a Postern+ sign-in back (postern://plus-callback?…);
/// a second Postern started with one passes it to the running one (Program.cs).
///
/// The mailto entries make Postern one of the choices for email links in Windows Settings → Default
/// apps; Windows does not let apps make themselves the default, the user picks it there.
///
/// Debug test runs with their own data folder (POSTERN_APP_DATA) write nothing unless started with
/// --register-test, and then only under test names (Postern.Test, Postern.Test.mailto,
/// Software\Postern.Test), which the test removes again. A Release build, or a Debug build on the
/// developer's own data, registers the real names at every start (only what changed is written).
/// </summary>
public static class Registration
{
    /// <summary>Set by --register-test (Debug): register under the test names.</summary>
    public static bool TestScope { get; set; }

    public static string AppName => TestScope ? "Postern.Test" : "Postern";
    public static string ProgId => AppName + ".mailto";
    private static string CapabilitiesKey => $@"Software\{AppName}\Capabilities";
    private const string RunKey = @"Software\Microsoft\Windows\CurrentVersion\Run";

    /// <summary>Whether this run may touch the registry at all.</summary>
    public static bool Allowed => !AppPaths.IsDevData || TestScope;

    private static string Exe => Environment.ProcessPath ?? Path.Combine(AppContext.BaseDirectory, "Postern.exe");

    /// <summary>Registers Postern as a mail (mailto:) handler for this user. Never throws.</summary>
    public static void RegisterMailto()
    {
        if (!Allowed)
        {
            Log.Info("registration: skipped (test data folder)");
            return;
        }
        try
        {
            var exe = Exe;
            var changed = 0;
            changed += Set($@"Software\Classes\{ProgId}", "", Loc.Get("Registration_MailLink"));
            changed += Set($@"Software\Classes\{ProgId}", "URL Protocol", "");
            changed += Set($@"Software\Classes\{ProgId}\DefaultIcon", "", $"\"{exe}\",0");
            changed += Set($@"Software\Classes\{ProgId}\shell\open\command", "", DesktopRules.Command(exe, "\"%1\""));
            changed += Set(CapabilitiesKey, "ApplicationName", "Postern");
            changed += Set(CapabilitiesKey, "ApplicationDescription", Loc.Get("Registration_Description"));
            changed += Set(CapabilitiesKey, "ApplicationIcon", $"\"{exe}\",0");
            changed += Set(CapabilitiesKey + @"\URLAssociations", "mailto", ProgId);
            changed += Set(@"Software\RegisteredApplications", AppName, CapabilitiesKey);
            Log.Info(changed > 0 ? $"registration: mailto handler {ProgId} registered ({changed} values written)" : "registration: mailto handler up to date");
        }
        catch (Exception e) when (e is UnauthorizedAccessException or IOException or System.Security.SecurityException)
        {
            Log.Info("registration: " + e.Message);
        }
    }

    /// <summary>
    /// Registers the postern: link scheme for this user (the Postern+ sign-in comes back through it).
    /// Test runs never do: the scheme has no test name, and the real one belongs to the installed Postern. Never throws.
    /// </summary>
    public static void RegisterPosternLinks()
    {
        if (!Allowed || TestScope) return;
        try
        {
            var exe = Exe;
            var changed = 0;
            changed += Set($@"Software\Classes\{LinkScheme}", "", "URL:Postern");
            changed += Set($@"Software\Classes\{LinkScheme}", "URL Protocol", "");
            changed += Set($@"Software\Classes\{LinkScheme}\DefaultIcon", "", $"\"{exe}\",0");
            changed += Set($@"Software\Classes\{LinkScheme}\shell\open\command", "", DesktopRules.Command(exe, "\"%1\""));
            Log.Info(changed > 0 ? $"registration: postern: links registered ({changed} values written)" : "registration: postern: links up to date");
        }
        catch (Exception e) when (e is UnauthorizedAccessException or IOException or System.Security.SecurityException)
        {
            Log.Info("registration: postern: links: " + e.Message);
        }
    }

    /// <summary>The link scheme Postern answers (postern://plus-callback).</summary>
    public const string LinkScheme = "postern";

    /// <summary>Writes a string value when it differs; 1 when written.</summary>
    private static int Set(string key, string name, string value)
    {
        using var k = Registry.CurrentUser.CreateSubKey(key, writable: true);
        if (k.GetValue(name) is string cur && cur == value && k.GetValueKind(name) == RegistryValueKind.String) return 0;
        k.SetValue(name, value, RegistryValueKind.String);
        return 1;
    }

    /// <summary>
    /// Removes everything Postern registered for this user: the mailto handler, its Default apps entry,
    /// the sign-in start and the notification activator (AppUserModelId and CLSID keys the Windows App
    /// SDK wrote). The uninstaller runs it ("Postern.exe --unregister"); it removes the same keys itself
    /// as well, in case this can't run. Never throws.
    /// </summary>
    public static void UnregisterAll()
    {
        // No logging here: the log would create %LOCALAPPDATA%\Postern again while it is being uninstalled.
        try
        {
            Microsoft.Windows.AppNotifications.AppNotificationManager.Default.UnregisterAll();
        }
        catch (Exception)
        {
            // the uninstaller removes the keys itself as well
        }
        try
        {
            var cu = Registry.CurrentUser;
            cu.DeleteSubKeyTree($@"Software\Classes\{ProgId}", throwOnMissingSubKey: false);
            if (!TestScope) DeleteLinkSchemeIfOurs(cu);
            cu.DeleteSubKeyTree($@"Software\{AppName}", throwOnMissingSubKey: false);
            using (var k = cu.OpenSubKey(@"Software\RegisteredApplications", writable: true)) k?.DeleteValue(AppName, throwOnMissingValue: false);
            using (var k = cu.OpenSubKey(RunKey, writable: true)) k?.DeleteValue(AppName, throwOnMissingValue: false);
        }
        catch (Exception e) when (e is UnauthorizedAccessException or IOException or System.Security.SecurityException)
        {
        }
    }

    /// <summary>Removes the postern: scheme when it opens this Postern (not another copy's registration).</summary>
    private static void DeleteLinkSchemeIfOurs(RegistryKey cu)
    {
        string? command;
        using (var k = cu.OpenSubKey($@"Software\Classes\{LinkScheme}\shell\open\command")) command = k?.GetValue("") as string;
        if (command is null || command.Contains(Exe, StringComparison.OrdinalIgnoreCase))
            cu.DeleteSubKeyTree($@"Software\Classes\{LinkScheme}", throwOnMissingSubKey: false);
    }

    // ───────────────────────────────────────── open at sign-in ──

    /// <summary>Whether Windows starts Postern at sign-in (the Run entry exists and points here).</summary>
    public static bool OpenAtLogin
    {
        get
        {
            try
            {
                using var k = Registry.CurrentUser.OpenSubKey(RunKey);
                return k?.GetValue(AppName) is string v && v.Contains(Exe, StringComparison.OrdinalIgnoreCase);
            }
            catch (Exception e) when (e is UnauthorizedAccessException or IOException or System.Security.SecurityException)
            {
                return false;
            }
        }
    }

    /// <summary>Adds or removes the Run entry; only when the user turns the switch. False when it couldn't.</summary>
    public static bool SetOpenAtLogin(bool on)
    {
        if (!Allowed) return false;
        try
        {
            using var k = Registry.CurrentUser.CreateSubKey(RunKey, writable: true);
            if (on) k.SetValue(AppName, DesktopRules.Command(Exe, "--background"), RegistryValueKind.String);
            else k.DeleteValue(AppName, throwOnMissingValue: false);
            Log.Info($"registration: open at sign-in {(on ? "on" : "off")} ({AppName})");
            return true;
        }
        catch (Exception e) when (e is UnauthorizedAccessException or IOException or System.Security.SecurityException)
        {
            Log.Info("registration: run entry: " + e.Message);
            return false;
        }
    }
}
