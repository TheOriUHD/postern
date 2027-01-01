using System.Text.Json.Nodes;
using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Input;
using Postern.Core.Api;
using Postern.Core.Auth;
using Postern.Core.Localization;
using Postern.Core.Settings;

namespace Postern.App.Views.Settings;

/// <summary>
/// Settings → Security (web: SecuritySettings): two-step verification (QR setup, recovery codes,
/// turning it off with the password), passkeys (listed and removed here; adding one needs WebAuthn,
/// so it happens in the browser), and the recent security activity.
/// </summary>
public sealed class SecurityPage : SettingsPage
{
    private static readonly string Fingerprint = Glyphs.Of(0xE928);

    private readonly StackPanel _online = new() { Spacing = 28 };
    private readonly StackPanel _offline = new() { Spacing = 28 };
    private readonly ContentControl _totpCard = new() { HorizontalContentAlignment = HorizontalAlignment.Stretch, IsTabStop = false };
    private readonly Loader<JsonArray> _passkeys;
    private readonly Loader<JsonArray> _events;
    private bool _totpEnabled;
    private bool _busyTotp;
    private bool _wasOffline;
    private bool _passkeyAddedInBrowser;

    public SecurityPage(SettingsContext ctx) : base(ctx)
    {
        var p = NewPage(Loc.Get("Security_Title"), Loc.Get("Security_Description"));
        _totpEnabled = Ctx.State.User?.TotpEnabled ?? false;

        // ── Two-step verification
        SettingsUi.Section(_online, Loc.Get("Security_TotpTitle"), id: "security-totp").Children.Add(_totpCard);
        RenderTotp();

        // ── Passkeys
        var passkeysUsable = Ctx.IsEngine || (Ctx.State.Hub?.Auth.Passkeys ?? false);
        var pk = SettingsUi.Section(_online, Loc.Get("Security_PasskeysTitle"),
            Loc.Get(passkeysUsable ? "Security_PasskeysDescription" : "Security_PasskeysNeedHttps"),
            id: "security-passkeys");
        _passkeys = new Loader<JsonArray>(Ctx, Loc.Get("Security_WhatPasskeys"),
            async () => (await Ctx.Api.GetJsonAsync("/api/v1/account/passkeys"))?["passkeys"] as JsonArray ?? [],
            RenderPasskeys, hubOfflineWhat: Loc.Get("Security_HubKeeps"));
        pk.Children.Add(_passkeys.View);
        if (passkeysUsable)
        {
            // Passkeys are tied to the Hub's web address and need WebAuthn, so they are added in the web app.
            var add = SettingsUi.Button(Loc.Get("Security_AddPasskey"), AddPasskey, glyph: Glyphs.OpenInNew, id: "security-passkey-add");
            add.IsEnabled = Ctx.HubUrl is not null;
            var hint = SettingsUi.Hint(Ctx.HubHost is { } h
                ? Loc.Format("Security_AddPasskeyHintHost", h)
                : Loc.Get("Security_AddPasskeyHint"));
            hint.HorizontalAlignment = HorizontalAlignment.Right;
            hint.TextAlignment = TextAlignment.Right;
            pk.Children.Add(AccountKit.EndRow(add));
            pk.Children.Add(hint);
        }

        // ── Recent security activity
        var log = SettingsUi.Section(_online, Loc.Get("Security_LogTitle"), id: "security-log");
        _events = new Loader<JsonArray>(Ctx, Loc.Get("Security_WhatLog"),
            async () => (await Ctx.Api.GetJsonAsync("/api/v1/account/security-events?limit=50"))?["events"] as JsonArray ?? [],
            RenderEvents, hubOfflineWhat: Loc.Get("Security_HubKeeps"));
        log.Children.Add(_events.View);

        // ── Hub away
        SettingsUi.Section(_offline, null).Children.Add(
            SettingsUi.HubOffline(Ctx, Loc.Get("Security_HubKeeps"), ReloadAll));

        // This computer's App Lock and privacy: works while the Hub is away too.
        p.Body.Children.Add(new ThisComputerSection(Ctx));
        p.Body.Children.Add(_online);
        p.Body.Children.Add(_offline);
        ShowOffline();
        ReloadAll();
        Hook(() => Ctx.Session.ConnectionChanged += OnConnection, () => Ctx.Session.ConnectionChanged -= OnConnection);
        Hook(() => Ctx.Window.Activated += OnActivated, () => Ctx.Window.Activated -= OnActivated);
    }

    private bool HubAway => Ctx.IsEngine && !Ctx.Session.HubOnline;

    private void ReloadAll()
    {
        _passkeys.Reload();
        _events.Reload();
    }

    private void OnConnection()
    {
        var away = HubAway;
        if (away == _wasOffline) return;
        ShowOffline();
        if (!away) ReloadAll();
    }

    private void ShowOffline()
    {
        _wasOffline = HubAway;
        _online.Visibility = _wasOffline ? Visibility.Collapsed : Visibility.Visible;
        _offline.Visibility = _wasOffline ? Visibility.Visible : Visibility.Collapsed;
    }

    public override void OnShown()
    {
        ShowOffline();
        if (_passkeys.Data is not null) _passkeys.Reload();
    }

    /// <summary>Back from the browser after adding a passkey: show it.</summary>
    private void OnActivated(object sender, WindowActivatedEventArgs e)
    {
        if (e.WindowActivationState == WindowActivationState.Deactivated || !_passkeyAddedInBrowser) return;
        _passkeyAddedInBrowser = false;
        ReloadAll();
    }

    private void AddPasskey()
    {
        if (Ctx.HubUrl is not { } hub) return;
        _passkeyAddedInBrowser = true;
        Ctx.OpenUrl($"{hub.TrimEnd('/')}/settings/security");
    }

    // ───────────────────────────── two-step verification ──

    private void RenderTotp()
    {
        Button b;
        if (_totpEnabled)
            b = SettingsUi.Button(Loc.Get("Security_TotpTurnOff"), () => _ = DisableTotpAsync(), id: "security-totp-off");
        else
        {
            b = SettingsUi.Button(Loc.Get("Security_TotpSetUp"), () => _ = StartTotpAsync(), ButtonKind.Accent, Glyphs.Key, "security-totp-setup");
            b.IsEnabled = !_busyTotp;
        }
        _totpCard.Content = SettingsUi.Card(
            Loc.Get(_totpEnabled ? "Security_TotpOn" : "Security_TotpOff"),
            Loc.Get(_totpEnabled ? "Security_TotpOnDescription" : "Security_TotpOffDescription"),
            b, Glyphs.Shield, "security-totp-card");
    }

    private async Task StartTotpAsync()
    {
        if (_busyTotp) return;
        _busyTotp = true;
        JsonNode? setup = null;
        Exception? failed = null;
        var askPassword = false;
        async Task Fetch()
        {
            try
            {
                setup = await Ctx.Api.SendJsonAsync(HttpMethod.Post, "/api/v1/account/totp/setup");
            }
            catch (PosternApiException e) when (PlusSignIn.StepUp(e) is { Password: true })
            {
                askPassword = true; // signed in a while ago
            }
            catch (Exception e)
            {
                failed = e;
            }
        }
        var btn = (_totpCard.Content as Border)?.Child is Panel g ? g.Children.OfType<Button>().FirstOrDefault() : null;
        if (btn is not null) await AccountKit.Busy(btn, Fetch);
        else await Fetch();
        if (askPassword) setup = await ConfirmTotpSetupAsync();
        _busyTotp = false;
        RenderTotp();
        if (failed is not null)
        {
            Ctx.Toast(Loc.Format("Security_SetupFailed", SettingsText.ErrorText(failed)), error: true);
            return;
        }
        if (setup is null) return;
        var secret = AccountKit.Str(setup, "secret") ?? "";
        var url = AccountKit.Str(setup, "otpauthUrl") ?? "";
        var recovery = await ShowTotpSetupAsync(secret, url);
        if (recovery is null) return;
        _totpEnabled = true;
        RenderTotp();
        await ShowRecoveryCodesAsync(recovery);
    }

    /// <summary>Asks for the password and starts the setup with it; null when cancelled.</summary>
    private async Task<JsonNode?> ConfirmTotpSetupAsync()
    {
        var pw = AccountKit.Password(Loc.Get("Security_Password"), "security-totp-setup-password");
        pw.Width = double.NaN;
        var err = SettingsUi.FieldError(null, "security-totp-setup-error");
        var content = SettingsUi.VStack(12, AccountKit.Field(Loc.Get("PairApprove_Password"), pw), err);
        var d = SettingsUi.Dialog(Loc.Get("Security_SetupTitle"), content, Loc.Get("AddMailbox_Continue"));
        SettingsUi.WithId(d, "security-totp-setup-password-dialog");
        d.IsPrimaryButtonEnabled = false;
        var busy = false;
        pw.PasswordChanged += (s, e) =>
        {
            if (!busy) d.IsPrimaryButtonEnabled = pw.Password.Length > 0;
        };
        d.Closing += (s, e) =>
        {
            if (busy) e.Cancel = true;
        };
        d.Opened += (s, e) => pw.Focus(FocusState.Programmatic);
        JsonNode? setup = null;
        SettingsUi.OnPrimary(d, async () =>
        {
            if (pw.Password.Length == 0) return false;
            busy = true;
            SettingsUi.SetError(err, null);
            try
            {
                setup = await Ctx.Api.SendJsonAsync(HttpMethod.Post, "/api/v1/account/totp/setup", new JsonObject { ["password"] = pw.Password });
                return true;
            }
            catch (Exception e)
            {
                SettingsUi.SetError(err, PlusSignIn.StepUp(e) is not null ? Loc.Get("PairApprove_WrongPassword") : SettingsText.ErrorText(e));
                return false;
            }
            finally
            {
                busy = false;
            }
        });
        return await Ctx.ShowDialogAsync(d) == ContentDialogResult.Primary ? setup : null;
    }

    /// <summary>The QR code, the key, and the 6-digit code; returns the recovery codes once it is on.</summary>
    private async Task<List<string>?> ShowTotpSetupAsync(string secret, string otpauthUrl)
    {
        var code = new TextBox { MaxLength = 7, Width = 160, FontFamily = new Microsoft.UI.Xaml.Media.FontFamily("Cascadia Mono, Consolas"), InputScope = AccountKit.Scope(InputScopeNameValue.Number) };
        SettingsUi.WithId(code, "security-totp-code", Loc.Get("Security_CodeFromApp"));
        var err = SettingsUi.FieldError(null, "security-totp-error");
        var keyText = SettingsUi.Mono(SettingsText.GroupSecret(secret), 15);
        SettingsUi.WithId(keyText, "security-totp-secret", Loc.Get("Security_Key"));
        var side = SettingsUi.VStack(8,
            SettingsUi.Strong(Loc.Get("Security_EnterKey")),
            keyText,
            AccountKit.Field(Loc.Get("Security_CodeFromApp"), code),
            err);
        side.VerticalAlignment = VerticalAlignment.Center;
        var row = new Grid { ColumnSpacing = 20 };
        row.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        row.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        row.Children.Add(SettingsUi.Qr(otpauthUrl, 180, "security-totp-qr"));
        Grid.SetColumn(side, 1);
        row.Children.Add(side);
        var content = SettingsUi.VStack(16,
            SettingsUi.Text(Loc.Get("Security_ScanQr")),
            row);
        var d = SettingsUi.Dialog(Loc.Get("Security_SetupTitle"), content, Loc.Get("Security_TurnOn"), width: 520);
        SettingsUi.WithId(d, "security-totp-dialog");
        string Digits() => new(code.Text.Where(c => !char.IsWhiteSpace(c)).ToArray());
        d.IsPrimaryButtonEnabled = false;
        var busy = false;
        code.TextChanged += (s, e) =>
        {
            if (!busy) d.IsPrimaryButtonEnabled = Digits().Length == 6;
        };
        List<string>? result = null;
        SettingsUi.OnPrimary(d, async () =>
        {
            if (Digits().Length != 6) return false;
            busy = true;
            SettingsUi.SetError(err, null);
            try
            {
                var r = await Ctx.Api.SendJsonAsync(HttpMethod.Post, "/api/v1/account/totp/enable", new JsonObject { ["code"] = Digits() });
                result = (r?["recoveryCodes"] as JsonArray)?.Select(n => n?.ToString() ?? "").Where(s => s.Length > 0).ToList() ?? [];
                return true;
            }
            catch (Exception e)
            {
                SettingsUi.SetError(err, Loc.Format("Security_CodeFailed", SettingsText.ErrorText(e)));
                code.Focus(FocusState.Programmatic);
                code.SelectAll();
                return false;
            }
            finally
            {
                busy = false;
            }
        });
        d.Closing += (s, e) =>
        {
            if (busy) e.Cancel = true;
        };
        d.Opened += (s, e) => code.Focus(FocusState.Programmatic);
        await Ctx.ShowDialogAsync(d);
        return result;
    }

    /// <summary>Shown once: only "I saved them" closes it (not Esc).</summary>
    private async Task ShowRecoveryCodesAsync(List<string> codes)
    {
        var list = new StackPanel { Spacing = 4 };
        for (var i = 0; i < codes.Count; i++)
        {
            var line = SettingsUi.HStack(10, new TextBlock { Text = $"{i + 1}.", Width = 24, Foreground = SettingsUi.Res("TextFillColorSecondaryBrush"), FontFamily = new Microsoft.UI.Xaml.Media.FontFamily("Cascadia Mono, Consolas") }, SettingsUi.Mono(codes[i], 15));
            list.Children.Add(line);
        }
        SettingsUi.WithId(list, "security-recovery-codes", Loc.Get("Security_RecoveryCodes"));
        var content = SettingsUi.VStack(16,
            SettingsUi.Text(Loc.Get("Security_RecoveryCodesHelp")),
            SettingsUi.CardBorder(list));
        var d = SettingsUi.Dialog(Loc.Get("Security_RecoveryTitle"), content, Loc.Get("Security_RecoverySaved"), close: "", secondary: Loc.Get("Security_Copy"));
        SettingsUi.WithId(d, "security-recovery-dialog");
        d.DefaultButton = ContentDialogButton.Primary;
        d.SecondaryButtonClick += (s, e) =>
        {
            e.Cancel = true;
            Ctx.Copy(string.Join("\n", codes), Loc.Get("Security_RecoveryCopied"));
        };
        d.Closing += (s, e) =>
        {
            if (e.Result != ContentDialogResult.Primary) e.Cancel = true;
        };
        await Ctx.ShowDialogAsync(d);
    }

    private async Task DisableTotpAsync()
    {
        var pw = AccountKit.Password(Loc.Get("Security_Password"), "security-totp-off-password");
        pw.Width = double.NaN;
        var err = SettingsUi.FieldError(null, "security-totp-off-error");
        var content = SettingsUi.VStack(12,
            SettingsUi.Text(Loc.Get("Security_TurnOffHelp")),
            AccountKit.Field(Loc.Get("Security_Password"), pw),
            err);
        var d = SettingsUi.Dialog(Loc.Get("Security_TurnOffTitle"), content, Loc.Get("Security_TurnOff"), danger: true);
        SettingsUi.WithId(d, "security-totp-off-dialog");
        d.IsPrimaryButtonEnabled = false;
        var busy = false;
        pw.PasswordChanged += (s, e) =>
        {
            if (!busy) d.IsPrimaryButtonEnabled = pw.Password.Length > 0;
        };
        d.Closing += (s, e) =>
        {
            if (busy) e.Cancel = true;
        };
        d.Opened += (s, e) => pw.Focus(FocusState.Programmatic);
        SettingsUi.OnPrimary(d, async () =>
        {
            if (pw.Password.Length == 0) return false;
            busy = true;
            SettingsUi.SetError(err, null);
            try
            {
                await Ctx.Api.SendJsonAsync(HttpMethod.Post, "/api/v1/account/totp/disable", new JsonObject { ["password"] = pw.Password });
                return true;
            }
            catch (Exception e)
            {
                SettingsUi.SetError(err, Loc.Format("Security_StillOn", SettingsText.ErrorText(e)));
                return false;
            }
            finally
            {
                busy = false;
            }
        });
        if (await Ctx.ShowDialogAsync(d) != ContentDialogResult.Primary) return;
        _totpEnabled = false;
        RenderTotp();
        Ctx.Toast(Loc.Get("Security_IsOff"));
    }

    // ───────────────────────────── passkeys ──

    private UIElement RenderPasskeys(JsonArray list)
    {
        if (list.Count == 0) return SettingsUi.Empty(Loc.Get("Security_NoPasskeys"), Fingerprint);
        var sp = new StackPanel { Spacing = 4 };
        foreach (var p in list)
        {
            var id = AccountKit.Str(p, "id") ?? "";
            var name = AccountKit.Str(p, "name") ?? "";
            var desc = SettingsText.Date(p?["lastUsedAt"]) is not null
                ? Loc.Format("Security_PasskeyAddedUsed", When(p?["createdAt"]), When(p?["lastUsedAt"]))
                : Loc.Format("Security_PasskeyAdded", When(p?["createdAt"]));
            var remove = SettingsUi.Button(Loc.Get("Security_Remove"), () => _ = RemovePasskeyAsync(id, name), ButtonKind.Subtle, Glyphs.Delete, $"security-passkey-remove-{id}");
            sp.Children.Add(SettingsUi.Card(name, desc, remove, Fingerprint, $"security-passkey-{id}"));
        }
        return sp;
    }

    private static string When(JsonNode? n) => SettingsText.Date(n) is { } d ? SettingsText.InSentence(SettingsText.ListDate(d)) : "";

    private async Task RemovePasskeyAsync(string id, string name)
    {
        await AccountKit.ConfirmRunAsync(Ctx,
            Loc.Format("Security_RemoveTitle", name),
            Loc.Get("Security_RemoveBody"),
            Loc.Get("Security_RemovePasskey"), Loc.Get("Security_Removed"),
            async () =>
            {
                await Ctx.Api.SendJsonAsync(HttpMethod.Delete, $"/api/v1/account/passkeys/{Uri.EscapeDataString(id)}");
                _passkeys.Update(l => [.. l.Where(k => AccountKit.Str(k, "id") != id).Select(k => k?.DeepClone())]);
            },
            "security-passkey-remove-dialog");
    }

    // ───────────────────────────── security log ──

    private UIElement RenderEvents(JsonArray list)
    {
        if (list.Count == 0) return SettingsUi.Empty(Loc.Get("Security_NoEvents"), Glyphs.History);
        var rows = new StackPanel();
        var first = true;
        foreach (var ev in list)
        {
            var kind = AccountKit.Str(ev, "kind") ?? "";
            var warn = kind == "login_failed";
            var meta = string.Join(" · ", new[] { AccountKit.Str(ev, "deviceName"), AccountKit.Str(ev, "ip"), AccountKit.Str(ev, "detail") }.Where(s => !string.IsNullOrEmpty(s)));
            var at = SettingsText.Date(ev?["at"]);

            var g = new Grid { ColumnSpacing = 12, Padding = new Thickness(0, 9, 0, 9) };
            g.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
            g.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
            g.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
            var icon = SettingsUi.Icon(warn ? Glyphs.Warning : Glyphs.Shield, 14);
            icon.VerticalAlignment = VerticalAlignment.Top;
            icon.Margin = new Thickness(0, 3, 0, 0);
            icon.Foreground = warn ? SettingsUi.Res("SystemFillColorCautionBrush") : SettingsUi.Res("TextFillColorSecondaryBrush");
            g.Children.Add(icon);
            var label = SettingsUi.Text(SettingsText.SecurityEventLabel(kind));
            if (warn) label.FontWeight = FontWeights.SemiBold;
            var texts = SettingsUi.VStack(1, label, meta.Length > 0 ? SettingsUi.Caption(meta) : null);
            Grid.SetColumn(texts, 1);
            g.Children.Add(texts);
            var time = SettingsUi.Caption(at is { } a ? SettingsText.FullDate(a) : "");
            time.VerticalAlignment = VerticalAlignment.Top;
            time.Margin = new Thickness(0, 2, 0, 0);
            Grid.SetColumn(time, 2);
            g.Children.Add(time);
            var row = new Border { Child = g, BorderBrush = SettingsUi.Res("DividerStrokeColorDefaultBrush"), BorderThickness = new Thickness(0, first ? 0 : 1, 0, 0) };
            AutomationProperties.SetName(row, $"{SettingsText.SecurityEventLabel(kind)}, {meta}, {time.Text}");
            if (AccountKit.Str(ev, "id") is { } id) AutomationProperties.SetAutomationId(row, $"security-event-{id}");
            rows.Children.Add(row);
            first = false;
        }
        var card = SettingsUi.CardBorder(rows, new Thickness(16, 4, 16, 4));
        AutomationProperties.SetAutomationId(card, "security-events");
        return card;
    }
}
