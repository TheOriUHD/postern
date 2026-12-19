using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Controls.Primitives;
using Microsoft.UI.Xaml.Media;
using Postern.Core.Localization;
using Postern.Core.Settings;
using static Postern.App.Views.Settings.SettingsUi;

namespace Postern.App.Views.Settings;

/// <summary>The "When" and "Except when" lists (web: RuleEditor.tsx ConditionList / ConditionRow).</summary>
public sealed partial class RuleEditorPage
{
    private readonly Dictionary<string, StackPanel> _conditionLists = [];

    private List<ConditionItem> ListOf(string path) => path == "conditions" ? _d.Conditions : _d.Exceptions;

    private void BuildConditionSection(string path, string title, UIElement right, string rowLabel, string addLabel)
    {
        var cards = SectionHead(title, right, $"rule-{path}");
        var list = new StackPanel { Spacing = 4 };
        _conditionLists[path] = list;
        cards.Children.Add(list);
        var add = Button(addLabel, () =>
        {
            var item = new ConditionItem(RuleModel.NewKey(), RuleModel.DefaultCondition("address", _d.Trigger));
            ListOf(path).Add(item);
            RebuildConditions(path, rowLabel, item.Key);
            Changed();
        }, ButtonKind.Subtle, Glyphs.Add, $"rule-{path}-add");
        add.HorizontalAlignment = HorizontalAlignment.Left;
        _refreshers.Add(() => add.IsEnabled = ListOf(path).Count < 20);
        cards.Children.Add(add);
        cards.Children.Add(SectionError(path, $"rule-{path}-error"));
        RebuildConditions(path, rowLabel, null);
    }

    /// <summary>Builds the rows again (after adding, removing, or changing a row's kind); focuses the row <paramref name="focusKey"/>.</summary>
    private void RebuildConditions(string path, string rowLabel, string? focusKey)
    {
        var list = _conditionLists[path];
        list.Children.Clear();
        _rowRefreshers[path].Clear();
        var items = ListOf(path);
        Control? focus = null;
        for (var i = 0; i < items.Count; i++)
        {
            var (row, first) = ConditionRow(path, items[i], i, rowLabel);
            list.Children.Add(row);
            if (items[i].Key == focusKey) focus = first;
        }
        list.Visibility = items.Count > 0 ? Visibility.Visible : Visibility.Collapsed;
        if (!_refreshing) foreach (var r in _rowRefreshers[path]) r();
        if (focus is not null) DispatcherQueue.TryEnqueue(() => focus.Focus(FocusState.Programmatic));
    }

    private static string S(JsonObject c, string key) => RuleModel.Str(c, key);

    private static readonly FontFamily MonoFont = new("Cascadia Mono, Consolas");

    private (Border Row, Control First) ConditionRow(string path, ConditionItem item, int index, string rowLabel)
    {
        var p = $"{path}.{item.Key}";
        var idp = $"rule-{path}-{index}";
        var c = item.C;
        var kindName = S(c, "kind");

        var kind = Choice([.. RuleModel.ConditionKinds.Select(k => (k, RuleModel.ConditionLabel(k)))], kindName, k =>
        {
            item.C = RuleModel.DefaultCondition(k, _d.Trigger);
            RebuildConditions(path, rowLabel, item.Key);
            Changed();
        }, rowLabel, $"{idp}-kind", 150);

        var remove = IconButton(Glyphs.Cancel, Loc.Get("RuleEditor_Remove"), () =>
        {
            ListOf(path).Remove(item);
            RebuildConditions(path, rowLabel, null);
            Changed();
        }, $"{idp}-remove");
        WithId(remove, $"{idp}-remove", Loc.Get("RuleEditor_RemoveCondition"));

        // Line one: kind, the choices, remove. Line two (when there is one): what to look for.
        var line = new Grid { ColumnSpacing = 8 };
        line.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        line.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        var choices = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 8 };
        choices.Children.Add(kind);
        line.Children.Add(choices);
        Grid.SetColumn(remove, 1);
        remove.VerticalAlignment = VerticalAlignment.Top;
        line.Children.Add(remove);

        var body = new StackPanel { Spacing = 8 };
        body.Children.Add(line);
        Control? valueField = null;
        var fieldErrorKeys = new List<(string Field, Control Box)>();

        switch (kindName)
        {
            case "address":
            case "text":
            {
                var isAddress = kindName == "address";
                var parts = isAddress ? RuleModel.AddressParts : RuleModel.TextParts;
                var ops = isAddress ? RuleModel.AddressOps : RuleModel.TextOps;
                var value = new TextBox { Text = S(c, "value"), HorizontalAlignment = HorizontalAlignment.Stretch, IsSpellCheckEnabled = !isAddress };
                WithId(value, $"{idp}-value", isAddress ? Loc.Get("RuleEditor_AddressToFind") : Loc.Get("RuleEditor_TextToFind"));
                void Look()
                {
                    var op = S(item.C, "op");
                    value.FontFamily = op == "regex" ? MonoFont : (FontFamily)Application.Current.Resources["ContentControlThemeFontFamily"];
                    value.PlaceholderText = isAddress
                        ? op == "domain" ? "acme.com" : op == "regex" ? "^billing@" : Loc.Get("RuleEditor_PhName")
                        : op == "regex" ? Loc.Get("RuleEditor_PhRegexText") : Loc.Get("RuleEditor_PhText");
                }
                choices.Children.Add(Choice([.. parts], S(c, "part"), v =>
                {
                    item.C["part"] = v;
                    Changed();
                }, isAddress ? Loc.Get("RuleEditor_WhichAddress") : Loc.Get("RuleEditor_WhichText"), $"{idp}-part", 120));
                choices.Children.Add(Choice([.. ops], S(c, "op"), v =>
                {
                    item.C["op"] = v;
                    Look();
                    Changed();
                }, Loc.Get("RuleEditor_HowCompare"), $"{idp}-op", 150));
                value.TextChanged += (s, e) =>
                {
                    item.C["value"] = value.Text;
                    Changed();
                };
                Look();
                body.Children.Add(value);
                valueField = value;
                fieldErrorKeys.Add(("value", value));
                break;
            }
            case "header":
            {
                var name = new AutoSuggestBox { Text = S(c, "name"), PlaceholderText = "List-Id", Width = 200, FontFamily = MonoFont };
                WithId(name, $"{idp}-name", Loc.Get("RuleEditor_HeaderName"));
                name.TextChanged += (s, e) =>
                {
                    if (e.Reason == AutoSuggestionBoxTextChangeReason.UserInput)
                    {
                        var typed = name.Text.Trim();
                        name.ItemsSource = RuleModel.HeaderSuggestions.Where(h => typed.Length == 0 || h.Contains(typed, StringComparison.OrdinalIgnoreCase)).ToList();
                    }
                    if (S(item.C, "name") == name.Text) return;
                    item.C["name"] = name.Text;
                    Changed();
                };
                name.GotFocus += (s, e) =>
                {
                    if (name.Text.Trim().Length == 0)
                    {
                        name.ItemsSource = RuleModel.HeaderSuggestions.ToList();
                        name.IsSuggestionListOpen = true;
                    }
                };
                name.SuggestionChosen += (s, e) => name.Text = e.SelectedItem?.ToString() ?? name.Text;
                var value = new TextBox { Text = S(c, "value"), HorizontalAlignment = HorizontalAlignment.Stretch, IsSpellCheckEnabled = false };
                WithId(value, $"{idp}-value", Loc.Get("RuleEditor_HeaderValue"));
                void Look()
                {
                    var op = S(item.C, "op");
                    value.Visibility = op is "exists" or "not_exists" ? Visibility.Collapsed : Visibility.Visible;
                    value.FontFamily = op == "regex" ? MonoFont : (FontFamily)Application.Current.Resources["ContentControlThemeFontFamily"];
                }
                choices.Children.Add(name);
                choices.Children.Add(Choice([.. RuleModel.HeaderOps], S(c, "op"), v =>
                {
                    if (v is "exists" or "not_exists")
                    {
                        item.C = new JsonObject { ["kind"] = "header", ["name"] = S(item.C, "name"), ["op"] = v };
                    }
                    else
                    {
                        item.C["op"] = v;
                        item.C["value"] = value.Text;
                    }
                    Look();
                    Changed();
                }, Loc.Get("RuleEditor_HowCompare"), $"{idp}-op", 150));
                value.TextChanged += (s, e) =>
                {
                    if (S(item.C, "op") is "exists" or "not_exists") return;
                    item.C["value"] = value.Text;
                    Changed();
                };
                Look();
                body.Children.Add(value);
                fieldErrorKeys.Add(("name", name));
                fieldErrorKeys.Add(("value", value));
                break;
            }
            case "has_attachments":
            case "is_reply":
            case "is_automated":
            {
                var (yes, no) = RuleModel.YesNoWords(kindName);
                choices.Children.Add(Choice([("yes", yes), ("no", no)], RuleModel.Bool(c, "value", true) ? "yes" : "no", v =>
                {
                    item.C["value"] = v == "yes";
                    Changed();
                }, RuleModel.ConditionLabel(kindName), $"{idp}-value", 220));
                break;
            }
            case "size":
            {
                choices.Children.Add(Choice([("gt", Loc.Get("RuleEditor_Larger")), ("lt", Loc.Get("RuleEditor_Smaller"))], S(c, "op"), v =>
                {
                    item.C["op"] = v;
                    Changed();
                }, Loc.Get("RuleEditor_LargerOrSmaller"), $"{idp}-op", 140));
                var kb = new NumberBox
                {
                    Minimum = 1,
                    Maximum = 1_000_000,
                    Value = RuleModel.Num(c["kb"]) ?? double.NaN,
                    Width = 130,
                    SpinButtonPlacementMode = NumberBoxSpinButtonPlacementMode.Compact,
                    SmallChange = 100,
                };
                WithId(kb, $"{idp}-kb", Loc.Get("RuleEditor_SizeKb"));
                kb.ValueChanged += (s, e) =>
                {
                    var v = e.NewValue;
                    item.C["kb"] = double.IsFinite(v) ? (v == Math.Floor(v) ? JsonValue.Create((long)v) : JsonValue.Create(v)) : null;
                    Changed();
                };
                var unit = Caption("KB");
                unit.VerticalAlignment = VerticalAlignment.Center;
                choices.Children.Add(kb);
                choices.Children.Add(unit);
                fieldErrorKeys.Add(("kb", kb));
                break;
            }
            case "age":
            {
                choices.Children.Add(Choice([("older", Loc.Get("RuleEditor_OlderThan")), ("newer", Loc.Get("RuleEditor_NewerThan"))], S(c, "op"), v =>
                {
                    item.C["op"] = v;
                    Changed();
                }, Loc.Get("RuleEditor_OlderOrNewer"), $"{idp}-op", 150));
                var count = new NumberBox
                {
                    Minimum = 1,
                    Maximum = 1000,
                    Value = RuleModel.Num(c["count"]) ?? double.NaN,
                    Width = 110,
                    SpinButtonPlacementMode = NumberBoxSpinButtonPlacementMode.Compact,
                    SmallChange = 1,
                };
                WithId(count, $"{idp}-count", Loc.Get("RuleEditor_AgeCount"));
                count.ValueChanged += (s, e) =>
                {
                    var v = e.NewValue;
                    item.C["count"] = double.IsFinite(v) ? JsonValue.Create((long)Math.Round(v)) : null;
                    Changed();
                };
                choices.Children.Add(count);
                choices.Children.Add(Choice([.. RuleModel.AgeUnits.Select(u => (u, RuleModel.AgeUnitLabel(u)))], S(c, "unit") is { Length: > 0 } un ? un : "days", v =>
                {
                    item.C["unit"] = v;
                    Changed();
                }, Loc.Get("RuleEditor_AgeUnit"), $"{idp}-unit", 120));
                fieldErrorKeys.Add(("count", count));
                fieldErrorKeys.Add(("op", count));
                break;
            }
            case "date_range":
            {
                var from = DateBox(item, "from", $"{idp}-from", Loc.Get("RuleEditor_DateFrom"));
                var to = DateBox(item, "to", $"{idp}-to", Loc.Get("RuleEditor_DateTo"));
                var fromWord = Caption(Loc.Get("RuleEditor_DateFromWord"));
                fromWord.VerticalAlignment = VerticalAlignment.Center;
                var toWord = Caption(Loc.Get("RuleEditor_DateToWord"));
                toWord.VerticalAlignment = VerticalAlignment.Center;
                body.Children.Add(HStack(8, fromWord, from, toWord, to));
                fieldErrorKeys.Add(("from", from));
                fieldErrorKeys.Add(("to", to));
                break;
            }
            case "received_time":
            {
                var days = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 4 };
                AutomationPropertiesName(days, Loc.Get("RuleEditor_Days"));
                for (var d = 0; d < 7; d++)
                {
                    var day = d;
                    var on = RuleModel.IntList(item.C["days"]).Contains(day);
                    var chip = new ToggleButton { Content = RuleModel.Weekdays[day], IsChecked = on, MinWidth = 48, Padding = new Thickness(8, 4, 8, 5) };
                    WithId(chip, $"{idp}-day-{day}", RuleModel.Weekdays[day]);
                    chip.Click += (s, e) =>
                    {
                        var list = RuleModel.IntList(item.C["days"]);
                        if (chip.IsChecked == true) { if (!list.Contains(day)) list.Add(day); }
                        else list.Remove(day);
                        item.C["days"] = new JsonArray([.. list.Select(x => (JsonNode)x)]);
                        Changed();
                    };
                    days.Children.Add(chip);
                }
                var from = TimeBox(item, "from", $"{idp}-from", Loc.Get("RuleEditor_TimeFrom"));
                var to = TimeBox(item, "to", $"{idp}-to", Loc.Get("RuleEditor_TimeTo"));
                var fromWord = Caption(Loc.Get("RuleEditor_WordFrom"));
                fromWord.VerticalAlignment = VerticalAlignment.Center;
                var toWord = Caption(Loc.Get("RuleEditor_WordTo"));
                toWord.VerticalAlignment = VerticalAlignment.Center;
                body.Children.Add(days);
                body.Children.Add(HStack(8, fromWord, from, toWord, to));
                fieldErrorKeys.Add(("days", (Control)days.Children[0]));
                fieldErrorKeys.Add(("from", from));
                fieldErrorKeys.Add(("to", to));
                break;
            }
        }

        var slow = Caption(Loc.Get("RuleEditor_NeedsBody"));
        var midnight = Caption(Loc.Get("RuleEditor_Midnight"));
        var focusFor = fieldErrorKeys.Count > 0 ? fieldErrorKeys[0].Box : kind;
        var err = ErrLabel(focusFor, $"{idp}-error");
        body.Children.Add(slow);
        body.Children.Add(midnight);
        body.Children.Add(err);
        var row = RowCard(body);
        WithId(row, idp);
        _rowRefreshers[path].Add(() =>
        {
            var rowErr = RuleModel.ErrorAt(_errors, p);
            SetError(err, rowErr);
            // Focus goes to the field the error is about.
            var f = fieldErrorKeys.FirstOrDefault(x => _errors.ContainsKey($"{p}.{x.Field}")).Box ?? focusFor;
            err.Tag = new ErrorMark(f);
            MarkInvalid(row, rowErr is not null);
            slow.Visibility = rowErr is null && RuleModel.NeedsBody(item.C) ? Visibility.Visible : Visibility.Collapsed;
            midnight.Visibility = rowErr is null && S(item.C, "kind") == "received_time" && string.CompareOrdinal(S(item.C, "to"), S(item.C, "from")) < 0 ? Visibility.Visible : Visibility.Collapsed;
        });
        return (row, kind);
    }

    /// <summary>A day ("2026-05-01") as the rule stores it; cleared, the key goes.</summary>
    private CalendarDatePicker DateBox(ConditionItem item, string key, string id, string name)
    {
        var dp = new CalendarDatePicker { PlaceholderText = Loc.Get("RuleEditor_AnyDay"), MinWidth = 140, IsTodayHighlighted = true };
        if (DateOnly.TryParseExact(S(item.C, key), "yyyy-MM-dd", System.Globalization.CultureInfo.InvariantCulture, System.Globalization.DateTimeStyles.None, out var d))
            dp.Date = new DateTimeOffset(d.ToDateTime(TimeOnly.MinValue));
        WithId(dp, id, name);
        dp.DateChanged += (s, e) =>
        {
            if (e.NewDate is { } v) item.C[key] = v.ToString("yyyy-MM-dd", System.Globalization.CultureInfo.InvariantCulture);
            else item.C.Remove(key);
            Changed();
        };
        return dp;
    }

    /// <summary>A 24-hour time ("18:00") as the rule stores it.</summary>
    private TimePicker TimeBox(ConditionItem item, string key, string id, string name)
    {
        var tp = new TimePicker { ClockIdentifier = "24HourClock", MinuteIncrement = 1, MinWidth = 0 };
        if (TimeSpan.TryParseExact(S(item.C, key), @"hh\:mm", System.Globalization.CultureInfo.InvariantCulture, out var t)) tp.SelectedTime = t;
        else tp.SelectedTime = null;
        WithId(tp, id, name);
        tp.SelectedTimeChanged += (s, e) =>
        {
            item.C[key] = e.NewTime is { } v ? $"{v.Hours:00}:{v.Minutes:00}" : "";
            Changed();
        };
        return tp;
    }
}
