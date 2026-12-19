using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Postern.App.Services;
using Postern.App.Services.Desktop;
using Postern.Core.Desktop;
using Postern.Core.Localization;

namespace Postern.App.Views.Settings;

/// <summary>
/// Settings › Security › On this computer (Windows; the Mac's This Mac › Privacy, the iPhone's App
/// Lock): App Lock with Windows Hello and when it locks, leaving Postern out of screenshots and
/// screen sharing, and encrypting this computer's copy of the mail. App Lock is the account's
/// device setting "appLock"; the rest is kept on this computer. Works while the Hub is away.
/// </summary>
public sealed class ThisComputerSection : StackPanel
{
    private readonly SettingsContext _ctx;
    private readonly ToggleSwitch _lock;
    private readonly TextBlock _lockDesc = SettingsUi.Caption("");
    private readonly ComboBox _after;
    private bool _helloAvailable = true;
    private bool _busy;

    public ThisComputerSection(SettingsContext ctx)
    {
        _ctx = ctx;
        Spacing = 28;
        var section = SettingsUi.Section(this, Loc.Get("ThisComputer_Title"), Loc.Get("ThisComputer_Description"), id: "security-this-computer");

        _lock = SettingsUi.Toggle(ctx.DBool("appLock", false), v => _ = SetLockAsync(v), Loc.Get("AppLock_Setting"), "security-app-lock");
        _lockDesc.Text = Loc.Get("AppLock_SettingDesc");
        section.Children.Add(SettingsUi.Card(Loc.Get("AppLock_Setting"), _lockDesc, _lock, Glyphs.Of(0xE928), "security-app-lock-card"));

        _after = SettingsUi.Choice(AppLockRules.AfterChoices.Select(s => (s.ToString(System.Globalization.CultureInfo.InvariantCulture), AppLockRules.Label(s))).ToList(),
            DesktopSettings.AppLockAfter.ToString(System.Globalization.CultureInfo.InvariantCulture),
            v => DesktopSettings.AppLockAfter = int.Parse(v, System.Globalization.CultureInfo.InvariantCulture),
            Loc.Get("AppLock_After"), "security-app-lock-after");
        section.Children.Add(SettingsUi.Card(Loc.Get("AppLock_After"), Loc.Get("AppLock_AfterDesc"), _after, Glyphs.Of(0xE916), "security-app-lock-after-card"));

        var capture = SettingsUi.Toggle(DesktopSettings.HideFromCapture, v => DesktopSettings.HideFromCapture = v, Loc.Get("ThisComputer_HideCapture"), "security-hide-capture");
        section.Children.Add(SettingsUi.Card(Loc.Get("ThisComputer_HideCapture"), Loc.Get("ThisComputer_HideCaptureDesc"), capture, Glyphs.Of(0xED1A), "security-hide-capture-card"));

        var encryptDesc = SettingsUi.Caption(Loc.Get("ThisComputer_EncryptDesc"));
        var restart = SettingsUi.AsyncButton(Loc.Get("ThisComputer_EncryptRestart"), RestartEngineAsync, id: "security-encrypt-restart");
        restart.Visibility = Visibility.Collapsed;
        var encrypt = SettingsUi.Toggle(DesktopSettings.EncryptCache, v =>
        {
            DesktopSettings.EncryptCache = v;
            Log.Info("settings: encrypt the local mail index " + (v ? "on" : "off"));
            restart.Visibility = Visibility.Visible;
            encryptDesc.Text = Loc.Get(v ? "ThisComputer_EncryptPendingOn" : "ThisComputer_EncryptPendingOff");
        }, Loc.Get("ThisComputer_Encrypt"), "security-encrypt-cache");
        section.Children.Add(SettingsUi.Card(Loc.Get("ThisComputer_Encrypt"), SettingsUi.VStack(6, encryptDesc, restart), encrypt, Glyphs.Of(0xE72E), "security-encrypt-cache-card"));

        Render();
        ctx.SettingsChanged += Render;
        Unloaded += (_, _) => ctx.SettingsChanged -= Render;
        _ = CheckHelloAsync();
    }

    private async Task CheckHelloAsync()
    {
        _helloAvailable = await AppLock.AvailableAsync();
        Render();
    }

    private void Render()
    {
        var on = _ctx.DBool("appLock", false);
        if (!_busy) SettingsUi.SetQuietly(_lock, on);
        // Without Windows Hello it can still be turned off, never on.
        _lock.IsEnabled = !_busy && (_helloAvailable || on) && AppLock.Current is not null;
        _lockDesc.Text = _helloAvailable ? Loc.Get("AppLock_SettingDesc") : Loc.Get("AppLock_NoHello");
        _after.IsEnabled = on;
    }

    /// <summary>Turning App Lock on or off asks Windows Hello first (Mac and iPhone ask Touch ID / Face ID).</summary>
    private async Task SetLockAsync(bool on)
    {
        if (AppLock.Current is not { } appLock)
        {
            Render();
            return;
        }
        _busy = true;
        Render();
        try
        {
            if (!await appLock.VerifyAsync(Loc.Get(on ? "AppLock_ReasonOn" : "AppLock_ReasonOff")))
            {
                SettingsUi.SetQuietly(_lock, !on);
                return;
            }
            await _ctx.SetDeviceAsync("appLock", on);
            appLock.SetEnabled(_ctx.DBool("appLock", false));
            _ctx.Toast(Loc.Get(on ? "AppLock_TurnedOn" : "AppLock_TurnedOff"));
        }
        finally
        {
            _busy = false;
            Render();
        }
    }

    private async Task RestartEngineAsync()
    {
        await _ctx.Session.RestartEngineAsync();
        _ctx.Toast(Loc.Get(DesktopSettings.EncryptCache ? "ThisComputer_EncryptDoneOn" : "ThisComputer_EncryptDoneOff"));
    }
}
