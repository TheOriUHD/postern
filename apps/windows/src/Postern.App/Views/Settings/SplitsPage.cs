using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media;
using Postern.Core.Settings;

namespace Postern.App.Views.Settings;

/// <summary>
/// Settings → Split inbox (web: Mail.tsx SplitSettings): the switch (account setting splitInbox),
/// the tabs (built-in ones can only be shown or hidden; your own ones are renamed, re-queried and
/// deleted in place) and a row to add a tab.
/// </summary>
public sealed class SplitsPage : SettingsPage
{
    private readonly ToggleSwitch _master;
    private readonly Border _masterCard;
    private readonly Loader<List<JsonObject>> _loader;
    private readonly TextBox _newName;
    private readonly TextBox _newQuery;
    private readonly Button _add;
    private bool _busy;

    public SplitsPage(SettingsContext ctx) : base(ctx)
    {
        var p = NewPage("Split inbox", "Shows your Inbox as tabs, so people don't drown in newsletters and notifications.");

        var top = SettingsUi.Section(p.Body, null);
        _master = SettingsUi.Toggle(Ctx.ABool("splitInbox"), on => _ = Ctx.SetAccountAsync("splitInbox", on), "Split inbox", "splits-enabled");
        _masterCard = SettingsUi.Card("Split inbox", MasterDescription(), _master, Glyphs.Of(0xE8A9), "splits-enabled-card");
        top.Children.Add(_masterCard);
        Hook(() => Ctx.SettingsChanged += SyncMaster, () => Ctx.SettingsChanged -= SyncMaster);

        var tabs = SettingsUi.Section(p.Body, "Tabs", id: "splits-list");
        _loader = new Loader<List<JsonObject>>(Ctx, "your tabs", FetchAsync, RenderTabs, notAvailable: "the split inbox");
        tabs.Children.Add(_loader.View);

        _newName = new TextBox { PlaceholderText = "Tab name", MaxLength = 40, Width = 180 };
        SettingsUi.WithId(_newName, "splits-new-name", "Tab name");
        _newQuery = new TextBox { PlaceholderText = "from:@client.com", FontFamily = new FontFamily("Cascadia Mono, Consolas"), IsSpellCheckEnabled = false, MinWidth = 240 };
        SettingsUi.WithId(_newQuery, "splits-new-query", "What goes into the tab, written like a search");
        _add = SettingsUi.Button("Add tab", () => _ = AddAsync(), glyph: Glyphs.Add, id: "splits-add");
        _newName.TextChanged += (_, _) => SyncAdd();
        _newQuery.TextChanged += (_, _) => SyncAdd();
        SettingsUi.OnEnter(_newName, () => _ = AddAsync());
        SettingsUi.OnEnter(_newQuery, () => _ = AddAsync());
        SyncAdd();
        var form = new Grid { ColumnSpacing = 8 };
        form.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        form.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        form.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        form.Children.Add(_newName);
        Grid.SetColumn(_newQuery, 1);
        form.Children.Add(_newQuery);
        Grid.SetColumn(_add, 2);
        form.Children.Add(_add);
        tabs.Children.Add(SettingsUi.CardBorder(form));

        _loader.Reload();
    }

    private string MasterDescription() => Ctx.ABool("splitInbox") ? "On. Your Inbox shows the tabs below." : "Off. Your Inbox is one list.";

    private void SyncMaster()
    {
        SettingsUi.SetQuietly(_master, Ctx.ABool("splitInbox"));
        if (_masterCard.Child is Grid g && g.Children.OfType<StackPanel>().FirstOrDefault() is { } texts && texts.Children.Count > 1 && texts.Children[1] is TextBlock d)
            d.Text = MasterDescription();
    }

    private void SyncAdd() => _add.IsEnabled = !_busy && _newName.Text.Trim().Length > 0 && _newQuery.Text.Trim().Length > 0;

    private async Task<List<JsonObject>> FetchAsync()
    {
        var res = await Ctx.Api.GetJsonAsync("/api/v1/splits");
        return Sorted(RuleModel.ObjList(res?["splits"]));
    }

    private static List<JsonObject> Sorted(IEnumerable<JsonObject> list) => [.. list.OrderBy(s => RuleModel.Num(s["sortOrder"]) ?? 0)];

    private UIElement RenderTabs(List<JsonObject> splits)
    {
        var sp = new StackPanel { Spacing = 4 };
        foreach (var s in splits) sp.Children.Add(Row(s));
        return sp;
    }

    private async Task<JsonObject> PatchAsync(JsonObject s, JsonObject change)
    {
        var id = RuleModel.Str(s, "id");
        var next = await Ctx.Api.SendJsonAsync(HttpMethod.Patch, $"/api/v1/splits/{Uri.EscapeDataString(id)}", change) as JsonObject;
        // Changed in place: the row shows it already, and a field being typed in keeps its focus.
        if (next is not null) foreach (var (k, v) in next) s[k] = v?.DeepClone();
        return s;
    }

    private UIElement Row(JsonObject s)
    {
        var id = RuleModel.Str(s, "id");
        var name = RuleModel.Str(s, "name");
        var builtin = RuleModel.Bool(s, "builtin", false);
        var enabled = RuleModel.Bool(s, "enabled", false);

        object header;
        object description;
        if (builtin)
        {
            header = name;
            description = "Sorted automatically";
        }
        else
        {
            var nameBox = SettingsUi.SavedTextBox(Ctx, name, async v => await PatchAsync(s, new JsonObject { ["name"] = v }), "Tab name", required: true, id: $"splits-name-{id}", width: 220);
            nameBox.MaxLength = 40;
            nameBox.HorizontalAlignment = HorizontalAlignment.Left;
            header = nameBox;
            var queryBox = SettingsUi.SavedTextBox(Ctx, RuleModel.Str(s, "query"), async v => await PatchAsync(s, new JsonObject { ["query"] = v }), $"What goes into {name}", required: true, id: $"splits-query-{id}", width: 360);
            queryBox.FontFamily = new FontFamily("Cascadia Mono, Consolas");
            queryBox.IsSpellCheckEnabled = false;
            queryBox.HorizontalAlignment = HorizontalAlignment.Left;
            queryBox.Margin = new Thickness(0, 4, 0, 0);
            description = queryBox;
        }

        ToggleSwitch? toggle = null;
        toggle = SettingsUi.Toggle(enabled, async on =>
        {
            var before = RuleModel.Bool(s, "enabled", false);
            s["enabled"] = on;
            try
            {
                await PatchAsync(s, new JsonObject { ["enabled"] = on });
            }
            catch (Exception e)
            {
                s["enabled"] = before;
                SettingsUi.SetQuietly(toggle!, before);
                Ctx.Toast($"That wasn't saved. {SettingsText.ErrorText(e)}", error: true);
            }
        }, $"Show the tab {RuleModel.Str(s, "name")}", $"splits-show-{id}");

        var controls = SettingsUi.HStack(4, toggle);
        if (!builtin)
            controls.Children.Add(SettingsUi.IconButton(Glyphs.Delete, $"Delete the tab {name}", () => _ = DeleteAsync(s), $"splits-delete-{id}"));
        return SettingsUi.Card(header, description, controls, id: $"splits-row-{id}");
    }

    private async Task DeleteAsync(JsonObject s)
    {
        var id = RuleModel.Str(s, "id");
        var name = RuleModel.Str(s, "name");
        await ConfirmRunAsync($"Delete the tab “{name}”?", "Only the tab is deleted. Its mail stays in your Inbox.", "Delete tab", $"The tab “{name}” was deleted.", async () =>
        {
            await Ctx.Api.SendJsonAsync(HttpMethod.Delete, $"/api/v1/splits/{Uri.EscapeDataString(id)}");
            _loader.Update(list => [.. list.Where(x => RuleModel.Str(x, "id") != id)]);
        });
    }

    private async Task AddAsync()
    {
        var name = _newName.Text.Trim();
        var query = _newQuery.Text.Trim();
        if (name.Length == 0 || query.Length == 0 || _busy) return;
        _busy = true;
        SyncAdd();
        try
        {
            var body = new JsonObject { ["id"] = ClientIds.New("split"), ["name"] = name, ["query"] = query, ["enabled"] = true };
            if (await Ctx.Api.SendJsonAsync(HttpMethod.Post, "/api/v1/splits", body) is JsonObject created)
            {
                var cid = RuleModel.Str(created, "id");
                _loader.Update(list => Sorted(list.Where(x => RuleModel.Str(x, "id") != cid).Append(created)));
            }
            _newName.Text = "";
            _newQuery.Text = "";
        }
        catch (Exception e)
        {
            Ctx.Toast($"The tab wasn't added. {SettingsText.ErrorText(e)}", error: true);
        }
        finally
        {
            _busy = false;
            SyncAdd();
        }
    }

    /// <summary>A confirmation that runs the action while it stays open (web: useConfirm): "done" in the snackbar, a failure shown in the dialog.</summary>
    private async Task<bool> ConfirmRunAsync(string title, string body, string confirm, string? done, Func<Task> run, bool danger = true)
    {
        var error = SettingsUi.Info(null, "", InfoBarSeverity.Error, id: "splits-confirm-error");
        error.IsOpen = false;
        var d = SettingsUi.Dialog(title, SettingsUi.VStack(12, SettingsUi.Text(body), error), confirm, danger: danger, width: 400);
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
