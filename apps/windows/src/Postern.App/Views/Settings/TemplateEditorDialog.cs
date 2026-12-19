using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media;
using Postern.Core.Compose;
using Postern.Core.Localization;
using Postern.Core.Settings;

namespace Postern.App.Views.Settings;

/// <summary>
/// The template editor (web: RichEditors.tsx TemplateEditor, a wide dialog): name, shortcut
/// (";thanks", no spaces), an optional subject and the text in the rich text editor. Save is
/// possible once there is a name; a refusal from the Hub is shown in the dialog, which stays open.
/// </summary>
public static class TemplateEditorDialog
{
    /// <summary>The template's files (capability templateAttachments): uploaded first (POST /uploads), saved as attachmentIds.</summary>
    private sealed class TemplateFiles
    {
        private readonly SettingsContext _ctx;
        private readonly List<(string Id, string Name, long Size)> _files = [];
        private readonly List<string> _uploading = [];
        private readonly StackPanel _list = new() { Spacing = 4 };

        public TemplateFiles(SettingsContext ctx, JsonObject? tpl)
        {
            _ctx = ctx;
            foreach (var a in (tpl?["attachments"] as JsonArray ?? []).OfType<JsonObject>())
                _files.Add((RuleModel.Str(a, "id"), RuleModel.Str(a, "filename"), a["size"] is JsonValue v && v.TryGetValue<long>(out var n) ? n : 0));
            var add = SettingsUi.Button(Loc.Get("Templates_AddFiles"), () => _ = AddAsync(), ButtonKind.Standard, Glyphs.Add, "templates-add-files");
            View = SettingsUi.VStack(6, SettingsUi.Text(Loc.Get("Templates_Files")), _list, add);
            Render();
        }

        public StackPanel View { get; }

        public JsonArray Ids() => new([.. _files.Select(f => (JsonNode)f.Id)]);

        private void Render()
        {
            _list.Children.Clear();
            foreach (var f in _files)
            {
                var row = new Grid { ColumnSpacing = 8 };
                row.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
                row.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
                var label = SettingsUi.Text(f.Size > 0 ? $"{f.Name}  ·  {Ui.Size(f.Size)}" : f.Name);
                label.VerticalAlignment = VerticalAlignment.Center;
                row.Children.Add(label);
                var id = f.Id;
                var remove = SettingsUi.IconButton(Glyphs.Delete, Loc.Format("Templates_RemoveFile", f.Name), () =>
                {
                    _files.RemoveAll(x => x.Id == id);
                    Render();
                }, "templates-remove-file");
                Grid.SetColumn(remove, 1);
                row.Children.Add(remove);
                _list.Children.Add(row);
            }
            foreach (var name in _uploading) _list.Children.Add(SettingsUi.Caption(Loc.Format("Templates_Uploading", name)));
        }

        private async Task AddAsync()
        {
            IReadOnlyList<string> paths;
            try
            {
                paths = await Postern.App.Services.Desktop.Pickers.OpenAsync(WinRT.Interop.WindowNative.GetWindowHandle(_ctx.Window), multiple: true);
            }
            catch (Exception e)
            {
                _ctx.Toast(SettingsText.ErrorText(e), error: true);
                return;
            }
            foreach (var p in paths)
            {
                var name = Path.GetFileName(p);
                _uploading.Add(name);
                Render();
                try
                {
                    await using var s = File.OpenRead(p);
                    var up = await _ctx.Api.UploadAsync(s, name, "application/octet-stream", inline: false) as JsonObject;
                    if (RuleModel.Str(up, "id") is { Length: > 0 } id)
                        _files.Add((id, RuleModel.Str(up, "filename") is { Length: > 0 } fn ? fn : name, up?["size"] is JsonValue v && v.TryGetValue<long>(out var n) ? n : 0));
                }
                catch (Exception e) when (e is Postern.Core.Api.PosternApiException or IOException or UnauthorizedAccessException)
                {
                    _ctx.Toast(Loc.Format("Templates_UploadFailed", name, SettingsText.ErrorText(e)), error: true);
                }
                finally
                {
                    _uploading.Remove(name);
                    Render();
                }
            }
        }
    }

    /// <summary>Opens the editor for a new template (null) or an existing one; returns the saved template, or null when cancelled.</summary>
    public static async Task<JsonObject?> ShowAsync(SettingsContext ctx, JsonObject? tpl)
    {
        var name = new TextBox { Header = Loc.Get("Templates_Name"), Text = RuleModel.Str(tpl, "name") };
        SettingsUi.WithId(name, "templates-editor-name", Loc.Get("Templates_Name"));
        var shortcut = new TextBox
        {
            Header = new TextBlock { Text = Loc.Get("Templates_Shortcut"), FontFamily = new Microsoft.UI.Xaml.Media.FontFamily("Segoe UI Variable Text, Segoe UI") },
            Text = RuleModel.Str(tpl, "shortcut"),
            PlaceholderText = Loc.Get("Templates_ShortcutExample"),
            FontFamily = new FontFamily("Cascadia Mono, Consolas"),
            IsSpellCheckEnabled = false,
        };
        SettingsUi.WithId(shortcut, "templates-editor-shortcut", Loc.Get("Templates_Shortcut"));
        shortcut.TextChanged += (_, _) =>
        {
            // No spaces in a shortcut (web: the field drops them as you type).
            var clean = new string(shortcut.Text.Where(c => !char.IsWhiteSpace(c)).ToArray());
            if (clean == shortcut.Text) return;
            var at = shortcut.SelectionStart;
            shortcut.Text = clean;
            shortcut.SelectionStart = Math.Min(clean.Length, Math.Max(0, at - 1));
        };
        var subject = new TextBox { Header = Loc.Get("Templates_Subject"), Text = RuleModel.Str(tpl, "subject") };
        SettingsUi.WithId(subject, "templates-editor-subject", Loc.Get("Templates_Subject"));
        var editor = new HtmlEditor(ctx, tpl is null ? "" : RuleModel.Str(tpl, "html"), "", 260, "templates-editor-text");
        Microsoft.UI.Xaml.Automation.AutomationProperties.SetName(editor, Loc.Get("Templates_Text"));
        var error = SettingsUi.Info(null, "", InfoBarSeverity.Error, id: "templates-editor-error");
        error.IsOpen = false;

        var top = new Grid { ColumnSpacing = 12 };
        top.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(2, GridUnitType.Star) });
        top.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        top.Children.Add(name);
        Grid.SetColumn(shortcut, 1);
        top.Children.Add(shortcut);
        var textLabel = SettingsUi.Text(Loc.Get("Templates_Text"));
        // "Insert placeholder": {first name}, {date}, {cursor}… filled in when the template is inserted.
        var placeholders = new MenuFlyout { Placement = Microsoft.UI.Xaml.Controls.Primitives.FlyoutPlacementMode.BottomEdgeAlignedLeft };
        foreach (var p in TemplatePlaceholders.MenuOrder)
        {
            var (label, token) = TemplatePlaceholders.MenuItem(p);
            var item = new MenuFlyoutItem { Text = $"{label}  {token}" };
            SettingsUi.WithId(item, "templates-placeholder-" + p, label);
            item.Click += (_, _) => editor.InsertText(token);
            placeholders.Items.Add(item);
        }
        var insert = new DropDownButton { Content = Loc.Get("Templates_InsertPlaceholder"), Flyout = placeholders };
        SettingsUi.WithId(insert, "templates-insert-placeholder", Loc.Get("Templates_InsertPlaceholder"));
        var textHead = new Grid();
        textHead.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        textHead.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        textLabel.VerticalAlignment = VerticalAlignment.Center;
        textHead.Children.Add(textLabel);
        Grid.SetColumn(insert, 1);
        textHead.Children.Add(insert);
        var help = SettingsUi.Caption(Loc.Get("Templates_PlaceholderHelp"));
        var files = new TemplateFiles(ctx, tpl);
        var body = SettingsUi.VStack(14, error, top, subject, SettingsUi.VStack(6, textHead, editor, help));
        if (ctx.Has(Postern.Core.Models.Caps.TemplateAttachments)) body.Children.Add(files.View);

        var d = SettingsUi.Dialog(Loc.Get(tpl is null ? "Templates_New" : "Templates_EditTitle"), body, Loc.Get("Templates_Save"), width: 640);
        SettingsUi.WithId(d, "templates-editor");
        void Sync() => d.IsPrimaryButtonEnabled = name.Text.Trim().Length > 0;
        name.TextChanged += (_, _) => Sync();
        d.Opened += (_, _) =>
        {
            Sync();
            name.Focus(FocusState.Programmatic);
        };

        JsonObject? saved = null;
        d.PrimaryButtonClick += async (s, args) =>
        {
            if (name.Text.Trim().Length == 0)
            {
                args.Cancel = true;
                return;
            }
            var deferral = args.GetDeferral();
            s.IsPrimaryButtonEnabled = false;
            try
            {
                var input = new JsonObject { ["name"] = name.Text.Trim() };
                var sc = SettingsValidation.TemplateShortcut(shortcut.Text);
                var subj = subject.Text;
                // A new template leaves out what is empty; an edit sends "" so a removed shortcut or subject is removed.
                if (sc.Length > 0 || tpl is not null) input["shortcut"] = sc;
                if (subj.Length > 0 || tpl is not null) input["subject"] = subj;
                input["html"] = await editor.GetHtmlAsync();
                if (ctx.Has(Postern.Core.Models.Caps.TemplateAttachments)) input["attachmentIds"] = files.Ids();
                JsonNode? res;
                if (tpl is null)
                {
                    input["id"] = ClientIds.New("template");
                    res = await ctx.Api.SendJsonAsync(HttpMethod.Post, "/api/v1/templates", input);
                }
                else
                {
                    res = await ctx.Api.SendJsonAsync(HttpMethod.Patch, $"/api/v1/templates/{Uri.EscapeDataString(RuleModel.Str(tpl, "id"))}", input);
                }
                saved = res as JsonObject ?? input;
            }
            catch (Exception e)
            {
                error.Message = Loc.Format("Templates_SaveFailed", SettingsText.ErrorText(e));
                error.IsOpen = true;
                args.Cancel = true;
            }
            finally
            {
                Sync();
                deferral.Complete();
            }
        };

        await ctx.ShowDialogAsync(d);
        if (saved is not null) ctx.Saved(Loc.Get("Templates_Saved"));
        return saved;
    }
}
