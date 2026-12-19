using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Postern.Core.Settings;
using Postern.Core.Localization;

namespace Postern.App.Views.Settings;

/// <summary>
/// Settings → Admin (web: Admin.tsx): the Hub's status, its name and who may join, the people on
/// it (reset password, disable / enable, role, delete), open invites, sign-in with Google and
/// Microsoft (client secrets are write-only) and every mailbox on the Hub with its sync health.
/// Only admins see it. When this device's engine can't reach the Hub, one calm state replaces the
/// page. `--open settings:admin/invite` opens the invite dialog.
/// </summary>
public sealed partial class AdminPage : SettingsPage, ISettingsTarget
{
    private readonly StackPanel _normal = new() { Spacing = 28 };
    private readonly StackPanel _offline = new() { Visibility = Visibility.Collapsed };
    private readonly Loader<JsonObject>? _status;
    private readonly Loader<List<JsonObject>>? _users;
    private readonly Loader<List<JsonObject>>? _invites;
    private readonly Loader<JsonObject>? _providers;
    private readonly Loader<List<JsonObject>>? _health;
    private string _hubName;
    private string _registration;
    private bool _hubAway;

    public AdminPage(SettingsContext ctx) : base(ctx)
    {
        _hubName = Ctx.State.Hub?.Name ?? "";
        _registration = Ctx.State.Hub?.Auth.Registration is { Length: > 0 } r ? r : "invite";
        if (!Ctx.IsAdmin)
        {
            var np = NewPage(Loc.Get("Admin_Title"));
            SettingsUi.Section(np.Body, null).Children.Add(SettingsUi.Empty(Loc.Get("Admin_OnlyAdmins"), Glyphs.Lock));
            return;
        }

        var p = NewPage(Loc.Get("Admin_Title"), Loc.Get("Admin_Description"));
        p.Body.Children.Add(_offline);
        p.Body.Children.Add(_normal);

        _status = new Loader<JsonObject>(Ctx, Loc.Get("Admin_LoadStatus"), Watch(async () => await Ctx.Api.GetJsonAsync("/api/v1/admin/status") as JsonObject ?? new JsonObject()), RenderStatus);
        _users = new Loader<List<JsonObject>>(Ctx, Loc.Get("Admin_LoadUsers"), Watch(async () => RuleModel.ObjList((await Ctx.Api.GetJsonAsync("/api/v1/admin/users"))?["users"])), RenderUsers);
        _invites = new Loader<List<JsonObject>>(Ctx, Loc.Get("Admin_LoadInvites"), Watch(async () => RuleModel.ObjList((await Ctx.Api.GetJsonAsync("/api/v1/admin/invites"))?["invites"])), RenderInvites);
        _providers = new Loader<JsonObject>(Ctx, Loc.Get("Admin_LoadProviders"), Watch(async () => await Ctx.Api.GetJsonAsync("/api/v1/admin/providers") as JsonObject ?? new JsonObject()), RenderProviders);
        _health = new Loader<List<JsonObject>>(Ctx, Loc.Get("Admin_LoadHealth"), Watch(async () => RuleModel.ObjList((await Ctx.Api.GetJsonAsync("/api/v1/admin/sync-health"))?["mailboxes"])), RenderHealth);
        _providers.Arrived += TakeProviderFields;

        SettingsUi.Section(_normal, Loc.Get("Admin_Status"), id: "admin-status").Children.Add(_status.View);
        BuildHubSection();
        var people = SettingsUi.Section(_normal, Loc.Get("Admin_People"), id: "admin-people");
        people.Children.Add(_users.View);
        var invite = SettingsUi.Button(Loc.Get("Admin_InviteSomeone"), () => _ = InviteAsync(), ButtonKind.Accent, Glyphs.Add, "admin-invite");
        invite.HorizontalAlignment = HorizontalAlignment.Right;
        invite.Margin = new Thickness(0, 4, 0, 0);
        people.Children.Add(invite);
        SettingsUi.Section(_normal, Loc.Get("Admin_OpenInvites"), id: "admin-invites").Children.Add(_invites.View);
        SettingsUi.Section(_normal, Loc.Get("Admin_ProvidersTitle"), Loc.Get("Admin_ProvidersDescription"), id: "admin-providers").Children.Add(_providers.View);
        SettingsUi.Section(_normal, Loc.Get("Admin_MailboxesOnHub"), id: "admin-health").Children.Add(_health.View);

        Hook(() => Ctx.Session.ConnectionChanged += OnConnection, () => Ctx.Session.ConnectionChanged -= OnConnection);
        ShowState();
        ReloadAll();
    }

    public void OpenTarget(string target)
    {
        if (target == "invite" && Ctx.IsAdmin) _ = InviteAsync();
    }

    private void ReloadAll()
    {
        _hubAway = false;
        ShowState();
        _status?.Reload();
        _users?.Reload();
        _invites?.Reload();
        _providers?.Reload();
        _health?.Reload();
    }

    /// <summary>Notices "the Hub can't be reached" from any part, so the page shows one state instead of five errors.</summary>
    private Func<Task<T>> Watch<T>(Func<Task<T>> fetch) => async () =>
    {
        try
        {
            return await fetch();
        }
        catch (Exception e) when (Ctx.IsEngine && SettingsText.IsHubUnreachable(e))
        {
            Ctx.Post(() =>
            {
                _hubAway = true;
                ShowState();
            });
            throw;
        }
    };

    private bool HubOffline => Ctx.IsEngine && (!Ctx.Session.HubOnline || _hubAway);

    private void ShowState()
    {
        var off = HubOffline;
        _normal.Visibility = off ? Visibility.Collapsed : Visibility.Visible;
        _offline.Visibility = off ? Visibility.Visible : Visibility.Collapsed;
        if (off && _offline.Children.Count == 0)
            _offline.Children.Add(SettingsUi.HubOffline(Ctx, Loc.Get("Admin_HubAwayWhat"), ReloadAll));
    }

    private bool _wasOffline;

    private void OnConnection()
    {
        var offline = Ctx.IsEngine && !Ctx.Session.HubOnline;
        if (_wasOffline && !offline) ReloadAll();
        else ShowState();
        _wasOffline = offline;
    }

    // ───────────────────────────── status ──

    private UIElement RenderStatus(JsonObject st)
    {
        var sp = new StackPanel { Spacing = 4 };
        foreach (var w in RuleModel.StrList(st["warnings"]))
            sp.Children.Add(SettingsUi.Info(null, w, InfoBarSeverity.Warning, id: "admin-warning"));

        var relay = st["relay"] as JsonObject;
        var relayText = RuleModel.Bool(relay, "configured", false) ? (RuleModel.Bool(relay, "ok", false) ? Loc.Get("Admin_RelayWorking") : Loc.Get("Admin_RelayUnreachable")) : Loc.Get("Admin_NotSetUp");
        var backup = SettingsText.Date(st["lastBackupAt"]);
        var publicUrl = RuleModel.Str(st, "publicUrl");
        var items = new (string Id, string Label, string Value, bool Mono)[]
        {
            ("version", Loc.Get("Admin_StatVersion"), RuleModel.Str(st, "version"), true),
            ("running", Loc.Get("Admin_StatRunningFor"), SettingsText.Uptime((long)(RuleModel.Num(st["uptimeSeconds"]) ?? 0)), false),
            ("people", Loc.Get("Admin_StatPeople"), SettingsText.Count((long)(RuleModel.Num(st["users"]) ?? 0)), false),
            ("database", Loc.Get("Admin_StatDatabase"), SettingsText.Bytes((long)(RuleModel.Num(st["dbSizeBytes"]) ?? 0)), false),
            ("mail", Loc.Get("Admin_StatMailStorage"), SettingsText.Bytes((long)(RuleModel.Num(st["blobSizeBytes"]) ?? 0)), false),
            ("free", Loc.Get("Admin_StatFreeDisk"), SettingsText.Bytes((long)(RuleModel.Num(st["freeDiskBytes"]) ?? 0)), false),
            ("web", Loc.Get("Admin_StatWebAddress"), publicUrl.Length > 0 ? publicUrl : Loc.Get("Admin_NotSet"), publicUrl.Length > 0),
            ("secure", Loc.Get("Admin_StatSecure"), RuleModel.Bool(st, "tls", false) ? Loc.Get("Admin_Yes") : Loc.Get("Admin_No"), false),
            ("phone", Loc.Get("Admin_StatPhoneNotifications"), relayText, false),
            ("last", Loc.Get("Admin_StatLastBackup"), backup is { } b ? SettingsText.ListDate(b) : Loc.Get("Admin_Never"), false),
        };

        // Two columns of label / value pairs, like Windows Settings → System → About.
        var grid = new Grid { ColumnSpacing = 24, RowSpacing = 12 };
        grid.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        grid.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        for (var i = 0; i < items.Length; i++)
        {
            if (i % 2 == 0) grid.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
            var (itemId, label, value, mono) = items[i];
            var v = mono ? SettingsUi.Mono(value) : SettingsUi.Text(value);
            v.IsTextSelectionEnabled = true;
            var cell = SettingsUi.VStack(2, SettingsUi.Caption(label), v);
            AutomationProperties.SetName(cell, $"{label}: {value}");
            AutomationProperties.SetAutomationId(cell, "admin-status-" + itemId);
            Grid.SetRow(cell, i / 2);
            Grid.SetColumn(cell, i % 2);
            grid.Children.Add(cell);
        }
        sp.Children.Add(SettingsUi.CardBorder(grid, new Thickness(16)));
        return sp;
    }

    // ───────────────────────────── your Hub ──

    private StackPanel _hubCards = null!;

    private void BuildHubSection()
    {
        _hubCards = SettingsUi.Section(_normal, Loc.Get("Admin_YourHub"), id: "admin-hub");
        RenderHub();
    }

    private void RenderHub()
    {
        _hubCards.Children.Clear();
        var box = new TextBox { Text = _hubName, Width = 240 };
        SettingsUi.WithId(box, "admin-hub-name", Loc.Get("Admin_Name"));
        Button save = null!;
        var busy = false;
        void Sync() => save.IsEnabled = !busy && box.Text.Trim().Length > 0 && box.Text.Trim() != _hubName;
        async Task Submit()
        {
            var v = box.Text.Trim();
            if (busy || v.Length == 0 || v == _hubName) return;
            busy = true;
            Sync();
            await SaveHubAsync(new JsonObject { ["hubName"] = v });
            busy = false;
            Sync();
        }
        save = SettingsUi.Button(Loc.Get("Admin_Save"), () => _ = Submit(), id: "admin-hub-name-save");
        box.TextChanged += (_, _) => Sync();
        SettingsUi.OnEnter(box, () => _ = Submit());
        Sync();
        _hubCards.Children.Add(SettingsUi.Card(Loc.Get("Admin_Name"), Loc.Get("Admin_HubNameDescription"), SettingsUi.HStack(8, box, save), Glyphs.Edit, "admin-hub-name-card"));

        var reg = SettingsUi.Choice([("invite", Loc.Get("Admin_RegByInvite")), ("closed", Loc.Get("Admin_RegClosed"))], _registration, v => _ = SaveHubAsync(new JsonObject { ["registration"] = v }), Loc.Get("Admin_NewAccounts"), "admin-registration", 160);
        _hubCards.Children.Add(SettingsUi.Card(Loc.Get("Admin_NewAccounts"), Loc.Get("Admin_NewAccountsDescription"), reg, Glyphs.People, "admin-registration-card"));
    }

    private async Task SaveHubAsync(JsonObject patch)
    {
        try
        {
            var h = await Ctx.Api.SendJsonAsync(HttpMethod.Patch, "/api/v1/admin/settings", patch);
            if (RuleModel.Str(h, "name") is { Length: > 0 } n) _hubName = n;
            else if (patch["hubName"] is JsonValue hn) _hubName = hn.GetValue<string>();
            if (patch.ContainsKey("hubName")) Ctx.Session.UpdateHubName(_hubName);
            if (RuleModel.Str(h?["auth"], "registration") is { Length: > 0 } r) _registration = r;
            else if (patch["registration"] is JsonValue rv) _registration = rv.GetValue<string>();
            Ctx.Saved();
        }
        catch (Exception e)
        {
            Ctx.Toast(Loc.Format("Admin_NotSaved", SettingsText.ErrorText(e)), error: true);
        }
        // Shows what the Hub has now (a refused choice goes back).
        RenderHub();
    }
}
