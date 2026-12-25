using System.Globalization;
using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Controls.Primitives;
using Microsoft.UI.Xaml.Input;
using Microsoft.UI.Xaml.Media;
using Postern.App.Services;
using Postern.Core.Api;
using Postern.Core.Compose;
using Postern.Core.Localization;
using Postern.Core.Models;
using Postern.Core.Settings;

namespace Postern.App.Views;

/// <summary>
/// Read receipts, reactions, conversation clean up, "No reply yet" nudges, the person card and the
/// end of a send-and-archive (web: ThreadView, MessageCard, NudgeSection, PersonCard).
/// </summary>
public sealed partial class MailPage
{
    private List<Nudge> _nudges = [];
    private bool _nudgesOpen = File.Exists(NudgesOpenFile), _nudgesAll;
    /// <summary>"No reply yet" is one slim row until opened; this file remembers that it was.</summary>
    private static string NudgesOpenFile => Path.Combine(AppPaths.Root, "nudges-open");
    private static bool _reactionHintShown;

    private IEnumerable<string> Caps() => AppCaps.Of(_s);

    private void InitFeatures()
    {
        ComposeWindow.ArchivedBySend += OnArchivedBySend;
        Unloaded += (_, _) => ComposeWindow.ArchivedBySend -= OnArchivedBySend;
        MsgReact.Click += (_, _) => ShowReactPalette();
        AutomationProperties.SetName(MsgReact, Loc.Get("Reaction_React"));
        ToolTipService.SetToolTip(MsgReact, Loc.Get("Reaction_React"));
        MsgFrom.Tapped += (_, e) => OpenPersonFromHeader(e, from: true);
        MsgAvatar.Tapped += (_, e) => OpenPersonFromHeader(e, from: true);
        MsgTo.Tapped += (_, e) => OpenPersonFromHeader(e, from: false);
        ToolTipService.SetToolTip(MsgFrom, Loc.Get("Person_ShowCardTip"));
        ToolTipService.SetToolTip(MsgTo, Loc.Get("Person_ShowCardTip"));
    }

    /// <summary>Reaction mails are not cards of their own: they show as chips on the message they react to.</summary>
    private static List<Message> ShownMessages(ThreadDetail d) => FeatureRules.Visible(d.Messages);

    /// <summary>The parts of the shown message that come with this batch: read-receipt bar, React, reaction chips.</summary>
    private void ShowMessageExtras(Message m, MessageBody? body)
    {
        MsgReact.Visibility = FeatureRules.CanReact(Caps(), m, OwnAddresses()) ? Visibility.Visible : Visibility.Collapsed;
        ShowReactions(m);
        ShowReadReceipt(m, body);
    }

    private IEnumerable<string> OwnAddresses() =>
        _s.State.Mailboxes.Select(x => x.Email).Append(_s.State.User?.Email ?? "").Where(x => x.Length > 0);

    // ──────────────────────────────────────────── read receipts ──

    private void ShowReadReceipt(Message m, MessageBody? body)
    {
        if (body?.ReadReceipt is not { State: "pending" } || !Caps().Contains(Core.Models.Caps.ReadReceipts))
        {
            ReceiptBar.IsOpen = false;
            return;
        }
        PinTheme(ReceiptBar);
        ReceiptBar.Message = Loc.Format("Receipt_Asked", m.From.Display);
        var send = new Button { Content = Loc.Get("Receipt_Send") };
        AutomationProperties.SetAutomationId(send, "ReceiptSend");
        var no = new Button { Content = Loc.Get("Receipt_DontSend") };
        AutomationProperties.SetAutomationId(no, "ReceiptDontSend");
        send.Click += async (_, _) => await AnswerReceiptAsync(m, true);
        no.Click += async (_, _) => await AnswerReceiptAsync(m, false);
        ReceiptBar.Content = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 8, Margin = new Thickness(0, 0, 0, 10), Children = { send, no } };
        ReceiptBar.IsOpen = true;
    }

    private async Task AnswerReceiptAsync(Message m, bool send)
    {
        if (_s.Api is not { } api) return;
        ReceiptBar.IsOpen = false;
        try
        {
            var state = await api.AnswerReadReceiptAsync(m.Id, send);
            ShowNote(Loc.Get(state == "sent" ? "Receipt_Sent" : "Receipt_Declined"));
            // The cached body must not ask again.
            if (_detail?.NewestBody is { MessageId: var id } nb && id == m.Id)
                _detail = _detail with { NewestBody = nb with { ReadReceipt = nb.ReadReceipt! with { State = state } } };
        }
        catch (PosternApiException e)
        {
            ShowNote(SettingsText.ErrorText(e), error: true);
            if (_shownMessage?.Id == m.Id) ReceiptBar.IsOpen = true;
        }
    }

    // ────────────────────────────────────────────── reactions ──

    private void ShowReactPalette()
    {
        if (_shownMessage is not { } m) return;
        var f = new Flyout { Placement = FlyoutPlacementMode.BottomEdgeAlignedRight };
        var row = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 2 };
        AutomationProperties.SetAutomationId(row, "ReactPalette");
        foreach (var emoji in FeatureRules.ReactionPalette)
        {
            var b = new Button { Content = new TextBlock { Text = emoji, FontSize = 20 }, Background = Ui.Transparent, BorderThickness = new Thickness(0), Padding = new Thickness(8, 4, 8, 4) };
            AutomationProperties.SetName(b, Loc.Format("Reaction_ReactWith", emoji));
            AutomationProperties.SetAutomationId(b, "React-" + emoji);
            b.Click += async (_, _) =>
            {
                f.Hide();
                await ReactAsync(m, emoji);
            };
            row.Children.Add(b);
        }
        f.Content = row;
        f.ShowAt(MsgReact);
    }

    /// <summary>POST /messages/{id}/react: an outbox item, with the usual undo window.</summary>
    private async Task ReactAsync(Message m, string emoji)
    {
        if (_s.Api is not { } api) return;
        try
        {
            var item = await api.ReactAsync(m.Id, emoji);
            var outboxId = (string?)item?["id"];
            var provider = _s.State.Mailbox(m.MailboxId)?.Provider;
            var text = Loc.Format("Reaction_Sent", emoji);
            if (!_reactionHintShown && !FeatureRules.ReactionIsNative(provider))
            {
                _reactionHintShown = true;
                text += " " + Loc.Get("Reaction_Hint");
            }
            var undo = _s.AccountSettings["undoSendSeconds"] is JsonValue v && v.TryGetValue<int>(out var n) ? Math.Clamp(n, 0, 60) : 10;
            if (outboxId is not null && undo > 0)
                ShowNote(text, ms: Math.Max(undo * 1000, 6000), actionLabel: Loc.Get("MailAct_Undo"), action: () => TakeBackReactionAsync(outboxId));
            else ShowNote(text);
        }
        catch (PosternApiException e)
        {
            ShowNote(SettingsText.ErrorText(e), error: true);
        }
    }

    /// <summary>Undo: the reaction leaves the outbox (and the draft it turns back into is not kept).</summary>
    private async Task TakeBackReactionAsync(string outboxId)
    {
        if (_s.Api is not { } api) return;
        try
        {
            var d = await api.SendJsonAsync(HttpMethod.Post, "/api/v1/outbox/" + Uri.EscapeDataString(outboxId) + "/cancel");
            if ((string?)d?["id"] is { Length: > 0 } draftId)
                await api.SendJsonAsync(HttpMethod.Delete, "/api/v1/drafts/" + Uri.EscapeDataString(draftId));
            ShowNote(Loc.Get("Reaction_TakenBack"));
        }
        catch (PosternApiException e)
        {
            ShowNote(e.Code == "network" ? SettingsText.ErrorText(e) : Loc.Get("Compose_TooLateToUndo"), error: true);
        }
    }

    /// <summary>"👍 2" chips under the message; one you haven't given adds yours.</summary>
    private void ShowReactions(Message m)
    {
        ReactionChips.Children.Clear();
        var list = Caps().Contains(Core.Models.Caps.Reactions) ? m.Reactions ?? [] : [];
        var canReact = FeatureRules.CanReact(Caps(), m, OwnAddresses());
        foreach (var r in list.Where(r => r.Emoji.Length > 0))
        {
            var (label, names) = FeatureRules.ReactionChip(r);
            var b = new ToggleButton { Content = new TextBlock { Text = label }, IsChecked = r.Mine, Padding = new Thickness(10, 2, 10, 3), CornerRadius = new CornerRadius(12), MinHeight = 0 };
            AutomationProperties.SetAutomationId(b, "ReactionChip");
            AutomationProperties.SetName(b, $"{label}: {names}");
            ToolTipService.SetToolTip(b, names);
            if (canReact && !r.Mine)
                b.Click += async (_, _) =>
                {
                    b.IsChecked = false;
                    await ReactAsync(m, r.Emoji);
                };
            else b.IsHitTestVisible = false;
            ReactionChips.Children.Add(b);
        }
        ReactionChips.Visibility = ReactionChips.Children.Count > 0 ? Visibility.Visible : Visibility.Collapsed;
    }

    // ──────────────────────────────────────────────── clean up ──

    /// <summary>"Clean up conversation" in the conversation's menu (3+ messages, capability threadCleanup).</summary>
    private MenuFlyoutItem? CleanUpItem(string threadId) =>
        _detail is { } d && FeatureRules.CanCleanUp(Caps(), ShownMessages(d).Count(m => !m.IsDraft))
            ? Item(Loc.Get("Cleanup_Menu"), "\uE74D", () => CleanUpAsync(threadId), auto: "MenuCleanup")
            : null;

    private async Task CleanUpAsync(string threadId)
    {
        if (_s.Api is not { } api) return;
        try
        {
            var ids = await api.CleanUpThreadAsync(threadId, dryRun: true);
            if (ids.Count == 0)
            {
                ShowNote(Loc.Get("Cleanup_Nothing"), ms: 6000);
                return;
            }
            if (!await ConfirmAsync(Loc.Get("Cleanup_Title"), Loc.Plural("Cleanup_Confirm", ids.Count), Loc.Get("Cleanup_Button"))) return;
            var moved = await api.CleanUpThreadAsync(threadId, dryRun: false);
            ShowNote(Loc.Plural("Cleanup_Done", moved.Count));
            if (_shownThreadId == threadId) await LoadThreadAsync(threadId, keepMessage: false);
        }
        catch (PosternApiException e)
        {
            ShowNote(SettingsText.ErrorText(e), error: true);
        }
    }

    // ──────────────────────────────────────────────── nudges ──

    private bool NudgesWanted => FeatureRules.NudgesShown(Caps(), _s.SettingBool("nudges", true), _query.View,
        filtered: _query.Mailbox is not null || _query.Split is not null || !string.IsNullOrEmpty(_query.Q));

    /// <summary>GET /nudges with the inbox list; shown at the top of the unfiltered Inbox.</summary>
    private async Task LoadNudgesAsync()
    {
        if (!NudgesWanted || _s.Api is not { } api)
        {
            _nudges = [];
            BuildNudges();
            return;
        }
        try
        {
            var list = await api.GetNudgesAsync();
            // In a space: only its mailboxes' conversations.
            if (_query.Space is { } space && _s.State.Spaces.FirstOrDefault(x => x.Id == space) is { } sp)
                list = [.. list.Where(n => n.Thread.MailboxIds.Any(sp.MailboxIds.Contains))];
            _nudges = list;
        }
        catch (PosternApiException e)
        {
            Log.Info("nudges: " + e.Message);
            _nudges = [];
        }
        if (!NudgesWanted) _nudges = [];
        BuildNudges();
    }

    private void BuildNudges()
    {
        NudgesHost.Children.Clear();
        if (_nudges.Count == 0)
        {
            NudgesHost.Visibility = Visibility.Collapsed;
            return;
        }
        NudgesHost.Visibility = Visibility.Visible;
        var head = new Button { HorizontalAlignment = HorizontalAlignment.Stretch, HorizontalContentAlignment = HorizontalAlignment.Left, Background = Ui.Transparent, BorderThickness = new Thickness(0), Padding = new Thickness(12, 2, 12, 2), MinHeight = 26 };
        var headRow = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 8 };
        headRow.Children.Add(new TextBlock { Text = Loc.Get("Nudge_Title"), Style = (Style)Application.Current.Resources["BodyStrongTextBlockStyle"] });
        headRow.Children.Add(new TextBlock { Text = _nudges.Count.ToString(CultureInfo.CurrentCulture), Foreground = (Brush)Application.Current.Resources["TextFillColorSecondaryBrush"], VerticalAlignment = VerticalAlignment.Center });
        headRow.Children.Add(new FontIcon { Glyph = _nudgesOpen ? "\uE70D" : "\uE76C", FontSize = 10, VerticalAlignment = VerticalAlignment.Center });
        head.Content = headRow;
        AutomationProperties.SetAutomationId(head, "NudgesHeader");
        AutomationProperties.SetName(head, $"{Loc.Get("Nudge_Title")}, {_nudges.Count}");
        head.Click += (_, _) =>
        {
            _nudgesOpen = !_nudgesOpen;
            try
            {
                if (_nudgesOpen) File.WriteAllText(NudgesOpenFile, "");
                else File.Delete(NudgesOpenFile);
            }
            catch (IOException e)
            {
                Log.Info("nudges: " + e.Message);
            }
            BuildNudges();
        };
        NudgesHost.Children.Add(head);
        if (!_nudgesOpen) return;
        var shown = _nudgesAll ? _nudges : _nudges.Take(FeatureRules.NudgeRows).ToList();
        foreach (var n in shown) NudgesHost.Children.Add(NudgeRow(n));
        if (!_nudgesAll && _nudges.Count > FeatureRules.NudgeRows)
        {
            var all = new HyperlinkButton { Content = Loc.Format("Nudge_ShowAll", _nudges.Count), Margin = new Thickness(8, 0, 0, 4) };
            AutomationProperties.SetAutomationId(all, "NudgesShowAll");
            all.Click += (_, _) =>
            {
                _nudgesAll = true;
                BuildNudges();
            };
            NudgesHost.Children.Add(all);
        }
    }

    private UIElement NudgeRow(Nudge n)
    {
        var grid = new Grid { ColumnSpacing = 4 };
        grid.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        grid.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        var open = new Button { HorizontalAlignment = HorizontalAlignment.Stretch, HorizontalContentAlignment = HorizontalAlignment.Stretch, Background = Ui.Transparent, BorderThickness = new Thickness(0), Padding = new Thickness(12, 4, 4, 4) };
        var texts = new StackPanel();
        var top = new Grid { ColumnSpacing = 8 };
        top.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        top.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        top.Children.Add(new TextBlock { Text = FeatureRules.NudgeTo(n), Style = (Style)Application.Current.Resources["BodyStrongTextBlockStyle"], TextTrimming = TextTrimming.CharacterEllipsis });
        var when = new TextBlock { Text = FeatureRules.SentAgo(n.SentAt, DateTimeOffset.Now), Style = (Style)Application.Current.Resources["CaptionTextBlockStyle"], Foreground = (Brush)Application.Current.Resources["TextFillColorSecondaryBrush"], VerticalAlignment = VerticalAlignment.Center };
        Grid.SetColumn(when, 1);
        top.Children.Add(when);
        texts.Children.Add(top);
        var subject = string.IsNullOrWhiteSpace(n.Thread.Subject) ? Loc.Get("Mail_NoSubject") : n.Thread.Subject;
        texts.Children.Add(new TextBlock { Text = subject, TextTrimming = TextTrimming.CharacterEllipsis, Foreground = (Brush)Application.Current.Resources["TextFillColorSecondaryBrush"] });
        open.Content = texts;
        AutomationProperties.SetAutomationId(open, "NudgeRow");
        AutomationProperties.SetName(open, $"{FeatureRules.NudgeTo(n)}, {subject}, {when.Text}");
        open.Click += async (_, _) => await OpenThreadAsync(n.Thread.Id);
        grid.Children.Add(open);

        var menu = new StackPanel { Orientation = Orientation.Horizontal, VerticalAlignment = VerticalAlignment.Center };
        var remind = new Button { Content = new FontIcon { Glyph = Glyph.Bell, FontSize = 12 }, Background = Ui.Transparent, BorderThickness = new Thickness(0), Padding = new Thickness(8) };
        AutomationProperties.SetName(remind, Loc.Get("Nudge_Remind"));
        AutomationProperties.SetAutomationId(remind, "NudgeRemind");
        ToolTipService.SetToolTip(remind, Loc.Get("Nudge_Remind"));
        remind.Flyout = FollowUpMenuFor([n.Thread.Id]);
        menu.Children.Add(remind);
        var dismiss = new Button { Content = new FontIcon { Glyph = Glyph.Cancel, FontSize = 10 }, Background = Ui.Transparent, BorderThickness = new Thickness(0), Padding = new Thickness(8) };
        AutomationProperties.SetName(dismiss, Loc.Get("Nudge_Dismiss"));
        AutomationProperties.SetAutomationId(dismiss, "NudgeDismiss");
        ToolTipService.SetToolTip(dismiss, Loc.Get("Nudge_Dismiss"));
        dismiss.Click += async (_, _) => await DismissNudgeAsync(n);
        menu.Children.Add(dismiss);
        Grid.SetColumn(menu, 1);
        grid.Children.Add(menu);
        return grid;
    }

    private async Task DismissNudgeAsync(Nudge n)
    {
        _nudges.Remove(n);
        BuildNudges();
        try
        {
            if (_s.Api is { } api) await api.DismissNudgeAsync(n.Thread.Id);
        }
        catch (PosternApiException e)
        {
            ShowNote(SettingsText.ErrorText(e), error: true);
            await LoadNudgesAsync();
        }
    }

    /// <summary>"Remind me…" on a nudge: the conversation's follow-up presets (the existing follow-up action).</summary>
    private MenuFlyout FollowUpMenuFor(IReadOnlyList<string> ids)
    {
        var f = new MenuFlyout();
        f.Opening += (_, _) =>
        {
            f.Items.Clear();
            var now = DateTime.Now;
            foreach (var p in Postern.Core.Commands.Presets.FollowUp(now))
            {
                var at = p.Local;
                f.Items.Add(Item(p.Label, Glyph.Bell, async () =>
                {
                    await FollowUp(ids, at);
                    await LoadNudgesAsync();
                }));
            }
        };
        return f;
    }

    // ───────────────────────────────────────────── person card ──

    private void OpenPersonFromHeader(TappedRoutedEventArgs e, bool from)
    {
        if (_shownMessage is not { } m) return;
        e.Handled = true;
        if (from)
        {
            _ = ShowPersonAsync(m.From);
            return;
        }
        var people = m.To.Concat(m.Cc).Where(a => a.Email.Length > 0).DistinctBy(a => a.Email.ToLowerInvariant()).ToList();
        if (people.Count == 1)
        {
            _ = ShowPersonAsync(people[0]);
            return;
        }
        var f = new MenuFlyout();
        foreach (var a in people)
        {
            var who = a;
            f.Items.Add(Item(a.Name is { Length: > 0 } n ? $"{n} <{a.Email}>" : a.Email, "\uE77B", () => ShowPersonAsync(who), auto: "PersonPick"));
        }
        f.ShowAt(MsgTo);
    }

    private Task ShowPersonAsync(Address who) =>
        PersonCardDialog.ShowAsync(_s, who, new PersonCardDialog.Host(XamlRoot, ActualTheme, OpenThreadAsync, OpenAttachmentAsync, t => ShowNote(t)));

    // ───────────────────────────────────────── send and archive ──

    /// <summary>A reply went out with "Send and archive": the conversation leaves the list like an archive.</summary>
    private void OnArchivedBySend(AppSession s, string threadId)
    {
        if (s != _s) return;
        DispatcherQueue.TryEnqueue(() =>
        {
            if (_query.View is "inbox" && _threads?.Rows.Any(t => t.Id == threadId) == true) RemoveFromList([threadId]);
            else if (_shownThreadId == threadId && _query.View is "inbox") MoveOnFrom(threadId, [threadId]);
        });
    }
}
