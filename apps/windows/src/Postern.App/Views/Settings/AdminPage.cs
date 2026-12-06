using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Postern.Core.Settings;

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
            var np = NewPage("Admin");
            SettingsUi.Section(np.Body, null).Children.Add(SettingsUi.Empty("Only admins of your Hub can see this page.", Glyphs.Lock));
            return;
        }

        var p = NewPage("Admin", "Settings for everyone on your Hub. Only admins see this.");
        p.Body.Children.Add(_offline);
        p.Body.Children.Add(_normal);

        _status = new Loader<JsonObject>(Ctx, "the status of your Hub", Watch(async () => await Ctx.Api.GetJsonAsync("/api/v1/admin/status") as JsonObject ?? new JsonObject()), RenderStatus);
        _users = new Loader<List<JsonObject>>(Ctx, "the people on your Hub", Watch(async () => RuleModel.ObjList((await Ctx.Api.GetJsonAsync("/api/v1/admin/users"))?["users"])), RenderUsers);
        _invites = new Loader<List<JsonObject>>(Ctx, "the invites", Watch(async () => RuleModel.ObjList((await Ctx.Api.GetJsonAsync("/api/v1/admin/invites"))?["invites"])), RenderInvites);
        _providers = new Loader<JsonObject>(Ctx, "the sign-in setup", Watch(async () => await Ctx.Api.GetJsonAsync("/api/v1/admin/providers") as JsonObject ?? new JsonObject()), RenderProviders);
        _health = new Loader<List<JsonObject>>(Ctx, "the mailboxes", Watch(async () => RuleModel.ObjList((await Ctx.Api.GetJsonAsync("/api/v1/admin/sync-health"))?["mailboxes"])), RenderHealth);
        _providers.Arrived += TakeProviderFields;

        SettingsUi.Section(_normal, "Status", id: "admin-status").Children.Add(_status.View);
        BuildHubSection();
        var people = SettingsUi.Section(_normal, "People", id: "admin-people");
        people.Children.Add(_users.View);
        var invite = SettingsUi.Button("Invite someone", () => _ = InviteAsync(), ButtonKind.Accent, Glyphs.Add, "admin-invite");
        invite.HorizontalAlignment = HorizontalAlignment.Right;
        invite.Margin = new Thickness(0, 4, 0, 0);
        people.Children.Add(invite);
        SettingsUi.Section(_normal, "Open invites", id: "admin-invites").Children.Add(_invites.View);
        SettingsUi.Section(_normal, "Sign-in with Google and Microsoft", "Lets people add Gmail and Outlook mailboxes by signing in. Without this they can still use an app password.", id: "admin-providers").Children.Add(_providers.View);
        SettingsUi.Section(_normal, "Mailboxes on your Hub", id: "admin-health").Children.Add(_health.View);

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
            _offline.Children.Add(SettingsUi.HubOffline(Ctx, "These settings, the people and the invites are managed on your Hub", ReloadAll));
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
        var relayText = RuleModel.Bool(relay, "configured", false) ? (RuleModel.Bool(relay, "ok", false) ? "Working" : "Can't be reached") : "Not set up";
        var backup = SettingsText.Date(st["lastBackupAt"]);
        var publicUrl = RuleModel.Str(st, "publicUrl");
        var items = new (string Label, string Value, bool Mono)[]
        {
            ("Version", RuleModel.Str(st, "version"), true),
            ("Running for", SettingsText.Uptime((long)(RuleModel.Num(st["uptimeSeconds"]) ?? 0)), false),
            ("People", SettingsText.Count((long)(RuleModel.Num(st["users"]) ?? 0)), false),
            ("Database", SettingsText.Bytes((long)(RuleModel.Num(st["dbSizeBytes"]) ?? 0)), false),
            ("Mail storage", SettingsText.Bytes((long)(RuleModel.Num(st["blobSizeBytes"]) ?? 0)), false),
            ("Free disk space", SettingsText.Bytes((long)(RuleModel.Num(st["freeDiskBytes"]) ?? 0)), false),
            ("Web address", publicUrl.Length > 0 ? publicUrl : "Not set", publicUrl.Length > 0),
            ("Secure connection (https)", RuleModel.Bool(st, "tls", false) ? "Yes" : "No", false),
            ("Phone notifications", relayText, false),
            ("Last backup", backup is { } b ? SettingsText.ListDate(b) : "Never", false),
        };

        // Two columns of label / value pairs, like Windows Settings → System → About.
        var grid = new Grid { ColumnSpacing = 24, RowSpacing = 12 };
        grid.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        grid.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        for (var i = 0; i < items.Length; i++)
        {
            if (i % 2 == 0) grid.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
            var (label, value, mono) = items[i];
            var v = mono ? SettingsUi.Mono(value) : SettingsUi.Text(value);
            v.IsTextSelectionEnabled = true;
            var cell = SettingsUi.VStack(2, SettingsUi.Caption(label), v);
            AutomationProperties.SetName(cell, $"{label}: {value}");
            AutomationProperties.SetAutomationId(cell, "admin-status-" + label.Split(' ')[0].ToLowerInvariant());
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
        _hubCards = SettingsUi.Section(_normal, "Your Hub", id: "admin-hub");
        RenderHub();
    }

    private void RenderHub()
    {
        _hubCards.Children.Clear();
        var box = new TextBox { Text = _hubName, Width = 240 };
        SettingsUi.WithId(box, "admin-hub-name", "Name");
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
        save = SettingsUi.Button("Save", () => _ = Submit(), id: "admin-hub-name-save");
        box.TextChanged += (_, _) => Sync();
        SettingsUi.OnEnter(box, () => _ = Submit());
        Sync();
        _hubCards.Children.Add(SettingsUi.Card("Name", "Shown on the sign-in page and in notifications.", SettingsUi.HStack(8, box, save), Glyphs.Edit, "admin-hub-name-card"));

        var reg = SettingsUi.Choice([("invite", "By invite"), ("closed", "Closed")], _registration, v => _ = SaveHubAsync(new JsonObject { ["registration"] = v }), "New accounts", "admin-registration", 160);
        _hubCards.Children.Add(SettingsUi.Card("New accounts", "By invite: admins add people with a link. Closed: nobody can join.", reg, Glyphs.People, "admin-registration-card"));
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
            Ctx.Toast($"That wasn't saved. {SettingsText.ErrorText(e)}", error: true);
        }
        // Shows what the Hub has now (a refused choice goes back).
        RenderHub();
    }
}
