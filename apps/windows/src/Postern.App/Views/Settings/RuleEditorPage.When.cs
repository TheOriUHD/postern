using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media;
using Postern.Core.Localization;
using Postern.Core.Settings;
using static Postern.App.Views.Settings.SettingsUi;

namespace Postern.App.Views.Settings;

/// <summary>
/// "Runs" at the top of the rule editor: when mail arrives, every so often over chosen folders,
/// after sending, or only when run by hand, with the Quick Step options (toolbar button, icon,
/// Ctrl+Shift+1–9) for the last one.
/// </summary>
public sealed partial class RuleEditorPage
{
    /// <summary>Segoe Fluent glyphs for packages/protocol QUICK_STEP_ICONS.</summary>
    public static string QuickStepGlyph(string? icon) => icon switch
    {
        "archive" => Glyphs.Of(0xE7B8),
        "folder" => Glyphs.Of(0xE8B7),
        "tag" => Glyphs.Of(0xE8EC),
        "flag" => Glyphs.Of(0xE7C1),
        "read" => Glyphs.Of(0xE8C3),
        "unread" => Glyphs.Of(0xE715),
        "trash" => Glyphs.Of(0xE74D),
        "forward" => Glyphs.Of(0xE72A),
        "reply" => Glyphs.Of(0xE8CA),
        "check" => Glyphs.Of(0xE73E),
        "star" => Glyphs.Of(0xE734),
        "person" => Glyphs.Of(0xE77B),
        "clock" => Glyphs.Of(0xE823),
        _ => Glyphs.Of(0xE945),
    };

    public static string QuickStepIconName(string icon) => icon switch
    {
        "archive" => Loc.Get("QuickIcon_archive"),
        "folder" => Loc.Get("QuickIcon_folder"),
        "tag" => Loc.Get("QuickIcon_tag"),
        "flag" => Loc.Get("QuickIcon_flag"),
        "read" => Loc.Get("QuickIcon_read"),
        "unread" => Loc.Get("QuickIcon_unread"),
        "trash" => Loc.Get("QuickIcon_trash"),
        "forward" => Loc.Get("QuickIcon_forward"),
        "reply" => Loc.Get("QuickIcon_reply"),
        "check" => Loc.Get("QuickIcon_check"),
        "star" => Loc.Get("QuickIcon_star"),
        "person" => Loc.Get("QuickIcon_person"),
        "clock" => Loc.Get("QuickIcon_clock"),
        _ => Loc.Get("QuickIcon_bolt"),
    };

    private void BuildWhenSection()
    {
        var sec = Section(_form, Loc.Get("RuleEditor_Runs"), id: "rule-runs");

        // When it runs
        var group = "rule-trigger-" + Guid.NewGuid().ToString("N");
        var radios = new StackPanel { Spacing = 2 };
        AutomationProperties.SetName(radios, Loc.Get("RuleEditor_Runs"));
        var buttons = new Dictionary<string, RadioButton>();
        foreach (var t in RuleModel.Triggers)
        {
            var rb = new RadioButton { Content = RuleModel.TriggerLabel(t), GroupName = group, MinWidth = 0 };
            WithId(rb, "rule-trigger-" + t);
            var value = t;
            rb.Checked += (s, e) =>
            {
                if (_refreshing || _d.Trigger == value) return;
                var before = _d.Conditions.Count;
                RuleModel.SetTrigger(_d, value);
                if (_d.Conditions.Count != before) RebuildConditions("conditions", Loc.Get("RuleEditor_Condition"), null);
                Changed();
            };
            buttons[t] = rb;
            radios.Children.Add(rb);
        }
        var triggerHint = Caption("");
        var triggerErr = ErrLabel(radios.Children[0] as Control, "rule-trigger-error");
        _refreshers.Add(() =>
        {
            foreach (var (t, rb) in buttons) rb.IsChecked = _d.Trigger == t;
            triggerHint.Text = _d.Trigger switch
            {
                "periodic" => Loc.Get("RuleEditor_PeriodicHint"),
                "manual" => Loc.Get("RuleEditor_ManualHint"),
                "send" => Loc.Get("RuleEditor_SendHint"),
                _ => Loc.Get("RuleEditor_NewMailHint"),
            };
            SetError(triggerErr, Err("trigger"));
        });
        sec.Children.Add(Card(Loc.Get("RuleEditor_Runs"), triggerHint, VStack(4, radios, triggerErr), stack: true, id: "rule-trigger-card"));

        // Every so often: how often and where
        var periodic = new StackPanel { Spacing = 4 };
        periodic.Children.Add(IntervalCard());
        periodic.Children.Add(FoldersCard());
        _refreshers.Add(() => periodic.Visibility = _d.Trigger == "periodic" ? Visibility.Visible : Visibility.Collapsed);
        sec.Children.Add(periodic);

        // Only when I run it: the Quick Step
        var quick = new StackPanel { Spacing = 4 };
        quick.Children.Add(QuickToolbarCard());
        quick.Children.Add(QuickIconCard());
        quick.Children.Add(QuickShortcutCard());
        _refreshers.Add(() => quick.Visibility = _d.Trigger == "manual" ? Visibility.Visible : Visibility.Collapsed);
        sec.Children.Add(quick);
    }

    private Border IntervalCard()
    {
        var options = RuleModel.Intervals.Select(m => (m.ToString(System.Globalization.CultureInfo.InvariantCulture), RuleModel.IntervalLabel(m))).ToList();
        if (!RuleModel.Intervals.Contains(_d.IntervalMinutes))
            options.Add((_d.IntervalMinutes.ToString(System.Globalization.CultureInfo.InvariantCulture), RuleModel.IntervalLabel(_d.IntervalMinutes)));
        var choice = Choice(options, _d.IntervalMinutes.ToString(System.Globalization.CultureInfo.InvariantCulture), v =>
        {
            _d.IntervalMinutes = int.Parse(v, System.Globalization.CultureInfo.InvariantCulture);
            Changed();
        }, Loc.Get("RuleEditor_Every"), "rule-interval", 180);
        var err = ErrLabel(choice, "rule-interval-error");
        _refreshers.Add(() => SetError(err, Err("intervalMinutes")));
        var last = _rule is not null && SettingsText.Date(_rule["lastRunAt"]) is { } at
            ? Loc.Format("RuleEditor_LastRun", SettingsText.InSentence(SettingsText.ListDate(at)))
            : null;
        return Card(Loc.Get("RuleEditor_Every"), last, VStack(4, choice, err), Glyphs.Clock, id: "rule-interval-card");
    }

    /// <summary>"In folders": the Inbox of each mailbox unless folders are picked (a flyout with a checkbox per folder).</summary>
    private Border FoldersCard()
    {
        var summary = new TextBlock { TextTrimming = TextTrimming.CharacterEllipsis, MaxWidth = 260 };
        var list = new StackPanel { Spacing = 0 };
        var scroll = new ScrollViewer { Content = list, MaxHeight = 360, MinWidth = 280, Padding = new Thickness(0, 0, 12, 0) };
        var clear = Link(Loc.Get("RuleEditor_FoldersInbox"), () =>
        {
            _d.FolderIds.Clear();
            Changed();
        }, "rule-folders-clear");
        var flyout = new Flyout { Content = VStack(8, Caption(Loc.Get("RuleEditor_FoldersPick")), scroll, clear) };
        flyout.Opening += (s, e) =>
        {
            list.Children.Clear();
            var mailboxes = Ctx.State.Mailboxes.Where(m => _d.MailboxIds.Count == 0 || _d.MailboxIds.Contains(m.Id)).ToList();
            foreach (var m in mailboxes)
            {
                if (mailboxes.Count > 1) list.Children.Add(new TextBlock { Text = m.Email, Style = StyleRes("BodyStrongTextBlockStyle"), Margin = new Thickness(0, 8, 0, 2) });
                foreach (var f in Ctx.State.FoldersOf(m.Id).Where(f => f.Selectable && f.Role is not ("drafts" or "outbox")))
                {
                    var cb = new CheckBox { Content = f.Path.Length > 0 ? f.Path : f.Name, IsChecked = _d.FolderIds.Contains(f.Id), MinWidth = 0 };
                    WithId(cb, "rule-folder-" + f.Id);
                    var id = f.Id;
                    cb.Click += (_, _) =>
                    {
                        if (cb.IsChecked == true) { if (!_d.FolderIds.Contains(id)) _d.FolderIds.Add(id); }
                        else _d.FolderIds.Remove(id);
                        Changed();
                    };
                    list.Children.Add(cb);
                }
            }
        };
        var pick = new DropDownButton { Content = summary, Flyout = flyout, MinWidth = 180 };
        WithId(pick, "rule-folders", Loc.Get("RuleEditor_InFolders"));
        var err = ErrLabel(pick, "rule-folders-error");
        _refreshers.Add(() =>
        {
            summary.Text = _d.FolderIds.Count switch
            {
                0 => Loc.Get("RuleEditor_FoldersInbox"),
                1 => Ctx.State.AllFolders.FirstOrDefault(f => f.Id == _d.FolderIds[0])?.Path ?? Loc.Plural("RuleEditor_FoldersCount", 1),
                var n => Loc.Plural("RuleEditor_FoldersCount", n),
            };
            SetError(err, Err("folderIds"));
        });
        return Card(Loc.Get("RuleEditor_InFolders"), Loc.Get("RuleEditor_InFoldersHint"), VStack(4, pick, err), Glyphs.Folder, id: "rule-folders-card");
    }

    private Border QuickToolbarCard()
    {
        var toggle = Toggle(_d.QuickToolbar, v =>
        {
            if (_refreshing) return;
            _d.QuickToolbar = v;
            Changed();
        }, Loc.Get("RuleEditor_QuickToolbar"), "rule-quick-toolbar");
        _refreshers.Add(() => SetQuietly(toggle, _d.QuickToolbar));
        return Card(Loc.Get("RuleEditor_QuickToolbar"), Loc.Get("RuleEditor_QuickToolbarHint"), toggle, Glyphs.Of(0xE945), id: "rule-quick-toolbar-card");
    }

    private Border QuickIconCard()
    {
        var grid = new VariableSizedWrapGrid { Orientation = Orientation.Horizontal, MaximumRowsOrColumns = 7, ItemWidth = 44, ItemHeight = 40 };
        var flyout = new Flyout();
        var shown = new FontIcon { FontSize = 16, FontFamily = new FontFamily("Segoe Fluent Icons, Segoe MDL2 Assets") };
        var name = new TextBlock { VerticalAlignment = VerticalAlignment.Center };
        foreach (var icon in RuleModel.QuickStepIcons)
        {
            var b = new Button { Content = Icon(QuickStepGlyph(icon), 16), Width = 40, Height = 36, Padding = new Thickness(0) };
            WithId(b, "rule-quick-icon-" + icon, QuickStepIconName(icon));
            ToolTipService.SetToolTip(b, QuickStepIconName(icon));
            var v = icon;
            b.Click += (_, _) =>
            {
                _d.QuickIcon = v;
                flyout.Hide();
                Changed();
            };
            grid.Children.Add(b);
        }
        flyout.Content = grid;
        var pick = new DropDownButton { Content = HStack(8, shown, name), Flyout = flyout };
        WithId(pick, "rule-quick-icon", Loc.Get("RuleEditor_QuickIcon"));
        _refreshers.Add(() =>
        {
            var icon = _d.QuickIcon ?? "bolt";
            shown.Glyph = QuickStepGlyph(icon);
            name.Text = QuickStepIconName(icon);
        });
        return Card(Loc.Get("RuleEditor_QuickIcon"), null, pick, Glyphs.Picture, id: "rule-quick-icon-card");
    }

    private Border QuickShortcutCard()
    {
        var myId = _rule is null ? "" : RuleModel.Str(_rule, "id");
        // Which number another Quick Step already has: shown beside it (the Hub refuses a second one).
        var taken = new Dictionary<int, string>();
        foreach (var r in _others.Where(r => RuleModel.Str(r, "id") != myId && RuleModel.Str(r, "trigger") == "manual"))
            if (RuleModel.Num((r["quickStep"] as JsonObject)?["shortcut"]) is { } n && n is >= 1 and <= 9)
                taken[(int)n] = RuleModel.Str(r, "name");
        var options = new List<(string, string)> { ("", Loc.Get("RuleEditor_QuickNoShortcut")) };
        for (var i = 1; i <= 9; i++)
            options.Add((i.ToString(System.Globalization.CultureInfo.InvariantCulture),
                taken.TryGetValue(i, out var who) ? Loc.Format("RuleEditor_QuickShortcutTaken", i, who) : Loc.Format("RuleEditor_QuickShortcutKey", i)));
        var choice = Choice(options, _d.QuickShortcut?.ToString(System.Globalization.CultureInfo.InvariantCulture) ?? "", v =>
        {
            _d.QuickShortcut = v.Length == 0 ? null : int.Parse(v, System.Globalization.CultureInfo.InvariantCulture);
            Changed();
        }, Loc.Get("RuleEditor_QuickShortcut"), "rule-quick-shortcut", 220);
        var err = ErrLabel(choice, "rule-quick-error");
        _refreshers.Add(() => SetError(err, Err("quickStep") ?? (_d.QuickShortcut is { } n && taken.TryGetValue(n, out var w) ? Loc.Format("RuleEditor_QuickShortcutUsed", n, w) : null)));
        return Card(Loc.Get("RuleEditor_QuickShortcut"), Loc.Get("RuleEditor_QuickShortcutHint"), VStack(4, choice, err), Glyphs.Keyboard, id: "rule-quick-shortcut-card");
    }
}
