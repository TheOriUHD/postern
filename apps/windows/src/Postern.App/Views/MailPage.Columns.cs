using System.Text.Json.Nodes;
using Microsoft.UI.Input;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Input;
using Microsoft.UI.Xaml.Media;
using Microsoft.UI.Xaml.Shapes;
using Postern.App.Services;
using Postern.Core.Localization;
using Postern.Core.Models;
using Postern.Core.State;
using Windows.Foundation;

namespace Postern.App.Views;

/// <summary>
/// The column layout of the list (capability "listColumns"), like a Windows details view: a header
/// that sorts on a click, reorders by dragging, resizes at the column's edge and offers the columns
/// on a right-click; the rows are the same ListView with a one-line template. Order and visibility
/// sync (settings.account.listColumns), widths stay on this computer.
/// </summary>
public sealed partial class MailPage
{
    private readonly ColumnLayout _columnLayout = new();
    private Dictionary<string, double>? _columnWidths;
    private bool _columnsOn;
    private string _headerKey = "";
    private double _rowInset, _rowWidth;
    private bool _columnsQueued;
    private bool? _columnsPane;
    // A header being dragged (to reorder) or a grip (to resize).
    private string? _dragColumn;
    private double _dragStart, _dragStartWidth, _dragAt;
    private bool _dragged;
    private Rectangle? _dropLine;
    private string? _resizing;

    private bool HasColumns => _s.Has(ColumnModel.Capability);

    private static string ColumnsFile => System.IO.Path.Combine(AppPaths.Root, "columns.json");

    private Dictionary<string, double> ColumnWidths
    {
        get
        {
            if (_columnWidths is not null) return _columnWidths;
            string? json = null;
            try
            {
                if (File.Exists(ColumnsFile)) json = File.ReadAllText(ColumnsFile);
            }
            catch (Exception e) when (e is IOException or UnauthorizedAccessException)
            {
                Log.Info("columns: widths: " + e.Message);
            }
            return _columnWidths = ColumnModel.ParseWidths(json);
        }
    }

    private void SaveColumnWidths()
    {
        try
        {
            Directory.CreateDirectory(AppPaths.Root);
            File.WriteAllText(ColumnsFile, ColumnModel.WriteWidths(ColumnWidths));
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            Log.Info("columns: widths not saved: " + e.Message);
        }
    }

    private void InitColumns()
    {
        ListPane.SizeChanged += (_, _) => QueueColumns();
        ThreadList.RegisterPropertyChangedCallback(ListViewBase.SelectionModeProperty, (_, _) => QueueColumns());
    }

    private void OnColumnRowSizeChanged(object sender, SizeChangedEventArgs e) => QueueColumns();

    private void QueueColumns()
    {
        if (_columnsQueued) return;
        _columnsQueued = true;
        DispatcherQueue.TryEnqueue(() =>
        {
            _columnsQueued = false;
            UpdateColumns();
        });
    }

    /// <summary>With the pane on the right the table needs more than the list's usual 380 pixels.</summary>
    private void ApplyColumnsPane()
    {
        if (!_readingInit) return;
        var wide = _ls.ListLayout == "columns" && HasColumns && _paneMode == "right";
        if (_columnsPane == wide) return;
        _columnsPane = wide;
        RootGrid.ColumnDefinitions[1].Width = wide ? new GridLength(5, GridUnitType.Star) : new GridLength(380);
        RootGrid.ColumnDefinitions[2].Width = wide ? new GridLength(4, GridUnitType.Star) : new GridLength(1, GridUnitType.Star);
    }

    /// <summary>Rows or columns (the setting, the capability and the room), then the positions.</summary>
    private void UpdateColumns()
    {
        var width = ListPane.ActualWidth;
        // A hidden list (reading with the pane off) keeps what it had.
        if (width <= 0) return;
        var on = _ls.ListLayout == "columns" && HasColumns && width >= ColumnModel.RowsBelow;
        if (on != _columnsOn)
        {
            _columnsOn = on;
            _headerKey = "";
            Log.Info("list: " + (on ? "columns" : "rows"));
            ApplyRowTemplate();
        }
        var show = on && !IsSpecialView && !IsAttachmentsView;
        ColumnHeader.Visibility = show ? Visibility.Visible : Visibility.Collapsed;
        ThreadList.Margin = new Thickness(0, show ? 28 : 0, 0, 0);
        if (!show) return;

        var cells = VisibleCells().FirstOrDefault(c => c.ActualWidth > 0);
        if (cells is not null)
        {
            _rowInset = cells.TransformToVisual(ThreadList).TransformPoint(new Point(0, 0)).X;
            _rowWidth = cells.ActualWidth;
        }
        else
        {
            _rowInset = 0;
            _rowWidth = Math.Max(0, ThreadList.ActualWidth > 0 ? ThreadList.ActualWidth : width - 2);
        }
        var shown = ColumnModel.Shown(_ls.Columns, width);
        _columnLayout.Slots = ColumnModel.Layout(shown, ColumnWidths, _rowWidth);
        foreach (var c in VisibleCells()) c.Layout = _columnLayout;
        UpdateColumnHeader();
    }

    private IEnumerable<ColumnsPanel> VisibleCells()
    {
        if (ThreadList.ItemsPanelRoot is not { } panel) yield break;
        foreach (var c in panel.Children.OfType<ListViewItem>())
            if (c.ContentTemplateRoot is FrameworkElement root && root.FindName("Cells") is ColumnsPanel cells)
                yield return cells;
    }

    // ───────────────────────────────────────── header ──

    private string ColumnTitle(string id) => id switch
    {
        ColumnModel.Flag => Loc.Get("Column_Flag"),
        ColumnModel.Attachment => Loc.Get("Column_Attachment"),
        ColumnModel.From => Loc.Get(InSentView ? "Column_To" : "Column_From"),
        ColumnModel.Subject => Loc.Get("Column_Subject"),
        ColumnModel.Tags => Loc.Get("Column_Tags"),
        ColumnModel.Date => Loc.Get("Column_Date"),
        ColumnModel.Mailbox => Loc.Get("Column_Mailbox"),
        ColumnModel.Size => Loc.Get("Column_Size"),
        _ => "",
    };

    private static bool Sortable(string id) => id is ColumnModel.Date or ColumnModel.From or ColumnModel.Subject or ColumnModel.Size;

    private bool InSentView => _query.View == "sent" || _query.View.StartsWith("folder:", StringComparison.Ordinal) && _s.State.Folder(_query.View[7..])?.Role == FolderRoles.Sent;

    private void UpdateColumnHeader()
    {
        var shown = _columnLayout.Slots.Where(s => s.Id != ColumnModel.Dot).Select(s => s.Id).ToList();
        var key = string.Join("|", _columnLayout.Slots.Select(s => $"{s.Id}:{s.X:0}:{s.Width:0}")) + $"|{_rowInset:0}|{_ls.SortBy}|{_ls.SortOrder}|{InSentView}|{HasListPower}";
        if (key == _headerKey) return;
        // While a header or grip is held the buttons must stay the same objects (pointer capture).
        if (_dragColumn is not null || _resizing is not null)
        {
            PlaceHeader();
            return;
        }
        _headerKey = key;
        // A header button that had the focus is replaced: its successor takes it, or Windows would
        // move it on to the search box.
        var focused = XamlRoot is null ? null : FocusManager.GetFocusedElement(XamlRoot) as Button;
        var keep = focused is not null && ColumnHeaderCells.Children.Contains(focused) ? (Id: focused.Tag as string, focused.FocusState) : default;
        if (keep.Id is not null) ThreadList.Focus(FocusState.Programmatic);
        ColumnHeaderCells.Children.Clear();
        _dropLine = null;
        foreach (var slot in _columnLayout.Slots.Where(s => s.Id != ColumnModel.Dot))
            ColumnHeaderCells.Children.Add(HeaderCell(slot.Id));
        for (var i = 0; i < shown.Count; i++)
            if (ColumnModel.ResizeTarget(shown, i) is { } target)
                ColumnHeaderCells.Children.Add(Grip(shown[i], target.Id, target.Sign));
        PlaceHeader();
        if (keep.Id is not null && keep.FocusState == FocusState.Keyboard && ColumnHeaderCells.Children.OfType<Button>().FirstOrDefault(b => Equals(b.Tag, keep.Id)) is { } again)
            DispatcherQueue.TryEnqueue(() => again.Focus(FocusState.Keyboard));
    }

    private void PlaceHeader()
    {
        var slots = _columnLayout.Slots.ToDictionary(s => s.Id);
        foreach (var e in ColumnHeaderCells.Children.OfType<FrameworkElement>())
        {
            if (e is Button { Tag: string id } && slots.TryGetValue(id, out var s))
            {
                Canvas.SetLeft(e, _rowInset + s.X);
                e.Width = s.Width;
            }
            else if (e is ColumnGrip { Tag: string left } && slots.TryGetValue(left, out var l))
                Canvas.SetLeft(e, _rowInset + l.X + l.Width - 4);
        }
    }

    private Button HeaderCell(string id)
    {
        var title = ColumnTitle(id);
        var sorted = Sortable(id) && _ls.SortBy == id;
        var content = new ShrinkPanel { Keep = 40 };
        if (id is ColumnModel.Flag or ColumnModel.Attachment)
            content.Children.Add(new FontIcon { Glyph = id == ColumnModel.Flag ? "\uE7C1" : "\uE723", FontSize = 12 });
        else
        {
            var text = new TextBlock { Text = title, FontSize = 12, TextTrimming = TextTrimming.CharacterEllipsis };
            ShrinkPanel.SetShrinks(text, true);
            content.Children.Add(text);
        }
        if (sorted)
            content.Children.Add(new FontIcon { Glyph = _ls.SortOrder == "asc" ? "\uE70E" : "\uE70D", FontSize = 8, Margin = new Thickness(5, 3, 0, 0) });
        var icon = id is ColumnModel.Flag or ColumnModel.Attachment;
        var b = new Button
        {
            Tag = id, Content = content, Height = 26, MinWidth = 0, MinHeight = 0, CornerRadius = new CornerRadius(3),
            Padding = new Thickness(icon ? 0 : 6, 0, icon ? 0 : 6, 0), BorderThickness = new Thickness(0), Background = Ui.Transparent,
            HorizontalContentAlignment = icon ? HorizontalAlignment.Center : id == ColumnModel.Size ? HorizontalAlignment.Right : HorizontalAlignment.Left,
        };
        var name = sorted ? $"{title}, {ListPower.OrderLabel(id, _ls.SortOrder)}" : title;
        AutomationProperties.SetName(b, name);
        AutomationProperties.SetAutomationId(b, "Column-" + id);
        ToolTipService.SetToolTip(b, name);
        b.Click += (_, _) =>
        {
            if (_dragged || !Sortable(id) || !HasListPower) return;
            _ = SetSortAsync(id, _ls.SortBy == id ? (_ls.SortOrder == "asc" ? "desc" : "asc") : ListPower.NaturalOrder(id));
        };
        // The button marks the pointer events as handled: listen all the same.
        b.AddHandler(PointerPressedEvent, new PointerEventHandler((_, e) =>
        {
            _dragged = false;
            var p = e.GetCurrentPoint(ColumnHeaderCells);
            if (!p.Properties.IsLeftButtonPressed) return;
            _dragColumn = id;
            _dragStart = _dragAt = p.Position.X;
        }), true);
        b.AddHandler(PointerMovedEvent, new PointerEventHandler((_, e) =>
        {
            if (_dragColumn != id) return;
            var x = e.GetCurrentPoint(ColumnHeaderCells).Position.X;
            if (!_dragged && Math.Abs(x - _dragStart) < 6) return;
            _dragged = true;
            _dragAt = x;
            b.Opacity = 0.55;
            ShowDropLine(x);
        }), true);
        // The button gives up its capture before "released" arrives, so either one ends the drag.
        b.AddHandler(PointerReleasedEvent, new PointerEventHandler((_, _) => EndColumnDrag(b)), true);
        b.AddHandler(PointerCaptureLostEvent, new PointerEventHandler((_, _) => EndColumnDrag(b)), true);
        return b;
    }

    /// <summary>The column the dragged one would go in front of at this position (null: the end), and where the line goes.</summary>
    private (string? Before, double X) DropPlace(double x)
    {
        var slots = _columnLayout.Slots.Where(s => s.Id != ColumnModel.Dot).ToList();
        foreach (var s in slots)
            if (x < _rowInset + s.X + s.Width / 2) return (s.Id, _rowInset + s.X);
        var last = slots[^1];
        return (null, _rowInset + last.X + last.Width - 2);
    }

    private void ShowDropLine(double x)
    {
        if (_dropLine is null)
        {
            _dropLine = new Rectangle { Width = 2, Height = 26, Fill = (Brush)Application.Current.Resources["AccentFillColorDefaultBrush"], IsHitTestVisible = false };
            Canvas.SetZIndex(_dropLine, 10);
            ColumnHeaderCells.Children.Add(_dropLine);
        }
        Canvas.SetLeft(_dropLine, DropPlace(x).X);
    }

    private void EndColumnDrag(Button b)
    {
        if (_dragColumn is not { } id || !Equals(b.Tag, id)) return;
        _dragColumn = null;
        b.Opacity = 1;
        if (_dropLine is not null) ColumnHeaderCells.Children.Remove(_dropLine);
        _dropLine = null;
        if (!_dragged) return;
        var order = ColumnModel.Move(_ls.Columns, id, DropPlace(_dragAt).Before);
        if (!order.SequenceEqual(_ls.Columns)) _ = SaveColumnsAsync(order);
    }

    private ColumnGrip Grip(string leftOf, string column, int sign)
    {
        var grip = new ColumnGrip { Tag = leftOf, Width = 9, Height = 26 };
        grip.Children.Add(new Rectangle { Width = 1, Margin = new Thickness(0, 5, 0, 5), HorizontalAlignment = HorizontalAlignment.Center, Fill = (Brush)Application.Current.Resources["DividerStrokeColorDefaultBrush"] });
        Canvas.SetZIndex(grip, 5);
        AutomationProperties.SetAutomationId(grip, "ColumnGrip-" + column);
        grip.PointerPressed += (_, e) =>
        {
            if (!e.GetCurrentPoint(grip).Properties.IsLeftButtonPressed) return;
            _resizing = column;
            _dragStart = e.GetCurrentPoint(ColumnHeaderCells).Position.X;
            _dragStartWidth = _columnLayout.Slots.FirstOrDefault(s => s.Id == column).Width;
            grip.CapturePointer(e.Pointer);
            e.Handled = true;
        };
        grip.PointerMoved += (_, e) =>
        {
            if (_resizing != column) return;
            var dx = e.GetCurrentPoint(ColumnHeaderCells).Position.X - _dragStart;
            // Never so wide that subject goes under its minimum.
            var others = _columnLayout.Slots.Where(s => s.Id != column && s.Id != ColumnModel.Subject).Sum(s => s.Width);
            var max = Math.Max(ColumnModel.MinWidth(column), _rowWidth - others - ColumnModel.SubjectMin);
            ColumnWidths[column] = Math.Min(max, ColumnModel.Clamp(column, _dragStartWidth + sign * dx));
            UpdateColumns();
        };
        grip.PointerReleased += (_, e) => grip.ReleasePointerCapture(e.Pointer);
        grip.PointerCaptureLost += (_, _) =>
        {
            if (_resizing != column) return;
            _resizing = null;
            SaveColumnWidths();
            _headerKey = "";
            UpdateColumns();
        };
        grip.DoubleTapped += (_, _) =>
        {
            ColumnWidths.Remove(column);
            SaveColumnWidths();
            UpdateColumns();
        };
        return grip;
    }

    private void OnColumnHeaderContext(UIElement sender, ContextRequestedEventArgs e)
    {
        e.Handled = true;
        var menu = new MenuFlyout();
        foreach (var id in ColumnModel.All)
        {
            var item = new ToggleMenuFlyoutItem { Text = ColumnTitle(id), IsChecked = _ls.Columns.Contains(id), IsEnabled = id != ColumnModel.Subject };
            AutomationProperties.SetAutomationId(item, "ColumnToggle-" + id);
            var id1 = id;
            item.Click += (_, _) => _ = SaveColumnsAsync(ColumnModel.Toggle(_ls.Columns, id1));
            menu.Items.Add(item);
        }
        menu.Items.Add(new MenuFlyoutSeparator());
        var reset = new MenuFlyoutItem { Text = Loc.Get("Column_Reset") };
        AutomationProperties.SetAutomationId(reset, "ColumnReset");
        reset.Click += (_, _) =>
        {
            ColumnWidths.Clear();
            SaveColumnWidths();
            _ = SaveColumnsAsync(ColumnModel.Default);
            UpdateColumns();
        };
        menu.Items.Add(reset);
        if (e.TryGetPosition(ColumnHeader, out var p)) menu.ShowAt(ColumnHeader, new Microsoft.UI.Xaml.Controls.Primitives.FlyoutShowOptions { Position = p });
        else menu.ShowAt(e.OriginalSource as FrameworkElement ?? ColumnHeader);
    }

    private Task SaveColumnsAsync(IReadOnlyList<string> order)
    {
        Log.Info("list: columns " + string.Join(",", order));
        return SetListSettingAsync("listColumns", new JsonArray(order.Select(c => (JsonNode?)JsonValue.Create(c)).ToArray()));
    }
}
