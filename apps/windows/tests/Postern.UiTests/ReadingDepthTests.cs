using System.Drawing;
using FlaUI.Core.Input;
using FlaUI.Core.WindowsAPI;

namespace Postern.UiTests;

/// <summary>
/// Reading depth (batch 2D): the bubble that shows where a link goes (the WebView2 status bar is
/// off; its text drives our own bubble), the message menu's new entries, the plain-text view and
/// back, text size with Ctrl+plus / Ctrl+0, the message details flyout, and Settings → Import and
/// export.
/// </summary>
public partial class MailActionTests
{
    [Fact]
    public void Reading_LinkHoverPlainTextZoomAndDetails()
    {
        Skip();
        var st = Stamp();
        var subject = $"Depth {st}";
        InjectHtml(subject,
            "<p><a href=\"https://login.example.net/account?id=1\" style=\"display:block;padding:40px 20px;font-size:28px\">Your account</a></p><p>Second line.</p>",
            "Your account https://login.example.net/account?id=1\n\nSecond line.");
        using var app = Launch("light");
        WaitForMail(app, subject);
        Open(app, subject);
        App.Wait(1500);

        // Hover: the bubble shows the real address with the registrable domain.
        var body = app.Find("MessageBody", seconds: 10);
        var r = body.BoundingRectangle;
        var from0 = App.LogText().Length;
        app.Window.SetForeground();
        MoveReal(new Point(r.Left + 60, r.Top + 30));
        MoveReal(new Point(r.Left + 120, r.Top + 70));
        // (The bubble draws over the WebView; UI Automation doesn't list it there, so the log and the shot tell.)
        App.WaitForLog("reading pane: link hover", from0, 10);
        App.Wait(400);
        app.Shot("link-hover");
        MoveReal(new Point(r.Left + 120, r.Bottom - 20));

        // The message menu's new entries; plain text and back.
        ClickPath(app, "MsgMore");
        foreach (var id in new[] { "MsgMenuDetails", "MsgMenuPlainText", "MsgMenuZoom", "MsgMenuPrintMessage", "MsgMenuPrint", "MsgMenuOpenWindow", "MsgMenuSaveEml", "MsgMenuSavePdf" })
            Assert.NotNull(app.TryFind(id, seconds: 2));
        app.Shot("message-menu-depth");
        Menu(app, "MsgMenuPlainText").Click();
        WaitUntil(() => Shown(app.TryFind("ViewBarText", seconds: 0.5)), 15, "the plain-text bar");
        App.Wait(600);
        app.Shot("plain-text");
        app.Click("ViewBarBack");
        WaitUntil(() => !Shown(app.TryFind("ViewBarText", seconds: 0.5)), 10, "formatted again");

        // Text size.
        // (Inside the message itself the WebView keeps Ctrl+plus for its own zoom.)
        var from = App.LogText().Length;
        App.Keys(VirtualKeyShort.CONTROL, VirtualKeyShort.KEY_0);
        App.WaitForLog("reading pane: text size 100 %", from, 10);
        from = App.LogText().Length;
        App.Keys(VirtualKeyShort.CONTROL, VirtualKeyShort.OEM_PLUS);
        App.WaitForLog("reading pane: text size 110 %", from, 10);
        App.Wait(500);
        app.Shot("text-size-110");
        App.Keys(VirtualKeyShort.CONTROL, VirtualKeyShort.KEY_0);
        App.WaitForLog("reading pane: text size 100 %", from, 10);

        // Details: mailed-by / checks / all headers.
        app.Click("MsgDetails");
        app.Find("MessageDetailsTitle", seconds: 15);
        App.Wait(600);
        app.Shot("message-details");
        App.Keys(VirtualKeyShort.ESCAPE);
    }

    [Fact]
    public void Settings_ImportAndExportPage()
    {
        Skip();
        using var app = new App("light", open: "settings:import-export");
        var w = app.FindWindow("Settings", 60);
        app.Find("import-mailbox", root: w, seconds: 30);
        app.Find("import-folder", root: w);
        app.Find("import-choose", root: w);
        app.Find("export-folder", root: w);
        Assert.False(app.Find("import-start", root: w).IsEnabled, "Import waits for files");
        Assert.True(app.Find("export-start", root: w).IsEnabled, "Export has a folder");
        App.Wait(600);
        app.Shot("settings-import-export", w);
    }
}
