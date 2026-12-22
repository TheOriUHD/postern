using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Postern.App.Services;
using Postern.Core.Api;
using Postern.Core.Compose;
using Postern.Core.Localization;
using Postern.Core.Models;

namespace Postern.App.Views;

/// <summary>
/// Recipient warnings (batch 2E, Postern.Core RecipientChecks): addresses outside the sender's
/// organisation get an amber chip and a line above the fields; Reply all to many people, Reply all
/// after a Bcc and big open lists say so; "Confirm before sending" asks with the counts.
/// </summary>
public sealed partial class ComposeWindow
{
    private readonly StackPanel _recipNotes = new() { Spacing = 2, Padding = new Thickness(16, 6, 16, 6), Visibility = Visibility.Collapsed };
    private (IReadOnlyList<Address> To, IReadOnlyList<Address> Cc)? _originalRecipients;
    private RecipientReport? _recipReport;

    private void InitRecipientChecks()
    {
        AutomationProperties.SetAutomationId(_recipNotes, "ComposeRecipientNotes");
        AutomationProperties.SetLiveSetting(_recipNotes, Microsoft.UI.Xaml.Automation.Peers.AutomationLiveSetting.Polite);
        _to.Changed += UpdateRecipientChecks;
        _cc.Changed += UpdateRecipientChecks;
        _bcc.Changed += UpdateRecipientChecks;
        _session.SettingsChanged += OnRecipientSettingsChanged;
        Closed += (_, _) => _session.SettingsChanged -= OnRecipientSettingsChanged;
    }

    private void OnRecipientSettingsChanged() => DispatcherQueue.TryEnqueue(UpdateRecipientChecks);

    /// <summary>Every address of the user: mailboxes, identities and the account.</summary>
    private IEnumerable<string> OwnAddresses() =>
        _session.State.Mailboxes.Select(m => m.Email).Concat(_identities.Select(i => i.Email))
            .Append(_session.State.User?.Email ?? "").Where(e => e.Length > 0);

    private string IdentityEmail() =>
        CurrentIdentity?.Email ?? _session.State.Mailboxes.FirstOrDefault()?.Email ?? "";

    private RecipientReport RecipientCheck() => RecipientChecks.Check(IdentityEmail(), _to.Value, _cc.Value, _bcc.Value,
        _session.SettingBool("warnExternalRecipients", false), _replyMode == "replyAll", OwnAddresses(), _originalRecipients);

    private void UpdateRecipientChecks()
    {
        if (!_loaded) return;
        var r = _recipReport = RecipientCheck();
        Func<string, bool>? external = r.External.Count > 0 ? r.IsExternal : null;
        var tip = r.OrgDomain is { } d ? Loc.Format("Recip_ExternalTip", d) : null;
        _to.SetExternal(external, tip);
        _cc.SetExternal(external, tip);
        _bcc.SetExternal(external, tip);
        var notes = r.Notes();
        _recipNotes.Children.Clear();
        foreach (var n in notes)
        {
            var icon = new FontIcon { Glyph = "\uE7BA", FontSize = 12, Margin = new Thickness(0, 2, 8, 0), VerticalAlignment = VerticalAlignment.Top };
            _brushes.Set(icon, FontIcon.ForegroundProperty, "SystemFillColorCautionBrush");
            var text = new TextBlock { Text = n, FontSize = 12, TextWrapping = TextWrapping.Wrap };
            _brushes.Set(text, TextBlock.ForegroundProperty, "TextFillColorSecondaryBrush");
            var row = new Grid { ColumnDefinitions = { new ColumnDefinition { Width = GridLength.Auto }, new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) } } };
            Grid.SetColumn(text, 1);
            row.Children.Add(icon);
            row.Children.Add(text);
            AutomationProperties.SetName(row, n);
            _recipNotes.Children.Add(row);
        }
        _recipNotes.Visibility = notes.Count > 0 ? Visibility.Visible : Visibility.Collapsed;
    }

    /// <summary>Reply all: the To and Cc of the message answered, to tell whether the user was only Bcc'd.</summary>
    private async Task LoadOriginalRecipientsAsync()
    {
        var mid = _inReplyToMessageId ?? _req.MessageId;
        if (_replyMode != "replyAll" || mid is null || _session.Api is not { } api) return;
        try
        {
            var threadId = _threadId ?? _req.ThreadId ?? await ThreadOfMessageAsync(mid);
            if (threadId is null) return;
            var detail = await api.GetThreadAsync(threadId);
            if (detail.Messages.FirstOrDefault(m => m.Id == mid) is not { } m) return;
            _originalRecipients = (m.To, m.Cc);
            UpdateRecipientChecks();
        }
        catch (PosternApiException e)
        {
            Log.Info("compose: original recipients: " + e.Message);
        }
    }

    /// <summary>"Send this message?" when Confirm before sending is on. True to go on.</summary>
    private async Task<bool> ConfirmRecipientsAsync()
    {
        if (!_session.SettingBool("confirmBeforeSend", false)) return true;
        var r = RecipientCheck();
        return await ConfirmAsync(Loc.Get("Recip_ConfirmTitle"), r.ConfirmText(), Loc.Get("Compose_Send"));
    }
}
