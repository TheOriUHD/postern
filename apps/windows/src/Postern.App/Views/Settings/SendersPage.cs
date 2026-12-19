using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Controls.Primitives;
using Microsoft.UI.Xaml.Input;
using Postern.Core.Api;
using Postern.Core.Commands;
using Postern.Core.Localization;
using Postern.Core.Settings;
using Postern.Core.State;
using Windows.System;

namespace Postern.App.Views.Settings;

/// <summary>
/// Settings → Senders (web: Senders.tsx): everyone marked VIP, blocked, with images always shown,
/// or decided in the Screener. Search, a filter with counts, and per sender switches that apply at
/// once (mail commands) with an Undo in the snackbar and on Ctrl+Z.
/// </summary>
public sealed class SendersPage : SettingsPage
{
    private const int UndoMs = 6000;

    private readonly Dictionary<string, JsonObject> _senders = new(StringComparer.Ordinal);
    /// <summary>Rows changed on this visit stay until the page is left, also once nothing is set any more.</summary>
    private readonly HashSet<string> _keep = new(StringComparer.Ordinal);
    private readonly StackPanel _list = new() { Spacing = 4 };
    private readonly StackPanel _status = new() { Spacing = 8 };
    private readonly TextBox _search;
    private readonly SelectorBar _filterBar = new();
    private readonly Dictionary<string, SelectorBarItem> _filterItems = new(StringComparer.Ordinal);
    private string _filter = "all";
    private bool _loading;
    private bool _fetchedOnce;
    private Exception? _error;
    private int _generation;
    private Func<Task>? _lastUndo;
    private DispatcherTimer? _refreshTimer;

    public SendersPage(SettingsContext ctx) : base(ctx)
    {
        var p = NewPage(Loc.Get("Senders_Title"), Loc.Get("Senders_Description"));
        var section = SettingsUi.Section(p.Body, null);

        _search = new TextBox { PlaceholderText = Loc.Get("Senders_Search"), MinWidth = 240, VerticalAlignment = VerticalAlignment.Center };
        AutomationProperties.SetName(_search, Loc.Get("Senders_Search"));
        AutomationProperties.SetAutomationId(_search, "senders-search");
        _search.TextChanged += (_, _) => RenderList();
        var searchIcon = SettingsUi.Icon(Glyphs.Search, 14);
        searchIcon.Foreground = SettingsUi.Res("TextFillColorSecondaryBrush");
        searchIcon.VerticalAlignment = VerticalAlignment.Center;

        AutomationProperties.SetName(_filterBar, Loc.Get("Senders_Show"));
        AutomationProperties.SetAutomationId(_filterBar, "senders-filter");
        foreach (var f in SenderModel.Filters)
        {
            var item = new SelectorBarItem { Text = FilterLabel(f), Tag = f, IsSelected = f == _filter };
            AutomationProperties.SetAutomationId(item, $"senders-filter-{f}");
            _filterItems[f] = item;
            _filterBar.Items.Add(item);
        }
        _filterBar.SelectionChanged += (_, _) =>
        {
            if (_filterBar.SelectedItem?.Tag is string f && f != _filter)
            {
                _filter = f;
                RenderList();
            }
        };

        var tools = new Grid { ColumnSpacing = 12 };
        tools.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        tools.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        var searchRow = SettingsUi.HStack(8, searchIcon, _search);
        tools.Children.Add(searchRow);
        var filterScroll = new ScrollViewer { Content = _filterBar, HorizontalScrollMode = ScrollMode.Auto, HorizontalScrollBarVisibility = ScrollBarVisibility.Auto, VerticalScrollMode = ScrollMode.Disabled, VerticalScrollBarVisibility = ScrollBarVisibility.Disabled };
        Grid.SetColumn(filterScroll, 1);
        tools.Children.Add(filterScroll);
        section.Children.Add(SettingsUi.CardBorder(tools));
        section.Children.Add(_status);
        AutomationProperties.SetName(_list, Loc.Get("Senders_Title"));
        AutomationProperties.SetAutomationId(_list, "senders-list");
        section.Children.Add(_list);

        // Z / Ctrl+Z takes back the last change, once (web: pushUndo + the global undo key).
        var undoKey = new KeyboardAccelerator { Key = VirtualKey.Z, Modifiers = VirtualKeyModifiers.Control };
        undoKey.Invoked += (s, e) =>
        {
            if (FocusManager.GetFocusedElement(XamlRoot) is TextBox) return;
            if (_lastUndo is null) return;
            e.Handled = true;
            _ = _lastUndo();
        };
        KeyboardAccelerators.Add(undoKey);
        KeyboardAcceleratorPlacementMode = KeyboardAcceleratorPlacementMode.Hidden;

        Hook(() => Ctx.Session.MailChanged += OnMailChanged, () => Ctx.Session.MailChanged -= OnMailChanged);
        Hook(() => Ctx.Session.ConnectionChanged += OnConnection, () => Ctx.Session.ConnectionChanged -= OnConnection);
        Unloaded += (_, _) =>
        {
            _keep.Clear();
            _lastUndo = null;
        };
        Load();
    }

    public override void OnShown()
    {
        if (_fetchedOnce && !_loading) Load();
    }

    // ───────────────────────────── loading ──

    private async void Load()
    {
        var mine = ++_generation;
        _loading = true;
        _error = null;
        RenderList();
        try
        {
            var res = await Ctx.Api.GetJsonAsync("/api/v1/senders");
            if (mine != _generation) return;
            // Newer entries from the Hub are taken; a change made here that the Hub hasn't confirmed yet stays.
            foreach (var s in RuleModel.ObjList(res?["senders"]))
            {
                var id = RuleModel.Str(s, "id");
                if (id.Length == 0) continue;
                if (!_senders.TryGetValue(id, out var local) || Newer(s, local)) _senders[id] = s;
            }
        }
        catch (Exception e)
        {
            if (mine != _generation) return;
            _error = e;
        }
        _loading = false;
        _fetchedOnce = true;
        RenderList();
    }

    private static bool Newer(JsonObject fetched, JsonObject local)
    {
        var a = SettingsText.Date(fetched["updatedAt"]);
        var b = SettingsText.Date(local["updatedAt"]);
        return a is not null && (b is null || a > b);
    }

    private void OnMailChanged(ChangeSummary _)
    {
        // Sender changes arrive through the change feed; ask for the list again once it settles.
        _refreshTimer?.Stop();
        _refreshTimer = new DispatcherTimer { Interval = TimeSpan.FromSeconds(1.5) };
        _refreshTimer.Tick += (s, e) =>
        {
            _refreshTimer?.Stop();
            if (!_loading) Load();
        };
        _refreshTimer.Start();
    }

    private bool _wasOffline;

    private void OnConnection()
    {
        var offline = !Ctx.Session.HubOnline;
        if (_wasOffline && !offline && _error is not null) Ctx.Post(Load);
        _wasOffline = offline;
    }

    // ───────────────────────────── showing ──

    private string FilterLabel(string f, int n = 0)
    {
        var text = f switch
        {
            "vip" => Loc.Get("Senders_Vip"),
            "blocked" => Loc.Get("Senders_Blocked"),
            "images" => Loc.Get("Senders_AlwaysImages"),
            "screened" => Loc.Get("Senders_Screener"),
            _ => Loc.Get("Senders_All"),
        };
        return f != "all" && n > 0 ? $"{text} {SettingsText.Count(n)}" : text;
    }

    private void RenderList()
    {
        var all = _senders.Values.ToList();
        var counts = SenderModel.Counts(all);
        foreach (var (f, item) in _filterItems)
        {
            var label = FilterLabel(f, counts[f]);
            if (item.Text != label) item.Text = label;
        }

        _status.Children.Clear();
        _list.Children.Clear();
        var known = counts["all"] > 0 || _keep.Count > 0;
        if (_error is not null)
        {
            if (!known && Ctx.IsEngine && SettingsText.IsHubUnreachable(_error))
            {
                _status.Children.Add(SettingsUi.HubOffline(Ctx, null, Load));
                return;
            }
            _status.Children.Add(SettingsUi.LoadError(Loc.Get(known ? "Senders_WhatNewest" : "Senders_WhatSenders"), _error, Load));
        }

        var query = _search.Text;
        var rows = SenderModel.Visible(all, query, _filter, _keep);
        if (!known && _loading && _error is null)
        {
            _list.Children.Add(SettingsUi.Spinner(16));
            return;
        }
        if (!known && _error is null)
        {
            _list.Children.Add(SettingsUi.Empty(Loc.Get("Senders_Nobody"), Glyphs.People));
            return;
        }
        if (known && rows.Count == 0)
        {
            var q = query.Trim();
            _list.Children.Add(SettingsUi.Empty(q.Length > 0 ? Loc.Format("Senders_NoMatch", q) : Loc.Get("Senders_NoneInList")));
            return;
        }
        foreach (var s in rows) _list.Children.Add(Row(s));
    }

    private UIElement Row(JsonObject s)
    {
        var id = RuleModel.Str(s, "id");
        var email = RuleModel.Str(s, "email");
        var vip = RuleModel.Bool(s, "vip", false);
        var blocked = RuleModel.Bool(s, "blocked", false);
        var images = RuleModel.Bool(s, "allowImages", false);
        var decision = SenderModel.ScreenDecision(s);
        var clear = SenderModel.Clear(s);

        var states = new List<string>();
        if (vip) states.Add(Loc.Get("Senders_Vip"));
        if (blocked) states.Add(Loc.Get("Senders_Blocked"));
        if (images) states.Add(Loc.Get("Senders_AlwaysImages"));
        if (decision == "allow") states.Add(Loc.Get("Senders_LetIn"));
        if (decision == "block") states.Add(Loc.Get("Senders_ScreenedOut"));

        void One(SenderModel.Change c) => Change(s, [c], SenderModel.Message(c, email));

        var controls = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 6 };
        AutomationProperties.SetName(controls, Loc.Format("Senders_SettingsFor", email));
        controls.Children.Add(StateToggle(vip, Loc.Get("Senders_Vip"), Glyphs.Star, Loc.Format("Senders_VipFor", email), $"senders-vip-{id}", () => One(new("vip", !vip))));
        controls.Children.Add(StateToggle(blocked, Loc.Get("Senders_Blocked"), Glyphs.Block, Loc.Format("Senders_BlockedFor", email), $"senders-block-{id}", () => One(new("blocked", !blocked))));
        controls.Children.Add(StateToggle(images, Loc.Get("Senders_AlwaysImages"), Glyphs.Picture, Loc.Format("Senders_ImagesFor", email), $"senders-images-{id}", () => One(new("images", !images))));
        if (decision is not null)
        {
            controls.Children.Add(SettingsUi.Button(Loc.Get(decision == "allow" ? "Senders_ScreenOut" : "Senders_LetInAction"),
                () => One(new("screen", Decision: decision == "allow" ? "block" : "allow")), id: $"senders-screen-{id}"));
        }
        if (clear.Count > 0)
        {
            var b = SettingsUi.Button(Loc.Get("Senders_Clear"), () => Change(s, clear, Loc.Format("Senders_Cleared", email)), ButtonKind.Subtle, id: $"senders-clear-{id}");
            AutomationProperties.SetName(b, Loc.Format("Senders_ClearFor", email));
            controls.Children.Add(b);
        }

        var header = SettingsUi.Text(email);
        header.IsTextSelectionEnabled = true;
        var card = SettingsUi.Card(header, states.Count > 0 ? string.Join(" · ", states) : Loc.Get("Senders_NothingSet"), controls, id: $"senders-row-{id}");
        AutomationProperties.SetName(card, email);
        return card;
    }

    private static ToggleButton StateToggle(bool on, string label, string glyph, string describe, string id, Action onToggle)
    {
        var t = new ToggleButton
        {
            IsChecked = on,
            Content = SettingsUi.HStack(6, SettingsUi.Icon(glyph, 13), new TextBlock { Text = label }),
            Padding = new Thickness(10, 4, 10, 5),
        };
        AutomationProperties.SetName(t, describe);
        AutomationProperties.SetAutomationId(t, id);
        ToolTipService.SetToolTip(t, describe);
        t.Click += (_, _) =>
        {
            // The row is drawn again from the changed sender; the button itself doesn't decide.
            t.IsChecked = on;
            onToggle();
        };
        return t;
    }

    // ───────────────────────────── changing ──

    private static MailCommand CommandFor(string email, SenderModel.Change c) => c.Kind switch
    {
        "vip" => MailCommand.Vip(email, c.On),
        "blocked" => MailCommand.Block(email, c.On),
        "images" => MailCommand.AllowImages(email, c.On),
        _ => MailCommand.Screen(email, c.Decision ?? "allow"),
    };

    /// <summary>
    /// Changes a sender (one or several settings at once), says so, and offers Undo: the snackbar
    /// button and Ctrl+Z do the same thing, once. Shown at once; put back if the Hub refuses.
    /// </summary>
    private void Change(JsonObject s, List<SenderModel.Change> changes, string message)
    {
        if (changes.Count == 0) return;
        var id = RuleModel.Str(s, "id");
        var email = RuleModel.Str(s, "email");
        var before = (JsonObject)s.DeepClone();
        _keep.Add(id);
        _ = Send(id, email, changes, before);

        var back = changes.Select(c => SenderModel.Inverse(c, before)).Where(c => c is not null).Cast<SenderModel.Change>().Reverse().ToList();
        if (back.Count == 0)
        {
            _lastUndo = null;
            Ctx.Toast(message, milliseconds: 3000);
            return;
        }
        var undone = false;
        Func<Task>? undo = null;
        undo = async () =>
        {
            if (undone) return;
            undone = true;
            if (_lastUndo == undo) _lastUndo = null;
            var current = _senders.TryGetValue(id, out var cur) ? (JsonObject)cur.DeepClone() : before;
            await Send(id, email, back, current);
        };
        _lastUndo = undo;
        Ctx.Toast(message, Loc.Get("Senders_Undo"), undo, milliseconds: UndoMs);
    }

    /// <summary>Applies the changes to the shown copy, sends them as mail commands, and puts the sender back on failure.</summary>
    private async Task Send(string id, string email, List<SenderModel.Change> changes, JsonObject before)
    {
        var next = _senders.TryGetValue(id, out var cur) ? (JsonObject)cur.DeepClone() : (JsonObject)before.DeepClone();
        foreach (var c in changes) SenderModel.Apply(next, c);
        _senders[id] = next;
        RenderList();
        try
        {
            var res = await Ctx.Api.SendCommandsAsync(changes.Select(c => CommandFor(email, c)).ToList());
            var failed = res.Results.FirstOrDefault(r => !r.Ok);
            if (failed is not null) throw new PosternApiException(null, failed.Error?.Code ?? "failed", failed.Error?.Message ?? "");
        }
        catch (Exception e)
        {
            if (_senders.TryGetValue(id, out var now) && ReferenceEquals(now, next)) _senders[id] = before;
            RenderList();
            Ctx.Toast(Loc.Format("SettingsUi_NotSaved", SettingsText.ErrorText(e)), error: true);
        }
    }
}
