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

/// <summary>
/// Which formats the caret is in, for the format bar's pressed states. Align is left, center, right
/// or justify; Font the font-family written at the caret (null: the default); Size its px (0: normal).
/// </summary>
internal sealed record FormatState(bool Bold, bool Italic, bool Underline, bool Strike, bool Bullets, bool Numbers, bool Quote, bool Link,
    string Align = "left", bool Sub = false, bool Sup = false, bool Code = false, bool CodeBlock = false, bool InTable = false, bool InList = false,
    string? Font = null, int Size = 0);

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
    /// <summary>The plain-text view (COMPOSE-HTML.md §7): shown instead of the rich text.</summary>
    private readonly TextBox _plain = new()
    {
        AcceptsReturn = true,
        TextWrapping = TextWrapping.Wrap,
        IsSpellCheckEnabled = true,
        FontSize = 14,
        BorderThickness = new Thickness(0),
        Padding = new Thickness(18, 14, 18, 28),
        Visibility = Visibility.Collapsed,
        VerticalAlignment = VerticalAlignment.Stretch,
    };
    private bool _settingPlain;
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
        AutomationProperties.SetAutomationId(_plain, "ComposePlainBody");
        AutomationProperties.SetName(_plain, Loc.Get("Compose_EditorName"));
        _plain.PlaceholderText = Loc.Get("Compose_EditorPlaceholder");
        ScrollViewer.SetVerticalScrollBarVisibility(_plain, ScrollBarVisibility.Auto);
        ThemeBrushes.Flat(_plain);
        _plain.TextChanged += (_, _) =>
        {
            if (!_settingPlain) Changed?.Invoke();
        };
        _plain.PreviewKeyDown += (_, e) =>
        {
            // Ctrl+Enter sends (the window's own key handler does it): no new line in the text.
            var ctrl = Microsoft.UI.Input.InputKeyboardSource.GetKeyStateForCurrentThread(Windows.System.VirtualKey.Control).HasFlag(Windows.UI.Core.CoreVirtualKeyStates.Down);
            var shift = Microsoft.UI.Input.InputKeyboardSource.GetKeyStateForCurrentThread(Windows.System.VirtualKey.Shift).HasFlag(Windows.UI.Core.CoreVirtualKeyStates.Down);
            if (e.Key != Windows.System.VirtualKey.Enter) return;
            if (ctrl || (_sendOnEnter && !shift))
            {
                e.Handled = true;
                Command?.Invoke("send");
            }
        };
        Children.Add(_plain);
    }

    /// <summary>The key came from the plain-text view (which sends with Ctrl+Enter itself).</summary>
    public bool IsPlainBox(object? source) => ReferenceEquals(source, _plain);

    /// <summary>Showing the plain-text view (§7) instead of the rich text.</summary>
    public bool IsPlain { get; private set; }

    /// <summary>The plain text, lines separated by "\n".</summary>
    public string PlainText => _plain.Text.Replace("\r\n", "\n", StringComparison.Ordinal).Replace('\r', '\n');

    /// <summary>Switches to the plain-text view with this text.</summary>
    public void ShowPlain(string text)
    {
        _settingPlain = true;
        _plain.Text = text;
        _settingPlain = false;
        IsPlain = true;
        _web.Visibility = Visibility.Collapsed;
        _plain.Visibility = Visibility.Visible;
    }

    /// <summary>Switches back to the rich text, with this HTML.</summary>
    public void ShowRich(string html)
    {
        IsPlain = false;
        _plain.Visibility = Visibility.Collapsed;
        _web.Visibility = Visibility.Visible;
        SetBody(html);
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
            core.ContextMenuRequested += async (_, e) =>
            {
                // Spelling suggestions, cut/copy/paste; nothing that opens pages or tools.
                var drop = new HashSet<string> { "inspectElement", "saveImageAs", "openLinkInNewWindow", "saveLinkAs", "print", "createQrCode", "share", "webCapture", "readAloud", "translate", "back", "forward", "reload", "saveAs", "openImageInNewWindow", "searchWebFor", "visualSearch", "copyImageLocation", "copyLinkLocation" };
                for (var i = e.MenuItems.Count - 1; i >= 0; i--)
                    if (drop.Contains(e.MenuItems[i].Name)) e.MenuItems.RemoveAt(i);
                if (e.ContextMenuTarget.Kind == CoreWebView2ContextMenuTargetKind.Image) await AddPictureSizeAsync(core, e);
            };
            core.AddWebResourceRequestedFilter(ImageHost + "*", CoreWebView2WebResourceContext.Image);
            core.WebResourceRequested += OnResourceRequested;
            core.WebMessageReceived += OnMessage;
            var loaded = new TaskCompletionSource();
            core.NavigationCompleted += (_, _) => loaded.TrySetResult();
            core.NavigateToString(Page(_initialHtml, _dark, _sendOnEnter, _templatesJson, MaxFileBytes));
            await loaded.Task;
            _ready.TrySetResult();
            // Templates and the sender's font that arrived while the page was loading.
            Run($"setTemplates({_templatesJson})");
            Run($"setComposeFont({J(_composeFont.Stack)},{_composeFont.Size})");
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

    /// <summary>Image Size on a picture in the text (§3): Small 320, Medium 640, Large 1024, Actual size.</summary>
    private async Task AddPictureSizeAsync(CoreWebView2 core, CoreWebView2ContextMenuRequestedEventArgs e)
    {
        var deferral = e.GetDeferral();
        try
        {
            var raw = JsonSerializer.Deserialize<string>(await core.ExecuteScriptAsync("ctxImgWidth()")) ?? "-1";
            if (!int.TryParse(raw, out var width) || width < 0) return; // a picture outside the text (the signature)
            var env = core.Environment;
            var menu = env.CreateContextMenuItem(Loc.Get("Compose_ImageSize"), null, CoreWebView2ContextMenuItemKind.Submenu);
            foreach (var (label, w) in new[] { ("Compose_ImageSmall", 320), ("Compose_ImageMedium", 640), ("Compose_ImageLarge", 1024), ("Compose_ImageActual", 0) })
            {
                var item = env.CreateContextMenuItem(Loc.Get(label), null, CoreWebView2ContextMenuItemKind.Radio);
                item.IsChecked = width == w;
                var px = w;
                item.CustomItemSelected += (_, _) => _dispatcher.TryEnqueue(() => Run($"setImgWidth({px})"));
                menu.Children.Add(item);
            }
            e.MenuItems.Insert(0, menu);
            e.MenuItems.Insert(1, env.CreateContextMenuItem("", null, CoreWebView2ContextMenuItemKind.Separator));
        }
        catch (Exception ex)
        {
            Log.Info("compose editor: picture menu: " + ex.Message);
        }
        finally
        {
            deferral.Complete();
        }
    }

    private readonly Microsoft.UI.Dispatching.DispatcherQueue _dispatcher = Microsoft.UI.Dispatching.DispatcherQueue.GetForCurrentThread();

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
                StateChanged?.Invoke(new FormatState(B("b"), B("i"), B("u"), B("s"), B("ul"), B("ol"), B("bq"), B("a"),
                    (string?)m!["al"] ?? "left", B("sub"), B("sup"), B("code"), B("pre"), B("tbl"), B("li"),
                    (string?)m["ff"] is { Length: > 0 } ff ? ff : null, m["fs"] is JsonValue fs && fs.TryGetValue<int>(out var px) ? px : 0));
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

    /// <summary>
    /// The editable text's HTML in the compose subset (<see cref="ComposeHtml.Normalize(string?)"/>,
    /// docs/dev/COMPOSE-HTML.md), pictures still at their compose.postern.invalid addresses. In the
    /// plain-text view: its text as paragraphs.
    /// </summary>
    public async Task<string> GetBodyAsync()
    {
        if (IsPlain) return ComposeHtml.FromPlainText(PlainText) is { Length: > 0 } p ? p : DraftHtml.EmptyBody;
        if (!IsReady) return _initialHtml;
        var json = await _web.CoreWebView2.ExecuteScriptAsync("getHtml()");
        var html = ComposeHtml.Normalize(JsonSerializer.Deserialize<string>(json) ?? "");
        return html.Length == 0 || html is "<p></p>" or "<p><br></p>" ? DraftHtml.EmptyBody : html;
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

    public void InsertHtml(string html)
    {
        if (IsPlain)
        {
            _plain.SelectedText = ComposeHtml.ToPlainText(html);
            _plain.Select(_plain.SelectionStart + _plain.SelectionLength, 0);
            return;
        }
        Run($"insertHtml({J(Display(html))})");
    }

    /// <summary>A filled-in template where the caret is; the caret goes to <paramref name="marker"/> (its {cursor}) or after the text.</summary>
    public void InsertTemplate(string html, string marker)
    {
        if (IsPlain)
        {
            _plain.SelectedText = ComposeHtml.ToPlainText(html).Replace(marker, "");
            _plain.Select(_plain.SelectionStart + _plain.SelectionLength, 0);
            return;
        }
        Run($"insertTemplate({J(html)},{J(marker)})");
    }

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

    public void AppendHtml(string html)
    {
        if (IsPlain)
        {
            var text = ComposeHtml.ToPlainText(html);
            if (text.Length > 0) _plain.Text = _plain.Text.TrimEnd() + (_plain.Text.Trim().Length > 0 ? "\r\r" : "") + text;
            return;
        }
        Run($"appendHtml({J(Display(html))})");
    }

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

    /// <summary>Back into the text where the selection was (after a format bar button or menu).</summary>
    public void Refocus()
    {
        if (IsPlain) return;
        _web.Focus(FocusState.Programmatic);
        Run("restoreSel()");
    }

    public void FocusText(bool end = false)
    {
        if (IsPlain)
        {
            _plain.Focus(FocusState.Programmatic);
            _plain.Select(end ? _plain.Text.Length : 0, 0);
            return;
        }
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

    /// <summary>left, center, right or justify for the paragraphs in the selection (left again when they already are).</summary>
    public void SetAlign(string align) => Run($"setAlign({J(align)})");

    /// <summary>In a list: nests the items one deeper (or one out); elsewhere: indents the paragraphs one level.</summary>
    public void Indent(bool outdent) => Run($"indent({(outdent ? "true" : "false")})");

    /// <summary>Text colour (#rrggbb), or null for the default.</summary>
    public void SetColor(string? hex) => Run($"setColor({J(hex)})");

    /// <summary>Highlight (#rrggbb), or null for none.</summary>
    public void SetHighlight(string? hex) => Run($"setHighlight({J(hex)})");

    /// <summary>A font-family stack of §4, or null for the default font.</summary>
    public void SetFont(string? stack) => Run($"setFont({J(stack)})");

    /// <summary>12, 18 or 24 px, or 0 for normal.</summary>
    public void SetSize(int px) => Run($"setSize({px})");

    public void ToggleCode() => Run("toggleCode()");

    public void ToggleCodeBlock() => Run("toggleCodeBlock()");

    public void InsertRule() => Run("insertRule()");

    public void InsertTable(int rows, int columns) => Run($"insertTable({Math.Clamp(rows, 1, 50)},{Math.Clamp(columns, 1, 20)})");

    /// <summary>rowAbove, rowBelow, colLeft, colRight, delRow, delCol, delTable for the table at the caret.</summary>
    public void TableOp(string op) => Run($"tableOp({J(op)})");

    /// <summary>
    /// The sender's default compose font (§5): shown as the text's own font and size, never
    /// written into the HTML. Null/0: the app's default.
    /// </summary>
    public void SetComposeFont(string? stack, int sizePx)
    {
        _composeFont = (stack, sizePx);
        Run($"setComposeFont({J(stack)},{sizePx})");
    }

    private (string? Stack, int Size) _composeFont;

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
          table{border-collapse:collapse;margin:.4em 0}
          td,th{border:1px solid #d0d0d0;padding:4px 8px;vertical-align:top;min-width:2.5em}
          body.dark td,body.dark th{border-color:#555}
          body.dark #ed [style*="background-color"]{color:#1b1b1b}
          h1{font-size:1.6em;line-height:1.25;font-weight:600;margin:.7em 0 .3em}
          #ed>h1:first-child{margin-top:0}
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
          #selbar{display:none;position:fixed;z-index:10;gap:2px;padding:3px;border-radius:8px;border:1px solid #d6d6d6;background:rgba(249,249,249,.96);box-shadow:0 6px 18px rgba(0,0,0,.18)}
          #selbar.on{display:flex}
          #selbar button{width:30px;height:28px;border:0;border-radius:5px;background:transparent;color:inherit;font:14px "Segoe Fluent Icons","Segoe MDL2 Assets";cursor:default}
          #selbar button:hover{background:rgba(128,128,128,.18)} #selbar button[aria-pressed="true"]{background:#2f5fe8;color:#fff}
          body.dark #selbar{background:rgba(44,44,44,.97);border-color:#484848;color:#fff}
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
        <div id="selbar" role="toolbar" aria-label="{{H("Compose_Formatting")}}">
          <button data-c="bold" title="{{H("Compose_FmtBold")}}" aria-label="{{H("Compose_FmtBold")}}">&#xE8DD;</button><button data-c="italic" title="{{H("Compose_FmtItalic")}}" aria-label="{{H("Compose_FmtItalic")}}">&#xE8DB;</button><button data-c="underline" title="{{H("Compose_FmtUnderline")}}" aria-label="{{H("Compose_FmtUnderline")}}">&#xE8DC;</button><button data-c="strikeThrough" title="{{H("Compose_FmtStrike")}}" aria-label="{{H("Compose_FmtStrike")}}">&#xEDE0;</button><button data-c="quote" title="{{H("Compose_FmtQuote")}}" aria-label="{{H("Compose_FmtQuote")}}">&#xE9B2;</button><button data-c="link" title="{{H("Compose_FmtLink")}}" aria-label="{{H("Compose_FmtLink")}}">&#xE71B;</button>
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
          function isEmpty(){ return ed.textContent.replace(/\u200B/g, '').trim() === '' && !ed.querySelector('img,li,blockquote,hr,h1,h2,h3,pre,table'); }
          function mark(){ ed.classList.toggle('empty', isEmpty()); }
          function notify(){ mark(); post({t:'changed'}); }
          function getHtml(){ return isEmpty() ? '' : cleanHtml(); }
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
          function toggleQuote(){ restoreSel(); const q = closest('blockquote'); if (q) unquote(q); else document.execCommand('formatBlock', false, 'blockquote'); saveSel(); notify(); queueState(); }
          function blank(el){ return el.textContent.replace(/\u200B/g, '').trim() === '' && !el.querySelector('img,li,hr,table'); }
          // An emptied quote becomes a plain empty line, caret in it: nothing of the quote (or its copied colour) stays.
          function unquote(q){
            if (!blank(q)) { unwrap(q); return; }
            const p = document.createElement('p'); p.appendChild(document.createElement('br'));
            const outer = q.parentNode.closest && q.parentNode.closest('#ed blockquote'); q.replaceWith(p); if (outer && blank(outer) && !outer.firstElementChild) outer.appendChild(p);
            const r = document.createRange(); r.setStart(p, 0); r.collapse(true); const s = getSelection(); s.removeAllRanges(); s.addRange(r);
          }

          // ── the small bar over a text selection
          const selbar = document.getElementById('selbar'); let selDown = false;
          function hideSelBar(){ selbar.classList.remove('on'); }
          function showSelBar(){
            const s = getSelection();
            if (selDown || !s.rangeCount || s.isCollapsed || !ed.contains(s.anchorNode) || !ed.contains(s.focusNode) || !s.toString().length) { hideSelBar(); return; }
            const r = s.getRangeAt(0).getBoundingClientRect(); selbar.classList.add('on');
            const q = c => { try { return document.queryCommandState(c); } catch { return false; } };
            for (const b of selbar.children) { const c = b.dataset.c; b.setAttribute('aria-pressed', String(c === 'quote' ? !!closest('blockquote') : c === 'link' ? !!closest('a') : q(c))); }
            const w = selbar.offsetWidth, h = selbar.offsetHeight;
            selbar.style.left = Math.max(4, Math.min(r.left + r.width / 2 - w / 2, innerWidth - w - 4)) + 'px';
            selbar.style.top = (r.top - h - 6 >= 4 ? r.top - h - 6 : Math.min(r.bottom + 6, innerHeight - h - 4)) + 'px';
          }
          selbar.addEventListener('mousedown', e => { e.preventDefault(); e.stopPropagation(); });
          selbar.addEventListener('click', e => { const b = e.target.closest('button'); if (!b) return; const c = b.dataset.c;
            saveSel();
            if (c === 'link') { hideSelBar(); post({t:'cmd', c}); return; }
            if (c === 'quote') toggleQuote(); else exec(c);
            showSelBar(); });
          document.addEventListener('mousedown', e => { if (!selbar.contains(e.target)) { selDown = true; hideSelBar(); } }, true);
          document.addEventListener('mouseup', () => { if (selDown) { selDown = false; setTimeout(showSelBar, 0); } }, true);
          document.addEventListener('selectionchange', () => { if (!selDown) requestAnimationFrame(showSelBar); });
          document.addEventListener('scroll', hideSelBar, true);
          addEventListener('resize', hideSelBar); addEventListener('blur', hideSelBar);
          ed.addEventListener('input', e => { if (!e.inputType || !e.inputType.startsWith('format')) hideSelBar(); });
          function toggleHeading(level){ restoreSel(); const h = closest('h' + level); document.execCommand('formatBlock', false, h ? 'p' : 'h' + level); saveSel(); notify(); queueState(); }
          function clearFormat(){ restoreSel(); document.execCommand('removeFormat'); document.execCommand('unlink'); const h = closest('h1,h2,h3,h4,h5,h6,pre'); if (h) document.execCommand('formatBlock', false, 'p');
            leafBlocks(LEAF).forEach(b => { b.style.textAlign = ''; b.style.marginLeft = ''; tidy(b); });
            const keep = points(); const s = getSelection();
            if (s.rangeCount && !s.isCollapsed) { const r = s.getRangeAt(0); Array.from(ed.querySelectorAll('font,span,code,sub,sup')).filter(e => r.intersectsNode(e) && !e.closest('pre')).forEach(unwrap); }
            setPoints(keep); saveSel(); notify(); queueState(); }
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
            const blk = closest('p,div,h1,h2,h3,h4,h5,h6,td,th,li');
            let al = blk ? getComputedStyle(blk).textAlign : 'left'; al = al === 'center' || al === 'right' || al === 'justify' ? al : al === 'end' ? 'right' : 'left';
            const s = getSelection(); let n = s.rangeCount ? s.anchorNode : null; if (n && n.nodeType === 3) n = n.parentNode;
            let ff = '', fs = 0;
            for (let x = n; x && x !== ed && ed.contains(x); x = x.parentNode) {
              if (!ff && x.style && x.style.fontFamily) ff = x.style.fontFamily; if (!ff && x.nodeName === 'FONT' && x.getAttribute('face')) ff = x.getAttribute('face');
              if (!fs && x.style && x.style.fontSize) fs = parseInt(x.style.fontSize, 10) || 0;
            }
            if (famKey(ff) === NOFONT) ff = '';
            post({t:'state', b:q('bold'), i:q('italic'), u:q('underline'), s:q('strikeThrough'), ul:q('insertUnorderedList'), ol:q('insertOrderedList'), bq:!!closest('blockquote'), a:!!closest('a'),
              al, sub:q('subscript'), sup:q('superscript'), code:!!closest('code') && !closest('pre'), pre:!!closest('pre'), tbl:!!closest('td,th'), li:!!closest('li'), ff, fs}); }); }

          // ── the text's HTML for ComposeHtml.Normalize (docs/dev/COMPOSE-HTML.md): no caret markers, and
          // no font, size or colour equal to the editor's own (Chrome copies those inline when text moves).
          function famKey(f){ return String(f || '').replace(/["']/g, '').replace(/\s*,\s*/g, ',').trim().toLowerCase(); }
          function cleanHtml(){
            fixFonts();
            const c = ed.cloneNode(true);
            const w = document.createTreeWalker(c, NodeFilter.SHOW_TEXT); const texts = []; while (w.nextNode()) texts.push(w.currentNode);
            texts.forEach(t => { if (t.data.indexOf(ZW) >= 0) { t.data = t.data.replace(/\u200B/g, ''); if (!t.data) t.remove(); } });
            const base = getComputedStyle(ed);
            c.querySelectorAll('[style]').forEach(e => {
              if (e.style.fontFamily && famKey(e.style.fontFamily) === famKey(base.fontFamily)) e.style.fontFamily = '';
              if (e.style.fontSize && e.style.fontSize === base.fontSize) e.style.fontSize = '';
              if (e.style.color && e.style.color === base.color) e.style.color = '';
            });
            return c.innerHTML;
          }

          // ── fonts, sizes, colours: execCommand (undo works), then the markup made canonical in place
          const SENT = '#010203', SENT_RGB = 'rgb(1, 2, 3)', NOFONT = 'postern-default';
          function strip(el, prop){ el.querySelectorAll('*').forEach(d => {
            if (d.style && d.style[prop]) d.style[prop] = '';
            if (d.nodeName === 'FONT') { if (prop === 'fontSize') d.removeAttribute('size'); if (prop === 'color') d.removeAttribute('color'); if (prop === 'fontFamily') d.removeAttribute('face'); }
            if (d.getAttribute && d.getAttribute('style') === '') d.removeAttribute('style'); }); }
          function fixFonts(){
            const px = { '1': 10, '2': 12, '4': 18, '5': 24, '6': 32, '7': 48 };
            ed.querySelectorAll('font[size]').forEach(f => { const v = px[f.getAttribute('size')]; f.removeAttribute('size'); strip(f, 'fontSize'); if (v) f.style.fontSize = v + 'px'; });
            ed.querySelectorAll('font[face]').forEach(f => { if (f.getAttribute('face') === NOFONT) { f.removeAttribute('face'); strip(f, 'fontFamily'); } });
            ed.querySelectorAll('font[color]').forEach(f => { if (f.getAttribute('color').toLowerCase() === SENT) { f.removeAttribute('color'); strip(f, 'color'); } });
            ed.querySelectorAll('[style]').forEach(e => {
              if (e.style.backgroundColor === SENT_RGB) { e.style.backgroundColor = ''; strip(e, 'backgroundColor'); }
              if (e.style.color === SENT_RGB) { e.style.color = ''; strip(e, 'color'); }
              if (famKey(e.style.fontFamily) === NOFONT) { e.style.fontFamily = ''; strip(e, 'fontFamily'); }
              if (!e.getAttribute('style')) e.removeAttribute('style');
            });
          }
          function fontCmd(cmd, val){ restoreSel(); document.execCommand('styleWithCSS', false, false); document.execCommand(cmd, false, val); fixFonts(); saveSel(); notify(); queueState(); }
          function setColor(c){ fontCmd('foreColor', c || SENT); }
          function setFont(f){ fontCmd('fontName', f || NOFONT); }
          function setSize(px){ fontCmd('fontSize', px === 12 ? '2' : px === 18 ? '4' : px === 24 ? '5' : '3'); }
          function setHighlight(c){ restoreSel(); document.execCommand('styleWithCSS', false, true); document.execCommand('hiliteColor', false, c || SENT); document.execCommand('styleWithCSS', false, false); fixFonts(); saveSel(); notify(); queueState(); }
          function setComposeFont(f, px){ ed.style.fontFamily = f || ''; ed.style.fontSize = px ? px + 'px' : ''; }

          // ── edits made in the DOM directly (indent, tables) that Ctrl+Z still undoes: the change is
          // made, then the top-level blocks it touched are put back as they were and replaced again
          // through execCommand, which is what the browser's own undo records. Blocks before and
          // after the change stay the same nodes, so earlier typing still undoes.
          function topHtml(n){ return n.nodeType === 1 ? n.outerHTML : n.nodeType === 3 ? esc(n.data) : ''; }
          function pathOf(n){ const p = []; while (n && n !== ed) { p.unshift(Array.prototype.indexOf.call(n.parentNode.childNodes, n)); n = n.parentNode; } return n === ed ? p : null; }
          function nodeAt(p){ let n = ed; for (const i of p) { n = n.childNodes[i]; if (!n) return null; } return n; }
          function selPaths(){ const s = getSelection(); if (!s.rangeCount || !ed.contains(s.anchorNode) || !ed.contains(s.focusNode)) return null;
            return { a: pathOf(s.anchorNode), ao: s.anchorOffset, f: pathOf(s.focusNode), fo: s.focusOffset }; }
          function setSelPaths(x){ if (!x || !x.a || !x.f) return; const a = nodeAt(x.a), f = nodeAt(x.f); if (!a || !f) return;
            const len = n => n.nodeType === 3 ? n.data.length : n.childNodes.length;
            try { getSelection().setBaseAndExtent(a, Math.min(x.ao, len(a)), f, Math.min(x.fo, len(f))); } catch (e) { } }
          function undoable(change){
            restoreSel();
            const before = Array.from(ed.childNodes).map(topHtml);
            change();
            const after = Array.from(ed.childNodes).map(topHtml);
            let p = 0; while (p < before.length && p < after.length && before[p] === after[p]) p++;
            let q = 0; while (q < before.length - p && q < after.length - p && before[before.length - 1 - q] === after[after.length - 1 - q]) q++;
            const midBefore = before.slice(p, before.length - q), midAfter = after.slice(p, after.length - q);
            if (!midBefore.length && !midAfter.length) return;
            const sel = selPaths();
            try {
              const live = Array.from(ed.childNodes).slice(p, ed.childNodes.length - q);
              const tpl = document.createElement('template'); tpl.innerHTML = midBefore.join('');
              const ref = live.length ? live[live.length - 1].nextSibling : ed.childNodes[p] || null;
              live.forEach(n => n.remove());
              Array.from(tpl.content.childNodes).forEach(n => ed.insertBefore(n, ref));
              const r = document.createRange();
              if (midBefore.length) { r.setStartBefore(ed.childNodes[p]); r.setEndAfter(ed.childNodes[p + midBefore.length - 1]); }
              else { r.setStart(ed, p); r.collapse(true); }
              const s = getSelection(); s.removeAllRanges(); s.addRange(r);
              if (midAfter.length) document.execCommand('insertHTML', false, midAfter.join('')); else document.execCommand('delete');
              setSelPaths(sel);
            } catch (e) { }
            saveSel(); notify(); queueState();
          }

          // ── paragraphs in the selection: alignment and indent
          const LEAF = /^(P|DIV|H[1-6]|TD|TH)$/;
          function leafBlocks(match){
            const s = getSelection(); if (!s.rangeCount) return [];
            const r = s.getRangeAt(0);
            const pick = n => { if (n && n.nodeType === 3) n = n.parentNode; while (n && n !== ed) { if (n.nodeType === 1 && match.test(n.nodeName)) return n; n = n.parentNode; } return null; };
            if (r.collapsed) { const b = pick(r.startContainer); return b ? [b] : []; }
            const all = Array.from(ed.querySelectorAll('*')).filter(e => match.test(e.nodeName) && r.intersectsNode(e));
            return all.filter(e => !all.some(o => o !== e && e.contains(o)));
          }
          function ensureBlock(){ if (!leafBlocks(LEAF).length && !closest('li,pre')) document.execCommand('formatBlock', false, 'p'); }
          function tidy(el){ if (el.getAttribute('style') === '') el.removeAttribute('style'); }
          function setAlign(a){
            restoreSel(); ensureBlock();
            const bs = leafBlocks(LEAF); if (!bs.length) return;
            const cur = b => { const t = getComputedStyle(b).textAlign; return t === 'start' || t === 'left' || t === '-webkit-left' ? 'left' : t === 'end' ? 'right' : t; };
            const to = a !== 'left' && bs.every(b => cur(b) === a) ? 'left' : a;
            bs.forEach(b => { b.style.textAlign = to === 'left' ? '' : to; tidy(b); });
            saveSel(); notify(); queueState();
          }
          function points(){ const s = getSelection(); return s.rangeCount ? [s.anchorNode, s.anchorOffset, s.focusNode, s.focusOffset] : null; }
          function setPoints(p){ if (!p) return; try { getSelection().setBaseAndExtent(p[0], p[1], p[2], p[3]); } catch (x) { } }
          const isList = n => n && n.nodeType === 1 && (n.nodeName === 'UL' || n.nodeName === 'OL');
          function selectedItems(){
            const s = getSelection(); if (!s.rangeCount) return [];
            const r = s.getRangeAt(0);
            if (r.collapsed) { const li = closest('li'); return li ? [li] : []; }
            const own = li => Array.from(li.childNodes).some(c => !isList(c) && r.intersectsNode(c));
            const all = Array.from(ed.querySelectorAll('li')).filter(own);
            return all.filter(li => !all.some(o => o !== li && o.contains(li)));
          }
          function sinkItem(li){
            const prev = li.previousElementSibling; if (!prev || prev.nodeName !== 'LI') return;
            let sub = prev.lastElementChild;
            if (!isList(sub)) { sub = document.createElement(li.parentNode.nodeName); prev.appendChild(sub); }
            sub.appendChild(li);
          }
          function liftItem(li){
            const list = li.parentNode; if (!isList(list)) return;
            const outer = list.parentNode, rest = [];
            for (let n = li.nextSibling; n; n = n.nextSibling) rest.push(n);
            if (outer && outer.nodeName === 'LI') {
              if (rest.length) { const sub = document.createElement(list.nodeName); rest.forEach(n => sub.appendChild(n)); li.appendChild(sub); }
              outer.after(li);
              if (!list.querySelector('li')) list.remove();
              return;
            }
            // Out of the list: the item becomes a paragraph, the list goes on after it.
            const p = document.createElement('p'), subs = [];
            Array.from(li.childNodes).forEach(c => { if (isList(c)) subs.push(c); else p.appendChild(c); });
            if (!p.firstChild) p.appendChild(document.createElement('br'));
            const after = [p, ...subs];
            if (rest.length) { const tail = document.createElement(list.nodeName); rest.forEach(n => tail.appendChild(n)); after.push(tail); }
            list.after(...after);
            li.remove();
            if (!list.querySelector('li')) list.remove();
          }
          function indent(out){ undoable(() => indentNow(out)); }
          function indentNow(out){
            restoreSel();
            const items = selectedItems(), keep = points();
            if (items.length) {
              if (out) items.slice().reverse().forEach(liftItem); else items.forEach(sinkItem);
            } else {
              ensureBlock();
              leafBlocks(/^(P|DIV|H[1-6])$/).forEach(b => { const n = Math.max(0, Math.min(320, (parseInt(b.style.marginLeft, 10) || 0) + (out ? -40 : 40))); b.style.marginLeft = n ? n + 'px' : ''; tidy(b); });
            }
            setPoints(keep); saveSel(); notify(); queueState();
          }

          // ── code, rule, sub/superscript
          function caretIn(el, end){ if (!el) return; const r = document.createRange(); r.selectNodeContents(el); r.collapse(!end); const s = getSelection(); s.removeAllRanges(); s.addRange(r); saveSel(); }
          function toggleCode(){
            restoreSel();
            const c = closest('code');
            if (c && !closest('pre')) unwrap(c);
            else {
              const s = getSelection(); if (!s.rangeCount) return;
              const t = s.toString();
              if (t.indexOf('\n') >= 0) { toggleCodeBlock(); return; }
              if (t) document.execCommand('insertHTML', false, '<code>' + esc(t) + '</code>' + ZW);
              else { const r = s.getRangeAt(0), code = document.createElement('code'), txt = document.createTextNode(ZW); code.appendChild(txt); r.insertNode(code); const q = document.createRange(); q.setStart(txt, 1); q.collapse(true); s.removeAllRanges(); s.addRange(q); }
            }
            saveSel(); notify(); queueState();
          }
          function toggleCodeBlock(){ restoreSel(); if (closest('pre')) document.execCommand('formatBlock', false, 'p'); else codeBlock(''); saveSel(); notify(); queueState(); }
          function insertRule(){ restoreSel(); document.execCommand('insertHorizontalRule'); saveSel(); notify(); queueState(); }

          // ── tables
          function newCell(tag){ const d = document.createElement(tag || 'td'); d.appendChild(document.createElement('br')); return d; }
          function insertTable(rows, cols){ undoable(() => insertTableNow(rows, cols)); }
          function insertTableNow(rows, cols){
            // Own DOM code: Chromium's insertHTML turns a table into paragraphs.
            restoreSel();
            const t = document.createElement('table'), body = document.createElement('tbody'); t.appendChild(body);
            for (let i = 0; i < rows; i++) { const tr = document.createElement('tr'); for (let j = 0; j < cols; j++) tr.appendChild(newCell('td')); body.appendChild(tr); }
            let b = closest('p,h1,h2,h3,h4,h5,h6,div');
            if (!b || b.closest('li,td,th,table')) { const s = getSelection(); let n = s.rangeCount ? s.anchorNode : null; while (n && n.parentNode !== ed) n = n.parentNode; b = n && n.nodeType === 1 ? n : null; }
            if (!b) ed.appendChild(t);
            else if (b.nodeName === 'P' && !b.textContent.trim() && !b.querySelector('img')) b.replaceWith(t);
            else b.after(t);
            if (!t.nextElementSibling) { const p = document.createElement('p'); p.appendChild(document.createElement('br')); t.after(p); }
            caretIn(t.querySelector('td'));
            notify(); queueState();
          }
          function dropTable(t){ const p = document.createElement('p'); p.appendChild(document.createElement('br')); t.replaceWith(p); caretIn(p); }
          function tableOp(op){ undoable(() => tableOpNow(op)); }
          function tableOpNow(op){
            restoreSel();
            const c = closest('td,th'); if (!c) return;
            const tr = c.parentNode, t = c.closest('table'), idx = Array.from(tr.children).indexOf(c);
            const rows = Array.from(t.querySelectorAll('tr')).filter(r => r.closest('table') === t);
            if (op === 'rowAbove' || op === 'rowBelow') {
              const nr = document.createElement('tr');
              Array.from(tr.children).forEach(x => { const n = newCell('td'); if (x.colSpan > 1) n.colSpan = x.colSpan; nr.appendChild(n); });
              if (op === 'rowAbove') tr.before(nr); else tr.after(nr);
              caretIn(nr.children[Math.min(idx, nr.children.length - 1)]);
            } else if (op === 'colLeft' || op === 'colRight') {
              rows.forEach(r => { const ref = r.children[idx], n = newCell(ref ? ref.nodeName.toLowerCase() : 'td'); if (!ref) r.appendChild(n); else if (op === 'colLeft') ref.before(n); else ref.after(n); });
              caretIn(tr.children[op === 'colLeft' ? idx : idx + 1]);
            } else if (op === 'delRow') {
              const next = tr.nextElementSibling || tr.previousElementSibling;
              tr.remove();
              if (!t.querySelector('td,th')) dropTable(t); else if (next) caretIn(next.children[Math.min(idx, next.children.length - 1)]);
            } else if (op === 'delCol') {
              rows.forEach(r => { const x = r.children[idx]; if (x) x.remove(); if (!r.children.length) r.remove(); });
              if (!t.querySelector('td,th')) dropTable(t); else if (tr.isConnected) caretIn(tr.children[Math.min(idx, tr.children.length - 1)]);
            } else if (op === 'delTable') dropTable(t);
            notify(); queueState();
          }

          // ── picture size (the context menu, COMPOSE-HTML.md §3)
          let ctxImg = null;
          document.addEventListener('contextmenu', e => { const t = e.target; ctxImg = t && t.nodeName === 'IMG' && ed.contains(t) ? t : null; });
          function ctxImgWidth(){ return ctxImg && ctxImg.isConnected ? (ctxImg.getAttribute('width') || '0') : '-1'; }
          function setImgWidth(w){ if (!ctxImg || !ctxImg.isConnected) return; if (w > 0) ctxImg.setAttribute('width', String(w)); else ctxImg.removeAttribute('width'); ctxImg.removeAttribute('height'); notify(); }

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
              if (ed.querySelector('font[size],font[face="' + NOFONT + '"],font[color="' + SENT + '"]')) fixFonts();
            } finally { ruling = false; }
            findHit();
            notify(); queueState();
          });
          document.addEventListener('keydown', e => {
            const mod = e.ctrlKey || e.metaKey, k = e.key.toLowerCase();
            const cmd = c => { e.preventDefault(); e.stopPropagation(); post({t:'cmd', c}); };
            if (mod && k === 'enter') return cmd(e.shiftKey ? 'sendArchive' : 'send');
            // Backspace on an empty quoted line takes the quote off.
            if (k === 'backspace' && !mod && !e.altKey && e.target === ed && caretRange()) {
              const q = closest('blockquote'), line = closest('blockquote p,blockquote div') || q;
              if (q && blank(line) && blank(q)) { e.preventDefault(); toggleQuote(); return; }
            }
            if (sendOnEnter && k === 'enter' && !mod && !e.shiftKey && !e.altKey && e.target === ed) return cmd('send');
            if (hit && e.target === ed && (k === 'tab' || k === 'enter') && !mod && !e.altKey) { e.preventDefault(); e.stopPropagation(); applyHit(); return; }
            if (k === 'escape') { if (hit) { clearHit(); } return cmd('escape'); }
            if (k === 'tab' && !mod && !e.altKey && e.target === ed && closest('li')) { e.preventDefault(); e.stopPropagation(); indent(e.shiftKey); return; }
            if (mod && !e.altKey && e.target === ed) {
              const al = { l: 'left', e: 'center', r: 'right', j: 'justify' }[k];
              if (al && !e.shiftKey) { e.preventDefault(); e.stopPropagation(); setAlign(al); return; }
              if (k === 'm') { e.preventDefault(); e.stopPropagation(); indent(e.shiftKey); return; }
              if (k === '\\') { e.preventDefault(); e.stopPropagation(); clearFormat(); return; }
              if (k === ',' && !e.shiftKey) { e.preventDefault(); exec('subscript'); return; }
              if (k === '.' && !e.shiftKey) { e.preventDefault(); exec('superscript'); return; }
            }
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
