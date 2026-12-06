namespace Postern.UiTests;

/// <summary>The first launch: the mail window with mail, light and dark.</summary>
public class SmokeTests
{
    [Theory]
    [InlineData("light")]
    [InlineData("dark")]
    public void MailWindow_ShowsMailAndAConversation(string theme)
    {
        Assert.SkipUnless(App.Configured, "POSTERN_UI_EXE not set (run through scripts/dev-hub.ps1 -UiTest)");
        using var app = new App(theme);
        var list = app.Find("ThreadList", seconds: 120);
        var first = FlaUI.Core.Tools.Retry.WhileNull(() => list.FindFirstChild(app.By.ByControlType(FlaUI.Core.Definitions.ControlType.ListItem)),
            TimeSpan.FromSeconds(30)).Result;
        Assert.NotNull(first);
        first!.Click();
        app.Find("ReaderSubject");
        App.Wait(1500);
        app.Shot("mail-window");
    }
}
