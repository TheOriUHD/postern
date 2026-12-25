using System.Net;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Postern.App.Services.Desktop;
using Postern.Core.Api;
using Postern.Core.Compose;
using Postern.Core.Localization;
using Postern.Core.Models;
using Postern.Core.Settings;

namespace Postern.App.Views.Settings;

/// <summary>
/// Settings → Digital signatures (docs/dev/SMIME.md): add a certificate file and its password
/// once and every device signs; the list with "Sign my messages", expiry warnings and remove.
/// </summary>
public sealed class SigningPage : SettingsPage
{
    /// <summary>The Hub takes files up to this size; larger ones are certainly not certificates.</summary>
    private const long MaxFileBytes = 256 * 1024;

    private readonly Loader<List<SmimeCertificate>> _list;
    private readonly TextBlock _fileName;
    private readonly PasswordBox _password;
    private readonly Button _add;
    private readonly TextBlock _error = SettingsUi.FieldError(null, "signing-error");
    private string? _path;
    private bool _busy;

    public SigningPage(SettingsContext ctx) : base(ctx)
    {
        var p = NewPage(Loc.Get("Signing_Title"), Loc.Get("Signing_Description"));

        _list = new Loader<List<SmimeCertificate>>(ctx, Loc.Get("Signing_What"), FetchAsync, Render, notAvailable: Loc.Get("Signing_What"));
        p.Body.Children.Add(_list.View);

        var add = SettingsUi.Section(p.Body, Loc.Get("Signing_AddTitle"), Loc.Get("Signing_AddHint"));
        _fileName = SettingsUi.Caption(Loc.Get("Signing_NoFile"));
        _fileName.VerticalAlignment = VerticalAlignment.Center;
        var choose = SettingsUi.Button(Loc.Get("Signing_ChooseFile"), () => _ = ChooseAsync(), id: "signing-choose");
        add.Children.Add(SettingsUi.Card(Loc.Get("Signing_File"), _fileName, choose, Glyphs.Attach));

        _password = AccountKit.Password(Loc.Get("Signing_Password"), "signing-password");
        add.Children.Add(SettingsUi.Card(Loc.Get("Signing_Password"), Loc.Get("Signing_PasswordHint"), _password, Glyphs.Key));
        SettingsUi.OnEnter(_password, () => _ = AddAsync());

        _add = SettingsUi.Button(Loc.Get("Signing_Add"), () => _ = AddAsync(), ButtonKind.Accent, id: "signing-add");
        _add.IsEnabled = false;
        add.Children.Add(_error);
        add.Children.Add(AccountKit.EndRow(_add));

        _list.Reload();
    }

    public override void OnShown() => _list.Reload();

    private async Task<List<SmimeCertificate>> FetchAsync()
    {
        try
        {
            return await Ctx.Api.GetSmimeCertificatesAsync();
        }
        catch (PosternApiException e) when (e.Status == HttpStatusCode.NotFound)
        {
            // A Hub from before signing has no such address.
            throw new PosternApiException(HttpStatusCode.NotImplemented, "not_implemented", e.Message);
        }
    }

    private UIElement Render(List<SmimeCertificate> certificates)
    {
        if (certificates.Count == 0) return SettingsUi.Empty(Loc.Get("Signing_Empty"), Glyphs.Shield);
        var sp = new StackPanel { Spacing = 4 };
        foreach (var c in certificates) sp.Children.Add(Row(c));
        return sp;
    }

    private static string Date(DateTimeOffset? d) => d?.LocalDateTime.ToString("d", Loc.Culture) ?? "";

    private FrameworkElement Row(SmimeCertificate c)
    {
        var state = Signing.ExpiryOf(c, DateTimeOffset.Now);
        var address = c.Emails.Count > 0 ? string.Join(", ", c.Emails) : c.Name;
        var toggle = SettingsUi.Toggle(c.SignByDefault, on => _ = SetDefaultAsync(c.Id, on), Loc.Format("Signing_SignName", address), "signing-default-" + c.Id);
        var label = SettingsUi.Text(Loc.Get("Signing_Sign"), wrap: false);
        label.VerticalAlignment = VerticalAlignment.Center;
        var remove = SettingsUi.IconButton(Glyphs.Delete, Loc.Format("Signing_RemoveName", address), () => _ = RemoveAsync(c.Id, address), "signing-remove-" + c.Id);
        // An expired certificate signs nothing: no switch (web: Certificates).
        var controls = state == Signing.Expiry.Expired ? SettingsUi.HStack(8, remove) : SettingsUi.HStack(8, label, toggle, remove);
        var card = SettingsUi.Card(address, Loc.Format("Signing_Details", c.Name, c.Issuer, Date(c.NotAfter)), controls, Glyphs.Shield, "signing-row-" + c.Id);

        if (state == Signing.Expiry.Fine) return card;
        var warning = state == Signing.Expiry.Expired
            ? SettingsUi.Info(Loc.Get("Signing_ExpiredTitle"), Loc.Format("Signing_Expired", Date(c.NotAfter)), InfoBarSeverity.Error, id: "signing-expired-" + c.Id)
            : SettingsUi.Info(Loc.Get("Signing_ExpiresSoonTitle"), Loc.Format("Signing_ExpiresSoon", Date(c.NotAfter)), InfoBarSeverity.Warning, id: "signing-expiring-" + c.Id);
        return SettingsUi.VStack(4, card, warning);
    }

    private async Task ChooseAsync()
    {
        try
        {
            var paths = await Pickers.OpenAsync(Ctx.Hwnd, false, [".p12", ".pfx"]);
            if (paths.Count == 0) return;
            _path = paths[0];
            _fileName.Text = Path.GetFileName(_path);
            _add.IsEnabled = !_busy;
            SettingsUi.SetError(_error, null);
            _password.Focus(FocusState.Programmatic);
        }
        catch (Exception e)
        {
            SettingsUi.SetError(_error, Loc.Format("Compose_FileDialogFailed", SettingsText.ErrorText(e)));
        }
    }

    private async Task AddAsync()
    {
        if (_path is not { } path || _busy) return;
        _busy = true;
        _add.IsEnabled = false;
        SettingsUi.SetError(_error, null);
        try
        {
            if (new FileInfo(path).Length > MaxFileBytes)
            {
                SettingsUi.SetError(_error, Loc.Get("Signing_TooLarge"));
                return;
            }
            var data = await File.ReadAllBytesAsync(path);
            var added = await Ctx.Api.AddSmimeCertificateAsync(data, _password.Password);
            _path = null;
            _password.Password = "";
            _fileName.Text = Loc.Get("Signing_NoFile");
            Ctx.Toast(Loc.Format("Signing_Added", string.Join(", ", added.Emails)));
            Changed();
        }
        catch (PosternApiException e) when (e.Status == HttpStatusCode.BadRequest)
        {
            // The Hub's own words ("wrong password"…), as they are.
            SettingsUi.SetError(_error, SettingsText.ErrorText(e));
        }
        catch (Exception e)
        {
            SettingsUi.SetError(_error, SettingsText.ErrorText(e));
        }
        finally
        {
            _busy = false;
            _add.IsEnabled = _path is not null;
        }
    }

    private async Task SetDefaultAsync(string id, bool on)
    {
        try
        {
            await Ctx.Api.SetSmimeSignByDefaultAsync(id, on);
            Changed();
        }
        catch (Exception e)
        {
            Ctx.Toast(Loc.Format("SettingsUi_NotSaved", SettingsText.ErrorText(e)), error: true);
            _list.Reload();
        }
    }

    private Task RemoveAsync(string id, string address) => SettingsKit.ConfirmRunAsync(Ctx,
        Loc.Format("Signing_RemoveTitle", address),
        Loc.Get("Signing_RemoveBody"),
        Loc.Get("Signing_Remove"), danger: true,
        Loc.Get("Signing_Removed"),
        async () =>
        {
            await Ctx.Api.RemoveSmimeCertificateAsync(id);
            Changed();
        });

    private void Changed()
    {
        ComposeWindow.NotifyCertificatesChanged(Ctx.Session);
        _list.Reload();
    }
}
