using System.Diagnostics;
using Postern.Core.Api;
using Postern.Core.Localization;
using Postern.Core.Models;
using Postern.Core.Settings;

namespace Postern.App.Services;

/// <summary>
/// "Connect calendar" and "Allow Postern to …": the same browser sign-in as reconnecting a Google
/// or Outlook mailbox, asking for one more permission ("calendar" or "mailSettings"). The mailbox's
/// new state (calendar: "connected") arrives through the change feed once the sign-in is done.
/// </summary>
internal static class MailboxGrants
{
    /// <summary>Opens the sign-in page; returns the note to show (what to do next, or why it didn't work).</summary>
    public static async Task<(bool Ok, string Note)> AskAsync(PosternApiClient? api, Mailbox mailbox, string grant)
    {
        if (api is null) return (false, Loc.Get("SettingsCtx_NotConnected"));
        try
        {
            var url = await api.StartMailboxGrantAsync(mailbox, [grant]);
            if (url is null) return (false, Loc.Get("Grant_NoSignIn"));
            Process.Start(new ProcessStartInfo(url) { UseShellExecute = true });
            return (true, Loc.Format("Reconnect_Browser", mailbox.ProviderLabel));
        }
        catch (Exception e)
        {
            return (false, Loc.Format("Grant_Failed", SettingsText.ErrorText(e)));
        }
    }
}
