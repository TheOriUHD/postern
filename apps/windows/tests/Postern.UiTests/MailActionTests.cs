using System.Drawing;
using System.Net.Http.Headers;
using System.Text;
using System.Text.Json.Nodes;
using FlaUI.Core.AutomationElements;
using FlaUI.Core.Definitions;
using FlaUI.Core.Input;
using FlaUI.Core.Tools;
using FlaUI.Core.WindowsAPI;

namespace Postern.UiTests;

/// <summary>
/// The main window's mail actions against the dev Hub: the reading pane's command bar and the row
/// context menu (archive with Undo / Ctrl+Z, trash, spam, read state, star, pin, mute, snooze with
/// a preset and the date picker, follow-up, move, tags with a new tag), multi-select with the bulk
/// bar, the keyboard shortcuts of apps/web/src/lib/shortcuts.ts, the palette and shortcut help,
/// Drafts and Scheduled, dragging conversations onto the navigation, the message menu, the
/// Screener and a calendar invite. Plus a screenshot sweep of these surfaces in light and dark.
///
/// Each test puts its own conversations into you@work.test through devmail's control port
/// (POST /send), with a unique stamp in the subject, so it never depends on (or disturbs) the
/// seeded mail; devmail is in memory and starts fresh with every dev-hub.ps1 run. Settings, tags,
/// drafts and scheduled sends the tests create on the Hub are removed again.
/// </summary>
public partial class MailActionTests
{
    private const string Me = "you@work.test";
    private const string Sender = "Tess Tester <tess@acme-test.example>";

    private static void Skip() => Assert.SkipUnless(App.Configured, "POSTERN_UI_EXE not set (run through scripts/dev-hub.ps1 -UiTest)");

    private static string Stamp() => DateTime.Now.ToString("HHmmss") + Random.Shared.Next(10, 99);

    // ───────────────────────────────────────────── Hub and devmail ──

    private static HttpClient Hub()
    {
        var http = new HttpClient { BaseAddress = new Uri(Environment.GetEnvironmentVariable("POSTERN_UI_HUB")!), Timeout = TimeSpan.FromSeconds(30) };
        var token = File.ReadAllText(Environment.GetEnvironmentVariable("POSTERN_UI_TOKEN_FILE")!).Trim();
        http.DefaultRequestHeaders.Authorization = new AuthenticationHeaderValue("Bearer", token);
        http.DefaultRequestHeaders.TryAddWithoutValidation("X-MC-Client", "desktop");
        return http;
    }

    /// <summary>The running app's engine (its own state; the Hub learns about IMAP changes later), null when no app runs.</summary>
    private static HttpClient? Engine()
    {
        if (!_useEngine || !File.Exists(App.EngineFile)) return null;
        var o = JsonNode.Parse(File.ReadAllText(App.EngineFile))!;
        var http = new HttpClient { BaseAddress = new Uri((string)o["url"]!), Timeout = TimeSpan.FromSeconds(30) };
        http.DefaultRequestHeaders.Authorization = new AuthenticationHeaderValue("Bearer", (string)o["token"]!);
        http.DefaultRequestHeaders.TryAddWithoutValidation("X-MC-Client", "desktop");
        return http;
    }

    private static bool _useEngine;

    /// <summary>Starts the app and waits until its engine is up (reads go to it from then on).</summary>
    private static App Launch(string theme)
    {
        var app = new App(theme);
        _current = app;
        WaitUntil(() => File.Exists(App.EngineFile), 60, "the app's engine");
        _useEngine = true;
        return app;
    }

    /// <summary>A request to the app's engine while the app runs, else to the dev Hub.</summary>
    private static JsonNode? Api(HttpMethod method, string path, JsonNode? body = null)
    {
        HttpResponseMessage Send(HttpClient http)
        {
            var req = new HttpRequestMessage(method, path);
            if (body is not null) req.Content = new StringContent(body.ToJsonString(), Encoding.UTF8, "application/json");
            return http.Send(req);
        }
        HttpResponseMessage r;
        using (var engine = Engine())
        {
            try
            {
                r = engine is null ? null! : Send(engine);
            }
            catch (HttpRequestException)
            {
                // the app (and its engine) has closed: ask the Hub
                _useEngine = false;
                r = null!;
            }
        }
        if (r is null)
        {
            using var hub = Hub();
            r = Send(hub);
        }
        var text = r.Content.ReadAsStringAsync().Result;
        Assert.True(r.IsSuccessStatusCode, $"{method} {path}: {(int)r.StatusCode} {text}");
        return text.Length == 0 ? null : JsonNode.Parse(text);
    }

    /// <summary>A new message to you@work.test through devmail (its SMTP delivery); returns its Message-ID.</summary>
    private static string Inject(string subject, string from = Sender, string? inReplyTo = null, string? text = null)
    {
        using var http = new HttpClient { BaseAddress = new Uri(App.DevMail), Timeout = TimeSpan.FromSeconds(20) };
        var body = new JsonObject
        {
            ["from"] = from,
            ["to"] = new JsonArray(Me),
            ["subject"] = subject,
            ["text"] = text ?? $"Hello,\n\nthis is “{subject}”, a message the Windows UI tests sent.\n\nTess",
        };
        if (inReplyTo is not null) body["inReplyTo"] = inReplyTo;
        var r = http.PostAsync("/send", new StringContent(body.ToJsonString(), Encoding.UTF8, "application/json")).Result;
        var answer = r.Content.ReadAsStringAsync().Result;
        Assert.True(r.IsSuccessStatusCode, "devmail /send: " + answer);
        return (string?)JsonNode.Parse(answer)?["messageId"] ?? "";
    }

    /// <summary>The conversation whose subject contains <paramref name="text"/>, wherever it is (All mail, Spam, Trash).</summary>
    private static JsonObject? Thread(string text)
    {
        foreach (var view in new[] { "all", "spam", "trash", "screener" })
        {
            var page = Api(HttpMethod.Get, $"/api/v1/threads?view={view}&limit=100");
            var t = (page?["threads"] as JsonArray ?? []).OfType<JsonObject>().FirstOrDefault(x => ((string?)x["subject"] ?? "").Contains(text, StringComparison.Ordinal));
            if (t is not null) return t;
        }
        return null;
    }

    private static bool InView(string view, string text) =>
        (Api(HttpMethod.Get, $"/api/v1/threads?view={view}&limit=100")?["threads"] as JsonArray ?? []).OfType<JsonObject>()
            .Any(x => ((string?)x["subject"] ?? "").Contains(text, StringComparison.Ordinal));

    private static JsonObject ThreadNow(string text) => Thread(text) ?? throw new InvalidOperationException("no conversation " + text);

    private static void Commands(params JsonObject[] commands)
    {
        foreach (var c in commands) c["id"] = Guid.NewGuid().ToString("N");
        Api(HttpMethod.Post, "/api/v1/commands", new JsonObject { ["commands"] = new JsonArray(commands.Select(c => (JsonNode)c).ToArray()) });
    }

    /// <summary>Puts the test's conversations out of the way (archived, unstarred, unpinned, not snoozed).</summary>
    private static void Cleanup(string stamp)
    {
        _useEngine = false;
        try
        {
            var ids = new JsonArray();
            foreach (var view in new[] { "all", "spam", "trash" })
            {
                var page = Api(HttpMethod.Get, $"/api/v1/threads?view={view}&limit=100");
                foreach (var t in (page?["threads"] as JsonArray ?? []).OfType<JsonObject>())
                    if (((string?)t["subject"] ?? "").Contains(stamp, StringComparison.Ordinal)) ids.Add((string?)t["id"]);
            }
            if (ids.Count == 0) return;
            JsonArray Ids() => JsonNode.Parse(ids.ToJsonString())!.AsArray();
            Commands(
                new JsonObject { ["type"] = "thread.flag", ["threadIds"] = Ids(), ["flagged"] = false },
                new JsonObject { ["type"] = "thread.pin", ["threadIds"] = Ids(), ["pinned"] = false },
                new JsonObject { ["type"] = "thread.followUp", ["threadIds"] = Ids(), ["at"] = null },
                new JsonObject { ["type"] = "thread.archive", ["threadIds"] = Ids() });
        }
        catch (Exception)
        {
            // best effort: devmail forgets these messages with the next run anyway
        }
    }

    private static JsonObject Settings() => Api(HttpMethod.Get, "/api/v1/settings")?["account"] as JsonObject ?? new JsonObject();

    private static void SetAccount(JsonObject account) => Api(HttpMethod.Patch, "/api/v1/settings", new JsonObject { ["account"] = account });

    private static void DeleteTag(string name)
    {
        var res = Api(HttpMethod.Get, "/api/v1/tags");
        var list = res as JsonArray ?? res?["tags"] as JsonArray ?? [];
        foreach (var t in list.OfType<JsonObject>().Where(t => (string?)t["name"] == name))
            Api(HttpMethod.Delete, "/api/v1/tags/" + (string?)t["id"]);
    }

    private static void DeleteDrafts(string stamp)
    {
        var res = Api(HttpMethod.Get, "/api/v1/drafts");
        foreach (var d in (res?["drafts"] as JsonArray ?? []).OfType<JsonObject>().Where(d => ((string?)d["subject"] ?? "").Contains(stamp, StringComparison.Ordinal)))
            Api(HttpMethod.Delete, "/api/v1/drafts/" + (string?)d["id"]);
    }

    private static List<JsonObject> Outbox(string stamp) =>
        ((Api(HttpMethod.Get, "/api/v1/outbox")?["items"] as JsonArray) ?? []).OfType<JsonObject>()
            .Where(o => ((string?)o["subject"] ?? "").Contains(stamp, StringComparison.Ordinal)).ToList();

    // ───────────────────────────────────────────── UI helpers ──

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
            System.Threading.Thread.Sleep(300);
        }
        string? shot = null, bar = null;
        try
        {
            if (_current is { } app)
            {
                shot = app.Shot("failure-timeout");
                bar = string.Join(", ", app.Window.FindFirstDescendant(app.By.ByAutomationId("ReaderBar"))?.FindAllDescendants()
                    .Select(e => e.Properties.AutomationId.ValueOrDefault + "=" + e.Properties.Name.ValueOrDefault).Where(x => x.Length > 1) ?? []);
            }
        }
        catch (Exception)
        {
            // the app is gone
        }
        throw new TimeoutException($"timed out waiting for {what} (screenshot {shot}; reader bar: {bar})");
    }

    private static App? _current;

    private static bool Shown(AutomationElement? e)
    {
        try
        {
            return e is not null && !e.Properties.IsOffscreen.ValueOrDefault && e.BoundingRectangle.Width > 0;
        }
        catch (Exception)
        {
            return false;
        }
    }

    private static string Name(AutomationElement e) => e.Properties.Name.ValueOrDefault ?? "";

    private static AutomationElement List(App app) => app.Find("ThreadList", seconds: 120);

    /// <summary>The row (its text) whose subject contains <paramref name="text"/>.</summary>
    private static AutomationElement? Row(App app, string text, double seconds = 1) => app.TryFindText(text, List(app), seconds);

    private static void WaitRow(App app, string text, bool present, double seconds = 30) =>
        WaitUntil(() => Shown(Row(app, text, 0.3)) == present, seconds, $"“{text}” to {(present ? "appear in" : "leave")} the list");

    /// <summary>Waits for a message devmail delivered, checking for new mail every few seconds.</summary>
    private static void WaitForMail(App app, string text, double seconds = 120)
    {
        List(app);
        var deadline = DateTime.UtcNow.AddSeconds(seconds);
        while (!Shown(Row(app, text, 2)))
        {
            if (DateTime.UtcNow > deadline) throw new TimeoutException($"“{text}” never arrived (screenshot {app.Shot("failure-mail")})");
            try
            {
                app.Click("RefreshButton");
            }
            catch (Exception)
            {
                // the header is replaced by the bulk bar for a moment
            }
            System.Threading.Thread.Sleep(2500);
        }
    }

    private static string? Subject(App app)
    {
        var s = app.TryFind("ReaderSubject", seconds: 0.5);
        return Shown(s) ? Name(s!) : null;
    }

    private static void WaitSubject(App app, Func<string?, bool> ok, string what, double seconds = 20) =>
        WaitUntil(() => ok(Subject(app)), seconds, $"the reading pane to show {what} (it shows “{Subject(app)}”)");

    private static void Open(App app, string text)
    {
        Row(app, text, 20)!.Click();
        WaitSubject(app, s => s?.Contains(text, StringComparison.Ordinal) == true, text);
        App.Wait(600);
    }

    /// <summary>Gives the list the keyboard focus without changing what is open (clicks the open row).</summary>
    private static void FocusList(App app)
    {
        var s = Subject(app);
        var row = s is null ? List(app).FindFirstChild(app.Conversation) : Row(app, s, 3);
        row!.Click();
        App.Wait(400);
    }

    /// <summary>The main window, then the app's other top-level windows and popups (menus are windowed popups).</summary>
    private static IEnumerable<AutomationElement> Roots(App app)
    {
        yield return app.Window;
        AutomationElement[] others;
        try
        {
            others = app.Automation.GetDesktop().FindAllChildren(app.By.ByProcessId(app.ProcessId));
        }
        catch (Exception)
        {
            others = [];
        }
        foreach (var w in others) yield return w;
    }

    private static AutomationElement? TryAnywhere(App app, Func<AutomationElement, AutomationElement?> find, double seconds) =>
        Retry.WhileNull(() =>
        {
            foreach (var r in Roots(app))
            {
                try
                {
                    if (find(r) is { } e && Shown(e)) return e;
                }
                catch (Exception)
                {
                    // a popup closed while we looked
                }
            }
            return null;
        }, TimeSpan.FromSeconds(seconds), TimeSpan.FromMilliseconds(250)).Result;

    /// <summary>A menu item or other element by AutomationId, in the window or one of its popups.</summary>
    private static AutomationElement Menu(App app, string id, double seconds = 10) =>
        TryAnywhere(app, r => r.FindFirstDescendant(app.By.ByAutomationId(id)), seconds)
        ?? throw new InvalidOperationException($"no {id} on screen (screenshot {app.Shot("failure-" + id)})");

    /// <summary>Clicks a reading pane command, from the command bar's "See more" menu when the pane is too narrow for it.</summary>
    private static void Bar(App app, string id)
    {
        var bar = app.Find("ReaderBar");
        // ReaderMore: the bar's own "See more" (the rest of the conversation menu).
        if (id == "ReaderMore") id = "MoreButton";
        var b = bar.FindFirstDescendant(app.By.ByAutomationId(id));
        if (!Shown(b))
        {
            bar.FindFirstDescendant(app.By.ByAutomationId("MoreButton"))!.Click();
            App.Wait(600);
            b = Menu(app, id);
        }
        b!.Click();
        App.Wait(500);
    }

    /// <summary>A reading pane command's label, looked up in "See more" when it overflowed.</summary>
    private static string BarLabel(App app, string id)
    {
        var bar = app.Find("ReaderBar");
        var b = bar.FindFirstDescendant(app.By.ByAutomationId(id));
        if (Shown(b)) return Name(b!);
        bar.FindFirstDescendant(app.By.ByAutomationId("MoreButton"))!.Click();
        App.Wait(600);
        var name = Name(Menu(app, id));
        App.Keys(VirtualKeyShort.ESCAPE);
        App.Wait(400);
        if (Shown(TryAnywhere(app, r => r.FindFirstDescendant(app.By.ByAutomationId("OverflowPopup")), 0.5)))
        {
            // Esc went elsewhere: a click on the subject dismisses the menu.
            app.Find("ReaderSubject").Click();
            App.Wait(400);
        }
        return name;
    }

    private static void ClickPath(App app, params string[] ids)
    {
        foreach (var id in ids)
        {
            Menu(app, id).Click();
            App.Wait(500);
        }
    }

    /// <summary>A menu item by its text (Move to: folder names), among items whose AutomationId starts with <paramref name="idPrefix"/>.</summary>
    private static AutomationElement MenuByName(App app, string idPrefix, string name, double seconds = 10) =>
        TryAnywhere(app, r => r.FindAllDescendants(app.By.ByControlType(ControlType.MenuItem))
            .FirstOrDefault(e => (e.Properties.AutomationId.ValueOrDefault ?? "").StartsWith(idPrefix, StringComparison.Ordinal) && Name(e) == name), seconds)
        ?? throw new InvalidOperationException($"no menu item {name} (screenshot {app.Shot("failure-menu-" + name)})");

    /// <summary>A menu item (a submenu too) by its text.</summary>
    private static AutomationElement MenuByText(App app, string name, double seconds = 10) =>
        TryAnywhere(app, r => r.FindAllDescendants(app.By.ByControlType(ControlType.MenuItem)).FirstOrDefault(e => Name(e) == name), seconds)
        ?? throw new InvalidOperationException($"no menu item {name} (screenshot {app.Shot("failure-menu-" + name)})");

    private static void WaitNote(App app, string text, double seconds = 15) =>
        WaitUntil(() => app.TryFindText(text, app.Find("UndoBar", seconds: 5), 0.5) is not null, seconds, $"the note “{text}”");

    private static void Undo(App app)
    {
        app.Click("UndoButton");
        App.Wait(500);
    }

    private static void Key(params VirtualKeyShort[] keys)
    {
        App.Keys(keys);
        App.Wait(700);
    }

    private static void TypeKeys(string text)
    {
        foreach (var c in text)
        {
            App.Type(c.ToString());
            App.Wait(250);
        }
        App.Wait(600);
    }

    /// <summary>Clicks a navigation entry by the start of its name ("Drafts" matches "Drafts, 2").</summary>
    private static void Nav(App app, string label, double seconds = 30)
    {
        var nav = app.Find("NavList");
        var item = Retry.WhileNull(() => nav.FindAllDescendants().FirstOrDefault(e => Name(e) == label || Name(e).StartsWith(label + ",", StringComparison.Ordinal)),
            TimeSpan.FromSeconds(seconds), TimeSpan.FromMilliseconds(300)).Result
            ?? throw new InvalidOperationException($"no navigation entry {label} (screenshot {app.Shot("failure-nav-" + label)})");
        item.Click();
        WaitUntil(() => Name(app.Find("ListTitle")) == label, 15, "the list " + label);
        App.Wait(800);
    }

    private static void TypeInto(AutomationElement e, string text)
    {
        e.Click();
        App.Wait(300);
        App.Type(text);
        App.Wait(300);
    }

    /// <summary>A new message to you@side.test with <paramref name="subject"/>, saved as a draft; returns its window.</summary>
    private static Window Compose(App app, string subject)
    {
        app.Click("NewMessageButton");
        var w = app.FindWindow("New message", 30);
        TypeInto(app.Find("ComposeTo", root: w, seconds: 30), "you@side.test");
        App.Keys(VirtualKeyShort.RETURN);
        App.Wait(400);
        app.Find("ComposeToChip", root: w);
        TypeInto(app.Find("ComposeSubject", root: w), subject);
        TypeInto(app.Find("ComposeBody", root: w), "Written by the Windows UI tests.");
        var status = app.Find("ComposeStatus", root: w);
        WaitUntil(() => Name(status) == "Saved", 30, "the draft to be saved");
        return w;
    }

    private static void CloseCompose(App app, Window w, string title)
    {
        w.SetForeground();
        app.Find("ComposeSubject", root: w).Click();
        App.Keys(VirtualKeyShort.ESCAPE);
        WaitUntil(() => !app.WindowTitles().Any(t => t.StartsWith(title, StringComparison.Ordinal)), 30, "the compose window to close");
    }

    /// <summary>
    /// Drags a row onto a sidebar entry with the mouse. WinUI drag and drop does not start in an
    /// elevated process (the dev app runs elevated on the build machine), so when the row is still
    /// there the test drops through the app's Debug drop hook (dev-drop.txt), which runs the same drop
    /// routing on the selected conversations. Recorded in the test output either way.
    /// </summary>
    private static void DragOrDrop(App app, string rowText, AutomationElement target, string label)
    {
        var row = Row(app, rowText)!;
        Drag(row.BoundingRectangle.Center(), target.BoundingRectangle.Center());
        if (WaitFor(() => Row(app, rowText, 0.2) is null, 4)) { Console.WriteLine($"drag: real mouse drag onto {label} worked"); return; }
        Console.WriteLine($"drag: mouse drag onto {label} did not start a drag (elevated WinUI); dropping through the app's Debug drop hook");
        var r = Row(app, rowText)!;
        if (!r.Patterns.SelectionItem.IsSupported || !r.Patterns.SelectionItem.Pattern.IsSelected.Value) r.Click();
        App.Wait(400);
        File.WriteAllText(Path.Combine(Path.GetDirectoryName(App.EngineFile)!, "dev-drop.txt"), label);
    }

    private static bool WaitFor(Func<bool> ok, double seconds)
    {
        var end = DateTime.UtcNow.AddSeconds(seconds);
        while (DateTime.UtcNow < end)
        {
            if (ok()) return true;
            App.Wait(250);
        }
        return ok();
    }

    private static void Drag(Point from, Point to)
    {
        App.Point(from);
        App.Wait(300);
        Mouse.Down(MouseButton.Left);
        App.Wait(300);
        for (var i = 1; i <= 25; i++)
        {
            App.Point(new Point(from.X + (to.X - from.X) * i / 25, from.Y + (to.Y - from.Y) * i / 25));
            App.Wait(40);
        }
        App.Wait(600);
        Mouse.Up(MouseButton.Left);
        App.Wait(800);
    }

    // ───────────────────────────────────────── reading pane actions ──

    [Fact]
    public void ReaderBar_EveryActionWithUndo()
    {
        Skip();
        var st = Stamp();
        var subject = $"Reader actions {st}";
        Inject($"Neighbour {st}");
        App.Wait(1200);
        Inject(subject);
        try
        {
            using var app = Launch("light");
            WaitForMail(app, subject);
            WaitForMail(app, $"Neighbour {st}");
            Open(app, subject);
            app.Shot("reader-open");

            // Archive: the row leaves, the next conversation opens (afterArchive = next), Undo brings it back and reopens it.
            Bar(app, "ReaderArchive");
            WaitRow(app, subject, false);
            WaitNote(app, "Archived");
            WaitSubject(app, s => s is not null && s != subject, "the next conversation");
            app.Shot("undo-bar");
            Undo(app);
            WaitRow(app, subject, true);
            WaitSubject(app, s => s == subject, subject);

            // Archive again, Ctrl+Z.
            Bar(app, "ReaderArchive");
            WaitRow(app, subject, false);
            FocusList(app);
            Key(VirtualKeyShort.CONTROL, VirtualKeyShort.KEY_Z);
            WaitRow(app, subject, true);
            WaitSubject(app, s => s == subject, subject);

            // Delete (Trash) and Undo.
            Bar(app, "ReaderDelete");
            WaitRow(app, subject, false);
            WaitNote(app, "Moved to Trash");
            WaitUntil(() => (bool?)ThreadNow(subject)["inInbox"] == false, 20, "the Hub to have it in Trash");
            Undo(app);
            WaitRow(app, subject, true);
            WaitSubject(app, s => s == subject, subject);

            // Report spam from More, Undo.
            Bar(app, "ReaderMore");
            ClickPath(app, "MenuSpam");
            WaitRow(app, subject, false);
            WaitNote(app, "Reported as spam");
            Undo(app);
            WaitRow(app, subject, true);
            WaitSubject(app, s => s == subject, subject);

            // Mark as unread: back to the list, the row is unread; opening it again reads it.
            Bar(app, "ReaderUnread");
            WaitUntil(() => Shown(app.TryFind("ReaderEmptyText", seconds: 0.5)), 10, "the reading pane to close");
            WaitUntil(() => (int?)ThreadNow(subject)["unreadCount"] > 0, 20, "the Hub to have it unread");
            WaitUntil(() => Name(RowItem(app, subject)!).StartsWith("Unread", StringComparison.Ordinal), 10, "the row to say Unread (" + Name(RowItem(app, subject)!) + ")");
            Open(app, subject);
            WaitUntil(() => (int?)ThreadNow(subject)["unreadCount"] == 0, 20, "the Hub to have it read again");

            // Star and unstar.
            Bar(app, "ReaderStar");
            WaitUntil(() => (bool?)ThreadNow(subject)["flagged"] == true, 20, "the star");
            WaitUntil(() => BarLabel(app, "ReaderStar") == "Unstar", 15, "the button to say Unstar");
            Bar(app, "ReaderStar");
            WaitUntil(() => (bool?)ThreadNow(subject)["flagged"] == false, 20, "the star to go");

            // Pin from More, Undo.
            Bar(app, "ReaderMore");
            ClickPath(app, "MenuPin");
            WaitUntil(() => (bool?)ThreadNow(subject)["pinned"] == true, 20, "the pin");
            WaitNote(app, "Pinned");
            Undo(app);
            WaitUntil(() => (bool?)ThreadNow(subject)["pinned"] == false, 20, "the pin to go");

            // Mute from More: out of the Inbox; Undo.
            Bar(app, "ReaderMore");
            ClickPath(app, "MenuMute");
            WaitRow(app, subject, false);
            WaitUntil(() => (bool?)ThreadNow(subject)["muted"] == true, 20, "muted");
            Undo(app);
            WaitRow(app, subject, true);
            WaitUntil(() => (bool?)ThreadNow(subject)["muted"] == false, 20, "unmuted");
            WaitSubject(app, s => s == subject, subject);

            // Snooze with a preset, Undo.
            Bar(app, "ReaderSnooze");
            App.Wait(600);
            app.Shot("menu-snooze-reader");
            Menu(app, "Snooze-tomorrow").Click();
            WaitRow(app, subject, false);
            WaitNote(app, "Snoozed until");
            WaitUntil(() => ThreadNow(subject)["snoozedUntil"] is not null, 20, "snoozed on the Hub");
            Undo(app);
            WaitRow(app, subject, true);
            WaitSubject(app, s => s == subject, subject);

            // Snooze with a typed time (web WhenPicker, parseSnooze), Undo. The presets show while nothing is typed.
            Bar(app, "ReaderSnooze");
            Menu(app, "Snooze-custom").Click();
            var when = app.Find("WhenText", seconds: 10);
            Assert.Equal("When", Name(when));
            Assert.Contains("Tomorrow", app.Find("WhenPresets").FindAllChildren().Select(Name));
            App.Wait(600);
            app.Shot("snooze-picker");
            when.Focus();
            TypeKeys("banana");
            WaitUntil(() => Name(app.Find("WhenParsed")) == "Couldn't understand that time", 5, "“Couldn't understand that time”");
            Assert.False(app.Find("PrimaryButton").IsEnabled, "Snooze is off for text it doesn't understand");
            app.Shot("snooze-picker-typed");
            Key(VirtualKeyShort.CONTROL, VirtualKeyShort.KEY_A);
            TypeKeys("tomorrow 9am");
            WaitUntil(() => Name(app.Find("WhenParsed")).StartsWith("tomorrow ", StringComparison.Ordinal), 5, "the preview of tomorrow 9am");
            Key(VirtualKeyShort.RETURN);
            WaitRow(app, subject, false);
            WaitNote(app, "Snoozed until");
            WaitUntil(() => ThreadNow(subject)["snoozedUntil"] is { } su && DateTime.Parse((string)su!, null, System.Globalization.DateTimeStyles.AdjustToUniversal).ToLocalTime() is var at
                && at.Date == DateTime.Today.AddDays(1) && at.Hour == 9 && at.Minute == 0, 20, "snoozed until tomorrow 09:00 on the Hub");
            Undo(app);
            WaitRow(app, subject, true);
            WaitSubject(app, s => s == subject, subject);

            // Follow-up from More: a chip under the subject; the chip removes it.
            Bar(app, "ReaderMore");
            ClickPath(app, "MenuFollowUp", "FollowUp-3days");
            WaitUntil(() => ThreadNow(subject)["followUpAt"] is not null, 20, "the follow-up");
            app.Find("ChipFollowUp", seconds: 15);
            App.Wait(500);
            app.Shot("reader-chips");
            app.Click("ChipFollowUp");
            WaitUntil(() => ThreadNow(subject)["followUpAt"] is null, 20, "the follow-up to go");

            // Move to a folder (Projects in you@work.test), Undo.
            Bar(app, "ReaderMove");
            App.Wait(600);
            app.Shot("menu-move-reader");
            MenuByText(app, "you@work.test").Click();
            MenuByName(app, "Move-", "Projects").Click();
            WaitRow(app, subject, false);
            WaitNote(app, "Moved to Projects");
            Undo(app);
            WaitRow(app, subject, true);
        }
        finally
        {
            Cleanup(st);
        }
    }

    /// <summary>The list's row (ListItem) that holds the text.</summary>
    private static AutomationElement? RowItem(App app, string text) =>
        List(app).FindAllChildren(app.By.ByControlType(ControlType.ListItem)).FirstOrDefault(e => Name(e).Contains(text, StringComparison.Ordinal));

    [Fact]
    public void ContextMenu_ArchiveStarSnoozeMoveAndANewTag()
    {
        Skip();
        var st = Stamp();
        var subject = $"Context menu {st}";
        var tagName = $"UI tag {st}";
        Inject(subject);
        try
        {
            using var app = Launch("light");
            WaitForMail(app, subject);

            Row(app, subject)!.RightClick();
            Menu(app, "MenuArchive");
            App.Wait(500);
            app.Shot("context-menu");
            Menu(app, "MenuArchive").Click();
            WaitRow(app, subject, false);
            WaitNote(app, "Archived");
            Undo(app);
            WaitRow(app, subject, true);

            Row(app, subject)!.RightClick();
            Menu(app, "MenuStar").Click();
            WaitUntil(() => (bool?)ThreadNow(subject)["flagged"] == true, 20, "the star");
            Row(app, subject)!.RightClick();
            Assert.Equal("Remove star", Name(Menu(app, "MenuStar")));
            Menu(app, "MenuStar").Click();
            WaitUntil(() => (bool?)ThreadNow(subject)["flagged"] == false, 20, "the star to go");

            Row(app, subject)!.RightClick();
            ClickPath(app, "MenuSnooze");
            app.Shot("menu-snooze");
            Menu(app, "Snooze-tomorrow").Click();
            WaitRow(app, subject, false);
            Undo(app);
            WaitRow(app, subject, true);

            Row(app, subject)!.RightClick();
            // With two mailboxes each has a submenu of its folders.
            ClickPath(app, "MenuMove");
            MenuByText(app, "you@work.test").Click();
            app.Shot("menu-move");
            MenuByName(app, "Move-", "Projects").Click();
            WaitRow(app, subject, false);
            WaitNote(app, "Moved to Projects");
            Undo(app);
            WaitRow(app, subject, true);

            // A new tag from the row's menu: created, the conversation tagged; the reading pane shows it; More > Tags removes it.
            Row(app, subject)!.RightClick();
            ClickPath(app, "MenuTags");
            app.Shot("menu-tags");
            Menu(app, "Tag-new").Click();
            TypeInto(app.Find("NewTagName", seconds: 10), tagName);
            app.Shot("new-tag");
            app.Click("PrimaryButton");
            WaitNote(app, "Tagged " + tagName, 20);
            WaitUntil(() => (ThreadNow(subject)["tagIds"] as JsonArray)?.Count > 0, 20, "the tag on the Hub");
            Open(app, subject);
            var chip = Retry.WhileNull(() => app.Window.FindFirstDescendant(app.By.ByName("Remove the tag " + tagName)), TimeSpan.FromSeconds(30)).Result;
            Assert.NotNull(chip);
            Bar(app, "ReaderMore");
            ClickPath(app, "MenuTags");
            var tagItem = TryAnywhere(app, r => r.FindFirstDescendant(app.By.ByName(tagName)), 10)!;
            Assert.NotNull(tagItem);
            tagItem.Click();
            WaitUntil(() => (ThreadNow(subject)["tagIds"] as JsonArray)?.Count == 0, 20, "the tag to come off");
        }
        finally
        {
            Cleanup(st);
            DeleteTag(tagName);
        }
    }

    // ─────────────────────────────────────────────── multi-select ──

    [Fact]
    public void MultiSelect_BulkArchiveWithUndoAndSelectAll()
    {
        Skip();
        var st = Stamp();
        Inject($"Bulk one {st}");
        App.Wait(1200);
        Inject($"Bulk two {st}");
        try
        {
            using var app = Launch("light");
            WaitForMail(app, $"Bulk one {st}");
            WaitForMail(app, $"Bulk two {st}");

            Row(app, $"Bulk one {st}")!.Click();
            App.Wait(500);
            using (Keyboard.Pressing(VirtualKeyShort.CONTROL)) Row(app, $"Bulk two {st}")!.Click();
            WaitUntil(() => Name(app.Find("BulkCount")) == "2 selected", 10, "2 selected");
            WaitUntil(() => Name(app.Find("ReaderEmptyText")) == "2 conversations selected", 10, "the reading pane to say 2 selected");
            App.Wait(500);
            app.Shot("bulk-selection");

            app.Click("BulkArchive");
            WaitRow(app, $"Bulk one {st}", false);
            WaitRow(app, $"Bulk two {st}", false);
            WaitNote(app, "Archived 2 conversations");
            Undo(app);
            WaitRow(app, $"Bulk one {st}", true);
            WaitRow(app, $"Bulk two {st}", true);
            WaitUntil(() => (bool?)ThreadNow($"Bulk one {st}")["inInbox"] == true && (bool?)ThreadNow($"Bulk two {st}")["inInbox"] == true, 20, "both back in the Inbox on the Hub");

            // The select menu's "Select visible" (checkboxes), then Ctrl+A selects every loaded conversation; Esc ends it.
            app.Click("SelectButton");
            WaitUntil(() => Shown(app.TryFind("SelectVisible", seconds: 0.5)), 10, "the select menu");
            App.Wait(400);
            app.Shot("select-menu");
            app.Click("SelectVisible");
            WaitUntil(() => int.TryParse(Name(app.Find("BulkCount")).Split(' ')[0], out var v) && v >= 2, 10, "Select visible (" + Name(app.Find("BulkCount")) + ")");
            Key(VirtualKeyShort.CONTROL, VirtualKeyShort.KEY_A);
            WaitUntil(() => int.TryParse(Name(app.Find("BulkCount")).Split(' ')[0], out var n) && n >= 2, 10, "Ctrl+A to select all (" + Name(app.Find("BulkCount")) + ")");
            App.Wait(500);
            app.Shot("bulk-select-all");
            Key(VirtualKeyShort.ESCAPE);
            WaitUntil(() => !Shown(app.TryFind("BulkCount", seconds: 0.3)) && Shown(app.TryFind("ListTitle", seconds: 0.3)), 10, "the selection to end");
        }
        finally
        {
            Cleanup(st);
        }
    }

    // ──────────────────────────────────────────────── shortcuts ──

    [Fact]
    public void KeyboardShortcuts_NavigateActUndoGoPaletteHelp()
    {
        Skip();
        var st = Stamp();
        string S(int i) => $"Shortcut {i} {st}";
        Inject(S(1));
        App.Wait(1200);
        Inject(S(2));
        App.Wait(1200);
        Inject(S(3));
        try
        {
            using var app = Launch("light");
            WaitForMail(app, S(3));
            WaitForMail(app, S(1));
            Open(app, S(3));

            // j / k: next and previous.
            Key(VirtualKeyShort.KEY_J);
            WaitSubject(app, s => s == S(2), S(2));
            Key(VirtualKeyShort.KEY_K);
            WaitSubject(app, s => s == S(3), S(3));

            // e archives and moves on; Ctrl+Z brings it back.
            TypeKeys("e");
            WaitRow(app, S(3), false);
            WaitSubject(app, s => s == S(2), S(2) + " after archiving");
            FocusList(app);
            Key(VirtualKeyShort.CONTROL, VirtualKeyShort.KEY_Z);
            WaitRow(app, S(3), true);
            WaitSubject(app, s => s == S(3), S(3) + " after Ctrl+Z");

            // # trashes; z undoes.
            FocusList(app);
            TypeKeys("#");
            WaitRow(app, S(3), false);
            FocusList(app);
            TypeKeys("z");
            WaitRow(app, S(3), true);
            WaitSubject(app, s => s == S(3), S(3) + " after z");

            // s stars and unstars.
            FocusList(app);
            TypeKeys("s");
            WaitUntil(() => (bool?)ThreadNow(S(3))["flagged"] == true, 20, "s to star");
            TypeKeys("s");
            WaitUntil(() => (bool?)ThreadNow(S(3))["flagged"] == false, 20, "s to unstar");

            // Shift+U marks unread and closes; o opens the focused row again.
            TypeKeys("U");
            WaitUntil(() => Shown(app.TryFind("ReaderEmptyText", seconds: 0.5)), 10, "Shift+U to close the conversation");
            WaitUntil(() => (int?)ThreadNow(S(3))["unreadCount"] > 0, 20, "Shift+U to mark unread");
            TypeKeys("o");
            WaitSubject(app, s => s is not null, "a conversation after o");

            // Esc back to the list; Enter opens the focused row.
            Key(VirtualKeyShort.ESCAPE);
            WaitUntil(() => Shown(app.TryFind("ReaderEmptyText", seconds: 0.5)), 10, "Esc to close the conversation");
            Key(VirtualKeyShort.RETURN);
            WaitSubject(app, s => s is not null, "a conversation after Enter");

            // x checks the row (bulk bar); Esc clears.
            FocusList(app);
            TypeKeys("x");
            WaitUntil(() => Shown(app.TryFind("BulkCount", seconds: 0.5)), 10, "x to start selecting");
            Assert.Equal("1 selected", Name(app.Find("BulkCount")));
            Key(VirtualKeyShort.ESCAPE);
            WaitUntil(() => !Shown(app.TryFind("BulkCount", seconds: 0.3)), 10, "Esc to clear the selection");

            // / goes to search.
            FocusList(app);
            TypeKeys("/");
            WaitUntil(() => app.Find("SearchBox").FindFirstDescendant(app.By.ByControlType(ControlType.Edit))?.Properties.HasKeyboardFocus.ValueOrDefault == true
                || app.Find("SearchBox").Properties.HasKeyboardFocus.ValueOrDefault, 10, "/ to focus the search box");

            // g s, g i: Starred, Inbox.
            FocusList(app);
            TypeKeys("gs");
            WaitUntil(() => Name(app.Find("ListTitle")) == "Starred", 10, "g s");
            app.Find("ThreadList").Focus();
            FocusAnyRowOrList(app);
            TypeKeys("gi");
            WaitUntil(() => Name(app.Find("ListTitle")) == "Inbox", 10, "g i");

            // ? shows the shortcuts.
            WaitForMail(app, S(3));
            FocusList(app);
            TypeKeys("?");
            var help = app.TryFindText("Keyboard shortcuts", seconds: 10);
            Assert.NotNull(help);
            App.Wait(600);
            app.Shot("shortcut-help");
            Key(VirtualKeyShort.ESCAPE);
            WaitUntil(() => app.TryFindText("Keyboard shortcuts", seconds: 0.3) is null, 10, "the help to close");

            // Ctrl+K: the palette runs a command.
            FocusList(app);
            Key(VirtualKeyShort.CONTROL, VirtualKeyShort.KEY_K);
            var box = app.Find("PaletteBox", seconds: 10);
            App.Wait(500);
            app.Shot("palette");
            App.Type("Go to Sent");
            App.Wait(600);
            app.Shot("palette-filtered");
            Key(VirtualKeyShort.RETURN);
            WaitUntil(() => Name(app.Find("ListTitle")) == "Sent", 10, "the palette to go to Sent");
        }
        finally
        {
            Cleanup(st);
        }
    }

    private static void FocusAnyRowOrList(App app)
    {
        var row = List(app).FindFirstChild(app.Conversation);
        if (row is not null) row.Click();
        else List(app).Click();
        App.Wait(400);
    }

    // ──────────────────────────────────────── drafts and scheduled ──

    [Theory]
    [InlineData("light")]
    [InlineData("dark")]
    public void DraftsAndScheduled_ListOpenDeleteUndoSendNowAndStop(string theme)
    {
        Skip();
        var st = Stamp();
        var draft = $"Draft {theme} {st}";
        var later1 = $"Later one {theme} {st}";
        var later2 = $"Later two {theme} {st}";
        try
        {
            using var app = Launch(theme);
            List(app);

            // A draft: written, closed (kept), listed under Drafts, opened again, deleted with Undo, then deleted.
            var w = Compose(app, draft);
            CloseCompose(app, w, draft);
            Nav(app, "Drafts");
            var special = app.Find("SpecialList");
            WaitUntil(() => app.TryFindText(draft, special, 0.5) is not null, 20, "the draft in Drafts");
            App.Wait(500);
            app.Shot("drafts-list");
            app.TryFindText(draft, special, 1)!.Click();
            var again = app.FindWindow(draft, 30);
            app.Find("ComposeToChip", root: again, seconds: 30);
            CloseCompose(app, again, draft);
            app.TryFindText(draft, special, 5)!.RightClick();
            Menu(app, "DraftDelete").Click();
            WaitUntil(() => app.TryFindText(draft, special, 0.3) is null, 10, "the draft to leave the list");
            WaitNote(app, "Draft deleted");
            Undo(app);
            WaitUntil(() => app.TryFindText(draft, special, 0.5) is not null, 15, "the draft to come back");
            app.TryFindText(draft, special, 5)!.RightClick();
            Menu(app, "DraftDelete").Click();
            WaitUntil(() => app.TryFindText(draft, special, 0.3) is null, 10, "the draft to leave the list");
            WaitUntil(() => !((Api(HttpMethod.Get, "/api/v1/drafts")?["drafts"] as JsonArray) ?? []).OfType<JsonObject>().Any(d => (string?)d["subject"] == draft), 20, "the Hub to delete the draft");

            // Send later: listed under Scheduled; Send now sends it.
            foreach (var subject in new[] { later1, later2 })
            {
                var c = Compose(app, subject);
                app.Find("ComposeSendLater", root: c).Click();
                Menu(app, "ComposeSendLater-tomorrowMorning").Click();
                WaitUntil(() => !app.WindowTitles().Any(t => t.StartsWith(subject, StringComparison.Ordinal)), 30, "the compose window to close");
                WaitUntil(() => Outbox(st).Any(o => (string?)o["subject"] == subject && (string?)o["status"] == "scheduled"), 30, subject + " scheduled on the Hub");
            }
            Nav(app, "Inbox");
            Nav(app, "Scheduled");
            special = app.Find("SpecialList");
            WaitUntil(() => app.TryFindText(later1, special, 0.5) is not null && app.TryFindText(later2, special, 0.5) is not null, 20, "both in Scheduled");
            App.Wait(500);
            app.Shot("scheduled-list");
            app.TryFindText(later1, special, 1)!.Click();
            Menu(app, "OutboxSendNow");
            app.Shot("scheduled-menu");
            Menu(app, "OutboxSendNow").Click();
            WaitUntil(() => !Outbox(st).Any(o => (string?)o["subject"] == later1 && (string?)o["status"] == "scheduled"), 30, "Send now");

            // Stop and edit: confirmed, the message opens as a draft again.
            app.TryFindText(later2, special, 5)!.Click();
            Menu(app, "OutboxEdit").Click();
            App.Wait(600);
            app.Shot("scheduled-stop-confirm");
            app.Click("PrimaryButton");
            var edit = app.FindWindow(later2, 40);
            app.Find("ComposeToChip", root: edit, seconds: 30);
            WaitUntil(() => !Outbox(st).Any(o => (string?)o["subject"] == later2 && (string?)o["status"] == "scheduled"), 30, "Stop and edit to unschedule it");
            CloseCompose(app, edit, later2);
        }
        finally
        {
            try
            {
                DeleteDrafts(st);
                foreach (var o in Outbox(st).Where(o => (string?)o["status"] == "scheduled")) Api(HttpMethod.Post, $"/api/v1/outbox/{(string?)o["id"]}/cancel");
                DeleteDrafts(st);
            }
            catch (Exception)
            {
                // best effort
            }
        }
    }

    // ─────────────────────────────────────────────── drag and drop ──

    [Fact]
    public void Drag_ConversationOntoArchiveAndAFolder()
    {
        Skip();
        var st = Stamp();
        var a = $"Drag to Archive {st}";
        var f = $"Drag to Projects {st}";
        Inject(a);
        App.Wait(1200);
        Inject(f);
        try
        {
            using var app = Launch("light");
            WaitForMail(app, a);
            WaitForMail(app, f);
            var nav = app.Find("NavList");
            var archive = nav.FindAllDescendants().First(e => Name(e) == "Archive");
            DragOrDrop(app, a, archive, "Archive");
            WaitRow(app, a, false, 15);
            WaitNote(app, "Archived");
            WaitUntil(() => (bool?)ThreadNow(a)["inInbox"] == false, 20, "archived on the Hub");

            var projects = nav.FindAllDescendants().First(e => Name(e) == "Projects" || Name(e).StartsWith("Projects,", StringComparison.Ordinal));
            DragOrDrop(app, f, projects, "Projects");
            WaitRow(app, f, false, 15);
            WaitNote(app, "Moved to Projects");
            Undo(app);
            WaitRow(app, f, true);
        }
        finally
        {
            Cleanup(st);
        }
    }

    // ─────────────────────────────────────────────── message menu ──

    [Fact]
    public void MessageMenu_ReplyForwardSourceUnreadAndTrash()
    {
        Skip();
        var st = Stamp();
        var subject = $"Two messages {st}";
        var first = Inject(subject, "Rita Reply <rita@reply-test.example>");
        App.Wait(1500);
        Inject("Re: " + subject, "Rita Reply <rita@reply-test.example>", inReplyTo: first, text: "And a second message in the same conversation.");
        try
        {
            using var app = Launch("light");
            WaitForMail(app, subject);
            WaitUntil(() => (int?)ThreadNow(subject)["messageCount"] == 2, 60, "both messages in one conversation");
            app.Click("RefreshButton");
            App.Wait(2500);
            Open(app, subject);
            app.Find("MessageList", seconds: 10);

            foreach (var (item, prefix) in new[] { ("MsgMenuReply", "Re:"), ("MsgMenuReplyAll", "Re:"), ("MsgMenuForward", "F") })
            {
                ClickPath(app, "MsgMore");
                if (item == "MsgMenuReply") app.Shot("message-menu");
                Menu(app, item).Click();
                var w = app.FindWindowWhere(x => x.Title.StartsWith(prefix, StringComparison.Ordinal) && x.Title.Contains(st, StringComparison.Ordinal), 30);
                app.Find("ComposeSubject", root: w, seconds: 30);
                App.Wait(1500);
                CloseCompose(app, w, w.Title);
            }

            ClickPath(app, "MsgMore", "MsgMenuSource");
            var source = app.Find("SourceText", seconds: 15);
            WaitUntil(() => (source.Patterns.Value.PatternOrDefault?.Value.ValueOrDefault ?? "").Contains("Subject:", StringComparison.OrdinalIgnoreCase), 15, "the raw message");
            App.Wait(400);
            app.Shot("view-source");
            app.Click("CloseButton");
            App.Wait(600);

            // Mark as unread from here (the newest message): back to the list, unread.
            ClickPath(app, "MsgMore", "MsgMenuUnread");
            WaitUntil(() => Shown(app.TryFind("ReaderEmptyText", seconds: 0.5)), 10, "the conversation to close");
            WaitUntil(() => (int?)ThreadNow(subject)["unreadCount"] == 1, 20, "one unread message");

            // Move this message to Trash: one message left.
            Open(app, subject);
            ClickPath(app, "MsgMore", "MsgMenuTrash");
            WaitNote(app, "Message moved to Trash");
            // messageCount still counts the trashed copy; the conversation now shows in Trash as
            // well, and stays in the Inbox with its other message.
            WaitUntil(() => InView("trash", subject), 30, "the message in Trash");
            Assert.True((bool?)ThreadNow(subject)["inInbox"] == true, "the other message stays in the Inbox");
        }
        finally
        {
            // Reply, reply all and forward each left a draft.
            DeleteDrafts(st);
            Cleanup(st);
        }
    }

    // ─────────────────────────────────────────── screener and invites ──

    [Theory]
    [InlineData("light")]
    [InlineData("dark")]
    public void Screener_ScreenOutUndoAndAllow(string theme)
    {
        Skip();
        var st = Stamp();
        var subject = $"First contact {theme} {st}";
        var before = Settings()["screener"]?.GetValue<bool>() ?? false;
        SetAccount(new JsonObject { ["screener"] = true });
        try
        {
            Inject(subject, $"Nora New <nora-{st}@stranger-test.example>");
            using var app = Launch(theme);
            List(app);
            Nav(app, "Screener", 60);
            WaitForMail(app, subject);
            Open(app, subject);
            app.Find("ScreenerAllow", seconds: 15);
            App.Wait(800);
            app.Shot("screener");

            app.Click("ScreenerBlock");
            WaitRow(app, subject, false);
            WaitNote(app, "screened out");
            Undo(app);
            WaitUntil(() => (bool?)ThreadNow(subject)["screened"] == false, 30, "the sender to be let in");
            Nav(app, "Inbox");
            WaitForMail(app, subject);
        }
        finally
        {
            SetAccount(new JsonObject { ["screener"] = before });
            Cleanup(st);
        }
    }

    [Theory]
    [InlineData("light")]
    [InlineData("dark")]
    public void Invite_ShowsTheCardAndAnswers(string theme)
    {
        Skip();
        using var app = Launch(theme);
        var row = Row(app, "Atlas weekly sync", 120) ?? throw new InvalidOperationException("the seeded invitation is not in the Inbox");
        // On a Hub with much newer mail it is further down the list.
        row.Patterns.ScrollItem.PatternOrDefault?.ScrollIntoView();
        App.Wait(500);
        row.Click();
        // The card is a Border (no automation peer); its answer buttons are what can be found.
        app.Find("Rsvp-tentative", seconds: 20);
        App.Wait(1500);
        app.Shot("invite-card");
        if (theme == "dark") return;
        // The card is rebuilt when the message refreshes: find the button again.
        app.Find("Rsvp-tentative").Click();
        WaitNote(app, "Answered: Maybe", 20);
        WaitUntil(() => app.Find("Rsvp-tentative").Patterns.Toggle.Pattern.ToggleState.Value == ToggleState.On, 30, "Maybe to stay chosen");
    }

    // ─────────────────────────────────────────── screenshot sweep ──

    [Theory]
    [InlineData("light")]
    [InlineData("dark")]
    public void Surfaces_Screenshots(string theme)
    {
        Skip();
        var st = Stamp();
        var subject = $"Screenshot sweep {st}";
        Inject(subject);
        try
        {
            using var app = Launch(theme);
            WaitForMail(app, subject);
            App.Wait(1500);
            app.Shot("main-inbox");

            // A newsletter with blocked images (the images strip), then the plain conversation.
            if (Row(app, "Aggregation theory", 5) is { } news)
            {
                news.Click();
                app.Find("ImagesShow", seconds: 20);
                App.Wait(2500);
                app.Shot("reader-images");
            }
            Open(app, subject);
            App.Wait(1500);
            app.Shot("reader-open");

            Bar(app, "ReaderArchive");
            WaitNote(app, "Archived");
            app.Shot("undo-bar");
            Undo(app);
            WaitRow(app, subject, true);

            // The row menu and its pickers.
            Row(app, subject)!.RightClick();
            Menu(app, "MenuArchive");
            App.Wait(400);
            app.Shot("context-menu");
            ClickPath(app, "MenuSnooze");
            app.Shot("menu-snooze");
            Key(VirtualKeyShort.ESCAPE);
            Key(VirtualKeyShort.ESCAPE);
            Row(app, subject)!.RightClick();
            ClickPath(app, "MenuMove");
            app.Shot("menu-move");
            Key(VirtualKeyShort.ESCAPE);
            Key(VirtualKeyShort.ESCAPE);
            Row(app, subject)!.RightClick();
            ClickPath(app, "MenuTags");
            app.Shot("menu-tags");
            Key(VirtualKeyShort.ESCAPE);
            Key(VirtualKeyShort.ESCAPE);
            Bar(app, "ReaderMore");
            app.Shot("menu-more");
            Key(VirtualKeyShort.ESCAPE);

            // Two selected.
            var rows = List(app).FindAllChildren(app.Conversation);
            rows[0].Click();
            App.Wait(500);
            using (Keyboard.Pressing(VirtualKeyShort.CONTROL)) rows[1].Click();
            WaitUntil(() => Name(app.Find("BulkCount")) == "2 selected", 10, "2 selected");
            App.Wait(500);
            app.Shot("bulk-selection");
            Key(VirtualKeyShort.ESCAPE);

            FocusAnyRowOrList(app);
            Key(VirtualKeyShort.CONTROL, VirtualKeyShort.KEY_K);
            app.Find("PaletteBox", seconds: 10);
            App.Wait(500);
            app.Shot("palette");
            Key(VirtualKeyShort.ESCAPE);
            App.Wait(500);
            FocusAnyRowOrList(app);
            TypeKeys("?");
            app.TryFindText("Keyboard shortcuts", seconds: 10);
            App.Wait(500);
            app.Shot("shortcut-help");
            Key(VirtualKeyShort.ESCAPE);

            Nav(app, "Drafts");
            App.Wait(1000);
            app.Shot("drafts-list");
            Nav(app, "Follow-ups");
            App.Wait(1000);
            app.Shot("followups-list");
        }
        finally
        {
            Cleanup(st);
        }
    }
}
