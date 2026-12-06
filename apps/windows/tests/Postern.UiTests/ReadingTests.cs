using System.Text;
using System.Text.Json.Nodes;
using FlaUI.Core.AutomationElements;
using FlaUI.Core.Definitions;
using FlaUI.Core.WindowsAPI;

namespace Postern.UiTests;

/// <summary>
/// The open conversation beyond the actions (web ReadingPane.tsx, ThreadView, MessageBody,
/// SendingReplies, ReplyBar, InlineCompose): "3 of 450+" with Newer / Older (Older loading the next
/// page), the neighbours fetched ahead, the error banner with Try again, the loading skeleton and the
/// body error with Try again, wide mail scaled to fit, the fold of earlier read messages, the reply
/// bar, the reply written in the conversation, "Sending your reply to …", and AI Summarize.
///
/// Broken and slow states come from the app's Debug hook dev-reading.txt beside the engine file
/// ("thread fail", "body delay 4000", "body fail"), like dev-paging.txt for the list.
/// </summary>
public partial class MailActionTests
{
    private static string ReadingHook => Path.Combine(Path.GetDirectoryName(App.EngineFile)!, "dev-reading.txt");

    /// <summary>An HTML message to you@work.test through devmail; returns its Message-ID.</summary>
    private static string InjectHtml(string subject, string html, string text)
    {
        using var http = new HttpClient { BaseAddress = new Uri(App.DevMail), Timeout = TimeSpan.FromSeconds(20) };
        var body = new JsonObject { ["from"] = Sender, ["to"] = new JsonArray(Me), ["subject"] = subject, ["text"] = text, ["html"] = html };
        var r = http.PostAsync("/send", new StringContent(body.ToJsonString(), Encoding.UTF8, "application/json")).Result;
        var answer = r.Content.ReadAsStringAsync().Result;
        Assert.True(r.IsSuccessStatusCode, "devmail /send: " + answer);
        return (string?)JsonNode.Parse(answer)?["messageId"] ?? "";
    }

    private static List<AutomationElement> Messages(App app) =>
        app.Find("MessageList").FindAllChildren(app.By.ByControlType(ControlType.ListItem)).ToList();

    /// <summary>"3 of 450+" (its accessible name says "Conversation 3 of 450+").</summary>
    private static string Pos(App app) => Name(app.Find("ReaderPos")).Replace("Conversation ", "");

    /// <summary>"12 of 450+" → 12.</summary>
    private static int PosAt(App app) => int.Parse(Pos(app).Split(' ')[0].Replace(",", "").Replace(".", ""), System.Globalization.CultureInfo.InvariantCulture);

    // ───────────────────────────────────── position, Newer / Older ──

    [Fact]
    public void Reading_PositionNewerOlderAndTheNeighboursFetchedAhead()
    {
        Skip();
        var st = Stamp();
        Inject($"Position one {st}");
        Inject($"Position two {st}");
        using var app = Launch("light");
        try
        {
            WaitForMail(app, $"Position one {st}");
            WaitForMail(app, $"Position two {st}");
            // The newest conversation, at the top of the Inbox: "1 of {Inbox total}", Newer off.
            var top = List(app).FindAllChildren(app.Conversation).Where(Shown).OrderBy(e => e.BoundingRectangle.Top).First();
            top.Click();
            WaitUntil(() => Shown(app.TryFind("ReaderPos", seconds: 0.5)) && Pos(app).StartsWith("1 of ", StringComparison.Ordinal), 20, "“1 of …”");
            var total = (int?)Api(HttpMethod.Get, "/api/v1/counts")?["views"]?["inbox"]?["total"];
            Assert.Matches(@"^1 of [\d,.]+\+?$", Pos(app));
            if (total is { } t) Assert.Equal($"1 of {t:N0}", Pos(app).Replace('.', ','));
            Assert.Equal("Conversation " + Pos(app), Name(app.Find("ReaderPos")));
            Assert.False(app.Find("ReaderNewer").IsEnabled, "Newer is off at the top");
            Assert.True(app.Find("ReaderOlder").IsEnabled, "Older is on");
            App.Wait(600);
            app.Shot("reader-position");

            // Older opens the next one, fetched ahead while the first was open; Newer goes back.
            var first = Subject(app);
            var from = App.LogText().Length;
            app.Click("ReaderOlder");
            WaitUntil(() => Subject(app) is { } s && s != first, 15, "the next conversation");
            WaitUntil(() => Pos(app).StartsWith("2 of ", StringComparison.Ordinal), 10, "“2 of …”");
            Assert.Contains("prefetch: used for", App.WaitForLog("prefetch: used for", from, 10));
            Assert.True(app.Find("ReaderNewer").IsEnabled, "Newer is on");
            app.Click("ReaderNewer");
            WaitSubject(app, s => s == first, "the first conversation again");
            WaitUntil(() => Pos(app).StartsWith("1 of ", StringComparison.Ordinal), 10, "“1 of …” again");

            // At the last loaded conversation of a long list, Older loads the next page first.
            Nav(app, "All mail");
            WaitUntil(() => List(app).FindAllChildren(app.Conversation).Length > 5, 30, "All mail");
            File.WriteAllText(PagingHook, "fail");
            WaitUntil(() =>
            {
                if (!Shown(app.TryFind("ListMoreRetry", seconds: 0.3))) ScrollTo(app, 100);
                return Shown(app.TryFind("ListMoreRetry", seconds: 0.3));
            }, 60, "the end of the loaded list");
            var last = List(app).FindAllChildren(app.Conversation).Where(Shown).OrderBy(e => e.BoundingRectangle.Bottom).Last();
            last.Click();
            WaitUntil(() => Shown(app.TryFind("ReaderPos", seconds: 0.5)) && Pos(app).Length > 0, 20, "the position of the last row");
            var at = PosAt(app);
            Assert.True(at >= 50, "the last loaded row is at " + Pos(app));
            Assert.EndsWith("+", Pos(app).Replace($"{at:N0} of ", ""), StringComparison.Ordinal);
            var lastSubject = Subject(app);
            File.WriteAllText(PagingHook, "delay 2500");
            from = App.LogText().Length;
            app.Click("ReaderOlder");
            App.WaitForLog("reading pane: older loads the next page", from, 10);
            WaitUntil(() => Subject(app) is { } s && s != lastSubject, 30, "the conversation after the loaded page");
            WaitUntil(() => PosAt(app) == at + 1, 10, $"“{at + 1} of …”");
            App.Wait(500);
            app.Shot("reader-position-older");
        }
        finally
        {
            File.Delete(PagingHook);
            Cleanup(st);
        }
    }

    // ─────────────────────────── error, skeleton, fit and the fold ──

    [Theory]
    [InlineData("light")]
    [InlineData("dark")]
    public void Reading_ErrorSkeletonBodyErrorFitAndFold(string theme)
    {
        Skip();
        var st = Stamp();
        // Five messages answering each other: once read, the middle three fold.
        // Each answer is sent once the Hub has the one before (as in real mail): a burst of
        // replies racing their parents can leave one in a conversation of its own.
        var id = Inject($"Fold {st}", text: "The first message of the conversation.");
        WaitUntil(() => Thread($"Fold {st}") is not null, 60, "the first message on the Hub");
        for (var i = 2; i <= 5; i++)
        {
            id = Inject($"Re: Fold {st}", inReplyTo: id, text: $"Message {i} of the conversation.");
            var n = i;
            WaitUntil(() => (int?)Thread($"Fold {st}")?["messageCount"] >= n, 60, $"message {n} on the Hub");
        }
        InjectHtml($"Wide {st}",
            "<html><body><div style=\"width:1400px;display:flex;font:16px sans-serif\">"
            + "<div style=\"flex:1;background:#e8f0fe;padding:16px\">A newsletter laid out 1400 pixels wide, as some are.</div>"
            + "<div style=\"flex:1;background:#fde8e8;padding:16px;text-align:right\">The right edge of the layout.</div></div></body></html>",
            "A newsletter laid out 1400 pixels wide.");
        using var app = Launch(theme);
        try
        {
            WaitForMail(app, $"Wide {st}");
            WaitForMail(app, $"Fold {st}");
            WaitUntil(() => (int?)ThreadNow($"Fold {st}")["messageCount"] == 5, 90, "the five messages in one conversation");

            // Wide mail is scaled to fit the pane instead of scrolling sideways.
            var from = App.LogText().Length;
            Open(app, $"Wide {st}");
            var fit = App.WaitForLog("reading pane: fit", from, 20);
            Assert.Matches(@"zoom=0\.\d\d", fit);
            App.Wait(800);
            app.Shot("reader-fit");

            // First open: all five unread, nothing folds. Read, the next time the middle three fold.
            Open(app, $"Fold {st}");
            WaitUntil(() => Messages(app).Count == 5, 20, "five messages");
            WaitUntil(() => (int?)ThreadNow($"Fold {st}")["unreadCount"] == 0, 20, "the conversation to be read");
            Open(app, $"Wide {st}");
            Open(app, $"Fold {st}");
            WaitUntil(() => Messages(app).Count == 3, 20, "the fold");
            Assert.Equal("3 earlier messages", Name(Messages(app)[1]));
            App.Wait(600);
            app.Shot("reader-fold");
            Messages(app)[1].Click();
            WaitUntil(() => Messages(app).Count == 5, 10, "all five after the fold is opened");

            // The message's text on its way: the skeleton (an older message, not the one that came with the conversation).
            File.WriteAllText(ReadingHook, "body delay 4000");
            Messages(app)[0].Click();
            WaitUntil(() => Shown(app.TryFind("BodySkeleton", seconds: 0.3)), 5, "the loading skeleton");
            Assert.Equal("Loading the message", Name(app.Find("BodySkeleton")));
            app.Shot("reader-skeleton");
            WaitUntil(() => !Shown(app.TryFind("BodySkeleton", seconds: 0.3)), 15, "the text");

            // It doesn't come: "Couldn't load this message." with Try again.
            File.WriteAllText(ReadingHook, "body fail");
            Messages(app)[1].Click();
            WaitUntil(() => Shown(app.TryFind("BodyRetry", seconds: 0.3)), 10, "the body error");
            Assert.Equal("Couldn't load this message. Something went wrong.", Name(app.Find("BodyMessage")));
            App.Wait(400);
            app.Shot("reader-body-error");
            File.Delete(ReadingHook);
            from = App.LogText().Length;
            app.Click("BodyRetry");
            WaitUntil(() => !Shown(app.TryFind("BodyMessage", seconds: 0.3)), 15, "the text after Try again");

            // The conversation can't be opened: the banner with Try again.
            File.WriteAllText(ReadingHook, "thread fail");
            Row(app, $"Wide {st}", 10)!.Click();
            WaitUntil(() => Shown(app.TryFind("ReaderErrorBar", seconds: 0.3)), 15, "the error banner");
            Assert.NotNull(app.TryFindText("Couldn't open this conversation. Something went wrong.", app.Find("ReaderErrorBar"), 5));
            App.Wait(400);
            app.Shot("reader-error");
            File.Delete(ReadingHook);
            app.Click("ReaderErrorRetry");
            WaitSubject(app, s => s?.Contains($"Wide {st}", StringComparison.Ordinal) == true, "the conversation after Try again");
            Assert.False(Shown(app.TryFind("ReaderErrorBar", seconds: 0.5)), "the banner is gone");
        }
        finally
        {
            File.Delete(ReadingHook);
            Cleanup(st);
        }
    }

    // ───────────────────────────── reply bar, inline reply, sending ──

    [Theory]
    [InlineData("light")]
    [InlineData("dark")]
    public void Reading_ReplyBarInlineReplyAndSending(string theme)
    {
        Skip();
        var st = Stamp();
        var subject = $"Reply here {st}";
        Inject(subject);
        Inject($"Elsewhere {st}");
        var before = Settings();
        using var app = Launch(theme);
        try
        {
            SetAccount(new JsonObject { ["defaultReply"] = "reply", ["undoSendSeconds"] = 10 });
            WaitForMail(app, subject);
            WaitForMail(app, $"Elsewhere {st}");
            Open(app, subject);

            // The bar: "Reply…" (Default reply), Reply all and Forward beside it.
            WaitUntil(() => Name(app.Find("ReplyBarMain")) == "Reply…", 10, "“Reply…”");
            Assert.Equal("Reply all", Name(app.Find("ReplyBarAlt")));
            Assert.Equal("Forward", Name(app.Find("ReplyBarForward")));
            App.Wait(500);
            app.Shot("reply-bar");

            // Default reply "Reply all": the bar follows.
            SetAccount(new JsonObject { ["defaultReply"] = "replyAll" });
            WaitUntil(() => Name(app.Find("ReplyBarMain")) == "Reply all…", 30, "“Reply all…”");
            Assert.Equal("Reply", Name(app.Find("ReplyBarAlt")));
            SetAccount(new JsonObject { ["defaultReply"] = "reply" });
            WaitUntil(() => Name(app.Find("ReplyBarMain")) == "Reply…", 30, "“Reply…” again");

            // The reply is written right here, under the conversation.
            app.Click("ReplyBarMain");
            var body = app.Find("ComposeBody", root: app.Window, seconds: 30);
            Assert.False(Shown(app.TryFind("ReplyBarMain", seconds: 0.5)), "the bar makes room for the reply");
            WaitUntil(() => !Shown(app.TryFind("ComposeSubject", seconds: 0.3)), 15, "a reply here without a subject field");
            TypeInto(body, "Written in the conversation by the Windows UI tests.");
            WaitUntil(() => Name(app.Find("ComposeStatus")) == "Saved", 30, "the reply to be saved");
            App.Wait(500);
            app.Shot("reply-inline");

            // Another conversation: the reply is kept as a draft; back here the bar continues it.
            var from = App.LogText().Length;
            Open(app, $"Elsewhere {st}");
            App.WaitForLog("the reply here is kept as a draft", from, 10);
            Open(app, subject);
            WaitUntil(() => Name(app.Find("ReplyBarMain")) == "Continue your draft…", 30, "“Continue your draft…”");
            App.Wait(400);
            app.Shot("reply-bar-draft");
            app.Click("ReplyBarMain");
            app.Find("ComposeBody", root: app.Window, seconds: 30);
            WaitUntil(() => app.TryFindText("Written in the conversation", app.Window, 0.5) is not null || Name(app.Find("ComposeStatus")).Length > 0, 20, "the draft");

            // Send: "Sending your reply to Tess Tester…" under the conversation until it is sent.
            app.Click("ComposeSend");
            WaitUntil(() => Shown(app.TryFind("SendingReply", seconds: 0.3)), 15, "“Sending your reply to …”");
            Assert.Equal("Sending your reply to Tess Tester…", Name(app.Find("SendingReply")));
            App.Wait(300);
            app.Shot("reply-sending");
            WaitUntil(() => !Shown(app.TryFind("SendingReply", seconds: 0.3)), 60, "the reply to be sent");
            WaitUntil(() => Name(app.Find("ReplyBarMain")) == "Reply…", 30, "the bar after sending");

            // Forward here, then "Open full screen" moves it to a maximized window of its own.
            app.Click("ReplyBarForward");
            var subjectField = app.Find("ComposeSubject", root: app.Window, seconds: 30);
            Assert.StartsWith("Fwd:", subjectField.Patterns.Value.Pattern.Value.Value ?? "", StringComparison.OrdinalIgnoreCase);
            app.Click("ComposeMore");
            Menu(app, "ComposeOpenFull").Click();
            var w = app.FindWindowWhere(x => x.Title.StartsWith("Fwd:", StringComparison.OrdinalIgnoreCase), 30);
            WaitUntil(() => Name(app.Find("ReplyBarMain")) is "Reply…" or "Continue your draft…", 20, "the bar back in the conversation");
            app.Find("ComposeDiscard", root: w, seconds: 20).Click();
            // "Discard this draft?" asks first (the forward was saved).
            (app.TryFind("PrimaryButton", root: w, seconds: 5) ?? app.TryFind("Discard", byName: true, root: w, seconds: 2))?.Click();
            WaitUntil(() => !app.WindowTitles().Any(t => t.StartsWith("Fwd:", StringComparison.OrdinalIgnoreCase)), 30, "the forward to be discarded");
        }
        finally
        {
            SetAccount(new JsonObject { ["defaultReply"] = (string?)before["defaultReply"] ?? "reply", ["undoSendSeconds"] = (int?)before["undoSendSeconds"] ?? 10 });
            DeleteDrafts(st);
            Cleanup(st);
        }
    }

    // ─────────────────────────────────────────────── AI summary ──

    [Theory]
    [InlineData("light")]
    [InlineData("dark")]
    public void Reading_AiSummarize_OnlyWithTheCapabilityAndTheSetting(string theme)
    {
        Skip();
        var st = Stamp();
        Inject($"Summarize me {st}");
        var caps = App.HubRequest(HttpMethod.Get, "/api/v1/info")?["capabilities"] as JsonArray ?? [];
        var hubHasAi = caps.Any(c => (string?)c == "ai");
        try
        {
            // The dev Hub has no "ai": hidden even with the setting on.
            _useEngine = false;
            SetAccount(new JsonObject { ["aiEnabled"] = true });
            if (!hubHasAi)
                using (var app = Launch(theme))
                {
                    WaitForMail(app, $"Summarize me {st}");
                    Open(app, $"Summarize me {st}");
                    Assert.False(Shown(app.TryFind("AiSummarize", seconds: 3)), "no Summarize without the capability");
                }

            // With the capability (Debug --dev-capability ai) and the setting on: Summarize; the dev
            // Hub has no AI provider, so the request answers an error, with Try again; Dismiss.
            using (var app = LaunchWith(theme, "--dev-capability", "ai"))
            {
                WaitForMail(app, $"Summarize me {st}");
                Open(app, $"Summarize me {st}");
                var button = app.Find("AiSummarize", seconds: 20);
                Assert.Equal("Summarize", Name(button));
                App.Wait(400);
                app.Shot("reader-ai-button");
                var from = App.LogText().Length;
                button.Click();
                App.WaitForLog("ai: summarize ", from, 10);
                WaitUntil(() => Shown(app.TryFind("AiSummaryRetry", seconds: 0.3)), 120, "the summary's answer");
                Assert.StartsWith("Couldn't summarize this conversation. ", Name(app.Find("AiSummaryText")));
                App.Wait(400);
                app.Shot("reader-ai-error");
                from = App.LogText().Length;
                app.Click("AiSummaryRetry");
                App.WaitForLog("ai: summarize ", from, 10);
                WaitUntil(() => Shown(app.TryFind("AiSummaryRetry", seconds: 0.3)), 120, "the second answer");
                app.Click("AiSummaryDismiss");
                WaitUntil(() => Shown(app.TryFind("AiSummarize", seconds: 0.3)) && !Shown(app.TryFind("AiSummaryText", seconds: 0.3)), 10, "Summarize again after Dismiss");

                // The AI buttons setting off: hidden at once.
                SetAccount(new JsonObject { ["aiEnabled"] = false });
                WaitUntil(() => !Shown(app.TryFind("AiSummarize", seconds: 0.3)), 30, "Summarize to go with the setting");
            }
        }
        finally
        {
            _useEngine = false;
            SetAccount(new JsonObject { ["aiEnabled"] = false });
            Cleanup(st);
        }
    }
}
