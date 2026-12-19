using System.Text.Json;
using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Postern.Core.Json;
using Postern.Core.Localization;
using Postern.Core.Models;
using Postern.Core.Settings;

namespace Postern.App.Views.Settings;

/// <summary>
/// Settings → Spaces (web: Mail.tsx SpaceSettings): groups of mailboxes, each with a name, colour
/// and its mailboxes; new / edit in a dialog, delete with a confirmation, move up and down.
/// </summary>
public sealed class SpacesPage : SettingsPage
{
    private readonly ContentControl _body = new() { HorizontalContentAlignment = HorizontalAlignment.Stretch, IsTabStop = false };
    private readonly StackPanel _list = new() { Spacing = 4 };
    private readonly KeyedRows _rows;
    private readonly Optimistic<Space> _ov = new(s => s.Id);
    private List<Space> _current = [];
    private bool _moving;

    public SpacesPage(SettingsContext ctx) : base(ctx)
    {
        var p = NewPage(Loc.Get("Spaces_Title"), Loc.Get("Spaces_Description"));
        p.Actions.Children.Add(SettingsUi.Button(Loc.Get("Spaces_New"), () => _ = EditAsync(null), ButtonKind.Accent, Glyphs.Add, "spaces-new"));
        AutomationProperties.SetAutomationId(_list, "spaces-list");
        _rows = new KeyedRows(_list);
        p.Body.Children.Add(_body);
        Hook(() => Ctx.Session.NavigationChanged += Refresh, () => Ctx.Session.NavigationChanged -= Refresh);
        Refresh();
    }

    public override void OnShown() => Refresh();

    private static IEnumerable<Space> Order(IEnumerable<Space> s) => s.OrderBy(x => x.SortOrder).ThenBy(x => x.Name, StringComparer.CurrentCultureIgnoreCase);

    private Space? Cur(string id) => _current.FirstOrDefault(s => s.Id == id);

    private void Refresh()
    {
        if (Ctx.State.User is null)
        {
            _body.Content = SettingsUi.Spinner();
            return;
        }
        _current = _ov.Merge(Ctx.State.Spaces, Order);
        if (_current.Count == 0)
        {
            _body.Content = SettingsUi.Empty(Loc.Get("Spaces_Empty"), Glyphs.Folder);
            return;
        }
        if (!ReferenceEquals(_body.Content, _list)) _body.Content = _list;
        var mailboxes = Ctx.State.Mailboxes;
        var n = _current.Count;
        _rows.Sync(_current.Select((s, i) =>
        {
            var emails = string.Join(", ", s.MailboxIds.Select(id => mailboxes.FirstOrDefault(m => m.Id == id)?.Email).OfType<string>());
            return (s.Id, $"{s.Name}|{s.Color}|{emails}|{i}|{n}", (Func<FrameworkElement>)(() => Row(s, emails, i, n)));
        }));
    }

    private FrameworkElement Row(Space s, string emails, int index, int count)
    {
        var id = s.Id;
        var header = SettingsUi.HStack(10, SettingsUi.Dot(s.Color, 12), SettingsUi.Text(s.Name, "BodyTextBlockStyle"));
        var up = SettingsUi.IconButton(Glyphs.ChevronUp, Loc.Format("Spaces_MoveUpName", s.Name), () => _ = MoveAsync(id, -1), "spaces-move-up-" + id);
        up.IsEnabled = index > 0;
        ToolTipService.SetToolTip(up, Loc.Get("Spaces_MoveUp"));
        var down = SettingsUi.IconButton(Glyphs.ChevronDown, Loc.Format("Spaces_MoveDownName", s.Name), () => _ = MoveAsync(id, 1), "spaces-move-down-" + id);
        down.IsEnabled = index < count - 1;
        ToolTipService.SetToolTip(down, Loc.Get("Spaces_MoveDown"));
        var edit = SettingsUi.Button(Loc.Get("Spaces_Edit"), () => _ = EditAsync(Cur(id)), ButtonKind.Subtle, id: "spaces-edit-" + id);
        var del = SettingsUi.IconButton(Glyphs.Delete, Loc.Format("Spaces_DeleteName", s.Name), () => _ = DeleteAsync(id), "spaces-delete-" + id);
        ToolTipService.SetToolTip(del, Loc.Get("Spaces_DeleteTip"));
        var controls = SettingsUi.HStack(2, count > 1 ? up : null, count > 1 ? down : null, edit, del);
        var card = SettingsUi.Card(header, emails.Length > 0 ? emails : Loc.Get("Spaces_NoMailboxes"), controls, id: "spaces-row-" + id);
        AutomationProperties.SetName(card, s.Name);
        return card;
    }

    private async Task DeleteAsync(string id)
    {
        if (Cur(id) is not { } s) return;
        await SettingsKit.ConfirmRunAsync(Ctx,
            Loc.Format("Spaces_DeleteTitle", s.Name),
            Loc.Get("Spaces_DeleteBody"),
            Loc.Get("Spaces_DeleteTip"), danger: true,
            Loc.Format("Spaces_Deleted", s.Name),
            async () =>
            {
                await Ctx.Api.SendJsonAsync(HttpMethod.Delete, $"/api/v1/spaces/{Uri.EscapeDataString(id)}");
                _ov.Settled(_ov.Add(id, _ => null, x => x is null));
                Refresh();
            });
    }

    /// <summary>The new-space / edit-space dialog.</summary>
    private async Task EditAsync(Space? space)
    {
        var editing = space is not null;
        var color = space?.Color ?? SettingsUi.ColorSwatches[3];
        var picked = new List<string>(space?.MailboxIds ?? []);

        var err = SettingsUi.Info(null, "", InfoBarSeverity.Error, id: "spaces-dialog-error");
        err.IsOpen = false;
        var name = new TextBox { Text = space?.Name ?? "", MaxLength = 60 };
        AutomationProperties.SetName(name, Loc.Get("Spaces_Name"));
        AutomationProperties.SetAutomationId(name, "spaces-dialog-name");
        var picker = SettingsUi.ColorPicker(color, c => color = c, Loc.Get("Spaces_Color"), "spaces-dialog-color");
        var boxes = new StackPanel { Spacing = 0 };
        var mailboxes = Ctx.State.Mailboxes;
        if (mailboxes.Count == 0) boxes.Children.Add(SettingsUi.Hint(Loc.Get("Spaces_AddMailboxFirst")));
        foreach (var m in mailboxes)
        {
            var mid = m.Id;
            var cb = new CheckBox
            {
                IsChecked = picked.Contains(mid),
                Content = SettingsUi.HStack(8, SettingsUi.Dot(m.Color, 10), new TextBlock { Text = m.Email }),
            };
            AutomationProperties.SetName(cb, m.Email);
            AutomationProperties.SetAutomationId(cb, "spaces-dialog-mailbox-" + mid);
            cb.Checked += (_, _) =>
            {
                if (!picked.Contains(mid)) picked.Add(mid);
            };
            cb.Unchecked += (_, _) => picked.Remove(mid);
            boxes.Children.Add(cb);
        }
        var content = SettingsUi.VStack(16,
            err,
            SettingsKit.Field(Loc.Get("Spaces_Name"), name),
            SettingsKit.Field(Loc.Get("Spaces_Color"), picker),
            SettingsKit.Field(Loc.Get("Spaces_Mailboxes"), boxes));
        var d = SettingsUi.Dialog(Loc.Get(editing ? "Spaces_EditTitle" : "Spaces_New"), content, Loc.Get("Spaces_Save"), width: 460);
        AutomationProperties.SetAutomationId(d, "spaces-dialog");
        d.IsPrimaryButtonEnabled = name.Text.Trim().Length > 0;
        name.TextChanged += (_, _) => d.IsPrimaryButtonEnabled = name.Text.Trim().Length > 0;
        name.Loaded += (_, _) => name.Focus(FocusState.Programmatic);
        SettingsUi.OnPrimary(d, async () =>
        {
            var n = name.Text.Trim();
            if (n.Length == 0) return false;
            err.IsOpen = false;
            var input = new JsonObject
            {
                ["name"] = n,
                ["color"] = color,
                ["mailboxIds"] = new JsonArray(picked.Select(x => (JsonNode)JsonValue.Create(x)).ToArray()),
            };
            try
            {
                JsonNode? r;
                if (editing) r = await Ctx.Api.SendJsonAsync(HttpMethod.Patch, $"/api/v1/spaces/{Uri.EscapeDataString(space!.Id)}", input);
                else
                {
                    input["id"] = ClientIds.New("space");
                    r = await Ctx.Api.SendJsonAsync(HttpMethod.Post, "/api/v1/spaces", input);
                }
                if (r is JsonObject o && o.Deserialize(PosternJsonContext.Default.Space) is { } saved)
                    _ov.Settled(_ov.Add(saved.Id, _ => saved, x => x is not null && x.Name == saved.Name && x.Color == saved.Color && x.MailboxIds.SequenceEqual(saved.MailboxIds)));
                Refresh();
                Ctx.Saved(Loc.Get(editing ? "Spaces_SavedMsg" : "Spaces_AddedMsg"));
                return true;
            }
            catch (Exception e)
            {
                err.Message = Loc.Format("Spaces_SaveFailed", SettingsText.ErrorText(e));
                err.IsOpen = true;
                return false;
            }
        });
        await Ctx.ShowDialogAsync(d);
    }

    /// <summary>Moves a space one place up or down (its order in the sidebar).</summary>
    private async Task MoveAsync(string id, int by)
    {
        if (_moving) return;
        var index = _current.FindIndex(s => s.Id == id);
        var changes = SettingsKit.Reorder(_current, index, by, s => s.SortOrder);
        if (changes.Count == 0) return;
        _moving = true;
        var entries = changes.Select(c => _ov.Add(c.Item.Id, s => s is null ? null : s with { SortOrder = c.Order }, s => s is null || s.SortOrder == c.Order)).ToList();
        Refresh();
        try
        {
            await Task.WhenAll(changes.Select(c => Ctx.Api.SendJsonAsync(HttpMethod.Patch, $"/api/v1/spaces/{Uri.EscapeDataString(c.Item.Id)}", new JsonObject { ["sortOrder"] = c.Order })));
            foreach (var e in entries) _ov.Settled(e);
        }
        catch (Exception ex)
        {
            foreach (var e in entries) _ov.Drop(e);
            Ctx.Toast(Loc.Format("Spaces_OrderFailed", SettingsText.ErrorText(ex)), error: true);
        }
        finally
        {
            _moving = false;
            Refresh();
        }
    }
}
