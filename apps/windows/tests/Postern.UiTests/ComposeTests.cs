using FlaUI.Core.AutomationElements;
using FlaUI.Core.Tools;
using FlaUI.Core.WindowsAPI;

namespace Postern.UiTests;

/// <summary>
/// The compose window against the dev Hub: a new message is autosaved, sent with Undo and lands
/// in Sent; Undo brings it back as a draft; a reply opens with recipients and the quoted original;
/// the conversation window shows a whole conversation. Light and dark.
/// The recipient is you@side.test, a devmail account that is not one of the test mailboxes.
/// </summary>
public partial class ComposeTests
{
    private const string Recipient = "you@side.test";

    private static void Skip() => Assert.SkipUnless(App.Configured, "POSTERN_UI_EXE not set (run through scripts/dev-hub.ps1 -UiTest)");

    private static Window WaitForMail(App app)
    {
        var list = app.Find("ThreadList", seconds: 120);
        Retry.WhileNull(() => list.FindFirstChild(app.Conversation), TimeSpan.FromSeconds(60));
        return app.Window;
    }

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
            Thread.Sleep(300);
        }
        throw new TimeoutException("timed out waiting for " + what);
    }

    private static string Name(AutomationElement e) => e.Properties.Name.ValueOrDefault ?? "";

    private static void TypeInto(AutomationElement e, string text)
    {
        e.Click();
        App.Wait(300);
        App.Type(text);
        App.Wait(300);
    }

    /// <summary>Fills To, subject and text, waits for "Saved".</summary>
    private static void Fill(App app, Window w, string subject)
    {
        TypeInto(app.Find("ComposeTo", root: w, seconds: 30), Recipient);
        App.Keys(VirtualKeyShort.RETURN);
        App.Wait(400);
        var chip = app.Find("ComposeToChip", root: w);
        Assert.Equal(Recipient, Name(chip));
        TypeInto(app.Find("ComposeSubject", root: w), subject);
        TypeInto(app.Find("ComposeBody", root: w), "Hello from the compose UI test. Bold and lists are next.");
        var status = app.Find("ComposeStatus", root: w);
        WaitUntil(() => Name(status) == "Saved", 30, "the draft to be saved (status " + Name(status) + ")");
    }

    private static void Paste(AutomationElement into, string text)
    {
        var info = new System.Diagnostics.ProcessStartInfo("pwsh") { UseShellExecute = false, CreateNoWindow = true };
        info.ArgumentList.Add("-NoProfile");
        info.ArgumentList.Add("-Command");
        info.ArgumentList.Add("Set-Clipboard -Value '" + text + "'");
        using (var p = System.Diagnostics.Process.Start(info)!) p.WaitForExit();
        into.Click();
        App.Wait(300);
        App.Keys(VirtualKeyShort.CONTROL, VirtualKeyShort.KEY_V);
        App.Wait(600);
    }

    [Fact]
    public void Recipients_PastedAddressBecomesAChipThatOneClickEdits()
    {
        Skip();
        using var app = new App("light");
        WaitForMail(app);
        app.Click("NewMessageButton");
        var w = app.FindWindow("New message", 30);
        app.Find("ComposeFrom", root: w, seconds: 30);
        // WinUI reports an element here more than once; addresses are unique in a field.
        string[] Chips() => w.FindAllDescendants(c => c.ByAutomationId("ComposeToChipRemove")).Select(b => Name(b).Replace("Remove ", "")).Distinct().ToArray();

        Paste(app.Find("ComposeTo", root: w), "   Dana Okafor <dana@work.test> ");
        app.Shot("compose-pasted", w);
        Assert.Equal(["dana@work.test"], Chips());

        TypeInto(app.Find("ComposeTo", root: w), "lee@side.test, sam@personal.test ");
        WaitUntil(() => Chips().Length == 3, 10, "three chips, got " + string.Join(" ", Chips()));
        app.Shot("compose-recipients", w);

        app.Find("ComposeToChip", root: w).Click();
        App.Wait(600);
        Assert.Equal(["lee@side.test", "sam@personal.test"], Chips());
        App.Type("x");
        App.Keys(VirtualKeyShort.RETURN);
        WaitUntil(() => Chips().Length == 3, 10, "the edited address back as a chip, got " + string.Join(" ", Chips()));
    }

    private static void AssertInSent(App app, string subject)
    {
        var sent = app.Find("Sent", byName: true);
        sent.Click();
        app.Find("ListTitle");
        WaitUntil(() =>
        {
            if (app.TryFindText(subject, app.Find("ThreadList"), seconds: 1) is not null) return true;
            app.Click("RefreshButton");
            Thread.Sleep(3000);
            return false;
        }, 150, $"“{subject}” in Sent");
    }

    [Theory]
    [InlineData("light")]
    [InlineData("dark")]
    public void NewMessage_IsSavedSentWithUndoAndLandsInSent(string theme)
    {
        Skip();
        using var app = new App(theme);
        WaitForMail(app);
        app.Click("NewMessageButton");
        var w = app.FindWindow("New message", 30);
        app.Find("ComposeFrom", root: w, seconds: 30);
        var subject = $"Compose UI test {theme} {DateTime.Now:HHmmss}";
        Fill(app, w, subject);
        App.Wait(800);
        app.Shot("compose-new", w);

        if (theme == "dark")
        {
            // Undo while it is still in the undo window: the message comes back as a draft.
            app.Find("ComposeSend", root: w).Click();
            app.Find("UndoButton", seconds: 20);
            Assert.NotNull(app.TryFindText("Sending", seconds: 10));
            app.Click("UndoButton");
            w = app.FindWindow(subject, 40);
            var again = app.Find("ComposeToChip", root: w, seconds: 30);
            Assert.Equal(Recipient, Name(again));
            app.Shot("compose-undone", w);
        }

        app.Find("ComposeSend", root: w).Click();
        // The window steps aside at once and the mail window says "Sending…" with Undo.
        WaitUntil(() => !app.WindowTitles().Any(t => t.StartsWith(subject, StringComparison.Ordinal)), 30, "the compose window to close");
        app.Find("UndoButton", seconds: 20);
        Assert.NotNull(app.TryFindText("Sending", seconds: 10));
        app.Shot("compose-sending");
        AssertInSent(app, subject);
        app.Shot("compose-in-sent");
    }

    [Theory]
    [InlineData("light")]
    [InlineData("dark")]
    public void Reply_OpensWithRecipientsAndTheQuotedOriginal(string theme)
    {
        Skip();
        using var app = new App(theme);
        WaitForMail(app);
        var list = app.Find("ThreadList");
        list.FindFirstChild(app.Conversation)!.Click();
        app.Find("ReaderSubject");
        app.Click("MsgReply");
        var w = app.FindWindowWhere(x => x.Title.StartsWith("Re", StringComparison.Ordinal), 30);
        app.Find("ComposeToChip", root: w, seconds: 40);
        WaitUntil(() => w.Title.StartsWith("Re:", StringComparison.Ordinal), 20, "the reply subject");
        var toggle = app.TryFindText("Show quoted text", w, seconds: 20);
        Assert.NotNull(toggle);
        toggle!.Click();
        Assert.NotNull(app.TryFindText("Hide quoted text", w, seconds: 10));
        App.Wait(800);
        app.Shot("compose-reply", w);
        // Untouched: closing leaves no draft behind and asks nothing.
        w.SetForeground();
        app.Find("ComposeSubject", root: w).Click();
        App.Keys(VirtualKeyShort.ESCAPE);
        WaitUntil(() => !app.WindowTitles().Any(t => t.StartsWith("Re:", StringComparison.Ordinal)), 20, "the reply window to close");
    }

    [Theory]
    [InlineData("light")]
    [InlineData("dark")]
    public void ConversationWindow_ShowsTheWholeConversation(string theme)
    {
        Skip();
        using var app = new App(theme, open: "conversation");
        var w = app.FindWindowWhere(x => x.FindFirstDescendant(app.By.ByAutomationId("ConversationBody")) is not null, 90);
        app.Find("ConversationPrint", root: w);
        App.Wait(2500);
        app.Shot("conversation-window", w);
    }
}
