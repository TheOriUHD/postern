using System.Globalization;
using System.Text.Json.Nodes;
using Microsoft.UI.Dispatching;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Postern.App.Services;
using Postern.Core.Api;
using Postern.Core.Compose;
using Postern.Core.Localization;
using Postern.Core.Models;
using Postern.Core.Settings;

namespace Postern.App.Views;

/// <summary>
/// Templates (menu and ";shortcut"), "Draft a reply with AI", and the copy of unsaved text this
/// computer keeps until the server has it (web: Composer.tsx, Editor.tsx, session.ts, localDrafts.ts).
/// </summary>
public sealed partial class ComposeWindow
{
    /// <summary>Web LOCAL_WRITE_MS: the copy is written this long after the last change.</summary>
    private const int LocalWriteMs = 300;

    private static readonly LocalDrafts Local = new(new FolderDraftCopyStore(AppPaths.ComposeDrafts));

    private List<ComposeTemplate> _templates = [];
    private string? _threadId;
    private bool _aiBusy;
    private string _owner = "";
    private string _localId = "local-" + Guid.NewGuid().ToString("N");
    private DispatcherQueueTimer? _localTimer;

    /// <summary>The key of this window's copy: the draft's id once the server has it.</summary>
    private string CopyId => _draftId ?? _localId;

    // ─────────────────────────────────────────────── templates ──

    private async Task LoadTemplatesAsync()
    {
        try
        {
            _templates = ComposeTemplates.Parse(await Api.GetJsonAsync("/api/v1/templates"));
        }
        catch (PosternApiException e)
        {
            Log.Info("compose: templates: " + e.Message);
            _templates = [];
        }
        _templatesButton.Visibility = _templates.Count > 0 ? Visibility.Visible : Visibility.Collapsed;
        // Built here rather than on Opening: items added while the flyout opens don't get their ;shortcut column.
        BuildTemplatesMenu((MenuFlyout)_templatesButton.Flyout);
        _editor.SetTemplates(_templates);
    }

    private void BuildTemplatesMenu(MenuFlyout f)
    {
        f.Items.Clear();
        var label = new MenuFlyoutItem { Text = Loc.Get("Compose_TemplatesLabel"), IsEnabled = false };
        Id(label, "ComposeTemplatesLabel");
        f.Items.Add(label);
        foreach (var t in _templates)
        {
            var item = new MenuFlyoutItem { Text = t.Name };
            if (ComposeTemplates.MenuHint(t) is { } hint)
            {
                // The web shows ";shortcut" at the row's right. This WinUI build doesn't draw
                // KeyboardAcceleratorTextOverride (not even with an accelerator), so it follows the name;
                // screen readers still get it as the item's accelerator key.
                item.Text = t.Name + "     " + hint;
                item.KeyboardAcceleratorTextOverride = hint;
            }
            Id(item, "ComposeTemplate-" + t.Id, t.Name);
            item.Click += (_, _) => InsertTemplate(t);
            f.Items.Add(item);
        }
    }

    /// <summary>From the menu: the text goes in where the caret was, the subject only into an empty one.</summary>
    private void InsertTemplate(ComposeTemplate t) => _ = InsertTemplateAsync(t);

    // ─────────────────────────────────────────────────────── AI ──

    private IEnumerable<string> Capabilities()
    {
        IEnumerable<string> caps = _session.State.Hub?.Capabilities ?? [];
#if DEBUG
        caps = caps.Concat(DevOptions.ExtraCapabilities);
#endif
        return caps;
    }

    private bool AiWanted => _session.SettingBool("aiEnabled", false) && Capabilities().Contains("ai");

    private void OnSettingsChanged() => DispatcherQueue.TryEnqueue(() =>
    {
        UpdateSendArchive();
        _ = UpdateAiAsync();
    });

    /// <summary>Shows "Draft a reply with AI" when the Hub offers AI, the AI buttons setting is on, and this answers a conversation.</summary>
    private async Task UpdateAiAsync()
    {
        if (AiWanted && _threadId is null && IsReply && _req.MessageId is { } mid) _threadId = await ThreadOfMessageAsync(mid);
        _aiButton.Visibility = ComposeRules.AiDraftAvailable(Capabilities(), _session.SettingBool("aiEnabled", false), _threadId) ? Visibility.Visible : Visibility.Collapsed;
    }

    private async Task<string?> ThreadOfMessageAsync(string messageId)
    {
        try
        {
            var m = await Api.GetJsonAsync("/api/v1/messages/" + Uri.EscapeDataString(messageId));
            return (string?)((m?["message"] ?? m) as JsonObject)?["threadId"];
        }
        catch (PosternApiException e)
        {
            Log.Info("compose: thread of the message: " + e.Message);
            return null;
        }
    }

    private async Task AiDraftAsync()
    {
        if (_aiBusy || _threadId is not { } threadId) return;
        _aiBusy = true;
        var content = _aiButton.Content;
        var ring = new ProgressRing { IsActive = true, Width = 14, Height = 14 };
        AutomationProperties.SetName(ring, Loc.Get("Compose_AiWriting"));
        _aiButton.Content = ring;
        _aiButton.IsEnabled = false;
        AutomationProperties.SetName(_aiButton, Loc.Get("Compose_AiWriting"));
        try
        {
            var r = await Api.SendJsonAsync(HttpMethod.Post, "/api/v1/ai/draft", new JsonObject { ["threadId"] = threadId });
            var html = PasteSanitizer.Sanitize((string?)r?["html"]);
            if (html.Length > 0) _editor.InsertHtml(html);
        }
        catch (PosternApiException e)
        {
            Log.Info("compose: ai draft: " + e.Code + " " + e.Message);
            ShowInfo(SettingsText.ErrorText(e), InfoBarSeverity.Error, Loc.Get("Compose_AiFailed"));
        }
        finally
        {
            _aiBusy = false;
            _aiButton.Content = content;
            _aiButton.IsEnabled = true;
            AutomationProperties.SetName(_aiButton, Loc.Get("Compose_AiDraft"));
        }
    }

    // ─────────────────────────────────────── the copy kept here ──

    private void ScheduleLocal()
    {
        if (_localTimer?.IsRunning == true) return;
        _localTimer ??= DispatcherQueue.CreateTimer();
        _localTimer.Interval = TimeSpan.FromMilliseconds(LocalWriteMs);
        _localTimer.IsRepeating = false;
        _localTimer.Tick -= OnLocalTimer;
        _localTimer.Tick += OnLocalTimer;
        _localTimer.Start();
    }

    private void OnLocalTimer(DispatcherQueueTimer t, object o) => _ = PersistLocalNowAsync();

    /// <summary>Writes the copy now (also after a failed save). Nothing is kept for an empty new message.</summary>
    private async Task PersistLocalNowAsync()
    {
        _localTimer?.Stop();
        if (!_loaded || _forceClose || _owner.Length == 0 || _savedRev >= _rev) return;
        if (_draftId is null && !await HasUserContentAsync())
        {
            Local.Remove(CopyId);
            return;
        }
        var copy = await BuildCopyAsync();
        if (_forceClose || _savedRev >= _rev) return; // saved meanwhile
        if ((string?)copy["id"] != CopyId)
        {
            // The first save got its id while the copy was being made.
            copy["id"] = CopyId;
            copy["onServer"] = _draftId is not null;
            copy["base"] = _base;
        }
        if (!Local.Write(copy)) Log.Info("compose: the copy of this message could not be kept on this computer");
    }

    private void DropLocal()
    {
        _localTimer?.Stop();
        Local.Remove(CopyId);
    }

    private static string Iso(DateTime t) => new DateTimeOffset(t).ToUniversalTime().ToString("yyyy-MM-ddTHH:mm:ss.fffZ", CultureInfo.InvariantCulture);

    private async Task<JsonObject> BuildCopyAsync()
    {
        var body = DraftBody(await _editor.GetBodyAsync());
        var fields = new JsonObject
        {
            ["identityId"] = _identityId,
            ["to"] = AddressesJson(_to.Value),
            ["cc"] = AddressesJson(_cc.Value),
            ["bcc"] = AddressesJson(_bcc.Value),
            ["subject"] = _subject.Text,
            ["attachments"] = new JsonArray(_attachments.Select(a => (JsonNode)new JsonObject
            {
                ["id"] = a.Id,
                ["filename"] = a.Filename,
                ["contentType"] = a.ContentType,
                ["size"] = a.Size,
                ["contentId"] = a.ContentId,
            }).ToArray()),
        };
        if (_replyMode is not null) fields["replyMode"] = _replyMode;
        if (_inReplyToMessageId is not null) fields["inReplyToMessageId"] = _inReplyToMessageId;
        if (_forwardOfMessageId is not null) fields["forwardOfMessageId"] = _forwardOfMessageId;
        if (_includeOriginalAttachments) fields["includeOriginalAttachments"] = true;
        if (_inReplyToHeader is not null) fields["inReplyToHeader"] = _inReplyToHeader;
        if (_references is { Count: > 0 }) fields["referencesHeader"] = new JsonArray(_references.Select(r => (JsonNode)r).ToArray());
        AddReceiptField(fields);
        Signing.Write(fields, _sign);
        var copy = new JsonObject
        {
            ["v"] = 1,
            ["id"] = CopyId,
            ["userId"] = _owner,
            ["at"] = 0,
            ["onServer"] = _draftId is not null,
            ["base"] = _base,
            ["handed"] = _handed,
            ["threadId"] = _threadId,
            ["fields"] = fields,
            ["body"] = body,
            [DraftFields.PlainText] = _editor.IsPlain,
            [DraftFields.Text] = _editor.IsPlain ? _editor.PlainText : null,
            ["plainSuffix"] = _plainSuffix,
            ["signature"] = _signature,
            ["signatureRemoved"] = _signatureRemoved,
            ["signatureBelow"] = _signatureBelow,
            ["quote"] = _quote,
            ["showCc"] = _ccRow.Visibility == Visibility.Visible,
            ["touched"] = new JsonArray(_touched.Select(t => (JsonNode)t).ToArray()),
            ["followUp"] = _followUp is { } f ? new JsonObject { ["at"] = Iso(f.At), ["label"] = f.Label } : null,
        };
        if (_req.MessageId is { } mid && _req.Mode is "reply" or "replyAll" or "forward") copy["prefill"] = new JsonObject { ["mode"] = _req.Mode, ["messageId"] = mid };
        else if (_req.Restored?["prefill"] is JsonObject p) copy["prefill"] = p.DeepClone();
        return copy;
    }

    /// <summary>Opens with the text this computer kept: it is newer than anything the server has (web applyCopy).</summary>
    private async Task ApplyCopyAsync(JsonObject c)
    {
        var f = c["fields"] as JsonObject ?? [];
        var id = (string?)c["id"] ?? _localId;
        var onServer = (bool?)c["onServer"] == true;
        _applying = true;
        _owner = (string?)c["userId"] ?? _owner;
        _localId = id;
        _draftId = onServer ? id : null;
        _base = (string?)c["base"];
        _handed = (string?)c["handed"];
        _threadId ??= (string?)c["threadId"];
        _replyMode = (string?)f["replyMode"];
        _identityId = (string?)f["identityId"] ?? DefaultIdentity()?.Id;
        _userPickedFrom = true;
        _to.SetValue(AddressesOf(f["to"]));
        _cc.SetValue(AddressesOf(f["cc"]));
        _bcc.SetValue(AddressesOf(f["bcc"]));
        ShowCc((bool?)c["showCc"] == true || _cc.Value.Count > 0);
        ShowBcc(_bcc.Value.Count > 0);
        _subject.Text = (string?)f["subject"] ?? "";
        _inReplyToMessageId = (string?)f["inReplyToMessageId"];
        _forwardOfMessageId = (string?)f["forwardOfMessageId"];
        _inReplyToHeader = (string?)f["inReplyToHeader"];
        _references = (f["referencesHeader"] as JsonArray)?.Select(x => (string?)x).OfType<string>().ToList();
        _includeOriginalAttachments = (bool?)f["includeOriginalAttachments"] == true;
        ReadReceiptFrom(f);
        _sign = Signing.Read(f);
        _attachments.Clear();
        foreach (var u in (f["attachments"] as JsonArray ?? []).OfType<JsonObject>())
            _attachments.Add(new Upload((string?)u["id"] ?? "", (string?)u["filename"] ?? "", (string?)u["contentType"] ?? "", (long?)u["size"] ?? 0, (string?)u["contentId"]));
        _editor.SetBody(DraftHtml.MapImageSources((string?)c["body"] ?? DraftHtml.EmptyBody, CidToDisplay()));
        _signature = (string?)c["signature"];
        _signatureRemoved = (bool?)c["signatureRemoved"] == true;
        _signatureBelow = (bool?)c["signatureBelow"] == true;
        _quote = (string?)c["quote"] ?? "";
        var prefill = c["prefill"] as JsonObject;
        var refetchQuote = (bool?)c["quoteDropped"] == true && prefill is not null;
        _quoteState = refetchQuote ? "loading" : _quote.Length > 0 ? "ready" : "none";
        if ((bool?)c[DraftFields.PlainText] == true)
        {
            // Plain text kept on this computer: signature and quote are in the text (and taken off again when unchanged).
            _editor.ShowPlain((string?)c[DraftFields.Text] ?? "");
            _plainSuffix = (string?)c["plainSuffix"] ?? "";
            SetFormatEnabled(false);
            refetchQuote = false;
        }
        _showQuote = _replyMode == "forward";
        _touched.Clear();
        _touched.UnionWith((c["touched"] as JsonArray ?? []).Select(x => (string?)x).OfType<string>());
        if (c["followUp"] is JsonObject fu && DateTimeOffset.TryParse((string?)fu["at"], CultureInfo.InvariantCulture, DateTimeStyles.None, out var at))
            _followUp = (at.LocalDateTime, (string?)fu["label"] ?? "");
        _conflict = null;
        _applying = false;
        BuildFromList();
        PushSignature();
        PushQuote();
        RebuildAttachments();
        UpdateTitle();
        _restoredBar.IsOpen = true;
        if (refetchQuote) _ = RefetchQuoteAsync(prefill!);
        // Unsaved by definition: to the server right away.
        _rev = 1;
        _savedRev = 0;
        SetSave("dirty");
        await Task.CompletedTask;
    }

    /// <summary>The quoted original was too big to keep in the copy: fetched again from the message.</summary>
    private async Task RefetchQuoteAsync(JsonObject prefill)
    {
        try
        {
            var answer = await Api.SendJsonAsync(HttpMethod.Post, "/api/v1/compose/prefill", new JsonObject { ["mode"] = (string?)prefill["mode"], ["messageId"] = (string?)prefill["messageId"] });
            _quote = DraftHtml.Split((string?)answer?["html"] ?? "", reply: true).Quote;
            _quoteState = _quote.Length > 0 ? "ready" : "none";
        }
        catch (PosternApiException e)
        {
            Log.Info("compose: quote of a kept copy: " + e.Message);
            _quoteState = "failed";
        }
        PushQuote();
        Bump();
    }
}
