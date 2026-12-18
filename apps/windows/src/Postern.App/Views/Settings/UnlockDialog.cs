using System.Net;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Postern.Core.Api;
using Postern.Core.Settings;

namespace Postern.App.Views.Settings;

/// <summary>
/// "Unlock your mail" (zero-access, docs/dev/ZERO-ACCESS.md): the Hub restarted and keeps this
/// account's data locked, and this computer holds no account key that unlocks it (signed in with
/// a passkey or single sign-on, or the password was changed elsewhere). The password goes to the
/// local engine (POST /api/v1/engine/unlock), which derives the keys here, unlocks the Hub and
/// hands back the account key to keep, so this is asked once. One prompt at a time; it closes by
/// itself when another device unlocks first.
/// </summary>
public static class UnlockDialog
{
    private static ContentDialog? _open;
    private static bool _pending;

    /// <summary>Unlocked elsewhere (account.unlocked): the prompt has nothing left to do.</summary>
    public static void Dismiss() => _open?.Hide();

    /// <summary>Shows the prompt unless it is already up; returns when it closed (unlocked, "Not now", or unlocked elsewhere); false when it was already up.</summary>
    public static async Task<bool> ShowAsync(SettingsContext ctx)
    {
        if (_open is not null || _pending) return false;
        _pending = true;
        try
        {
            await RunAsync(ctx);
            return true;
        }
        finally
        {
            _pending = false;
            _open = null;
        }
    }

    private static async Task RunAsync(SettingsContext ctx)
    {
        var pw = AccountKit.Password("Password", "unlock-password");
        pw.Width = double.NaN;
        var err = SettingsUi.FieldError(null, "unlock-error");
        var working = SettingsUi.HStack(8, new ProgressRing { Width = 14, Height = 14, IsActive = true }, SettingsUi.Caption("Unlocking…"));
        working.Visibility = Visibility.Collapsed;
        var content = SettingsUi.VStack(16,
            SettingsUi.Text("Your mail is encrypted with your password, and your Hub keeps it locked after a restart until one of your devices unlocks it. Enter your Postern password to unlock it on this computer."),
            SettingsUi.VStack(4, AccountKit.Field("Password", pw), err),
            working,
            SettingsUi.Caption("Postern remembers the key on this computer, so you won't be asked again here."));

        var d = SettingsUi.Dialog("Unlock your mail", content, "Unlock", close: "Not now");
        SettingsUi.WithId(d, "unlock-dialog");
        d.IsPrimaryButtonEnabled = false;
        var busy = false;
        var opened = false;

        pw.PasswordChanged += (s, e) =>
        {
            if (!busy) d.IsPrimaryButtonEnabled = pw.Password.Length > 0;
            SettingsUi.SetError(err, null);
        };
        d.Opened += (s, e) =>
        {
            opened = true;
            pw.Focus(FocusState.Programmatic);
        };
        d.Closing += (s, e) =>
        {
            if (busy) e.Cancel = true;
        };
        d.PrimaryButtonClick += async (s, args) =>
        {
            var deferral = args.GetDeferral();
            busy = true;
            d.IsPrimaryButtonEnabled = false;
            pw.IsEnabled = false;
            working.Visibility = Visibility.Visible;
            SettingsUi.SetError(err, null);
            try
            {
                await ctx.Session.UnlockWithPasswordAsync(pw.Password);
                ctx.Toast("Your mail is unlocked");
            }
            catch (PosternApiException e) when (e.Status == HttpStatusCode.Forbidden)
            {
                SettingsUi.SetError(err, "That password doesn't unlock your mail.");
                args.Cancel = true;
            }
            catch (Exception e)
            {
                SettingsUi.SetError(err, SettingsText.ErrorText(e));
                args.Cancel = true;
            }
            finally
            {
                busy = false;
                working.Visibility = Visibility.Collapsed;
                pw.IsEnabled = true;
                d.IsPrimaryButtonEnabled = pw.Password.Length > 0;
                if (args.Cancel)
                {
                    pw.Focus(FocusState.Programmatic);
                    pw.SelectAll();
                }
                deferral.Complete();
            }
        };

        _open = d;
        while (ctx.Session.AccountLocked)
        {
            if (ctx.XamlRoot is null) return;
            await ctx.ShowDialogAsync(d);
            if (opened) return;
            // Another dialog is open in this window: ask once it's gone.
            await Task.Delay(700);
        }
    }
}
