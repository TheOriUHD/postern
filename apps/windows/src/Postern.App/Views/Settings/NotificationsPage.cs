using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.Win32;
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
        _page = NewPage("Notifications", "Your Hub delivers notifications to all your devices, so they all follow the same rules.");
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

        var what = SettingsUi.Section(_page.Body, "What to notify", id: "notifications-section-what");
        what.Children.Add(SettingsUi.Card("Notify me about", null,
            _live.Choice([("all", "All new mail"), ("vip", "VIPs only"), ("none", "Nothing")], () => Ctx.A("notifyMode", "all"), v => _ = Ctx.SetAccountAsync("notifyMode", v), "Notify me about", "notifications-mode"),
            Glyphs.Bell, "notifications-mode-card"));

        var times = SettingsUi.HStack(8,
            TimeBox(true, "Quiet hours start", "notifications-quiet-start"),
            SettingsUi.Caption("–"),
            TimeBox(false, "Quiet hours end", "notifications-quiet-end"));
        _live.Visible(times, () => Quiet().Enabled);
        var quietSwitch = _live.Switch(() => Quiet().Enabled, v =>
        {
            var q = Quiet();
            SetQuiet(v, q.Start, q.End);
        }, "Quiet hours", "notifications-quiet");
        what.Children.Add(SettingsUi.Card("Quiet hours",
            _live.Caption(() => Quiet() is { Enabled: true } q ? $"No notifications between {q.Start} and {q.End}." : "Pause notifications at night."),
            SettingsUi.HStack(16, times, quietSwitch),
            Glyphs.Of(0xE708), "notifications-quiet-card"));

        what.Children.Add(SettingsUi.Card("Show sender and subject on phones", "Notifications for phones travel through Apple or Google. Off sends only “New mail”.",
            _live.Switch(() => Ctx.ABool("notifyPreviewOnMobile", true), v => _ = Ctx.SetAccountAsync("notifyPreviewOnMobile", v), "Show sender and subject on phones", "notifications-mobile-preview"),
            Glyphs.Phone, "notifications-mobile-preview-card"));

        var device = SettingsUi.Section(_page.Body, "This device", "", id: "notifications-section-device");
        if (device.Parent is StackPanel outer && outer.Children.Count > 1 && outer.Children[1] is TextBlock dn)
        {
            _deviceName = dn;
            dn.Visibility = Visibility.Collapsed;
        }
        LoadDeviceName();

        device.Children.Add(SettingsUi.Card("Notifications on this computer", "Shown by your computer whenever Postern is not the window you're working in.",
            _live.Switch(() => Ctx.DBool("notifications", true), v => _ = Ctx.SetDeviceAsync("notifications", v), "Notifications on this computer", "notifications-device"),
            Glyphs.Computer, "notifications-device-card"));
        device.Children.Add(SettingsUi.Card("Sound", "Play a sound with each notification.",
            _live.Switch(() => Ctx.DBool("sound", true), v => _ = Ctx.SetDeviceAsync("sound", v), "Sound", "notifications-sound"),
            Glyphs.Of(0xE767), "notifications-sound-card"));
        device.Children.Add(SettingsUi.Card("Default mail app", _defaultDesc, _defaultControl, Glyphs.Mail, "notifications-default-mail-card"));
        CheckDefault(announce: false);

        // Windows only (the web app has nothing like it): kept in this computer's app settings.
        var keep = SettingsUi.Toggle(Services.Desktop.DesktopSettings.KeepRunning, v => Services.Desktop.DesktopSettings.KeepRunning = v,
            "Keep Postern running in the background", "desktop-keep-running");
        device.Children.Add(SettingsUi.Card("Keep Postern running in the background",
            "Closing the window keeps Postern in the notification area, so new mail still notifies you. Quit it from the icon's menu.",
            keep, Glyphs.Computer, "desktop-keep-running-card"));
        var canRegister = Services.Desktop.Registration.Allowed;
        ToggleSwitch? login = null;
        login = SettingsUi.Toggle(canRegister && Services.Desktop.Registration.OpenAtLogin, v =>
        {
            if (Services.Desktop.Registration.SetOpenAtLogin(v)) Services.Desktop.DesktopSettings.OpenAtLogin = v;
            else
            {
                Ctx.Toast("Windows didn't let Postern change this.", error: true);
                if (login is not null) SettingsUi.SetQuietly(login, Services.Desktop.Registration.OpenAtLogin);
            }
        }, "Open Postern when you sign in to Windows", "desktop-open-at-login");
        login.IsEnabled = canRegister;
        device.Children.Add(SettingsUi.Card("Open Postern when you sign in to Windows",
            canRegister ? "Starts in the notification area when “Keep running in the background” is on, otherwise with its window." : "Not available in test runs.",
            login, Glyphs.Of(0xE7E8), "desktop-open-at-login-card"));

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
            Ctx.Toast("Email links now open in Postern.");
        }
        RenderDefault();
    }

    private void RenderDefault()
    {
        _defaultDesc.Text = _isDefault == true
            ? "Email links on this computer open in Postern."
            : _askedSystem
                ? "Choose Postern for email in the Windows settings page, then come back here."
                : "Open email links on this computer in Postern.";
        _defaultControl.Content = _isDefault switch
        {
            null => SettingsUi.Spinner(14),
            true => SettingsUi.WithId(SettingsUi.Badge("Postern is the default", Tone.Success), "notifications-default-mail-state"),
            false => SettingsUi.Button(_askedSystem ? "Open Windows settings again" : "Make default", MakeDefault, id: "notifications-default-mail"),
        };
    }

    private void MakeDefault()
    {
        Ctx.OpenUrl("ms-settings:defaultapps?registeredAppUser=Postern");
        _askedSystem = true;
        Ctx.Toast("Windows opened its Default apps settings. Choose Postern for email there.", milliseconds: 8000);
        RenderDefault();
    }

    /// <summary>Back from the Windows settings page: look again.</summary>
    private void OnActivated(object sender, WindowActivatedEventArgs e)
    {
        if (!_built || !_askedSystem || e.WindowActivationState == WindowActivationState.Deactivated) return;
        CheckDefault(announce: true);
    }
}
