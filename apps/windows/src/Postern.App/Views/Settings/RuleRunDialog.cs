using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Postern.Core.Localization;
using Postern.Core.Settings;

namespace Postern.App.Views.Settings;

/// <summary>
/// "Run on folder…" (Settings → Rules, a rule's menu): pick a folder of the rule's mailboxes and
/// whether its subfolders count, see which steps won't run on mail that's already there, run.
/// </summary>
internal static class RuleRunDialog
{
    public static async Task ShowAsync(SettingsContext ctx, JsonObject rule)
    {
        var name = RuleModel.Str(rule, "name");
        var ids = RuleModel.StrList(rule["mailboxIds"]);
        var options = new List<(string, string)>();
        var boxes = ctx.State.Mailboxes.Where(m => ids.Count == 0 || ids.Contains(m.Id)).ToList();
        foreach (var m in boxes)
            foreach (var f in ctx.State.FoldersOf(m.Id).Where(f => f.Selectable && f.Role is not ("drafts" or "outbox")))
                options.Add((f.Id, boxes.Count > 1 ? $"{m.Email} / {f.ShownPath}" : f.ShownPath));
        if (options.Count == 0)
        {
            ctx.Toast(Loc.Get("RuleRun_NoFolders"), error: true);
            return;
        }
        var inbox = boxes.Select(m => ctx.State.FoldersOf(m.Id).FirstOrDefault(f => f.Role == "inbox")?.Id).FirstOrDefault(x => x is not null) ?? options[0].Item1;
        var folder = inbox;
        var pick = SettingsUi.Choice(options, folder, v => folder = v, Loc.Get("RuleRun_Folder"), "rule-run-folder", 320);
        pick.HorizontalAlignment = HorizontalAlignment.Stretch;
        var subs = new CheckBox { Content = Loc.Get("RuleRun_IncludeSubfolders") };
        SettingsUi.WithId(subs, "rule-run-subfolders");
        var content = SettingsUi.VStack(12, SettingsUi.Text(Loc.Get("RuleRun_Intro")), SettingsKit.Field(Loc.Get("RuleRun_Folder"), pick), subs);

        // What won't run on mail that's already there, said before starting.
        var draft = RuleModel.FromRule(rule);
        var skipped = draft.Then.Where(i => RuleModel.NotRunNote("periodic", i.A) is not null)
            .Select(i => i.Type == "delete" ? Loc.Get("RuleRun_DeletePermanent") : RuleModel.ThenSummary(i.A)).Distinct().ToList();
        if (skipped.Count > 0) content.Children.Add(SettingsUi.Info(null, Loc.Format("RuleRun_WontRun", string.Join(", ", skipped)), InfoBarSeverity.Informational, id: "rule-run-skipped"));
        if (RuleModel.Str(rule, "mode") == "test") content.Children.Add(SettingsUi.Caption(Loc.Get("RuleRun_TestNote")));
        var err = SettingsUi.Info(null, "", InfoBarSeverity.Error, id: "rule-run-error");
        err.IsOpen = false;
        content.Children.Add(err);

        var d = SettingsUi.Dialog(Loc.Format("RuleRun_Title", name), content, Loc.Get("RuleRun_Run"), width: 440);
        AutomationProperties.SetAutomationId(d, "rule-run-dialog");
        SettingsUi.OnPrimary(d, async () =>
        {
            err.IsOpen = false;
            try
            {
                var r = await ctx.Api.RunRuleOnFolderAsync(RuleModel.Str(rule, "id"), folder, subs.IsChecked == true);
                ctx.Toast(QuickSteps.FolderRunText(r), Loc.Get("RuleRun_SeeActivity"), () =>
                {
                    ctx.Navigate("rule-activity");
                    return Task.CompletedTask;
                });
                return true;
            }
            catch (Exception e)
            {
                err.Message = SettingsText.ErrorText(e);
                err.IsOpen = true;
                return false;
            }
        });
        await ctx.ShowDialogAsync(d);
    }
}
