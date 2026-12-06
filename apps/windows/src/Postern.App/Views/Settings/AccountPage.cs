using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Input;
using Postern.Core.Settings;

namespace Postern.App.Views.Settings;

/// <summary>
/// Settings → Account (web: AccountSettings): profile (name, sign-in email with the current password
/// when it changes), password change, export, sign out, and deleting the account.
/// </summary>
public sealed class AccountPage : SettingsPage
{
    private const string Description = "Your account: one sign-in for all your mailboxes, on every device.";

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
    private bool _busyProfile, _busyPw, _busyExport;

    public AccountPage(SettingsContext ctx) : base(ctx)
    {
        var p = NewPage("Account", Description);
        _savedName = Ctx.State.User?.Name ?? "";
        _savedEmail = Ctx.State.User?.Email ?? "";

        // ── Profile
        var profile = SettingsUi.Section(_online, "Profile", id: "account-profile");
        _name = new TextBox { Text = _savedName, Width = 280 };
        SettingsUi.WithId(_name, "account-name", "Name");
        _email = new TextBox { Text = _savedEmail, Width = 280, InputScope = AccountKit.Scope(InputScopeNameValue.EmailSmtpAddress) };
        SettingsUi.WithId(_email, "account-email", "Sign-in email");
        _emailPw = AccountKit.Password("Current password", "account-email-password");
        _emailPwCard = SettingsUi.Card("Current password", "Needed to change the sign-in email.", _emailPw);
        _emailPwCard.Visibility = Visibility.Collapsed;
        _saveProfile = SettingsUi.Button("Save", () => _ = SaveProfileAsync(), ButtonKind.Accent, id: "account-profile-save");
        profile.Children.Add(SettingsUi.Card("Name", null, _name));
        profile.Children.Add(SettingsUi.Card("Sign-in email", null, _email));
        profile.Children.Add(_emailPwCard);
        profile.Children.Add(AccountKit.EndRow(_saveProfile));
        _name.TextChanged += (s, e) => UpdateProfile();
        _email.TextChanged += (s, e) => UpdateProfile();
        foreach (var box in new UIElement[] { _name, _email, _emailPw }) SettingsUi.OnEnter(box, () => _ = SaveProfileAsync());

        // ── Password
        var pw = SettingsUi.Section(_online, "Password", "Changing it signs out your other devices.", id: "account-password");
        _cur = AccountKit.Password("Current password", "account-password-current");
        _next = AccountKit.Password("New password", "account-password-new");
        _changePw = SettingsUi.Button("Change password", () => _ = ChangePasswordAsync(), ButtonKind.Accent, id: "account-password-change");
        pw.Children.Add(SettingsUi.Card("Current password", null, _cur));
        pw.Children.Add(SettingsUi.Card("New password", "At least 10 characters.", _next));
        pw.Children.Add(AccountKit.EndRow(_changePw));
        _cur.PasswordChanged += (s, e) => UpdatePassword();
        _next.PasswordChanged += (s, e) => UpdatePassword();
        SettingsUi.OnEnter(_cur, () => _ = ChangePasswordAsync());
        SettingsUi.OnEnter(_next, () => _ = ChangePasswordAsync());

        // ── Your data
        var data = SettingsUi.Section(_online, "Your data", id: "account-data");
        _export = SettingsUi.Button("Download", () => _ = ExportAsync(), glyph: Glyphs.Download, id: "account-export");
        data.Children.Add(SettingsUi.Card("Export settings", "A file with your mailboxes (without passwords), identities, rules, templates and settings.", _export, Glyphs.Download));
        data.Children.Add(SignOutCard("account-signout"));

        // ── Delete account
        var del = SettingsUi.Section(_online, "Delete account", danger: true, id: "account-delete-section");
        del.Children.Add(SettingsUi.Card("Delete your account and everything in it",
            "Removes your account, mailbox sign-ins and settings from your Hub and signs out every device. Nothing is deleted at your mail providers.",
            SettingsUi.Button("Delete account…", () => _ = DeleteAccountAsync(), ButtonKind.Danger, id: "account-delete"), Glyphs.Delete, danger: true));

        // ── Hub away (this computer gets mail itself): only signing out works.
        var off = SettingsUi.Section(_offline, null);
        off.Children.Add(SettingsUi.HubOffline(Ctx, "Your profile, password and account data are kept on your Hub"));
        SettingsUi.Section(_offline, null).Children.Add(SignOutCard("account-signout-offline"));

        p.Body.Children.Add(_online);
        p.Body.Children.Add(_offline);
        UpdateProfile();
        UpdatePassword();
        ShowOffline();
        Hook(() => Ctx.Session.ConnectionChanged += OnConnection, () => Ctx.Session.ConnectionChanged -= OnConnection);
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

    public override void OnShown() => ShowOffline();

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
                Ctx.Saved("Profile saved");
            }
            catch (Exception e)
            {
                Ctx.Toast($"Your profile wasn't saved. {SettingsText.ErrorText(e)}", error: true);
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
                Ctx.Toast("Password changed. Your other devices were signed out.");
            }
            catch (Exception e)
            {
                Ctx.Toast($"Your password wasn't changed. {SettingsText.ErrorText(e)}", error: true);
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
        await AccountKit.Busy(_export, () => Ctx.DownloadToFileAsync("/api/v1/account/export", $"postern-export-{DateTime.UtcNow:yyyy-MM-dd}.json", ".json", "JSON file"));
        _busyExport = false;
        _export.IsEnabled = true;
    }

    private Border SignOutCard(string id) =>
        SettingsUi.Card("Sign out", "Signs this computer out and removes the mail saved on it.",
            SettingsUi.Button("Sign out…", () => _ = AccountKit.SignOutAsync(Ctx), id: id), Glyphs.SignOut);

    // ───────────────────────────── delete ──

    private async Task DeleteAccountAsync()
    {
        var pw = AccountKit.Password("Password", "account-delete-password");
        pw.Width = double.NaN;
        var err = SettingsUi.FieldError(null, "account-delete-error");
        var content = SettingsUi.VStack(12,
            SettingsUi.Text("This can't be undone. Enter your password to confirm."),
            AccountKit.Field("Password", pw),
            err);
        var d = SettingsUi.Dialog("Delete your account?", content, "Delete account", danger: true);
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
                SettingsUi.SetError(err, $"Your account wasn't deleted. {SettingsText.ErrorText(e)}");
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
        var body = "The mail saved on this computer is removed. Nothing is deleted from your mailboxes.";
        if (pending > 0) body += " " + SettingsText.Plural(pending, "{n} change that hasn't been sent yet will be lost.", "{n} changes that haven't been sent yet will be lost.");
        var err = SettingsUi.FieldError(null, "signout-error");
        var d = SettingsUi.Dialog("Sign out?", SettingsUi.VStack(12, SettingsUi.Text(body), err), "Sign out", danger: true);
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
                SettingsUi.SetError(err, $"Couldn't sign out. {SettingsText.ErrorText(e)}");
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
