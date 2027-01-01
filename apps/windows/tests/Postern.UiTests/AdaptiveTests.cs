using FlaUI.Core.AutomationElements;
using FlaUI.Core.Definitions;
using FlaUI.Core.Input;
using FlaUI.Core.WindowsAPI;

namespace Postern.UiTests;

/// <summary>
/// What gives way as the window gets small: the sidebar becomes a rail that opens over the list,
/// the reading pane takes the list's place (with Back, Esc and Alt+Left), and the search filters
/// stay on one line. Resized live, in both directions.
/// </summary>
public partial class MailActionTests
{
    private static void Resize(App app, int width, int height)
    {
        app.Window.Patterns.Transform.Pattern.Move(0, 0);
        app.Window.Patterns.Transform.Pattern.Resize(width, height);
        App.Wait(1200);
    }

    private static bool Visible(App app, string id) => Shown(app.TryFind(id, seconds: 0.5));

    [Theory]
    [InlineData("light", "en")]
    [InlineData("dark", "de")]
    public void List_NarrowWindowGivesTheMailTheRoom(string theme, string lang)
    {
        Skip();
        var stamp = Stamp();
        using var app = new App(theme, lang: lang);
        _current = app;
        _useEngine = false;
        var subject = "Narrow " + stamp;
        List(app);
        Inject(subject);
        WaitForMail(app, subject);

        // Wide: the whole sidebar beside list and reading pane.
        Resize(app, 1400, 800);
        Assert.False(Visible(app, "SidebarButton"));
        Assert.True(Visible(app, "ReaderEmptyText"));
        Assert.True(app.Find("NavList").BoundingRectangle.Width > 200);

        // Medium: a rail of icons, still two panes.
        Resize(app, 1000, 800);
        Assert.True(Visible(app, "SidebarButton"));
        Assert.True(app.Find("NavList").BoundingRectangle.Width < 60);
        Assert.True(Visible(app, "ReaderEmptyText"));

        // The whole sidebar opens over the list, and Esc or choosing closes it.
        app.Click("SidebarButton");
        WaitUntil(() => app.Find("NavList").BoundingRectangle.Width > 200, 10, "the sidebar over the list");
        Keyboard.Press(VirtualKeyShort.ESCAPE);
        Keyboard.Release(VirtualKeyShort.ESCAPE);
        WaitUntil(() => app.Find("NavList").BoundingRectangle.Width < 60, 10, "the rail again");

        // Narrow: no sliver of a reading pane; a conversation opens in the list's place.
        Resize(app, 780, 600);
        Assert.False(Visible(app, "ReaderEmptyText"));
        Assert.True(List(app).BoundingRectangle.Width > 600);
        Row(app, subject, 20)!.Click();
        WaitUntil(() => Visible(app, "ReaderBack"), 15, "the conversation with a way back");
        Assert.False(Visible(app, "ThreadList"));
        Keyboard.Press(VirtualKeyShort.ESCAPE);
        Keyboard.Release(VirtualKeyShort.ESCAPE);
        WaitUntil(() => Visible(app, "ThreadList"), 10, "the list after Esc");

        Row(app, subject, 20)!.Click();
        WaitUntil(() => Visible(app, "ReaderBack"), 15, "the conversation again");
        Keyboard.TypeSimultaneously(VirtualKeyShort.ALT, VirtualKeyShort.LEFT);
        WaitUntil(() => Visible(app, "ThreadList"), 10, "the list after Alt+Left");

        // Open, widen (side by side, same conversation), narrow again (still open).
        Row(app, subject, 20)!.Click();
        WaitSubject(app, s => s?.Contains(subject, StringComparison.Ordinal) == true, subject);
        Resize(app, 1400, 800);
        Assert.True(Visible(app, "ThreadList"));
        Assert.False(Visible(app, "ReaderBack"));
        WaitSubject(app, s => s?.Contains(subject, StringComparison.Ordinal) == true, subject);
        Resize(app, 780, 600);
        Assert.True(Visible(app, "ReaderBack"));
        app.Click("ReaderBack");
        WaitUntil(() => Visible(app, "ThreadList"), 10, "the list after Back");
        // The focus stayed with the mail: the search box didn't get it (and drop its suggestions).
        App.Wait(500);
        Assert.NotEqual("TextBox", app.Automation.FocusedElement().ClassName);

        // Search filters: one line at any width, and a search with few hits lists each mail once.
        app.Window.SetForeground();
        Keyboard.TypeSimultaneously(VirtualKeyShort.CONTROL, VirtualKeyShort.KEY_F);
        App.Wait(600);
        App.Type(stamp);
        Keyboard.Press(VirtualKeyShort.RETURN);
        Keyboard.Release(VirtualKeyShort.RETURN);
        var chips = app.Find("SearchChips", seconds: 20);
        var buttons = chips.FindAllDescendants(app.By.ByControlType(ControlType.Button));
        Assert.True(buttons.Length >= 5);
        Assert.Single(buttons.Select(b => b.BoundingRectangle.Top).Distinct());
        WaitRow(app, subject, true);
        Assert.False(Visible(app, "TopResult"));
        app.Shot("narrow-search-" + lang);
    }

    /// <summary>
    /// Every view's header, also in German at small sizes: the title stands on one line, every button lies
    /// inside the list, and the header leaves the list its height ("Papierkorb leeren" once squeezed the
    /// title to nothing and the header to half the list).
    /// </summary>
    [Theory]
    [InlineData("light", "de")]
    [InlineData("dark", "en")]
    public void List_HeaderFitsInEveryView(string theme, string lang)
    {
        Skip();
        using var app = new App(theme, lang: lang);
        _current = app;
        _useEngine = false;
        List(app);
        string[] views = lang == "de"
            ? ["Posteingang", "Markiert", "Zurückgestellt", "Nachfassen", "Entwürfe", "Gesendet", "Alle E-Mails", "Archiv", "Spam", "Papierkorb"]
            : ["Inbox", "Starred", "Snoozed", "Follow-ups", "Drafts", "Sent", "All mail", "Archive", "Spam", "Trash"];
        var wrong = new List<string>();
        foreach (var (width, height) in new[] { (1400, 900), (1120, 720), (1000, 700), (780, 560) })
        {
            Resize(app, width, height);
            var scale = app.Window.BoundingRectangle.Width / (double)width;
            foreach (var view in views)
            {
                var item = NavItems(app).FirstOrDefault(e => Name(e) == view || Name(e).StartsWith(view + ",", StringComparison.Ordinal));
                if (item is null) { wrong.Add($"{width}: no {view} in the sidebar"); continue; }
                item.Patterns.SelectionItem.Pattern.Select();
                WaitUntil(() => app.TryFind("ListTitle", seconds: 0.5) is { } t && Name(t) == view, 10, view);
                App.Wait(250);
                var title = app.Find("ListTitle").BoundingRectangle;
                var pane = app.TryFind("ThreadList", seconds: 1)?.BoundingRectangle ?? app.Window.BoundingRectangle;
                if (title.Height > 40 * scale || title.Width < 40 * scale) wrong.Add($"{width} {view}: title {title.Width}x{title.Height}");
                foreach (var id in new[] { "FilterButton", "SortButton", "RefreshButton", "SelectButton", "EmptyViewButton" })
                    if (app.TryFind(id, seconds: 0.1) is { } b && Shown(b) && (b.BoundingRectangle.Right > pane.Right + 1 || b.BoundingRectangle.Width < 12))
                        wrong.Add($"{width} {view}: {id} at {b.BoundingRectangle}, list to {pane.Right}");
                // The buttons share the middle of the title's line.
                if (app.TryFind("FilterButton", seconds: 0.1) is { } f && Shown(f) && Math.Abs((f.BoundingRectangle.Top + f.BoundingRectangle.Bottom) / 2.0 - (title.Top + title.Bottom) / 2.0) > 2 * scale)
                    wrong.Add($"{width} {view}: the buttons' middle is not the title's ({f.BoundingRectangle}, {title})");
                if (app.TryFind("SelectButton", seconds: 0.1) is { } s && s.BoundingRectangle.Top - app.Window.BoundingRectangle.Top > 120 * scale)
                    wrong.Add($"{width} {view}: buttons {s.BoundingRectangle.Top - app.Window.BoundingRectangle.Top} below the window's top");
                if (view is "Papierkorb" or "Trash" or "Zurückgestellt") app.Shot($"header-{lang}-{width}-{views.ToList().IndexOf(view)}");
            }
        }
        Assert.True(wrong.Count == 0, string.Join("\n", wrong));
    }

    /// <summary>
    /// A symbol button the pointer is on has a fill that can be seen. Compared on the screen: Windows' own
    /// (white on white) and an override that never took effect both looked right in the code.
    /// </summary>
    [Theory]
    [InlineData("light")]
    [InlineData("dark")]
    public void Buttons_ShowThePointer(string theme)
    {
        Skip();
        using var app = new App(theme);
        _current = app;
        _useEngine = false;
        List(app);
        Resize(app, 1400, 900);
        app.Window.SetForeground();
        foreach (var id in new[] { "RefreshButton", "FilterButton" })
        {
            var r = app.Find(id).BoundingRectangle;
            // Inside the button, beside its symbol.
            double Light()
            {
                using var shot = FlaUI.Core.Capturing.Capture.Rectangle(new System.Drawing.Rectangle(r.Left + 4, r.Top + r.Height / 2 - 2, 3, 3));
                var c = shot.Bitmap.GetPixel(1, 1);
                return (c.R + c.G + c.B) / 3.0;
            }
            App.Point(new System.Drawing.Point(r.Left - 300, r.Bottom + 300));
            App.Wait(500);
            var before = Light();
            App.Point(new System.Drawing.Point(r.Left + r.Width / 2, r.Top + r.Height / 2));
            App.Wait(500);
            var after = Light();
            Assert.True(Math.Abs(after - before) >= 12, $"{id} ({theme}): {before:0} without the pointer, {after:0} with it");
        }
    }

    /// <summary>The settings take the mail's place in the main window; Back and Esc return to the same mail.</summary>
    [Fact]
    public void Settings_OpenInTheMainWindow()
    {
        Skip();
        using var app = new App("light", lang: "de");
        _current = app;
        _useEngine = false;
        List(app);
        Resize(app, 1400, 900);
        app.Window.SetForeground();
        Keyboard.TypeSimultaneously(VirtualKeyShort.CONTROL, VirtualKeyShort.OEM_COMMA);
        app.Find("settings-nav", seconds: 20);
        App.Wait(1500);
        app.Shot("settings-here");
        Assert.Single(app.WindowTitles());
        Assert.False(Visible(app, "ThreadList"));
        Assert.False(Visible(app, "SearchBox"));
        Resize(app, 780, 600);
        app.Shot("settings-here-narrow");
        Keyboard.Press(VirtualKeyShort.ESCAPE);
        Keyboard.Release(VirtualKeyShort.ESCAPE);
        WaitUntil(() => Visible(app, "ThreadList"), 10, "the mail after Esc");
        Assert.Null(app.TryFind("settings-nav", seconds: 0.5));
    }

    /// <summary>A new message in the reading pane, or on a card: written in the main window, set aside, popped out.</summary>
    [Theory]
    [InlineData("pane")]
    [InlineData("corner")]
    public void Compose_InTheMainWindow(string place)
    {
        Skip();
        using var app = new App(place == "pane" ? "light" : "dark", lang: "de", env: new Dictionary<string, string> { ["POSTERN_COMPOSE_PLACE"] = place });
        _current = app;
        _useEngine = false;
        var stamp = Stamp();
        List(app);
        Resize(app, 1400, 900);
        app.Window.SetForeground();
        Keyboard.TypeSimultaneously(VirtualKeyShort.CONTROL, VirtualKeyShort.KEY_N);
        app.Find("ComposeSubject", seconds: 20).Click();
        App.Wait(500);
        App.Type("Hier " + stamp);
        App.Wait(800);
        app.Shot("compose-" + place);
        Assert.Single(app.WindowTitles());
        Assert.Contains(stamp, Name(app.Find("ComposeHereTitle")), StringComparison.Ordinal);
        List(app).FindAllChildren(app.Conversation)[1].Click();
        App.Wait(1500);
        app.Shot("compose-" + place + "-reading");
        if (place == "pane")
        {
            // Reading: the message stepped aside and comes back as it was.
            app.Click("ComposeHereContinue");
            WaitUntil(() => Visible(app, "ComposeSubject"), 10, "the message again");
        }
        else Assert.True(Visible(app, "ComposeSubject"));
        app.Click("ComposeHerePopOut");
        var w = app.FindWindowWhere(x => (x.Title ?? "").Contains(stamp, StringComparison.Ordinal), 30);
        WaitUntil(() => app.TryFind("ComposeHereTitle", seconds: 0.5) is not { } t || !Shown(t), 10, "the mail window free again");
        app.Shot("compose-" + place + "-popped", w);
        w.SetForeground();
        Keyboard.Press(VirtualKeyShort.ESCAPE);
        Keyboard.Release(VirtualKeyShort.ESCAPE);
        WaitUntil(() => app.WindowTitles().Count == 1, 15, "the window closed");
    }
}
