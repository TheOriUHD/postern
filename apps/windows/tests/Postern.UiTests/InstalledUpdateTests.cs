using System.Diagnostics;
using System.Security.Cryptography;
using System.Text;
using System.Text.Json.Nodes;
using FlaUI.Core.AutomationElements;
using FlaUI.Core.Capturing;
using FlaUI.Core.Tools;
using FlaUI.UIA3;
using Microsoft.Win32;
using FlauiApp = FlaUI.Core.Application;

namespace Postern.UiTests;

/// <summary>
/// End to end, with the real installers (scripts/package.ps1) and the installed release app:
/// install 0.9.0-test.1, let it update itself to 0.9.0-test.2 from a local feed via "Restart to
/// update" and (after going back to test.1) by quitting, refuse a tampered package and a wrong
/// signature, then uninstall (silent, keeping the data; then interactive, removing it) and check
/// that nothing is left in the program folder and HKCU.
///
/// Runs only with POSTERN_E2E_DIR (scripts/update-e2e.ps1 prepares it): the two installers, and
/// latest-good.json / latest-tampered.json signed on the release Mac. Uses the real
/// %LOCALAPPDATA%\Postern (a release build has no test data folder): an existing one is moved aside
/// and put back at the end. Signs in to the dev Hub of dev-hub.ps1 with its test device token.
/// </summary>
public class InstalledUpdateTests
{
    private const string V1 = "0.9.0-test.1", V2 = "0.9.0-test.2", V3 = "0.9.0-test.3";
    private const string AppId = "{C05536D6-CE25-4AFB-B64A-CD0B8292D342}";
    private static readonly string E2E = Environment.GetEnvironmentVariable("POSTERN_E2E_DIR") ?? "";
    private static readonly string Local = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);
    private static readonly string InstallDir = Path.Combine(Local, "Programs", "Postern");
    private static readonly string InstalledExe = Path.Combine(InstallDir, "Postern.exe");
    private static readonly string Data = Path.Combine(Local, "Postern");
    private static readonly string Backup = Path.Combine(Local, "Postern.e2e-backup");
    private static readonly string StartMenuLink = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.Programs), "Postern.lnk");
    private static readonly string Aumid = InstalledExe.Replace('\\', '.');
    private const string UninstallKey = @"Software\Microsoft\Windows\CurrentVersion\Uninstall\" + AppId + "_is1";

    private static string Setup(string v) => Path.Combine(E2E, $"Postern-{v}-Setup-x64.exe");
    private static void Step(string s) => Console.WriteLine($"e2e {DateTime.Now:HH:mm:ss} {s}");

    [Fact]
    public void InstalledApp_UpdatesItself_ThenUninstallsCleanly()
    {
        Assert.SkipUnless(E2E.Length > 0 && File.Exists(Setup(V1)) && File.Exists(Setup(V2)), "POSTERN_E2E_DIR not set (run scripts/update-e2e.ps1)");
        Assert.SkipUnless(App.Configured, "needs the dev Hub (dev-hub.ps1 -UiTest)");
        var v2Bytes = File.ReadAllBytes(Setup(V2));
        var good = File.ReadAllBytes(Path.Combine(E2E, "latest-good.json"));
        var tampered = File.ReadAllText(Path.Combine(E2E, "latest-tampered.json"));
        StopInstalledPostern();
        if (Directory.Exists(Data))
        {
            if (Directory.Exists(Backup)) throw new InvalidOperationException($"{Backup} exists from an earlier run: put it back by hand first");
            Directory.Move(Data, Backup);
            Step($"moved the existing {Data} aside");
        }
        using var feed = new FeedServer();
        feed.Put("beta/latest.json", good);
        feed.Put($"beta/{V2}/Postern-{V2}-Setup-x64.exe", v2Bytes);
        try
        {
            if (Registry.CurrentUser.OpenSubKey(UninstallKey) is not null) Uninstall("/VERYSILENT /SUPPRESSMSGBOXES /NORESTART");

            // ── 1. Install test.1; "Restart to update" brings up test.2 ──
            Install(V1);
            AssertInstalled(V1);
            WriteAccount();
            WriteDesktop("light", "beta");
            using (var ui = Installed.Launch(feed.Url, "light"))
            {
                ui.WaitForUpdateLink();
                ui.Shot("installed-sidebar-ready");
                var s = ui.OpenUpdates();
                Assert.Equal($"Postern {V1}", ui.Find("updates-version", s).Name);
                Assert.Contains($"Postern {V2} is ready", ui.Find("updates-status", s).Name);
                ui.Shot("installed-updates-ready", s);
                var old = ui.Pid;
                Step("restart to update");
                InvokeQuitting(ui.Find("updates-restart", s));
                WaitForExit(old, 60);
            }
            WaitFor(() => DisplayVersion() == V2, 180, "the uninstall entry to say " + V2);
            var relaunched = WaitForInstalledProcess(60) ?? throw new InvalidOperationException("the installer didn't start Postern again");
            Assert.Equal(V2, FileVersionInfo.GetVersionInfo(InstalledExe).ProductVersion);
            using (var ui = Installed.Attach(relaunched, "light"))
            {
                var s = ui.OpenUpdates();
                Assert.Equal($"Postern {V2}", ui.Find("updates-version", s).Name);
                ui.WaitForStatus(s, "You're up to date.");
                ui.Shot("installed-updates-uptodate", s);
                ui.Close();
            }
            AssertInstalled(V2);
            Assert.False(Directory.Exists(Path.Combine(Data, "updates")), "the downloaded update is cleared after the update");
            Assert.Contains("Installation process succeeded", File.ReadAllText(Path.Combine(Data, "logs", "update-install.log")));
            Step("restart: ok, now on " + V2);

            // ── 2. Back to test.1; quitting installs test.2 (without starting it) ──
            Install(V1);
            AssertInstalled(V1);
            WriteDesktop("dark", "beta");
            using (var ui = Installed.Launch(feed.Url, "dark"))
            {
                ui.WaitForUpdateLink();
                var s = ui.OpenUpdates();
                Assert.Contains($"Postern {V2} is ready", ui.Find("updates-status", s).Name);
                ui.Shot("installed-updates-ready", s);
                // "Open Postern when you sign in" on, so the uninstall has a Run entry to remove.
                Invoke(ui.Find("nav-notifications", s));
                var login = ui.Find("desktop-open-at-login", s, 30);
                if (login.Patterns.Toggle.Pattern.ToggleState.Value != FlaUI.Core.Definitions.ToggleState.On) login.Patterns.Toggle.Pattern.Toggle();
                WaitFor(() => RunValue() is not null, 10, "the Run entry");
                var old = ui.Pid;
                Step("quit");
                ui.Close();
                WaitForExit(old, 60);
            }
            WaitFor(() => DisplayVersion() == V2, 180, "the uninstall entry to say " + V2);
            Thread.Sleep(8000);
            Assert.Null(WaitForInstalledProcess(1)); // quitting installs, but doesn't start Postern
            using (var ui = Installed.Launch(feed.Url, "dark"))
            {
                var s = ui.OpenUpdates();
                Assert.Equal($"Postern {V2}", ui.Find("updates-version", s).Name);
                ui.WaitForStatus(s, "You're up to date.");
                ui.Shot("installed-updates-uptodate", s);

                // ── 3. A tampered package and a wrong signature are refused ──
                var bad = (byte[])v2Bytes.Clone();
                bad[bad.Length / 2] ^= 0x01;
                feed.Put($"beta/{V3}/Postern-{V3}-Setup-x64.exe", bad);
                feed.Put("beta/latest.json", Encoding.UTF8.GetBytes(tampered));
                Invoke(ui.Find("updates-check", s));
                ui.WaitForStatus(s, "didn't match its signature", 120);
                Assert.Equal(1, feed.Count($"{V3}-Setup-x64.exe"));
                Assert.Empty(Directory.Exists(Path.Combine(Data, "updates")) ? Directory.GetFiles(Path.Combine(Data, "updates"), "*", SearchOption.AllDirectories) : []);
                ui.Shot("installed-updates-refused-tampered", s);
                // The same entry with test.2's signature: the name doesn't match, refused before downloading.
                var wrong = JsonNode.Parse(tampered)!.AsObject();
                wrong["files"]!["windows-x64-setup"]!["sig"] = JsonNode.Parse(good)!["files"]!["windows-x64-setup"]!["sig"]!.GetValue<string>();
                feed.Put("beta/latest.json", Encoding.UTF8.GetBytes(wrong.ToJsonString()));
                Invoke(ui.Find("updates-check", s, 60));
                ui.WaitForStatus(s, "isn't signed by Postern", 60);
                Assert.Equal(1, feed.Count($"{V3}-Setup-x64.exe"));
                ui.Shot("installed-updates-refused-signature", s);
                Assert.Equal(V2, FileVersionInfo.GetVersionInfo(InstalledExe).ProductVersion);
                ui.Close();
                WaitForExit(ui.Pid, 60);
            }
            Thread.Sleep(5000);
            Assert.Equal(V2, DisplayVersion());
            Step("tampered and wrong signature: refused");

            // ── 4. Uninstall, silent: the data stays, everything else goes ──
            Assert.NotNull(Registry.CurrentUser.OpenSubKey($@"Software\Classes\AppUserModelId\{Aumid}"));
            Uninstall("/VERYSILENT /SUPPRESSMSGBOXES /NORESTART");
            AssertNothingLeft();
            Assert.True(File.Exists(Path.Combine(Data, "account.json")), "silent uninstall keeps the data");
            Assert.False(Directory.Exists(Path.Combine(Data, "updates")));
            Step("silent uninstall: clean, data kept");

            // ── 5. Uninstall, interactive: it asks about the data; Yes removes it ──
            Install(V2);
            using (var ui = Installed.Launch(feed.Url, "light"))
            {
                ui.WaitForMail();
                ui.Close();
                WaitForExit(ui.Pid, 60);
            }
            InteractiveUninstall();
            AssertNothingLeft();
            Assert.False(Directory.Exists(Data), "the data was removed after Yes");
            Step("interactive uninstall: clean, data removed");
        }
        finally
        {
            StopInstalledPostern();
            // Keep the installed app's logs with the screenshots (the test's data folder goes away).
            var logs = Path.Combine(Data, "logs");
            if (Directory.Exists(logs))
            {
                var keep = Path.Combine(App.Shots, "e2e-logs");
                Directory.CreateDirectory(keep);
                foreach (var f in Directory.GetFiles(logs)) File.Copy(f, Path.Combine(keep, Path.GetFileName(f)), true);
            }
            if (Directory.Exists(Backup))
            {
                if (Directory.Exists(Data)) Directory.Delete(Data, true);
                Directory.Move(Backup, Data);
                Step($"put {Data} back");
            }
        }
    }

    // ───────────────────────────── install and uninstall ──

    private static void Install(string v)
    {
        Step("install " + v);
        var log = Path.Combine(App.Shots, $"e2e-install-{v}.log");
        using var p = Process.Start(new ProcessStartInfo(Setup(v), $"/VERYSILENT /SUPPRESSMSGBOXES /NORESTART /LOG=\"{log}\"") { UseShellExecute = true })!;
        Assert.True(p.WaitForExit(300_000), "the installer finished");
        Assert.Equal(0, p.ExitCode);
    }

    private static void Uninstall(string args)
    {
        // Shell execute everywhere here: an inherited console handle would keep the test run's output open.
        Step("uninstall " + args);
        var unins = Path.Combine(InstallDir, "unins000.exe");
        using (var p = Process.Start(new ProcessStartInfo(unins, args) { UseShellExecute = true })!) p.WaitForExit(120_000);
        // The uninstaller hands over to a copy of itself in %TEMP%: wait for the result.
        WaitFor(() => Registry.CurrentUser.OpenSubKey(UninstallKey) is null && !File.Exists(InstalledExe), 180, "the uninstall to finish");
        Thread.Sleep(3000);
    }

    /// <summary>Runs the uninstaller with its questions: "remove Postern?" Yes, "also delete the data?" Yes (screenshot), done OK.</summary>
    private static void InteractiveUninstall()
    {
        Step("uninstall (interactive)");
        using var automation = new UIA3Automation();
        Process.Start(new ProcessStartInfo(Path.Combine(InstallDir, "unins000.exe")) { UseShellExecute = true })!.Dispose();
        // Standard message boxes: Yes is AutomationId 6, OK is 2 or 1 (labels follow the Windows language).
        ClickDialogButton(automation, "remove", "6", null);
        ClickDialogButton(automation, "data on this computer", "6", "uninstall-ask-data");
        ClickDialogButton(automation, "removed", "2", null, alternative: "1");
        WaitFor(() => Registry.CurrentUser.OpenSubKey(UninstallKey) is null && !File.Exists(InstalledExe), 120, "the uninstall to finish");
        Thread.Sleep(3000);
    }

    private static void ClickDialogButton(UIA3Automation automation, string textContains, string buttonId, string? shot, string? alternative = null)
    {
        var cf = automation.ConditionFactory;
        Window? dialog = null;
        var deadline = DateTime.UtcNow.AddSeconds(90);
        while (dialog is null && DateTime.UtcNow < deadline)
        {
            foreach (var w in automation.GetDesktop().FindAllChildren(cf.ByControlType(FlaUI.Core.Definitions.ControlType.Window)))
            {
                try
                {
                    // The uninstaller runs as unins000.exe, then as a copy of itself in %TEMP% (_unins.tmp).
                    using var proc = Process.GetProcessById(w.Properties.ProcessId.Value);
                    if (!proc.ProcessName.Contains("unins", StringComparison.OrdinalIgnoreCase)) continue;
                    var text = w.FindFirstDescendant(cf.ByName(textContains, FlaUI.Core.Definitions.PropertyConditionFlags.MatchSubstring));
                    if (text is not null) dialog = w.AsWindow();
                }
                catch (Exception)
                {
                    // a window that went away
                }
                if (dialog is not null) break;
            }
            if (dialog is null) Thread.Sleep(300);
        }
        if (dialog is null)
        {
            var shotPath = Path.Combine(App.Shots, "failure-uninstall-dialog.png");
            Capture.Screen().ToFile(shotPath);
            var titles = string.Join(" | ", automation.GetDesktop().FindAllChildren().Select(w => { try { return w.Name; } catch { return "?"; } }));
            throw new InvalidOperationException($"no uninstaller dialog with “{textContains}” (screenshot {shotPath}; windows: {titles})");
        }
        if (shot is not null)
        {
            Thread.Sleep(500);
            Capture.Element(dialog).ToFile(Path.Combine(App.Shots, $"{shot}.png"));
        }
        var b = dialog.FindFirstDescendant(cf.ByAutomationId(buttonId)) ?? (alternative is null ? null : dialog.FindFirstDescendant(cf.ByAutomationId(alternative)));
        Assert.NotNull(b);
        Step($"uninstaller: “{textContains}” → button {b!.Name}");
        Invoke(b);
    }

    private static string? DisplayVersion()
    {
        using var k = Registry.CurrentUser.OpenSubKey(UninstallKey);
        return k?.GetValue("DisplayVersion") as string;
    }

    private static string? RunValue()
    {
        using var k = Registry.CurrentUser.OpenSubKey(@"Software\Microsoft\Windows\CurrentVersion\Run");
        return k?.GetValue("Postern") as string;
    }

    private static void AssertInstalled(string v)
    {
        Assert.True(File.Exists(InstalledExe), "Postern.exe in " + InstallDir);
        Assert.True(File.Exists(Path.Combine(InstallDir, "engine", "postern-hub.exe")), "the engine");
        var fv = FileVersionInfo.GetVersionInfo(InstalledExe);
        Assert.Equal(v, fv.ProductVersion);
        Assert.Equal("Postern", fv.CompanyName);
        Assert.Equal("Postern", fv.ProductName);
        using var k = Registry.CurrentUser.OpenSubKey(UninstallKey) ?? throw new InvalidOperationException("no uninstall entry in HKCU");
        Assert.Equal(v, k.GetValue("DisplayVersion"));
        Assert.Equal("Postern", k.GetValue("DisplayName"));
        Assert.Equal("Postern", k.GetValue("Publisher"));
        Assert.Contains("Postern.exe", (string)k.GetValue("DisplayIcon")!);
        Assert.True(File.Exists(StartMenuLink), "Start menu shortcut");
        // Per user: nothing under HKLM.
        Assert.Null(Registry.LocalMachine.OpenSubKey(UninstallKey));
        Step($"installed {v}: {InstallDir}, uninstall entry, Start menu shortcut");
    }

    private static void AssertNothingLeft()
    {
        var left = new List<string>();
        if (Directory.Exists(InstallDir)) left.Add(InstallDir + ": " + string.Join(", ", Directory.GetFileSystemEntries(InstallDir).Take(5)));
        if (File.Exists(StartMenuLink)) left.Add(StartMenuLink);
        var cu = Registry.CurrentUser;
        foreach (var key in new[] { UninstallKey, @"Software\Classes\Postern.mailto", @"Software\Postern", $@"Software\Classes\AppUserModelId\{Aumid}" })
            if (cu.OpenSubKey(key) is not null) left.Add("HKCU\\" + key);
        using (var k = cu.OpenSubKey(@"Software\RegisteredApplications")) if (k?.GetValue("Postern") is not null) left.Add("HKCU\\Software\\RegisteredApplications: Postern");
        if (RunValue() is not null) left.Add("HKCU\\...\\Run: Postern");
        Assert.True(left.Count == 0, "left behind: " + string.Join("; ", left));
        Step("nothing left in the program folder or HKCU");
    }

    // ───────────────────────────── the app's files ──

    private static void WriteAccount()
    {
        Directory.CreateDirectory(Data);
        var token = File.ReadAllText(Environment.GetEnvironmentVariable("POSTERN_UI_TOKEN_FILE")!).Trim();
        var protectedToken = Convert.ToBase64String(ProtectedData.Protect(Encoding.UTF8.GetBytes(token), Encoding.UTF8.GetBytes("app.postern.windows.account.v1"), DataProtectionScope.CurrentUser));
        var hub = new Uri(Environment.GetEnvironmentVariable("POSTERN_UI_HUB")!).GetLeftPart(UriPartial.Authority);
        File.WriteAllText(Path.Combine(Data, "account.json"), new JsonObject { ["hub"] = hub, ["hubName"] = "Dev Hub", ["token"] = protectedToken, ["enginePort"] = 0 }.ToJsonString());
    }

    private static void WriteDesktop(string theme, string channel)
    {
        var file = Path.Combine(Data, "desktop.json");
        var json = File.Exists(file) ? JsonNode.Parse(File.ReadAllText(file))!.AsObject() : [];
        json["theme"] = theme;
        json["updateChannel"] = channel;
        json["autoUpdate"] = true;
        json["language"] = "en"; // the test reads English text, also on a German Windows
        File.WriteAllText(file, json.ToJsonString());
    }

    // ───────────────────────────── processes ──

    private static Process? WaitForInstalledProcess(double seconds)
    {
        var deadline = DateTime.UtcNow.AddSeconds(seconds);
        do
        {
            foreach (var p in Process.GetProcessesByName("Postern"))
            {
                try
                {
                    if (string.Equals(p.MainModule?.FileName, InstalledExe, StringComparison.OrdinalIgnoreCase)) return p;
                }
                catch (Exception)
                {
                    // another user's or one that exited
                }
                p.Dispose();
            }
            Thread.Sleep(500);
        }
        while (DateTime.UtcNow < deadline);
        return null;
    }

    private static void StopInstalledPostern()
    {
        while (WaitForInstalledProcess(0.1) is { } p)
        {
            Step("ending a leftover Postern " + p.Id);
            p.Kill(entireProcessTree: true);
            p.WaitForExit(10_000);
        }
    }

    private static void WaitForExit(int pid, double seconds)
    {
        try
        {
            using var p = Process.GetProcessById(pid);
            Assert.True(p.WaitForExit((int)(seconds * 1000)), $"Postern {pid} quit");
        }
        catch (ArgumentException)
        {
            // already gone
        }
    }

    private static void WaitFor(Func<bool> condition, double seconds, string what)
    {
        if (!Retry.WhileFalse(condition, TimeSpan.FromSeconds(seconds), TimeSpan.FromMilliseconds(500)).Result)
            throw new TimeoutException("timed out waiting for " + what);
    }

    /// <summary>Presses a button that quits the app: UI Automation may time out as the window goes away.</summary>
    private static void InvokeQuitting(AutomationElement e)
    {
        try
        {
            Invoke(e);
        }
        catch (Exception ex) when (ex is TimeoutException or System.Runtime.InteropServices.COMException)
        {
            Step("the app went away while the button was pressed: " + ex.GetType().Name);
        }
    }

    private static void Invoke(AutomationElement e)
    {
        e.Patterns.ScrollItem.PatternOrDefault?.ScrollIntoView();
        if (e.Patterns.SelectionItem.PatternOrDefault is { } sel) sel.Select();
        else if (e.Patterns.Invoke.PatternOrDefault is { } inv) inv.Invoke();
        else e.Click();
    }

    /// <summary>The installed Postern under UI Automation.</summary>
    private sealed class Installed : IDisposable
    {
        private readonly FlauiApp _app;
        private readonly UIA3Automation _automation = new();
        private readonly string _theme;
        public Window Window { get; }
        public int Pid => _app.ProcessId;

        private Installed(FlauiApp app, string theme)
        {
            _app = app;
            _theme = theme;
            Window = Retry.WhileNull(() => _app.GetMainWindow(_automation, TimeSpan.FromSeconds(2)), TimeSpan.FromSeconds(60), TimeSpan.FromMilliseconds(250)).Result
                ?? throw new InvalidOperationException("Postern's window did not appear");
            Window.SetForeground();
        }

        public static Installed Launch(string feed, string theme)
        {
            Step("start the installed Postern");
            var psi = new ProcessStartInfo(InstalledExe) { UseShellExecute = false, WorkingDirectory = InstallDir };
            psi.Environment["POSTERN_UPDATE_FEED"] = feed;
            psi.Environment.Remove("POSTERN_APP_DATA");
            return new Installed(FlauiApp.Launch(psi), theme);
        }

        public static Installed Attach(Process p, string theme) => new(FlauiApp.Attach(p), theme);

        public AutomationElement Find(string id, AutomationElement? root = null, double seconds = 20) =>
            Retry.WhileNull(() => (root ?? Window).FindFirstDescendant(_automation.ConditionFactory.ByAutomationId(id)), TimeSpan.FromSeconds(seconds), TimeSpan.FromMilliseconds(200), ignoreException: true).Result
                ?? throw new InvalidOperationException($"not found: {id} (screenshot {Shot("failure-installed-" + id)})");

        public void WaitForMail() => Find("ThreadList", seconds: 180);

        /// <summary>The sidebar's "Restart to update": the update was found, downloaded and checked.</summary>
        public void WaitForUpdateLink()
        {
            WaitForMail();
            Find("UpdateLink", seconds: 240);
            Step("update ready (sidebar)");
        }

        /// <summary>Opens Settings › Updates from the account menu; the settings open in the main window.</summary>
        public Window OpenUpdates()
        {
            if (Window.FindFirstDescendant(_automation.ConditionFactory.ByAutomationId("settings-nav")) is null)
            {
                WaitForMail();
                // The menu closes again when the list still settles under it: open it once more then.
                AutomationElement? item = null;
                for (var i = 0; i < 4 && item is null; i++)
                {
                    Window.SetForeground();
                    Find("AccountButton", seconds: 30).Click();
                    item = Retry.WhileNull(() => Window.FindFirstDescendant(_automation.ConditionFactory.ByAutomationId("SettingsMenuItem")),
                        TimeSpan.FromSeconds(5), TimeSpan.FromMilliseconds(200), ignoreException: true).Result;
                }
                (item ?? Find("SettingsMenuItem", seconds: 1)).Click();
                Find("settings-nav", seconds: 60);
            }
            Invoke(Find("nav-updates", seconds: 30));
            Find("updates-status", seconds: 30);
            Thread.Sleep(1000);
            return Window;
        }

        public void WaitForStatus(AutomationElement root, string contains, double seconds = 60)
        {
            if (!Retry.WhileFalse(() => Find("updates-status", root).Name.Contains(contains, StringComparison.Ordinal), TimeSpan.FromSeconds(seconds), TimeSpan.FromMilliseconds(300)).Result)
                throw new InvalidOperationException($"status “{Find("updates-status", root).Name}”, expected “{contains}” (screenshot {Shot("failure-installed-status")})");
        }

        public string Shot(string name, Window? w = null)
        {
            w ??= Window;
            try
            {
                w.SetForeground();
            }
            catch (Exception)
            {
                // the window may be closing
            }
            Thread.Sleep(700);
            var path = Path.Combine(App.Shots, $"{name}-{_theme}.png");
            Capture.Element(w).ToFile(path);
            return path;
        }

        /// <summary>Closes the main window: Postern quits (Keep running is off).</summary>
        public void Close()
        {
            try
            {
                Window.Close();
            }
            catch (Exception ex) when (ex is TimeoutException or System.Runtime.InteropServices.COMException)
            {
                Step("the window went away while closing: " + ex.GetType().Name);
            }
        }

        public void Dispose()
        {
            _automation.Dispose();
            _app.Dispose();
        }
    }
}
