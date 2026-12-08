using Postern.Core.Settings;

namespace Postern.App.Views.Settings;

/// <summary>Settings → Reading &amp; sending (web: General.tsx ReadingSettings). Synced to all devices.</summary>
public sealed class ReadingPage : SettingsPage
{
    private static readonly (string Value, string Label)[] Swipes =
    [
        ("archive", "Archive"),
        ("trash", "Move to Trash"),
        ("read", "Mark as read or unread"),
        ("flag", "Star"),
        ("snooze", "Snooze"),
        ("none", "Nothing"),
    ];

    private readonly LiveSettings _live = new();
    private readonly PageBuilder _page;
    private bool _built;

    public ReadingPage(SettingsContext ctx) : base(ctx)
    {
        _page = NewPage("Reading & sending", "Synced to all your devices.");
        Hook(() => Ctx.SettingsChanged += OnSettings, () => Ctx.SettingsChanged -= OnSettings);
        if (Ctx.SettingsLoaded) Build();
        else _page.Body.Children.Add(SettingsUi.Spinner());
    }

    private void OnSettings()
    {
        if (!_built)
        {
            if (Ctx.SettingsLoaded) Build();
            return;
        }
        _live.Refresh();
    }

    private void Set(string key, string value) => _ = Ctx.SetAccountAsync(key, value);

    private void Build()
    {
        _built = true;
        _page.Body.Children.Clear();

        var reading = SettingsUi.Section(_page.Body, "Reading", id: "reading-section-reading");
        reading.Children.Add(SettingsUi.Card("Mark as read", null,
            _live.Choice([("immediately", "When opened"), ("delay", "After 2 seconds"), ("never", "Only when I say so")], () => Ctx.A("markReadOnOpen", "immediately"), v => Set("markReadOnOpen", v), "Mark as read", "reading-mark-read"),
            Glyphs.Of(0xE8C3), "reading-mark-read-card"));
        reading.Children.Add(SettingsUi.Card("Pictures in messages", "A picture loaded from the internet can tell the sender that you opened the message. Blocked pictures can be loaded with one click.",
            _live.Choice([("block", "Ask every time"), ("known", "Load from people I know"), ("allow", "Always load")], () => Ctx.A("remoteImages", "known"), v => Set("remoteImages", v), "Pictures in messages", "reading-remote-images"),
            Glyphs.Picture, "reading-remote-images-card"));
        reading.Children.Add(SettingsUi.Card("After archiving or deleting", null,
            _live.Choice([("next", "Open the next (older) conversation"), ("previous", "Open the previous (newer) conversation"), ("list", "Go back to the list")], () => Ctx.A("afterArchive", "next"), v => Set("afterArchive", v), "After archiving or deleting", "reading-after-archive", 260),
            Glyphs.Archive, "reading-after-archive-card"));
        reading.Children.Add(SettingsUi.Card("Split inbox",
            GeneralUi.CaptionWithLink("Shows your Inbox as tabs, such as People, Notifications and Newsletters.", "Choose the tabs", () => Ctx.Navigate("splits"), "reading-split-inbox-tabs"),
            _live.Switch(() => Ctx.ABool("splitInbox"), v => _ = Ctx.SetAccountAsync("splitInbox", v), "Split inbox", "reading-split-inbox"),
            Glyphs.Of(0xE8A9), "reading-split-inbox-card"));
        reading.Children.Add(SettingsUi.Card("Screener", "Holds mail from first-time senders until you let them in.",
            _live.Switch(() => Ctx.ABool("screener"), v => _ = Ctx.SetAccountAsync("screener", v), "Screener", "reading-screener"),
            Glyphs.Filter, "reading-screener-card"));

        var swiping = SettingsUi.Section(_page.Body, "Swiping", "On touch screens and in the phone app. Swiping does nothing with a mouse.", id: "reading-section-swiping");
        swiping.Children.Add(SettingsUi.Card("Swipe left", null,
            _live.Choice(Swipes, () => Ctx.A("swipeLeft", "archive"), v => Set("swipeLeft", v), "Swipe left", "reading-swipe-left"),
            Glyphs.Back, "reading-swipe-left-card"));
        swiping.Children.Add(SettingsUi.Card("Swipe right", null,
            _live.Choice(Swipes, () => Ctx.A("swipeRight", "read"), v => Set("swipeRight", v), "Swipe right", "reading-swipe-right"),
            Glyphs.Forward, "reading-swipe-right-card"));

        var sending = SettingsUi.Section(_page.Body, "Sending", id: "reading-section-sending");
        (string, string)[] undo = [.. new[] { 0, 5, 10, 20, 30 }.Select(n => (n.ToString(), n == 0 ? "Off" : $"{n} seconds"))];
        sending.Children.Add(SettingsUi.Card("Undo send", "How long you have to take a message back.",
            _live.Choice(undo, () => GeneralUi.Int(Ctx.Account, "undoSendSeconds", 10).ToString(), v => _ = Ctx.SetAccountAsync("undoSendSeconds", int.Parse(v)), "Undo send", "reading-undo-send"),
            Glyphs.Undo, "reading-undo-send-card"));
        sending.Children.Add(SettingsUi.Card("Default reply", "What the reply box under a conversation starts.",
            _live.Choice([("reply", "Reply"), ("replyAll", "Reply all")], () => Ctx.A("defaultReply", "reply"), v => Set("defaultReply", v), "Default reply", "reading-default-reply"),
            Glyphs.Reply, "reading-default-reply-card"));
        sending.Children.Add(SettingsUi.Card("Send with",
            _live.Caption(() => Ctx.A("sendShortcut", "mod+enter") == "enter" ? "Enter sends; Shift+Enter starts a new line." : "Enter starts a new line."),
            _live.Choice([("mod+enter", ShortcutModel.Display("mod+enter")), ("enter", ShortcutModel.Display("enter"))], () => Ctx.A("sendShortcut", "mod+enter"), v => Set("sendShortcut", v), "Send with", "reading-send-with"),
            Glyphs.Send, "reading-send-with-card"));

        var kept = SettingsUi.Section(_page.Body, "Where your mail is kept", id: "reading-section-kept");
        kept.Children.Add(SettingsUi.Card("Keep a full copy of my mail on my Hub",
            "The apps on your devices get mail straight from your mail providers. Your Hub keeps your account, mailbox sign-ins and settings in sync and delivers instant notifications; it only fetches mail itself while you use the web app or Apple Watch. Turn this on to have it keep a complete copy as well.",
            _live.Switch(() => Ctx.A("hubMailCopy", "auto") == "always", v => Set("hubMailCopy", v ? "always" : "auto"), "Keep a full copy of my mail on my Hub", "reading-hub-mail-copy"),
            Glyphs.Cloud, "reading-hub-mail-copy-card"));
    }
}
