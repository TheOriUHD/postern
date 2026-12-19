using System.Text.Json.Nodes;
using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Documents;
using Microsoft.UI.Xaml.Media;
using Postern.Core.Localization;
using Postern.Core.Settings;
using static Postern.App.Views.Settings.SettingsUi;

namespace Postern.App.Views.Settings;

/// <summary>
/// Settings → Rules (web: Mail.tsx RuleSettings): open alerts, the rules top to bottom (on/off,
/// move up/down, edit, delete), "New rule", and the limits for rules that send mail. The editor
/// opens as a sub-page (<see cref="RuleEditorPage"/>).
/// </summary>
public sealed class RulesPage : SettingsPage, ISettingsTarget
{
    private readonly PageBuilder _page;
    private readonly Loader<List<JsonObject>> _rules;
    private readonly RuleOpenAlerts _alerts;
    private readonly RuleLimitsSection _limits;
    private readonly StackPanel _content = new() { Spacing = 28 };
    private readonly ContentControl _gate = new() { HorizontalContentAlignment = HorizontalAlignment.Stretch, IsTabStop = false };
    private readonly Button _new;
    private JsonObject? _ruleSettings;
    private int _settingsGeneration;
    private bool _moving;
    private string? _pendingTarget;

    public RulesPage(SettingsContext ctx) : base(ctx)
    {
        _page = NewPage(Loc.Get("Rules_Title"), Loc.Get("Rules_Subtitle"));
        _new = Button(Loc.Get("Rules_New"), () => OpenEditor(null), ButtonKind.Accent, Glyphs.Add, "rules-new");
        _page.Actions.Children.Add(_new);
        _alerts = new RuleOpenAlerts(ctx);
        _rules = new Loader<List<JsonObject>>(ctx, Loc.Get("Rules_LoadWhat"), FetchRulesAsync, RenderRules, notAvailable: Loc.Get("Rules_NotAvailableWhat"));
        _rules.Arrived += _ => OpenPendingTarget();
        _limits = new RuleLimitsSection(ctx, s => _ruleSettings = s);
        _content.Children.Add(_alerts.View);
        _content.Children.Add(_rules.View);
        _content.Children.Add(_serverFilters);
        _content.Children.Add(ClickCard(Loc.Get("RuleImport_CardTitle"), Loc.Get("RuleImport_CardBody"), () => Ctx.Navigate("rule-import"), Glyphs.Of(0xE8B5), "rules-import"));
        _content.Children.Add(_limits.View);
        _gate.Content = _content;
        _page.Add(_gate);
    }

    /// <summary>Rules arrive fresh each time the page shows (also after the editor closed).</summary>
    public override void OnShown()
    {
        if (Ctx.State.Hub is not null && !Ctx.Has("rules"))
        {
            _gate.Content = NotAvailable(Loc.Get("Rules_NotAvailableWhat"));
            _new.Visibility = Visibility.Collapsed;
            return;
        }
        _gate.Content = _content;
        _new.Visibility = Visibility.Visible;
        _rules.Reload();
        _alerts.Reload();
        LoadSettings();
        _ = LoadServerFiltersAsync();
    }

    /// <summary>--open settings:rules/new opens a new rule; settings:rules/&lt;rule id&gt; opens that rule.</summary>
    public void OpenTarget(string target)
    {
        if (target == "new")
        {
            OpenEditor(null);
            return;
        }
        if (target == "new-quick-step")
        {
            OpenEditor(null, "manual");
            return;
        }
        _pendingTarget = target;
        if (_rules.Data is not null) OpenPendingTarget();
    }

    private void OpenPendingTarget()
    {
        if (_pendingTarget is not { } id || _rules.Data is null) return;
        _pendingTarget = null;
        if (_rules.Data.FirstOrDefault(r => RuleModel.Str(r, "id") == id) is { } rule) OpenEditor(rule);
    }

    // ───────────────────────────── loading ──

    private async Task<List<JsonObject>> FetchRulesAsync()
    {
        var r = await Ctx.Api.GetJsonAsync("/api/v1/rules");
        return Sorted(RuleModel.ObjList(r?["rules"]));
    }

    private static List<JsonObject> Sorted(IEnumerable<JsonObject> rules) =>
        [.. rules.OrderBy(r => RuleModel.Num(r["sortOrder"]) ?? 0).ThenBy(r => RuleModel.Str(r, "name"), StringComparer.CurrentCultureIgnoreCase)];

    private async void LoadSettings()
    {
        var mine = ++_settingsGeneration;
        if (_ruleSettings is null) _limits.Show(null, null, LoadSettings);
        try
        {
            var s = await Ctx.Api.GetJsonAsync("/api/v1/rules/settings") as JsonObject;
            if (mine != _settingsGeneration) return;
            _ruleSettings = s ?? new JsonObject();
            _limits.Show(_ruleSettings, null, LoadSettings);
        }
        catch (Exception e)
        {
            if (mine != _settingsGeneration) return;
            _limits.Show(_ruleSettings, _ruleSettings is null ? e : null, LoadSettings);
        }
    }

    // ───────────────────────────── the list ──

    private UIElement RenderRules(List<JsonObject> rules)
    {
        var host = new StackPanel();
        var sec = Section(host, null, id: "rules-list");
        if (rules.Count == 0)
        {
            sec.Children.Add(Empty(Loc.Get("Rules_Empty"), Glyphs.Filter));
            return host;
        }
        for (var i = 0; i < rules.Count; i++) sec.Children.Add(RuleCard(rules, i));
        return host;
    }

    private Border RuleCard(List<JsonObject> rules, int i)
    {
        var r = rules[i];
        var id = RuleModel.Str(r, "id");
        var name = RuleModel.Str(r, "name");

        var desc = new TextBlock { Style = StyleRes("CaptionTextBlockStyle"), Foreground = Res("TextFillColorSecondaryBrush"), TextWrapping = TextWrapping.Wrap };
        var query = RuleModel.Str(r, "query").Trim();
        if (query.Length > 0 && RuleModel.ObjList(r["conditions"]).Count == 0)
            desc.Inlines.Add(new Run { Text = query, FontFamily = new FontFamily("Cascadia Mono, Consolas") });
        else
            desc.Inlines.Add(new Run { Text = RuleModel.MatchText(r) });
        var count = (long)(RuleModel.Num(r["matchCount"]) ?? 0);
        var tail = " · " + Loc.Plural("Rules_Matched", count);
        if (SettingsText.Date(r["lastMatchedAt"]) is { } last) tail += " · " + Loc.Format("Rules_LastMatched", SettingsText.InSentence(SettingsText.ListDate(last)));
        desc.Inlines.Add(new Run { Text = tail });
        if (RuleModel.Str(r, "trigger") == "periodic" && SettingsText.Date(r["lastRunAt"]) is { } ran)
            desc.Inlines.Add(new Run { Text = " · " + Loc.Format("Rules_LastRan", SettingsText.InSentence(SettingsText.ListDate(ran))) });
        UIElement description = desc;
        var badges = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 4, VerticalAlignment = VerticalAlignment.Top };
        if (RuleModel.TriggerBadge(r) is { } trigger) badges.Children.Add(WithId(Badge(trigger, Tone.Neutral), $"rules-row-{id}-trigger"));
        if (RuleModel.Str(r, "mode") == "test") badges.Children.Add(Badge(Loc.Get("Rules_ModeTest"), Tone.Accent));
        if (badges.Children.Count > 0)
        {
            var g = new Grid { ColumnSpacing = 6 };
            g.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
            g.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
            g.Children.Add(badges);
            Grid.SetColumn(desc, 1);
            g.Children.Add(desc);
            description = g;
        }

        var toggle = Toggle(RuleModel.Bool(r, "enabled", true), v => _ = SetEnabledAsync(r, v), Loc.Format("Rules_UseRule", name), $"rules-row-{id}-enabled");
        var up = IconButton(Glyphs.ChevronUp, Loc.Get("Rules_MoveUp"), () => _ = MoveAsync(i, -1), $"rules-row-{id}-up");
        WithId(up, $"rules-row-{id}-up", Loc.Format("Rules_MoveRuleUp", name));
        up.IsEnabled = i > 0 && !_moving;
        var down = IconButton(Glyphs.ChevronDown, Loc.Get("Rules_MoveDown"), () => _ = MoveAsync(i, 1), $"rules-row-{id}-down");
        WithId(down, $"rules-row-{id}-down", Loc.Format("Rules_MoveRuleDown", name));
        down.IsEnabled = i < rules.Count - 1 && !_moving;
        var edit = Button(Loc.Get("Rules_Edit"), () => OpenEditor(r), ButtonKind.Subtle, id: $"rules-row-{id}-edit");
        var del = IconButton(Glyphs.Delete, Loc.Get("Rules_Delete"), () => _ = DeleteAsync(r), $"rules-row-{id}-delete");
        WithId(del, $"rules-row-{id}-delete", Loc.Format("Rules_DeleteRuleName", name));
        var more = MoreButton(Loc.Format("Rules_MoreFor", name), $"rules-row-{id}-more",
            new MenuItem(Loc.Get("Rules_RunOnFolder"), () => _ = RuleRunDialog.ShowAsync(Ctx, r), Glyphs.Play, Id: $"rules-row-{id}-run"));
        var controls = HStack(4, toggle, up, down, edit, more, del);
        return Card(name, description, controls, Glyphs.Filter, id: $"rules-row-{id}");
    }

    private void Replace(JsonObject next)
    {
        Ctx.Session.RaiseRulesChanged();
        var id = RuleModel.Str(next, "id");
        _rules.Update(list =>
        {
            var copy = list.Where(x => RuleModel.Str(x, "id") != id).ToList();
            copy.Add(next);
            return Sorted(copy);
        });
    }

    private async Task SetEnabledAsync(JsonObject r, bool on)
    {
        var before = (JsonObject)r.DeepClone();
        var optimistic = (JsonObject)r.DeepClone();
        optimistic["enabled"] = on;
        Replace(optimistic);
        try
        {
            var next = await Ctx.Api.SendJsonAsync(HttpMethod.Patch, $"/api/v1/rules/{Uri.EscapeDataString(RuleModel.Str(r, "id"))}", new JsonObject { ["enabled"] = on });
            if (next is JsonObject n) Replace(n);
        }
        catch (Exception e)
        {
            Replace(before);
            Ctx.Toast(Loc.Format("Rules_NotSaved", SettingsText.ErrorText(e)), error: true);
        }
    }

    /// <summary>Rules run top to bottom: swap places with the neighbour.</summary>
    private async Task MoveAsync(int index, int by)
    {
        var list = _rules.Data;
        if (list is null || _moving || index + by < 0 || index + by >= list.Count) return;
        var a = (JsonObject)list[index].DeepClone();
        var b = (JsonObject)list[index + by].DeepClone();
        var sa = RuleModel.Num(a["sortOrder"]) ?? 0;
        var sb = RuleModel.Num(b["sortOrder"]) ?? 0;
        // Distinct numbers even when both had the same order before.
        var orderA = sb == sa ? sa + by : sb;
        var orderB = sa;
        _moving = true;
        var na = (JsonObject)a.DeepClone();
        na["sortOrder"] = Num(orderA);
        var nb = (JsonObject)b.DeepClone();
        nb["sortOrder"] = Num(orderB);
        Replace(na);
        Replace(nb);
        try
        {
            var ta = Ctx.Api.SendJsonAsync(HttpMethod.Patch, $"/api/v1/rules/{Uri.EscapeDataString(RuleModel.Str(a, "id"))}", new JsonObject { ["sortOrder"] = Num(orderA) });
            var tb = Ctx.Api.SendJsonAsync(HttpMethod.Patch, $"/api/v1/rules/{Uri.EscapeDataString(RuleModel.Str(b, "id"))}", new JsonObject { ["sortOrder"] = Num(orderB) });
            var res = await Task.WhenAll(ta, tb);
            _moving = false;
            if (res[0] is JsonObject ra) Replace(ra);
            if (res[1] is JsonObject rb) Replace(rb);
        }
        catch (Exception e)
        {
            _moving = false;
            Replace(a);
            Replace(b);
            Ctx.Toast(Loc.Format("Rules_OrderNotChanged", SettingsText.ErrorText(e)), error: true);
        }
        finally
        {
            _moving = false;
            _rules.Render();
        }
    }

    private static JsonNode Num(double v) => v == Math.Floor(v) && Math.Abs(v) < long.MaxValue ? JsonValue.Create((long)v) : JsonValue.Create(v);

    private async Task DeleteAsync(JsonObject r)
    {
        var name = RuleModel.Str(r, "name");
        if (!await Ctx.ConfirmAsync(Loc.Format("Rules_DeleteTitle", name), Loc.Get("Rules_DeleteBody"), Loc.Get("Rules_DeleteButton"), danger: true)) return;
        var id = RuleModel.Str(r, "id");
        try
        {
            await Ctx.Api.SendJsonAsync(HttpMethod.Delete, $"/api/v1/rules/{Uri.EscapeDataString(id)}");
            _rules.Update(list => [.. list.Where(x => RuleModel.Str(x, "id") != id)]);
            Ctx.Session.RaiseRulesChanged();
            Ctx.Toast(Loc.Format("Rules_Deleted", name));
        }
        catch (Exception e)
        {
            Ctx.Toast(SettingsText.ErrorText(e), error: true);
        }
    }

    // ───────────────────────────── server filters ──

    private readonly StackPanel _serverFilters = new() { Spacing = 4 };
    private int _filtersGeneration;

    /// <summary>"This mailbox also has 4 server filters (Gmail)": the rules that run at the provider before Postern sees the mail.</summary>
    private async Task LoadServerFiltersAsync()
    {
        var mine = ++_filtersGeneration;
        var boxes = Ctx.State.Mailboxes.ToList();
        var results = await Task.WhenAll(boxes.Select(async m =>
        {
            try
            {
                return (m, list: (Postern.Core.Models.ServerFilterList?)await Ctx.Api.GetServerFiltersAsync(m.Id));
            }
            catch (Exception)
            {
                // An older Hub, or the mailbox is away: say nothing.
                return (m, list: null);
            }
        }));
        if (mine != _filtersGeneration) return;
        _serverFilters.Children.Clear();
        foreach (var (m, list) in results)
        {
            if (list is null || (list.Source == "none" && !list.NeedsPermission)) continue;
            if (list.Filters.Count == 0 && !list.NeedsPermission) continue;
            _serverFilters.Children.Add(ServerFiltersCard(m, list));
        }
        if (_serverFilters.Children.Count > 0)
            _serverFilters.Children.Insert(0, Caption(Loc.Get("Rules_ServerFiltersNote")));
    }

    private static string SourceName(string source) => source switch
    {
        "gmail" => "Gmail",
        "graph" => "Outlook",
        "jmap" => "JMAP",
        _ => "Sieve",
    };

    private UIElement ServerFiltersCard(Postern.Core.Models.Mailbox m, Postern.Core.Models.ServerFilterList list)
    {
        var id = "rules-server-filters-" + m.Id;
        if (list.NeedsPermission)
        {
            var allow = AsyncButton(Loc.Get("Rules_ServerFiltersAllow"), async () =>
            {
                var (ok, note) = await Services.MailboxGrants.AskAsync(Ctx.Session.Api, m, "mailSettings");
                Ctx.Toast(note, error: !ok);
            }, id: id + "-allow");
            return Card(m.Email, Loc.Get("Rules_ServerFiltersNeedPermission"), allow, Glyphs.Filter, id: id);
        }
        var rows = new StackPanel { Spacing = 6 };
        foreach (var f in list.Filters)
        {
            var name = Text(f.Name.Length > 0 ? f.Name : Loc.Get("Rules_ServerFilterUnnamed"), "BodyStrongTextBlockStyle");
            var line = HStack(8, name, f.Enabled ? null : Badge(Loc.Get("Rules_ServerFilterOff"), Tone.Neutral));
            rows.Children.Add(VStack(0, line, Caption(f.Summary)));
        }
        if (list.Error is { Length: > 0 } err) rows.Children.Add(Info(null, err, InfoBarSeverity.Warning));
        if (list.ManageUrl is { Length: > 0 } url)
            rows.Children.Add(Link(Loc.Format("Rules_ServerFiltersManage", SourceName(list.Source)), () => Ctx.OpenUrl(url), id + "-manage"));
        var title = Loc.Plural("Rules_ServerFiltersCount", list.Filters.Count, SourceName(list.Source));
        var x = new Expander
        {
            Header = VStack(0, Text(m.Email, "BodyStrongTextBlockStyle"), Caption(title)),
            Content = rows,
            HorizontalAlignment = HorizontalAlignment.Stretch,
            HorizontalContentAlignment = HorizontalAlignment.Stretch,
        };
        WithId(x, id, title);
        return x;
    }

    // ───────────────────────────── the editor ──

    private void OpenEditor(JsonObject? rule, string? trigger = null)
    {
        var retention = (int)(RuleModel.Num(_ruleSettings?["custodyRetentionDays"]) ?? 30);
        var editor = new RuleEditorPage(Ctx, rule, retention, saved =>
        {
            if (_rules.Data is not null) Replace(saved);
        }, _rules.Data, trigger);
        Ctx.Push(rule is null ? Loc.Get(trigger == "manual" ? "Rules_NewQuickStep" : "Rules_New") : RuleModel.Str(rule, "name"), editor);
    }
}
