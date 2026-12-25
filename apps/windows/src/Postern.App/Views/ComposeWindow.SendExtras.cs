using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Controls.Primitives;
using Postern.App.Services;
using Postern.Core.Api;
using Postern.Core.Compose;
using Postern.Core.Localization;
using Postern.Core.Models;
using Postern.Core.Settings;

namespace Postern.App.Views;

/// <summary>
/// Send and archive, read receipts, template placeholders and files, and large files shared as
/// OneDrive / Google Drive links (web: Composer.tsx; protocol sendAndArchive, readReceipts,
/// templateAttachments, cloudLinks).
/// </summary>
public sealed partial class ComposeWindow
{
    /// <summary>Raised once a "Send and archive" message is accepted: the mail window lets the conversation go like an archive.</summary>
    public static event Action<AppSession, string>? ArchivedBySend;

    private Button? _sendArchive;
    private bool? _requestReceipt;
    /// <summary>The send-later menu's "Archive after sending" (null: not chosen in this window yet).</summary>
    private bool? _archiveLater;
    private readonly List<(string Key, string Name)> _sharing = [];


    private bool SendAndArchiveShown => FeatureRules.SendAndArchiveShown(Capabilities(), _session.SettingBool("sendAndArchive", false), _replyMode);

    // ──────────────────────────────────────────── send and archive ──

    /// <summary>The button next to Send (replies and forwards, setting on).</summary>
    private Button BuildSendArchiveButton()
    {
        var b = new Button { Content = Icon("\uE7B8"), Padding = new Thickness(10, 6, 10, 6), Margin = new Thickness(0, 0, 8, 0), VerticalAlignment = VerticalAlignment.Stretch, Visibility = Visibility.Collapsed };
        Id(b, "ComposeSendArchive", Loc.Get("Compose_SendArchive"));
        ToolTipService.SetToolTip(b, Loc.Get("Compose_SendArchiveTip"));
        b.Click += async (_, _) => await SendAsync(null, archive: true);
        _sendArchive = b;
        return b;
    }

    /// <summary>Shown once the message knows it is a reply; follows the setting while the window is open.</summary>
    private void UpdateSendArchive()
    {
        if (_sendArchive is null) return;
        _sendArchive.Visibility = SendAndArchiveShown ? Visibility.Visible : Visibility.Collapsed;
    }

    /// <summary>Ctrl+Shift+Enter: send and archive where offered, else a plain send.</summary>
    private Task SendArchiveKeyAsync() => SendAsync(null, archive: SendAndArchiveShown);

    /// <summary>"Archive after sending" at the top of the send-later menu (replies and forwards only).</summary>
    private void AddArchiveLaterToggle(MenuFlyout f)
    {
        if (!Capabilities().Contains(Caps.SendAndArchive) || _replyMode is null) return;
        var on = _archiveLater ?? _session.SettingBool("sendAndArchive", false);
        var t = new ToggleMenuFlyoutItem { Text = Loc.Get("Compose_ArchiveAfterSending"), IsChecked = on };
        AutomationProperties.SetAutomationId(t, "ComposeArchiveAfterSending");
        t.Click += (_, _) => _archiveLater = t.IsChecked;
        f.Items.Add(t);
        f.Items.Add(new MenuFlyoutSeparator());
    }

    private bool ArchiveLater => _replyMode is not null && Capabilities().Contains(Caps.SendAndArchive) && (_archiveLater ?? _session.SettingBool("sendAndArchive", false));

    /// <summary>The conversation a send-and-archive message leaves (the mail window moves on like an archive).</summary>
    private async Task AnnounceArchivedAsync()
    {
        var thread = ThreadId;
        if (thread is null && (_inReplyToMessageId ?? _forwardOfMessageId) is { } mid) thread = await ThreadOfMessageAsync(mid);
        if (thread is not null) ArchivedBySend?.Invoke(_session, thread);
    }

    // ───────────────────────────────────────────── read receipts ──

    private bool ReceiptsOffered => Capabilities().Contains(Caps.ReadReceipts);

    private bool RequestReceipt => _requestReceipt ?? _session.SettingBool("requestReadReceipts", false);

    /// <summary>"Request read receipt" in More (a checkmark).</summary>
    private void AddReceiptToggle(MenuFlyout f)
    {
        if (!ReceiptsOffered) return;
        var t = new ToggleMenuFlyoutItem { Text = Loc.Get("Compose_RequestReceipt"), IsChecked = RequestReceipt };
        AutomationProperties.SetAutomationId(t, "ComposeRequestReceipt");
        t.Click += (_, _) =>
        {
            _requestReceipt = t.IsChecked;
            Touch("receipt");
        };
        f.Items.Add(t);
    }

    /// <summary>DraftInput.requestReadReceipt, only where the Hub knows it.</summary>
    private void AddReceiptField(JsonObject input)
    {
        if (ReceiptsOffered && RequestReceipt) input["requestReadReceipt"] = true;
    }

    /// <summary>A saved draft or kept copy says whether it asks for a receipt.</summary>
    private void ReadReceiptFrom(JsonObject fields)
    {
        if (fields["requestReadReceipt"] is JsonValue v && v.TryGetValue<bool>(out var on)) _requestReceipt = on;
        else _requestReceipt = false;
    }

    // ──────────────────────────────────────── template placeholders ──

    /// <summary>A character run the editor can't confuse with text: where {cursor} puts the caret.</summary>
    internal const string CursorMarker = "\u2063\u2063caret\u2063\u2063";

    private static string AppLang => Loc.Culture.TwoLetterISOLanguageName == "de" ? "de" : "en";

    /// <summary>The values a template is filled with now: the first To recipient (its address-book name when known), the From identity, the clock.</summary>
    private async Task<PlaceholderContext> PlaceholderContextAsync()
    {
        CommitRecipients();
        var to = _to.Value.FirstOrDefault();
        if (to is not null && Capabilities().Contains(Caps.ProviderContacts))
        {
            try
            {
                if (await Api.LookupContactAsync(to.Email) is { Contact.Name: { Length: > 0 } name }) to = to with { Name = name };
            }
            catch (PosternApiException e)
            {
                Log.Info("compose: contact name for a template: " + e.Message);
            }
        }
        var me = CurrentIdentity is { } i ? new Address { Name = i.Name, Email = i.Email } : null;
        return new PlaceholderContext(to, me, DateTime.Now, AppLang);
    }

    /// <summary>The template's text and subject filled in, its files added, the caret at {cursor}.</summary>
    private async Task InsertTemplateAsync(ComposeTemplate t)
    {
        var ctx = await PlaceholderContextAsync();
        var html = TemplatePlaceholders.Fill(PasteSanitizer.Sanitize(t.Html), ctx, html: true, CursorMarker);
        _editor.InsertTemplate(html, CursorMarker);
        if (t.Subject is { Length: > 0 } && _subject.Text.Length == 0) _subject.Text = TemplatePlaceholders.Fill(t.Subject, ctx, html: false);
        await AddTemplateFilesAsync(t);
    }

    /// <summary>POST /templates/{id}/use: fresh copies of the template's files go into the message.</summary>
    private async Task AddTemplateFilesAsync(ComposeTemplate t)
    {
        if (!t.HasFiles || !Capabilities().Contains(Caps.TemplateAttachments)) return;
        var key = Guid.NewGuid().ToString("N");
        _pendingUploads++;
        _pendingFiles++;
        _uploading.Add((key, t.Name));
        RebuildAttachments();
        var task = AddTemplateFilesCoreAsync(t, key);
        _uploadTasks.Add(task);
        await task;
    }

    private async Task<bool> AddTemplateFilesCoreAsync(ComposeTemplate t, string key)
    {
        try
        {
            foreach (var u in await Api.UseTemplateAsync(t.Id))
                _attachments.Add(new Upload(u.Id, u.Filename, u.ContentType, u.Size, null));
            Touch("attachments");
            return true;
        }
        catch (PosternApiException e)
        {
            Log.Info("compose: template files: " + e.Message);
            ShowInfo(SettingsText.ErrorText(e), InfoBarSeverity.Error, Loc.Format("Compose_TemplateFilesFailed", t.Name));
            return false;
        }
        finally
        {
            _pendingUploads--;
            _pendingFiles--;
            _uploading.RemoveAll(x => x.Key == key);
            RebuildAttachments();
        }
    }

    // ──────────────────────────────────────────── cloud links ──

    private Mailbox? FromMailbox => CurrentIdentity is { } i ? _session.State.Mailbox(i.MailboxId) : null;

    private FeatureRules.CloudOffer CloudOffer => FeatureRules.CloudLinkOffer(Capabilities(), FromMailbox);

    /// <summary>
    /// A file too large to attach (or one that would take the message over the limit): "Share as a
    /// link" when the From mailbox allows cloud files, "Allow … links…" when it could. True when the
    /// offer was made (the file is not attached).
    /// </summary>
    private bool OfferCloudLink(Windows.Storage.StorageFile f, long size)
    {
        var mb = FromMailbox;
        switch (CloudOffer)
        {
            case FeatureRules.CloudOffer.Share:
                ShowInfo(Loc.Format("Cloud_TooLargeShare", f.Name, Ui.Size(size), Ui.Size(MaxAttachmentBytes)), InfoBarSeverity.Warning, null,
                    Loc.Get("Cloud_ShareAsLink"), () => _ = ShareFileAsLinkAsync(f, size));
                return true;
            case FeatureRules.CloudOffer.Allow when mb is not null:
                ShowInfo(Loc.Format("Compose_FileTooLarge", f.Name, Ui.Size(size), Ui.Size(MaxAttachmentBytes)), InfoBarSeverity.Warning, null,
                    FeatureRules.AllowCloudLabel(mb), () => _ = AllowCloudFilesAsync(mb));
                return true;
            default:
                return false;
        }
    }

    /// <summary>The file goes to OneDrive / Google Drive; a link to it goes into the text.</summary>
    private async Task ShareFileAsLinkAsync(Windows.Storage.StorageFile f, long size)
    {
        if (FromMailbox is not { } mb) return;
        await ShareCoreAsync(f.Name, async () =>
        {
            await using var s = await f.OpenStreamForReadAsync();
            return await Api.CreateCloudLinkAsync(mb.Id, s, f.Name, string.IsNullOrEmpty(f.ContentType) ? "application/octet-stream" : f.ContentType);
        });
    }

    /// <summary>"Share as link instead" on an attached file.</summary>
    private async Task ShareAttachmentAsLinkAsync(string uploadId)
    {
        if (FromMailbox is not { } mb || _attachments.FirstOrDefault(a => a.Id == uploadId) is not { } att) return;
        _attachments.RemoveAll(a => a.Id == uploadId);
        RebuildAttachments();
        var ok = await ShareCoreAsync(att.Filename, () => Api.CreateCloudLinkFromUploadAsync(mb.Id, uploadId));
        if (!ok)
        {
            // Still a file of the message.
            _attachments.Add(att);
            RebuildAttachments();
        }
        Touch("attachments");
    }

    private async Task<bool> ShareCoreAsync(string name, Func<Task<CloudLink>> create)
    {
        var key = Guid.NewGuid().ToString("N");
        _sharing.Add((key, name));
        _pendingUploads++;
        RebuildAttachments();
        try
        {
            var link = await create();
            _editor.AppendHtml(FeatureRules.CloudLinkHtml(link, Ui.Size(link.Size)));
            Touch("body");
            return true;
        }
        catch (Exception e) when (e is PosternApiException or IOException or UnauthorizedAccessException)
        {
            Log.Info("compose: cloud link: " + e.Message);
            ShowInfo(SettingsText.ErrorText(e), InfoBarSeverity.Error, Loc.Format("Cloud_ShareFailed", name));
            return false;
        }
        finally
        {
            _pendingUploads--;
            _sharing.RemoveAll(x => x.Key == key);
            RebuildAttachments();
        }
    }

    /// <summary>"Allow OneDrive links…": a new consent at the provider, in the browser.</summary>
    private async Task AllowCloudFilesAsync(Mailbox mb)
    {
        try
        {
            if (await Api.StartExtrasConsentAsync(mb, FeatureRules.ExtrasWith(mb, MailboxExtra.CloudFiles)) is { } url && AppCaps.OpenInBrowser(url))
                ShowInfo(Loc.Format("Reconnect_Browser", mb.ProviderLabel), InfoBarSeverity.Informational);
        }
        catch (PosternApiException e)
        {
            ShowInfo(SettingsText.ErrorText(e), InfoBarSeverity.Error);
        }
    }

    /// <summary>The attachment chip's menu: "Share as link instead" where the From mailbox allows it.</summary>
    private void AddShareMenu(FrameworkElement chip, string uploadId)
    {
        if (CloudOffer != FeatureRules.CloudOffer.Share) return;
        var f = new MenuFlyout();
        var i = new MenuFlyoutItem { Text = Loc.Get("Cloud_ShareInstead"), Icon = new FontIcon { Glyph = "\uE71B" } };
        AutomationProperties.SetAutomationId(i, "ComposeShareAsLink");
        i.Click += (_, _) => _ = ShareAttachmentAsLinkAsync(uploadId);
        f.Items.Add(i);
        FlyoutBase.SetAttachedFlyout(chip, f);
        chip.ContextFlyout = f;
        ToolTipService.SetToolTip(chip, Loc.Get("Cloud_ShareInsteadTip"));
    }
}
