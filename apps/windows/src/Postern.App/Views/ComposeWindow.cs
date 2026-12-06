using System.Runtime.InteropServices;
using Microsoft.UI.Windowing;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Controls.Primitives;
using Microsoft.UI.Xaml.Input;
using Microsoft.UI.Xaml.Media;
using Postern.App.Services;
using Postern.App.Views.Compose;
using Postern.App.Views.Settings;
using Postern.Core.Compose;
using Postern.Core.Models;
using Windows.ApplicationModel.DataTransfer;
using Windows.Graphics;
using Windows.System;

namespace Postern.App.Views;

/// <summary>What to open a compose window for. Mode: new, reply, replyAll, forward, draft, mailto.</summary>
/// <param name="IdentityId">"New message from {email}" (palette): that sender, kept even when Smart From would switch.</param>
public sealed record ComposeRequest(string Mode, string? MessageId = null, string? DraftId = null, Addresses.MailtoParts? Mailto = null, string? IdentityId = null);

/// <summary>What the compose window tells the mail window (sent, scheduled, saved, discarded), with Undo where it can.</summary>
public sealed record ComposeNotice(string Text, bool Error = false, int Ms = 0, string? ActionLabel = null, Func<Task>? Action = null);

/// <summary>
/// A message being written, in its own window (web: features/compose, Composer.tsx and
/// session.ts): sender, To/Cc/Bcc with suggestions, subject, rich text with the signature and the
/// quoted original kept aside, attachments and inline pictures, autosave to Drafts, send with
/// Undo, send later and "remind me if nobody replies". Mica, a custom title bar with the save
/// state, Segoe Fluent icons; light and dark.
///
/// Keys: Ctrl+Enter sends (Enter when the account's send shortcut is "enter"), Esc and Ctrl+W
/// close and keep the draft (an untouched one is dropped), Ctrl+Shift+A attaches, Ctrl+K adds a
/// link, Ctrl+S saves now.
/// AutomationIds: ComposeFrom, ComposeTo, ComposeCc, ComposeBcc, ComposeShowCc, ComposeShowBcc,
/// ComposeSubject, ComposeBody, ComposeSend, ComposeSendLater, ComposeAttach, ComposePicture,
/// ComposeRemind, ComposeDiscard, ComposeMore, ComposeStatus, ComposeTitle, ComposeInfo,
/// ComposeAttachments, ComposeFormat* (format bar), ComposeLoading.
/// </summary>
public sealed partial class ComposeWindow : Window
{
    private static readonly List<ComposeWindow> OpenWindows = [];

    /// <summary>Raised on the UI thread for the mail window's note bar ("Sending… Undo").</summary>
    public static event Action<AppSession, ComposeNotice>? Notice;

    internal static void Notify(AppSession s, ComposeNotice n) => Notice?.Invoke(s, n);

    /// <summary>Opens a compose window (a draft that is already open is brought forward instead).</summary>
    public static void Open(AppSession s, ComposeRequest r)
    {
        Log.Info($"compose: open {r.Mode} {r.MessageId ?? r.DraftId}");
        if (s.Api is null) return;
        if (r.DraftId is { } id && OpenWindows.FirstOrDefault(w => w._session == s && w._draftId == id) is { } open)
        {
            open.Activate();
            return;
        }
        var w = new ComposeWindow(s, r);
        OpenWindows.Add(w);
        w.Closed += (_, _) => OpenWindows.Remove(w);
        w.Activate();
    }

    private readonly AppSession _session;
    private readonly ComposeRequest _req;
    private readonly ThemeBrushes _brushes = new();
    private readonly Grid _root = new();
    private readonly Grid _titleBar = new() { Height = 48 };
    private readonly TextBlock _titleText = new() { VerticalAlignment = VerticalAlignment.Center, TextTrimming = TextTrimming.CharacterEllipsis, MaxWidth = 420 };
    private readonly TextBlock _status = new() { VerticalAlignment = VerticalAlignment.Center, Margin = new Thickness(10, 0, 0, 0), FontSize = 12 };
    private readonly InfoBar _info = new() { IsOpen = false, IsClosable = true, Margin = new Thickness(12, 0, 12, 8) };
    private readonly ComboBox _from = new() { HorizontalAlignment = HorizontalAlignment.Stretch, MinWidth = 240, BorderThickness = new Thickness(0) };
    private readonly RecipientField _to, _cc, _bcc;
    private readonly Grid _ccRow = new(), _bccRow = new();
    private readonly Button _showCc, _showBcc;
    private readonly TextBox _subject = new() { PlaceholderText = "Add a subject", BorderThickness = new Thickness(0), FontSize = 15, VerticalAlignment = VerticalAlignment.Center };
    private readonly ComposeEditor _editor;
    private readonly StackPanel _attachList = new() { Orientation = Orientation.Horizontal, Spacing = 6 };
    private readonly ScrollViewer _attachScroll;
    private readonly Grid _attachRow = new() { Visibility = Visibility.Collapsed };
    private readonly Border _originalHint = new() { Visibility = Visibility.Collapsed, Padding = new Thickness(16, 6, 16, 6) };
    private readonly Grid _loading = new();
    private readonly Button _send, _sendLater;
    private readonly DropDownButton _remind;
    private readonly Dictionary<string, ToggleButton> _format = [];
    private bool _syncingFormat;

    private ComposeWindow(AppSession session, ComposeRequest req)
    {
        _session = session;
        _req = req;
        _editor = new ComposeEditor(LoadUploadAsync);
        Title = "New message · Postern";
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
        var scale = Scale();
        AppWindow.Resize(new SizeInt32((int)(780 * scale), (int)(680 * scale)));
        if (AppWindow.Presenter is OverlappedPresenter p)
        {
            p.PreferredMinimumWidth = (int)(520 * scale);
            p.PreferredMinimumHeight = (int)(440 * scale);
        }

        _to = new RecipientField(session, _brushes, "To", "ComposeTo", CcButtons(out _showCc, out _showBcc));
        _cc = new RecipientField(session, _brushes, "Cc", "ComposeCc");
        _bcc = new RecipientField(session, _brushes, "Bcc", "ComposeBcc");
        _send = new Button();
        _sendLater = new Button();
        _remind = new DropDownButton();
        _attachScroll = new ScrollViewer { Content = _attachList, HorizontalScrollBarVisibility = ScrollBarVisibility.Auto, VerticalScrollBarVisibility = ScrollBarVisibility.Disabled, HorizontalScrollMode = ScrollMode.Enabled, VerticalScrollMode = ScrollMode.Disabled };

        BuildLayout();
        Content = _root;
        SetTitleBar(_titleBar);
        AppTheme.Register(this);
        _root.ActualThemeChanged += (_, _) =>
        {
            _brushes.Refresh();
            _to.RefreshTheme();
            _cc.RefreshTheme();
            _bcc.RefreshTheme();
            RebuildAttachments();
            _editor.SetDark(_root.ActualTheme == ElementTheme.Dark);
        };

        WireEvents();
        AppWindow.Closing += OnClosing;
        Closed += (_, _) => StopTimers();
        _ = LoadAsync();
    }

    private nint Hwnd => WinRT.Interop.WindowNative.GetWindowHandle(this);

    [DllImport("user32.dll")]
    private static extern uint GetDpiForWindow(nint hwnd);

    private double Scale()
    {
        try
        {
            var dpi = GetDpiForWindow(Hwnd);
            return dpi > 0 ? dpi / 96.0 : 1;
        }
        catch
        {
            return 1;
        }
    }

    // ───────────────────────────────────────────── layout ──

    private static void Id(DependencyObject e, string id, string? name = null)
    {
        AutomationProperties.SetAutomationId(e, id);
        if (name is not null) AutomationProperties.SetName(e, name);
    }

    private static FontIcon Icon(string glyph, double size = 14) => new() { Glyph = glyph, FontSize = size };

    private static StackPanel IconText(string glyph, string text)
    {
        var sp = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 8 };
        sp.Children.Add(Icon(glyph, 14));
        sp.Children.Add(new TextBlock { Text = text, VerticalAlignment = VerticalAlignment.Center });
        return sp;
    }

    private UIElement CcButtons(out Button cc, out Button bcc)
    {
        Button Make(string text, string id, Action show)
        {
            var b = new Button { Content = text, Padding = new Thickness(8, 4, 8, 5), Background = Ui.Transparent, BorderThickness = new Thickness(0), VerticalAlignment = VerticalAlignment.Top, Margin = new Thickness(0, 4, 0, 0) };
            Id(b, id, text == "Cc" ? "Add Cc recipients" : "Add Bcc recipients");
            ToolTipService.SetToolTip(b, text == "Cc" ? "Add Cc recipients" : "Add Bcc recipients (hidden from the others)");
            b.Click += (_, _) => show();
            return b;
        }
        cc = Make("Cc", "ComposeShowCc", () => ShowCc(true, focus: true));
        bcc = Make("Bcc", "ComposeShowBcc", () => ShowBcc(true, focus: true));
        var sp = new StackPanel { Orientation = Orientation.Horizontal, VerticalAlignment = VerticalAlignment.Top };
        sp.Children.Add(cc);
        sp.Children.Add(bcc);
        return sp;
    }

    private Border Divider()
    {
        var b = new Border { Height = 1, Margin = new Thickness(16, 0, 0, 0) };
        _brushes.Set(b, Border.BackgroundProperty, "DividerStrokeColorDefaultBrush");
        return b;
    }

    private void BuildLayout()
    {
        _root.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto }); // title bar
        _root.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto }); // commands
        _root.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto }); // info bar
        _root.RowDefinitions.Add(new RowDefinition { Height = new GridLength(1, GridUnitType.Star) }); // card

        // ── title bar: icon, title, save state (left of the caption buttons)
        _titleBar.Padding = new Thickness(16, 0, 0, 0);
        _titleBar.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        _titleBar.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        _titleBar.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        var icon = new Image { Width = 16, Height = 16, VerticalAlignment = VerticalAlignment.Center, Margin = new Thickness(0, 0, 12, 0) };
        try
        {
            icon.Source = new Microsoft.UI.Xaml.Media.Imaging.BitmapImage(new Uri("ms-appx:///Assets/Postern-256.png"));
        }
        catch
        {
            // ignore
        }
        _titleBar.Children.Add(icon);
        _titleText.Style = SettingsUi.StyleRes("CaptionTextBlockStyle");
        _titleText.Text = "New message";
        Id(_titleText, "ComposeTitle");
        Grid.SetColumn(_titleText, 1);
        _titleBar.Children.Add(_titleText);
        Id(_status, "ComposeStatus");
        AutomationProperties.SetLiveSetting(_status, Microsoft.UI.Xaml.Automation.Peers.AutomationLiveSetting.Polite);
        _brushes.Set(_status, TextBlock.ForegroundProperty, "TextFillColorSecondaryBrush");
        Grid.SetColumn(_status, 2);
        _titleBar.Children.Add(_status);
        _root.Children.Add(_titleBar);

        // ── commands: Send | send later, attach, picture, remind me … discard, more
        var commands = new Grid { Padding = new Thickness(12, 0, 12, 10), ColumnSpacing = 4 };
        commands.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        commands.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        commands.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        var left = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 4 };

        var accent = SettingsUi.StyleRes("AccentButtonStyle");
        _send.Style = accent;
        _send.Content = IconText("", "Send");
        _send.Padding = new Thickness(14, 6, 14, 6);
        _send.CornerRadius = new CornerRadius(4, 0, 0, 4);
        Id(_send, "ComposeSend", "Send");
        ToolTipService.SetToolTip(_send, "Send (Ctrl+Enter)");
        _sendLater.Style = accent;
        _sendLater.Content = Icon("", 10);
        _sendLater.Padding = new Thickness(8, 6, 8, 6);
        _sendLater.CornerRadius = new CornerRadius(0, 4, 4, 0);
        _sendLater.Margin = new Thickness(1, 0, 8, 0);
        _sendLater.VerticalAlignment = VerticalAlignment.Stretch;
        Id(_sendLater, "ComposeSendLater", "Send later");
        ToolTipService.SetToolTip(_sendLater, "Send later");
        left.Children.Add(_send);
        left.Children.Add(_sendLater);

        var attach = Subtle(IconText("", "Attach"), "ComposeAttach", "Attach files", "Attach files (Ctrl+Shift+A)");
        attach.Click += async (_, _) => await PickAttachmentsAsync();
        left.Children.Add(attach);
        var picture = Subtle(Icon(""), "ComposePicture", "Insert a picture", "Insert a picture");
        picture.Click += async (_, _) => await PickPictureAsync();
        left.Children.Add(picture);
        _remind.Content = IconText("", "Remind me");
        _remind.Background = Ui.Transparent;
        _remind.BorderThickness = new Thickness(0);
        Id(_remind, "ComposeRemind", "Remind me if nobody replies");
        ToolTipService.SetToolTip(_remind, "Remind me if nobody replies");
        left.Children.Add(_remind);
        commands.Children.Add(left);

        var right = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 2 };
        var discard = Subtle(Icon(""), "ComposeDiscard", "Discard draft", "Discard draft");
        discard.Click += async (_, _) => await DiscardAsync();
        right.Children.Add(discard);
        var more = Subtle(Icon(""), "ComposeMore", "More options", "More options");
        more.Click += (_, _) => ShowMoreMenu(more);
        right.Children.Add(more);
        Grid.SetColumn(right, 2);
        commands.Children.Add(right);
        Grid.SetRow(commands, 1);
        _root.Children.Add(commands);

        // ── messages for this window (errors, conflicts, "signature left off · Undo")
        Id(_info, "ComposeInfo");
        Grid.SetRow(_info, 2);
        _root.Children.Add(_info);

        // ── the card: fields, attachments, format bar, text
        var card = new Grid { Margin = new Thickness(12, 0, 12, 12), CornerRadius = new CornerRadius(8), BorderThickness = new Thickness(1) };
        _brushes.Set(card, Grid.BackgroundProperty, "SolidBackgroundFillColorQuarternaryBrush");
        _brushes.Set(card, Grid.BorderBrushProperty, "CardStrokeColorDefaultBrush");
        var rows = new[] { "from", "d", "to", "d", "cc", "bcc", "subject", "d", "attach", "hint", "format", "editor" };
        foreach (var r in rows) card.RowDefinitions.Add(new RowDefinition { Height = r == "editor" ? new GridLength(1, GridUnitType.Star) : GridLength.Auto });
        var row = 0;
        void Add(UIElement e)
        {
            Grid.SetRow((FrameworkElement)e, row++);
            card.Children.Add(e);
        }

        var fromRow = new Grid { Padding = new Thickness(16, 6, 8, 6), MinHeight = 44 };
        fromRow.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(64) });
        fromRow.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        var fromLabel = new TextBlock { Text = "From", VerticalAlignment = VerticalAlignment.Center };
        _brushes.Set(fromLabel, TextBlock.ForegroundProperty, "TextFillColorSecondaryBrush");
        fromRow.Children.Add(fromLabel);
        _from.Background = Ui.Transparent;
        _from.HorizontalAlignment = HorizontalAlignment.Left;
        _from.MaxWidth = 520;
        Id(_from, "ComposeFrom", "From");
        Grid.SetColumn(_from, 1);
        fromRow.Children.Add(_from);
        Add(fromRow);
        Add(Divider());
        Add(_to);
        Add(Divider());
        _ccRow.Children.Add(_cc);
        _ccRow.Children.Add(new Border { Height = 1, VerticalAlignment = VerticalAlignment.Bottom, Margin = new Thickness(16, 0, 0, 0) });
        _brushes.Set((Border)_ccRow.Children[1], Border.BackgroundProperty, "DividerStrokeColorDefaultBrush");
        _ccRow.Visibility = Visibility.Collapsed;
        Add(_ccRow);
        _bccRow.Children.Add(_bcc);
        _bccRow.Children.Add(new Border { Height = 1, VerticalAlignment = VerticalAlignment.Bottom, Margin = new Thickness(16, 0, 0, 0) });
        _brushes.Set((Border)_bccRow.Children[1], Border.BackgroundProperty, "DividerStrokeColorDefaultBrush");
        _bccRow.Visibility = Visibility.Collapsed;
        Add(_bccRow);

        var subjectRow = new Grid { Padding = new Thickness(8, 4, 8, 4), MinHeight = 46 };
        ThemeBrushes.Flat(_subject);
        Id(_subject, "ComposeSubject", "Subject");
        subjectRow.Children.Add(_subject);
        Add(subjectRow);
        Add(Divider());

        _attachRow.Padding = new Thickness(16, 8, 16, 8);
        Id(_attachList, "ComposeAttachments", "Attachments");
        _attachRow.Children.Add(_attachScroll);
        Add(_attachRow);
        Add(_originalHint);

        Add(FormatBar());

        var editorHost = new Grid();
        editorHost.Children.Add(_editor);
        _loading.Children.Add(new StackPanel
        {
            HorizontalAlignment = HorizontalAlignment.Center,
            VerticalAlignment = VerticalAlignment.Center,
            Spacing = 10,
            Children = { new ProgressRing { IsActive = true, Width = 28, Height = 28 }, new TextBlock { Text = "Opening the message…", HorizontalAlignment = HorizontalAlignment.Center } },
        });
        _brushes.Set(_loading, Grid.BackgroundProperty, "SolidBackgroundFillColorQuarternaryBrush");
        Id(_loading, "ComposeLoading");
        editorHost.Children.Add(_loading);
        Add(editorHost);

        Grid.SetRow(card, 3);
        _root.Children.Add(card);

        // Files dropped anywhere on the window (the text handles its own drops: pictures go inline).
        _root.AllowDrop = true;
        _root.DragOver += (_, e) =>
        {
            if (!e.DataView.Contains(StandardDataFormats.StorageItems)) return;
            e.AcceptedOperation = DataPackageOperation.Copy;
            e.DragUIOverride.Caption = "Attach";
        };
        _root.Drop += async (_, e) =>
        {
            if (!e.DataView.Contains(StandardDataFormats.StorageItems)) return;
            var items = await e.DataView.GetStorageItemsAsync();
            await AttachFilesAsync(items.OfType<Windows.Storage.StorageFile>().ToList());
        };
    }

    private static Button Subtle(object content, string id, string name, string tip)
    {
        var b = new Button { Content = content, Background = Ui.Transparent, BorderThickness = new Thickness(0), Padding = new Thickness(10, 6, 10, 6) };
        Id(b, id, name);
        ToolTipService.SetToolTip(b, tip);
        return b;
    }

    private UIElement FormatBar()
    {
        var bar = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 2, Padding = new Thickness(10, 4, 10, 4) };
        Id(bar, "ComposeFormatBar", "Formatting");
        ToggleButton Toggle(string key, string glyph, string label, string keys, Action act)
        {
            // Segoe Fluent Icons has no numbered-list glyph that renders everywhere: "1." in text instead.
            object content = glyph.Length > 0 ? Icon(glyph, 14) : new TextBlock { Text = "1.", FontSize = 13, FontWeight = Microsoft.UI.Text.FontWeights.SemiBold, Margin = new Thickness(1, -1, 1, 0) };
            var b = new ToggleButton { Content = content, Padding = new Thickness(8, 5, 8, 5), Background = Ui.Transparent, BorderThickness = new Thickness(0), IsTabStop = true };
            Id(b, "ComposeFormat" + key, label);
            ToolTipService.SetToolTip(b, keys.Length > 0 ? $"{label} ({keys})" : label);
            b.Click += (_, _) =>
            {
                if (_syncingFormat) return;
                act();
            };
            _format[key] = b;
            bar.Children.Add(b);
            return b;
        }
        Button Plain(string key, string glyph, string label, string keys, Action act)
        {
            var b = new Button { Content = Icon(glyph, 14), Padding = new Thickness(8, 5, 8, 5), Background = Ui.Transparent, BorderThickness = new Thickness(0) };
            Id(b, "ComposeFormat" + key, label);
            ToolTipService.SetToolTip(b, keys.Length > 0 ? $"{label} ({keys})" : label);
            b.Click += (_, _) => act();
            bar.Children.Add(b);
            return b;
        }
        void Sep()
        {
            var s = new Border { Width = 1, Margin = new Thickness(4, 6, 4, 6) };
            _brushes.Set(s, Border.BackgroundProperty, "DividerStrokeColorDefaultBrush");
            bar.Children.Add(s);
        }
        Toggle("Bold", "", "Bold", "Ctrl+B", () => _editor.Exec("bold"));
        Toggle("Italic", "", "Italic", "Ctrl+I", () => _editor.Exec("italic"));
        Toggle("Underline", "", "Underline", "Ctrl+U", () => _editor.Exec("underline"));
        Toggle("Strike", "", "Strikethrough", "", () => _editor.Exec("strikeThrough"));
        Sep();
        Toggle("Bullets", "", "Bulleted list", "", () => _editor.Exec("insertUnorderedList"));
        Toggle("Numbers", "", "Numbered list", "", () => _editor.Exec("insertOrderedList"));
        Toggle("Quote", "", "Quote", "", _editor.ToggleQuoteBlock);
        Sep();
        Toggle("Link", "", "Link", "Ctrl+K", () => _ = AddLinkAsync());
        Plain("Clear", "", "Clear formatting", "", _editor.ClearFormatting);
        _editor.StateChanged += s =>
        {
            _syncingFormat = true;
            _format["Bold"].IsChecked = s.Bold;
            _format["Italic"].IsChecked = s.Italic;
            _format["Underline"].IsChecked = s.Underline;
            _format["Strike"].IsChecked = s.Strike;
            _format["Bullets"].IsChecked = s.Bullets;
            _format["Numbers"].IsChecked = s.Numbers;
            _format["Quote"].IsChecked = s.Quote;
            _format["Link"].IsChecked = s.Link;
            _syncingFormat = false;
        };
        var border = new Border { Child = bar, BorderThickness = new Thickness(0, 0, 0, 1) };
        _brushes.Set(border, Border.BorderBrushProperty, "DividerStrokeColorDefaultBrush");
        return border;
    }

    private void ShowCc(bool on, bool focus = false)
    {
        _ccRow.Visibility = on ? Visibility.Visible : Visibility.Collapsed;
        _showCc.Visibility = on ? Visibility.Collapsed : Visibility.Visible;
        if (focus) DispatcherQueue.TryEnqueue(_cc.FocusInput);
    }

    private void ShowBcc(bool on, bool focus = false)
    {
        _bccRow.Visibility = on ? Visibility.Visible : Visibility.Collapsed;
        _showBcc.Visibility = on ? Visibility.Collapsed : Visibility.Visible;
        if (focus) DispatcherQueue.TryEnqueue(_bcc.FocusInput);
    }

    // ───────────────────────────────────────────── events ──

    private void WireEvents()
    {
        _to.Changed += () =>
        {
            Touch("to");
            _ = SmartFromAsync();
        };
        _cc.Changed += () => Touch("cc");
        _bcc.Changed += () => Touch("bcc");
        _subject.TextChanged += (_, _) =>
        {
            if (_applying) return;
            Touch("subject");
            UpdateTitle();
        };
        _from.SelectionChanged += (_, _) =>
        {
            if (_applying || _from.SelectedItem is not ComboBoxItem { Tag: string id }) return;
            SwitchIdentity(id, byUser: true);
        };
        _send.Click += async (_, _) => await SendAsync(null);
        _sendLater.Click += (_, _) => ShowSendLaterMenu();
        _remind.Flyout = new MenuFlyout { Placement = FlyoutPlacementMode.BottomEdgeAlignedLeft };
        ((MenuFlyout)_remind.Flyout).Opening += (_, _) => BuildRemindMenu((MenuFlyout)_remind.Flyout);

        _editor.Changed += () => Touch("body");
        _editor.Command += c => _ = OnEditorCommandAsync(c);
        _editor.FileAdded += f => _ = UploadAsync(f.Name, f.ContentType, f.Data, f.Inline);
        _editor.FileTooLarge += name => ShowInfo($"{name} is too large to attach here (25 MB at most).", InfoBarSeverity.Warning);

        // Keys anywhere in the window (the text reports its own through ComposeEditor.Command).
        _root.AddHandler(UIElement.KeyDownEvent, new KeyEventHandler(OnKeyDown), true);
    }

    private static bool Down(VirtualKey k) => Microsoft.UI.Input.InputKeyboardSource.GetKeyStateForCurrentThread(k).HasFlag(Windows.UI.Core.CoreVirtualKeyStates.Down);

    private void OnKeyDown(object sender, KeyRoutedEventArgs e)
    {
        var ctrl = Down(VirtualKey.Control);
        var shift = Down(VirtualKey.Shift);
        if (ctrl && e.Key == VirtualKey.Enter)
        {
            e.Handled = true;
            _ = SendAsync(null);
        }
        else if (ctrl && shift && e.Key == VirtualKey.A)
        {
            e.Handled = true;
            _ = PickAttachmentsAsync();
        }
        else if (ctrl && !shift && e.Key == VirtualKey.W)
        {
            e.Handled = true;
            _ = CloseAndKeepAsync();
        }
        else if (ctrl && !shift && e.Key == VirtualKey.S)
        {
            e.Handled = true;
            _ = SaveNowAsync();
        }
        else if (e.Key == VirtualKey.Escape && !e.Handled && !AnyPopupOpen())
        {
            e.Handled = true;
            _ = CloseAndKeepAsync();
        }
    }

    private bool AnyPopupOpen() => _root.XamlRoot is { } xr && VisualTreeHelper.GetOpenPopupsForXamlRoot(xr).Count > 0;

    private async Task OnEditorCommandAsync(string c)
    {
        switch (c)
        {
            case "send": await SendAsync(null); break;
            case "escape": await CloseAndKeepAsync(); break;
            case "close": await CloseAndKeepAsync(); break;
            case "attach": await PickAttachmentsAsync(); break;
            case "link": await AddLinkAsync(); break;
            case "save": await SaveNowAsync(); break;
            case "sigEdit": EditSignature(); break;
            case "sigRemove": RemoveSignature(); break;
            case "quoteToggle":
                _showQuote = !_showQuote;
                PushQuote();
                break;
            case "quoteEdit": EditQuote(); break;
            case "quoteRemove": RemoveQuote(); break;
        }
    }

    private void UpdateTitle()
    {
        var t = ComposeRules.Title(_subject.Text, _replyMode, IsReply);
        _titleText.Text = t;
        Title = t + " · Postern";
    }

    /// <summary>The window's own message bar: errors, conflicts, "signature left off · Undo".</summary>
    private void ShowInfo(string text, InfoBarSeverity severity = InfoBarSeverity.Error, string? title = null, string? actionLabel = null, Action? action = null)
    {
        _info.Title = title ?? "";
        _info.Message = text;
        _info.Severity = severity;
        if (actionLabel is not null && action is not null)
        {
            var b = new Button { Content = actionLabel };
            Id(b, "ComposeInfoAction", actionLabel);
            b.Click += (_, _) =>
            {
                _info.IsOpen = false;
                action();
            };
            _info.ActionButton = b;
        }
        else _info.ActionButton = null;
        _info.IsOpen = true;
    }

    private void HideInfo() => _info.IsOpen = false;

    private async Task<ContentDialogResult> DialogAsync(ContentDialog d)
    {
        d.XamlRoot = _root.XamlRoot;
        d.RequestedTheme = _root.ActualTheme;
        try
        {
            return await d.ShowAsync();
        }
        catch (Exception e) when (e is InvalidOperationException or COMException)
        {
            // another dialog is open
            return ContentDialogResult.None;
        }
    }

    private async Task<bool> ConfirmAsync(string title, string text, string primary, string close = "Go back", bool danger = false)
    {
        var d = new ContentDialog
        {
            Title = title,
            Content = new TextBlock { Text = text, TextWrapping = TextWrapping.Wrap },
            PrimaryButtonText = primary,
            CloseButtonText = close,
            DefaultButton = danger ? ContentDialogButton.Close : ContentDialogButton.Primary,
        };
        if (danger) d.PrimaryButtonStyle = SettingsUi.DangerButtonStyle;
        return await DialogAsync(d) == ContentDialogResult.Primary;
    }

    private void ShowMoreMenu(FrameworkElement anchor)
    {
        var f = new MenuFlyout { Placement = FlyoutPlacementMode.BottomEdgeAlignedRight };
        MenuFlyoutItem Item(string text, string glyph, string id, Action a, bool enabled = true)
        {
            var i = new MenuFlyoutItem { Text = text, Icon = new FontIcon { Glyph = glyph }, IsEnabled = enabled };
            Id(i, id);
            i.Click += (_, _) => a();
            f.Items.Add(i);
            return i;
        }
        var canRestore = _signatureRemoved && !string.IsNullOrEmpty(_signature ?? CurrentIdentity?.SignatureHtml);
        Item("Add my signature", "", "ComposeAddSignature", RestoreSignature, canRestore);
        Item(_ccRow.Visibility == Visibility.Visible ? "Hide Cc" : "Show Cc", "", "ComposeToggleCc", () => ShowCc(_ccRow.Visibility != Visibility.Visible, focus: true));
        Item(_bccRow.Visibility == Visibility.Visible ? "Hide Bcc" : "Show Bcc", "", "ComposeToggleBcc", () => ShowBcc(_bccRow.Visibility != Visibility.Visible, focus: true));
        f.Items.Add(new MenuFlyoutSeparator());
        Item("Save now", "", "ComposeSaveNow", () => _ = SaveNowAsync());
        Item("Discard draft", "", "ComposeDiscardMenu", () => _ = DiscardAsync());
        f.ShowAt(anchor);
    }

    private async Task AddLinkAsync()
    {
        var (text, href) = await _editor.LinkInfoAsync();
        var url = new TextBox { Header = "Web address", PlaceholderText = "https://", Text = href };
        Id(url, "ComposeLinkUrl");
        var label = new TextBox { Header = "Text to show", Text = text, Visibility = text.Length == 0 && href.Length == 0 ? Visibility.Visible : Visibility.Collapsed };
        Id(label, "ComposeLinkText");
        var error = new TextBlock { Visibility = Visibility.Collapsed, TextWrapping = TextWrapping.Wrap, FontSize = 12 };
        _brushes.Set(error, TextBlock.ForegroundProperty, "SystemFillColorCriticalBrush");
        var panel = new StackPanel { Spacing = 12, Width = 380 };
        panel.Children.Add(url);
        panel.Children.Add(label);
        panel.Children.Add(error);
        var d = new ContentDialog
        {
            Title = href.Length > 0 ? "Edit link" : "Add a link",
            Content = panel,
            PrimaryButtonText = href.Length > 0 ? "Save" : "Add link",
            CloseButtonText = "Cancel",
            DefaultButton = ContentDialogButton.Primary,
        };
        if (href.Length > 0) d.SecondaryButtonText = "Remove link";
        string? normalized = null;
        d.PrimaryButtonClick += (_, args) =>
        {
            normalized = ComposeRules.NormalizeLink(url.Text);
            if (normalized is null)
            {
                error.Text = "That isn't a web or email address a message can link to.";
                error.Visibility = Visibility.Visible;
                args.Cancel = true;
            }
        };
        url.Loaded += (_, _) => url.Focus(FocusState.Programmatic);
        var r = await DialogAsync(d);
        if (r == ContentDialogResult.Primary && normalized is not null) _editor.SetLink(normalized, label.Text.Trim().Length > 0 ? label.Text.Trim() : null);
        else if (r == ContentDialogResult.Secondary) _editor.RemoveLink();
        else _editor.FocusText();
    }

    // ───────────────────────────────────────── window life ──

    private bool _forceClose;

    private void OnClosing(AppWindow sender, AppWindowClosingEventArgs args)
    {
        if (_forceClose) return;
        args.Cancel = true;
        _ = CloseAndKeepAsync();
    }

    private void ForceClose()
    {
        _forceClose = true;
        StopTimers();
        Close();
    }
}
