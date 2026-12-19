using FlaUI.Core.AutomationElements;
using FlaUI.Core.Definitions;
using FlaUI.Core.Tools;
using FlaUI.Core.Input;

namespace Postern.UiTests;

/// <summary>
/// A tour for looking at, not asserting much: the welcome screen (with Postern+), the main window
/// and Settings → Account in English and German, light and dark, with the pointer resting on the
/// controls so hover states show in the screenshots (tour-*.png).
/// </summary>
public partial class MailActionTests
{
    [Theory]
    [InlineData("en", "light")]
    [InlineData("en", "dark")]
    [InlineData("de", "light")]
    [InlineData("de", "dark")]
    public void Tour_WelcomeMainAndAccount(string lang, string theme)
    {
        Skip();
        var tag = $"tour-{lang}";
        var empty = Path.Combine(Path.GetTempPath(), "postern-tour-" + Guid.NewGuid().ToString("N"));
        Directory.CreateDirectory(empty);
        using (var welcome = new App(theme, signedIn: false, lang: lang, env: new Dictionary<string, string> { ["POSTERN_APP_DATA"] = empty }))
        {
            var plus = welcome.Find("PlusContinue", seconds: 30);
            MoveReal(new System.Drawing.Point(welcome.Window.BoundingRectangle.Left + 10, welcome.Window.BoundingRectangle.Top + 60));
            App.Wait(800);
            welcome.Shot($"{tag}-welcome");
            MoveReal(plus.BoundingRectangle.Center());
            App.Wait(800);
            welcome.Shot($"{tag}-welcome-hover-plus");
        }

        using (var app = new App(theme, lang: lang))
        {
        List(app);
        App.Wait(2500);
        var nav = app.Find("NavList").FindAllChildren(app.By.ByControlType(ControlType.ListItem));
        MoveReal(nav[2].BoundingRectangle.Center());
        App.Wait(800);
        app.Shot($"{tag}-hover-nav");
        MoveReal(app.Find("NewMessageButton").BoundingRectangle.Center());
        App.Wait(800);
        app.Shot($"{tag}-hover-new");
        var rows = List(app).FindAllChildren(app.By.ByControlType(ControlType.ListItem)).Where(r => r.BoundingRectangle.Height > 40).ToList();
        MoveReal(rows[1].BoundingRectangle.Center());
        App.Wait(1000);
        app.Shot($"{tag}-hover-row");
        var archive = app.TryFind("ReaderArchive", seconds: 5);
        if (archive is not null)
        {
            MoveReal(archive.BoundingRectangle.Center());
            App.Wait(1200);
            app.Shot($"{tag}-hover-reader-archive");
        }
        }

        using var settings = new App(theme, open: "settings:account", lang: lang);
        var w = settings.FindWindowWhere(x => (x.Title ?? "").StartsWith("Settings") || (x.Title ?? "").StartsWith("Einstellungen"), 60);
        w.SetForeground();
        settings.Find("account-name", root: w, seconds: 60);
        App.Wait(1500);
        settings.Shot($"{tag}-account", w);
        var del = settings.TryFind("account-delete", root: w, seconds: 5);
        if (del is not null)
        {
            del.Patterns.ScrollItem.PatternOrDefault?.ScrollIntoView();
            App.Wait(600);
            MoveReal(del.BoundingRectangle.Center());
            App.Wait(800);
            settings.Shot($"{tag}-account-hover-delete", w);
        }
    }
}
