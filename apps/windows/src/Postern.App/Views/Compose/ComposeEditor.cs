using System.Text.Json;
using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.Web.WebView2.Core;
using Postern.App.Services;
using Postern.Core.Compose;
using Postern.Core.Localization;

namespace Postern.App.Views.Compose;

/// <summary>A file the person pasted or dropped into the text: a picture to show inline, or an attachment.</summary>
internal sealed record EditorFile(string Name, string ContentType, byte[] Data, bool Inline);

/// <summary>Which formats the caret is in, for the format bar's pressed states.</summary>
internal sealed record FormatState(bool Bold, bool Italic, bool Underline, bool Strike, bool Bullets, bool Numbers, bool Quote, bool Link);

/// <summary>
/// The message text of the compose window.
///
/// DECISION: a locked-down WebView2 with a contenteditable page, not RichEditBox. RichEditBox
/// reads and writes RTF only; mail, the Hub and the web composer all work in HTML, and the draft
/// HTML written here has to be the same HTML the web composer writes (draftHtml.ts: text, then
/// the signature block, then the quoted original), or drafts edited on two devices drift apart.
/// Converting RTF to HTML and back on every save would lose lists, quotes, links and inline
/// pictures. The page is as closed as the settings editor (HtmlEditor): one document of our own
/// from NavigateToString, a CSP that allows only our inline script, no navigation away, no new
/// windows, no dev tools, no browser shortcuts, every permission denied. Pasted HTML is cleaned by
/// <see cref="PasteSanitizer"/> before it is inserted.
///
/// The signature and the quoted original are not part of the editable text: they are shown under
/// it (signature with "edit"/"leave off", quote collapsed behind "Show quoted text") and joined
/// back on save with <see cref="DraftHtml.Join"/>, exactly like the web.
///
/// Inline pictures are shown from https://compose.postern.invalid/img/&lt;upload id&gt;, served by
/// this control from memory or from the engine (GET /uploads/{id}); on save those addresses become
/// cid: references (<see cref="DraftHtml.MapImageSources"/>). Signature pictures are shown from
/// the same address and go back to /api/v1/uploads/&lt;id&gt; (<see cref="SignaturePictures"/>).
/// </summary>
internal sealed class ComposeEditor : Grid
{
    public const string ImageHost = "https://compose.postern.invalid/img/";
    /// <summary>Largest file the Hub (or engine) takes (HubInfo.maxUploadBytes); set before <see cref="InitAsync"/>.</summary>
    public long MaxFileBytes { get; set; } = 25L * 1024 * 1024;

    private readonly WebView2 _web = new();
    private readonly Func<string, Task<(byte[] Data, string Type)?>> _loadImage;
    private readonly Dictionary<string, (byte[] Data, string Type)> _images = [];
    private readonly TaskCompletionSource _ready = new();
    private string _initialHtml = DraftHtml.EmptyBody;
    private bool _dark;
    private bool _sendOnEnter;

    /// <param name="loadImage">Fetches an uploaded picture by upload id (for drafts opened again).</param>
    public ComposeEditor(Func<string, Task<(byte[] Data, string Type)?>> loadImage)
    {
        _loadImage = loadImage;
        AutomationProperties.SetAutomationId(_web, "ComposeBody");
        AutomationProperties.SetName(_web, Loc.Get("Compose_EditorName"));
        // Solid, matching the card (SolidBackgroundFillColorQuarternary): a transparent WebView2
        // showed the window's Mica instead of the card.
        _web.DefaultBackgroundColor = Surface(false);
        Children.Add(_web);
    }

    public event Action? Changed;
    /// <summary>send, escape, attach, link, save, close, sigEdit, sigRemove, quoteToggle, quoteEdit, quoteRemove, picture.</summary>
    public event Action<string>? Command;
    public event Action<EditorFile>? FileAdded;
    public event Action<string>? FileTooLarge;
    /// <summary>An embedded picture from pasted HTML, already shown in the text at its temporary id: upload it, then <see cref="ReplaceImage"/>.</summary>
    public event Action<PastedPicture>? PictureToUpload;
    public event Action<FormatState>? StateChanged;
    /// <summary>";shortcut" + Tab/Enter put a template in (its id): the window applies the template's subject.</summary>
    public event Action<string>? TemplateApplied;

    public bool IsReady => _ready.Task.IsCompleted && _web.CoreWebView2 is not null;

    public Task WhenReady => _ready.Task;

    /// <summary>Remembers a picture that was just uploaded, so the page can show it at once.</summary>
    public void AddImage(string uploadId, byte[] data, string type) => _images[uploadId] = (data, type);

    public async Task InitAsync(string html, bool dark, bool sendOnEnter)
    {
        _initialHtml = html;
        _dark = dark;
        _web.DefaultBackgroundColor = Surface(dark);
        _sendOnEnter = sendOnEnter;
        try
        {
            var env = await WebViewEnv.GetAsync();
            await _web.EnsureCoreWebView2Async(env);
            var core = _web.CoreWebView2!;
            var st = core.Settings;
            st.AreDevToolsEnabled = false;
            st.AreDefaultContextMenusEnabled = true;
            st.AreBrowserAcceleratorKeysEnabled = false;
            st.IsStatusBarEnabled = false;
            st.IsZoomControlEnabled = false;
            st.IsGeneralAutofillEnabled = false;
            st.IsPasswordAutosaveEnabled = false;
            st.AreHostObjectsAllowed = false;
            st.IsSwipeNavigationEnabled = false;
            core.PermissionRequested += (_, e) => e.State = CoreWebView2PermissionState.Deny;
            core.NavigationStarting += (_, e) =>
            {
                // Our own document only; links in the text never navigate the editor away.
                if (!e.Uri.StartsWith("data:", StringComparison.Ordinal) && !e.Uri.StartsWith("about:", StringComparison.Ordinal)) e.Cancel = true;
            };
            core.NewWindowRequested += (_, e) => e.Handled = true;
            core.DownloadStarting += (_, e) => e.Cancel = true;
            core.ContextMenuRequested += (_, e) =>
            {
                // Spelling suggestions, cut/copy/paste; nothing that opens pages or tools.
                var drop = new HashSet<string> { "inspectElement", "saveImageAs", "openLinkInNewWindow", "saveLinkAs", "print", "createQrCode", "share", "webCapture", "readAloud", "translate", "back", "forward", "reload", "saveAs", "openImageInNewWindow", "searchWebFor", "visualSearch" };
                for (var i = e.MenuItems.Count - 1; i >= 0; i--)
                    if (drop.Contains(e.MenuItems[i].Name)) e.MenuItems.RemoveAt(i);
            };
            core.AddWebResourceRequestedFilter(ImageHost + "*", CoreWebView2WebResourceContext.Image);
            core.WebResourceRequested += OnResourceRequested;
            core.WebMessageReceived += OnMessage;
            var loaded = new TaskCompletionSource();
            core.NavigationCompleted += (_, _) => loaded.TrySetResult();
            core.NavigateToString(Page(_initialHtml, _dark, _sendOnEnter, _templatesJson, MaxFileBytes));
            await loaded.Task;
            _ready.TrySetResult();
            // Templates that arrived while the page was loading.
            Run($"setTemplates({_templatesJson})");
        }
        catch (Exception e)
        {
            Log.Info("compose editor: WebView2 failed: " + e.Message);
            Children.Clear();
            Children.Add(new InfoBar
            {
                IsOpen = true,
                IsClosable = false,
                Severity = InfoBarSeverity.Error,
                Title = Loc.Get("Compose_EditorFailedTitle"),
                Message = Loc.Get("Compose_EditorFailedText"),
            });
            _ready.TrySetException(e);
        }
    }

    private async void OnResourceRequested(CoreWebView2 sender, CoreWebView2WebResourceRequestedEventArgs e)
    {
        var uri = e.Request.Uri;
        if (!uri.StartsWith(ImageHost, StringComparison.Ordinal)) return;
        var id = uri[ImageHost.Length..];
        var deferral = e.GetDeferral();
        try
        {
            if (!_images.TryGetValue(id, out var img))
            {
                var loaded = await _loadImage(id);
                if (loaded is { } l) _images[id] = img = l;
            }
            if (img.Data is { Length: > 0 })
            {
                var stream = new Windows.Storage.Streams.InMemoryRandomAccessStream();
                await stream.WriteAsync(System.Runtime.InteropServices.WindowsRuntime.WindowsRuntimeBufferExtensions.AsBuffer(img.Data));
                stream.Seek(0);
                e.Response = sender.Environment.CreateWebResourceResponse(stream, 200, "OK", "Content-Type: " + img.Type);
            }
            else e.Response = sender.Environment.CreateWebResourceResponse(null, 404, "Not found", "");
        }
        catch (Exception ex)
        {
            Log.Info("compose editor: picture " + id + ": " + ex.Message);
            e.Response = sender.Environment.CreateWebResourceResponse(null, 404, "Not found", "");
        }
        finally
        {
            deferral.Complete();
        }
    }

    private void OnMessage(CoreWebView2 sender, CoreWebView2WebMessageReceivedEventArgs e)
    {
        JsonObject? m;
        try
        {
            m = JsonNode.Parse(e.TryGetWebMessageAsString()) as JsonObject;
        }
        catch (JsonException)
        {
            return;
        }
        switch ((string?)m?["t"])
        {
            case "changed":
                Changed?.Invoke();
                break;
            case "cmd":
                if ((string?)m!["c"] is { } c) Command?.Invoke(c);
                break;
            case "state":
                StateChanged?.Invoke(new FormatState(B("b"), B("i"), B("u"), B("s"), B("ul"), B("ol"), B("bq"), B("a")));
                break;
            case "paste":
                var clean = PasteSanitizer.Sanitize((string?)m!["html"]);
                if (clean.Length == 0 && (string?)m["text"] is { Length: > 0 } text) clean = DraftHtml.FromText(text);
                // Embedded pictures are shown from memory and uploaded, never kept as data: in the draft.
                var pictures = new List<PastedPicture>();
                clean = PasteSanitizer.TakeDataImages(clean, ImageHost, pictures, MaxFileBytes);
                foreach (var pic in pictures) _images[pic.Id] = (pic.Data, pic.ContentType);
                if (clean.Length > 0) Run($"insertHtml({J(Display(clean))})");
                foreach (var pic in pictures) PictureToUpload?.Invoke(pic);
                break;
            case "file":
                try
                {
                    var data = Convert.FromBase64String((string?)m!["data"] ?? "");
                    FileAdded?.Invoke(new EditorFile((string?)m["name"] is { Length: > 0 } n ? n : "picture.png", (string?)m["mime"] is { Length: > 0 } t ? t : "application/octet-stream", data, B("inline")));
                }
                catch (FormatException)
                {
                    // not base64: ignore
                }
                break;
            case "template":
                if ((string?)m!["id"] is { } tid) TemplateApplied?.Invoke(tid);
                break;
            case "tooLarge":
                FileTooLarge?.Invoke((string?)m!["name"] ?? "");
                break;
        }
        bool B(string k) => m?[k] is JsonValue v && v.TryGetValue<bool>(out var b) && b;
    }

    private static string J(string? s) => JsonSerializer.Serialize(s);

    private void Run(string script)
    {
        if (IsReady) _ = _web.CoreWebView2.ExecuteScriptAsync(script);
    }

    /// <summary>The editable text's HTML (pictures still at their compose.postern.invalid addresses).</summary>
    public async Task<string> GetBodyAsync()
    {
        if (!IsReady) return _initialHtml;
        var json = await _web.CoreWebView2.ExecuteScriptAsync("getHtml()");
        var html = JsonSerializer.Deserialize<string>(json) ?? "";
        return html.Length == 0 || html is "<p></p>" or "<p><br></p>" or "<br>" ? DraftHtml.EmptyBody : html;
    }

    public void SetBody(string html)
    {
        _initialHtml = Display(html);
        Run($"setHtml({J(_initialHtml)})");
    }

    /// <summary>
    /// Signature pictures (/api/v1/uploads/upl_…, only served to their owner) are shown from
    /// <see cref="ImageHost"/> like inline pictures, loaded through the API by the resource handler;
    /// the window maps them back with <see cref="SignaturePictures.FromDisplay"/> when it saves.
    /// </summary>
    private static string Display(string html) => SignaturePictures.ToDisplay(html, ImageHost);

    private static Windows.UI.Color Surface(bool dark) =>
        dark ? Windows.UI.Color.FromArgb(255, 0x2C, 0x2C, 0x2C) : Windows.UI.Color.FromArgb(255, 0xFF, 0xFF, 0xFF);

    public void SetDark(bool dark)
    {
        _dark = dark;
        _web.DefaultBackgroundColor = Surface(dark);
        Run($"setDark({(dark ? "true" : "false")})");
    }

    public void SetSendOnEnter(bool on)
    {
        _sendOnEnter = on;
        Run($"sendOnEnter={(on ? "true" : "false")}");
    }

    /// <summary>Signature shown under the text (already sanitised HTML), or none.</summary>
    public void SetSignature(string? html) => Run($"setSig({J(html is null ? null : Display(html))})");

    /// <summary>Shows the signature under the quoted text (bottom-posting) or above it.</summary>
    public void SetSignatureBelow(bool below) => Run($"setSigBelow({(below ? "true" : "false")})");

    /// <summary>The quoted original as text: collapsed or open; Remove offered for replies only.</summary>
    public void SetQuote(string? text, bool shown, bool canRemove, string? status = null) =>
        Run($"setQuote({J(text)},{(shown ? "true" : "false")},{(canRemove ? "true" : "false")},{J(status)})");

    public void Exec(string command, string? value = null) => Run($"exec({J(command)},{J(value)})");

    public void ToggleQuoteBlock() => Run("toggleQuote()");

    public void ClearFormatting() => Run("clearFormat()");

    public void InsertHtml(string html) => Run($"insertHtml({J(Display(html))})");

    /// <summary>A filled-in template where the caret is; the caret goes to <paramref name="marker"/> (its {cursor}) or after the text.</summary>
    public void InsertTemplate(string html, string marker) => Run($"insertTemplate({J(html)},{J(marker)})");

    private string _templatesJson = "[]";

    /// <summary>The templates ";shortcut" can insert (their HTML cleaned like a paste).</summary>
    public void SetTemplates(IReadOnlyList<ComposeTemplate> templates)
    {
        var list = new JsonArray(templates.Select(t => (JsonNode)new JsonObject
        {
            ["id"] = t.Id,
            ["name"] = t.Name,
            ["shortcut"] = t.Shortcut,
            ["html"] = Display(PasteSanitizer.Sanitize(t.Html)),
        }).ToArray());
        _templatesJson = list.ToJsonString();
        Run($"setTemplates({_templatesJson})");
    }

    /// <summary>linkifyjs, the link finder TipTap's autolink uses in the web composer (Assets/Editor, MIT).</summary>
    private static readonly Lazy<string> Linkify = new(() =>
    {
        try
        {
            return File.ReadAllText(Path.Combine(AppContext.BaseDirectory, "Assets", "Editor", "linkify.min.js"));
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            Log.Info("compose editor: no linkify, links are not made while typing: " + e.Message);
            return "";
        }
    });

    public void AppendHtml(string html) => Run($"appendHtml({J(Display(html))})");

    public void InsertImage(string uploadId, string alt) => Run($"insertImage({J(ImageHost + uploadId)},{J(alt)})");

    /// <summary>Points a picture shown at a temporary id at its upload; with no upload id the picture is taken out.</summary>
    public void ReplaceImage(string tempId, string? uploadId)
    {
        _images.Remove(tempId);
        Run($"(()=>{{const f={J(ImageHost + tempId)},t={J(uploadId is null ? null : ImageHost + uploadId)};for(const i of document.querySelectorAll('#ed img'))if(i.getAttribute('src')===f){{if(t)i.setAttribute('src',t);else i.remove();}}}})()");
    }

    /// <summary>The composer is gone (an inline one leaves the reading pane): its browser is released now, not when the window closes.</summary>
    public void Close()
    {
        try
        {
            _web.Close();
        }
        catch (Exception e)
        {
            Log.Info("compose editor: close: " + e.Message);
        }
    }

    public void FocusText(bool end = false)
    {
        _web.Focus(FocusState.Programmatic);
        Run(end ? "focusEnd()" : "focusStart()");
    }

    public async Task<(string Text, string Href)> LinkInfoAsync()
    {
        if (!IsReady) return ("", "");
        var json = await _web.CoreWebView2.ExecuteScriptAsync("linkInfo()");
        var o = JsonNode.Parse(JsonSerializer.Deserialize<string>(json) ?? "{}");
        return ((string?)o?["text"] ?? "", (string?)o?["href"] ?? "");
    }

    /// <summary>Makes the selection a link, or inserts <paramref name="text"/> as one at the caret.</summary>
    public void SetLink(string href, string? text) => Run($"setLink({J(href)},{J(text)})");

    public void RemoveLink() => Run("removeLink()");

    // The page. Keep it in step with the web composer (apps/web/src/features/compose/Editor.tsx,
    // TipTap StarterKit with headings 2 and 3, autolink with defaultProtocol https, the image node,
    // the placeholder): the same input rules while typing, the same ;shortcut templates, and on
    // save the same HTML TipTap writes (getHtml normalises Chromium's editing markup: <b> → <strong>,
    // <i> → <em>, <strike> → <s>, text of list items and quotes in <p>, links with TipTap's
    // target/rel, an empty paragraph as <p></p>, a paragraph after a last block, TipTap's TrailingNode).
    // NOTE: no "{{" or "}}" inside the script: this is an interpolated raw string.
    /// <summary>Text for the page's HTML: translated, escaped for markup and attributes.</summary>
    private static string H(string key) => System.Net.WebUtility.HtmlEncode(Loc.Get(key));

    /// <summary>Text for the page's script: translated, as a quoted script string.</summary>
    private static string Js(string key) => JsonSerializer.Serialize(Loc.Get(key)).Replace("<", "\\u003C", StringComparison.Ordinal);

    private static string Page(string html, bool dark, bool sendOnEnter, string templatesJson, long maxFileBytes) => $$"""
        <!doctype html><html><head><meta charset="utf-8">
        <meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src https: http: data:; style-src 'unsafe-inline'; script-src 'unsafe-inline'">
        <style>
          html,body{margin:0;min-height:100%;background:transparent;font:14px/1.55 "Segoe UI Variable Text","Segoe UI",sans-serif;color:#1b1b1b;color-scheme:light}
          body.dark{color:#f0f0f0;color-scheme:dark}
          #wrap{padding:14px 18px 28px;box-sizing:border-box;min-height:100vh}
          #ed{outline:none;min-height:96px;word-wrap:break-word;overflow-wrap:anywhere;caret-color:#2f5fe8}
          body.dark #ed{caret-color:#8fabff}
          #ed.empty:before{content:attr(data-placeholder);color:#8a8a8a;position:absolute;pointer-events:none}
          body.dark #ed.empty:before{color:#9a9a9a}
          p{margin:0} ul,ol{margin:.3em 0;padding-left:1.6em}
          h2{font-size:1.3em;line-height:1.3;font-weight:600;margin:.7em 0 .3em}
          h3{font-size:1.12em;line-height:1.35;font-weight:600;margin:.6em 0 .25em}
          #ed>h2:first-child,#ed>h3:first-child{margin-top:0}
          hr{border:0;border-top:1px solid #d0d0d0;margin:.9em 0} body.dark hr{border-top-color:#555}
          a{color:#2f5fe8} body.dark a{color:#8fabff}
          img{max-width:100%;height:auto}
          blockquote{margin:.3em 0 .3em .2em;padding-left:.9em;border-left:3px solid #c9c9c9}
          body.dark blockquote{border-left-color:#5a5a5a}
          pre,code{font-family:"Cascadia Mono",Consolas,monospace;font-size:13px}
          code{background:rgba(127,127,127,.14);border-radius:4px;padding:0 3px}
          pre{background:rgba(127,127,127,.12);border-radius:6px;padding:8px 10px;margin:.4em 0;white-space:pre-wrap}
          pre code{background:transparent;padding:0}
          .icon{font-family:"Segoe Fluent Icons","Segoe MDL2 Assets";font-size:12px}
          button{font:inherit;color:inherit;background:transparent;border:0;cursor:pointer}
          #sig{display:none;margin-top:18px;gap:10px;align-items:flex-start;color:#5f5f5f}
          body.dark #sig{color:#c2c2c2}
          #sig.on{display:flex}
          #sig .dash{opacity:.6;line-height:1.55}
          #sig .html{flex:1;min-width:0}
          #sig .html p{margin:0}
          .acts{display:flex;gap:2px;opacity:.55;transition:opacity .12s}
          #sig:hover .acts,.acts:focus-within{opacity:1}
          .acts button{width:28px;height:28px;border-radius:4px}
          .acts button:hover,.pill:hover{background:rgba(127,127,127,.16)}
          #quote{display:none;margin-top:18px}
          #quote.on{display:block}
          .pill{border:1px solid rgba(127,127,127,.42);border-radius:12px;padding:1px 12px 2px;font-size:12px;line-height:20px}
          .link{color:#2f5fe8;font-size:12px;padding:2px 6px;border-radius:4px} body.dark .link{color:#8fabff}
          .link:hover{text-decoration:underline}
          #qacts{display:none;margin-left:6px} #quote.open #qacts{display:inline}
          #qtext{display:none;white-space:pre-wrap;margin-top:10px;padding-left:12px;border-left:3px solid #d0d0d0;color:#5f5f5f;font-size:13px}
          body.dark #qtext{border-left-color:#555;color:#bdbdbd}
          #quote.open #qtext{display:block}
          #qstatus{font-size:12px;color:#8a8a8a;margin-top:18px;display:none} #qstatus.on{display:block}
          body.drop #wrap{outline:2px dashed #2f5fe8;outline-offset:-8px;border-radius:8px}
          button:focus-visible{outline:2px solid #2f5fe8;outline-offset:1px}
          #tplhint{display:none;position:fixed;right:12px;bottom:10px;align-items:center;gap:8px;padding:5px 6px 5px 10px;border-radius:6px;
            background:#1b1b1b;color:#fff;font-size:12.5px;box-shadow:0 4px 14px rgba(0,0,0,.22)}
          body.dark #tplhint{background:#f0f0f0;color:#1b1b1b}
          #tplhint.on{display:inline-flex}
          #tplhint kbd{font:11px/1 "Segoe UI",sans-serif;padding:3px 6px;border-radius:4px;background:rgba(255,255,255,.18)}
          body.dark #tplhint kbd{background:rgba(0,0,0,.12)}
        </style></head>
        <body class="{{(dark ? "dark" : "")}}"><div id="wrap">
          <div id="ed" contenteditable="true" spellcheck="true" role="textbox" aria-multiline="true" aria-label="{{H("Compose_EditorName")}}" data-placeholder="{{H("Compose_EditorPlaceholder")}}"></div>
          <div id="sig" role="group" aria-label="{{H("Compose_SignatureGroup")}}"><span class="dash">—</span><div class="html"></div>
            <span class="acts"><button id="sigEdit" class="icon" title="{{H("Compose_SigEdit")}}" aria-label="{{H("Compose_SigEdit")}}">&#xE70F;</button><button id="sigRemove" class="icon" title="{{H("Compose_SigRemove")}}" aria-label="{{H("Compose_SigRemove")}}">&#xE711;</button></span></div>
          <div id="qstatus" role="status"></div>
          <div id="quote"><button id="qtoggle" class="pill" aria-expanded="false">··· {{H("Compose_QuoteShow")}}</button><span id="qacts"><button id="qedit" class="link">{{H("Compose_QuoteEdit")}}</button><button id="qremove" class="link">{{H("Compose_QuoteRemoveLink")}}</button></span>
            <div id="qtext" tabindex="0" role="group" aria-label="{{H("Compose_QuoteGroup")}}"></div></div>
        </div>
        <div id="tplhint" role="status"><span>{{H("Compose_InsertTemplatePrefix")}} <strong id="tplname"></strong></span><kbd>Tab</kbd></div>
        <script>{{Linkify.Value}}</script>
        <script>
          const ed = document.getElementById('ed');
          const post = o => window.chrome.webview.postMessage(JSON.stringify(o));
          const ZW = '\u200B';
          let sel = null, sendOnEnter = {{(sendOnEnter ? "true" : "false")}}, stateQueued = false, internalDrag = false;
          let templates = {{templatesJson}}, hit = null, hitAt = null, ruling = false;
          document.execCommand('defaultParagraphSeparator', false, 'p');
          function isEmpty(){ return ed.textContent.replace(/\u200B/g, '').trim() === '' && !ed.querySelector('img,li,blockquote,hr,h2,h3,pre'); }
          function mark(){ ed.classList.toggle('empty', isEmpty()); }
          function notify(){ mark(); post({t:'changed'}); }
          function getHtml(){ return isEmpty() ? '' : normalize(ed).trim(); }
          function setHtml(h){ ed.innerHTML = (h && h.trim() && h.trim() !== '<p></p>') ? h : '<p><br></p>'; ed.querySelectorAll('p:empty').forEach(p => p.appendChild(document.createElement('br'))); mark(); }
          function setDark(d){ document.body.classList.toggle('dark', d); }
          function setTemplates(list){ templates = list || []; clearHit(); }
          function saveSel(){ const s = getSelection(); if (s.rangeCount && ed.contains(s.anchorNode)) sel = s.getRangeAt(0).cloneRange(); }
          function restoreSel(){ ed.focus(); if (sel) { const s = getSelection(); s.removeAllRanges(); s.addRange(sel); } }
          function focusStart(){ ed.focus(); const r = document.createRange(); r.setStart(ed, 0); r.collapse(true); const s = getSelection(); s.removeAllRanges(); s.addRange(r); saveSel(); }
          function focusEnd(){ ed.focus(); const r = document.createRange(); r.selectNodeContents(ed); r.collapse(false); const s = getSelection(); s.removeAllRanges(); s.addRange(r); saveSel(); }
          function closest(tag){ const s = getSelection(); if (!s.rangeCount) return null; let n = s.anchorNode; if (n && n.nodeType === 3) n = n.parentNode; const el = n && n.closest ? n.closest(tag) : null; return el && ed.contains(el) ? el : null; }
          function exec(cmd, val){ restoreSel(); document.execCommand(cmd, false, val ?? null); saveSel(); notify(); queueState(); }
          function unwrap(el){ const p = el.parentNode; while (el.firstChild) p.insertBefore(el.firstChild, el); p.removeChild(el); }
          function toggleQuote(){ restoreSel(); const q = closest('blockquote'); if (q) unwrap(q); else document.execCommand('formatBlock', false, 'blockquote'); saveSel(); notify(); queueState(); }
          function toggleHeading(level){ restoreSel(); const h = closest('h' + level); document.execCommand('formatBlock', false, h ? 'p' : 'h' + level); saveSel(); notify(); queueState(); }
          function clearFormat(){ restoreSel(); document.execCommand('removeFormat'); document.execCommand('unlink'); const h = closest('h1,h2,h3,h4,h5,h6,pre'); if (h) document.execCommand('formatBlock', false, 'p'); saveSel(); notify(); queueState(); }
          function insertHtml(h){ restoreSel(); document.execCommand('insertHTML', false, h); saveSel(); notify(); }
          function insertTemplate(h, marker){
            restoreSel(); document.execCommand('insertHTML', false, h);
            const w = document.createTreeWalker(ed, NodeFilter.SHOW_TEXT); let n, at = null;
            while ((n = w.nextNode())) { const i = n.data.indexOf(marker); if (i < 0) continue;
              n.data = n.data.slice(0, i) + n.data.slice(i + marker.length); if (!at) at = [n, i]; w.currentNode = n; }
            if (at) { const r = document.createRange(); r.setStart(at[0], at[1]); r.collapse(true); const s = getSelection(); s.removeAllRanges(); s.addRange(r); }
            saveSel(); notify(); }
          function appendHtml(h){ ed.insertAdjacentHTML('beforeend', h); focusEnd(); notify(); }
          function esc(s){ return String(s).replace(/&/g,'&amp;').replace(/"/g,'&quot;').replace(/</g,'&lt;').replace(/>/g,'&gt;'); }
          function insertImage(src, alt){ insertHtml('<img src="' + esc(src) + '" alt="' + esc(alt) + '">'); }
          function linkInfo(){ const a = closest('a'); const s = getSelection(); return JSON.stringify({ text: s.rangeCount ? s.toString() : '', href: a ? a.getAttribute('href') || '' : '' }); }
          function setLink(href, text){ restoreSel(); const a = closest('a'); const s = getSelection();
            if (a) { a.setAttribute('href', href); }
            else if (!s.rangeCount || s.isCollapsed) { document.execCommand('insertHTML', false, '<a href="' + esc(href) + '">' + esc(text || href) + '</a>'); }
            else document.execCommand('createLink', false, href);
            saveSel(); notify(); queueState(); }
          function removeLink(){ restoreSel(); const a = closest('a'); if (a) unwrap(a); else document.execCommand('unlink'); saveSel(); notify(); queueState(); }
          function setSigBelow(b){ const s = document.getElementById('sig'); if (b) document.getElementById('quote').after(s); else document.getElementById('qstatus').before(s); }
          function setSig(h){ const s = document.getElementById('sig'); s.querySelector('.html').innerHTML = h || ''; s.classList.toggle('on', !!h); }
          function setQuote(text, shown, canRemove, status){ const q = document.getElementById('quote'), st = document.getElementById('qstatus');
            st.textContent = status || ''; st.classList.toggle('on', !!status);
            q.classList.toggle('on', !!text); q.classList.toggle('open', !!shown);
            document.getElementById('qtext').textContent = text || '';
            const t = document.getElementById('qtoggle'); t.textContent = shown ? '··· ' + {{Js("Compose_QuoteHide")}} : '··· ' + {{Js("Compose_QuoteShow")}}; t.setAttribute('aria-expanded', shown ? 'true' : 'false');
            document.getElementById('qremove').style.display = canRemove ? '' : 'none'; }
          function queueState(){ if (stateQueued) return; stateQueued = true; requestAnimationFrame(() => { stateQueued = false;
            const q = c => { try { return document.queryCommandState(c); } catch { return false; } };
            post({t:'state', b:q('bold'), i:q('italic'), u:q('underline'), s:q('strikeThrough'), ul:q('insertUnorderedList'), ol:q('insertOrderedList'), bq:!!closest('blockquote'), a:!!closest('a')}); }); }

          // ── the HTML TipTap would write for the same text
          const BLOCK = /^(P|DIV|H[1-6]|UL|OL|LI|BLOCKQUOTE|PRE|HR|TABLE|THEAD|TBODY|TFOOT|TR|TD|TH)$/;
          const isBlock = n => n.nodeType === 1 && BLOCK.test(n.nodeName);
          function rename(el, tag){ const n = document.createElement(tag); for (const a of Array.from(el.attributes)) n.setAttribute(a.name, a.value); while (el.firstChild) n.appendChild(el.firstChild); el.replaceWith(n); return n; }
          function wrapRuns(el){
            let run = [];
            const flush = () => {
              if (!run.length) return;
              const blank = run.every(n => (n.nodeType === 3 && !n.data.replace(/\u200B/g, '').trim()) || n.nodeName === 'BR');
              if (blank && run.every(n => n.nodeType === 3)) run.forEach(n => n.remove());
              else { const p = document.createElement('p'); run[0].before(p); run.forEach(n => p.appendChild(n)); }
              run = [];
            };
            for (const n of Array.from(el.childNodes)) { if (isBlock(n)) flush(); else run.push(n); }
            flush();
          }
          function normalize(root){
            const c = root.cloneNode(true);
            const w = document.createTreeWalker(c, NodeFilter.SHOW_TEXT); const texts = []; while (w.nextNode()) texts.push(w.currentNode);
            texts.forEach(t => { if (t.data.indexOf(ZW) >= 0) { t.data = t.data.replace(/\u200B/g, ''); if (!t.data) t.remove(); } });
            c.querySelectorAll('span,font').forEach(unwrap);
            c.querySelectorAll('b').forEach(e => rename(e, 'strong'));
            c.querySelectorAll('i').forEach(e => rename(e, 'em'));
            c.querySelectorAll('strike,del').forEach(e => rename(e, 's'));
            c.querySelectorAll('div').forEach(d => { if (Array.from(d.childNodes).some(isBlock)) unwrap(d); else rename(d, 'p'); });
            c.querySelectorAll('a').forEach(a => { const href = a.getAttribute('href') || ''; for (const x of Array.from(a.attributes)) a.removeAttribute(x.name); a.setAttribute('target', '_blank'); a.setAttribute('rel', 'noopener noreferrer'); a.setAttribute('href', href); });
            wrapRuns(c);
            c.querySelectorAll('li,blockquote').forEach(wrapRuns);
            c.querySelectorAll('p').forEach(p => { if (p.childNodes.length === 1 && p.firstChild.nodeName === 'BR') p.firstChild.remove(); const last = p.lastChild; if (last && last.nodeName === 'BR' && p.childNodes.length > 1) last.remove(); });
            const lastEl = c.lastElementChild;
            if (lastEl && lastEl.nodeName !== 'P') c.appendChild(document.createElement('p'));
            return c.innerHTML;
          }

          // ── text around the caret
          function caretRange(){ const s = getSelection(); if (!s.rangeCount || !s.isCollapsed) return null; const r = s.getRangeAt(0); return ed.contains(r.startContainer) ? r : null; }
          function blockOf(n){ if (n.nodeType === 3) n = n.parentNode; while (n && n !== ed) { if (/^(P|DIV|H[1-6]|LI|PRE)$/.test(n.nodeName)) return n; n = n.parentNode; } return ed; }
          function offsetIn(block, node, off){ const r = document.createRange(); r.selectNodeContents(block); r.setEnd(node, off); return r.toString().length; }
          function textTo(block, off){ const r = document.createRange(); r.selectNodeContents(block); return r.toString().slice(0, off); }
          function pointAt(block, n){ const w = document.createTreeWalker(block, NodeFilter.SHOW_TEXT); let t, last = null; while ((t = w.nextNode())) { if (n <= t.data.length) return [t, n]; n -= t.data.length; last = t; } return last ? [last, last.data.length] : [block, 0]; }
          function select(block, a, b){ const r = document.createRange(); const p = pointAt(block, a), q = pointAt(block, b); r.setStart(p[0], p[1]); r.setEnd(q[0], q[1]); const s = getSelection(); s.removeAllRanges(); s.addRange(r); return r; }
          function caretTo(block, off){ const p = pointAt(block, off); const r = document.createRange(); r.setStart(p[0], p[1]); r.collapse(true); const s = getSelection(); s.removeAllRanges(); s.addRange(r); }
          function inCode(n){ if (n.nodeType === 3) n = n.parentNode; const c = n && n.closest ? n.closest('code,pre') : null; return !!c && ed.contains(c); }
          function after(el){ const nx = el.nextSibling; let t;
            if (nx && nx.nodeType === 3 && nx.data.length) t = nx; else { t = document.createTextNode(ZW); el.parentNode.insertBefore(t, nx); }
            const r = document.createRange(); r.setStart(t, t.data === ZW ? 1 : 0); r.collapse(true); const s = getSelection(); s.removeAllRanges(); s.addRange(r); }
          function scrub(){ const c = caretRange(); if (!c) return; const n = c.startContainer; if (n.nodeType !== 3 || n.data.indexOf(ZW) < 0 || n.data === ZW) return;
            const off = c.startOffset; const before = n.data.slice(0, off).split(ZW).length - 1; n.data = n.data.replace(/\u200B/g, '');
            const r = document.createRange(); r.setStart(n, Math.max(0, off - before)); r.collapse(true); const s = getSelection(); s.removeAllRanges(); s.addRange(r); }

          // ── markdown while typing (TipTap StarterKit input rules)
          function blockRules(block, t){
            const tag = block.nodeName, para = tag === 'P' || tag === 'DIV', head = tag === 'H2' || tag === 'H3';
            if (block === ed || block.closest('li')) return false;
            let m, run = null;
            if ((para || head) && /^\s*>\s$/.test(t)) run = () => document.execCommand('formatBlock', false, 'blockquote');
            else if (para && /^\s*([-+*])\s$/.test(t)) run = () => document.execCommand('insertUnorderedList');
            else if (para && (m = /^(\d+)\.\s$/.exec(t))) { const start = +m[1]; run = () => { document.execCommand('insertOrderedList'); const ol = closest('ol'); if (ol && start !== 1) ol.setAttribute('start', String(start)); }; }
            else if ((para || head) && /^(#{2,2})\s$/.test(t)) run = () => document.execCommand('formatBlock', false, 'h2');
            else if ((para || head) && /^(#{2,3})\s$/.test(t)) run = () => document.execCommand('formatBlock', false, 'h3');
            else if ((para || head) && (m = /^```([a-z]+)?[\s\n]$/.exec(t) || /^~~~([a-z]+)?[\s\n]$/.exec(t))) { const lang = m[1]; run = () => codeBlock(lang); }
            else if (para && /^(?:---|—-|___\s|\*\*\*\s)$/.test(t)) run = () => rule();
            if (!run) return false;
            select(block, 0, t.length);
            document.execCommand('delete');
            run();
            return true;
          }
          function trailing(el){ if (!el.nextElementSibling && el.parentNode === ed) { const p = document.createElement('p'); p.appendChild(document.createElement('br')); ed.appendChild(p); } }
          function codeBlock(lang){
            document.execCommand('formatBlock', false, 'pre');
            const pre = closest('pre'); if (!pre) return;
            const code = document.createElement('code'); if (lang) code.className = 'language-' + lang;
            while (pre.firstChild) code.appendChild(pre.firstChild);
            if (!code.firstChild) code.appendChild(document.createElement('br'));
            pre.appendChild(code); trailing(pre);
            const r = document.createRange(); r.setStart(code, 0); r.collapse(true); const s = getSelection(); s.removeAllRanges(); s.addRange(r);
          }
          function rule(){
            const c = caretRange(); if (!c) return; const block = blockOf(c.startContainer); if (block === ed) return;
            const hr = document.createElement('hr'); block.before(hr);
            if (!block.textContent.replace(/\u200B/g, '').length && !block.querySelector('br')) block.appendChild(document.createElement('br'));
            const r = document.createRange(); r.setStart(block, 0); r.collapse(true); const s = getSelection(); s.removeAllRanges(); s.addRange(r);
          }
          const MARKS = [
            [/(?:^|\s)(\*\*(?!\s+\*\*)((?:[^*]+))\*\*(?!\s+\*\*))$/, 'bold'],
            [/(?:^|\s)(__(?!\s+__)((?:[^_]+))__(?!\s+__))$/, 'bold'],
            [/(^|[^`])`([^`]+)`(?!`)$/, 'code'],
            [/(?:^|\s)(\*(?!\s+\*)((?:[^*]+))\*(?!\s+\*))$/, 'italic'],
            [/(?:^|\s)(_(?!\s+_)((?:[^_]+))_(?!\s+_))$/, 'italic'],
            [/(?:^|\s)(~~(?!\s+~~)((?:[^~]+))~~(?!\s+~~))$/, 'strikeThrough'],
          ];
          function markRules(block, t){
            for (const [re, kind] of MARKS) {
              const m = re.exec(t); if (!m) continue;
              const full = m[0], cap = m[m.length - 1]; if (!cap) continue;
              const from = t.length - full.length, lead = full.search(/\S/);
              const textStart = from + full.indexOf(cap), textEnd = textStart + cap.length;
              if (textEnd < t.length) { select(block, textEnd, t.length); document.execCommand('delete'); }
              if (textStart > from + lead) { select(block, from + lead, textStart); document.execCommand('delete'); }
              const a = from + lead, b = a + cap.length;
              select(block, a, b);
              if (kind === 'code') { document.execCommand('insertHTML', false, '<code>' + esc(cap) + '</code>' + ZW); }
              else {
                document.execCommand(kind);
                caretTo(block, b);
                // The mark stops here (TipTap removeStoredMark): what is typed next is plain again.
                if (document.queryCommandState(kind)) document.execCommand(kind);
              }
              return true;
            }
            return false;
          }

          // ── links while typing (TipTap autolink: linkifyjs, defaultProtocol https)
          const WS = /[\u0000-\u0020\u00A0\u1680\u180E\u2000-\u2029\u205F\u3000]/;
          function validStructure(tokens){ if (tokens.length === 1) return tokens[0].isLink; if (tokens.length === 3 && tokens[1].isLink) return ['()', '[]'].includes(tokens[0].value + tokens[2].value); return false; }
          function shouldAutoLink(url){
            const hasProtocol = /^[a-z][a-z0-9+.-]*:\/\//i.test(url), maybe = /^[a-z][a-z0-9+.-]*:/i.test(url);
            if (hasProtocol || (maybe && !url.includes('@'))) return true;
            const host = (url.includes('@') ? url.split('@').pop() : url).split(/[/?#:]/)[0];
            if (/^\d{1,3}(\.\d{1,3}){3}$/.test(host)) return false;
            return /\./.test(host);
          }
          function autolink(block, end){
            if (typeof linkify === 'undefined' || end <= 0) return false;
            const t = textTo(block, end);
            const words = t.split(WS).filter(Boolean); if (!words.length) return false;
            const word = words[words.length - 1];
            if (t.length - word.length !== t.lastIndexOf(word) || !t.endsWith(word)) return false;
            const at = t.length - word.length;
            const tokens = linkify.tokenize(word).map(x => x.toObject('https'));
            if (!validStructure(tokens)) return false;
            const keep = caretRange() ? caretRange().cloneRange() : null;
            let done = false;
            for (const l of tokens.filter(x => x.isLink)) {
              if (!l.value || !shouldAutoLink(l.value)) continue;
              const r = select(block, at + l.start, at + l.end);
              const anc = r.commonAncestorContainer.nodeType === 3 ? r.commonAncestorContainer.parentNode : r.commonAncestorContainer;
              if ((anc.closest && anc.closest('a,code,pre')) || r.cloneContents().querySelector('a,code')) continue;
              document.execCommand('createLink', false, l.href);
              const a = closest('a'); if (a) { a.setAttribute('target', '_blank'); a.setAttribute('rel', 'noopener noreferrer'); }
              done = true;
            }
            if (!done && keep) { const s = getSelection(); s.removeAllRanges(); s.addRange(keep); }
            return done;
          }

          // ── ;shortcut templates
          function clearHit(){ hit = null; hitAt = null; document.getElementById('tplhint').classList.remove('on'); }
          function findHit(){
            const c = caretRange(); if (!c || !templates.length) { clearHit(); return; }
            const block = blockOf(c.startContainer), off = offsetIn(block, c.startContainer, c.startOffset);
            const before = textTo(block, off).slice(-40);
            // The Hub's shortcut rule: 1 to 32 letters (any script), digits, _ or -.
            const m = /(?:^|\s);([\p{L}\p{N}_-]{1,32})$/u.exec(before);
            const tpl = m ? templates.find(x => x.shortcut && x.shortcut.toLowerCase() === m[1].toLowerCase()) : null;
            if (!tpl) { clearHit(); return; }
            hit = tpl; hitAt = [c.startContainer, c.startOffset];
            document.getElementById('tplname').textContent = tpl.name;
            document.getElementById('tplhint').classList.add('on');
          }
          function applyHit(){
            const tpl = hit; clearHit();
            const c = caretRange(); if (!c || !tpl) return;
            const block = blockOf(c.startContainer), off = offsetIn(block, c.startContainer, c.startOffset);
            const len = (tpl.shortcut || '').length + 1;
            select(block, Math.max(0, off - len), off);
            // The shortcut goes; the app fills the template's placeholders and puts it in here.
            document.execCommand('delete');
            saveSel(); notify(); post({t:'template', id: tpl.id});
          }

          document.addEventListener('selectionchange', () => {
            saveSel(); if (document.activeElement === ed) queueState();
            if (hit) { const c = caretRange(); if (!c || !hitAt || c.startContainer !== hitAt[0] || c.startOffset !== hitAt[1]) clearHit(); }
          });
          ed.addEventListener('input', e => {
            if (ruling) return;
            ruling = true;
            try {
              if (!e.isComposing && e.inputType === 'insertText' && e.data) {
                const c = caretRange();
                if (c && !inCode(c.startContainer)) {
                  const block = blockOf(c.startContainer), off = offsetIn(block, c.startContainer, c.startOffset), t = textTo(block, off);
                  const applied = blockRules(block, t) || markRules(block, t);
                  if (!applied && WS.test(e.data.slice(-1)) && autolink(block, off - 1)) caretTo(block, off);
                }
              }
              scrub();
            } finally { ruling = false; }
            findHit();
            notify(); queueState();
          });
          document.addEventListener('keydown', e => {
            const mod = e.ctrlKey || e.metaKey, k = e.key.toLowerCase();
            const cmd = c => { e.preventDefault(); e.stopPropagation(); post({t:'cmd', c}); };
            if (mod && k === 'enter') return cmd(e.shiftKey ? 'sendArchive' : 'send');
            if (sendOnEnter && k === 'enter' && !mod && !e.shiftKey && !e.altKey && e.target === ed) return cmd('send');
            if (hit && e.target === ed && (k === 'tab' || k === 'enter') && !mod && !e.altKey) { e.preventDefault(); e.stopPropagation(); applyHit(); return; }
            if (k === 'escape') { if (hit) { clearHit(); } return cmd('escape'); }
            if (mod && e.altKey && (k === '2' || k === '3') && e.target === ed) { e.preventDefault(); toggleHeading(+k); return; }
            if (mod && e.shiftKey && k === 'a') return cmd('attach');
            if (mod && !e.shiftKey && k === 'k') return cmd('link');
            if (mod && k === 's') return cmd('save');
            if (mod && k === 'w') return cmd('close');
            if (mod && ['p','f','r','g','h','j','l','n','o','t','d','e','u'].includes(k) && !(k === 'u' && e.target === ed)) e.preventDefault();
            if (mod && !e.shiftKey && ['b','i','u'].includes(k) && e.target === ed) setTimeout(() => { notify(); queueState(); }, 0);
            if (k === 'enter' && !mod && e.target === ed && !e.isComposing) {
              const c = caretRange(); if (!c) return;
              if (inCode(c.startContainer) && closest('pre')) { e.preventDefault(); document.execCommand('insertLineBreak'); notify(); return; }
              const block = blockOf(c.startContainer), off = offsetIn(block, c.startContainer, c.startOffset);
              ruling = true;
              try { if (autolink(block, off)) { const a = closest('a'); if (a) after(a); else caretTo(block, off); } } finally { ruling = false; }
            }
          });
          function sendFiles(files, inline){
            for (const f of files) {
              if (f.size > {{maxFileBytes}}) { post({t:'tooLarge', name:f.name}); continue; }
              const r = new FileReader();
              r.onload = () => { const s = String(r.result); post({t:'file', name:f.name, mime:f.type || 'application/octet-stream', data:s.slice(s.indexOf(',') + 1), inline: inline && /^image\/(png|jpe?g|gif|webp|bmp)$/i.test(f.type)}); };
              r.readAsDataURL(f);
            }
          }
          ed.addEventListener('paste', e => {
            const d = e.clipboardData; if (!d) return;
            const files = Array.from(d.files || []), types = Array.from(d.types || []);
            if (files.length && !types.includes('text/html')) { e.preventDefault(); saveSel(); sendFiles(files, true); return; }
            if (types.includes('text/html')) { e.preventDefault(); saveSel(); post({t:'paste', html:d.getData('text/html'), text:d.getData('text/plain')}); }
          });
          function placeCaret(e){ const r = document.caretRangeFromPoint(e.clientX, e.clientY); if (r && ed.contains(r.startContainer)) { const s = getSelection(); s.removeAllRanges(); s.addRange(r); } saveSel(); }
          document.addEventListener('dragstart', () => internalDrag = true);
          document.addEventListener('dragend', () => internalDrag = false);
          document.addEventListener('dragover', e => { if (e.dataTransfer && Array.from(e.dataTransfer.types).includes('Files')) { e.preventDefault(); e.dataTransfer.dropEffect = 'copy'; document.body.classList.add('drop'); } });
          document.addEventListener('dragleave', e => { if (!e.relatedTarget) document.body.classList.remove('drop'); });
          document.addEventListener('drop', e => {
            document.body.classList.remove('drop');
            const dt = e.dataTransfer; if (!dt) return;
            const files = Array.from(dt.files || []);
            if (files.length) { e.preventDefault(); placeCaret(e); sendFiles(files, true); return; }
            if (!internalDrag && Array.from(dt.types).includes('text/html')) { e.preventDefault(); placeCaret(e); post({t:'paste', html:dt.getData('text/html'), text:dt.getData('text/plain')}); }
          });
          document.addEventListener('click', e => { if (e.target.closest && e.target.closest('#ed a')) e.preventDefault(); });
          document.addEventListener('mousedown', e => { const t = e.target; if (t === document.documentElement || t === document.body || t.id === 'wrap') { e.preventDefault(); focusEnd(); } });
          const on = (id, c) => document.getElementById(id).addEventListener('click', e => { e.preventDefault(); post({t:'cmd', c}); });
          on('sigEdit', 'sigEdit'); on('sigRemove', 'sigRemove'); on('qtoggle', 'quoteToggle'); on('qedit', 'quoteEdit'); on('qremove', 'quoteRemove');
          setHtml({{J(html)}});
        </script></body></html>
        """;
}
