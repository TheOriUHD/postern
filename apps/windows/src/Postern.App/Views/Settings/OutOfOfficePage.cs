using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Postern.Core.Localization;
using Postern.Core.Models;
using Postern.Core.Settings;
using static Postern.App.Views.Settings.SettingsUi;

namespace Postern.App.Views.Settings;

/// <summary>
/// Settings → Out of office: each mailbox with its state; a mailbox opens
/// <see cref="OutOfOfficeEditor"/>. Target "&lt;mailbox id&gt;" opens that mailbox's editor.
/// </summary>
public sealed class OutOfOfficePage : SettingsPage, ISettingsTarget
{
    private readonly StackPanel _list = new() { Spacing = 4 };
    private int _generation;

    public OutOfOfficePage(SettingsContext ctx) : base(ctx)
    {
        var p = NewPage(Loc.Get("Ooo_Title"), Loc.Get("Ooo_Subtitle"));
        AutomationProperties.SetAutomationId(_list, "ooo-list");
        p.Add(_list);
    }

    public override void OnShown() => _ = LoadAsync();

    public void OpenTarget(string target)
    {
        if (Ctx.State.Mailboxes.FirstOrDefault(m => m.Id == target) is { } mb) Open(Ctx, mb);
    }

    public static void Open(SettingsContext ctx, Mailbox mb) => ctx.Push(mb.Email, new OutOfOfficeEditor(ctx, mb));

    private async Task LoadAsync()
    {
        var mine = ++_generation;
        var boxes = Ctx.State.Mailboxes.OrderBy(m => m.SortOrder).ToList();
        _list.Children.Clear();
        if (boxes.Count == 0)
        {
            _list.Children.Add(Empty(Loc.Get("Mailboxes_Empty"), Glyphs.Mail));
            return;
        }
        var rows = new Dictionary<string, TextBlock>();
        foreach (var m in boxes)
        {
            var status = Caption(Loc.Get("Ooo_Loading"));
            rows[m.Id] = status;
            var mb = m;
            var card = ClickCard(m.Email, null, () => Open(Ctx, mb), Glyphs.Of(0xE709), "ooo-mailbox-" + m.Id, trailing: status);
            _list.Children.Add(card);
        }
        await Task.WhenAll(boxes.Select(async m =>
        {
            string text;
            try
            {
                var o = await Ctx.Api.GetOutOfOfficeAsync(m.Id);
                text = o.NeedsPermission ? Loc.Get("Ooo_StatusNeedsPermission") : OutOfOfficeText.Status(o);
            }
            catch (Exception e)
            {
                text = SettingsText.ErrorText(e);
            }
            if (mine == _generation && rows.TryGetValue(m.Id, out var t)) t.Text = text;
        }));
    }
}

/// <summary>One mailbox's out-of-office: on/off, an optional period, subject, message, and the provider's own options.</summary>
public sealed class OutOfOfficeEditor : SettingsPage
{
    private readonly Mailbox _mb;
    private readonly ContentControl _body = new() { HorizontalContentAlignment = HorizontalAlignment.Stretch, IsTabStop = false };

    public OutOfOfficeEditor(SettingsContext ctx, Mailbox mb) : base(ctx)
    {
        _mb = mb;
        var p = NewPage(Loc.Get("Ooo_Title"), mb.Email);
        p.Add(_body);
        _ = LoadAsync();
    }

    private async Task LoadAsync()
    {
        _body.Content = Spinner();
        try
        {
            Render(await Ctx.Api.GetOutOfOfficeAsync(_mb.Id));
        }
        catch (Exception e)
        {
            _body.Content = LoadError(Loc.Get("Ooo_LoadWhat"), e, () => _ = LoadAsync());
        }
    }

    private static (DateTimeOffset? Date, TimeSpan? Time) Split(DateTimeOffset? at) =>
        at is { } v ? (new DateTimeOffset(v.ToLocalTime().Date), v.ToLocalTime().TimeOfDay) : (null, null);

    private static DateTimeOffset? Join(DateTimeOffset? date, TimeSpan? time, TimeSpan fallback)
    {
        if (date is not { } d) return null;
        var local = d.Date + (time ?? fallback);
        return new DateTimeOffset(local, TimeZoneInfo.Local.GetUtcOffset(local));
    }

    private void Render(OutOfOffice o)
    {
        var root = new StackPanel { Spacing = 24 };
        if (o.NeedsPermission)
        {
            var allow = AsyncButton(Loc.Get("Ooo_Allow"), async () =>
            {
                var (ok, note) = await Services.MailboxGrants.AskAsync(Ctx.Session.Api, _mb, "mailSettings");
                Ctx.Toast(note, error: !ok);
            }, ButtonKind.Accent, id: "ooo-allow");
            root.Children.Add(Info(Loc.Get("Ooo_NeedsPermissionTitle"), Loc.Get("Ooo_NeedsPermission"), InfoBarSeverity.Warning, id: "ooo-permission", action: allow));
        }
        if (o.Error is { Length: > 0 } err) root.Children.Add(Info(null, err, InfoBarSeverity.Warning, id: "ooo-provider-note"));

        var sec = Section(root, null);
        var on = Toggle(o.Enabled, _ => { }, Loc.Get("Ooo_Enabled"), "ooo-enabled");
        sec.Children.Add(Card(Loc.Get("Ooo_Enabled"), OutOfOfficeText.Via(o.Via), on, Glyphs.Of(0xE709), id: "ooo-enabled-card"));

        // The period: optional start and end.
        var (sd, st) = Split(o.Start);
        var (ed, et) = Split(o.End);
        var ranged = new CheckBox { Content = Loc.Get("Ooo_OnlyBetween"), IsChecked = o.Start is not null || o.End is not null };
        WithId(ranged, "ooo-ranged");
        var startDate = new CalendarDatePicker { Date = sd, PlaceholderText = Loc.Get("Ooo_Now"), MinWidth = 150 };
        WithId(startDate, "ooo-start-date", Loc.Get("Ooo_StartDate"));
        var startTime = new TimePicker { SelectedTime = st, MinuteIncrement = 15, MinWidth = 0 };
        WithId(startTime, "ooo-start-time", Loc.Get("Ooo_StartTime"));
        var endDate = new CalendarDatePicker { Date = ed, PlaceholderText = Loc.Get("Ooo_UntilOff"), MinWidth = 150 };
        WithId(endDate, "ooo-end-date", Loc.Get("Ooo_EndDate"));
        var endTime = new TimePicker { SelectedTime = et, MinuteIncrement = 15, MinWidth = 0 };
        WithId(endTime, "ooo-end-time", Loc.Get("Ooo_EndTime"));
        var range = VStack(8,
            HStack(8, Caption(Loc.Get("Ooo_From")), startDate, startTime),
            HStack(8, Caption(Loc.Get("Ooo_Until")), endDate, endTime));
        foreach (var c in range.Children.OfType<StackPanel>()) foreach (var t in c.Children.OfType<TextBlock>()) { t.VerticalAlignment = VerticalAlignment.Center; t.MinWidth = 40; }
        void ShowRange() => range.Visibility = ranged.IsChecked == true ? Visibility.Visible : Visibility.Collapsed;
        ranged.Click += (_, _) => ShowRange();
        ShowRange();
        sec.Children.Add(Card(Loc.Get("Ooo_Period"), Loc.Get("Ooo_PeriodHint"), VStack(8, ranged, range), Glyphs.Clock, id: "ooo-period-card", stack: true));

        // The text.
        var subject = new TextBox { Text = o.Subject, PlaceholderText = Loc.Get("Ooo_SubjectPlaceholder"), MaxLength = 300 };
        WithId(subject, "ooo-subject", Loc.Get("Ooo_Subject"));
        if (OutOfOfficeText.HasSubject(o.Via)) sec.Children.Add(Card(Loc.Get("Ooo_Subject"), null, subject, stack: true, id: "ooo-subject-card"));
        var message = new TextBox { Text = o.Message, AcceptsReturn = true, TextWrapping = TextWrapping.Wrap, MinHeight = 140, MaxLength = 20_000, PlaceholderText = Loc.Get("Ooo_MessagePlaceholder") };
        WithId(message, "ooo-message", Loc.Get("Ooo_Message"));
        sec.Children.Add(Card(Loc.Get("Ooo_Message"), null, message, stack: true, id: "ooo-message-card"));
        var external = new TextBox { Text = o.ExternalMessage ?? "", AcceptsReturn = true, TextWrapping = TextWrapping.Wrap, MinHeight = 100, MaxLength = 20_000, PlaceholderText = Loc.Get("Ooo_ExternalPlaceholder") };
        WithId(external, "ooo-external", Loc.Get("Ooo_External"));
        if (OutOfOfficeText.HasExternal(o.Via)) sec.Children.Add(Card(Loc.Get("Ooo_External"), Loc.Get("Ooo_ExternalHint"), external, stack: true, id: "ooo-external-card"));
        ToggleSwitch? contacts = null;
        if (OutOfOfficeText.ContactsOnlyLabel(o.Via) is { } label)
        {
            contacts = Toggle(o.ContactsOnly == true, _ => { }, label, "ooo-contacts-only");
            sec.Children.Add(Card(label, null, contacts, Glyphs.People, id: "ooo-contacts-card"));
        }

        var error = Info(null, "", InfoBarSeverity.Error, id: "ooo-error");
        error.IsOpen = false;
        root.Children.Add(error);
        var save = AsyncButton(Loc.Get("Ooo_Save"), async () =>
        {
            error.IsOpen = false;
            var useRange = ranged.IsChecked == true;
            var input = o with
            {
                Enabled = on.IsOn,
                Start = useRange ? Join(startDate.Date, startTime.SelectedTime, TimeSpan.Zero) : null,
                End = useRange ? Join(endDate.Date, endTime.SelectedTime, new TimeSpan(23, 59, 0)) : null,
                Subject = subject.Text.Trim(),
                Message = message.Text.Trim(),
                ExternalMessage = OutOfOfficeText.HasExternal(o.Via) && external.Text.Trim().Length > 0 ? external.Text.Trim() : null,
                ContactsOnly = contacts is null ? null : contacts.IsOn,
            };
            if (input.Enabled && input.Message.Length == 0)
            {
                error.Message = Loc.Get("Ooo_NeedMessage");
                error.IsOpen = true;
                message.Focus(FocusState.Programmatic);
                return;
            }
            if (input.Start is { } s && input.End is { } e && e <= s)
            {
                error.Message = Loc.Get("Ooo_EndAfterStart");
                error.IsOpen = true;
                return;
            }
            try
            {
                var next = await Ctx.Api.SetOutOfOfficeAsync(_mb.Id, input);
                Render(next);
                Ctx.Session.RaiseOutOfOfficeChanged();
                Ctx.Saved(next.NeedsPermission ? Loc.Get("Ooo_NotSavedPermission") : next.Active ? Loc.Get("Ooo_SavedOn") : Loc.Get("Ooo_Saved"));
            }
            catch (Exception ex)
            {
                error.Message = SettingsText.ErrorText(ex);
                error.IsOpen = true;
            }
        }, ButtonKind.Accent, id: "ooo-save");
        var bottom = HStack(8, save);
        bottom.HorizontalAlignment = HorizontalAlignment.Right;
        root.Children.Add(bottom);
        _body.Content = root;
    }
}
