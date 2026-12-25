using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media;
using Postern.App.Views.Settings;
using Windows.Foundation;

namespace Postern.App.Views.Compose;

/// <summary>
/// Lays children out left to right and wraps them onto new lines (recipient chips). The last
/// child (the text box) takes what is left of its line, so typing continues after the chips.
/// Children are centred on their line.
/// </summary>
public sealed partial class WrapPanel : Panel
{
    public double HorizontalSpacing { get; set; } = 4;
    public double VerticalSpacing { get; set; } = 4;
    /// <summary>The last child takes the rest of its line (the recipient text box); off for plain rows of links.</summary>
    public bool StretchLast { get; set; } = true;

    private List<(int Start, int End, double Height)> Lines(double width)
    {
        var lines = new List<(int, int, double)>();
        double x = 0, h = 0;
        var start = 0;
        for (var i = 0; i < Children.Count; i++)
        {
            var d = Children[i].DesiredSize;
            if (i > start && x + d.Width > width)
            {
                lines.Add((start, i, h));
                start = i;
                x = 0;
                h = 0;
            }
            x += d.Width + HorizontalSpacing;
            h = Math.Max(h, d.Height);
        }
        if (Children.Count > start) lines.Add((start, Children.Count, h));
        return lines;
    }

    protected override Size MeasureOverride(Size available)
    {
        var width = double.IsInfinity(available.Width) ? 100000 : available.Width;
        foreach (var c in Children) c.Measure(new Size(width, available.Height));
        var lines = Lines(width);
        var height = lines.Sum(l => l.Height) + Math.Max(0, lines.Count - 1) * VerticalSpacing;
        var used = lines.Count == 0 ? 0 : lines.Max(l => Enumerable.Range(l.Start, l.End - l.Start).Sum(i => Children[i].DesiredSize.Width + HorizontalSpacing));
        return new Size(double.IsInfinity(available.Width) ? used : available.Width, height);
    }

    protected override Size ArrangeOverride(Size final)
    {
        double y = 0;
        foreach (var (start, end, height) in Lines(final.Width))
        {
            double x = 0;
            for (var i = start; i < end; i++)
            {
                var c = Children[i];
                var d = c.DesiredSize;
                var w = StretchLast && i == Children.Count - 1 ? Math.Max(d.Width, final.Width - x) : d.Width;
                c.Arrange(new Rect(x, y + (height - d.Height) / 2, Math.Max(0, w), d.Height));
                x += d.Width + HorizontalSpacing;
            }
            y += height + VerticalSpacing;
        }
        return final;
    }
}

/// <summary>
/// Theme brushes set from code (code can't use {ThemeResource}): remembered per element and set
/// again when the window's theme changes. See <see cref="SettingsUi.Res"/>.
/// </summary>
internal sealed class ThemeBrushes
{
    private readonly List<(WeakReference<DependencyObject> Target, DependencyProperty Property, string Key)> _set = [];

    public T Set<T>(T target, DependencyProperty property, string key) where T : DependencyObject
    {
        target.SetValue(property, SettingsUi.Res(key));
        _set.Add((new WeakReference<DependencyObject>(target), property, key));
        return target;
    }

    public void Refresh()
    {
        _set.RemoveAll(x => !x.Target.TryGetTarget(out _));
        foreach (var (t, p, k) in _set)
            if (t.TryGetTarget(out var o)) o.SetValue(p, SettingsUi.Res(k));
    }

    /// <summary>Makes a TextBox or AutoSuggestBox borderless and transparent (fields in a card, like Outlook's).</summary>
    public static void Flat(FrameworkElement box)
    {
        var clear = new SolidColorBrush(Microsoft.UI.Colors.Transparent);
        foreach (var key in new[]
        {
            "TextControlBackground", "TextControlBackgroundPointerOver", "TextControlBackgroundFocused", "TextControlBackgroundDisabled",
            "TextControlBorderBrush", "TextControlBorderBrushPointerOver", "TextControlBorderBrushFocused", "TextControlBorderBrushDisabled",
        })
            box.Resources[key] = clear;
    }
}
