using System.Text.Json;
using System.Text.Json.Nodes;
using Microsoft.UI.Dispatching;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Postern.App.Services;
using Postern.App.Views.Settings;
using Postern.Core.Api;
using Postern.Core.Compose;
using Postern.Core.Localization;
using Postern.Core.Models;
using Postern.Core.Settings;

namespace Postern.App.Views;

/// <summary>Loading, sender and signature, quoted text, autosave and conflicts (web: compose/session.ts).</summary>
public sealed partial class ComposeWindow
{
    private const int AutosaveMs = 1500;

    private sealed record Upload(string Id, string Filename, string ContentType, long Size, string? ContentId);

    private List<Identity> _identities = [];
    private string? _identityId;
    private bool _userPickedFrom;
    private string? _smartFrom, _smartFor;
    private string? _signature;
    private bool _signatureRemoved;
    /// <summary>The signature goes below the quoted text (a reply from an address set to bottom-post).</summary>
    private bool _signatureBelow;
    private string _quote = "";
    private bool _showQuote;
    private string _quoteState = "none"; // none, loading, ready, failed
    private string? _replyMode, _inReplyToMessageId, _forwardOfMessageId, _inReplyToHeader;
    private List<string>? _references;
    private bool _includeOriginalAttachments;
    private readonly List<Upload> _attachments = [];
    private readonly HashSet<string> _touched = [];
    private string? _draftId, _base, _lastPayload;
    private bool _createdHere, _wrote, _loaded, _applying;
    /// <summary>The text a send handed over and no later save has shown to be still a draft.</summary>
    private string? _handed;
    /// <summary>The outbox already had this message: nothing is left to save or send.</summary>
    private bool _sentElsewhere;
    private int _rev, _savedRev;
    private Task<string?>? _inflight;
    private DispatcherQueueTimer? _saveTimer, _retryTimer;
    private string _save = "idle"; // idle, dirty, saving, saved, error
    private string? _saveError;
    private JsonObject? _conflict;
    private bool _conflictShown;

    private PosternApiClient Api => _session.Api ?? throw new PosternApiException(null, "network", Loc.Get("Compose_ServiceNotRunning"));
    private bool IsReply => _replyMode is not null;
    private Identity? CurrentIdentity => _identities.FirstOrDefault(i => i.Id == _identityId);

    // ───────────────────────────────────────────── loading ──

    private async Task LoadAsync()
    {
        _loading.Visibility = Visibility.Visible;
        HideInfo();
        try
        {
            var dark = _root.ActualTheme == ElementTheme.Dark;
            var sendOnEnter = _session.Setting("sendShortcut", "mod+enter") == "enter";
            var editorInit = _editor.InitAsync(DraftHtml.EmptyBody, dark, sendOnEnter);
            _owner = _session.State.User?.Id ?? "";
            _threadId ??= _req.ThreadId;
            await LoadIdentitiesAsync();
            var templates = LoadTemplatesAsync();
            var certificates = LoadCertificatesAsync();
            var restoreSave = false;
            switch (_req.Mode)
            {
                case "restore" when _req.Restored is { } copy:
                    await editorInit;
                    await ApplyCopyAsync(copy);
                    restoreSave = true;
                    break;
                case "draft" when _req.DraftId is { } did && _owner.Length > 0 && Local.Get(did, _owner) is { } kept:
                    // This computer has newer text for the draft than the server (web session init).
                    await editorInit;
                    await ApplyCopyAsync(kept);
                    restoreSave = true;
                    break;
                case "reply" or "replyAll" or "forward" when _req.MessageId is { } mid:
                    _replyMode = _req.Mode;
                    _quoteState = "loading";
                    UpdateTitle();
                    var answer = await Api.SendJsonAsync(HttpMethod.Post, "/api/v1/compose/prefill", new JsonObject { ["mode"] = _req.Mode, ["messageId"] = mid });
                    await editorInit;
                    await ApplyPrefillAsync(answer as JsonObject ?? []);
                    break;
                case "draft" when _req.DraftId is { } id:
                    var list = await Api.GetJsonAsync("/api/v1/drafts");
                    var draft = (list?["drafts"] as JsonArray ?? []).OfType<JsonObject>().FirstOrDefault(d => (string?)d["id"] == id);
                    await editorInit;
                    if (draft is null)
                    {
                        ShowLoadFailed(Loc.Get("Compose_DraftGone"));
                        return;
                    }
                    ApplyDraft(draft);
                    break;
                case "mailto" when _req.Mailto is { } m:
                    await editorInit;
                    ApplyNew(m.To, m.Cc, m.Bcc, m.Subject, m.Body.Length > 0 ? DraftHtml.FromText(m.Body) : DraftHtml.EmptyBody);
                    if (m.InReplyTo is { Length: > 0 } irt) _inReplyToHeader = irt.Trim().Trim('<', '>');
                    AddRequestUploads();
                    break;
                default:
                    await editorInit;
                    ApplyNew([], [], [], "", DraftHtml.EmptyBody);
                    break;
            }
            _loaded = true;
            _loading.Visibility = Visibility.Collapsed;
            UpdateRecipientChecks();
            _ = LoadOriginalRecipientsAsync();
            UpdateSendArchive();
            // Inline, a reply goes under its conversation: no subject to write (web: only a forward has one).
            if (UnderConversation && IsReply && _replyMode != "forward")
            {
                _subjectRow.Visibility = Visibility.Collapsed;
                if (_subjectDivider is not null) _subjectDivider.Visibility = Visibility.Collapsed;
            }
            if (restoreSave) ScheduleSave(10);
            // A message opened again at start stays in the background (web: it does not take the focus).
            if (_req.Restored is null) FocusFirst();
            await templates;
            await certificates;
            await UpdateAiAsync();
        }
        catch (PosternApiException e)
        {
            Log.Info("compose: load failed: " + e.Message);
            ShowLoadFailed(_req.Mode == "draft" ? Loc.Format("Compose_LoadDraftFailed", SettingsText.ErrorText(e)) : _req.MessageId is not null ? Loc.Format("Compose_LoadOriginalFailed", SettingsText.ErrorText(e)) : SettingsText.ErrorText(e));
        }
        catch (Exception e)
        {
            Log.Info("compose: load failed: " + e);
            ShowLoadFailed(Loc.Format("Compose_LoadFailed", SettingsText.ErrorText(e)));
        }
    }

    private void ShowLoadFailed(string text)
    {
        _loading.Visibility = Visibility.Visible;
        ShowInfo(text, InfoBarSeverity.Error, Loc.Get("Compose_LoadFailedTitle"), Loc.Get("Compose_TryAgain"), () => _ = LoadAsync());
    }

    private void FocusFirst()
    {
        // New message or forward without anyone to send to: start in To. Otherwise in the text.
        var toFirst = _to.Value.Count == 0 && _cc.Value.Count == 0 && (!IsReply || _replyMode == "forward");
        DispatcherQueue.TryEnqueue(DispatcherQueuePriority.Low, () =>
        {
            if (toFirst) _to.FocusInput();
            else _editor.FocusText(end: false);
        });
    }

    /// <summary>The signature library, or null from a Hub without one (then the sender's own signatures).</summary>
    private List<LibrarySignature>? _signatureLibrary;

    private async Task LoadIdentitiesAsync()
    {
        if (_session.Has(Caps.SignatureLibrary))
        {
            try
            {
                _signatureLibrary = SignatureLibrary.Parse(await Api.GetJsonAsync("/api/v1/signatures"));
            }
            catch (PosternApiException e)
            {
                Log.Info("compose: signatures: " + e.Message);
            }
        }
        var r = await Api.GetJsonAsync("/api/v1/identities");
        _identities = (r?["identities"] as JsonArray ?? []).Select(IdentitySignatures.Parse).OfType<Identity>()
            .Where(i => i.Id.Length > 0)
            .OrderBy(i => MailboxOrder(i.MailboxId))
            .ThenBy(i => i.SortOrder)
            .ToList();
        BuildFromList();
    }

    private int MailboxOrder(string mailboxId)
    {
        var list = _session.State.Mailboxes;
        for (var i = 0; i < list.Count; i++)
            if (list[i].Id == mailboxId) return i;
        return int.MaxValue;
    }

    private void BuildFromList()
    {
        _applying = true;
        _from.Items.Clear();
        foreach (var i in _identities)
        {
            // A grid, not a horizontal stack: the address gets the width that is left and ends in "…".
            var row = new Grid { ColumnSpacing = 8 };
            row.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
            row.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
            row.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
            row.Children.Add(new Microsoft.UI.Xaml.Shapes.Ellipse { Width = 8, Height = 8, Fill = Ui.Brush(_session.State.Mailbox(i.MailboxId)?.Color), VerticalAlignment = VerticalAlignment.Center });
            var address = new TextBlock { Text = i.Label, VerticalAlignment = VerticalAlignment.Center, TextTrimming = TextTrimming.CharacterEllipsis };
            ToolTipService.SetToolTip(address, i.Label);
            Grid.SetColumn(address, 1);
            row.Children.Add(address);
            if (i.Id == _smartFrom && i.Id != _identityId)
            {
                var hint = new TextBlock { Text = Loc.Get("Compose_Suggested"), FontSize = 12, VerticalAlignment = VerticalAlignment.Center };
                _brushes.Set(hint, TextBlock.ForegroundProperty, "TextFillColorTertiaryBrush");
                Grid.SetColumn(hint, 2);
                row.Children.Add(hint);
            }
            var item = new ComboBoxItem { Content = row, Tag = i.Id };
            AutomationProperties.SetName(item, i.Label);
            _from.Items.Add(item);
        }
        _from.SelectedItem = _from.Items.OfType<ComboBoxItem>().FirstOrDefault(c => (string)c.Tag == _identityId);
        _from.IsEnabled = _identities.Count > 0;
        _applying = false;
        UpdateSigned();
    }

    private Identity? DefaultIdentity()
    {
        if (_req.IdentityId is { } want && _identities.FirstOrDefault(i => i.Id == want) is { } chosen) return chosen;
        // The default sender of the first mailbox (web adoptDefaultIdentity).
        return _identities.FirstOrDefault(i => i.IsDefault) ?? _identities.FirstOrDefault();
    }

    private void ApplyNew(List<Address> to, List<Address> cc, List<Address> bcc, string subject, string body)
    {
        _applying = true;
        var id = DefaultIdentity();
        _identityId = id?.Id;
        // A sender picked in the palette stays: Smart From does not switch away from it.
        if (_req.IdentityId is not null && id?.Id == _req.IdentityId) _userPickedFrom = true;
        _signature = id is not null && IdentitySignatures.SignatureFor(id, null) is { } s && !string.IsNullOrWhiteSpace(s) ? s : null;
        _signatureBelow = false;
        _to.SetValue(to);
        _cc.SetValue(cc);
        _bcc.SetValue(bcc);
        ShowCc(cc.Count > 0);
        ShowBcc(bcc.Count > 0);
        _subject.Text = subject;
        _editor.SetBody(body);
        _applying = false;
        BuildFromList();
        PushSignature();
        PushQuote();
        UpdateTitle();
        SetSave("idle");
        if (to.Count > 0 || subject.Length > 0 || ComposeRules.BodyHasContent(body))
        {
            // mailto: a message with content is worth keeping as soon as it opens.
            _touched.Add("to");
            Bump();
        }
        _ = SmartFromAsync();
    }

    private async Task ApplyPrefillAsync(JsonObject a)
    {
        var parts = DraftHtml.Split((string?)a["html"] ?? "", reply: true);
        _applying = true;
        _identityId = (string?)a["identityId"] ?? DefaultIdentity()?.Id;
        _to.SetValue(AddressesOf(a["to"]));
        _cc.SetValue(AddressesOf(a["cc"]));
        _bcc.SetValue(AddressesOf(a["bcc"]));
        ShowCc(_cc.Value.Count > 0);
        ShowBcc(_bcc.Value.Count > 0);
        _subject.Text = (string?)a["subject"] ?? "";
        _replyMode = (string?)a["replyMode"] ?? _replyMode;
        _inReplyToMessageId = (string?)a["inReplyToMessageId"];
        _forwardOfMessageId = (string?)a["forwardOfMessageId"];
        _inReplyToHeader = (string?)a["inReplyToHeader"];
        _references = (a["referencesHeader"] as JsonArray)?.Select(x => (string?)x).OfType<string>().ToList();
        _includeOriginalAttachments = (bool?)a["includeOriginalAttachments"] == true;
        _editor.SetBody(parts.Body);
        _signature = parts.Signature;
        _signatureRemoved = parts.SignatureRemoved;
        _signatureBelow = parts.SignatureBelow;
        // The Hub marks "no signature" when the address has none for replies: that is not the
        // person leaving it off, so switching the sender can still bring that sender's one.
        if (_signatureRemoved && CurrentIdentity is { } ci && IdentitySignatures.SignatureFor(ci, _replyMode ?? "reply").Trim().Length == 0)
            _signatureRemoved = false;
        _quote = parts.Quote;
        _quoteState = parts.Quote.Length > 0 ? "ready" : "none";
        _showQuote = _replyMode == "forward";
        _applying = false;
        if ((a["attachmentIds"] as JsonArray)?.Select(x => (string?)x).OfType<string>().ToList() is { Count: > 0 } ids)
        {
            // Forward from this computer: the engine copied the original's files for sending. Their names come from the original.
            var names = await OriginalAttachmentsAsync(_forwardOfMessageId);
            for (var i = 0; i < ids.Count; i++)
            {
                var n = i < names.Count ? names[i] : null;
                _attachments.Add(new Upload(ids[i], n?.Filename ?? Loc.Format("Compose_AttachmentN", i + 1), n?.ContentType ?? "application/octet-stream", n?.Size ?? 0, null));
            }
            _includeOriginalAttachments = false;
        }
        BuildFromList();
        PushSignature();
        PushQuote();
        RebuildAttachments();
        UpdateTitle();
        SetSave("idle");
    }

    private async Task<List<Attachment>> OriginalAttachmentsAsync(string? messageId)
    {
        if (messageId is null) return [];
        try
        {
            var m = await Api.GetJsonAsync("/api/v1/messages/" + Uri.EscapeDataString(messageId));
            var msg = (m?["message"] ?? m) as JsonObject;
            return (msg?["attachments"] as JsonArray ?? []).OfType<JsonObject>()
                .Where(x => (bool?)x["inline"] != true)
                .Select(x => new Attachment { Id = (string?)x["id"] ?? "", Filename = (string?)x["filename"] ?? "", ContentType = (string?)x["contentType"] ?? "", Size = (long?)x["size"] ?? 0 })
                .ToList();
        }
        catch (PosternApiException e)
        {
            Log.Info("compose: original attachments: " + e.Message);
            return [];
        }
    }

    private void ApplyDraft(JsonObject d)
    {
        _replyMode = (string?)d["replyMode"];
        var parts = DraftHtml.Split((string?)d["html"] ?? "", reply: _replyMode is not null);
        _applying = true;
        _draftId = (string?)d["id"];
        _base = (string?)d["updatedAt"];
        _threadId ??= (string?)d["threadId"];
        _identityId = (string?)d["identityId"] ?? DefaultIdentity()?.Id;
        _userPickedFrom = true;
        _to.SetValue(AddressesOf(d["to"]));
        _cc.SetValue(AddressesOf(d["cc"]));
        _bcc.SetValue(AddressesOf(d["bcc"]));
        ShowCc(_cc.Value.Count > 0);
        ShowBcc(_bcc.Value.Count > 0);
        _subject.Text = (string?)d["subject"] ?? "";
        _inReplyToMessageId = (string?)d["inReplyToMessageId"];
        _forwardOfMessageId = (string?)d["forwardOfMessageId"];
        _inReplyToHeader = (string?)d["inReplyToHeader"];
        _references = (d["referencesHeader"] as JsonArray)?.Select(x => (string?)x).OfType<string>().ToList();
        _includeOriginalAttachments = (bool?)d["includeOriginalAttachments"] == true;
        ReadReceiptFrom(d);
        _sign = Signing.Read(d);
        _attachments.Clear();
        foreach (var u in (d["attachments"] as JsonArray ?? []).OfType<JsonObject>())
            _attachments.Add(new Upload((string?)u["id"] ?? "", (string?)u["filename"] ?? "", (string?)u["contentType"] ?? "", (long?)u["size"] ?? 0, (string?)u["contentId"]));
        // Inline pictures: cid: references are shown from the uploads.
        _editor.SetBody(DraftHtml.MapImageSources(parts.Body, CidToDisplay()));
        _signature = parts.Signature;
        _signatureRemoved = parts.SignatureRemoved;
        _signatureBelow = parts.SignatureBelow;
        _quote = parts.Quote;
        _quoteState = parts.Quote.Length > 0 ? "ready" : "none";
        if ((bool?)d[DraftFields.PlainText] == true) OpenPlain((string?)d[DraftFields.Text] ?? "");
        else if (_editor.IsPlain)
        {
            _editor.ShowRich(DraftHtml.MapImageSources(parts.Body, CidToDisplay()));
            SetFormatEnabled(true);
        }
        _showQuote = _replyMode == "forward";
        _conflict = null;
        _applying = false;
        // What is here now is the server's version: a kept copy has done its job (web adopt).
        DropLocal();
        _touched.UnionWith(["to", "cc", "bcc", "subject", "identity", "attachments", "body"]);
        BuildFromList();
        PushSignature();
        PushQuote();
        RebuildAttachments();
        UpdateTitle();
        SetSave("saved");
        _ = RememberSavedAsync();
    }

    /// <summary>What was just loaded is what the server has: closing without a change saves nothing.</summary>
    private async Task RememberSavedAsync() => _lastPayload = (await BuildInputAsync()).ToJsonString();

    private static List<Address> AddressesOf(JsonNode? n) =>
        (n as JsonArray ?? []).OfType<JsonObject>()
            .Select(a => new Address { Name = (string?)a["name"] is { Length: > 0 } nm ? nm : null, Email = (string?)a["email"] ?? "" })
            .Where(a => a.Email.Length > 0)
            .ToList();

    private static JsonArray AddressesJson(IEnumerable<Address> list) =>
        new(list.Select(a => (JsonNode)(string.IsNullOrEmpty(a.Name) ? new JsonObject { ["email"] = a.Email } : new JsonObject { ["name"] = a.Name, ["email"] = a.Email })).ToArray());

    private Dictionary<string, string> CidToDisplay() =>
        _attachments.Where(a => a.ContentId is { Length: > 0 }).ToDictionary(a => "cid:" + a.ContentId, a => Compose.ComposeEditor.ImageHost + a.Id);

    private Dictionary<string, string> DisplayToCid() =>
        _attachments.Where(a => a.ContentId is { Length: > 0 }).ToDictionary(a => Compose.ComposeEditor.ImageHost + a.Id, a => "cid:" + a.ContentId);

    /// <summary>
    /// The editor's text as the draft keeps it: inline pictures as cid:, signature pictures (an
    /// edited signature brings them into the text) back at /api/v1/uploads/&lt;id&gt;, which sending
    /// turns into inline parts.
    /// </summary>
    private string DraftBody(string editorHtml) =>
        SignaturePictures.FromDisplay(DraftHtml.MapImageSources(editorHtml, DisplayToCid()), Compose.ComposeEditor.ImageHost);

    private async Task<(byte[] Data, string Type)?> LoadUploadAsync(string uploadId)
    {
        if (_session.Api is not { } api) return null;
        using var ms = new MemoryStream();
        await api.DownloadAsync("/api/v1/uploads/" + Uri.EscapeDataString(uploadId), ms);
        var data = ms.ToArray();
        // Signature pictures are not among the attachments: their type comes from their bytes.
        var type = _attachments.FirstOrDefault(a => a.Id == uploadId)?.ContentType is { Length: > 0 } t ? t : SignaturePictures.SniffContentType(data) ?? "image/png";
        return (data, type);
    }

    // ───────────────────────────────────────── sender, smart from ──

    private void SwitchIdentity(string id, bool byUser)
    {
        var next = _identities.FirstOrDefault(i => i.Id == id);
        if (next is null) return;
        var prev = CurrentIdentity;
        _signature = ComposeRules.SignatureAfterSwitch(_signature, _signatureRemoved, prev, next, _replyMode);
        if (IsReply) _signatureBelow = IdentitySignatures.PlacesBelow(next, _replyMode);
        _identityId = id;
        UpdateSigned();
        if (byUser)
        {
            _userPickedFrom = true;
            _touched.Add("identity");
            // The "suggested" hint is only shown on rows that are not selected; rebuild after the pick settles.
            if (_smartFrom is not null) DispatcherQueue.TryEnqueue(BuildFromList);
        }
        else BuildFromList();
        PushSignature();
        if (byUser || _rev > 0) Bump();
        UpdateRecipientChecks();
    }

    /// <summary>Smart From for new messages: the Hub suggests the sender you usually write to these people from.</summary>
    private async Task SmartFromAsync()
    {
        var first = _to.Value.FirstOrDefault(a => Addresses.IsValidEmail(a.Email))?.Email;
        if (first is null || IsReply || first == _smartFor || _session.Api is not { } api) return;
        _smartFor = first;
        try
        {
            var r = await api.SendJsonAsync(HttpMethod.Post, "/api/v1/compose/identity", new JsonObject { ["to"] = AddressesJson(_to.Value.Where(a => Addresses.IsValidEmail(a.Email))) });
            if ((string?)r?["identityId"] is not { Length: > 0 } id)
            {
                if (_smartFrom is not null) { _smartFrom = null; BuildFromList(); }
                return;
            }
            _smartFrom = id;
            if (!_userPickedFrom && id != _identityId) SwitchIdentity(id, byUser: false);
            else BuildFromList();
        }
        catch (PosternApiException e)
        {
            Log.Info("compose: smart from: " + e.Message);
        }
    }

    // ─────────────────────────────────────── signature, quote ──

    private void PushSignature()
    {
        _editor.SetSignature(!_signatureRemoved && _signature is { Length: > 0 } s ? PasteSanitizer.Sanitize(s) : null);
        _editor.SetSignatureBelow(_signatureBelow);
        PushComposeFont();
    }

    /// <summary>The sender's default font and size shown in the text (COMPOSE-HTML.md §5); never written into it.</summary>
    private void PushComposeFont()
    {
        var id = CurrentIdentity;
        _editor.SetComposeFont(ComposeFonts.ByKey(id?.ComposeFont)?.Stack, id is { ComposeFontSize: 12 or 18 or 24 } ? id.ComposeFontSize : 0);
    }

    /// <summary>The signature this message would get from its sender (new mail or reply), or null.</summary>
    private string? SenderSignature() =>
        CurrentIdentity is { } i && IdentitySignatures.SignatureFor(i, _replyMode) is { Length: > 0 } s ? s : null;

    /// <summary>The signature picked in the window: one of the sender's, or none (null).</summary>
    private void ChooseSignature(string? html)
    {
        if (html is null)
        {
            if (_signatureRemoved) return;
            _signatureRemoved = true;
        }
        else
        {
            _signature = html;
            _signatureRemoved = false;
        }
        PushSignature();
        Bump();
    }

    private void PushQuote()
    {
        var forward = _replyMode == "forward";
        string? status = _quoteState switch
        {
            "loading" => Loc.Get(forward ? "Compose_QuoteLoadingForward" : "Compose_QuoteLoadingReply"),
            "failed" => Loc.Get(forward ? "Compose_QuoteFailedForward" : "Compose_QuoteFailedReply"),
            _ => null,
        };
        var text = _quoteState == "ready" && _quote.Length > 0 ? DraftHtml.ToText(QuoteInner(_quote)) : null;
        _editor.SetQuote(text, _showQuote, canRemove: !forward, status);
        if (_includeOriginalAttachments)
        {
            var link = new HyperlinkButton { Content = Loc.Get("Compose_LeaveOut"), Padding = new Thickness(4, 0, 4, 0), FontSize = 12 };
            AutomationProperties.SetAutomationId(link, "ComposeLeaveOriginals");
            link.Click += (_, _) =>
            {
                _includeOriginalAttachments = false;
                _originalHint.Visibility = Visibility.Collapsed;
                Bump();
            };
            var sp = new Grid { ColumnDefinitions = { new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) }, new ColumnDefinition { Width = GridLength.Auto } }, HorizontalAlignment = HorizontalAlignment.Left };
            var t = new TextBlock { Text = Loc.Get("Compose_OriginalAttachmentsHint"), FontSize = 12, VerticalAlignment = VerticalAlignment.Center, TextWrapping = TextWrapping.Wrap };
            _brushes.Set(t, TextBlock.ForegroundProperty, "TextFillColorSecondaryBrush");
            sp.Children.Add(t);
            Grid.SetColumn(link, 1);
            sp.Children.Add(link);
            _originalHint.Child = sp;
            _originalHint.Visibility = Visibility.Visible;
        }
        else _originalHint.Visibility = Visibility.Collapsed;
    }

    /// <summary>The quote without its data-quote wrapper (web quoteInner).</summary>
    private static string QuoteInner(string quote)
    {
        var q = quote.Trim();
        if (q.StartsWith(DraftHtml.QuoteOpen, StringComparison.Ordinal) && q.EndsWith("</div>", StringComparison.Ordinal))
            return q[DraftHtml.QuoteOpen.Length..^6];
        return q;
    }

    private void RemoveSignature()
    {
        if (_signatureRemoved) return;
        _signatureRemoved = true;
        PushSignature();
        Bump();
        ShowInfo(Loc.Get("Compose_SignatureLeftOff"), InfoBarSeverity.Informational, null, Loc.Get("Compose_Undo"), RestoreSignature);
    }

    private void RestoreSignature()
    {
        _signatureRemoved = false;
        _signature ??= SenderSignature();
        PushSignature();
        Bump();
    }

    private void EditSignature()
    {
        var html = _signatureRemoved ? "" : _signature ?? "";
        _signatureRemoved = true;
        PushSignature();
        if (html.Length > 0) _editor.AppendHtml(PasteSanitizer.Sanitize(html));
        Bump();
    }

    private void RemoveQuote()
    {
        var previous = _quote;
        _quote = "";
        _quoteState = "none";
        PushQuote();
        Bump();
        ShowInfo(Loc.Get("Compose_QuoteRemoved"), InfoBarSeverity.Informational, null, Loc.Get("Compose_Undo"), () =>
        {
            _quote = previous;
            _quoteState = "ready";
            PushQuote();
            Bump();
        });
    }

    private void EditQuote()
    {
        if (_quote.Length == 0) return;
        var html = _quote;
        _quote = "";
        _quoteState = "none";
        PushQuote();
        _editor.AppendHtml(PasteSanitizer.Sanitize(QuoteInner(html)) is { Length: > 0 } clean ? "<blockquote>" + clean + "</blockquote>" : "");
        Bump();
        ShowInfo(Loc.Get("Compose_QuoteNowYours"), InfoBarSeverity.Informational);
    }

    // ───────────────────────────────────────────── saving ──

    /// <summary>The person changed something: save in a moment.</summary>
    private void Touch(string what)
    {
        if (_applying || !_loaded) return;
        _touched.Add(what);
        if (what is "to" or "cc" or "bcc") HideInfo();
        Bump();
    }

    private void Bump()
    {
        if (_sending || _closing) return;
        _rev++;
        if (_save is not ("saving" or "error")) SetSave("dirty");
        ScheduleLocal();
        ScheduleSave(AutosaveMs);
    }

    private void ScheduleSave(int ms)
    {
        _saveTimer ??= DispatcherQueue.CreateTimer();
        _saveTimer.Stop();
        _saveTimer.Interval = TimeSpan.FromMilliseconds(ms);
        _saveTimer.IsRepeating = false;
        _saveTimer.Tick -= OnSaveTimer;
        _saveTimer.Tick += OnSaveTimer;
        _saveTimer.Start();
    }

    private void OnSaveTimer(DispatcherQueueTimer t, object o) => _ = TrySaveAsync();

    private void StopTimers()
    {
        _saveTimer?.Stop();
        _retryTimer?.Stop();
        _localTimer?.Stop();
    }

    private void SetSave(string state, string? error = null)
    {
        _save = state;
        _saveError = error;
        _status.Text = state switch
        {
            "saving" => Loc.Get("Compose_Saving"),
            "saved" => Loc.Get("Compose_Saved"),
            "error" => Loc.Get("Compose_NotSaved"),
            _ => "",
        };
        AutomationProperties.SetName(_status, _status.Text.Length > 0 ? _status.Text : Loc.Get("Compose_NotSavedYetName"));
    }

    private async Task SaveNowAsync()
    {
        CommitRecipients();
        _rev++;
        await TrySaveAsync();
    }

    private async Task<bool> TrySaveAsync()
    {
        try
        {
            await SaveAsync();
            return true;
        }
        catch (Exception e) when (e is PosternApiException or InvalidOperationException)
        {
            return false;
        }
    }

    private void CommitRecipients()
    {
        _to.Commit();
        _cc.Commit();
        _bcc.Commit();
    }

    private async Task<JsonObject> BuildInputAsync()
    {
        string html, mapped;
        if (_editor.IsPlain)
        {
            // Plain text (§7): the whole message is the text, signature and quote included; no inline pictures.
            html = "";
            mapped = "";
        }
        else
        {
            mapped = DraftBody(await _editor.GetBodyAsync());
            html = DraftHtml.Join(new DraftParts(mapped, _signature, _quote, _signatureRemoved, _signatureBelow));
        }
        // Inline pictures the person deleted from the text are not sent along.
        var ids = _attachments.Where(a => a.ContentId is not { Length: > 0 } cid || mapped.Contains("cid:" + cid, StringComparison.Ordinal)).Select(a => (JsonNode)a.Id).ToArray();
        var o = new JsonObject
        {
            ["identityId"] = _identityId,
            ["to"] = AddressesJson(_to.Value),
            ["cc"] = AddressesJson(_cc.Value),
            ["bcc"] = AddressesJson(_bcc.Value),
            ["subject"] = _subject.Text,
            [DraftFields.Html] = html,
            ["attachmentIds"] = new JsonArray(ids),
        };
        if (_editor.IsPlain)
        {
            o[DraftFields.PlainText] = true;
            o[DraftFields.Text] = _editor.PlainText;
        }
        if (_replyMode is not null) o["replyMode"] = _replyMode;
        if (_inReplyToMessageId is not null) o["inReplyToMessageId"] = _inReplyToMessageId;
        if (_forwardOfMessageId is not null) o["forwardOfMessageId"] = _forwardOfMessageId;
        if (_includeOriginalAttachments) o["includeOriginalAttachments"] = true;
        if (_inReplyToHeader is not null) o["inReplyToHeader"] = _inReplyToHeader;
        if (_references is { Count: > 0 }) o["referencesHeader"] = new JsonArray(_references.Select(r => (JsonNode)r).ToArray());
        AddReceiptField(o);
        Signing.Write(o, _sign);
        return o;
    }

    /// <summary>Anything of the person's in it (prefilled recipients and subject of a reply are not).</summary>
    private async Task<bool> HasUserContentAsync()
    {
        if (_req.Mode == "draft") return true;
        if (_editor.IsPlain ? PlainBody().Trim().Length > 0 : ComposeRules.BodyHasContent(await _editor.GetBodyAsync())) return true;
        if (_attachments.Any(a => a.ContentId is null) && _touched.Contains("attachments")) return true;
        if (_touched.Contains("subject") && _subject.Text.Trim().Length > 0) return true;
        if (_touched.Overlaps(["to", "cc", "bcc"]) && (_to.Value.Count + _cc.Value.Count + _bcc.Value.Count) > 0) return true;
        return _pendingUploads > 0;
    }

    /// <summary>
    /// Saves now (one request at a time): POST /drafts the first time, then PUT /drafts/{id} with
    /// the version this window last saved. Returns the draft id (null: nothing worth saving yet).
    /// </summary>
    private async Task<string?> SaveAsync(bool force = false, bool must = false)
    {
        if (!_loaded) throw new InvalidOperationException(Loc.Get("Compose_StillLoading"));
        _saveTimer?.Stop();
        while (_inflight is { } running)
        {
            try
            {
                await running;
            }
            catch
            {
                // the next try decides
            }
        }
        var rev = _rev;
        var input = await BuildInputAsync();
        var payload = input.ToJsonString();
        if (_draftId is null && !must && !await HasUserContentAsync())
        {
            // Typed and deleted again before anything was saved: there is nothing to keep.
            _savedRev = rev;
            DropLocal();
            SetSave("idle");
            return null;
        }
        if (_draftId is not null && !force && _conflict is null && payload == _lastPayload)
        {
            ConfirmSaved(rev);
            return _draftId;
        }
        var run = RequestAsync(input, payload, rev, force);
        _inflight = run;
        try
        {
            return await run;
        }
        finally
        {
            if (_inflight == run) _inflight = null;
        }
    }

    private async Task<string?> RequestAsync(JsonObject input, string payload, int rev, bool force)
    {
        SetSave("saving");
        try
        {
            JsonObject d;
            if (_draftId is { } id)
            {
                var put = (JsonObject)input.DeepClone();
                if (!force && _base is not null) put["baseUpdatedAt"] = _base;
                try
                {
                    d = await Api.SendJsonAsync(HttpMethod.Put, "/api/v1/drafts/" + Uri.EscapeDataString(id), put) as JsonObject ?? throw Unexpected();
                }
                catch (PosternApiException e) when (e.Code == "conflict" && ConflictDraft(e) is { } theirs)
                {
                    if (!SameContent(theirs, input))
                    {
                        _conflict = theirs;
                        throw;
                    }
                    d = theirs; // our own earlier save got through unheard
                }
                catch (PosternApiException e) when (e.Code is "not_found" or SendRecovery.Code)
                {
                    // Sent or deleted elsewhere while this was open. An older Hub answers "not found"
                    // for a message in its outbox: it is asked before anything becomes a second draft.
                    if (SendRecovery.Item(await Api.GetJsonAsync("/api/v1/outbox"), id) is { } queued)
                        return await AlreadySendingAsync(queued, input, payload, rev);
                    if (e.Code == SendRecovery.Code) throw;
                    // Deleted: what is here is kept as a new draft.
                    _draftId = null;
                    _base = null;
                    d = await Api.SendJsonAsync(HttpMethod.Post, "/api/v1/drafts", input) as JsonObject ?? throw Unexpected();
                    _createdHere = true;
                }
            }
            else
            {
                d = await Api.SendJsonAsync(HttpMethod.Post, "/api/v1/drafts", input) as JsonObject ?? throw Unexpected();
                _createdHere = true;
            }
            var oldKey = CopyId;
            _draftId = (string?)d["id"] ?? _draftId;
            _base = (string?)d["updatedAt"] ?? _base;
            // The copy kept here follows the draft's id on the server from now on.
            if (oldKey != CopyId) Local.Remove(oldKey);
            _lastPayload = payload;
            _handed = null;
            _wrote = true;
            _conflict = null;
            _retryTimer?.Stop();
            ConfirmSaved(rev);
            return _draftId;
        }
        catch (PosternApiException e)
        {
            Log.Info("compose: save failed: " + e.Code + " " + e.Message);
            SetSave("error", SettingsText.ErrorText(e));
            // The text is only here now: keep a copy on this computer at once.
            _ = PersistLocalNowAsync();
            if (_conflict is not null) _ = ResolveConflictAsync();
            else if (e.Code is "network" or "timeout" || e.Status is null or >= System.Net.HttpStatusCode.InternalServerError)
            {
                // Tried again by itself; the text stays here meanwhile.
                _retryTimer ??= DispatcherQueue.CreateTimer();
                _retryTimer.Interval = TimeSpan.FromSeconds(5);
                _retryTimer.IsRepeating = false;
                _retryTimer.Tick -= OnSaveTimer;
                _retryTimer.Tick += OnSaveTimer;
                _retryTimer.Start();
            }
            throw;
        }
    }

    /// <summary>
    /// The draft is in the outbox. Text as it was handed over: the composer is done. Changed since:
    /// it stays, as a new message, and says that the earlier one is on its way.
    /// </summary>
    private async Task<string?> AlreadySendingAsync(JsonObject item, JsonObject input, string payload, int rev)
    {
        var id = _draftId!;
        if ((string?)item["status"] == "failed")
        {
            // It did not go out: back to the drafts, with what is here.
            var back = await Api.SendJsonAsync(HttpMethod.Post, "/api/v1/outbox/" + Uri.EscapeDataString((string?)item["id"] ?? "") + "/cancel");
            var put = (JsonObject)input.DeepClone();
            put["baseUpdatedAt"] = (string?)back?["updatedAt"];
            var again = await Api.SendJsonAsync(HttpMethod.Put, "/api/v1/drafts/" + Uri.EscapeDataString(id), put) as JsonObject ?? throw Unexpected();
            Stored(again, payload, rev);
            if ((bool?)item["maybeSent"] == true)
            {
                // It may be out: only the person's own next Send sends it again.
                var ask = Loc.Get("Compose_SendAgainQuestion");
                if (_sending) throw new InvalidOperationException(ask);
                ShowInfo(ask, InfoBarSeverity.Warning);
                return _draftId;
            }
            if ((string?)item["error"] is { Length: > 0 } why) ShowInfo(why, InfoBarSeverity.Error);
            return _draftId;
        }
        if (payload == (_handed ?? _lastPayload))
        {
            // While sending, SendNowAsync takes it from here.
            if (_sending) return id;
            _sentElsewhere = true;
            _savedRev = rev;
            DropLocal();
            Notify(_session, new ComposeNotice(Loc.Get(SendRecovery.NoticeKey(item))));
            ForceClose();
            return id;
        }
        var message = Loc.Get(SendRecovery.EarlierKey(item));
        DropLocal();
        _draftId = null;
        _base = null;
        _handed = null;
        var d = await Api.SendJsonAsync(HttpMethod.Post, "/api/v1/drafts", input) as JsonObject ?? throw Unexpected();
        _createdHere = true;
        Stored(d, payload, rev);
        ShowInfo(message, InfoBarSeverity.Warning);
        // Never sent on in the same breath: a second message only goes when the person says so.
        if (_sending) throw new InvalidOperationException(message);
        return _draftId;
    }

    /// <summary>The Hub stored this text: it is a draft there.</summary>
    private void Stored(JsonObject d, string payload, int rev)
    {
        var oldKey = CopyId;
        _draftId = (string?)d["id"] ?? _draftId;
        _base = (string?)d["updatedAt"] ?? _base;
        if (oldKey != CopyId) Local.Remove(oldKey);
        _lastPayload = payload;
        _handed = null;
        _wrote = true;
        _conflict = null;
        _retryTimer?.Stop();
        ConfirmSaved(rev);
    }

    private static PosternApiException Unexpected() => new(null, "invalid_response", Loc.Get("Compose_UnexpectedAnswer"));

    private static JsonObject? ConflictDraft(PosternApiException e)
    {
        if (e.Details is not { } d || d.ValueKind != JsonValueKind.Object || !d.TryGetProperty("draft", out var draft)) return null;
        return JsonNode.Parse(draft.GetRawText()) as JsonObject;
    }

    private static bool SameContent(JsonObject theirs, JsonObject input) =>
        Signing.Read(theirs) == Signing.Read(input) && (string?)theirs["html"] == (string?)input["html"] && (string?)theirs["subject"] == (string?)input["subject"]
        && ((bool?)theirs[DraftFields.PlainText] == true) == ((bool?)input[DraftFields.PlainText] == true)
        && ((bool?)input[DraftFields.PlainText] != true || (string?)theirs[DraftFields.Text] == (string?)input[DraftFields.Text])
        && string.Join(",", AddressesOf(theirs["to"]).Select(a => a.Email)) == string.Join(",", AddressesOf(input["to"]).Select(a => a.Email));

    private void ConfirmSaved(int rev)
    {
        if (rev > _savedRev) _savedRev = rev;
        if (_savedRev >= _rev)
        {
            // Confirmed by the server: the copy kept here has done its job.
            DropLocal();
            SetSave(_draftId is null ? "idle" : "saved");
        }
        else
        {
            SetSave("dirty");
            ScheduleSave(AutosaveMs);
        }
    }

    /// <summary>Changed on another device meanwhile: which version stays (web: "Keep mine" / "Use the other version").</summary>
    private async Task ResolveConflictAsync()
    {
        if (_conflictShown || _conflict is not { } theirs) return;
        _conflictShown = true;
        try
        {
            var d = new ContentDialog
            {
                Title = Loc.Get("Compose_ConflictTitle"),
                Content = new TextBlock { Text = Loc.Get("Compose_ConflictQuestion"), TextWrapping = TextWrapping.Wrap },
                PrimaryButtonText = Loc.Get("Compose_KeepMine"),
                SecondaryButtonText = Loc.Get("Compose_UseOther"),
                CloseButtonText = Loc.Get("Compose_DecideLater"),
                DefaultButton = ContentDialogButton.Primary,
            };
            var r = await DialogAsync(d);
            if (r == ContentDialogResult.Primary)
            {
                _conflict = null;
                await TrySaveForcedAsync();
            }
            else if (r == ContentDialogResult.Secondary)
            {
                ApplyDraft(theirs);
            }
            else ShowInfo(Loc.Get("Compose_ConflictWaiting"), InfoBarSeverity.Warning, null, Loc.Get("Compose_Choose"), () => _ = ResolveConflictAsync());
        }
        finally
        {
            _conflictShown = false;
        }
    }

    private async Task TrySaveForcedAsync()
    {
        try
        {
            await SaveAsync(force: true);
        }
        catch (Exception e) when (e is PosternApiException or InvalidOperationException)
        {
            ShowInfo(SettingsText.ErrorText(e), InfoBarSeverity.Error, Loc.Get("Compose_NotSavedYetTitle"));
        }
    }

    // ─────────────────────────────────────── close, discard ──

    private bool _closing;

    /// <summary>Close and keep the message as a draft; an untouched one is dropped. Stays open (saying why) when saving fails.</summary>
    private async Task CloseAndKeepAsync()
    {
        if (_closing || _sending) return;
        _closing = true;
        try
        {
            CommitRecipients();
            if (!_loaded)
            {
                ForceClose();
                return;
            }
            if (_pendingUploads > 0 && !await FinishUploadsAsync())
            {
                _closing = false;
                ShowHost();
                Activate();
                return;
            }
            if (!await HasUserContentAsync())
            {
                var id = _draftId;
                var created = _createdHere;
                DropLocal();
                ForceClose();
                if (id is not null && created)
                {
                    try
                    {
                        await Api.SendJsonAsync(HttpMethod.Delete, "/api/v1/drafts/" + Uri.EscapeDataString(id));
                    }
                    catch (PosternApiException e)
                    {
                        Notify(_session, new ComposeNotice(Loc.Format("Compose_DeleteEmptyFailed", SettingsText.ErrorText(e)), Error: true));
                    }
                }
                return;
            }
            var unsaved = _savedRev < _rev || _save is "error" or "saving" or "dirty";
            if (unsaved)
            {
                try
                {
                    await SaveAsync(must: false);
                    if (_sentElsewhere) return;
                }
                catch (Exception e) when (e is PosternApiException or InvalidOperationException)
                {
                    ShowHost();
                    _closing = false;
                    ShowInfo(_conflict is not null ? Loc.Get("Compose_KeepOpenConflict") : Loc.Format("Compose_KeepOpenError", SettingsText.ErrorText(e)), InfoBarSeverity.Error, Loc.Get("Compose_NotSavedYetTitle"), Loc.Get("Compose_TryAgain"), () => _ = CloseAndKeepAsync());
                    return;
                }
            }
            var say = (unsaved || _wrote) && _draftId is not null;
            ForceClose();
            if (say) Notify(_session, new ComposeNotice(Loc.Get("Compose_SavedToDrafts")));
        }
        finally
        {
            if (!_forceClose) _closing = false;
        }
    }

    /// <summary>
    /// Closing while files are still uploading: a window of its own steps aside, the uploads go
    /// on, and the draft is saved once they are in it. False: a file failed.
    /// </summary>
    private async Task<bool> FinishUploadsAsync()
    {
        await PersistLocalNowAsync();
        var waiting = Loc.Get("Compose_SavingAfterUploads");
        if (_window is not null)
        {
            HideHost();
            Notify(_session, new ComposeNotice(waiting));
        }
        else ShowInfo(waiting, InfoBarSeverity.Informational);
        var running = _uploadTasks.Where(t => !t.IsCompleted).ToArray();
        var pictures = _pictureFailures;
        var results = await Task.WhenAll(running);
        var ok = results.All(done => done) && pictures == _pictureFailures;
        if (ok) HideInfo();
        return ok;
    }

    private async Task DiscardAsync()
    {
        if (_sending) return;
        var untouched = _draftId is null && !await HasUserContentAsync();
        if (!untouched && !await ConfirmAsync(Loc.Get("Compose_DiscardTitle"), Loc.Get("Compose_DiscardText"), Loc.Get("Compose_Discard"), Loc.Get("Compose_Cancel"), danger: true)) return;
        _closing = true;
        StopTimers();
        while (_inflight is { } running)
        {
            try
            {
                await running;
            }
            catch
            {
                // gone anyway
            }
        }
        var id = _draftId;
        DropLocal();
        ForceClose();
        if (id is null) return;
        try
        {
            await Api.SendJsonAsync(HttpMethod.Delete, "/api/v1/drafts/" + Uri.EscapeDataString(id));
            Notify(_session, new ComposeNotice(Loc.Get("Compose_DraftDiscarded")));
        }
        catch (PosternApiException e) when (e.Code == "not_found")
        {
            Notify(_session, new ComposeNotice(Loc.Get("Compose_DraftDiscarded")));
        }
        catch (PosternApiException e)
        {
            Notify(_session, new ComposeNotice(Loc.Format("Compose_DeleteFailed", SettingsText.ErrorText(e)), Error: true));
        }
    }
}
