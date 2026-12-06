using System.Globalization;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Postern.App.Services.Desktop;
using Postern.App.Services.Updates;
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
        var page = NewPage("Updates", "Postern updates itself in the background. A new version installs when you restart Postern.");
        var u = Updater.Current;

        var main = SettingsUi.Section(page.Body, null, id: "updates-section");
        AutomationProperties.SetAutomationId(_status, "updates-status");
        AutomationProperties.SetLiveSetting(_status, Microsoft.UI.Xaml.Automation.Peers.AutomationLiveSetting.Polite);
        AutomationProperties.SetAutomationId(_header, "updates-version");
        main.Children.Add(SettingsUi.Card(_header, _status, _action, Glyphs.Of(0xE777), "updates-card"));

        var options = SettingsUi.Section(page.Body, "Options", id: "updates-options");
        var auto = SettingsUi.Toggle(DesktopSettings.AutoUpdate, v =>
        {
            DesktopSettings.AutoUpdate = v;
            u.SettingsChanged();
        }, "Check for updates automatically", "updates-auto");
        auto.IsEnabled = u.State != UpdateState.Off;
        options.Children.Add(SettingsUi.Card("Check for updates automatically", "When Postern starts and every 30 minutes.", auto, Glyphs.Of(0xE895), "updates-auto-card"));
        var channel = SettingsUi.Choice([(UpdateFeed.Stable, "Stable"), (UpdateFeed.Beta, "Beta")], DesktopSettings.UpdateChannel, v =>
        {
            DesktopSettings.UpdateChannel = v;
            u.SettingsChanged();
        }, "Update channel", "updates-channel", minWidth: 140);
        channel.IsEnabled = u.State != UpdateState.Off;
        options.Children.Add(SettingsUi.Card("Update channel", "Beta gets new versions first. They may still have rough edges.", channel, Glyphs.Of(0xE7C1), "updates-channel-card"));

        Hook(() => u.Changed += Render, () => u.Changed -= Render);
        Render();
    }

    private static string When(DateTimeOffset? t) =>
        t is { } v ? (v.Date == DateTimeOffset.Now.Date ? v.ToString("t", CultureInfo.CurrentCulture) : v.ToString("g", CultureInfo.CurrentCulture)) : "";

    private void Render()
    {
        var u = Updater.Current;
        _header.Text = $"Postern {Updater.CurrentVersion}";
        var checkedAt = u.LastChecked is null ? "" : $" Last checked {When(u.LastChecked)}.";
        _status.Text = u.State switch
        {
            UpdateState.Off => u.OffReason ?? "",
            UpdateState.Idle => DesktopSettings.AutoUpdate ? "Postern looks for updates every 30 minutes." : "Automatic checks are off.",
            UpdateState.Checking => "Checking for updates…",
            UpdateState.UpToDate => "You're up to date." + checkedAt,
            UpdateState.Downloading => $"Downloading Postern {u.NewVersion}… {u.Progress:P0}",
            UpdateState.Ready => $"Postern {u.NewVersion} is ready. It installs when you restart or quit Postern." + (u.Problem is { } p ? " " + p : ""),
            UpdateState.Available => $"Postern {u.NewVersion} is available. This copy wasn't installed with the Postern installer, so it can't update itself.",
            UpdateState.Failed => (u.Problem ?? "The update check didn't work.") + checkedAt,
            _ => "",
        };
        _action.Content = u.State switch
        {
            UpdateState.Off => null,
            UpdateState.Checking => SettingsUi.WithId(SettingsUi.Spinner(20), "updates-checking"),
            UpdateState.Downloading => SettingsUi.WithId(new ProgressBar { Width = 160, Minimum = 0, Maximum = 1, Value = u.Progress, VerticalAlignment = VerticalAlignment.Center }, "updates-progress", "Download progress"),
            UpdateState.Ready => SettingsUi.Button("Restart to update", u.RestartToUpdate, ButtonKind.Accent, id: "updates-restart"),
            UpdateState.Available => SettingsUi.Button("Download", () => Ctx.OpenUrl(u.DownloadUrl), id: "updates-download"),
            _ => CheckButton(u),
        };
    }

    private static Button CheckButton(Updater u)
    {
        var b = SettingsUi.Button("Check for updates", () => _ = u.CheckAsync(), id: "updates-check");
        b.IsEnabled = !u.IsChecking;
        return b;
    }
}
