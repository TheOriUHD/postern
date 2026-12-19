using System.Text.Json;
using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Postern.Core.Api;
using Postern.Core.Json;
using Postern.Core.Models;
using Postern.Core.Localization;
using Postern.Core.Settings;
using Windows.System;

namespace Postern.App.Views.Settings;

/// <summary>
/// "Reconnect {email}" (web: Mail.tsx ReconnectDialog): Google and Microsoft sign in again in the
/// system browser (the mailbox status follows through the change feed); Microsoft without the
/// browser sign-in on this Hub goes to the sign-in code; IMAP and JMAP take a new password or token.
/// </summary>
internal static class ReconnectDialog
{
    public enum Outcome { None, Done, MicrosoftCode }

    /// <param name="saved">Called with the mailbox as the Hub answered after new credentials were accepted.</param>
    public static async Task<Outcome> ShowAsync(SettingsContext ctx, Mailbox mb, Action<Mailbox>? saved = null)
    {
        // Google's sign-in comes back to the Hub: it can't be redone while the Hub is away.
        var googleBlocked = ctx.IsEngine && !ctx.Session.HubOnline && mb.Provider == "gmail";
        var oauth = mb.Provider is "gmail" or "microsoft";
        var description = googleBlocked
            ? Loc.Format("Reconnect_GoogleBlocked", AddMailboxDialog.GoogleNeedsHub)
            : oauth
                ? Loc.Format("Reconnect_OAuth", mb.ProviderLabel)
                : mb.Provider == "jmap"
                    ? Loc.Get("Reconnect_Jmap")
                    : Loc.Get("Reconnect_Password");

        var err = SettingsUi.Info(null, "", InfoBarSeverity.Error, id: "reconnect-error");
        err.IsOpen = false;
        var content = SettingsUi.VStack(14, SettingsUi.Text(description), err);
        PasswordBox? secret = null;
        if (!oauth)
        {
            var label = mb.Provider == "jmap" ? Loc.Get("Reconnect_ApiToken") : Loc.Get("Reconnect_PasswordLabel");
            secret = new PasswordBox();
            AutomationProperties.SetName(secret, label);
            AutomationProperties.SetAutomationId(secret, "reconnect-secret");
            content.Children.Add(SettingsKit.Field(label, secret));
        }
        var d = SettingsUi.Dialog(Loc.Format("Reconnect_Title", mb.Email), content, oauth ? Loc.Format("Reconnect_Continue", mb.ProviderLabel) : Loc.Get("Reconnect_Button"), width: 420);
        AutomationProperties.SetAutomationId(d, "reconnect-dialog");
        d.IsPrimaryButtonEnabled = !googleBlocked && oauth;
        var outcome = Outcome.None;
        var busy = false;
        if (secret is not null)
        {
            secret.PasswordChanged += (_, _) => d.IsPrimaryButtonEnabled = secret.Password.Length > 0;
            secret.KeyDown += (s, e) =>
            {
                if (e.Key != VirtualKey.Enter || secret.Password.Length == 0) return;
                e.Handled = true;
                // Enter submits like the primary button.
                Submit();
            };
            secret.Loaded += (_, _) => secret.Focus(FocusState.Programmatic);
        }


        async Task<bool> Run()
        {
            if (busy || googleBlocked || (!oauth && string.IsNullOrEmpty(secret?.Password))) return false;
            busy = true;
            err.IsOpen = false;
            try
            {
                JsonNode? r = null;
                if (oauth)
                {
                    var req = new JsonObject
                    {
                        ["provider"] = mb.Provider,
                        ["mailboxId"] = mb.Id,
                        ["loginHint"] = mb.Email,
                        ["returnTo"] = "/settings/mailboxes",
                    };
                    try
                    {
                        r = await ctx.Api.SendJsonAsync(HttpMethod.Post, "/api/v1/mailboxes/oauth/start", req);
                    }
                    catch (PosternApiException e) when (mb.Provider == "microsoft" && e.Code == "not_configured")
                    {
                        r = null;
                    }
                }
                if (r is JsonObject o && o["authUrl"] is JsonValue v && v.TryGetValue<string>(out var url))
                {
                    // This app can't go to the provider's page itself: finish in the browser; the mailbox status follows by itself.
                    ctx.OpenUrl(url);
                    ctx.Toast(Loc.Format("Reconnect_Browser", mb.ProviderLabel));
                    outcome = Outcome.Done;
                    return true;
                }
                if (mb.Provider == "microsoft")
                {
                    // Microsoft signs in with a code: the add-mailbox dialog runs that step, starting at this address.
                    outcome = Outcome.MicrosoftCode;
                    return true;
                }
                var body = mb.Provider == "jmap" ? new JsonObject { ["token"] = secret!.Password } : new JsonObject { ["password"] = secret!.Password };
                var next = await ctx.Api.SendJsonAsync(HttpMethod.Put, $"/api/v1/mailboxes/{Uri.EscapeDataString(mb.Id)}/credentials", body);
                if (next is JsonObject no && no.Deserialize(PosternJsonContext.Default.Mailbox) is { } updated) saved?.Invoke(updated);
                ctx.Toast(Loc.Format("Reconnect_Done", mb.Email));
                outcome = Outcome.Done;
                return true;
            }
            catch (Exception e)
            {
                err.Message = Loc.Format("Reconnect_Failed", mb.Email, SettingsText.ErrorText(e));
                err.IsOpen = true;
                return false;
            }
            finally
            {
                busy = false;
            }
        }

        void Submit()
        {
            if (busy) return;
            d.IsPrimaryButtonEnabled = false;
            _ = SubmitAsync();
        }

        async Task SubmitAsync()
        {
            var ok = await Run();
            d.IsPrimaryButtonEnabled = !googleBlocked && (oauth || secret?.Password.Length > 0);
            if (ok) d.Hide();
        }

        SettingsUi.OnPrimary(d, Run);
        await ctx.ShowDialogAsync(d);
        return outcome;
    }
}
