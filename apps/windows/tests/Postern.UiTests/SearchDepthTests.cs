using FlaUI.Core.AutomationElements;
using FlaUI.Core.Definitions;
using FlaUI.Core.Input;
using FlaUI.Core.Tools;
using FlaUI.Core.WindowsAPI;

namespace Postern.UiTests;

/// <summary>
/// Search depth against the dev Hub's seeded mail, with Debug --dev-fake-search answering the
/// endpoints a dev Hub may not have yet (DevSearchFake): the filter chips, "Search all mail
/// instead" from a folder, top results, "Search on server", saving a search to the sidebar and its
/// menu, recent searches with "Clear recent searches", and the Attachments view with its menu.
/// Screenshots: search-*.png.
/// </summary>
public partial class MailActionTests
{
    private static void SearchFor(App app, string query)
    {
        var box = app.Find("SearchBox", seconds: 60);
        for (var i = 0; i < 3; i++)
        {
            app.Window.SetForeground();
            var edit = box.FindFirstDescendant(c => c.ByControlType(ControlType.Edit)) ?? box;
            edit.Click();
            App.Wait(400);
            // Ctrl+A only inside the box: in the list it would select every conversation.
            if (!(edit.Properties.HasKeyboardFocus.ValueOrDefault || box.Properties.HasKeyboardFocus.ValueOrDefault)) continue;
            App.Keys(VirtualKeyShort.CONTROL, VirtualKeyShort.KEY_A);
            App.Type(query);
            App.Wait(400);
            if (box.FindFirstDescendant(c => c.ByControlType(ControlType.Edit))?.Patterns.Value.PatternOrDefault?.Value.ValueOrDefault == query) break;
            app.Window.SetForeground();
        }
        App.Keys(VirtualKeyShort.RETURN);
    }

    [Theory]
    [InlineData("light", "en")]
    [InlineData("dark", "de")]
    public void Search_ChipsTopResultsServerSavedAndAttachments(string theme, string lang)
    {
        Skip();
        var tag = $"search-{lang}-{theme}";
        using var app = new App(theme, lang: lang, extra: ["--dev-fake-search", "1"]);
        _current = app;
        WaitUntil(() => File.Exists(App.EngineFile), 60, "the app's engine");
        _useEngine = true;
        List(app);
        App.Wait(3000);

        // A search with free text: chips, top results, the server row at the end.
        SearchFor(app, "invoice");
        var chips = app.Find("SearchChips", seconds: 20);
        WaitUntil(() => Shown(app.TryFind("ChipFrom", seconds: 1)), 20, "the chips");
        App.Wait(2500);
        MoveReal(app.Find("ChipDate").BoundingRectangle.Center());
        App.Wait(800);
        app.Shot($"{tag}-results");

        // Date chip: the menu, then "Past month" writes after: into the query.
        app.Find("ChipDate").Click();
        App.Wait(800);
        app.Shot($"{tag}-date-menu");
        App.Keys(VirtualKeyShort.ESCAPE);
        App.Wait(400);
        app.Find("ChipAttachment").Click();
        App.Wait(800);
        app.Shot($"{tag}-attachment-menu");
        App.Keys(VirtualKeyShort.DOWN);
        App.Keys(VirtualKeyShort.RETURN);
        App.Wait(2000);
        var q = app.Find("SearchBox").FindFirstDescendant(c => c.ByControlType(ControlType.Edit))?.Patterns.Value.PatternOrDefault?.Value.ValueOrDefault ?? "";
        Assert.Contains("has:", q);
        app.Shot($"{tag}-attachment-on");

        // Unread toggles is:unread; From opens its box.
        app.Find("ChipUnread").Click();
        App.Wait(1500);
        q = app.Find("SearchBox").FindFirstDescendant(c => c.ByControlType(ControlType.Edit))?.Patterns.Value.PatternOrDefault?.Value.ValueOrDefault ?? "";
        Assert.Contains("is:unread", q);
        app.Find("ChipUnread").Click();
        App.Wait(1500);
        app.Find("ChipFrom").Click();
        App.Wait(800);
        App.Type("acme");
        App.Wait(1200);
        app.Shot($"{tag}-from-box");
        App.Keys(VirtualKeyShort.ESCAPE);
        App.Wait(300);
        if (app.TryFind("ChipFromBox", seconds: 0.5) is not null) App.Keys(VirtualKeyShort.ESCAPE);
        App.Wait(600);

        // Search on server: spinner, then what it found and the note for the mailbox that can't.
        SearchFor(app, "invoice");
        App.Wait(2500);
        var server = app.Find("SearchOnServer", seconds: 30);
        server.Patterns.ScrollItem.PatternOrDefault?.ScrollIntoView();
        App.Wait(500);
        server.Click();
        App.Wait(500);
        app.Shot($"{tag}-server-busy");
        WaitUntil(() => app.TryFind("SearchOnServer", seconds: 0.5) is null, 20, "the server answer");
        App.Wait(800);
        app.Shot($"{tag}-server-done");

        // Save the search: it shows under Saved searches with its menu.
        app.Find("SaveSearch").Click();
        var name = app.Find("SaveSearchName", seconds: 10);
        App.Wait(500);
        app.Shot($"{tag}-save-dialog");
        App.Keys(VirtualKeyShort.CONTROL, VirtualKeyShort.KEY_A);
        App.Type("Invoices");
        App.Keys(VirtualKeyShort.RETURN);
        var nav = app.Find("NavList");
        WaitUntil(() => app.TryFindText("Invoices", nav, 1) is not null, 20, "the saved search in the sidebar");
        var saved = app.TryFindText("Invoices", nav, 1)!;
        saved.Click();
        App.Wait(2000);
        saved.RightClick();
        App.Wait(800);
        app.Shot($"{tag}-saved-menu");
        App.Keys(VirtualKeyShort.ESCAPE);
        App.Wait(400);

        // From a folder: the search is scoped, "Search all mail instead" lifts it.
        var sent = nav.FindAllChildren(app.By.ByControlType(ControlType.ListItem)).FirstOrDefault(i => Name(i).StartsWith(lang == "de" ? "Gesendet" : "Sent", StringComparison.Ordinal));
        if (sent is not null)
        {
            sent.Click();
            App.Wait(1500);
            SearchFor(app, "the");
            var all = app.Find("SearchAllMail", seconds: 20);
            App.Wait(1500);
            MoveReal(all.BoundingRectangle.Center());
            App.Wait(800);
            app.Shot($"{tag}-scoped");
            all.Click();
            App.Wait(1500);
            q = app.Find("SearchBox").FindFirstDescendant(c => c.ByControlType(ControlType.Edit))?.Patterns.Value.PatternOrDefault?.Value.ValueOrDefault ?? "";
            Assert.DoesNotContain("in:sent", q);
        }

        // Recent searches, with "Clear recent searches" last.
        var box = app.Find("SearchBox");
        var boxEdit = box.FindFirstDescendant(c => c.ByControlType(ControlType.Edit)) ?? box;
        boxEdit.Click();
        App.Wait(400);
        if (boxEdit.Properties.HasKeyboardFocus.ValueOrDefault)
        {
            App.Keys(VirtualKeyShort.CONTROL, VirtualKeyShort.KEY_A);
            App.Keys(VirtualKeyShort.BACK);
        }
        App.Wait(1500);
        app.Shot($"{tag}-recent");
        App.Keys(VirtualKeyShort.ESCAPE);
        App.Wait(600);

        // Attachments: the list, its kind filter and the row menu.
        var attachments = nav.FindAllChildren(app.By.ByControlType(ControlType.ListItem)).FirstOrDefault(i => Name(i).StartsWith(lang == "de" ? "Anhänge" : "Attachments", StringComparison.Ordinal));
        Assert.NotNull(attachments);
        attachments!.Click();
        var list = app.Find("AttachmentsList", seconds: 20);
        WaitUntil(() => list.FindAllChildren().Length > 0 || Shown(app.TryFind("AttachmentsEmpty", seconds: 0.3)), 30, "the attachments");
        App.Wait(2000);
        app.Shot($"{tag}-attachments");
        var more = app.TryFind("AttachmentMore", seconds: 3);
        if (more is not null)
        {
            more.Click();
            App.Wait(800);
            app.Shot($"{tag}-attachments-menu");
            App.Keys(VirtualKeyShort.ESCAPE);
        }
        app.Find("AttachmentsKind").Click();
        App.Wait(800);
        app.Shot($"{tag}-attachments-kinds");
        App.Keys(VirtualKeyShort.ESCAPE);
        _ = chips;
        _ = name;
    }
}
