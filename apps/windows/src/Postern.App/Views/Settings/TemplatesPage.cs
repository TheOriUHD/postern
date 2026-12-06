using System.Net;
using System.Text.Json.Nodes;
using System.Text.RegularExpressions;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Postern.Core.Settings;

namespace Postern.App.Views.Settings;

/// <summary>
/// Settings → Templates (web: Mail.tsx TemplateSettings): text you send often, with its shortcut
/// and a short preview; New template / Edit open <see cref="TemplateEditorDialog"/>, Delete asks first.
/// `--open settings:templates/new` opens the editor for a new template.
/// </summary>
public sealed partial class TemplatesPage : SettingsPage, ISettingsTarget
{
    private readonly Loader<List<JsonObject>> _loader;

    public TemplatesPage(SettingsContext ctx) : base(ctx)
    {
        var p = NewPage("Templates", "Text you send often. Type ; and the template's shortcut while writing to insert it.");
        p.Actions.Children.Add(SettingsUi.Button("New template", () => _ = EditAsync(null), ButtonKind.Accent, Glyphs.Add, "templates-new"));
        var section = SettingsUi.Section(p.Body, null, id: "templates-list");
        _loader = new Loader<List<JsonObject>>(Ctx, "your templates", FetchAsync, Render, notAvailable: "templates");
        section.Children.Add(_loader.View);
        _loader.Reload();
    }

    public void OpenTarget(string target)
    {
        if (target == "new") _ = EditAsync(null);
        else if (_loader.Data?.FirstOrDefault(t => RuleModel.Str(t, "id") == target) is { } tpl) _ = EditAsync(tpl);
    }

    private async Task<List<JsonObject>> FetchAsync()
    {
        var res = await Ctx.Api.GetJsonAsync("/api/v1/templates");
        return Sorted(RuleModel.ObjList(res?["templates"]));
    }

    private static List<JsonObject> Sorted(IEnumerable<JsonObject> list) => [.. list.OrderBy(t => RuleModel.Num(t["sortOrder"]) ?? 0)];

    [GeneratedRegex("<(script|style)[^>]*>.*?</\\1>", RegexOptions.IgnoreCase | RegexOptions.Singleline)]
    private static partial Regex Hidden();
    [GeneratedRegex("<[^>]+>")]
    private static partial Regex Markup();
    [GeneratedRegex("\\s+")]
    private static partial Regex Space();

    /// <summary>The first 120 characters of the text, without markup.</summary>
    private static string Preview(string html)
    {
        var text = Markup().Replace(Hidden().Replace(html, " "), " ");
        text = Space().Replace(WebUtility.HtmlDecode(text), " ").Trim();
        return text.Length > 120 ? text[..120] : text;
    }

    private UIElement Render(List<JsonObject> templates)
    {
        var sp = new StackPanel { Spacing = 4 };
        if (templates.Count == 0)
        {
            sp.Children.Add(SettingsUi.Empty("No templates yet.", Glyphs.Of(0xE8A5)));
            return sp;
        }
        foreach (var tp in templates) sp.Children.Add(Row(tp));
        return sp;
    }

    private UIElement Row(JsonObject tp)
    {
        var id = RuleModel.Str(tp, "id");
        var name = RuleModel.Str(tp, "name");
        var shortcut = RuleModel.Str(tp, "shortcut");
        var title = SettingsUi.Text(name);
        UIElement header = title;
        if (shortcut.Length > 0)
        {
            var chip = new Border
            {
                Background = SettingsUi.Res("ControlFillColorSecondaryBrush"),
                BorderBrush = SettingsUi.Res("CardStrokeColorDefaultBrush"),
                BorderThickness = new Thickness(1),
                CornerRadius = new CornerRadius(4),
                Padding = new Thickness(6, 0, 6, 1),
                VerticalAlignment = VerticalAlignment.Center,
                Child = SettingsUi.Mono(";" + shortcut, 12),
            };
            header = SettingsUi.HStack(8, title, chip);
        }
        var controls = SettingsUi.HStack(4,
            SettingsUi.Button("Edit", () => _ = EditAsync(tp), ButtonKind.Subtle, id: $"templates-edit-{id}"),
            SettingsUi.IconButton(Glyphs.Delete, $"Delete the template {name}", () => _ = DeleteAsync(tp), $"templates-delete-{id}"));
        var card = SettingsUi.Card(header, Preview(RuleModel.Str(tp, "html")), controls, Glyphs.Of(0xE8A5), $"templates-row-{id}");
        Microsoft.UI.Xaml.Automation.AutomationProperties.SetName(card, name);
        return card;
    }

    private async Task EditAsync(JsonObject? tpl)
    {
        var saved = await TemplateEditorDialog.ShowAsync(Ctx, tpl);
        if (saved is null) return;
        var sid = RuleModel.Str(saved, "id");
        if (_loader.Data is null) _loader.Reload();
        else _loader.Update(list => Sorted(list.Where(x => RuleModel.Str(x, "id") != sid).Append(saved)));
    }

    private async Task DeleteAsync(JsonObject tp)
    {
        var id = RuleModel.Str(tp, "id");
        var name = RuleModel.Str(tp, "name");
        await ConfirmRunAsync($"Delete the template “{name}”?", "Its text is gone for good. Messages you already wrote with it stay as they are.", "Delete template", $"The template “{name}” was deleted.", async () =>
        {
            await Ctx.Api.SendJsonAsync(HttpMethod.Delete, $"/api/v1/templates/{Uri.EscapeDataString(id)}");
            _loader.Update(list => [.. list.Where(x => RuleModel.Str(x, "id") != id)]);
        });
    }

    /// <summary>A confirmation that runs the action while it stays open (web: useConfirm): "done" in the snackbar, a failure shown in the dialog.</summary>
    private async Task<bool> ConfirmRunAsync(string title, string body, string confirm, string? done, Func<Task> run, bool danger = true)
    {
        var error = SettingsUi.Info(null, "", InfoBarSeverity.Error, id: "templates-confirm-error");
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
