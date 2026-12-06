using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Postern.Core.Settings;

namespace Postern.App.Views.Settings;

/// <summary>Admin → Sign-in with Google and Microsoft, and Mailboxes on your Hub.</summary>
public sealed partial class AdminPage
{
    // What is typed into the provider forms (kept across redraws; the Google secret is write-only).
    private string _gId = "";
    private string _gSecret = "";
    private string _msId = "";
    private string _msTenant = "common";
    private string? _providerBusy;

    private void TakeProviderFields(JsonObject p)
    {
        _gId = RuleModel.Str(p["google"], "clientId");
        _msId = RuleModel.Str(p["microsoft"], "clientId");
        _msTenant = RuleModel.Str(p["microsoft"], "tenant") is { Length: > 0 } t ? t : "common";
        _providers?.Render();
    }

    private static string SourceText(string source) => source switch
    {
        "none" or "" => "Not set up",
        "env" => "Set in the Hub's configuration",
        _ => "Set up",
    };

    private UIElement RenderProviders(JsonObject pr)
    {
        var sp = new StackPanel { Spacing = 4 };
        sp.Children.Add(GoogleCard(pr["google"] as JsonObject ?? new JsonObject()));
        sp.Children.Add(MicrosoftCard(pr["microsoft"] as JsonObject ?? new JsonObject()));
        return sp;
    }

    private static UIElement Steps(params UIElement[] steps)
    {
        var grid = new Grid { ColumnSpacing = 8, RowSpacing = 8 };
        grid.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        grid.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        for (var i = 0; i < steps.Length; i++)
        {
            grid.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
            var n = SettingsUi.Text($"{i + 1}.");
            n.Foreground = SettingsUi.Res("TextFillColorSecondaryBrush");
            Grid.SetRow(n, i);
            grid.Children.Add(n);
            var s = (FrameworkElement)steps[i];
            Grid.SetRow(s, i);
            Grid.SetColumn(s, 1);
            grid.Children.Add(s);
        }
        return grid;
    }

    private UIElement ProviderHead(string title, string source, string id)
    {
        var badge = SettingsUi.Badge(SourceText(source), source is "none" or "" ? Tone.Neutral : Tone.Success);
        SettingsUi.WithId(badge, id, SourceText(source));
        return SettingsUi.HStack(10, SettingsUi.Strong(title), badge);
    }

    private UIElement GoogleCard(JsonObject g)
    {
        var source = RuleModel.Str(g, "source");
        var env = source == "env";
        var redirect = RuleModel.Str(g, "redirectUri");
        var redirectRow = SettingsUi.HStack(4, SettingsUi.Mono(redirect, 13), SettingsUi.IconButton(Glyphs.Copy, "Copy redirect URI", () => Ctx.Copy(redirect, "Redirect URI copied"), "admin-google-redirect-copy"));
        var redirectBox = SettingsUi.CardBorder(redirectRow, new Thickness(10, 4, 4, 4));
        redirectBox.MinHeight = 0;
        redirectBox.Background = SettingsUi.Res("ControlFillColorSecondaryBrush");
        redirectBox.HorizontalAlignment = HorizontalAlignment.Left;
        redirectBox.Margin = new Thickness(0, 6, 0, 0);
        var step2 = SettingsUi.VStack(2,
            SettingsUi.Text("Configure the OAuth consent screen: user type External, then Publish app so its status is “In production”."),
            SettingsUi.Caption("Unverified is fine for personal use (up to 100 people). Don't leave it in Testing: Google then ends the sign-in after 7 days and every Gmail mailbox asks to sign in again each week."));
        var steps = Steps(
            SettingsUi.Text("In Google Cloud Console, create a project and enable the Gmail API."),
            step2,
            SettingsUi.Text("Under Data Access, add the scope https://mail.google.com/."),
            SettingsUi.VStack(0, SettingsUi.Text("Create an OAuth client ID of type “Web application” with exactly this redirect URI:"), redirectBox),
            SettingsUi.Text("Paste the client ID and secret here."));

        var id = new TextBox { Text = _gId, PlaceholderText = "Client ID", IsEnabled = !env, IsSpellCheckEnabled = false, MinWidth = 260 };
        SettingsUi.WithId(id, "admin-google-client-id", "Google client ID");
        var secret = new PasswordBox { Password = _gSecret, PlaceholderText = RuleModel.Bool(g, "hasSecret", false) ? "••••••••" : "Client secret", IsEnabled = !env, MinWidth = 220 };
        SettingsUi.WithId(secret, "admin-google-client-secret", "Google client secret");
        Button save = null!;
        void Sync() => save.IsEnabled = _gId.Trim().Length > 0 && !env && _providerBusy != "google";
        save = SettingsUi.Button("Save", () => _ = SaveGoogleAsync(), ButtonKind.Accent, id: "admin-google-save");
        id.TextChanged += (_, _) =>
        {
            _gId = id.Text;
            Sync();
        };
        secret.PasswordChanged += (_, _) => _gSecret = secret.Password;
        SettingsUi.OnEnter(id, () => { if (save.IsEnabled) _ = SaveGoogleAsync(); });
        SettingsUi.OnEnter(secret, () => { if (save.IsEnabled) _ = SaveGoogleAsync(); });
        Sync();
        var form = FormRow(id, secret, save);
        var card = SettingsUi.CardBorder(SettingsUi.VStack(14, ProviderHead("Google (Gmail)", source, "admin-google-status"), steps, form), new Thickness(16));
        AutomationProperties.SetAutomationId(card, "admin-google");
        return card;
    }

    private UIElement MicrosoftCard(JsonObject m)
    {
        var source = RuleModel.Str(m, "source");
        var env = source == "env";
        var steps = Steps(
            SettingsUi.Text("In the Azure portal, register an app (“Accounts in any organizational directory and personal Microsoft accounts”)."),
            SettingsUi.Text("Under Authentication, enable “Allow public client flows”. People sign in with a code on Microsoft's page, so no redirect URI is needed."),
            SettingsUi.Text("Add delegated permissions: IMAP.AccessAsUser.All, SMTP.Send, offline_access (or Mail.ReadWrite + Mail.Send for Graph)."));

        var id = new TextBox { Text = _msId, PlaceholderText = "Application (client) ID", IsEnabled = !env, IsSpellCheckEnabled = false, MinWidth = 260 };
        SettingsUi.WithId(id, "admin-microsoft-client-id", "Microsoft client ID");
        var tenant = new TextBox { Text = _msTenant, PlaceholderText = "common", IsEnabled = !env, IsSpellCheckEnabled = false, Width = 160 };
        SettingsUi.WithId(tenant, "admin-microsoft-tenant", "Tenant");
        Button save = null!;
        void Sync() => save.IsEnabled = _msId.Trim().Length > 0 && !env && _providerBusy != "microsoft";
        save = SettingsUi.Button("Save", () => _ = SaveMicrosoftAsync(), ButtonKind.Accent, id: "admin-microsoft-save");
        id.TextChanged += (_, _) =>
        {
            _msId = id.Text;
            Sync();
        };
        tenant.TextChanged += (_, _) => _msTenant = tenant.Text;
        SettingsUi.OnEnter(id, () => { if (save.IsEnabled) _ = SaveMicrosoftAsync(); });
        SettingsUi.OnEnter(tenant, () => { if (save.IsEnabled) _ = SaveMicrosoftAsync(); });
        Sync();
        var form = FormRow(id, tenant, save);
        var card = SettingsUi.CardBorder(SettingsUi.VStack(14, ProviderHead("Microsoft (Outlook, Microsoft 365)", source, "admin-microsoft-status"), steps, form), new Thickness(16));
        AutomationProperties.SetAutomationId(card, "admin-microsoft");
        return card;
    }

    private static Grid FormRow(FrameworkElement a, FrameworkElement b, FrameworkElement button)
    {
        var g = new Grid { ColumnSpacing = 8 };
        g.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        g.ColumnDefinitions.Add(new ColumnDefinition { Width = b.Width > 0 ? GridLength.Auto : new GridLength(1, GridUnitType.Star) });
        g.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        g.Children.Add(a);
        Grid.SetColumn(b, 1);
        g.Children.Add(b);
        Grid.SetColumn(button, 2);
        g.Children.Add(button);
        return g;
    }

    private async Task SaveGoogleAsync()
    {
        if (_providerBusy is not null) return;
        _providerBusy = "google";
        _providers?.Render();
        try
        {
            var next = await Ctx.Api.SendJsonAsync(HttpMethod.Put, "/api/v1/admin/providers/google", new JsonObject { ["clientId"] = _gId.Trim(), ["clientSecret"] = _gSecret });
            _gSecret = "";
            _providerBusy = null;
            if (next is JsonObject n)
            {
                _providers?.SetData(n);
                TakeProviderFields(n);
            }
            Ctx.Saved("Google sign-in saved");
        }
        catch (Exception e)
        {
            Ctx.Toast($"Google sign-in wasn't saved. {SettingsText.ErrorText(e)}", error: true);
        }
        finally
        {
            _providerBusy = null;
            _providers?.Render();
        }
    }

    private async Task SaveMicrosoftAsync()
    {
        if (_providerBusy is not null) return;
        _providerBusy = "microsoft";
        _providers?.Render();
        try
        {
            var body = new JsonObject { ["clientId"] = _msId.Trim() };
            if (_msTenant.Trim().Length > 0) body["tenant"] = _msTenant.Trim();
            var next = await Ctx.Api.SendJsonAsync(HttpMethod.Put, "/api/v1/admin/providers/microsoft", body);
            _providerBusy = null;
            if (next is JsonObject n)
            {
                _providers?.SetData(n);
                TakeProviderFields(n);
            }
            Ctx.Saved("Microsoft sign-in saved");
        }
        catch (Exception e)
        {
            Ctx.Toast($"Microsoft sign-in wasn't saved. {SettingsText.ErrorText(e)}", error: true);
        }
        finally
        {
            _providerBusy = null;
            _providers?.Render();
        }
    }

    // ───────────────────────────── mailboxes on the Hub ──

    private UIElement RenderHealth(List<JsonObject> list)
    {
        if (list.Count == 0) return SettingsUi.Empty("Nobody has added a mailbox yet.", Glyphs.Mail);
        var grid = new Grid { ColumnSpacing = 16, RowSpacing = 10 };
        grid.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(3, GridUnitType.Star) });
        grid.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(2, GridUnitType.Star) });
        grid.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(3, GridUnitType.Star) });
        grid.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        grid.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });

        void Put(FrameworkElement e, int row, int col)
        {
            Grid.SetRow(e, row);
            Grid.SetColumn(e, col);
            e.VerticalAlignment = VerticalAlignment.Top;
            grid.Children.Add(e);
        }

        grid.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
        string[] heads = ["Mailbox", "Owner", "Status", "Messages", "Behind by"];
        for (var c = 0; c < heads.Length; c++)
        {
            var h = SettingsUi.Caption(heads[c]);
            if (c >= 3) h.HorizontalAlignment = HorizontalAlignment.Right;
            Put(h, 0, c);
        }

        var row = 1;
        foreach (var h in list)
        {
            grid.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
            var mb = h["mailbox"] as JsonObject ?? new JsonObject();
            var mbEmail = RuleModel.Str(mb, "email");
            var mailbox = SettingsUi.HStack(8, SettingsUi.Dot(RuleModel.Str(mb, "color")), SettingsUi.Text(mbEmail));
            AutomationProperties.SetAutomationId(mailbox, "admin-health-" + RuleModel.Str(mb, "id"));
            Put(mailbox, row, 0);

            var owner = SettingsUi.Text(RuleModel.Str(h, "ownerEmail"));
            owner.Foreground = SettingsUi.Res("TextFillColorSecondaryBrush");
            Put(owner, row, 1);

            var progress = RuleModel.Num((mb["backfill"] as JsonObject)?["progress"]) ?? 0;
            var st = SettingsText.MailboxStatus(RuleModel.Str(mb, "status"), RuleModel.Str(mb, "statusMessage"), progress);
            var details = RuleModel.Str(h, "lastError") is { Length: > 0 } le ? le : st.Details;
            var stText = SettingsUi.Text(st.Text);
            if (st.Tone == "error") stText.Foreground = SettingsUi.Res("SystemFillColorCriticalBrush");
            else if (st.Tone == "warn") stText.Foreground = SettingsUi.Res("SystemFillColorCautionBrush");
            var status = SettingsUi.VStack(2, stText);
            if (!string.IsNullOrEmpty(details))
            {
                var tech = SettingsUi.Mono(details, 12);
                tech.Visibility = Visibility.Collapsed;
                tech.Foreground = SettingsUi.Res("TextFillColorSecondaryBrush");
                HyperlinkButton? toggle = null;
                toggle = SettingsUi.Link("Technical details", () =>
                {
                    tech.Visibility = tech.Visibility == Visibility.Visible ? Visibility.Collapsed : Visibility.Visible;
                }, "admin-health-details-" + RuleModel.Str(mb, "id"));
                toggle.FontSize = 12;
                status.Children.Add(toggle);
                status.Children.Add(tech);
            }
            Put(status, row, 2);

            var count = SettingsUi.Text(SettingsText.Count((long)(RuleModel.Num(h["messageCount"]) ?? 0)));
            count.HorizontalAlignment = HorizontalAlignment.Right;
            Put(count, row, 3);

            var lagN = RuleModel.Num(h["lagSeconds"]);
            var lag = SettingsUi.Text(lagN is { } l ? SettingsText.Lag(l) : "—");
            lag.HorizontalAlignment = HorizontalAlignment.Right;
            Put(lag, row, 4);
            row++;
        }
        var scroll = new ScrollViewer { Content = grid, HorizontalScrollMode = ScrollMode.Auto, HorizontalScrollBarVisibility = ScrollBarVisibility.Auto, VerticalScrollMode = ScrollMode.Disabled };
        return SettingsUi.CardBorder(scroll, new Thickness(16));
    }
}
