using System.Text.Json;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.Web.WebView2.Core;
using Postern.App.Services;
using Postern.Core.Localization;

namespace Postern.App.Views.Settings;

/// <summary>
/// The rich text editor for signatures and templates (web: RichEditors.tsx, on the compose
/// editor): a format bar (bold, italic, underline, link, lists, clear formatting) over a
/// contenteditable page in WebView2. Takes no attachments: a picture file pasted or dropped is
/// refused with the web's sentence; a picture copied from a web page keeps its address.
/// </summary>
public sealed class HtmlEditor : UserControl
{
    private static string FilesRefused => Loc.Get("HtmlEditor_FilesRefused");
    private static Task<CoreWebView2Environment>? _environment;

    private readonly WebView2 _web = new() { MinHeight = 160 };
    private readonly SettingsContext _ctx;
    private readonly string _placeholder;
    private string _html;
    private bool _ready;

    public HtmlEditor(SettingsContext ctx, string html, string placeholder, double height = 200, string? id = null)
    {
        _ctx = ctx;
        _html = html;
        _placeholder = placeholder;
        _web.Height = height;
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

        var frame = new Border
        {
            BorderBrush = SettingsUi.Res("ControlStrokeColorDefaultBrush"),
            BorderThickness = new Thickness(1),
            CornerRadius = new CornerRadius(4),
            Child = _web,
        };
        Content = SettingsUi.VStack(4, bar, frame);
        Loaded += async (_, _) => await InitAsync();
        ActualThemeChanged += (_, _) =>
        {
            if (_ready) Exec($"setDark({(ActualTheme == ElementTheme.Dark ? "true" : "false")})", notify: false);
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
        return html is "<p></p>" or "<br>" or "<p><br></p>" ? "" : html;
    }

    /// <summary>Types text where the caret was (the template editor's "Insert placeholder").</summary>
    public void InsertText(string text) => Exec($"restoreSel();document.execCommand('insertText', false, {JsonSerializer.Serialize(text)})");

    public void SetHtml(string html)
    {
        _html = html;
        if (_ready) Exec($"setHtml({JsonSerializer.Serialize(html)})", notify: false);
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
            core.WebMessageReceived += (_, e) =>
            {
                var msg = e.TryGetWebMessageAsString();
                if (msg == "changed") Changed?.Invoke();
                else if (msg == "files") _ctx.Toast(FilesRefused);
                else if (msg == "ready") _ready = true;
            };
            var dark = ActualTheme == ElementTheme.Dark;
            _web.DefaultBackgroundColor = dark ? Windows.UI.Color.FromArgb(255, 0x2b, 0x2b, 0x2b) : Microsoft.UI.Colors.White;
            var ready = new TaskCompletionSource();
            core.NavigationCompleted += (_, _) => ready.TrySetResult();
            core.NavigateToString(Page(_html, _placeholder, dark));
            await ready.Task;
            _ready = true;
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

    private static string Page(string html, string placeholder, bool dark) => $$"""
        <!doctype html><html><head><meta charset="utf-8">
        <meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src https: http: data:; style-src 'unsafe-inline'; script-src 'unsafe-inline'">
        <style>
          html,body{margin:0;height:100%;font:14px/1.5 "Segoe UI Variable Text","Segoe UI",sans-serif}
          body{background:#fff;color:#1b1b1b}
          body.dark{background:#2b2b2b;color:#f3f3f3}
          #ed{min-height:100%;box-sizing:border-box;padding:10px 12px;outline:none}
          #ed:empty:before{content:attr(data-placeholder);color:#8a8a8a}
          a{color:#2f5fe8} body.dark a{color:#8fabff}
          img{max-width:100%}
          p{margin:0 0 .4em}
        </style></head>
        <body class="{{(dark ? "dark" : "")}}"><div id="ed" contenteditable="true" spellcheck="true" data-placeholder="{{System.Net.WebUtility.HtmlEncode(placeholder)}}"></div>
        <script>
          const ed = document.getElementById('ed');
          ed.innerHTML = {{JsonSerializer.Serialize(html)}};
          let sel = null;
          function notify(){ window.chrome.webview.postMessage('changed'); }
          function getHtml(){ return ed.innerHTML.trim(); }
          function setHtml(h){ ed.innerHTML = h; }
          function setDark(d){ document.body.classList.toggle('dark', d); }
          function restoreSel(){ ed.focus(); if (sel) { const s = getSelection(); s.removeAllRanges(); s.addRange(sel); } }
          document.addEventListener('selectionchange', () => { const s = getSelection(); if (s.rangeCount && ed.contains(s.anchorNode)) sel = s.getRangeAt(0).cloneRange(); });
          ed.addEventListener('input', notify);
          function refuse(e, data){ if (data && data.files && data.files.length && !Array.from(data.types).includes('text/html')) { e.preventDefault(); window.chrome.webview.postMessage('files'); } }
          ed.addEventListener('paste', e => refuse(e, e.clipboardData));
          document.addEventListener('drop', e => refuse(e, e.dataTransfer));
          document.addEventListener('dragover', e => { if (e.dataTransfer && Array.from(e.dataTransfer.types).includes('Files')) e.preventDefault(); });
          document.addEventListener('click', e => { if (e.target.closest('a')) e.preventDefault(); });
        </script></body></html>
        """;
}
