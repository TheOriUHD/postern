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
using Postern.Core.Api;
using Postern.Core.Compose;
using Postern.Core.Localization;
using Postern.Core.Models;
using Windows.ApplicationModel.DataTransfer;
using Windows.Graphics;
using Windows.System;
using Postern.Core.Settings;

namespace Postern.App.Views;

/// <summary>What to open a compose window for. Mode: new, reply, replyAll, forward, draft, mailto, restore.</summary>
/// <param name="IdentityId">"New message from {email}" (palette): that sender, kept even when Smart From would switch.</param>
/// <param name="ThreadId">The conversation the message answers (the AI draft needs it); looked up from the message when not given.</param>
/// <param name="Restored">Mode restore: the copy of unsaved text this computer kept (<see cref="LocalDrafts"/>).</param>
/// <param name="Full">Open the window maximized (the inline composer's "Open full screen").</param>
/// <param name="OwnWindow">In a window of its own, whatever the setting says ("Open in its own window").</param>
public sealed record ComposeRequest(string Mode, string? MessageId = null, string? DraftId = null, Addresses.MailtoParts? Mailto = null, string? IdentityId = null,
    string? ThreadId = null, System.Text.Json.Nodes.JsonObject? Restored = null, bool Full = false,
    IReadOnlyList<System.Text.Json.Nodes.JsonObject>? Uploads = null, bool OwnWindow = false);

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
///
/// The same message can also be written inside the conversation it answers, under the reading
/// pane (web InlineCompose: <see cref="OpenInline"/>): no title bar, the subject only for a
/// forward, the save state in the command row, "Open full screen" and "Close and keep as draft"
/// in More, and Esc does not close it. Otherwise everything is the same code.
/// </summary>
public sealed partial class ComposeWindow
{
    private static readonly List<ComposeWindow> OpenWindows = [];

    /// <summary>Raised on the UI thread for the mail window's note bar ("Sending… Undo").</summary>
    public static event Action<AppSession, ComposeNotice>? Notice;

    internal static void Notify(AppSession s, ComposeNotice n) => Notice?.Invoke(s, n);

    /// <summary>Signing out: no compose window of the old account stays open.</summary>
    public static void CloseAll()
    {
        foreach (var w in OpenWindows.ToList()) w._window?.Close();
    }

    /// <summary>The mail window's say on where a message is written: true when it took it in (MailPage.ComposePlace.cs).</summary>
    internal static Func<AppSession, ComposeRequest, bool>? Placer { get; set; }

    /// <summary>Opens a message to write, in the mail window or its own (a draft that is already open is brought forward instead).</summary>
    public static void Open(AppSession s, ComposeRequest r)
    {
        Log.Info($"compose: open {r.Mode} {r.MessageId ?? r.DraftId}");
        if (s.Api is null) return;
        if (r.DraftId is { } id && OpenWindows.FirstOrDefault(w => w._session == s && w._draftId == id) is { } open)
        {
            open.Activate();
            return;
        }
        if (!r.Full && !r.OwnWindow && r.Restored is null && Placer?.Invoke(s, r) == true) return;
        var w = new ComposeWindow(s, r, null, null, false);
        OpenWindows.Add(w);
        w.Closed += (_, _) => OpenWindows.Remove(w);
        // A message opened again at start does not take the focus from what the person is doing (web: focusTick 0).
        if (r.Restored is not null) w._window!.AppWindow.Show(activateWindow: false);
        else
        {
            if (r.Full && w._window!.AppWindow.Presenter is OverlappedPresenter op) op.Maximize();
            w.Activate();
        }
    }

    /// <summary>
    /// A draft that is already open (in a window or inline) is brought forward: true. The reply bar's
    /// "Continue your draft…" uses it before writing the draft inline.
    /// </summary>
    public static bool BringForward(AppSession s, string draftId)
    {
        if (OpenWindows.FirstOrDefault(w => w._session == s && w._draftId == draftId) is not { } open) return false;
        open.Activate();
        return true;
    }

    /// <summary>
    /// Writes the message inside <paramref name="host"/> (the reading pane, under the conversation it
    /// answers) instead of in a window of its own (web InlineCompose). <paramref name="ownerHwnd"/>
    /// is the mail window's handle, for the file dialogs. <paramref name="standalone"/>: a message of its own in the
    /// mail window (MailPage.ComposePlace.cs), with its subject, closed by Esc like a window. Raises <see cref="Closed"/> when it is done.
    /// </summary>
    public static ComposeWindow? OpenInline(AppSession s, ComposeRequest r, Panel host, Func<nint> ownerHwnd, bool standalone = false)
    {
        Log.Info($"compose: open inline {r.Mode} {r.MessageId ?? r.DraftId}");
        if (s.Api is null) return null;
        var w = new ComposeWindow(s, r, host, ownerHwnd, standalone);
        OpenWindows.Add(w);
        w.Closed += (_, _) => OpenWindows.Remove(w);
        return w;
    }

    /// <summary>Raised once the message is sent, saved and closed, or discarded (the window, or the inline composer, is gone).</summary>
    public event EventHandler? Closed;

    /// <summary>Written inside the reading pane (web InlineCompose), not in a window of its own.</summary>
    public bool IsInline => _host is not null;

    private readonly bool _standalone;

    /// <summary>Inside the conversation it answers: no subject, and Esc doesn't close it.</summary>
    private bool UnderConversation => IsInline && !_standalone;

    /// <summary>The subject, or "New message", for the header of a message written in the mail window.</summary>
    public event Action<string>? HeadingChanged;

    /// <summary>The conversation this message answers, when known.</summary>
    public string? ThreadId => _threadId ?? _req.ThreadId;

    /// <summary>The inline composer was asked to leave (another conversation opened): save and close like Esc in a window.</summary>
    public Task CloseAndKeepDraftAsync() => CloseAndKeepAsync();

    /// <summary>Brings the message forward: its window to the front, or the inline composer's text into focus.</summary>
    public void Activate()
    {
        if (_window is not null) _window.Activate();
        else
        {
            _root.StartBringIntoView();
            _editor.FocusText();
        }
    }

    private readonly Window? _window;
    private readonly Panel? _host;
    private readonly Func<nint>? _ownerHwnd;
    private readonly Microsoft.UI.Dispatching.DispatcherQueue _dispatcher = Microsoft.UI.Dispatching.DispatcherQueue.GetForCurrentThread();
    private Microsoft.UI.Dispatching.DispatcherQueue DispatcherQueue => _dispatcher;

    /// <summary>The window's title (an inline composer has none).</summary>
    private string Title
    {
        set
        {
            if (_window is not null) _window.Title = value;
        }
    }

    private void HideHost()
    {
        if (_window is not null) _window.AppWindow.Hide();
        else _root.Visibility = Visibility.Collapsed;
    }

    private void ShowHost()
    {
        if (_window is not null) _window.AppWindow.Show();
        else _root.Visibility = Visibility.Visible;
    }

    private void CloseHost()
    {
        if (_window is not null)
        {
            _window.Close();
            return;
        }
        _host?.Children.Remove(_root);
        _editor.Close();
        Closed?.Invoke(this, EventArgs.Empty);
    }

    /// <summary>
    /// At start: every message that was still open, unsaved, when Postern last stopped comes back in
    /// a window of its own ("Picked up where you left off…"). Only the signed-in person's copies are
    /// offered; anybody else's are deleted unseen (web: recovery.ts offerBack, store.ts restoreLocalDrafts).
    /// </summary>
    public static int RestoreLocalCopies(AppSession s)
    {
        if (s.State.User?.Id is not { Length: > 0 } user || s.Api is null) return 0;
        Local.Clear(keepUserId: user);
        var n = 0;
        foreach (var copy in Local.List(user))
        {
            var id = (string?)copy["id"];
            if (OpenWindows.Any(w => w._session == s && (w.CopyId == id || w._draftId == id))) continue;
            Open(s, new ComposeRequest("restore", ThreadId: (string?)copy["threadId"], Restored: copy));
            n++;
        }
        if (n > 0) Log.Info($"compose: {n} unsaved message(s) opened again");
        return n;
    }

    private readonly AppSession _session;
    private readonly ComposeRequest _req;
    private readonly ThemeBrushes _brushes = new();
    private readonly Grid _root = new();
    private readonly Grid _titleBar = new() { Height = 48 };
    private readonly TextBlock _titleText = new() { VerticalAlignment = VerticalAlignment.Center, TextTrimming = TextTrimming.CharacterEllipsis, MaxWidth = 420 };
    private readonly TextBlock _status = new() { VerticalAlignment = VerticalAlignment.Center, Margin = new Thickness(10, 0, 0, 0), FontSize = 12 };
    private readonly InfoBar _info = new() { IsOpen = false, IsClosable = true, Margin = new Thickness(12, 0, 12, 8) };
    private readonly InfoBar _restoredBar = new() { IsOpen = false, IsClosable = false, Severity = InfoBarSeverity.Informational, Margin = new Thickness(12, 0, 12, 8) };
    private readonly Button _templatesButton, _aiButton;
    private readonly ComboBox _from = new() { HorizontalAlignment = HorizontalAlignment.Stretch, MinWidth = 120, BorderThickness = new Thickness(0) };
    private readonly RecipientField _to, _cc, _bcc;
    private readonly Grid _ccRow = new(), _bccRow = new();
    private readonly Button _showCc, _showBcc;
    private readonly TextBox _subject = new() { PlaceholderText = Loc.Get("Compose_SubjectPlaceholder"), BorderThickness = new Thickness(0), FontSize = 15, VerticalAlignment = VerticalAlignment.Center };
    private readonly ComposeEditor _editor;
    private readonly StackPanel _attachList = new() { Orientation = Orientation.Horizontal, Spacing = 6 };
    private readonly ScrollViewer _attachScroll;
    private readonly Grid _attachRow = new() { Visibility = Visibility.Collapsed };
    private readonly Border _originalHint = new() { Visibility = Visibility.Collapsed, Padding = new Thickness(16, 6, 16, 6) };
    private readonly Grid _loading = new();
    private readonly Grid _subjectRow = new();
    private Border? _subjectDivider;
    private readonly Button _send, _sendLater;
    private readonly DropDownButton _remind;

    private ComposeWindow(AppSession session, ComposeRequest req, Panel? inlineHost, Func<nint>? ownerHwnd, bool standalone)
    {
        _standalone = standalone;
        _session = session;
        _req = req;
        _host = inlineHost;
        _ownerHwnd = ownerHwnd;
        _editor = new ComposeEditor(LoadUploadAsync);
        if (_session.State.Hub?.MaxUploadBytes is > 0 and var maxUpload) _editor.MaxFileBytes = maxUpload;
        if (inlineHost is null)
        {
            var win = _window = new Window();
            win.Title = Loc.Format("Compose_WindowTitle", Loc.Get("Compose_TitleNew"));
            win.SystemBackdrop = new MicaBackdrop();
            win.ExtendsContentIntoTitleBar = true;
            win.AppWindow.TitleBar.PreferredHeightOption = TitleBarHeightOption.Tall;
            try
            {
                win.AppWindow.SetIcon(Path.Combine(AppContext.BaseDirectory, "Assets", "Postern.ico"));
            }
            catch
            {
                // no icon in a bare build
            }
            var scale = Scale();
            WindowFit.Size(win.AppWindow, 780, 680, scale);
            if (win.AppWindow.Presenter is OverlappedPresenter p)
            {
                p.PreferredMinimumWidth = (int)(520 * scale);
                p.PreferredMinimumHeight = (int)(440 * scale);
            }
        }

        _to = new RecipientField(session, _brushes, Loc.Get("Compose_To"), "ComposeTo", CcButtons(out _showCc, out _showBcc));
        _cc = new RecipientField(session, _brushes, Loc.Get("Compose_Cc"), "ComposeCc");
        _bcc = new RecipientField(session, _brushes, Loc.Get("Compose_Bcc"), "ComposeBcc");
        _send = new Button();
        _sendLater = new Button();
        _remind = new DropDownButton();
        _templatesButton = Subtle(Icon("\uE8A5"), "ComposeTemplates", Loc.Get("Compose_InsertTemplate"), Loc.Get("Compose_InsertTemplate"));
        _templatesButton.Visibility = Visibility.Collapsed;
        _aiButton = Subtle(Icon("\uE945"), "ComposeAiDraft", Loc.Get("Compose_AiDraft"), Loc.Get("Compose_AiDraft"));
        _aiButton.Visibility = Visibility.Collapsed;
        _attachScroll = new ScrollViewer { Content = _attachList, HorizontalScrollBarVisibility = ScrollBarVisibility.Auto, VerticalScrollBarVisibility = ScrollBarVisibility.Disabled, HorizontalScrollMode = ScrollMode.Enabled, VerticalScrollMode = ScrollMode.Disabled };

        BuildLayout();
        if (_window is not null)
        {
            _window.Content = _root;
            _window.SetTitleBar(_titleBar);
            AppTheme.Register(_window);
        }
        else
        {
            _host!.Children.Add(_root);
            Id(_root, "InlineCompose", Loc.Get(standalone ? "Compose_TitleNew" : "Compose_InlineReply"));
        }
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
        if (_window is not null)
        {
            _window.AppWindow.Closing += OnClosing;
            _window.Closed += (_, _) => Closed?.Invoke(this, EventArgs.Empty);
        }
        Closed += (_, _) => StopTimers();
        _ = LoadAsync();
    }

    private nint Hwnd => _window is not null ? WinRT.Interop.WindowNative.GetWindowHandle(_window) : _ownerHwnd?.Invoke() ?? 0;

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
        Button Make(string text, string id, bool isCc, Action show)
        {
            var b = new Button { Content = text, Padding = new Thickness(8, 4, 8, 5), Background = Ui.Transparent, BorderThickness = new Thickness(0), VerticalAlignment = VerticalAlignment.Top };
            Id(b, id, Loc.Get(isCc ? "Compose_AddCc" : "Compose_AddBcc"));
            ToolTipService.SetToolTip(b, Loc.Get(isCc ? "Compose_AddCcTip" : "Compose_AddBccTip"));
            b.Click += (_, _) => show();
            return b;
        }
        cc = Make(Loc.Get("Compose_Cc"), "ComposeShowCc", true, () => ShowCc(true, focus: true));
        bcc = Make(Loc.Get("Compose_Bcc"), "ComposeShowBcc", false, () => ShowBcc(true, focus: true));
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
        // One line: a long subject is cut with "…" before the save state and the caption buttons.
        _titleText.TextWrapping = TextWrapping.NoWrap;
        _titleBar.SizeChanged += (_, e) =>
        {
            var caption = (_window?.AppWindow.TitleBar.RightInset ?? 0) / Scale();
            _titleText.MaxWidth = Math.Max(80, Math.Min(420, e.NewSize.Width - Math.Max(caption, 140) - 140));
        };
        _titleText.Text = Loc.Get("Compose_TitleNew");
        Id(_titleText, "ComposeTitle");
        Grid.SetColumn(_titleText, 1);
        _titleBar.Children.Add(_titleText);
        Id(_status, "ComposeStatus");
        AutomationProperties.SetLiveSetting(_status, Microsoft.UI.Xaml.Automation.Peers.AutomationLiveSetting.Polite);
        _brushes.Set(_status, TextBlock.ForegroundProperty, "TextFillColorSecondaryBrush");
        Grid.SetColumn(_status, 2);
        _titleBar.Children.Add(_status);
        _root.Children.Add(_titleBar);
        if (IsInline) _titleBar.Visibility = Visibility.Collapsed;

        // ── commands: Send | send later, attach, picture, remind me … discard, more
        var commands = new Grid { Padding = new Thickness(12, IsInline ? 8 : 0, 12, IsInline ? 8 : 10), ColumnSpacing = 4 };
        commands.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        commands.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        commands.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        var left = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 4 };

        var accent = SettingsUi.StyleRes("AccentButtonStyle");
        _send.Style = accent;
        _send.Content = IconText("", Loc.Get("Compose_Send"));
        _send.Padding = new Thickness(14, 6, 14, 6);
        _send.CornerRadius = new CornerRadius(4, 0, 0, 4);
        Id(_send, "ComposeSend", Loc.Get("Compose_Send"));
        ToolTipService.SetToolTip(_send, Loc.Get("Compose_SendTip"));
        _sendLater.Style = accent;
        _sendLater.Content = Icon("", 10);
        _sendLater.Padding = new Thickness(8, 6, 8, 6);
        _sendLater.CornerRadius = new CornerRadius(0, 4, 4, 0);
        _sendLater.VerticalAlignment = VerticalAlignment.Stretch;
        Id(_sendLater, "ComposeSendLater", Loc.Get("Compose_SendLater"));
        ToolTipService.SetToolTip(_sendLater, Loc.Get("Compose_SendLater"));
        // One split button: only a hairline between its halves, not the toolbar's spacing.
        var split = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 1, Margin = new Thickness(0, 0, 8, 0) };
        split.Children.Add(_send);
        split.Children.Add(_sendLater);
        left.Children.Add(split);
        left.Children.Add(BuildSendArchiveButton());

        var attach = Subtle(IconText("", Loc.Get("Compose_Attach")), "ComposeAttach", Loc.Get("Compose_AttachFiles"), Loc.Get("Compose_AttachFilesTip"));
        attach.Click += async (_, _) => await PickAttachmentsAsync();
        _attachButton = attach;
        left.Children.Add(attach);
        var picture = Subtle(Icon(""), "ComposePicture", Loc.Get("Compose_InsertPicture"), Loc.Get("Compose_InsertPicture"));
        picture.Click += async (_, _) => await PickPictureAsync();
        left.Children.Add(picture);
        // Templates (web: shown when there are any) and "Draft a reply with AI" (capability ai + the AI buttons setting).
        _templatesButton.Flyout = new MenuFlyout { Placement = FlyoutPlacementMode.BottomEdgeAlignedLeft };
        left.Children.Add(_templatesButton);
        _aiButton.Click += async (_, _) => await AiDraftAsync();
        left.Children.Add(_aiButton);
        _remind.Content = IconText("", Loc.Get("Compose_Remind"));
        _remind.Background = Ui.Transparent;
        _remind.BorderThickness = new Thickness(0);
        Id(_remind, "ComposeRemind", Loc.Get("Compose_RemindName"));
        ToolTipService.SetToolTip(_remind, Loc.Get("Compose_RemindName"));
        left.Children.Add(_remind);
        commands.Children.Add(left);

        var right = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 2 };
        if (IsInline)
        {
            // Inline there is no title bar: the save state sits with the commands (web: composer-foot).
            _titleBar.Children.Remove(_status);
            _status.Margin = new Thickness(0, 0, 8, 0);
            right.Children.Add(_status);
        }
        var discard = Subtle(Icon(""), "ComposeDiscard", Loc.Get("Compose_DiscardDraft"), Loc.Get("Compose_DiscardDraft"));
        discard.Click += async (_, _) => await DiscardAsync();
        right.Children.Add(discard);
        var more = Subtle(Icon(""), "ComposeMore", Loc.Get("Compose_MoreOptions"), Loc.Get("Compose_MoreOptions"));
        more.Click += (_, _) => ShowMoreMenu(more);
        right.Children.Add(more);
        Grid.SetColumn(right, 2);
        commands.Children.Add(right);
        _commands = commands;
        _commandsLeft = left;
        _commandsRight = right;
        commands.SizeChanged += (_, _) => FitCommands();
        // A reminder, templates or the AI button change what the row needs.
        left.SizeChanged += (_, _) => FitCommands();
        right.SizeChanged += (_, _) => FitCommands();
        Grid.SetRow(commands, 1);
        _root.Children.Add(commands);

        // ── messages for this window (errors, conflicts, "signature left off · Undo")
        Id(_info, "ComposeInfo");
        Id(_restoredBar, "ComposeRestored");
        _restoredBar.Message = Loc.Get("Compose_RestoredNotice");
        var ok = new Button { Content = Loc.Get("Compose_OK") };
        Id(ok, "ComposeRestoredOk", Loc.Get("Compose_OK"));
        ok.Click += (_, _) => _restoredBar.IsOpen = false;
        _restoredBar.ActionButton = ok;
        var bars = new StackPanel();
        bars.Children.Add(_restoredBar);
        bars.Children.Add(_info);
        Grid.SetRow(bars, 2);
        _root.Children.Add(bars);

        // ── the card: fields and attachments (scroll when they are many), format bar, text
        var card = new Grid { Margin = new Thickness(12, 0, 12, IsInline ? 8 : 12), CornerRadius = new CornerRadius(8), BorderThickness = new Thickness(1) };
        _brushes.Set(card, Grid.BackgroundProperty, "SolidBackgroundFillColorQuarternaryBrush");
        _brushes.Set(card, Grid.BorderBrushProperty, "CardStrokeColorDefaultBrush");
        foreach (var height in new[] { GridLength.Auto, GridLength.Auto, new GridLength(1, GridUnitType.Star) })
            card.RowDefinitions.Add(new RowDefinition { Height = height });
        var header = new StackPanel();
        void Add(UIElement e) => header.Children.Add(e);

        var fromRow = new Grid { Padding = new Thickness(16, 6, 8, 6), MinHeight = 44 };
        fromRow.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(64) });
        fromRow.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        var fromLabel = new TextBlock { Text = Loc.Get("Compose_From"), VerticalAlignment = VerticalAlignment.Center };
        _brushes.Set(fromLabel, TextBlock.ForegroundProperty, "TextFillColorSecondaryBrush");
        fromRow.Children.Add(fromLabel);
        _from.Background = Ui.Transparent;
        _from.HorizontalAlignment = HorizontalAlignment.Left;
        _from.MaxWidth = 520;
        Id(_from, "ComposeFrom", Loc.Get("Compose_From"));
        Grid.SetColumn(_from, 1);
        fromRow.Children.Add(_from);
        fromRow.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        var signed = BuildSignedToggle();
        Grid.SetColumn(signed, 2);
        fromRow.Children.Add(signed);
        Add(fromRow);
        Add(Divider());
        Add(_recipNotes);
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

        var subjectRow = _subjectRow;
        subjectRow.Padding = new Thickness(8, 4, 8, 4);
        subjectRow.MinHeight = 46;
        ThemeBrushes.Flat(_subject);
        Id(_subject, "ComposeSubject", Loc.Get("Compose_Subject"));
        subjectRow.Children.Add(_subject);
        Add(subjectRow);
        _subjectDivider = Divider();
        Add(_subjectDivider);

        _attachRow.Padding = new Thickness(16, 8, 16, 8);
        Id(_attachList, "ComposeAttachments", Loc.Get("Compose_Attachments"));
        _attachRow.Children.Add(_attachScroll);
        Add(_attachRow);
        Add(_originalHint);

        var headerScroll = new ScrollViewer { Content = header, VerticalScrollBarVisibility = ScrollBarVisibility.Auto, HorizontalScrollMode = ScrollMode.Disabled };
        card.Children.Add(headerScroll);
        // Many recipients never push the text away: the fields keep half the card and scroll.
        // Inline the reading pane scrolls and the card is as tall as its content.
        _to.Lines = _cc.Lines = _bcc.Lines = 3;
        if (!IsInline) card.SizeChanged += (_, e) =>
        {
            headerScroll.MaxHeight = Math.Max(132, Math.Floor(e.NewSize.Height * 0.55));
            _to.Lines = _cc.Lines = _bcc.Lines = e.NewSize.Height < 420 ? 2 : 3;
        };

        var format = (FrameworkElement)FormatBar();
        Grid.SetRow(format, 1);
        card.Children.Add(format);

        var editorHost = new Grid();
        editorHost.Children.Add(_editor);
        _loading.Children.Add(new StackPanel
        {
            HorizontalAlignment = HorizontalAlignment.Center,
            VerticalAlignment = VerticalAlignment.Center,
            Spacing = 10,
            Children = { new ProgressRing { IsActive = true, Width = 28, Height = 28 }, new TextBlock { Text = Loc.Get("Compose_Opening"), HorizontalAlignment = HorizontalAlignment.Center } },
        });
        _brushes.Set(_loading, Grid.BackgroundProperty, "SolidBackgroundFillColorQuarternaryBrush");
        Id(_loading, "ComposeLoading");
        editorHost.Children.Add(_loading);
        Grid.SetRow(editorHost, 2);
        card.Children.Add(editorHost);

        Grid.SetRow(card, 3);
        _root.Children.Add(card);

        // Files dropped anywhere on the window (the text handles its own drops: pictures go inline).
        _root.AllowDrop = true;
        _root.DragOver += (_, e) =>
        {
            if (!e.DataView.Contains(StandardDataFormats.StorageItems)) return;
            e.AcceptedOperation = DataPackageOperation.Copy;
            e.DragUIOverride.Caption = Loc.Get("Compose_Attach");
        };
        _root.Drop += async (_, e) =>
        {
            if (!e.DataView.Contains(StandardDataFormats.StorageItems)) return;
            var items = await e.DataView.GetStorageItemsAsync();
            await AttachFilesAsync(items.OfType<Windows.Storage.StorageFile>().ToList());
        };
    }

    private Grid? _commands;
    private StackPanel? _commandsLeft, _commandsRight;
    private Button? _attachButton;

    /// <summary>A narrow window keeps every command in reach: "Attach" and "Remind me" lose their words (the tooltips keep them).</summary>
    private void FitCommands()
    {
        if (_commands is not { ActualWidth: > 0 } row || _commandsLeft is null || _commandsRight is null) return;
        var words = new[] { _attachButton?.Content, _remind.Content }.OfType<StackPanel>().Select(p => p.Children[^1]).ToList();
        foreach (var w in words) w.Visibility = Visibility.Visible;
        var all = new Windows.Foundation.Size(double.PositiveInfinity, double.PositiveInfinity);
        _commandsLeft.Measure(all);
        _commandsRight.Measure(all);
        if (_commandsLeft.DesiredSize.Width + _commandsRight.DesiredSize.Width + row.Padding.Left + row.Padding.Right + 2 * row.ColumnSpacing <= row.ActualWidth) return;
        foreach (var w in words) w.Visibility = Visibility.Collapsed;
    }

    private static string Ctrl(string key) => Loc.Format("Compose_CtrlKey", key);

    private static Button Subtle(object content, string id, string name, string tip)
    {
        var b = new Button { Content = content, Background = Ui.Transparent, BorderThickness = new Thickness(0), Padding = new Thickness(10, 6, 10, 6) };
        Id(b, id, name);
        ToolTipService.SetToolTip(b, tip);
        return b;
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
        InitRecipientChecks();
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
        _editor.PictureToUpload += UploadPasted;
        _editor.FileTooLarge += name => ShowInfo(Loc.Format("Compose_FileTooLargeHere", name, Ui.Size(_editor.MaxFileBytes)), InfoBarSeverity.Warning);
        _editor.TemplateApplied += id =>
        {
            // ";shortcut" + Tab: the shortcut is gone, the template goes in where it was.
            if (_templates.FirstOrDefault(t => t.Id == id) is { } tpl) _ = InsertTemplateAsync(tpl);
        };
        _session.SettingsChanged += OnSettingsChanged;
        Closed += (_, _) => _session.SettingsChanged -= OnSettingsChanged;

        // Keys anywhere in the window (the text reports its own through ComposeEditor.Command).
        // Before anything answers the key: Esc closes an open list or menu first, the message only after that.
        _root.PreviewKeyDown += (_, e) => { if (e.Key == VirtualKey.Escape) _escForPopup = AnyPopupOpen(); };
        _root.AddHandler(UIElement.KeyDownEvent, new KeyEventHandler(OnKeyDown), true);
    }

    private static bool Down(VirtualKey k) => Microsoft.UI.Input.InputKeyboardSource.GetKeyStateForCurrentThread(k).HasFlag(Windows.UI.Core.CoreVirtualKeyStates.Down);

    private void OnKeyDown(object sender, KeyRoutedEventArgs e)
    {
        var ctrl = Down(VirtualKey.Control);
        var shift = Down(VirtualKey.Shift);
        if (ctrl && e.Key == VirtualKey.Enter && !_editor.IsPlainBox(e.OriginalSource))
        {
            e.Handled = true;
            _ = shift ? SendArchiveKeyAsync() : SendAsync(null);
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
        // An address field says it handled Esc even with no suggestions open.
        else if (e.Key == VirtualKey.Escape && (!e.Handled || InSuggestBox(e.OriginalSource)) && !_escForPopup && !AnyPopupOpen() && !UnderConversation)
        {
            e.Handled = true;
            _ = CloseAndKeepAsync();
        }
    }

    private bool _escForPopup;

    /// <summary>A menu, a list or a dialog is open; a tooltip doesn't count.</summary>
    private bool AnyPopupOpen() => _root.XamlRoot is { } xr && VisualTreeHelper.GetOpenPopupsForXamlRoot(xr).Any(p => p.Child is not ToolTip);

    private static bool InSuggestBox(object? source)
    {
        for (var at = source as DependencyObject; at is not null; at = VisualTreeHelper.GetParent(at))
            if (at is AutoSuggestBox) return true;
        return false;
    }

    private async Task OnEditorCommandAsync(string c)
    {
        switch (c)
        {
            case "send": await SendAsync(null); break;
            case "sendArchive": await SendArchiveKeyAsync(); break;
            case "escape":
                if (!UnderConversation) await CloseAndKeepAsync();
                break;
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
        var subject = _subject.Text.Trim();
        var t = subject.Length > 0 ? subject : _replyMode == "forward" ? Loc.Get("Compose_TitleForward") : IsReply ? Loc.Get("Compose_TitleReply") : Loc.Get("Compose_TitleNew");
        _titleText.Text = t;
        Title = Loc.Format("Compose_WindowTitle", t);
        HeadingChanged?.Invoke(t);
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
        // A save problem or a conflict says more than "picked up where you left off" (web: the banner gives way).
        if (severity is InfoBarSeverity.Error or InfoBarSeverity.Warning) _restoredBar.IsOpen = false;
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

    private async Task<bool> ConfirmAsync(string title, string text, string primary, string? close = null, bool danger = false)
    {
        var d = new ContentDialog
        {
            Title = title,
            Content = new TextBlock { Text = text, TextWrapping = TextWrapping.Wrap },
            PrimaryButtonText = primary,
            CloseButtonText = close ?? Loc.Get("Compose_GoBack"),
        };
        DialogLook.Buttons(d, danger);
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
        if (IsInline)
        {
            if (_standalone) Item(Loc.Get("ComposePlace_PopOut"), "\uE8A7", "ComposePopOut", () => _ = PopOutAsync());
            else Item(Loc.Get("Compose_OpenFull"), "\uE740", "ComposeOpenFull", () => _ = OpenFullAsync());
            Item(Loc.Get("Compose_CloseKeep"), "\uE711", "ComposeCloseKeep", () => _ = CloseAndKeepAsync());
            f.Items.Add(new MenuFlyoutSeparator());
        }
        var canRestore = _signatureRemoved && !_editor.IsPlain && !string.IsNullOrEmpty(_signature ?? SenderSignature());
        Item(Loc.Get("Compose_AddSignature"), "", "ComposeAddSignature", RestoreSignature, canRestore);
        // The whole library, the one assigned to this kind of message first (an older Hub: the sender's own).
        var sigs = _signatureLibrary is { } library
            ? SignatureLibrary.Choices(library, CurrentIdentity, _replyMode is not null).Select(s => new Signature { Id = s.Id, Name = s.Name, Html = s.Html }).ToList()
            : CurrentIdentity?.Signatures ?? [];
        if (sigs.Count > 0)
        {
            // Any of the sender's signatures for this message, or none.
            var sub = new MenuFlyoutSubItem { Text = Loc.Get("Compose_SignatureMenu"), Icon = new FontIcon { Glyph = "\uEE56" } };
            Id(sub, "ComposeSignatureMenu");
            var shown = _signatureRemoved ? null : _signature?.Trim();
            void Choice(string text, string? html, string id)
            {
                var r = new RadioMenuFlyoutItem { Text = text, GroupName = "signature", IsChecked = html?.Trim() == shown };
                Id(r, id);
                r.Click += (_, _) => ChooseSignature(html);
                sub.Items.Add(r);
            }
            Choice(Loc.Get("Compose_SignatureNone"), null, "ComposeSignatureNone");
            foreach (var s in sigs) Choice(s.Name.Trim().Length > 0 ? s.Name : Loc.Get("Identities_SignatureUnnamed"), s.Html, "ComposeSignature-" + s.Id);
            f.Items.Add(sub);
        }
        Item(Loc.Get(_ccRow.Visibility == Visibility.Visible ? "Compose_HideCc" : "Compose_ShowCc"), "", "ComposeToggleCc", () => ShowCc(_ccRow.Visibility != Visibility.Visible, focus: true));
        Item(Loc.Get(_bccRow.Visibility == Visibility.Visible ? "Compose_HideBcc" : "Compose_ShowBcc"), "", "ComposeToggleBcc", () => ShowBcc(_bccRow.Visibility != Visibility.Visible, focus: true));
        AddReceiptToggle(f);
        f.Items.Add(new MenuFlyoutSeparator());
        Item(Loc.Get("Compose_SaveNow"), "", "ComposeSaveNow", () => _ = SaveNowAsync());
        Item(Loc.Get("Compose_DiscardDraft"), "", "ComposeDiscardMenu", () => _ = DiscardAsync());
        if (!UnderConversation) AddPlaceMenu(f);
        f.ShowAt(anchor);
    }

    private async Task AddLinkAsync()
    {
        var (text, href) = await _editor.LinkInfoAsync();
        var url = new TextBox { Header = Loc.Get("Compose_LinkUrl"), PlaceholderText = "https://", Text = href };
        Id(url, "ComposeLinkUrl");
        var label = new TextBox { Header = Loc.Get("Compose_LinkText"), Text = text, Visibility = text.Length == 0 && href.Length == 0 ? Visibility.Visible : Visibility.Collapsed };
        Id(label, "ComposeLinkText");
        var error = new TextBlock { Visibility = Visibility.Collapsed, TextWrapping = TextWrapping.Wrap, FontSize = 12 };
        _brushes.Set(error, TextBlock.ForegroundProperty, "SystemFillColorCriticalBrush");
        var panel = new StackPanel { Spacing = 12, Width = 380 };
        panel.Children.Add(url);
        panel.Children.Add(label);
        panel.Children.Add(error);
        var d = new ContentDialog
        {
            Title = Loc.Get(href.Length > 0 ? "Compose_LinkEditTitle" : "Compose_LinkAddTitle"),
            Content = panel,
            PrimaryButtonText = Loc.Get(href.Length > 0 ? "Compose_Save" : "Compose_LinkAddButton"),
            CloseButtonText = Loc.Get("Compose_Cancel"),
            DefaultButton = ContentDialogButton.Primary,
        };
        if (href.Length > 0) d.SecondaryButtonText = Loc.Get("Compose_LinkRemove");
        string? normalized = null;
        d.PrimaryButtonClick += (_, args) =>
        {
            normalized = ComposeRules.NormalizeLink(url.Text);
            if (normalized is null)
            {
                error.Text = Loc.Get("Compose_LinkInvalid");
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
        if (_forceClose) return;
        _forceClose = true;
        StopTimers();
        CloseHost();
    }

    /// <summary>
    /// The inline composer's "Open full screen": the message is saved and goes on in a maximized
    /// window of its own (web: the composer leaves the conversation for the full-screen overlay).
    /// </summary>
    private Task OpenFullAsync() => MoveToWindowAsync(full: true);

    /// <summary>"Open in its own window": the mail window is free again, and the message goes on in a window.</summary>
    public async Task PopOutAsync()
    {
        if (_loaded && !_closing && !_sending)
        {
            CommitRecipients();
            if (_req.Mode != "draft" && !await HasUserContentAsync())
            {
                // Nothing written: the same request again, without leaving an empty draft behind.
                await CloseAndKeepAsync();
                Open(_session, _req with { OwnWindow = true });
                return;
            }
        }
        await MoveToWindowAsync(full: false);
    }

    /// <summary>Where new messages open: in the reading pane, in the corner, or in a window (also in Settings).</summary>
    private void AddPlaceMenu(MenuFlyout f)
    {
        var sub = new MenuFlyoutSubItem { Text = Loc.Get("ComposePlace_Title"), Icon = new FontIcon { Glyph = "\uE737" } };
        Id(sub, "ComposePlaceMenu");
        foreach (var (value, label) in Postern.App.Services.Desktop.DesktopSettings.ComposePlaces)
        {
            var r = new RadioMenuFlyoutItem { Text = Loc.Get(label), GroupName = "composePlace", IsChecked = Postern.App.Services.Desktop.DesktopSettings.ComposePlace == value };
            Id(r, "ComposePlace-" + value);
            r.Click += (_, _) => _ = ChoosePlaceAsync(value);
            sub.Items.Add(r);
        }
        f.Items.Add(new MenuFlyoutSeparator());
        f.Items.Add(sub);
    }

    private async Task ChoosePlaceAsync(string value)
    {
        if (Postern.App.Services.Desktop.DesktopSettings.ComposePlace == value) return;
        Postern.App.Services.Desktop.DesktopSettings.ComposePlace = value;
        // In the mail window the message moves by itself (MailPage); from a window it goes there as its draft.
        if (_window is not null) await MoveToWindowAsync(full: false, here: true);
    }

    private async Task MoveToWindowAsync(bool full, bool here = false)
    {
        if (_sending || _closing) return;
        _closing = true;
        try
        {
            CommitRecipients();
            // The other window gets the draft: the files still uploading are in it first.
            if (_pendingUploads > 0) await Task.WhenAll(_uploadTasks.ToArray());
            var id = await SaveAsync(force: _conflict is not null, must: true);
            if (_sentElsewhere) return;
            if (id is null)
            {
                _closing = false;
                return;
            }
            DropLocal();
            ForceClose();
            Open(_session, new ComposeRequest("draft", DraftId: id, ThreadId: ThreadId, Full: full, OwnWindow: !here));
        }
        catch (Exception e) when (e is PosternApiException or InvalidOperationException)
        {
            _closing = false;
            ShowInfo(SettingsText.ErrorText(e), InfoBarSeverity.Error, Loc.Get("Compose_NotSavedYetTitle"));
        }
    }
}
