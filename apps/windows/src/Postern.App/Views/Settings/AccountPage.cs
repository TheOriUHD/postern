using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Input;
using Postern.Core.Settings;
using Postern.Core.Localization;

namespace Postern.App.Views.Settings;

/// <summary>
/// Settings → Account (web: AccountSettings): language (the account's and this computer's), profile
/// (name, sign-in email with the current password when it changes), password change, export, sign
/// out, and deleting the account.
/// </summary>
public sealed class AccountPage : SettingsPage
{
    private static string Description => Loc.Get("Account_Description");

    private readonly StackPanel _online = new() { Spacing = 28 };
    private readonly StackPanel _offline = new() { Spacing = 28 };
    private bool _wasOffline;

    private string _savedName;
    private string _savedEmail;
    private readonly TextBox _name;
    private readonly TextBox _email;
    private readonly PasswordBox _emailPw;
    private readonly Border _emailPwCard;
    private readonly Button _saveProfile;
    private readonly PasswordBox _cur;
    private readonly PasswordBox _next;
    private readonly Button _changePw;
    private readonly Button _export;
    private readonly PlusAccountSection _plus;
    private readonly LanguageSection _language;
    private readonly FrameworkElement? _deleteSection;
    private bool _busyProfile, _busyPw, _busyExport;

    public AccountPage(SettingsContext ctx) : base(ctx)
    {
        var p = NewPage(Loc.Get("Account_Title"), Description);
        _savedName = Ctx.State.User?.Name ?? "";
        _savedEmail = Ctx.State.User?.Email ?? "";

        // ── Postern+ (only on a hosted Hub): plan, status, manage, delete or leave.
        _plus = new PlusAccountSection(Ctx);
        _online.Children.Add(_plus.View);

        // ── Language (the account's, and this computer's own)
        _language = new LanguageSection(Ctx, _online);

        // ── Profile
        var profile = SettingsUi.Section(_online, Loc.Get("Account_Profile"), id: "account-profile");
        _name = new TextBox { Text = _savedName, Width = 280 };
        SettingsUi.WithId(_name, "account-name", Loc.Get("Account_Name"));
        _email = new TextBox { Text = _savedEmail, Width = 280, InputScope = AccountKit.Scope(InputScopeNameValue.EmailSmtpAddress) };
        SettingsUi.WithId(_email, "account-email", Loc.Get("Account_SignInEmail"));
        _emailPw = AccountKit.Password(Loc.Get("Account_CurrentPassword"), "account-email-password");
        _emailPwCard = SettingsUi.Card(Loc.Get("Account_CurrentPassword"), Loc.Get("Account_CurrentPasswordHint"), _emailPw);
        _emailPwCard.Visibility = Visibility.Collapsed;
        _saveProfile = SettingsUi.Button(Loc.Get("Account_Save"), () => _ = SaveProfileAsync(), ButtonKind.Accent, id: "account-profile-save");
        profile.Children.Add(SettingsUi.Card(Loc.Get("Account_Name"), null, _name));
        profile.Children.Add(SettingsUi.Card(Loc.Get("Account_SignInEmail"), null, _email));
        profile.Children.Add(_emailPwCard);
        profile.Children.Add(AccountKit.EndRow(_saveProfile));
        _name.TextChanged += (s, e) => UpdateProfile();
        _email.TextChanged += (s, e) => UpdateProfile();
        foreach (var box in new UIElement[] { _name, _email, _emailPw }) SettingsUi.OnEnter(box, () => _ = SaveProfileAsync());

        // ── Password
        var pw = SettingsUi.Section(_online, Loc.Get("Account_Password"), Loc.Get("Account_PasswordHint"), id: "account-password");
        _cur = AccountKit.Password(Loc.Get("Account_CurrentPassword"), "account-password-current");
        _next = AccountKit.Password(Loc.Get("Account_NewPassword"), "account-password-new");
        _changePw = SettingsUi.Button(Loc.Get("Account_ChangePassword"), () => _ = ChangePasswordAsync(), ButtonKind.Accent, id: "account-password-change");
        pw.Children.Add(SettingsUi.Card(Loc.Get("Account_CurrentPassword"), null, _cur));
        pw.Children.Add(SettingsUi.Card(Loc.Get("Account_NewPassword"), Loc.Get("Account_NewPasswordHint"), _next));
        pw.Children.Add(AccountKit.EndRow(_changePw));
        _cur.PasswordChanged += (s, e) => UpdatePassword();
        _next.PasswordChanged += (s, e) => UpdatePassword();
        SettingsUi.OnEnter(_cur, () => _ = ChangePasswordAsync());
        SettingsUi.OnEnter(_next, () => _ = ChangePasswordAsync());

        // ── Your data
        var data = SettingsUi.Section(_online, Loc.Get("Account_YourData"), id: "account-data");
        _export = SettingsUi.Button(Loc.Get("Account_Download"), () => _ = ExportAsync(), glyph: Glyphs.Download, id: "account-export");
        data.Children.Add(SettingsUi.Card(Loc.Get("Account_ExportTitle"), Loc.Get("Account_ExportDescription"), _export, Glyphs.Download));
        data.Children.Add(SignOutCard("account-signout"));

        // ── Delete account
        var del = SettingsUi.Section(_online, Loc.Get("Account_DeleteSection"), danger: true, id: "account-delete-section");
        del.Children.Add(SettingsUi.Card(Loc.Get("Account_DeleteTitle"),
            Loc.Get("Account_DeleteDescription"),
            SettingsUi.Button(Loc.Get("Account_DeleteButton"), () => _ = DeleteAccountAsync(), ButtonKind.Danger, id: "account-delete"), Glyphs.Delete, danger: true));
        // A Postern+ account is deleted (or a family plan left) in the Postern+ section instead.
        _deleteSection = del.Parent as FrameworkElement;
        _plus.HostedChanged += OnHostedChanged;
        OnHostedChanged(_plus.Status is not null);

        // ── Hub away (this computer gets mail itself): only signing out works.
        var off = SettingsUi.Section(_offline, null);
        off.Children.Add(SettingsUi.HubOffline(Ctx, Loc.Get("Account_HubAwayWhat")));
        SettingsUi.Section(_offline, null).Children.Add(SignOutCard("account-signout-offline"));

        p.Body.Children.Add(_online);
        p.Body.Children.Add(_offline);
        UpdateProfile();
        UpdatePassword();
        ShowOffline();
        Hook(() => Ctx.Session.ConnectionChanged += OnConnection, () => Ctx.Session.ConnectionChanged -= OnConnection);
        Hook(() => Ctx.SettingsChanged += _language.Refresh, () => Ctx.SettingsChanged -= _language.Refresh);
    }

    private bool HubAway => Ctx.IsEngine && !Ctx.Session.HubOnline;

    private void OnConnection()
    {
        if (HubAway != _wasOffline) ShowOffline();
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
        _plus.Reload();
    }

    private void OnHostedChanged(bool hosted)
    {
        if (_deleteSection is not null) _deleteSection.Visibility = hosted ? Visibility.Collapsed : Visibility.Visible;
    }

    // ───────────────────────────── profile ──

    private bool EmailChanged => _email.Text.Trim() != _savedEmail;
    private bool ProfileChanged => _name.Text.Trim() != _savedName || EmailChanged;
    private bool CanSaveProfile => ProfileChanged && _name.Text.Trim().Length > 0 && _email.Text.Trim().Length > 0;

    private void UpdateProfile()
    {
        _emailPwCard.Visibility = EmailChanged ? Visibility.Visible : Visibility.Collapsed;
        if (!_busyProfile) _saveProfile.IsEnabled = CanSaveProfile;
    }

    private async Task SaveProfileAsync()
    {
        if (!CanSaveProfile || _busyProfile) return;
        _busyProfile = true;
        var name = _name.Text.Trim();
        var email = _email.Text.Trim();
        var body = new JsonObject { ["name"] = name, ["email"] = email };
        if (EmailChanged && _emailPw.Password.Length > 0) body["currentPassword"] = _emailPw.Password;
        await AccountKit.Busy(_saveProfile, async () =>
        {
            try
            {
                var u = await Ctx.Api.SendJsonAsync(HttpMethod.Patch, "/api/v1/account", body);
                _savedName = AccountKit.Str(u, "name") ?? name;
                _savedEmail = AccountKit.Str(u, "email") ?? email;
                _name.Text = _savedName;
                _email.Text = _savedEmail;
                _emailPw.Password = "";
                var (n, m) = (_savedName, _savedEmail);
                Ctx.Session.UpdateUser(x => x with { Name = n, Email = m });
                Ctx.Saved(Loc.Get("Account_ProfileSaved"));
            }
            catch (Exception e)
            {
                Ctx.Toast(Loc.Format("Account_ProfileNotSaved", SettingsText.ErrorText(e)), error: true);
            }
        });
        _busyProfile = false;
        UpdateProfile();
    }

    // ───────────────────────────── password ──

    private bool CanChangePassword => _cur.Password.Length > 0 && _next.Password.Length >= 10;

    private void UpdatePassword()
    {
        if (!_busyPw) _changePw.IsEnabled = CanChangePassword;
    }

    private async Task ChangePasswordAsync()
    {
        if (!CanChangePassword || _busyPw) return;
        _busyPw = true;
        var body = new JsonObject { ["currentPassword"] = _cur.Password, ["newPassword"] = _next.Password };
        await AccountKit.Busy(_changePw, async () =>
        {
            try
            {
                await Ctx.Api.SendJsonAsync(HttpMethod.Post, "/api/v1/account/password", body);
                _cur.Password = "";
                _next.Password = "";
                Ctx.Toast(Loc.Get("Account_PasswordChanged"));
            }
            catch (Exception e)
            {
                Ctx.Toast(Loc.Format("Account_PasswordNotChanged", SettingsText.ErrorText(e)), error: true);
            }
        });
        _busyPw = false;
        UpdatePassword();
    }

    // ───────────────────────────── data ──

    private async Task ExportAsync()
    {
        if (_busyExport) return;
        _busyExport = true;
        // DownloadToFileAsync says where the file went, or why it wasn't saved.
        await AccountKit.Busy(_export, () => Ctx.DownloadToFileAsync("/api/v1/account/export", $"postern-export-{DateTime.UtcNow:yyyy-MM-dd}.json", ".json", Loc.Get("Account_JsonFile")));
        _busyExport = false;
        _export.IsEnabled = true;
    }

    private Border SignOutCard(string id) =>
        SettingsUi.Card(Loc.Get("Account_SignOutTitle"), Loc.Get("Account_SignOutDescription"),
            SettingsUi.Button(Loc.Get("Account_SignOutButton"), () => _ = AccountKit.SignOutAsync(Ctx), id: id), Glyphs.SignOut);

    // ───────────────────────────── delete ──

    private async Task DeleteAccountAsync()
    {
        var pw = AccountKit.Password(Loc.Get("Account_Password"), "account-delete-password");
        pw.Width = double.NaN;
        var err = SettingsUi.FieldError(null, "account-delete-error");
        var content = SettingsUi.VStack(12,
            SettingsUi.Text(Loc.Get("Account_DeleteDialogBody")),
            AccountKit.Field(Loc.Get("Account_Password"), pw),
            err);
        var d = SettingsUi.Dialog(Loc.Get("Account_DeleteDialogTitle"), content, Loc.Get("Account_DeleteSection"), danger: true);
        SettingsUi.WithId(d, "account-delete-dialog");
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
        SettingsUi.OnPrimary(d, async () =>
        {
            if (pw.Password.Length == 0) return false;
            busy = true;
            SettingsUi.SetError(err, null);
            try
            {
                await Ctx.Api.SendJsonAsync(HttpMethod.Delete, "/api/v1/account", new JsonObject { ["password"] = pw.Password });
            }
            catch (Exception e)
            {
                busy = false;
                SettingsUi.SetError(err, Loc.Format("Account_DeleteNotDeleted", SettingsText.ErrorText(e)));
                return false;
            }
            busy = false;
            return true;
        });
        if (await Ctx.ShowDialogAsync(d) != ContentDialogResult.Primary) return;
        // The account is gone: forget it on this computer too (the Hub has signed every device out).
        try
        {
            await Ctx.Session.SignOutAsync();
        }
        catch (Exception e)
        {
            Postern.App.Services.Log.Info("delete account: local sign-out: " + e.Message);
        }
        Ctx.CloseWindow();
    }
}

/// <summary>Small pieces shared by the Account, Security and Devices pages and the pairing dialogs.</summary>
internal static class AccountKit
{
    public static string? Str(JsonNode? n, string key) =>
        n?[key] is JsonValue v && v.TryGetValue<string>(out var s) ? s : null;

    public static bool Bool(JsonNode? n, string key) =>
        n?[key] is JsonValue v && v.TryGetValue<bool>(out var b) && b;

    public static InputScope Scope(InputScopeNameValue name)
    {
        var s = new InputScope();
        s.Names.Add(new InputScopeName(name));
        return s;
    }

    public static PasswordBox Password(string name, string id)
    {
        var p = new PasswordBox { Width = 280 };
        SettingsUi.WithId(p, id, name);
        return p;
    }

    /// <summary>A label above a field, in dialogs.</summary>
    public static StackPanel Field(string label, FrameworkElement box)
    {
        var l = SettingsUi.Text(label);
        AutomationProperties.SetLabeledBy(box, l);
        if (box is Control c && AutomationProperties.GetName(c) is null or "") AutomationProperties.SetName(c, label);
        return SettingsUi.VStack(4, l, box);
    }

    /// <summary>A form's submit button on its own line, at the right (web: set-row-end).</summary>
    public static Grid EndRow(UIElement button)
    {
        var g = new Grid { Margin = new Thickness(0, 4, 0, 0) };
        if (button is FrameworkElement fe) fe.HorizontalAlignment = HorizontalAlignment.Right;
        g.Children.Add(button);
        return g;
    }

    /// <summary>Disables the button and shows a ring in it while <paramref name="work"/> runs; the caller sets IsEnabled after.</summary>
    public static async Task Busy(Button b, Func<Task> work)
    {
        var content = b.Content;
        var text = AutomationProperties.GetName(b);
        b.IsEnabled = false;
        b.Content = SettingsUi.HStack(8, new ProgressRing { Width = 14, Height = 14, IsActive = true }, new TextBlock { Text = text });
        try
        {
            await work();
        }
        finally
        {
            b.Content = content;
        }
    }

    /// <summary>
    /// The web's confirm(): title, what happens, a red action; it runs inside the dialog (busy),
    /// says <paramref name="done"/> when it worked and keeps the dialog open with the reason when not.
    /// </summary>
    public static async Task<bool> ConfirmRunAsync(SettingsContext ctx, string title, string body, string primary, string? done, Func<Task> run, string id)
    {
        var err = SettingsUi.FieldError(null, id + "-error");
        var d = SettingsUi.Dialog(title, SettingsUi.VStack(12, SettingsUi.Text(body), err), primary, danger: true);
        SettingsUi.WithId(d, id);
        var busy = false;
        d.Closing += (s, e) =>
        {
            if (busy) e.Cancel = true;
        };
        SettingsUi.OnPrimary(d, async () =>
        {
            busy = true;
            SettingsUi.SetError(err, null);
            try
            {
                await run();
                return true;
            }
            catch (Exception e)
            {
                SettingsUi.SetError(err, SettingsText.ErrorText(e));
                return false;
            }
            finally
            {
                busy = false;
            }
        });
        var ok = await ctx.ShowDialogAsync(d) == ContentDialogResult.Primary;
        if (ok && done is not null) ctx.Toast(done);
        return ok;
    }

    /// <summary>"Sign out?" (web: SignOutDialog), then signs this computer out and closes Settings.</summary>
    public static async Task SignOutAsync(SettingsContext ctx)
    {
        var pending = ctx.State.Hub?.PendingChanges ?? 0;
        var body = pending > 0 ? Loc.Plural("AccountKit_SignOutBodyPending", pending) : Loc.Get("AccountKit_SignOutBody");
        var err = SettingsUi.FieldError(null, "signout-error");
        var d = SettingsUi.Dialog(Loc.Get("AccountKit_SignOutTitle"), SettingsUi.VStack(12, SettingsUi.Text(body), err), Loc.Get("Account_SignOutTitle"), danger: true);
        SettingsUi.WithId(d, "signout-dialog");
        var busy = false;
        d.Closing += (s, e) =>
        {
            if (busy) e.Cancel = true;
        };
        SettingsUi.OnPrimary(d, async () =>
        {
            busy = true;
            SettingsUi.SetError(err, null);
            try
            {
                await ctx.Session.SignOutAsync();
                return true;
            }
            catch (Exception e)
            {
                SettingsUi.SetError(err, Loc.Format("AccountKit_SignOutError", SettingsText.ErrorText(e)));
                return false;
            }
            finally
            {
                busy = false;
            }
        });
        if (await ctx.ShowDialogAsync(d) == ContentDialogResult.Primary) ctx.CloseWindow();
    }
}
