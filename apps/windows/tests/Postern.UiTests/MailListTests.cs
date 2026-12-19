using System.Globalization;
using System.Text.Json.Nodes;
using FlaUI.Core.AutomationElements;
using FlaUI.Core.Definitions;
using FlaUI.Core.Input;
using FlaUI.Core.Tools;
using FlaUI.Core.WindowsAPI;

namespace Postern.UiTests;

/// <summary>
/// The conversation list and the sidebar beyond the actions (web ThreadList.tsx, ThreadRow.tsx,
/// EmptyView.tsx, Sidebar.tsx): Favorites, "+" after Mailboxes, "Rule mail needs you", the
/// "Only {email}" chip and the unread spectrum, search words marked in rows, quick actions under the
/// pointer with the fetch ahead, "Pinned" / "Everything else", paging with its error and Try again,
/// scroll anchoring and the reset on a new place, the downloading / reconnect / split empty states,
/// Shift+X and "Select all", and avatars. Same helpers and rules as the rest of MailActionTests.
/// </summary>
public partial class MailActionTests
{
    /// <summary>Starts the app with extra Debug options (--dev-mailbox-status, --dev-rule-attention).</summary>
    private static App LaunchWith(string theme, params string[] extra)
    {
        var app = new App(theme, extra: extra);
        _current = app;
        WaitUntil(() => File.Exists(App.EngineFile), 60, "the app's engine");
        _useEngine = true;
        return app;
    }

    private static List<AutomationElement> NavItems(App app) =>
        app.Find("NavList").FindAllChildren(app.By.ByControlType(ControlType.ListItem)).ToList();

    private static string PagingHook => Path.Combine(Path.GetDirectoryName(App.EngineFile)!, "dev-paging.txt");

    /// <summary>The name of the first row the list shows at its top.</summary>
    private static string? TopRow(App app)
    {
        var list = List(app);
        var top = list.BoundingRectangle.Top;
        return list.FindAllChildren(app.By.ByControlType(ControlType.ListItem))
            .Where(e => Shown(e) && e.BoundingRectangle.Bottom > top + 24)
            .OrderBy(e => e.BoundingRectangle.Top).Select(Name).FirstOrDefault();
    }

    private static double ScrollPercent(App app) => List(app).Patterns.Scroll.Pattern.VerticalScrollPercent.Value;

    private static void ScrollTo(App app, double percent)
    {
        List(app).Patterns.Scroll.Pattern.SetScrollPercent(-1, percent);
        App.Wait(800);
    }

    /// <summary>Puts the pointer on a row (from outside the list, so it really enters) and returns its Archive quick action.</summary>
    private static AutomationElement Hover(App app, string text)
    {
        // From outside the list (a click on its title, which does nothing), so the pointer really enters the row.
        app.Window.SetForeground();
        app.Find("ListTitle").Click();
        App.Wait(300);
        var row = Row(app, text, 10) ?? throw new InvalidOperationException("no row " + text);
        var item = row;
        while (item.ControlType != ControlType.ListItem && item.Parent is { } up) item = up;
        MoveReal(row.BoundingRectangle.Center());
        var archive = Retry.WhileNull(() => item.FindFirstDescendant(app.By.ByAutomationId("RowArchive")), TimeSpan.FromSeconds(5), TimeSpan.FromMilliseconds(200)).Result;
        if (archive is not null) return archive;
        var dump = string.Join(", ", item.FindAllDescendants().Select(e => $"{e.ControlType}:{e.Properties.AutomationId.ValueOrDefault}/{e.Properties.Name.ValueOrDefault}"));
        FlaUI.Core.Capturing.Capture.Screen().ToFile(Path.Combine(App.Shots, "failure-hover-screen.png"));
        throw new InvalidOperationException($"no quick actions on {text} (mouse {Mouse.Position}) ({row.ControlType} {row.BoundingRectangle}; {app.Shot("failure-hover")}): {dump}");
    }

    /// <summary>
    /// Moves the pointer to a screen point with real mouse input (SendInput, absolute, in steps), as a
    /// person's mouse would. Moving only the cursor (SetCursorPos, which FlaUI's MoveTo uses) does not
    /// reach WinUI as pointer input on the build machine's desktop session.
    /// </summary>
    private static void MoveReal(System.Drawing.Point to)
    {
        var from = Mouse.Position;
        int left = GetSystemMetrics(76), top = GetSystemMetrics(77), width = GetSystemMetrics(78), height = GetSystemMetrics(79);
        for (var i = 1; i <= 8; i++)
        {
            var x = from.X + (to.X - from.X) * i / 8;
            var y = from.Y + (to.Y - from.Y) * i / 8;
            var input = new INPUT
            {
                type = 0,
                mi = new MOUSEINPUT
                {
                    dx = (int)Math.Round((x - left) * 65535.0 / (width - 1)),
                    dy = (int)Math.Round((y - top) * 65535.0 / (height - 1)),
                    dwFlags = 0x0001 | 0x8000 | 0x4000, // MOVE | ABSOLUTE | VIRTUALDESK
                },
            };
            SendInput(1, [input], System.Runtime.InteropServices.Marshal.SizeOf<INPUT>());
            App.Wait(25);
        }
        App.Wait(250);
    }

    [System.Runtime.InteropServices.DllImport("user32.dll")]
    private static extern int GetSystemMetrics(int index);

    [System.Runtime.InteropServices.StructLayout(System.Runtime.InteropServices.LayoutKind.Sequential)]
    private struct MOUSEINPUT
    {
        public int dx, dy;
        public uint mouseData, dwFlags, time;
        public nint dwExtraInfo;
    }

    [System.Runtime.InteropServices.StructLayout(System.Runtime.InteropServices.LayoutKind.Sequential)]
    private struct INPUT
    {
        public uint type;
        public MOUSEINPUT mi;
        // The union is as large as its biggest member (MOUSEINPUT on 64-bit); nothing else is sent.
    }

    [System.Runtime.InteropServices.DllImport("user32.dll", SetLastError = true)]
    private static extern uint SendInput(uint count, INPUT[] inputs, int size);

    // ───────────────────────────────────────────── sidebar ──

    [Fact]
    public void List_FavoritesAddMailboxAndRuleQueueLink()
    {
        Skip();
        string? folderId = null;
        try
        {
            using var app = LaunchWith("light", "--dev-rule-attention", "3");
            List(app);
            // A folder of you@work.test as a favourite (PATCH /folders/{id}, which has no UI in the web app either).
            var folders = Api(HttpMethod.Get, "/api/v1/folders");
            var list = (folders as JsonArray ?? folders?["folders"] as JsonArray ?? []).OfType<JsonObject>().ToList();
            var mailbox = (Api(HttpMethod.Get, "/api/v1/mailboxes")?["mailboxes"] as JsonArray ?? []).OfType<JsonObject>().First(m => (string?)m["email"] == Me);
            var folder = list.FirstOrDefault(f => (string?)f["mailboxId"] == (string?)mailbox["id"] && (string?)f["role"] == "custom" && (bool?)f["selectable"] != false)
                ?? list.First(f => (string?)f["mailboxId"] == (string?)mailbox["id"] && (string?)f["role"] == "archive");
            folderId = (string)folder["id"]!;
            var folderName = (string)folder["name"]!;
            Api(HttpMethod.Patch, "/api/v1/folders/" + folderId, new JsonObject { ["favorite"] = true });

            // "Favorites", then the folder, right after the views.
            WaitUntil(() =>
            {
                var items = NavItems(app);
                var at = items.FindIndex(e => Name(e) == "Favorites");
                return at >= 0 && at + 1 < items.Count && (Name(items[at + 1]) == folderName || Name(items[at + 1]).StartsWith(folderName + ",", StringComparison.Ordinal));
            }, 30, "the Favorites group with " + folderName);
            var nav = NavItems(app);
            var fav = nav[nav.FindIndex(e => Name(e) == "Favorites") + 1];
            fav.Click();
            WaitUntil(() => Name(app.Find("ListTitle")) == folderName, 15, "the favourite folder to open");
            App.Wait(600);
            app.Shot("sidebar-favorites");

            // "Rule mail needs you" with its count opens the rule sending queue.
            var link = app.Find("RuleQueueLink");
            Assert.Equal("Rule mail needs you, 3", Name(link));
            link.Click();
            var settings = app.FindWindow("Settings", 60);
            app.Find("nav-rule-queue", root: settings, seconds: 30);
            settings.Close();
            App.Wait(1000);

            // "+" after Mailboxes opens the add-mailbox dialog over the mail window.
            app.Window.SetForeground();
            app.Click("NavAddMailbox");
            app.Find("add-mailbox-tile-google", seconds: 20);
            App.Wait(600);
            app.Shot("sidebar-add-mailbox");
            App.Keys(VirtualKeyShort.ESCAPE);
            WaitUntil(() => app.TryFind("add-mailbox-tile-google", seconds: 0.3) is null, 10, "the dialog to close");
        }
        finally
        {
            if (folderId is not null)
            {
                try { Api(HttpMethod.Patch, "/api/v1/folders/" + folderId, new JsonObject { ["favorite"] = false }); }
                catch (Exception) { /* best effort */ }
            }
        }
    }

    // ─────────────────────────────── filter chip and unread spectrum ──

    [Theory]
    [InlineData("light")]
    [InlineData("dark")]
    public void List_MailboxFilterChipAndUnreadSpectrum(string theme)
    {
        Skip();
        using var app = Launch(theme);
        List(app);
        var key = app.Find("SpectrumKey-" + Me, seconds: 60);
        Assert.StartsWith($"Show only {Me}, ", Name(key));
        app.Find("SpectrumKey-you@personal.test");
        App.Wait(800);
        app.Shot("list-spectrum");

        // A band of the spectrum narrows the inbox to that mailbox: the chip says so, the key now shows all.
        key.Click();
        WaitUntil(() => Shown(app.TryFind("FilterChip", seconds: 0.3)), 15, "the filter chip");
        Assert.Equal($"Only {Me}", Name(app.Find("FilterChipText")));
        Assert.Equal("Inbox", Name(app.Find("ListTitle")));
        WaitUntil(() => Name(app.Find("SpectrumKey-" + Me)) == "Show all mailboxes", 10, "the spectrum key to offer all mailboxes");
        App.Wait(800);
        app.Shot("list-filter-chip");

        // The chip clears it.
        app.Click("FilterChip");
        WaitUntil(() => !Shown(app.TryFind("FilterChip", seconds: 0.3)), 15, "the chip to go");
        WaitUntil(() => Name(app.Find("SpectrumKey-" + Me)).StartsWith("Show only", StringComparison.Ordinal), 10, "all mailboxes again");

        // The mailbox in the sidebar is the same filter.
        Nav(app, "Inbox");
        var mb = NavItems(app).First(e => Name(e) == Me || Name(e).StartsWith(Me + ",", StringComparison.Ordinal));
        mb.Click();
        WaitUntil(() => Shown(app.TryFind("FilterChip", seconds: 0.3)) && Name(app.Find("FilterChipText")) == $"Only {Me}", 15, "the chip from the sidebar");
        app.Click("FilterChip");
        WaitUntil(() => !Shown(app.TryFind("FilterChip", seconds: 0.3)), 15, "the chip to go again");
    }

    // ───────────────────────────────────────────── rows ──

    [Theory]
    [InlineData("light")]
    [InlineData("dark")]
    public void List_SearchWordsAreMarked(string theme)
    {
        Skip();
        var st = Stamp();
        Inject($"Quarterly budget {st} review", text: "Hello,\n\nthe budget for next quarter is attached.\n\nTess");
        try
        {
            using var app = Launch(theme);
            WaitForMail(app, $"Quarterly budget {st}");
            var box = app.Find("SearchBox", seconds: 60);
            var query = $"budget {st}";
            for (var i = 0; i < 3; i++)
            {
                box.Click();
                App.Wait(300);
                App.Keys(VirtualKeyShort.CONTROL, VirtualKeyShort.KEY_A);
                App.Type(query);
                App.Wait(400);
                if (box.FindFirstDescendant(c => c.ByControlType(ControlType.Edit))?.Patterns.Value.PatternOrDefault?.Value.ValueOrDefault == query) break;
                app.Window.SetForeground();
            }
            App.Keys(VirtualKeyShort.RETURN);
            WaitUntil(() => Row(app, $"Quarterly budget {st}", 1) is not null, 30, "the search result");
            MoveReal(app.Find("NewMessageButton").BoundingRectangle.Center());
            App.Wait(1000);
            app.Shot("search-highlight");
        }
        finally
        {
            Cleanup(st);
        }
    }

    [Fact]
    public void List_QuickActionsUnderThePointerFetchAheadAndPinnedSections()
    {
        Skip();
        var st = Stamp();
        Inject($"Hover one {st}");
        App.Wait(1200);
        Inject($"Hover two {st}");
        try
        {
            using var app = Launch("light");
            WaitForMail(app, $"Hover one {st}");
            WaitForMail(app, $"Hover two {st}");

            // The pointer on a row: its quick actions, and the conversation fetched ahead after 120 ms.
            var from = App.LogText().Length;
            var archive = Hover(app, $"Hover one {st}");
            Assert.True(Shown(archive));
            App.WaitForLog("prefetch: thread", from, 10);
            App.Wait(400);
            app.Shot("list-hover-actions");
            Assert.Equal("Mark as read", Name(app.Find("RowRead")));
            Assert.Equal("Star", Name(app.Find("RowStar")));

            app.Click("RowStar");
            WaitUntil(() => (bool?)ThreadNow($"Hover one {st}")["flagged"] == true, 20, "the star from the row");
            Hover(app, $"Hover one {st}");
            WaitUntil(() => Name(app.Find("RowStar")) == "Remove star", 10, "the star button to say Remove star");
            app.Click("RowRead");
            WaitUntil(() => (int?)ThreadNow($"Hover one {st}")["unreadCount"] == 0, 20, "read from the row");
            Hover(app, $"Hover one {st}");
            WaitUntil(() => Name(app.Find("RowRead")) == "Mark as unread", 10, "the read button to say Mark as unread");

            // Opening the row uses what was fetched ahead.
            from = App.LogText().Length;
            Hover(app, $"Hover two {st}");
            App.WaitForLog("prefetch: thread", from, 10);
            Row(app, $"Hover two {st}")!.Click();
            App.WaitForLog("prefetch: used for", from, 10);
            WaitSubject(app, s => s?.Contains($"Hover two {st}", StringComparison.Ordinal) == true, "Hover two");

            // Archive from the row, and Undo.
            Hover(app, $"Hover one {st}");
            app.Click("RowArchive");
            WaitRow(app, $"Hover one {st}", false);
            WaitNote(app, "Archived");
            Undo(app);
            WaitRow(app, $"Hover one {st}", true);

            // Pinned conversations under "Pinned", the rest under "Everything else".
            var two = (string)ThreadNow($"Hover two {st}")["id"]!;
            Commands(new JsonObject { ["type"] = "thread.pin", ["threadIds"] = new JsonArray(two), ["pinned"] = true });
            WaitUntil(() => app.TryFind("Pinned", byName: true, root: List(app), seconds: 0.5) is not null, 30, "the Pinned heading");
            WaitUntil(() => app.TryFind("Everything else", byName: true, root: List(app), seconds: 0.5) is not null, 10, "the Everything else heading");
            ScrollTo(app, 0);
            MoveReal(app.Find("NewMessageButton").BoundingRectangle.Center());
            App.Wait(800);
            app.Shot("list-pinned-sections");
            var names = List(app).FindAllChildren(app.By.ByControlType(ControlType.ListItem)).Select(Name).ToList();
            Assert.Equal("Pinned", names[0]);
            Assert.Contains($"Hover two {st}", names[1], StringComparison.Ordinal);
            // Another pinned conversation keeps the headings when this one is unpinned.
            var one = (string)ThreadNow($"Hover one {st}")["id"]!;
            Commands(new JsonObject { ["type"] = "thread.pin", ["threadIds"] = new JsonArray(one), ["pinned"] = true });
            Commands(new JsonObject { ["type"] = "thread.pin", ["threadIds"] = new JsonArray(two), ["pinned"] = false });
            // Unpinned, it moves under "Everything else".
            WaitUntil(() =>
            {
                var now = List(app).FindAllChildren(app.By.ByControlType(ControlType.ListItem)).Select(Name).ToList();
                var rest = now.IndexOf("Everything else");
                var at = now.FindIndex(n => n.Contains($"Hover two {st}", StringComparison.Ordinal));
                return rest >= 0 && at > rest;
            }, 30, "the unpinned conversation under Everything else");
            Commands(new JsonObject { ["type"] = "thread.pin", ["threadIds"] = new JsonArray(one), ["pinned"] = false });
        }
        finally
        {
            Cleanup(st);
        }
    }

    [Theory]
    [InlineData("light")]
    [InlineData("dark")]
    public void List_Avatars(string theme)
    {
        Skip();
        var st = Stamp();
        var mid = Inject($"Avatars {st}", from: "Ada Lovelace <ada@acme-test.example>");
        App.Wait(1500);
        Inject($"Re: Avatars {st}", from: "Grace Hopper <grace@acme-test.example>", inReplyTo: mid);
        try
        {
            using var app = Launch(theme);
            WaitForMail(app, $"Avatars {st}");
            WaitUntil(() => (int?)ThreadNow($"Avatars {st}")["messageCount"] == 2, 60, "the reply in the conversation");
            app.Click("RefreshButton");
            App.Wait(1500);
            Open(app, $"Avatars {st}");
            WaitUntil(() => Shown(app.TryFind("MessageList", seconds: 0.5)), 15, "the message list");
            MoveReal(app.Find("ReaderSubject").BoundingRectangle.Center());
            App.Wait(800);
            app.Shot("reader-avatars");
        }
        finally
        {
            Cleanup(st);
        }
    }

    // ───────────────────────────────────────────── paging ──

    [Theory]
    [InlineData("light")]
    [InlineData("dark")]
    public void List_PagingIndicatorErrorAndTryAgain(string theme)
    {
        Skip();
        using var app = Launch(theme);
        List(app);
        try
        {
            Nav(app, "All mail");
            WaitUntil(() => List(app).FindAllChildren(app.By.ByControlType(ControlType.ListItem)).Length > 5, 30, "All mail");

            // A slow page: "Loading older conversations" at the end of the list.
            File.WriteAllText(PagingHook, "delay 8000");
            // The list fetches ahead of the view: keep going to its end until the slow page shows there.
            WaitUntil(() =>
            {
                ScrollTo(app, 100);
                return Shown(app.TryFind("ListMoreText", seconds: 0.3)) && Name(app.Find("ListMoreText")) == "Loading older conversations";
            }, 40, $"the loading indicator (at {ScrollPercent(app):0}%)");
            App.Wait(500);
            app.Shot("list-loading-older");

            // A failing page: the error with Try again.
            File.WriteAllText(PagingHook, "fail");
            WaitUntil(() =>
            {
                if (!Shown(app.TryFind("ListMoreRetry", seconds: 0.3))) ScrollTo(app, 100);
                return Shown(app.TryFind("ListMoreRetry", seconds: 0.3));
            }, 60, "the paging error");
            Assert.Equal("Couldn't load older conversations.", Name(app.Find("ListMoreText")));
            App.Wait(500);
            app.Shot("list-paging-error");

            // Offline says so.
            File.WriteAllText(PagingHook, "fail offline");
            app.Click("ListMoreRetry");
            WaitUntil(() => Name(app.Find("ListMoreText")) == "Couldn't load older conversations while offline.", 20, "the offline paging error");

            // Try again loads the page.
            File.Delete(PagingHook);
            var from = App.LogText().Length;
            app.Click("ListMoreRetry");
            WaitUntil(() => !Shown(app.TryFind("ListMoreRetry", seconds: 0.3)), 20, "the page to load");
            Assert.DoesNotContain("list: a page failed", App.LogText()[from..], StringComparison.Ordinal);
        }
        finally
        {
            File.Delete(PagingHook);
        }
    }

    // ───────────────────────────────────── scrolling and places ──

    [Fact]
    public void List_ScrollAnchoringAndANewPlaceStartsAtTheTop()
    {
        Skip();
        var st = Stamp();
        try
        {
            using var app = Launch("light");
            List(app);
            Nav(app, "All mail");
            WaitUntil(() => List(app).FindAllChildren(app.By.ByControlType(ControlType.ListItem)).Length > 5, 30, "All mail");
            ScrollTo(app, 30);
            Assert.True(ScrollPercent(app) > 5, "All mail scrolls");
            var top = TopRow(app);
            Assert.NotNull(top);

            // New mail arrives above: what is on screen stays where it is.
            Inject($"Anchor one {st}");
            WaitUntil(() => InView("all", $"Anchor one {st}"), 120, "the new mail in All mail");
            App.Wait(4000);
            Assert.Equal(top, TopRow(app));
            ScrollTo(app, 0);
            WaitRow(app, $"Anchor one {st}", true, 10);

            // At the very top, new mail simply appears.
            Inject($"Anchor two {st}");
            WaitUntil(() => InView("all", $"Anchor two {st}"), 120, "the second new mail");
            WaitRow(app, $"Anchor two {st}", true, 20);
            Assert.True(ScrollPercent(app) <= 0.5, "still at the top");

            // A new place starts at its top, with nothing selected.
            ScrollTo(app, 40);
            var rows = List(app).FindAllChildren(app.By.ByControlType(ControlType.ListItem)).Where(Shown).ToList();
            rows[1].Click();
            App.Wait(400);
            using (Keyboard.Pressing(VirtualKeyShort.CONTROL)) rows[2].Click();
            WaitUntil(() => Name(app.Find("BulkCount")) == "2 selected", 10, "2 selected");
            Nav(app, "Inbox");
            Assert.False(Shown(app.TryFind("BulkCount", seconds: 0.5)));
            Nav(app, "All mail");
            WaitUntil(() => List(app).FindAllChildren(app.By.ByControlType(ControlType.ListItem)).Length > 5, 30, "All mail again");
            Assert.True(ScrollPercent(app) <= 0.5, "a new place starts at its top");
            Assert.False(Shown(app.TryFind("BulkCount", seconds: 0.5)));
        }
        finally
        {
            Cleanup(st);
        }
    }

    // ───────────────────────────────────────────── empty states ──

    [Theory]
    [InlineData("light")]
    [InlineData("dark")]
    public void List_EmptyStatesDownloadingReconnectAndSplit(string theme)
    {
        Skip();
        var st = Stamp();
        _useEngine = false;
        var before = Settings()["splitInbox"]?.GetValue<bool>() ?? false;
        var split = Api(HttpMethod.Post, "/api/v1/splits", new JsonObject { ["name"] = $"Quiet {st}", ["query"] = $"from:nobody-{st}@nowhere.example", ["enabled"] = true });
        var splitId = (string?)split?["id"] ?? (string?)split?["split"]?["id"] ?? throw new InvalidOperationException("no split id: " + split?.ToJsonString());
        SetAccount(new JsonObject { ["splitInbox"] = true });
        try
        {
            void OpenSplit(App app)
            {
                List(app);
                var tab = app.Find("SplitTab-" + splitId, seconds: 60);
                // The new split is last and can sit past the end of the tab strip: bring it in first.
                tab.Patterns.ScrollItem.PatternOrDefault?.ScrollIntoView();
                App.Wait(400);
                if (tab.TryGetClickablePoint(out _)) tab.Click();
                else tab.Patterns.SelectionItem.Pattern.Select();
                WaitUntil(() => Shown(app.TryFind("ListEmptyText", seconds: 0.3)), 20, "the empty split");
                App.Wait(800);
            }

            // Still downloading: progress and how far it is.
            using (var app = LaunchWith(theme, "--dev-mailbox-status", Me + "=backfilling:0.42"))
            {
                OpenSplit(app);
                Assert.Equal("Downloading your mail", Name(app.Find("ListEmptyText")));
                Assert.Equal($"{Me} is 42% done. Conversations show up here as they arrive.", Name(app.Find("ListEmptyBody")));
                Assert.True(Shown(app.Find("ListEmptyProgress")));
                app.Shot("empty-downloading");
            }
            _useEngine = false;

            // Every mailbox needs signing in again.
            using (var app = LaunchWith(theme, "--dev-mailbox-status", Me + "=auth_error", "--dev-mailbox-status", "you@personal.test=auth_error"))
            {
                OpenSplit(app);
                Assert.Equal("This mailbox needs you to sign in again", Name(app.Find("ListEmptyText")));
                Assert.EndsWith("can't get new mail until you reconnect it.", Name(app.Find("ListEmptyBody")), StringComparison.Ordinal);
                Assert.Equal("Reconnect", Name(app.Find("ListEmptyAction")));
                app.Shot("empty-reconnect");
            }
            _useEngine = false;

            // A section with nothing new.
            using (var app = Launch(theme))
            {
                OpenSplit(app);
                Assert.Equal("All caught up here", Name(app.Find("ListEmptyText")));
                Assert.Equal("Nothing new in this section.", Name(app.Find("ListEmptyBody")));
                app.Shot("empty-split");
            }
        }
        finally
        {
            _useEngine = false;
            try { Api(HttpMethod.Delete, "/api/v1/splits/" + splitId); } catch (Exception) { /* best effort */ }
            SetAccount(new JsonObject { ["splitInbox"] = before });
        }
    }

    // ───────────────────────────────────────────── selection ──

    [Fact]
    public void List_ShiftXExtendsTheSelectionAndSelectAll()
    {
        Skip();
        using var app = Launch("light");
        List(app);
        Nav(app, "All mail");
        WaitUntil(() => List(app).FindAllChildren(app.By.ByControlType(ControlType.ListItem)).Count(Shown) > 6, 30, "All mail");
        var rows = List(app).FindAllChildren(app.By.ByControlType(ControlType.ListItem)).Where(Shown).ToList();
        rows[1].Click();
        App.Wait(800);
        TypeKeys("x");
        WaitUntil(() => Name(app.Find("BulkCount")) == "1 selected", 10, "x to select the row");
        for (var i = 0; i < 3; i++) Key(VirtualKeyShort.DOWN);
        Key(VirtualKeyShort.SHIFT, VirtualKeyShort.KEY_X);
        WaitUntil(() => Name(app.Find("BulkCount")) == "4 selected", 10, $"Shift+X to select four ({Name(app.Find("BulkCount"))})");

        // "All 50" (every loaded one) while not all are selected.
        var all = app.Find("BulkSelectAll");
        var text = Name(all);
        Assert.Matches(@"^All [\d.,]+$", text);
        App.Wait(500);
        app.Shot("bulk-select-all-link");
        all.Click();
        var n = text.Split(' ')[1];
        WaitUntil(() => Name(app.Find("BulkCount")) == $"{n} selected", 10, $"all {n} loaded selected");
        Assert.False(Shown(app.TryFind("BulkSelectAll", seconds: 0.5)));
        Key(VirtualKeyShort.ESCAPE);
        WaitUntil(() => !Shown(app.TryFind("BulkCount", seconds: 0.3)), 10, "the selection to end");

        // The select menu: the first 10, then all (loads the rest of All mail first).
        app.Click("SelectButton");
        WaitUntil(() => Shown(app.TryFind("SelectFirst", seconds: 0.5)), 10, "the select menu");
        App.Wait(400);
        app.Click("SelectFirst");
        WaitUntil(() => Shown(app.TryFind("SelectFirst10", seconds: 0.5)), 10, "the Select the first submenu");
        App.Wait(400);
        app.Shot("select-menu-first");
        app.Click("SelectFirst10");
        WaitUntil(() => Name(app.Find("BulkCount")) == "10 selected", 10, "the first 10 selected");
        Assert.True(Shown(app.TryFind("ClearSelection", seconds: 0.5)));
        App.Wait(400);
        app.Shot("select-first-10");
        app.Click("ClearSelection");
        WaitUntil(() => Shown(app.TryFind("SelectButton", seconds: 0.5)), 10, "the select button back");
        app.Click("SelectButton");
        WaitUntil(() => Shown(app.TryFind("SelectEverything", seconds: 0.5)), 10, "the select menu");
        App.Wait(400);
        // Invoked, not clicked: the pointer's way down crosses "Select the first", whose submenu would take the click.
        app.Find("SelectEverything").Patterns.Invoke.Pattern.Invoke();
        WaitUntil(() => Shown(app.TryFind("SelectAllBusy", seconds: 0.2)) || Shown(app.TryFind("BulkCount", seconds: 0.2)), 10, "select all to start");
        WaitUntil(() => int.TryParse(Name(app.Find("BulkCount")).Split(' ')[0], NumberStyles.AllowThousands, CultureInfo.InvariantCulture, out var c) && c > int.Parse(n, NumberStyles.AllowThousands, CultureInfo.InvariantCulture), 60, $"select all past the {n} loaded ({Name(app.Find("BulkCount"))})");
        Assert.False(Shown(app.TryFind("BulkSelectAll", seconds: 0.5)));
        Key(VirtualKeyShort.ESCAPE);
        WaitUntil(() => !Shown(app.TryFind("BulkCount", seconds: 0.3)), 10, "the selection to end");
    }
}
