using System.Net.Mail;
using System.Text;
using System.Text.Json.Nodes;
using FlaUI.Core.AutomationElements;
using FlaUI.Core.Capturing;
using FlaUI.Core.Definitions;
using FlaUI.Core.WindowsAPI;

namespace Postern.UiTests;

/// <summary>
/// Batch 3C, Windows native: Settings › Security › On this computer and the desktop options,
/// "Mark all as read" on a sidebar row, an attachment in Windows' own preview handler, leaving
/// Postern out of screenshots, the global "New message" shortcut, and App Lock (lock screen,
/// locked at start, the Windows Hello prompt). Screenshots are named 3c-*.png.
/// </summary>
public partial class IntegrationTests
{
    private static void SetDevice(JsonObject device)
    {
        using var http = Hub();
        var body = new JsonObject { ["device"] = device };
        var req = new HttpRequestMessage(HttpMethod.Patch, "/api/v1/settings") { Content = new StringContent(body.ToJsonString(), Encoding.UTF8, "application/json") };
        var r = http.Send(req);
        Assert.True(r.IsSuccessStatusCode, "PATCH /api/v1/settings: " + (int)r.StatusCode);
    }

    private static Window SettingsWindow(App app) =>
        app.FindWindow("Settings", 60);

    private static void Toggle(AutomationElement t)
    {
        t.Patterns.ScrollItem.PatternOrDefault?.ScrollIntoView();
        App.Wait(300);
        t.Patterns.Toggle.Pattern.Toggle();
    }

    private static bool IsOn(AutomationElement t) => t.Patterns.Toggle.Pattern.ToggleState.Value == ToggleState.On;

    [Theory]
    [InlineData("light", "en")]
    [InlineData("dark", "de")]
    public void Desktop_ThisComputerAndDesktopOptions(string theme, string lang)
    {
        Skip();
        using var app = new App(theme, open: "settings:security", lang: lang);
        var w = SettingsWindow(app);
        w.SetForeground();
        app.Find("security-app-lock", root: w, seconds: 60);
        App.Wait(1500);
        app.Shot($"3c-security-{lang}", w);
        // Without Windows Hello the switch explains how to set it up and can't be turned on.
        var lockToggle = app.Find("security-app-lock", root: w);
        Console.WriteLine($"3c: App Lock switch enabled={lockToggle.IsEnabled}");
        // Settings › Notifications in the same window: the taskbar badge and the global shortcut.
        var nav = app.Find("nav-notifications", root: w, seconds: 5);
        nav.Patterns.ScrollItem.PatternOrDefault?.ScrollIntoView();
        if (nav.Patterns.SelectionItem.PatternOrDefault is { } sel) sel.Select();
        else nav.Patterns.Invoke.Pattern.Invoke();
        var quick = app.Find("desktop-quick-compose", root: w, seconds: 60);
        quick.Patterns.ScrollItem.PatternOrDefault?.ScrollIntoView();
        App.Wait(1200);
        app.Shot($"3c-notifications-desktop-{lang}", w);
    }

    [Fact]
    public void Desktop_MarkAllReadFromTheSidebar()
    {
        Skip();
        using var app = new App("light");
        FirstRow(app);
        var nav = app.Find("NavList");
        var row = nav.FindAllChildren(app.By.ByControlType(ControlType.ListItem))
            // The mailbox's own folder, below the view of all mailboxes with the same name.
            .LastOrDefault(r => (r.Name ?? "").Contains("Spam") || r.FindFirstDescendant(app.By.ByName("Spam")) is not null)
            ?? throw new InvalidOperationException("no Spam folder in the sidebar");
        var from = App.LogText().Length;
        row.Patterns.ScrollItem.PatternOrDefault?.ScrollIntoView();
        App.Wait(400);
        row.RightClick();
        var item = WaitFor(() => app.Automation.GetDesktop().FindFirstDescendant(app.By.ByAutomationId("NavMarkAllRead")), 10, "the sidebar menu");
        App.Wait(500);
        Capture.Element(app.Window).ToFile(Path.Combine(App.Shots, "3c-sidebar-mark-all-read.png"));
        item.Click();
        App.WaitForLog("nav: mark all as read in folder:", from, 10);
    }

    [Fact]
    public void Desktop_AttachmentInWindowsPreviewHandler()
    {
        Skip();
        // A message with a text file (Windows has a preview handler for .txt), through devmail's SMTP.
        var subject = "Meeting notes 3C " + Guid.NewGuid().ToString("N")[..6];
        using (var smtp = new SmtpClient("127.0.0.1", App.SmtpPort) { DeliveryMethod = SmtpDeliveryMethod.Network })
        using (var msg = new MailMessage("Dana Kim <dana@work.test>", "you@work.test", subject, "Notes from today attached."))
        {
            var notes = "Meeting notes\r\n\r\n1. Ship the Windows app\r\n2. App Lock with Windows Hello\r\n3. Preview handlers for attachments\r\n";
            msg.Attachments.Add(new Attachment(new MemoryStream(Encoding.UTF8.GetBytes(notes)), "Meeting-notes.txt", "text/plain"));
            smtp.Send(msg);
        }
        using var app = new App("light");
        FirstRow(app);
        App.Keys(VirtualKeyShort.F5);
        WaitUntil(() =>
        {
            App.Keys(VirtualKeyShort.F5);
            App.Wait(1500);
            return app.TryFindText(subject, app.Find("ThreadList"), seconds: 2) is not null;
        }, 90, "the new message");
        app.TryFindText(subject, app.Find("ThreadList"))!.Click();
        var files = app.Find("Attachments", seconds: 20);
        var from = App.LogText().Length;
        WaitUntil(() => files.FindAllChildren(app.By.ByControlType(ControlType.ListItem)).Length == 1, 15, "the attachment");
        files.FindAllChildren(app.By.ByControlType(ControlType.ListItem)).First().Click();
        var w = app.FindWindowWhere(x => (x.Title ?? "").StartsWith("Meeting-notes.txt"), 30);
        Console.WriteLine("3c: " + App.WaitForLog("shell preview:", from, 20));
        App.Wait(2500);
        app.Shot("3c-shell-preview-txt", w);
        w.Close();
    }

    [Fact]
    public void Desktop_HiddenFromScreenshots()
    {
        Skip();
        using var app = new App("light", open: "settings:security");
        var w = SettingsWindow(app);
        w.SetForeground();
        var t = app.Find("security-hide-capture", root: w, seconds: 60);
        var from = App.LogText().Length;
        try
        {
            if (!IsOn(t)) Toggle(t);
            App.WaitForLog("guard: screen capture excluded", from, 10);
            app.Window.SetForeground();
            App.Wait(1500);
            // Black where Postern's windows are.
            Capture.Screen().ToFile(Path.Combine(App.Shots, "3c-hidden-from-capture.png"));
        }
        finally
        {
            w.SetForeground();
            if (IsOn(t)) Toggle(t);
            App.Wait(800);
        }
        Capture.Screen().ToFile(Path.Combine(App.Shots, "3c-capture-allowed-again.png"));
    }

    [Fact]
    public void Desktop_GlobalNewMessageShortcut()
    {
        Skip();
        using var app = new App("light", open: "settings:notifications");
        var w = SettingsWindow(app);
        w.SetForeground();
        var t = app.Find("desktop-quick-compose", root: w, seconds: 60);
        var from = App.LogText().Length;
        try
        {
            if (IsOn(t)) { Toggle(t); App.Wait(800); from = App.LogText().Length; }
            Toggle(t);
            var line = App.WaitForLog("guard: shortcut", from, 10);
            Console.WriteLine("3c: " + line);
            if (line.Contains("taken")) return; // another app on the test machine holds Win+Alt+N
            app.Window.Patterns.Window.Pattern.SetWindowVisualState(WindowVisualState.Minimized);
            w.Patterns.Window.Pattern.SetWindowVisualState(WindowVisualState.Minimized);
            App.Wait(800);
            App.Keys(VirtualKeyShort.LWIN, VirtualKeyShort.ALT, VirtualKeyShort.KEY_N);
            App.WaitForLog("guard: shortcut pressed", from, 10);
            var compose = app.FindWindowWhere(x => (x.Title ?? "").Contains("New message") || (x.Title ?? "").Contains("Neue"), 30);
            App.Wait(1500);
            app.Shot("3c-shortcut-compose", compose);
            compose.Close();
        }
        finally
        {
            w.Patterns.Window.Pattern.SetWindowVisualState(WindowVisualState.Normal);
            w.SetForeground();
            if (IsOn(t)) Toggle(t);
            App.Wait(800);
        }
    }

    /// <summary>
    /// Ctrl+K needs the focus in the app window: give it the focus first, and press again once if
    /// the keys arrived before the window took it (the first run after a theme change).
    /// </summary>
    private static void OpenPalette(App app)
    {
        for (var attempt = 0; attempt < 3; attempt++)
        {
            app.Window.SetForeground();
            app.Window.Focus();
            App.Wait(600);
            App.Keys(VirtualKeyShort.CONTROL, VirtualKeyShort.KEY_K);
            if (app.TryFind("PaletteBox", seconds: 4) is not null) return;
        }
        app.Find("PaletteBox", seconds: 10);
    }

    [Theory]
    [InlineData("light", "en")]
    [InlineData("dark", "de")]
    public void Desktop_AppLock(string theme, string lang)
    {
        Skip();
        SetDevice(new JsonObject { ["appLock"] = true });
        try
        {
            using var app = new App(theme, lang: lang);
            var from = 0;
            if (app.TryFind("AppLockTitle", seconds: 8) is not null)
            {
                // App Lock was on at the last start: locked before anything shows.
                Console.WriteLine("3c: " + App.WaitForLog("app lock: locked (start)", from, 10));
                Assert.Null(app.TryFind("ThreadList", seconds: 1));
                App.Wait(1500);
                app.Shot($"3c-app-locked-at-start-{lang}");
                // Turned off elsewhere (the Hub): unlocked. Then on again for the rest.
                from = App.LogText().Length;
                SetDevice(new JsonObject { ["appLock"] = false });
                App.WaitForLog("app lock: off", from, 30);
                SetDevice(new JsonObject { ["appLock"] = true });
                App.WaitForLog("app lock: on", from, 30);
            }
            FirstRow(app);
            app.Window.SetForeground();
            App.Wait(800);
            from = App.LogText().Length;
            OpenPalette(app);
            App.Wait(500);
            App.Type(lang == "de" ? "Postern sperren" : "Lock Postern");
            App.Wait(700);
            App.Keys(VirtualKeyShort.RETURN);
            app.Find("AppLockTitle", seconds: 10);
            App.WaitForLog("app lock: locked (asked)", from, 10);
            Assert.Null(app.TryFind("ThreadList", seconds: 1));
            App.Wait(800);
            app.Shot($"3c-app-locked-{lang}");
            // Unlock asks Windows Hello (another process): look at it, then cancel.
            app.Find("AppLockUnlock").Click();
            App.Wait(2500);
            Capture.Screen().ToFile(Path.Combine(App.Shots, $"3c-windows-hello-{lang}-{theme}.png"));
            var said = App.WaitForLog("app lock: Windows Hello said", from, 60);
            Console.WriteLine("3c: " + said);
            if (said.Contains("DeviceNotPresent") || said.Contains("NotConfiguredForUser"))
            {
                // No Windows Hello on this machine: unlocking can't be refused for good.
                app.Find("ThreadList", seconds: 20);
            }
            else
            {
                App.Keys(VirtualKeyShort.ESCAPE);
                App.Wait(1500);
                app.Find("AppLockTitle", seconds: 5);
            }
            Console.WriteLine("3c: " + string.Join(" | ", App.LogText()[from..].Split('\n').Where(l => l.Contains("app lock") || l.Contains("jump list") || l.Contains("guard:"))));
        }
        finally
        {
            SetDevice(new JsonObject { ["appLock"] = false });
        }
    }

    private static AutomationElement WaitFor(Func<AutomationElement?> find, double seconds, string what)
    {
        var deadline = DateTime.UtcNow.AddSeconds(seconds);
        while (DateTime.UtcNow < deadline)
        {
            if (find() is { } e) return e;
            Thread.Sleep(250);
        }
        throw new TimeoutException("timed out waiting for " + what);
    }
}
