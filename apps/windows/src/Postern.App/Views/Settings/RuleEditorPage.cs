using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media;
using Postern.Core.Localization;
using Postern.Core.Settings;
using static Postern.App.Views.Settings.SettingsUi;

namespace Postern.App.Views.Settings;

/// <summary>
/// The rule editor (web: RuleEditor.tsx), opened from Settings → Rules as a sub-page: name, Live or
/// Test, mailboxes, "When" conditions (all/any), "Except when", an advanced search, the "Then" steps,
/// "Skip the rules below this one", and the live test against recent mail beside it. Problems show
/// at their row after the first Save; the Hub's field errors land on the row they are about. Leaving
/// with unsaved changes asks first.
/// </summary>
public sealed partial class RuleEditorPage : SettingsPage
{
    private readonly int _retentionDays;
    private readonly Action<JsonObject> _onSaved;
    /// <summary>The other rules (for Quick Step shortcuts already in use).</summary>
    private readonly IReadOnlyList<JsonObject> _others;
    private readonly RuleDraft _d;
    private JsonObject? _rule;
    private string _initial;
    private bool _tried;
    private bool _saving;
    private Dictionary<string, string> _server = [];
    private Dictionary<string, string> _test = [];
    private Dictionary<string, string> _errors = [];
    private bool _refreshing;

    /// <summary>Updates of the fixed parts (texts, notes, errors) after every change.</summary>
    private readonly List<Action> _refreshers = [];
    /// <summary>The same for the rows of each list ("conditions", "exceptions", "then"), rebuilt with the list.</summary>
    private readonly Dictionary<string, List<Action>> _rowRefreshers = new() { ["conditions"] = [], ["exceptions"] = [], ["then"] = [] };
    private readonly List<Button> _busyButtons = [];

    private readonly StackPanel _form = new() { Spacing = 24 };
    private readonly Grid _layout = new() { ColumnSpacing = 24, RowSpacing = 24 };

    /// <param name="rule">The rule as GET /rules has it; null for a new rule.</param>
    /// <param name="retentionDays">How long the Hub keeps mail deleted for good (rule settings).</param>
    /// <param name="onSaved">Gets the rule the Hub answered after a save.</param>
    public RuleEditorPage(SettingsContext ctx, JsonObject? rule, int retentionDays, Action<JsonObject> onSaved, IReadOnlyList<JsonObject>? others = null, string? trigger = null) : base(ctx)
    {
        _others = others ?? [];
        _rule = rule;
        _retentionDays = retentionDays;
        _onSaved = onSaved;
        _d = RuleModel.FromRule(rule);
        // "New Quick Step…" starts a rule run by hand, shown in the toolbar.
        if (rule is null && trigger is not null)
        {
            RuleModel.SetTrigger(_d, trigger);
            if (trigger == "manual") _d.QuickToolbar = true;
        }
        _initial = Snapshot();

        var p = NewPage(rule is null ? Loc.Get("Rules_New") : Loc.Get("RuleEditor_Edit"), Loc.Get("RuleEditor_Subtitle"));
        foreach (var b in SaveButtons("top")) p.Actions.Children.Add(b);

        BuildForm(rule);
        BuildTestPanel();

        _layout.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        _layout.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        _layout.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
        _layout.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
        _layout.Children.Add(_form);
        _layout.Children.Add(_testPanel);
        _layout.SizeChanged += (s, e) => Arrange(e.NewSize.Width);
        Arrange(0);
        p.Add(_layout);

        var bottom = HStack(8, SaveButtons("bottom"));
        bottom.HorizontalAlignment = HorizontalAlignment.Right;
        p.Add(bottom);

        Ctx.CanLeave = CanLeaveAsync;
        Unloaded += (s, e) => StopTest();
        RefreshView();
        ScheduleTest();
    }

    /// <summary>The test panel sits beside the form when there is room, under it otherwise.</summary>
    private void Arrange(double width)
    {
        var side = width >= 860;
        Grid.SetColumn(_testPanel, side ? 1 : 0);
        Grid.SetRow(_testPanel, side ? 0 : 1);
        _testPanel.Width = side ? 320 : double.NaN;
        _layout.ColumnSpacing = side ? 24 : 0;
        _testPanel.VerticalAlignment = VerticalAlignment.Top;
    }

    private UIElement[] SaveButtons(string where)
    {
        var cancel = Button(Loc.Get("RuleEditor_Cancel"), () => Ctx.Pop(), id: $"rule-cancel-{where}");
        var apply = AsyncButton(Loc.Get("RuleEditor_SaveApply"), () => SaveAsync(true), id: $"rule-save-apply-{where}");
        var save = AsyncButton(Loc.Get("RuleEditor_Save"), () => SaveAsync(false), ButtonKind.Accent, id: $"rule-save-{where}");
        _busyButtons.AddRange([cancel, apply, save]);
        return [cancel, apply, save];
    }

    // ───────────────────────────── state ──

    private string Snapshot() => RuleModel.InputFromDraft(_d).ToJsonString();

    private bool Dirty => Snapshot() != _initial;

    private async Task<bool> CanLeaveAsync()
    {
        if (_saving) return false;
        if (!Dirty) return true;
        return await Ctx.ConfirmAsync(Loc.Get("RuleEditor_DiscardTitle"), Loc.Get("RuleEditor_DiscardBody"), Loc.Get("RuleEditor_Discard"), danger: true, cancel: Loc.Get("RuleEditor_KeepEditing"));
    }

    /// <summary>After every change by the person: the Hub's old field errors go, the view and the test follow.</summary>
    private void Changed()
    {
        if (_refreshing) return;
        _server = [];
        RefreshView();
        ScheduleTest();
    }

    private void RefreshView()
    {
        _refreshing = true;
        try
        {
            var e = _tried ? RuleModel.Problems(_d) : [];
            foreach (var (k, v) in _test) e[k] = v;
            foreach (var (k, v) in _server) e[k] = v;
            _errors = e;
            foreach (var r in _refreshers) r();
            foreach (var list in _rowRefreshers.Values)
                foreach (var r in list) r();
        }
        finally
        {
            _refreshing = false;
        }
    }

    private string? Err(string key) => _errors.GetValueOrDefault(key);

    // ───────────────────────────── saving ──

    private void SetBusy(bool busy)
    {
        foreach (var b in _busyButtons) b.IsEnabled = !busy;
    }

    private async Task SaveAsync(bool apply)
    {
        if (_saving) return;
        _tried = true;
        if (RuleModel.Problems(_d).Count > 0)
        {
            RefreshView();
            FocusFirstError();
            return;
        }
        _saving = true;
        SetBusy(true);
        try
        {
            var input = RuleModel.InputFromDraft(_d);
            JsonObject saved;
            if (_rule is not null)
            {
                var id = RuleModel.Str(_rule, "id");
                saved = await Ctx.Api.SendJsonAsync(HttpMethod.Patch, $"/api/v1/rules/{Uri.EscapeDataString(id)}", input) as JsonObject ?? With(input, "id", id);
            }
            else
            {
                input["id"] = ClientIds.New("rule");
                saved = await Ctx.Api.SendJsonAsync(HttpMethod.Post, "/api/v1/rules", input) as JsonObject ?? input;
            }
            // Saved: a retry after a failed apply updates this rule instead of making another.
            _rule = saved;
            _initial = Snapshot();
            _onSaved(saved);
            if (apply)
            {
                var res = await Ctx.Api.SendJsonAsync(HttpMethod.Post, $"/api/v1/rules/{Uri.EscapeDataString(RuleModel.Str(saved, "id"))}/apply");
                var matched = (long)(RuleModel.Num(res?["matched"]) ?? 0);
                var newOnly = res?["notRun"] is JsonArray { Count: > 0 } ? " " + Loc.Get("RuleEditor_SomeNewOnly") : "";
                if (RuleModel.Bool(res, "nothingToApply", false))
                    Ctx.Toast(Loc.Get("RuleEditor_NothingToApply"));
                else if (RuleModel.Bool(res, "simulated", false))
                    Ctx.Toast(Loc.Plural("RuleEditor_AppliedTest", matched));
                else
                    Ctx.Toast(Loc.Plural("RuleEditor_Applied", matched) + newOnly);
            }
            else
            {
                Ctx.Saved(Loc.Get("RuleEditor_Saved"));
            }
            _saving = false;
            StopTest();
            Ctx.CanLeave = null;
            Ctx.Pop();
        }
        catch (Exception e)
        {
            if (SettingsText.ParseFieldError(e) is { } fe)
            {
                _server = new Dictionary<string, string> { [RuleModel.FieldKeyForPath(_d, fe.Path)] = fe.Message };
                RefreshView();
                Ctx.Toast(Loc.Get("RuleEditor_CheckField"), error: true);
                FocusFirstError();
            }
            else
            {
                Ctx.Toast(Loc.Format("RuleEditor_NotSaved", SettingsText.ErrorText(e)), error: true);
            }
        }
        finally
        {
            _saving = false;
            SetBusy(false);
        }
    }

    private static JsonObject With(JsonObject o, string key, string value)
    {
        var c = (JsonObject)o.DeepClone();
        c[key] = value;
        return c;
    }

    /// <summary>Scrolls to the first error shown and puts the cursor in its field.</summary>
    private void FocusFirstError()
    {
        DispatcherQueue.TryEnqueue(() =>
        {
            var first = Walk(_form).OfType<TextBlock>().FirstOrDefault(t => t.Tag is ErrorMark && t.Visibility == Visibility.Visible);
            if (first is null) return;
            first.StartBringIntoView(new BringIntoViewOptions { VerticalAlignmentRatio = 0.5, AnimationDesired = true });
            if (((ErrorMark)first.Tag).Focus is Control c && c.IsEnabled) c.Focus(FocusState.Programmatic);
        });
    }

    private static IEnumerable<UIElement> Walk(UIElement e)
    {
        yield return e;
        IEnumerable<UIElement> kids = e switch
        {
            Panel p => p.Children,
            Border b when b.Child is not null => [b.Child],
            Expander x when x.Content is UIElement xc => [xc],
            ContentControl cc when cc.Content is UIElement ce => [ce],
            _ => [],
        };
        foreach (var k in kids)
            foreach (var d in Walk(k)) yield return d;
    }

    /// <summary>Marks an error text and the field to focus for it.</summary>
    private sealed record ErrorMark(Control? Focus);

    private static TextBlock ErrLabel(Control? focus, string? id = null)
    {
        var t = FieldError(null, id);
        t.Tag = new ErrorMark(focus);
        return t;
    }

    // ───────────────────────────── the form ──

    private void BuildForm(JsonObject? rule)
    {
        // Name
        var name = new TextBox { Text = _d.Name, PlaceholderText = Loc.Get("RuleEditor_NamePlaceholder"), HorizontalAlignment = HorizontalAlignment.Stretch };
        WithId(name, "rule-name", Loc.Get("RuleEditor_Name"));
        name.TextChanged += (s, e) =>
        {
            _d.Name = name.Text;
            Changed();
        };
        OnEnter(name, () => _ = SaveAsync(false));
        if (rule is null) name.Loaded += (s, e) => name.Focus(FocusState.Programmatic);
        var nameErr = ErrLabel(name, "rule-name-error");
        _refreshers.Add(() => SetError(nameErr, Err("name")));
        var general = Section(_form, null);
        general.Children.Add(Card(Loc.Get("RuleEditor_Name"), null, VStack(4, name, nameErr), stack: true, id: "rule-name-card"));

        // Mode
        var group = "rule-mode-" + Guid.NewGuid().ToString("N");
        var live = new RadioButton { Content = Loc.Get("RuleEditor_Live"), GroupName = group, MinWidth = 0 };
        var test = new RadioButton { Content = Loc.Get("Rules_ModeTest"), GroupName = group, MinWidth = 0 };
        WithId(live, "rule-mode-live");
        WithId(test, "rule-mode-test");
        void PickMode(string m)
        {
            if (_refreshing || _d.Mode == m) return;
            _d.Mode = m;
            _d.ModeTouched = true;
            Changed();
        }
        live.Checked += (s, e) => PickMode("live");
        test.Checked += (s, e) => PickMode("test");
        var modeHint = Caption("");
        var sendTest = Info(null, Loc.Get("RuleEditor_SendTest"), InfoBarSeverity.Informational, id: "rule-mode-callout");
        var sendLive = Info(null, Loc.Get("RuleEditor_SendLive"), InfoBarSeverity.Warning, id: "rule-mode-warning");
        _refreshers.Add(() =>
        {
            live.IsChecked = _d.Mode == "live";
            test.IsChecked = _d.Mode == "test";
            modeHint.Text = _d.Mode == "live" ? Loc.Get("RuleEditor_HintLive") : Loc.Get("RuleEditor_HintTest");
            var sending = RuleModel.HasSendingStep(_d);
            sendTest.Visibility = sending && _d.Mode == "test" ? Visibility.Visible : Visibility.Collapsed;
            sendLive.Visibility = sending && _d.Mode == "live" ? Visibility.Visible : Visibility.Collapsed;
        });
        var radios = HStack(16, live, test);
        AutomationPropertiesName(radios, Loc.Get("RuleEditor_Mode"));
        general.Children.Add(Card(Loc.Get("RuleEditor_Mode"), modeHint, VStack(8, radios, sendTest, sendLive), stack: true, id: "rule-mode-card"));

        // In mailboxes
        general.Children.Add(MailboxesCard());

        // Runs: on new mail, every so often, after sending, or by hand (Quick Step)
        BuildWhenSection();

        // When
        var match = Choice([("all", Loc.Get("RuleEditor_MatchAll")), ("any", Loc.Get("RuleEditor_MatchAny"))], _d.Match, v =>
        {
            _d.Match = v;
            Changed();
        }, Loc.Get("RuleEditor_MatchName"), "rule-match", 180);
        _refreshers.Add(() => match.Visibility = _d.Conditions.Count > 1 ? Visibility.Visible : Visibility.Collapsed);
        BuildConditionSection("conditions", Loc.Get("RuleEditor_When"), match, Loc.Get("RuleEditor_Condition"), Loc.Get("RuleEditor_AddCondition"));
        var manualNote = Caption(Loc.Get("RuleEditor_ManualConditions"));
        manualNote.Margin = new Thickness(1, -16, 0, 0);
        _refreshers.Add(() => manualNote.Visibility = _d.Trigger == "manual" ? Visibility.Visible : Visibility.Collapsed);
        _form.Children.Add(manualNote);

        var anyHint = Caption(Loc.Get("RuleEditor_MatchAny"));
        _refreshers.Add(() => anyHint.Visibility = _d.Exceptions.Count > 0 ? Visibility.Visible : Visibility.Collapsed);
        BuildConditionSection("exceptions", Loc.Get("RuleEditor_ExceptWhen"), anyHint, Loc.Get("RuleEditor_Exception"), Loc.Get("RuleEditor_AddException"));

        // Advanced
        var query = new TextBox { Text = _d.Query, PlaceholderText = "from:@acme.com OR subject:invoice", FontFamily = new FontFamily("Cascadia Mono, Consolas"), HorizontalAlignment = HorizontalAlignment.Stretch, IsSpellCheckEnabled = false };
        WithId(query, "rule-query", Loc.Get("RuleEditor_Search"));
        query.TextChanged += (s, e) =>
        {
            _d.Query = query.Text;
            Changed();
        };
        OnEnter(query, () => _ = SaveAsync(false));
        var queryErr = ErrLabel(query, "rule-query-error");
        _refreshers.Add(() => SetError(queryErr, Err("query")));
        var adv = new Expander
        {
            Header = Loc.Get("RuleEditor_Advanced"),
            IsExpanded = (rule is not null && RuleModel.Str(rule, "query").Trim().Length > 0),
            HorizontalAlignment = HorizontalAlignment.Stretch,
            HorizontalContentAlignment = HorizontalAlignment.Stretch,
            Content = VStack(6, Text(Loc.Get("RuleEditor_Search"), "BodyStrongTextBlockStyle"), query,
                Caption(Loc.Get("RuleEditor_AdvancedHint")), queryErr),
        };
        WithId(adv, "rule-advanced");
        // Opens by itself when the Hub's error is about the search.
        _refreshers.Add(() =>
        {
            if (Err("query") is not null) adv.IsExpanded = true;
        });
        _form.Children.Add(adv);

        // Then
        BuildThenSection();

        // Anything the Hub said that isn't about one field.
        var formErr = Info(Loc.Get("RuleEditor_NotSavedTitle"), "", InfoBarSeverity.Error, id: "rule-form-error");
        _refreshers.Add(() =>
        {
            var m = Err("form");
            formErr.Message = m ?? "";
            formErr.Visibility = m is null ? Visibility.Collapsed : Visibility.Visible;
        });
        _form.Children.Add(formErr);
    }

    private static void AutomationPropertiesName(UIElement e, string name) => Microsoft.UI.Xaml.Automation.AutomationProperties.SetName(e, name);

    private Border MailboxesCard()
    {
        var panel = new StackPanel { Spacing = 2 };
        var all = new CheckBox { Content = Loc.Get("RuleEditor_All") };
        WithId(all, "rule-mailboxes-all", Loc.Get("RuleEditor_AllMailboxes"));
        panel.Children.Add(all);
        var boxes = new List<(string Id, CheckBox Box)>();
        var known = Ctx.State.Mailboxes;
        // A mailbox the rule names that this device doesn't know stays in the rule.
        foreach (var m in known)
        {
            var cb = new CheckBox { Content = HStack(8, Dot(m.Color), new TextBlock { Text = m.Email }) };
            WithId(cb, $"rule-mailbox-{m.Id}", m.Email);
            var id = m.Id;
            cb.Click += (s, e) =>
            {
                if (cb.IsChecked == true)
                {
                    if (!_d.MailboxIds.Contains(id)) _d.MailboxIds.Add(id);
                }
                else
                {
                    _d.MailboxIds.Remove(id);
                }
                Changed();
            };
            boxes.Add((id, cb));
            panel.Children.Add(cb);
        }
        all.Click += (s, e) =>
        {
            _d.MailboxIds.Clear();
            Changed();
        };
        _refreshers.Add(() =>
        {
            all.IsChecked = _d.MailboxIds.Count == 0;
            foreach (var (id, box) in boxes) box.IsChecked = _d.MailboxIds.Contains(id);
        });
        return Card(Loc.Get("RuleEditor_InMailboxes"), null, panel, stack: true, id: "rule-mailboxes-card");
    }

    /// <summary>A section heading with something on its right (the all/any choice), then the cards panel.</summary>
    private StackPanel SectionHead(string title, UIElement? right, string id)
    {
        var outer = new StackPanel { Spacing = 4 };
        var head = new Grid { ColumnSpacing = 12, Margin = new Thickness(1, 0, 0, 4), MinHeight = 32 };
        head.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        head.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        var h = new TextBlock { Text = title, Style = StyleRes("BodyStrongTextBlockStyle"), VerticalAlignment = VerticalAlignment.Center };
        Microsoft.UI.Xaml.Automation.AutomationProperties.SetHeadingLevel(h, Microsoft.UI.Xaml.Automation.Peers.AutomationHeadingLevel.Level2);
        head.Children.Add(h);
        if (right is FrameworkElement fe)
        {
            fe.VerticalAlignment = VerticalAlignment.Center;
            Grid.SetColumn(fe, 1);
            head.Children.Add(fe);
        }
        outer.Children.Add(head);
        var cards = new StackPanel { Spacing = 4 };
        WithId(cards, id);
        outer.Children.Add(cards);
        _form.Children.Add(outer);
        return cards;
    }

    /// <summary>A section-wide problem ("Add at least one step."), in red with an icon.</summary>
    private TextBlock SectionError(string key, string id)
    {
        var t = ErrLabel(null, id);
        _refreshers.Add(() => SetError(t, Err(key) is { } m ? m : null));
        return t;
    }

    /// <summary>A row on a card surface, a little tighter than a settings card.</summary>
    private static Border RowCard(UIElement child)
    {
        var b = CardBorder(child, new Thickness(12, 10, 12, 10));
        b.MinHeight = 0;
        return b;
    }

    private static void MarkInvalid(Border row, bool invalid) =>
        row.BorderBrush = invalid ? Res("SystemFillColorCriticalBrush") : Res("CardStrokeColorDefaultBrush");
}
