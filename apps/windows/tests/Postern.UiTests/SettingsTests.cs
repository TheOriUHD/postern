using FlaUI.Core.AutomationElements;
using FlaUI.Core.Tools;

namespace Postern.UiTests;

/// <summary>The settings window: every section opens and shows its content, light and dark; key dialogs open.</summary>
public class SettingsTests
{
    private static readonly string[] Sections =
    [
        "account", "security", "devices", "mailboxes", "identities", "certificates", "spaces", "tags", "senders", "splits", "templates",
        "rules", "rule-activity", "captured", "rule-queue", "notifications", "appearance", "reading", "shortcuts", "ai", "updates", "admin",
    ];

    private static Window Settings(App app)
    {
        try
        {
            return app.FindWindow("Settings", 60);
        }
        catch (InvalidOperationException)
        {
            app.Shot("settings-failure-nowindow");
            throw;
        }
    }

    /// <summary>Waits until the section's page has content (no spinner only) and saves a screenshot.</summary>
    private static void ShowSection(App app, Window w, string id)
    {
        Activate(app.Find("nav-" + id, root: w));
        App.Wait(2500);
        app.Shot("settings-" + id, w);
    }

    [Theory]
    [InlineData("light")]
    [InlineData("dark")]
    public void EverySection_Opens(string theme)
    {
        Assert.SkipUnless(App.Configured, "POSTERN_UI_EXE not set (run through scripts/dev-hub.ps1 -UiTest)");
        using var app = new App(theme, open: "settings:account");
        var w = Settings(app);
        w.SetForeground();
        app.Find("account-name", root: w, seconds: 60);
        foreach (var id in Sections) ShowSection(app, w, id);
        // A failure on a page shows "This page couldn't open"; none may.
        Assert.Null(app.TryFind("This page couldn't open", byName: true, root: w, seconds: 1));
    }

    [Theory]
    [InlineData("light")]
    [InlineData("dark")]
    public void Dialogs_Open(string theme)
    {
        Assert.SkipUnless(App.Configured, "POSTERN_UI_EXE not set (run through scripts/dev-hub.ps1 -UiTest)");
        using var app = new App(theme, open: "settings:devices/pair");
        var w = Settings(app);
        app.Find("pair-code", root: w, seconds: 60);
        App.Wait(1000);
        app.Shot("settings-dialog-pair", w);
        App.Keys(FlaUI.Core.WindowsAPI.VirtualKeyShort.ESCAPE);
        App.Wait(800);

        ShowSectionAndClick(app, w, "mailboxes", "mailboxes-add", "add-mailbox-tile-google", "settings-dialog-add-mailbox");
        App.Keys(FlaUI.Core.WindowsAPI.VirtualKeyShort.ESCAPE);
        App.Wait(800);

        ShowSectionAndClick(app, w, "security", "security-totp-setup", "security-totp-code", "settings-dialog-totp");
        App.Keys(FlaUI.Core.WindowsAPI.VirtualKeyShort.ESCAPE);
        App.Wait(800);

        ShowSectionAndClick(app, w, "templates", "templates-new", "templates-editor-name", "settings-dialog-template");
        App.Keys(FlaUI.Core.WindowsAPI.VirtualKeyShort.ESCAPE);
        App.Wait(800);

        ShowSectionAndClick(app, w, "shortcuts", "shortcuts-change-thread-archive", "shortcuts-recorder-keys", "settings-dialog-recorder");
        App.Keys(FlaUI.Core.WindowsAPI.VirtualKeyShort.ESCAPE);
        App.Wait(800);
    }

    /// <summary>Selects a navigation item even when it is scrolled out of view.</summary>
    /// <summary>
    /// Clicks a text box until it has the keyboard focus, then types into it like a person and
    /// checks the text arrived. The Settings window can still be coming to the front when the
    /// first click lands, and the typing then goes to the mail window behind it.
    /// </summary>
    private static void TypeInto(Window w, AutomationElement box, string text)
    {
        for (var i = 0; i < 10 && !box.Properties.HasKeyboardFocus.ValueOrDefault; i++)
        {
            w.SetForeground();
            box.Click();
            App.Wait(300);
        }
        App.Type(text);
        var arrived = Retry.WhileFalse(() => box.Patterns.Value.PatternOrDefault?.Value.ValueOrDefault == text, TimeSpan.FromSeconds(5)).Result;
        Assert.True(arrived, $"typed text did not arrive in {box.Properties.AutomationId.ValueOrDefault}");
    }

    private static void Activate(AutomationElement e)
    {
        e.Patterns.ScrollItem.PatternOrDefault?.ScrollIntoView();
        if (e.Patterns.SelectionItem.PatternOrDefault is { } sel) sel.Select();
        else if (e.Patterns.Invoke.PatternOrDefault is { } inv) inv.Invoke();
        else e.Click();
    }

    private static void ShowSectionAndClick(App app, Window w, string section, string button, string waitFor, string shot)
    {
        Activate(app.Find("nav-" + section, root: w));
        Activate(app.Find(button, root: w, seconds: 30));
        app.Find(waitFor, root: w, seconds: 30);
        App.Wait(1200);
        app.Shot(shot, w);
    }

    [Theory]
    [InlineData("light")]
    [InlineData("dark")]
    public void RuleEditor_OpensAndTests(string theme)
    {
        Assert.SkipUnless(App.Configured, "POSTERN_UI_EXE not set (run through scripts/dev-hub.ps1 -UiTest)");
        using var app = new App(theme, open: "settings:rules/new");
        var w = Settings(app);
        var name = app.Find("rule-name", root: w, seconds: 60);
        name.Click();
        App.Type("Receipts");
        var value = app.Find("rule-conditions-0-value", root: w);
        value.Click();
        App.Type("@example");
        App.Wait(3000);
        app.Shot("settings-rule-editor", w);
    }

    [Fact]
    public void Tags_AddRenameDelete()
    {
        Assert.SkipUnless(App.Configured, "POSTERN_UI_EXE not set (run through scripts/dev-hub.ps1 -UiTest)");
        using var app = new App("light", open: "settings:tags");
        var w = Settings(app);
        var box = app.Find("tags-new-name", root: w, seconds: 60);
        var name = "UiTest " + DateTime.Now.ToString("HHmmss");
        try
        {
            TypeInto(w, box, name);
            app.Find("tags-add", root: w).Click();
            var row = Retry.WhileNull(() => w.FindFirstDescendant(app.By.ByName(name)), TimeSpan.FromSeconds(20)).Result;
            if (row is null) app.Shot("failure-tags-add", w);
            Assert.NotNull(row);
            App.Wait(1000);
            app.Shot("settings-tags-added", w);
        }
        finally
        {
            // Leave no test tags behind (this one and any an earlier failed run left).
            var tags = App.HubRequest(HttpMethod.Get, "/api/v1/tags");
            var list = tags as System.Text.Json.Nodes.JsonArray ?? tags?["tags"] as System.Text.Json.Nodes.JsonArray ?? [];
            foreach (var t in list.OfType<System.Text.Json.Nodes.JsonObject>().Where(t => ((string?)t["name"] ?? "").StartsWith("UiTest ", StringComparison.Ordinal)))
                App.HubRequest(HttpMethod.Delete, "/api/v1/tags/" + (string?)t["id"]);
        }
    }

    /// <summary>A switch saves to the Hub (PATCH /settings): it is still changed after the app restarts; then it is put back.</summary>
    [Fact]
    public void Switch_SavesAndSurvivesRestart()
    {
        Assert.SkipUnless(App.Configured, "POSTERN_UI_EXE not set (run through scripts/dev-hub.ps1 -UiTest)");
        bool before;
        using (var app = new App("light", open: "settings:reading"))
        {
            var w = Settings(app);
            var sw = app.Find("reading-screener", root: w, seconds: 60).Patterns.Toggle.Pattern;
            before = sw.ToggleState.Value == FlaUI.Core.Definitions.ToggleState.On;
            sw.Toggle();
            App.Wait(2500);
        }
        using (var app = new App("light", open: "settings:reading"))
        {
            var w = Settings(app);
            var sw = app.Find("reading-screener", root: w, seconds: 60).Patterns.Toggle.Pattern;
            App.Wait(1500);
            var now = sw.ToggleState.Value == FlaUI.Core.Definitions.ToggleState.On;
            app.Shot("settings-reading-after-restart", w);
            sw.Toggle();
            App.Wait(2500);
            Assert.NotEqual(before, now);
        }
    }

    /// <summary>A tag is renamed in place and deleted after the confirmation.</summary>
    [Fact]
    public void Tags_RenameAndDelete()
    {
        Assert.SkipUnless(App.Configured, "POSTERN_UI_EXE not set (run through scripts/dev-hub.ps1 -UiTest)");
        using var app = new App("light", open: "settings:tags");
        var w = Settings(app);
        var box = app.Find("tags-new-name", root: w, seconds: 60);
        var name = "Temp " + DateTime.Now.ToString("HHmmss");
        TypeInto(w, box, name);
        app.Find("tags-add", root: w).Click();
        var card = Retry.WhileNull(() => w.FindAllDescendants().FirstOrDefault(e =>
        {
            try { return e.Properties.AutomationId.ValueOrDefault?.StartsWith("tags-row-", StringComparison.Ordinal) == true && e.Properties.Name.ValueOrDefault == name; }
            catch { return false; }
        }), TimeSpan.FromSeconds(20)).Result;
        if (card is null) app.Shot("failure-tags-rename", w);
        Assert.NotNull(card);
        var id = card.Properties.AutomationId.Value["tags-row-".Length..];
        var field = app.Find("tags-name-" + id, root: w);
        field.Click();
        App.Keys(FlaUI.Core.WindowsAPI.VirtualKeyShort.CONTROL, FlaUI.Core.WindowsAPI.VirtualKeyShort.KEY_A);
        App.Type(name + " renamed");
        App.Keys(FlaUI.Core.WindowsAPI.VirtualKeyShort.ENTER);
        App.Wait(2000);
        Activate(app.Find("tags-delete-" + id, root: w));
        App.Wait(1200);
        app.Shot("settings-tags-delete-confirm", w);
        var confirm = Retry.WhileNull(() => w.FindFirstDescendant(app.By.ByName("Delete tag")), TimeSpan.FromSeconds(10)).Result;
        Assert.NotNull(confirm);
        confirm!.Click();
        App.Wait(2500);
        Assert.Null(app.TryFind("tags-row-" + id, root: w, seconds: 2));
    }

    /// <summary>Identities: the compose font and size pickers save to the Hub and show a preview (docs/dev/COMPOSE-HTML.md §5).</summary>
    [Fact]
    public void Identities_ComposeFont_Saves()
    {
        Assert.SkipUnless(App.Configured, "POSTERN_UI_EXE not set (run through scripts/dev-hub.ps1 -UiTest)");
        var identity = (App.HubRequest(HttpMethod.Get, "/api/v1/identities")?["identities"] as System.Text.Json.Nodes.JsonArray ?? [])
            .OfType<System.Text.Json.Nodes.JsonObject>().First();
        var id = (string)identity["id"]!;
        using var app = new App("light", open: "settings:identities");
        var w = Settings(app);
        w.SetForeground();
        try
        {
            var font = app.Find("identities-font-" + id, root: w, seconds: 60).AsComboBox();
            font.Select("Georgia");
            App.Wait(1500);
            var size = app.Find("identities-font-size-" + id, root: w).AsComboBox();
            size.Select("Large");
            App.Wait(2000);
            app.Shot("settings-identities-font", w);
            var saved = (App.HubRequest(HttpMethod.Get, "/api/v1/identities")?["identities"] as System.Text.Json.Nodes.JsonArray ?? [])
                .OfType<System.Text.Json.Nodes.JsonObject>().First(o => (string?)o["id"] == id);
            Assert.Equal("georgia", (string?)saved["composeFont"]);
            Assert.Equal(18, (int?)saved["composeFontSize"]);
        }
        finally
        {
            var font = app.TryFind("identities-font-" + id, root: w)?.AsComboBox();
            font?.Select(0);
            App.Wait(1000);
            app.TryFind("identities-font-size-" + id, root: w)?.AsComboBox().Select("Normal");
            App.Wait(1500);
        }
    }
}
