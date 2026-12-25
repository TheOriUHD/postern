using Microsoft.UI.Dispatching;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Postern.Core.Api;
using Postern.Core.Localization;
using Postern.Core.Models;
using Postern.Core.Settings;

namespace Postern.App.Views;

/// <summary>
/// Quick Steps (rules run by hand): buttons in the reading toolbar, a "Quick Steps" menu, the
/// palette and Ctrl+Shift+1–9; and the out-of-office banner over the list.
/// </summary>
public sealed partial class MailPage
{
    private List<QuickStep> _quickSteps = [];
    private int _quickGen;
    private DispatcherQueueTimer? _automationTimer;
    private readonly List<(Mailbox Mailbox, OutOfOffice Ooo)> _oooActive = [];
    private int _oooGen;
    private int _oooMailboxCount = -1;
    private string? _oooDismissed;

    private bool HubHasRules => _s.State.Hub?.Capabilities.Contains("rules") == true;

    private void InitQuickSteps()
    {
        _s.RulesChanged += OnRulesChanged;
        _s.OutOfOfficeChanged += OnOutOfOfficeChanged;
        _s.NavigationChanged += OnNavigationForAutomation;
        Unloaded += (_, _) =>
        {
            _s.RulesChanged -= OnRulesChanged;
            _s.OutOfOfficeChanged -= OnOutOfOfficeChanged;
            _s.NavigationChanged -= OnNavigationForAutomation;
            _automationTimer?.Stop();
        };
        Loaded += (_, _) =>
        {
            _ = RefreshQuickStepsAsync();
            _ = RefreshOutOfOfficeAsync();
            // Out-of-office periods start and end by themselves; rules change on other devices.
            _automationTimer ??= DispatcherQueue.CreateTimer();
            _automationTimer.Interval = TimeSpan.FromMinutes(10);
            _automationTimer.IsRepeating = true;
            _automationTimer.Tick -= OnAutomationTimer;
            _automationTimer.Tick += OnAutomationTimer;
            _automationTimer.Start();
        };
        OutOfOfficeBar.CloseButtonClick += (_, _) => _oooDismissed = OooKey();
    }

    private void OnRulesChanged() => _ = RefreshQuickStepsAsync();
    private void OnOutOfOfficeChanged() => _ = RefreshOutOfOfficeAsync();

    private void OnAutomationTimer(DispatcherQueueTimer t, object o)
    {
        _ = RefreshQuickStepsAsync();
        _ = RefreshOutOfOfficeAsync();
    }

    /// <summary>The mailboxes (and the Hub's capabilities) arrive after sign-in: look once they're there.</summary>
    private void OnNavigationForAutomation()
    {
        if (_s.State.Mailboxes.Count == _oooMailboxCount) return;
        _oooMailboxCount = _s.State.Mailboxes.Count;
        _ = RefreshQuickStepsAsync();
        _ = RefreshOutOfOfficeAsync();
    }

    // ─────────────────────────────────────────── Quick Steps ──

    private async Task RefreshQuickStepsAsync()
    {
        var mine = ++_quickGen;
        List<QuickStep> next = [];
        if (_s.Api is { } api && HubHasRules)
        {
            try
            {
                var r = await api.GetJsonAsync("/api/v1/rules");
                next = QuickSteps.From(RuleModel.ObjList(r?["rules"]));
            }
            catch (PosternApiException)
            {
                return; // keep what we had
            }
        }
        if (mine != _quickGen || next.SequenceEqual(_quickSteps)) return;
        _quickSteps = next;
        _readerBarKey = null;
        BuildReaderBar();
    }

    /// <summary>The key part for the reading toolbar: it is rebuilt when the toolbar Quick Steps change.</summary>
    private string QuickStepsKey => string.Join(",", _quickSteps.Where(q => q.Toolbar).Select(q => q.Id + q.Name + q.Icon));

    /// <summary>Toolbar buttons for the Quick Steps marked "show in toolbar", then the "Quick Steps" menu.</summary>
    private void AddQuickStepsToReaderBar(IReadOnlyList<string> ids)
    {
        if (!HubHasRules) return;
        var toolbar = _quickSteps.Where(q => q.Toolbar).ToList();
        if (toolbar.Count > 0) ReaderBar.PrimaryCommands.Add(new AppBarSeparator());
        foreach (var q in toolbar)
        {
            var step = q;
            var b = new AppBarButton { Label = q.Name, Icon = new FontIcon { Glyph = Settings.RuleEditorPage.QuickStepGlyph(q.Icon) } };
            AutomationProperties.SetAutomationId(b, "ReaderQuickStep-" + q.Id);
            var hint = q.Shortcut is { } n ? Loc.Format("QuickStep_KeyHint", n) : "";
            ToolTipService.SetToolTip(b, hint.Length > 0 ? $"{q.Name} ({hint})" : q.Name);
            b.Click += async (_, _) => await RunQuickStepAsync(step, ids);
            ReaderBar.PrimaryCommands.Add(b);
        }
        var menu = new MenuFlyout();
        menu.Opening += (_, _) => FillQuickStepMenu(menu.Items, ids);
        var more = new AppBarButton { Label = Loc.Get("QuickStep_Menu"), Icon = new FontIcon { Glyph = Settings.RuleEditorPage.QuickStepGlyph("bolt") }, Flyout = menu };
        AutomationProperties.SetAutomationId(more, "ReaderQuickSteps");
        ToolTipService.SetToolTip(more, Loc.Get("QuickStep_Menu"));
        ReaderBar.PrimaryCommands.Add(more);
    }

    /// <summary>Every Quick Step, then "New Quick Step…" and "Manage Quick Steps…".</summary>
    private void FillQuickStepMenu(IList<MenuFlyoutItemBase> items, IReadOnlyList<string> ids)
    {
        items.Clear();
        foreach (var q in _quickSteps)
        {
            var step = q;
            var i = new MenuFlyoutItem { Text = q.Name, Icon = new FontIcon { Glyph = Settings.RuleEditorPage.QuickStepGlyph(q.Icon) } };
            if (q.Shortcut is { } n) i.KeyboardAcceleratorTextOverride = Loc.Format("QuickStep_KeyHint", n);
            AutomationProperties.SetAutomationId(i, "MenuQuickStep-" + q.Id);
            i.Click += async (_, _) => await RunQuickStepAsync(step, ids);
            items.Add(i);
        }
        if (_quickSteps.Count == 0) items.Add(new MenuFlyoutItem { Text = Loc.Get("QuickStep_None"), IsEnabled = false });
        items.Add(new MenuFlyoutSeparator());
        var add = new MenuFlyoutItem { Text = Loc.Get("QuickStep_New"), Icon = new FontIcon { Glyph = Glyph.Add } };
        AutomationProperties.SetAutomationId(add, "MenuQuickStepNew");
        add.Click += (_, _) => Settings.SettingsWindow.Open(_s, "rules/new-quick-step");
        items.Add(add);
        var manage = new MenuFlyoutItem { Text = Loc.Get("QuickStep_Manage") };
        manage.Click += (_, _) => Settings.SettingsWindow.Open(_s, "rules");
        items.Add(manage);
    }

    /// <summary>Runs a Quick Step on conversations: "Archive newsletters: done" with a link to Rule activity (where it can be undone).</summary>
    private async Task RunQuickStepAsync(QuickStep q, IReadOnlyList<string> ids)
    {
        if (ids.Count == 0)
        {
            ShowNote(Loc.Get("QuickStep_NoSelection"), ms: 2500);
            return;
        }
        if (_s.Api is not { } api) return;
        try
        {
            var r = await api.RunRuleOnThreadsAsync(q.Id, ids);
            ShowNote(QuickSteps.DoneText(q, r), actionLabel: Loc.Get("QuickStep_Activity"), action: () =>
            {
                Settings.SettingsWindow.Open(_s, "rule-activity");
                return Task.CompletedTask;
            });
        }
        catch (PosternApiException e)
        {
            ShowNote(Loc.Format("QuickStep_Failed", q.Name, SettingsText.ErrorText(e)), error: true);
        }
    }

    /// <summary>Ctrl+Shift+1–9 on the open or selected conversations.</summary>
    private bool RunQuickStepShortcut(int digit)
    {
        if (!HubHasRules || QuickSteps.ForShortcut(_quickSteps, digit) is not { } q) return false;
        _ = RunQuickStepAsync(q, Targets());
        return true;
    }

    /// <summary>"Quick Step: Archive newsletters" palette entries (only when there's a conversation to act on).</summary>
    private IEnumerable<(string Label, string Keys, Func<Task> Run)> QuickStepPaletteEntries()
    {
        foreach (var q in _quickSteps)
        {
            var step = q;
            yield return (Loc.Format("QuickStep_Palette", q.Name), q.Shortcut is { } n ? Loc.Format("QuickStep_KeyHint", n) : "", () => RunQuickStepAsync(step, Targets()));
        }
    }

    // ─────────────────────────────────────────── out of office ──

    private string OooKey() => string.Join(",", _oooActive.Select(x => x.Mailbox.Id + x.Ooo.End));

    private async Task RefreshOutOfOfficeAsync()
    {
        var mine = ++_oooGen;
        if (_s.Api is not { } api) return;
        var boxes = _s.State.Mailboxes.ToList();
        var found = await Task.WhenAll(boxes.Select(async m =>
        {
            try
            {
                return (m, o: (OutOfOffice?)await api.GetOutOfOfficeAsync(m.Id));
            }
            catch (PosternApiException)
            {
                return (m, o: null); // an older Hub, or the provider is away
            }
        }));
        if (mine != _oooGen) return;
        _oooActive.Clear();
        _oooActive.AddRange(found.Where(x => x.o is { Active: true }).Select(x => (x.m, x.o!)));
        ShowOutOfOfficeBar();
    }

    private void ShowOutOfOfficeBar()
    {
        if (_oooActive.Count == 0 || OooKey() == _oooDismissed)
        {
            OutOfOfficeBar.IsOpen = false;
            return;
        }
        var (mb, o) = _oooActive[0];
        OutOfOfficeBar.Title = "";
        OutOfOfficeBar.Message = OutOfOfficeText.Banner(mb.Email, o) + (_oooActive.Count > 1 ? " " + Loc.Plural("Ooo_BannerMore", _oooActive.Count - 1) : "");
        var off = new Button { Content = Loc.Get("Ooo_TurnOff") };
        AutomationProperties.SetAutomationId(off, "OutOfOfficeTurnOff");
        off.Click += async (_, _) =>
        {
            off.IsEnabled = false;
            try
            {
                await _s.Api!.SetOutOfOfficeAsync(mb.Id, o with { Enabled = false });
                ShowNote(Loc.Format("Ooo_TurnedOff", mb.Email));
            }
            catch (PosternApiException e)
            {
                ShowNote(Loc.Format("Ooo_NotTurnedOff", SettingsText.ErrorText(e)), error: true);
            }
            await RefreshOutOfOfficeAsync();
        };
        OutOfOfficeBar.ActionButton = off;
        OutOfOfficeBar.IsOpen = true;
    }
}
