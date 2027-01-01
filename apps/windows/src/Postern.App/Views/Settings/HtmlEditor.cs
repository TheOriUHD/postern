using System.Text.Json;
using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.Web.WebView2.Core;
using Postern.App.Services;
using Postern.Core.Localization;
using Postern.Core.Compose;

namespace Postern.App.Views.Settings;

/// <summary>
/// The rich text editor for signatures and templates (web: RichEditors.tsx, on the compose
/// editor): a format bar (bold, italic, underline, link, lists, clear formatting) over a
/// contenteditable page in WebView2. Takes no attachments: a picture file pasted or dropped is
/// refused with the web's sentence; a picture copied from a web page keeps its address.
///
/// With <c>pictures</c> (signatures): "Add picture…" and "Draw signature…" upload a picture to
/// the Hub (<see cref="SignaturePictureFiles"/>, <see cref="SignaturePadDialog"/>) and insert it as
/// its own paragraph; a picture file pasted or dropped is uploaded the same way. The pictures are
/// served only to their owner, so the page shows them from <see cref="PictureHost"/>, loaded here
/// through the API, and <see cref="GetHtmlAsync"/> gives them back as /api/v1/uploads/&lt;id&gt;.
/// Click a picture to select it; Delete, Backspace or "Remove picture" take it out.
///
/// With <c>paper</c> the page is white with dark text in every theme, as a recipient sees it (black
/// ink shows in dark mode); with <c>preview</c> it is a small read-only picture for a list.
/// </summary>
public sealed class HtmlEditor : UserControl
{
    private static string FilesRefused => Loc.Get("HtmlEditor_FilesRefused");
    public const string PictureHost = "https://signature.postern.invalid/img/";
    private static Task<CoreWebView2Environment>? _environment;
    private static readonly Dictionary<string, (byte[] Data, string Type)> PictureCache = [];

    private readonly WebView2 _web = new() { MinHeight = 160 };
    private readonly SettingsContext _ctx;
    private readonly string _placeholder;
    private readonly bool _pictures;
    private readonly bool _paper;
    private readonly bool _preview;
    private bool _drawFirst;
    private bool _insertFirst;
    private readonly List<Control> _pictureButtons = [];
    private readonly Button? _removePicture;
    private readonly ProgressRing _busy = new() { Width = 16, Height = 16, IsActive = false, Visibility = Visibility.Collapsed, VerticalAlignment = VerticalAlignment.Center, Margin = new Thickness(6, 0, 6, 0) };
    private string _html;
    private bool _ready;

    public HtmlEditor(SettingsContext ctx, string html, string placeholder, double height = 200, string? id = null, bool pictures = false,
        bool paper = false, bool preview = false)
    {
        _ctx = ctx;
        _pictures = pictures;
        _paper = paper || preview;
        _preview = preview;
        _html = pictures ? SignaturePictures.ToDisplay(html, PictureHost) : html;
        _placeholder = placeholder;
        _web.Height = height;
        if (preview)
        {
            _web.MinHeight = 0;
            // A picture of it: clicks go to the card around it.
            _web.IsHitTestVisible = false;
            _web.IsTabStop = false;
        }
        AutomationProperties.SetName(_web, placeholder);
        if (id is not null) AutomationProperties.SetAutomationId(_web, id);

        var bar = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 2 };
        void Cmd(string glyph, string label, string script, string auto) =>
            bar.Children.Add(SettingsUi.IconButton(glyph, label, () => Exec(script), auto));
        Cmd(Glyphs.Bold, Loc.Get("HtmlEditor_Bold"), "document.execCommand('bold')", "editor-bold");
        Cmd(Glyphs.Italic, Loc.Get("HtmlEditor_Italic"), "document.execCommand('italic')", "editor-italic");
        Cmd(Glyphs.Underline, Loc.Get("HtmlEditor_Underline"), "document.execCommand('underline')", "editor-underline");
        Cmd(Glyphs.List, Loc.Get("HtmlEditor_Bullets"), "document.execCommand('insertUnorderedList')", "editor-bullets");
        bar.Children.Add(SettingsUi.IconButton(Glyphs.Link, Loc.Get("HtmlEditor_Link"), async () => await AddLinkAsync(), "editor-link"));
        Cmd(Glyphs.Cancel, Loc.Get("HtmlEditor_ClearFormatting"), "document.execCommand('removeFormat');document.execCommand('unlink')", "editor-clear");
        if (pictures)
        {
            var sep = new Border { Width = 1, Margin = new Thickness(6, 6, 6, 6), Background = SettingsUi.Res("DividerStrokeColorDefaultBrush") };
            bar.Children.Add(sep);
            var add = SettingsUi.Button(Loc.Get("HtmlEditor_AddPicture"), () => _ = AddPictureAsync(), ButtonKind.Subtle, Glyphs.Picture, id is null ? null : id + "-add-picture");
            ToolTipService.SetToolTip(add, Loc.Get("HtmlEditor_AddPictureTip"));
            var draw = SettingsUi.Button(Loc.Get("HtmlEditor_DrawSignature"), () => _ = DrawAsync(), ButtonKind.Subtle, Glyphs.Signature, id is null ? null : id + "-draw");
            ToolTipService.SetToolTip(draw, Loc.Get("HtmlEditor_DrawSignatureTip"));
            _removePicture = SettingsUi.Button(Loc.Get("HtmlEditor_RemovePicture"), () => Exec("removePic()"), ButtonKind.Subtle, Glyphs.Delete, id is null ? null : id + "-remove-picture");
            _removePicture.Visibility = Visibility.Collapsed;
            ToolTipService.SetToolTip(_removePicture, Loc.Get("HtmlEditor_RemovePicture"));
            _pictureButtons.Add(add);
            _pictureButtons.Add(draw);
            bar.Children.Add(add);
            bar.Children.Add(draw);
            bar.Children.Add(_removePicture);
            bar.Children.Add(_busy);
        }

        var frame = new Border
        {
            BorderBrush = SettingsUi.Res("ControlStrokeColorDefaultBrush"),
            BorderThickness = new Thickness(1),
            CornerRadius = new CornerRadius(4),
            Child = _web,
        };
        Content = preview ? frame : SettingsUi.VStack(4, bar, frame);
        _bar = bar;
        SizeChanged += (_, _) => FitBar();
        Loaded += async (_, _) => await InitAsync();
        ActualThemeChanged += (_, _) =>
        {
            if (_ready && !_paper) Exec($"setDark({(ActualTheme == ElementTheme.Dark ? "true" : "false")})", notify: false);
        };
    }

    /// <summary>Raised when the text was changed by the person.</summary>
    public event Action? Changed;

    /// <summary>The editor's HTML ("" when empty).</summary>
    public async Task<string> GetHtmlAsync()
    {
        if (!_ready) return _html;
        var json = await _web.CoreWebView2.ExecuteScriptAsync("getHtml()");
        var html = JsonSerializer.Deserialize<string>(json) ?? "";
        if (_pictures) html = SignaturePictures.FromDisplay(html, PictureHost);
        return html is "<p></p>" or "<br>" or "<p><br></p>" ? "" : html;
    }

    /// <summary>Types text where the caret was (the template editor's "Insert placeholder").</summary>
    public void InsertText(string text) => Exec($"restoreSel();document.execCommand('insertText', false, {JsonSerializer.Serialize(text)})");

    public void SetHtml(string html)
    {
        _html = _pictures ? SignaturePictures.ToDisplay(html, PictureHost) : html;
        if (_ready) Exec($"setHtml({JsonSerializer.Serialize(_html)})", notify: false);
    }

    // ───────────────────────────── pictures ──

    private bool _uploading;
    private StackPanel? _bar;

    /// <summary>A tool bar too narrow for the words (a narrow window) keeps the icons; the words are their tooltips.</summary>
    private void FitBar()
    {
        if (_bar is null || ActualWidth <= 0) return;
        var labels = _bar.Children.OfType<Button>().Select(b => (b.Content as StackPanel)?.Children.OfType<TextBlock>().FirstOrDefault()).OfType<TextBlock>().ToList();
        foreach (var l in labels) l.Visibility = Visibility.Visible;
        _bar.Measure(new Windows.Foundation.Size(double.PositiveInfinity, double.PositiveInfinity));
        if (_bar.DesiredSize.Width <= ActualWidth) return;
        foreach (var l in labels) l.Visibility = Visibility.Collapsed;
    }

    private void SetUploading(bool on)
    {
        _uploading = on;
        _busy.IsActive = on;
        _busy.Visibility = on ? Visibility.Visible : Visibility.Collapsed;
        foreach (var b in _pictureButtons) b.IsEnabled = !on;
    }

    private async Task AddPictureAsync()
    {
        if (_uploading) return;
        var path = await SignaturePictureFiles.PickAsync(_ctx.Hwnd);
        if (path is null) return;
        await UploadAsync(() => SignaturePictureFiles.UploadFileAsync(_ctx.Api, path, SignaturePictureKind.Picture));
    }

    private async Task DrawAsync()
    {
        if (_uploading) return;
        var html = await SignaturePadDialog.ShowAsync(_ctx);
        if (html is not null) InsertPicture(html);
    }

    /// <summary>Opens "Draw signature" once the editor is there; the drawing goes above the text (the name stays below).</summary>
    public void DrawFirst()
    {
        _drawFirst = true;
        _insertFirst = true;
        if (_ready)
        {
            _drawFirst = false;
            _ = DrawAsync();
        }
    }

    private async Task UploadAsync(Func<Task<string>> upload)
    {
        SetUploading(true);
        try
        {
            InsertPicture(await upload());
        }
        catch (Exception e)
        {
            _ctx.Toast(Loc.Format("HtmlEditor_PictureNotAdded", SignaturePictureFiles.ErrorText(e)), error: true);
        }
        finally
        {
            SetUploading(false);
        }
    }

    /// <summary>Puts the picture paragraph in after the paragraph with the caret (at the end when there is none).</summary>
    private void InsertPicture(string html)
    {
        var fn = _insertFirst ? "insertFirst" : "insertPic";
        _insertFirst = false;
        Exec($"{fn}({JsonSerializer.Serialize(SignaturePictures.ToDisplay(html, PictureHost))})");
    }

    private async void OnPictureRequested(CoreWebView2 sender, CoreWebView2WebResourceRequestedEventArgs e)
    {
        var id = SignaturePictures.IdOfDisplay(e.Request.Uri, PictureHost);
        if (id is null) return;
        var deferral = e.GetDeferral();
        try
        {
            if (!PictureCache.TryGetValue(id, out var img))
            {
                using var ms = new MemoryStream();
                await _ctx.Api.DownloadAsync(SignaturePictures.UploadPath + id, ms);
                var data = ms.ToArray();
                img = (data, SignaturePictures.SniffContentType(data) ?? "image/png");
                // Signature pictures never change: keep them for the next editor.
                PictureCache[id] = img;
            }
            var stream = new Windows.Storage.Streams.InMemoryRandomAccessStream();
            await stream.WriteAsync(System.Runtime.InteropServices.WindowsRuntime.WindowsRuntimeBufferExtensions.AsBuffer(img.Data));
            stream.Seek(0);
            e.Response = sender.Environment.CreateWebResourceResponse(stream, 200, "OK", "Content-Type: " + img.Type);
        }
        catch (Exception ex)
        {
            Log.Info("settings editor: picture " + id + ": " + ex.Message);
            e.Response = sender.Environment.CreateWebResourceResponse(null, 404, "Not found", "");
        }
        finally
        {
            deferral.Complete();
        }
    }

    private void OnFile(string json)
    {
        if (_uploading) return;
        try
        {
            if (JsonNode.Parse(json) is not JsonObject o) return;
            var data = Convert.FromBase64String((string?)o["data"] ?? "");
            var name = (string?)o["name"] is { Length: > 0 } n ? n : "picture.png";
            _ = UploadAsync(() => SignaturePictureFiles.UploadBytesAsync(_ctx.Api, data, name, SignaturePictureKind.Picture));
        }
        catch (Exception e) when (e is JsonException or FormatException)
        {
            // not a file message
        }
    }

    private void Exec(string script, bool notify = true)
    {
        if (_ready) _ = _web.CoreWebView2.ExecuteScriptAsync(notify ? script + ";notify()" : script);
    }

    private async Task AddLinkAsync()
    {
        var box = new TextBox { PlaceholderText = "https://", Header = Loc.Get("HtmlEditor_WebAddress") };
        AutomationProperties.SetAutomationId(box, "editor-link-url");
        var d = SettingsUi.Dialog(Loc.Get("HtmlEditor_AddLinkTitle"), box, Loc.Get("HtmlEditor_AddLinkButton"), width: 380);
        if (await _ctx.ShowDialogAsync(d) != ContentDialogResult.Primary) return;
        var url = box.Text.Trim();
        if (url.Length == 0) return;
        if (!url.Contains("://", StringComparison.Ordinal) && !url.StartsWith("mailto:", StringComparison.OrdinalIgnoreCase)) url = "https://" + url;
        Exec($"restoreSel();document.execCommand('createLink', false, {JsonSerializer.Serialize(url)})");
    }

    private async Task InitAsync()
    {
        if (_ready || _web.CoreWebView2 is not null) return;
        try
        {
            _environment ??= CreateEnvironmentAsync();
            await _web.EnsureCoreWebView2Async(await _environment);
            var core = _web.CoreWebView2!;
            core.Settings.AreDevToolsEnabled = false;
            core.Settings.AreDefaultContextMenusEnabled = true;
            core.Settings.IsStatusBarEnabled = false;
            core.Settings.IsZoomControlEnabled = false;
            core.PermissionRequested += (_, e) => e.State = CoreWebView2PermissionState.Deny;
            // Links in the editor never navigate the editor away.
            core.NavigationStarting += (_, e) =>
            {
                if (!e.Uri.StartsWith("data:", StringComparison.Ordinal) && !e.Uri.StartsWith("about:", StringComparison.Ordinal)) e.Cancel = true;
            };
            core.NewWindowRequested += (_, e) => e.Handled = true;
            if (_pictures)
            {
                core.AddWebResourceRequestedFilter(PictureHost + "*", CoreWebView2WebResourceContext.Image);
                core.WebResourceRequested += OnPictureRequested;
            }
            core.WebMessageReceived += (_, e) =>
            {
                var msg = e.TryGetWebMessageAsString();
                if (msg == "changed") Changed?.Invoke();
                else if (msg == "files") _ctx.Toast(_pictures ? Loc.Get("HtmlEditor_OnlyPictures") : FilesRefused, error: _pictures);
                else if (msg == "tooLarge") _ctx.Toast(Loc.Get("SignaturePicture_FileTooLarge"), error: true);
                else if (msg == "ready") _ready = true;
                else if (msg == "picSel:1" || msg == "picSel:0") { if (_removePicture is not null) _removePicture.Visibility = msg == "picSel:1" ? Visibility.Visible : Visibility.Collapsed; FitBar(); }
                else if (msg.StartsWith("file:", StringComparison.Ordinal)) OnFile(msg[5..]);
            };
            var dark = !_paper && ActualTheme == ElementTheme.Dark;
            _web.DefaultBackgroundColor = dark ? Windows.UI.Color.FromArgb(255, 0x2b, 0x2b, 0x2b) : Microsoft.UI.Colors.White;
            var ready = new TaskCompletionSource();
            core.NavigationCompleted += (_, _) => ready.TrySetResult();
            core.NavigateToString(Page(_html, _placeholder, dark, _pictures, _preview));
            await ready.Task;
            _ready = true;
            if (_drawFirst)
            {
                _drawFirst = false;
                await DrawAsync();
            }
        }
        catch (Exception e)
        {
            Log.Info("settings editor: WebView2 failed: " + e.Message);
            Content = SettingsUi.Info(Loc.Get("HtmlEditor_CantStart"), Loc.Get("HtmlEditor_NeedsWebView"), InfoBarSeverity.Error);
        }
    }

    private static Task<CoreWebView2Environment> CreateEnvironmentAsync()
    {
        Directory.CreateDirectory(AppPaths.WebViewData);
        // Same options as the reading pane: one WebView2 environment per data folder and process.
        var options = new CoreWebView2EnvironmentOptions
        {
            AdditionalBrowserArguments = "--disable-background-networking --disable-sync --disable-features=msSmartScreenProtection",
        };
        return CoreWebView2Environment.CreateWithOptionsAsync(null, AppPaths.WebViewData, options).AsTask();
    }

    private static string Page(string html, string placeholder, bool dark, bool pictures, bool preview) => $$"""
        <!doctype html><html><head><meta charset="utf-8">
        <meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src https: http: data:; style-src 'unsafe-inline'; script-src 'unsafe-inline'">
        <style>
          html,body{margin:0;height:100%;font:14px/1.5 "Segoe UI Variable Text","Segoe UI",sans-serif}
          body{background:#fff;color:#1b1b1b}
          body.dark{background:#2b2b2b;color:#f3f3f3}
          #ed{min-height:100%;box-sizing:border-box;padding:10px 12px;outline:none}
          #ed:empty:before{content:attr(data-placeholder);color:#8a8a8a}
          a{color:#2f5fe8} body.dark a{color:#8fabff}
          img{max-width:100%;height:auto}
          img.pic-sel{outline:2px solid #2f5fe8;outline-offset:2px;border-radius:2px}
          p{margin:0 0 .4em}
          body.preview{overflow:hidden;font-size:11px}
          body.preview #ed{padding:6px 8px}
          body.preview img{max-height:40px;width:auto}
        </style></head>
        <body class="{{(dark ? "dark" : preview ? "preview" : "")}}"><div id="ed" contenteditable="{{(preview ? "false" : "true")}}" spellcheck="true" data-placeholder="{{System.Net.WebUtility.HtmlEncode(placeholder)}}"></div>
        <script>
          const ed = document.getElementById('ed');
          ed.innerHTML = {{JsonSerializer.Serialize(html)}};
          const pictures = {{(pictures ? "true" : "false")}};
          let sel = null, pic = null;
          function notify(){ window.chrome.webview.postMessage('changed'); }
          function getHtml(){ const c = ed.cloneNode(true); c.querySelectorAll('img.pic-sel').forEach(i => { i.classList.remove('pic-sel'); if (!i.getAttribute('class')) i.removeAttribute('class'); }); return c.innerHTML.trim(); }
          function setHtml(h){ selectPic(null); ed.innerHTML = h; }
          function selectPic(img){ if (pic === img) return; if (pic) pic.classList.remove('pic-sel'); pic = img; if (pic) pic.classList.add('pic-sel'); window.chrome.webview.postMessage(pic ? 'picSel:1' : 'picSel:0'); }
          function blockOf(n){ while (n && n.parentNode !== ed) n = n.parentNode; return n && n.parentNode === ed ? n : null; }
          function insertPic(h){ const t = document.createElement('template'); t.innerHTML = h; const frag = t.content;
            const last = frag.lastChild; let at = null; const s = getSelection();
            if (sel && ed.contains(sel.startContainer)) at = blockOf(sel.startContainer); else if (s.rangeCount && ed.contains(s.anchorNode)) at = blockOf(s.anchorNode);
            if (at && at.nodeType === 3) { const p = document.createElement('p'); at.parentNode.insertBefore(p, at); p.appendChild(at); at = p; }
            if (at) at.after(frag); else ed.appendChild(frag);
            if (last && !last.nextSibling) ed.appendChild(document.createElement('p'));
            if (last) { const r = document.createRange(); r.setStartAfter(last); r.collapse(true); s.removeAllRanges(); s.addRange(r); sel = r.cloneRange(); }
            ed.focus(); }
          function insertFirst(h){ ed.insertAdjacentHTML('afterbegin', h); }
          function removePic(){ if (!pic) return; const img = pic; selectPic(null); const p = img.parentNode; img.remove(); if (p && p !== ed && p.nodeName === 'P' && !p.textContent.trim() && !p.querySelector('img')) p.remove(); }
          function setDark(d){ document.body.classList.toggle('dark', d); }
          function restoreSel(){ ed.focus(); if (sel) { const s = getSelection(); s.removeAllRanges(); s.addRange(sel); } }
          document.addEventListener('selectionchange', () => { const s = getSelection(); if (s.rangeCount && ed.contains(s.anchorNode)) sel = s.getRangeAt(0).cloneRange(); });
          ed.addEventListener('input', notify);
          function refuse(e, data){ if (!data || !data.files || !data.files.length || Array.from(data.types).includes('text/html')) return;
            e.preventDefault();
            const f = data.files[0];
            if (!pictures || !f.type.startsWith('image/')) { window.chrome.webview.postMessage('files'); return; }
            if (f.size > 20 * 1024 * 1024) { window.chrome.webview.postMessage('tooLarge'); return; }
            const rd = new FileReader();
            rd.onload = () => { const u = String(rd.result); window.chrome.webview.postMessage('file:' + JSON.stringify({ name: f.name || 'picture.png', data: u.slice(u.indexOf(',') + 1) })); };
            rd.readAsDataURL(f); }
          ed.addEventListener('click', e => { selectPic(pictures && e.target.nodeName === 'IMG' && ed.contains(e.target) ? e.target : null); });
          ed.addEventListener('keydown', e => { if (pic && (e.key === 'Delete' || e.key === 'Backspace')) { e.preventDefault(); removePic(); notify(); } else if (pic && !['Shift','Control','Alt','Meta'].includes(e.key)) selectPic(null); });
          ed.addEventListener('input', () => { if (pic && !ed.contains(pic)) selectPic(null); });
          ed.addEventListener('paste', e => refuse(e, e.clipboardData));
          document.addEventListener('drop', e => refuse(e, e.dataTransfer));
          document.addEventListener('dragover', e => { if (e.dataTransfer && Array.from(e.dataTransfer.types).includes('Files')) e.preventDefault(); });
          document.addEventListener('click', e => { if (e.target.closest('a')) e.preventDefault(); });
        </script></body></html>
        """;
}
