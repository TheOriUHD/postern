using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.Win32;
using Postern.Core.Localization;
using Postern.Core.Settings;

namespace Postern.App.Views.Settings;

/// <summary>
/// Settings → Notifications (web: General.tsx NotificationSettings with DefaultMailApp, then
/// AlertChannelSettings). What to notify and quiet hours are account settings; notifications and
/// sound on this computer are device settings.
/// </summary>
public sealed class NotificationsPage : SettingsPage
{
    private readonly LiveSettings _live = new();
    private readonly PageBuilder _page;
    private bool _built;
    private TextBlock? _deviceName;

    // Default mail app
    private bool? _isDefault;
    private bool _askedSystem;
    private readonly ContentControl _defaultControl = new() { IsTabStop = false, VerticalAlignment = VerticalAlignment.Center };
    private readonly TextBlock _defaultDesc = SettingsUi.Caption("");

    public NotificationsPage(SettingsContext ctx) : base(ctx)
    {
        _page = NewPage(Loc.Get("Notif_Title"), Loc.Get("Notif_Subtitle"));
        Hook(() => Ctx.SettingsChanged += OnSettings, () => Ctx.SettingsChanged -= OnSettings);
        Hook(() => Ctx.Window.Activated += OnActivated, () => Ctx.Window.Activated -= OnActivated);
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

    // ───────────────────────────── quiet hours ──

    private (bool Enabled, string Start, string End) Quiet()
    {
        var q = Ctx.Account["quietHours"] as JsonObject;
        var start = RuleModel.Str(q, "start");
        var end = RuleModel.Str(q, "end");
        return (RuleModel.Bool(q, "enabled", false), SettingsValidation.IsTime(start) ? start! : "22:00", SettingsValidation.IsTime(end) ? end! : "07:00");
    }

    private void SetQuiet(bool enabled, string start, string end) =>
        _ = Ctx.SetAccountAsync("quietHours", new JsonObject { ["enabled"] = enabled, ["start"] = start, ["end"] = end });

    private static TimeSpan ToSpan(string hhmm) => new(int.Parse(hhmm[..2]), int.Parse(hhmm[3..]), 0);
    private static string ToText(TimeSpan t) => $"{t.Hours:00}:{t.Minutes:00}";

    private string Clock() => Ctx.A("timeFormat", "system") switch
    {
        "12h" => "12HourClock",
        "24h" => "24HourClock",
        _ => System.Globalization.CultureInfo.CurrentCulture.DateTimeFormat.ShortTimePattern.Contains('H') ? "24HourClock" : "12HourClock",
    };

    private TimePicker TimeBox(bool isStart, string name, string id)
    {
        var tp = new TimePicker { MinuteIncrement = 1, ClockIdentifier = Clock(), SelectedTime = ToSpan(isStart ? Quiet().Start : Quiet().End), MinWidth = 0 };
        SettingsUi.WithId(tp, id, name);
        var quiet = false;
        tp.SelectedTimeChanged += (s, e) =>
        {
            if (quiet || e.NewTime is not { } t) return;
            var v = ToText(t);
            if (!SettingsValidation.IsTime(v)) return;
            var q = Quiet();
            if ((isStart ? q.Start : q.End) == v) return;
            if (isStart) SetQuiet(q.Enabled, v, q.End);
            else SetQuiet(q.Enabled, q.Start, v);
        };
        _live.Add(() =>
        {
            var want = ToSpan(isStart ? Quiet().Start : Quiet().End);
            var clock = Clock();
            if (tp.SelectedTime == want && tp.ClockIdentifier == clock) return;
            quiet = true;
            tp.ClockIdentifier = clock;
            tp.SelectedTime = want;
            quiet = false;
        });
        return tp;
    }

    // ───────────────────────────── layout ──

    private void Build()
    {
        _built = true;
        _page.Body.Children.Clear();

        var what = SettingsUi.Section(_page.Body, Loc.Get("Notif_SectionWhat"), id: "notifications-section-what");
        what.Children.Add(SettingsUi.Card(Loc.Get("Notif_NotifyAbout"), _live.Visible(SettingsUi.Caption(Loc.Get("Notif_ModePeopleDesc")), () => Ctx.A("notifyMode", "all") == "people"),
            _live.Choice([("all", Loc.Get("Notif_ModeAll")), ("people", Loc.Get("Notif_ModePeople")), ("vip", Loc.Get("Notif_ModeVip")), ("none", Loc.Get("Notif_ModeNone"))], () => Ctx.A("notifyMode", "all"), v => _ = Ctx.SetAccountAsync("notifyMode", v), Loc.Get("Notif_NotifyAbout"), "notifications-mode"),
            Glyphs.Bell, "notifications-mode-card"));

        var times = SettingsUi.HStack(8,
            TimeBox(true, Loc.Get("Notif_QuietStart"), "notifications-quiet-start"),
            SettingsUi.Caption("–"),
            TimeBox(false, Loc.Get("Notif_QuietEnd"), "notifications-quiet-end"));
        _live.Visible(times, () => Quiet().Enabled);
        var quietSwitch = _live.Switch(() => Quiet().Enabled, v =>
        {
            var q = Quiet();
            SetQuiet(v, q.Start, q.End);
        }, Loc.Get("Notif_QuietHours"), "notifications-quiet");
        what.Children.Add(SettingsUi.Card(Loc.Get("Notif_QuietHours"),
            _live.Caption(() => Quiet() is { Enabled: true } q ? Loc.Format("Notif_QuietActive", q.Start, q.End) : Loc.Get("Notif_QuietIdle")),
            SettingsUi.HStack(16, times, quietSwitch),
            Glyphs.Of(0xE708), "notifications-quiet-card"));

        what.Children.Add(SettingsUi.Card(Loc.Get("Notif_MobilePreview"), Loc.Get("Notif_MobilePreviewDesc"),
            _live.Switch(() => Ctx.ABool("notifyPreviewOnMobile", true), v => _ = Ctx.SetAccountAsync("notifyPreviewOnMobile", v), Loc.Get("Notif_MobilePreview"), "notifications-mobile-preview"),
            Glyphs.Phone, "notifications-mobile-preview-card"));

        var device = SettingsUi.Section(_page.Body, Loc.Get("Notif_SectionDevice"), "", id: "notifications-section-device");
        if (device.Parent is StackPanel outer && outer.Children.Count > 1 && outer.Children[1] is TextBlock dn)
        {
            _deviceName = dn;
            dn.Visibility = Visibility.Collapsed;
        }
        LoadDeviceName();

        device.Children.Add(SettingsUi.Card(Loc.Get("Notif_DeviceNotifs"), Loc.Get("Notif_DeviceNotifsDesc"),
            _live.Switch(() => Ctx.DBool("notifications", true), v => _ = Ctx.SetDeviceAsync("notifications", v), Loc.Get("Notif_DeviceNotifs"), "notifications-device"),
            Glyphs.Computer, "notifications-device-card"));
        if (Services.Desktop.Toasts.TurnedOff)
        {
            device.Children.Add(SettingsUi.Card(Loc.Get("Notif_TurnedOff"), null,
                SettingsUi.Button(Loc.Get("Notif_OpenWindowsSettings"), () => _ = Windows.System.Launcher.LaunchUriAsync(new Uri("ms-settings:notifications")), id: "notifications-open-windows"),
                Glyphs.Of(0xE7ED), "notifications-off-card"));
        }
        device.Children.Add(SettingsUi.Card(Loc.Get("Notif_Sound"), Loc.Get("Notif_SoundDesc"),
            _live.Switch(() => Ctx.DBool("sound", true), v => _ = Ctx.SetDeviceAsync("sound", v), Loc.Get("Notif_Sound"), "notifications-sound"),
            Glyphs.Of(0xE767), "notifications-sound-card"));
        device.Children.Add(SettingsUi.Card(Loc.Get("Notif_DefaultMail"), _defaultDesc, _defaultControl, Glyphs.Mail, "notifications-default-mail-card"));
        CheckDefault(announce: false);

        // Windows only (the web app has nothing like it): kept in this computer's app settings.
        var keep = SettingsUi.Toggle(Services.Desktop.DesktopSettings.KeepRunning, v => Services.Desktop.DesktopSettings.KeepRunning = v,
            Loc.Get("Notif_KeepRunning"), "desktop-keep-running");
        device.Children.Add(SettingsUi.Card(Loc.Get("Notif_KeepRunning"),
            Loc.Get("Notif_KeepRunningDesc"),
            keep, Glyphs.Computer, "desktop-keep-running-card"));
        var canRegister = Services.Desktop.Registration.Allowed;
        ToggleSwitch? login = null;
        login = SettingsUi.Toggle(canRegister && Services.Desktop.Registration.OpenAtLogin, v =>
        {
            if (Services.Desktop.Registration.SetOpenAtLogin(v)) Services.Desktop.DesktopSettings.OpenAtLogin = v;
            else
            {
                Ctx.Toast(Loc.Get("Notif_LoginDenied"), error: true);
                if (login is not null) SettingsUi.SetQuietly(login, Services.Desktop.Registration.OpenAtLogin);
            }
        }, Loc.Get("Notif_OpenAtLogin"), "desktop-open-at-login");
        login.IsEnabled = canRegister;
        device.Children.Add(SettingsUi.Card(Loc.Get("Notif_OpenAtLogin"),
            canRegister ? Loc.Get("Notif_OpenAtLoginDesc") : Loc.Get("Notif_OpenAtLoginTest"),
            login, Glyphs.Of(0xE7E8), "desktop-open-at-login-card"));

        // The taskbar's unread count (the Mac's Dock badge choice).
        var badge = SettingsUi.Choice([("inbox", Loc.Get("Desktop_BadgeInbox")), ("off", Loc.Get("Desktop_BadgeOff"))],
            Services.Desktop.DesktopSettings.Badge, v => Services.Desktop.DesktopSettings.Badge = v, Loc.Get("Desktop_Badge"), "desktop-badge");
        device.Children.Add(SettingsUi.Card(Loc.Get("Desktop_Badge"), Loc.Get("Desktop_BadgeDesc"), badge, Glyphs.Of(0xE7C4), "desktop-badge-card"));

        // A new message from anywhere (the Mac's quick compose shortcut): off until turned on, combinations that type nothing.
        var quickDesc = SettingsUi.Caption("");
        void QuickText() => quickDesc.Text = Services.Desktop.DesktopSettings.QuickCompose && Services.Desktop.DesktopGuard.HotkeyTaken
            ? Loc.Format("Desktop_QuickComposeTaken", Postern.Core.Desktop.GlobalHotkey.Display(Services.Desktop.DesktopSettings.QuickComposeKeys))
            : Loc.Get("Desktop_QuickComposeDesc");
        var keys = SettingsUi.Choice(Postern.Core.Desktop.GlobalHotkey.Choices.Select(c => (c.Value, Postern.Core.Desktop.GlobalHotkey.Display(c.Value))).ToList(),
            Services.Desktop.DesktopSettings.QuickComposeKeys, v =>
            {
                Services.Desktop.DesktopSettings.QuickComposeKeys = v;
                DispatcherQueue.TryEnqueue(QuickText);
            }, Loc.Get("Desktop_QuickComposeKeys"), "desktop-quick-compose-keys", minWidth: 170);
        keys.IsEnabled = Services.Desktop.DesktopSettings.QuickCompose;
        var quick = SettingsUi.Toggle(Services.Desktop.DesktopSettings.QuickCompose, v =>
        {
            Services.Desktop.DesktopSettings.QuickCompose = v;
            keys.IsEnabled = v;
            DispatcherQueue.TryEnqueue(QuickText);
        }, Loc.Get("Desktop_QuickCompose"), "desktop-quick-compose");
        QuickText();
        device.Children.Add(SettingsUi.Card(Loc.Get("Desktop_QuickCompose"), quickDesc, SettingsUi.HStack(12, keys, quick), Glyphs.Of(0xE765), "desktop-quick-compose-card"));

        _page.Body.Children.Add(new AlertChannelsSection(Ctx));
    }

    /// <summary>The section's description is this device's name (web: the "device" singleton).</summary>
    private async void LoadDeviceName()
    {
        try
        {
            var r = await Ctx.Api.GetJsonAsync("/api/v1/devices");
            if (r?["devices"] is not JsonArray list) return;
            foreach (var d in list)
            {
                if (!RuleModel.Bool(d, "current", false)) continue;
                var name = RuleModel.Str(d, "name");
                if (_deviceName is not null && !string.IsNullOrEmpty(name))
                {
                    _deviceName.Text = name;
                    _deviceName.Visibility = Visibility.Visible;
                }
                return;
            }
        }
        catch
        {
            // The name is only a caption; without it the section still works (e.g. the Hub is away).
        }
    }

    // ───────────────────────────── default mail app ──

    /// <summary>
    /// Whether email (mailto:) links open in Postern: the user's choice that Windows keeps for mailto.
    /// Windows doesn't let apps make themselves the default; its Default apps page does that.
    /// </summary>
    private static bool IsDefaultMailApp()
    {
        using var k = Registry.CurrentUser.OpenSubKey(@"Software\Microsoft\Windows\Shell\Associations\UrlAssociations\mailto\UserChoice");
        var progId = k?.GetValue("ProgId") as string;
        return progId is not null && progId.Contains("Postern", StringComparison.OrdinalIgnoreCase);
    }

    private void CheckDefault(bool announce)
    {
        bool now;
        try
        {
            now = IsDefaultMailApp();
        }
        catch
        {
            now = false;
        }
        _isDefault = now;
        if (now && announce && _askedSystem)
        {
            _askedSystem = false;
            Ctx.Toast(Loc.Get("Notif_DefaultNow"));
        }
        RenderDefault();
    }

    private void RenderDefault()
    {
        _defaultDesc.Text = _isDefault == true
            ? Loc.Get("Notif_DefaultIs")
            : _askedSystem
                ? Loc.Get("Notif_DefaultAsked")
                : Loc.Get("Notif_DefaultOffer");
        _defaultControl.Content = _isDefault switch
        {
            null => SettingsUi.Spinner(14),
            true => SettingsUi.WithId(SettingsUi.Badge(Loc.Get("Notif_DefaultBadge"), Tone.Success), "notifications-default-mail-state"),
            false => SettingsUi.Button(_askedSystem ? Loc.Get("Notif_DefaultAgain") : Loc.Get("Notif_MakeDefault"), MakeDefault, id: "notifications-default-mail"),
        };
    }

    private void MakeDefault()
    {
        Ctx.OpenUrl("ms-settings:defaultapps?registeredAppUser=Postern");
        _askedSystem = true;
        Ctx.Toast(Loc.Get("Notif_DefaultOpened"), milliseconds: 8000);
        RenderDefault();
    }

    /// <summary>Back from the Windows settings page: look again.</summary>
    private void OnActivated(object sender, WindowActivatedEventArgs e)
    {
        if (!_built || !_askedSystem || e.WindowActivationState == WindowActivationState.Deactivated) return;
        CheckDefault(announce: true);
    }
}
