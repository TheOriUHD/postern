using System.Net.Http.Headers;
using System.Text;
using System.Text.Json.Nodes;
using FlaUI.Core.AutomationElements;
using FlaUI.Core.Capturing;
using FlaUI.Core.Definitions;
using FlaUI.Core.Input;
using FlaUI.Core.Tools;
using FlaUI.Core.WindowsAPI;
using Microsoft.Win32;

namespace Postern.UiTests;

/// <summary>
/// Windows integration and reading behaviour against the dev Hub: the reading pane at the bottom
/// and off, swiping a row, search suggestions, the attachment list (open and save all), a Windows
/// notification for new mail, the mailto: registration under test names and a mailto: link handed
/// to the running Postern. Settings changed here are put back at the end of each test.
/// </summary>
public partial class IntegrationTests
{
    private static void Skip() => Assert.SkipUnless(App.Configured, "POSTERN_UI_EXE not set (run through scripts/dev-hub.ps1 -UiTest)");

    // ───────────────────────────────────────────── helpers ──

    private static HttpClient Hub()
    {
        var http = new HttpClient { BaseAddress = new Uri(Environment.GetEnvironmentVariable("POSTERN_UI_HUB")!), Timeout = TimeSpan.FromSeconds(30) };
        var token = File.ReadAllText(Environment.GetEnvironmentVariable("POSTERN_UI_TOKEN_FILE")!).Trim();
        http.DefaultRequestHeaders.Authorization = new AuthenticationHeaderValue("Bearer", token);
        http.DefaultRequestHeaders.TryAddWithoutValidation("X-MC-Client", "desktop");
        return http;
    }

    /// <summary>Changes account settings on the dev Hub (as the settings window does) before the app starts.</summary>
    private static void SetAccount(JsonObject account)
    {
        using var http = Hub();
        var body = new JsonObject { ["account"] = account };
        var req = new HttpRequestMessage(HttpMethod.Patch, "/api/v1/settings") { Content = new StringContent(body.ToJsonString(), Encoding.UTF8, "application/json") };
        var r = http.Send(req);
        Assert.True(r.IsSuccessStatusCode, "PATCH /api/v1/settings: " + (int)r.StatusCode);
    }

    private static AutomationElement FirstRow(App app)
    {
        var list = app.Find("ThreadList", seconds: 120);
        return Retry.WhileNull(() => list.FindFirstChild(app.Conversation), TimeSpan.FromSeconds(60)).Result
            ?? throw new InvalidOperationException("no conversations in the list");
    }

    private static void WaitUntil(Func<bool> ok, double seconds, string what)
    {
        var deadline = DateTime.UtcNow.AddSeconds(seconds);
        while (DateTime.UtcNow < deadline)
        {
            try
            {
                if (ok()) return;
            }
            catch (Exception)
            {
                // element gone for a moment
            }
            Thread.Sleep(300);
        }
        throw new TimeoutException("timed out waiting for " + what);
    }

    private static bool Shown(AutomationElement? e) => e is not null && !e.Properties.IsOffscreen.ValueOrDefault && e.BoundingRectangle.Width > 0;

    /// <summary>The text in the title bar search box (an AutoSuggestBox: its inner TextBox has the value).</summary>
    private static string SearchText(AutomationElement box) =>
        box.Patterns.Value.PatternOrDefault?.Value.ValueOrDefault
        ?? box.FindFirstDescendant(c => c.ByControlType(FlaUI.Core.Definitions.ControlType.Edit))?.Patterns.Value.PatternOrDefault?.Value.ValueOrDefault
        ?? "";

    /// <summary>Types a search, presses Enter and opens the first result.</summary>
    private static void SearchAndOpen(App app, string query)
    {
        var box = app.Find("SearchBox", seconds: 60);
        // The first test of a run can click before the window is in front, and the typing is lost;
        // type again (as a person would) until the query is in the box.
        for (var i = 0; i < 3; i++)
        {
            // The text field itself: the box's group can span its suggestion list.
            (box.FindFirstDescendant(c => c.ByControlType(FlaUI.Core.Definitions.ControlType.Edit)) ?? box).Click();
            App.Wait(300);
            App.Keys(VirtualKeyShort.CONTROL, VirtualKeyShort.KEY_A);
            App.Type(query);
            App.Wait(400);
            if (SearchText(box) == query) break;
            app.Window.SetForeground();
        }
        Assert.Equal(query, SearchText(box));
        App.Keys(VirtualKeyShort.RETURN);
        app.Find("ListTitle");
        WaitUntil(() => app.TryFindText(query.Split(' ')[0], app.Find("ThreadList"), seconds: 1) is not null, 30, "search results for " + query);
        App.Wait(800);
        FirstRow(app).Click();
        app.Find("ReaderSubject");
    }

    /// <summary>Items in the search box's suggestion list (the popup can live outside the window).</summary>
    private static List<string> Suggestions(App app)
    {
        var list = app.Window.FindFirstDescendant(app.By.ByAutomationId("SuggestionsList"))
            ?? app.Automation.GetDesktop().FindFirstDescendant(app.By.ByAutomationId("SuggestionsList"));
        if (list is null) return [];
        return list.FindAllChildren(app.By.ByControlType(ControlType.ListItem)).Select(i => i.Properties.Name.ValueOrDefault ?? "").ToList();
    }

    // ───────────────────────────────────────────── reading pane ──

    [Theory]
    [InlineData("bottom", "light")]
    [InlineData("bottom", "dark")]
    [InlineData("off", "light")]
    [InlineData("off", "dark")]
    public void ReadingPane_BottomAndOff(string mode, string theme)
    {
        Skip();
        SetAccount(new JsonObject { ["readingPane"] = mode });
        try
        {
            var from = App.LogText().Length;
            using var app = new App(theme);
            FirstRow(app);
            App.WaitForLog("reading pane: " + mode, from, 30);
            var list = app.Find("ThreadList");
            if (mode == "bottom")
            {
                FirstRow(app).Click();
                var subject = app.Find("ReaderSubject");
                App.Wait(1500);
                // The conversation is under the list, and as wide.
                Assert.True(subject.BoundingRectangle.Top > list.BoundingRectangle.Bottom - 4, $"reader at {subject.BoundingRectangle}, list at {list.BoundingRectangle}");
                app.Shot("reading-pane-bottom");
            }
            else
            {
                // The list alone, full width; opening a conversation replaces it, Back brings it back.
                Assert.False(Shown(app.TryFind("ReaderSubject", seconds: 1)), "no reader next to the list");
                app.Shot("reading-pane-off-list");
                FirstRow(app).Click();
                app.Find("ReaderSubject");
                var back = app.Find("ReaderBack");
                WaitUntil(() => !Shown(app.TryFind("ThreadList", seconds: 1)), 10, "the list to step aside");
                App.Wait(1200);
                app.Shot("reading-pane-off-reader");
                back.Click();
                WaitUntil(() => Shown(app.TryFind("ThreadList", seconds: 1)), 10, "the list to come back");
            }
        }
        finally
        {
            SetAccount(new JsonObject { ["readingPane"] = "right" });
        }
    }

    // ───────────────────────────────────────────── swipe ──

    /// <summary>
    /// Rows swipe with the configured actions. Touch is injected (SwipeControl ignores the mouse);
    /// "read" toggles, so swiping twice leaves the conversation as it was.
    /// </summary>
    [Fact]
    public void Swipe_RunsTheConfiguredAction()
    {
        Skip();
        SetAccount(new JsonObject { ["swipeLeft"] = "archive", ["swipeRight"] = "read" });
        var from = App.LogText().Length;
        using var app = new App("light");
        var row = FirstRow(app);
        App.WaitForLog("swipe: left=archive right=read", from, 30);
        var r = row.BoundingRectangle;
        var y = r.Top + r.Height / 2;
        for (var i = 0; i < 2; i++)
        {
            var before = App.LogText().Length;
            Touch.Drag(TimeSpan.FromMilliseconds(500), new System.Drawing.Point(r.Left + 30, y), new System.Drawing.Point(r.Right - 20, y));
            App.WaitForLog("swipe: read on a conversation", before, 15);
            App.Wait(1200);
        }
        app.Shot("swipe-after");
    }

    // ───────────────────────────────────────────── search ──

    [Theory]
    [InlineData("light")]
    [InlineData("dark")]
    public void Search_SuggestsOperatorsAndContacts(string theme)
    {
        Skip();
        using var app = new App(theme);
        FirstRow(app);
        var box = app.Find("SearchBox", seconds: 60);
        box.Click();
        App.Wait(300);
        // Operators complete by prefix at once.
        App.Type("fr");
        WaitUntil(() => Suggestions(app).Any(s => s.StartsWith("from:", StringComparison.Ordinal)), 10, "the from: operator suggestion");
        // Picking it puts it in the box and keeps the box open for the value.
        App.Keys(VirtualKeyShort.BACK);
        App.Keys(VirtualKeyShort.BACK);
        var from = App.LogText().Length;
        App.Type("from:sam");
        App.WaitForLog("search: ", from, 15);
        WaitUntil(() => Suggestions(app).Any(s => s.Contains("Sam", StringComparison.OrdinalIgnoreCase)), 15, "a contact suggestion for sam (have: " + string.Join(", ", Suggestions(app)) + ")");
        App.Wait(600);
        Capture.Screen().ToFile(Path.Combine(App.Shots, $"search-suggestions-{theme}.png"));
        // Enter (no suggestion picked) searches for what is typed.
        from = App.LogText().Length;
        App.Keys(VirtualKeyShort.RETURN);
        App.WaitForLog("search: submitted", from, 10);
        WaitUntil(() => app.TryFindText("Offsite", app.Find("ThreadList"), seconds: 1) is not null, 30, "Sam's conversation in the results");
        app.Shot("search-results");
    }

    // ───────────────────────────────────────────── attachments ──

    [Theory]
    [InlineData("light")]
    [InlineData("dark")]
    public void Attachments_ThumbnailsPreviewOpenAndSaveAll(string theme)
    {
        Skip();
        using var app = new App(theme);
        FirstRow(app);
        SearchAndOpen(app, "Photos from the trip");
        // The photos are on the first message of the conversation.
        var from = App.LogText().Length;
        if (!Shown(app.TryFind("AttachmentThumbs", seconds: 3)))
        {
            var messages = app.Find("MessageList");
            messages.FindAllChildren(app.By.ByControlType(ControlType.ListItem)).First().Click();
        }
        // Pictures show as thumbnails (GET /attachments/{id}?thumb=px, the size for this screen's scale).
        var list = app.Find("AttachmentThumbs");
        WaitUntil(() => list.FindAllChildren(app.By.ByControlType(ControlType.ListItem)).Length == 2, 20, "two thumbnails");
        var names = list.FindAllChildren(app.By.ByControlType(ControlType.ListItem)).Select(i => i.Properties.Name.ValueOrDefault ?? "").ToList();
        Assert.Contains("Preview beach.png", names);
        Assert.Contains("Preview sunset.png", names);
        Assert.StartsWith("2 attachments", app.Find("AttachmentsTitle").Properties.Name.ValueOrDefault);
        Assert.Matches(@"thumb \.png (64|128|256|512|1024)px", App.WaitForLog("attachment: thumb .png", from, 20));
        App.Wait(1200);
        app.Shot("attachments");

        // A click previews the picture: its name and size, Open, Download and Close.
        from = App.LogText().Length;
        list.FindAllChildren(app.By.ByControlType(ControlType.ListItem)).First(i => i.Properties.Name.ValueOrDefault == "Preview beach.png").Click();
        Assert.Equal("beach.png", app.Find("PreviewTitle", seconds: 15).Properties.Name.ValueOrDefault);
        app.Find("PreviewImage", seconds: 20);
        Assert.Contains("shown", App.WaitForLog("attachment: preview .png shown", from, 20));
        Assert.Equal("Download beach.png", app.Find("PreviewDownload").Properties.Name.ValueOrDefault);
        Assert.Equal("Open beach.png", app.Find("PreviewOpen").Properties.Name.ValueOrDefault);
        App.Wait(800);
        app.Shot("attachment-preview");

        if (theme != "light")
        {
            app.Click("PreviewClose");
            WaitUntil(() => !Shown(app.TryFind("PreviewTitle", seconds: 0.5)), 10, "the preview to close");
            PreviewPdfAndFailure(app);
            return;
        }

        app.Click("PreviewClose");
        WaitUntil(() => !Shown(app.TryFind("PreviewTitle", seconds: 0.5)), 10, "the preview to close");
        PreviewPdfAndFailure(app);
        App.Wait(800);
        SearchAndOpen(app, "Photos from the trip");
        if (!Shown(app.TryFind("AttachmentThumbs", seconds: 3)))
            app.Find("MessageList").FindAllChildren(app.By.ByControlType(ControlType.ListItem)).First().Click();
        list = app.Find("AttachmentThumbs");
        WaitUntil(() => list.FindAllChildren(app.By.ByControlType(ControlType.ListItem)).Length == 2, 20, "two thumbnails again");
        list.FindAllChildren(app.By.ByControlType(ControlType.ListItem)).First(i => i.Properties.Name.ValueOrDefault == "Preview beach.png").Click();
        app.Find("PreviewImage", seconds: 20);

        // Open: the file is fetched to the cache and handed to Windows.
        from = App.LogText().Length;
        app.Click("PreviewOpen");
        Assert.Contains("-> True", App.WaitForLog("attachment: open .png", from, 30));
        App.Wait(2500);
        Capture.Screen().ToFile(Path.Combine(App.Shots, "attachment-opened.png"));
        // Close the viewer Windows opened (Paint or Photos), found by the file's name in its title.
        var viewer = app.Automation.GetDesktop().FindFirstChild(app.By.ByControlType(ControlType.Window)
            .And(app.By.ByName("beach", PropertyConditionFlags.MatchSubstring)));
        if (viewer is not null && viewer.Properties.ProcessId.ValueOrDefault != app.ProcessId) viewer.AsWindow().Close();
        app.Window.SetForeground();
        app.Click("PreviewClose");
        WaitUntil(() => !Shown(app.TryFind("PreviewTitle", seconds: 0.5)), 10, "the preview to close");

        // Save all: pick a fresh folder in the folder dialog (typed into its name box).
        var dir = Path.Combine(Path.GetTempPath(), "postern-ui-save-" + Guid.NewGuid().ToString("N")[..8]);
        Directory.CreateDirectory(dir);
        try
        {
            from = App.LogText().Length;
            app.Click("SaveAllAttachments");
            // The folder dialog (a classic #32770 window; UI Automation puts it under its owner).
            AutomationElement? Dialog() =>
                app.Window.FindFirstChild(app.By.ByClassName("#32770"))
                ?? app.Automation.GetDesktop().FindFirstChild(app.By.ByClassName("#32770").And(app.By.ByProcessId(app.ProcessId)));
            var dialog = Retry.WhileNull(Dialog, TimeSpan.FromSeconds(20), TimeSpan.FromMilliseconds(250)).Result;
            if (dialog is null)
            {
                Capture.Screen().ToFile(Path.Combine(App.Shots, "failure-folder-dialog.png"));
                throw new InvalidOperationException("the folder dialog did not open");
            }
            App.Wait(800);
            App.Type(dir);
            App.Keys(VirtualKeyShort.RETURN);
            App.Wait(1200);
            // Enter on a typed path opens that folder; the dialog's OK button (id 1, "Select Folder") picks it.
            var ok = Retry.WhileNull(() => Dialog()?.FindFirstDescendant(app.By.ByAutomationId("1").And(app.By.ByControlType(ControlType.Button))), TimeSpan.FromSeconds(3)).Result;
            (ok ?? Dialog()?.FindFirstDescendant(app.By.ByName("Select Folder")))?.Click();
            var line = App.WaitForLog("attachments: saved", from, 30);
            Assert.Contains("saved 2 of 2", line);
            Assert.True(File.Exists(Path.Combine(dir, "beach.png")) && File.Exists(Path.Combine(dir, "sunset.png")), "both photos saved in " + dir);
        }
        finally
        {
            try { Directory.Delete(dir, recursive: true); } catch (IOException) { }
        }
    }

    /// <summary>
    /// A PDF previews as its pages (the seeded invoice); a picture that can't be shown (Debug hook
    /// dev-reading.txt "preview fail") says "This file can't be shown here. Download it to open it."
    /// </summary>
    private static void PreviewPdfAndFailure(App app)
    {
        var hook = Path.Combine(Path.GetDirectoryName(App.EngineFile)!, "dev-reading.txt");
        try
        {
            App.Wait(800); // the closing preview lets go of the keyboard
            SearchAndOpen(app, "Invoice #2026-117");
            if (!Shown(app.TryFind("Attachments", seconds: 3)))
                app.Find("MessageList").FindAllChildren(app.By.ByControlType(ControlType.ListItem)).First().Click();
            var files = app.Find("Attachments", seconds: 15);
            var from = App.LogText().Length;
            WaitUntil(() => files.FindAllChildren(app.By.ByControlType(ControlType.ListItem)).Length == 1, 15, "the invoice");
            files.FindAllChildren(app.By.ByControlType(ControlType.ListItem)).First().Click();
            Assert.Equal("Invoice-2026-117.pdf", app.Find("PreviewTitle", seconds: 15).Properties.Name.ValueOrDefault);
            app.Find("PreviewPdf", seconds: 20);
            Assert.Contains("pages", App.WaitForLog("attachment: preview .pdf shown", from, 20));
            App.Wait(800);
            app.Shot("attachment-preview-pdf");
            app.Click("PreviewClose");
            WaitUntil(() => !Shown(app.TryFind("PreviewTitle", seconds: 0.5)), 10, "the preview to close");

            File.WriteAllText(hook, "preview fail");
            App.Wait(800);
            SearchAndOpen(app, "Photos from the trip");
            if (!Shown(app.TryFind("AttachmentThumbs", seconds: 3)))
                app.Find("MessageList").FindAllChildren(app.By.ByControlType(ControlType.ListItem)).First().Click();
            var thumbs = app.Find("AttachmentThumbs", seconds: 15);
            WaitUntil(() => thumbs.FindAllChildren(app.By.ByControlType(ControlType.ListItem)).Length == 2, 15, "the thumbnails");
            thumbs.FindAllChildren(app.By.ByControlType(ControlType.ListItem)).First(i => i.Properties.Name.ValueOrDefault == "Preview sunset.png").Click();
            Assert.Equal("This file can't be shown here. Download it to open it.", app.Find("PreviewFailed", seconds: 15).Properties.Name.ValueOrDefault);
            App.Wait(500);
            app.Shot("attachment-preview-failed");
            app.Click("PreviewClose");
            WaitUntil(() => !Shown(app.TryFind("PreviewTitle", seconds: 0.5)), 10, "the preview to close");
        }
        finally
        {
            File.Delete(hook);
        }
    }

    // ───────────────────────────────────────────── notifications ──

    /// <summary>
    /// New mail while the window is minimized: a Windows notification. The toast itself belongs to
    /// the shell, so the check is the app's log plus a screenshot of the screen.
    /// </summary>
    [Fact]
    public async Task NewMail_WhileAway_RaisesAWindowsNotification()
    {
        Skip();
        using var app = new App("light");
        FirstRow(app);
        App.Wait(2000);
        app.Window.Patterns.Window.Pattern.SetWindowVisualState(WindowVisualState.Minimized);
        App.Wait(1000);
        var from = App.LogText().Length;
        var subject = $"Toast UI test {DateTime.Now:HHmmss}";
        using (var http = new HttpClient())
        {
            var body = new JsonObject
            {
                ["from"] = "Sam Chen <sam.chen@work.test>",
                ["to"] = new JsonArray("you@work.test"),
                ["subject"] = subject,
                ["text"] = "Are we still on for the dry run? This message checks Postern's Windows notification.",
            };
            var r = await http.PostAsync(App.DevMail + "/send", new StringContent(body.ToJsonString(), Encoding.UTF8, "application/json"));
            Assert.True(r.IsSuccessStatusCode, "devmail /send: " + (int)r.StatusCode);
        }
        var notify = App.WaitForLog("notify: mail", from, 120);
        Assert.Contains("-> System", notify);
        Assert.Contains("buttons=", App.WaitForLog("notification: shown mail", from, 10));
        App.Wait(1500);
        Capture.Screen().ToFile(Path.Combine(App.Shots, "notification-toast.png"));
        app.Window.Patterns.Window.Pattern.SetWindowVisualState(WindowVisualState.Normal);
    }

    // ───────────────────────────────────────────── mailto ──

    private const string TestClass = @"Software\Classes\Postern.Test.mailto";
    private const string TestCaps = @"Software\Postern.Test";

    private static void RemoveTestRegistration()
    {
        Registry.CurrentUser.DeleteSubKeyTree(TestClass, throwOnMissingSubKey: false);
        Registry.CurrentUser.DeleteSubKeyTree(TestCaps, throwOnMissingSubKey: false);
        using var apps = Registry.CurrentUser.OpenSubKey(@"Software\RegisteredApplications", writable: true);
        apps?.DeleteValue("Postern.Test", throwOnMissingValue: false);
    }

    /// <summary>
    /// --register-test registers Postern as a mail app under test names only (Postern.Test…), and
    /// a mailto: link started as a second Postern is handed to the running one, which opens a
    /// compose window with the address and subject filled in. The test names are removed after.
    /// </summary>
    [Fact]
    public void Mailto_IsRegisteredAndOpensCompose()
    {
        Skip();
        RemoveTestRegistration();
        try
        {
            var from = App.LogText().Length;
            using var app = new App("light", extra: ["--register-test"]);
            FirstRow(app);
            Assert.Contains("Postern.Test.mailto", App.WaitForLog("registration: mailto handler", from, 30));
            using (var cmd = Registry.CurrentUser.OpenSubKey(TestClass + @"\shell\open\command"))
            {
                Assert.NotNull(cmd);
                var value = cmd!.GetValue("") as string ?? "";
                Assert.Contains(Path.GetFileName(App.Exe!), value, StringComparison.OrdinalIgnoreCase);
                Assert.EndsWith("\"%1\"", value);
            }
            using (var caps = Registry.CurrentUser.OpenSubKey(TestCaps + @"\Capabilities\URLAssociations"))
                Assert.Equal("Postern.Test.mailto", caps?.GetValue("mailto"));
            using (var apps = Registry.CurrentUser.OpenSubKey(@"Software\RegisteredApplications"))
                Assert.Equal(TestCaps + @"\Capabilities", apps?.GetValue("Postern.Test"));

            // A second start with a mailto: link (as Windows starts the handler) hands it over.
            var subject = $"From a link {DateTime.Now:HHmmss}";
            from = App.LogText().Length;
            var second = System.Diagnostics.Process.Start(new System.Diagnostics.ProcessStartInfo(App.Exe!, $"\"mailto:anna@example.com?subject={Uri.EscapeDataString(subject)}\"") { UseShellExecute = false });
            Assert.True(second!.WaitForExit(20000), "the second Postern exits after handing over");
            App.WaitForLog("second start", from, 10);
            var w = app.FindWindow(subject, 30);
            var chip = app.Find("ComposeToChip", root: w, seconds: 30);
            Assert.Equal("anna@example.com", chip.Properties.Name.ValueOrDefault);
            App.Wait(1000);
            app.Shot("mailto-compose", w);
            app.Find("ComposeDiscard", root: w).Click();
            // The filled-in address makes it a draft, so Postern asks first.
            app.TryFind("Discard", byName: true, root: w, seconds: 5)?.Click();
            WaitUntil(() => !app.WindowTitles().Any(t => t.StartsWith(subject, StringComparison.Ordinal)), 20, "the compose window to close");
        }
        finally
        {
            RemoveTestRegistration();
        }
    }
}
