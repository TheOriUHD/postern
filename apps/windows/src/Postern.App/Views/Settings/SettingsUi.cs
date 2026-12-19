using Microsoft.UI;
using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Controls.Primitives;
using Microsoft.UI.Xaml.Input;
using Microsoft.UI.Xaml.Media;
using Microsoft.UI.Xaml.Shapes;
using Postern.Core.Localization;
using Postern.Core.Settings;
using Windows.System;
using Windows.UI;

namespace Postern.App.Views.Settings;

/// <summary>Segoe Fluent Icons used by the settings screens (built from code points so no file holds raw private-use characters).</summary>
public static class Glyphs
{
    public static string Of(int code) => ((char)code).ToString();
    public static readonly string Add = Of(0xE710), Delete = Of(0xE74D), Edit = Of(0xE70F), More = Of(0xE712), Copy = Of(0xE8C8),
        Refresh = Of(0xE72C), ChevronRight = Of(0xE76C), ChevronDown = Of(0xE70D), ChevronUp = Of(0xE70E), Back = Of(0xE72B),
        Info = Of(0xE946), Warning = Of(0xE7BA), Error = Of(0xEA39), Check = Of(0xE73E), Cancel = Of(0xE711), Download = Of(0xE896),
        OpenInNew = Of(0xE8A7), Globe = Of(0xE774), Mail = Of(0xE715), Lock = Of(0xE72E), Key = Of(0xE8D7), Phone = Of(0xE8EA),
        Computer = Of(0xE7F8), Laptop = Of(0xE7F8), Cloud = Of(0xE753), Search = Of(0xE721), Play = Of(0xE768), Pause = Of(0xE769),
        Gripper = Of(0xE784), Star = Of(0xE734), Filter = Of(0xE71C), Send = Of(0xE724), Sync = Of(0xE895), Shield = Of(0xEA18),
        Contact = Of(0xE77B), People = Of(0xE716), Tag = Of(0xE8EC), View = Of(0xE890), Picture = Of(0xE91B), Block = Of(0xE8F8),
        Hourglass = Of(0xEDBA), Undo = Of(0xE7A7), Save = Of(0xE74E), Link = Of(0xE71B), Signature = Of(0xEE56), QrCode = Of(0xED14),
        SignOut = Of(0xF3B1), Keyboard = Of(0xE765), Bell = Of(0xEA8F), Sparkle = Of(0xE945), Admin = Of(0xE7EF), Folder = Of(0xE8B7),
        Archive = Of(0xE7B8), History = Of(0xE81C), Clock = Of(0xE823), Attach = Of(0xE723), Flask = Of(0xE9A1), Webhook = Of(0xE968),
        Forward = Of(0xE72A), Reply = Of(0xE8CA), Important = Of(0xE8C9), Accept = Of(0xE8FB), Code = Of(0xE943), Bold = Of(0xE8DD),
        Italic = Of(0xE8DB), Underline = Of(0xE8DC), List = Of(0xE8FD), Picture2 = Of(0xEB9F), Settings = Of(0xE713);
}

/// <summary>Colours of small status labels.</summary>
public enum Tone { Neutral, Accent, Success, Warning, Danger }

/// <summary>Button looks: standard, the accent (primary) one, red for destructive, and a borderless one.</summary>
public enum ButtonKind { Standard, Accent, Danger, Subtle }

/// <summary>A settings page as laid out by <see cref="SettingsUi.Page"/>: title, description, actions, body.</summary>
public sealed class PageBuilder
{
    internal PageBuilder(ScrollViewer root, StackPanel body, StackPanel actions, TextBlock title, TextBlock description)
    {
        Root = root;
        Body = body;
        Actions = actions;
        Title = title;
        Description = description;
    }

    /// <summary>The scrolling element to show.</summary>
    public ScrollViewer Root { get; }
    /// <summary>Where sections go, top to bottom.</summary>
    public StackPanel Body { get; }
    /// <summary>Buttons next to the title (right side).</summary>
    public StackPanel Actions { get; }
    public TextBlock Title { get; }
    public TextBlock Description { get; }

    public PageBuilder Add(UIElement e)
    {
        Body.Children.Add(e);
        return this;
    }
}

/// <summary>
/// The building blocks of the settings screens, in the Windows 11 Settings style: a page title,
/// sections with a heading, cards with an icon, header, description and a control on the right
/// (like the Windows Community Toolkit SettingsCard), and the shared states (loading, failed, Hub
/// away, not on this Hub yet, empty). Everything takes theme resources so light, dark and high
/// contrast all work.
/// </summary>
public static class SettingsUi
{
    public const double MaxContentWidth = 1000;
    public static readonly string[] ColorSwatches = ["#e0623f", "#d9467a", "#8b5cf6", "#4b63e6", "#0ea5e9", "#169873", "#65a30d", "#c98a06", "#64748b"];

    /// <summary>
    /// "Light", "Dark" or "HighContrast": the theme the settings window shows. Brushes built in code
    /// can't use {ThemeResource}, so <see cref="Res"/> takes them from this theme's dictionary and the
    /// window rebuilds its pages when the theme changes.
    /// </summary>
    public static string ThemeKey
    {
        get
        {
            try
            {
                if (new Windows.UI.ViewManagement.AccessibilitySettings().HighContrast) return "HighContrast";
            }
            catch
            {
                // not available
            }
            return Postern.App.Services.AppTheme.Requested switch
            {
                ElementTheme.Dark => "Dark",
                ElementTheme.Light => "Light",
                _ => Application.Current.RequestedTheme == ApplicationTheme.Dark ? "Dark" : "Light",
            };
        }
    }

    /// <summary>A theme brush (CardBackgroundFillColorDefaultBrush…) for the window's current theme.</summary>
    public static Brush Res(string key)
    {
        // Theme brushes looked up from code resolve their colour against the app's theme, not the
        // window's: build the brush from the theme's colour instead ("XBrush" → colour "X").
        if (key.EndsWith("Brush", StringComparison.Ordinal) && FindInTheme(Application.Current.Resources, ThemeKey, key[..^5], 0) is Windows.UI.Color c)
            return new SolidColorBrush(c);
        return (Brush)ThemeValue(key);
    }

    public static object ThemeValue(string key)
    {
        var theme = ThemeKey;
        if (FindInTheme(Application.Current.Resources, theme, key, 0) is { } v) return v;
        return Application.Current.Resources[key];
    }

    private static object? FindInTheme(ResourceDictionary d, string theme, string key, int depth)
    {
        if (depth > 6) return null;
        if (d.ThemeDictionaries.TryGetValue(theme, out var td) && td is ResourceDictionary rd && rd.TryGetValue(key, out var v)) return v;
        // WinUI keys its dark dictionaries "Default".
        if (theme == "Dark" && d.ThemeDictionaries.TryGetValue("Default", out var dd) && dd is ResourceDictionary drd && drd.TryGetValue(key, out var dv)) return dv;
        foreach (var m in d.MergedDictionaries)
            if (FindInTheme(m, theme, key, depth + 1) is { } found) return found;
        return null;
    }
    public static Style StyleRes(string key) => (Style)Application.Current.Resources[key];

    // ───────────────────────────── layout ──

    public static PageBuilder Page(string title, string? description = null)
    {
        var body = new StackPanel { Spacing = 28, Margin = new Thickness(0, 0, 0, 40) };
        var t = new TextBlock { Text = title, Style = StyleRes("TitleTextBlockStyle"), TextWrapping = TextWrapping.Wrap };
        AutomationProperties.SetHeadingLevel(t, Microsoft.UI.Xaml.Automation.Peers.AutomationHeadingLevel.Level1);
        var d = new TextBlock
        {
            Text = description ?? "",
            Style = StyleRes("BodyTextBlockStyle"),
            Foreground = Res("TextFillColorSecondaryBrush"),
            TextWrapping = TextWrapping.Wrap,
            Visibility = string.IsNullOrEmpty(description) ? Visibility.Collapsed : Visibility.Visible,
            Margin = new Thickness(0, 6, 0, 0),
        };
        var actions = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 8, VerticalAlignment = VerticalAlignment.Top };
        var head = new Grid { ColumnSpacing = 16 };
        head.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        head.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        var texts = new StackPanel();
        texts.Children.Add(t);
        texts.Children.Add(d);
        head.Children.Add(texts);
        Grid.SetColumn(actions, 1);
        head.Children.Add(actions);
        var outer = new StackPanel { Spacing = 24, MaxWidth = MaxContentWidth, Padding = new Thickness(40, 28, 40, 0) };
        outer.Children.Add(head);
        outer.Children.Add(body);
        var sv = new ScrollViewer { Content = outer, HorizontalScrollMode = ScrollMode.Disabled, VerticalScrollBarVisibility = ScrollBarVisibility.Auto };
        return new PageBuilder(sv, body, actions, t, d);
    }

    /// <summary>A section: optional heading and description, then its cards (returned panel, 4 px apart like Windows Settings).</summary>
    public static StackPanel Section(Panel parent, string? title, string? description = null, bool danger = false, string? id = null)
    {
        var outer = new StackPanel { Spacing = 4 };
        if (title is not null)
        {
            var h = new TextBlock { Text = title, Style = StyleRes("BodyStrongTextBlockStyle"), Margin = new Thickness(1, 0, 0, description is null ? 4 : 0) };
            if (danger) h.Foreground = Res("SystemFillColorCriticalBrush");
            AutomationProperties.SetHeadingLevel(h, Microsoft.UI.Xaml.Automation.Peers.AutomationHeadingLevel.Level2);
            outer.Children.Add(h);
        }
        if (description is not null)
            outer.Children.Add(new TextBlock { Text = description, Style = StyleRes("CaptionTextBlockStyle"), Foreground = Res("TextFillColorSecondaryBrush"), TextWrapping = TextWrapping.Wrap, Margin = new Thickness(1, 0, 0, 6) });
        var cards = new StackPanel { Spacing = 4 };
        if (id is not null) AutomationProperties.SetAutomationId(cards, id);
        outer.Children.Add(cards);
        parent.Children.Add(outer);
        return cards;
    }

    /// <summary>
    /// A settings card: icon, header, description and a control on the right (or under the text with
    /// <paramref name="stack"/>). <paramref name="header"/> is a string or any element.
    /// </summary>
    public static Border Card(object header, object? description = null, UIElement? control = null, string? glyph = null, string? id = null, bool stack = false, bool danger = false)
    {
        var grid = new Grid { ColumnSpacing = 16, RowSpacing = 10, MinHeight = 44 };
        grid.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        grid.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        grid.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        grid.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
        grid.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
        if (glyph is not null)
        {
            var icon = Icon(glyph, 20);
            icon.VerticalAlignment = VerticalAlignment.Center;
            icon.Margin = new Thickness(2, 0, 4, 0);
            if (danger) icon.Foreground = Res("SystemFillColorCriticalBrush");
            grid.Children.Add(icon);
        }
        var texts = new StackPanel { VerticalAlignment = VerticalAlignment.Center, Spacing = 1 };
        texts.Children.Add(header is UIElement he ? he : new TextBlock { Text = header?.ToString() ?? "", Style = StyleRes("BodyTextBlockStyle"), TextWrapping = TextWrapping.Wrap, Foreground = danger ? Res("SystemFillColorCriticalBrush") : Res("TextFillColorPrimaryBrush") });
        if (description is UIElement de) texts.Children.Add(de);
        else if (description is string ds && ds.Length > 0) texts.Children.Add(Caption(ds));
        Grid.SetColumn(texts, 1);
        grid.Children.Add(texts);
        if (control is not null)
        {
            if (stack)
            {
                Grid.SetRow((FrameworkElement)control, 1);
                Grid.SetColumn((FrameworkElement)control, 1);
                Grid.SetColumnSpan((FrameworkElement)control, 2);
                if (control is FrameworkElement fe && fe.HorizontalAlignment == HorizontalAlignment.Stretch) fe.HorizontalAlignment = HorizontalAlignment.Stretch;
            }
            else
            {
                Grid.SetColumn((FrameworkElement)control, 2);
                if (control is FrameworkElement fe) fe.VerticalAlignment = VerticalAlignment.Center;
            }
            grid.Children.Add(control);
        }
        var b = CardBorder(grid);
        if (id is not null) AutomationProperties.SetAutomationId(b, id);
        if (header is string hs) AutomationProperties.SetName(b, hs);
        return b;
    }

    /// <summary>The card surface alone, for custom content.</summary>
    public static Border CardBorder(UIElement child, Thickness? padding = null) => new()
    {
        Child = child,
        Background = Res("CardBackgroundFillColorDefaultBrush"),
        BorderBrush = Res("CardStrokeColorDefaultBrush"),
        BorderThickness = new Thickness(1),
        CornerRadius = new CornerRadius(4),
        Padding = padding ?? new Thickness(16, 12, 16, 12),
        MinHeight = 68,
    };

    /// <summary>A whole-card button that leads somewhere (chevron on the right), like "Bluetooth & devices > Devices".</summary>
    public static Button ClickCard(string header, string? description, Action onClick, string? glyph = null, string? id = null, UIElement? trailing = null)
    {
        var chevron = Icon(Glyphs.ChevronRight, 12);
        UIElement right = chevron;
        if (trailing is not null)
        {
            var sp = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 12, VerticalAlignment = VerticalAlignment.Center };
            sp.Children.Add(trailing);
            sp.Children.Add(chevron);
            right = sp;
        }
        var card = Card(header, description, right, glyph);
        var child = card.Child;
        card.Child = null;
        var b = new Button
        {
            Content = child,
            HorizontalAlignment = HorizontalAlignment.Stretch,
            HorizontalContentAlignment = HorizontalAlignment.Stretch,
            Padding = new Thickness(16, 12, 16, 12),
            MinHeight = 68,
            CornerRadius = new CornerRadius(4),
            Background = Res("CardBackgroundFillColorDefaultBrush"),
            BorderBrush = Res("CardStrokeColorDefaultBrush"),
        };
        b.Click += (_, _) => onClick();
        AutomationProperties.SetName(b, header);
        if (id is not null) AutomationProperties.SetAutomationId(b, id);
        return b;
    }

    public static StackPanel HStack(double spacing = 8, params UIElement?[] items)
    {
        var sp = new StackPanel { Orientation = Orientation.Horizontal, Spacing = spacing, VerticalAlignment = VerticalAlignment.Center };
        foreach (var i in items) if (i is not null) sp.Children.Add(i);
        return sp;
    }

    public static StackPanel VStack(double spacing = 8, params UIElement?[] items)
    {
        var sp = new StackPanel { Spacing = spacing };
        foreach (var i in items) if (i is not null) sp.Children.Add(i);
        return sp;
    }

    // ───────────────────────────── text ──

    public static TextBlock Text(string text, string style = "BodyTextBlockStyle", bool wrap = true) =>
        new() { Text = text, Style = StyleRes(style), TextWrapping = wrap ? TextWrapping.Wrap : TextWrapping.NoWrap, TextTrimming = wrap ? TextTrimming.None : TextTrimming.CharacterEllipsis };

    public static TextBlock Strong(string text) => Text(text, "BodyStrongTextBlockStyle");

    /// <summary>Secondary text under a header.</summary>
    public static TextBlock Caption(string text) =>
        new() { Text = text, Style = StyleRes("CaptionTextBlockStyle"), Foreground = Res("TextFillColorSecondaryBrush"), TextWrapping = TextWrapping.Wrap };

    /// <summary>A hint line in forms.</summary>
    public static TextBlock Hint(string text) => Caption(text);

    /// <summary>A field's error under it (red), hidden when null.</summary>
    public static TextBlock FieldError(string? text, string? id = null)
    {
        var t = new TextBlock { Text = text ?? "", Style = StyleRes("CaptionTextBlockStyle"), Foreground = Res("SystemFillColorCriticalBrush"), TextWrapping = TextWrapping.Wrap, Visibility = string.IsNullOrEmpty(text) ? Visibility.Collapsed : Visibility.Visible };
        if (id is not null) AutomationProperties.SetAutomationId(t, id);
        AutomationProperties.SetLiveSetting(t, Microsoft.UI.Xaml.Automation.Peers.AutomationLiveSetting.Polite);
        return t;
    }

    public static void SetError(TextBlock t, string? text)
    {
        t.Text = text ?? "";
        t.Visibility = string.IsNullOrEmpty(text) ? Visibility.Collapsed : Visibility.Visible;
    }

    /// <summary>Monospace text (codes, keys).</summary>
    public static TextBlock Mono(string text, double size = 14) =>
        new() { Text = text, FontFamily = new FontFamily("Cascadia Mono, Consolas"), FontSize = size, IsTextSelectionEnabled = true, TextWrapping = TextWrapping.Wrap };

    public static FontIcon Icon(string glyph, double size = 16) => new() { Glyph = glyph, FontSize = size, FontFamily = new FontFamily("Segoe Fluent Icons, Segoe MDL2 Assets") };

    // ───────────────────────────── controls ──

    public static Style DangerButtonStyle
    {
        get
        {
            var s = new Style(typeof(Button)) { BasedOn = StyleRes("DefaultButtonStyle") };
            s.Setters.Add(new Setter(Control.BackgroundProperty, Res("SystemFillColorCriticalBrush")));
            s.Setters.Add(new Setter(Control.ForegroundProperty, new SolidColorBrush(Colors.White)));
            s.Setters.Add(new Setter(Control.BorderBrushProperty, Res("SystemFillColorCriticalBrush")));
            return s;
        }
    }

    public static Button Button(string text, Action onClick, ButtonKind kind = ButtonKind.Standard, string? glyph = null, string? id = null)
    {
        var b = new Button { Content = glyph is null ? text : HStack(8, Icon(glyph, 14), new TextBlock { Text = text }) };
        switch (kind)
        {
            case ButtonKind.Accent: b.Style = StyleRes("AccentButtonStyle"); break;
            case ButtonKind.Danger: b.Style = DangerButtonStyle; break;
            case ButtonKind.Subtle:
                b.Background = new SolidColorBrush(Colors.Transparent);
                b.BorderBrush = new SolidColorBrush(Colors.Transparent);
                break;
        }
        b.Click += (_, _) => onClick();
        AutomationProperties.SetName(b, text);
        if (id is not null) AutomationProperties.SetAutomationId(b, id);
        return b;
    }

    /// <summary>A button that runs async work: disabled and showing a ring while it runs.</summary>
    public static Button AsyncButton(string text, Func<Task> onClick, ButtonKind kind = ButtonKind.Standard, string? glyph = null, string? id = null)
    {
        Button? b = null;
        b = Button(text, async () =>
        {
            if (!b!.IsEnabled) return;
            var content = b.Content;
            b.IsEnabled = false;
            b.Content = HStack(8, new ProgressRing { Width = 14, Height = 14, IsActive = true }, new TextBlock { Text = text });
            try
            {
                await onClick();
            }
            finally
            {
                b.Content = content;
                b.IsEnabled = true;
            }
        }, kind, glyph, id);
        return b;
    }

    /// <summary>An icon-only button with a tooltip (its accessible name).</summary>
    public static Button IconButton(string glyph, string label, Action onClick, string? id = null)
    {
        var b = new Button { Content = Icon(glyph, 14), Padding = new Thickness(8), Background = new SolidColorBrush(Colors.Transparent), BorderBrush = new SolidColorBrush(Colors.Transparent) };
        ToolTipService.SetToolTip(b, label);
        AutomationProperties.SetName(b, label);
        if (id is not null) AutomationProperties.SetAutomationId(b, id);
        b.Click += (_, _) => onClick();
        return b;
    }

    public static HyperlinkButton Link(string text, Action onClick, string? id = null)
    {
        var h = new HyperlinkButton { Content = text, Padding = new Thickness(0) };
        h.Click += (_, _) => onClick();
        if (id is not null) AutomationProperties.SetAutomationId(h, id);
        return h;
    }

    /// <summary>One item of a "More" menu.</summary>
    public sealed record MenuItem(string Label, Action OnClick, string? Glyph = null, bool Danger = false, bool Enabled = true, string? Id = null);

    /// <summary>The "⋯" button with a menu (null items are left out, a null-label item is a separator).</summary>
    public static Button MoreButton(string label, string? id, params MenuItem?[] items)
    {
        var flyout = new MenuFlyout();
        foreach (var i in items)
        {
            if (i is null) continue;
            if (i.Label.Length == 0)
            {
                flyout.Items.Add(new MenuFlyoutSeparator());
                continue;
            }
            var m = new MenuFlyoutItem { Text = i.Label, IsEnabled = i.Enabled };
            if (i.Glyph is not null) m.Icon = new FontIcon { Glyph = i.Glyph };
            if (i.Danger) m.Foreground = Res("SystemFillColorCriticalBrush");
            if (i.Id is not null) AutomationProperties.SetAutomationId(m, i.Id);
            var act = i.OnClick;
            m.Click += (_, _) => act();
            flyout.Items.Add(m);
        }
        var b = new Button { Content = Icon(Glyphs.More, 14), Padding = new Thickness(8), Flyout = flyout, Background = new SolidColorBrush(Colors.Transparent), BorderBrush = new SolidColorBrush(Colors.Transparent) };
        ToolTipService.SetToolTip(b, label);
        AutomationProperties.SetName(b, label);
        if (id is not null) AutomationProperties.SetAutomationId(b, id);
        return b;
    }

    public static ToggleSwitch Toggle(bool on, Action<bool> changed, string name, string? id = null)
    {
        var t = new ToggleSwitch { IsOn = on, MinWidth = 0, OnContent = Loc.Get("SettingsUi_On"), OffContent = Loc.Get("SettingsUi_Off"), FlowDirection = FlowDirection.LeftToRight };
        AutomationProperties.SetName(t, name);
        if (id is not null) AutomationProperties.SetAutomationId(t, id);
        var settled = on;
        t.Toggled += (_, _) =>
        {
            if (t.IsOn == settled) return;
            settled = t.IsOn;
            if (t.Tag is "quiet") return;
            changed(t.IsOn);
        };
        return t;
    }

    /// <summary>Sets a toggle without raising its change (after a save was put back).</summary>
    public static void SetQuietly(ToggleSwitch t, bool on)
    {
        if (t.IsOn == on) return;
        t.Tag = "quiet";
        t.IsOn = on;
        t.Tag = null;
    }

    /// <summary>A drop-down of (value, label) choices.</summary>
    public static ComboBox Choice(IReadOnlyList<(string Value, string Label)> items, string current, Action<string> changed, string name, string? id = null, double minWidth = 200)
    {
        var c = new ComboBox { MinWidth = minWidth };
        foreach (var (_, label) in items) c.Items.Add(label);
        var idx = items.ToList().FindIndex(i => i.Value == current);
        c.SelectedIndex = idx;
        AutomationProperties.SetName(c, name);
        if (id is not null) AutomationProperties.SetAutomationId(c, id);
        var last = idx;
        c.SelectionChanged += (_, _) =>
        {
            if (c.SelectedIndex < 0 || c.SelectedIndex == last) return;
            last = c.SelectedIndex;
            changed(items[c.SelectedIndex].Value);
        };
        return c;
    }

    /// <summary>
    /// A text field that saves when you leave it or press Enter (web: SavedInput): "Saved" when it
    /// worked; on failure it says why and goes back to the last saved text. Esc puts back the saved text.
    /// </summary>
    public static TextBox SavedTextBox(SettingsContext ctx, string value, Func<string, Task> save, string name, string? placeholder = null, bool required = false, string? id = null, double width = 280)
    {
        var tb = new TextBox { Text = value, PlaceholderText = placeholder ?? "", Width = width };
        AutomationProperties.SetName(tb, name);
        if (id is not null) AutomationProperties.SetAutomationId(tb, id);
        var saved = value;
        var busy = false;
        async Task Commit()
        {
            var next = tb.Text.Trim();
            if (busy || next == saved.Trim()) return;
            if (required && next.Length == 0)
            {
                tb.Text = saved;
                return;
            }
            busy = true;
            try
            {
                await save(next);
                saved = next;
                tb.Text = next;
                ctx.Saved();
            }
            catch (Exception e)
            {
                tb.Text = saved;
                ctx.Toast(Loc.Format("SettingsUi_NotSaved", SettingsText.ErrorText(e)), error: true);
            }
            finally
            {
                busy = false;
            }
        }
        tb.LostFocus += async (_, _) => await Commit();
        tb.KeyDown += async (_, e) =>
        {
            if (e.Key == VirtualKey.Enter)
            {
                e.Handled = true;
                await Commit();
            }
            else if (e.Key == VirtualKey.Escape)
            {
                tb.Text = saved;
                e.Handled = true;
            }
        };
        return tb;
    }

    /// <summary>Calls <paramref name="onEnter"/> when Enter is pressed in the box.</summary>
    public static T OnEnter<T>(T box, Action onEnter) where T : UIElement
    {
        box.KeyDown += (_, e) =>
        {
            if (e.Key == VirtualKey.Enter)
            {
                e.Handled = true;
                onEnter();
            }
        };
        return box;
    }

    public static T WithId<T>(T e, string id, string? name = null) where T : DependencyObject
    {
        AutomationProperties.SetAutomationId(e, id);
        if (name is not null) AutomationProperties.SetName(e, name);
        return e;
    }

    // ───────────────────────────── status ──

    public static Brush ToneBrush(Tone tone) => tone switch
    {
        Tone.Accent => Res("AccentFillColorDefaultBrush"),
        Tone.Success => Res("SystemFillColorSuccessBrush"),
        Tone.Warning => Res("SystemFillColorCautionBrush"),
        Tone.Danger => Res("SystemFillColorCriticalBrush"),
        _ => Res("TextFillColorSecondaryBrush"),
    };

    /// <summary>A small rounded label ("Admin", "This device", "Needs attention").</summary>
    public static Border Badge(string text, Tone tone = Tone.Neutral)
    {
        var bg = tone switch
        {
            Tone.Accent => Res("AccentFillColorDefaultBrush"),
            Tone.Success => Res("SystemFillColorSuccessBackgroundBrush"),
            Tone.Warning => Res("SystemFillColorCautionBackgroundBrush"),
            Tone.Danger => Res("SystemFillColorCriticalBackgroundBrush"),
            _ => Res("ControlFillColorSecondaryBrush"),
        };
        var fg = tone switch
        {
            Tone.Accent => Res("TextOnAccentFillColorPrimaryBrush"),
            Tone.Success => Res("SystemFillColorSuccessBrush"),
            Tone.Warning => Res("TextFillColorPrimaryBrush"),
            Tone.Danger => Res("SystemFillColorCriticalBrush"),
            _ => Res("TextFillColorSecondaryBrush"),
        };
        return new Border
        {
            Background = bg,
            BorderBrush = Res("CardStrokeColorDefaultBrush"),
            BorderThickness = new Thickness(tone == Tone.Neutral ? 1 : 0),
            CornerRadius = new CornerRadius(10),
            Padding = new Thickness(8, 1, 8, 2),
            VerticalAlignment = VerticalAlignment.Center,
            Child = new TextBlock { Text = text, FontSize = 12, Foreground = fg },
        };
    }

    public static InfoBar Info(string? title, string message, InfoBarSeverity severity = InfoBarSeverity.Informational, bool closable = false, string? id = null, UIElement? action = null)
    {
        var i = new InfoBar { Title = title ?? "", Message = message, Severity = severity, IsOpen = true, IsClosable = closable };
        if (action is not null) i.ActionButton = action as ButtonBase;
        if (id is not null) AutomationProperties.SetAutomationId(i, id);
        return i;
    }

    public static ProgressRing Spinner(double size = 20) => new() { Width = size, Height = size, IsActive = true, HorizontalAlignment = HorizontalAlignment.Left, Margin = new Thickness(4, 8, 0, 8) };

    /// <summary>A centered message for a state that replaces the content (icon, heading, body, optional button).</summary>
    public static StackPanel State(string glyph, string title, string? body, UIElement? action = null, string? id = null)
    {
        var sp = new StackPanel { Spacing = 8, HorizontalAlignment = HorizontalAlignment.Center, MaxWidth = 520, Margin = new Thickness(0, 32, 0, 32) };
        var i = Icon(glyph, 32);
        i.Foreground = Res("TextFillColorSecondaryBrush");
        sp.Children.Add(i);
        var h = Text(title, "SubtitleTextBlockStyle");
        h.HorizontalAlignment = HorizontalAlignment.Center;
        h.TextAlignment = TextAlignment.Center;
        sp.Children.Add(h);
        if (body is not null)
        {
            var b = Text(body);
            b.Foreground = Res("TextFillColorSecondaryBrush");
            b.TextAlignment = TextAlignment.Center;
            sp.Children.Add(b);
        }
        if (action is FrameworkElement fa)
        {
            fa.HorizontalAlignment = HorizontalAlignment.Center;
            fa.Margin = new Thickness(0, 8, 0, 0);
            sp.Children.Add(fa);
        }
        if (id is not null) AutomationProperties.SetAutomationId(sp, id);
        AutomationProperties.SetLiveSetting(sp, Microsoft.UI.Xaml.Automation.Peers.AutomationLiveSetting.Polite);
        return sp;
    }

    /// <summary>A list with nothing in it yet (web: Empty).</summary>
    public static Border Empty(string text, string? glyph = null)
    {
        var sp = new StackPanel { Spacing = 8, HorizontalAlignment = HorizontalAlignment.Center };
        if (glyph is not null)
        {
            var i = Icon(glyph, 24);
            i.Foreground = Res("TextFillColorTertiaryBrush");
            sp.Children.Add(i);
        }
        var t = Text(text);
        t.Foreground = Res("TextFillColorSecondaryBrush");
        t.TextAlignment = TextAlignment.Center;
        sp.Children.Add(t);
        var b = CardBorder(sp, new Thickness(24));
        AutomationProperties.SetAutomationId(b, "settings-empty");
        return b;
    }

    /// <summary>The Hub can't be reached (only when this device gets mail itself); web: HubOffline.</summary>
    public static StackPanel HubOffline(SettingsContext ctx, string? what = null, Action? retry = null) =>
        State(Glyphs.Cloud, Loc.Get("SettingsUi_HubOfflineTitle"),
            ctx.HubHost is { } h
                ? Loc.Format("SettingsUi_HubOfflineBodyHost", what ?? Loc.Get("SettingsUi_HubOfflineDefaultWhat"), h)
                : Loc.Format("SettingsUi_HubOfflineBody", what ?? Loc.Get("SettingsUi_HubOfflineDefaultWhat")),
            retry is null ? null : Button(Loc.Get("SettingsUi_TryAgain"), retry, id: "settings-hub-retry"), "settings-hub-offline");

    /// <summary>A feature this Hub doesn't have yet (HTTP 501); web: NotAvailable.</summary>
    public static StackPanel NotAvailable(string what) =>
        State(Glyphs.Hourglass, Loc.Get("SettingsUi_NotAvailableTitle"), Loc.Format("SettingsUi_NotAvailableBody", what), id: "settings-not-available");

    /// <summary>"Couldn't load … — Try again": a failed list never pretends to be empty.</summary>
    public static InfoBar LoadError(string what, Exception? error, Action retry)
    {
        var b = new Button { Content = Loc.Get("SettingsUi_TryAgain") };
        b.Click += (_, _) => retry();
        AutomationProperties.SetAutomationId(b, "settings-load-retry");
        return Info(Loc.Format("SettingsUi_LoadError", what), SettingsText.ErrorText(error ?? new Exception("failed")), InfoBarSeverity.Error, id: "settings-load-error", action: b);
    }

    // ───────────────────────────── colours ──

    public static Color ParseColor(string? hex, Color? fallback = null)
    {
        var h = SettingsValidation.HexColor(hex);
        if (h is null) return fallback ?? Color.FromArgb(255, 0x64, 0x74, 0x8b);
        return Color.FromArgb(255, Convert.ToByte(h[1..3], 16), Convert.ToByte(h[3..5], 16), Convert.ToByte(h[5..7], 16));
    }

    public static string ToHex(Color c) => $"#{c.R:x2}{c.G:x2}{c.B:x2}";

    public static SolidColorBrush BrushOf(string? hex) => new(ParseColor(hex));

    public static Ellipse Dot(string? hex, double size = 10) => new() { Width = size, Height = size, Fill = BrushOf(hex), VerticalAlignment = VerticalAlignment.Center };

    /// <summary>
    /// The one set of colours for mailboxes, spaces and tags, plus "Custom color" (the system colour
    /// picker in a flyout; saved when it rests, like the web).
    /// </summary>
    public static StackPanel ColorPicker(string value, Action<string> onChange, string label, string? id = null)
    {
        var sp = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 6, VerticalAlignment = VerticalAlignment.Center };
        AutomationProperties.SetName(sp, label);
        if (id is not null) AutomationProperties.SetAutomationId(sp, id);
        var shown = (SettingsValidation.HexColor(value) ?? value).ToLowerInvariant();
        var buttons = new List<(string Color, ToggleButton Button)>();
        ToggleButton custom = null!;
        void Mark(string c)
        {
            shown = c;
            foreach (var (col, btn) in buttons) btn.IsChecked = col == c;
            var isCustom = !ColorSwatches.Contains(c);
            custom.IsChecked = isCustom;
            ((Ellipse)((Grid)custom.Content).Children[0]).Fill = isCustom ? BrushOf(c) : new SolidColorBrush(Colors.Transparent);
        }
        ToggleButton Swatch(string? color, string name)
        {
            var g = new Grid { Width = 22, Height = 22 };
            g.Children.Add(new Ellipse { Fill = color is null ? new SolidColorBrush(Colors.Transparent) : BrushOf(color), Stroke = Res("ControlStrokeColorDefaultBrush"), StrokeThickness = 1 });
            var tb = new ToggleButton { Content = g, Padding = new Thickness(3), MinWidth = 0, MinHeight = 0, CornerRadius = new CornerRadius(14), Background = new SolidColorBrush(Colors.Transparent), BorderThickness = new Thickness(2) };
            ToolTipService.SetToolTip(tb, name);
            AutomationProperties.SetName(tb, name);
            return tb;
        }
        foreach (var c in ColorSwatches)
        {
            var b = Swatch(c, c);
            b.Click += (_, _) =>
            {
                Mark(c);
                onChange(c);
            };
            buttons.Add((c, b));
            sp.Children.Add(b);
        }
        custom = Swatch(null, Loc.Get("SettingsUi_CustomColor"));
        var plus = Icon(Glyphs.Add, 10);
        plus.HorizontalAlignment = HorizontalAlignment.Center;
        ((Grid)custom.Content).Children.Add(plus);
        var picker = new Microsoft.UI.Xaml.Controls.ColorPicker { IsAlphaEnabled = false, IsMoreButtonVisible = false, IsColorChannelTextInputVisible = true, IsHexInputVisible = true, Color = ParseColor(shown) };
        var flyout = new Flyout { Content = picker };
        DispatcherTimer? timer = null;
        picker.ColorChanged += (_, e) =>
        {
            var next = ToHex(e.NewColor);
            if (next == shown) return;
            Mark(next);
            timer?.Stop();
            timer = new DispatcherTimer { Interval = TimeSpan.FromMilliseconds(350) };
            timer.Tick += (_, _) =>
            {
                timer.Stop();
                onChange(next);
            };
            timer.Start();
        };
        custom.Click += (_, _) =>
        {
            Mark(shown);
            picker.Color = ParseColor(shown);
            flyout.ShowAt(custom);
        };
        sp.Children.Add(custom);
        Mark(shown);
        return sp;
    }

    // ───────────────────────────── QR code ──

    /// <summary>A QR code drawn as vector squares (dark on white, with the quiet zone), crisp at any scale.</summary>
    public static Border Qr(string text, double size = 200, string? id = null)
    {
        var qr = QrCode.Encode(text);
        const int border = 4;
        var n = qr.Size + border * 2;
        var cell = size / n;
        var geo = new GeometryGroup { FillRule = FillRule.Nonzero };
        for (var y = 0; y < qr.Size; y++)
        {
            var x = 0;
            while (x < qr.Size)
            {
                if (!qr[x, y])
                {
                    x++;
                    continue;
                }
                var start = x;
                while (x < qr.Size && qr[x, y]) x++;
                geo.Children.Add(new RectangleGeometry { Rect = new Windows.Foundation.Rect((start + border) * cell, (y + border) * cell, (x - start) * cell + 0.3, cell + 0.3) });
            }
        }
        var path = new Microsoft.UI.Xaml.Shapes.Path { Data = geo, Fill = new SolidColorBrush(Colors.Black) };
        var b = new Border { Width = size, Height = size, Background = new SolidColorBrush(Colors.White), CornerRadius = new CornerRadius(8), Child = path };
        AutomationProperties.SetName(b, Loc.Get("SettingsUi_QrCode"));
        if (id is not null) AutomationProperties.SetAutomationId(b, id);
        return b;
    }

    // ───────────────────────────── dialogs ──

    /// <summary>A ContentDialog with a form body; the caller wires PrimaryButtonClick (set args.Cancel to keep it open).</summary>
    public static ContentDialog Dialog(string title, UIElement content, string primary, string? close = null, string? secondary = null, bool danger = false, double width = 480)
    {
        close ??= Loc.Get("SettingsUi_Cancel");
        var d = new ContentDialog
        {
            Title = title,
            Content = new ScrollViewer { Content = content, MaxHeight = 560, Width = width, VerticalScrollBarVisibility = ScrollBarVisibility.Auto, Padding = new Thickness(0, 0, 12, 0) },
            PrimaryButtonText = primary,
            CloseButtonText = close,
            DefaultButton = danger ? ContentDialogButton.Close : ContentDialogButton.Primary,
        };
        if (secondary is not null) d.SecondaryButtonText = secondary;
        if (danger) d.PrimaryButtonStyle = DangerButtonStyle;
        d.Resources["ContentDialogMaxWidth"] = width + 80;
        return d;
    }

    /// <summary>Runs <paramref name="work"/> when the primary button is pressed; the dialog stays open (busy) until it returns true.</summary>
    public static void OnPrimary(ContentDialog d, Func<Task<bool>> work)
    {
        d.PrimaryButtonClick += async (s, args) =>
        {
            var deferral = args.GetDeferral();
            s.IsPrimaryButtonEnabled = false;
            try
            {
                args.Cancel = !await work();
            }
            catch
            {
                args.Cancel = true;
            }
            finally
            {
                s.IsPrimaryButtonEnabled = true;
                deferral.Complete();
            }
        };
    }
}
