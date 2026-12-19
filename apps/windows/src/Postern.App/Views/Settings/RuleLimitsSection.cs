using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Postern.Core.Localization;
using Postern.Core.Settings;
using static Postern.App.Views.Settings.SettingsUi;

namespace Postern.App.Views.Settings;

/// <summary>
/// "Needs your attention" on the Rules page (web: RulePages.tsx OpenAlerts): the open alerts from
/// GET /alerts, each with a Dismiss button and a link to where it can be fixed. Shows nothing when
/// there are none (or they couldn't be loaded).
/// </summary>
public sealed class RuleOpenAlerts
{
    private readonly SettingsContext _ctx;
    private List<JsonObject> _alerts = [];
    private int _generation;

    public RuleOpenAlerts(SettingsContext ctx)
    {
        _ctx = ctx;
        View.Visibility = Visibility.Collapsed;
        WithId(View, "rules-alerts");
    }

    public StackPanel View { get; } = new();

    public async void Reload()
    {
        var mine = ++_generation;
        try
        {
            var r = await _ctx.Api.GetJsonAsync("/api/v1/alerts");
            if (mine != _generation) return;
            _alerts = RuleModel.ObjList(r?["alerts"]);
            Render();
        }
        catch
        {
            // Like the web: the alerts are extra, a failure leaves them out.
        }
    }

    private void Render()
    {
        View.Children.Clear();
        var open = _alerts.Where(a => RuleModel.Str(a, "dismissedAt").Length == 0).ToList();
        View.Visibility = open.Count == 0 ? Visibility.Collapsed : Visibility.Visible;
        if (open.Count == 0) return;
        var sec = Section(View, Loc.Get("Rules_AlertsTitle"));
        foreach (var a in open)
        {
            var id = RuleModel.Str(a, "id");
            var kind = RuleModel.Str(a, "kind");
            var desc = HStack(4);
            var when = SettingsText.Date(a["createdAt"]) is { } d ? SettingsText.ListDate(d) : "";
            desc.Children.Add(Caption(when));
            if (kind == "queue_needs_attention" || RuleModel.Str(a, "outboundId").Length > 0)
            {
                desc.Children.Add(Caption(" · "));
                desc.Children.Add(Link(Loc.Get("Rules_AlertQueue"), () => _ctx.Navigate("rule-queue"), id: $"rules-alert-queue-{id}"));
            }
            if (kind == "mailbox_needs_signin")
            {
                desc.Children.Add(Caption(" · "));
                desc.Children.Add(Link(Loc.Get("Rules_AlertMailboxes"), () => _ctx.Navigate("mailboxes"), id: $"rules-alert-mailboxes-{id}"));
            }
            var dismiss = Button(Loc.Get("Rules_AlertDismiss"), () => _ = DismissAsync(a), ButtonKind.Subtle, id: $"rules-alert-dismiss-{id}");
            sec.Children.Add(Card(RuleModel.Str(a, "message"), desc, dismiss, Glyphs.Warning, id: $"rules-alert-{id}"));
        }
    }

    private async Task DismissAsync(JsonObject a)
    {
        var id = RuleModel.Str(a, "id");
        a["dismissedAt"] = DateTimeOffset.UtcNow.ToString("o");
        Render();
        try
        {
            await _ctx.Api.SendJsonAsync(HttpMethod.Post, $"/api/v1/alerts/{Uri.EscapeDataString(id)}/dismiss");
        }
        catch (Exception e)
        {
            Reload();
            _ctx.Toast(SettingsText.ErrorText(e), error: true);
        }
    }
}

/// <summary>
/// "Limits and storage" on the Rules page (web: RulePages.tsx RuleLimits + NumberField + Loaded2):
/// the sending limits, how long removed mail and the activity log are kept, and the time zone for
/// "Time received". Changes are collected and saved with Save (PUT /rules/settings), or dropped with Cancel.
/// Hidden when the Hub doesn't have rule settings (501).
/// </summary>
public sealed class RuleLimitsSection
{
    private readonly SettingsContext _ctx;
    private readonly Action<JsonObject> _saved;
    private JsonObject? _data;
    private JsonObject? _draft;
    private bool _busy;
    private StackPanel? _footer;
    private TextBlock? _invalid;
    private Button? _save;
    private Button? _cancel;

    /// <param name="saved">Called with the settings the Hub answered after a save.</param>
    public RuleLimitsSection(SettingsContext ctx, Action<JsonObject> saved)
    {
        _ctx = ctx;
        _saved = saved;
        WithId(View, "rules-limits");
    }

    public StackPanel View { get; } = new();

    /// <summary>Shows the loaded settings, the loading state, or why they didn't load.</summary>
    public void Show(JsonObject? data, Exception? error, Action retry)
    {
        if (error is not null && SettingsText.IsNotImplemented(error))
        {
            View.Children.Clear();
            View.Visibility = Visibility.Collapsed;
            return;
        }
        View.Visibility = Visibility.Visible;
        if (data is null)
        {
            View.Children.Clear();
            var sec = Section(View, Loc.Get("RuleLimits_Title"));
            if (error is not null) sec.Children.Add(LoadError(Loc.Get("RuleLimits_LoadWhat"), error, retry));
            else sec.Children.Add(Spinner(16));
            return;
        }
        _data = data;
        if (_draft is not null) return; // keep what is being changed (web: draft ?? load.data)
        Build();
    }

    private JsonObject Current => _draft ?? _data!;

    private static JsonObject Limits(JsonObject s) => s["limits"] as JsonObject ?? new JsonObject();

    private static double N(JsonObject o, string key) => RuleModel.Num(o[key]) ?? double.NaN;

    private void Build()
    {
        View.Children.Clear();
        var s = Current;
        var sec = Section(View, Loc.Get("RuleLimits_Title"), Loc.Get("RuleLimits_Desc"));
        sec.Children.Add(NumberCard("rl-per-rule", Loc.Get("RuleLimits_PerRule"), null, N(Limits(s), "perRulePerDay"), Loc.Get("RuleLimits_UnitMessages"), 100_000, v => SetLimit("perRulePerDay", v)));
        sec.Children.Add(NumberCard("rl-per-mb", Loc.Get("RuleLimits_PerMailbox"), null, N(Limits(s), "perMailboxPerDay"), Loc.Get("RuleLimits_UnitMessages"), 100_000, v => SetLimit("perMailboxPerDay", v)));
        sec.Children.Add(NumberCard("rl-breaker", Loc.Get("RuleLimits_Breaker"), Loc.Get("RuleLimits_BreakerHint"), N(Limits(s), "breakerPerMinute"), Loc.Get("RuleLimits_UnitPerMinute"), 100_000, v => SetLimit("breakerPerMinute", v)));
        sec.Children.Add(NumberCard("rl-pause", Loc.Get("RuleLimits_Pause"), null, N(Limits(s), "breakerPauseMinutes"), Loc.Get("RuleLimits_UnitMinutes"), 100_000, v => SetLimit("breakerPauseMinutes", v)));
        sec.Children.Add(NumberCard("rl-keep", Loc.Get("RuleLimits_Keep"), Loc.Get("RuleLimits_KeepHint"), N(s, "custodyRetentionDays"), Loc.Get("RuleLimits_UnitDays"), 3650, v => Set("custodyRetentionDays", v)));
        sec.Children.Add(NumberCard("rl-log", Loc.Get("RuleLimits_Log"), null, N(s, "activityRetentionDays"), Loc.Get("RuleLimits_UnitDays"), 3650, v => Set("activityRetentionDays", v)));

        var tz = RuleModel.Str(s, "timeZone");
        var zones = TimeZones();
        if (tz.Length > 0 && !zones.Contains(tz)) zones.Insert(0, tz);
        var items = new List<(string, string)> { ("", Loc.Get("RuleLimits_HubZone")) };
        items.AddRange(zones.Select(z => (z, z.Replace('_', ' '))));
        var combo = Choice(items, tz, v => Set("timeZone", v), Loc.Get("RuleLimits_Zone"), "rl-tz", 240);
        sec.Children.Add(Card(Loc.Get("RuleLimits_Zone"), null, combo, Glyphs.Globe));

        _invalid = FieldError(Loc.Get("RuleLimits_Invalid"), "rl-invalid");
        _invalid.VerticalAlignment = VerticalAlignment.Center;
        _cancel = Button(Loc.Get("RuleLimits_Cancel"), Cancel, id: "rl-cancel");
        _save = AsyncButton(Loc.Get("RuleLimits_Save"), SaveAsync, ButtonKind.Accent, id: "rl-save");
        _footer = HStack(8, _invalid, _cancel, _save);
        _footer.HorizontalAlignment = HorizontalAlignment.Right;
        _footer.Margin = new Thickness(0, 8, 0, 0);
        sec.Children.Add(_footer);
        UpdateFooter();
    }

    private Border NumberCard(string id, string label, string? hint, double value, string unit, double max, Action<double> changed)
    {
        var box = new NumberBox
        {
            Minimum = 1,
            Maximum = max,
            Value = value,
            SmallChange = 1,
            LargeChange = 10,
            Width = 130,
            SpinButtonPlacementMode = NumberBoxSpinButtonPlacementMode.Compact,
            ValidationMode = NumberBoxValidationMode.InvalidInputOverwritten,
        };
        WithId(box, id, label);
        box.ValueChanged += (s, e) =>
        {
            if (e.NewValue.Equals(e.OldValue)) return;
            changed(e.NewValue);
        };
        var unitText = Caption(unit);
        unitText.VerticalAlignment = VerticalAlignment.Center;
        unitText.MinWidth = 60;
        return Card(label, hint, HStack(8, box, unitText), id: id + "-card");
    }

    private void EnsureDraft() => _draft ??= (JsonObject)_data!.DeepClone();

    private static JsonNode? NumNode(double v) => double.IsFinite(v) ? (v == Math.Floor(v) && Math.Abs(v) < int.MaxValue ? JsonValue.Create((int)v) : JsonValue.Create(v)) : null;

    private void SetLimit(string key, double v)
    {
        EnsureDraft();
        if (_draft!["limits"] is not JsonObject l)
        {
            l = new JsonObject();
            _draft["limits"] = l;
        }
        l[key] = NumNode(v);
        UpdateFooter();
    }

    private void Set(string key, double v)
    {
        EnsureDraft();
        _draft![key] = NumNode(v);
        UpdateFooter();
    }

    private void Set(string key, string v)
    {
        EnsureDraft();
        _draft![key] = v;
        UpdateFooter();
    }

    private bool Valid
    {
        get
        {
            var s = Current;
            var l = Limits(s);
            double[] nums = [N(l, "perRulePerDay"), N(l, "perMailboxPerDay"), N(l, "breakerPerMinute"), N(l, "breakerPauseMinutes"), N(s, "custodyRetentionDays"), N(s, "activityRetentionDays")];
            return nums.All(n => double.IsFinite(n) && n >= 1);
        }
    }

    private void UpdateFooter()
    {
        if (_footer is null) return;
        _footer.Visibility = _draft is null ? Visibility.Collapsed : Visibility.Visible;
        var valid = Valid;
        _invalid!.Visibility = valid ? Visibility.Collapsed : Visibility.Visible;
        _save!.IsEnabled = valid && !_busy;
        _cancel!.IsEnabled = !_busy;
    }

    private void Cancel()
    {
        _draft = null;
        Build();
    }

    private async Task SaveAsync()
    {
        if (_draft is null || !Valid || _busy) return;
        _busy = true;
        UpdateFooter();
        try
        {
            var next = await _ctx.Api.SendJsonAsync(HttpMethod.Put, "/api/v1/rules/settings", _draft.DeepClone());
            _draft = null;
            if (next is JsonObject o)
            {
                _data = o;
                _saved(o);
            }
            _busy = false;
            Build();
            _ctx.Saved();
        }
        catch (Exception e)
        {
            var fe = SettingsText.ParseFieldError(e);
            _ctx.Toast(Loc.Format("Rules_NotSaved", fe is { } f ? f.Message : SettingsText.ErrorText(e)), error: true);
        }
        finally
        {
            _busy = false;
            UpdateFooter();
        }
    }

    /// <summary>IANA time zones this computer knows (Windows ids turned into IANA ids), sorted.</summary>
    private static List<string> TimeZones()
    {
        var set = new SortedSet<string>(StringComparer.Ordinal);
        try
        {
            foreach (var z in TimeZoneInfo.GetSystemTimeZones())
            {
                if (z.HasIanaId) set.Add(z.Id);
                else if (TimeZoneInfo.TryConvertWindowsIdToIanaId(z.Id, out var iana)) set.Add(iana);
            }
        }
        catch
        {
            // No list: only "Your time zone (from your apps)" and the saved one.
        }
        set.Remove("Etc/UTC");
        set.Add("UTC");
        return [.. set];
    }
}
