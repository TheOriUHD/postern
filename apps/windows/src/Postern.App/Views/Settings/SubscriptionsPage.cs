using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Postern.Core.Api;
using Postern.Core.Commands;
using Postern.Core.Localization;
using Postern.Core.Settings;
using Windows.System;

namespace Postern.App.Views.Settings;

/// <summary>
/// Settings → Subscriptions (web: Subscriptions.tsx): every mailing list and newsletter, how much
/// it sent in the last 30 days, its last mail and mailboxes. Per row and for the ticked rows:
/// Unsubscribe (and archive), Archive all, Block. Archiving and blocking offer Undo.
/// </summary>
public sealed class SubscriptionsPage : SettingsPage
{
    private readonly List<JsonObject> _subs = [];
    private readonly HashSet<string> _picked = new(StringComparer.Ordinal);
    private readonly StackPanel _list = new() { Spacing = 4 };
    private readonly StackPanel _status = new() { Spacing = 8 };
    private readonly StackPanel _bulk = new() { Orientation = Orientation.Horizontal, Spacing = 8, Visibility = Visibility.Collapsed };
    private readonly TextBlock _bulkCount = new() { VerticalAlignment = VerticalAlignment.Center };
    private readonly CheckBox _all = new() { MinWidth = 0 };
    private readonly TextBox _search;
    private readonly SelectorBar _filterBar = new();
    private string _filter = "all";
    private bool _loading;
    private bool _busy;
    private Exception? _error;
    private int _generation;

    public SubscriptionsPage(SettingsContext ctx) : base(ctx)
    {
        var p = NewPage(Loc.Get("Subs_Title"), Loc.Get("Subs_Description"));
        var section = SettingsUi.Section(p.Body, null);

        _search = new TextBox { PlaceholderText = Loc.Get("Subs_Search"), MinWidth = 240, VerticalAlignment = VerticalAlignment.Center };
        AutomationProperties.SetName(_search, Loc.Get("Subs_Search"));
        AutomationProperties.SetAutomationId(_search, "subs-search");
        _search.TextChanged += (_, _) => RenderList();
        var searchIcon = SettingsUi.Icon(Glyphs.Search, 14);
        searchIcon.Foreground = SettingsUi.Res("TextFillColorSecondaryBrush");
        searchIcon.VerticalAlignment = VerticalAlignment.Center;

        AutomationProperties.SetName(_filterBar, Loc.Get("Subs_Show"));
        AutomationProperties.SetAutomationId(_filterBar, "subs-filter");
        foreach (var f in SubscriptionModel.Filters)
        {
            var item = new SelectorBarItem
            {
                Text = Loc.Get(f switch { "active" => "Subs_FilterActive", "unsubscribed" => "Subs_FilterUnsubscribed", _ => "Subs_FilterAll" }),
                Tag = f,
                IsSelected = f == _filter,
            };
            AutomationProperties.SetAutomationId(item, $"subs-filter-{f}");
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

        // Tick-all, then the actions for the ticked lists (they appear once something is ticked).
        AutomationProperties.SetName(_all, Loc.Get("Subs_SelectAll"));
        AutomationProperties.SetAutomationId(_all, "subs-select-all");
        ToolTipService.SetToolTip(_all, Loc.Get("Subs_SelectAll"));
        _all.Click += (_, _) =>
        {
            var rows = Rows();
            if (_all.IsChecked == true) foreach (var s in rows) _picked.Add(RuleModel.Str(s, "id"));
            else _picked.Clear();
            RenderList();
        };
        _bulk.Children.Add(_bulkCount);
        _bulk.Children.Add(SettingsUi.Button(Loc.Get("Subs_Unsubscribe"), () => AskUnsubscribe(Picked()), ButtonKind.Accent, Glyphs.Mail, "subs-bulk-unsubscribe"));
        _bulk.Children.Add(SettingsUi.Button(Loc.Get("Subs_ArchiveAll"), () => ArchiveAll(Picked()), glyph: Glyphs.Archive, id: "subs-bulk-archive"));
        _bulk.Children.Add(SettingsUi.Button(Loc.Get("Subs_Block"), () => Block(Picked()), ButtonKind.Danger, Glyphs.Block, "subs-bulk-block"));
        _bulk.Children.Add(SettingsUi.Button(Loc.Get("Subs_ClearSelection"), () => { _picked.Clear(); RenderList(); }, ButtonKind.Subtle, id: "subs-bulk-clear"));

        var tools = new Grid { ColumnSpacing = 12 };
        tools.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        tools.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        tools.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        tools.Children.Add(_all);
        var searchRow = SettingsUi.HStack(8, searchIcon, _search);
        Grid.SetColumn(searchRow, 1);
        tools.Children.Add(searchRow);
        var filterScroll = new ScrollViewer { Content = _filterBar, HorizontalScrollMode = ScrollMode.Auto, HorizontalScrollBarVisibility = ScrollBarVisibility.Auto, VerticalScrollMode = ScrollMode.Disabled, VerticalScrollBarVisibility = ScrollBarVisibility.Disabled };
        Grid.SetColumn(filterScroll, 2);
        tools.Children.Add(filterScroll);
        section.Children.Add(SettingsUi.CardBorder(SettingsUi.VStack(10, tools, _bulk)));
        section.Children.Add(_status);
        AutomationProperties.SetName(_list, Loc.Get("Subs_Title"));
        AutomationProperties.SetAutomationId(_list, "subs-list");
        section.Children.Add(_list);

        Load();
    }

    public override void OnShown()
    {
        if (!_loading) Load();
    }

    private List<JsonObject> Rows() => SubscriptionModel.Visible(_subs, _search.Text, _filter);
    private List<JsonObject> Picked() => [.. _subs.Where(s => _picked.Contains(RuleModel.Str(s, "id")))];

    // ───────────────────────────── loading ──

    private async void Load()
    {
        var mine = ++_generation;
        _loading = true;
        _error = null;
        RenderList();
        try
        {
            var res = await Ctx.Api.GetJsonAsync("/api/v1/subscriptions?days=30");
            if (mine != _generation) return;
            _subs.Clear();
            _subs.AddRange(RuleModel.ObjList(res?["subscriptions"]));
            var ids = _subs.Select(s => RuleModel.Str(s, "id")).ToHashSet(StringComparer.Ordinal);
            _picked.IntersectWith(ids);
        }
        catch (Exception e)
        {
            if (mine != _generation) return;
            _error = e;
        }
        _loading = false;
        RenderList();
    }

    // ───────────────────────────── showing ──

    private void RenderList()
    {
        _status.Children.Clear();
        _list.Children.Clear();
        var rows = Rows();
        _bulk.Visibility = _picked.Count > 0 ? Visibility.Visible : Visibility.Collapsed;
        _bulkCount.Text = Loc.Format("Subs_Selected", SettingsText.Count(_picked.Count));
        _all.IsChecked = rows.Count > 0 && rows.All(s => _picked.Contains(RuleModel.Str(s, "id"))) ? true : _picked.Count > 0 ? null : false;
        _all.IsEnabled = rows.Count > 0;

        var known = _subs.Count > 0;
        if (_error is not null)
        {
            if (!known && Ctx.IsEngine && SettingsText.IsHubUnreachable(_error))
            {
                _status.Children.Add(SettingsUi.HubOffline(Ctx, null, Load));
                return;
            }
            _status.Children.Add(SettingsUi.LoadError(Loc.Get("Subs_What"), _error, Load));
        }
        if (!known && _loading && _error is null)
        {
            _list.Children.Add(SettingsUi.Spinner(16));
            return;
        }
        if (!known && _error is null)
        {
            _list.Children.Add(SettingsUi.Empty(Loc.Get("Subs_None"), Glyphs.Mail));
            return;
        }
        if (known && rows.Count == 0)
        {
            var q = _search.Text.Trim();
            _list.Children.Add(SettingsUi.Empty(q.Length > 0 ? Loc.Format("Subs_NoMatch", q) : Loc.Get("Subs_NoneInFilter")));
            return;
        }
        var boxes = Ctx.State.Mailboxes.ToDictionary(m => m.Id, m => m.Email, StringComparer.Ordinal);
        foreach (var s in rows) _list.Children.Add(Row(s, boxes));
    }

    private UIElement Row(JsonObject s, IReadOnlyDictionary<string, string> boxes)
    {
        var id = RuleModel.Str(s, "id");
        var name = SubscriptionModel.Name(s);
        var email = RuleModel.Str(s, "email");
        var inbox = SubscriptionModel.InboxThreads(s).Count;

        var tick = new CheckBox { IsChecked = _picked.Contains(id), MinWidth = 0, VerticalAlignment = VerticalAlignment.Center };
        AutomationProperties.SetName(tick, Loc.Format("Subs_SelectOne", name));
        AutomationProperties.SetAutomationId(tick, $"subs-pick-{id}");
        tick.Click += (_, _) =>
        {
            if (tick.IsChecked == true) _picked.Add(id);
            else _picked.Remove(id);
            RenderList();
        };

        var title = SettingsUi.Strong(name);
        var head = SettingsUi.HStack(8, tick, title);
        if (SubscriptionModel.Unsubscribed(s)) head.Children.Add(SettingsUi.Badge(Loc.Get("Subs_Unsubscribed"), Tone.Success));
        if (SubscriptionModel.Blocked(s)) head.Children.Add(SettingsUi.Badge(Loc.Get("Subs_Blocked"), Tone.Danger));

        var who = name == email || email.Length == 0 ? RuleModel.Str(s, "listId") : email;
        var lines = new List<string>();
        if (who.Length > 0 && who != name) lines.Add(who);
        lines.Add(SubscriptionModel.Details(s, boxes));
        var desc = string.Join("\n", lines);

        var controls = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 6 };
        AutomationProperties.SetName(controls, Loc.Format("Subs_ActionsFor", name));
        var unsub = SettingsUi.Button(Loc.Get("Subs_Unsubscribe"), () => AskUnsubscribe([s]), id: $"subs-unsubscribe-{id}");
        unsub.IsEnabled = SubscriptionModel.CanUnsubscribe(s);
        if (!unsub.IsEnabled) ToolTipService.SetToolTip(unsub, Loc.Get("Subs_NoWay"));
        controls.Children.Add(unsub);
        var archive = SettingsUi.Button(inbox > 0 ? Loc.Format("Subs_ArchiveAllCount", SettingsText.Count(inbox)) : Loc.Get("Subs_ArchiveAll"), () => ArchiveAll([s]), id: $"subs-archive-{id}");
        archive.IsEnabled = inbox > 0;
        if (inbox == 0) ToolTipService.SetToolTip(archive, Loc.Get("Subs_NothingInInbox"));
        controls.Children.Add(archive);
        var block = SettingsUi.Button(Loc.Get("Subs_Block"), () => Block([s]), ButtonKind.Subtle, Glyphs.Block, $"subs-block-{id}");
        block.IsEnabled = !SubscriptionModel.Blocked(s);
        AutomationProperties.SetName(block, Loc.Format("Subs_BlockFor", name));
        controls.Children.Add(block);

        var card = SettingsUi.Card(head, desc, controls, id: $"subs-row-{id}");
        AutomationProperties.SetName(card, name);
        return card;
    }

    // ───────────────────────────── acting ──

    private async void AskUnsubscribe(List<JsonObject> list)
    {
        if (_busy) return;
        var plan = SubscriptionModel.PlanFor(list);
        if (plan.Unsubscribe.Count == 0)
        {
            Ctx.Toast(Loc.Get("Subs_NoWay"));
            return;
        }
        var title = plan.Unsubscribe.Count == 1
            ? Loc.Format("Subs_AskOne", SubscriptionModel.Name(plan.Unsubscribe[0]))
            : Loc.Format("Subs_AskMany", SettingsText.Count(plan.Unsubscribe.Count));
        var body = Loc.Get("Subs_AskBody");
        var skipped = list.Count - plan.Unsubscribe.Count;
        if (skipped > 0) body += " " + Loc.Format("Subs_AskSkipped", SettingsText.Count(skipped));
        var d = SettingsUi.Dialog(title, SettingsUi.Text(body), Loc.Get("Subs_UnsubscribeArchive"), secondary: Loc.Get("Subs_UnsubscribeOnly"));
        d.XamlRoot = XamlRoot;
        var choice = await d.ShowAsync();
        if (choice == ContentDialogResult.None) return;
        await Unsubscribe(list, plan.Unsubscribe, archive: choice == ContentDialogResult.Primary);
    }

    /// <summary>Unsubscribes one list after the other and says how; archives only what worked.</summary>
    private async Task Unsubscribe(List<JsonObject> list, List<JsonObject> targets, bool archive)
    {
        _busy = true;
        var failed = new List<string>();
        var failedIds = new HashSet<string>(StringComparer.Ordinal);
        UnsubscribeOutcome? last = null;
        foreach (var s in targets)
        {
            var id = RuleModel.Str(s, "id");
            try
            {
                var res = await Ctx.Api.SendCommandsAsync([MailCommand.Unsubscribe(RuleModel.Str(s, "threadId"))]);
                var r = res.Results.FirstOrDefault();
                if (r is null || !r.Ok) throw new PosternApiException(null, r?.Error?.Code ?? "failed", r?.Error?.Message ?? Loc.Get("MailAct_ServiceNoAnswer"));
                last = UnsubscribeOutcome.From(r.Data);
                if (last.Page is { } page) await Launcher.LaunchUriAsync(page);
                else s["unsubscribedAt"] = DateTimeOffset.UtcNow.ToString("o");
            }
            catch (Exception e)
            {
                failed.Add($"{SubscriptionModel.Name(s)}: {SettingsText.ErrorText(e)}");
                failedIds.Add(id);
            }
        }
        _busy = false;
        if (archive)
        {
            var keep = list.Where(s => !failedIds.Contains(RuleModel.Str(s, "id"))).ToList();
            if (keep.Count > 0) ArchiveAll(keep, quiet: failed.Count > 0 || targets.Count == 1, outcome: targets.Count == 1 ? last : null);
        }
        _picked.Clear();
        RenderList();
        if (failed.Count > 0) Ctx.Toast(Loc.Format("MailAct_UnsubscribeFailed", string.Join(" · ", failed)), error: true);
        else if (!archive && last is not null) Ctx.Toast(targets.Count == 1 ? last.Text(archived: false) : Loc.Format("Subs_UnsubscribedMany", SettingsText.Count(targets.Count)));
    }

    /// <summary>Archives what is still in the Inbox from these lists, with Undo.</summary>
    private void ArchiveAll(List<JsonObject> list, bool quiet = false, UnsubscribeOutcome? outcome = null)
    {
        var ids = SubscriptionModel.PlanFor(list).Archive;
        if (ids.Count == 0)
        {
            if (!quiet) Ctx.Toast(Loc.Get("Subs_NothingInInbox"));
            return;
        }
        var before = list.ToDictionary(s => s, s => s["inboxThreadIds"]?.DeepClone());
        foreach (var s in list) s["inboxThreadIds"] = new JsonArray();
        _picked.Clear();
        RenderList();
        _ = Run([MailCommand.Archive(ids)], () =>
        {
            foreach (var (s, v) in before) s["inboxThreadIds"] = v;
            RenderList();
        });
        var message = outcome is not null ? outcome.Text(archived: true)
            : ids.Count == 1 ? Loc.Get("Subs_ArchivedOne") : Loc.Format("Subs_ArchivedMany", SettingsText.Count(ids.Count));
        Ctx.Toast(message, Loc.Get("Senders_Undo"), async () =>
        {
            foreach (var (s, v) in before) s["inboxThreadIds"] = v;
            RenderList();
            await Run([MailCommand.MoveToInbox(ids)], null);
        });
    }

    /// <summary>Blocks the senders: their mail goes to Spam from now on, with Undo.</summary>
    private void Block(List<JsonObject> list)
    {
        var emails = SubscriptionModel.PlanFor(list).Block;
        if (emails.Count == 0) return;
        var changed = list.Where(s => !SubscriptionModel.Blocked(s)).ToList();
        foreach (var s in changed) s["blocked"] = true;
        _picked.Clear();
        RenderList();
        void Back()
        {
            foreach (var s in changed) s["blocked"] = false;
            RenderList();
        }
        _ = Run([.. emails.Select(e => MailCommand.Block(e, true))], Back);
        var message = emails.Count == 1 ? Loc.Format("Subs_BlockedOne", emails[0]) : Loc.Format("Subs_BlockedMany", SettingsText.Count(emails.Count));
        Ctx.Toast(message, Loc.Get("Senders_Undo"), async () =>
        {
            Back();
            await Run([.. emails.Select(e => MailCommand.Block(e, false))], null);
        });
    }

    private async Task Run(List<MailCommand> commands, Action? onFail)
    {
        try
        {
            var res = await Ctx.Api.SendCommandsAsync(commands);
            var failed = res.Results.FirstOrDefault(r => !r.Ok);
            if (failed is not null) throw new PosternApiException(null, failed.Error?.Code ?? "failed", failed.Error?.Message ?? "");
        }
        catch (Exception e)
        {
            onFail?.Invoke();
            Ctx.Toast(Loc.Format("SettingsUi_NotSaved", SettingsText.ErrorText(e)), error: true);
        }
    }
}
