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

namespace Postern.App.Views;

/// <summary>
/// A whole conversation in its own window ("Open in a new window", "Print…"): every message with a
/// clean header (from, to, cc, date, attachments) and its body, in one WebView2 that is locked down
/// exactly like the reading pane (scripts off, strict CSP, only the engine's image proxy and
/// attachment links load, links open in the browser) and follows the same picture policy: pictures
/// from the internet stay hidden until "Show images". With print, the print dialog opens once the
/// conversation is on screen; the print layout drops the window's colours and card shadows.
/// AutomationIds: ConversationBody, ConversationPrint, ConversationImages, ConversationTitle.
/// </summary>
public sealed class ConversationWindow : Window
{
    public static void Open(AppSession s, string threadId, bool print)
    {
        Log.Info($"conversation window: {threadId} print={print}");
        if (s.Api is null) return;
        var w = new ConversationWindow(s, threadId, print);
        w.Activate();
    }

    private readonly AppSession _s;
    private readonly string _threadId;
    private bool _print;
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

    private ConversationWindow(AppSession s, string threadId, bool print)
    {
        _s = s;
        _threadId = threadId;
        _print = print;
        Title = Loc.Format("Conversation_WindowTitle", Loc.Get("Conversation_Name"));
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
        _title.Text = Loc.Get("Conversation_Name");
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
        ToolTipService.SetToolTip(printButton, Loc.Get("Conversation_PrintTip"));
        printButton.Click += (_, _) => Print();
        Grid.SetColumn(printButton, 2);
        bar.Children.Add(printButton);
        _root.Children.Add(bar);

        var show = new Button { Content = Loc.Get("Conversation_ShowImages") };
        AutomationProperties.SetAutomationId(show, "ConversationImages");
        show.Click += async (_, _) =>
        {
            _images.IsOpen = false;
            await LoadAsync("load");
        };
        _images.ActionButton = show;
        Grid.SetRow(_images, 1);
        _root.Children.Add(_images);

        var card = new Grid { Margin = new Thickness(12, 0, 12, 12), CornerRadius = new CornerRadius(8), BorderThickness = new Thickness(1) };
        card.Background = SettingsUi.Res("LayerFillColorDefaultBrush");
        card.BorderBrush = SettingsUi.Res("CardStrokeColorDefaultBrush");
        AutomationProperties.SetAutomationId(_web, "ConversationBody");
        AutomationProperties.SetName(_web, Loc.Get("Conversation_Name"));
        _web.DefaultBackgroundColor = Microsoft.UI.Colors.Transparent;
        card.Children.Add(_web);
        card.Children.Add(_message);
        card.Children.Add(_busy);
        Grid.SetRow(card, 2);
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
                if (MailDocument.IsExternalLink(e.Uri)) _ = Windows.System.Launcher.LaunchUriAsync(new Uri(e.Uri));
            };
            core.NewWindowRequested += (sender, e) =>
            {
                e.Handled = true;
                if (MailDocument.IsExternalLink(e.Uri)) _ = Windows.System.Launcher.LaunchUriAsync(new Uri(e.Uri));
            };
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

    private async Task LoadAsync(string? remote)
    {
        if (_s.Api is not { } api) return;
        try
        {
            var detail = await api.GetThreadAsync(_threadId);
            var subject = string.IsNullOrWhiteSpace(detail.Thread.Subject) ? Loc.Get("Conversation_NoSubject") : detail.Thread.Subject;
            _title.Text = subject;
            Title = Loc.Format("Conversation_WindowTitle", subject);
            var messages = detail.Messages.Where(m => !m.IsDraft).ToList();
            if (messages.Count == 0) messages = detail.Messages;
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
            _images.IsOpen = remote is null && bodies.Any(b => b?.RemoteContent == "blocked");
            var parts = messages.Select((m, i) => new MailDocument.ConversationPart(
                Format(m.From),
                m.To.Count > 0 ? string.Join(", ", m.To.Select(Format)) : null,
                m.Cc.Count > 0 ? string.Join(", ", m.Cc.Select(Format)) : null,
                Ui.LongDate(m.Date),
                bodies[i],
                m.Attachments.Where(a => !a.Inline).Select(a => a.Filename).ToList())).ToList();
            var dark = _root.ActualTheme == ElementTheme.Dark;
            var doc = MailDocument.BuildConversation(subject, parts, api.BaseUrl, dark);
            if (doc is null)
            {
                ShowMessage(Loc.Get("Conversation_TooLarge"));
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
            ShowMessage(Loc.Format("Conversation_OpenFailed", e.Message));
        }
    }

    private static string Format(Address a) => string.IsNullOrWhiteSpace(a.Name) ? a.Email : $"{a.Name} <{a.Email}>";
}
