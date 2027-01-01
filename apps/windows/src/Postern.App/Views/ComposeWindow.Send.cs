using System.Globalization;
using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Controls.Primitives;
using Postern.App.Services;
using Postern.Core.Api;
using Postern.Core.Commands;
using Postern.Core.Compose;
using Postern.Core.Localization;
using Postern.Core.Settings;

namespace Postern.App.Views;

/// <summary>Attachments and inline pictures, send, send later, undo, "remind me" (web: compose/actions.ts, WhenPicker.tsx).</summary>
public sealed partial class ComposeWindow
{
    /// <summary>The largest file the Hub (or this device's engine) takes: POSTERN_MAX_UPLOAD_MB, 25 MB on older Hubs.</summary>
    private long MaxAttachmentBytes => _session.State.Hub?.MaxUploadBytes is > 0 and var max ? max : 25L * 1024 * 1024;
    private static readonly HashSet<string> PictureTypes = ["image/png", "image/jpeg", "image/gif", "image/webp", "image/bmp"];

    private int _pendingUploads;
    /// <summary>Uploads that become files of their own (not pictures in the text).</summary>
    private int _pendingFiles;
    private readonly List<(string Key, string Name)> _uploading = [];
    private readonly List<Task<bool>> _uploadTasks = [];
    private bool _sending;
    /// <summary>Pasted pictures that could not be uploaded (and left the text).</summary>
    private int _pictureFailures;
    private (DateTime At, string Label)? _followUp;

    // ───────────────────────────────────────── attachments ──

    private async Task PickAttachmentsAsync()
    {
        var paths = await PickAsync(multiple: true, null, pictures: false);
        if (paths.Count > 0) await AttachFilesAsync(await FilesAsync(paths));
    }

    private async Task PickPictureAsync()
    {
        if (_editor.IsPlain)
        {
            ShowInfo(Loc.Get("Compose_PlainNoPictures"), InfoBarSeverity.Informational);
            return;
        }
        var paths = await PickAsync(multiple: false, [".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp"], pictures: true);
        if (paths.Count == 0) return;
        var file = (await FilesAsync(paths)).FirstOrDefault();
        if (file is null) return;
        var data = await ReadAsync(file);
        if (data is not null) await UploadAsync(file.Name, file.ContentType, data, inline: true);
    }

    /// <summary>The Windows App SDK file dialog (works unpackaged and elevated); paths, empty when cancelled.</summary>
    private async Task<IReadOnlyList<string>> PickAsync(bool multiple, string[]? types, bool pictures)
    {
        try
        {
            return await Postern.App.Services.Desktop.Pickers.OpenAsync(Hwnd, multiple, types, pictures);
        }
        catch (Exception e)
        {
            Log.Info("compose: file dialog: " + e.Message);
            ShowInfo(Loc.Format("Compose_FileDialogFailed", SettingsText.ErrorText(e)));
            return [];
        }
    }

    private async Task<List<Windows.Storage.StorageFile>> FilesAsync(IEnumerable<string> paths)
    {
        var files = new List<Windows.Storage.StorageFile>();
        foreach (var p in paths)
        {
            try
            {
                files.Add(await Windows.Storage.StorageFile.GetFileFromPathAsync(p));
            }
            catch (Exception e) when (e is IOException or UnauthorizedAccessException or FileNotFoundException)
            {
                ShowInfo(Loc.Format("Compose_ReadFailed", Path.GetFileName(p), SettingsText.ErrorText(e)));
            }
        }
        return files;
    }

    private async Task AttachFilesAsync(IReadOnlyList<Windows.Storage.StorageFile> files)
    {
        foreach (var f in files)
        {
            var data = await ReadAsync(f);
            if (data is not null) _ = UploadAsync(f.Name, string.IsNullOrEmpty(f.ContentType) ? "application/octet-stream" : f.ContentType, data, inline: false);
        }
    }

    private async Task<byte[]?> ReadAsync(Windows.Storage.StorageFile f)
    {
        try
        {
            var props = await f.GetBasicPropertiesAsync();
            var total = (long)props.Size + _attachments.Where(a => a.ContentId is null).Sum(a => a.Size);
            // Too large, or the message would be: OneDrive / Google Drive links where the From mailbox has them.
            if (((long)props.Size > MaxAttachmentBytes || total > MaxAttachmentBytes) && OfferCloudLink(f, (long)props.Size)) return null;
            if ((long)props.Size > MaxAttachmentBytes)
            {
                ShowInfo(Loc.Format("Compose_FileTooLarge", f.Name, Ui.Size((long)props.Size), Ui.Size(MaxAttachmentBytes)), InfoBarSeverity.Warning);
                return null;
            }
            await using var s = await f.OpenStreamForReadAsync();
            using var ms = new MemoryStream();
            await s.CopyToAsync(ms);
            return ms.ToArray();
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            ShowInfo(Loc.Format("Compose_ReadFailed", f.Name, SettingsText.ErrorText(e)));
            return null;
        }
    }

    /// <summary>POST /uploads; a picture with inline goes into the text as cid:, anything else is listed as an attachment.</summary>
    private Task<bool> UploadAsync(string name, string contentType, byte[] data, bool inline)
    {
        var task = UploadCoreAsync(name, contentType, data, inline);
        _uploadTasks.Add(task);
        return task;
    }

    /// <summary>An embedded picture pasted into the text: uploaded inline, then the text points at the upload.</summary>
    private void UploadPasted(PastedPicture pic)
    {
        var task = UploadCoreAsync(pic.FileName, pic.ContentType, pic.Data, inline: true, replaces: pic.Id);
        _uploadTasks.Add(task);
    }

    private async Task<bool> UploadCoreAsync(string name, string contentType, byte[] data, bool inline, string? replaces = null)
    {
        var asPicture = inline && PictureTypes.Contains(contentType.ToLowerInvariant());
        var key = Guid.NewGuid().ToString("N");
        _pendingUploads++;
        if (!asPicture) _pendingFiles++;
        _uploading.Add((key, name));
        RebuildAttachments();
        try
        {
            using var ms = new MemoryStream(data);
            var r = await Api.UploadAsync(ms, name, contentType, asPicture) as JsonObject ?? throw Unexpected();
            var up = new Upload((string?)r["id"] ?? "", (string?)r["filename"] ?? name, (string?)r["contentType"] ?? contentType, (long?)r["size"] ?? data.Length, (string?)r["contentId"]);
            if (asPicture && up.ContentId is { Length: > 0 })
            {
                _editor.AddImage(up.Id, data, up.ContentType);
                if (replaces is not null) _editor.ReplaceImage(replaces, up.Id);
                else _editor.InsertImage(up.Id, name);
            }
            else if (replaces is not null)
            {
                _editor.ReplaceImage(replaces, null);
            }
            _attachments.Add(up);
            Touch("attachments");
            return true;
        }
        catch (PosternApiException e)
        {
            Log.Info("compose: upload failed: " + e.Message);
            ShowInfo(e.Code == "too_large" ? Loc.Get("Compose_TooLarge") : SettingsText.ErrorText(e), InfoBarSeverity.Error, Loc.Format("Compose_AttachFailed", name));
            if (replaces is not null)
            {
                // The picture can't be sent: it leaves the text instead of going out broken.
                _pictureFailures++;
                _editor.ReplaceImage(replaces, null);
                Touch("body");
                return true;
            }
            return false;
        }
        finally
        {
            _pendingUploads--;
            if (!asPicture) _pendingFiles--;
            _uploading.RemoveAll(u => u.Key == key);
            RebuildAttachments();
        }
    }

    private void RemoveAttachment(string id)
    {
        _attachments.RemoveAll(a => a.Id == id);
        RebuildAttachments();
        Touch("attachments");
    }

    private void RebuildAttachments()
    {
        _attachList.Children.Clear();
        foreach (var a in _attachments.Where(a => a.ContentId is null))
        {
            var chip = AttachmentChip(a.Filename, a.Size > 0 ? Ui.Size(a.Size) : null, a.ContentType, () => RemoveAttachment(a.Id), pending: false);
            AddShareMenu(chip, a.Id);
            _attachList.Children.Add(chip);
        }
        foreach (var (_, name) in _uploading)
            _attachList.Children.Add(AttachmentChip(name, Loc.Get("Compose_Uploading"), "", null, pending: true));
        foreach (var (_, name) in _sharing)
            _attachList.Children.Add(AttachmentChip(name, Loc.Get("Cloud_Sharing"), "", null, pending: true));
        _attachRow.Visibility = _attachList.Children.Count > 0 ? Visibility.Visible : Visibility.Collapsed;
    }

    private static string FileGlyph(string type, string name)
    {
        var ext = Path.GetExtension(name).ToLowerInvariant();
        if (type.StartsWith("image/", StringComparison.Ordinal)) return "";
        if (ext is ".pdf") return "";
        if (ext is ".zip" or ".7z" or ".rar") return "";
        if (type.StartsWith("audio/", StringComparison.Ordinal)) return "";
        if (type.StartsWith("video/", StringComparison.Ordinal)) return "";
        return "";
    }

    private Border AttachmentChip(string name, string? meta, string type, Action? remove, bool pending)
    {
        var grid = new Grid { ColumnSpacing = 10 };
        grid.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        grid.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        grid.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        UIElement lead = pending ? new ProgressRing { IsActive = true, Width = 16, Height = 16 } : new FontIcon { Glyph = FileGlyph(type, name), FontSize = 18 };
        ((FrameworkElement)lead).VerticalAlignment = VerticalAlignment.Center;
        grid.Children.Add(lead);
        var texts = new StackPanel { VerticalAlignment = VerticalAlignment.Center };
        texts.Children.Add(new TextBlock { Text = name, MaxWidth = 220, TextTrimming = TextTrimming.CharacterEllipsis, FontSize = 13 });
        if (meta is not null)
        {
            var m = new TextBlock { Text = meta, FontSize = 11 };
            _brushes.Set(m, TextBlock.ForegroundProperty, "TextFillColorSecondaryBrush");
            texts.Children.Add(m);
        }
        Grid.SetColumn(texts, 1);
        grid.Children.Add(texts);
        if (remove is not null)
        {
            var x = new Button { Content = new FontIcon { Glyph = "", FontSize = 10 }, Padding = new Thickness(6), Background = Ui.Transparent, BorderThickness = new Thickness(0), VerticalAlignment = VerticalAlignment.Center };
            AutomationProperties.SetName(x, Loc.Format("Compose_RemoveFile", name));
            AutomationProperties.SetAutomationId(x, "ComposeAttachmentRemove");
            ToolTipService.SetToolTip(x, Loc.Format("Compose_RemoveFile", name));
            x.Click += (_, _) => remove();
            Grid.SetColumn(x, 2);
            grid.Children.Add(x);
        }
        var chip = new Border { Child = grid, Padding = new Thickness(10, 6, 4, 6), CornerRadius = new CornerRadius(6), BorderThickness = new Thickness(1), MinHeight = 44 };
        _brushes.Set(chip, Border.BackgroundProperty, "ControlFillColorDefaultBrush");
        _brushes.Set(chip, Border.BorderBrushProperty, "ControlStrokeColorDefaultBrush");
        AutomationProperties.SetAutomationId(chip, pending ? "ComposeUploading" : "ComposeAttachment");
        AutomationProperties.SetName(chip, name);
        return chip;
    }

    // ───────────────────────────────────────────── sending ──

    private int UndoSeconds()
    {
        var v = _session.AccountSettings["undoSendSeconds"];
        return v is JsonValue jv && jv.TryGetValue<int>(out var n) ? Math.Clamp(n, 0, 60) : 10;
    }

    /// <summary>Send now (sendAt null) or later. Checks first like the web: recipients, attachment hint, subject.</summary>
    /// <param name="archive">Send and archive: the Hub archives the conversation once the message has gone out.</param>
    private async Task SendAsync(DateTime? sendAt, bool archive = false)
    {
        if (_sending || !_loaded) return;
        CommitRecipients();
        _to.SetError(null);
        _cc.SetError(null);
        _bcc.SetError(null);
        var problem = ComposeRules.Check(_to.Value, _cc.Value, _bcc.Value, _replyMode, _quoteState == "failed");
        if (problem is not null)
        {
            var field = problem.Field switch { "cc" => _cc, "bcc" => _bcc, "to" => _to, _ => null };
            // Said once: under the field it is about, or in the window's message bar.
            if (field is null) ShowInfo(problem.Message, InfoBarSeverity.Error);
            else HideInfo();
            if (problem.Field == "cc") ShowCc(true);
            if (problem.Field == "bcc") ShowBcc(true);
            field?.SetError(problem.Message);
            if (field is not null) DispatcherQueue.TryEnqueue(field.FocusInput);
            return;
        }
        HideInfo();
        var body = await _editor.GetBodyAsync();
        // Pictures in the text (inline, Content-ID) are not the file the words promise.
        var files = _attachments.Count(a => a.ContentId is null) + _pendingFiles;
        if (ComposeRules.MentionsAttachment(_editor.IsPlain ? ComposeHtml.FromPlainText(PlainBody()) : body) && files == 0 && !_includeOriginalAttachments
            && !await ConfirmAsync(Loc.Get("Compose_ForgotAttachmentTitle"), Loc.Get("Compose_ForgotAttachmentText"), Loc.Get("Compose_SendAnyway")))
            return;
        if (_subject.Text.Trim().Length == 0 && !await ConfirmAsync(Loc.Get("Compose_NoSubjectTitle"), Loc.Get("Compose_NoSubjectText"), Loc.Get("Compose_SendAnyway")))
            return;
        if (!await ConfirmRecipientsAsync()) return;
        if (_sending) return;
        _sending = true;
        _saveTimer?.Stop();
        _retryTimer?.Stop();
        try
        {
            if (_pendingUploads > 0)
            {
                // Files still uploading: send as soon as they are all there.
                SetSending(true, Loc.Get("Compose_SendsWhenUploaded"));
                var pictures = _pictureFailures;
                var results = await Task.WhenAll(_uploadTasks.ToArray());
                if (results.Any(ok => !ok) || pictures != _pictureFailures)
                {
                    SetSending(false);
                    ShowInfo(Loc.Get("Compose_NotSentFile"));
                    return;
                }
            }
            await SendNowAsync(sendAt, archive);
        }
        finally
        {
            if (!_forceClose) _sending = false;
        }
    }

    private void SetSending(bool on, string? status = null)
    {
        _send.IsEnabled = !on;
        _sendLater.IsEnabled = !on;
        if (_sendArchive is not null) _sendArchive.IsEnabled = !on;
        if (status is not null) _status.Text = status;
        else if (!on) SetSave(_save, _saveError);
    }

    private async Task SendNowAsync(DateTime? sendAt, bool archive)
    {
        var subject = _subject.Text.Trim();
        var undo = sendAt is null ? UndoSeconds() : 8;
        string? outboxId = null;
        var wantUndo = false;
        var takingBack = false;

        async Task TakeBackAsync()
        {
            if (outboxId is null)
            {
                // Not accepted yet: taken back the moment it is.
                wantUndo = true;
                return;
            }
            if (takingBack) return;
            takingBack = true;
            try
            {
                var d = await _session.Api!.SendJsonAsync(HttpMethod.Post, "/api/v1/outbox/" + Uri.EscapeDataString(outboxId) + "/cancel");
                var draftId = (string?)d?["id"] ?? _draftId;
                if (draftId is not null) Open(_session, new ComposeRequest("draft", DraftId: draftId));
                Notify(_session, new ComposeNotice(Loc.Get(sendAt is null ? "Compose_NotSentOpenAgain" : "Compose_NotScheduledOpenAgain"), Ms: 4000));
            }
            catch (PosternApiException e)
            {
                Notify(_session, new ComposeNotice(e.Code == "network" ? Loc.Format("Compose_TakeBackFailed", SettingsText.ErrorText(e)) : Loc.Get("Compose_TooLateToUndo"), Error: true));
            }
        }

        // The window steps aside at once; it comes back exactly as it was if sending fails.
        SetSending(true, Loc.Get("Compose_Sending"));
        HideHost();
        var when = sendAt is { } at ? Presets.Describe(at, DateTime.Now) : null;
        Notify(_session, new ComposeNotice(when is null ? Loc.Get("Compose_Sending") : Loc.Format("Compose_ScheduledFor", when), Ms: undo > 0 ? undo * 1000 : 4000,
            ActionLabel: undo > 0 ? Loc.Get("Compose_Undo") : null, Action: undo > 0 ? TakeBackAsync : null));
        try
        {
            var id = await SaveAsync(force: _conflict is not null, must: true) ?? throw Unexpected();
            _handed ??= _lastPayload;
            var req = new JsonObject();
            if (sendAt is { } t) req["sendAt"] = new DateTimeOffset(t).ToUniversalTime().ToString("yyyy-MM-ddTHH:mm:ss.fffZ", CultureInfo.InvariantCulture);
            else req["undoSeconds"] = undo;
            if (_followUp is { } f) req["followUpAt"] = new DateTimeOffset(f.At).ToUniversalTime().ToString("yyyy-MM-ddTHH:mm:ss.fffZ", CultureInfo.InvariantCulture);
            if (_base is not null) req["baseUpdatedAt"] = _base;
            if (archive) req["archive"] = true;
            JsonNode? item;
            try
            {
                item = await Api.SendJsonAsync(HttpMethod.Post, "/api/v1/drafts/" + Uri.EscapeDataString(id) + "/send", req);
            }
            catch (PosternApiException)
            {
                // The answer may have been lost with the message queued.
                if (await QueuedAsync(id) is not { } queued) throw;
                item = queued;
            }
            outboxId = (string?)item?["id"];
            Log.Info($"compose: sent draft {id} as {outboxId} ({(string?)item?["status"]})");
            DropLocal();
            ForceClose();
            if (archive && sendAt is null && !wantUndo) await AnnounceArchivedAsync();
            if (wantUndo) await TakeBackAsync();
            else if (sendAt is not null && (string?)item?["owner"] == "device")
                Notify(_session, new ComposeNotice(Loc.Format("Compose_ScheduledHub", when), Ms: 8000, ActionLabel: Loc.Get("Compose_Undo"), Action: TakeBackAsync));
        }
        catch (Exception e) when (e is PosternApiException or InvalidOperationException)
        {
            Log.Info("compose: send failed: " + e.Message);
            SetSending(false);
            ShowHost();
            Activate();
            if (wantUndo)
            {
                Notify(_session, new ComposeNotice(Loc.Get("Compose_NotSentOpenAgain")));
                return;
            }
            // Without an answer: saved again until the Hub answers, which closes this if the
            // message is in its outbox.
            if (e is PosternApiException { Status: null })
            {
                _lastPayload = null;
                ScheduleSave(5000);
            }
            var why = _conflict is not null ? Loc.Get("Compose_SendConflict") : SettingsText.ErrorText(e);
            ShowInfo(Loc.Format("Compose_SendFailedStillHere", why), InfoBarSeverity.Error, Loc.Get("Compose_NotSentTitle"), Loc.Get("Compose_SendAgain"), () => _ = SendAsync(sendAt, archive));
            Notify(_session, new ComposeNotice(subject.Length > 0 ? Loc.Format("Compose_SendFailedSubject", subject) : Loc.Get("Compose_SendFailedNoSubject"), Error: true));
        }
    }

    /// <summary>The draft in the outbox and on its way; null also when the Hub can't be asked.</summary>
    private async Task<JsonObject?> QueuedAsync(string draftId)
    {
        try
        {
            var item = SendRecovery.Item(await Api.GetJsonAsync("/api/v1/outbox"), draftId);
            return (string?)item?["status"] == "failed" ? null : item;
        }
        catch (PosternApiException)
        {
            return null;
        }
    }

    // ───────────────────────────────────── send later, remind me ──

    private void ShowSendLaterMenu()
    {
        var f = new MenuFlyout { Placement = FlyoutPlacementMode.BottomEdgeAlignedLeft };
        var header = new MenuFlyoutItem { Text = Loc.Get("Compose_SendLater"), IsEnabled = false };
        f.Items.Add(header);
        AddArchiveLaterToggle(f);
        var now = DateTime.Now;
        foreach (var p in Presets.SendLater(now))
        {
            var i = new MenuFlyoutItem { Text = p.Label, KeyboardAcceleratorTextOverride = Presets.Hint(p, now), Icon = new FontIcon { Glyph = "" } };
            AutomationProperties.SetAutomationId(i, "ComposeSendLater-" + p.Id);
            var at = p.Local;
            i.Click += async (_, _) => await SendAsync(at, ArchiveLater);
            f.Items.Add(i);
        }
        f.Items.Add(new MenuFlyoutSeparator());
        var pick = new MenuFlyoutItem { Text = Loc.Get("Compose_PickDateTime"), Icon = new FontIcon { Glyph = "" } };
        AutomationProperties.SetAutomationId(pick, "ComposeSendLaterPick");
        pick.Click += async (_, _) =>
        {
            if (await PickWhenAsync(Loc.Get("Compose_SendLater"), Loc.Get("Compose_Schedule")) is { } at) await SendAsync(at, ArchiveLater);
        };
        f.Items.Add(pick);
        f.ShowAt(_sendLater);
    }

    private void BuildRemindMenu(MenuFlyout f)
    {
        f.Items.Clear();
        f.Items.Add(new MenuFlyoutItem { Text = Loc.Get("Compose_RemindMenuHeader"), IsEnabled = false });
        var now = DateTime.Now;
        foreach (var p in Presets.FollowUp(now))
        {
            var i = new MenuFlyoutItem { Text = p.Label, KeyboardAcceleratorTextOverride = Presets.Hint(p, now), Icon = new FontIcon { Glyph = "" } };
            AutomationProperties.SetAutomationId(i, "ComposeRemind-" + p.Id);
            var at = p.Local;
            i.Click += (_, _) => SetFollowUp((at, Presets.Describe(at, DateTime.Now)));
            f.Items.Add(i);
        }
        f.Items.Add(new MenuFlyoutSeparator());
        var pick = new MenuFlyoutItem { Text = Loc.Get("Compose_PickDateTime"), Icon = new FontIcon { Glyph = "" } };
        pick.Click += async (_, _) =>
        {
            if (await PickWhenAsync(Loc.Get("Compose_RemindDialogTitle"), Loc.Get("Compose_SetReminder")) is { } at) SetFollowUp((at, Presets.Describe(at, DateTime.Now)));
        };
        f.Items.Add(pick);
        if (_followUp is not null)
        {
            var off = new MenuFlyoutItem { Text = Loc.Get("Compose_RemindOff"), Icon = new FontIcon { Glyph = "" } };
            AutomationProperties.SetAutomationId(off, "ComposeRemindOff");
            off.Click += (_, _) => SetFollowUp(null);
            f.Items.Add(off);
        }
    }

    private void SetFollowUp((DateTime At, string Label)? f)
    {
        _followUp = f;
        _remind.Content = IconText(f is null ? "" : "", f is null ? Loc.Get("Compose_Remind") : Loc.Format("Compose_RemindWith", f.Value.Label));
        AutomationProperties.SetName(_remind, f is null ? Loc.Get("Compose_RemindName") : Loc.Format("Compose_ReminderSet", f.Value.Label));
        // The tooltip keeps the time when a narrow window shows only the bell.
        ToolTipService.SetToolTip(_remind, AutomationProperties.GetName(_remind));
    }

    /// <summary>A date and a time in the future (web WhenPicker's "pick a date").</summary>
    private async Task<DateTime?> PickWhenAsync(string title, string primary)
    {
        var tomorrow = DateTime.Today.AddDays(1).AddHours(Presets.DefaultHour);
        var date = new CalendarDatePicker { Header = Loc.Get("Compose_Date"), Date = tomorrow.Date, MinDate = DateTime.Today, HorizontalAlignment = HorizontalAlignment.Stretch };
        AutomationProperties.SetAutomationId(date, "ComposeWhenDate");
        var time = new TimePicker { Header = Loc.Get("Compose_Time"), Time = tomorrow.TimeOfDay, MinuteIncrement = 5, HorizontalAlignment = HorizontalAlignment.Stretch };
        AutomationProperties.SetAutomationId(time, "ComposeWhenTime");
        var error = new TextBlock { Visibility = Visibility.Collapsed, FontSize = 12, TextWrapping = TextWrapping.Wrap };
        _brushes.Set(error, TextBlock.ForegroundProperty, "SystemFillColorCriticalBrush");
        var panel = new StackPanel { Spacing = 12, Width = 320 };
        panel.Children.Add(date);
        panel.Children.Add(time);
        panel.Children.Add(error);
        DateTime? picked = null;
        var d = new ContentDialog { Title = title, Content = panel, PrimaryButtonText = primary, CloseButtonText = Loc.Get("Compose_Cancel"), DefaultButton = ContentDialogButton.Primary };
        d.PrimaryButtonClick += (_, args) =>
        {
            var when = (date.Date?.Date ?? DateTime.Today) + time.Time;
            if (when <= DateTime.Now.AddMinutes(1))
            {
                error.Text = Loc.Get("Compose_PickFuture");
                error.Visibility = Visibility.Visible;
                args.Cancel = true;
                return;
            }
            picked = when;
        };
        return await DialogAsync(d) == ContentDialogResult.Primary ? picked : null;
    }
}
