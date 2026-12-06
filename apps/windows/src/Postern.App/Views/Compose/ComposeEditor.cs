using System.Text.Json;
using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.Web.WebView2.Core;
using Postern.App.Services;
using Postern.Core.Compose;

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
/// cid: references (<see cref="DraftHtml.MapImageSources"/>).
/// </summary>
internal sealed class ComposeEditor : Grid
{
    public const string ImageHost = "https://compose.postern.invalid/img/";
    private const int MaxFileBytes = 25 * 1024 * 1024;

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
        AutomationProperties.SetName(_web, "Message");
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
    public event Action<FormatState>? StateChanged;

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
            core.NavigateToString(Page(_initialHtml, _dark, _sendOnEnter));
            await loaded.Task;
            _ready.TrySetResult();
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
                Title = "The editor can't start",
                Message = "Postern needs the Microsoft Edge WebView2 Runtime. It comes with Windows 11; install it from microsoft.com/edge/webview2.",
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
                if (clean.Length > 0) Run($"insertHtml({J(clean)})");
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
        return html.Length == 0 || html is "<p><br></p>" or "<br>" ? DraftHtml.EmptyBody : html;
    }

    public void SetBody(string html)
    {
        _initialHtml = html;
        Run($"setHtml({J(html)})");
    }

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
    public void SetSignature(string? html) => Run($"setSig({J(html)})");

    /// <summary>The quoted original as text: collapsed or open; Remove offered for replies only.</summary>
    public void SetQuote(string? text, bool shown, bool canRemove, string? status = null) =>
        Run($"setQuote({J(text)},{(shown ? "true" : "false")},{(canRemove ? "true" : "false")},{J(status)})");

    public void Exec(string command, string? value = null) => Run($"exec({J(command)},{J(value)})");

    public void ToggleQuoteBlock() => Run("toggleQuote()");

    public void ClearFormatting() => Run("clearFormat()");

    public void InsertHtml(string html) => Run($"insertHtml({J(html)})");

    public void AppendHtml(string html) => Run($"appendHtml({J(html)})");

    public void InsertImage(string uploadId, string alt) => Run($"insertImage({J(ImageHost + uploadId)},{J(alt)})");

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

    private static string Page(string html, bool dark, bool sendOnEnter) => $$"""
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
          a{color:#2f5fe8} body.dark a{color:#8fabff}
          img{max-width:100%;height:auto}
          blockquote{margin:.3em 0 .3em .2em;padding-left:.9em;border-left:3px solid #c9c9c9}
          body.dark blockquote{border-left-color:#5a5a5a}
          pre,code{font-family:Cascadia Mono,Consolas,monospace;font-size:13px}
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
        </style></head>
        <body class="{{(dark ? "dark" : "")}}"><div id="wrap">
          <div id="ed" contenteditable="true" spellcheck="true" role="textbox" aria-multiline="true" aria-label="Message" data-placeholder="Write your message"></div>
          <div id="sig" role="group" aria-label="Signature"><span class="dash">—</span><div class="html"></div>
            <span class="acts"><button id="sigEdit" class="icon" title="Edit the signature for this message" aria-label="Edit the signature for this message">&#xE70F;</button><button id="sigRemove" class="icon" title="Leave the signature off this message" aria-label="Leave the signature off this message">&#xE711;</button></span></div>
          <div id="qstatus" role="status"></div>
          <div id="quote"><button id="qtoggle" class="pill" aria-expanded="false">··· Show quoted text</button><span id="qacts"><button id="qedit" class="link">Edit quoted text</button><button id="qremove" class="link">Remove</button></span>
            <div id="qtext" tabindex="0" role="group" aria-label="Quoted text"></div></div>
        </div>
        <script>
          const ed = document.getElementById('ed');
          const post = o => window.chrome.webview.postMessage(JSON.stringify(o));
          let sel = null, sendOnEnter = {{(sendOnEnter ? "true" : "false")}}, stateQueued = false, internalDrag = false;
          document.execCommand('defaultParagraphSeparator', false, 'p');
          function isEmpty(){ return ed.textContent.trim() === '' && !ed.querySelector('img,li,blockquote,hr'); }
          function mark(){ ed.classList.toggle('empty', isEmpty()); }
          function notify(){ mark(); post({t:'changed'}); }
          function getHtml(){ return isEmpty() ? '' : ed.innerHTML.trim(); }
          function setHtml(h){ ed.innerHTML = (h && h.trim() && h.trim() !== '<p></p>') ? h : '<p><br></p>'; mark(); }
          function setDark(d){ document.body.classList.toggle('dark', d); }
          function saveSel(){ const s = getSelection(); if (s.rangeCount && ed.contains(s.anchorNode)) sel = s.getRangeAt(0).cloneRange(); }
          function restoreSel(){ ed.focus(); if (sel) { const s = getSelection(); s.removeAllRanges(); s.addRange(sel); } }
          function focusStart(){ ed.focus(); const r = document.createRange(); r.setStart(ed, 0); r.collapse(true); const s = getSelection(); s.removeAllRanges(); s.addRange(r); saveSel(); }
          function focusEnd(){ ed.focus(); const r = document.createRange(); r.selectNodeContents(ed); r.collapse(false); const s = getSelection(); s.removeAllRanges(); s.addRange(r); saveSel(); }
          function closest(tag){ const s = getSelection(); if (!s.rangeCount) return null; let n = s.anchorNode; if (n && n.nodeType === 3) n = n.parentNode; const el = n && n.closest ? n.closest(tag) : null; return el && ed.contains(el) ? el : null; }
          function exec(cmd, val){ restoreSel(); document.execCommand(cmd, false, val ?? null); saveSel(); notify(); queueState(); }
          function unwrap(el){ const p = el.parentNode; while (el.firstChild) p.insertBefore(el.firstChild, el); p.removeChild(el); }
          function toggleQuote(){ restoreSel(); const q = closest('blockquote'); if (q) unwrap(q); else document.execCommand('formatBlock', false, 'blockquote'); saveSel(); notify(); queueState(); }
          function clearFormat(){ restoreSel(); document.execCommand('removeFormat'); document.execCommand('unlink'); const h = closest('h1,h2,h3,h4,h5,h6,pre'); if (h) document.execCommand('formatBlock', false, 'p'); saveSel(); notify(); queueState(); }
          function insertHtml(h){ restoreSel(); document.execCommand('insertHTML', false, h); saveSel(); notify(); }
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
          function setSig(h){ const s = document.getElementById('sig'); s.querySelector('.html').innerHTML = h || ''; s.classList.toggle('on', !!h); }
          function setQuote(text, shown, canRemove, status){ const q = document.getElementById('quote'), st = document.getElementById('qstatus');
            st.textContent = status || ''; st.classList.toggle('on', !!status);
            q.classList.toggle('on', !!text); q.classList.toggle('open', !!shown);
            document.getElementById('qtext').textContent = text || '';
            const t = document.getElementById('qtoggle'); t.textContent = shown ? '··· Hide quoted text' : '··· Show quoted text'; t.setAttribute('aria-expanded', shown ? 'true' : 'false');
            document.getElementById('qremove').style.display = canRemove ? '' : 'none'; }
          function queueState(){ if (stateQueued) return; stateQueued = true; requestAnimationFrame(() => { stateQueued = false;
            const q = c => { try { return document.queryCommandState(c); } catch { return false; } };
            post({t:'state', b:q('bold'), i:q('italic'), u:q('underline'), s:q('strikeThrough'), ul:q('insertUnorderedList'), ol:q('insertOrderedList'), bq:!!closest('blockquote'), a:!!closest('a')}); }); }
          document.addEventListener('selectionchange', () => { saveSel(); if (document.activeElement === ed) queueState(); });
          ed.addEventListener('input', notify);
          document.addEventListener('keydown', e => {
            const mod = e.ctrlKey || e.metaKey, k = e.key.toLowerCase();
            const cmd = c => { e.preventDefault(); e.stopPropagation(); post({t:'cmd', c}); };
            if (mod && k === 'enter') return cmd('send');
            if (sendOnEnter && k === 'enter' && !mod && !e.shiftKey && !e.altKey && e.target === ed) return cmd('send');
            if (k === 'escape') return cmd('escape');
            if (mod && e.shiftKey && k === 'a') return cmd('attach');
            if (mod && !e.shiftKey && k === 'k') return cmd('link');
            if (mod && k === 's') return cmd('save');
            if (mod && k === 'w') return cmd('close');
            if (mod && ['p','f','r','g','h','j','l','n','o','t','d','e','u'].includes(k) && !(k === 'u' && e.target === ed)) e.preventDefault();
            if (mod && !e.shiftKey && ['b','i','u'].includes(k) && e.target === ed) setTimeout(() => { notify(); queueState(); }, 0);
          });
          function sendFiles(files, inline){
            for (const f of files) {
              if (f.size > {{MaxFileBytes}}) { post({t:'tooLarge', name:f.name}); continue; }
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
