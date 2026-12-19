using System.Text.Json.Nodes;
using Postern.Core.Localization;
using Postern.Core.Models;

namespace Postern.Core.Settings;

/// <summary>A rule the user runs by hand, as the reading toolbar, the Quick Steps menu and the palette show it.</summary>
public sealed record QuickStep(string Id, string Name, bool Toolbar, int? Shortcut, string Icon, bool Test);

/// <summary>Quick Steps (manual rules) from GET /rules, and what running one says.</summary>
public static class QuickSteps
{
    /// <summary>The enabled manual rules in rule order.</summary>
    public static List<QuickStep> From(IEnumerable<JsonObject> rules) =>
    [
        .. rules
            .Where(r => RuleModel.Str(r, "trigger") == "manual" && RuleModel.Bool(r, "enabled", true))
            .OrderBy(r => RuleModel.Num(r["sortOrder"]) ?? 0)
            .ThenBy(r => RuleModel.Str(r, "name"), StringComparer.CurrentCultureIgnoreCase)
            .Select(r =>
            {
                var q = r["quickStep"] as JsonObject;
                var shortcut = RuleModel.Num(q?["shortcut"]) is { } n && n is >= 1 and <= 9 ? (int?)(int)n : null;
                var icon = RuleModel.Str(q, "icon") is { Length: > 0 } i && RuleModel.QuickStepIcons.Contains(i) ? i : "bolt";
                return new QuickStep(RuleModel.Str(r, "id"), RuleModel.Str(r, "name"), RuleModel.Bool(q, "toolbar", false), shortcut, icon, RuleModel.Str(r, "mode") == "test");
            }),
    ];

    /// <summary>The Quick Step on Ctrl+Shift+<paramref name="digit"/>.</summary>
    public static QuickStep? ForShortcut(IEnumerable<QuickStep> steps, int digit) => steps.FirstOrDefault(s => s.Shortcut == digit);

    /// <summary>The note after running a Quick Step: "Archive newsletters: done", "… (test)", "… nothing to do".</summary>
    public static string DoneText(QuickStep step, RuleRunResult r)
    {
        if (r.Simulated) return Loc.Format("QuickStep_Simulated", step.Name, r.Matched);
        if (r.Matched == 0) return Loc.Format("QuickStep_Nothing", step.Name);
        var s = Loc.Format("QuickStep_Done", step.Name);
        return r.NotRun.Count > 0 ? s + " " + Loc.Format("QuickStep_NotRun", NotRunList(r.NotRun)) : s;
    }

    /// <summary>"Ran on 12 conversations" (+ what didn't run, + test mode) after "Run on folder…".</summary>
    public static string FolderRunText(RuleRunResult r)
    {
        var s = r.Simulated ? Loc.Plural("RuleRun_Simulated", r.Matched) : Loc.Plural("RuleRun_Ran", r.Matched);
        return r.NotRun.Count > 0 ? s + " " + Loc.Format("RuleRun_NotRun", NotRunList(r.NotRun)) : s;
    }

    /// <summary>Step names as the rule editor calls them ("delete.permanent" is "Delete for good").</summary>
    public static string NotRunList(IEnumerable<string> notRun) =>
        string.Join(", ", notRun.Distinct().Select(n => n == "delete.permanent" ? Loc.Get("RuleRun_DeletePermanent") : RuleModel.ThenLabel(n)));
}
