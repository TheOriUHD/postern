using System.Globalization;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Markup;
using Microsoft.UI.Xaml.Media;
using Microsoft.UI.Xaml.Shapes;
using Postern.Core.Localization;
using Windows.UI;

namespace Postern.App.Views.Settings;

/// <summary>Where a new mailbox lives, picked before the address is typed (web: providers.tsx).</summary>
internal sealed record ProviderInfo(string Id, string Name, string Examples, string Field, string Placeholder, string[] Prefer);

/// <summary>
/// The provider marks and tiles of the add-mailbox flow, drawn natively: Google's "G" in its four
/// colours and Microsoft's four squares (as their sign-in branding asks), iCloud's cloud and an
/// "@" for any other provider. No images are downloaded.
/// </summary>
internal static class ProviderMarks
{
    public static readonly ProviderInfo[] Providers =
    [
        new("google", "Google", "Gmail, Google Workspace", Loc.Get("Provider_FieldGoogle"), "you@gmail.com", ["oauth"]),
        new("microsoft", "Microsoft", "Outlook, Microsoft 365", Loc.Get("Provider_FieldMicrosoft"), "you@outlook.com", ["oauth", "oauth_device"]),
        new("icloud", "iCloud", "iCloud Mail, me.com", Loc.Get("Provider_FieldICloud"), "you@icloud.com", []),
        new("other", Loc.Get("Provider_Other"), Loc.Get("Provider_OtherExamples"), Loc.Get("Provider_FieldOther"), "you@example.com", []),
    ];

    public static ProviderInfo Info(string id) => Providers.FirstOrDefault(p => p.Id == id) ?? Providers[^1];

    private static string N(double v) => v.ToString(CultureInfo.InvariantCulture);

    /// <summary>Google's "G" (four paths in Google's colours).</summary>
    public static FrameworkElement GoogleLogo(double size = 18)
    {
        try
        {
            var xaml =
                "<Viewbox xmlns='http://schemas.microsoft.com/winfx/2006/xaml/presentation' Width='" + N(size) + "' Height='" + N(size) + "'>" +
                "<Canvas Width='48' Height='48'>" +
                "<Path Fill='#EA4335' Data='M24 9.5c3.54 0 6.71 1.22 9.21 3.6l6.85-6.85C35.9 2.38 30.47 0 24 0 14.62 0 6.51 5.38 2.56 13.22l7.98 6.19C12.43 13.72 17.74 9.5 24 9.5z'/>" +
                "<Path Fill='#4285F4' Data='M46.98 24.55c0-1.57-.15-3.09-.38-4.55H24v9.02h12.94c-.58 2.96-2.26 5.48-4.78 7.18l7.73 6c4.51-4.18 7.09-10.36 7.09-17.65z'/>" +
                "<Path Fill='#FBBC05' Data='M10.53 28.59c-.48-1.45-.76-2.99-.76-4.59s.27-3.14.76-4.59l-7.98-6.19C.92 16.46 0 20.12 0 24c0 3.88.92 7.54 2.56 10.78l7.97-6.19z'/>" +
                "<Path Fill='#34A853' Data='M24 48c6.48 0 11.93-2.13 15.89-5.81l-7.73-6c-2.15 1.45-4.92 2.3-8.16 2.3-6.26 0-11.57-4.22-13.47-9.91l-7.98 6.19C6.51 42.62 14.62 48 24 48z'/>" +
                "</Canvas></Viewbox>";
            var v = (FrameworkElement)XamlReader.Load(xaml);
            AutomationProperties.SetAccessibilityView(v, Microsoft.UI.Xaml.Automation.Peers.AccessibilityView.Raw);
            return v;
        }
        catch (Exception)
        {
            return Letter("G", Color.FromArgb(255, 0x42, 0x85, 0xF4), size);
        }
    }

    /// <summary>Microsoft's four squares.</summary>
    public static FrameworkElement MicrosoftLogo(double size = 17)
    {
        var c = new Canvas { Width = 21, Height = 21 };
        void Sq(double x, double y, byte r, byte g, byte b)
        {
            var rect = new Rectangle { Width = 9, Height = 9, Fill = new SolidColorBrush(Color.FromArgb(255, r, g, b)) };
            Canvas.SetLeft(rect, x);
            Canvas.SetTop(rect, y);
            c.Children.Add(rect);
        }
        Sq(1, 1, 0xf2, 0x50, 0x22);
        Sq(11, 1, 0x7f, 0xba, 0x00);
        Sq(1, 11, 0x00, 0xa4, 0xef);
        Sq(11, 11, 0xff, 0xb9, 0x00);
        var v = new Viewbox { Width = size, Height = size, Child = c };
        AutomationProperties.SetAccessibilityView(v, Microsoft.UI.Xaml.Automation.Peers.AccessibilityView.Raw);
        return v;
    }

    /// <summary>The mark of a provider pick (google, microsoft, icloud, other).</summary>
    public static FrameworkElement Mark(string provider, double size = 22)
    {
        switch (provider)
        {
            case "google":
            case "gmail":
                return GoogleLogo(size);
            case "microsoft":
                return MicrosoftLogo(size - 2);
            case "icloud":
            {
                var i = SettingsUi.Icon(Glyphs.Cloud, size);
                i.Foreground = new SolidColorBrush(Color.FromArgb(255, 0x3d, 0x8e, 0xf7));
                return i;
            }
            default:
            {
                var t = new TextBlock
                {
                    Text = "@",
                    FontSize = size * 0.95,
                    FontWeight = Microsoft.UI.Text.FontWeights.SemiBold,
                    Foreground = SettingsUi.Res("TextFillColorSecondaryBrush"),
                    HorizontalAlignment = HorizontalAlignment.Center,
                    VerticalAlignment = VerticalAlignment.Center,
                    LineHeight = size,
                };
                return t;
            }
        }
    }

    private static FrameworkElement Letter(string s, Color color, double size) => new TextBlock
    {
        Text = s,
        FontSize = size,
        FontWeight = Microsoft.UI.Text.FontWeights.Bold,
        Foreground = new SolidColorBrush(color),
        VerticalAlignment = VerticalAlignment.Center,
    };

    /// <summary>Big provider tiles: the first thing to choose when adding a mailbox.</summary>
    public static StackPanel Tiles(Action<string> onPick)
    {
        var sp = new StackPanel { Spacing = 4 };
        AutomationProperties.SetName(sp, Loc.Get("Provider_List"));
        foreach (var p in Providers)
        {
            var markBox = new Border
            {
                Width = 40,
                Height = 40,
                CornerRadius = new CornerRadius(8),
                Background = SettingsUi.Res("ControlFillColorSecondaryBrush"),
                BorderBrush = SettingsUi.Res("CardStrokeColorDefaultBrush"),
                BorderThickness = new Thickness(1),
                Child = Center(Mark(p.Id)),
            };
            var name = SettingsUi.Text(p.Name, "BodyStrongTextBlockStyle");
            var sub = SettingsUi.Caption(p.Examples);
            var texts = SettingsUi.VStack(0, name, sub);
            texts.VerticalAlignment = VerticalAlignment.Center;
            var chevron = SettingsUi.Icon(Glyphs.ChevronRight, 12);
            chevron.VerticalAlignment = VerticalAlignment.Center;
            var g = new Grid { ColumnSpacing = 14 };
            g.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
            g.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
            g.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
            g.Children.Add(markBox);
            Grid.SetColumn(texts, 1);
            g.Children.Add(texts);
            Grid.SetColumn(chevron, 2);
            g.Children.Add(chevron);
            var b = new Button
            {
                Content = g,
                HorizontalAlignment = HorizontalAlignment.Stretch,
                HorizontalContentAlignment = HorizontalAlignment.Stretch,
                Padding = new Thickness(12, 10, 14, 10),
                CornerRadius = new CornerRadius(6),
                Background = SettingsUi.Res("CardBackgroundFillColorDefaultBrush"),
                BorderBrush = SettingsUi.Res("CardStrokeColorDefaultBrush"),
            };
            AutomationProperties.SetName(b, $"{p.Name}: {p.Examples}");
            AutomationProperties.SetAutomationId(b, "add-mailbox-tile-" + p.Id);
            var id = p.Id;
            b.Click += (_, _) => onPick(id);
            sp.Children.Add(b);
        }
        return sp;
    }

    private static Grid Center(FrameworkElement e)
    {
        e.HorizontalAlignment = HorizontalAlignment.Center;
        e.VerticalAlignment = VerticalAlignment.Center;
        var g = new Grid();
        g.Children.Add(e);
        return g;
    }

    /// <summary>
    /// The providers' own sign-in buttons ("Sign in with Google", "Sign in with Microsoft"), drawn the
    /// way their branding asks: logo on the left, neutral fill, their wording.
    /// </summary>
    public static Button BrandButton(string brand, string text, out TextBlock label, out ProgressRing ring, string? id = null)
    {
        label = new TextBlock { Text = text, VerticalAlignment = VerticalAlignment.Center, FontWeight = Microsoft.UI.Text.FontWeights.SemiBold };
        ring = new ProgressRing { Width = 16, Height = 16, IsActive = true, Visibility = Visibility.Collapsed };
        var content = SettingsUi.HStack(12, brand == "google" ? GoogleLogo(18) : MicrosoftLogo(17), label, ring);
        content.HorizontalAlignment = HorizontalAlignment.Center;
        var b = new Button
        {
            Content = content,
            HorizontalAlignment = HorizontalAlignment.Stretch,
            HorizontalContentAlignment = HorizontalAlignment.Center,
            MinHeight = 40,
            Padding = new Thickness(16, 8, 16, 8),
        };
        AutomationProperties.SetName(b, text);
        if (id is not null) AutomationProperties.SetAutomationId(b, id);
        return b;
    }

    /// <summary>The glyph of a sign-in method in the method list.</summary>
    public static FrameworkElement MethodMark(string provider, string method)
    {
        if (method is "password" or "token") return SettingsUi.Icon(Glyphs.Key, 18);
        if (provider == "microsoft") return MicrosoftLogo(17);
        if (provider == "gmail" || method == "oauth") return GoogleLogo(18);
        return SettingsUi.Icon(Glyphs.Shield, 18);
    }

}
