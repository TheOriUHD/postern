using Postern.Core.Localization;
using Postern.Core.Settings;

namespace Postern.App.Views.Settings;

/// <summary>Settings → Reading &amp; sending (web: General.tsx ReadingSettings). Synced to all devices.</summary>
public sealed class ReadingPage : SettingsPage
{
    private static readonly (string Value, string Label)[] Swipes =
    [
        ("archive", Loc.Get("Reading_SwipeArchive")),
        ("trash", Loc.Get("Reading_SwipeTrash")),
        ("read", Loc.Get("Reading_SwipeRead")),
        ("flag", Loc.Get("Reading_SwipeStar")),
        ("snooze", Loc.Get("Reading_SwipeSnooze")),
        ("none", Loc.Get("Reading_SwipeNone")),
    ];

    /// <summary>A long (full) swipe: the short swipe's action, or one of its own.</summary>
    private static readonly (string Value, string Label)[] LongSwipes = [("same", Loc.Get("Reading_SwipeSame")), .. Swipes];

    private static readonly (string Value, string Label)[] WeekendDays =
    [
        ("sat", System.Globalization.CultureInfo.CurrentCulture.DateTimeFormat.GetDayName(DayOfWeek.Saturday)),
        ("sun", System.Globalization.CultureInfo.CurrentCulture.DateTimeFormat.GetDayName(DayOfWeek.Sunday)),
    ];

    private readonly LiveSettings _live = new();
    private readonly PageBuilder _page;
    private bool _built;

    public ReadingPage(SettingsContext ctx) : base(ctx)
    {
        _page = NewPage(Loc.Get("Reading_Title"), Loc.Get("Reading_Subtitle"));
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

    private SnoozeTimes Times() => SnoozeTimes.From(Ctx.Account["snoozeTimes"]);

    private void SetTimes(SnoozeTimes t) => _ = Ctx.SetAccountAsync("snoozeTimes", t.ToJson());

    private string Clock() => Ctx.A("timeFormat", "system") switch
    {
        "12h" => "12HourClock",
        "24h" => "24HourClock",
        _ => System.Globalization.CultureInfo.CurrentCulture.DateTimeFormat.ShortTimePattern.Contains('H') ? "24HourClock" : "12HourClock",
    };

    private void Build()
    {
        _built = true;
        _page.Body.Children.Clear();

        var reading = SettingsUi.Section(_page.Body, Loc.Get("Reading_SectionReading"), id: "reading-section-reading");
        reading.Children.Add(SettingsUi.Card(Loc.Get("Reading_MarkRead"), null,
            _live.Choice([("immediately", Loc.Get("Reading_MarkOpened")), ("delay", Loc.Get("Reading_MarkDelay")), ("never", Loc.Get("Reading_MarkNever"))], () => Ctx.A("markReadOnOpen", "immediately"), v => Set("markReadOnOpen", v), Loc.Get("Reading_MarkRead"), "reading-mark-read"),
            Glyphs.Of(0xE8C3), "reading-mark-read-card"));
        reading.Children.Add(SettingsUi.Card(Loc.Get("Reading_Pictures"), Loc.Get("Reading_PicturesDesc"),
            _live.Choice([("block", Loc.Get("Reading_PicturesBlock")), ("known", Loc.Get("Reading_PicturesKnown")), ("allow", Loc.Get("Reading_PicturesAllow"))], () => Ctx.A("remoteImages", "known"), v => Set("remoteImages", v), Loc.Get("Reading_Pictures"), "reading-remote-images"),
            Glyphs.Picture, "reading-remote-images-card"));
        reading.Children.Add(SettingsUi.Card(Loc.Get("Reading_AfterArchive"), null,
            _live.Choice([("next", Loc.Get("Reading_AfterNext")), ("previous", Loc.Get("Reading_AfterPrevious")), ("list", Loc.Get("Reading_AfterList"))], () => Ctx.A("afterArchive", "next"), v => Set("afterArchive", v), Loc.Get("Reading_AfterArchive"), "reading-after-archive", 260),
            Glyphs.Archive, "reading-after-archive-card"));
        reading.Children.Add(SettingsUi.Card(Loc.Get("Reading_Split"),
            GeneralUi.CaptionWithLink(Loc.Get("Reading_SplitDesc"), Loc.Get("Reading_SplitLink"), () => Ctx.Navigate("splits"), "reading-split-inbox-tabs"),
            _live.Switch(() => Ctx.ABool("splitInbox"), v => _ = Ctx.SetAccountAsync("splitInbox", v), Loc.Get("Reading_Split"), "reading-split-inbox"),
            Glyphs.Of(0xE8A9), "reading-split-inbox-card"));
        reading.Children.Add(SettingsUi.Card(Loc.Get("Reading_Screener"), Loc.Get("Reading_ScreenerDesc"),
            _live.Switch(() => Ctx.ABool("screener"), v => _ = Ctx.SetAccountAsync("screener", v), Loc.Get("Reading_Screener"), "reading-screener"),
            Glyphs.Filter, "reading-screener-card"));
        if (Ctx.Has(Postern.Core.Models.Caps.Nudges))
            reading.Children.Add(SettingsUi.Card(Loc.Get("Reading_Nudges"), Loc.Get("Reading_NudgesDesc"),
                _live.Switch(() => Ctx.ABool("nudges", true), v => _ = Ctx.SetAccountAsync("nudges", v), Loc.Get("Reading_Nudges"), "reading-nudges"),
                Glyphs.Of(0xE823), "reading-nudges-card"));
        if (Ctx.Has(Postern.Core.Models.Caps.ReadReceipts))
            reading.Children.Add(SettingsUi.Card(Loc.Get("Reading_Receipts"), Loc.Get("Reading_ReceiptsDesc"),
                _live.Choice([("ask", Loc.Get("Reading_ReceiptsAsk")), ("never", Loc.Get("Reading_ReceiptsNever"))], () => Ctx.A("readReceipts", "ask"), v => Set("readReceipts", v), Loc.Get("Reading_Receipts"), "reading-read-receipts"),
                Glyphs.Of(0xE8C3), "reading-read-receipts-card"));

        // Privacy and safety: links, pictures in direct mode, phishing reports.
        var privacy = SettingsUi.Section(_page.Body, Loc.Get("Reading_SectionPrivacy"), id: "reading-section-privacy");
        privacy.Children.Add(SettingsUi.Card(Loc.Get("Reading_StripLinks"), Loc.Get("Reading_StripLinksDesc"),
            _live.Switch(() => Ctx.ABool("stripLinkTracking", true), v => _ = Ctx.SetAccountAsync("stripLinkTracking", v), Loc.Get("Reading_StripLinks"), "reading-strip-links"),
            Glyphs.Of(0xE71B), "reading-strip-links-card"));
        if (Ctx.IsEngine)
        {
            // Direct mode only: this computer's engine loads pictures itself unless it goes through the Hub.
            privacy.Children.Add(SettingsUi.Card(Loc.Get("Reading_ImagesThroughHub"), Loc.Get("Reading_ImagesThroughHubDesc"),
                _live.Switch(() => Ctx.DBool("imagesThroughHub", false), v => _ = Ctx.SetDeviceAsync("imagesThroughHub", v), Loc.Get("Reading_ImagesThroughHub"), "reading-images-through-hub"),
                Glyphs.Picture, "reading-images-through-hub-card"));
        }
        var report = SettingsUi.SavedTextBox(Ctx, Ctx.A("phishingReportAddress"), v =>
        {
            if (v.Length > 0 && !SettingsValidation.IsValidEmail(v)) throw new Postern.Core.Api.PosternApiException(null, "invalid_input", Loc.Format("Reading_PhishingBadAddress", v));
            return Ctx.SetAccountAsync("phishingReportAddress", v);
        }, Loc.Get("Reading_PhishingTo"), "abuse@example.com", id: "reading-phishing-address");
        privacy.Children.Add(SettingsUi.Card(Loc.Get("Reading_PhishingTo"), Loc.Get("Reading_PhishingToDesc"), report, Glyphs.Of(0xEA18), "reading-phishing-address-card"));

        var swiping = SettingsUi.Section(_page.Body, Loc.Get("Reading_Swiping"), Loc.Get("Reading_SwipingDesc"), id: "reading-section-swiping");
        swiping.Children.Add(SettingsUi.Card(Loc.Get("Reading_SwipeLeft"), null,
            _live.Choice(Swipes, () => Ctx.A("swipeLeft", "archive"), v => Set("swipeLeft", v), Loc.Get("Reading_SwipeLeft"), "reading-swipe-left"),
            Glyphs.Back, "reading-swipe-left-card"));
        swiping.Children.Add(SettingsUi.Card(Loc.Get("Reading_SwipeLeftLong"), Loc.Get("Reading_SwipeLongDesc"),
            _live.Choice(LongSwipes, () => Ctx.A("swipeLeftLong", "same"), v => Set("swipeLeftLong", v), Loc.Get("Reading_SwipeLeftLong"), "reading-swipe-left-long"),
            Glyphs.Back, "reading-swipe-left-long-card"));
        swiping.Children.Add(SettingsUi.Card(Loc.Get("Reading_SwipeRight"), null,
            _live.Choice(Swipes, () => Ctx.A("swipeRight", "read"), v => Set("swipeRight", v), Loc.Get("Reading_SwipeRight"), "reading-swipe-right"),
            Glyphs.Forward, "reading-swipe-right-card"));
        swiping.Children.Add(SettingsUi.Card(Loc.Get("Reading_SwipeRightLong"), Loc.Get("Reading_SwipeLongDesc"),
            _live.Choice(LongSwipes, () => Ctx.A("swipeRightLong", "same"), v => Set("swipeRightLong", v), Loc.Get("Reading_SwipeRightLong"), "reading-swipe-right-long"),
            Glyphs.Forward, "reading-swipe-right-long-card"));

        // The times the snooze menu offers (Tomorrow, This evening, This weekend, Next week).
        var snooze = SettingsUi.Section(_page.Body, Loc.Get("Reading_SnoozeTimes"), Loc.Get("Reading_SnoozeTimesDesc"), id: "reading-section-snooze");
        snooze.Children.Add(SettingsUi.Card(Loc.Get("Reading_SnoozeMorning"), Loc.Get("Reading_SnoozeMorningDesc"),
            _live.Time(() => Times().Morning, v => SetTimes(Times() with { Morning = v }), Clock, Loc.Get("Reading_SnoozeMorning"), "reading-snooze-morning"),
            Glyphs.Clock, "reading-snooze-morning-card"));
        snooze.Children.Add(SettingsUi.Card(Loc.Get("Reading_SnoozeEvening"), Loc.Get("Reading_SnoozeEveningDesc"),
            _live.Time(() => Times().Evening, v => SetTimes(Times() with { Evening = v }), Clock, Loc.Get("Reading_SnoozeEvening"), "reading-snooze-evening"),
            Glyphs.Clock, "reading-snooze-evening-card"));
        snooze.Children.Add(SettingsUi.Card(Loc.Get("Reading_SnoozeWeekend"), Loc.Get("Reading_SnoozeWeekendDesc"),
            SettingsUi.HStack(8,
                _live.Choice(WeekendDays, () => Times().Weekend, v => SetTimes(Times() with { Weekend = v }), Loc.Get("Reading_SnoozeWeekendDay"), "reading-snooze-weekend-day", 140),
                _live.Time(() => Times().WeekendTime, v => SetTimes(Times() with { WeekendTime = v }), Clock, Loc.Get("Reading_SnoozeWeekendTime"), "reading-snooze-weekend-time")),
            Glyphs.Of(0xE787), "reading-snooze-weekend-card"));

        var sending = SettingsUi.Section(_page.Body, Loc.Get("Reading_Sending"), id: "reading-section-sending");
        (string, string)[] undo = [.. new[] { 0, 5, 10, 20, 30 }.Select(n => (n.ToString(), n == 0 ? Loc.Get("Reading_Off") : Loc.Plural("Reading_Seconds", n)))];
        sending.Children.Add(SettingsUi.Card(Loc.Get("Reading_Undo"), Loc.Get("Reading_UndoDesc"),
            _live.Choice(undo, () => GeneralUi.Int(Ctx.Account, "undoSendSeconds", 10).ToString(), v => _ = Ctx.SetAccountAsync("undoSendSeconds", int.Parse(v)), Loc.Get("Reading_Undo"), "reading-undo-send"),
            Glyphs.Undo, "reading-undo-send-card"));
        sending.Children.Add(SettingsUi.Card(Loc.Get("Reading_DefaultReply"), Loc.Get("Reading_DefaultReplyDesc"),
            _live.Choice([("reply", Loc.Get("Reading_Reply")), ("replyAll", Loc.Get("Reading_ReplyAll"))], () => Ctx.A("defaultReply", "reply"), v => Set("defaultReply", v), Loc.Get("Reading_DefaultReply"), "reading-default-reply"),
            Glyphs.Reply, "reading-default-reply-card"));
        sending.Children.Add(SettingsUi.Card(Loc.Get("Reading_SendWith"),
            _live.Caption(() => Ctx.A("sendShortcut", "mod+enter") == "enter" ? Loc.Get("Reading_EnterSends") : Loc.Get("Reading_EnterNewLine")),
            _live.Choice([("mod+enter", ShortcutModel.Display("mod+enter")), ("enter", ShortcutModel.Display("enter"))], () => Ctx.A("sendShortcut", "mod+enter"), v => Set("sendShortcut", v), Loc.Get("Reading_SendWith"), "reading-send-with"),
            Glyphs.Send, "reading-send-with-card"));
        if (Ctx.Has(Postern.Core.Models.Caps.SendAndArchive))
            sending.Children.Add(SettingsUi.Card(Loc.Get("Reading_SendArchive"), Loc.Get("Reading_SendArchiveDesc"),
                _live.Switch(() => Ctx.ABool("sendAndArchive"), v => _ = Ctx.SetAccountAsync("sendAndArchive", v), Loc.Get("Reading_SendArchive"), "reading-send-and-archive"),
                Glyphs.Archive, "reading-send-and-archive-card"));
        if (Ctx.Has(Postern.Core.Models.Caps.ReadReceipts))
            sending.Children.Add(SettingsUi.Card(Loc.Get("Reading_RequestReceipts"), null,
                _live.Switch(() => Ctx.ABool("requestReadReceipts"), v => _ = Ctx.SetAccountAsync("requestReadReceipts", v), Loc.Get("Reading_RequestReceipts"), "reading-request-receipts"),
                Glyphs.Of(0xE8C3), "reading-request-receipts-card"));

        sending.Children.Add(SettingsUi.Card(Loc.Get("Reading_WarnExternal"), Loc.Get("Reading_WarnExternalDesc"),
            _live.Switch(() => Ctx.ABool("warnExternalRecipients", false), v => _ = Ctx.SetAccountAsync("warnExternalRecipients", v), Loc.Get("Reading_WarnExternal"), "reading-warn-external"),
            Glyphs.Of(0xE716), "reading-warn-external-card"));
        sending.Children.Add(SettingsUi.Card(Loc.Get("Reading_ConfirmSend"), Loc.Get("Reading_ConfirmSendDesc"),
            _live.Switch(() => Ctx.ABool("confirmBeforeSend", false), v => _ = Ctx.SetAccountAsync("confirmBeforeSend", v), Loc.Get("Reading_ConfirmSend"), "reading-confirm-send"),
            Glyphs.Of(0xE8FB), "reading-confirm-send-card"));

        var kept = SettingsUi.Section(_page.Body, Loc.Get("Reading_Kept"), id: "reading-section-kept");
        kept.Children.Add(SettingsUi.Card(Loc.Get("Reading_HubCopy"),
            Loc.Get("Reading_HubCopyDesc"),
            _live.Switch(() => Ctx.A("hubMailCopy", "auto") == "always", v => Set("hubMailCopy", v ? "always" : "auto"), Loc.Get("Reading_HubCopy"), "reading-hub-mail-copy"),
            Glyphs.Cloud, "reading-hub-mail-copy-card"));
    }
}
