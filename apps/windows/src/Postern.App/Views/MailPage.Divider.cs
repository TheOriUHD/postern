using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Postern.App.Services.Desktop;
using Postern.Core.State;

namespace Postern.App.Views;

/// <summary>
/// The divider between list and message. It stops before either gets too small to use, and a
/// double-click brings the usual division back. The choice is kept on this computer, one for the
/// message beside the list (rows and table apart) and one for below.
/// </summary>
public sealed partial class MailPage
{
    /// <summary>The narrowest list of rows, and the least height of list and message above each other.</summary>
    private const double MinRows = 300, MinListHeight = 200, MinReaderHeight = 240;

    private bool _dividing;

    private string DivisionKey => _paneMode == "bottom" ? "below" : _columnsPane == true ? "table" : "rows";

    private void InitDivider()
    {
        PaneDivider.PointerEntered += (_, _) => PaneDivider.Lit = true;
        PaneDivider.PointerExited += (_, _) => PaneDivider.Lit = _dividing;
        PaneDivider.PointerPressed += (_, e) =>
        {
            if (!e.GetCurrentPoint(PaneDivider).Properties.IsLeftButtonPressed) return;
            _dividing = PaneDivider.CapturePointer(e.Pointer);
            e.Handled = true;
        };
        PaneDivider.PointerMoved += (_, e) =>
        {
            if (!_dividing) return;
            var p = e.GetCurrentPoint(RootGrid).Position;
            var (at, room) = _paneMode == "bottom"
                ? (p.Y - ListPane.TransformToVisual(RootGrid).TransformPoint(new(0, 0)).Y, PanesHeight)
                : (p.X - RootGrid.ColumnDefinitions[0].ActualWidth, PanesWidth);
            if (room <= 0) return;
            _division[DivisionKey] = Math.Clamp(at / room, 0.05, 0.95);
            SizePanes();
        };
        PaneDivider.PointerReleased += (_, e) => PaneDivider.ReleasePointerCapture(e.Pointer);
        PaneDivider.PointerCaptureLost += (_, _) =>
        {
            if (!_dividing) return;
            _dividing = false;
            PaneDivider.Lit = false;
            DesktopSettings.Division = _division;
        };
        PaneDivider.DoubleTapped += (_, _) =>
        {
            _division.Remove(DivisionKey);
            DesktopSettings.Division = _division;
            SizePanes();
        };
    }

    private readonly Dictionary<string, double> _division = DesktopSettings.Division;

    private double PanesWidth => RootGrid.ActualWidth - RootGrid.ColumnDefinitions[0].Width.Value;
    private double PanesHeight => ListRow.ActualHeight + ReaderRow.ActualHeight;

    /// <summary>List and message as divided here, within what each needs.</summary>
    private void SizePanes()
    {
        SizeListColumn();
        if (_paneMode != "bottom") return;
        var height = PanesHeight;
        if (!_division.TryGetValue("below", out var share) || height <= 0) share = 0.4;
        else share = Math.Clamp(share * height, MinListHeight, Math.Max(MinListHeight, height - MinReaderHeight)) / height;
        ListRow.Height = new GridLength(share, GridUnitType.Star);
        ReaderRow.Height = new GridLength(1 - share, GridUnitType.Star);
    }

    /// <summary>Where the divider lies in this layout; gone where there is one pane only.</summary>
    private void PlaceDivider()
    {
        PaneDivider.Visibility = _paneMode == "off" ? Visibility.Collapsed : Visibility.Visible;
        var below = _paneMode == "bottom";
        PaneDivider.Upright = !below;
        Grid.SetRow(PaneDivider, below ? 2 : 1);
        Grid.SetColumn(PaneDivider, below ? 1 : 2);
        Grid.SetColumnSpan(PaneDivider, below ? 2 : 1);
        (PaneDivider.Width, PaneDivider.Height) = below ? (double.NaN, 10.0) : (10.0, double.NaN);
        PaneDivider.HorizontalAlignment = below ? HorizontalAlignment.Stretch : HorizontalAlignment.Left;
        PaneDivider.VerticalAlignment = below ? VerticalAlignment.Top : VerticalAlignment.Stretch;
        PaneDivider.Margin = below ? new Thickness(0, -5, 8, 0) : new Thickness(-5, 0, 0, 8);
    }
}
