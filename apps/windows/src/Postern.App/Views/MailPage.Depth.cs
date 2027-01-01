using System.Globalization;
using System.Runtime.InteropServices.WindowsRuntime;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Input;
using Microsoft.UI.Xaml.Media;
using Microsoft.Web.WebView2.Core;
using Postern.App.Services;
using Postern.App.Services.Desktop;
using Postern.Core.Api;
using Postern.Core.Localization;
using Postern.Core.Models;
using Postern.Core.Rendering;
using Windows.ApplicationModel.DataTransfer;
using Windows.Storage;
using Windows.System;
using Postern.Core.Settings;

namespace Postern.App.Views;

/// <summary>
/// Reading depth (batch 2D) in the reading pane: where links really go (a bubble while the pointer
/// is on one, a check before opening a link whose text shows another domain), text size, the
/// plain-text view, translation through the Hub's AI, the signature badge and the message's
/// details (mailed-by, signed-by, SPF/DKIM/DMARC, TLS), per-message print, .eml and PDF, dragging
/// messages out as .eml files, attached messages, attachments as one zip, and very long messages.
/// </summary>
public sealed partial class MailPage
{
    /// <summary>A long message is served by the app under this address instead of NavigateToString (2 MB limit).</summary>
    private const string ServedUrl = "https://postern-reader.invalid/message.html";

    private Dictionary<string, LinkInfo> _links = [];
    private Border _hover = null!;
    private TextBlock _hoverText = null!;
    private double _zoom = 1;
    private string? _servedDoc;
    private Button? _largeButton;
    private MessageBody? _largeBody;
    // The plain-text view or a translation of the shown message (null: as formatted).
    private string? _viewMode;
    private MessageBody? _formattedBody;
    private Border? _viewBar;
    private TextBlock? _viewText;
    private Button? _viewBack;
    private ProgressRing? _viewRing;
    private ContentControl? _sigHost;
    private Button? _detailsButton;
    private bool? _aiConfigured;
    private DateTimeOffset _aiCheckedAt;
    private int _viewRun;
    private bool _hoverLogged;

    private void InitDepth()
    {
        _zoom = DesktopSettings.ReaderZoom;
        (_hover, _hoverText) = ReadingWidgets.HoverBubble();
        BodyArea.Children.Add(_hover);
        AutomationProperties.SetAutomationId(Body, "MessageBody");

        // The tree's parents are known once the page is loaded.
        Loaded += (_, _) => AttachDepthUi();

        // "Show the whole message" for a message too long for the WebView's direct route.
        _largeButton = new Button { Content = Loc.Get("MailRead_ShowWhole"), Visibility = Visibility.Collapsed };
        AutomationProperties.SetAutomationId(_largeButton, "BodyShowWhole");
        _largeButton.Click += (_, _) => ShowWholeMessage();
        BodyMessagePanel.Children.Add(_largeButton);

        // Text size: Ctrl+plus / Ctrl+minus / Ctrl+0 (also the number pad).
        void Key(VirtualKey key, int dir)
        {
            var k = new KeyboardAccelerator { Key = key, Modifiers = VirtualKeyModifiers.Control };
            k.Invoked += async (sender, e) =>
            {
                e.Handled = true;
                await SetZoomAsync(dir);
            };
            KeyboardAccelerators.Add(k);
        }
        Key((VirtualKey)187, 1);
        Key(VirtualKey.Add, 1);
        Key((VirtualKey)189, -1);
        Key(VirtualKey.Subtract, -1);
        Key(VirtualKey.Number0, 0);
        Key(VirtualKey.NumberPad0, 0);

        // Messages leave the reading pane as .eml files.
        MessageList.CanDragItems = true;
        MessageList.DragItemsStarting += OnMessageDragStarting;
        MsgAvatar.CanDrag = true;
        MsgAvatar.DragStarting += (_, e) =>
        {
            if (_shownMessage is not { } m || _s.Api is null)
            {
                e.Cancel = true;
                return;
            }
            AddEmlData(e.Data, [(m.Id, m.Subject)]);
            e.Data.RequestedOperation = DataPackageOperation.Copy;
        };
        _ = CheckAiAsync();
    }

    /// <summary>The signature badge and details button by the date, the plain-text / translation bar under the pictures bar.</summary>
    private void AttachDepthUi()
    {
        // Signature badge and the details button next to the date.
        if (_sigHost is null && (MsgDate.Parent ?? VisualTreeHelper.GetParent(MsgDate)) is StackPanel dateRow)
        {
            _sigHost = new ContentControl { VerticalAlignment = VerticalAlignment.Center, IsTabStop = false };
            dateRow.Children.Insert(0, _sigHost);
            _detailsButton = new Button { Background = Ui.Transparent, BorderThickness = new Thickness(0), Padding = new Thickness(6), Content = new FontIcon { Glyph = "\uE946", FontSize = 14 } };
            AutomationProperties.SetAutomationId(_detailsButton, "MsgDetails");
            AutomationProperties.SetName(_detailsButton, Loc.Get("MailDetails_Button"));
            ToolTipService.SetToolTip(_detailsButton, Loc.Get("MailDetails_Button"));
            _detailsButton.Click += (_, _) =>
            {
                if (_shownMessage is { } m) _ = ShowDetailsAsync(m, _detailsButton);
            };
            dateRow.Children.Insert(dateRow.Children.IndexOf(MsgDate) + 1, _detailsButton);
        }

        // The plain-text / translation bar, under the pictures bar.
        if (_viewBar is null && (ImagesBar.Parent ?? VisualTreeHelper.GetParent(ImagesBar)) is StackPanel bars)
        {
            _viewText = new TextBlock { VerticalAlignment = VerticalAlignment.Center, TextWrapping = TextWrapping.Wrap };
            AutomationProperties.SetAutomationId(_viewText, "ViewBarText");
            _viewRing = new ProgressRing { Width = 14, Height = 14, IsActive = false, Visibility = Visibility.Collapsed, VerticalAlignment = VerticalAlignment.Center };
            _viewBack = new Button { VerticalAlignment = VerticalAlignment.Center };
            AutomationProperties.SetAutomationId(_viewBack, "ViewBarBack");
            _viewBack.Click += async (_, _) => await ShowFormattedAsync();
            var g = new Grid { ColumnSpacing = 10 };
            g.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
            g.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
            g.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
            var icon = new Grid { VerticalAlignment = VerticalAlignment.Center, Children = { new FontIcon { Glyph = "\uE8C1", FontSize = 14 }, _viewRing } };
            g.Children.Add(icon);
            Grid.SetColumn(_viewText, 1);
            g.Children.Add(_viewText);
            Grid.SetColumn(_viewBack, 2);
            g.Children.Add(_viewBack);
            _viewBar = new Border
            {
                Child = g,
                Visibility = Visibility.Collapsed,
                CornerRadius = new CornerRadius(6),
                Padding = new Thickness(12, 4, 4, 4),
                BorderThickness = new Thickness(1),
                Background = Settings.SettingsUi.Res("CardBackgroundFillColorSecondaryBrush"),
                BorderBrush = Settings.SettingsUi.Res("CardStrokeColorDefaultBrush"),
            };
            AutomationProperties.SetAutomationId(_viewBar, "ViewBar");
            bars.Children.Insert(bars.Children.IndexOf(ImagesBar) + 1, _viewBar);
        }

        Log.Info($"reading pane: depth ui (date row {_sigHost is not null}, view bar {_viewBar is not null})");
    }

    /// <summary>The body view's link bubble and the app-served long document (called once the WebView2 is ready).</summary>
    private void InitDepthBody(CoreWebView2 core)
    {

        // The status bar is off; its text (the link under the pointer) shows in our own bubble.
        core.StatusBarTextChanged += (sender, _) =>
        {
            var text = sender.StatusBarText;
            if (text.Length > 0 && !_hoverLogged)
            {
                _hoverLogged = true;
                Log.Info("reading pane: link hover (status)");
            }
            ReadingWidgets.ShowHover(_hover, _hoverText, text, _links);
        };
    }

    /// <summary>The one document the app serves itself (a long message); null for every other request.</summary>
    private CoreWebView2WebResourceResponse? ServedDocument(CoreWebView2Environment env, string uri)
    {
        if (_servedDoc is not { } doc || !string.Equals(uri, ServedUrl, StringComparison.Ordinal)) return null;
        var bytes = System.Text.Encoding.UTF8.GetBytes(doc);
        return env.CreateWebResourceResponse(new MemoryStream(bytes).AsRandomAccessStream(), 200, "OK", "Content-Type: text/html; charset=utf-8");
    }

    private void OpenLink(string uri) => _ = ReadingWidgets.OpenLinkAsync(_s, uri, _links, XamlRoot, ActualTheme, _confirmLinks);

    private MailDocument.PrintHeader? PrintHeaderFor(Message? m)
    {
        if (m is null) return null;
        static string F(Address a) => string.IsNullOrWhiteSpace(a.Name) ? a.Email : $"{a.Name} <{a.Email}>";
        return new MailDocument.PrintHeader(m.Subject, F(m.From), m.To.Count > 0 ? string.Join(", ", m.To.Select(F)) : null, m.Cc.Count > 0 ? string.Join(", ", m.Cc.Select(F)) : null, Ui.LongDate(m.Date),
            m.Attachments.Where(a => !a.Inline && !(m.Invite is not null && IsCalendar(a))).Select(a => a.Filename).ToList());
    }

    /// <summary>The body document for a message, with this window's text size and its print header.</summary>
    private string? BuildBody(MessageBody body, bool dark, bool limit = true)
    {
        _links = LinkSafety.Index(body.Html);
        _hover.Visibility = Visibility.Collapsed;
        return MailDocument.Build(body, _s.Api?.BaseUrl, dark, _zoom, PrintHeaderFor(_shownMessage), limit);
    }

    /// <summary>Too long for NavigateToString: say so, with the way to show it anyway.</summary>
    private void ShowLargeMessage(MessageBody body)
    {
        ShowBodyMessage(Loc.Get("MailRead_LongMessage"));
        _largeBody = body;
        if (_largeButton is not null) _largeButton.Visibility = Visibility.Visible;
    }

    private void ShowWholeMessage()
    {
        if (_largeBody is not { } body || !_bodyReady) return;
        var doc = BuildBody(body, ActualTheme == ElementTheme.Dark, limit: false);
        if (doc is null) return;
        _servedDoc = doc;
        BodyMessagePanel.Visibility = Visibility.Collapsed;
        Body.Visibility = Visibility.Visible;
        _internalNavigation = true;
        Body.CoreWebView2.Navigate(ServedUrl);
        Log.Info($"reading pane: long message served ({doc.Length / 1024} KB)");
    }

    /// <summary>A new message in the pane: back to its formatted view, its own signature.</summary>
    private void ResetMessageView(Message m)
    {
        _viewRun++;
        _viewMode = null;
        _formattedBody = null;
        _largeBody = null;
        _servedDoc = null;
        if (_largeButton is not null) _largeButton.Visibility = Visibility.Collapsed;
        if (_viewBar is not null) _viewBar.Visibility = Visibility.Collapsed;
        ShowSignature(null);
        if (DateTimeOffset.UtcNow - _aiCheckedAt > TimeSpan.FromMinutes(2)) _ = CheckAiAsync();
    }

    private void ShowSignature(MessageSignature? sig)
    {
        if (_sigHost is null) return;
        _sigHost.Content = sig is null ? null : ReadingWidgets.SignatureBadge(sig);
    }

    private async Task CheckAiAsync()
    {
        if (_s.Api is not { } api) return;
        _aiCheckedAt = DateTimeOffset.UtcNow;
        _aiConfigured = await api.IsAiConfiguredAsync();
    }

    // ───────────────────────────────────────────── text size ──

    private async Task SetZoomAsync(int direction)
    {
        var z = TextZoom.Step(_zoom, direction);
        if (Math.Abs(z - _zoom) < 0.001 && direction != 0) return;
        _zoom = z;
        DesktopSettings.ReaderZoom = z;
        Log.Info("reading pane: text size " + TextZoom.Percent(z));
        ShowNote(Loc.Format("MailZoom_Now", TextZoom.Percent(z)), ms: 1500);
        if (!_bodyReady || Body.CoreWebView2 is not { } core || Body.Visibility != Visibility.Visible) return;
        try
        {
            await core.ExecuteScriptAsync("document.documentElement.style.zoom='" + z.ToString("0.##", CultureInfo.InvariantCulture) + "'");
            await FitBodyAsync();
        }
        catch (Exception e)
        {
            Log.Info("reading pane: zoom: " + e.Message);
        }
    }

    /// <summary>
    /// Ctrl+plus / Ctrl+minus / Ctrl+0 and Ctrl+wheel while the focus is inside the message: the
    /// page has scripts off and XAML shortcuts don't reach into the WebView, so a listener put in
    /// from here (injected scripts still run) reports the key through the document title.
    /// </summary>
    private static async Task ListenForZoomKeysAsync(CoreWebView2 core)
    {
        const string script = """
            (()=>{if(window.__pz)return;window.__pz=1;let n=0;const go=d=>{document.title='postern-zoom:'+d+':'+(++n);};
            addEventListener('keydown',e=>{if(!e.ctrlKey||e.altKey)return;const k=e.key;
              const d=(k==='+'||k==='='||k==='Add')?1:(k==='-'||k==='_'||k==='Subtract')?-1:k==='0'?0:null;
              if(d===null)return;e.preventDefault();go(d);},true);
            addEventListener('wheel',e=>{if(!e.ctrlKey)return;e.preventDefault();go(e.deltaY<0?1:-1);},{capture:true,passive:false});})()
            """;
        try { await core.ExecuteScriptAsync(script); }
        catch (Exception e) { Log.Info("reading pane: zoom keys: " + e.Message); }
    }

    private void OnZoomTitle(string title)
    {
        const string prefix = "postern-zoom:";
        if (!title.StartsWith(prefix, StringComparison.Ordinal)) return;
        var parts = title[prefix.Length..].Split(':');
        if (parts.Length == 2 && int.TryParse(parts[0], out var dir) && dir is >= -1 and <= 1)
            DispatcherQueue.TryEnqueue(async () => await SetZoomAsync(dir));
    }

    private MenuFlyoutSubItem ZoomMenu()
    {
        var sub = new MenuFlyoutSubItem { Text = Loc.Format("MailZoom_Menu", TextZoom.Percent(_zoom)), Icon = new FontIcon { Glyph = "\uE8D2" } };
        AutomationProperties.SetAutomationId(sub, "MsgMenuZoom");
        MenuFlyoutItem Z(string key, string hint, int dir, string auto)
        {
            var i = new MenuFlyoutItem { Text = Loc.Get(key), KeyboardAcceleratorTextOverride = Loc.Get(hint) };
            AutomationProperties.SetAutomationId(i, auto);
            i.Click += async (_, _) => await SetZoomAsync(dir);
            return i;
        }
        sub.Items.Add(Z("MailZoom_In", "MailZoom_InKeys", 1, "MsgMenuZoomIn"));
        sub.Items.Add(Z("MailZoom_Out", "MailZoom_OutKeys", -1, "MsgMenuZoomOut"));
        sub.Items.Add(Z("MailZoom_Reset", "MailZoom_ResetKeys", 0, "MsgMenuZoomReset"));
        return sub;
    }

    // ───────────────────────────────────────────── the message menu ──

    /// <summary>The 2D entries of the per-message menu (after "View source").</summary>
    private void AddDepthItems(MenuFlyout f, Message m)
    {
        var shown = _shownMessage?.Id == m.Id && !ShowsWholeConversation;
        f.Items.Add(Item(Loc.Get("MailDetails_Button"), "\uE946", () => ShowDetailsAsync(m, MsgMore), auto: "MsgMenuDetails"));
        if (shown)
        {
            f.Items.Add(_viewMode == "text"
                ? Item(Loc.Get("MailView_Formatted"), "\uE8A5", ShowFormattedAsync, auto: "MsgMenuFormatted")
                : Item(Loc.Get("MailView_PlainText"), "\uE8E9", () => ShowPlainTextAsync(m), auto: "MsgMenuPlainText"));
            if (_viewMode == "translated") f.Items.Add(Item(Loc.Get("MailTranslate_ShowOriginal"), "\uE8C1", ShowFormattedAsync, auto: "MsgMenuOriginal"));
            else if (_aiConfigured == true) f.Items.Add(Item(Loc.Get("MailTranslate_Menu"), "\uE8C1", () => TranslateAsync(m), auto: "MsgMenuTranslate"));
            f.Items.Add(ZoomMenu());
        }
        f.Items.Add(new MenuFlyoutSeparator());
        f.Items.Add(Item(Loc.Get("MailMsg_Print"), "\uE749", () => { ConversationWindow.OpenMessage(_s, m, print: true); return Task.CompletedTask; }, auto: "MsgMenuPrintMessage"));
        f.Items.Add(Item(Loc.Get("MailMsg_PrintConversation"), "\uE749", () => OpenConversationWindowAsync(m.ThreadId, print: true), auto: "MsgMenuPrint"));
        f.Items.Add(Item(Loc.Get("MailMsg_OpenWindow"), "\uE8A7", () => { ConversationWindow.OpenMessage(_s, m, print: false); return Task.CompletedTask; }, auto: "MsgMenuOpenWindow"));
        f.Items.Add(Item(Loc.Get("MailMsg_SaveEmlMenu"), "\uE74E", () => SaveEmlAsync(m), auto: "MsgMenuSaveEml"));
        f.Items.Add(Item(Loc.Get("MailMsg_SavePdf"), "\uEA90", () => SavePdfAsync(m), auto: "MsgMenuSavePdf"));
        if (m.Attachments.Any(a => !a.Inline))
            f.Items.Add(Item(Loc.Get("MailRead_SaveZip"), "\uF012", () => SaveZipAsync(m), auto: "MsgMenuSaveZip"));
    }

    private async Task ShowDetailsAsync(Message m, FrameworkElement anchor)
    {
        if (_s.Api is not { } api) return;
        var host = new ContentControl { Content = new ProgressRing { IsActive = true, Width = 20, Height = 20, Margin = new Thickness(40, 12, 40, 12) }, IsTabStop = false };
        var flyout = new Flyout { Content = host };
        flyout.ShowAt(anchor);
        Log.Info("details: open");
        host.Content = await ReadingWidgets.DetailsAsync(api, m);
    }

    // ───────────────────────────────────────────── plain text, translation ──

    private void ShowViewBar(string text, string? back, bool busy)
    {
        if (_viewBar is null) return;
        _viewText!.Text = text;
        _viewRing!.IsActive = busy;
        _viewRing.Visibility = busy ? Visibility.Visible : Visibility.Collapsed;
        _viewBack!.Content = back;
        _viewBack.Visibility = back is null ? Visibility.Collapsed : Visibility.Visible;
        if (back is not null) AutomationProperties.SetName(_viewBack, back);
        _viewBar.Visibility = Visibility.Visible;
    }

    private async Task ShowPlainTextAsync(Message m)
    {
        if (_s.Api is not { } api) return;
        var run = ++_viewRun;
        _formattedBody ??= _renderedBody;
        MessageBody text;
        try
        {
            text = await api.GetMessageTextAsync(m.Id);
        }
        catch (PosternApiException e) when (e.Code == "not_found" || e.Status == System.Net.HttpStatusCode.NotFound || e.Status == System.Net.HttpStatusCode.BadRequest)
        {
            // An older Hub: the text part this window already has, if any.
            if (_formattedBody?.Text is not { Length: > 0 } t)
            {
                ShowNote(Loc.Get("MailView_PlainTextUnavailable"), error: true);
                return;
            }
            text = new MessageBody { MessageId = m.Id, Text = t, RemoteContent = "none" };
        }
        catch (PosternApiException e)
        {
            ShowNote(Loc.Format("MailView_PlainTextFailed", SettingsText.ErrorText(e)), error: true);
            return;
        }
        if (run != _viewRun || _shownMessage?.Id != m.Id) return;
        _viewMode = "text";
        Log.Info("reading pane: plain text");
        ShowViewBar(Loc.Get("MailView_PlainTextBar"), Loc.Get("MailView_Formatted"), busy: false);
        ImagesShown = false;
        await RenderAsync(text with { Html = null, RemoteContent = "none" }, keepView: true);
    }

    private async Task ShowFormattedAsync()
    {
        _viewRun++;
        _viewMode = null;
        if (_viewBar is not null) _viewBar.Visibility = Visibility.Collapsed;
        if (_formattedBody is { } b && _shownMessage is { } m)
        {
            _formattedBody = null;
            ImagesShown = b.RemoteContent == "blocked";
            if (ImagesShown) BuildImagesBar(m);
            await RenderAsync(b);
        }
    }

    private async Task TranslateAsync(Message m)
    {
        if (_s.Api is not { } api) return;
        var run = ++_viewRun;
        _formattedBody ??= _renderedBody;
        var target = Loc.Culture.TwoLetterISOLanguageName;
        ShowViewBar(Loc.Get("MailTranslate_Working"), null, busy: true);
        Log.Info("ai: translate to " + target);
        TranslateResult r;
        try
        {
            using var cts = new CancellationTokenSource(TimeSpan.FromMinutes(2));
            r = await api.TranslateAsync(m.Id, target, cts.Token);
        }
        catch (Exception e) when (e is PosternApiException or OperationCanceledException)
        {
            if (run != _viewRun) return;
            if (_viewBar is not null) _viewBar.Visibility = Visibility.Collapsed;
            ShowNote(Loc.Format("MailTranslate_Failed", e is PosternApiException pe ? pe.Message : Loc.Get("Api_NoAnswerInTime")), error: true);
            return;
        }
        if (run != _viewRun || _shownMessage?.Id != m.Id) return;
        _viewMode = "translated";
        var from = LanguageName(r.SourceLanguage);
        ShowViewBar(from is null ? Loc.Get("MailTranslate_DoneUnknown") : Loc.Format("MailTranslate_Done", from), Loc.Get("MailTranslate_ShowOriginal"), busy: false);
        ImagesShown = false;
        await RenderAsync(new MessageBody { MessageId = m.Id, Text = r.Text, RemoteContent = "none" }, keepView: true);
    }

    /// <summary>"Englisch" for "en" in the app's language; null when unknown.</summary>
    private static string? LanguageName(string? code)
    {
        if (string.IsNullOrWhiteSpace(code)) return null;
        try
        {
            var c = CultureInfo.GetCultureInfo(code);
            if (c.TwoLetterISOLanguageName == Loc.Culture.TwoLetterISOLanguageName && c.Name.Length > 2 && code.Length == 2) c = c.Parent;
            var key = "Lang_" + c.TwoLetterISOLanguageName;
            var own = Loc.Get(key);
            return own != key ? own : c.EnglishName;
        }
        catch (CultureNotFoundException)
        {
            return code;
        }
    }

    // ───────────────────────────────────────────── save, print, PDF ──

    private async Task SaveEmlAsync(Message m)
    {
        if (_s.Api is not { } api) return;
        try
        {
            var path = await Pickers.SaveAsync(_windowHandle(), ReadingWidgets.SafeName(m.Subject), Loc.Get("MailMsg_EmailFileType"), ".eml");
            if (path is null) return;
            await using (var fs = new FileStream(path, FileMode.Create, FileAccess.Write, FileShare.None))
                await api.DownloadAsync(PosternApiClient.RawPath(m.Id), fs);
            Log.Info("message: saved .eml");
            ShowNote(Loc.Format("MailRead_SavedFile", Path.GetFileName(path)));
        }
        catch (Exception e)
        {
            Log.Info("message: save .eml: " + e.Message);
            ShowNote(Loc.Format("MailMsg_SaveFailed", SettingsText.ErrorText(e)), error: true);
        }
    }

    /// <summary>
    /// "Save as PDF…": the message shown in the pane prints itself (with its header lines, which the
    /// screen doesn't show); another message opens in a window of its own and saves from there.
    /// </summary>
    private async Task SavePdfAsync(Message m)
    {
        string? path;
        try
        {
            path = await Pickers.SaveAsync(_windowHandle(), ReadingWidgets.SafeName(m.Subject), Loc.Get("Conversation_PdfType"), ".pdf");
        }
        catch (Exception e)
        {
            ShowNote(Loc.Get("Conversation_PdfFailed") + " " + SettingsText.ErrorText(e), error: true);
            return;
        }
        if (path is null) return;
        if (_shownMessage?.Id != m.Id || ShowsWholeConversation || !_bodyReady || Body.Visibility != Visibility.Visible)
        {
            ConversationWindow.OpenMessage(_s, m, print: false, pdfPath: path);
            return;
        }
        try
        {
            var settings = Body.CoreWebView2.Environment.CreatePrintSettings();
            settings.ShouldPrintBackgrounds = true;
            var ok = await Body.CoreWebView2.PrintToPdfAsync(path, settings);
            Log.Info("message: pdf " + ok);
            ShowNote(ok ? Loc.Format("Conversation_PdfSaved", Path.GetFileName(path)) : Loc.Get("Conversation_PdfFailed"), error: !ok);
        }
        catch (Exception e)
        {
            Log.Info("message: pdf: " + e.Message);
            ShowNote(Loc.Get("Conversation_PdfFailed") + " " + SettingsText.ErrorText(e), error: true);
        }
    }

    /// <summary>Every attachment of a message in one .zip (Hub zip route); an older Hub: into a folder instead.</summary>
    private async Task SaveZipAsync(Message m)
    {
        if (_s.Api is not { } api) return;
        string? path;
        try
        {
            path = await Pickers.SaveAsync(_windowHandle(), ReadingWidgets.SafeName(m.Subject, "attachments"), Loc.Get("MailRead_ZipType"), ".zip");
        }
        catch (Exception e)
        {
            ShowNote(Loc.Format("MailRead_SaveAllFailed", SettingsText.ErrorText(e)), error: true);
            return;
        }
        if (path is null) return;
        try
        {
            await using (var fs = new FileStream(path, FileMode.Create, FileAccess.Write, FileShare.None))
                await api.DownloadAsync(PosternApiClient.AttachmentsZipPath(m.Id), fs);
            Postern.Core.Desktop.MarkOfTheWeb.Apply(path);
            Log.Info("attachments: saved as zip");
            ShowNote(Loc.Format("MailRead_SavedFile", Path.GetFileName(path)));
        }
        catch (PosternApiException e) when (e.Status == System.Net.HttpStatusCode.NotFound && m.Attachments.Any(a => !a.Inline))
        {
            TryDelete(path);
            Log.Info("attachments: no zip route, saving into a folder");
            if (Path.GetDirectoryName(path) is { } dir) await SaveAllToAsync(m.Attachments.Where(a => !a.Inline).ToList(), dir);
        }
        catch (Exception e) when (e is PosternApiException or IOException or UnauthorizedAccessException)
        {
            TryDelete(path);
            Log.Info("attachments: zip: " + e.Message);
            ShowNote(Loc.Format("MailRead_SaveAllFailed", SettingsText.ErrorText(e)), error: true);
        }
    }

    private static void TryDelete(string path)
    {
        try
        {
            File.Delete(path);
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            // left behind
        }
    }

    /// <summary>An attached message (.eml, message/rfc822) opens as a message in its own window.</summary>
    private void OpenAttachedMessage(Attachment a) => ConversationWindow.OpenAttached(_s, a);

    // ───────────────────────────────────────────── drag out as .eml ──

    /// <summary>Drops into Explorer or another app as "{subject}.eml" (downloaded when dropped).</summary>
    private void AddEmlData(DataPackage data, IReadOnlyList<(string Id, string Subject)> messages)
    {
        if (_s.Api is not { } api || messages.Count == 0) return;
        data.Properties.Title = messages[0].Subject;
        data.SetDataProvider(StandardDataFormats.StorageItems, async request =>
        {
            var deferral = request.GetDeferral();
            try
            {
                var files = new List<IStorageItem>();
                foreach (var (id, subject) in messages) files.Add(await ReadingWidgets.EmlFileAsync(api, id, subject));
                request.SetData(files);
                Log.Info($"message: dragged out {files.Count} as .eml");
            }
            catch (Exception ex)
            {
                Log.Info("message: drag: " + ex.Message);
            }
            finally
            {
                deferral.Complete();
            }
        });
    }

    private void OnMessageDragStarting(object sender, DragItemsStartingEventArgs e)
    {
        var list = e.Items.OfType<MessageItem>().Select(i => (i.Message.Id, i.Message.Subject)).ToList();
        if (list.Count == 0 || _s.Api is null)
        {
            e.Cancel = true;
            return;
        }
        AddEmlData(e.Data, list);
        e.Data.RequestedOperation = DataPackageOperation.Copy;
    }

    /// <summary>Conversations dragged out of the list become the .eml of their newest message.</summary>
    private void AddThreadEmlData(DataPackage data, IReadOnlyList<ThreadItem> threads)
    {
        if (_s.Api is not { } api || threads.Count == 0) return;
        var detail = _detail;
        data.SetDataProvider(StandardDataFormats.StorageItems, async request =>
        {
            var deferral = request.GetDeferral();
            try
            {
                var files = new List<IStorageItem>();
                foreach (var t in threads)
                {
                    var d = detail?.Thread.Id == t.Id ? detail : await api.GetThreadAsync(t.Id);
                    if (d.Messages.LastOrDefault(x => !x.IsDraft) is { } newest) files.Add(await ReadingWidgets.EmlFileAsync(api, newest.Id, newest.Subject));
                }
                request.SetData(files);
                Log.Info($"conversation: dragged out {files.Count} as .eml");
            }
            catch (Exception ex)
            {
                Log.Info("conversation: drag: " + ex.Message);
            }
            finally
            {
                deferral.Complete();
            }
        });
    }
}
