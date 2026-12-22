using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Automation.Peers;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Documents;
using Microsoft.UI.Xaml.Media;
using Windows.UI;

namespace Postern.App.Views;

/// <summary>
/// The Postern+ wordmark: "Postern" in the title font and weight, then "+" in yellow, no space.
/// The yellow is the theme resource PosternPlusBrush (App.xaml: #F5C518 dark, #B38600 light) for
/// the theme this control is shown in; high contrast keeps the system text colour. Read as "Postern+".
/// </summary>
public sealed class PlusWordmark : UserControl
{
    private static readonly Color DarkYellow = Color.FromArgb(0xFF, 0xF5, 0xC5, 0x18);
    private static readonly Color LightYellow = Color.FromArgb(0xFF, 0xB3, 0x86, 0x00);

    private readonly Run _plus = new() { Text = "+" };

    public PlusWordmark() : this(20) { }

    /// <param name="size">Font size of the whole mark.</param>
    public PlusWordmark(double size)
    {
        var text = new TextBlock
        {
            FontSize = size,
            FontWeight = FontWeights.SemiBold,
            FontFamily = new FontFamily("Segoe UI Variable Display, Segoe UI"),
            TextWrapping = TextWrapping.NoWrap,
            IsTextSelectionEnabled = false,
        };
        text.Inlines.Add(new Run { Text = "Postern" });
        text.Inlines.Add(_plus);
        AutomationProperties.SetAccessibilityView(text, AccessibilityView.Raw);
        Content = text;
        IsTabStop = false;
        AutomationProperties.SetName(this, "Postern+");
        ActualThemeChanged += (_, _) => Paint();
        Loaded += (_, _) => Paint();
        Paint();
    }

    /// <summary>Puts a name into a text block; "Postern+" gets its yellow plus (the hosted Hub's name).</summary>
    public static void SetName(TextBlock block, string name)
    {
        block.Inlines.Clear();
        if (name != "Postern+" || IsHighContrast())
        {
            block.Inlines.Add(new Run { Text = name });
            return;
        }
        var light = block.ActualTheme == ElementTheme.Light;
        block.Inlines.Add(new Run { Text = "Postern" });
        block.Inlines.Add(new Run { Text = "+", Foreground = ThemeBrush(light) ?? new SolidColorBrush(light ? LightYellow : DarkYellow) });
    }

    protected override AutomationPeer OnCreateAutomationPeer() => new WordmarkPeer(this);

    private void Paint()
    {
        if (IsHighContrast())
        {
            _plus.ClearValue(TextElement.ForegroundProperty);
            return;
        }
        var light = ActualTheme == ElementTheme.Light;
        _plus.Foreground = ThemeBrush(light) ?? new SolidColorBrush(light ? LightYellow : DarkYellow);
    }

    /// <summary>PosternPlusBrush from App.xaml's theme dictionary for this control's theme.</summary>
    private static Brush? ThemeBrush(bool light)
    {
        var dictionaries = Application.Current?.Resources?.ThemeDictionaries;
        if (dictionaries is null) return null;
        return dictionaries.TryGetValue(light ? "Light" : "Default", out var d) && d is ResourceDictionary rd
            && rd.TryGetValue("PosternPlusBrush", out var b) && b is SolidColorBrush brush
            ? new SolidColorBrush(brush.Color)
            : null;
    }

    private static bool IsHighContrast()
    {
        try
        {
            return new Windows.UI.ViewManagement.AccessibilitySettings().HighContrast;
        }
        catch (Exception)
        {
            return false;
        }
    }

    /// <summary>Screen readers read the mark as text ("Postern+"), not as a pane.</summary>
    private sealed class WordmarkPeer(PlusWordmark owner) : FrameworkElementAutomationPeer(owner)
    {
        protected override AutomationControlType GetAutomationControlTypeCore() => AutomationControlType.Text;
        protected override string GetClassNameCore() => nameof(PlusWordmark);
        protected override string GetNameCore() => "Postern+";
    }
}
