using Microsoft.UI.Input;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Postern.Core.State;
using Windows.Foundation;

namespace Postern.App.Views;

/// <summary>The table's current positions, shared by the header and every row.</summary>
public sealed class ColumnLayout
{
    public IReadOnlyList<ColumnSlot> Slots { get; set; } = [];
    /// <summary>Columns without room whose mark stands behind the subject.</summary>
    public IReadOnlySet<string> Beside { get; set; } = new HashSet<string>();
}

/// <summary>
/// One row of the column layout: each child sits in the column named by <see cref="ColumnProperty"/>.
/// "row" spans the whole row (the row colour), "hover" sits at its right edge (the quick actions).
/// </summary>
public sealed partial class ColumnsPanel : Panel
{
    public static readonly DependencyProperty ColumnProperty =
        DependencyProperty.RegisterAttached("Column", typeof(string), typeof(ColumnsPanel), new PropertyMetadata(""));

    public static string GetColumn(DependencyObject o) => (string)o.GetValue(ColumnProperty);
    public static void SetColumn(DependencyObject o, string value) => o.SetValue(ColumnProperty, value);

    /// <summary>On a mark behind the subject: the column it stands for (<see cref="ColumnLayout.Beside"/>).</summary>
    public static readonly DependencyProperty BesideProperty =
        DependencyProperty.RegisterAttached("Beside", typeof(string), typeof(ColumnsPanel), new PropertyMetadata(""));

    public static string GetBeside(DependencyObject o) => (string)o.GetValue(BesideProperty);
    public static void SetBeside(DependencyObject o, string value) => o.SetValue(BesideProperty, value);

    private List<FrameworkElement>? _marks;

    /// <summary>The holders of the marks; the marks themselves show by what the message has.</summary>
    private List<FrameworkElement> Marks => _marks ??= Children.OfType<Panel>().SelectMany(p => p.Children.OfType<Panel>())
        .SelectMany(p => p.Children.OfType<FrameworkElement>()).Where(e => GetBeside(e).Length > 0).ToList();

    private ColumnLayout? _layout;

    public ColumnLayout? Layout
    {
        get => _layout;
        set
        {
            _layout = value;
            foreach (var m in Marks) m.Visibility = value?.Beside.Contains(GetBeside(m)) == true ? Visibility.Visible : Visibility.Collapsed;
            InvalidateMeasure();
            InvalidateArrange();
        }
    }

    private ColumnSlot? Slot(string id)
    {
        foreach (var s in _layout?.Slots ?? [])
            if (s.Id == id) return s;
        return null;
    }

    protected override Size MeasureOverride(Size available)
    {
        var height = double.IsFinite(Height) ? Height : 28;
        var width = double.IsFinite(available.Width) ? available.Width : 0;
        foreach (var child in Children)
        {
            var id = GetColumn(child);
            var w = id is "row" ? width : id is "hover" ? double.PositiveInfinity : Slot(id)?.Width ?? 0;
            child.Measure(new Size(w, height));
        }
        return new Size(width, height);
    }

    protected override Size ArrangeOverride(Size final)
    {
        foreach (var child in Children)
        {
            var id = GetColumn(child);
            if (id is "row") child.Arrange(new Rect(0, 0, final.Width, final.Height));
            else if (id is "hover") child.Arrange(new Rect(Math.Max(0, final.Width - child.DesiredSize.Width - 4), 0, child.DesiredSize.Width, final.Height));
            else if (Slot(id) is { Width: > 0 } s) child.Arrange(new Rect(s.X, 0, s.Width, final.Height));
            // A column that is switched off: far outside the row, where the list clips it.
            else child.Arrange(new Rect(-20000, 0, 0, 0));
        }
        return final;
    }
}

/// <summary>
/// A line of parts next to each other where one of them (<see cref="ShrinksProperty"/>) gets what
/// the others leave, so it trims with an ellipsis and what follows stays right behind it. A part
/// marked <see cref="OptionalProperty"/> (the word "Possible scam") is left out when keeping it would
/// squeeze the shrinking part below <see cref="Keep"/>.
/// </summary>
public sealed partial class ShrinkPanel : Panel
{
    public static readonly DependencyProperty ShrinksProperty =
        DependencyProperty.RegisterAttached("Shrinks", typeof(bool), typeof(ShrinkPanel), new PropertyMetadata(false));
    public static readonly DependencyProperty OptionalProperty =
        DependencyProperty.RegisterAttached("Optional", typeof(bool), typeof(ShrinkPanel), new PropertyMetadata(false));

    public static bool GetShrinks(DependencyObject o) => (bool)o.GetValue(ShrinksProperty);
    public static void SetShrinks(DependencyObject o, bool value) => o.SetValue(ShrinksProperty, value);
    public static bool GetOptional(DependencyObject o) => (bool)o.GetValue(OptionalProperty);
    public static void SetOptional(DependencyObject o, bool value) => o.SetValue(OptionalProperty, value);

    public double Keep { get; set; } = 100;

    private bool _dropOptional;

    protected override Size MeasureOverride(Size available)
    {
        double fixedWidth = 0, optional = 0, height = 0;
        foreach (var c in Children.Where(c => !GetShrinks(c)))
        {
            c.Measure(new Size(double.PositiveInfinity, available.Height));
            if (GetOptional(c)) optional += c.DesiredSize.Width;
            else fixedWidth += c.DesiredSize.Width;
            height = Math.Max(height, c.DesiredSize.Height);
        }
        var total = fixedWidth + optional;
        foreach (var c in Children.Where(GetShrinks))
        {
            _dropOptional = false;
            if (optional > 0 && double.IsFinite(available.Width))
            {
                c.Measure(new Size(double.PositiveInfinity, available.Height));
                _dropOptional = available.Width - fixedWidth - optional < Math.Min(c.DesiredSize.Width, Keep);
                if (_dropOptional) total = fixedWidth;
            }
            c.Measure(new Size(Math.Max(0, available.Width - total), available.Height));
            total += c.DesiredSize.Width;
            height = Math.Max(height, c.DesiredSize.Height);
        }
        return new Size(double.IsFinite(available.Width) ? Math.Min(total, available.Width) : total, height);
    }

    protected override Size ArrangeOverride(Size final)
    {
        var x = 0d;
        foreach (var c in Children)
        {
            if (_dropOptional && GetOptional(c))
            {
                c.Arrange(new Rect(-20000, 0, 0, 0));
                continue;
            }
            var w = c.DesiredSize.Width;
            c.Arrange(new Rect(x, 0, w, final.Height));
            x += w;
        }
        return final;
    }
}

/// <summary>The strip on a column's edge that resizes it: the west-east pointer.</summary>
public sealed partial class ColumnGrip : Grid
{
    public ColumnGrip()
    {
        Background = Ui.Transparent;
        ProtectedCursor = InputSystemCursor.Create(InputSystemCursorShape.SizeWestEast);
    }
}

/// <summary>The gap between list and message, to drag.</summary>
public sealed partial class PaneGrip : Grid
{
    private readonly Microsoft.UI.Xaml.Shapes.Rectangle _line;
    private bool _upright = true;

    public PaneGrip()
    {
        Background = Ui.Transparent;
        _line = new() { RadiusX = 1.5, RadiusY = 1.5, Opacity = 0, IsHitTestVisible = false, OpacityTransition = new ScalarTransition { Duration = TimeSpan.FromMilliseconds(120) } };
        Children.Add(_line);
        Upright = true;
        ActualThemeChanged += (_, _) => Paint();
        Loaded += (_, _) => Paint();
    }

    private void Paint() => _line.Fill = (Microsoft.UI.Xaml.Media.Brush)Application.Current.Resources["ControlStrongFillColorDefaultBrush"];

    /// <summary>Between two panes side by side; otherwise between one above and one below.</summary>
    public bool Upright
    {
        get => _upright;
        set
        {
            _upright = value;
            (_line.Width, _line.Height) = value ? (3, 40) : (40, 3);
            _line.HorizontalAlignment = HorizontalAlignment.Center;
            _line.VerticalAlignment = VerticalAlignment.Center;
            ProtectedCursor = InputSystemCursor.Create(value ? InputSystemCursorShape.SizeWestEast : InputSystemCursorShape.SizeNorthSouth);
        }
    }

    public bool Lit { set => _line.Opacity = value ? 1 : 0; }
}
