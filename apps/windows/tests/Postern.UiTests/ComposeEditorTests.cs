using System.Runtime.InteropServices;
using System.Text;
using System.Text.Json.Nodes;
using FlaUI.Core.AutomationElements;
using FlaUI.Core.WindowsAPI;

namespace Postern.UiTests;

/// <summary>
/// The compose editor as the web composer (TipTap) behaves: markdown and links while typing and
/// the HTML they turn into, templates (menu and ";shortcut"), "Draft a reply with AI", and the
/// copy of unsaved text that comes back after a crash. Light and dark.
/// </summary>
public partial class ComposeTests
{
    // ───────────────────────────────────────────── helpers ──

    [StructLayout(LayoutKind.Sequential)]
    private struct MouseInput
    {
        public int Dx, Dy;
        public uint MouseData, Flags, Time;
        public nint ExtraInfo;
    }

    [StructLayout(LayoutKind.Sequential)]
    private struct KeybdInput
    {
        public ushort Vk, Scan;
        public uint Flags, Time;
        public nint ExtraInfo;
    }

    [StructLayout(LayoutKind.Explicit)]
    private struct InputUnion
    {
        [FieldOffset(0)] public MouseInput Mi;
        [FieldOffset(0)] public KeybdInput Ki;
    }

    [StructLayout(LayoutKind.Sequential)]
    private struct Input
    {
        public uint Type;
        public InputUnion U;
    }

    [DllImport("user32.dll", SetLastError = true)]
    private static extern uint SendInput(uint count, Input[] inputs, int size);

    /// <summary>
    /// Types text as Unicode characters, whatever the keyboard layout (the build machine's is German,
    /// where ` and ^ are dead keys). The page sees ordinary typing: keypress and input events.
    /// </summary>
    private static void TypeText(string text)
    {
        foreach (var ch in text)
        {
            var down = new Input { Type = 1, U = new InputUnion { Ki = new KeybdInput { Scan = ch, Flags = 0x0004 } } };
            var up = new Input { Type = 1, U = new InputUnion { Ki = new KeybdInput { Scan = ch, Flags = 0x0004 | 0x0002 } } };
            SendInput(2, [down, up], Marshal.SizeOf<Input>());
            Thread.Sleep(25);
        }
        Thread.Sleep(200);
    }

    private static void Enter()
    {
        App.Keys(VirtualKeyShort.RETURN);
        App.Wait(250);
    }

    /// <summary>A Hub request with a JSON body (test device token), for setup and cleanup.</summary>
    private static JsonNode? HubJson(HttpMethod method, string path, JsonNode body)
    {
        using var http = new HttpClient { BaseAddress = new Uri(Environment.GetEnvironmentVariable("POSTERN_UI_HUB")!), Timeout = TimeSpan.FromSeconds(30) };
        http.DefaultRequestHeaders.Authorization = new System.Net.Http.Headers.AuthenticationHeaderValue("Bearer", File.ReadAllText(Environment.GetEnvironmentVariable("POSTERN_UI_TOKEN_FILE")!).Trim());
        http.DefaultRequestHeaders.TryAddWithoutValidation("X-MC-Client", "desktop");
        var r = http.Send(new HttpRequestMessage(method, path) { Content = new StringContent(body.ToJsonString(), Encoding.UTF8, "application/json") });
        var text = r.Content.ReadAsStringAsync().Result;
        Assert.True(r.IsSuccessStatusCode, $"{method} {path}: {(int)r.StatusCode} {text}");
        return text.Length > 0 ? JsonNode.Parse(text) : null;
    }

    /// <summary>The draft with this subject on the Hub (what the compose window saved), or null.</summary>
    private static JsonObject? DraftBySubject(string subject) =>
        (App.HubRequest(HttpMethod.Get, "/api/v1/drafts")?["drafts"] as JsonArray ?? []).OfType<JsonObject>().FirstOrDefault(d => (string?)d["subject"] == subject);

    private static void DeleteDraft(string subject)
    {
        if (DraftBySubject(subject) is { } d) App.HubRequest(HttpMethod.Delete, "/api/v1/drafts/" + (string?)d["id"]);
    }

    private static Window NewMessage(App app)
    {
        WaitForMail(app);
        app.Click("NewMessageButton");
        var w = app.FindWindow("New message", 30);
        app.Find("ComposeFrom", root: w, seconds: 30);
        App.Wait(800);
        return w;
    }

    private static string SubjectText(App app, Window w) => app.Find("ComposeSubject", root: w).Patterns.Value.PatternOrDefault?.Value.ValueOrDefault ?? "";

    private static void WaitSaved(App app, Window w)
    {
        var status = app.Find("ComposeStatus", root: w);
        WaitUntil(() => Name(status) == "Saved", 40, "the draft to be saved (status " + Name(status) + ")");
    }

    // ─────────────────────────────── headings, markdown, links ──

    [Theory]
    [InlineData("light")]
    [InlineData("dark")]
    public void Editor_MarkdownAndLinksWhileTyping_WriteTheSharedHtmlSubset(string theme)
    {
        Skip();
        using var app = new App(theme);
        var w = NewMessage(app);
        var subject = $"Editor UI test {theme} {DateTime.Now:HHmmss}";
        TypeInto(app.Find("ComposeTo", root: w, seconds: 30), Recipient);
        App.Keys(VirtualKeyShort.RETURN);
        TypeInto(app.Find("ComposeSubject", root: w), subject);
        app.Find("ComposeBody", root: w).Click();
        App.Wait(400);
        try
        {
            TypeText("## Heading two"); Enter();
            TypeText("### Heading three"); Enter();
            TypeText("Some **bold** and *it* and ~~gone~~ and `x` here"); Enter();
            TypeText("See example.com and pat@example.org today"); Enter();
            TypeText("https://example.com/path"); Enter();
            TypeText("---");
            TypeText("- bullet"); Enter(); Enter();
            TypeText("3. third"); Enter(); Enter();
            TypeText("> quoted");
            App.Wait(600);
            app.Shot("compose-markdown", w);
            WaitUntil(() => ((string?)DraftBySubject(subject)?["html"] ?? "").Contains("quoted", StringComparison.Ordinal), 40, "the draft with all the text on the Hub");
            // Chromium keeps some typed spaces as &nbsp;; the subset writes them as typed (docs/dev/COMPOSE-HTML.md).
            var html = ((string?)DraftBySubject(subject)?["html"] ?? "").Replace("&nbsp;", " ", StringComparison.Ordinal);
            void Has(string part) => Assert.True(html.Contains(part, StringComparison.Ordinal), $"expected {part} in the saved HTML: {html}");
            Has("<h2>Heading two</h2>");
            Has("<h3>Heading three</h3>");
            Has("<p>Some <b>bold</b> and <i>it</i> and <s>gone</s> and <code>x</code> here</p>");
            Has("<a href=\"https://example.com\">example.com</a>");
            Has("<a href=\"mailto:pat@example.org\">pat@example.org</a> today");
            Has("<a href=\"https://example.com/path\">https://example.com/path</a>");
            Has("<hr>");
            Has("<ul><li>bullet</li></ul>");
            Has("<ol start=\"3\"><li>third</li></ol>");
            Has("<blockquote><p>quoted</p></blockquote>");
            Assert.DoesNotContain("**", html, StringComparison.Ordinal);
            Assert.DoesNotContain("## ", html, StringComparison.Ordinal);
            Assert.DoesNotContain("<strong>", html, StringComparison.Ordinal);
        }
        finally
        {
            DeleteDraft(subject);
        }
    }

    // ───────────────────────────── rich text: the shared subset (docs/dev/COMPOSE-HTML.md) ──

    private static void Select(int chars)
    {
        for (var k = 0; k < chars; k++) App.Keys(VirtualKeyShort.SHIFT, VirtualKeyShort.LEFT);
        App.Wait(200);
    }

    private static void Ctrl(VirtualKeyShort key, bool shift = false)
    {
        if (shift) App.Keys(VirtualKeyShort.CONTROL, VirtualKeyShort.SHIFT, key);
        else App.Keys(VirtualKeyShort.CONTROL, key);
        App.Wait(250);
    }

    /// <summary>Opens a drop-down of the format bar and clicks one of its items (or swatches).</summary>
    private static void FormatMenu(App app, Window w, string button, string item)
    {
        app.Find("ComposeFormat" + button, root: w).Click();
        App.Wait(400);
        var found = app.TryFind(item, root: w, seconds: 4) ?? app.Find(item, seconds: 6);
        found.Click();
        App.Wait(400);
    }

    [Theory]
    [InlineData("light")]
    [InlineData("dark")]
    public void Editor_FontsColoursListsTablesAndPlainText_WriteTheSubset(string theme)
    {
        Skip();
        using var app = new App(theme);
        var w = NewMessage(app);
        var subject = $"Rich text UI test {theme} {DateTime.Now:HHmmss}";
        TypeInto(app.Find("ComposeTo", root: w, seconds: 30), Recipient);
        App.Keys(VirtualKeyShort.RETURN);
        TypeInto(app.Find("ComposeSubject", root: w), subject);
        app.Find("ComposeBody", root: w).Click();
        App.Wait(400);
        try
        {
            // Typed plain first (a style carries on into the next line, as everywhere), then styled line by line.
            TypeText("Red words"); Enter(); TypeText("Georgia line"); Enter(); TypeText("Large line"); Enter(); TypeText("Marked"); Enter();
            void Line(int index)
            {
                Ctrl(VirtualKeyShort.HOME);
                for (var k = 0; k < index; k++) App.Keys(VirtualKeyShort.DOWN);
                App.Keys(VirtualKeyShort.HOME);
                App.Keys(VirtualKeyShort.SHIFT, VirtualKeyShort.END);
                App.Wait(250);
            }
            Line(0); FormatMenu(app, w, "TextColor", "ComposeTextColor-c00000");
            Line(1); FormatMenu(app, w, "Font", "ComposeFont-georgia");
            Line(2); FormatMenu(app, w, "Size", "ComposeSize-18");
            Line(3); FormatMenu(app, w, "Highlight", "ComposeHighlight-ffff00");
            Ctrl(VirtualKeyShort.END);
            TypeText("Centred"); Ctrl(VirtualKeyShort.KEY_E); Enter(); Ctrl(VirtualKeyShort.KEY_L);
            TypeText("Indented"); Ctrl(VirtualKeyShort.KEY_M); Enter(); Ctrl(VirtualKeyShort.KEY_M, shift: true);
            TypeText("- one"); Enter(); App.Keys(VirtualKeyShort.TAB); App.Wait(250); TypeText("nested"); Enter();
            App.Keys(VirtualKeyShort.SHIFT, VirtualKeyShort.TAB); App.Wait(250); TypeText("two"); Enter(); Enter();
            TypeText("x2"); Select(1); Ctrl(VirtualKeyShort.OEM_PERIOD); App.Keys(VirtualKeyShort.END); Enter();
            app.Shot("compose-formatted", w);
            app.Find("ComposeFormatMore", root: w).Click();
            App.Wait(400);
            (app.TryFind("ComposeFormatTable", root: w, seconds: 4) ?? app.Find("ComposeFormatTable")).Click();
            app.Find("Insert", byName: true, root: w, seconds: 10).Click();
            App.Wait(600);
            TypeText("A1"); App.Keys(VirtualKeyShort.RIGHT); TypeText("B1");
            App.Wait(800);
            app.Shot("compose-richtext", w);
            WaitUntil(() => ((string?)DraftBySubject(subject)?["html"] ?? "").Contains("B1", StringComparison.Ordinal), 40, "the draft with the table on the Hub");
            var html = ((string?)DraftBySubject(subject)?["html"] ?? "").Replace("&nbsp;", " ", StringComparison.Ordinal);
            void Has(string part) => Assert.True(html.Contains(part, StringComparison.Ordinal), $"expected {part} in the saved HTML: {html}");
            Has("<p><span style=\"color:#c00000\">Red words</span></p>");
            Has("<p><span style=\"font-family:Georgia, serif\">Georgia line</span></p>");
            Has("<p><span style=\"font-size:18px\">Large line</span></p>");
            Has("<p><span style=\"background-color:#ffff00\">Marked</span></p>");
            Has("<p style=\"text-align:center\">Centred</p>");
            Has("<p style=\"margin-left:40px\">Indented</p>");
            Has("<ul><li>one<ul><li>nested</li></ul></li><li>two</li></ul>");
            Has("<p>x<sup>2</sup></p>");
            Has("<table><tbody><tr><td>A1</td><td>B1</td></tr>");
            Assert.DoesNotContain("<font", html, StringComparison.Ordinal);
            Assert.DoesNotContain("rgb(", html, StringComparison.Ordinal);

            // Plain text: warned once, the draft is saved as text.
            app.Find("ComposeFormatMore", root: w).Click();
            App.Wait(400);
            var plainItem = app.TryFind("ComposePlainText", root: w, seconds: 4) ?? app.Find("ComposePlainText");
            plainItem.Patterns.Toggle.Pattern.Toggle();
            App.Wait(1000);
            app.Find("Switch to plain text", byName: true, root: w, seconds: 10).Click();
            App.Wait(800);
            app.Find("ComposePlainBody", root: w, seconds: 10);
            app.Shot("compose-plaintext", w);
            WaitUntil(() => DraftBySubject(subject)?["plainText"] is JsonValue v && v.GetValue<bool>(), 40, "the draft saved as plain text");
            var text = (string?)DraftBySubject(subject)?["text"] ?? "";
            Assert.Contains("• one", text, StringComparison.Ordinal);
            Assert.Contains("    • nested", text, StringComparison.Ordinal);
            Assert.Equal("", (string?)DraftBySubject(subject)?["html"] ?? "");
        }
        finally
        {
            DeleteDraft(subject);
        }
    }

    /// <summary>The address's compose font shows in the editor but is not written into the HTML (§5).</summary>
    [Fact]
    public void Editor_IdentityComposeFont_ShownNotWritten()
    {
        Skip();
        var identities = (App.HubRequest(HttpMethod.Get, "/api/v1/identities")?["identities"] as JsonArray ?? []).OfType<JsonObject>().ToList();
        var id = (string)identities.First(o => (string?)o["email"] == "you@work.test")["id"]!;
        HubJson(HttpMethod.Patch, "/api/v1/identities/" + id, new JsonObject { ["composeFont"] = "georgia", ["composeFontSize"] = 18 });
        using var app = new App("light");
        var w = NewMessage(app);
        var subject = $"Compose font UI test {DateTime.Now:HHmmss}";
        TypeInto(app.Find("ComposeTo", root: w, seconds: 30), Recipient);
        App.Keys(VirtualKeyShort.RETURN);
        TypeInto(app.Find("ComposeSubject", root: w), subject);
        app.Find("ComposeBody", root: w).Click();
        App.Wait(400);
        try
        {
            TypeText("Written in the address's font");
            App.Wait(800);
            app.Shot("compose-identity-font", w);
            // The font is the editor's, not a mark: Bold stays off.
            Assert.Equal(FlaUI.Core.Definitions.ToggleState.Off, app.Find("ComposeFormatBold", root: w).Patterns.Toggle.Pattern.ToggleState.Value);
            WaitUntil(() => ((string?)DraftBySubject(subject)?["html"] ?? "").Contains("font", StringComparison.Ordinal), 40, "the draft on the Hub");
            var html = (string?)DraftBySubject(subject)?["html"] ?? "";
            Assert.DoesNotContain("font-family", html, StringComparison.Ordinal);
            Assert.DoesNotContain("font-size", html, StringComparison.Ordinal);
        }
        finally
        {
            DeleteDraft(subject);
            HubJson(HttpMethod.Patch, "/api/v1/identities/" + id, new JsonObject { ["composeFont"] = "", ["composeFontSize"] = 0 });
        }
    }

    // ─────────────────────────────────────────────── templates ──

    [Theory]
    [InlineData("light")]
    [InlineData("dark")]
    public void Templates_FromTheMenuAndBySemicolonShortcut(string theme)
    {
        Skip();
        var stamp = $"{theme}{DateTime.Now:HHmmss}";
        var shortcut = "ui" + stamp;
        var tpl = HubJson(HttpMethod.Post, "/api/v1/templates", new JsonObject
        {
            ["name"] = "UI test thanks " + stamp,
            ["shortcut"] = shortcut,
            ["subject"] = "Thanks from the template " + stamp,
            ["html"] = "<p>Thank you for the note.</p>",
        });
        var tplId = (string?)tpl?["id"] ?? (string?)tpl?["template"]?["id"];
        var subject = "Thanks from the template " + stamp;
        try
        {
            using var app = new App(theme);
            var w = NewMessage(app);
            TypeInto(app.Find("ComposeTo", root: w, seconds: 30), Recipient);
            App.Keys(VirtualKeyShort.RETURN);
            app.Find("ComposeBody", root: w).Click();
            App.Wait(300);

            // The menu: label, the template with its shortcut; choosing it fills the empty subject.
            app.Find("ComposeTemplates", root: w, seconds: 20).Click();
            Assert.NotNull(app.TryFindText("Templates — or type ;shortcut", w, seconds: 10));
            var item = app.Find("ComposeTemplate-" + tplId, root: w, seconds: 10);
            App.Wait(500);
            Assert.Equal(";" + shortcut, item.Properties.AcceleratorKey.ValueOrDefault);
            Assert.NotNull(app.TryFindText(";" + shortcut, item, seconds: 2));
            app.Shot("compose-templates-menu", w);
            item.Click();
            WaitUntil(() => SubjectText(app, w) == subject, 10, "the template subject");

            // ;shortcut shows the hint; Tab puts the template in and the shortcut goes.
            app.Find("ComposeBody", root: w).Click();
            App.Keys(VirtualKeyShort.CONTROL, VirtualKeyShort.END);
            Enter();
            TypeText(";" + shortcut);
            // (the hint names the template; "Insert template" alone would also match the toolbar button)
            Assert.NotNull(app.TryFindText("UI test thanks " + stamp, w, seconds: 10));
            app.Shot("compose-template-hint", w);
            App.Keys(VirtualKeyShort.TAB);
            App.Wait(800);
            Assert.Null(app.TryFindText("UI test thanks " + stamp, w, seconds: 1));
            static int Count(string html) => html.Split("Thank you for the note.").Length - 1;
            WaitUntil(() => Count((string?)DraftBySubject(subject)?["html"] ?? "") == 2, 40, "the draft with the template twice");
            var html = (string?)DraftBySubject(subject)?["html"] ?? "";
            Assert.DoesNotContain(";" + shortcut, html, StringComparison.Ordinal);
        }
        finally
        {
            DeleteDraft(subject);
            if (tplId is not null) App.HubRequest(HttpMethod.Delete, "/api/v1/templates/" + tplId);
        }
    }

    // ─────────────────────────────────────────────────────── AI ──

    [Theory]
    [InlineData("light")]
    [InlineData("dark")]
    public void AiDraft_OnlyWithTheCapabilityAndTheSetting(string theme)
    {
        Skip();
        var caps = App.HubRequest(HttpMethod.Get, "/api/v1/info")?["capabilities"] as JsonArray ?? [];
        var hubHasAi = caps.Any(c => (string?)c == "ai");
        try
        {
            // 1. As the dev Hub is (no "ai" capability), with the setting on: no AI button.
            HubJson(HttpMethod.Patch, "/api/v1/settings", new JsonObject { ["account"] = new JsonObject { ["aiEnabled"] = !hubHasAi } });
            using (var app = new App(theme))
            {
                var w = OpenReply(app);
                Assert.Null(app.TryFind("ComposeAiDraft", root: w, seconds: 3));
                CloseUntouched(app, w);
            }

            // 2. With the capability (Debug --dev-capability ai) and the setting on: shown on a reply,
            //    not on a new message; the request goes to the dev Hub, which can't write drafts.
            HubJson(HttpMethod.Patch, "/api/v1/settings", new JsonObject { ["account"] = new JsonObject { ["aiEnabled"] = true } });
            using (var app = new App(theme, extra: ["--dev-capability", "ai"]))
            {
                var w = OpenReply(app);
                var ai = app.Find("ComposeAiDraft", root: w, seconds: 20);
                Assert.Equal("Draft a reply with AI", Name(ai));
                App.Wait(500);
                app.Shot("compose-ai-button", w);
                ai.Click();
                Assert.NotNull(app.TryFindText("Couldn't write a draft", w, seconds: 60));
                App.Wait(500);
                app.Shot("compose-ai-error", w);
                CloseUntouched(app, w);

                app.Window.SetForeground();
                var n = NewMessage(app);
                Assert.Null(app.TryFind("ComposeAiDraft", root: n, seconds: 3));
            }

            // 3. The capability without the setting: hidden.
            HubJson(HttpMethod.Patch, "/api/v1/settings", new JsonObject { ["account"] = new JsonObject { ["aiEnabled"] = false } });
            using (var app = new App(theme, extra: ["--dev-capability", "ai"]))
            {
                var w = OpenReply(app);
                Assert.Null(app.TryFind("ComposeAiDraft", root: w, seconds: 3));
                CloseUntouched(app, w);
            }
        }
        finally
        {
            HubJson(HttpMethod.Patch, "/api/v1/settings", new JsonObject { ["account"] = new JsonObject { ["aiEnabled"] = false } });
        }
    }

    private static Window OpenReply(App app)
    {
        WaitForMail(app);
        var list = app.Find("ThreadList");
        list.FindFirstChild(app.Conversation)!.Click();
        app.Find("ReaderSubject");
        app.Click("MsgReply");
        var w = app.FindWindowWhere(x => x.Title.StartsWith("Re", StringComparison.Ordinal), 30);
        app.Find("ComposeToChip", root: w, seconds: 40);
        WaitUntil(() => w.Title.StartsWith("Re:", StringComparison.Ordinal), 20, "the reply subject");
        App.Wait(1500);
        return w;
    }

    private static void CloseUntouched(App app, Window w)
    {
        w.SetForeground();
        app.Find("ComposeSubject", root: w).Click();
        App.Keys(VirtualKeyShort.ESCAPE);
        var title = w.Title;
        WaitUntil(() => !app.WindowTitles().Contains(title), 20, "the compose window to close");
    }

    // ───────────────────────────────── the copy kept on this computer ──

    [Theory]
    [InlineData("light")]
    [InlineData("dark")]
    public void UnsavedText_ComesBackAfterACrash_OnlyForItsWriter(string theme)
    {
        Skip();
        var subject = $"Recovery UI test {theme} {DateTime.Now:HHmmss}";
        var folder = App.LocalDraftsFolder;
        if (Directory.Exists(folder)) Directory.Delete(folder, true);
        Directory.CreateDirectory(folder);
        // Somebody else's leftover on this computer: never shown, deleted at start.
        var foreign = Path.Combine(folder, Uri.EscapeDataString("mc-compose-draft:local-someone-else") + ".json");
        File.WriteAllText(foreign, new JsonObject
        {
            ["v"] = 1, ["id"] = "local-someone-else", ["userId"] = "usr_someone_else", ["at"] = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds(), ["onServer"] = false,
            ["fields"] = new JsonObject { ["subject"] = "Not yours", ["to"] = new JsonArray(), ["cc"] = new JsonArray(), ["bcc"] = new JsonArray(), ["attachments"] = new JsonArray() },
            ["body"] = "<p>Not yours</p>", ["quote"] = "", ["touched"] = new JsonArray("body"),
        }.ToJsonString());
        try
        {
            using (var app = new App(theme, keepLocalDrafts: true))
            {
                var w = NewMessage(app);
                // Still in Postern's first second: the other person's copy is gone, nothing opened for it.
                WaitUntil(() => !File.Exists(foreign), 30, "the other person's copy to be deleted");
                Assert.DoesNotContain(app.WindowTitles(), t => t.StartsWith("Not yours", StringComparison.Ordinal));
                TypeInto(app.Find("ComposeTo", root: w, seconds: 30), Recipient);
                App.Keys(VirtualKeyShort.RETURN);
                TypeInto(app.Find("ComposeSubject", root: w), subject);
                app.Find("ComposeBody", root: w).Click();
                App.Wait(300);
                TypeText("Typed just before the power went out.");
                // The copy is written 300 ms after the last change; the server save comes at 1.5 s.
                WaitUntil(() => Directory.GetFiles(folder, "*.json").Any(f => File.ReadAllText(f).Contains(subject, StringComparison.Ordinal)), 5, "the copy on this computer");
                app.Crash();
            }
            Assert.Null(DraftBySubject(subject));

            using (var app = new App(theme, keepLocalDrafts: true))
            {
                WaitForMail(app);
                var w = app.FindWindow(subject, 60);
                app.Find("ComposeRestored", root: w, seconds: 30);
                Assert.NotNull(app.TryFindText("Picked up where you left off", w, seconds: 10));
                Assert.Equal(Recipient, Name(app.Find("ComposeToChip", root: w, seconds: 20)));
                App.Wait(800);
                app.Shot("compose-restored", w);
                // Unsaved by definition: it goes to the server at once, and the copy has done its job.
                WaitSaved(app, w);
                Assert.Contains("Typed just before the power went out.", (string?)DraftBySubject(subject)?["html"] ?? "", StringComparison.Ordinal);
                WaitUntil(() => !Directory.GetFiles(folder, "*.json").Any(f => File.ReadAllText(f).Contains(subject, StringComparison.Ordinal)), 10, "the copy to be removed");
                app.Find("ComposeRestoredOk", root: w).Click();
                App.Wait(300);
                Assert.Null(app.TryFindText("Picked up where you left off", w, seconds: 1));
            }
        }
        finally
        {
            DeleteDraft(subject);
            if (Directory.Exists(folder)) Directory.Delete(folder, true);
        }
    }
}
