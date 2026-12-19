namespace Postern.Core.Rendering;

/// <summary>Text size of the reading pane (Ctrl+plus, Ctrl+minus, Ctrl+0), in the steps browsers use.</summary>
public static class TextZoom
{
    public static readonly IReadOnlyList<double> Steps = [0.5, 0.67, 0.75, 0.8, 0.9, 1, 1.1, 1.25, 1.5, 1.75, 2, 2.5, 3];

    /// <summary>The next step up (<paramref name="direction"/> 1) or down (-1) from <paramref name="current"/>; 0 resets to 100 %.</summary>
    public static double Step(double current, int direction)
    {
        if (direction == 0) return 1;
        if (direction > 0)
        {
            foreach (var s in Steps)
                if (s > current + 0.001) return s;
            return Steps[^1];
        }
        for (var i = Steps.Count - 1; i >= 0; i--)
            if (Steps[i] < current - 0.001) return Steps[i];
        return Steps[0];
    }

    /// <summary>A stored value, or 100 % when it is missing or out of range.</summary>
    public static double Clamp(double value) => value is >= 0.5 and <= 3 ? value : 1;

    /// <summary>"125 %" for the menu.</summary>
    public static string Percent(double zoom) => Math.Round(zoom * 100).ToString(System.Globalization.CultureInfo.InvariantCulture) + " %";
}
