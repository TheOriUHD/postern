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

namespace Postern.App.Views;

/// <summary>Attachments and inline pictures, send, send later, undo, "remind me" (web: compose/actions.ts, WhenPicker.tsx).</summary>
public sealed partial class ComposeWindow
{
    private const long MaxAttachmentBytes = 25L * 1024 * 1024;
    private static readonly HashSet<string> PictureTypes = ["image/png", "image/jpeg", "image/gif", "image/webp", "image/bmp"];

    private int _pendingUploads;
    private readonly List<(string Key, string Name)> _uploading = [];
    private readonly List<Task<bool>> _uploadTasks = [];
    private bool _sending;
    private (DateTime At, string Label)? _followUp;

    // ───────────────────────────────────────── attachments ──

    private async Task PickAttachmentsAsync()
    {
        var paths = await PickAsync(multiple: true, null, pictures: false);
        if (paths.Count > 0) await AttachFilesAsync(await FilesAsync(paths));
    }

    private async Task PickPictureAsync()
    {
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
            ShowInfo("Couldn't open the file dialog. " + e.Message);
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
                ShowInfo($"Couldn't read {Path.GetFileName(p)}. {e.Message}");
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
            if ((long)props.Size > MaxAttachmentBytes)
            {
                ShowInfo($"{f.Name} is too large to attach ({Ui.Size((long)props.Size)}; 25 MB at most).", InfoBarSeverity.Warning);
                return null;
            }
            await using var s = await f.OpenStreamForReadAsync();
            using var ms = new MemoryStream();
            await s.CopyToAsync(ms);
            return ms.ToArray();
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            ShowInfo($"Couldn't read {f.Name}. {e.Message}");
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

    private async Task<bool> UploadCoreAsync(string name, string contentType, byte[] data, bool inline)
    {
        var asPicture = inline && PictureTypes.Contains(contentType.ToLowerInvariant());
        var key = Guid.NewGuid().ToString("N");
        _pendingUploads++;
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
                _editor.InsertImage(up.Id, name);
            }
            _attachments.Add(up);
            Touch("attachments");
            return true;
        }
        catch (PosternApiException e)
        {
            Log.Info("compose: upload failed: " + e.Message);
            ShowInfo(e.Code == "too_large" ? "It's too large." : e.Message, InfoBarSeverity.Error, $"Couldn't attach {name}");
            return false;
        }
        finally
        {
            _pendingUploads--;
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
            _attachList.Children.Add(AttachmentChip(a.Filename, a.Size > 0 ? Ui.Size(a.Size) : null, a.ContentType, () => RemoveAttachment(a.Id), pending: false));
        foreach (var (_, name) in _uploading)
            _attachList.Children.Add(AttachmentChip(name, "Uploading…", "", null, pending: true));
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
            AutomationProperties.SetName(x, "Remove " + name);
            AutomationProperties.SetAutomationId(x, "ComposeAttachmentRemove");
            ToolTipService.SetToolTip(x, "Remove " + name);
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
    private async Task SendAsync(DateTime? sendAt)
    {
        if (_sending || !_loaded) return;
        CommitRecipients();
        _to.SetError(null);
        _cc.SetError(null);
        _bcc.SetError(null);
        var problem = ComposeRules.Check(_to.Value, _cc.Value, _bcc.Value, _replyMode, _quoteState == "failed");
        if (problem is not null)
        {
            ShowInfo(problem.Message, InfoBarSeverity.Error);
            var field = problem.Field switch { "cc" => _cc, "bcc" => _bcc, "to" => _to, _ => null };
            if (problem.Field == "cc") ShowCc(true);
            if (problem.Field == "bcc") ShowBcc(true);
            field?.SetError(problem.Message);
            if (field is not null) DispatcherQueue.TryEnqueue(field.FocusInput);
            return;
        }
        HideInfo();
        var body = await _editor.GetBodyAsync();
        var files = _attachments.Count(a => a.ContentId is null) + _pendingUploads;
        if (ComposeRules.MentionsAttachment(body) && files == 0 && !_includeOriginalAttachments
            && !await ConfirmAsync("Forgot an attachment?", "Your message mentions an attachment, but nothing is attached.", "Send anyway"))
            return;
        if (_subject.Text.Trim().Length == 0 && !await ConfirmAsync("Send without a subject?", "Messages without a subject are easy to miss.", "Send anyway"))
            return;
        if (_sending) return;
        _sending = true;
        _saveTimer?.Stop();
        _retryTimer?.Stop();
        try
        {
            if (_pendingUploads > 0)
            {
                // Files still uploading: send as soon as they are all there.
                SetSending(true, "Sends when the files are uploaded…");
                var results = await Task.WhenAll(_uploadTasks.ToArray());
                if (results.Any(ok => !ok))
                {
                    SetSending(false);
                    ShowInfo("Not sent: a file could not be attached. Remove it or attach it again, then send.");
                    return;
                }
            }
            await SendNowAsync(sendAt);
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
        if (status is not null) _status.Text = status;
        else if (!on) SetSave(_save, _saveError);
    }

    private async Task SendNowAsync(DateTime? sendAt)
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
                Notify(_session, new ComposeNotice(sendAt is null ? "Not sent. Your message is open again." : "Not scheduled any more. Your message is open again.", Ms: 4000));
            }
            catch (PosternApiException e)
            {
                Notify(_session, new ComposeNotice(e.Code == "network" ? "Couldn't take the message back: " + e.Message : "Too late to undo: the message has already gone out.", Error: true));
            }
        }

        // The window steps aside at once; it comes back exactly as it was if sending fails.
        SetSending(true, "Sending…");
        HideHost();
        var when = sendAt is { } at ? Presets.Describe(at, DateTime.Now) : null;
        Notify(_session, new ComposeNotice(when is null ? "Sending…" : $"Scheduled for {when}", Ms: undo > 0 ? undo * 1000 : 4000,
            ActionLabel: undo > 0 ? "Undo" : null, Action: undo > 0 ? TakeBackAsync : null));
        try
        {
            var id = await SaveAsync(force: _conflict is not null, must: true) ?? throw Unexpected();
            var req = new JsonObject();
            if (sendAt is { } t) req["sendAt"] = new DateTimeOffset(t).ToUniversalTime().ToString("yyyy-MM-ddTHH:mm:ss.fffZ", CultureInfo.InvariantCulture);
            else req["undoSeconds"] = undo;
            if (_followUp is { } f) req["followUpAt"] = new DateTimeOffset(f.At).ToUniversalTime().ToString("yyyy-MM-ddTHH:mm:ss.fffZ", CultureInfo.InvariantCulture);
            if (_base is not null) req["baseUpdatedAt"] = _base;
            var item = await Api.SendJsonAsync(HttpMethod.Post, "/api/v1/drafts/" + Uri.EscapeDataString(id) + "/send", req);
            outboxId = (string?)item?["id"];
            Log.Info($"compose: sent draft {id} as {outboxId} ({(string?)item?["status"]})");
            DropLocal();
            ForceClose();
            if (wantUndo) await TakeBackAsync();
            else if (sendAt is not null && (string?)item?["owner"] == "device")
                Notify(_session, new ComposeNotice($"Scheduled for {when}. Will be handed to your Hub when it's reachable.", Ms: 8000, ActionLabel: "Undo", Action: TakeBackAsync));
        }
        catch (Exception e) when (e is PosternApiException or InvalidOperationException)
        {
            Log.Info("compose: send failed: " + e.Message);
            SetSending(false);
            ShowHost();
            Activate();
            if (wantUndo)
            {
                Notify(_session, new ComposeNotice("Not sent. Your message is open again."));
                return;
            }
            var why = _conflict is not null ? "It was changed on another device. Choose which version to keep, then send again." : e.Message;
            ShowInfo($"{why} Your message is still here.", InfoBarSeverity.Error, "Not sent.", "Send again", () => _ = SendAsync(sendAt));
            Notify(_session, new ComposeNotice(subject.Length > 0 ? $"Couldn't send “{subject}”. It is open again, nothing was lost." : "Couldn't send your message. It is open again, nothing was lost.", Error: true));
        }
    }

    // ───────────────────────────────────── send later, remind me ──

    private void ShowSendLaterMenu()
    {
        var f = new MenuFlyout { Placement = FlyoutPlacementMode.BottomEdgeAlignedLeft };
        var header = new MenuFlyoutItem { Text = "Send later", IsEnabled = false };
        f.Items.Add(header);
        var now = DateTime.Now;
        foreach (var p in Presets.SendLater(now))
        {
            var i = new MenuFlyoutItem { Text = p.Label, KeyboardAcceleratorTextOverride = Presets.Hint(p, now), Icon = new FontIcon { Glyph = "" } };
            AutomationProperties.SetAutomationId(i, "ComposeSendLater-" + p.Id);
            var at = p.Local;
            i.Click += async (_, _) => await SendAsync(at);
            f.Items.Add(i);
        }
        f.Items.Add(new MenuFlyoutSeparator());
        var pick = new MenuFlyoutItem { Text = "Pick date and time…", Icon = new FontIcon { Glyph = "" } };
        AutomationProperties.SetAutomationId(pick, "ComposeSendLaterPick");
        pick.Click += async (_, _) =>
        {
            if (await PickWhenAsync("Send later", "Schedule") is { } at) await SendAsync(at);
        };
        f.Items.Add(pick);
        f.ShowAt(_sendLater);
    }

    private void BuildRemindMenu(MenuFlyout f)
    {
        f.Items.Clear();
        f.Items.Add(new MenuFlyoutItem { Text = "Remind me if nobody replies by…", IsEnabled = false });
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
        var pick = new MenuFlyoutItem { Text = "Pick date and time…", Icon = new FontIcon { Glyph = "" } };
        pick.Click += async (_, _) =>
        {
            if (await PickWhenAsync("Remind me if nobody replies by", "Set reminder") is { } at) SetFollowUp((at, Presets.Describe(at, DateTime.Now)));
        };
        f.Items.Add(pick);
        if (_followUp is not null)
        {
            var off = new MenuFlyoutItem { Text = "Don't remind me", Icon = new FontIcon { Glyph = "" } };
            AutomationProperties.SetAutomationId(off, "ComposeRemindOff");
            off.Click += (_, _) => SetFollowUp(null);
            f.Items.Add(off);
        }
    }

    private void SetFollowUp((DateTime At, string Label)? f)
    {
        _followUp = f;
        _remind.Content = IconText(f is null ? "" : "", f is null ? "Remind me" : "Remind me · " + f.Value.Label);
        AutomationProperties.SetName(_remind, f is null ? "Remind me if nobody replies" : $"Reminder if nobody replies: {f.Value.Label}");
    }

    /// <summary>A date and a time in the future (web WhenPicker's "pick a date").</summary>
    private async Task<DateTime?> PickWhenAsync(string title, string primary)
    {
        var tomorrow = DateTime.Today.AddDays(1).AddHours(Presets.DefaultHour);
        var date = new CalendarDatePicker { Header = "Date", Date = tomorrow.Date, MinDate = DateTime.Today, HorizontalAlignment = HorizontalAlignment.Stretch };
        AutomationProperties.SetAutomationId(date, "ComposeWhenDate");
        var time = new TimePicker { Header = "Time", Time = tomorrow.TimeOfDay, MinuteIncrement = 5, HorizontalAlignment = HorizontalAlignment.Stretch };
        AutomationProperties.SetAutomationId(time, "ComposeWhenTime");
        var error = new TextBlock { Visibility = Visibility.Collapsed, FontSize = 12, TextWrapping = TextWrapping.Wrap };
        _brushes.Set(error, TextBlock.ForegroundProperty, "SystemFillColorCriticalBrush");
        var panel = new StackPanel { Spacing = 12, Width = 320 };
        panel.Children.Add(date);
        panel.Children.Add(time);
        panel.Children.Add(error);
        DateTime? picked = null;
        var d = new ContentDialog { Title = title, Content = panel, PrimaryButtonText = primary, CloseButtonText = "Cancel", DefaultButton = ContentDialogButton.Primary };
        d.PrimaryButtonClick += (_, args) =>
        {
            var when = (date.Date?.Date ?? DateTime.Today) + time.Time;
            if (when <= DateTime.Now.AddMinutes(1))
            {
                error.Text = "Pick a time in the future.";
                error.Visibility = Visibility.Visible;
                args.Cancel = true;
                return;
            }
            picked = when;
        };
        return await DialogAsync(d) == ContentDialogResult.Primary ? picked : null;
    }
}
