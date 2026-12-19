using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media;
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
        var body = SettingsUi.VStack(14, error, top, subject, SettingsUi.VStack(6, textLabel, editor));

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
