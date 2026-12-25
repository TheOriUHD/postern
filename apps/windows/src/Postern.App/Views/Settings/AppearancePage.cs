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
        _page = NewPage(Loc.Get("Appearance_Title"), Loc.Get("Appearance_Description"));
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

        s.Children.Add(SettingsUi.Card(Loc.Get("Appearance_Theme"), null,
            _live.Choice([("light", Loc.Get("Appearance_ThemeLight")), ("dark", Loc.Get("Appearance_ThemeDark")), ("system", Loc.Get("Appearance_ThemeSystem"))], () => Ctx.A("theme", "system"), v => Set("theme", v), Loc.Get("Appearance_Theme"), "appearance-theme"),
            Glyphs.Of(0xE790), "appearance-theme-card"));

        var accentDesc = SettingsUi.VStack(1,
            SettingsUi.Caption(Loc.Get("Appearance_AccentDescription1")),
            SettingsUi.Caption(Loc.Get("Appearance_AccentDescription2")));
        s.Children.Add(SettingsUi.Card(Loc.Get("Appearance_Accent"), accentDesc, AccentPicker(), Glyphs.Of(0xE771), "appearance-accent-card"));

        s.Children.Add(SettingsUi.Card(Loc.Get("Appearance_Density"), Loc.Get("Appearance_DensityDescription"),
            _live.Choice([("comfortable", Loc.Get("Appearance_DensityComfortable")), ("compact", Loc.Get("Appearance_DensityCompact"))], () => Ctx.A("density", "comfortable"), v => Set("density", v), Loc.Get("Appearance_Density"), "appearance-density"),
            Glyphs.Of(0xE8FD), "appearance-density-card"));

        (string, string)[] lines = [("0", Loc.Get("Appearance_PreviewNone")), .. new[] { 1, 2, 3 }.Select(n => (n.ToString(), Loc.Plural("Appearance_PreviewLinesN", n)))];
        s.Children.Add(SettingsUi.Card(Loc.Get("Appearance_Preview"), Loc.Get("Appearance_PreviewDescription"),
            _live.Choice(lines, () => GeneralUi.Int(Ctx.Account, "previewLines", 2).ToString(), v => _ = Ctx.SetAccountAsync("previewLines", int.Parse(v)), Loc.Get("Appearance_Preview"), "appearance-preview-lines"),
            Glyphs.Of(0xE8A1), "appearance-preview-lines-card"));

        s.Children.Add(SettingsUi.Card(Loc.Get("Appearance_Avatars"), Loc.Get("Appearance_AvatarsDescription"),
            _live.Switch(() => Ctx.ABool("showAvatars", true), v => _ = Ctx.SetAccountAsync("showAvatars", v), Loc.Get("Appearance_Avatars"), "appearance-show-avatars"),
            Glyphs.Contact, "appearance-show-avatars-card"));

        s.Children.Add(SettingsUi.Card(Loc.Get("Appearance_DateGroups"), Loc.Get("Appearance_DateGroupsDescription"),
            _live.Switch(() => Ctx.ABool("dateGroups", true), v => _ = Ctx.SetAccountAsync("dateGroups", v), Loc.Get("Appearance_DateGroups"), "appearance-date-groups"),
            Glyphs.Of(0xE787), "appearance-date-groups-card"));

        s.Children.Add(SettingsUi.Card(Loc.Get("Appearance_ReadingPane"), Loc.Get("Appearance_ReadingPaneDescription"),
            _live.Choice([("right", Loc.Get("Appearance_PaneRight")), ("bottom", Loc.Get("Appearance_PaneBottom")), ("off", Loc.Get("Appearance_PaneOff"))], () => Ctx.A("readingPane", "right"), v => Set("readingPane", v), Loc.Get("Appearance_ReadingPane"), "appearance-reading-pane"),
            Glyphs.Of(0xE89F), "appearance-reading-pane-card"));

        if (Ctx.Has(Postern.Core.State.ColumnModel.Capability))
            s.Children.Add(SettingsUi.Card(Loc.Get("Appearance_MailList"), Loc.Get("Appearance_MailListDescription"),
                _live.Choice([("rows", Loc.Get("Appearance_ListRows")), ("columns", Loc.Get("Appearance_ListColumns"))], () => Ctx.A("listLayout", "rows"), v => Set("listLayout", v), Loc.Get("Appearance_MailList"), "appearance-list-layout"),
                Glyphs.Of(0xE8FD), "appearance-list-layout-card"));

        // On a Hub with "listPower" the setting turns conversations off (one row per message); older Hubs only unfold them.
        var (fold, foldDesc) = Ctx.Has(Postern.Core.State.ListPower.Capability)
            ? (Loc.Get("Appearance_Conversations"), Loc.Get("Appearance_ConversationsDescription"))
            : (Loc.Get("Appearance_Fold"), Loc.Get("Appearance_FoldDescription"));
        s.Children.Add(SettingsUi.Card(fold, foldDesc,
            _live.Switch(() => Ctx.ABool("conversationView", true), v => _ = Ctx.SetAccountAsync("conversationView", v), fold, "appearance-fold"),
            Glyphs.Of(0xE8BD), "appearance-fold-card"));

        s.Children.Add(SettingsUi.Card(Loc.Get("Appearance_TimeFormat"), null,
            _live.Choice([("system", Loc.Get("Appearance_ThemeSystem")), ("12h", Loc.Get("Appearance_Time12")), ("24h", Loc.Get("Appearance_Time24"))], () => Ctx.A("timeFormat", "system"), v => Set("timeFormat", v), Loc.Get("Appearance_TimeFormat"), "appearance-time-format"),
            Glyphs.Clock, "appearance-time-format-card"));
    }

    /// <summary>The accent swatches plus "Custom color" (the system colour picker; saved when it rests), like the web's ColorPicker with ACCENTS.</summary>
    private StackPanel AccentPicker()
    {
        var sp = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 4, VerticalAlignment = VerticalAlignment.Center };
        AutomationProperties.SetName(sp, Loc.Get("Appearance_Accent"));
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
        custom = Swatch(null, Loc.Get("SettingsUi_CustomColor"), out customFill);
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
