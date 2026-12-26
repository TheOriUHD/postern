using System.Globalization;
using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media;
using Postern.App.Services;
using Postern.Core.Api;
using Postern.Core.Commands;
using Postern.Core.Localization;
using Postern.Core.Models;
using Postern.Core.Settings;
using Postern.Core.State;

namespace Postern.App.Views;

/// <summary>
/// The list's power features (batch 2G, shared contract with web, Mac and iOS): the sort menu in the
/// list header (date, sender, subject, size; synced settings sortBy/sortOrder), date headers, quick
/// filters (per window, kept while switching folders, "Filtered by" chip to clear them), preview lines
/// and sender pictures, flag colours and due dates, tags 1–9 from the keyboard, Empty Trash / Empty
/// Spam, and message lists when conversations are off (rows are messages, actions use message.*).
/// The Hub must list the capability "listPower" for sorting, filters, colours, due dates, emptying
/// and message lists; date headers, preview lines and pictures work with any Hub.
/// </summary>
public sealed partial class MailPage
{
    private ListSettings _ls = new();
    private readonly HashSet<string> _quickFilters = [];
    /// <summary>The settings the loaded list was made with; a change of these reloads it.</summary>
    private string _listShapeKey = "";
    private string _listLookKey = "";

    private bool HasListPower
    {
        get
        {
            IEnumerable<string> caps = _s.State.Hub?.Capabilities ?? [];
#if DEBUG
            caps = caps.Concat(DevOptions.ExtraCapabilities);
#endif
            return caps.Contains(ListPower.Capability);
        }
    }

    /// <summary>The list shows messages, one row each (conversations off, on a Hub that can).</summary>
    private bool IsMessageList => HasListPower && !_ls.ConversationView;

    /// <summary>The query as the Hub gets it: the place plus order, filters and unit.</summary>
    private ThreadListQuery EffectiveQuery(ThreadListQuery q) => ListPower.Apply(q, _ls, _quickFilters, HasListPower);

    /// <summary>Where the headers go in the list being loaded (null: none).</summary>
    private Func<IReadOnlyList<ThreadSummary>, List<(int Row, string Key, string Label)>>? GroupsFor(ThreadListQuery q)
    {
        var pinned = q.View == "inbox";
        var dates = ListPower.ShowDateGroups(_ls, HasListPower);
        if (!pinned && !dates) return null;
        return rows => ListModel.Groups(rows, pinned, dates, DateTime.Now, DateGroups.FirstDay(CultureInfo.CurrentCulture));
    }

    /// <summary>Settings changed (here or on another device): the list follows.</summary>
    private void ApplyListSettings()
    {
        _ls = ListSettings.From(_s.AccountSettings);
        var shape = string.Join("|", _ls.SortBy, _ls.SortOrder, _ls.ConversationView, _ls.DateGroups, HasListPower);
        var look = string.Join("|", _ls.PreviewLines, _ls.ShowAvatars);
        var shapeChanged = _listShapeKey.Length > 0 && shape != _listShapeKey;
        var lookChanged = _listLookKey.Length > 0 && look != _listLookKey;
        _listShapeKey = shape;
        _listLookKey = look;
        UpdateListPowerChrome();
        UpdateColumns();
        ApplyColumnsPane();
        if (_threads is null) return;
        if (shapeChanged)
        {
            Log.Info($"list: order {_ls.SortBy} {_ls.SortOrder}, conversations {(_ls.ConversationView ? "on" : "off")}");
            _ = ReloadListAsync(keepSelection: false);
        }
        else if (lookChanged) _ = ReloadListAsync(keepSelection: true);
    }

    /// <summary>The sort, filter and Empty buttons and the "Filtered by" chip.</summary>
    private void UpdateListPowerChrome()
    {
        var power = HasListPower;
        var special = IsSpecialView;
        FilterButton.Visibility = power && !special ? Visibility.Visible : Visibility.Collapsed;
        SortButton.Visibility = special ? Visibility.Collapsed : Visibility.Visible;
        UpdateListPill();
        var on = _quickFilters.Count > 0 && power;
        FilterButtonIcon.Foreground = on ? (Brush)Application.Current.Resources["AccentTextFillColorPrimaryBrush"] : (Brush)Application.Current.Resources["TextFillColorPrimaryBrush"];
        var filterName = on ? QuickFilters.Caption(_quickFilters) : Loc.Get("ListFilter_Button");
        ToolTipService.SetToolTip(FilterButton, filterName);
        AutomationProperties.SetName(FilterButton, filterName);
        QuickFilterChip.Visibility = on && !special ? Visibility.Visible : Visibility.Collapsed;
        QuickFilterText.Text = on ? QuickFilters.Caption(_quickFilters) : "";
        AutomationProperties.SetName(QuickFilterChip, on ? Loc.Format("ListFilter_ClearAutomation", QuickFilters.Caption(_quickFilters)) : "");
        var sortName = Loc.Format("ListSort_ButtonTip", ListPower.SortLabel(_ls.SortBy), ListPower.OrderLabel(_ls.SortBy, _ls.SortOrder));
        ToolTipService.SetToolTip(SortButton, sortName);
        AutomationProperties.SetName(SortButton, sortName);
        UpdateEmptyViewButton();
    }

    // ───────────────────────────────────────────── sort ──

    private void OnSortMenuOpening(object? sender, object e)
    {
        SortMenu.Items.Clear();
        var power = HasListPower;
        foreach (var by in ListSettings.Sorts)
        {
            var item = new RadioMenuFlyoutItem { Text = ListPower.SortLabel(by), GroupName = "sortBy", IsChecked = _ls.SortBy == by, IsEnabled = power || by == "date" };
            AutomationProperties.SetAutomationId(item, "Sort-" + by);
            var by1 = by;
            item.Click += (_, _) => _ = SetSortAsync(by1, by1 == _ls.SortBy ? _ls.SortOrder : ListPower.NaturalOrder(by1));
            SortMenu.Items.Add(item);
        }
        SortMenu.Items.Add(new MenuFlyoutSeparator());
        foreach (var order in _ls.SortBy is "from" or "subject" ? new[] { "asc", "desc" } : ["desc", "asc"])
        {
            var item = new RadioMenuFlyoutItem { Text = ListPower.OrderLabel(_ls.SortBy, order), GroupName = "sortOrder", IsChecked = _ls.SortOrder == order, IsEnabled = power };
            AutomationProperties.SetAutomationId(item, "SortOrder-" + order);
            var order1 = order;
            item.Click += (_, _) => _ = SetSortAsync(_ls.SortBy, order1);
            SortMenu.Items.Add(item);
        }
        SortMenu.Items.Add(new MenuFlyoutSeparator());
        var groups = new ToggleMenuFlyoutItem { Text = Loc.Get("ListSort_DateGroups"), IsChecked = _ls.DateGroups, IsEnabled = !power || _ls.SortBy == "date" };
        AutomationProperties.SetAutomationId(groups, "SortDateGroups");
        groups.Click += (_, _) => _ = SetListSettingAsync("dateGroups", !_ls.DateGroups);
        SortMenu.Items.Add(groups);
        SortMenu.Items.Add(new MenuFlyoutSeparator());
        if (HasColumns)
        {
            var columns = new ToggleMenuFlyoutItem { Text = Loc.Get("ListLayout_Columns"), IsChecked = _ls.ListLayout == "columns" };
            AutomationProperties.SetAutomationId(columns, "LayoutColumns");
            columns.Click += (_, _) => _ = SetAccountSettingAsync("listLayout", _ls.ListLayout == "columns" ? "rows" : "columns");
            SortMenu.Items.Add(columns);
        }
        // Where an open message goes (the same setting as Settings, Appearance, Reading pane).
        var pane = new MenuFlyoutSubItem { Text = Loc.Get("ListLayout_ShowMessage") };
        AutomationProperties.SetAutomationId(pane, "LayoutPane");
        foreach (var (value, key) in new[] { ("right", "ListLayout_Beside"), ("bottom", "ListLayout_Below"), ("off", "ListLayout_Replace") })
        {
            var item = new RadioMenuFlyoutItem { Text = Loc.Get(key), GroupName = "readingPane", IsChecked = _s.Setting("readingPane", "right") == value };
            AutomationProperties.SetAutomationId(item, "Pane-" + value);
            item.Click += (_, _) => _ = SetAccountSettingAsync("readingPane", value);
            pane.Items.Add(item);
        }
        SortMenu.Items.Add(pane);
    }

    private async Task SetSortAsync(string by, string order)
    {
        if (by == _ls.SortBy && order == _ls.SortOrder) return;
        Log.Info($"list: sort by {by} {order}");
        await SetListSettingAsync("sortBy", by, ("sortOrder", order));
    }

    /// <summary>Saves list settings (synced): applied here at once, put back when the Hub refuses.</summary>
    private async Task SetListSettingAsync(string key, JsonNode? value, params (string Key, JsonNode? Value)[] more)
    {
        var before = _s.AccountSettings.DeepClone().AsObject();
        var next = _s.AccountSettings.DeepClone().AsObject();
        var patch = new JsonObject { [key] = value?.DeepClone() };
        next[key] = value?.DeepClone();
        foreach (var (k, v) in more)
        {
            next[k] = v?.DeepClone();
            patch[k] = v?.DeepClone();
        }
        _s.SetSettings(next, _s.DeviceSettings);
        try
        {
            if (_s.Api is not { } api) throw new PosternApiException(null, "network", Loc.Get("Api_NotRunning"));
            await api.SendJsonAsync(HttpMethod.Patch, "/api/v1/settings", new JsonObject { ["account"] = patch });
        }
        catch (PosternApiException e)
        {
            _s.SetSettings(before, _s.DeviceSettings);
            ShowNote(Loc.Format("MailPalette_SettingNotSaved", SettingsText.ErrorText(e)), error: true);
        }
    }

    // ───────────────────────────────────────────── quick filters ──

    private void OnFilterMenuOpening(object? sender, object e)
    {
        FilterMenu.Items.Clear();
        foreach (var id in QuickFilters.All)
        {
            var item = new ToggleMenuFlyoutItem { Text = QuickFilters.Label(id), IsChecked = _quickFilters.Contains(id), Icon = new FontIcon { Glyph = FilterGlyph(id) } };
            AutomationProperties.SetAutomationId(item, "Filter-" + id);
            var id1 = id;
            item.Click += (_, _) => ToggleQuickFilter(id1);
            FilterMenu.Items.Add(item);
        }
        if (_quickFilters.Count > 0)
        {
            FilterMenu.Items.Add(new MenuFlyoutSeparator());
            var clear = new MenuFlyoutItem { Text = Loc.Get("ListFilter_Clear"), Icon = new FontIcon { Glyph = Glyph.Cancel } };
            AutomationProperties.SetAutomationId(clear, "Filter-clear");
            clear.Click += (_, _) => ClearQuickFilters();
            FilterMenu.Items.Add(clear);
        }
    }

    private static string FilterGlyph(string id) => id switch
    {
        "unread" => Glyph.Unread,
        "flagged" => Glyph.StarFilled,
        "attachments" => "\uE723",
        "tome" => "\uE77B",
        _ => Glyph.Vip,
    };

    private void ToggleQuickFilter(string id)
    {
        if (!_quickFilters.Add(id)) _quickFilters.Remove(id);
        Log.Info($"list: filters {QuickFilters.Param(_quickFilters) ?? "off"}");
        UpdateListPowerChrome();
        _ = ReloadListAsync(keepSelection: false);
    }

    private void ClearQuickFilters()
    {
        if (_quickFilters.Count == 0) return;
        _quickFilters.Clear();
        Log.Info("list: filters off");
        UpdateListPowerChrome();
        _ = ReloadListAsync(keepSelection: false);
    }

    private void OnClearQuickFilters(object sender, RoutedEventArgs e) => ClearQuickFilters();

    // ───────────────────────────────────────────── empty trash / spam ──

    /// <summary>"trash" or "spam" when the list is one of those (also a mailbox's own Trash or Spam folder), else null; and that mailbox.</summary>
    private (string View, string? Mailbox)? EmptyableView()
    {
        if (_searchText is not null) return null;
        if (_query.View is "trash" or "spam") return (_query.View, _query.Mailbox);
        if (_query.View.StartsWith("folder:", StringComparison.Ordinal) && _s.State.Folder(_query.View[7..]) is { Role: FolderRoles.Trash or FolderRoles.Spam } f)
            return (f.Role, f.MailboxId);
        return null;
    }

    private void UpdateEmptyViewButton()
    {
        var v = HasListPower && !IsSpecialView ? EmptyableView() : null;
        var show = v is not null && _threads is { RowCount: > 0 };
        EmptyViewButton.Visibility = show ? Visibility.Visible : Visibility.Collapsed;
        if (v is { } x) EmptyViewButton.Content = Loc.Get(x.View == "spam" ? "ListEmpty_Spam" : "ListEmpty_Trash");
    }

    private async void OnEmptyView(object sender, RoutedEventArgs e)
    {
        if (EmptyableView() is not { } v || _threads is not { } t) return;
        // How many: every conversation once the list is complete, else what the counters say.
        var total = ListModel.ViewTotal(_query.View, null, _query.Mailbox, _counts, t.RowCount, t.Complete) ?? t.RowCount;
        var spam = v.View == "spam";
        var ok = await ConfirmAsync(Loc.Get(spam ? "ListEmpty_SpamTitle" : "ListEmpty_TrashTitle"),
            Loc.Plural(spam ? "ListEmpty_SpamBody" : "ListEmpty_TrashBody", total), Loc.Get(spam ? "ListEmpty_Spam" : "ListEmpty_Trash"));
        if (!ok) return;
        Log.Info($"list: empty {v.View}");
        var (_, result) = await _runner.RunAsync("", [MailCommand.EmptyView(v.View, v.Mailbox)], undoable: false);
        if (result?.Results.FirstOrDefault() is not { Ok: true } r) return;
        var n = r.Data is { ValueKind: System.Text.Json.JsonValueKind.Object } d && d.TryGetProperty("count", out var c) && c.TryGetInt32(out var cn) ? cn : total;
        ShowNote(Loc.Plural("ListEmpty_Done", n));
        ShowReaderEmpty();
        await ReloadListAsync(keepSelection: false);
    }

    // ───────────────────────────────────────────── message lists ──

    /// <summary>The loaded row with this key (a message or a conversation).</summary>
    private ThreadItem? Row(string key) => _threads?.FirstOrDefault(t => !t.IsHeader && t.Key == key);

    /// <summary>The keys are message rows: the actions use the message commands.</summary>
    private bool AreMessages(IReadOnlyList<string> ids) => ids.Count > 0 && ids.All(id => Row(id) is { IsMessage: true });

    /// <summary>The conversations of rows (messages or conversations), each once.</summary>
    private List<string> ThreadIdsOf(IReadOnlyList<string> ids) => [.. ids.Select(id => Row(id)?.Id ?? id).Distinct()];

    /// <summary>Message rows leave the list at once; the list is fetched again once the Hub has them.</summary>
    private async Task RunOnMessagesAsync(string label, MailCommand cmd, bool removes, bool undoable = true)
    {
        var keys = cmd.MessageIds;
        if (removes) RemoveRows(keys);
        await RunAsync(label, [cmd], undoable);
        _ = ReloadListAsync(keepSelection: true);
    }

    private void RemoveRows(IReadOnlyList<string> keys)
    {
        if (_threads is null) return;
        _suppressThread = true;
        try
        {
            foreach (var item in _threads.Where(t => !t.IsHeader && keys.Contains(t.Key)).ToList()) _threads.Remove(item);
        }
        finally
        {
            _suppressThread = false;
        }
        UpdateEmpty();
        UpdateSelectionUi();
    }

    /// <summary>A message row as it is after a change (read, flag), until the list is fetched again.</summary>
    private void PatchRows(IReadOnlyList<string> keys, Func<ThreadSummary, ThreadSummary> change)
    {
        if (_threads is null) return;
        var selected = SelectedThreads.Select(t => t.Key).ToHashSet();
        _suppressThread = true;
        try
        {
            for (var i = 0; i < _threads.Count; i++)
            {
                if (_threads[i].IsHeader || !keys.Contains(_threads[i].Key)) continue;
                _threads[i] = Wrap(change(_threads[i].Summary));
                if (selected.Contains(_threads[i].Key)) ThreadList.SelectedItems.Add(_threads[i]);
            }
        }
        finally
        {
            _suppressThread = false;
        }
    }

    // ───────────────────────────────────────────── flags: colours and due dates ──

    /// <summary>
    /// Flag ▸ Flag (keeps its colour), the seven colours, Due date ▸ (Today, Tomorrow, This week,
    /// Next week, Custom…, No due date), Unflag. Colours and due dates need a Hub with "listPower".
    /// </summary>
    private MenuFlyoutSubItem FlagMenu(IReadOnlyList<string> ids)
    {
        var threads = ThreadIdsOf(ids);
        var all = threads.Select(Summary).Where(t => t is not null).Select(t => t!).ToList();
        var flagged = all.Count > 0 && all.All(t => t.Flagged);
        var sub = new MenuFlyoutSubItem { Text = Loc.Get("FlagMenu_Title"), Icon = Icon(Glyph.StarFilled) };
        AutomationProperties.SetAutomationId(sub, "MenuFlag");
        sub.Items.Add(Item(Loc.Get("FlagMenu_Flag"), Glyph.StarFilled, () => Star(ids, true), "thread.star", "Flag-on"));
        var current = all.Count > 0 && all.All(t => t.Flagged && t.FlagColor == all[0].FlagColor) ? all[0].FlagColor : null;
        sub.Items.Add(new MenuFlyoutSeparator());
        for (var c = 0; c < FlagColors.Hex.Length; c++)
        {
            var color = c;
            var item = new ToggleMenuFlyoutItem
            {
                Text = FlagColors.Name(c), IsChecked = flagged && (current ?? 0) == c,
                Icon = new FontIcon { Glyph = Glyph.StarFilled, Foreground = Ui.Brush(FlagColors.Hex[c]) },
            };
            AutomationProperties.SetAutomationId(item, "FlagColor-" + c);
            item.Click += async (_, _) => await FlagWithAsync(threads, color, false, null, Loc.Format("FlagMenu_Coloured", FlagColors.Name(color)));
            sub.Items.Add(item);
        }
        sub.Items.Add(new MenuFlyoutSeparator());
        var due = new MenuFlyoutSubItem { Text = Loc.Get("FlagMenu_DueDate"), Icon = Icon(Glyph.Calendar) };
        AutomationProperties.SetAutomationId(due, "MenuFlagDue");
        var now = DateTime.Now;
        foreach (var p in FlagDue.Presets(now))
        {
            var p1 = p;
            var item = Item(p.Label, Glyph.Clock, () => FlagWithAsync(threads, null, true, new DateTimeOffset(p1.Local), Loc.Format("FlagMenu_DueSet", Presets.Describe(p1.Local, DateTime.Now))), auto: "FlagDue-" + p.Id);
            item.KeyboardAcceleratorTextOverride = Presets.Describe(p.Local, now);
            due.Items.Add(item);
        }
        due.Items.Add(new MenuFlyoutSeparator());
        due.Items.Add(Item(Loc.Get("FlagMenu_DueCustom"), Glyph.Calendar, async () =>
        {
            if (await PickWhenAsync(Loc.Get("FlagMenu_DueDate"), Loc.Get("FlagMenu_SetDue"), FlagDue.Presets(DateTime.Now)) is { } when)
                await FlagWithAsync(threads, null, true, new DateTimeOffset(when), Loc.Format("FlagMenu_DueSet", Presets.Describe(when, DateTime.Now)));
        }, auto: "FlagDue-custom"));
        if (all.Any(t => t.FlagDueAt is not null))
            due.Items.Add(Item(Loc.Get("FlagMenu_NoDue"), Glyph.Cancel, () => FlagWithAsync(threads, null, true, null, Loc.Get("FlagMenu_DueRemoved")), auto: "FlagDue-none"));
        sub.Items.Add(due);
        if (all.Any(t => t.Flagged))
        {
            sub.Items.Add(new MenuFlyoutSeparator());
            sub.Items.Add(Item(Loc.Get("FlagMenu_Unflag"), Glyph.Star, () => Star(ids, false), auto: "Flag-off"));
        }
        if (!HasListPower)
        {
            // An older Hub flags without colours or dates: only Flag and Unflag work there.
            foreach (var i in sub.Items.Where(i => AutomationProperties.GetAutomationId(i) is { } a && (a.StartsWith("FlagColor-", StringComparison.Ordinal) || a == "MenuFlagDue"))) i.IsEnabled = false;
        }
        return sub;
    }

    // ───────────────────────────────────────────── row colours ──

    private bool HasThreadColor => HasCapability(FlagColors.RowCapability);

    /// <summary>Color ▸ the seven colours, No color (Hubs with "threadColor"). The same colours and names as flags.</summary>
    private MenuFlyoutSubItem ColorMenu(IReadOnlyList<string> ids)
    {
        var threads = ThreadIdsOf(ids);
        var all = threads.Select(Summary).Where(t => t is not null).Select(t => t!).ToList();
        var current = all.Count > 0 && all.All(t => t.Color == all[0].Color) ? all[0].Color : null;
        var sub = new MenuFlyoutSubItem { Text = Loc.Get("ColorMenu_Title"), Icon = Icon("\uE790") };
        AutomationProperties.SetAutomationId(sub, "MenuColor");
        for (var c = 0; c < FlagColors.Hex.Length; c++)
        {
            var color = c;
            var item = new ToggleMenuFlyoutItem
            {
                Text = FlagColors.Name(c), IsChecked = current == c,
                Icon = new FontIcon { Glyph = "\uE91F", Foreground = Ui.Brush(FlagColors.Hex[c]) },
            };
            AutomationProperties.SetAutomationId(item, "Color-" + c);
            item.Click += async (_, _) => await ColorAsync(ids, color);
            sub.Items.Add(item);
        }
        sub.Items.Add(new MenuFlyoutSeparator());
        var none = Item(Loc.Get("ColorMenu_None"), "\uE894", () => ColorAsync(ids, null), auto: "Color-none");
        none.IsEnabled = all.Any(t => t.Color is not null);
        sub.Items.Add(none);
        return sub;
    }

    /// <summary>Colours the conversations of the rows at once; Undo gives each its old colour back.</summary>
    private async Task ColorAsync(IReadOnlyList<string> rowKeys, int? color)
    {
        var threads = ThreadIdsOf(rowKeys);
        if (threads.Count == 0) return;
        var label = color is { } c ? Loc.Format("ColorMenu_Colored", FlagColors.Name(c)) : Loc.Get("ColorMenu_Removed");
        // Message rows share their conversation's colour: paint them now (commands name conversations).
        if (IsMessageList) PatchRows([.. _threads?.Rows.Where(r => threads.Contains(r.Id)).Select(r => r.Key) ?? []], t => t with { Color = color });
        await RunAsync(label, [MailCommand.SetColor(threads, color)]);
        if (IsMessageList) _ = ReloadListAsync(keepSelection: true);
    }

    /// <summary>Flags conversations with a colour and/or due date; Undo puts each back as it was.</summary>
    private Task FlagWithAsync(IReadOnlyList<string> threadIds, int? color, bool setDue, DateTimeOffset? dueAt, string label) =>
        threadIds.Count == 0 ? Task.CompletedTask : RunAsync(label, [MailCommand.FlagWith(threadIds, color, setDue, dueAt)]);

    // ───────────────────────────────────────────── tags 1–9 ──

    /// <summary>
    /// A digit 1–9 toggles the tag at that place (sidebar order) on the selection or the open
    /// conversation, with Undo. Not while typing, not when shortcuts are off, and not when the digit
    /// is bound to something else.
    /// </summary>
    private bool TagByDigit(string combo, bool typing)
    {
        if (typing || _keys.SingleKeysOff || ShortcutModel.TagDigit(combo) is not { } n || _keys.Lookup(combo) is not null) return false;
        var tags = TagsInOrder();
        if (n > tags.Count) return false;
        var ids = Targets();
        if (ids.Count == 0) return false;
        Log.Info($"list: tag key {n}");
        _ = TagThreads(ids, tags[n - 1]);
        return true;
    }

    /// <summary>The tags as the sidebar lists them.</summary>
    private List<Tag> TagsInOrder() => [.. _s.State.Tags];

    // ───────────────────────────────────────────── rows ──

    /// <summary>A row's date slot: the size when sorted by size (web, Mac).</summary>
    private string? DateSlot(ThreadSummary t) => HasListPower && _ls.SortBy == "size" && t.Size is { } size ? Ui.Size(size) : null;
}
