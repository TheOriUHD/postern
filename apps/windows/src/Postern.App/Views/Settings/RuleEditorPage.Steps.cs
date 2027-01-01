using System.Text.Json.Nodes;
using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media;
using Postern.Core.Localization;
using Postern.Core.Settings;
using static Postern.App.Views.Settings.SettingsUi;

namespace Postern.App.Views.Settings;

/// <summary>The "Then" list (web: RuleEditor.tsx ThenRow, AddStepMenu, AddressListInput) and "Skip the rules below this one".</summary>
public sealed partial class RuleEditorPage
{
    private StackPanel _thenList = null!;

    private void BuildThenSection()
    {
        var cards = SectionHead(Loc.Get("RuleEditor_Then"), null, "rule-then");
        _thenList = new StackPanel { Spacing = 4 };
        cards.Children.Add(_thenList);

        var menu = new MenuFlyout { Placement = Microsoft.UI.Xaml.Controls.Primitives.FlyoutPlacementMode.BottomEdgeAlignedLeft };
        menu.Opening += (s, e) => FillAddMenu(menu);
        var add = new DropDownButton { Content = HStack(8, Icon(Glyphs.Add, 14), new TextBlock { Text = Loc.Get("RuleEditor_AddStep") }), Flyout = menu, Background = new SolidColorBrush(Microsoft.UI.Colors.Transparent), BorderBrush = new SolidColorBrush(Microsoft.UI.Colors.Transparent) };
        WithId(add, "rule-then-add", Loc.Get("RuleEditor_AddStep"));
        _refreshers.Add(() => add.IsEnabled = _d.Then.Count < 20);
        cards.Children.Add(add);

        var terminalNote = Caption("");
        _refreshers.Add(() =>
        {
            var t = RuleModel.TerminalItem(_d);
            terminalNote.Visibility = t is null ? Visibility.Collapsed : Visibility.Visible;
            if (t is not null) terminalNote.Text = Loc.Format("RuleEditor_Terminal", RuleModel.ThenLabel(t.Type));
        });
        cards.Children.Add(terminalNote);
        cards.Children.Add(SectionError("then", "rule-then-error"));

        var stop = new CheckBox { Content = Loc.Get("RuleEditor_Stop"), IsChecked = _d.StopProcessing, Margin = new Thickness(0, 8, 0, 0) };
        WithId(stop, "rule-stop");
        stop.Click += (s, e) =>
        {
            _d.StopProcessing = stop.IsChecked == true;
            Changed();
        };
        var stopNote = Caption(Loc.Get("RuleEditor_StopNote"));
        _refreshers.Add(() => stopNote.Visibility = _d.StopProcessing && _d.Mode == "test" ? Visibility.Visible : Visibility.Collapsed);
        cards.Children.Add(stop);
        cards.Children.Add(stopNote);

        RebuildThen(null);
    }

    /// <summary>The "Add a step" menu, built when it opens: grouped, steps already there left out, the others greyed with the reason.</summary>
    private void FillAddMenu(MenuFlyout menu)
    {
        menu.Items.Clear();
        var terminal = RuleModel.TerminalItem(_d);
        var first = true;
        foreach (var (label, types) in RuleModel.AddGroups)
        {
            var shown = types.Where(t => RuleModel.CannotAdd(_d, t) != "already" && (t != "color" || Ctx.Has(Postern.Core.State.FlagColors.RowCapability))).ToList();
            if (shown.Count == 0) continue;
            if (!first) menu.Items.Add(new MenuFlyoutSeparator());
            first = false;
            var head = new MenuFlyoutItem { Text = label, IsEnabled = false, FontWeight = FontWeights.SemiBold, FontSize = 12 };
            menu.Items.Add(head);
            foreach (var type in shown)
            {
                var why = RuleModel.CannotAdd(_d, type);
                var item = new MenuFlyoutItem { Text = RuleModel.ThenLabel(type), IsEnabled = why is null };
                if (why == "terminal" && terminal is not null) item.KeyboardAcceleratorTextOverride = Loc.Get("RuleEditor_OnlyOne");
                else if (why == "conflict") item.KeyboardAcceleratorTextOverride = Loc.Get("RuleEditor_Conflicts");
                if (RuleModel.SendingSteps.Contains(type)) item.Icon = new FontIcon { Glyph = Glyphs.Send };
                WithId(item, $"rule-then-add-{type}");
                var t = type;
                item.Click += (s, e) => AddStep(t);
                menu.Items.Add(item);
            }
        }
    }

    private void AddStep(string type)
    {
        var tags = Ctx.State.Tags;
        var a = RuleModel.DefaultAction(type, tags.Count == 1 ? tags[0].Id : null);
        RuleModel.AddAction(_d, a);
        RebuildThen(_d.Then[^1].Key);
        Changed();
    }

    private void RebuildThen(string? focusKey)
    {
        _thenList.Children.Clear();
        _rowRefreshers["then"].Clear();
        Control? focus = null;
        for (var i = 0; i < _d.Then.Count; i++)
        {
            var (row, first) = ThenRow(_d.Then[i], i);
            _thenList.Children.Add(row);
            if (_d.Then[i].Key == focusKey) focus = first;
        }
        _thenList.Visibility = _d.Then.Count > 0 ? Visibility.Visible : Visibility.Collapsed;
        if (!_refreshing) foreach (var r in _rowRefreshers["then"]) r();
        if (focus is not null) DispatcherQueue.TryEnqueue(() => focus.Focus(FocusState.Programmatic));
    }

    private void MoveStep(int index, int by)
    {
        var item = _d.Then[index];
        _d.Then.RemoveAt(index);
        _d.Then.Insert(index + by, item);
        RebuildThen(null);
        Changed();
    }

    private (Border Row, Control First) ThenRow(ThenItem item, int index)
    {
        var a = item.A;
        var type = item.Type;
        var p = $"then.{item.Key}";
        var idp = $"rule-then-{index}";
        var count = _d.Then.Count;
        var label = RuleModel.ThenLabel(type);

        var up = IconButton(Glyphs.ChevronUp, Loc.Get("Rules_MoveUp"), () => MoveStep(index, -1), $"{idp}-up");
        up.IsEnabled = index > 0;
        var down = IconButton(Glyphs.ChevronDown, Loc.Get("Rules_MoveDown"), () => MoveStep(index, 1), $"{idp}-down");
        down.IsEnabled = index < count - 1;
        var remove = IconButton(Glyphs.Cancel, Loc.Get("RuleEditor_Remove"), () =>
        {
            _d.Then.Remove(item);
            RebuildThen(null);
            Changed();
        }, $"{idp}-remove");
        WithId(remove, $"{idp}-remove", Loc.Format("RuleEditor_RemoveStep", label));
        var tools = HStack(0, up, down, remove);
        tools.VerticalAlignment = VerticalAlignment.Top;

        var name = HStack(8, Strong(label), RuleModel.IsSending(a) ? Badge(Loc.Get("RuleEditor_SendsMail"), Tone.Accent) : null);
        name.VerticalAlignment = VerticalAlignment.Center;
        name.MinWidth = 140;

        UIElement? controls = null;
        var extra = new StackPanel { Spacing = 8 };
        var fields = new List<(string Field, Control Box)>();

        switch (type)
        {
            case "move":
            case "copy":
            {
                var options = new List<(string, string)> { ("", Loc.Get("RuleEditor_PickFolder")) };
                foreach (var m in Ctx.State.Mailboxes)
                    foreach (var f in Ctx.State.FoldersOf(m.Id).Where(f => f.Role is "custom" or "archive"))
                        options.Add((f.Id, $"{m.Email.Split('@')[0]} / {f.ShownPath}"));
                var current = RuleModel.Str(a, "folderId");
                if (current.Length > 0 && options.All(o => o.Item1 != current)) options.Add((current, Loc.Get("RuleEditor_UnknownFolder")));
                var c = Choice(options, current, v =>
                {
                    item.A["folderId"] = v;
                    Changed();
                }, Loc.Get("RuleEditor_Folder"), $"{idp}-folder", 220);
                c.HorizontalAlignment = HorizontalAlignment.Stretch;
                controls = c;
                fields.Add(("folderId", c));
                break;
            }
            case "addTag":
            {
                var options = new List<(string, string)> { ("", Loc.Get("RuleEditor_PickTag")) };
                options.AddRange(Ctx.State.Tags.Select(t => (t.Id, t.Name)));
                var current = RuleModel.Str(a, "tagId");
                if (current.Length > 0 && options.All(o => o.Item1 != current)) options.Add((current, Loc.Get("RuleEditor_UnknownTag")));
                var c = Choice(options, current, v =>
                {
                    item.A["tagId"] = v;
                    Changed();
                }, Loc.Get("RuleEditor_Tag"), $"{idp}-tag", 220);
                c.HorizontalAlignment = HorizontalAlignment.Stretch;
                controls = c;
                fields.Add(("tagId", c));
                break;
            }
            case "color":
                controls = Stretch(ColorChoice(item, $"{idp}-color"));
                break;
            case "category":
                controls = Stretch(Choice([("people", Loc.Get("RuleEditor_CatPeople")), ("notifications", Loc.Get("RuleEditor_CatNotifications")), ("newsletters", Loc.Get("RuleEditor_CatNewsletters"))], RuleModel.Str(a, "category"), v =>
                {
                    item.A["category"] = v;
                    Changed();
                }, Loc.Get("RuleEditor_InboxTab"), $"{idp}-category", 220));
                break;
            case "notify":
                controls = Stretch(Choice([("always", Loc.Get("RuleEditor_Always")), ("never", Loc.Get("RuleEditor_Never"))], RuleModel.Str(a, "notify"), v =>
                {
                    item.A["notify"] = v;
                    Changed();
                }, Loc.Get("RuleEditor_NotifyMe"), $"{idp}-notify", 220));
                break;
            case "delete":
            {
                var permanent = new CheckBox { Content = Loc.Get("RuleEditor_Permanent"), IsChecked = RuleModel.Bool(a, "permanent", false) };
                WithId(permanent, $"{idp}-permanent");
                var keep = Caption(Loc.Plural("RuleEditor_KeepCopy", _retentionDays));
                keep.Margin = new Thickness(28, -6, 0, 0);
                void Show() => keep.Visibility = permanent.IsChecked == true ? Visibility.Visible : Visibility.Collapsed;
                permanent.Click += (s, e) =>
                {
                    item.A = permanent.IsChecked == true ? new JsonObject { ["type"] = "delete", ["permanent"] = true } : new JsonObject { ["type"] = "delete" };
                    Show();
                    Changed();
                };
                Show();
                extra.Children.Add(permanent);
                extra.Children.Add(keep);
                break;
            }
            case "redirect":
            {
                var to = AddressList(item, Loc.Get("RuleEditor_RedirectTo"), $"{idp}-to");
                controls = to;
                fields.Add(("to", to));
                var fromHint = Caption("");
                void ShowFromHint() => fromHint.Text = Loc.Get(RuleModel.Str(item.A, "from") == "original" ? "RuleEditor_FromOriginalHint" : "RuleEditor_FromMailboxHint");
                var from = RulePagesKit.Segmented(
                    [("mailbox", Loc.Get("RuleEditor_FromMailbox")), ("original", Loc.Get("RuleEditor_FromOriginal"))],
                    RuleModel.Str(a, "from") == "original" ? "original" : "mailbox", v =>
                    {
                        if (v == "original") item.A["from"] = "original";
                        else item.A.Remove("from");
                        ShowFromHint();
                        Changed();
                    }, Loc.Get("RuleEditor_SendFrom"), $"{idp}-from", out _);
                from.Margin = new Thickness(-8, 0, 0, 0);
                ShowFromHint();
                extra.Children.Add(VStack(4, Caption(Loc.Get("RuleEditor_SendFrom")), from, fromHint));
                var prefix = new TextBox { Text = RuleModel.Str(a, "subjectPrefix"), PlaceholderText = Loc.Get("RuleEditor_Nothing"), Width = 200, HorizontalAlignment = HorizontalAlignment.Left };
                WithId(prefix, $"{idp}-prefix", Loc.Get("RuleEditor_Prefix"));
                prefix.TextChanged += (s, e) =>
                {
                    item.A["subjectPrefix"] = prefix.Text;
                    Changed();
                };
                extra.Children.Add(VStack(4, Caption(Loc.Get("RuleEditor_Prefix")), prefix));
                fields.Add(("subjectPrefix", prefix));
                break;
            }
            case "forward":
            {
                var to = AddressList(item, Loc.Get("RuleEditor_ForwardTo"), $"{idp}-to");
                controls = to;
                fields.Add(("to", to));
                var comment = new TextBox { Text = RuleModel.Str(a, "comment"), PlaceholderText = Loc.Get("RuleEditor_NoteOptional"), AcceptsReturn = true, TextWrapping = TextWrapping.Wrap, MinHeight = 56, HorizontalAlignment = HorizontalAlignment.Stretch };
                WithId(comment, $"{idp}-comment", Loc.Get("RuleEditor_Note"));
                comment.TextChanged += (s, e) =>
                {
                    item.A["comment"] = comment.Text;
                    Changed();
                };
                extra.Children.Add(comment);
                fields.Add(("comment", comment));
                extra.Children.Add(Check(item, "asAttachment", false, Loc.Get("RuleEditor_AsAttachment"), $"{idp}-attachment"));
                extra.Children.Add(Check(item, "keepSentCopy", true, Loc.Get("RuleEditor_KeepSent"), $"{idp}-keep-sent"));
                break;
            }
            case "reply":
            {
                var text = new TextBox { Text = RuleModel.Str(a, "text"), PlaceholderText = Loc.Get("RuleEditor_ReplyPlaceholder"), AcceptsReturn = true, TextWrapping = TextWrapping.Wrap, MinHeight = 76, HorizontalAlignment = HorizontalAlignment.Stretch };
                WithId(text, $"{idp}-text", Loc.Get("RuleEditor_ReplyText"));
                text.TextChanged += (s, e) =>
                {
                    item.A["text"] = text.Text;
                    Changed();
                };
                extra.Children.Add(text);
                fields.Add(("text", text));
                extra.Children.Add(Caption(Loc.Get("RuleEditor_ReplyNote")));
                extra.Children.Add(Check(item, "keepSentCopy", true, Loc.Get("RuleEditor_KeepSent"), $"{idp}-keep-sent"));
                break;
            }
            case "webhook":
            {
                var url = new TextBox { Text = RuleModel.Str(a, "url"), PlaceholderText = "https://example.com/hook", FontFamily = new FontFamily("Cascadia Mono, Consolas"), IsSpellCheckEnabled = false, HorizontalAlignment = HorizontalAlignment.Stretch, InputScope = Scope(Microsoft.UI.Xaml.Input.InputScopeNameValue.Url) };
                WithId(url, $"{idp}-url", Loc.Get("RuleEditor_WebAddress"));
                url.TextChanged += (s, e) =>
                {
                    item.A["url"] = url.Text;
                    Changed();
                };
                controls = url;
                fields.Add(("url", url));
                extra.Children.Add(Caption(Loc.Get("RuleEditor_WebhookNote")));
                break;
            }
            case "notifyMessage":
            {
                var msg = new TextBox { Text = RuleModel.Str(a, "message"), PlaceholderText = Loc.Get("RuleEditor_SameAsNew"), HorizontalAlignment = HorizontalAlignment.Stretch };
                WithId(msg, $"{idp}-message", Loc.Get("RuleEditor_NotifText"));
                msg.TextChanged += (s, e) =>
                {
                    item.A["message"] = msg.Text;
                    Changed();
                };
                controls = msg;
                fields.Add(("message", msg));
                extra.Children.Add(Check(item, "alertChannels", false, Loc.Get("RuleEditor_AlsoChannels"), $"{idp}-alert-channels"));
                break;
            }
        }

        if (controls is null && extra.Children.Count == 0 && RuleModel.ThenHint(type) is { } hint)
        {
            var h = Caption(hint);
            h.VerticalAlignment = VerticalAlignment.Center;
            controls = h;
        }

        var line = new Grid { ColumnSpacing = 12 };
        line.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        line.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        line.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        line.Children.Add(name);
        if (controls is FrameworkElement fc)
        {
            Grid.SetColumn(fc, 1);
            fc.VerticalAlignment = VerticalAlignment.Center;
            line.Children.Add(fc);
        }
        Grid.SetColumn(tools, 2);
        line.Children.Add(tools);

        var body = new StackPanel { Spacing = 8 };
        body.Children.Add(line);
        if (extra.Children.Count > 0) body.Children.Add(extra);
        Control focusFor = fields.Count > 0 ? fields[0].Box : remove;
        var err = ErrLabel(focusFor, $"{idp}-error");
        // Steps that don't run with this trigger (every so often, after sending) say so.
        var notRun = Caption("");
        notRun.Foreground = Res("SystemFillColorCautionBrush");
        body.Children.Add(notRun);
        body.Children.Add(err);
        var row = RowCard(body);
        WithId(row, idp, label);
        _rowRefreshers["then"].Add(() =>
        {
            var note = RuleModel.NotRunNote(_d.Trigger, item.A);
            notRun.Text = note ?? "";
            notRun.Visibility = note is null ? Visibility.Collapsed : Visibility.Visible;
            var rowErr = RuleModel.ErrorAt(_errors, p);
            SetError(err, rowErr);
            var f = fields.FirstOrDefault(x => _errors.ContainsKey($"{p}.{x.Field}")).Box ?? focusFor;
            err.Tag = new ErrorMark(f);
            MarkInvalid(row, rowErr is not null);
        });
        return (row, fields.Count > 0 ? fields[0].Box : remove);
    }

    /// <summary>The seven row colours, each with its swatch and name.</summary>
    private ComboBox ColorChoice(ThenItem item, string id)
    {
        var c = new ComboBox { Width = 220 };
        for (var i = 0; i < Postern.Core.State.FlagColors.Hex.Length; i++)
        {
            var name = Postern.Core.State.FlagColors.Name(i);
            var row = HStack(8, new Microsoft.UI.Xaml.Shapes.Ellipse { Width = 12, Height = 12, Fill = Ui.Brush(Postern.Core.State.FlagColors.Hex[i]), VerticalAlignment = VerticalAlignment.Center },
                new TextBlock { Text = name });
            var option = new ComboBoxItem { Content = row, Tag = i };
            Microsoft.UI.Xaml.Automation.AutomationProperties.SetName(option, name);
            c.Items.Add(option);
        }
        c.SelectedIndex = RuleModel.ColorOf(item.A);
        WithId(c, id, Loc.Get("RuleThen_color"));
        c.SelectionChanged += (s, e) =>
        {
            if (c.SelectedIndex < 0) return;
            item.A["color"] = c.SelectedIndex;
            Changed();
        };
        return c;
    }

    private static ComboBox Stretch(ComboBox c)
    {
        c.HorizontalAlignment = HorizontalAlignment.Stretch;
        return c;
    }

    private static Microsoft.UI.Xaml.Input.InputScope Scope(Microsoft.UI.Xaml.Input.InputScopeNameValue v)
    {
        var s = new Microsoft.UI.Xaml.Input.InputScope();
        s.Names.Add(new Microsoft.UI.Xaml.Input.InputScopeName(v));
        return s;
    }

    /// <summary>A yes/no field of a step; <paramref name="fallback"/> is what a missing field means (keepSentCopy: true).</summary>
    private CheckBox Check(ThenItem item, string key, bool fallback, string text, string id)
    {
        var cb = new CheckBox { Content = text, IsChecked = RuleModel.Bool(item.A, key, fallback) };
        WithId(cb, id);
        cb.Click += (s, e) =>
        {
            item.A[key] = cb.IsChecked == true;
            Changed();
        };
        return cb;
    }

    /// <summary>Addresses typed as one line, separated by commas (web: AddressListInput).</summary>
    private TextBox AddressList(ThenItem item, string label, string id)
    {
        var tb = new TextBox
        {
            Text = string.Join(", ", RuleModel.StrList(item.A["to"]).Where(x => x.Length > 0)),
            PlaceholderText = "name@example.com, other@example.com",
            IsSpellCheckEnabled = false,
            HorizontalAlignment = HorizontalAlignment.Stretch,
            InputScope = Scope(Microsoft.UI.Xaml.Input.InputScopeNameValue.EmailNameOrAddress),
        };
        WithId(tb, id, label);
        tb.TextChanged += (s, e) =>
        {
            var parts = System.Text.RegularExpressions.Regex.Split(tb.Text, @"[,;\s]+").Where(x => x.Length > 0);
            item.A["to"] = new JsonArray([.. parts.Select(x => (JsonNode)x)]);
            Changed();
        };
        return tb;
    }
}
