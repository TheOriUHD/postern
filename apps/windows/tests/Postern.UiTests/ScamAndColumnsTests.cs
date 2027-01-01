using System.Drawing;
using System.Text;
using System.Text.Json.Nodes;
using FlaUI.Core.AutomationElements;
using FlaUI.Core.Input;
using FlaUI.Core.WindowsAPI;

namespace Postern.UiTests;

/// <summary>
/// Fake-mail warnings and the column layout, with --dev-fake-scam over the dev Hub's mail: the
/// pictures and the header's pointer work (sort, resize, reorder, menu).
/// </summary>
public class ScamAndColumnsTests
{
    private static async Task SeedAsync()
    {
        var marker = Path.Combine(App.Shots, ".scam-seeded");
        if (File.Exists(marker)) return;
        using var http = new HttpClient();
        async Task Send(string from, string subject, string text)
        {
            var body = new JsonObject { ["from"] = from, ["to"] = new JsonArray("you@work.test"), ["subject"] = subject, ["text"] = text };
            var r = await http.PostAsync(App.DevMail + "/send", new StringContent(body.ToJsonString(), Encoding.UTF8, "application/json"));
            Assert.True(r.IsSuccessStatusCode, "devmail /send: " + (int)r.StatusCode);
        }
        await Send("Nina Weber <nina@weber-design.example>", "Drafts for the autumn catalogue", "Hi, the new drafts are ready. Have a look when you have a minute.");
        await Send("PayPal Kundendienst Sicherheitsabteilung <hinweis@paypa1-sicherheit.xyz>", "Please confirm your account", "Confirm your account here: http://paypa1-sicherheit.xyz/login");
        await Task.Delay(1200);
        await Send("DHL Paket <service@dhl.paket-status.x7kqz2.top>", "Your parcel is waiting: pay the 1,99 EUR fee", "Dear customer,\n\nyour parcel could not be delivered. Pay the fee within 24 hours:\nhttp://dhl.paket-status.x7kqz2.test/fee\n\nDHL");
        File.WriteAllText(marker, "1");
        await Task.Delay(6000);
        // A tag and two row colours, so the table's tags column and tint have something to show.
        using var hub = new HttpClient { BaseAddress = new Uri(Environment.GetEnvironmentVariable("POSTERN_UI_HUB")!) };
        hub.DefaultRequestHeaders.Authorization = new System.Net.Http.Headers.AuthenticationHeaderValue("Bearer", File.ReadAllText(Environment.GetEnvironmentVariable("POSTERN_UI_TOKEN_FILE")!).Trim());
        hub.DefaultRequestHeaders.TryAddWithoutValidation("X-MC-Client", "desktop");
        async Task<JsonNode?> Call(HttpMethod method, string path, JsonObject? body = null)
        {
            var r = await hub.SendAsync(new HttpRequestMessage(method, path) { Content = body is null ? null : new StringContent(body.ToJsonString(), Encoding.UTF8, "application/json") });
            Assert.True(r.IsSuccessStatusCode, path + ": " + (int)r.StatusCode);
            return JsonNode.Parse(await r.Content.ReadAsStringAsync());
        }
        // The tag is still there from an earlier run on the same Hub.
        var known = (await Call(HttpMethod.Get, "/api/v1/tags"))!;
        var tag = (known as JsonArray ?? known["tags"]!.AsArray()).FirstOrDefault(t => (string?)t!["name"] == "Catalogue")
            ?? await Call(HttpMethod.Post, "/api/v1/tags", new JsonObject { ["name"] = "Catalogue", ["color"] = "#30a46c" });
        var threads = (await Call(HttpMethod.Get, "/api/v1/threads?view=inbox"))!["threads"]!.AsArray();
        string Id(string subject) => (string)threads.First(t => ((string)t!["subject"]!).Contains(subject))!["id"]!;
        await Call(HttpMethod.Post, "/api/v1/commands", new JsonObject
        {
            ["commands"] = new JsonArray(
                new JsonObject { ["id"] = Guid.NewGuid().ToString(), ["type"] = "thread.tag", ["threadIds"] = new JsonArray(Id("autumn")), ["tagId"] = (string)(tag!["id"] ?? tag["tag"]!["id"])!, ["add"] = true },
                new JsonObject { ["id"] = Guid.NewGuid().ToString(), ["type"] = "thread.color", ["threadIds"] = new JsonArray(Id("autumn")), ["color"] = 3 },
                new JsonObject { ["id"] = Guid.NewGuid().ToString(), ["type"] = "thread.color", ["threadIds"] = new JsonArray(Id("Aggregation")), ["color"] = 4 }),
        });
    }

    private static void Pane(string mode)
    {
        using var http = new HttpClient { BaseAddress = new Uri(Environment.GetEnvironmentVariable("POSTERN_UI_HUB")!) };
        http.DefaultRequestHeaders.Authorization = new System.Net.Http.Headers.AuthenticationHeaderValue("Bearer", File.ReadAllText(Environment.GetEnvironmentVariable("POSTERN_UI_TOKEN_FILE")!).Trim());
        http.DefaultRequestHeaders.TryAddWithoutValidation("X-MC-Client", "desktop");
        var body = new JsonObject { ["account"] = new JsonObject { ["readingPane"] = mode } };
        var r = http.Send(new HttpRequestMessage(HttpMethod.Patch, "/api/v1/settings") { Content = new StringContent(body.ToJsonString(), Encoding.UTF8, "application/json") });
        Assert.True(r.IsSuccessStatusCode, "settings: " + (int)r.StatusCode);
    }

    private static App Start(string layout, string theme = "light", string lang = "en", string? open = null, int w = 1500, int h = 900)
    {
        var app = new App(theme, open: open, lang: lang, extra: ["--dev-fake-scam", layout]);
        if (open is null)
        {
            app.Window.Patterns.Transform.Pattern.Move(20, 20);
            app.Window.Patterns.Transform.Pattern.Resize(w, h);
            App.Wait(4000);
        }
        return app;
    }

    private static AutomationElement Row(App app, string subject) =>
        app.Find("ThreadList").FindAllDescendants(app.By.ByControlType(FlaUI.Core.Definitions.ControlType.ListItem)).First(i => i.Name.Contains(subject));

    [Fact]
    public async Task Columns_HeaderWorks_AndPictures()
    {
        if (!App.Configured) return;
        await SeedAsync();
        Pane("bottom");
        try
        {
            using (var app = Start("columns"))
            {
                Row(app, "Your parcel").Click();
                App.Wait(2500);
                app.Shot("columns-bottom-light");

                var from = App.LogText().Length;
                app.Find("Column-from").Click();
                App.WaitForLog("list: sort by from asc", from, 15);
                App.Wait(1500);
                app.Find("Column-date").Click();
                App.WaitForLog("list: sort by date desc", from, 15);
                App.Wait(1500);

                // Resize: the edge right of "from" 80 px to the right, then back by a double click on it.
                var width = app.Find("Column-from").BoundingRectangle.Width;
                var grip = app.Find("Column-from").BoundingRectangle;
                Drag(new Point(grip.Right - 1, grip.Top + grip.Height / 2), 80);
                var wider = app.Find("Column-from").BoundingRectangle.Width;
                Assert.True(wider > width + 40, $"resize: {width} -> {wider}");
                app.Shot("columns-resized");

                // Reorder: "date" in front of "from".
                var date = app.Find("Column-date").BoundingRectangle;
                var target = app.Find("Column-from").BoundingRectangle;
                from = App.LogText().Length;
                Drag(new Point(date.Left + date.Width / 2, date.Top + date.Height / 2), target.Left + 8 - (date.Left + date.Width / 2));
                App.WaitForLog("list: columns flag,attachment,date,from", from, 15);
                App.Wait(800);
                Assert.True(app.Find("Column-date").BoundingRectangle.Left < app.Find("Column-from").BoundingRectangle.Left);
                app.Shot("columns-reordered");

                app.Find("Column-subject").RightClick();
                App.Wait(800);
                app.Shot("header-menu");
                from = App.LogText().Length;
                app.Find("ColumnToggle-size").Click();
                App.WaitForLog("list: columns", from, 15);
                App.Wait(800);
                Assert.NotNull(app.TryFind("Column-size"));
                app.Find("Column-subject").RightClick();
                app.Find("ColumnReset").Click();
                App.Wait(1000);
                Assert.Null(app.TryFind("Column-size", seconds: 1));

                // Keyboard and multi-select as in rows.
                Row(app, "autumn catalogue").Click();
                Keyboard.Press(VirtualKeyShort.SHIFT);
                App.Keys(VirtualKeyShort.DOWN);
                App.Keys(VirtualKeyShort.DOWN);
                Keyboard.Release(VirtualKeyShort.SHIFT);
                App.Wait(800);
                app.Shot("columns-multiselect");
                App.Keys(VirtualKeyShort.ESCAPE);
                var hovered = Row(app, "confirm your account").BoundingRectangle;
                Mouse.MoveTo(new Point(hovered.Left + hovered.Width / 2, hovered.Top + hovered.Height / 2));
                App.Wait(700);
                app.Shot("columns-hover");
            }
            using (var app = Start("columns", "dark"))
            {
                Row(app, "Your parcel").Click();
                App.Wait(2500);
                app.Shot("columns-bottom-dark");
            }
            Pane("right");
            using (var app = Start("columns", w: 1700, h: 950))
            {
                Row(app, "confirm your account").Click();
                App.Wait(2500);
                app.Shot("columns-right-suspicious");
            }
            using (var app = Start("columns", w: 860, h: 800))
            {
                app.Shot("narrow-window");
            }
            Pane("off");
            using (var app = Start("columns", w: 1100, h: 800))
            {
                app.Shot("columns-pane-off");
                Row(app, "Your parcel").Click();
                App.Wait(2500);
                app.Shot("columns-pane-off-open");
                app.Find("ReaderBack").Click();
                app.Find("NavList").FindFirstDescendant(app.By.ByName("Sent")).Click();
                App.Wait(2500);
                app.Shot("columns-sent");
            }
        }
        finally
        {
            Pane("right");
        }
    }

    [Fact]
    public async Task Warnings_InRows_Banner_AndAiSettings()
    {
        if (!App.Configured) return;
        await SeedAsync();
        Pane("right");
        using (var app = Start("rows", h: 950))
        {
            app.Shot("rows-marks");
            Row(app, "Your parcel").Click();
            App.Wait(3000);
            app.Shot("banner-dangerous");
            // A link in a message that is probably fake is asked about first.
            var link = app.Window.FindFirstDescendant(app.By.ByControlType(FlaUI.Core.Definitions.ControlType.Hyperlink).And(app.By.ByName("http://dhl.paket-status.x7kqz2.test/fee")));
            Assert.NotNull(link);
            var from = App.LogText().Length;
            link.Click();
            App.WaitForLog("link: mismatch confirmation", from, 15);
            App.Wait(800);
            app.Shot("link-confirm");
            App.Keys(VirtualKeyShort.ESCAPE);
            App.Wait(800);
            app.Find("RiskSafe").Click();
            App.Wait(2500);
            Assert.Null(app.TryFind("RiskTitle", seconds: 1));
            app.Shot("banner-marked-safe");
            app.Find("UndoButton").Click();
            App.Wait(2500);
            Assert.NotNull(app.TryFind("RiskTitle"));
            Row(app, "confirm your account").Click();
            App.Wait(2500);
            app.Shot("banner-suspicious");
            app.Find("RiskMoveToSpam").Click();
            App.Wait(1500);
            app.Find("UndoButton").Click();
            App.Wait(2500);
            Assert.NotNull(Row(app, "confirm your account"));
            Row(app, "autumn catalogue").Click();
            App.Wait(2500);
            app.Shot("ai-quiet-line");
            app.Find("MsgMore").Click();
            App.Wait(700);
            app.Shot("menu-check-ai");
            var asked = App.LogText().Length;
            app.Find("MsgMenuCheckAi").Click();
            App.WaitForLog("ai: check ", asked, 10);
            App.Wait(3000);
            app.Shot("ai-checked");
        }
        using (var app = Start("rows", "dark", "de", h: 950))
        {
            Row(app, "Your parcel").Click();
            App.Wait(3000);
            app.Shot("banner-dangerous-dark-de");
        }
        using (var app = Start("rows", "light", "de", open: "settings:ai"))
        {
            var w = app.FindWindow("Settings", 30);
            w.Patterns.Transform.Pattern.Move(10, 0);
            w.Patterns.Transform.Pattern.Resize(1100, 860);
            App.Wait(3000);
            app.Shot("ai-settings-de", w);
        }
        using (var app = Start("rows", "light", "de", open: "settings:appearance"))
        {
            var w = app.FindWindow("Settings", 30);
            w.Patterns.Transform.Pattern.Move(10, 0);
            w.Patterns.Transform.Pattern.Resize(1100, 860);
            App.Wait(2000);
            app.Shot("appearance-de", w);
        }
    }

    [System.Runtime.InteropServices.DllImport("user32.dll")]
    private static extern void mouse_event(uint flags, int dx, int dy, uint data, UIntPtr extra);

    [System.Runtime.InteropServices.DllImport("user32.dll")]
    private static extern int GetSystemMetrics(int index);

    private static void Move(Point p) =>
        // MOUSEEVENTF_MOVE | MOUSEEVENTF_ABSOLUTE
        mouse_event(0x8001, p.X * 65535 / (GetSystemMetrics(0) - 1), p.Y * 65535 / (GetSystemMetrics(1) - 1), 0, UIntPtr.Zero);

    private static void Drag(Point from, int dx)
    {
        // Real input moves (SendInput): a warped cursor gives a captured pointer no positions.
        Move(from);
        App.Wait(200);
        Mouse.Down(MouseButton.Left);
        for (var i = 1; i <= 10; i++)
        {
            Move(new Point(from.X + dx * i / 10, from.Y));
            App.Wait(40);
        }
        App.Wait(150);
        Mouse.Up(MouseButton.Left);
        App.Wait(900);
    }
}
