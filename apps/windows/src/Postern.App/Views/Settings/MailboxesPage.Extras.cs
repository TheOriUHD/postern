using System.Globalization;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Postern.Core.Compose;
using Postern.Core.Localization;
using Postern.Core.Models;
using Postern.Core.Settings;

namespace Postern.App.Views.Settings;

/// <summary>
/// "More access" for a Google or Microsoft mailbox (web: MailboxExtras): contacts, cloud-file links and
/// shared mailboxes, each asked for once with the provider's own consent screen; the contacts count with
/// Sync now; "Add shared mailbox…" for Microsoft once shared mailboxes are allowed.
/// </summary>
public sealed partial class MailboxesPage
{
    private IEnumerable<(string Key, string Sig, Func<FrameworkElement> Build)> ExtrasRows(Mailbox mb)
    {
        if (mb.Extras is not { Available.Count: > 0 } x || mb.SharedVia is { Length: > 0 }) yield break;
        var c = mb.Contacts;
        var sig = $"{string.Join(",", x.Available)}|{string.Join(",", x.Granted)}|{c?.Count}|{c?.SyncedAt:O}|{c?.Error}|{Ctx.Has(Caps.SharedMailboxes)}";
        yield return ("extras", sig, () => ExtrasCard(mb));
    }

    private FrameworkElement ExtrasCard(Mailbox mb)
    {
        var id = mb.Id;
        var rows = new StackPanel { Spacing = 10 };
        foreach (var extra in MailboxExtra.All.Where(e => FeatureRules.Available(mb, e)))
        {
            var granted = FeatureRules.Granted(mb, extra);
            var label = SettingsUi.Text(FeatureRules.ExtraLabel(extra, mb.Provider));
            var detail = (string?)null;
            if (extra == MailboxExtra.Contacts && granted && mb.Contacts is { } cs)
                detail = cs.Error is { Length: > 0 } err
                    ? Loc.Format("Extras_ContactsError", err)
                    : cs.SyncedAt is { } at
                        ? Loc.Format("Extras_ContactsSynced", Loc.Plural("Extras_ContactsCount", cs.Count), SettingsText.InSentence(SettingsText.ListDate(at)))
                        : Loc.Get("Extras_ContactsSyncing");
            var texts = SettingsUi.VStack(2, label);
            if (detail is not null) texts.Children.Add(SettingsUi.Caption(detail));
            else if (granted) texts.Children.Add(SettingsUi.Caption(Loc.Get("Extras_Allowed")));
            FrameworkElement? action = null;
            if (!granted)
            {
                action = SettingsUi.Button(Loc.Get("Extras_Allow"), () => _ = AllowExtraAsync(id, extra), ButtonKind.Standard, id: $"mailboxes-allow-{extra}-{id}");
                AutomationProperties.SetName(action, Loc.Format("Extras_AllowName", FeatureRules.ExtraLabel(extra, mb.Provider)));
            }
            else if (extra == MailboxExtra.Contacts)
            {
                action = SettingsUi.Button(Loc.Get("Extras_SyncNow"), () => _ = SyncContactsAsync(id), ButtonKind.Subtle, Glyphs.Refresh, $"mailboxes-sync-contacts-{id}");
            }
            else if (extra == MailboxExtra.SharedMailboxes && mb.Provider == "microsoft" && Ctx.Has(Caps.SharedMailboxes))
            {
                action = SettingsUi.Button(Loc.Get("Shared_Add"), () => _ = AddSharedAsync(id), ButtonKind.Subtle, Glyphs.Add, $"mailboxes-add-shared-{id}");
            }
            var row = new Grid { ColumnSpacing = 12 };
            row.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
            row.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
            row.Children.Add(texts);
            if (action is not null)
            {
                action.VerticalAlignment = VerticalAlignment.Center;
                Grid.SetColumn(action, 1);
                row.Children.Add(action);
            }
            AutomationProperties.SetAutomationId(row, $"mailboxes-extra-{extra}-{id}");
            rows.Children.Add(row);
        }
        var body = SettingsUi.VStack(8, SettingsUi.Text(Loc.Get("Extras_Title"), "BodyStrongTextBlockStyle"), rows, SettingsUi.Caption(Loc.Format("Extras_Footnote", mb.ProviderLabel)));
        var b = SettingsUi.CardBorder(body, new Thickness(16, 12, 16, 12));
        AutomationProperties.SetAutomationId(b, "mailboxes-extras-" + id);
        return b;
    }

    /// <summary>Opens the provider's consent screen for everything allowed so far plus this extra (like updating the sign-in).</summary>
    private async Task AllowExtraAsync(string id, string extra)
    {
        if (Cur(id) is not { } mb) return;
        try
        {
            var url = await Ctx.Api.StartExtrasConsentAsync(mb, FeatureRules.ExtrasWith(mb, extra));
            if (string.IsNullOrEmpty(url)) return;
            Ctx.OpenUrl(url);
            Ctx.Toast(Loc.Get("Reconnect_Browser"));
        }
        catch (Exception e)
        {
            Ctx.Toast(SettingsText.ErrorText(e), error: true);
        }
    }

    private async Task SyncContactsAsync(string id)
    {
        try
        {
            await Ctx.Api.SyncContactsAsync(id);
            Ctx.Toast(Loc.Get("Extras_SyncStarted"));
        }
        catch (Exception e)
        {
            Ctx.Toast(SettingsText.ErrorText(e), error: true);
        }
    }

    /// <summary>"Add shared mailbox…": its address and an optional name; the Hub checks access before adding it.</summary>
    private async Task AddSharedAsync(string id)
    {
        if (Cur(id) is not { } mb) return;
        var email = new TextBox { Header = Loc.Get("Shared_Address"), PlaceholderText = "team@example.com", InputScope = AccountKit.Scope(Microsoft.UI.Xaml.Input.InputScopeNameValue.EmailSmtpAddress) };
        SettingsUi.WithId(email, "shared-address", Loc.Get("Shared_Address"));
        var name = new TextBox { Header = Loc.Get("Shared_Name") };
        SettingsUi.WithId(name, "shared-name", Loc.Get("Shared_Name"));
        var error = SettingsUi.Info(null, "", InfoBarSeverity.Error, id: "shared-error");
        error.IsOpen = false;
        var body = SettingsUi.VStack(12, SettingsUi.Caption(Loc.Format("Shared_Help", mb.Email)), error, email, name);
        var d = SettingsUi.Dialog(Loc.Get("Shared_Title"), body, Loc.Get("Shared_AddButton"), width: 440);
        SettingsUi.WithId(d, "shared-dialog");
        void Sync() => d.IsPrimaryButtonEnabled = email.Text.Contains('@', StringComparison.Ordinal);
        email.TextChanged += (_, _) => Sync();
        d.Opened += (_, _) =>
        {
            Sync();
            email.Focus(FocusState.Programmatic);
        };
        Mailbox? added = null;
        d.PrimaryButtonClick += async (s, args) =>
        {
            var deferral = args.GetDeferral();
            s.IsPrimaryButtonEnabled = false;
            try
            {
                added = await Ctx.Api.AddSharedMailboxAsync(id, email.Text.Trim(), name.Text.Trim() is { Length: > 0 } n ? n : null);
            }
            catch (Exception e)
            {
                error.Message = SettingsText.ErrorText(e);
                error.IsOpen = true;
                args.Cancel = true;
            }
            finally
            {
                Sync();
                deferral.Complete();
            }
        };
        await Ctx.ShowDialogAsync(d);
        if (added is not null) Ctx.Toast(Loc.Format("Shared_Added", added.Email));
    }
}
