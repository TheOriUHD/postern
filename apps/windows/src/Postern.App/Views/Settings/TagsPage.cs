using System.Text.Json;
using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Postern.Core.Json;
using Postern.Core.Models;
using Postern.Core.Settings;
using Postern.Core.State;

namespace Postern.App.Views.Settings;

/// <summary>
/// Settings → Tags (web: Mail.tsx TagSettings): one set of tags for all mailboxes; rename in
/// place, pick a colour, delete with a confirmation that says how many conversations lose the tag;
/// add a new one at the bottom.
/// </summary>
public sealed class TagsPage : SettingsPage
{
    private readonly ContentControl _body = new() { HorizontalContentAlignment = HorizontalAlignment.Stretch, IsTabStop = false };
    private readonly StackPanel _section = new() { Spacing = 4 };
    private readonly StackPanel _list = new() { Spacing = 4 };
    private readonly KeyedRows _rows;
    private readonly Optimistic<Tag> _ov = new(t => t.Id);
    private readonly Border _empty = SettingsUi.Empty("No tags yet. Add one below, or tag a conversation with L.", Glyphs.Tag);
    private readonly TextBox _newName;
    private readonly Button _add;
    private Dictionary<string, int> _counts = [];
    private List<Tag> _current = [];
    private bool _busy;
    private int _countsGen;

    public TagsPage(SettingsContext ctx) : base(ctx)
    {
        var p = NewPage("Tags", "One set of tags for all your mailboxes. They are saved as Gmail labels, Outlook categories or keywords at your mail provider.");
        AutomationProperties.SetAutomationId(_list, "tags-list");
        _rows = new KeyedRows(_list);

        _newName = new TextBox { PlaceholderText = "New tag", MaxLength = 60, Width = 280 };
        AutomationProperties.SetName(_newName, "New tag name");
        AutomationProperties.SetAutomationId(_newName, "tags-new-name");
        _add = SettingsUi.Button("Add", () => _ = AddAsync(), ButtonKind.Standard, Glyphs.Add, "tags-add");
        _add.IsEnabled = false;
        _newName.TextChanged += (_, _) => _add.IsEnabled = !_busy && _newName.Text.Trim().Length > 0;
        SettingsUi.OnEnter(_newName, () => _ = AddAsync());
        var addRow = SettingsUi.Card(SettingsUi.HStack(8, _newName, _add), null, null, Glyphs.Add, "tags-add-row");
        AutomationProperties.SetName(addRow, "New tag");

        _section.Children.Add(_list);
        _section.Children.Add(addRow);
        p.Body.Children.Add(_body);
        Hook(() => Ctx.Session.NavigationChanged += Refresh, () => Ctx.Session.NavigationChanged -= Refresh);
        Hook(() => Ctx.Session.MailChanged += OnMail, () => Ctx.Session.MailChanged -= OnMail);
        Refresh();
        _ = LoadCountsAsync();
    }

    public override void OnShown()
    {
        Refresh();
        _ = LoadCountsAsync();
    }

    private void OnMail(ChangeSummary s)
    {
        if (s.Counts) _ = LoadCountsAsync();
    }

    private async Task LoadCountsAsync()
    {
        var mine = ++_countsGen;
        try
        {
            var c = await Ctx.Api.GetCountsAsync();
            if (mine != _countsGen) return;
            _counts = c.Tags.ToDictionary(kv => kv.Key, kv => kv.Value.Total);
            Refresh();
        }
        catch (Exception)
        {
            // Counts are a nicety: the list works without them.
        }
    }

    private static IEnumerable<Tag> Order(IEnumerable<Tag> t) => t.OrderBy(x => x.SortOrder).ThenBy(x => x.Name, StringComparer.CurrentCultureIgnoreCase);

    private Tag? Cur(string id) => _current.FirstOrDefault(t => t.Id == id);

    private int Count(string id) => _counts.GetValueOrDefault(id);

    private void Refresh()
    {
        if (Ctx.State.User is null)
        {
            _body.Content = SettingsUi.Spinner();
            return;
        }
        if (!ReferenceEquals(_body.Content, _section)) _body.Content = _section;
        _current = _ov.Merge(Ctx.State.Tags, Order);
        if (_current.Count == 0)
        {
            _rows.Sync([]);
            if (!_list.Children.Contains(_empty)) _list.Children.Add(_empty);
            return;
        }
        _list.Children.Remove(_empty);
        _rows.Sync(_current.Select(t => (t.Id, Sig(t.Name, t.Color, Count(t.Id)), (Func<FrameworkElement>)(() => Row(t)))));
    }

    private static string Sig(string name, string color, int n) => $"{name}|{color}|{n}";

    private FrameworkElement Row(Tag tg)
    {
        var id = tg.Id;
        var n = Count(id);
        var name = SettingsUi.SavedTextBox(Ctx, tg.Name, async v =>
        {
            var r = await Ctx.Api.SendJsonAsync(HttpMethod.Patch, $"/api/v1/tags/{Uri.EscapeDataString(id)}", new JsonObject { ["name"] = v });
            var saved = (r as JsonObject)?.Deserialize(PosternJsonContext.Default.Tag);
            var shown = saved?.Name ?? v;
            _rows.SetSig(id, Sig(shown, Cur(id)?.Color ?? tg.Color, Count(id)));
            _ov.Settled(_ov.Add(id, t => t is null ? null : t with { Name = shown }, t => t is null || t.Name == shown));
        }, "Tag name", required: true, id: "tags-name-" + id, width: 240);
        var picker = SettingsUi.ColorPicker(tg.Color, c => _ = SetColorAsync(id, c), "Tag color", "tags-color-" + id);
        var del = SettingsUi.IconButton(Glyphs.Delete, $"Delete the tag {tg.Name}", () => _ = DeleteAsync(id), "tags-delete-" + id);
        ToolTipService.SetToolTip(del, "Delete tag");
        var card = SettingsUi.Card(name, SettingsText.Plural(n, "{n} conversation", "{n} conversations"), SettingsUi.HStack(8, picker, del), id: "tags-row-" + id);
        AutomationProperties.SetName(card, tg.Name);
        return card;
    }

    private async Task SetColorAsync(string id, string c)
    {
        if (Cur(id) is not { } tg) return;
        _rows.SetSig(id, Sig(tg.Name, c, Count(id)));
        var e = _ov.Add(id, t => t is null ? null : t with { Color = c }, t => t is null || t.Color.Equals(c, StringComparison.OrdinalIgnoreCase));
        Refresh();
        try
        {
            await Ctx.Api.SendJsonAsync(HttpMethod.Patch, $"/api/v1/tags/{Uri.EscapeDataString(id)}", new JsonObject { ["color"] = c });
            _ov.Settled(e);
        }
        catch (Exception ex)
        {
            _ov.Drop(e);
            Ctx.Toast($"That wasn't saved. {SettingsText.ErrorText(ex)}", error: true);
        }
        Refresh();
    }

    private async Task DeleteAsync(string id)
    {
        if (Cur(id) is not { } tg) return;
        var n = Count(id);
        await SettingsKit.ConfirmRunAsync(Ctx,
            $"Delete the tag “{tg.Name}”?",
            n > 0
                ? SettingsText.Plural(n, "It is taken off {n} conversation. The conversation itself stays.", "It is taken off {n} conversations. The conversations themselves stay.")
                : "No conversation uses it.",
            "Delete tag", danger: true,
            $"The tag “{tg.Name}” was deleted.",
            async () =>
            {
                await Ctx.Api.SendJsonAsync(HttpMethod.Delete, $"/api/v1/tags/{Uri.EscapeDataString(id)}");
                _ov.Settled(_ov.Add(id, _ => null, t => t is null));
                Refresh();
            });
    }

    private async Task AddAsync()
    {
        var n = _newName.Text.Trim();
        if (n.Length == 0 || _busy) return;
        _busy = true;
        _add.IsEnabled = false;
        try
        {
            // Colours come from the same swatches the picker offers.
            var body = new JsonObject
            {
                ["id"] = ClientIds.New("tag"),
                ["name"] = n,
                ["color"] = SettingsUi.ColorSwatches[_current.Count % SettingsUi.ColorSwatches.Length],
            };
            var r = await Ctx.Api.SendJsonAsync(HttpMethod.Post, "/api/v1/tags", body);
            if ((r as JsonObject)?.Deserialize(PosternJsonContext.Default.Tag) is { } created)
                _ov.Settled(_ov.Add(created.Id, t => t ?? created, t => t is not null));
            _newName.Text = "";
            Refresh();
        }
        catch (Exception e)
        {
            Ctx.Toast($"The tag wasn't added. {SettingsText.ErrorText(e)}", error: true);
        }
        finally
        {
            _busy = false;
            _add.IsEnabled = _newName.Text.Trim().Length > 0;
        }
    }
}
