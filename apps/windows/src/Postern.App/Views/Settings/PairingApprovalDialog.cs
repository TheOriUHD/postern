using System.Text.Json.Nodes;
using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Postern.Core.Api;
using Postern.Core.Settings;

namespace Postern.App.Views.Settings;

/// <summary>
/// "Sign in on {name}?" (web: PairingApprovals in notify.tsx): shown on this device when someone uses
/// a code from "Connect a device". Deny is the default button (Enter and Esc deny); a key press meant
/// for something else must never approve a new device. When the Hub wants proof it's really you
/// (reauth_required) the dialog stays and asks for the password. One prompt at a time, in order.
/// Zero-access: when this computer holds the account key it seals it to the new device's public key
/// and sends it with the approval, so the new device unlocks without asking (docs/dev/ZERO-ACCESS.md).
/// </summary>
public static class PairingApprovalDialog
{
    private static readonly SemaphoreSlim Gate = new(1, 1);
    private static readonly HashSet<string> Queued = [];

    public static async Task ShowAsync(SettingsContext ctx, string claimId, string deviceName, string client, DateTimeOffset expiresAt, string code, string? publicKey = null)
    {
        if (!Queued.Add(claimId)) return;
        await Gate.WaitAsync();
        try
        {
            // The "Connect a device" dialog has done its job once its code was used: this prompt replaces it.
            await PairDeviceDialog.CloseAsync();
            await RunAsync(ctx, claimId, deviceName, client, expiresAt, code, publicKey);
        }
        finally
        {
            Queued.Remove(claimId);
            Gate.Release();
        }
    }

    private static async Task RunAsync(SettingsContext ctx, string claimId, string deviceName, string client, DateTimeOffset expiresAt, string code, string? publicKey = null)
    {
        var path = $"/api/v1/pairing/claims/{Uri.EscapeDataString(claimId)}";
        var hasCode = !string.IsNullOrWhiteSpace(code);
        var clientLabel = client switch { "ios" => "iOS", "android" => "Android", "desktop" => "Desktop app", _ => "Web browser" };

        // ── the device and its code
        var icon = SettingsUi.Icon(client is "ios" or "android" ? Glyphs.Phone : Glyphs.Laptop, 28);
        icon.VerticalAlignment = VerticalAlignment.Center;
        var name = SettingsUi.Strong(deviceName);
        SettingsUi.WithId(name, "pairing-approval-device");
        var who = SettingsUi.VStack(2, name, SettingsUi.Caption(clientLabel));
        who.VerticalAlignment = VerticalAlignment.Center;
        var row = new Grid { ColumnSpacing = 16 };
        row.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        row.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        row.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        row.Children.Add(icon);
        Grid.SetColumn(who, 1);
        row.Children.Add(who);
        if (hasCode)
        {
            var codeText = new TextBlock
            {
                Text = code,
                FontFamily = new Microsoft.UI.Xaml.Media.FontFamily("Cascadia Mono, Consolas"),
                FontSize = 22,
                FontWeight = FontWeights.SemiBold,
                HorizontalAlignment = HorizontalAlignment.Right,
            };
            SettingsUi.WithId(codeText, "pairing-approval-code", "Code");
            var same = SettingsUi.Caption("Same code on the device?");
            same.HorizontalAlignment = HorizontalAlignment.Right;
            var codeBox = SettingsUi.VStack(2, codeText, same);
            codeBox.VerticalAlignment = VerticalAlignment.Center;
            Grid.SetColumn(codeBox, 2);
            row.Children.Add(codeBox);
        }

        // ── the password, when the Hub asks for it
        var pw = AccountKit.Password("Your Hub password, to confirm it's you", "pairing-approval-password");
        pw.Width = double.NaN;
        var pwError = SettingsUi.FieldError(null, "pairing-approval-password-error");
        var pwPanel = SettingsUi.VStack(4, AccountKit.Field("Your Hub password, to confirm it's you", pw), pwError);
        pwPanel.Visibility = Visibility.Collapsed;

        var content = SettingsUi.VStack(16,
            SettingsUi.Text(hasCode
                ? "A device used your code to sign in. Approve only if it's the device you're holding and it shows the same code."
                : "Someone is using a code from “Connect a device” to sign in to your account. Approve only if that's you, on a device you're holding."),
            SettingsUi.CardBorder(row),
            pwPanel);

        var d = SettingsUi.Dialog($"Sign in on {deviceName}?", content, "Approve", close: "Deny");
        SettingsUi.WithId(d, "pairing-approval-dialog");
        d.DefaultButton = ContentDialogButton.Close;

        var busy = false;
        var needPw = false;
        var approved = false;
        var expired = false;
        var opened = false;

        pw.PasswordChanged += (s, e) =>
        {
            if (!busy) d.IsPrimaryButtonEnabled = !needPw || pw.Password.Length > 0;
        };
        d.Opened += (s, e) => opened = true;
        d.Closing += (s, e) =>
        {
            if (busy && !expired) e.Cancel = true;
        };
        d.PrimaryButtonClick += async (s, args) =>
        {
            var deferral = args.GetDeferral();
            busy = true;
            d.IsPrimaryButtonEnabled = false;
            d.IsSecondaryButtonEnabled = false;
            try
            {
                // Zero-access: the account key, sealed to the new device's key, goes with the approval
                // (the Hub passes on only the box); a typed password is turned into the sign-in key by the engine.
                var body = new JsonObject();
                if (pw.Password.Length > 0) body["password"] = pw.Password;
                if (Postern.App.Services.AppSession.SealAccountKeyFor(publicKey) is { } sealedKey) body["sealedAccountKey"] = sealedKey;
                await ctx.Api.SendJsonAsync(HttpMethod.Post, path + "/approve", body.Count > 0 ? body : null);
                approved = true;
                ctx.Toast($"{deviceName} is signed in");
            }
            catch (PosternApiException e) when (e.Code == "reauth_required")
            {
                // Stay on the dialog and ask for the password (or say it was wrong).
                SettingsUi.SetError(pwError, needPw && pw.Password.Length > 0 ? "That password isn't right." : null);
                needPw = true;
                pwPanel.Visibility = Visibility.Visible;
                // Typing the password and pressing Enter means approve, like the web form.
                d.DefaultButton = ContentDialogButton.Primary;
                pw.Focus(FocusState.Programmatic);
                pw.SelectAll();
                args.Cancel = true;
            }
            catch (Exception e)
            {
                approved = true; // decided: the dialog closes and nothing is denied on top
                ctx.Toast($"Couldn't approve the sign-in. {SettingsText.ErrorText(e)}", error: true);
            }
            finally
            {
                busy = false;
                d.IsPrimaryButtonEnabled = !needPw || pw.Password.Length > 0;
                deferral.Complete();
            }
        };

        // The claim runs out: the prompt goes away by itself (nothing to approve or deny any more).
        var timer = new DispatcherTimer { Interval = TimeSpan.FromSeconds(1) };
        timer.Tick += (s, e) =>
        {
            if (DateTimeOffset.UtcNow < expiresAt) return;
            timer.Stop();
            expired = true;
            d.Hide();
        };

        try
        {
            while (true)
            {
                if (DateTimeOffset.UtcNow >= expiresAt || ctx.XamlRoot is null) return;
                timer.Start();
                await ctx.ShowDialogAsync(d);
                timer.Stop();
                if (opened) break;
                // Another dialog is open in this window: ask again once it's gone.
                await Task.Delay(700);
            }
        }
        finally
        {
            timer.Stop();
        }

        if (approved || expired) return;
        // Deny (button, Esc): say no to the Hub.
        try
        {
            await ctx.Api.SendJsonAsync(HttpMethod.Post, path + "/deny");
            ctx.Toast("Sign-in denied");
        }
        catch (Exception e)
        {
            ctx.Toast($"Couldn't deny the sign-in. {SettingsText.ErrorText(e)}", error: true);
        }
    }
}
