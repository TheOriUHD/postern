using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Controls.Primitives;
using Postern.Core.Localization;
using Postern.Core.Settings;

namespace Postern.App.Views.Settings;

/// <summary>
/// Settings → Rule activity (web: RulePages.tsx RuleActivitySettings): what the rules did to new
/// mail, newest first, filtered by rule and outcome, with Undo where it can still be undone.
/// </summary>
public sealed class RuleActivityPage : SettingsPage
{
    private static readonly string[] Outcomes = ["done", "simulated", "skipped", "failed"];

    private readonly Loader<PagedList> _load;
    private readonly ComboBox _rule;
    private readonly List<(string Id, string Name)> _rules = [];
    private readonly HashSet<string> _outcomes = [];
    private string _ruleId = "";
    private int _gen;
    private bool _shownOnce;
    private bool _rebuilding;

    public RuleActivityPage(SettingsContext ctx) : base(ctx)
    {
        var p = NewPage(Loc.Get("RuleActivity_Title"), Loc.Get("RuleActivity_Subtitle"));
        var section = SettingsUi.Section(p.Body, null, id: "activity-list");

        _rule = new ComboBox { MinWidth = 200 };
        _rule.Items.Add(Loc.Get("RuleActivity_All"));
        _rule.SelectedIndex = 0;
        AutomationProperties.SetName(_rule, Loc.Get("RuleActivity_Rule"));
        AutomationProperties.SetAutomationId(_rule, "activity-rule");
        _rule.SelectionChanged += (s, e) =>
        {
            if (_rebuilding) return;
            var id = _rule.SelectedIndex <= 0 || _rule.SelectedIndex > _rules.Count ? "" : _rules[_rule.SelectedIndex - 1].Id;
            if (id == _ruleId) return;
            _ruleId = id;
            FiltersChanged();
        };

        var chips = SettingsUi.HStack(6);
        AutomationProperties.SetName(chips, Loc.Get("RuleKit_Show"));
        foreach (var o in Outcomes)
        {
            var label = RuleModel.OutcomeLabel(o);
            var tb = new ToggleButton { Content = label, CornerRadius = new CornerRadius(14), Padding = new Thickness(12, 4, 12, 5) };
            AutomationProperties.SetName(tb, label);
            AutomationProperties.SetAutomationId(tb, $"activity-outcome-{o}");
            tb.Click += (s, e) =>
            {
                if (tb.IsChecked == true) _outcomes.Add(o);
                else _outcomes.Remove(o);
                FiltersChanged();
            };
            chips.Children.Add(tb);
        }
        var tools = SettingsUi.HStack(16, _rule, chips);
        tools.Margin = new Thickness(0, 0, 0, 8);
        section.Children.Add(tools);

        _load = new Loader<PagedList>(ctx, Loc.Get("RuleActivity_LoadWhat"), () => FetchAsync(null), Render, notAvailable: Loc.Get("RuleActivity_NotAvailableWhat"));
        section.Children.Add(_load.View);
        _load.Reload();
        _ = LoadRulesAsync();
    }

    public override void OnShown()
    {
        if (!_shownOnce)
        {
            _shownOnce = true;
            return;
        }
        _ = LoadRulesAsync();
        _load.Reload();
    }

    private void FiltersChanged()
    {
        _gen++;
        _load.Reload();
    }

    private async Task<PagedList> FetchAsync(string? cursor)
    {
        var q = RulePagesKit.Query(
            ("ruleId", _ruleId),
            ("outcome", _outcomes.Count > 0 ? string.Join(",", Outcomes.Where(_outcomes.Contains)) : null),
            ("cursor", cursor),
            ("limit", "50"));
        return RulePagesKit.ToPage(await Ctx.Api.GetJsonAsync("/api/v1/rules/activity" + q));
    }

    /// <summary>The rules for the filter (web: useSorted("rule"): by sort order).</summary>
    private async Task LoadRulesAsync()
    {
        try
        {
            var r = await Ctx.Api.GetJsonAsync("/api/v1/rules");
            var list = RuleModel.ObjList(r?["rules"])
                .Select((x, i) => (Id: RuleModel.Str(x, "id"), Name: RuleModel.Str(x, "name"), Order: RuleModel.Num(x["sortOrder"]) ?? 0, I: i))
                .OrderBy(x => x.Order).ThenBy(x => x.I)
                .Select(x => (x.Id, x.Name)).ToList();
            if (list.SequenceEqual(_rules)) return;
            _rules.Clear();
            _rules.AddRange(list);
            var keep = _ruleId;
            _rebuilding = true;
            while (_rule.Items.Count > 1) _rule.Items.RemoveAt(1);
            foreach (var (_, name) in _rules) _rule.Items.Add(name);
            var idx = _rules.FindIndex(x => x.Id == keep);
            _rule.SelectedIndex = idx < 0 ? 0 : idx + 1;
            _rebuilding = false;
            if (idx < 0 && keep.Length > 0)
            {
                _ruleId = "";
                FiltersChanged();
            }
        }
        catch
        {
            _rebuilding = false;
            // the filter keeps "All rules"; the list itself reports load problems
        }
    }

    private UIElement Render(PagedList d)
    {
        var filtered = _ruleId.Length > 0 || _outcomes.Count > 0;
        if (d.Items.Count == 0)
            return SettingsUi.Empty(filtered ? Loc.Get("RuleActivity_NoMatch") : Loc.Get("RuleActivity_Empty"), Glyphs.History);
        var list = new StackPanel { Spacing = 4 };
        AutomationProperties.SetName(list, Loc.Get("RuleActivity_Title"));
        foreach (var a in d.Items) list.Children.Add(Row(a));
        var gen = _gen;
        if (RulePagesKit.ShowOlder(d, () => RulePagesKit.LoadMoreAsync(Ctx, _load, FetchAsync, () => gen == _gen), "activity-more") is { } more)
            list.Children.Add(more);
        return list;
    }

    private UIElement Row(JsonObject a)
    {
        var id = RuleModel.Str(a, "id");
        var summary = RuleModel.ActionSummary(RuleModel.Str(a, "action"), RuleModel.Str(a, "summary"));
        var outcome = RuleModel.Str(a, "outcome");
        var undone = RuleModel.Str(a, "undoneAt");
        var tone = outcome switch { "done" => Tone.Success, "failed" => Tone.Danger, "simulated" => Tone.Accent, _ => Tone.Neutral };
        var header = RulePagesKit.HeaderLine(summary,
            SettingsUi.Badge(RuleModel.OutcomeLabel(outcome), tone),
            RuleModel.Str(a, "mode") == "test" && outcome != "simulated" ? SettingsUi.Badge(Loc.Get("Rules_ModeTest")) : null);

        var lines = new StackPanel { Spacing = 2 };
        lines.Children.Add(SettingsUi.Caption(RulePagesKit.Subject(a)));
        lines.Children.Add(SettingsUi.Caption(Loc.Format("RuleActivity_From", RuleModel.Str(a, "from"), RuleModel.Str(a, "ruleName"))));
        if (RuleModel.Str(a, "detail") is { Length: > 0 } detail) lines.Children.Add(RulePagesKit.Detail(detail, outcome == "failed"));
        if (undone.Length > 0) lines.Children.Add(SettingsUi.Caption(Loc.Format("RuleActivity_Undone", SettingsText.InSentence(RulePagesKit.ListDate(a["undoneAt"])))));

        var side = new StackPanel { Spacing = 6, HorizontalAlignment = HorizontalAlignment.Right };
        side.Children.Add(RulePagesKit.Time(a["createdAt"]));
        if (RuleModel.Bool(a, "undoable", false) && undone.Length == 0)
        {
            var b = SettingsUi.AsyncButton(Loc.Get("RuleActivity_Undo"), () => UndoAsync(a), glyph: Glyphs.Undo, id: $"activity-undo-{id}");
            AutomationProperties.SetName(b, Loc.Format("RuleActivity_UndoName", summary));
            side.Children.Add(b);
        }
        var row = RulePagesKit.Row(header, lines, side, $"activity-row-{id}", summary);
        if (undone.Length > 0) row.Opacity = 0.7;
        return row;
    }

    private async Task UndoAsync(JsonObject a)
    {
        var id = RuleModel.Str(a, "id");
        try
        {
            var next = await Ctx.Api.SendJsonAsync(HttpMethod.Post, $"/api/v1/rules/activity/{RulePagesKit.Enc(id)}/undo");
            if (next is JsonObject n) _load.Update(d => d.Replace(n));
            Ctx.Toast(Loc.Format("RuleActivity_UndoneToast", RuleModel.ActionSummary(RuleModel.Str(a, "action"), RuleModel.Str(a, "summary"))));
        }
        catch (Exception e)
        {
            var (text, final) = SettingsText.UndoFailure(e);
            if (final)
                _load.Update(d =>
                {
                    var copy = (JsonObject)a.DeepClone();
                    copy["undoable"] = false;
                    return d.Replace(copy);
                });
            Ctx.Toast(text, error: true);
        }
    }
}
