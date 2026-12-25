using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Postern.App.Services;
using Postern.Core.Api;
using Postern.Core.Auth;
using Postern.Core.Localization;
using Postern.Core.Models;
using Postern.Core.Settings;

namespace Postern.App.Views.Settings;

/// <summary>
/// Settings → Account on a Postern+ Hub (GET /api/v1/plus answers; a self-hosted Hub says 404 and
/// nothing shows): the plan, its status, "Member of a family plan" for members, "Manage account"
/// (the portal in the browser) and "Delete account" (owner) / "Leave family plan" (member), which
/// confirms, asks for the password or a 2FA code when the Hub wants one (or finishes in the
/// browser), says when everything is gone and signs this computer out. Asked of the Hub itself.
/// </summary>
internal sealed class PlusAccountSection
{
    private static readonly HttpClient HubHttp = new(new SocketsHttpHandler { AllowAutoRedirect = false }) { Timeout = TimeSpan.FromSeconds(20) };
    /// <summary>The last answer per Hub: shown again while offline instead of nothing.</summary>
    private static readonly Dictionary<string, PlusStatus?> LastKnown = [];

    private readonly SettingsContext _ctx;
    private readonly StackPanel _cards = new() { Spacing = 4 };
    private int _generation;

    /// <summary>Raised on the UI thread when it becomes clear whether this Hub is a Postern+ Hub.</summary>
    public event Action<bool>? HostedChanged;

    public PlusAccountSection(SettingsContext ctx)
    {
        _ctx = ctx;
        var header = new PlusWordmark(18) { Margin = new Thickness(1, 0, 0, 4) };
        AutomationProperties.SetHeadingLevel(header, Microsoft.UI.Xaml.Automation.Peers.AutomationHeadingLevel.Level2);
        View = SettingsUi.VStack(4, header, _cards);
        AutomationProperties.SetAutomationId(View, "account-plus");
        View.Visibility = Visibility.Collapsed;
        if (LastKnown.TryGetValue(HubKey, out var known)) Render(known);
    }

    /// <summary>The section (collapsed until the Hub says it is a Postern+ Hub).</summary>
    public StackPanel View { get; }

    public PlusStatus? Status { get; private set; }

    private Account Account => _ctx.Session.Account;
    private string HubKey => HubAddress.Origin(Account.Hub);

    /// <summary>Asks the Hub again. Offline or failing: keeps what it showed.</summary>
    public async void Reload()
    {
        var mine = ++_generation;
        PlusStatus? status;
        try
        {
            status = await new HubClient(HubHttp).GetPlusStatusAsync(Account.Hub, Account.Token, Account.EdgeHeaders);
        }
        catch (Exception e)
        {
            Log.Info("postern+: status: " + (e is PosternApiException api ? api.Code + " " : "") + e.Message);
            return;
        }
        if (mine != _generation) return;
        LastKnown[HubKey] = status;
        Render(status);
    }

    private void Render(PlusStatus? s)
    {
        var was = Status is not null;
        Status = s;
        _cards.Children.Clear();
        View.Visibility = s is null ? Visibility.Collapsed : Visibility.Visible;
        if (was != (s is not null) || s is not null) HostedChanged?.Invoke(s is not null);
        if (s is null) return;

        if (!s.Free) _cards.Children.Add(SettingsUi.Card(Loc.Get("Plus_Plan"), null, SettingsUi.Text(PlusSignIn.PlanName(s.Plan), wrap: false), Glyphs.Star, id: "account-plus-plan"));
        var (statusText, note) = StatusText(s);
        // While it's free the status only matters when syncing is paused.
        if (!s.Free || s.Status == "read_only") _cards.Children.Add(SettingsUi.Card(Loc.Get("Plus_Status"), note, SettingsUi.Text(statusText, wrap: false), Glyphs.Info, id: "account-plus-status"));
        if (s.IsMember) _cards.Children.Add(SettingsUi.Card(Loc.Get("Plus_MemberRow"), null, null, Glyphs.People, id: "account-plus-member"));

        var manage = SettingsUi.Button(Loc.Get("Plus_ManageAccount"), () => _ctx.OpenUrl(PortalHome(s)), glyph: Glyphs.OpenInNew, id: "account-plus-manage");
        _cards.Children.Add(SettingsUi.Card(Loc.Get("Plus_ManageAccount"), Loc.Get("Plus_ManageAccountNote"), manage, Glyphs.Globe));

        var label = s.IsMember ? Loc.Get("Plus_LeaveFamily") : Loc.Get("Plus_DeleteAccount");
        var delete = SettingsUi.Button(label, () => _ = DeleteAsync(s), ButtonKind.Danger, id: "account-plus-delete");
        _cards.Children.Add(SettingsUi.Card(label, null, delete, s.IsMember ? Glyphs.SignOut : Glyphs.Delete, danger: true));
    }

    /// <summary>"Active, renews on Jan 19, 2027" and, when read-only, the note under it.</summary>
    private static (string Text, string? Note) StatusText(PlusStatus s)
    {
        string Date(DateTimeOffset d) => PlusSignIn.FormatDate(d, Localizer.Culture);
        return s.Status switch
        {
            "trial" when s.TrialEndsAt is { } t => (Loc.Format("Plus_StatusTrial", Date(t)), null),
            "trial" => (Loc.Get("Plus_StatusActive"), null),
            "active" when s.PeriodEndsAt is { } p => (Loc.Format("Plus_StatusActiveRenews", Date(p)), null),
            "active" => (Loc.Get("Plus_StatusActive"), null),
            "past_due" => (Loc.Get("Plus_StatusPastDue"), null),
            "canceled" when s.PeriodEndsAt is { } p => (Loc.Format("Plus_StatusEnds", Date(p)), null),
            "canceled" => (Loc.Get("Plus_StatusCanceled"), null),
            "read_only" => (Loc.Get("Plus_StatusReadOnly"), Loc.Get("Plus_ReadOnlyNote")),
            _ => (s.Status, null),
        };
    }

    /// <summary>The portal the Hub named (https, or a development portal on this computer); else the app's own.</summary>
    private static string PortalHome(PlusStatus s)
    {
        var portal = PlusSignIn.PortalUrl(string.IsNullOrEmpty(s.PortalUrl) ? PlusSignIn.Portal() : s.PortalUrl);
        return portal + "/";
    }

    private static string PortalDelete(PlusStatus s) => PlusSignIn.PortalPage(PortalHome(s), "/delete").AbsoluteUri;

    // ───────────────────────────── delete / leave ──

    private Task<PlusDeleteAccountResponse> SendDeleteAsync(PlusDeleteAccountRequest req) =>
        new HubClient(HubHttp).DeletePlusAccountAsync(Account.Hub, Account.Token, Account.EdgeHeaders, req);

    private static string ErrorText(Exception e) => Loc.Get("Plus_DeleteErrorTitle") + "\n" + SettingsText.ErrorText(e);

    private async Task DeleteAsync(PlusStatus s)
    {
        var member = s.IsMember;
        // 1. What happens, then {} (enough when this session proved a credential a moment ago).
        PlusDeleteAccountResponse? done = null;
        PlusStepUp? stepUp = null;
        var err = SettingsUi.FieldError(null, "account-plus-delete-error");
        var confirm = SettingsUi.Dialog(
            (member ? Loc.Get("Plus_ConfirmMemberTitle") : Loc.Get("Plus_ConfirmOwnerTitle")),
            SettingsUi.VStack(12, SettingsUi.Text(member ? Loc.Get("Plus_ConfirmMemberBody") : Loc.Get("Plus_ConfirmOwnerBody")), err),
            (member ? Loc.Get("Plus_ConfirmMemberButton") : Loc.Get("Plus_ConfirmOwnerButton")),
            close: Loc.Get("Plus_Cancel"),
            danger: true);
        SettingsUi.WithId(confirm, "account-plus-delete-dialog");
        var busy = false;
        confirm.Closing += (_, e) =>
        {
            if (busy) e.Cancel = true;
        };
        SettingsUi.OnPrimary(confirm, async () =>
        {
            busy = true;
            SettingsUi.SetError(err, null);
            try
            {
                done = await SendDeleteAsync(new PlusDeleteAccountRequest());
                return true;
            }
            catch (Exception e) when (PlusSignIn.StepUp(e) is { } up)
            {
                stepUp = up;
                return true;
            }
            catch (Exception e)
            {
                SettingsUi.SetError(err, ErrorText(e));
                return false;
            }
            finally
            {
                busy = false;
            }
        });
        if (await _ctx.ShowDialogAsync(confirm) != ContentDialogResult.Primary) return;

        // 2. The Hub wants proof: the password, or a 2FA code / the browser.
        if (done is null && stepUp is not null) done = await StepUpAsync(s, stepUp);
        if (done is null) return;

        // 3. Done: when everything is gone, then signed out like "Sign out".
        await ShowDoneAsync(member, done);
        Log.Info($"postern+: {(member ? "left the family plan" : "account deleted")}; signing out");
        try
        {
            await _ctx.Session.SignOutAsync();
        }
        catch (Exception e)
        {
            Log.Info("postern+: delete: local sign-out: " + e.Message);
        }
        _ctx.CloseWindow();
    }

    private enum StepUpMode { Password, Code, Browser }

    /// <summary>"Confirm it's you": the answer of the retried delete, or null when cancelled or finished in the browser.</summary>
    private async Task<PlusDeleteAccountResponse?> StepUpAsync(PlusStatus s, PlusStepUp first)
    {
        var mode = first.Password ? StepUpMode.Password : StepUpMode.Code;
        PlusDeleteAccountResponse? done = null;
        var openBrowser = false;

        var intro = SettingsUi.Text("");
        var password = AccountKit.Password(Loc.Get("Plus_PasswordField"), "account-plus-stepup-password");
        password.Width = double.NaN;
        var code = new TextBox { InputScope = AccountKit.Scope(Microsoft.UI.Xaml.Input.InputScopeNameValue.NumericPin), MaxLength = 12, IsSpellCheckEnabled = false };
        SettingsUi.WithId(code, "account-plus-stepup-code", Loc.Get("Plus_CodeField"));
        var passwordField = AccountKit.Field(Loc.Get("Plus_PasswordField"), password);
        var codeField = AccountKit.Field(Loc.Get("Plus_CodeField"), code);
        var err = SettingsUi.FieldError(null, "account-plus-stepup-error");
        var d = SettingsUi.Dialog(Loc.Get("Plus_StepUpTitle"), SettingsUi.VStack(12, intro, passwordField, codeField, err), Loc.Get("Plus_Confirm"), close: Loc.Get("Plus_Cancel"), danger: true);
        SettingsUi.WithId(d, "account-plus-stepup-dialog");

        void Show()
        {
            intro.Text = mode switch
            {
                StepUpMode.Password => Loc.Get("Plus_StepUpPassword"),
                StepUpMode.Code => Loc.Get("Plus_StepUpCode"),
                _ => Loc.Get("Plus_StepUpBrowser"),
            };
            passwordField.Visibility = mode == StepUpMode.Password ? Visibility.Visible : Visibility.Collapsed;
            codeField.Visibility = mode == StepUpMode.Code ? Visibility.Visible : Visibility.Collapsed;
            d.PrimaryButtonText = mode == StepUpMode.Browser ? Loc.Get("Plus_ContinueInBrowser") : Loc.Get("Plus_Confirm");
            d.SecondaryButtonText = mode == StepUpMode.Code ? Loc.Get("Plus_ContinueInBrowser") : "";
            d.PrimaryButtonStyle = mode == StepUpMode.Browser ? null : SettingsUi.DangerButtonStyle;
            d.DefaultButton = mode == StepUpMode.Browser ? ContentDialogButton.Primary : ContentDialogButton.None;
            UpdateEnabled();
        }

        void UpdateEnabled() => d.IsPrimaryButtonEnabled = mode switch
        {
            StepUpMode.Password => password.Password.Length > 0,
            StepUpMode.Code => code.Text.Trim().Length > 0,
            _ => true,
        };

        password.PasswordChanged += (_, _) => UpdateEnabled();
        code.TextChanged += (_, _) => UpdateEnabled();
        var busy = false;
        d.Closing += (_, e) =>
        {
            if (busy) e.Cancel = true;
        };
        d.SecondaryButtonClick += (_, _) => openBrowser = true;
        SettingsUi.OnPrimary(d, async () =>
        {
            if (mode == StepUpMode.Browser)
            {
                openBrowser = true;
                return true;
            }
            var req = mode == StepUpMode.Password
                ? new PlusDeleteAccountRequest { Password = password.Password }
                : new PlusDeleteAccountRequest { Code = code.Text.Trim() };
            if (req.Password is { Length: 0 } || req.Code is { Length: 0 }) return false;
            busy = true;
            SettingsUi.SetError(err, null);
            try
            {
                done = await SendDeleteAsync(req);
                return true;
            }
            catch (Exception e) when (PlusSignIn.StepUp(e) is { } again)
            {
                // Still not enough: the password case says why (wrong password); otherwise only the browser is left.
                if (!again.Password) mode = StepUpMode.Browser;
                SettingsUi.SetError(err, again.Message);
                Show();
                return false;
            }
            catch (Exception e)
            {
                SettingsUi.SetError(err, ErrorText(e));
                return false;
            }
            finally
            {
                busy = false;
            }
        });
        Show();
        var result = await _ctx.ShowDialogAsync(d);
        if (openBrowser || (result == ContentDialogResult.Secondary))
        {
            _ctx.OpenUrl(PortalDelete(s));
            return null;
        }
        return result == ContentDialogResult.Primary ? done : null;
    }

    private async Task ShowDoneAsync(bool member, PlusDeleteAccountResponse done)
    {
        var date = PlusSignIn.FormatDate(done.DeletesAt, Localizer.Culture);
        var d = new ContentDialog
        {
            Title = member ? Loc.Get("Plus_DoneMemberTitle") : Loc.Get("Plus_DoneOwnerTitle"),
            Content = new TextBlock { Text = member ? Loc.Format("Plus_DoneMemberBody", date) : Loc.Format("Plus_DoneOwnerBody", date), TextWrapping = TextWrapping.Wrap },
            CloseButtonText = Loc.Get("Plus_OK"),
            DefaultButton = ContentDialogButton.Close,
        };
        SettingsUi.WithId(d, "account-plus-done-dialog");
        await _ctx.ShowDialogAsync(d);
    }
}
