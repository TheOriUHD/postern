using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Postern.Core.Settings;

namespace Postern.App.Views.Settings;

/// <summary>
/// Settings → Devices (web: DeviceSettings): everywhere you're signed in, this device first; rename,
/// sign out other devices, and "Connect a device" (a code and QR code for a phone or computer).
/// <c>--open settings:devices/pair</c> opens the pairing dialog.
/// </summary>
public sealed class DevicesPage : SettingsPage, ISettingsTarget
{
    private const string OfflineWhat = "The list of your devices is kept on your Hub";

    private readonly Loader<JsonArray> _devices;
    private readonly ContentControl _body = new() { HorizontalContentAlignment = HorizontalAlignment.Stretch, IsTabStop = false };
    private readonly Button _pair;
    private bool _wasOffline;

    public DevicesPage(SettingsContext ctx) : base(ctx)
    {
        var p = NewPage("Devices", "Everywhere you're signed in. Signing a device out ends its session and removes the mail saved on it the next time it connects.");
        _pair = SettingsUi.Button("Connect a device", () => _ = PairDeviceDialog.ShowAsync(Ctx), ButtonKind.Accent, Glyphs.Add, "devices-pair");
        p.Actions.Children.Add(_pair);

        _devices = new Loader<JsonArray>(Ctx, "your devices",
            async () => (await Ctx.Api.GetJsonAsync("/api/v1/devices"))?["devices"] as JsonArray ?? [],
            Render, hubOfflineWhat: OfflineWhat);
        var section = SettingsUi.Section(p.Body, null, id: "devices-list");
        section.Children.Add(_body);
        ShowOffline();
        _devices.Reload();
        Hook(() => Ctx.Session.ConnectionChanged += OnConnection, () => Ctx.Session.ConnectionChanged -= OnConnection);
    }

    public void OpenTarget(string target)
    {
        if (target == "pair") _ = PairDeviceDialog.ShowAsync(Ctx);
    }

    public override void OnShown()
    {
        ShowOffline();
        if (_devices.Data is not null && !_wasOffline) _devices.Reload();
    }

    private bool HubAway => Ctx.IsEngine && !Ctx.Session.HubOnline;

    private void OnConnection()
    {
        var away = HubAway;
        if (away == _wasOffline) return;
        ShowOffline();
        if (!away) _devices.Reload();
    }

    private void ShowOffline()
    {
        _wasOffline = HubAway;
        _body.Content = _wasOffline ? SettingsUi.HubOffline(Ctx, OfflineWhat, _devices.Reload) : _devices.View;
        _pair.IsEnabled = !_wasOffline;
        ToolTipService.SetToolTip(_pair, _wasOffline ? "Connecting a device needs your Hub, which can't be reached right now" : null);
    }

    private sealed record Row(JsonNode Node, string Id, string Name, string Client, bool Current, DateTimeOffset LastSeen);

    private UIElement Render(JsonArray list)
    {
        if (list.Count == 0) return SettingsUi.Empty("No devices are signed in.", Glyphs.Computer);
        var me = Ctx.State.DeviceId;
        var rows = list.Where(n => n is not null).Select(n =>
        {
            var id = AccountKit.Str(n, "id") ?? "";
            return new Row(n!, id, AccountKit.Str(n, "name") ?? "", AccountKit.Str(n, "client") ?? "",
                me is not null ? id == me : AccountKit.Bool(n, "current"),
                SettingsText.Date(n!["lastSeenAt"]) ?? DateTimeOffset.MinValue);
        })
        .OrderByDescending(r => r.Current)
        .ThenByDescending(r => r.LastSeen);
        var sp = new StackPanel { Spacing = 4 };
        foreach (var r in rows) sp.Children.Add(DeviceCard(r));
        return sp;
    }

    private static string GlyphFor(string client) => client switch
    {
        "ios" or "android" => Glyphs.Phone,
        "desktop" => Glyphs.Laptop,
        _ => Glyphs.Of(0xE7F4),
    };

    private string Details(Row r)
    {
        var platform = AccountKit.Str(r.Node, "platform");
        var ip = AccountKit.Str(r.Node, "lastIp");
        var parts = new List<string>();
        // Sessions created without an app report no platform.
        if (!string.IsNullOrEmpty(platform) && !platform.Equals("unknown", StringComparison.OrdinalIgnoreCase)) parts.Add(platform);
        parts.Add(r.Current ? "active now" : $"last seen {SettingsText.InSentence(SettingsText.ListDate(r.LastSeen))}");
        if (!string.IsNullOrEmpty(ip)) parts.Add(ip);
        if (AccountKit.Bool(r.Node, "pushEnabled")) parts.Add("notifications on");
        return string.Join(" · ", parts);
    }

    private Border DeviceCard(Row r)
    {
        var name = SettingsUi.Text(r.Name);
        var header = SettingsUi.HStack(8, name, r.Current ? SettingsUi.Badge("This device", Tone.Accent) : null);
        var rename = SettingsUi.Button("Rename", () => _ = RenameAsync(r), ButtonKind.Subtle, id: $"devices-rename-{r.Id}");
        Button? signOut = r.Current ? null : SettingsUi.Button("Sign out…", () => _ = RevokeAsync(r), id: $"devices-signout-{r.Id}");
        var card = SettingsUi.Card(header, Details(r), SettingsUi.HStack(8, rename, signOut), GlyphFor(r.Client), $"devices-row-{r.Id}");
        Microsoft.UI.Xaml.Automation.AutomationProperties.SetName(card, r.Current ? $"{r.Name}, This device" : r.Name);
        return card;
    }

    private async Task RenameAsync(Row r)
    {
        var box = new TextBox { Text = r.Name, MaxLength = 80 };
        SettingsUi.WithId(box, "devices-rename-name", "Name");
        var err = SettingsUi.FieldError(null, "devices-rename-error");
        var d = SettingsUi.Dialog("Rename device", SettingsUi.VStack(8, AccountKit.Field("Name", box), err), "Save");
        SettingsUi.WithId(d, "devices-rename-dialog");
        var busy = false;
        box.TextChanged += (s, e) =>
        {
            if (!busy) d.IsPrimaryButtonEnabled = box.Text.Trim().Length > 0;
        };
        d.Closing += (s, e) =>
        {
            if (busy) e.Cancel = true;
        };
        d.Opened += (s, e) =>
        {
            box.Focus(FocusState.Programmatic);
            box.SelectAll();
        };
        string? renamed = null;
        SettingsUi.OnPrimary(d, async () =>
        {
            var name = box.Text.Trim();
            if (name.Length == 0) return false;
            if (name == r.Name) return true;
            busy = true;
            SettingsUi.SetError(err, null);
            try
            {
                var nd = await Ctx.Api.SendJsonAsync(HttpMethod.Patch, $"/api/v1/devices/{Uri.EscapeDataString(r.Id)}", new JsonObject { ["name"] = name });
                var newName = AccountKit.Str(nd, "name") ?? name;
                _devices.Update(list => [.. list.Select(x =>
                {
                    var c = x?.DeepClone();
                    if (c is JsonObject o && AccountKit.Str(o, "id") == r.Id)
                    {
                        if (nd is JsonObject no)
                            foreach (var (k, v) in no)
                                if (k != "current") o[k] = v?.DeepClone();
                        o["name"] = newName;
                    }
                    return c;
                })]);
                renamed = name;
                return true;
            }
            catch (Exception e)
            {
                SettingsUi.SetError(err, $"The name wasn't changed. {SettingsText.ErrorText(e)}");
                return false;
            }
            finally
            {
                busy = false;
            }
        });
        await Ctx.ShowDialogAsync(d);
        if (renamed is not null) Ctx.Toast($"Renamed to {renamed}");
    }

    private async Task RevokeAsync(Row r)
    {
        await AccountKit.ConfirmRunAsync(Ctx,
            $"Sign out {r.Name}?",
            "Its session ends now, and the mail saved on it is removed the next time it connects.",
            "Sign out device", $"{r.Name} was signed out",
            async () =>
            {
                await Ctx.Api.SendJsonAsync(HttpMethod.Delete, $"/api/v1/devices/{Uri.EscapeDataString(r.Id)}");
                _devices.Update(list => [.. list.Where(x => AccountKit.Str(x, "id") != r.Id).Select(x => x?.DeepClone())]);
            },
            "devices-signout-dialog");
    }
}
