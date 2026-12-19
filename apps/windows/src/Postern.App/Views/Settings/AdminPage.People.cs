using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Postern.Core.Settings;

namespace Postern.App.Views.Settings;

/// <summary>Admin → People and Open invites: the people on the Hub, the invite dialog, the temporary password.</summary>
public sealed partial class AdminPage
{
    // ───────────────────────────── people ──

    private UIElement RenderUsers(List<JsonObject> list)
    {
        var sp = new StackPanel { Spacing = 4 };
        foreach (var u in list) sp.Children.Add(UserRow(u));
        return sp;
    }

    private UIElement UserRow(JsonObject u)
    {
        var id = RuleModel.Str(u, "id");
        var name = RuleModel.Str(u, "name");
        var isAdmin = RuleModel.Str(u, "role") == "admin";
        var disabled = RuleModel.Bool(u, "disabled", false);
        var me = id == Ctx.State.User?.Id;

        var header = SettingsUi.HStack(8, SettingsUi.Text(name),
            isAdmin ? SettingsUi.Badge("Admin", Tone.Accent) : null,
            disabled ? SettingsUi.Badge("Disabled", Tone.Warning) : null);
        var parts = new List<string> { RuleModel.Str(u, "email") };
        parts.Add(SettingsText.Plural((long)(RuleModel.Num(u["mailboxCount"]) ?? 0), "{n} mailbox", "{n} mailboxes"));
        if (RuleModel.Bool(u, "totpEnabled", false)) parts.Add("two-step verification on");
        if (SettingsText.Date(u["lastSeenAt"]) is { } seen) parts.Add($"last seen {SettingsText.InSentence(SettingsText.ListDate(seen))}");
        var description = string.Join(" · ", parts.Where(x => x.Length > 0));

        UIElement? controls = null;
        if (!me)
        {
            var row = SettingsUi.HStack(4);
            row.Children.Add(SettingsUi.Button("Reset password…", () => _ = ResetPasswordAsync(u), ButtonKind.Subtle, id: $"admin-user-reset-{id}"));
            if (disabled)
                row.Children.Add(SettingsUi.AsyncButton("Enable", () => EnableAsync(u), ButtonKind.Subtle, id: $"admin-user-enable-{id}"));
            else
                row.Children.Add(SettingsUi.Button("Disable…", () => _ = DisableAsync(u), ButtonKind.Subtle, id: $"admin-user-disable-{id}"));
            row.Children.Add(SettingsUi.MoreButton($"More for {name}", $"admin-user-more-{id}",
                isAdmin
                    ? new SettingsUi.MenuItem("Make member", () => _ = SetRoleAsync(u, "member"), Glyphs.Contact, Id: $"admin-user-member-{id}")
                    : new SettingsUi.MenuItem("Make admin", () => _ = SetRoleAsync(u, "admin"), Glyphs.Admin, Id: $"admin-user-admin-{id}"),
                new SettingsUi.MenuItem("", () => { }),
                new SettingsUi.MenuItem("Delete…", () => _ = DeleteUserAsync(u), Glyphs.Delete, Danger: true, Id: $"admin-user-delete-{id}")));
            controls = row;
        }
        var card = SettingsUi.Card(header, description, controls, Glyphs.Contact, $"admin-user-{id}");
        AutomationProperties.SetName(card, name);
        return card;
    }

    private void ReplaceUser(string id, Action<JsonObject> change) =>
        _users?.Update(list => [.. list.Select(k =>
        {
            if (RuleModel.Str(k, "id") != id) return k;
            var c = (JsonObject)k.DeepClone();
            change(c);
            return c;
        })]);

    private async Task ResetPasswordAsync(JsonObject u)
    {
        var id = RuleModel.Str(u, "id");
        var name = RuleModel.Str(u, "name");
        // An encryption password can't be reset, only started over (docs/dev/ZERO-ACCESS.md).
        var startOver = u["zeroAccess"]?.GetValueKind() == System.Text.Json.JsonValueKind.True;
        string? pw = null;
        var ok = startOver
            ? await ConfirmRunAsync($"Start over for {name}?", $"{name} has an encryption password, which you can't reset. They can set a new one with their recovery key on the sign-in page. Only if they lost that too: starting over turns the encryption password off, and their mailbox sign-ins and the mail saved on this Hub can't be read any more. Their mail stays with their mail providers; they sign in to their mailboxes again.", "Start over", null, async () =>
            {
                var r = await Ctx.Api.SendJsonAsync(HttpMethod.Post, $"/api/v1/admin/users/{Uri.EscapeDataString(id)}/reset-password", new JsonObject { ["startOver"] = true });
                pw = RuleModel.Str(r, "temporaryPassword");
            })
            : await ConfirmRunAsync($"Reset the password of {name}?", "Their current password stops working right away. You get a temporary password to pass on to them.", "Reset password", null, async () =>
            {
                var r = await Ctx.Api.SendJsonAsync(HttpMethod.Post, $"/api/v1/admin/users/{Uri.EscapeDataString(id)}/reset-password");
                pw = RuleModel.Str(r, "temporaryPassword");
            });
        if (ok && !string.IsNullOrEmpty(pw)) await ShowTempPasswordAsync(name, pw);
    }

    private async Task ShowTempPasswordAsync(string name, string pw)
    {
        var code = SettingsUi.Mono(pw, 16);
        SettingsUi.WithId(code, "admin-temp-password");
        var box = SettingsUi.CardBorder(code, new Thickness(12, 8, 12, 8));
        box.MinHeight = 0;
        var body = SettingsUi.VStack(12, SettingsUi.Text("Pass it on privately. It isn't shown again, and they should change it after signing in."), box);
        var d = SettingsUi.Dialog($"Temporary password for {name}", body, "Done", close: "", secondary: "Copy", width: 420);
        d.CloseButtonText = null;
        d.DefaultButton = ContentDialogButton.Primary;
        SettingsUi.WithId(d, "admin-temp-password-dialog");
        d.SecondaryButtonClick += (s, e) =>
        {
            e.Cancel = true;
            Ctx.Copy(pw, "Password copied");
        };
        await Ctx.ShowDialogAsync(d);
    }

    private async Task EnableAsync(JsonObject u)
    {
        var id = RuleModel.Str(u, "id");
        var name = RuleModel.Str(u, "name");
        try
        {
            await Ctx.Api.SendJsonAsync(HttpMethod.Patch, $"/api/v1/admin/users/{Uri.EscapeDataString(id)}", new JsonObject { ["disabled"] = false });
            ReplaceUser(id, k => k["disabled"] = false);
            Ctx.Toast($"{name} can sign in again");
        }
        catch (Exception e)
        {
            Ctx.Toast($"{name} is still disabled. {SettingsText.ErrorText(e)}", error: true);
        }
    }

    private async Task DisableAsync(JsonObject u)
    {
        var id = RuleModel.Str(u, "id");
        var name = RuleModel.Str(u, "name");
        await ConfirmRunAsync($"Disable {name}?", "They are signed out everywhere and can't sign in until you enable them again. Their mailboxes and settings are kept.", "Disable", $"{name} is disabled", async () =>
        {
            await Ctx.Api.SendJsonAsync(HttpMethod.Patch, $"/api/v1/admin/users/{Uri.EscapeDataString(id)}", new JsonObject { ["disabled"] = true });
            ReplaceUser(id, k => k["disabled"] = true);
        });
    }

    /// <summary>Makes someone an admin (asks first) or a member again (at once).</summary>
    private async Task SetRoleAsync(JsonObject u, string role)
    {
        var id = RuleModel.Str(u, "id");
        var name = RuleModel.Str(u, "name");
        async Task Run()
        {
            var next = await Ctx.Api.SendJsonAsync(HttpMethod.Patch, $"/api/v1/admin/users/{Uri.EscapeDataString(id)}", new JsonObject { ["role"] = role });
            ReplaceUser(id, k =>
            {
                if (next is JsonObject n) foreach (var (key, v) in n) k[key] = v?.DeepClone();
                k["role"] = role;
            });
        }
        if (role == "admin")
        {
            await ConfirmRunAsync($"Make {name} an admin?", "Admins see this page: they manage the people, invites and sign-in setup of your Hub.", "Make admin", $"{name} is now an admin", Run, danger: false);
            return;
        }
        try
        {
            await Run();
            Ctx.Toast($"{name} is now a member");
        }
        catch (Exception e)
        {
            Ctx.Toast($"{name} is still an admin. {SettingsText.ErrorText(e)}", error: true);
        }
    }

    private async Task DeleteUserAsync(JsonObject u)
    {
        var id = RuleModel.Str(u, "id");
        var name = RuleModel.Str(u, "name");
        await ConfirmRunAsync($"Delete {name}?", "Their account, their mailboxes and all their mail on your Hub are deleted for good. This can't be undone. To keep their mail, disable them instead.", "Delete for good", $"{name} was deleted", async () =>
        {
            await Ctx.Api.SendJsonAsync(HttpMethod.Delete, $"/api/v1/admin/users/{Uri.EscapeDataString(id)}");
            _users?.Update(list => [.. list.Where(k => RuleModel.Str(k, "id") != id)]);
            _health?.Reload();
            _status?.Reload();
        });
    }

    // ───────────────────────────── invites ──

    private UIElement RenderInvites(List<JsonObject> list)
    {
        var open = list.Where(i => SettingsText.Date(i["usedAt"]) is null && RuleModel.Str(i, "usedAt").Length == 0).ToList();
        var sp = new StackPanel { Spacing = 4 };
        if (open.Count == 0)
        {
            sp.Children.Add(SettingsUi.Empty("No open invites.", Glyphs.Mail));
            return sp;
        }
        foreach (var i in open) sp.Children.Add(InviteRow(i));
        return sp;
    }

    private UIElement InviteRow(JsonObject i)
    {
        var id = RuleModel.Str(i, "id");
        var email = RuleModel.Str(i, "email");
        var url = RuleModel.Str(i, "url");
        var role = RuleModel.Str(i, "role") == "admin" ? "Admin" : "Member";
        var expires = SettingsText.Date(i["expiresAt"]) is { } at ? SettingsText.InSentence(SettingsText.FutureDate(at)) : "";
        var controls = SettingsUi.HStack(4,
            SettingsUi.Button("Copy link", () => Ctx.Copy(url, "Invite link copied"), ButtonKind.Subtle, Glyphs.Copy, $"admin-invite-copy-{id}"),
            SettingsUi.IconButton(Glyphs.Delete, "Revoke invite", () => _ = RevokeAsync(id), $"admin-invite-revoke-{id}"));
        return SettingsUi.Card(email.Length > 0 ? email : "Anyone with the link", $"{role} · expires {expires}", controls, Glyphs.Link, $"admin-invite-{id}");
    }

    private Task RevokeAsync(string id) =>
        ConfirmRunAsync("Revoke this invite?", "The link stops working. You can create a new invite at any time.", "Revoke invite", "Invite revoked", async () =>
        {
            await Ctx.Api.SendJsonAsync(HttpMethod.Delete, $"/api/v1/admin/invites/{Uri.EscapeDataString(id)}");
            _invites?.Update(list => [.. list.Where(k => RuleModel.Str(k, "id") != id)]);
        });

    /// <summary>"Invite someone": an optional address and the role, then the link to send ("Invite ready").</summary>
    private async Task InviteAsync()
    {
        var email = new TextBox { Header = "Their email (optional)", InputScope = new Microsoft.UI.Xaml.Input.InputScope { Names = { new Microsoft.UI.Xaml.Input.InputScopeName(Microsoft.UI.Xaml.Input.InputScopeNameValue.EmailSmtpAddress) } } };
        SettingsUi.WithId(email, "admin-invite-email", "Their email (optional)");
        var role = new RadioButtons { Header = "Role", MaxColumns = 2 };
        role.Items.Add(new RadioButton { Content = "Member", Tag = "member" });
        role.Items.Add(new RadioButton { Content = "Admin", Tag = "admin" });
        role.SelectedIndex = 0;
        SettingsUi.WithId(role, "admin-invite-role", "Role");
        var error = SettingsUi.Info(null, "", InfoBarSeverity.Error, id: "admin-invite-error");
        error.IsOpen = false;
        var intro = SettingsUi.Text("They get their own private account on your Hub.");
        var form = SettingsUi.VStack(14, intro, error, SettingsUi.VStack(4, email, SettingsUi.Hint("With an address, only that person can use the link.")), role);

        var d = SettingsUi.Dialog("Invite someone", form, "Create invite link", width: 440);
        SettingsUi.WithId(d, "admin-invite-dialog");
        d.Opened += (_, _) => email.Focus(FocusState.Programmatic);
        // Enter submits like the web form: the dialog's default button is "Create invite link".
        string? link = null;

        async Task<bool> CreateAsync()
        {
            if (link is not null) return true;
            var body = new JsonObject { ["role"] = (role.SelectedItem as RadioButton)?.Tag as string ?? "member" };
            if (email.Text.Trim().Length > 0) body["email"] = email.Text.Trim();
            d.IsPrimaryButtonEnabled = false;
            try
            {
                var inv = await Ctx.Api.SendJsonAsync(HttpMethod.Post, "/api/v1/admin/invites", body) as JsonObject;
                if (inv is null) return true;
                link = RuleModel.Str(inv, "url");
                _invites?.Update(list => [.. list, inv]);
                ShowReady();
                return false;
            }
            catch (Exception e)
            {
                error.Message = $"The invite wasn't created. {SettingsText.ErrorText(e)}";
                error.IsOpen = true;
                return false;
            }
            finally
            {
                d.IsPrimaryButtonEnabled = true;
            }
        }

        void ShowReady()
        {
            d.Title = "Invite ready";
            var code = SettingsUi.Mono(link!, 13);
            SettingsUi.WithId(code, "admin-invite-link");
            var box = SettingsUi.CardBorder(code, new Thickness(12, 8, 12, 8));
            box.MinHeight = 0;
            ((ScrollViewer)d.Content).Content = SettingsUi.VStack(12, SettingsUi.Text("Send this link. It works once and expires in 7 days."), box);
            d.PrimaryButtonText = "Done";
            d.SecondaryButtonText = "Copy link";
            d.CloseButtonText = "";
            d.DefaultButton = ContentDialogButton.Primary;
        }

        d.SecondaryButtonClick += (s, e) =>
        {
            e.Cancel = true;
            if (link is not null) Ctx.Copy(link, "Invite link copied");
        };
        SettingsUi.OnPrimary(d, CreateAsync);
        await Ctx.ShowDialogAsync(d);
    }

    /// <summary>A confirmation that runs the action while it stays open (web: useConfirm): "done" in the snackbar, a failure shown in the dialog.</summary>
    private async Task<bool> ConfirmRunAsync(string title, string body, string confirm, string? done, Func<Task> run, bool danger = true)
    {
        var error = SettingsUi.Info(null, "", InfoBarSeverity.Error, id: "admin-confirm-error");
        error.IsOpen = false;
        var d = SettingsUi.Dialog(title, SettingsUi.VStack(12, SettingsUi.Text(body), error), confirm, danger: danger, width: 400);
        SettingsUi.WithId(d, "admin-confirm");
        var ok = false;
        SettingsUi.OnPrimary(d, async () =>
        {
            try
            {
                await run();
                ok = true;
                if (done is not null) Ctx.Toast(done);
                return true;
            }
            catch (Exception e)
            {
                error.Message = SettingsText.ErrorText(e);
                error.IsOpen = true;
                return false;
            }
        });
        await Ctx.ShowDialogAsync(d);
        return ok;
    }
}
