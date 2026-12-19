using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Postern.App.Services;
using Postern.Core.Compose;
using Postern.Core.Localization;
using Postern.Core.Models;
using Postern.Core.Settings;

namespace Postern.App.Views.Settings;

/// <summary>
/// Send as / Send on behalf of for addresses of shared mailboxes and delegated Microsoft addresses, and
/// "Find addresses…": the aliases the provider knows for this mailbox, each added with one click.
/// </summary>
public sealed partial class IdentitiesPage
{
    private IEnumerable<(string Key, string Sig, Func<FrameworkElement> Build)> DelegationRows(JsonObject i)
    {
        var mb = Ctx.State.Mailbox(S(i, "mailboxId"));
        if (!FeatureRules.DelegationApplies(AppCaps.Of(Ctx.Session), mb, S(i, "email"))) yield break;
        var id = S(i, "id");
        var current = S(i, "delegation") is { Length: > 0 } d ? d : "sendAs";
        yield return ("delegation", current, () =>
        {
            var choice = SettingsUi.Choice(
                [("sendAs", Loc.Get("Identities_SendAs")), ("onBehalf", Loc.Get("Identities_OnBehalf"))], current,
                v => _ = SaveDelegationAsync(id, v), Loc.Get("Identities_Delegation"), "identities-delegation-" + id);
            return SettingsUi.Card(Loc.Get("Identities_Delegation"), Loc.Get("Identities_DelegationDesc"), choice, Glyphs.Contact);
        });
    }

    private async Task SaveDelegationAsync(string id, string value)
    {
        try
        {
            Replace(await PatchAsync(id, new JsonObject { ["delegation"] = value }));
        }
        catch (Exception e)
        {
            Ctx.Toast(Loc.Format("Identities_NotSaved", SettingsText.ErrorText(e)), error: true);
            if (_load.Data is not null) _load.Render();
        }
    }

    private Button? FindButton(Mailbox mb) => Ctx.Has(Caps.AliasDiscovery) && mb.SharedVia is not { Length: > 0 }
        ? SettingsUi.Button(Loc.Get("Identities_FindAddresses"), () => _ = FindAddressesAsync(mb), ButtonKind.Subtle, Glyphs.Search, "identities-find-" + mb.Id)
        : null;

    /// <summary>GET /mailboxes/{id}/aliases: unverified ones can't be added (the provider would refuse to send).</summary>
    private async Task FindAddressesAsync(Mailbox mb)
    {
        var list = new StackPanel { Spacing = 6 };
        AutomationProperties.SetAutomationId(list, "identities-found");
        list.Children.Add(SettingsUi.Spinner());
        var d = SettingsUi.Dialog(Loc.Format("Identities_FindTitle", mb.Email), list, "", close: Loc.Get("Identities_Done"), width: 480);
        d.DefaultButton = ContentDialogButton.Close;
        SettingsUi.WithId(d, "identities-find-dialog");
        d.Opened += async (_, _) =>
        {
            try
            {
                var found = await Ctx.Api.GetAliasesAsync(mb.Id);
                list.Children.Clear();
                if (!found.Supported)
                {
                    list.Children.Add(SettingsUi.Text(Loc.Format("Identities_FindUnsupported", mb.ProviderLabel)));
                    return;
                }
                if (found.Aliases.Count == 0)
                {
                    list.Children.Add(SettingsUi.Text(Loc.Get("Identities_FindNone")));
                    return;
                }
                foreach (var a in found.Aliases) list.Children.Add(FoundRow(mb, a));
            }
            catch (Exception e)
            {
                list.Children.Clear();
                list.Children.Add(SettingsUi.Text(Loc.Format("Identities_FindFailed", SettingsText.ErrorText(e))));
            }
        };
        await Ctx.ShowDialogAsync(d);
    }

    private FrameworkElement FoundRow(Mailbox mb, DiscoveredAlias a)
    {
        var texts = SettingsUi.VStack(2, SettingsUi.Text(a.Email, "BodyStrongTextBlockStyle"));
        var note = a.HasIdentity ? Loc.Get("Identities_FoundAdded") : !a.Verified ? Loc.Get("Identities_FoundUnverified") : a.Name;
        if (!string.IsNullOrEmpty(note)) texts.Children.Add(SettingsUi.Caption(note));
        var row = new Grid { ColumnSpacing = 12 };
        row.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        row.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        row.Children.Add(texts);
        if (!a.HasIdentity && a.Verified)
        {
            Button add = null!;
            add = SettingsUi.Button(Loc.Get("Identities_Add"), () => _ = AddFoundAsync(mb, a, add), ButtonKind.Standard, id: "identities-found-add");
            AutomationProperties.SetName(add, Loc.Format("Identities_AddNamed", a.Email));
            add.VerticalAlignment = VerticalAlignment.Center;
            Grid.SetColumn(add, 1);
            row.Children.Add(add);
        }
        return row;
    }

    private async Task AddFoundAsync(Mailbox mb, DiscoveredAlias a, Button add)
    {
        add.IsEnabled = false;
        try
        {
            var body = new JsonObject
            {
                ["id"] = ClientIds.New("identity"),
                ["mailboxId"] = mb.Id,
                ["email"] = a.Email,
                ["name"] = a.Name is { Length: > 0 } n ? n : mb.DisplayName,
                ["signatureHtml"] = "",
                ["isDefault"] = false,
            };
            if (await Ctx.Api.SendJsonAsync(HttpMethod.Post, "/api/v1/identities", body) is JsonObject added) Replace(added);
            else _load.Reload();
            add.Content = Loc.Get("Identities_FoundAdded");
            Ctx.Toast(Loc.Format("Identities_WasAdded", a.Email));
        }
        catch (Exception e)
        {
            add.IsEnabled = true;
            Ctx.Toast(Loc.Format("Identities_NotAdded", SettingsText.ErrorText(e)), error: true);
        }
    }
}
