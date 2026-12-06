using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Postern.Core.Models;
using Postern.Core.Settings;

namespace Postern.App.Views.Settings;

/// <summary>
/// Settings → Mailboxes (web: Mail.tsx MailboxSettings): one group of cards per mailbox with its
/// status (live from the change feed), colour, sender name, notifications, pause, download again,
/// update sign-in and remove; "Add mailbox" opens the add flow. Targets: "add",
/// "reconnect:&lt;mailbox id&gt;".
/// </summary>
public sealed class MailboxesPage : SettingsPage, ISettingsTarget
{
    private readonly ContentControl _body = new() { HorizontalContentAlignment = HorizontalAlignment.Stretch, IsTabStop = false };
    private readonly StackPanel _list = new() { Spacing = 24 };
    private readonly KeyedRows _rows;
    private readonly Dictionary<string, MailboxView> _views = [];
    private readonly Optimistic<Mailbox> _ov = new(m => m.Id);
    private readonly HashSet<string> _details = [];
    private List<Mailbox> _current = [];
    private string? _pendingTarget;
    private bool _moving;

    public MailboxesPage(SettingsContext ctx) : base(ctx)
    {
        var p = NewPage("Mailboxes", "The mail accounts you've connected. Your mail stays with Gmail, Outlook and the rest; your Hub keeps the sign-ins and settings for all your devices.");
        p.Actions.Children.Add(SettingsUi.Button("Add mailbox", () => _ = AddAsync(), ButtonKind.Accent, Glyphs.Add, "mailboxes-add"));
        AutomationProperties.SetAutomationId(_list, "mailboxes-list");
        _rows = new KeyedRows(_list);
        p.Body.Children.Add(_body);
        Hook(() => Ctx.Session.NavigationChanged += Refresh, () => Ctx.Session.NavigationChanged -= Refresh);
        Hook(() => Ctx.Session.ConnectionChanged += Refresh, () => Ctx.Session.ConnectionChanged -= Refresh);
        Refresh();
    }

    public override void OnShown() => Refresh();

    public void OpenTarget(string target)
    {
        if (target == "add")
        {
            _ = AddAsync();
            return;
        }
        if (target.StartsWith("reconnect", StringComparison.Ordinal))
        {
            var at = target.IndexOfAny([':', '=', '/']);
            var id = at < 0 ? "" : target[(at + 1)..];
            if (Cur(id) is null)
            {
                // The mailboxes may not have arrived yet: open it once they have.
                if (Ctx.State.User is null) _pendingTarget = target;
                return;
            }
            _ = ReconnectAsync(id);
        }
    }

    private Mailbox? Cur(string id) => _current.FirstOrDefault(m => m.Id == id);

    private static IEnumerable<Mailbox> Order(IEnumerable<Mailbox> ms) => ms.OrderBy(m => m.SortOrder).ThenBy(m => m.Email, StringComparer.OrdinalIgnoreCase);

    private void Refresh()
    {
        // Right after signing in the synced lists are still empty: show that they are loading.
        if (Ctx.State.User is null)
        {
            _body.Content = SettingsUi.Spinner();
            return;
        }
        _current = _ov.Merge(Ctx.State.Mailboxes, Order);
        if (_current.Count == 0)
        {
            _body.Content = SettingsUi.Empty("No mailboxes yet. Add Gmail, Outlook, iCloud, Fastmail or any other mail account.", Glyphs.Mail);
        }
        else
        {
            if (!ReferenceEquals(_body.Content, _list)) _body.Content = _list;
            foreach (var gone in _views.Keys.Except(_current.Select(m => m.Id)).ToList()) _views.Remove(gone);
            _rows.Sync(_current.Select(mb => (mb.Id, "", (Func<FrameworkElement>)(() => View(mb.Id).Root))));
            for (var i = 0; i < _current.Count; i++) View(_current[i].Id).Update(_current[i], i, _current.Count);
        }
        if (_pendingTarget is { } t)
        {
            _pendingTarget = null;
            OpenTarget(t);
        }
    }

    private MailboxView View(string id)
    {
        if (!_views.TryGetValue(id, out var v)) _views[id] = v = new MailboxView(this, id);
        return v;
    }

    /// <summary>One mailbox: its cards, each rebuilt only when what it shows changed.</summary>
    private sealed class MailboxView
    {
        private readonly MailboxesPage _page;

        public MailboxView(MailboxesPage page, string id)
        {
            _page = page;
            Root = new StackPanel { Spacing = 4 };
            AutomationProperties.SetAutomationId(Root, "mailboxes-group-" + id);
            Parts = new KeyedRows(Root);
        }

        public StackPanel Root { get; }
        public KeyedRows Parts { get; }

        public void Update(Mailbox mb, int index, int count)
        {
            AutomationProperties.SetName(Root, mb.Email);
            Parts.Sync(
            [
                ("head", $"{mb.Email}|{mb.ProviderLabel}|{mb.Status}|{mb.StatusMessage}|{mb.LastSyncAt:O}|{Math.Round(mb.Backfill.Progress * 100)}|{mb.Color}", () => _page.Head(mb)),
                ("color", mb.Color, () => _page.ColorRow(mb)),
                ("name", mb.DisplayName, () => _page.NameRow(mb)),
                ("notify", mb.Notify, () => _page.NotifyRow(mb)),
                ("actions", $"{mb.Status == "paused"}|{index}|{count}|{mb.Email}", () => _page.ActionsRow(mb, index, count)),
            ]);
        }
    }

    // ───────────────────────────── cards ──

    private FrameworkElement Head(Mailbox mb)
    {
        var id = mb.Id;
        var st = SettingsText.MailboxStatus(mb.Status, mb.StatusMessage, mb.Backfill.Progress);
        var dot = SettingsUi.Dot(mb.Color, 14);
        dot.VerticalAlignment = VerticalAlignment.Top;
        dot.Margin = new Thickness(2, 4, 0, 0);
        var email = SettingsUi.Text(mb.Email, "BodyStrongTextBlockStyle");
        var text = $"{mb.ProviderLabel} · {st.Text}";
        if (mb.LastSyncAt is { } at && mb.Status == "live") text += $" · checked {SettingsText.InSentence(SettingsText.ListDate(at))}";
        var status = SettingsUi.Caption(text);
        status.Foreground = st.Tone switch
        {
            "ok" => SettingsUi.Res("SystemFillColorSuccessBrush"),
            "error" => SettingsUi.Res("SystemFillColorCriticalBrush"),
            _ => SettingsUi.Res("TextFillColorSecondaryBrush"),
        };
        AutomationProperties.SetAutomationId(status, "mailboxes-status-" + id);
        AutomationProperties.SetLiveSetting(status, Microsoft.UI.Xaml.Automation.Peers.AutomationLiveSetting.Polite);
        UIElement line = status;
        if (st.Tone is "error" or "warn")
        {
            var icon = SettingsUi.Icon(st.Tone == "error" ? Glyphs.Error : Glyphs.Warning, 13);
            icon.Foreground = SettingsUi.Res(st.Tone == "error" ? "SystemFillColorCriticalBrush" : "SystemFillColorCautionBrush");
            icon.VerticalAlignment = VerticalAlignment.Top;
            icon.Margin = new Thickness(0, 2, 0, 0);
            var g = new Grid { ColumnSpacing = 6 };
            g.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
            g.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
            g.Children.Add(icon);
            Grid.SetColumn(status, 1);
            g.Children.Add(status);
            line = g;
        }
        var texts = SettingsUi.VStack(2, email, line);
        if (st.Details is { } details)
        {
            var mono = SettingsUi.Mono(details, 12);
            mono.Visibility = _details.Contains(id) ? Visibility.Visible : Visibility.Collapsed;
            mono.Foreground = SettingsUi.Res("TextFillColorSecondaryBrush");
            AutomationProperties.SetAutomationId(mono, "mailboxes-details-" + id);
            var toggle = SettingsUi.Link("Technical details", () =>
            {
                var show = !_details.Contains(id);
                if (show) _details.Add(id);
                else _details.Remove(id);
                mono.Visibility = show ? Visibility.Visible : Visibility.Collapsed;
            }, "mailboxes-details-toggle-" + id);
            toggle.FontSize = 12;
            toggle.Margin = new Thickness(0, 2, 0, 0);
            texts.Children.Add(toggle);
            texts.Children.Add(mono);
        }
        if (mb.Status == "backfilling")
        {
            var pct = Math.Round(mb.Backfill.Progress * 100);
            var bar = new ProgressBar { Minimum = 0, Maximum = 100, Value = pct, Margin = new Thickness(0, 6, 0, 0), MaxWidth = 360, HorizontalAlignment = HorizontalAlignment.Left, Width = 360 };
            if (SettingsValidation.HexColor(mb.Color) is not null) bar.Foreground = SettingsUi.BrushOf(mb.Color);
            AutomationProperties.SetName(bar, "Download progress");
            AutomationProperties.SetAutomationId(bar, "mailboxes-progress-" + id);
            texts.Children.Add(bar);
        }
        var head = new Grid { ColumnSpacing = 14 };
        head.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        head.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        head.Children.Add(dot);
        Grid.SetColumn(texts, 1);
        head.Children.Add(texts);
        Button? reconnect = mb.Status == "auth_error"
            ? SettingsUi.Button("Reconnect", () => _ = ReconnectAsync(id), ButtonKind.Accent, id: "mailboxes-reconnect-" + id)
            : null;
        var card = SettingsUi.Card(head, null, reconnect, id: "mailboxes-row-" + id);
        AutomationProperties.SetName(card, $"{mb.Email}, {st.Text}");
        return card;
    }

    private FrameworkElement ColorRow(Mailbox mb)
    {
        var id = mb.Id;
        var picker = SettingsUi.ColorPicker(mb.Color, c =>
        {
            View(id).Parts.SetSig("color", c);
            _ = UpdateAsync(id, new JsonObject { ["color"] = c }, m => m with { Color = c }, m => m is null || m.Color.Equals(c, StringComparison.OrdinalIgnoreCase));
        }, "Mailbox color", "mailboxes-color-" + id);
        return SettingsUi.Card("Color", null, picker, Glyphs.Of(0xE790));
    }

    private FrameworkElement NameRow(Mailbox mb)
    {
        var id = mb.Id;
        var box = SettingsUi.SavedTextBox(Ctx, mb.DisplayName, async v =>
        {
            await Ctx.Api.SendJsonAsync(HttpMethod.Patch, $"/api/v1/mailboxes/{Uri.EscapeDataString(id)}", new JsonObject { ["displayName"] = v });
            View(id).Parts.SetSig("name", v);
            _ov.Settled(_ov.Add(id, m => m is null ? null : m with { DisplayName = v }, m => m is null || m.DisplayName == v));
        }, "Sender name", id: "mailboxes-name-" + id);
        return SettingsUi.Card("Sender name", "The name people see on mail you send from this mailbox.", box, Glyphs.Contact);
    }

    private FrameworkElement NotifyRow(Mailbox mb)
    {
        var id = mb.Id;
        var choice = SettingsUi.Choice(
            [("default", "Use my default"), ("all", "All new mail"), ("vip", "VIPs only"), ("none", "None")],
            mb.Notify,
            v =>
            {
                View(id).Parts.SetSig("notify", v);
                _ = UpdateAsync(id, new JsonObject { ["notify"] = v }, m => m with { Notify = v }, m => m is null || m.Notify == v);
            },
            "Notifications", "mailboxes-notify-" + id);
        return SettingsUi.Card("Notifications", null, choice, Glyphs.Bell);
    }

    private FrameworkElement ActionsRow(Mailbox mb, int index, int count)
    {
        var id = mb.Id;
        var paused = mb.Status == "paused";
        var pause = SettingsUi.Button(paused ? "Resume" : "Pause", () => _ = TogglePauseAsync(id), ButtonKind.Subtle, paused ? Glyphs.Play : Glyphs.Pause, "mailboxes-pause-" + id);
        var resync = SettingsUi.Button("Download again…", () => _ = ResyncAsync(id), ButtonKind.Subtle, Glyphs.Refresh, "mailboxes-resync-" + id);
        var signIn = SettingsUi.Button("Update sign-in", () => _ = ReconnectAsync(id), ButtonKind.Subtle, Glyphs.Key, "mailboxes-update-signin-" + id);
        var remove = SettingsUi.Button("Remove…", () => _ = RemoveAsync(id), ButtonKind.Standard, Glyphs.Delete, "mailboxes-remove-" + id);
        Button? more = count > 1
            ? SettingsUi.MoreButton($"More actions for {mb.Email}", "mailboxes-more-" + id,
                new SettingsUi.MenuItem("Move up", () => _ = MoveAsync(id, -1), Glyphs.ChevronUp, Enabled: index > 0, Id: "mailboxes-move-up-" + id),
                new SettingsUi.MenuItem("Move down", () => _ = MoveAsync(id, 1), Glyphs.ChevronDown, Enabled: index < count - 1, Id: "mailboxes-move-down-" + id))
            : null;
        var row = SettingsKit.RightRow(4, pause, resync, signIn, remove, more);
        var b = SettingsUi.CardBorder(row, new Thickness(12, 8, 12, 8));
        b.MinHeight = 0;
        AutomationProperties.SetAutomationId(b, "mailboxes-actions-" + id);
        return b;
    }

    // ───────────────────────────── actions ──

    /// <summary>Shows the change at once; puts the old value back and says why when it can't be saved.</summary>
    private async Task<bool> UpdateAsync(string id, JsonObject patch, Func<Mailbox, Mailbox> apply, Func<Mailbox?, bool> caughtUp)
    {
        var e = _ov.Add(id, m => m is null ? null : apply(m), caughtUp);
        Refresh();
        try
        {
            await Ctx.Api.SendJsonAsync(HttpMethod.Patch, $"/api/v1/mailboxes/{Uri.EscapeDataString(id)}", patch);
            _ov.Settled(e);
            Refresh();
            return true;
        }
        catch (Exception ex)
        {
            _ov.Drop(e);
            Refresh();
            Ctx.Toast($"That wasn't saved. {SettingsText.ErrorText(ex)}", error: true);
            return false;
        }
    }

    private async Task TogglePauseAsync(string id)
    {
        if (Cur(id) is not { } mb) return;
        var paused = mb.Status == "paused";
        var ok = await UpdateAsync(id, new JsonObject { ["paused"] = !paused },
            m => m with { Status = paused ? "connecting" : "paused" },
            m => m is null || (paused ? m.Status != "paused" : m.Status == "paused"));
        if (ok) Ctx.Toast(paused ? $"{mb.Email} is getting mail again." : $"{mb.Email} is paused. No new mail is fetched.");
    }

    private async Task ResyncAsync(string id)
    {
        if (Cur(id) is not { } mb) return;
        await SettingsKit.ConfirmRunAsync(Ctx,
            $"Download {mb.Email} again?",
            $"All mail of this mailbox is fetched again from {mb.ProviderLabel}. Nothing is deleted, but it can take a while and uses data.",
            "Download again", danger: false,
            $"Downloading {mb.Email} again.",
            () => Ctx.Api.SendJsonAsync(HttpMethod.Post, $"/api/v1/mailboxes/{Uri.EscapeDataString(id)}/resync"));
    }

    private async Task RemoveAsync(string id)
    {
        if (Cur(id) is not { } mb) return;
        await SettingsKit.ConfirmRunAsync(Ctx,
            $"Remove {mb.Email}?",
            $"Its mail disappears from Postern on all your devices. Nothing is deleted at {mb.ProviderLabel}.",
            "Remove mailbox", danger: true,
            $"{mb.Email} was removed.",
            async () =>
            {
                await Ctx.Api.SendJsonAsync(HttpMethod.Delete, $"/api/v1/mailboxes/{Uri.EscapeDataString(id)}");
                _ov.Settled(_ov.Add(id, _ => null, m => m is null));
                Refresh();
            });
    }

    private async Task ReconnectAsync(string id)
    {
        if (Cur(id) is not { } mb) return;
        var outcome = await ReconnectDialog.ShowAsync(Ctx, mb, updated =>
        {
            _ov.Settled(_ov.Add(id, m => m is null ? null : updated, m => m is null || m.Status == updated.Status));
            Refresh();
        });
        // Microsoft signs in with a code here: the add-mailbox dialog runs that step, starting at this address.
        if (outcome == ReconnectDialog.Outcome.MicrosoftCode) await AddMailboxDialog.ShowAsync(Ctx, mb.Email, "microsoft", ["oauth_device"]);
    }

    private Task AddAsync() => AddMailboxDialog.ShowAsync(Ctx);

    /// <summary>Moves a mailbox one place up or down (its order in the sidebar and lists).</summary>
    private async Task MoveAsync(string id, int by)
    {
        if (_moving) return;
        var index = _current.FindIndex(m => m.Id == id);
        var changes = SettingsKit.Reorder(_current, index, by, m => m.SortOrder);
        if (changes.Count == 0) return;
        _moving = true;
        var entries = changes.Select(c => _ov.Add(c.Item.Id, m => m is null ? null : m with { SortOrder = c.Order }, m => m is null || m.SortOrder == c.Order)).ToList();
        Refresh();
        try
        {
            await Task.WhenAll(changes.Select(c => Ctx.Api.SendJsonAsync(HttpMethod.Patch, $"/api/v1/mailboxes/{Uri.EscapeDataString(c.Item.Id)}", new JsonObject { ["sortOrder"] = c.Order })));
            foreach (var e in entries) _ov.Settled(e);
        }
        catch (Exception ex)
        {
            foreach (var e in entries) _ov.Drop(e);
            Ctx.Toast($"The order wasn't changed. {SettingsText.ErrorText(ex)}", error: true);
        }
        finally
        {
            _moving = false;
            Refresh();
        }
    }
}
