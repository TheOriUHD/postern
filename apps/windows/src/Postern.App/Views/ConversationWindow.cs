using System.Runtime.InteropServices;
using Microsoft.UI.Windowing;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media;
using Microsoft.Web.WebView2.Core;
using Postern.App.Services;
using Postern.App.Views.Settings;
using Postern.Core.Api;
using Postern.Core.Models;
using Postern.Core.Rendering;
using Windows.Graphics;
using Postern.Core.Localization;
using Postern.Core.Settings;

namespace Postern.App.Views;

/// <summary>
/// A whole conversation in its own window ("Open in a new window", "Print…"): every message with a
/// clean header (from, to, cc, date, attachments) and its body, in one WebView2 that is locked down
/// exactly like the reading pane (scripts off, strict CSP, only the engine's image proxy and
/// attachment links load, links open in the browser) and follows the same picture policy: pictures
/// from the internet stay hidden until "Show images". With print, the print dialog opens once the
/// conversation is on screen; the print layout drops the window's colours and card shadows.
/// The same window shows one message ("Print message", "Save as PDF") and an attached message
/// (an .eml or message/rfc822 attachment, "Open"), with that message's own attachments, which can be
/// opened and saved, and attached messages inside it opened in turn.
/// AutomationIds: ConversationBody, ConversationPrint, ConversationPdf, ConversationImages, ConversationTitle, ConversationAttachments.
/// </summary>
public sealed class ConversationWindow : Window
{
    /// <summary>What a window shows, loaded with the given picture policy (null: the user's default, "load").</summary>
    private sealed record Loaded(string Subject, List<MailDocument.ConversationPart> Parts, bool Blocked, string Html, MessageSignature? Signature = null, List<Attachment>? Attachments = null, Message? Risky = null);

    public static void Open(AppSession s, string threadId, bool print)
    {
        Log.Info($"conversation window: {threadId} print={print}");
        if (s.Api is null) return;
        var w = new ConversationWindow(s, Loc.Get("Conversation_Name"), remote => LoadThreadAsync(s, threadId, remote), print, null, thread: true);
        w.Activate();
    }

    /// <summary>One message of a conversation, to print (the print dialog opens) or to save as PDF into <paramref name="pdfPath"/>.</summary>
    public static void OpenMessage(AppSession s, Message m, bool print, string? pdfPath = null)
    {
        Log.Info($"message window: print={print} pdf={pdfPath is not null}");
        if (s.Api is null) return;
        var w = new ConversationWindow(s, Loc.Get("Conversation_MessageName"), remote => LoadMessageAsync(s, m, remote), print, pdfPath, thread: false);
        w.Activate();
    }

    /// <summary>An attached message (.eml or message/rfc822) as a message of its own.</summary>
    public static void OpenAttached(AppSession s, Attachment a)
    {
        Log.Info("message window: attached message");
        if (s.Api is null) return;
        var w = new ConversationWindow(s, Loc.Get("Conversation_MessageName"), remote => LoadAttachedAsync(s, a, remote), false, null, thread: false);
        w.Activate();
    }

    private readonly AppSession _s;
    private readonly Func<string?, Task<Loaded>> _load;
    private readonly bool _thread;
    private bool _print;
    private string? _pdfPath;
    private Dictionary<string, LinkInfo> _links = [];
    private readonly StackPanel _extras = new() { Orientation = Orientation.Horizontal, Spacing = 8, VerticalAlignment = VerticalAlignment.Center };
    private readonly ScrollViewer _attachments = new() { HorizontalScrollBarVisibility = ScrollBarVisibility.Auto, VerticalScrollBarVisibility = ScrollBarVisibility.Disabled, Margin = new Thickness(12, 0, 12, 8), Visibility = Visibility.Collapsed };
    private readonly Border _hover;
    private readonly TextBlock _hoverText;
    /// <summary>A message here looks fake ("scamCheck"): said at the top, and its links ask first.</summary>
    private readonly InfoBar _risk = new() { IsOpen = false, IsClosable = false, Margin = new Thickness(12, 0, 12, 8) };
    private bool _confirmLinks;
    private readonly InfoBar _note = new() { IsOpen = false, IsClosable = true, Margin = new Thickness(12, 0, 12, 8) };
    private readonly Grid _root = new();
    private readonly TextBlock _title = new() { VerticalAlignment = VerticalAlignment.Center, TextTrimming = TextTrimming.CharacterEllipsis };
    private readonly WebView2 _web = new();
    private readonly InfoBar _images = new() { IsOpen = false, IsClosable = true, Severity = InfoBarSeverity.Informational, Margin = new Thickness(12, 0, 12, 8), Title = Loc.Get("Conversation_ImagesHiddenTitle"), Message = Loc.Get("Conversation_ImagesHiddenDetail") };
    private readonly ProgressRing _busy = new() { IsActive = true, Width = 28, Height = 28 };
    private readonly TextBlock _message = new() { Visibility = Visibility.Collapsed, Margin = new Thickness(24), TextWrapping = TextWrapping.Wrap };
    private bool _internal;
    private bool _ready;

    [DllImport("user32.dll")]
    private static extern uint GetDpiForWindow(nint hwnd);

    private static readonly List<ConversationWindow> OpenWindows = [];

    /// <summary>Signing out: no conversation of the old account stays on screen.</summary>
    public static void CloseAll()
    {
        foreach (var w in OpenWindows.ToList()) w.Close();
    }

    private ConversationWindow(AppSession s, string name, Func<string?, Task<Loaded>> load, bool print, string? pdfPath, bool thread)
    {
        OpenWindows.Add(this);
        Closed += (_, _) => OpenWindows.Remove(this);
        _s = s;
        _load = load;
        _thread = thread;
        _print = print;
        _pdfPath = pdfPath;
        (_hover, _hoverText) = ReadingWidgets.HoverBubble();
        Title = Loc.Format("Conversation_WindowTitle", name);
        SystemBackdrop = new MicaBackdrop();
        ExtendsContentIntoTitleBar = true;
        AppWindow.TitleBar.PreferredHeightOption = TitleBarHeightOption.Tall;
        try
        {
            AppWindow.SetIcon(Path.Combine(AppContext.BaseDirectory, "Assets", "Postern.ico"));
        }
        catch
        {
            // no icon in a bare build
        }
        var dpi = GetDpiForWindow(WinRT.Interop.WindowNative.GetWindowHandle(this));
        var scale = dpi > 0 ? dpi / 96.0 : 1;
        AppWindow.Resize(new SizeInt32((int)(900 * scale), (int)(760 * scale)));

        _root.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
        _root.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
        _root.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
        _root.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
        _root.RowDefinitions.Add(new RowDefinition { Height = new GridLength(1, GridUnitType.Star) });

        var bar = new Grid { Height = 48, Padding = new Thickness(16, 0, 0, 0), ColumnSpacing = 12 };
        bar.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        bar.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        bar.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        bar.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(150) }); // caption buttons
        var icon = new Image { Width = 16, Height = 16, VerticalAlignment = VerticalAlignment.Center };
        try
        {
            icon.Source = new Microsoft.UI.Xaml.Media.Imaging.BitmapImage(new Uri("ms-appx:///Assets/Postern-256.png"));
        }
        catch
        {
            // ignore
        }
        bar.Children.Add(icon);
        _title.Style = SettingsUi.StyleRes("CaptionTextBlockStyle");
        _title.Text = name;
        AutomationProperties.SetAutomationId(_title, "ConversationTitle");
        Grid.SetColumn(_title, 1);
        bar.Children.Add(_title);
        var printButton = new Button
        {
            Content = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 8, Children = { new FontIcon { Glyph = "", FontSize = 14 }, new TextBlock { Text = Loc.Get("Conversation_Print") } } },
            Background = Ui.Transparent,
            BorderThickness = new Thickness(0),
            VerticalAlignment = VerticalAlignment.Center,
        };
        AutomationProperties.SetAutomationId(printButton, "ConversationPrint");
        ToolTipService.SetToolTip(printButton, Loc.Get(thread ? "Conversation_PrintTip" : "Conversation_PrintMessageTip"));
        printButton.Click += (_, _) => Print();
        var pdfButton = new Button
        {
            Content = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 8, Children = { new FontIcon { Glyph = "\uEA90", FontSize = 14 }, new TextBlock { Text = Loc.Get("Conversation_SavePdf") } } },
            Background = Ui.Transparent,
            BorderThickness = new Thickness(0),
            VerticalAlignment = VerticalAlignment.Center,
        };
        AutomationProperties.SetAutomationId(pdfButton, "ConversationPdf");
        pdfButton.Click += async (_, _) => await SavePdfAsync(null);
        _extras.Children.Add(pdfButton);
        _extras.Children.Add(printButton);
        Grid.SetColumn(_extras, 2);
        bar.Children.Add(_extras);
        _root.Children.Add(bar);

        var show = new Button { Content = Loc.Get("Conversation_ShowImages") };
        AutomationProperties.SetAutomationId(show, "ConversationImages");
        show.Click += async (_, _) =>
        {
            _images.IsOpen = false;
            await LoadAsync("load");
        };
        _images.ActionButton = show;
        var bars = new StackPanel();
        bars.Children.Add(_risk);
        bars.Children.Add(_images);
        Grid.SetRow(bars, 1);
        _root.Children.Add(bars);
        Grid.SetRow(_note, 2);
        _root.Children.Add(_note);
        AutomationProperties.SetAutomationId(_attachments, "ConversationAttachments");
        Grid.SetRow(_attachments, 3);
        _root.Children.Add(_attachments);

        var card = new Grid { Margin = new Thickness(12, 0, 12, 12), CornerRadius = new CornerRadius(8), BorderThickness = new Thickness(1) };
        card.Background = SettingsUi.Res("LayerFillColorDefaultBrush");
        card.BorderBrush = SettingsUi.Res("CardStrokeColorDefaultBrush");
        AutomationProperties.SetAutomationId(_web, "ConversationBody");
        AutomationProperties.SetName(_web, Loc.Get("Conversation_Name"));
        _web.DefaultBackgroundColor = Microsoft.UI.Colors.Transparent;
        card.Children.Add(_web);
        card.Children.Add(_message);
        card.Children.Add(_busy);
        card.Children.Add(_hover);
        Grid.SetRow(card, 4);
        _root.Children.Add(card);

        var printKey = new Microsoft.UI.Xaml.Input.KeyboardAccelerator { Key = Windows.System.VirtualKey.P, Modifiers = Windows.System.VirtualKeyModifiers.Control };
        printKey.Invoked += (_, e) =>
        {
            e.Handled = true;
            Print();
        };
        _root.KeyboardAccelerators.Add(printKey);
        var closeKey = new Microsoft.UI.Xaml.Input.KeyboardAccelerator { Key = Windows.System.VirtualKey.W, Modifiers = Windows.System.VirtualKeyModifiers.Control };
        closeKey.Invoked += (_, e) =>
        {
            e.Handled = true;
            Close();
        };
        _root.KeyboardAccelerators.Add(closeKey);
        // No "Ctrl+P" tooltip on everything the pointer rests on.
        _root.KeyboardAcceleratorPlacementMode = Microsoft.UI.Xaml.Input.KeyboardAcceleratorPlacementMode.Hidden;

        Content = _root;
        SetTitleBar(bar);
        AppTheme.Register(this);
        _root.ActualThemeChanged += (_, _) =>
        {
            card.Background = SettingsUi.Res("LayerFillColorDefaultBrush");
            card.BorderBrush = SettingsUi.Res("CardStrokeColorDefaultBrush");
            _ = LoadAsync(null);
        };
        _ = LoadAsync(null);
    }

    private async Task<bool> InitWebAsync()
    {
        if (_ready) return true;
        try
        {
            var env = await WebViewEnv.GetAsync();
            await _web.EnsureCoreWebView2Async(env);
            var core = _web.CoreWebView2;
            var st = core.Settings;
            st.IsScriptEnabled = false;
            st.AreDefaultScriptDialogsEnabled = false;
            st.IsWebMessageEnabled = false;
            st.AreDevToolsEnabled = false;
            st.AreHostObjectsAllowed = false;
            st.IsStatusBarEnabled = false;
            st.IsGeneralAutofillEnabled = false;
            st.IsPasswordAutosaveEnabled = false;
            st.AreBrowserAcceleratorKeysEnabled = false;
            st.IsSwipeNavigationEnabled = false;
            st.IsZoomControlEnabled = true;
            core.AddWebResourceRequestedFilter("*", CoreWebView2WebResourceContext.All);
            core.WebResourceRequested += (_, e) =>
            {
                if (e.ResourceContext == CoreWebView2WebResourceContext.Document) return;
                var engine = _s.Api?.BaseUrl;
                if (engine is null || !MailDocument.IsAllowedResource(e.Request.Uri, engine))
                    e.Response = env.CreateWebResourceResponse(null, 403, "Blocked", "");
            };
            core.NavigationStarting += (sender, e) =>
            {
                if (_internal)
                {
                    _internal = false;
                    return;
                }
                e.Cancel = true;
                _ = ReadingWidgets.OpenLinkAsync(_s, e.Uri, _links, _root.XamlRoot, _root.ActualTheme, _confirmLinks);
            };
            core.NewWindowRequested += (sender, e) =>
            {
                e.Handled = true;
                _ = ReadingWidgets.OpenLinkAsync(_s, e.Uri, _links, _root.XamlRoot, _root.ActualTheme, _confirmLinks);
            };
            // The status bar is off; its text (the link under the pointer) shows in our own bubble.
            core.StatusBarTextChanged += (sender, _) => ReadingWidgets.ShowHover(_hover, _hoverText, sender.StatusBarText, _links);
            core.DownloadStarting += (_, e) => e.Cancel = true;
            core.PermissionRequested += (_, e) => e.State = CoreWebView2PermissionState.Deny;
            core.ContextMenuRequested += (_, e) =>
            {
                var keep = new HashSet<string> { "copy", "selectAll", "copyLinkLocation", "copyImage", "copyImageLocation", "print" };
                for (var i = e.MenuItems.Count - 1; i >= 0; i--)
                    if (!keep.Contains(e.MenuItems[i].Name)) e.MenuItems.RemoveAt(i);
            };
            core.NavigationCompleted += (_, e) =>
            {
                _busy.IsActive = false;
                _busy.Visibility = Visibility.Collapsed;
                if (_print && e.IsSuccess)
                {
                    _print = false;
                    DispatcherQueue.TryEnqueue(Print);
                }
                if (_pdfPath is { } pdf && e.IsSuccess)
                {
                    _pdfPath = null;
                    DispatcherQueue.TryEnqueue(async () => await SavePdfAsync(pdf));
                }
            };
            _ready = true;
            return true;
        }
        catch (Exception e)
        {
            Log.Info("conversation window: WebView2 failed: " + e.Message);
            ShowMessage(Loc.Get("Conversation_WebView2Missing"));
            return false;
        }
    }

    private void Print()
    {
        if (!_ready || _web.CoreWebView2 is null) return;
        try
        {
            _web.CoreWebView2.ShowPrintUI(CoreWebView2PrintDialogKind.Browser);
        }
        catch (Exception e)
        {
            Log.Info("conversation window: print: " + e.Message);
        }
    }

    private void ShowMessage(string text)
    {
        _busy.Visibility = Visibility.Collapsed;
        _message.Text = text;
        _message.Visibility = Visibility.Visible;
        _web.Visibility = Visibility.Collapsed;
    }

    private async Task SavePdfAsync(string? path)
    {
        if (!_ready || _web.CoreWebView2 is null) return;
        try
        {
            path ??= await Services.Desktop.Pickers.SaveAsync(WinRT.Interop.WindowNative.GetWindowHandle(this), ReadingWidgets.SafeName(_title.Text), Loc.Get("Conversation_PdfType"), ".pdf");
            if (path is null) return;
            var settings = _web.CoreWebView2.Environment.CreatePrintSettings();
            settings.ShouldPrintBackgrounds = true;
            var ok = await _web.CoreWebView2.PrintToPdfAsync(path, settings);
            Log.Info("message window: pdf " + ok);
            ShowNote(ok ? Loc.Format("Conversation_PdfSaved", Path.GetFileName(path)) : Loc.Get("Conversation_PdfFailed"), !ok);
        }
        catch (Exception e)
        {
            Log.Info("message window: pdf: " + e.Message);
            ShowNote(Loc.Get("Conversation_PdfFailed") + " " + SettingsText.ErrorText(e), true);
        }
    }

    private void ShowNote(string text, bool error)
    {
        _note.Severity = error ? InfoBarSeverity.Error : InfoBarSeverity.Success;
        _note.Message = text;
        _note.IsOpen = true;
    }

    private async Task LoadAsync(string? remote)
    {
        if (_s.Api is not { } api) return;
        try
        {
            var loaded = await _load(remote);
            var subject = string.IsNullOrWhiteSpace(loaded.Subject) ? Loc.Get("Conversation_NoSubject") : loaded.Subject;
            _title.Text = subject;
            Title = Loc.Format("Conversation_WindowTitle", subject);
            _confirmLinks = loaded.Risky?.Risk == RiskLevel.Dangerous;
            _images.IsOpen = remote is null && loaded.Blocked && !_confirmLinks;
            _risk.IsOpen = loaded.Risky is not null;
            if (loaded.Risky is { } bad)
            {
                _risk.Severity = _confirmLinks ? InfoBarSeverity.Error : InfoBarSeverity.Warning;
                _risk.Title = Loc.Get(_confirmLinks ? "MailRisk_TitleDangerous" : "MailRisk_TitleSuspicious");
                _risk.Message = Loc.Get("MailRisk_SentFrom") + " " + bad.From.Email;
            }
            _links = LinkSafety.Index(loaded.Html);
            ShowSignature(loaded.Signature);
            ShowAttachments(loaded.Attachments ?? []);
            var dark = _root.ActualTheme == ElementTheme.Dark;
            var doc = MailDocument.BuildConversation(subject, loaded.Parts, api.BaseUrl, dark);
            if (doc is null)
            {
                ShowMessage(Loc.Get(_thread ? "Conversation_TooLarge" : "Conversation_MessageTooLarge"));
                return;
            }
            if (!await InitWebAsync()) return;
            _message.Visibility = Visibility.Collapsed;
            _web.Visibility = Visibility.Visible;
            _internal = true;
            _web.CoreWebView2.NavigateToString(doc);
        }
        catch (PosternApiException e)
        {
            Log.Info("conversation window: " + e.Message);
            ShowMessage(Loc.Format(_thread ? "Conversation_OpenFailed" : "Conversation_MessageOpenFailed", SettingsText.ErrorText(e)));
        }
    }

    private Button? _signature;

    private void ShowSignature(MessageSignature? sig)
    {
        if (_signature is not null) _extras.Children.Remove(_signature);
        _signature = sig is null ? null : ReadingWidgets.SignatureBadge(sig);
        if (_signature is not null) _extras.Children.Insert(0, _signature);
    }

    /// <summary>An attached message's own attachments: a click opens (an attached message opens in another window), right-click saves.</summary>
    private void ShowAttachments(List<Attachment> list)
    {
        var files = list.Where(a => !a.Inline).ToList();
        _attachments.Visibility = files.Count > 0 ? Visibility.Visible : Visibility.Collapsed;
        var row = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 8 };
        foreach (var a in files)
        {
            var item = new AttachmentItem(a);
            var b = new Button
            {
                Padding = new Thickness(10, 4, 10, 4),
                Content = new StackPanel
                {
                    Orientation = Orientation.Horizontal,
                    Spacing = 8,
                    Children =
                    {
                        new FontIcon { Glyph = a.IsMessage ? "\uE715" : item.Glyph, FontSize = 14, Foreground = item.TypeBrush },
                        new TextBlock { Text = item.Name, VerticalAlignment = VerticalAlignment.Center, MaxWidth = 240, TextTrimming = TextTrimming.CharacterEllipsis },
                        new TextBlock { Text = item.SizeText, VerticalAlignment = VerticalAlignment.Center, Style = SettingsUi.StyleRes("CaptionTextBlockStyle"), Foreground = SettingsUi.Res("TextFillColorSecondaryBrush") },
                    },
                },
            };
            AutomationProperties.SetName(b, item.AutomationName);
            ToolTipService.SetToolTip(b, item.Tooltip);
            b.Click += async (_, _) => await OpenAttachmentAsync(a);
            var menu = new MenuFlyout();
            var open = new MenuFlyoutItem { Text = Loc.Get("MailRead_AttachmentOpen") };
            open.Click += async (_, _) => await OpenAttachmentAsync(a);
            var save = new MenuFlyoutItem { Text = Loc.Get("MailRead_AttachmentSaveAs") };
            save.Click += async (_, _) => await SaveAttachmentAsync(a);
            menu.Items.Add(open);
            menu.Items.Add(save);
            b.ContextFlyout = menu;
            row.Children.Add(b);
        }
        _attachments.Content = row;
    }

    private async Task OpenAttachmentAsync(Attachment a)
    {
        if (a.IsMessage)
        {
            OpenAttached(_s, a);
            return;
        }
        if (_s.Api is not { } api) return;
        try
        {
            var dir = Path.Combine(AppPaths.AttachmentCache, ReadingWidgets.SafeName(a.Id, "attachment"));
            var path = Path.Combine(dir, ReadingWidgets.SafeName(a.Filename, "attachment"));
            if (!File.Exists(path))
            {
                Directory.CreateDirectory(dir);
                await using (var fs = File.Create(path + ".part"))
                    await api.DownloadAttachmentAsync(a.Id, fs);
                File.Move(path + ".part", path, true);
            }
            Postern.Core.Desktop.MarkOfTheWeb.Apply(path);
            var file = await Windows.Storage.StorageFile.GetFileFromPathAsync(path);
            if (!await Windows.System.Launcher.LaunchFileAsync(file)) ShowNote(Loc.Format("MailRead_OpenFailedWindows", a.Filename), true);
        }
        catch (Exception e) when (e is PosternApiException or IOException or UnauthorizedAccessException)
        {
            Log.Info("message window: attachment: " + e.Message);
            ShowNote(Loc.Format("MailRead_OpenAttachmentFailed", SettingsText.ErrorText(e)), true);
        }
    }

    private async Task SaveAttachmentAsync(Attachment a)
    {
        if (_s.Api is not { } api) return;
        try
        {
            var ext = Path.GetExtension(a.Filename);
            if (string.IsNullOrEmpty(ext)) ext = ".bin";
            var path = await Services.Desktop.Pickers.SaveAsync(WinRT.Interop.WindowNative.GetWindowHandle(this), Path.GetFileNameWithoutExtension(a.Filename), Loc.Format("MailRead_FileType", ext.TrimStart('.').ToUpperInvariant()), ext);
            if (path is null) return;
            await using (var fs = new FileStream(path, FileMode.Create, FileAccess.Write, FileShare.None))
                await api.DownloadAttachmentAsync(a.Id, fs);
            Postern.Core.Desktop.MarkOfTheWeb.Apply(path);
            ShowNote(Loc.Format("MailRead_SavedFile", Path.GetFileName(path)), false);
        }
        catch (Exception e)
        {
            Log.Info("message window: save: " + e.Message);
            ShowNote(Loc.Format("MailRead_SaveAttachmentFailed", SettingsText.ErrorText(e)), true);
        }
    }

    // ───────────────────────────────────────────── what each kind shows ──

    private static async Task<Loaded> LoadThreadAsync(AppSession s, string threadId, string? remote)
    {
        var api = s.Api!;
        var detail = await api.GetThreadAsync(threadId);
        var messages = detail.Messages.Where(m => !m.IsDraft).ToList();
        if (messages.Count == 0) messages = detail.Messages;
        var risky = Riskiest(s, messages);
        if (risky?.Risk == RiskLevel.Dangerous) remote = "block";
        var bodies = await Task.WhenAll(messages.Select(async m =>
        {
            try
            {
                return remote is null && detail.NewestBody is { } nb && nb.MessageId == m.Id ? nb : await api.GetMessageBodyAsync(m.Id, remote);
            }
            catch (PosternApiException e)
            {
                Log.Info("conversation window: body " + m.Id + ": " + e.Message);
                return null;
            }
        }));
        var parts = messages.Select((m, i) => Part(m, bodies[i])).ToList();
        return new Loaded(detail.Thread.Subject, parts, bodies.Any(b => b?.RemoteContent == "blocked"), string.Concat(bodies.Select(b => b?.Html)), Risky: risky);
    }

    private static Message? Riskiest(AppSession s, IEnumerable<Message> messages) => !s.Has("scamCheck") ? null
        : messages.Where(m => m.Risk is not null).OrderByDescending(m => m.Risk == RiskLevel.Dangerous).FirstOrDefault();

    private static MailDocument.ConversationPart Part(Message m, MessageBody? body) => new(
        Format(m.From),
        m.To.Count > 0 ? string.Join(", ", m.To.Select(Format)) : null,
        m.Cc.Count > 0 ? string.Join(", ", m.Cc.Select(Format)) : null,
        Ui.LongDate(m.Date),
        body,
        m.Attachments.Where(a => !a.Inline).Select(a => a.Filename).ToList());

    private static async Task<Loaded> LoadMessageAsync(AppSession s, Message m, string? remote)
    {
        var risky = Riskiest(s, [m]);
        if (risky?.Risk == RiskLevel.Dangerous) remote = "block";
        var body = await s.Api!.GetMessageBodyAsync(m.Id, remote);
        return new Loaded(m.Subject, [Part(m, body)], body.RemoteContent == "blocked", body.Html ?? "", body.Signature, Risky: risky);
    }

    private static async Task<Loaded> LoadAttachedAsync(AppSession s, Attachment a, string? remote)
    {
        var em = await s.Api!.GetEmbeddedMessageAsync(a.Id, remote);
        var date = DateTimeOffset.TryParse(em.Date, System.Globalization.CultureInfo.InvariantCulture, System.Globalization.DateTimeStyles.None, out var d) ? Ui.LongDate(d) : "";
        var files = em.Attachments.Where(x => !x.Inline).Select(x => x.AsAttachment()).ToList();
        var part = new MailDocument.ConversationPart(
            Format(em.From),
            em.To.Count > 0 ? string.Join(", ", em.To.Select(Format)) : null,
            em.Cc.Count > 0 ? string.Join(", ", em.Cc.Select(Format)) : null,
            date,
            em.AsBody(),
            files.Select(x => x.Filename).ToList());
        return new Loaded(em.Subject, [part], em.RemoteContent == "blocked", em.Html ?? "", em.Signature, files);
    }

    private static string Format(Address a) => string.IsNullOrWhiteSpace(a.Name) ? a.Email : $"{a.Name} <{a.Email}>";
}
