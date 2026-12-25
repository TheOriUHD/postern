using System.Globalization;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Controls.Primitives;
using Microsoft.UI.Xaml.Media;
using Postern.Core.Api;
using Postern.Core.Commands;
using Postern.Core.Display;
using Postern.Core.Localization;
using Postern.Core.Models;
using Postern.Core.Settings;

namespace Postern.App.Views;

/// <summary>
/// The invite card above a message with a calendar invite: when and where, how it repeats,
/// Going / Maybe / Can't go (with a note, or without telling the organizer), Propose new time,
/// conflicts from the mailbox's calendar ("Connect calendar" when it isn't connected), Add to
/// Calendar (the .ics opened in the default calendar app), and Remove from calendar for a canceled
/// event. The .ics attachment itself stays hidden.
/// </summary>
public sealed partial class MailPage
{
    private int _inviteGen;
    private string _inviteNote = "";
    private bool _inviteSilent;

    private static Style Res(string key) => (Style)Application.Current.Resources[key];
    private static Brush ThemeBrush(string key) => (Brush)Application.Current.Resources[key];

    private static TextBlock InviteCaption(string text, string? auto = null)
    {
        var t = new TextBlock { Text = text, Style = Res("CaptionTextBlockStyle"), TextWrapping = TextWrapping.Wrap };
        if (auto is not null) AutomationProperties.SetAutomationId(t, auto);
        return t;
    }

    private void ShowInvite(Message m)
    {
        var mine = ++_inviteGen;
        if (m.Invite is not { } inv)
        {
            InviteCard.Visibility = Visibility.Collapsed;
            return;
        }
        _inviteNote = "";
        _inviteSilent = false;
        var canceled = inv.Method.Equals("CANCEL", StringComparison.OrdinalIgnoreCase);
        var request = inv.Method.Equals("REQUEST", StringComparison.OrdinalIgnoreCase) && !inv.Counter;
        var start = inv.Start.ToLocalTime();
        var when = inv.AllDay
            ? start.ToString("D", CultureInfo.CurrentCulture)
            : start.ToString("f", CultureInfo.CurrentCulture) + (inv.End is { } end ? " – " + end.ToLocalTime().ToString(end.ToLocalTime().Date == start.Date ? "t" : "f", CultureInfo.CurrentCulture) : "");
        var tile = new Border
        {
            Width = 52, Height = 56, CornerRadius = new CornerRadius(6), Background = ThemeBrush("PosternAccentBrush"), VerticalAlignment = VerticalAlignment.Top,
            Child = new StackPanel
            {
                VerticalAlignment = VerticalAlignment.Center,
                Children =
                {
                    new TextBlock { Text = start.ToString("MMM", CultureInfo.CurrentCulture).ToUpper(CultureInfo.CurrentCulture), FontSize = 11, Foreground = Ui.Brush("#ffffff"), HorizontalAlignment = HorizontalAlignment.Center },
                    new TextBlock { Text = start.Day.ToString(CultureInfo.CurrentCulture), FontSize = 22, FontWeight = Microsoft.UI.Text.FontWeights.SemiBold, Foreground = Ui.Brush("#ffffff"), HorizontalAlignment = HorizontalAlignment.Center },
                },
            },
        };
        var info = new StackPanel { Spacing = 2 };
        var title = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 8 };
        title.Children.Add(new TextBlock { Text = string.IsNullOrEmpty(inv.Summary) ? Loc.Get("MailInvite_Title") : inv.Summary, Style = Res("BodyStrongTextBlockStyle"), TextWrapping = TextWrapping.Wrap });
        if (canceled) title.Children.Add(new Border { CornerRadius = new CornerRadius(8), Padding = new Thickness(6, 1, 6, 2), Background = Ui.Brush("#c42b1c"), Child = new TextBlock { Text = Loc.Get("MailInvite_Canceled"), FontSize = 11, Foreground = Ui.Brush("#ffffff") } });
        info.Children.Add(title);
        info.Children.Add(InviteCaption(when));
        if (!string.IsNullOrEmpty(inv.Location)) info.Children.Add(InviteCaption(inv.Location));
        // How it repeats: the whole series, or one occurrence of it.
        if (inv.RecurrenceId is not null) info.Children.Add(InviteCaption(Loc.Get("Invite_OneOccurrence"), "InviteRepeat"));
        else if (inv.Recurring) info.Children.Add(InviteCaption(InviteText.RepeatSummary(inv.Rrule), "InviteRepeat"));
        if (inv.Counter)
            info.Children.Add(InviteCaption(Loc.Format("Invite_CounterFrom", m.From.Name is { Length: > 0 } n ? n : m.From.Email), "InviteCounter"));
        var going = inv.Attendees.Count(a => a.Status == "accepted");
        var parts = new List<string>();
        if (inv.Attendees.Count > 0) parts.Add(Loc.Plural("MailInvite_Invited", inv.Attendees.Count));
        if (going > 0) parts.Add(Loc.Plural("MailInvite_Going", going));
        if (inv.Organizer is { } org) parts.Add(Loc.Format("MailInvite_OrganizedBy", string.IsNullOrEmpty(org.Name) ? org.Email : org.Name));
        if (parts.Count > 0)
        {
            var who = InviteCaption(string.Join(" · ", parts));
            who.Foreground = ThemeBrush("TextFillColorSecondaryBrush");
            info.Children.Add(who);
        }

        // Conflicts from the mailbox's calendar (filled in when they arrive).
        var conflicts = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 6, Visibility = Visibility.Collapsed, Margin = new Thickness(0, 4, 0, 0) };
        AutomationProperties.SetAutomationId(conflicts, "InviteConflicts");
        info.Children.Add(conflicts);

        var actions = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 6, Margin = new Thickness(0, 8, 0, 0) };
        if (request && !canceled)
        {
            foreach (var (label, value) in new[] { (Loc.Get("MailInvite_Going"), "accepted"), (Loc.Get("MailInvite_Maybe"), "tentative"), (Loc.Get("MailInvite_CantGo"), "declined") })
            {
                var b = new ToggleButton { Content = label, IsChecked = inv.MyStatus == value };
                AutomationProperties.SetAutomationId(b, "Rsvp-" + value);
                var v = value;
                b.Click += async (_, _) =>
                {
                    b.IsChecked = inv.MyStatus == v; // the answer shows once the Hub has it
                    await RespondToInvite(m, v);
                };
                actions.Children.Add(b);
            }
            actions.Children.Add(InviteMoreButton(m, inv));
        }
        if (canceled)
        {
            var remove = new Button { Content = Loc.Get("Invite_RemoveFromCalendar") };
            AutomationProperties.SetAutomationId(remove, "InviteRemove");
            remove.Click += async (_, _) =>
            {
                remove.IsEnabled = false;
                await RemoveInviteEventAsync(m);
                remove.IsEnabled = true;
            };
            actions.Children.Add(remove);
        }
        else
        {
            var add = new HyperlinkButton { Content = Loc.Get("Invite_AddToCalendar"), Padding = new Thickness(6, 4, 6, 4) };
            AutomationProperties.SetAutomationId(add, "InviteAddToCalendar");
            add.Click += async (_, _) => await AddInviteToCalendarAsync(m);
            actions.Children.Add(add);
        }
        if (actions.Children.Count > 0) info.Children.Add(actions);

        // The note and "don't send a response", shown once picked from the ⋯ menu.
        var noteBox = new TextBox { PlaceholderText = Loc.Get("Invite_NotePlaceholder"), AcceptsReturn = true, TextWrapping = TextWrapping.Wrap, MaxWidth = 420, HorizontalAlignment = HorizontalAlignment.Left, Visibility = Visibility.Collapsed, Margin = new Thickness(0, 6, 0, 0) };
        AutomationProperties.SetName(noteBox, Loc.Get("Invite_AddNote"));
        AutomationProperties.SetAutomationId(noteBox, "InviteNote");
        noteBox.TextChanged += (_, _) => _inviteNote = noteBox.Text;
        info.Children.Add(noteBox);
        var silent = new CheckBox { Content = Loc.Get("Invite_DontSend"), Visibility = Visibility.Collapsed };
        AutomationProperties.SetAutomationId(silent, "InviteDontSend");
        silent.Click += (_, _) => _inviteSilent = silent.IsChecked == true;
        info.Children.Add(silent);
        _showInviteNote = () =>
        {
            noteBox.Visibility = Visibility.Visible;
            noteBox.Focus(FocusState.Programmatic);
        };
        _showInviteSilent = () =>
        {
            silent.Visibility = Visibility.Visible;
            silent.IsChecked = _inviteSilent = true;
        };

        var grid = new Grid { ColumnSpacing = 14 };
        grid.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        grid.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        grid.Children.Add(tile);
        Grid.SetColumn(info, 1);
        grid.Children.Add(info);
        InviteCard.Child = grid;
        PinTheme(InviteCard);
        InviteCard.Visibility = Visibility.Visible;
        if (!canceled && !inv.Counter) _ = LoadConflictsAsync(m, conflicts, mine);
    }

    private Action? _showInviteNote;
    private Action? _showInviteSilent;

    /// <summary>⋯ beside the answers: Add a note, Propose new time, Don't send a response.</summary>
    private Button InviteMoreButton(Message m, CalendarInvite inv)
    {
        var menu = new MenuFlyout();
        var note = new MenuFlyoutItem { Text = Loc.Get("Invite_AddNote"), Icon = new FontIcon { Glyph = "\uE70F" } };
        AutomationProperties.SetAutomationId(note, "InviteMenuNote");
        note.Click += (_, _) => _showInviteNote?.Invoke();
        menu.Items.Add(note);
        var propose = new MenuFlyoutItem { Text = Loc.Get("Invite_ProposeTime"), Icon = new FontIcon { Glyph = "\uE823" } };
        AutomationProperties.SetAutomationId(propose, "InviteMenuPropose");
        propose.Click += async (_, _) => await ProposeTimeAsync(m, inv);
        menu.Items.Add(propose);
        var silent = new MenuFlyoutItem { Text = Loc.Get("Invite_DontSend"), Icon = new FontIcon { Glyph = "\uE8F8" } };
        AutomationProperties.SetAutomationId(silent, "InviteMenuDontSend");
        silent.Click += (_, _) => _showInviteSilent?.Invoke();
        menu.Items.Add(silent);
        var b = new Button { Content = new FontIcon { Glyph = "\uE712", FontSize = 14 }, Flyout = menu, Padding = new Thickness(8, 6, 8, 6) };
        AutomationProperties.SetName(b, Loc.Get("Invite_More"));
        AutomationProperties.SetAutomationId(b, "InviteMore");
        ToolTipService.SetToolTip(b, Loc.Get("Invite_More"));
        return b;
    }

    public async Task RespondToInvite(Message m, string response)
    {
        var cmd = MailCommand.RespondToInvite(m.Id, response, _inviteNote, sendResponse: !_inviteSilent);
        var (_, result) = await _runner.RunAsync("", [cmd], undoable: false);
        if (result is null) return;
        ShowNote(InviteText.AnsweredText(response, PosternApiClient.InviteResult(result.Results.FirstOrDefault())));
        if (_shownThreadId is { } id) _ = LoadThreadAsync(id, keepMessage: true);
    }

    /// <summary>"Propose new time": start and end, prefilled with the invite's, and a note.</summary>
    private async Task ProposeTimeAsync(Message m, CalendarInvite inv)
    {
        if (XamlRoot is null) return;
        var s0 = inv.Start.ToLocalTime();
        var e0 = (inv.End ?? inv.Start.AddHours(1)).ToLocalTime();
        var startDate = new CalendarDatePicker { Date = s0.Date, MinWidth = 150 };
        var startTime = new TimePicker { SelectedTime = s0.TimeOfDay, MinuteIncrement = 5, MinWidth = 0 };
        var endDate = new CalendarDatePicker { Date = e0.Date, MinWidth = 150 };
        var endTime = new TimePicker { SelectedTime = e0.TimeOfDay, MinuteIncrement = 5, MinWidth = 0 };
        AutomationProperties.SetName(startDate, Loc.Get("Invite_StartDate"));
        AutomationProperties.SetName(startTime, Loc.Get("Invite_StartTime"));
        AutomationProperties.SetName(endDate, Loc.Get("Invite_EndDate"));
        AutomationProperties.SetName(endTime, Loc.Get("Invite_EndTime"));
        AutomationProperties.SetAutomationId(startDate, "ProposeStartDate");
        AutomationProperties.SetAutomationId(endDate, "ProposeEndDate");
        var comment = new TextBox { Text = _inviteNote, PlaceholderText = Loc.Get("Invite_NotePlaceholder"), AcceptsReturn = true, TextWrapping = TextWrapping.Wrap, MinHeight = 60 };
        AutomationProperties.SetName(comment, Loc.Get("Invite_AddNote"));
        AutomationProperties.SetAutomationId(comment, "ProposeNote");
        var err = new TextBlock { Foreground = ThemeBrush("SystemFillColorCriticalBrush"), TextWrapping = TextWrapping.Wrap, Visibility = Visibility.Collapsed };
        static StackPanel Row(string label, params UIElement[] items)
        {
            var p = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 8 };
            p.Children.Add(new TextBlock { Text = label, VerticalAlignment = VerticalAlignment.Center, MinWidth = 48 });
            foreach (var i in items) p.Children.Add(i);
            return p;
        }
        var content = new StackPanel { Spacing = 12, Width = 440 };
        content.Children.Add(new TextBlock { Text = Loc.Get("Invite_ProposeIntro"), TextWrapping = TextWrapping.Wrap });
        content.Children.Add(Row(Loc.Get("Invite_Starts"), startDate, startTime));
        content.Children.Add(Row(Loc.Get("Invite_Ends"), endDate, endTime));
        content.Children.Add(comment);
        content.Children.Add(err);
        var d = new ContentDialog
        {
            Title = Loc.Get("Invite_ProposeTime"),
            Content = content,
            PrimaryButtonText = Loc.Get("Invite_ProposeSend"),
            CloseButtonText = Loc.Get("SettingsUi_Cancel"),
            DefaultButton = ContentDialogButton.Primary,
            XamlRoot = XamlRoot,
            RequestedTheme = ActualTheme,
            Style = Application.Current.Resources["DefaultContentDialogStyle"] as Style,
        };
        AutomationProperties.SetAutomationId(d, "ProposeDialog");
        static DateTimeOffset? At(CalendarDatePicker dp, TimePicker tp)
        {
            if (dp.Date is not { } day) return null;
            var local = day.Date + (tp.SelectedTime ?? TimeSpan.Zero);
            return new DateTimeOffset(local, TimeZoneInfo.Local.GetUtcOffset(local));
        }
        d.PrimaryButtonClick += async (dialog, args) =>
        {
            var deferral = args.GetDeferral();
            try
            {
                var s = At(startDate, startTime);
                var e = At(endDate, endTime);
                if (s is null || e is null || e <= s)
                {
                    err.Text = Loc.Get("Invite_EndAfterStart");
                    err.Visibility = Visibility.Visible;
                    args.Cancel = true;
                    return;
                }
                var (_, result) = await _runner.RunAsync("", [MailCommand.ProposeInviteTime(m.Id, s.Value, e.Value, comment.Text)], undoable: false);
                if (result is null)
                {
                    args.Cancel = true; // the runner said why
                    return;
                }
                ShowNote(InviteText.ProposedText(PosternApiClient.InviteResult(result.Results.FirstOrDefault())));
                if (_shownThreadId is { } id) _ = LoadThreadAsync(id, keepMessage: true);
            }
            finally
            {
                deferral.Complete();
            }
        };
        await d.ShowAsync();
    }

    private async Task RemoveInviteEventAsync(Message m)
    {
        var (_, result) = await _runner.RunAsync("", [MailCommand.RemoveInviteEvent(m.Id)], undoable: false);
        if (result is null) return;
        var r = PosternApiClient.InviteResult(result.Results.FirstOrDefault());
        if (r?.Calendar == "not_connected" && MailboxOf(m) is { Calendar: "available" } mb)
            ShowNote(InviteText.RemovedText(r), actionLabel: Loc.Get("Invite_ConnectCalendar"), action: () => ConnectCalendarAsync(mb));
        else
            ShowNote(InviteText.RemovedText(r), error: r?.Calendar == "failed");
    }

    private Mailbox? MailboxOf(Message m) => _s.State.Mailboxes.FirstOrDefault(x => x.Id == m.MailboxId);

    private async Task ConnectCalendarAsync(Mailbox mb)
    {
        var (ok, note) = await Services.MailboxGrants.AskAsync(_s.Api, mb, "calendar");
        ShowNote(note, error: !ok);
    }

    /// <summary>"Conflicts with: Team sync 10:00–11:00", "No conflicts", or "Connect calendar".</summary>
    private async Task LoadConflictsAsync(Message m, StackPanel row, int gen)
    {
        if (_s.Api is not { } api) return;
        InviteConflicts c;
        try
        {
            c = await api.GetInviteConflictsAsync(m.Id);
        }
        catch (PosternApiException)
        {
            return; // an older Hub: no row
        }
        if (gen != _inviteGen) return;
        row.Children.Clear();
        if (InviteText.ConflictLine(c) is { } line)
        {
            var clash = c.Conflicts.Count > 0;
            var brush = ThemeBrush(clash ? "SystemFillColorCautionBrush" : "SystemFillColorSuccessBrush");
            row.Children.Add(new FontIcon { Glyph = clash ? "\uE7BA" : "\uE73E", FontSize = 12, Foreground = brush, VerticalAlignment = VerticalAlignment.Center });
            var t = InviteCaption(line, "InviteConflictText");
            t.Foreground = brush;
            row.Children.Add(t);
        }
        else if (c.Calendar == "not_connected" && MailboxOf(m) is { } mb)
        {
            var link = new HyperlinkButton { Content = Loc.Get("Invite_ConnectCalendar"), Padding = new Thickness(0), FontSize = 12 };
            AutomationProperties.SetAutomationId(link, "InviteConnectCalendar");
            link.Click += async (_, _) => await ConnectCalendarAsync(mb);
            row.Children.Add(InviteCaption(Loc.Get("Invite_ConflictsUnknown")));
            row.Children.Add(link);
        }
        row.Visibility = row.Children.Count > 0 ? Visibility.Visible : Visibility.Collapsed;
    }

    /// <summary>"Add to Calendar": the invite's .ics into a temporary file, opened by the default calendar app.</summary>
    private async Task AddInviteToCalendarAsync(Message m)
    {
        if (_s.Api is not { } api) return;
        try
        {
            var ics = await api.GetInviteIcsAsync(m.Id);
            var dir = Path.Combine(Path.GetTempPath(), "Postern", "invites");
            Directory.CreateDirectory(dir);
            var safe = string.Concat((m.Invite?.Summary is { Length: > 0 } s ? s : "invite").Select(ch => Path.GetInvalidFileNameChars().Contains(ch) ? '_' : ch));
            if (safe.Length > 60) safe = safe[..60];
            var path = Path.Combine(dir, $"{safe}-{m.Id.GetHashCode():x8}.ics");
            await File.WriteAllTextAsync(path, ics, new System.Text.UTF8Encoding(false));
            var file = await Windows.Storage.StorageFile.GetFileFromPathAsync(path);
            if (!await Windows.System.Launcher.LaunchFileAsync(file)) ShowNote(Loc.Get("Invite_NoCalendarApp"), error: true);
        }
        catch (PosternApiException e)
        {
            ShowNote(Loc.Format("Invite_AddFailed", SettingsText.ErrorText(e)), error: true);
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException or System.Runtime.InteropServices.COMException)
        {
            ShowNote(Loc.Format("Invite_AddFailed", SettingsText.ErrorText(e)), error: true);
        }
    }
}
