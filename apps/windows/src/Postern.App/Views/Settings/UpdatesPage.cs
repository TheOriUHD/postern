using System.Globalization;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Postern.App.Services.Desktop;
using Postern.App.Services.Updates;
using Postern.Core.Localization;
using Postern.Core.Updates;

namespace Postern.App.Views.Settings;

/// <summary>
/// Settings → Updates (Windows only; the Mac app has it in its app menu): the version, the state of
/// the updater (Services/Updates/Updater.cs) with "Check for updates" or "Restart to update",
/// automatic checks and the channel. Kept in this computer's desktop.json, not in the account.
/// </summary>
public sealed class UpdatesPage : SettingsPage
{
    private readonly TextBlock _status = SettingsUi.Caption("");
    private readonly ContentControl _action = new() { IsTabStop = false, VerticalAlignment = VerticalAlignment.Center };
    private readonly TextBlock _header = new() { Style = SettingsUi.StyleRes("BodyTextBlockStyle"), TextWrapping = TextWrapping.Wrap };

    public UpdatesPage(SettingsContext ctx) : base(ctx)
    {
        var page = NewPage(Loc.Get("Updates_Title"), Loc.Get("Updates_Description"));
        var u = Updater.Current;

        var main = SettingsUi.Section(page.Body, null, id: "updates-section");
        AutomationProperties.SetAutomationId(_status, "updates-status");
        AutomationProperties.SetLiveSetting(_status, Microsoft.UI.Xaml.Automation.Peers.AutomationLiveSetting.Polite);
        AutomationProperties.SetAutomationId(_header, "updates-version");
        main.Children.Add(SettingsUi.Card(_header, _status, _action, Glyphs.Of(0xE777), "updates-card"));

        var options = SettingsUi.Section(page.Body, Loc.Get("Updates_Options"), id: "updates-options");
        var auto = SettingsUi.Toggle(DesktopSettings.AutoUpdate, v =>
        {
            DesktopSettings.AutoUpdate = v;
            u.SettingsChanged();
        }, Loc.Get("Updates_Auto"), "updates-auto");
        auto.IsEnabled = u.State != UpdateState.Off;
        options.Children.Add(SettingsUi.Card(Loc.Get("Updates_Auto"), Loc.Get("Updates_AutoHelp"), auto, Glyphs.Of(0xE895), "updates-auto-card"));
        var channel = SettingsUi.Choice([(UpdateFeed.Stable, Loc.Get("Updates_Stable")), (UpdateFeed.Beta, Loc.Get("Updates_Beta"))], DesktopSettings.UpdateChannel, v =>
        {
            DesktopSettings.UpdateChannel = v;
            u.SettingsChanged();
        }, Loc.Get("Updates_Channel"), "updates-channel", minWidth: 140);
        channel.IsEnabled = u.State != UpdateState.Off;
        options.Children.Add(SettingsUi.Card(Loc.Get("Updates_Channel"), Loc.Get("Updates_ChannelHelp"), channel, Glyphs.Of(0xE7C1), "updates-channel-card"));

        Hook(() => u.Changed += Render, () => u.Changed -= Render);
        Render();
    }

    private static string When(DateTimeOffset? t) =>
        t is { } v ? (v.Date == DateTimeOffset.Now.Date ? v.ToString("t", CultureInfo.CurrentCulture) : v.ToString("g", CultureInfo.CurrentCulture)) : "";

    private void Render()
    {
        var u = Updater.Current;
        _header.Text = $"Postern {Updater.CurrentVersion}";
        var checkedAt = u.LastChecked is null ? "" : " " + Loc.Format("Updates_LastChecked", When(u.LastChecked));
        _status.Text = u.State switch
        {
            UpdateState.Off => u.OffReason ?? "",
            UpdateState.Idle => Loc.Get(DesktopSettings.AutoUpdate ? "Updates_IdleOn" : "Updates_IdleOff"),
            UpdateState.Checking => Loc.Get("Updates_Checking"),
            UpdateState.UpToDate => Loc.Get("Updates_UpToDate") + checkedAt,
            UpdateState.Downloading => Loc.Format("Updates_Downloading", u.NewVersion, u.Progress),
            UpdateState.Ready => Loc.Format("Updates_Ready", u.NewVersion) + (u.Problem is { } p ? " " + p : ""),
            UpdateState.Available => Loc.Format("Updates_Available", u.NewVersion),
            UpdateState.Failed => (u.Problem ?? Loc.Get("Updates_CheckFailed")) + checkedAt,
            _ => "",
        };
        _action.Content = u.State switch
        {
            UpdateState.Off => null,
            UpdateState.Checking => SettingsUi.WithId(SettingsUi.Spinner(20), "updates-checking"),
            UpdateState.Downloading => SettingsUi.WithId(new ProgressBar { Width = 160, Minimum = 0, Maximum = 1, Value = u.Progress, VerticalAlignment = VerticalAlignment.Center }, "updates-progress", Loc.Get("Updates_Progress")),
            UpdateState.Ready => SettingsUi.Button(Loc.Get("Updates_Restart"), u.RestartToUpdate, ButtonKind.Accent, id: "updates-restart"),
            UpdateState.Available => SettingsUi.Button(Loc.Get("Updates_Download"), () => Ctx.OpenUrl(u.DownloadUrl), id: "updates-download"),
            _ => CheckButton(u),
        };
    }

    private static Button CheckButton(Updater u)
    {
        var b = SettingsUi.Button(Loc.Get("Updates_Check"), () => _ = u.CheckAsync(), id: "updates-check");
        b.IsEnabled = !u.IsChecking;
        return b;
    }
}
