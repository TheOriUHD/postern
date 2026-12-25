using System.Collections.ObjectModel;
using System.Globalization;
using System.Runtime.InteropServices.WindowsRuntime;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Data;
using Microsoft.UI.Xaml.Input;
using Microsoft.UI.Xaml.Media.Imaging;
using Postern.App.Services;
using Postern.Core.Api;
using Postern.Core.Compose;
using Postern.Core.Localization;
using Postern.Core.Models;
using Postern.Core.Search;
using Postern.Core.State;
using Windows.Foundation;
using Postern.Core.Settings;

namespace Postern.App.Views;

/// <summary>
/// "Attachments" in the sidebar: every file across the mailboxes (GET /attachments, paged), with
/// a kind filter, a sender box and a file name search. Click opens it (pictures and PDFs in the
/// preview, anything else in its Windows app, Mark-of-the-Web applied); right-click or "…":
/// Open, Save as, Forward (downloaded, uploaded, a new message with it attached and subject
/// "Fwd: &lt;file&gt;") and Show message (the conversation in the reading pane). Capability
/// "attachmentList".
/// </summary>
public sealed partial class MailPage
{
    private const string AttachmentsViewName = "attachments";

    private Grid? _attView;
    private ListView? _attList;
    private ComboBox? _attKind;
    private TextBox? _attFrom, _attName;
    private TextBlock? _attEmpty;
    private ProgressRing? _attBusy;
    private AttachmentRows? _attRows;
    private CancellationTokenSource? _attCts, _attDebounce;
    private bool _attLoaded;

    private bool IsAttachmentsView => _query.View == AttachmentsViewName;

    /// <summary>The sidebar entry, after the views (only when the Hub can list attachments).</summary>
    private void AddAttachmentsNav(List<NavItem> items)
    {
        if (!HasCapability(SearchCapabilities.AttachmentList)) return;
        items.Add(new NavItem
        {
            Kind = NavKind.View, Key = "view:" + AttachmentsViewName, Label = Loc.Get("MailNav_Attachments"), Title = Loc.Get("MailNav_Attachments"), Glyph = "\uE723",
            Query = new ThreadListQuery { View = AttachmentsViewName },
        });
    }

    /// <summary>Shows the attachment list when its view is selected (true: the list load is done), hides it otherwise.</summary>
    private bool ShowAttachmentsView()
    {
        if (!IsAttachmentsView)
        {
            if (_attView is not null) _attView.Visibility = Visibility.Collapsed;
            return false;
        }
        EnsureAttachmentsView();
        ThreadList.Visibility = Visibility.Collapsed;
        SpecialList.Visibility = Visibility.Collapsed;
        ListEmpty.Visibility = Visibility.Collapsed;
        ListBusy.IsActive = false;
        _attView!.Visibility = Visibility.Visible;
        UpdateListChrome();
        if (!_attLoaded) ReloadAttachments();
        return true;
    }

    private void EnsureAttachmentsView()
    {
        if (_attView is not null) return;
        _attView = new Grid { RowSpacing = 8, Padding = new Thickness(12, 0, 8, 0) };
        _attView.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
        _attView.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
        _attView.RowDefinitions.Add(new RowDefinition { Height = new GridLength(1, GridUnitType.Star) });
        AutomationProperties.SetAutomationId(_attView, "AttachmentsView");

        _attName = new TextBox { PlaceholderText = Loc.Get("AttachmentsView_NamePlaceholder"), IsSpellCheckEnabled = false };
        AutomationProperties.SetName(_attName, Loc.Get("AttachmentsView_Name"));
        AutomationProperties.SetAutomationId(_attName, "AttachmentsName");
        _attName.TextChanged += (_, _) => DebounceAttachments();
        _attView.Children.Add(_attName);

        var filters = new Grid { ColumnSpacing = 8 };
        filters.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        filters.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        _attKind = new ComboBox { MinWidth = 140 };
        foreach (var k in AttachmentKinds.Filters) _attKind.Items.Add(new ComboBoxItem { Content = SearchResults.KindLabel(k), Tag = k });
        _attKind.SelectedIndex = 0;
        AutomationProperties.SetName(_attKind, Loc.Get("AttachmentsView_Kind"));
        AutomationProperties.SetAutomationId(_attKind, "AttachmentsKind");
        _attKind.SelectionChanged += (_, _) => ReloadAttachments();
        filters.Children.Add(_attKind);
        _attFrom = new TextBox { PlaceholderText = Loc.Get("AttachmentsView_FromPlaceholder"), IsSpellCheckEnabled = false };
        AutomationProperties.SetName(_attFrom, Loc.Get("AttachmentsView_From"));
        AutomationProperties.SetAutomationId(_attFrom, "AttachmentsFrom");
        _attFrom.TextChanged += (_, _) => DebounceAttachments();
        Grid.SetColumn(_attFrom, 1);
        filters.Children.Add(_attFrom);
        Grid.SetRow(filters, 1);
        _attView.Children.Add(filters);

        _attList = new ListView { SelectionMode = ListViewSelectionMode.Single, IsItemClickEnabled = true, Margin = new Thickness(-8, 0, -4, 0) };
        AutomationProperties.SetName(_attList, Loc.Get("MailNav_Attachments"));
        AutomationProperties.SetAutomationId(_attList, "AttachmentsList");
        _attList.ItemClick += async (_, e) =>
        {
            if ((e.ClickedItem as FrameworkElement)?.Tag is AttachmentListItem a) await OpenListedAttachmentAsync(a);
        };
        _attList.ContextRequested += OnAttachmentRowContext;
        Grid.SetRow(_attList, 2);
        _attView.Children.Add(_attList);
        _attEmpty = new TextBlock
        {
            TextWrapping = TextWrapping.Wrap, TextAlignment = TextAlignment.Center, HorizontalAlignment = HorizontalAlignment.Center, VerticalAlignment = VerticalAlignment.Center,
            MaxWidth = 300, Foreground = Settings.SettingsUi.Res("TextFillColorSecondaryBrush"), Visibility = Visibility.Collapsed,
        };
        AutomationProperties.SetAutomationId(_attEmpty, "AttachmentsEmpty");
        AutomationProperties.SetLiveSetting(_attEmpty, Microsoft.UI.Xaml.Automation.Peers.AutomationLiveSetting.Polite);
        Grid.SetRow(_attEmpty, 2);
        _attView.Children.Add(_attEmpty);
        _attBusy = new ProgressRing { Width = 28, Height = 28, IsActive = false };
        Grid.SetRow(_attBusy, 2);
        _attView.Children.Add(_attBusy);

        Grid.SetRow(_attView, 1);
        ListPane.Children.Add(_attView);
    }

    private void DebounceAttachments()
    {
        _attDebounce?.Cancel();
        var cts = _attDebounce = new CancellationTokenSource();
        _ = Task.Delay(300, cts.Token).ContinueWith(t =>
        {
            if (!t.IsCanceled) DispatcherQueue.TryEnqueue(() => { if (!cts.IsCancellationRequested) ReloadAttachments(); });
        }, TaskScheduler.Default);
    }

    private AttachmentQuery AttachmentFilter() => new()
    {
        Kind = (_attKind?.SelectedItem as ComboBoxItem)?.Tag as string,
        From = _attFrom?.Text,
        Q = _attName?.Text,
        Space = _query.Space,
        Limit = 50,
    };

    private void ReloadAttachments()
    {
        if (_attList is null || _s.Api is not { } api) return;
        _attCts?.Cancel();
        var cts = _attCts = new CancellationTokenSource();
        _attLoaded = true;
        _attEmpty!.Visibility = Visibility.Collapsed;
        if (!HasCapability(SearchCapabilities.AttachmentList))
        {
            _attList.ItemsSource = null;
            ShowAttachmentsMessage(Loc.Get("AttachmentsView_Unavailable"));
            return;
        }
        var filter = AttachmentFilter();
        var filtered = filter.Kind is { } k && k != AttachmentKinds.All || !string.IsNullOrWhiteSpace(filter.From) || !string.IsNullOrWhiteSpace(filter.Q);
        var rows = _attRows = new AttachmentRows(cursor => api.GetAttachmentsAsync(filter with { Cursor = cursor }, cts.Token), AttachmentRow);
        rows.Failed += e =>
        {
            if (cts.IsCancellationRequested) return;
            if (rows.Count == 0) ShowAttachmentsMessage(Loc.Format("AttachmentsView_LoadFailed", SettingsText.ErrorText(e)));
            else ShowNote(Loc.Format("AttachmentsView_LoadFailed", SettingsText.ErrorText(e)), error: true);
        };
        _attList.ItemsSource = rows;
        _attBusy!.IsActive = true;
        _ = FirstAttachmentsPageAsync(rows, cts, filtered);
    }

    private async Task FirstAttachmentsPageAsync(AttachmentRows rows, CancellationTokenSource cts, bool filtered)
    {
        try
        {
            await rows.LoadFirstAsync();
            if (cts.IsCancellationRequested) return;
            Log.Info($"attachments: {rows.Count} listed");
            if (rows.Count == 0 && rows.Error is null)
                ShowAttachmentsMessage(filtered ? Loc.Get("AttachmentsView_EmptyFiltered") : Loc.Get("AttachmentsView_Empty"));
        }
        catch (OperationCanceledException)
        {
        }
        finally
        {
            if (_attCts == cts) _attBusy!.IsActive = false;
        }
    }

    private void ShowAttachmentsMessage(string text)
    {
        if (_attEmpty is null) return;
        _attEmpty.Text = text;
        _attEmpty.Visibility = Visibility.Visible;
    }

    /// <summary>One row: thumbnail or kind icon, file name, size and sender, subject and date.</summary>
    private FrameworkElement AttachmentRow(AttachmentListItem a)
    {
        var grid = new Grid { ColumnSpacing = 12, Padding = new Thickness(0, 6, 0, 6), Tag = a, Background = Ui.Transparent };
        grid.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        grid.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        grid.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        var tile = new Border
        {
            Width = 44, Height = 44, CornerRadius = new CornerRadius(6), VerticalAlignment = VerticalAlignment.Center,
            Background = Settings.SettingsUi.Res("SubtleFillColorSecondaryBrush"),
            Child = new FontIcon { Glyph = SearchResults.KindGlyph(a.Kind), FontSize = 20, Foreground = Settings.SettingsUi.Res("TextFillColorSecondaryBrush") },
        };
        grid.Children.Add(tile);
        if (a.Kind == AttachmentKinds.Image) _ = LoadAttachmentThumbAsync(a, tile);

        var name = string.IsNullOrWhiteSpace(a.Filename) ? Loc.Get("MailRead_Attachment") : a.Filename;
        var sender = a.From.Display;
        var text = new StackPanel { Spacing = 1, VerticalAlignment = VerticalAlignment.Center };
        text.Children.Add(new TextBlock { Text = name, Style = (Style)Application.Current.Resources["BodyStrongTextBlockStyle"], TextTrimming = TextTrimming.CharacterEllipsis, TextWrapping = TextWrapping.NoWrap });
        text.Children.Add(new TextBlock
        {
            Text = Loc.Format("AttachmentsView_SizeFrom", Ui.SizeText(a.SizeEstimated == true, a.Size), sender),
            Style = (Style)Application.Current.Resources["CaptionTextBlockStyle"], TextTrimming = TextTrimming.CharacterEllipsis, TextWrapping = TextWrapping.NoWrap,
        });
        var date = Ui.ShortDate(a.Date);
        var subject = string.IsNullOrWhiteSpace(a.Subject) ? Loc.Get("Mail_NoSubject") : a.Subject;
        text.Children.Add(new TextBlock
        {
            Text = $"{subject} · {date}", Style = (Style)Application.Current.Resources["CaptionTextBlockStyle"],
            Foreground = Settings.SettingsUi.Res("TextFillColorSecondaryBrush"), TextTrimming = TextTrimming.CharacterEllipsis, TextWrapping = TextWrapping.NoWrap,
        });
        Grid.SetColumn(text, 1);
        grid.Children.Add(text);

        var more = new Button { Content = new FontIcon { Glyph = "\uE712", FontSize = 14 }, Background = Ui.Transparent, BorderThickness = new Thickness(0), Padding = new Thickness(8), VerticalAlignment = VerticalAlignment.Center };
        AutomationProperties.SetName(more, Loc.Format("AttachmentsView_MoreFor", name));
        AutomationProperties.SetAutomationId(more, "AttachmentMore");
        ToolTipService.SetToolTip(more, Loc.Get("AttachmentsView_More"));
        more.Click += (_, _) => AttachmentMenu(a).ShowAt(more);
        Grid.SetColumn(more, 2);
        grid.Children.Add(more);
        AutomationProperties.SetName(grid, Loc.Format("AttachmentsView_ItemAutomation", name, Ui.SizeText(a.SizeEstimated == true, a.Size), sender, date));
        ToolTipService.SetToolTip(grid, $"{name}\n{subject}\n{sender} · {Ui.LongDate(a.Date)}");
        return grid;
    }

    private async Task LoadAttachmentThumbAsync(AttachmentListItem a, Border tile)
    {
        if (_s.Api is not { } api) return;
        var px = ListModel.ThumbSize(44, XamlRoot?.RasterizationScale ?? 1);
        try
        {
            using var ms = new MemoryStream();
            await api.DownloadAsync($"/api/v1/attachments/{Uri.EscapeDataString(a.Id)}?thumb={px}", ms);
            ms.Position = 0;
            var bmp = new BitmapImage { DecodePixelWidth = px, DecodePixelType = DecodePixelType.Physical };
            await bmp.SetSourceAsync(ms.AsRandomAccessStream());
            // White behind it: some pictures draw only black lines on nothing.
            tile.Background = new Microsoft.UI.Xaml.Media.SolidColorBrush(Microsoft.UI.Colors.White);
            tile.Child = new Image { Source = bmp, Stretch = Microsoft.UI.Xaml.Media.Stretch.UniformToFill };
        }
        catch (Exception e)
        {
            Log.Info($"attachments: thumb {Path.GetExtension(a.Filename)} failed: {e.Message}");
        }
    }

    private MenuFlyout AttachmentMenu(AttachmentListItem a)
    {
        var f = new MenuFlyout();
        f.Items.Add(Item(Loc.Get("MailRead_AttachmentOpen"), Glyph.NewWindow, () => OpenAttachmentAsync(a.AsAttachment()), auto: "AttachmentsOpen"));
        f.Items.Add(Item(Loc.Get("MailRead_AttachmentSaveAs"), Glyph.Save, () => SaveAttachmentAsAsync(a.AsAttachment()), auto: "AttachmentsSave"));
        f.Items.Add(Item(Loc.Get("AttachmentsView_Forward"), Glyph.Forward, () => ForwardAttachmentAsync(a), auto: "AttachmentsForward"));
        f.Items.Add(new MenuFlyoutSeparator());
        f.Items.Add(Item(Loc.Get("AttachmentsView_ShowMessage"), Glyph.Inbox, () => OpenThreadAsync(a.ThreadId), auto: "AttachmentsShowMessage"));
        return f;
    }

    private void OnAttachmentRowContext(UIElement sender, ContextRequestedEventArgs e)
    {
        var el = e.OriginalSource as FrameworkElement;
        var row = el;
        while (row is not null && row.Tag is not AttachmentListItem) row = (row as ContentControl)?.Content as FrameworkElement ?? row.Parent as FrameworkElement;
        if (row?.Tag is not AttachmentListItem a) return;
        e.Handled = true;
        var f = AttachmentMenu(a);
        if (e.TryGetPosition(sender, out var p)) f.ShowAt(sender, p);
        else f.ShowAt(row);
    }

    /// <summary>Pictures and PDFs in the preview, anything else in its Windows app.</summary>
    private async Task OpenListedAttachmentAsync(AttachmentListItem a)
    {
        Log.Info($"attachments: open {Path.GetExtension(a.Filename)}");
        var att = a.AsAttachment();
        if (new AttachmentItem(att).IsPreviewable) await ShowPreviewAsync(att);
        else await OpenAttachmentAsync(att);
    }

    /// <summary>Forward: the file is downloaded and uploaded again, then a new message opens with it attached.</summary>
    private async Task ForwardAttachmentAsync(AttachmentListItem a)
    {
        if (_s.Api is not { } api) return;
        var name = string.IsNullOrWhiteSpace(a.Filename) ? Loc.Get("MailRead_Attachment") : a.Filename;
        ShowNote(Loc.Format("AttachmentsView_Forwarding", name));
        try
        {
            using var ms = new MemoryStream();
            await api.DownloadAttachmentAsync(a.Id, ms);
            ms.Position = 0;
            var type = string.IsNullOrEmpty(a.ContentType) ? "application/octet-stream" : a.ContentType;
            if (await api.UploadAsync(ms, name, type, inline: false) is not System.Text.Json.Nodes.JsonObject upload)
                throw new PosternApiException(null, "invalid_response", Loc.Get("Api_UnexpectedAnswer"));
            Log.Info("attachments: forward " + Path.GetExtension(name));
            ComposeWindow.Open(_s, new ComposeRequest("mailto",
                Mailto: new Addresses.MailtoParts([], [], [], SearchResults.ForwardSubject(name), "", null),
                Uploads: [upload]));
        }
        catch (PosternApiException e)
        {
            Log.Info("attachments: forward failed: " + e.Message);
            ShowNote(Loc.Format("AttachmentsView_ForwardFailed", name, SettingsText.ErrorText(e)), error: true);
        }
    }
}

/// <summary>The attachment list's rows, a page at a time as the list scrolls (GET /attachments nextCursor).</summary>
internal sealed class AttachmentRows(Func<string?, Task<AttachmentPage>> load, Func<AttachmentListItem, FrameworkElement> row)
    : ObservableCollection<FrameworkElement>, ISupportIncrementalLoading
{
    private string? _next;
    private bool _started, _loading;
    private readonly HashSet<string> _seen = [];

    public PosternApiException? Error { get; private set; }
    public event Action<PosternApiException>? Failed;

    public bool HasMoreItems => _started && _next is not null && !_loading && Error is null;

    public async Task LoadFirstAsync()
    {
        _started = true;
        await LoadAsync(null);
    }

    public IAsyncOperation<LoadMoreItemsResult> LoadMoreItemsAsync(uint count) =>
        AsyncInfo.Run(async _ => new LoadMoreItemsResult { Count = _next is null || _loading ? 0 : await LoadAsync(_next) });

    private async Task<uint> LoadAsync(string? cursor)
    {
        _loading = true;
        try
        {
            var page = await load(cursor);
            var added = 0u;
            foreach (var a in page.Attachments)
            {
                if (!_seen.Add(a.Id)) continue;
                Add(row(a));
                added++;
            }
            _next = page.NextCursor;
            return added;
        }
        catch (OperationCanceledException)
        {
            // Filters changed: this list is being replaced.
            _next = null;
            return 0;
        }
        catch (PosternApiException e)
        {
            Error = e;
            Log.Info("attachments: " + e.Message);
            Failed?.Invoke(e);
            return 0;
        }
        finally
        {
            _loading = false;
        }
    }
}
