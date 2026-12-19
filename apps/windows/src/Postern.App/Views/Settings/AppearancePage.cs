using Microsoft.UI;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Controls.Primitives;
using Microsoft.UI.Xaml.Media;
using Microsoft.UI.Xaml.Shapes;
using Postern.App.Services;
using Postern.App.Services.Desktop;
using Postern.Core.Localization;
using Postern.Core.Settings;

namespace Postern.App.Views.Settings;

/// <summary>Settings → Appearance (web: General.tsx AppearanceSettings). Synced to all devices.</summary>
public sealed class AppearancePage : SettingsPage
{
    /// <summary>Accent colours are picked to work as button and selection colours in both themes.</summary>
    private static readonly string[] Accents = ["#3b6cf6", "#4b63e6", "#7a5af8", "#d9467a", "#e0623f", "#169873", "#0e7490", "#17181c"];

    private readonly LiveSettings _live = new();
    private readonly PageBuilder _page;
    private bool _built;

    public AppearancePage(SettingsContext ctx) : base(ctx)
    {
        _page = NewPage("Appearance", "Synced to all your devices.");
        Hook(() => Ctx.SettingsChanged += OnSettings, () => Ctx.SettingsChanged -= OnSettings);
        if (Ctx.SettingsLoaded) Build();
        else _page.Body.Children.Add(SettingsUi.Spinner());
    }

    private void OnSettings()
    {
        if (!_built)
        {
            if (Ctx.SettingsLoaded) Build();
            return;
        }
        _live.Refresh();
    }

    private void Set(string key, string value) => _ = Ctx.SetAccountAsync(key, value);

    private void Build()
    {
        _built = true;
        _page.Body.Children.Clear();
        var s = SettingsUi.Section(_page.Body, null, id: "appearance-section");

        s.Children.Add(SettingsUi.Card("Theme", null,
            _live.Choice([("light", "Light"), ("dark", "Dark"), ("system", "System")], () => Ctx.A("theme", "system"), v => Set("theme", v), "Theme", "appearance-theme"),
            Glyphs.Of(0xE790), "appearance-theme-card"));

        var accentDesc = SettingsUi.VStack(1,
            SettingsUi.Caption("The color of selected items and main buttons."),
            SettingsUi.Caption("Applies to the web and phone apps."));
        s.Children.Add(SettingsUi.Card("Accent color", accentDesc, AccentPicker(), Glyphs.Of(0xE771), "appearance-accent-card"));

        s.Children.Add(SettingsUi.Card("Density", "Compact fits more conversations on screen.",
            _live.Choice([("comfortable", "Comfortable"), ("compact", "Compact")], () => Ctx.A("density", "comfortable"), v => Set("density", v), "Density", "appearance-density"),
            Glyphs.Of(0xE8FD), "appearance-density-card"));

        s.Children.Add(SettingsUi.Card("Reading pane", "Where an open conversation appears next to the list.",
            _live.Choice([("right", "Right"), ("bottom", "Bottom"), ("off", "Off")], () => Ctx.A("readingPane", "right"), v => Set("readingPane", v), "Reading pane", "appearance-reading-pane"),
            Glyphs.Of(0xE89F), "appearance-reading-pane-card"));

        s.Children.Add(SettingsUi.Card("Fold messages you've read", "In a conversation, only the newest and unread messages open in full. Turn off to open every message.",
            _live.Switch(() => Ctx.ABool("conversationView", true), v => _ = Ctx.SetAccountAsync("conversationView", v), "Fold messages you've read", "appearance-fold"),
            Glyphs.Of(0xE8BD), "appearance-fold-card"));

        s.Children.Add(SettingsUi.Card("Time format", null,
            _live.Choice([("system", "System"), ("12h", "12-hour"), ("24h", "24-hour")], () => Ctx.A("timeFormat", "system"), v => Set("timeFormat", v), "Time format", "appearance-time-format"),
            Glyphs.Clock, "appearance-time-format-card"));

        s.Children.Add(SettingsUi.Card(Loc.Get("Language_Title"), Loc.Get("Language_Description"), LanguagePicker(), Glyphs.Of(0xE774), "appearance-language-card"));
    }

    /// <summary>
    /// System / English / Deutsch for this computer (kept in desktop.json, not synced). The language
    /// is applied at start, so a change shows a notice to restart Postern.
    /// </summary>
    private StackPanel LanguagePicker()
    {
        var box = new ComboBox { MinWidth = 200 };
        foreach (var c in Localizer.Choices) box.Items.Add(Localizer.Label(c));
        box.SelectedIndex = Array.IndexOf(Localizer.Choices, Localizer.Chosen);
        AutomationProperties.SetName(box, Loc.Get("Language_Title"));
        AutomationProperties.SetAutomationId(box, "appearance-language");
        var note = SettingsUi.Caption(Loc.Get("Language_RestartNotice"));
        note.Visibility = Visibility.Collapsed;
        AutomationProperties.SetAutomationId(note, "appearance-language-restart");
        box.SelectionChanged += (s, e) =>
        {
            if (box.SelectedIndex < 0) return;
            var choice = Localizer.Choices[box.SelectedIndex];
            if (choice == Localizer.Chosen) return;
            DesktopSettings.Language = choice;
            note.Visibility = Visibility.Visible;
        };
        return SettingsUi.VStack(6, box, note);
    }

    /// <summary>The accent swatches plus "Custom color" (the system colour picker; saved when it rests), like the web's ColorPicker with ACCENTS.</summary>
    private StackPanel AccentPicker()
    {
        var sp = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 4, VerticalAlignment = VerticalAlignment.Center };
        AutomationProperties.SetName(sp, "Accent color");
        AutomationProperties.SetAutomationId(sp, "appearance-accent");
        string Current() => (SettingsValidation.HexColor(Ctx.A("accent", "#3b6cf6")) ?? "#3b6cf6").ToLowerInvariant();
        var shown = Current();
        var buttons = new List<(string Color, ToggleButton Button)>();
        ToggleButton custom = null!;
        Ellipse customFill = null!;

        void Mark(string c)
        {
            shown = c;
            foreach (var (col, btn) in buttons) btn.IsChecked = col == c;
            var isCustom = !Accents.Contains(c);
            custom.IsChecked = isCustom;
            customFill.Fill = isCustom ? SettingsUi.BrushOf(c) : new SolidColorBrush(Colors.Transparent);
        }

        ToggleButton Swatch(string? color, string name, out Ellipse fill)
        {
            var g = new Grid { Width = 22, Height = 22 };
            fill = new Ellipse { Fill = color is null ? new SolidColorBrush(Colors.Transparent) : SettingsUi.BrushOf(color), Stroke = SettingsUi.Res("ControlStrokeColorDefaultBrush"), StrokeThickness = 1 };
            g.Children.Add(fill);
            var tb = new ToggleButton { Content = g, Padding = new Thickness(3), MinWidth = 0, MinHeight = 0, CornerRadius = new CornerRadius(14), Background = new SolidColorBrush(Colors.Transparent), BorderThickness = new Thickness(2) };
            ToolTipService.SetToolTip(tb, name);
            AutomationProperties.SetName(tb, name);
            return tb;
        }

        void Save(string c)
        {
            if (c == Current()) return;
            _ = Ctx.SetAccountAsync("accent", c);
        }

        foreach (var c in Accents)
        {
            var b = Swatch(c, c, out _);
            AutomationProperties.SetAutomationId(b, "appearance-accent-" + c.TrimStart('#'));
            b.Click += (s, e) =>
            {
                Mark(c);
                Save(c);
            };
            buttons.Add((c, b));
            sp.Children.Add(b);
        }
        custom = Swatch(null, "Custom color", out customFill);
        AutomationProperties.SetAutomationId(custom, "appearance-accent-custom");
        var plus = SettingsUi.Icon(Glyphs.Add, 10);
        plus.HorizontalAlignment = HorizontalAlignment.Center;
        ((Grid)custom.Content).Children.Add(plus);
        var picker = new Microsoft.UI.Xaml.Controls.ColorPicker { IsAlphaEnabled = false, IsMoreButtonVisible = false, IsColorChannelTextInputVisible = true, IsHexInputVisible = true, Color = SettingsUi.ParseColor(shown) };
        var flyout = new Flyout { Content = picker };
        DispatcherTimer? timer = null;
        var opening = false;
        picker.ColorChanged += (s, e) =>
        {
            if (opening) return;
            var next = SettingsUi.ToHex(e.NewColor);
            if (next == shown) return;
            Mark(next);
            timer?.Stop();
            timer = new DispatcherTimer { Interval = TimeSpan.FromMilliseconds(350) };
            timer.Tick += (ts, te) =>
            {
                timer.Stop();
                Save(next);
            };
            timer.Start();
        };
        custom.Click += (s, e) =>
        {
            Mark(shown);
            opening = true;
            picker.Color = SettingsUi.ParseColor(shown);
            opening = false;
            flyout.ShowAt(custom);
        };
        sp.Children.Add(custom);
        Mark(shown);
        _live.Add(() =>
        {
            // A colour being picked right now stays until it is saved.
            if (timer?.IsEnabled == true) return;
            var c = Current();
            if (c != shown) Mark(c);
        });
        return sp;
    }
}
