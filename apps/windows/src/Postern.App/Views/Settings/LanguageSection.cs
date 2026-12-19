using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Postern.App.Services;
using Postern.App.Services.Desktop;
using Postern.Core.Localization;

namespace Postern.App.Views.Settings;

/// <summary>
/// Settings → Account → Language: the account's language (synced, like the web's Account ›
/// Language) and, under it, this computer's own choice (desktop.json). The language applies at
/// start, so a change of the language in use shows a notice to restart Postern.
/// </summary>
internal sealed class LanguageSection
{
    private readonly SettingsContext _ctx;
    private readonly LiveSettings _live = new();
    private readonly TextBlock _note;

    public LanguageSection(SettingsContext ctx, Panel parent)
    {
        _ctx = ctx;
        var s = SettingsUi.Section(parent, Loc.Get("Language_Title"), id: "account-language");

        var accountItems = AppLanguage.AccountChoices.Select(c => (c, Localizer.Label(c))).ToList();
        var current = AccountLanguage;
        if (!AppLanguage.AccountChoices.Contains(current)) accountItems.Add((current, Localizer.Label(current)));
        var account = _live.Choice(accountItems, () => AccountLanguage, v =>
        {
            DesktopSettings.AccountLanguage = v;
            _ = _ctx.SetAccountAsync("language", v);
        }, Loc.Get("Language_Title"), "account-language-choice");
        s.Children.Add(SettingsUi.Card(Loc.Get("Language_Title"), Loc.Get("Language_AccountDescription"), account, Glyphs.Of(0xE774), "account-language-card"));

        var local = new ComboBox { MinWidth = 200 };
        foreach (var c in AppLanguage.LocalChoices) local.Items.Add(Localizer.Label(c));
        local.SelectedIndex = Array.IndexOf(AppLanguage.LocalChoices, DesktopSettings.Language);
        AutomationProperties.SetName(local, Loc.Get("Language_ThisPc"));
        AutomationProperties.SetAutomationId(local, "appearance-language");
        local.SelectionChanged += (_, _) =>
        {
            if (local.SelectedIndex < 0) return;
            var choice = AppLanguage.LocalChoices[local.SelectedIndex];
            if (choice == DesktopSettings.Language) return;
            DesktopSettings.Language = choice;
            UpdateNote();
        };
        _note = SettingsUi.Caption(Loc.Get("Language_RestartNotice"));
        AutomationProperties.SetAutomationId(_note, "appearance-language-restart");
        s.Children.Add(SettingsUi.Card(Loc.Get("Language_ThisPc"), null, local, Glyphs.Of(0xE7F4), "appearance-language-card"));
        s.Children.Add(_note);
        UpdateNote();
    }

    private string AccountLanguage => _ctx.SettingsLoaded ? _ctx.A("language", AppLanguage.System) : DesktopSettings.AccountLanguage;

    /// <summary>The settings were loaded, saved or changed on another device.</summary>
    public void Refresh()
    {
        _live.Refresh();
        UpdateNote();
    }

    private void UpdateNote() => _note.Visibility = Localizer.NeedsRestart ? Visibility.Visible : Visibility.Collapsed;
}
